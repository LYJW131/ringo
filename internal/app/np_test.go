package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ringo/internal/lyrics"
	"ringo/internal/music"
)

// Now Playing closes as one layer, covering the page and the sidebar alike on
// its way out, and is gone once it has.
func TestNowPlayingClosesAsOneLayer(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "宝船", "DOUDOU")})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetDark(false)
	a.nowPlaying.Set(true)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("Wall") {
		t.Fatal("now playing did not open")
	}
	// Mid-way out, it still covers the page and the sidebar alike.
	a.nowPlaying.Set(false)
	tt.Advance(44 * time.Millisecond)
	img := tt.Image()
	sx, sy := img.Bounds().Dx(), img.Bounds().Dy()
	dark := func(x, y float32) bool {
		r, g, b, _ := img.At(int(x*float32(sx)/1200), int(y*float32(sy)/800)).RGBA()
		return (r+g+b)/3 < 0x9000
	}
	if !dark(900, 400) || !dark(100, 400) {
		t.Errorf("page %v, sidebar %v: the closing layer should cover both", dark(900, 400), dark(100, 400))
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if tt.HasText("Wall") {
		t.Error("now playing still shows after closing")
	}
}

// A click on a song of the queue plays it, the songs before it staying listed.
func TestQueueStaysAsATrackIsPlayed(t *testing.T) {
	a := newTestApp()
	var tracks []music.Track
	for i := range 12 {
		tracks = append(tracks, song(fmt.Sprint(i+1), fmt.Sprintf("歌%02d", i)))
	}
	a.pl.Cue(tracks)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("歌05"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌05" {
		t.Fatalf("playing %q, want 歌05", got)
	}
	// The tracks before it are still listed, as they were.
	for _, s := range []string{"歌01", "歌04", "歌06", "歌09"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q in %q", s, tt.Texts())
		}
	}
}

// The app chooses Now Playing's pane before it makes the player: it
// crashed on start when the choice asked the player what played.
func TestLyricsPaneBeforePlayer(t *testing.T) {
	a := &app{settings: settings{LyricsStage: true}}
	if pane := a.lyricsPaneChosen(); pane != paneStage {
		t.Errorf("pane %d", pane)
	}
}

// Previous plays the song before, however far this one has played: a few
// seconds in, it went back to this one's start, and took a second click.
func TestPrevGoesBackASong(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一"), song("2", "二")})
	a.pl.SetLyrics(nil)
	a.pl.Hold(30 * time.Second)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("Previous"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if id := a.pl.Current().ID; id != "2" {
		t.Errorf("playing %s, want the one before, 2", id)
	}
}

// Now Playing holds still as the quality's badge goes, while the next song
// loads, and comes back: the row of times grew with it, moving the column.
func TestNowPlayingHoldsStillWithoutBadge(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	var at []float32
	for _, st := range []*music.Stream{{Quality: "lossless"}, nil} {
		a.pl.SetStream(st)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		r, ok := tt.Find("Album Cover")
		if !ok {
			t.Fatal("no cover")
		}
		at = append(at, r.Y)
	}
	if at[0] != at[1] {
		t.Errorf("the cover moved from %v to %v as the badge went", at[0], at[1])
	}
}

// ⌘ and a number choose Now Playing's tab in that place.
func TestCmdNumberChoosesTab(t *testing.T) {
	for _, c := range []struct {
		track music.Track
		keys  []int // from 1, 0 for the last tab
		panes []int
	}{
		{song("1", "宝船"), []int{4, 2, 1}, []int{paneWall, paneStage, paneLyrics}},
	} {
		a := newTestApp()
		a.pl.Cue([]music.Track{c.track})
		a.pl.SetLyrics(nil)
		a.nowPlaying.Set(true)
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		for i, n := range c.keys {
			if n == 0 {
				n = len(a.npTabs())
			}
			tt.Key(ui.Cmd, ui.Key1+ui.Key(n-1))
			tt.Frame()
			if a.npPane.Peek() != c.panes[i] {
				t.Errorf("%s: ⌘%d chose pane %d, want %d", c.track.Name, n, a.npPane.Peek(), c.panes[i])
			}
		}
	}
}

// Now Playing's tabs stay where they are going from one pane to another:
// the lyrics and the queue had them over the pane, and the stage and the
// wall at the top on the right.
func TestNowPlayingTabsStayPut(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	settle := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()
	first, ok := tt.Find("Lyrics")
	if !ok {
		t.Fatal("no Lyrics tab")
	}
	for _, tab := range []string{"Stage", "Up Next", "Wall", "Lyrics"} {
		tt.Click(tab)
		settle()
		if a.npPane.Peek() == paneLyrics && tab != "Lyrics" {
			t.Fatalf("%s was not chosen", tab)
		}
		if r, _ := tt.Find("Lyrics"); r.X != first.X || r.Y != first.Y {
			t.Errorf("on %s the Lyrics tab is at %v,%v, was at %v,%v", tab, r.X, r.Y, first.X, first.Y)
		}
	}
}

// pullNowPlaying opens Now Playing on the queue and pulls it down from the
// gap between the cover and the queue, by dy over steps moves 16 ms apart,
// and lets go after rest: the pointer still for that long, it throws
// nothing.
func pullNowPlaying(t *testing.T, dy float32, steps int, rest time.Duration) (*app, *ui.Tester) {
	t.Helper()
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "宝船", "DOUDOU")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	x, y := float32(450), float32(300)
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	for i := 1; i <= steps; i++ {
		tt.MoveTo(ui.Point{X: x, Y: y + dy*float32(i)/float32(steps)})
		tt.Frame()
	}
	if rest > 0 {
		tt.Advance(rest)
	}
	tt.Release(ui.Point{X: x, Y: y + dy})
	tt.Frame()
	tt.Advance(time.Second)
	return a, tt
}

