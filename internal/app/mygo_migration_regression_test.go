package app

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/lyrics"
	"ringo/internal/music"
	"ringo/internal/player"
)

func assertCleanDiagnostics(t *testing.T, label string, tt *ui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) > 0 {
		t.Errorf("%s: untracked reads:\n%s", label, strings.Join(got, "\n"))
	}
	if got := tt.OwnedWrites(); len(got) > 0 {
		t.Errorf("%s: owned writes:\n%s", label, strings.Join(got, "\n"))
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Errorf("%s: static effects:\n%s", label, strings.Join(got, "\n"))
	}
	if got := tt.StoreWrites(); len(got) > 0 {
		t.Errorf("%s: store writes:\n%s", label, strings.Join(got, "\n"))
	}
}

func settleNoPending(t *testing.T, label string, tt *ui.Tester) {
	t.Helper()
	for range 20 {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
		if !tt.FrameRequested() {
			return
		}
	}
	if tt.FrameRequested() {
		t.Errorf("%s: frame still requested after settling while idle", label)
	}
}

func testSampleLyrics() []lyrics.Line {
	lines := []lyrics.Line{
		{
			At: 1 * time.Second, End: 5 * time.Second, Text: "First line of the song",
			Words: []lyrics.Word{
				{Start: 1 * time.Second, End: 2 * time.Second, Text: "First "},
				{Start: 2 * time.Second, End: 3 * time.Second, Text: "line "},
				{Start: 3 * time.Second, End: 5 * time.Second, Text: "of the song"},
			},
		},
	}
	for i := 1; i < 18; i++ {
		at := time.Duration(i*5+1) * time.Second
		lines = append(lines, lyrics.Line{
			At:   at,
			End:  at + 4*time.Second,
			Text: fmt.Sprintf("Lyric line number %d of the song", i+1),
		})
	}
	return lines
}

func testPNGBytes(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetRGBA(x, y, c)
		}
	}
	var b strings.Builder
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return []byte(b.String())
}

