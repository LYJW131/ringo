package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
	"ringo/internal/video"
)

// fakeMotionDecoder is an in-memory ui.VideoDecoder of solid-colored frames,
// independent of host media frameworks so motion UI tests run deterministically
// everywhere.
type fakeMotionDecoder struct {
	failAfter int
	n         int
	once      sync.Once
	closed    chan struct{}
}

func newFakeMotionDecoder(failAfter int) *fakeMotionDecoder {
	return &fakeMotionDecoder{failAfter: failAfter, closed: make(chan struct{})}
}

func (d *fakeMotionDecoder) Next() (ui.VideoFrame, error) {
	if d.failAfter > 0 && d.n >= d.failAfter {
		return ui.VideoFrame{}, errors.New("decode failed")
	}
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	c := color.RGBA{R: uint8(40 + (d.n*23)%180), G: uint8(80 + (d.n*17)%140), B: 210, A: 255}
	for y := range 8 {
		for x := range 8 {
			img.SetRGBA(x, y, c)
		}
	}
	d.n++
	return ui.VideoFrame{Image: img, Duration: time.Second / 30}, nil
}

func (d *fakeMotionDecoder) Rewind() error {
	d.n = 0
	return nil
}

func (d *fakeMotionDecoder) Close() error {
	d.once.Do(func() { close(d.closed) })
	return nil
}

// openClip opens an in-memory video player on the main thread, counting how
// many times it's asked for.
func openClip(loads *atomic.Int32) func(context.Context, string, int, int, motionSize) (motionOpener, error) {
	return func(context.Context, string, int, int, motionSize) (motionOpener, error) {
		loads.Add(1)
		return func() (*ui.VideoPlayer, error) {
			return ui.NewVideoPlayer(newFakeMotionDecoder(0))
		}, nil
	}
}

// motionView is a cover of 200×200 with a video over it, once shown is set,
// and the number of videos asked for.
func motionView(a *app) (*ui.Tester, *ui.Signal[bool], *atomic.Int32) {
	var loads atomic.Int32
	a.motionArt().load = openClip(&loads)
	shown := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Show(shown.Get, func() {
			box := ui.Box().Style(style.Width(200), style.Height(200)).Label("cover")
			box.Children(func() {
				a.motionOver(box, movingVideo("https://example.test/hls/master.m3u8"), 200, 200, motionHead, 8)
			})
		})
	}, 400, 400)
	return tt, shown, &loads
}

// While the desktop asks for less motion, or the listener turned Animated
// Art off, no video is fetched and no player made: the cover stays still.
func TestMotionStillWhenAsked(t *testing.T) {
	if !video.Supported() {
		t.Skip("no decoder on this machine")
	}
	for _, c := range []struct {
		name   string
		off    bool
		reduce bool
	}{{"switched off", true, false}, {"less motion", false, true}} {
		a := newTestApp()
		posts(a)
		a.settings.AnimatedArt = !c.off
		tt, shown, loads := motionView(a)
		tt.SetPreferences(ui.Preferences{ReduceMotion: c.reduce})
		shown.Set(true)
		for range 3 {
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
		}
		if n := loads.Load(); n != 0 || len(a.motion.clips) != 0 {
			t.Errorf("%s: %d videos fetched, %d players", c.name, n, len(a.motion.clips))
		}
	}
	// And with neither, it plays muted and looping.
	a := newTestApp()
	ch := posts(a)
	tt, shown, loads := motionView(a)
	shown.Set(true)
	// Shown two frames running, it shows on.
	tt.Frame()
	tt.Advance(time.Second / 60)
	tt.Frame()
	runPost(t, ch)
	tt.Frame()
	cl := a.motion.clips["https://example.test/hls/master.m3u8|486x486"]
	if loads.Load() != 1 || cl == nil || cl.player == nil {
		t.Fatalf("on: %d fetched, clips %v", loads.Load(), a.motion.clips)
	}
	if !cl.player.Loop() || !cl.player.Muted() {
		t.Errorf("motion player loop=%v muted=%v, want both true", cl.player.Loop(), cl.player.Muted())
	}
	a.motion.close()
}

