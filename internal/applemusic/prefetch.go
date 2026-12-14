package applemusic

import (
	"context"
	"net/http"
	"slices"
	"time"

	"ringo/internal/music"
)

// Getting ready before the listener picks a song, so it starts at once.

// Apple's play servers are a TLS handshake away, which from far off costs a
// good part of a second. While the listener browses, the connections are kept
// open, so that the song they pick next starts sooner.
const warmEvery = 40 * time.Second

// wrapperTier is what the app last asked for (music.Ask), and whether songs
// play through the native FairPlay engine.
func (s *Source) wrapperTier() (string, bool) {
	return s.wantedQuality(), s.hasWrapper()
}

// throughWrapper says whether songs may play through the wrapper (wrapperTier).
func (s *Source) throughWrapper() bool {
	_, ok := s.wrapperTier()
	return ok
}

// While songs play, the next few tracks on the same page are prepared ahead
// in small batches so playback starts seamlessly without issuing oversized
// bursts of native subPlaybackDispatch or /music/fps requests.
const (
	soon     = 2
	comingUp = 4
)

// songList is the songs of a page opened, in their order. aside marks a
// list the app loaded by itself, as home: a song on a page the listener
// opened stays on that one, which is more likely what they play it from.
// Home's Recently Played has the album playing on it, by then.
type songList struct {
	ids   []string
	aside bool
}

const listedMost = 5000

// Lists the app goes on with as it asks for more: a station's next songs, a
// search's next page. The app adds them to the end of what it has, but those
// it has already, and so are they here.
const (
	runsMost   = 50
	runLongest = 500
)

// run is a list the songs go on, from the start or after the songs before.
type run struct {
	key   string
	start bool
}