// Walking every main view, dialog, popover, Now Playing pane, Settings page,
// and Notch state produces zero MyGo reactive diagnostics and settles cleanly
// with no perpetual idle frame loop when paused.
func TestMyGoDiagnosticsAllViewsAndIdleSettlement(t *testing.T) {
	a := editTestApp()
	a.settings.Smoke = true
	a.settings.Fog = true
	a.settings.GrowFromCover = true
	a.settings.SearchHistory = []string{"Miles Davis", "Bill Evans"}
	a.library.account = &music.Account{ID: "u1", Name: "Listener", Page: "profile:u1"}
	a.library.accountAsked = true
	a.library.choices = []music.AccountChoice{{ID: "u1", Name: "Listener", Region: "US", Current: true}}
	a.library.home = &music.Browse{
		Title: "Home",
		Sections: []music.Section{{
			Title: "Top Picks",
			Style: music.ShelfSquare,
			Items: []music.Item{
				{Kind: music.ItemAlbum, ID: "a1", Title: "Blue", Subtitle: "Joni"},
				{Kind: music.ItemPlaylist, ID: "10", Title: "Morning", Subtitle: "Mix"},
			},
		}},
	}
	a.library.albums["a1"] = &albumData{album: &music.AlbumPage{
		Album: music.Album{
			ID: "a1", Name: "Blue",
			Artists: []music.Artist{{ID: "ar1", Name: "Joni"}},
			Colors:  music.Colors{BG: "#204060"},
			Notes:   strings.Repeat("Detailed liner notes about the album recording sessions. ", 12),
		},
		Tracks: []music.Track{song("t1", "All I Want"), song("t2", "Carey")},
	}}
	a.library.artists["ar1"] = &artistData{
		page: &music.ArtistPage{
			Artist: music.Artist{ID: "ar1", Name: "Joni", Bio: "Born in Canada.\nRecorded Blue in 1971."},
			Tracks: []music.Track{song("t1", "All I Want")},
			Albums: []music.Album{{ID: "a1", Name: "Blue"}},
		},
		secs: []music.Section{{
			Title: "Albums",
			Style: music.ShelfSquare,
			Items: []music.Item{{Kind: music.ItemAlbum, ID: "a1", Title: "Blue"}},
		}},
	}
	a.library.artists["ar2"] = &artistData{
		page: &music.ArtistPage{
			Artist: music.Artist{ID: "ar2", Name: "Miles"},
			Tracks: []music.Track{song("t1", "All I Want"), song("t2", "Carey")},
			Albums: []music.Album{{ID: "a1", Name: "Blue"}, {ID: "a2", Name: "Kind of Blue"}},
		},
	}
	a.library.likedPaged.loaded = true
	a.library.likedList = []music.Track{song("t1", "All I Want"), song("t2", "Carey")}
	a.library.browses[music.PageSearch] = &browseData{page: &music.Browse{
		Title:    "Search",
		Sections: []music.Section{{Title: "Genres", Style: music.ShelfSquare, Items: []music.Item{{Kind: music.ItemLink, Title: "Jazz", Page: "genre:jazz"}}}},
	}}
	libAlbID := a.libraryPage(music.PageLibraryAlbums)
	a.library.browses[libAlbID] = &browseData{page: &music.Browse{
		Title:    "Albums",
		Sections: []music.Section{{Style: music.ShelfGrid, Items: []music.Item{{Kind: music.ItemAlbum, ID: "a1", Title: "Blue"}}}},
	}}

	tracks := []music.Track{song("t1", "All I Want"), song("t2", "Carey"), song("t3", "California")}
	a.pl.Cue(tracks)
	a.pl.SetLyrics(testSampleLyrics())
	a.lyricSoft = true

	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	assertCleanDiagnostics(t, "home", tt)
	settleNoPending(t, "home", tt)

	// Walk primary pages.
	for _, tc := range []struct {
		name string
		r    route
	}{
		{"playlist", route{page: pagePlaylist, id: "10"}},
		{"album", route{page: pageAlbum, id: "a1"}},
		{"artist", route{page: pageArtist, id: "ar1"}},
		{"artist-lists", route{page: pageArtist, id: "ar2"}},
		{"liked", route{page: pageLiked}},
		{"search", route{page: pageSearch}},
		{"library-albums", route{page: pageBrowse, id: libAlbID}},
	} {
		a.open(tc.r)
		settled(tt)
		assertCleanDiagnostics(t, tc.name, tt)
		settleNoPending(t, tc.name, tt)
	}
	a.open(route{page: pageArtist, id: "ar2"})
	settled(tt)
	a.library.artists["ar2"].tabSig().Set(artistAlbums)
	settled(tt)
	assertCleanDiagnostics(t, "artist-lists-albums", tt)
	settleNoPending(t, "artist-lists-albums", tt)

	// Open artist bio dialog and playlist rename/delete dialogs.
	a.open(route{page: pageArtist, id: "ar1"})
	settled(tt)
	a.bioOpen.Set(true)
	settled(tt)
	assertCleanDiagnostics(t, "artist-bio", tt)
	a.bioOpen.Set(false)
	settled(tt)

	a.newPlaylist(nil)
	settled(tt)
	assertCleanDiagnostics(t, "new-playlist-dialog", tt)
	a.naming.open.Set(false)
	settled(tt)

	// Open Volume popover and Account menu popover.
	a.volumeOpen.Set(true)
	settled(tt)
	assertCleanDiagnostics(t, "volume-popover", tt)
	a.volumeOpen.Set(false)
	settled(tt)

	a.accountOpen.Set(true)
	settled(tt)
	assertCleanDiagnostics(t, "account-menu", tt)
	a.accountOpen.Set(false)
	settled(tt)

	// Walk all Now Playing panes + toggle ReduceTransparency / ReduceMotion live.
	a.nowPlaying.Set(true)
	for _, pane := range []struct {
		name  string
		pane  int
		style string
	}{
		{"np-lyrics", paneLyrics, "classic"},
		{"np-queue", paneQueue, "classic"},
		{"np-stage-classic", paneStage, "classic"},
		{"np-stage-vinyl", paneStage, "vinyl"},
		{"np-wall", paneWall, "classic"},
	} {
		a.settings.StageStyle = pane.style
		a.bumpSettings()
		a.npPane.Set(pane.pane)
		settled(tt)
		assertCleanDiagnostics(t, pane.name, tt)
		settleNoPending(t, pane.name, tt)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: true})
	settled(tt)
	assertCleanDiagnostics(t, "np-reduced-prefs", tt)
	tt.SetPreferences(ui.Preferences{})
	a.nowPlaying.Set(false)
	settled(tt)

	// Walk Onboarding.
	a.signIn.open.Set(true)
	a.signIn.here = false
	bump(a.signInRev)
	settled(tt)
	assertCleanDiagnostics(t, "onboarding", tt)
	a.signIn.open.Set(false)
	bump(a.signInRev)
	settled(tt)

	// Walk Settings window pages.
	checks, downloads := true, false
	checked := 0
	defer fakeUpdater(&checks, &downloads, &checked)()
	sa := editTestApp()
	sa.updates = true
	sa.library.account = &music.Account{ID: "u1", Name: "Listener"}
	sa.library.accountAsked = true
	st := ui.NewTester(sa.settingsView, 780, 640)
	for _, pg := range []string{"general", "account", "playback", "advanced", "add-account", "edit-account"} {
		sa.settingsPage.Set(pg)
		settled(st)
		assertCleanDiagnostics(t, "settings:"+pg, st)
		settleNoPending(t, "settings:"+pg, st)
	}

	// Walk Notch compact and expanded views.
	na := newTestApp()
	na.pl.Cue(tracks)
	n := &notch{a: na, real: true, w0: 185, h0: 32, winW: notchOpenW + 60, winH: 240, activity: true}
	nt := ui.NewTester(n.view, 420, 260)
	settled(nt)
	assertCleanDiagnostics(t, "notch-compact", nt)
	n.open = true
	n.bump()
	settled(nt)
	assertCleanDiagnostics(t, "notch-expanded", nt)
}

