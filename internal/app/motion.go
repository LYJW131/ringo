package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
	"ringo/internal/video"
)

// Animated Art: the covers Apple Music has moving, played without sound and
// over and over wherever their still shows large: an album's or a
// playlist's at the head of its page and on its cards, a song's album's in
// Now Playing, an artist's across the head of their page, and Home's picks
// on their cards three to four. Small ones, in rows, bars, the sidebar and
// the notch, stay still: there they would only flicker, and take players
// from the large ones. The still shows first, and the video fades in over
// it once it has a frame.
// Most of what the source answers doesn't say which covers move, so those
// that show are asked about, a frame's at a time, once each (motionKnown).

// motionSize is the biggest variant fetched for a place, in pixels.
// motionLeast is the fewest pixels across a cover is asked for at, to move:
// a card's, some 200 points.
const motionLeast = 400

// prime marks the places a cover is the most of: one of them that shows
// takes a player from a smaller cover that shows, where all are taken.
type motionSize struct {
	w, h  int
	prime bool
}

var (
	// motionSquare is a card's cover, some 200 points across: Apple's 456
	// square is as sharp as that is on a Retina display.
	motionSquare = motionSize{456, 456, false}
	motionCard   = motionSize{436, 582, false}
	motionHead   = motionSize{486, 486, true}
	// motionArtist is an artist's head, as large as Music plays it: MyGo's
	// native ui/video hands decoding to the system media framework.
	motionArtist = motionSize{1920, 1080, true}
	// motionStage is the cover of Now Playing, some 450 points across, as
	// sharp as that is on a Retina display.
	motionStage = motionSize{960, 960, true}
)

// artistMotion is the biggest variant fetched for the head of an artist's
// page on this machine.
func artistMotion() motionSize { return motionArtist }

// stageMotion is the biggest variant fetched for the cover of Now Playing
// on this machine.
func stageMotion() motionSize { return motionStage }

// motionFade is how an animated cover fades in over its still once its first
// frame is ready: a plain one-way fade, without scaling or blur.
var motionFade = ui.Animation{Duration: 480 * time.Millisecond}

// motionPlayers is how many system video players stay open at once: enough to
// keep a hero cover and visible shelf cards moving without spawning a dozen
// concurrent hardware decoders and Metal command queues.
const (
	motionPlayers    = 4
	motionPlayersMac = 4
)

// motionMost is how many covers decode at once on this machine.
func motionMost() int {
	if runtime.GOOS == "darwin" {
		return motionPlayersMac
	}
	return motionPlayers
}

// motionKeep is how long a cover out of sight keeps its player, to play on
// at once as it comes back; then it lets go of it and its memory.
const motionKeep = 5 * time.Second

// motionStale is how long since a cover last showed before another may
// take its player: a cover that shows is built every frame it plays.
const motionStale = 250 * time.Millisecond

// motionRetry is how long a cover whose video didn't load shows its still
// before it's tried again: what failed may have been the network.
const motionRetry = time.Minute

// motionCacheBytes is how much the videos fetched may take on disk.
const motionCacheBytes = 200 << 20

// motionClip is a cover's video, for a place of a size.
type motionClip struct {
	player  *ui.VideoPlayer
	loading bool
	failed  bool
	prime   bool // of a prime place (motionSize)
	seen    time.Time
	cancel  context.CancelFunc
}

// motionOpener opens a fetched cover video on the main thread so MyGo's
// VideoPlayer signal graph is never mutated from a background goroutine.
type motionOpener func() (*ui.VideoPlayer, error)

