package player

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"time"

	engine "github.com/SyngUp/amcore-hiro-go/player"
	"github.com/SyngUp/amcore-hiro-go/player/audio"
	"github.com/egoist/mygo"

	"ringo/internal/i18n"
	"ringo/internal/lyrics"
	"ringo/internal/music"
)

// RepeatMode is music's, which the source is told it in.
type RepeatMode = music.RepeatMode

const (
	RepeatOff = music.RepeatOff
	RepeatAll = music.RepeatAll
	RepeatOne = music.RepeatOne
)

// Player plays a queue of tracks, from its source. Its
// methods run on the main thread; loading happens on goroutines, whose results
// post brings back there.
type Player struct {
	post func(func())
	// Quiet is post without a redraw, for what mostly changes nothing, if set.
	Quiet func(func())
	// Source is where the tracks come from: none, and nothing plays.
	Source music.Source
	// Failed, if set, hears that the source said the listener has something to
	// do first, ErrSignIn or ErrSetup, of a song they asked to play.
	Failed func(err error)
	// Quality returns what to ask the source for, as the settings say: a
	// music.Ask, of a level and how songs with Dolby Atmos play.
	Quality func() string
	// Normalize reports whether to even out the loudness of tracks, as
	// the settings say.
	Normalize func() bool
	// Autoplay, if set, reports whether AutoPlay is on, as the settings
	// say, for what the source is told of how it plays.
	Autoplay func() bool
	// Cache keeps the songs played, if set.
	Cache *Cache
	// Heard, if set, is told what the source is told of what plays, after
	// it, whether or not the source records it: for telemetry of the
	// listener's own, which Apple's settings don't stop.
	Heard func(music.PlayEvent)
	// Changed, if set, hears that what plays, where it is or whether it
	// plays changed.
	Changed func()
	// OnUI, if set, hears any change to player state that views display
	// (playback, queue, lyrics, shuffle, repeat, stream, errors).
	OnUI func()
	// OnMediaCommand, if set, intercepts OS media keys / Control Center
	// commands before the audio player acts on them (for example while the
	// cinema Music Video overlay owns active playback). Returning true
	// consumes the command.
	OnMediaCommand func(cmd mygo.MediaCommand, pos time.Duration) bool
	// More, if set, is asked for what to play after the queue, once it
	// nears its end, with no radio playing and repeat off: AutoPlay. It
	// answers false at once if it has nothing to give, or true and then
	// calls got on the main thread, with none if nothing came. It's asked
	// once a queue, and again once what it gave nears its end.
	More func(got func([]music.Track)) bool

	queue   []music.Track
	order   []int // the queue's indices in play order: shuffled or not
	at      int   // where in order the current track is, -1 for none
	shuffle bool
	repeat  RepeatMode
	volume  float64

	// A radio goes on with the tracks its feed gives, as the queue nears
	// its end, for as long as nothing else is played.
	radio    string
	feed     func(got func([]music.Track))
	radioGen int  // counts radios, to drop what an old one gives
	feeding  bool // the radio feed is asked
	awaiting bool // at the queue's end, for what the feed or AutoPlay gives

	// AutoPlay lines up similar tracks after the queue, kept apart from
	// it so turning AutoPlay on fills them at once and turning it off
	// drops them without touching what the listener queued.
	autoplay        []music.Track
	autoplayGen     int  // counts autoplay runs, to drop stale answers
	autoplayFeeding bool // More is asked
	autoplayAsked   bool // More was asked for this tail and hasn't been reset

	track      *music.Track
	eng        *engine.Engine
	owner      string
	cancelLoad context.CancelFunc
	crossfade  time.Duration
	activation uint64        // the engine activation of the current track
	out        *audio.Player // the active track's output, kept for fixtures and tests
	info       *music.Stream // what the current track streams
	loading    bool
	playing    bool   // what the listener wants: false while paused
	quality    string // what the current track was asked for at
	err        string
	gen        int // counts loads, to drop the results of stale ones

	lyrics       []lyrics.Line
	lyricsLoaded bool

	// pending holds a seek asked for while the track loads.
	pending time.Duration
	// told says the source was told the current track it plays, and not yet
	// that it stopped: so that what stops is told once, and what never
	// started isn't told of.
	told bool
	// sourceTold is told for the source alone, which StopTelling ends while
	// Heard hears on.
	sourceTold bool
}

// engine returns the playback engine, making one for a zero-value player as
// the queue's tests use one. New makes one with its events wired instead.
func (p *Player) engine() *engine.Engine {
	if p.eng == nil {
		p.eng = engine.NewEngine(engine.Events{}, engine.WithFades(), engine.WithSpectrum())
		if p.volume > 0 {
			p.engine().SetVolume(p.volume)
		}
	}
	return p.eng
}

// SetHTTPClient sets the HTTP client used by the playback engine to stream audio.
func (p *Player) SetHTTPClient(client *http.Client) {
	p.engine().SetHTTPClient(client)
}

func New(post func(func())) *Player {
	p := &Player{post: post, at: -1, volume: 0.8}
	p.eng = engine.NewEngine(engine.Events{
		Error: func(ev engine.ErrorEvent) {
			if ev.Token != 0 {
				post(func() { p.interrupted(ev) })
			}
		},
		Transitioned: func(ev engine.TransitionEvent) {
			post(func() { p.transitioned(ev) })
		},
		Ended: func(ev engine.EndedEvent) {
			post(func() {
				if p.track != nil && ev.TrackID == p.track.ID && ev.Token == p.activation {
					p.ended()
				}
			})
		},
		Buffering: func(engine.BufferingEvent) { post(func() { p.notifyUI() }) },
	}, engine.WithFades(), engine.WithSpectrum())
	p.engine().SetVolume(p.volume)
	// The media keys, and the controls of Control Center.
	mygo.NowPlaying.OnCommand(func(cmd mygo.MediaCommand, pos time.Duration) {
		if p.OnMediaCommand != nil && p.OnMediaCommand(cmd, pos) {
			p.post(func() {})
			return
		}
		switch cmd {
		case mygo.MediaPlay, mygo.MediaPause:
			if (cmd == mygo.MediaPlay) != p.playing {
				p.TogglePlay()
			}
		case mygo.MediaNext:
			p.Next()
		case mygo.MediaPrevious:
			p.Prev()
		case mygo.MediaSeek:
			p.Seek(pos)
		}
		p.post(func() {})
	})
	return p
}