func playable(tracks []music.Track) []string {
	ids := []string{}
	for _, t := range tracks {
		if !t.Unavailable && isCatalogID(t.ID) {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

// note notes all as the list its songs are on. Under s.pfMu.
func (s *Source) note(all []string, weakly bool) {
	list := &songList{all, weakly}
	for _, id := range all {
		if was, ok := s.lists.get(id); weakly && ok && !was.aside {
			continue
		}
		s.lists.set(id, list)
	}
	s.lists.trim(listedMost)
}

// shown notes songs the app loaded by itself, home's, as a list it may play
// from, so that playing one works out the ones after it, but works none out
// now: the app loads home again every hour, songs playing or not. A song
// noted from a page the listener opened stays on that page's list.
func (s *Source) shown(tracks []music.Track) {
	s.pfMu.Lock()
	defer s.pfMu.Unlock()
	s.note(playable(tracks), true)
}

// listed notes the songs as a list the app may play from, so that playing
// one works out the ones after it, but works none out now. It answers the
// songs that play, the run's new ones for a run.
func (s *Source) listed(tracks []music.Track, r *run) []string {
	ids := playable(tracks)
	s.pfMu.Lock()
	defer s.pfMu.Unlock()
	if r == nil {
		s.note(ids, false)
		return ids
	}
	var before []string
	if !r.start {
		before, _ = s.runs.get(r.key)
	}
	var fresh []string
	for _, id := range ids {
		if !slices.Contains(before, id) && !slices.Contains(fresh, id) {
			fresh = append(fresh, id)
		}
	}
	all := append(slices.Clone(before), fresh...)
	if len(all) > runLongest {
		all = all[len(all)-runLongest:]
	}
	s.runs.set(r.key, all)
	s.runs.trim(runsMost)
	s.note(all, false)
	return fresh
}

// playing is the app asking for a song to play.
func (s *Source) playing(id string) {
	if !s.throughWrapper() {
		return
	}
	s.pfMu.Lock()
	list, ok := s.lists.get(id)
	s.pfMu.Unlock()
	if !ok {
		return
	}
	at := slices.Index(list.ids, id)
	next := slices.Clone(list.ids[at+1 : min(at+1+comingUp, len(list.ids))])
	if !slices.ContainsFunc(next[:min(soon, len(next))], func(id string) bool { return !s.ready(id) }) {
		return
	}
	s.spawn(func() { s.enqueue(next) })
}

func (s *Source) warm() {
	if s.throughWrapper() {
		s.warmLossless()
	}
	if !s.signedIn() {
		return
	}
	s.pfMu.Lock()
	now := s.clk.Now()
	due := now.Sub(s.warmed) >= warmEvery
	if due {
		s.warmed = now
	}
	s.pfMu.Unlock()
	if !due {
		return
	}
	// Starting amhelper costs a play its first tenth of a second.
	s.warmHelper()
	for _, u := range []string{"https://play.music.apple.com/", "https://play.itunes.apple.com/", "https://aod-ssl.itunes.apple.com/"} {
		s.spawn(func() {
			req, err := http.NewRequestWithContext(s.ctx, "HEAD", u, nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", userAgent)
			if res, err := s.client.Do(req); err == nil {
				res.Body.Close()
			}
		})
	}
}

// Songs on the page the listener opened are worked out before they pick
// one: the first couple of an album, a playlist, an artist's top songs or a
// search, paced to at most perMinute songs a minute, one at a time, so
// speculative warming stays gentle on Apple's Store/FPS endpoints.
const (
	firstFew    = 2
	perMinute   = 12
	queuedMost  = 10
	warmTimeout = 30 * time.Second
)

func (s *Source) ready(id string) bool {
	quality := s.wantedQuality()
	if quality == "" {
		quality = "high"
	}
	s.playbackMu.Lock()
	r := s.playbackR
	s.playbackMu.Unlock()
	req := playbackRequest(id, quality, true)
	req.Policy = s.currentPolicy()
	return r != nil && r.PreparedOrPreparing(req)
}

func (s *Source) prefetch(tracks []music.Track, r *run) {
	all := s.listed(tracks, r)
	wrapped := s.throughWrapper()
	if !wrapped && !s.signedIn() {
		return
	}
	if wrapped || s.signedIn() {
		s.prepareFirst(all)
	}
}

// A station's songs come ten at a time, and the app asks for the next ten
// as the last but one plays, then plays them. So they're all worked out as
// they come, in one go: the wrapper is asked nothing more until the next
// ten, half an hour on, and sleeps between. The app won't ask for the first
// of them ahead, as it does a page's next song, so worked out as it plays,
// it would wait for a wrapper woken from sleep.

// A station asked again after a while is most likely played anew, and the
// app's queue is then only what it gives.
const stationAnew = 2 * time.Hour

// stationSongs is the app given the station's next songs, which it plays after those it has.
func (s *Source) stationSongs(station string, tracks []music.Track) {
	s.pfMu.Lock()
	now := s.clk.Now()
	last, seen := s.stationAt.get(station)
	start := !seen || now.Sub(last) > stationAnew
	s.stationAt.set(station, now)
	s.stationAt.trim(runsMost)
	s.pfMu.Unlock()
	fresh := s.listed(tracks, &run{key: "station:" + station, start: start})
	if s.throughWrapper() || s.signedIn() {
		s.enqueue(fresh)
	}
}

func (s *Source) prepareFirst(all []string) {
	s.enqueue(all[:min(firstFew, len(all))])
}

func (s *Source) enqueue(songs []string) {
	var ids []string
	for _, id := range songs {
		if !s.ready(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	s.pfMu.Lock()
	defer s.pfMu.Unlock()
	// The songs asked for last come first; what's left of older ones waits behind.
	queue := slices.Clone(ids)
	for _, id := range s.queue {
		if !slices.Contains(ids, id) {
			queue = append(queue, id)
		}
	}
	s.queue = queue[:min(queuedMost, len(queue))]
	if !s.pumping {
		s.pumping = true
		s.spawn(s.pump)
	}
}

func (s *Source) pump() {
	for {
		s.pfMu.Lock()
		if len(s.queue) == 0 || s.ctx.Err() != nil {
			s.pumping = false
			s.pfMu.Unlock()
			return
		}
		id := s.queue[0]
		s.queue = s.queue[1:]
		s.pfMu.Unlock()
		if s.ready(id) {
			continue
		}
		for {
			s.pfMu.Lock()
			now := s.clk.Now()
			for len(s.startedAt) > 0 && now.Sub(s.startedAt[0]) >= time.Minute {
				s.startedAt = s.startedAt[1:]
			}
			if len(s.startedAt) < perMinute {
				s.pfMu.Unlock()
				break
			}
			wait := s.startedAt[0].Add(time.Minute).Sub(now)
			s.pfMu.Unlock()
			s.sleep(wait)
			if s.ctx.Err() != nil {
				break
			}
		}
		if s.ready(id) {
			continue
		}
		s.pfMu.Lock()
		s.startedAt = append(s.startedAt, s.clk.Now())
		s.pfMu.Unlock()
		quality := s.wantedQuality()
		if quality == "" {
			quality = "high"
		}
		if s.throughWrapper() || s.signedIn() {
			if r, err := s.playbackSession(); err == nil {
				req := playbackRequest(id, quality, true)
				req.Policy = s.currentPolicy()
				warmCtx, cancel := context.WithTimeout(s.ctx, warmTimeout)
				_ = r.Warm(warmCtx, req)
				cancel()
			}
		}
	}
}