// An animated cover that stays visible in a reactive view keeps its player
// alive across sweeps and capacity checks, and releases it once hidden for
// motionKeep.
func TestMotionStaysAliveWhileVisible(t *testing.T) {
	if !video.Supported() {
		t.Skip("no decoder on this machine")
	}
	a := newTestApp()
	ch := posts(a)
	tt, shown, loads := motionView(a)
	a.motion.players = 1
	shown.Set(true)
	tt.Frame()
	tt.Advance(time.Second / 60)
	tt.Frame()
	runPost(t, ch)
	tt.Frame()

	key := motionKey("https://example.test/hls/master.m3u8", motionHead)
	cl := a.motion.clips[key]
	if loads.Load() != 1 || cl == nil || cl.player == nil {
		t.Fatalf("loaded %d, clip %+v", loads.Load(), cl)
	}
	// Long after motionKeep with no rebuilds, sweep must keep the visible player.
	later := cl.seen.Add(2 * motionKeep)
	a.motion.sweep(later)
	if a.motion.clips[key] != cl {
		t.Fatal("sweep dropped a cover that is still visible")
	}
	// Another non-prime cover must not evict it as stale either.
	if a.motion.room(later, false) {
		t.Fatal("room evicted a cover that is still visible")
	}
	// Hiding the cover starts the grace period, after which sweep drops it.
	shown.Set(false)
	tt.Frame()
	a.motion.sweep(cl.seen.Add(motionKeep))
	if _, ok := a.motion.clips[key]; ok {
		t.Fatal("sweep kept a cover after it left view")
	}
	a.motion.close()
}

// Losing window focus while remaining unhidden (for example when macOS Stage
// Manager shelves the window into its live thumbnail strip) must detach active
// animated covers so decoders pause immediately and release after motionKeep,
// then resume once the window becomes active again.
func TestMotionPausesWhenWindowInactive(t *testing.T) {
	if !video.Supported() {
		t.Skip("no decoder on this machine")
	}
	a := newTestApp()
	ch := posts(a)
	tt, shown, loads := motionView(a)
	shown.Set(true)
	tt.Frame()
	tt.Advance(time.Second / 60)
	tt.Frame()
	runPost(t, ch)
	tt.Frame()

	key := motionKey("https://example.test/hls/master.m3u8", motionHead)
	cl := a.motion.clips[key]
	if loads.Load() != 1 || cl == nil || cl.player == nil {
		t.Fatalf("loaded %d, clip %+v", loads.Load(), cl)
	}
	if !a.motion.isVisible(key) {
		t.Fatal("active window did not mark cover visible")
	}
	tt.SetWindowActive(false)
	tt.Frame()
	if a.motion.isVisible(key) {
		t.Fatal("inactive window kept animated cover visible")
	}
	a.motion.sweep(cl.seen.Add(motionKeep))
	if _, ok := a.motion.clips[key]; ok {
		t.Fatal("sweep kept animated cover decoder while window was inactive")
	}
	// Regaining focus resumes loading and playing the cover.
	tt.SetWindowActive(true)
	tt.Frame()
	tt.Advance(time.Second / 60)
	tt.Frame()
	runPost(t, ch)
	tt.Frame()
	if cl := a.motion.clips[key]; cl == nil || cl.player == nil {
		t.Fatalf("cover did not resume after regaining focus: %v", a.motion.clips)
	}
	a.motion.close()
}