func (p *Player) notifyUI() {
	if p.OnUI != nil {
		p.OnUI()
	}
}

// sync shows the system, and Changed, where playback is.
func (p *Player) sync() {
	defer p.notifyUI()
	if p.Changed != nil {
		defer p.Changed()
	}
	if p.track == nil {
		mygo.NowPlaying.Clear()
		return
	}
	state := mygo.PlaybackPaused
	if p.playing {
		state = mygo.PlaybackPlaying
	}
	mygo.NowPlaying.SetPlayback(state, p.Position())
}

// announce shows the system the track, and its cover once loaded.
func (p *Player) announce(t *music.Track, artwork []byte) {
	state := mygo.PlaybackPaused
	if p.playing {
		state = mygo.PlaybackPlaying
	}
	mygo.NowPlaying.Set(mygo.NowPlayingInfo{
		Title:    t.Name,
		Artist:   t.ArtistNames(),
		Album:    t.Album.Name,
		Artwork:  artwork,
		Duration: t.Length(),
		Position: p.Position(),
		State:    state,
		Commands: mygo.MediaPlay | mygo.MediaPause | mygo.MediaNext | mygo.MediaPrevious | mygo.MediaSeek,
	})
}

// interrupted stops at the failed song. Play retries with a new stream at
// the last heard position, even for a queue that normally skips failures.
func (p *Player) interrupted(ev engine.ErrorEvent) {
	if p.track == nil || ev.Token == 0 || ev.Token != p.activation || ev.TrackID != p.track.ID || p.CheckAccount() {
		return
	}
	p.stopped(music.StopOther)
	p.pending = ev.Position
	if isLiveStream(*p.track, p.info) {
		p.pending = 0
	}
	p.playing, p.loading, p.awaiting = false, false, false
	p.dropAhead()
	p.stop()
	p.err = i18n.T("Playback was interrupted. Press Play to retry.")
	p.sync()
}

func (p *Player) ended() {
	if p.CheckAccount() {
		return
	}
	// At its end, as it ends, not as the next one starts.
	p.stopped(music.StopEnded)
	if p.repeat == RepeatOne {
		if _, err := p.engine().Resume(); err == nil {
			p.started(music.Started, 0)
		}
		p.sync()
		return
	}
	if p.at+1 >= len(p.order) {
		if p.advanceAutoplay() {
			return
		}
		if p.awaitMore() {
			return
		}
		if p.repeat == RepeatOff {
			p.playing = false
			p.sync()
			return
		}
	}
	p.Next()
}

// PlayQueue replaces the queue with tracks, which from is where they're
// played from, and plays the one at start, or the first after it that can
// play.
func (p *Player) PlayQueue(tracks []music.Track, start int, from music.Origin) {
	p.playQueue(stamped(tracks, from), start, forward)
}

// PlayTrack replaces the queue with tracks and plays the one at i, the
// listener's pick: one that can't play stays, saying why, rather than another
// playing in its place.
func (p *Player) PlayTrack(tracks []music.Track, i int, from music.Origin) {
	p.playQueue(stamped(tracks, from), i, stay)
}

// PlayShuffled replaces the queue with tracks in a random order, any of them
// first, and plays it with shuffle on.
func (p *Player) PlayShuffled(tracks []music.Track, from music.Origin) {
	p.shuffle = true
	p.playQueue(stamped(tracks, from), -1, forward)
}

// stamped copies tracks as played from from.
func stamped(tracks []music.Track, from music.Origin) []music.Track {
	out := append([]music.Track(nil), tracks...)
	for i := range out {
		out[i].Origin = from
	}
	return out
}

// playQueue plays tracks from start; a start below 0, when shuffled, lets
// any track come first.
func (p *Player) playQueue(tracks []music.Track, start, dir int) {
	p.playQueueWithRadio(tracks, start, dir, "", nil)
}

func (p *Player) playQueueWithRadio(tracks []music.Track, start, dir int, radio string, feed func(got func([]music.Track))) {
	if len(tracks) == 0 {
		return
	}
	p.stopped(music.StopChanged)
	p.endRadio()
	p.clearAutoplay()
	p.radio, p.feed = radio, feed
	start = min(start, len(tracks)-1)
	p.queue = tracks
	p.order = make([]int, len(p.queue))
	for i := range p.order {
		p.order[i] = i
	}
	if p.shuffle {
		p.shuffleOrder(start)
		start = 0
	}
	p.loadSkipping(max(start, 0), 0, dir, true, 0)
}

// PlayRadio plays tracks in their order, then goes on with those feed
// gives as the queue nears its end, until something else is played. The
// radio's name says which it is. feed calls got on the main thread. The
// tracks, and what feed gives, say what they're played from themselves.
func (p *Player) PlayRadio(name string, tracks []music.Track, feed func(got func([]music.Track))) {
	if len(tracks) == 0 {
		return
	}
	shuffle := p.shuffle
	p.shuffle = false
	p.playQueueWithRadio(append([]music.Track(nil), tracks...), 0, forward, name, feed)
	p.shuffle = shuffle
}