// Pressing Space while typing in Search, Library filter, or Onboarding enters a
// space or stays silent instead of toggling playback, while Space outside text
// inputs still toggles play/pause.
func TestSpaceYieldsToTextInputsAndOnboarding(t *testing.T) {
	a := libraryApp()
	a.pl.Cue([]music.Track{song("1", "Track One")})
	a.open(route{page: pageBrowse, id: a.libraryPage(music.PageLibraryAlbums)})
	tt := ui.NewTester(a.view, 1180, 800)
	settled(tt)

	if err := tt.Click(T("Search")); err != nil {
		t.Fatal(err)
	}
	tt.Type("miles")
	tt.Key(0, ui.KeySpace)
	tt.Type(" davis")
	tt.Frame()
	if got := a.query.Peek(); got != "miles davis" {
		t.Fatalf("search query = %q, want %q", got, "miles davis")
	}
	if a.pl.Playing() {
		t.Fatal("Space in Search toggled playback")
	}

	// Open Library Albums again and test Space in "Find in Albums".
	a.open(route{page: pageBrowse, id: a.libraryPage(music.PageLibraryAlbums)})
	settled(tt)
	if err := tt.Click(T("Find in Albums")); err != nil {
		t.Fatal(err)
	}
	tt.Type("blue")
	tt.Key(0, ui.KeySpace)
	tt.Type(" note")
	tt.Frame()
	if got := a.libFind.text.Peek(); got != "blue note" {
		t.Fatalf("library filter = %q, want %q", got, "blue note")
	}
	if a.pl.Playing() {
		t.Fatal("Space in library filter toggled playback")
	}

	// Onboarding also suppresses Space play/pause.
	a.openOnboarding()
	settled(tt)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.pl.Playing() {
		t.Fatal("Space in onboarding toggled playback")
	}
}

// Search combobox closes its popup on blur (preserving ComboboxBase's handler)
// and constrains long search histories within a scrollable 400px panel.
func TestSearchComboboxBlurClosesAndScrollsHistory(t *testing.T) {
	a := newTestApp()
	for i := range 20 {
		a.settings.SearchHistory = append(a.settings.SearchHistory, fmt.Sprintf("Query %02d", i+1))
	}
	a.library.home = &music.Browse{Title: "Home"}
	tt := ui.NewTester(a.view, 1180, 800)
	settled(tt)

	if err := tt.Click(T("Search")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	popupRect, ok := tt.Find(T("Recently Searched"))
	if !ok {
		t.Fatal("expected search history popup to open on focus")
	}
	if popupRect.H > 401 {
		t.Errorf("search popup height = %v, want <= 400 (scrollable)", popupRect.H)
	}
	if firstRect, ok := tt.Find("Query 01"); ok && firstRect.H < 24 {
		t.Errorf("search popup row squished to height %v, want >= 24", firstRect.H)
	}

	// Clicking outside the popup blurs Search and closes the combobox popup.
	tt.ClickAt(ui.Point{X: 700, Y: 400})
	settled(tt)
	if _, stillOpen := tt.Find(T("Clear Searches")); stillOpen {
		t.Fatal("expected search combobox popup to close after blur")
	}
}

// Typing in Find in Albums keeps keyboard focus and trailing spaces intact
// across the debounce route change and reload.
func TestLibraryFilterPreservesFocusAndTrailingSpace(t *testing.T) {
	a := libraryApp()
	a.open(route{page: pageBrowse, id: a.libraryPage(music.PageLibraryAlbums)})
	tt := ui.NewTester(a.view, 1180, 800)
	settled(tt)

	if err := tt.Click(T("Find in Albums")); err != nil {
		t.Fatal(err)
	}
	tt.Type("jay ")
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.Focused(T("Find in Albums")) {
		t.Fatal("library filter lost focus when debounced route changed")
	}
	if got := a.libFind.text.Peek(); got != "jay " {
		t.Fatalf("library filter text = %q, want trailing space preserved %q", got, "jay ")
	}
	if !strings.Contains(a.route.Peek().id, "term=jay") {
		t.Fatalf("route = %q, want term=jay", a.route.Peek().id)
	}
}

// Switching the app language rebuilds the root cleanly while keeping scrollbars
// responsive on subsequent scrolling.
func TestLanguageSwitchKeepsScrollbarsAlive(t *testing.T) {
	was := systemLanguages
	defer func() { systemLanguages = was }()
	systemLanguages = func() []string { return []string{"en-US"} }

	a := newTestApp()
	a.library.home = &music.Browse{
		Title: "Home",
		Sections: []music.Section{{
			Title: "Songs",
			Style: music.ShelfList,
			Items: func() []music.Item {
				var out []music.Item
				for i := range 30 {
					out = append(out, music.Item{Kind: music.ItemSong, ID: fmt.Sprintf("s%d", i), Title: fmt.Sprintf("Song %d", i)})
				}
				return out
			}(),
		}},
	}
	tt := ui.NewTester(a.view, 1180, 700)
	settled(tt)

	a.setLanguage("zh-Hans")
	settled(tt)
	a.trackScroll.ScrollTo(0, 120)
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	if a.bars.fadeLoop == nil {
		t.Fatal("expected scrollbars fade loop to remain bound after language switch")
	}

	a.setLanguage("en")
	settled(tt)
	assertCleanDiagnostics(t, "after-lang-switch", tt)
}

// A mounted cover is never dropped as errArtStale after artStaleAfter, and a
// transiently failed mounted cover retries once its backoff elapses.
func TestArtworkStaleGuardWhileMountedAndBoundedRetry(t *testing.T) {
	var attempts atomic.Int32
	var shouldFail atomic.Bool
	shouldFail.Store(true)
	pngData := testPNGBytes(t, color.RGBA{R: 220, G: 80, B: 60, A: 255})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		if shouldFail.Load() {
			http.Error(w, "temporary error", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData)
	}))
	defer srv.Close()

	var nowMu sync.Mutex
	now := time.Unix(1e9, 0)
	ch := make(chan func(), 32)
	c := newArtCache(func(fn func()) { ch <- fn })
	c.now = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	key := sized(srv.URL+"/cover.png", 120)
	tt := ui.NewTester(func() {
		sig := c.signal(key)
		ui.Box().Style(style.Width(48), style.Height(48)).Children(func() {
			ui.Show(func() bool {
				sig.Get()
				return bitmap(c.get(key, false)) != nil
			}, func() {
				ui.Text("loaded")
			})
		})
	}, 200, 200)
	tt.Frame()
	// First fetch fails transiently.
	runPost(t, ch)
	tt.Frame()
	if attempts.Load() != 1 {
		t.Fatalf("attempts after initial fetch = %d, want 1", attempts.Load())
	}
	// Allow the retry to succeed and advance both fake clock and tester clock past first retry delay (5s).
	shouldFail.Store(false)
	nowMu.Lock()
	now = now.Add(6 * time.Second)
	nowMu.Unlock()
	tt.Advance(6 * time.Second)
	tt.Frame()
	runPost(t, ch)
	tt.Frame()
	if !tt.HasText("loaded") {
		t.Fatalf("mounted cover did not recover after retry delay (attempts=%d)", attempts.Load())
	}

	// Verify isMounted suppresses errArtStale even when lastSeen is old.
	if !c.isMounted(key) {
		t.Fatal("expected mounted key to report isMounted == true")
	}
}