// No more covers than motionPlayers decode at once: one more that shows
// waits with its still, until one of those stops showing and lets go of
// its player.
func TestMotionPlayers(t *testing.T) {
	if !video.Supported() {
		t.Skip("no decoder on this machine")
	}
	var loads atomic.Int32
	ch := make(chan func(), 16)
	m := &motionArt{clips: map[string]*motionClip{}, load: openClip(&loads), post: func(fn func()) { ch <- fn }, players: motionPlayers}
	defer m.close()
	now := time.Now()
	for i := range motionPlayers + 1 {
		glance(m, now, fmt.Sprint("https://example.test/", i), 400, 400, motionCard, true)
	}
	if busy := len(m.clips); busy != motionPlayers {
		t.Fatalf("%d covers loading at once", busy)
	}
	for range motionPlayers {
		runPost(t, ch)
	}
	// All but the first show on; the one left out asks again and takes its
	// place.
	later := now.Add(time.Second)
	for i := 1; i < motionPlayers; i++ {
		glance(m, later, fmt.Sprint("https://example.test/", i), 400, 400, motionCard, true)
	}
	glance(m, later, fmt.Sprint("https://example.test/", motionPlayers), 400, 400, motionCard, true)
	runPost(t, ch)
	if _, ok := m.clips["https://example.test/0|436x582"]; ok || len(m.clips) != motionPlayers {
		t.Errorf("clips %v", m.clips)
	}
	// Out of sight long enough, all let go.
	m.sweep(later.Add(motionKeep))
	if len(m.clips) != 0 {
		t.Errorf("kept %d", len(m.clips))
	}
}

// A page's head or Now Playing's cover takes a player from a row's cover
// that shows, where all are taken: with a page of songs moving, the cover
// the listener opened stayed still.
func TestMotionPrimeTakesAPlayer(t *testing.T) {
	if !video.Supported() {
		t.Skip("no decoder on this machine")
	}
	var loads atomic.Int32
	ch := make(chan func(), 16)
	m := &motionArt{clips: map[string]*motionClip{}, load: openClip(&loads), post: func(fn func()) { ch <- fn }, players: 2}
	defer m.close()
	now := time.Now()
	for i := range 2 {
		glance(m, now, fmt.Sprint("https://example.test/row", i), 80, 80, motionSquare, true)
	}
	runPost(t, ch)
	runPost(t, ch)
	// The rows show on, and another row finds no player free.
	later := now.Add(100 * time.Millisecond)
	for i := range 2 {
		glance(m, later, fmt.Sprint("https://example.test/row", i), 80, 80, motionSquare, true)
	}
	glance(m, later, "https://example.test/row2", 80, 80, motionSquare, true)
	if len(m.clips) != 2 {
		t.Fatalf("a third row took a player: %v", m.clips)
	}
	glance(m, later, "https://example.test/stage", 900, 900, motionStage, true)
	if _, ok := m.clips["https://example.test/stage|960x960"]; !ok || len(m.clips) != 2 {
		t.Errorf("Now Playing's cover found no player: %v", m.clips)
	}
	runPost(t, ch)
}

// Once the host media framework reports ErrUnsupported, motionArt stops
// attempting to fetch or open any further animated covers.
func TestMotionUnsupportedDisablesFutureLoads(t *testing.T) {
	var loads atomic.Int32
	ch := make(chan func(), 8)
	m := &motionArt{
		clips: map[string]*motionClip{},
		load: func(context.Context, string, int, int, motionSize) (motionOpener, error) {
			loads.Add(1)
			return nil, video.ErrUnsupported
		},
		post:    func(fn func()) { ch <- fn },
		players: 4,
	}
	defer m.close()
	now := time.Now()
	glance(m, now, "https://example.test/a", 400, 400, motionHead, true)
	runPost(t, ch)
	if !m.unsupported {
		t.Fatal("motionArt did not mark unsupported after video.ErrUnsupported")
	}
	glance(m, now.Add(time.Second), "https://example.test/b", 400, 400, motionHead, true)
	if loads.Load() != 1 {
		t.Errorf("fetched %d times after ErrUnsupported, want 1", loads.Load())
	}
}