// motionArt keeps the covers' players, and starts them as they show. Its
// methods run on the main thread.
type motionArt struct {
	clips map[string]*motionClip
	// load fetches a cover's video on a goroutine and returns an opener that
	// constructs the VideoPlayer on the main thread; post runs completion on
	// the main thread and bumps motionRev.
	load func(ctx context.Context, url string, w, h int, size motionSize) (motionOpener, error)
	post func(func())
	// onEvict is called on the main thread when a loaded player is evicted so
	// mounted covers drop references to closed players.
	onEvict func()
	// later runs a function on the main thread after a while, without
	// redrawing, to let go of what stopped showing; nil leaves that to the
	// next cover asked for.
	later    func(time.Duration, func())
	sweeping bool
	// players is how many decode at once, if not motionMost: for tests.
	players int
	// sighted is when each cover last said it shows, by its clip's key.
	sighted map[string]time.Time
	// visible counts mounted covers currently showing each clip key so
	// reactive views keep their players alive without per-frame rebuilds.
	visible map[string]int
	// unsupported is set once the system media framework reports ErrUnsupported.
	unsupported bool
	// closed is set by close() during shutdown so no further loads start.
	closed bool
	ctx    context.Context
	cancel context.CancelFunc
	loads  sync.WaitGroup
}

func newMotionArt(post func(func())) *motionArt {
	ctx, cancel := context.WithCancel(context.Background())
	return &motionArt{
		clips:  map[string]*motionClip{},
		load:   loadMotion,
		post:   post,
		ctx:    ctx,
		cancel: cancel,
	}
}

func (m *motionArt) baseCtx() context.Context {
	if m.ctx == nil {
		m.ctx, m.cancel = context.WithCancel(context.Background())
	}
	return m.ctx
}

var motionCache = sync.OnceValue(func() *video.Cache {
	dir, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		return nil
	}
	c := video.NewCache(filepath.Join(dir, "motion"), motionCacheBytes)
	go c.Trim()
	return c
})

var motionHTTP = sync.OnceValue(func() *http.Client {
	return video.NewHTTPClient()
})