// AttachRadio makes the queue the radio name's, which feed goes on with,
// as after restoring a session that played it.
func (p *Player) AttachRadio(name string, feed func(got func([]music.Track))) {
	p.endRadio()
	p.clearAutoplay()
	p.radio, p.feed = name, feed
	p.notifyUI()
	p.refill()
}

// EndRadio stops the radio playing: the song playing plays on, but the
// songs the radio queued after it go, and it adds no more.
func (p *Player) EndRadio() {
	if p.radio == "" && p.feed == nil {
		return
	}
	awaiting := p.awaiting
	p.endRadio()
	if p.at >= 0 && p.at+1 < len(p.order) {
		kept := make([]music.Track, p.at+1)
		for i, k := range p.order[:p.at+1] {
			kept[i] = p.queue[k]
		}
		p.queue, p.order = kept, make([]int, len(kept))
		for i := range p.order {
			p.order[i] = i
		}
	}
	if awaiting {
		// At its end, waiting for more: nothing plays on.
		p.playing = false
		p.sync()
	} else {
		p.notifyUI()
	}
}

func (p *Player) endRadio() {
	p.radioGen++
	p.radio, p.feed, p.feeding, p.awaiting = "", nil, false, false
}

// autoplayLowWater is the fewest AutoPlay tracks kept lined up before More
// is asked for another batch.
const autoplayLowWater = 3

func (p *Player) clearAutoplay() {
	p.autoplayGen++
	p.autoplay, p.autoplayFeeding, p.autoplayAsked = nil, false, false
}

// Radio returns the name of the radio playing, or "".
func (p *Player) Radio() string { return p.radio }

// AutoplayQueue returns the AutoPlay tracks lined up after the queue, or nil
// when AutoPlay isn't active (off, under repeat, or while a radio plays).
func (p *Player) AutoplayQueue() []music.Track {
	if !p.autoplayAllowed() {
		return nil
	}
	return p.autoplay
}

// AutoplayLoading reports whether AutoPlay is currently fetching candidates.
func (p *Player) AutoplayLoading() bool {
	return p.autoplayFeeding && p.autoplayAllowed()
}

// autoplayAllowed reports whether AutoPlay may line up tracks after the queue.
func (p *Player) autoplayAllowed() bool {
	if p.track == nil || len(p.order) == 0 || p.feed != nil || p.radio != "" || p.More == nil || p.repeat != RepeatOff {
		return false
	}
	return p.Autoplay == nil || p.Autoplay()
}

// SyncAutoplay reacts to the AutoPlay setting changing: turning it on fills
// candidates at once, and turning it off drops them without touching the queue.
func (p *Player) SyncAutoplay() {
	if !p.autoplayAllowed() {
		had := len(p.autoplay) > 0 || p.autoplayFeeding
		p.clearAutoplay()
		if p.awaiting && p.feed == nil {
			p.awaiting, p.playing = false, false
			p.sync()
			return
		}
		if had {
			p.refreshAhead()
			p.notifyUI()
		}
		return
	}
	p.autoplayAsked = false
	p.refillAutoplay()
	p.refreshAhead()
	p.notifyUI()
}

// refill asks the radio as the queue nears its end, or tops up AutoPlay.
func (p *Player) refill() {
	if p.feed != nil {
		p.refillRadio()
		return
	}
	p.refillAutoplay()
}

func (p *Player) refillRadio() {
	if p.feeding || p.at < len(p.order)-2 {
		return
	}
	gen := p.radioGen
	got := func(more []music.Track) {
		if gen != p.radioGen {
			return
		}
		p.feeding = false
		n := len(p.order)
		p.appendTracks(more)
		switch {
		case !p.awaiting:
			if len(p.order) > n {
				p.refreshAhead()
				p.notifyUI()
			}
		case p.at+1 < len(p.order):
			p.awaiting = false
			p.load(p.at + 1)
		default:
			p.awaiting, p.playing = false, false
			p.err = i18n.T("The station has nothing more right now")
			p.sync()
		}
	}
	p.feeding = true
	p.feed(got)
}

func (p *Player) refillAutoplay() {
	if p.autoplayFeeding || !p.mayAskAutoplay() {
		return
	}
	if len(p.autoplay) >= autoplayLowWater {
		return
	}
	gen := p.autoplayGen
	got := func(more []music.Track) {
		if gen != p.autoplayGen {
			return
		}
		p.autoplayFeeding = false
		n := len(p.autoplay)
		p.appendAutoplay(more)
		switch {
		case !p.awaiting:
			if len(p.autoplay) > n {
				p.refreshAhead()
			}
			p.notifyUI()
		case p.autoplayAllowed() && len(p.autoplay) > 0:
			p.awaiting = false
			p.advanceAutoplay()
		default:
			// Nothing more: it stops quietly at the queue's end.
			p.awaiting, p.playing = false, false
			p.sync()
		}
	}
	p.autoplayFeeding, p.autoplayAsked = true, true
	if !p.More(got) && gen == p.autoplayGen {
		// Nothing to give for now, as with AutoPlay off: asked again later,
		// it may have something then.
		p.autoplayFeeding, p.autoplayAsked = false, false
	}
}

// mayAskAutoplay reports whether More may be asked for AutoPlay candidates.
func (p *Player) mayAskAutoplay() bool {
	return p.autoplayAllowed() && !p.autoplayAsked
}