// A player that hits an asynchronous decoding error after opening is closed
// and backed off until motionRetry, instead of retrying every frame.
func TestMotionAsyncErrorDropsPlayerAndBacksOff(t *testing.T) {
	var loads atomic.Int32
	ch := make(chan func(), 8)
	var dec *fakeMotionDecoder
	m := &motionArt{
		clips: map[string]*motionClip{},
		load: func(context.Context, string, int, int, motionSize) (motionOpener, error) {
			loads.Add(1)
			return func() (*ui.VideoPlayer, error) {
				dec = newFakeMotionDecoder(1)
				return ui.NewVideoPlayer(dec)
			}, nil
		},
		post:    func(fn func()) { ch <- fn },
		players: 4,
	}
	defer m.close()
	now := time.Now()
	glance(m, now, "https://example.test/a", 400, 400, motionHead, true)
	runPost(t, ch)
	p := glance(m, now.Add(time.Second/60), "https://example.test/a", 400, 400, motionHead, true)
	if p == nil {
		t.Fatal("expected player after load")
	}
	tt := ui.NewTester(func() {
		ui.Video(p).Style(style.Width(20), style.Height(20))
	}, 40, 40)
	deadline := time.Now().Add(5 * time.Second)
	for p.Err() == nil && time.Now().Before(deadline) {
		tt.Advance(50 * time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
	if p.Err() == nil {
		t.Fatal("player never reported its async decode error")
	}
	if got := glance(m, now.Add(time.Second), "https://example.test/a", 400, 400, motionHead, true); got != nil {
		t.Fatalf("expected nil after async decode error, got %v", got)
	}
	select {
	case <-dec.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("errored player decoder was never closed")
	}
	if loads.Load() != 1 {
		t.Errorf("fetched %d times during backoff, want 1", loads.Load())
	}
	// After motionRetry elapses, the cover may be retried.
	glance(m, now.Add(time.Second+motionRetry+time.Second), "https://example.test/a", 400, 400, motionHead, true)
	runPost(t, ch)
	if loads.Load() != 2 {
		t.Errorf("after motionRetry fetched %d times, want 2", loads.Load())
	}
}

// Stopping motionArt (such as hiding the window) cancels in-flight loads and
// closes active players without penalizing those covers when they return.
func TestMotionStopCancelsInFlightAndAllowsResume(t *testing.T) {
	started := make(chan struct{}, 2)
	canceled := make(chan struct{}, 2)
	ch := make(chan func(), 8)
	var loads atomic.Int32
	m := newMotionArt(func(fn func()) { ch <- fn })
	m.players = 4
	m.load = func(ctx context.Context, _ string, _, _ int, _ motionSize) (motionOpener, error) {
		n := loads.Add(1)
		if n == 1 {
			started <- struct{}{}
			<-ctx.Done()
			canceled <- struct{}{}
			return nil, ctx.Err()
		}
		return func() (*ui.VideoPlayer, error) {
			return ui.NewVideoPlayer(newFakeMotionDecoder(0))
		}, nil
	}
	defer m.close()

	now := time.Now()
	glance(m, now, "https://example.test/a", 400, 400, motionHead, true)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight load never started")
	}
	m.stop()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("stop() did not cancel in-flight load")
	}
	if len(m.clips) != 0 {
		t.Fatalf("clips after stop = %v, want empty", m.clips)
	}
	// Showing again immediately reloads without waiting for motionRetry.
	later := now.Add(50 * time.Millisecond)
	glance(m, later, "https://example.test/a", 400, 400, motionHead, true)
	runPost(t, ch)
	if p := glance(m, later.Add(time.Second/60), "https://example.test/a", 400, 400, motionHead, true); p == nil {
		t.Fatal("cover did not resume playing after stop()")
	}
}

// moverSource is a fakeSource whose covers move, as motion answers.
type moverSource struct {
	*fakeSource
	motion func(kind string, ids []string) (map[string]string, error)
}

func (s *moverSource) Motion(kind string, ids []string) (map[string]string, error) {
	return s.motion(kind, ids)
}

// moverApp is an app whose source answers that song 7's album moves, with
// the kinds and IDs it was asked about.
func moverApp() (*app, *[]string) {
	a := newTestApp()
	var asked []string
	var mu sync.Mutex
	a.library.src = &moverSource{fake(a), func(kind string, ids []string) (map[string]string, error) {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]string{}
		for _, id := range ids {
			asked = append(asked, kind+"|"+id)
			if kind == music.ItemSong && id == "7" {
				out[id] = "https://example.test/hls/polar.m3u8"
			}
		}
		return out, nil
	}}
	return a, &asked
}