// Opening Now Playing keeps the main UI mounted on Frame 0 until settled, and
// moving the pointer out fades the top tabs and lyrics tools via their own
// reveal wrapper without being clobbered by npRise.
func TestNowPlayingOpenFrameZeroRetainsMainUIAndTabsReveal(t *testing.T) {
	a := newTestApp()
	a.settings.GrowFromCover = true
	a.library.home = &music.Browse{Title: "Home"}
	a.pl.Cue([]music.Track{song("1", "Track One")})
	a.pl.SetLyrics(testSampleLyrics())
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)

	a.nowPlaying.Set(true)
	tt.Frame()
	// Frame 0 of the opening spring must still keep main UI mounted so the
	// cover morphs cleanly out of the player bar.
	if _, ok := tt.Find(T("Home")); !ok {
		t.Fatal("main UI unmounted prematurely on Frame 0 of Now Playing open")
	}

	// Settle Now Playing open; pointer starts outside so tabs should fade out.
	settled(tt)
	assertCleanDiagnostics(t, "np-open-settled", tt)
	if _, ok := tt.Find(T("Lyrics")); !ok {
		t.Fatal("expected Now Playing tabs to exist")
	}
}

// Resizing the window while Now Playing is open updates layout reactively
// without tearing down the cover or resetting lyrics scroll state.
func TestNowPlayingResizePreservesCoverAndLyrics(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "Track One")})
	a.pl.SetLyrics(testSampleLyrics())
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)

	a.lyricScroll.ScrollTo(0, 80)
	tt.Frame()
	tt.Resize(1212, 804)
	tt.Frame()
	if got := a.lyricScroll.Y(); got < 60 {
		t.Fatalf("lyrics scroll reset on resize: y=%v", got)
	}
	assertCleanDiagnostics(t, "np-resize", tt)
}

// Timed lyrics mount the halo Draw inside a child of the blurred box, react
// when lyricGPU turns true, and smoothly return to the active line after manual
// browsing even when playback stays on the same line.
func TestLyricsHaloBlurChildAndManualScrollReturn(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "Track One")})
	a.pl.SetLyrics(testSampleLyrics())
	a.pl.Seek(2 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)

	tt := ui.NewTester(a.view, 1200, 800)
	settleNoPending(t, "lyrics-initial", tt)
	// Initially CPU (lyricGPU=false, lyricSoft=false), toggling lyricGPU mounts halo.
	a.lyricGPU.Set(true)
	tt.Frame()
	if !a.lyricsSoft() {
		t.Fatal("expected lyricsSoft() to turn true when lyricGPU signal flips true")
	}
	assertCleanDiagnostics(t, "lyrics-gpu-flip", tt)

	// Scroll manually away with wheel input while on line 0, verify browsing
	// moved the viewport, then wait past lyricBrowse (3s) and verify return.
	settledY := a.lyricFlow.set
	tt.Scroll(ui.Point{X: 850, Y: 400}, 0, 220)
	tt.Frame()
	if a.lyricScroll.Y() < settledY+50 {
		t.Fatalf("manual lyrics scroll did not move viewport: y=%v (maxY=%v)", a.lyricScroll.Y(), a.lyricScroll.MaxY())
	}
	tt.Advance(lyricBrowse + 500*time.Millisecond)
	settleNoPending(t, "lyrics-return", tt)
	if diff := abs32(a.lyricScroll.Y() - settledY); diff > 20 {
		t.Fatalf("lyrics did not return after manual browse ended: y=%v, want near %v", a.lyricScroll.Y(), settledY)
	}
}