// awaitMore waits at the end of the queue for what the radio, or AutoPlay,
// gives, and reports whether anything may come.
func (p *Player) awaitMore() bool {
	if p.feed != nil {
		gen := p.gen
		p.awaiting = true
		p.refillRadio()
		return p.gen != gen || p.feeding
	}
	if !p.autoplayFeeding && !p.mayAskAutoplay() {
		return false
	}
	gen := p.gen
	p.awaiting = true
	p.refillAutoplay()
	switch {
	case p.gen != gen:
		// It gave at once, and what it gave loads.
		return true
	case !p.autoplayFeeding:
		p.awaiting = false
		return false
	}
	return true
}

// advanceAutoplay moves the first AutoPlay track onto the end of the queue and
// plays it, if AutoPlay is active and has one ready.
func (p *Player) advanceAutoplay() bool {
	if !p.takeAutoplay() {
		return false
	}
	p.load(len(p.order) - 1)
	return true
}

func (p *Player) takeAutoplay() bool {
	if !p.autoplayAllowed() || len(p.autoplay) == 0 {
		return false
	}
	tr := p.autoplay[0]
	p.autoplay = slices.Clone(p.autoplay[1:])
	p.autoplayAsked = false
	p.queue = append(slices.Clone(p.queue), tr)
	p.order = append(slices.Clone(p.order), len(p.queue)-1)
	return true
}

// appendTracks adds tracks to the end of the queue, but those in it.
func (p *Player) appendTracks(tracks []music.Track) {
	in := make(map[string]bool, len(p.queue))
	for _, t := range p.queue {
		in[t.ID] = true
	}
	for _, t := range tracks {
		if !in[t.ID] {
			in[t.ID] = true
			p.order = append(p.order, len(p.queue))
			p.queue = append(p.queue, t)
		}
	}
}

// appendAutoplay adds tracks to the AutoPlay list, skipping those already in
// the queue or AutoPlay list.
func (p *Player) appendAutoplay(tracks []music.Track) {
	in := make(map[string]bool, len(p.queue)+len(p.autoplay))
	for _, t := range p.queue {
		in[t.ID] = true
	}
	for _, t := range p.autoplay {
		in[t.ID] = true
	}
	ap := slices.Clone(p.autoplay)
	for _, t := range tracks {
		if !in[t.ID] {
			in[t.ID] = true
			ap = append(ap, t)
		}
	}
	p.autoplay = ap
}

// dropAutoplayIDs removes from AutoPlay any track IDs that are now in tracks.
func (p *Player) dropAutoplayIDs(tracks []music.Track) {
	if len(p.autoplay) == 0 || len(tracks) == 0 {
		return
	}
	in := make(map[string]bool, len(tracks))
	for _, t := range tracks {
		in[t.ID] = true
	}
	var kept []music.Track
	changed := false
	for _, t := range p.autoplay {
		if in[t.ID] {
			changed = true
			continue
		}
		kept = append(kept, t)
	}
	if changed {
		p.autoplay = kept
		p.autoplayAsked = false
	}
}

// PlayAutoplay promotes the AutoPlay track at i onto the end of the queue and
// plays it, dropping any AutoPlay tracks that came before it.
func (p *Player) PlayAutoplay(i int) bool {
	if !p.autoplayAllowed() || i < 0 || i >= len(p.autoplay) {
		return false
	}
	tr := p.autoplay[i]
	p.autoplay = slices.Clone(p.autoplay[i+1:])
	p.autoplayAsked = false
	p.queue = append(slices.Clone(p.queue), tr)
	p.order = append(slices.Clone(p.order), len(p.queue)-1)
	p.stopped(music.StopChanged)
	p.loadSkipping(len(p.order)-1, 0, stay, true, 0)
	return true
}

// RemoveAutoplay removes track i from the AutoPlay list and tops it up if few
// remain.
func (p *Player) RemoveAutoplay(i int) bool {
	if !p.autoplayAllowed() || i < 0 || i >= len(p.autoplay) {
		return false
	}
	p.autoplay = slices.Delete(slices.Clone(p.autoplay), i, i+1)
	p.autoplayAsked = false
	p.refreshAhead()
	p.refillAutoplay()
	p.sync()
	return true
}

// MoveAutoplay moves the AutoPlay track at from to place to within the
// AutoPlay list.
func (p *Player) MoveAutoplay(from, to int) bool {
	if !p.autoplayAllowed() || from < 0 || from >= len(p.autoplay) || to < 0 || to >= len(p.autoplay) || from == to {
		return false
	}
	ap := slices.Clone(p.autoplay)
	tr := ap[from]
	ap = slices.Insert(slices.Delete(ap, from, from+1), to, tr)
	p.autoplay = ap
	p.refreshAhead()
	p.sync()
	return true
}

// PromoteAutoplay moves the AutoPlay track at from into the queue at place to
// in play order (after the current track), so it stays queued even if AutoPlay
// is switched off.
func (p *Player) PromoteAutoplay(from, to int) bool {
	if !p.autoplayAllowed() || from < 0 || from >= len(p.autoplay) {
		return false
	}
	if to <= p.at || to > len(p.order) {
		return false
	}
	tr := p.autoplay[from]
	p.autoplay = slices.Delete(slices.Clone(p.autoplay), from, from+1)
	p.autoplayAsked = false

	queue := slices.Clone(p.queue)
	order := slices.Clone(p.order)
	if p.shuffle {
		idx := len(queue)
		queue = append(queue, tr)
		order = slices.Insert(order, to, idx)
	} else {
		queue = slices.Insert(queue, to, tr)
		order = make([]int, len(queue))
		for j := range order {
			order[j] = j
		}
	}
	p.queue, p.order = queue, order
	p.afterReorder()
	return true
}

// PlayNext puts tracks after the one playing, to play next in the order they
// come, and PlayLast after the rest of the queue: what plays plays on. With
// nothing queued, they play now. Shuffled, they still play next, and
// shuffle off, they're where they were put.
func (p *Player) PlayNext(tracks []music.Track, from music.Origin) { p.insert(tracks, true, from) }