// A song's cover that its page didn't say moves is asked about as it
// shows, once however many places show it and however often, and then
// plays in Now Playing: it stayed still there, its album's video never
// looked for.
func TestMotionAskedAsShown(t *testing.T) {
	if !video.Supported() {
		t.Skip("no decoder on this machine")
	}
	a, asked := moverApp()
	ch := posts(a)
	var loads atomic.Int32
	a.motionArt().load = openClip(&loads)
	a.pl.Cue([]music.Track{coveredSong(a)})
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	a.askLikes()
	// The source's answer, then the video it named.
	runPost(t, ch)
	for range 3 {
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
		a.askLikes()
	}
	for a.motion != nil && loading(a.motion) {
		runPost(t, ch)
	}
	if len(*asked) != 1 || (*asked)[0] != "song|7" {
		t.Errorf("asked %v", *asked)
	}
	key := "https://example.test/hls/polar.m3u8|" + fmt.Sprintf("%dx%d", stageMotion().w, stageMotion().h)
	if cl := a.motion.clips[key]; cl == nil || cl.player == nil {
		t.Errorf("Now Playing's cover doesn't move: %v", a.motion.clips)
	}
	a.motion.close()
}

// A song's cover moves where it shows large, in Now Playing, and stays
// still where it is small, in the player bar and the notch: it moved in
// those too, two windows building one player, which then stood still in
// both, and took players from the large ones.
func TestMotionOnlyLarge(t *testing.T) {
	if !video.Supported() {
		t.Skip("no decoder on this machine")
	}
	a := newTestApp()
	ch := posts(a)
	var loads atomic.Int32
	a.motionArt().load = openClip(&loads)
	tr := coveredSong(a)
	tr.Album.VideoURL = "https://example.test/hls/polar.m3u8"
	a.pl.Cue([]music.Track{tr})
	a.pl.Hold(0)
	// A display with a notch, which shows the song that plays beside it.
	a.settings.Notch, a.settings.NotchActivity = true, true
	n := &notch{a: a, real: true, w0: 185, h0: 32, winW: notchOpenW + 60, winH: 240}
	a.notch = n
	main := ui.NewTester(a.view, 1180, 780)
	side := ui.NewTester(n.view, n.winW, n.winH)
	for range 3 {
		main.Advance(100 * time.Millisecond)
		side.Advance(100 * time.Millisecond)
		main.Frame()
		side.Frame()
	}
	if loads.Load() != 0 {
		t.Fatalf("the bar or the notch fetched %d videos", loads.Load())
	}
	a.nowPlaying.Set(true)
	// It opens over a moment, its cover showing on as it does.
	for range 30 {
		main.Advance(time.Second / 60)
		main.Frame()
	}
	runPost(t, ch)
	main.Frame()
	key := fmt.Sprintf("%s|%dx%d", tr.Album.VideoURL, stageMotion().w, stageMotion().h)
	if cl := a.motion.clips[key]; cl == nil || cl.player == nil || len(a.motion.clips) != 1 {
		t.Errorf("Now Playing's cover: clips %v", a.motion.clips)
	}
	a.motion.close()
}