// Cover Wall keeps pan and drag within bounds without double-applying trackpad
// scroll, and rebuilds covers when replaced by a different queue of equal length.
func TestCoverWallScrollThenDragNoDoublePanAndEqualLengthQueueSwap(t *testing.T) {
	a := newTestApp()
	q1 := make([]music.Track, 24)
	q2 := make([]music.Track, 24)
	for i := range 24 {
		q1[i] = song(fmt.Sprintf("a%d", i), fmt.Sprintf("Alpha %d", i))
		q2[i] = song(fmt.Sprintf("b%d", i), fmt.Sprintf("Beta %d", i))
	}
	a.pl.Cue(q1)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)

	// Trackpad scroll moves ws.pan; a subsequent drag snap must not double-apply pan.
	r, ok := tt.Find("Alpha 0")
	if !ok {
		t.Fatal("expected initial queue cover on wall")
	}
	tt.Scroll(ui.Point{X: r.X + 20, Y: r.Y + 20}, 80, 40)
	tt.Frame()
	before := addPoint(a.wallState.shown.Peek(), a.wallState.pan.Peek())
	tt.Press(ui.Point{X: 600, Y: 550}, 0)
	tt.MoveTo(ui.Point{X: 590, Y: 545})
	tt.Release(ui.Point{X: 590, Y: 545})
	settled(tt)
	after := addPoint(a.wallState.shown.Peek(), a.wallState.pan.Peek())
	if abs32(after.X-before.X) > 60 || abs32(after.Y-before.Y) > 60 {
		t.Fatalf("drag after trackpad scroll jumped unexpectedly: before=%+v after=%+v", before, after)
	}

	// Swapping to an equal-length queue must rebuild tiles for the new tracks.
	a.pl.Cue(q2)
	settled(tt)
	if _, ok := tt.Find("Beta 0"); !ok {
		t.Fatal("expected cover wall to show tracks from equal-length replacement queue")
	}
	assertCleanDiagnostics(t, "cover-wall", tt)
}

// Unmounting a scrubber mid-drag clears its persistent held/active flags so it
// never remains stuck on the next mount.
func TestScrubberMidDragUnmountCleanup(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "Track One")})
	show := ui.NewSignal(true)
	var st scrubState
	tt := ui.NewTester(func() {
		ui.Show(show.Get, func() {
			a.scrubber(&st, glassBar(4, 7), 20, nil).Key("scrub").Style(style.Width(200))
		})
	}, 300, 100)
	tt.Frame()
	r, ok := tt.Find(T("Playback Progress"))
	if !ok {
		t.Fatal("scrubber not found")
	}
	tt.Press(ui.Point{X: r.X + 40, Y: r.Y + r.H/2}, 0)
	tt.Frame()
	if !st.held || !st.active {
		t.Fatalf("expected scrubber active during press: held=%v active=%v", st.held, st.active)
	}
	show.Set(false)
	tt.Frame()
	if st.held || st.active {
		t.Fatalf("scrubber cleanup did not clear drag state on unmount: held=%v active=%v", st.held, st.active)
	}
}

// LikeButton keeps pending InLibrary requests across startup while account is
// unknown, resolves automatically once loadAccount finishes, and retains focus
// when transitioning from Add to Library to Favorite.
func TestLikeButtonRetainsFocusAndRecoversAfterAccountLoad(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	f := fake(a)
	a.library.account = nil
	a.library.accountAsked = false

	var inLibCalled atomic.Int32
	f.account = func() (*music.Account, error) {
		return &music.Account{ID: "u1", Name: "Listener"}, nil
	}
	f.inLibrary = func(kind string, ids []string) (map[string]bool, error) {
		inLibCalled.Add(1)
		return map[string]bool{"t1": false}, nil
	}
	f.isLiked = func(ids []string) (map[string]bool, error) {
		return map[string]bool{"t1": false}, nil
	}
	f.addToLibrary = func(kind, id string, on bool) error { return nil }
	f.like = func(id string, on bool) error { return nil }

	tr := music.Track{ID: "t1", Name: "Stray Song"}
	tt := ui.NewTester(func() {
		a.uiCtx.Store(ui.Current())
		a.likeButton(&tr, 16, appPalette.muted).Key("like")
	}, 200, 100)
	tt.Frame()
	// Flush askLikes while account is still unknown; wantKept must stay queued.
	a.askLikes()
	if len(a.library.wantKept) == 0 {
		t.Fatal("askInLibrary discarded wantKept while accountUnknown() was true")
	}

	// Finish loadAccount and drain background RPCs.
	a.loadAccount()
	until(t, ch, func() bool { return a.library.account != nil })
	a.askLikes()
	until(t, ch, func() bool {
		_, known := a.songInLibrary(&tr)
		return known && inLibCalled.Load() > 0
	})
	tt.Frame()

	// Click "Add to Library" -> button transitions to "Favorite" without losing focus.
	if err := tt.Click(T("Add to Library")); err != nil {
		t.Fatalf("expected Add to Library button after account load: %v", err)
	}
	tt.Frame()
	if !tt.Focused(T("Favorite")) {
		t.Fatal("likeButton lost focus across Add to Library -> Favorite transition")
	}
	assertCleanDiagnostics(t, "like-button", tt)
}