func (p *Player) PlayLast(tracks []music.Track, from music.Origin) { p.insert(tracks, false, from) }

func (p *Player) insert(tracks []music.Track, next bool, from music.Origin) {
	if len(tracks) == 0 {
		return
	}
	tracks = stamped(tracks, from)
	if p.at < 0 || len(p.order) == 0 {
		p.playQueue(tracks, 0, forward)
		return
	}
	// Into the queue after the current track, or at its end; the order
	// after where it is.
	q, o := len(p.queue), len(p.order)
	if next {
		q, o = p.order[p.at]+1, p.at+1
	}
	for k, i := range p.order {
		if i >= q {
			p.order[k] = i + len(tracks)
		}
	}
	add := make([]int, len(tracks))
	for i := range add {
		add[i] = q + i
	}
	p.queue = slices.Insert(slices.Clip(p.queue), q, tracks...)
	p.order = slices.Insert(slices.Clip(p.order), o, add...)
	p.dropAutoplayIDs(tracks)
	if p.awaiting {
		// At the end, waiting on a radio or AutoPlay for more: these come first.
		p.awaiting = false
		p.load(p.at + 1)
		return
	}
	p.refreshAhead()
	p.refillAutoplay()
	p.sync()
}

// Remove takes the queue's track i out of it, if it hasn't played: one that is
// after the track playing, in the order it plays. It reports whether it did.
// What plays isn't touched; what was asked for ahead goes if it was this one,
// and the one after takes its place.
func (p *Player) Remove(i int) bool {
	k := p.orderAt(i)
	if k < 0 || k <= p.at {
		return false
	}
	// New slices, not the old ones changed: Session may hold them.
	queue := slices.Delete(slices.Clone(p.queue), i, i+1)
	order := make([]int, 0, len(p.order)-1)
	for _, v := range p.order {
		switch {
		case v < i:
			order = append(order, v)
		case v > i:
			order = append(order, v-1)
		}
	}
	p.queue, p.order = queue, order
	p.afterReorder()
	return true
}

// Move puts the queue's track i at place at in the order it plays, the places
// of the rest after it giving way, if it hasn't played and the place is after
// the track playing. It reports whether anything moved. Shuffled, only the
// order changes, and the queue is as it was given when shuffle goes off; not
// shuffled, the queue is the order, and moves with it.
func (p *Player) Move(i, at int) bool {
	k := p.orderAt(i)
	if k <= p.at || at <= p.at || at >= len(p.order) || at == k {
		return false
	}
	// New slices, not the old ones changed: Session may hold them.
	order := slices.Clone(p.order)
	order = slices.Insert(slices.Delete(order, k, k+1), at, i)
	if p.shuffle {
		p.order = order
	} else {
		queue := make([]music.Track, len(order))
		for j, v := range order {
			queue[j] = p.queue[v]
		}
		p.queue = queue
		p.order = make([]int, len(queue))
		for j := range p.order {
			p.order[j] = j
		}
	}
	p.afterReorder()
	return true
}

// orderAt returns where the queue's track i is in the order, or -1.
func (p *Player) orderAt(i int) int {
	for k, v := range p.order {
		if v == i {
			return k
		}
	}
	return -1
}

func (p *Player) refreshAhead() {
	if p.out != nil {
		p.getAhead(p.quality)
	} else if key := p.engine().AheadKey(); key != "" {
		// Still loading: it's asked for once the track has loaded, but what
		// isn't next any more needn't wait there until then.
		if t, ok := p.upNext(); !ok || key != aheadKey(t.ID, p.quality, sourceScope(p.Source, p.quality)) {
			p.dropAhead()
		}
	}
}

// afterReorder follows a change to what comes after the track playing: the
// next may be another now, so what was asked for ahead is asked again, and
// the end of the queue may be near enough for a radio or AutoPlay to give more.
func (p *Player) afterReorder() {
	p.refreshAhead()
	p.refill()
	p.sync()
}

// shuffleOrder puts the order in a random one with first at its head, or
// with any at its head when first is below 0.
func (p *Player) shuffleOrder(first int) {
	rand.Shuffle(len(p.order), func(i, j int) { p.order[i], p.order[j] = p.order[j], p.order[i] })
	for i, v := range p.order {
		if v == first {
			p.order[0], p.order[i] = p.order[i], p.order[0]
		}
	}
}

func (p *Player) ToggleShuffle() {
	p.shuffle = !p.shuffle
	if len(p.order) == 0 {
		p.notifyUI()
		return
	}
	cur := p.order[max(p.at, 0)]
	if p.shuffle {
		p.shuffleOrder(cur)
		p.at = 0
	} else {
		for i := range p.order {
			p.order[i] = i
		}
		p.at = cur
	}
	// Shuffle also changes whether the next song plays at album loudness.
	p.dropAhead()
	p.refreshAhead()
	p.notifyUI()
}

func (p *Player) CycleRepeat() {
	p.repeat = (p.repeat + 1) % 3
	if p.repeat == RepeatOff {
		p.refillAutoplay()
	}
	p.refreshAhead()
	p.notifyUI()
}

// Current returns the track playing or loading, or nil.
func (p *Player) Current() *music.Track { return p.track }

// Queue returns the tracks queued, in the order they were given.
func (p *Player) Queue() []music.Track { return p.queue }