// Pulled down far and let go, Now Playing closes.
func TestPullNowPlayingDownCloses(t *testing.T) {
	a, tt := pullNowPlaying(t, 320, 12, 300*time.Millisecond)
	if a.nowPlaying.Peek() || tt.HasText("Wall") {
		t.Error("still open after a long pull")
	}
}

// A short, slow pull springs back, Now Playing still open and at rest.
func TestShortPullSpringsBack(t *testing.T) {
	a, tt := pullNowPlaying(t, 60, 6, 300*time.Millisecond)
	if !a.nowPlaying.Peek() || !tt.HasText("Wall") {
		t.Fatal("closed after a short pull")
	}
	if a.npShift != 0 || a.npPull != 0 {
		t.Errorf("not back in place: shift %v, pull %v", a.npShift, a.npPull)
	}
}

// A flick down closes Now Playing, though it went only a little way.
func TestFlickNowPlayingDownCloses(t *testing.T) {
	a, _ := pullNowPlaying(t, 80, 3, 0)
	if a.nowPlaying.Peek() {
		t.Error("still open after a flick")
	}
}

// The bar's cover shows in every frame as Now Playing shrinks back into
// it: in the frame its cover got there, Now Playing was gone and the bar
// still hid its own, which blinked.
func TestClosingCoverLandsWithoutABlink(t *testing.T) {
	a := newTestApp()
	a.settings.GrowFromCover = true
	a.pl.Cue(framesTracks(a))
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Advance(time.Second)
	a.nowPlaying.Set(false)
	tt.Frame()
	// A millisecond at a time, to look at every frame.
	for i := range 1500 {
		tt.Advance(time.Millisecond)
		if a.npT > 0.05 {
			continue // not near the bar yet
		}
		img := tt.Image()
		sc := float32(img.Bounds().Dx()) / 1180
		at := a.npFromRect(1180, 780)
		// The cover is colored, where the bar is gray, light or dark.
		r, g, b, _ := img.At(int((at.X+at.W/2)*sc), int((at.Y+at.H/2)*sc)).RGBA()
		if max(r, g, b)-min(r, g, b) < 0x2000 {
			t.Fatalf("at %d ms: no cover where the bar's is", i)
		}
	}
}