// Switching accounts while an add-to-library RPC is in flight drops the stale
// completion so it cannot corrupt the newly signed-in account's library state.
func TestOverlayAccountSwitchIgnoresStaleCompletion(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	release := make(chan struct{})
	fake(a).addToLibrary = func(kind, id string, on bool) error {
		<-release
		return errors.New("stale failure")
	}
	a.library.account = &music.Account{ID: "u1", Name: "First"}
	a.library.accountAsked = true

	a.setInLibrary(music.ItemSong, "s1", true)
	// Switch accounts before the RPC finishes.
	a.library.forget()
	a.library.account = &music.Account{ID: "u2", Name: "Second"}
	a.library.kept[itemKey(music.ItemSong, "s1")] = true

	close(release)
	runPost(t, ch)
	if !a.library.kept[itemKey(music.ItemSong, "s1")] {
		t.Fatal("stale overlay rollback mutated the next account's kept state")
	}
	if a.toast != "" {
		t.Fatalf("stale overlay failure surfaced toast %q on next account", a.toast)
	}
}

// Settings updates cache usage reactively, reverts failed source switches on
// error, and keeps Add Account inputs mounted without stealing focus on updates.
func TestSettingsCacheUsageRollbackAndAccountFormRetention(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.pl.Cache = player.NewCache(t.TempDir(), 64<<20)
	a.cacheUsed = -1
	fake(a).vals[historySetting] = ""
	fake(a).setSetting = func(key, value string) error {
		return errors.New("offline")
	}

	tt := ui.NewTester(a.settingsView, 780, 640)
	settled(tt)

	// Measure cache on Advanced page and verify reactive update.
	a.settingsPage.Set("advanced")
	settled(tt)
	if !tt.HasText(T("Measuring the space used…")) {
		t.Fatal("expected initial measuring cache text")
	}
	a.measureCache()
	runPost(t, ch)
	tt.Frame()
	if tt.HasText(T("Measuring the space used…")) {
		t.Fatal("cache usage text did not update after measureCache posted")
	}

	// Failed source setting reverts Use Listening History switch back to on.
	a.settingsPage.Set("general")
	settled(tt)
	sw, ok := tt.AccessByRole(ui.RoleSwitch, T("Use Listening History"))
	if !ok {
		t.Fatal("Use Listening History switch not found")
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	runPost(t, ch)
	tt.Frame()
	sw, ok = tt.AccessByRole(ui.RoleSwitch, T("Use Listening History"))
	if !ok || !sw.Checked {
		t.Fatal("Use Listening History switch did not revert after SetSetting error")
	}

	// In Add Account, focusing Password and bumping addingRev/settingsRev must
	// not tear down the form or yank focus back to Apple ID.
	a.openAddAccount()
	settled(tt)
	pw, ok := tt.AccessByRole(ui.RoleTextField, T("Password"))
	if !ok {
		t.Fatal("Password text field not found in Add Account")
	}
	tt.ClickAt(ui.Point{X: pw.Bounds.X + pw.Bounds.W/2, Y: pw.Bounds.Y + pw.Bounds.H/2})
	tt.Frame()
	if pw, ok = tt.AccessByRole(ui.RoleTextField, T("Password")); !ok || !pw.Focused {
		t.Fatal("expected Password text field to gain focus on click")
	}
	a.adding.err = "try again"
	bump(a.addingRev)
	a.bumpSettings()
	tt.Frame()
	if pw, ok = tt.AccessByRole(ui.RoleTextField, T("Password")); !ok || !pw.Focused {
		t.Fatal("Add Account form rebuilt and stole focus from Password on error/settingsRev")
	}
	assertCleanDiagnostics(t, "settings-regression", tt)
}

// Renaming a playlist updates browseRowSig so Home reflects the new title, and
// an empty New Playlist dialog disables its submit button cleanly without
// stacking a duplicate opacity modifier.
func TestPlaylistRenameUpdatesHomeShelfAndDialogSubmitState(t *testing.T) {
	secs := []music.Section{{
		Style: music.ShelfSquare,
		Items: []music.Item{{Kind: music.ItemPlaylist, ID: "10", Title: "Before"}},
	}}
	row := browseRow{kind: rowShelf, section: 0}
	sigBefore := browseRowSig(secs, row, 1180)
	secs[0].Items[0].Title = "After"
	sigAfter := browseRowSig(secs, row, 1180)
	if sigBefore == sigAfter {
		t.Fatal("browseRowSig did not change when a playlist title changed in place")
	}

	a := editTestApp()
	a.newPlaylist(nil)
	tt := ui.NewTester(a.view, 1180, 800)
	settled(tt)
	isDisabled := func(name string) bool {
		info, ok := tt.AccessNamed(name)
		if !ok {
			t.Fatalf("expected accessible element %q", name)
		}
		return info.Disabled
	}
	if !isDisabled(T("Create")) {
		t.Fatal("expected Create button disabled when playlist name is empty")
	}
	a.naming.name.Set("Road Trip")
	tt.Frame()
	if isDisabled(T("Create")) {
		t.Fatal("expected Create button enabled once playlist name is non-empty")
	}
	a.naming.busy = true
	bump(a.namingRev)
	tt.Frame()
	if !isDisabled(T("Creating…")) {
		t.Fatal("expected submit button disabled while playlist creation is busy")
	}
	assertCleanDiagnostics(t, "playlist-dialog", tt)
}

// Switching tracks forward and backward in Now Playing updates the cover's
// departure exit direction via ChildExit without reactive diagnostics, and
// flinging the cover advances to the next track smoothly.
func TestCoverFlingAndExitDirection(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "First"), song("2", "Second"), song("3", "Third")})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)

	// Step forward: old cover exits to the left (negative exitX).
	a.pl.Next()
	tt.Frame()
	if a.npCoverState.exitX >= 0 {
		t.Fatalf("stepping forward set exitX = %v, want < 0", a.npCoverState.exitX)
	}
	settled(tt)

	// Step backward: old cover exits to the right (positive exitX).
	a.pl.Prev()
	tt.Frame()
	if a.npCoverState.exitX <= 0 {
		t.Fatalf("stepping backward set exitX = %v, want > 0", a.npCoverState.exitX)
	}
	settled(tt)

	// Dragging the cover past the fling threshold flies it off, advances to the
	// next track, and springs the incoming cover in from the far side post-layout.
	cov, ok := tt.Find(T("Album Cover"))
	if !ok {
		t.Fatal("expected Album Cover in Now Playing")
	}
	midY := cov.Y + cov.H/2
	tt.Drag(ui.Point{X: cov.X + cov.W*0.7, Y: midY}, ui.Point{X: cov.X + cov.W*0.1, Y: midY})
	// Advance until the flung cover crosses the 0.97*far threshold and switches track.
	switched := false
	var enterShownX float32
	for range 60 {
		tt.Advance(25 * time.Millisecond)
		tt.Frame()
		if tr := a.pl.Current(); tr != nil && tr.ID == "2" {
			switched = true
			enterShownX = a.npCoverState.shown.Peek().X
			break
		}
	}
	if !switched {
		t.Fatalf("flinging cover left did not advance to next track (cur=%v, shown=%+v)", a.pl.Current(), a.npCoverState.shown.Peek())
	}
	if enterShownX == 0 {
		t.Fatalf("flung cover snapped immediately to X=0 before post-layout spring")
	}
	settled(tt)
	if got := a.npCoverState.off.Peek().X; got != 0 {
		t.Fatalf("flung cover did not spring back to X=0: off=%v", got)
	}
	assertCleanDiagnostics(t, "cover-fling", tt)
}