// ClearNext takes out of the queue what was to play after the track
// playing, in the order it plays in: that track plays on, what played
// before it stays behind it, and nothing is after it. What was asked for
// ahead of the next one is let go. The queue then ends with the track
// playing, and what goes on from a queue's end, a radio or AutoPlay, is
// asked anew: what it was asked for before followed songs that are gone.
func (p *Player) ClearNext() {
	if p.at < 0 || p.at+1 >= len(p.order) {
		return
	}
	// Those kept stay in the order they were given, which shuffle going
	// off puts them back in.
	order := slices.Clone(p.order[:p.at+1])
	given := slices.Clone(order)
	slices.Sort(given)
	queue, to := make([]music.Track, len(given)), make(map[int]int, len(given))
	for n, i := range given {
		queue[n], to[i] = p.queue[i], n
	}
	for k, i := range order {
		order[k] = to[i]
	}
	p.queue, p.order = queue, order
	p.radioGen++
	p.feeding = false
	p.clearAutoplay()
	p.refreshAhead()
	p.refill()
	p.sync()
}

// Playing reports what the listener wants: false while paused.
func (p *Player) Playing() bool { return p.playing }

// Loading reports whether the current track is still loading.
// Loading reports whether the current track is on its way: loading, or
// waiting for the next of its bytes, after a seek past what has come in.
func (p *Player) Loading() bool {
	return p.loading || p.awaiting || p.engine().State().Starved
}

// Ready reports whether the current track has loaded, to play.
func (p *Player) Ready() bool { return p.out != nil }

// Err returns why the current track did not play, or "".
func (p *Player) Err() string { return p.err }

// Stream returns what the current track streams, once loaded, or nil.
func (p *Player) Stream() *music.Stream { return p.info }

func (p *Player) Shuffle() bool      { return p.shuffle }
func (p *Player) Repeat() RepeatMode { return p.repeat }

// Lyrics returns the current track's lyrics, and whether they have loaded.
func (p *Player) Lyrics() ([]lyrics.Line, bool) { return p.lyrics, p.lyricsLoaded }

// Downloaded returns the share of the current track downloaded so far, or
// false before it has started to.
func (p *Player) Downloaded() (float64, bool) { return p.engine().Downloaded() }

// PlayOrder returns the queue's indices in play order, and where the
// current track is among them, -1 for none.
func (p *Player) PlayOrder() ([]int, int) { return p.order, p.at }

func (p *Player) Next() {
	if len(p.order) == 0 {
		return
	}
	p.stopped(music.StopNext)
	at := p.at + 1
	if at >= len(p.order) {
		if p.advanceAutoplay() {
			return
		}
		if p.feed != nil || p.feeding || p.autoplayFeeding || p.mayAskAutoplay() {
			p.stop()
			if p.awaitMore() {
				return
			}
		}
		at = 0
	}
	p.load(at)
}

// Prev plays the track before this one, however far this one has played:
// once a few seconds in, going back to its start only kept the listener
// pressing twice.
func (p *Player) Prev() {
	if len(p.order) == 0 {
		return
	}
	p.stopped(music.StopPrev)
	at := p.at - 1
	if at < 0 {
		at = len(p.order) - 1
	}
	// One that can't play is passed going back, as going forward.
	p.loadSkipping(at, 0, back, true, 0)
}

// Jump plays the queue's track i, the listener's pick: one that can't play
// stays, saying why.
func (p *Player) Jump(i int) {
	for k, v := range p.order {
		if v == i {
			p.stopped(music.StopChanged)
			p.loadSkipping(k, 0, stay, true, 0)
			return
		}
	}
}

// TogglePlay pauses, fading out, or plays, fading in.
func (p *Player) TogglePlay() {
	if p.out == nil {
		switch {
		case p.loading:
			// It plays once loaded, or not.
			p.playing = !p.playing
			p.sync()
		case len(p.order) > 0:
			// Again, as for a track that couldn't play.
			p.loadSkipping(max(p.at, 0), 0, stay, true, p.pending)
		}
		return
	}
	if p.playing {
		p.playing = false
		p.stopped(music.StopPaused)
		p.engine().Pause()
		p.sync()
		return
	}
	p.playing = true
	// Played again from its start, if it had ended, is a new play.
	action := music.Resumed
	state := p.engine().State()
	if state.Ended {
		action = music.Started
	}
	if _, err := p.engine().Resume(); err != nil {
		p.playing = false
		p.sync()
		return
	}
	p.started(action, p.Position())
	p.sync()
}

// PrepareSeek hints where a drag may end, or cancels the hint for t < 0.
// Unlike Seek it never queues a jump while a song is loading.
func (p *Player) PrepareSeek(t time.Duration) {
	if p.eng != nil && p.out != nil {
		p.eng.PrepareSeek(p.activation, t)
	}
}

// Seek moves to t unless the engine has already handed off to another song.
func (p *Player) Seek(t time.Duration) {
	if p.out == nil {
		p.pending = t
		p.notifyUI()
		return
	}
	st, err := p.engine().SeekFor(p.activation, t)
	if err != nil {
		return
	}
	if p.told {
		p.tell(music.PlayEvent{Action: music.Sought, From: st.From, Position: st.Position})
	}
	p.sync()
}

func (p *Player) SetVolume(v float64) {
	if p.Normalize != nil {
		p.engine().SetSoundCheck(p.Normalize())
	} else {
		p.engine().SetSoundCheck(false)
	}
	p.volume = p.engine().SetVolume(v)
}

// albumLoudness reports whether track t, of the stream st, plays at its
// album's loudness rather than its own, as Apple Music's Sound Check does:
// only when it's played from its album, in the album's order, so that the
// album sounds as it was mastered, its quiet songs quieter than its loud
// ones, and every song of it at the one gain. Shuffled, or from a playlist,
// a station, an artist, a song on its own or AutoPlay, songs from many
// albums mix, and each plays at its own. An album whose loudness the source
// doesn't know plays each song at its own too.
func albumLoudness(t music.Track, shuffle bool, st *music.Stream) bool {
	return t.Origin.Kind == music.FromAlbum && !shuffle && st != nil && (st.AlbumGain != 0 || st.AlbumPeak != 0)
}