// Now Playing slides up from below the window as it opens, as it is,
// rather than fading in, unless it grows out of the bar's cover, which
// leaves the top of the window alone at first.
func TestNowPlayingSlidesUpUnlessItGrows(t *testing.T) {
	// opening is the window's top right and bottom right corners, before and
	// a little way into opening, and how far below its place the queue's
	// title is then.
	opening := func(grow bool) (before, during [2][3]uint32, below float32) {
		a := newTestApp()
		a.settings.GrowFromCover = grow
		a.pl.Cue([]music.Track{song("1", "宝船", "DOUDOU")})
		a.pl.SetLyrics(nil)
		a.npPane.Set(paneQueue)
		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetDark(false)
		tt.Frame()
		at := func() (px [2][3]uint32) {
			img := tt.Image()
			sc := float32(img.Bounds().Dx()) / 1200
			for i, y := range []float32{60, 780} {
				r, g, b, _ := img.At(int(1100*sc), int(y*sc)).RGBA()
				px[i] = [3]uint32{r, g, b}
			}
			return px
		}
		before = at()
		a.nowPlaying.Set(true)
		tt.Frame()
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
		during = at()
		mid, _ := tt.Find("Wall")
		tt.Advance(time.Second)
		tt.Frame()
		rest, ok := tt.Find("Wall")
		if !ok {
			t.Fatal("now playing did not open")
		}
		return before, during, mid.Y - rest.Y
	}
	if before, during, _ := opening(true); before[0] != during[0] {
		t.Fatalf("growing, the top right changed at once: %v to %v", before[0], during[0])
	}
	before, during, below := opening(false)
	// Its backdrop is dark, where the bar under it is light: half faded
	// in, it would be between the two.
	light := func(px [3]uint32) uint32 { return (px[0] + px[1] + px[2]) / 3 }
	if light(during[1]) > light(before[1])/2 {
		t.Errorf("sliding, the bottom right went from %v to only %v: not covered, or not yet all there", before[1], during[1])
	}
	if below < 100 {
		t.Errorf("sliding, the queue was only %v below its place", below)
	}
}

// In a window taller than wide, the lyrics start under the tabs, the line
// sung a third of the way down: they started level with the cover, which
// sits ever lower in the middle of its column as the window grows taller,
// leaving the top of the window empty and the lines before cut off.
func TestLyricsFillATallWindow(t *testing.T) {
	var lines []lyrics.Line
	for i := range 30 {
		at := time.Duration(i) * 5 * time.Second
		lines = append(lines, lyrics.Line{At: at, End: at + 5*time.Second, Text: fmt.Sprintf("第%02d句", i)})
	}
	for _, size := range [][2]int{{1200, 800}, {750, 1330}, {600, 1400}} {
		a := newTestApp()
		a.pl.Cue([]music.Track{song("1", "改变", "与非门")})
		a.pl.SetLyrics(lines)
		a.pl.Hold(77 * time.Second) // 第15句
		a.nowPlaying.Set(true)
		w, h := size[0], size[1]
		tt := ui.NewTester(a.view, float32(w), float32(h))
		settled(tt)
		settled(tt)
		tab, ok := tt.Find("Lyrics")
		if !ok {
			t.Fatal("no Lyrics tab")
		}
		lit, ok := tt.Find("第15句")
		if !ok {
			t.Fatalf("%dx%d: the line sung isn't shown", w, h)
		}
		cover, _ := tt.Find("Album Cover")
		// The pane starts level with the cover where the cover fills its
		// column's height, and right under the tabs where it can't.
		top := max(cover.Y, tab.Y+tab.H+8)
		if h > w {
			top = tab.Y + tab.H + 8
		}
		if want := top + (float32(h)-top)*0.3; lit.Y > want+60 {
			t.Errorf("%dx%d: the line sung is at %v, want about %v, a third of the way down the lyrics", w, h, lit.Y, want)
		}
	}
}

// The badge of what plays says Hi-Res Lossless past 48 kHz and Lossless up
// to it, and Dolby Atmos of either stereo version of a song's Dolby Atmos
// mix, in Now Playing and the player bar; the other AAC, High Efficiency's
// too, has none.
func TestQualityBadgeByRate(t *testing.T) {
	for _, c := range []struct {
		st   *music.Stream
		want string
	}{
		{&music.Stream{Quality: "lossless", SampleRate: 96000, BitDepth: 24}, "Hi-Res Lossless"},
		{&music.Stream{Quality: "lossless", SampleRate: 48000, BitDepth: 24}, "Lossless"},
		{&music.Stream{Quality: "lossless"}, "Lossless"},
		{&music.Stream{Quality: "hires", SampleRate: 44100, BitDepth: 16}, "Lossless"},
		{&music.Stream{Quality: "hires", SampleRate: 192000, BitDepth: 24}, "Hi-Res Lossless"},
		{&music.Stream{Quality: "high", Type: "m4a"}, ""},
		{&music.Stream{Quality: "efficient", Type: "m4a", BitRate: 64000}, ""},
		{&music.Stream{Quality: "atmos-binaural", BitRate: 256000}, "Dolby Atmos"},
		{&music.Stream{Quality: "atmos-downmix", BitRate: 256000}, "Dolby Atmos"},
	} {
		for _, np := range []bool{false, true} {
			a := newTestApp()
			a.pl.Cue([]music.Track{song("1", "一")})
			a.pl.SetStream(c.st)
			a.nowPlaying.Set(np)
			tt := ui.NewTester(a.view, 1200, 800)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			for _, label := range []string{"Hi-Res Lossless", "Lossless", "Dolby Atmos"} {
				if _, ok := tt.Find(label); ok != (label == c.want) {
					t.Errorf("%+v, Now Playing %v: %q shows %v", c.st, np, label, ok)
				}
			}
		}
	}
	if got := streamSpec(&music.Stream{Quality: "lossless", SampleRate: 88200, BitDepth: 24}); got != "24-bit/88.2 kHz ALAC" {
		t.Errorf("spec %q", got)
	}
	if got := streamSpec(&music.Stream{Quality: "atmos-binaural", BitRate: 256000}); got != "Binaural rendering · AAC · 256 kbps" {
		t.Errorf("spec %q", got)
	}
	if got := streamSpec(&music.Stream{Quality: "atmos-downmix", BitRate: 256000}); got != "Stereo downmix · AAC · 256 kbps" {
		t.Errorf("spec %q", got)
	}
}