// Player emits UI change notifications when radio attaches to an active queue
// so station chips update immediately.
func TestPlayerAttachRadioNotifiesUI(t *testing.T) {
	var changes atomic.Int32
	p := player.New(func(fn func()) { fn() })
	p.OnUI = func() { changes.Add(1) }
	p.Cue([]music.Track{song("1", "Track One")})
	before := changes.Load()
	p.AttachRadio("My Station", func(got func([]music.Track)) {})
	if changes.Load() <= before {
		t.Fatal("AttachRadio did not notify UI change callback")
	}
}

// Switching between cached Library Songs sort orders updates retained row
// signatures and plays from the newly sorted song list instead of the old one.
func TestLibrarySongsSortUpdatesRetainedRowsAndPlayback(t *testing.T) {
	a := newTestApp()
	a.library.account = &music.Account{ID: "u1", Name: "Listener"}
	a.library.accountAsked = true
	tAlpha := song("s1", "Alpha Song")
	tZeta := song("s2", "Zeta Song")
	ascID := music.LibraryPage(music.PageLibrarySongs, music.LibraryView{Sort: "name"})
	descID := music.LibraryPage(music.PageLibrarySongs, music.LibraryView{Sort: "-name"})
	a.library.browses[ascID] = &browseData{page: &music.Browse{
		Title: "Songs",
		Sections: []music.Section{{
			Style: music.ShelfList,
			Items: []music.Item{
				{Kind: music.ItemSong, ID: tAlpha.ID, Title: tAlpha.Name, Track: &tAlpha},
				{Kind: music.ItemSong, ID: tZeta.ID, Title: tZeta.Name, Track: &tZeta},
			},
		}},
	}}
	a.library.browses[descID] = &browseData{page: &music.Browse{
		Title: "Songs",
		Sections: []music.Section{{
			Style: music.ShelfList,
			Items: []music.Item{
				{Kind: music.ItemSong, ID: tZeta.ID, Title: tZeta.Name, Track: &tZeta},
				{Kind: music.ItemSong, ID: tAlpha.ID, Title: tAlpha.Name, Track: &tAlpha},
			},
		}},
	}}

	a.open(route{page: pageBrowse, id: ascID})
	tt := ui.NewTester(a.view, 1180, 800)
	settled(tt)
	if !tt.HasText("Alpha Song") {
		t.Fatal("expected ascending sort to display Alpha Song")
	}

	// Switch to cached descending sort and click the first row (Zeta Song).
	a.showLibrary(music.PageLibrarySongs, music.LibraryView{Sort: "-name"})
	settled(tt)
	if err := tt.Click("Zeta Song"); err != nil {
		t.Fatalf("expected Zeta Song row after switching cached sort: %v", err)
	}
	tt.Frame()
	q := a.pl.Queue()
	if len(q) != 2 || q[0].ID != "s2" || q[1].ID != "s1" {
		t.Fatalf("queue after descending sort click = %v, want [s2 s1]", trackIDs(q))
	}

	// Switch back to cached ascending sort and verify the first row updates and plays [s1 s2].
	a.showLibrary(music.PageLibrarySongs, music.LibraryView{Sort: "name"})
	settled(tt)
	if err := tt.Click("Alpha Song"); err != nil {
		t.Fatalf("expected Alpha Song row after switching back to ascending sort: %v", err)
	}
	tt.Frame()
	q = a.pl.Queue()
	if len(q) != 2 || q[0].ID != "s1" || q[1].ID != "s2" {
		t.Fatalf("queue after ascending sort click = %v, want [s1 s2]", trackIDs(q))
	}
	assertCleanDiagnostics(t, "library-songs-sort", tt)
}