func (p *Player) Position() time.Duration {
	if p.out == nil {
		return p.pending
	}
	return p.engine().State().Position
}

func (p *Player) Duration() time.Duration {
	switch {
	case p.track == nil:
		return 0
	case p.track.Duration > 0 || p.out == nil:
		return p.track.Length()
	}
	return p.engine().State().Duration // a source that didn't say
}

// Levels returns the spectrum of what plays now.
func (p *Player) Levels() ([Bands]float32, bool) { return p.engine().Levels() }

// SetSpectrumActive toggles whether the engine captures spectrum data for visualizers.
func (p *Player) SetSpectrumActive(active bool) { p.engine().SetSpectrumActive(active) }

func (p *Player) cancelPending() {
	if p.cancelLoad != nil {
		p.cancelLoad()
		p.cancelLoad = nil
	}
}

func (p *Player) stop() {
	p.cancelPending()
	p.engine().Stop()
	p.out, p.info, p.activation = nil, nil, 0
}

// Which way a load goes past a track that can't play: on to the next, back to
// the one before, or nowhere, staying on it to say why.
const (
	forward = 1
	back    = -1
	stay    = 0
)

// load plays the track at order[at], skipping those that cannot play.
func (p *Player) load(at int) {
	p.loadSkipping(at, 0, forward, true, 0)
}

// recorder returns the source, if it wants to know what's played and a
// track plays.
func (p *Player) recorder() music.Recorder {
	if p.track == nil || p.owner != playbackOwner(p.Source) {
		return nil
	}
	rec, _ := p.Source.(music.Recorder)
	return rec
}

// telling says someone wants to know what's played, and a track plays.
func (p *Player) telling() bool {
	return p.track != nil && (p.recorder() != nil || p.Heard != nil)
}

// mode is how the player is set to play.
func (p *Player) mode() music.Mode {
	return music.Mode{Shuffle: p.shuffle, Repeat: p.repeat, Autoplay: p.Autoplay != nil && p.Autoplay()}
}

// tell tells the source of the current track what happens to it, with where
// in it that is, as the player has it and not by the clock.
func (p *Player) tell(ev music.PlayEvent) {
	if !p.telling() {
		return
	}
	ev.Track, ev.Mode = *p.track, p.mode()
	if rec := p.recorder(); rec != nil {
		if ev.Action == music.Started || ev.Action == music.Resumed {
			p.sourceTold = true
		}
		if p.sourceTold {
			rec.Played(ev)
		}
		if ev.Action == music.Stopped {
			p.sourceTold = false
		}
	}
	if p.Heard != nil {
		p.Heard(ev)
	}
}

// started tells the source the current track plays, from pos.
func (p *Player) started(action music.PlayAction, pos time.Duration) {
	if p.track == nil || !p.playing || !p.telling() {
		return
	}
	p.told = true
	p.tell(music.PlayEvent{Action: action, Position: pos})
}

// stopped tells the source the current track no longer plays, if it was told
// that it does.
func (p *Player) stopped(why music.StopReason) {
	if !p.told {
		return
	}
	p.told = false
	p.tell(music.PlayEvent{Action: music.Stopped, Position: p.Position(), Why: why})
}

// Exit tells the source what plays that the app is closing, before it does,
// and puts the system's output device back at the rate it had before the
// music set it to its own.
func (p *Player) Exit() {
	p.stopped(music.StopQuit)
	audio.RestoreDevice()
}

// Close releases the device and decoders once the app has committed to quitting.
func (p *Player) Close() {
	p.gen++
	p.cancelPending()
	p.engine().Close()
}

// StopTelling tells the source what plays is done with, though it plays on,
// and tells it no more of it: for a listener who turns their history off.
// Heard is not told: it goes on hearing of the song, whose source drops
// what it hears from now on.
func (p *Player) StopTelling() {
	rec := p.recorder()
	if !p.sourceTold || rec == nil {
		return
	}
	p.sourceTold = false
	if p.Heard == nil {
		p.told = false
	}
	rec.Played(music.PlayEvent{Action: music.Stopped, Track: *p.track, Position: p.Position(), Why: music.StopOther, Mode: p.mode()})
}

// loadSkipping loads the track at order[at], to play or not, from from,
// skipping those that cannot play the way dir goes: skipped of them so far.
func (p *Player) loadSkipping(at, skipped, dir int, play bool, from time.Duration) {
	t := p.queue[p.order[at]]
	src := p.Source
	// Whatever was playing is over; those who ask for another say why first.
	p.stopped(music.StopChanged)
	p.stop()
	p.owner = playbackOwner(src)
	p.gen++
	gen := p.gen
	p.at = at
	p.track = &t
	p.loading, p.playing, p.err = true, play, ""
	p.awaiting = false
	p.lyrics, p.lyricsLoaded = nil, false
	p.pending = from
	p.notifyUI()
	p.announce(&t, nil)
	p.refill()

	p.loadCover(gen, &t)
	p.loadLyrics(gen, src, t)
	quality := p.selectedQuality()
	p.quality = quality
	eng, scope := p.engine(), sourceScope(src, quality)
	eng.SetCache(p.Cache)
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelLoad = cancel
	go func() {
		key := aheadKey(t.ID, quality, scope)
		h := eng.ClaimAhead(ctx, key)
		var err error
		if h == nil {
			h, err = prepare(ctx, eng, src, t, quality, key, scope, false)
		}
		p.post(func() {
			if gen != p.gen {
				if h != nil {
					h.Close()
				}
				return
			}
			p.loading = false
			if p.owner != playbackOwner(p.Source) {
				h.Close()
				p.ReleaseAccount()
				return
			}
			if quality != p.quality || scope != sourceScope(p.Source, p.quality) {
				h.Close()
				p.loadSkipping(at, skipped, dir, p.playing, p.pending)
				return
			}
			if err != nil {
				p.loadFailed(err, at, skipped, dir)
				return
			}
			p.info = musicInfo(h.Info)
			// Chosen as the song starts, and kept to its end: shuffle
			// switched meanwhile changes the next song's, not this one's
			// loudness.
			h.AlbumLoudness = albumLoudness(t, p.shuffle, p.info)
			from := p.pending
			act, err := p.engine().Activate(h, engine.ActivationRequest{Position: p.pending, Paused: !p.playing})
			if err != nil {
				p.loadFailed(err, at, skipped, dir)
				return
			}
			p.activation = act.Token
			p.out = h.Player
			p.pending = 0
			if p.playing {
				p.started(music.Started, from)
			}
			p.sync()
			p.getAhead(quality)
		})
	}()
}