// loadMotion fetches the variant of a cover's video for w×h pixels, from
// the cache if it's there, and opens it with MyGo's native ui/video player.
// The cache keeps it by the variant, which places of other sizes may pick
// too; the master playlist that says which is a few kilobytes.
func loadMotion(ctx context.Context, url string, w, h int, size motionSize) (motionOpener, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	client := motionHTTP()
	v, err := video.ChooseHTTP(ctx, client, music.Agent, url, w, h, size.w, size.h)
	if err != nil {
		return nil, err
	}
	cache := motionCache()
	if cache == nil {
		var buf bytes.Buffer
		if _, err := video.DownloadVariant(ctx, client, music.Agent, v, &buf, video.DefaultMaxFileBytes); err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data := buf.Bytes()
		return func() (*ui.VideoPlayer, error) { return video.OpenData(data) }, nil
	}
	path, ok := cache.GetPath(v.URI)
	if !ok {
		path, err = cache.PutStream(v.URI, func(dst io.Writer) error {
			_, err := video.DownloadVariant(ctx, client, music.Agent, v, dst, video.DefaultMaxFileBytes)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return func() (*ui.VideoPlayer, error) { return video.OpenFile(path) }, nil
}

// motionOn reports whether covers move: the listener wants them to, the
// desktop doesn't ask for less motion, and this machine can decode them.
func (a *app) motionOn() bool {
	c := ui.Current()
	return a.settings.AnimatedArt && !c.Preferences().ReduceMotion && video.Supported() && (a.motion == nil || !a.motion.unsupported)
}

func (a *app) motionArt() *motionArt {
	if a.motion == nil {
		a.motion = newMotionArt(func(fn func()) {
			a.post(func() {
				fn()
				a.bumpMotion()
			})
		})
		a.motion.onEvict = func() {
			if a.uiCtx != nil {
				if c := a.uiCtx.Load(); c != nil {
					c.Post(a.bumpMotion)
					return
				}
			}
		}
		if a.postFn == nil {
			a.motion.later = func(d time.Duration, fn func()) {
				time.AfterFunc(d, func() { mygo.RunOnMain(fn) })
			}
		}
	}
	return a.motion
}

// motionOver plays the cover of mv moving over the still that el shows,
// w×h, its corners rounded by radius, once it has a frame, and only while
// el shows. Nothing is fetched or decoded while covers don't move.
func (a *app) motionOver(el ui.Element, mv moving, w, h float32, size motionSize, radius float32, focus ...float32) {
	a.motionOverDynamic(el, func() moving { return mv }, w, h, size, radius, focus...)
}

// motionOverDynamic is motionOver whose cover target comes from mvFn.
func (a *app) motionOverDynamic(el ui.Element, mvFn func() moving, w, h float32, size motionSize, radius float32, focus ...float32) {
	c := ui.Current()
	inView := el.InView(ui.InViewOptions{})
	hidden := c.WindowHidden()
	active := c.WindowActive()
	playerSig := ui.NewSignal[*ui.VideoPlayer](nil)
	recheck := ui.NewSignal(0)
	var cancelRecheck func()
	activeKey := ""
	updateVisible := func(nextKey string, now time.Time) {
		if nextKey == activeKey {
			return
		}
		a.motionArt().setVisible(activeKey, nextKey, now)
		activeKey = nextKey
	}

	type motionInput struct {
		mv      moving
		shows   bool
		hidden  bool
		active  bool
		on      bool
		rev     int
		recheck int
	}
	ui.Watch(func() motionInput {
		a.settingsRev.Get()
		return motionInput{
			mv:      mvFn(),
			shows:   inView.Get(),
			hidden:  hidden.Get(),
			active:  active.Get(),
			on:      a.motionOn(),
			rev:     a.motionRev.Get(),
			recheck: recheck.Get(),
		}
	}, func(in, _ motionInput) {
		if cancelRecheck != nil {
			cancelRecheck()
			cancelRecheck = nil
		}
		now := c.Now()
		var p *ui.VideoPlayer
		nextKey := ""
		// Pause animated covers when the window is hidden or unfocused (for
		// example, shelved into macOS Stage Manager's live thumbnail strip or
		// peeking behind another app): detaching VideoPlayer pauses AVPlayer
		// immediately, and sweep releases the decoders after motionKeep.
		shows := in.shows && !in.hidden && in.active
		if in.on && !in.hidden && in.active {
			if url := a.movingURL(in.mv); url != "" {
				var again bool
				// Sharp on a Retina display: twice the place, as far as size goes.
				p, again = a.motionArt().player(now, url, int(w*2), int(h*2), size, shows)
				if shows && !again {
					nextKey = motionKey(url, size)
				}
				if again {
					// Seen once: check again on the next frame to confirm it stays in view.
					cancelRecheck = c.After(16*time.Millisecond, func() {
						cancelRecheck = nil
						bump(recheck)
					})
				}
			}
		}
		updateVisible(nextKey, now)
		playerSig.Set(p)
	})
	ui.OnCleanup(func() {
		if cancelRecheck != nil {
			cancelRecheck()
			cancelRecheck = nil
		}
		if activeKey != "" {
			updateVisible("", c.Now())
		}
	})

	ui.DynamicOn(playerSig.Get, func(p *ui.VideoPlayer) {
		if p == nil {
			return
		}
		ui.Show(func() bool { return p.Err() == nil }, func() {
			in := ui.AnimateTo(func() float32 {
				if p.Ready() {
					return 1
				}
				return 0
			}, motionFade)
			// Build ui.Video even before Ready() so MyGo's system engine un-holds the
			// player, binds window wakeup, and decodes its first frame while staying
			// transparent until Ready() turns true.
			v := ui.Video(p).Fit(ui.Cover)
			if len(focus) == 2 {
				v.ObjectPosition(focus[0], focus[1])
			}
			v.Key("motion").Style(
				s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
				s.Radius(radius),
				ui.LiveOpacity(in),
			)
		})
	})
}

func motionKey(url string, size motionSize) string {
	return fmt.Sprintf("%s|%dx%d", url, size.w, size.h)
}

func (m *motionArt) isVisible(key string) bool {
	return m.visible[key] > 0
}

// setVisible updates active visibility refcounts for a mounted cover. When the
// last visible cover using a clip leaves view or unmounts, its grace period
// begins from now.
func (m *motionArt) setVisible(prevKey, nextKey string, now time.Time) {
	if prevKey == nextKey {
		return
	}
	if prevKey != "" {
		if n := m.visible[prevKey] - 1; n > 0 {
			m.visible[prevKey] = n
		} else {
			delete(m.visible, prevKey)
			if cl := m.clips[prevKey]; cl != nil {
				cl.seen = now
				m.sweepLater()
			}
		}
	}
	if nextKey != "" {
		if m.visible == nil {
			m.visible = map[string]int{}
		}
		m.visible[nextKey]++
		if cl := m.clips[nextKey]; cl != nil {
			cl.seen = now
		}
	}
}

// player is the player of the video at url for a place of w×h pixels, nil
// until it opens. Only a cover that shows is played, or takes a player of
// those that stopped showing; and one shows only when two frames running
// say so (motionStale apart at most): a list lays out a few rows past its
// edge now and then, which say they show for a frame, and took players and
// decoded there, out of sight. again says a frame should follow soon, to
// see whether a cover seen once shows on.
func (m *motionArt) player(now time.Time, url string, w, h int, size motionSize, shows bool) (p *ui.VideoPlayer, again bool) {
	if m.closed || m.unsupported {
		return nil, false
	}
	key := motionKey(url, size)
	if shows {
		last, seen := m.sighted[key]
		if m.sighted == nil {
			m.sighted = map[string]time.Time{}
		}
		m.sighted[key] = now
		if !m.isVisible(key) && (!seen || now.Sub(last) > motionStale) {
			shows, again = false, true
		}
	}
	cl := m.clips[key]
	if cl != nil && cl.failed && now.Sub(cl.seen) >= motionRetry {
		delete(m.clips, key)
		cl = nil
	}
	if cl != nil && cl.player != nil && cl.player.Err() != nil {
		err := cl.player.Err()
		cl.player.Close()
		cl.player = nil
		if errors.Is(err, video.ErrUnsupported) {
			m.unsupported = true
		}
		cl.failed = true
		cl.seen = now
		return nil, false
	}
	switch {
	case cl != nil && cl.failed:
		return nil, false
	case !shows:
		return nil, again
	case cl == nil:
		if !m.room(now, size.prime) {
			return nil, false
		}
		clipCtx, clipCancel := context.WithCancel(m.baseCtx())
		cl = &motionClip{loading: true, prime: size.prime, cancel: clipCancel}
		m.clips[key] = cl
		m.loads.Add(1)
		go func() {
			open, err := m.load(clipCtx, url, min(w, size.w), min(h, size.h), size)
			canceled := clipCtx.Err() != nil
			clipCancel()
			m.loads.Done()
			if canceled {
				return
			}
			m.post(func() {
				cl.loading = false
				cl.cancel = nil
				if m.closed || m.clips[key] != cl {
					return
				}
				var p *ui.VideoPlayer
				if err == nil && open != nil {
					p, err = open()
				}
				if errors.Is(err, video.ErrUnsupported) {
					m.unsupported = true
					cl.failed = true
					return
				}
				if err != nil {
					if errors.Is(err, context.Canceled) {
						delete(m.clips, key)
						return
					}
					// A cover that doesn't play shows its still, and isn't
					// tried again for motionRetry.
					cl.failed = true
					return
				}
				if p == nil {
					cl.failed = true
					return
				}
				p.SetLoop(true).SetMuted(true)
				cl.player = p
				m.sweepLater()
			})
		}()
	}
	cl.seen = now
	m.sweepLater()
	return cl.player, false
}

// room makes room for another player, letting go of the one that showed
// longest ago if as many as can decode at once have one. While all of
// those show, a prime place takes the player of a smaller cover that
// does, and another finds none free.
func (m *motionArt) room(now time.Time, prime bool) bool {
	busy := 0
	var oldest, minor string
	for key, cl := range m.clips {
		if cl.player == nil && !cl.loading {
			continue
		}
		busy++
		if !m.isVisible(key) && now.Sub(cl.seen) >= motionStale && (oldest == "" || cl.seen.Before(m.clips[oldest].seen)) {
			oldest = key
		}
		if !cl.prime && !cl.loading && (minor == "" || cl.seen.Before(m.clips[minor].seen)) {
			minor = key
		}
	}
	if busy < m.most() {
		return true
	}
	switch {
	case oldest != "":
		m.drop(oldest)
	case prime && minor != "":
		// That cover shows its still, and finds no player free until one
		// stops showing.
		m.drop(minor)
		if m.onEvict != nil {
			m.onEvict()
		}
	default:
		return false
	}
	return true
}

// most is how many covers decode at once.
func (m *motionArt) most() int {
	if m.players > 0 {
		return m.players
	}
	return motionMost()
}

// drop lets go of a cover's player, and of its decoder and memory.
func (m *motionArt) drop(key string) {
	if cl := m.clips[key]; cl != nil {
		if cl.cancel != nil {
			cl.cancel()
			cl.cancel = nil
		}
		if cl.player != nil {
			cl.player.Close()
		}
	}
	delete(m.clips, key)
}

// sweep lets go of the covers that haven't shown for motionKeep, and drops
// players that hit an asynchronous decoding error; those that failed stay, so
// as not to be tried again before motionRetry.
func (m *motionArt) sweep(now time.Time) {
	for key, cl := range m.clips {
		switch {
		case cl.player != nil && cl.player.Err() != nil:
			err := cl.player.Err()
			cl.player.Close()
			cl.player = nil
			if errors.Is(err, video.ErrUnsupported) {
				m.unsupported = true
			}
			cl.failed = true
			cl.seen = now
		case !cl.failed && !cl.loading && !m.isVisible(key) && now.Sub(cl.seen) >= motionKeep:
			m.drop(key)
		}
	}
	for key, at := range m.sighted {
		if !m.isVisible(key) && now.Sub(at) >= motionKeep {
			delete(m.sighted, key)
		}
	}
}

// sweepLater sweeps once covers have had time to stop showing, and again
// while any has a player.
func (m *motionArt) sweepLater() {
	if m.sweeping || m.later == nil || m.closed {
		return
	}
	m.sweeping = true
	m.later(motionKeep, func() {
		m.sweeping = false
		if m.closed {
			return
		}
		m.sweep(time.Now())
		for _, cl := range m.clips {
			if cl.player != nil || cl.loading {
				m.sweepLater()
				return
			}
		}
	})
}

// stop lets go of every cover's player and cancels in-flight loads, while
// keeping motionArt usable when covers show again (for example after hiding
// the window or toggling Animated Art off and back on).
func (m *motionArt) stop() {
	if m == nil || m.closed {
		return
	}
	if m.cancel != nil {
		m.cancel()
		m.ctx, m.cancel = context.WithCancel(context.Background())
	}
	for key, cl := range m.clips {
		if !cl.failed {
			m.drop(key)
		}
	}
	clear(m.sighted)
}

// close stops all active players and waits for in-flight loads to finish so
// nothing writes into the cache directory during shutdown.
func (m *motionArt) close() {
	if m == nil || m.closed {
		return
	}
	m.closed = true
	if m.cancel != nil {
		m.cancel()
	}
	m.loads.Wait()
	for key := range m.clips {
		m.drop(key)
	}
	clear(m.sighted)
	clear(m.visible)
}