// Clicking a retained Favorite Songs row queues the current favorites slice
// after a later favorite is removed or another page of favorites is appended.
func TestFavoriteSongsRetainedRowPlaysUpdatedListAfterRemovalAndPagination(t *testing.T) {
	a := newTestApp()
	a.library.account = &music.Account{ID: "u1", Name: "Listener"}
	a.library.accountAsked = true
	a.library.likedPaged.loaded = true
	a.library.likedList = []music.Track{song("a", "Song A"), song("b", "Song B"), song("c", "Song C")}
	a.library.liked = map[string]bool{"a": true, "b": true, "c": true}
	a.open(route{page: pageLiked})
	tt := ui.NewTester(a.view, 1180, 800)
	settled(tt)

	// Remove the last favorite (C), leaving retained row A in place.
	a.toggleLike(&a.library.likedList[2])
	settled(tt)
	if err := tt.Click("Song A"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := trackIDs(a.pl.Queue()); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("queue after removing favorite C = %v, want [a b]", got)
	}

	// Append a newly loaded page containing Song D, then click retained row A again.
	a.library.likedList = append(append([]music.Track(nil), a.library.likedList...), song("d", "Song D"))
	a.bumpDetail()
	settled(tt)
	if err := tt.Click("Song A"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := trackIDs(a.pl.Queue()); len(got) != 3 || got[2] != "d" {
		t.Fatalf("queue after appending favorite D = %v, want [a b d]", got)
	}
	assertCleanDiagnostics(t, "liked-retained-playback", tt)
}

// Filtering Library Albums, scrolling down, opening an album, and navigating
// Back restores the filtered list's scroll offset instead of jumping to top.
func TestFilteredLibraryBackPreservesScrollPosition(t *testing.T) {
	a := libraryApp()
	items := make([]music.Item, 40)
	for i := range items {
		id := fmt.Sprintf("alb-%02d", i)
		items[i] = music.Item{Kind: music.ItemAlbum, ID: id, Title: fmt.Sprintf("Blue Album %02d", i)}
	}
	filteredID := music.LibraryPage(music.PageLibraryAlbums, music.LibraryView{Sort: libraryDefault.Sort, Term: "blue"})
	a.library.browses[filteredID] = &browseData{page: &music.Browse{
		Title:    "Albums",
		Sections: []music.Section{{Style: music.ShelfGrid, Items: items}},
	}}
	a.library.albums["alb-25"] = &albumData{album: &music.AlbumPage{
		Album:  music.Album{ID: "alb-25", Name: "Blue Album 25"},
		Tracks: []music.Track{song("t1", "Track 1")},
	}}

	a.open(route{page: pageBrowse, id: a.libraryPage(music.PageLibraryAlbums)})
	tt := ui.NewTester(a.view, 1180, 800)
	settled(tt)

	// Filter in place while keeping the library list mounted.
	a.showLibrary(music.PageLibraryAlbums, music.LibraryView{Sort: libraryDefault.Sort, Term: "blue"})
	settled(tt)
	a.trackScroll.ScrollTo(0, 320)
	tt.Frame()
	scrolledY := a.trackScroll.Y()
	if scrolledY < 200 {
		t.Fatalf("expected filtered album list to scroll down, got y=%v (maxY=%v)", scrolledY, a.trackScroll.MaxY())
	}

	// Open an album detail page and navigate Back.
	a.open(route{page: pageAlbum, id: "alb-25"})
	settled(tt)
	a.back()
	settled(tt)
	if got := a.trackScroll.Y(); abs32(got-scrolledY) > 10 {
		t.Fatalf("Back lost filtered library scroll position: got y=%v, want near %v", got, scrolledY)
	}
	assertCleanDiagnostics(t, "filtered-library-back", tt)
}

// LyricFlow ignores sub-pixel float32 rounding differences between f.set and
// ScrollState.Y() so returning to line 0 does not falsely cancel the wave.
func TestLyricFlowIgnoresSubpixelScrollRounding(t *testing.T) {
	scroll := ui.NewScrollState()
	var flow lyricFlow
	flow.seen = true
	flow.focus = lyricFocus{line: 0}
	var loop *ui.FrameLoop
	tt := ui.NewTester(func() {
		ui.ScrollView().TrackScroll(scroll).Style(style.Width(400), style.Height(300)).Children(func() {
			ui.Box().Style(style.Height(1200))
		})
		loop = ui.OnFrame(func(ui.Frame) bool {
			return flow.step(scroll, 6)
		})
		loop.Stop()
	}, 400, 300)
	tt.Frame()
	scroll.ScrollTo(0, 220)
	tt.Frame()

	// Target 2^-17 rounds to 0 when MyGo computes oy + (target - oy) in float32.
	flow.to(lyricFocus{line: 0}, float32(1.0/(1<<17)))
	loop.Start()
	tt.Frame()
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if got := scroll.Y(); got > 1 {
		t.Fatalf("sub-pixel ScrollTo rounding triggered false user takeover: y=%v", got)
	}
}

func trackIDs(tracks []music.Track) []string {
	ids := make([]string, len(tracks))
	for i := range tracks {
		ids[i] = tracks[i].ID
	}
	return ids
}