// loadCover shows the system the cover of t, once it has it.
func (p *Player) loadCover(gen int, t *music.Track) {
	url := t.Album.ImageURL
	if url == "" {
		return
	}
	go func() {
		// The system shows it small, as Now Playing does.
		cover, err := music.Fetch(music.SizedImage(url, 600))
		if err == nil {
			p.post(func() {
				if gen == p.gen {
					p.announce(t, cover)
				}
			})
		}
	}()
}

// loadLyrics asks the source for t's lyrics.
func (p *Player) loadLyrics(gen int, src music.Source, t music.Track) {
	go func() {
		var lines []lyrics.Line
		if src != nil {
			if l, err := src.Lyrics(t.ID); err == nil && l != nil {
				lines = lyrics.FromSource(l)
			}
		}
		p.post(func() {
			if gen == p.gen {
				p.lyrics = lines
				p.lyricsLoaded = true
				p.notifyUI()
			}
		})
	}()
}

// loadFailed says why the track at order[at] can't play, and skips it the way
// dir goes, unless it stays, nothing in the queue can play, or the listener has
// to do something first, which would stop the next track too.
func (p *Player) loadFailed(err error, at, skipped, dir int) {
	p.err = errorText(err)
	if errors.Is(err, music.ErrSignIn) || errors.Is(err, music.ErrSetup) {
		// Only a song the listener asked to play takes them to fix it: one
		// loaded paused, as a session picked up is, just says why.
		asked := p.playing
		p.playing = false
		if p.Failed != nil && asked {
			p.Failed(err)
		}
		p.sync()
		return
	}
	if dir != stay && skipped+1 < len(p.order) {
		next := (at + dir + len(p.order)) % len(p.order)
		p.loadSkipping(next, skipped+1, dir, p.playing, 0)
		return
	}
	p.playing = false
	p.sync()
}

// errorText says what went wrong with a track, in the listener's terms where
// the source's error is one the app knows.
func errorText(err error) string {
	switch {
	case errors.Is(err, errNoSource):
		return i18n.T("This song isn't available")
	case errors.Is(err, music.ErrUnavailable):
		return i18n.T("This song isn't available")
	case errors.Is(err, music.ErrSignIn):
		return i18n.T("Sign in to play this song")
	case errors.Is(err, music.ErrSetup):
		if reason := music.Reason(err); reason != "" {
			return reason
		}
		return i18n.T("Apple Music needs setting up")
	}
	return err.Error()
}

var errNoSource = errors.New("player: no such source")

// Session is where playback was left, to pick up again.
type Session struct {
	Queue    []music.Track `json:"queue"`
	Order    []int         `json:"order"`
	At       int           `json:"at"`
	Shuffle  bool          `json:"shuffle"`
	Repeat   RepeatMode    `json:"repeat"`
	Position int64         `json:"position"` // milliseconds
	Radio    string        `json:"radio,omitempty"`
	Autoplay []music.Track `json:"autoplay,omitempty"`
}

// Session returns where playback is, or false with nothing queued.
func (p *Player) Session() (Session, bool) {
	if p.track == nil || p.at < 0 {
		return Session{}, false
	}
	var ap []music.Track
	if p.autoplayAllowed() && len(p.autoplay) > 0 {
		ap = p.autoplay
	}
	return Session{
		Queue:    p.queue,
		Order:    p.order,
		At:       p.at,
		Shuffle:  p.shuffle,
		Repeat:   p.repeat,
		Position: p.Position().Milliseconds(),
		Radio:    p.radio,
		Autoplay: ap,
	}, true
}

// Restore picks up a session where it was left, paused, and loads its
// track to play at once when asked.
func (p *Player) Restore(s Session) {
	n := len(s.Queue)
	if n == 0 || len(s.Order) != n || s.At < 0 || s.At >= n {
		return
	}
	seen := make([]bool, n)
	for _, i := range s.Order {
		if i < 0 || i >= n || seen[i] {
			return
		}
		seen[i] = true
	}
	p.endRadio()
	p.clearAutoplay()
	p.queue, p.order = s.Queue, s.Order
	p.shuffle, p.repeat = s.Shuffle, s.Repeat%3
	p.radio = s.Radio
	if s.Radio == "" && len(s.Autoplay) > 0 && (p.Autoplay == nil || p.Autoplay()) {
		p.appendAutoplay(s.Autoplay)
		if len(p.autoplay) >= autoplayLowWater {
			p.autoplayAsked = true
		}
	}
	p.loadSkipping(s.At, 0, stay, false, time.Duration(s.Position)*time.Millisecond)
}