// The player bar of the narrowest window keeps the title of what plays whole,
// leaving the badge of how it sounds to Now Playing, and a wide one shows
// both: the badge, which doesn't shrink, once squeezed the title down to an
// ellipsis and lay over the star.
func TestPlayerBarKeepsTheTitleWhenNarrow(t *testing.T) {
	for _, c := range []struct {
		width int
		badge bool
	}{{880, false}, {1440, true}} {
		a := newTestApp()
		a.pl.Cue([]music.Track{song("1", "Howling")})
		a.pl.SetStream(&music.Stream{Quality: "lossless", SampleRate: 96000, BitDepth: 24})
		tt := ui.NewTester(a.view, float32(c.width), 580)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if title, ok := tt.Find("Howling"); !ok || title.W < 40 {
			t.Errorf("%d wide: the title is %v wide, found %v", c.width, title.W, ok)
		}
		if _, ok := tt.Find("Hi-Res Lossless"); ok != c.badge {
			t.Errorf("%d wide: the badge shows %v", c.width, ok)
		}
	}
	// The three parts fit the bar of any window, and the controls are in
	// its middle once what plays has its room.
	for w := float32(500); w <= 2000; w += 37 {
		left, mid := barLayout(w)
		if left < 0 || mid < 264 || left+mid+barControls > w+0.5 {
			t.Errorf("%v wide: left %v, middle %v", w, left, mid)
		}
		if right := w - left - mid; left >= 321 && right != left {
			t.Errorf("%v wide: left %v, right %v", w, left, right)
		}
	}
}

// stillWords are lyrics as Apple Music has of some songs: words without
// times, every line at the song's start.
func stillWords(n int) []lyrics.Line {
	var lines []music.LyricLine
	for i := range n {
		lines = append(lines, music.LyricLine{Text: fmt.Sprintf("Line %d of the words", i+1)})
	}
	return lyrics.FromSource(&music.Lyrics{Lines: lines})
}

// Lyrics without times show from their first line, to read and scroll, well
// into the song as at its start: followed as timed lyrics are, they stood at
// their last line from the first second, every line having begun at 0.
func TestLyricsWithoutTimesStayAtTheTop(t *testing.T) {
	for _, pane := range []int{paneLyrics, paneStage} {
		a := newTestApp()
		a.pl.Cue([]music.Track{song("1", "一")})
		a.pl.SetLyrics(stillWords(40))
		a.pl.Hold(90 * time.Second)
		a.nowPlaying.Set(true)
		a.npPane.Set(pane)
		a.settings.LyricsStage = pane == paneStage
		tt := ui.NewTester(a.view, 1180, 780)
		tt.Frame()
		tt.Advance(2 * time.Second)
		tt.Frame()
		if first, ok := tt.Find("Line 1 of the words"); !ok || first.Y < 0 || first.Y > 390 {
			t.Errorf("pane %d: the first line is at %v, found %v", pane, first.Y, ok)
		}
		if a.lyricScroll.Y() != 0 {
			t.Errorf("pane %d: scrolled to %v", pane, a.lyricScroll.Y())
		}
	}
}