// A cover that says it shows for a frame now and then, as a row a list
// lays out past its edge does, never takes a player: those rows took
// them, and decoded out of sight, a frame or two a second.
func TestMotionNotForAGlimpse(t *testing.T) {
	var loads atomic.Int32
	ch := make(chan func(), 16)
	m := &motionArt{clips: map[string]*motionClip{}, load: openClip(&loads), post: func(fn func()) { ch <- fn }, players: 4}
	defer m.close()
	now := time.Now()
	for i := range 90 {
		at := now.Add(time.Duration(i) * time.Second / 30)
		// Off the list's edge, laid out once a second.
		if i%30 == 0 {
			if _, again := m.player(at, "https://example.test/past-the-edge", 400, 400, motionSquare, true); !again {
				t.Fatal("a cover seen once asks for no frame after")
			}
		}
		// In view, every frame.
		m.player(at, "https://example.test/in-view", 400, 400, motionSquare, true)
	}
	if _, ok := m.clips["https://example.test/past-the-edge|456x456"]; ok {
		t.Error("a cover past the list's edge took a player")
	}
	if _, ok := m.clips["https://example.test/in-view|456x456"]; !ok {
		t.Error("a cover in view took none")
	}
	if len(ch) > 0 {
		(<-ch)()
	}
}

// glance is m's player of a cover that showed a frame before now, as one
// does that shows on.
func glance(m *motionArt, now time.Time, url string, w, h int, size motionSize, shows bool) *ui.VideoPlayer {
	m.player(now.Add(-time.Second/60), url, w, h, size, shows)
	p, _ := m.player(now, url, w, h, size, shows)
	return p
}

// loading reports whether a cover's video is on its way.
func loading(m *motionArt) bool {
	for _, cl := range m.clips {
		if cl.loading {
			return true
		}
	}
	return false
}

// motionFrames saves what tt shows as the videos over its covers play: the
// stills before they come, then at 0, 0.5 and 1 second of them, the first
// as they start to fade in over the stills.
func motionFrames(t *testing.T, dir, name string, a *app, ch chan func(), tt *ui.Tester) {
	t.Helper()
	settled(tt)
	saveFrame(t, dir, name+"-still.png", tt.Image())
	for a.motion != nil && loading(a.motion) {
		runPost(t, ch)
	}
	tt.Frame()
	saveFrame(t, dir, name+"-0.0s.png", tt.Image())
	// A frame each 30th of a second, as the videos ask, with time for the
	// decoders, which run on the wall clock.
	for i := 1; i <= 30; i++ {
		tt.Advance(time.Second / 30)
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
		switch i {
		case 15:
			saveFrame(t, dir, name+"-0.5s.png", tt.Image())
		case 30:
			saveFrame(t, dir, name+"-1.0s.png", tt.Image())
		}
	}
}

// With MM_FRAMES set, saves an album's page and Home's picks as their
// covers move, using synthetic frames for each video.
func TestMotionFrames(t *testing.T) {
	dir := framesDir(t)
	var loads atomic.Int32

	a := albumApp()
	ch := posts(a)
	a.motionArt().load = openClip(&loads)
	a.albums["1440755169"].album.Album.VideoURL = "https://example.test/hls/album.m3u8"
	giveCover(a, "cover:1", coverImage(style.RGB(40, 90, 170), style.RGB(220, 120, 160)))
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	motionFrames(t, dir, "motion-album", a, ch, tt)
	a.motion.close()

	a = newTestApp()
	ch = posts(a)
	a.motionArt().load = openClip(&loads)
	a.account = &music.Account{ID: "1", Name: "Alex"}
	a.home = homePicks(a)
	// Every card of the picks tall and moving, as Apple's own with videos.
	for i := range a.home.Sections[0].Items {
		it := &a.home.Sections[0].Items[i]
		it.TallURL = fmt.Sprintf("tall:%d:{w}x{h}", i%5)
		it.TallVideoURL = fmt.Sprintf("https://example.test/hls/tall%d.m3u8", i)
	}
	tt = ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	motionFrames(t, dir, "motion-home", a, ch, tt)
	a.motion.close()

	// Now Playing, its cover moving as its page never said: the source is
	// asked, and answers before the videos load.
	a, _ = moverApp()
	ch = posts(a)
	a.motionArt().load = openClip(&loads)
	a.pl.Cue([]music.Track{coveredSong(a)})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt = ui.NewTester(func() { a.view(); a.askLikes() }, 1180, 780)
	tt.SetDark(true)
	settled(tt)
	runPost(t, ch)
	motionFrames(t, dir, "motion-nowplaying", a, ch, tt)
	a.motion.close()
}