// Choosing "Remove from Up Next" on a song of the queue still to play takes it
// out, the song playing playing on; the song playing and a song of a
// playlist's page offer no such thing.
func TestQueueRemovesASong(t *testing.T) {
	a := newTestApp()
	var tracks []music.Track
	for i := range 6 {
		tracks = append(tracks, song(fmt.Sprint(i+1), fmt.Sprintf("歌%02d", i)))
	}
	a.pl.Cue(tracks)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()

	if err := tt.RightClick("歌00"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(tt.Menu(), "Remove from Up Next") {
		t.Errorf("the song playing offers to leave the queue: %q", tt.Menu())
	}
	tt.CloseMenu()

	if err := tt.RightClick("歌02"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Remove from Up Next"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if q := a.pl.Queue(); len(q) != 5 || a.pl.Current().Name != "歌00" {
		t.Errorf("queue of %d, playing %q", len(q), a.pl.Current().Name)
	}
	if tt.HasText("歌02") || !tt.HasText("歌03") {
		t.Errorf("the queue shows %q", tt.Texts())
	}

	a = newTestApp()
	a.pl.Cue(tracks)
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "飙升榜", Tracks: []music.Track{song("p1", "一张相片", "林宥嘉")}}
	a.route.Set(route{page: pagePlaylist, id: "42"})
	tt = ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("一张相片"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(tt.Menu(), "Remove from Up Next") {
		t.Errorf("a playlist's song offers to leave the queue: %q", tt.Menu())
	}
}

// queueNames lists the queue's names, in the order they play.
func queueNames(a *app) string {
	var names []string
	order, _ := a.pl.PlayOrder()
	for _, i := range order {
		names = append(names, a.pl.Queue()[i].Name)
	}
	return strings.Join(names, " ")
}

// queueDrag presses the row named from, moves it to the middle of the row
// named over (in steps, giving up with Escape if esc) and lets go.
func queueDrag(tt *ui.Tester, from, over string, esc bool) {
	f, _ := tt.Find(from)
	o, _ := tt.Find(over)
	x, y := f.X+f.W/2, f.Y+f.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	for k := 1; k <= 4; k++ {
		tt.MoveTo(ui.Point{X: x, Y: y + (o.Y+o.H*0.25-y)*float32(k)/4})
		tt.Frame()
	}
	if esc {
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	tt.Release(ui.Point{X: x, Y: o.Y + o.H*0.25})
	tt.Frame()
	tt.Frame()
}

func dragQueue(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := newTestApp()
	var tracks []music.Track
	for i := range 8 {
		tracks = append(tracks, song(fmt.Sprint(i+1), fmt.Sprintf("歌%02d", i)))
	}
	a.pl.Cue(tracks)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()
	return a, tt
}

// Dragging a song of the queue, still to play, up to above another puts it
// there in the order the queue plays.
func TestQueueDragReorders(t *testing.T) {
	a, tt := dragQueue(t)
	queueDrag(tt, "歌05", "歌02", false)
	if got := queueNames(a); got != "歌00 歌01 歌05 歌02 歌03 歌04 歌06 歌07" {
		t.Errorf("the queue plays %s", got)
	}
	if a.pl.Current().Name != "歌00" {
		t.Errorf("playing %q", a.pl.Current().Name)
	}
}

// Giving up a drag with Escape leaves the order as it was, and a drag onto or
// from before the song playing moves nothing.
func TestQueueDragGivenUpOrBeforeCurrent(t *testing.T) {
	a, tt := dragQueue(t)
	const same = "歌00 歌01 歌02 歌03 歌04 歌05 歌06 歌07"
	queueDrag(tt, "歌05", "歌02", true)
	if got := queueNames(a); got != same {
		t.Errorf("after Escape the queue plays %s", got)
	}
	queueDrag(tt, "歌00", "歌04", false)
	if got := queueNames(a); got != same {
		t.Errorf("dragging the song playing, the queue plays %s", got)
	}
}

// Pressing a song of the queue and letting go where it was, with no drag, plays
// it, as it always has.
func TestQueueClickStillPlays(t *testing.T) {
	a, tt := dragQueue(t)
	f, _ := tt.Find("歌03")
	x, y := f.X+f.W/2, f.Y+f.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: x + 1, Y: y + 1})
	tt.Release(ui.Point{X: x + 1, Y: y + 1})
	tt.Frame()
	tt.Frame()
	if a.pl.Current().Name != "歌03" || queueNames(a) != "歌00 歌01 歌02 歌03 歌04 歌05 歌06 歌07" {
		t.Errorf("playing %q, the queue plays %s", a.pl.Current().Name, queueNames(a))
	}
}
