package app

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

func cloneRGBA(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func regionDiffPixels(a, b *image.RGBA, x0, x1, y0, y1 int) int {
	ab := a.Bounds()
	x0, y0 = max(x0, ab.Min.X), max(y0, ab.Min.Y)
	x1, y1 = min(x1, ab.Max.X), min(y1, ab.Max.Y)
	diff := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			o := a.PixOffset(x, y)
			if a.Pix[o] != b.Pix[o] || a.Pix[o+1] != b.Pix[o+1] || a.Pix[o+2] != b.Pix[o+2] {
				diff++
			}
		}
	}
	return diff
}

func countRedInRect(img *image.RGBA, x0, x1, y0, y1 int) int {
	b := img.Bounds()
	x0, y0 = max(x0, b.Min.X), max(y0, b.Min.Y)
	x1, y1 = min(x1, b.Max.X), min(y1, b.Max.Y)
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			o := img.PixOffset(x, y)
			if img.Pix[o] > 180 && img.Pix[o+1] < 80 && img.Pix[o+2] < 80 {
				n++
			}
		}
	}
	return n
}

// TestMiniCoverHidesDuringGrowFromCoverFlight verifies that the player bar's
// mini-cover actually hides while Now Playing grows out of it and shrinks back
// into it (instead of reading non-reactive a.npT and leaving a duplicate cover).
func TestMiniCoverHidesDuringGrowFromCoverFlight(t *testing.T) {
	a := newTestApp()
	a.settings.GrowFromCover = true
	tr := song("1", "迷星叫", "MyGO!!!!!")
	tr.Album.ImageURL = "cover:red"
	bmp := solidBitmap(style.RGB(230, 30, 30))
	a.art.art[sized("cover:red", 120)] = &artwork{bmp: bmp, tint: style.RGB(230, 30, 30)}
	a.art.art[sized("cover:red", 600)] = &artwork{bmp: bmp, tint: style.RGB(230, 30, 30)}
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(nil)
	a.npPane.Set(paneQueue)

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetScale(1)
	tt.SetDark(false)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()

	from := a.npFromRect(1200, 800)
	// At rest closed, the red mini-cover is visible in the bar.
	if red := countRedInRect(tt.Image(), int(from.X+4), int(from.X+from.W-4), int(from.Y+4), int(from.Y+from.H-4)); red < 100 {
		t.Fatalf("expected red mini-cover at rest, got %d red pixels in %+v", red, from)
	}

	// Open Now Playing and advance partway so the flying cover has moved up
	// above the player bar while the bottom clip edge exposes the bar behind it.
	a.nowPlaying.Set(true)
	tt.Frame()
	checkedOpen := false
	for range 15 {
		tt.Advance(16 * time.Millisecond)
		if tVal := a.npTVal(); tVal > 0.35 && tVal < 0.85 {
			// The bottom-left bar cover slot sits outside the shrinking/growing
			// flying cover once the flying cover has climbed partway up.
			if red := countRedInRect(tt.Image(), int(from.X+4), int(from.X+from.W-4), int(from.Y+4), int(from.Y+from.H-4)); red > 0 {
				t.Fatalf("open flight (t=%.2f): found %d red pixels in bar mini-cover slot %+v", tVal, red, from)
			}
			checkedOpen = true
			break
		}
	}
	if !checkedOpen {
		t.Fatalf("did not sample mid-open flight (npT=%.2f)", a.npTVal())
	}

	// Settle open, then close and confirm mini-cover stays hidden mid-close too.
	tt.Advance(time.Second)
	tt.Frame()
	a.nowPlaying.Set(false)
	tt.Frame()
	checkedClose := false
	for range 15 {
		tt.Advance(16 * time.Millisecond)
		if tVal := a.npTVal(); tVal > 0.35 && tVal < 0.85 {
			if red := countRedInRect(tt.Image(), int(from.X+4), int(from.X+from.W-4), int(from.Y+4), int(from.Y+from.H-4)); red > 0 {
				t.Fatalf("close flight (t=%.2f): found %d red pixels in bar mini-cover slot %+v", tVal, red, from)
			}
			checkedClose = true
			break
		}
	}
	if !checkedClose {
		t.Fatalf("did not sample mid-close flight (npT=%.2f)", a.npTVal())
	}

	// Once closed, the bar's red mini-cover returns.
	tt.Advance(time.Second)
	tt.Frame()
	if red := countRedInRect(tt.Image(), int(from.X+4), int(from.X+from.W-4), int(from.Y+4), int(from.Y+from.H-4)); red < 100 {
		t.Fatalf("expected red mini-cover to return after close, got %d red pixels", red)
	}
}

// TestSettingsRetainsSegmentedAnimationAndScroll verifies that changing a
// setting does not tear down the settings ScrollView, so segmented capsule
// springs animate smoothly and the scroll offset does not jump back to 0.
func TestSettingsRetainsSegmentedAnimationAndScroll(t *testing.T) {
	a := newTestApp()
	a.settings.Appearance = "system"
	a.settingsPage.Set("general")
	tt := ui.NewTester(a.settingsView, 780, 320)
	tt.SetScale(1)
	tt.SetDark(false)
	for range 10 {
		tt.Advance(40 * time.Millisecond)
	}

	// Locate the Appearance segmented control before toggling.
	sysBox, ok := tt.Find("System")
	if !ok {
		t.Fatalf("missing Appearance segmented control: %q", tt.Texts())
	}
	darkBox, ok := tt.Find("Dark")
	if !ok {
		t.Fatalf("missing Dark segment: %q", tt.Texts())
	}
	x0, y0 := int(sysBox.X)-4, int(sysBox.Y)-4
	x1, y1 := int(darkBox.X+darkBox.W)+4, int(darkBox.Y+darkBox.H)+4

	// Switch to Dark via click on the main thread (mygo.Theme.SetSource
	// requires the main thread) and verify the capsule animates over frames.
	defer onMainThread(func() {
		a.settings.Appearance = "system"
		a.settings.applyAppearance()
	})
	var clickErr error
	onMainThread(func() {
		clickErr = tt.Click("Dark")
	})
	if clickErr != nil {
		t.Fatal(clickErr)
	}
	tt.Advance(16 * time.Millisecond)
	img16 := cloneRGBA(tt.Image())
	tt.Advance(64 * time.Millisecond)
	img80 := cloneRGBA(tt.Image())
	for range 15 {
		tt.Advance(40 * time.Millisecond)
	}
	imgEnd := cloneRGBA(tt.Image())

	mid := regionDiffPixels(img16, img80, x0, x1, y0, y1)
	tail := regionDiffPixels(img80, imgEnd, x0, x1, y0, y1)
	if mid == 0 || tail == 0 {
		t.Fatalf("Appearance segmented capsule snapped instead of animating: 16->80=%d, 80->end=%d", mid, tail)
	}

	// Scroll all the way to the bottom on Advanced (so "Grow From the Cover"
	// is visible regardless of platform font metrics) and toggle a switch:
	// scroll position must be retained.
	a.settingsPage.Set("advanced")
	tt.Frame()
	tt.Scroll(ui.Point{X: 500, Y: 200}, 0, 2000)
	tt.Frame()
	if !a.settingsUnderTop.Peek() {
		t.Fatal("expected Advanced settings to scroll past top before toggling")
	}
	if err := tt.Click("Grow From the Cover"); err != nil {
		t.Fatalf("failed to click switch after scrolling: %v in %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.settingsUnderTop.Peek() {
		t.Fatal("toggling a settings switch reset the settings scroll position back to top")
	}
}

// TestBrowseListItemIsComparable ensures browseListItem remains comparable at
// compile time so ui.List retains mounted shelf rows across pagination and
// unrelated refreshes, while coverSig invalidates rows when onCoversReady
// backfills a playlist cover URL in place.
func TestBrowseListItemIsComparable(t *testing.T) {
	var a, b browseListItem
	if a != b {
		t.Fatal("zero browseListItem values should be equal")
	}
	secs := []music.Section{{
		Style: music.ShelfSquare,
		Items: []music.Item{{Kind: music.ItemPlaylist, ID: "p1", Title: "Late Cover"}},
	}}
	row := browseRow{kind: rowShelf, section: 0}
	before := browseRowCoverSig(secs, row)
	secs[0].Items[0].ImageURL = "file:///tmp/late-cover.jpg"
	after := browseRowCoverSig(secs, row)
	if before == after {
		t.Fatal("expected browseRowCoverSig to change when a playlist cover URL is filled in place")
	}
}

// TestQueuePaneRetainsScrollAcrossPlayRev verifies that toggling play/pause
// (bumping playRev) in Now Playing's Up Next queue does not rebuild the list or
// lose the user's scroll position.
func TestQueuePaneRetainsScrollAcrossPlayRev(t *testing.T) {
	a := newTestApp()
	tracks := make([]music.Track, 40)
	for i := range tracks {
		tracks[i] = song(string(rune('a'+i%26))+string(rune('0'+i/26)), "Track "+string(rune('A'+i%26))+string(rune('0'+i/26)))
	}
	a.pl.Cue(tracks)
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()

	a.queueScroll.ScrollTo(0, 400)
	tt.Frame()
	before := a.queueScroll.Y()
	if before < 200 {
		t.Fatalf("expected queue to scroll to ~400, got %.1f", before)
	}

	a.bumpPlay()
	tt.Frame()
	after := a.queueScroll.Y()
	if after < 200 {
		t.Fatalf("playRev bump reset queue scroll from %.1f to %.1f", before, after)
	}
}

// TestAlbumPageLibraryButtonRetainsMorphAcrossDetailRev verifies that adding an
// album to the library smoothly animates its libraryButton width across frames
// even though setInLibrary also bumps detailRev.
func TestAlbumPageLibraryButtonRetainsMorphAcrossDetailRev(t *testing.T) {
	a := albumApp()
	fake(a).addToLibrary = func(kind, id string, on bool) error { return nil }
	page := a.albums["1440755169"].album
	page.Album.Saved = false
	for i := range page.Tracks {
		page.Tracks[i].Saved, page.Tracks[i].SavedKnown = false, true
	}

	tt := ui.NewTester(a.view, 1180, 900)
	tt.SetScale(1)
	tt.SetDark(false)
	for range 10 {
		tt.Advance(40 * time.Millisecond)
	}
	beforeBox, ok := tt.Find("Add to Library")
	if !ok {
		t.Fatalf("missing Add to Library button: %q", tt.Texts())
	}
	if err := tt.Click("Add to Library"); err != nil {
		t.Fatal(err)
	}
	// Trigger an extra unrelated detailRev bump mid-morph.
	a.bumpDetail()
	tt.Advance(48 * time.Millisecond)
	midBox, ok := tt.Find("Favorite")
	if !ok {
		t.Fatalf("expected Favorite button during morph: %q", tt.Texts())
	}
	tt.Advance(600 * time.Millisecond)
	endBox, ok := tt.Find("Favorite")
	if !ok {
		t.Fatalf("expected Favorite button after morph: %q", tt.Texts())
	}
	if midBox.W <= endBox.W+2 || midBox.W >= beforeBox.W-2 {
		t.Fatalf("libraryButton width did not morph smoothly across detailRev: before=%.1f mid=%.1f end=%.1f",
			beforeBox.W, midBox.W, endBox.W)
	}
}

// TestCoverWallRetainsRowSwayAcrossPan verifies that panning the cover wall
// past a visible row/column boundary does not recreate remaining rows and reset
// their sway animation.
func TestCoverWallRetainsRowSwayAcrossPan(t *testing.T) {
	a, tt := wallApp(t, 300, 0)
	a.pl.Hold(0) // playing so rows sway
	var swayBefore float32
	for range 10 {
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		r := find(t, tt, "歌005")
		swayBefore = r.X - (a.wallState.shown.Peek().X + a.wallState.pan.Peek().X + 5*wallPitch)
		if abs32(swayBefore) > 8 {
			break
		}
	}
	if abs32(swayBefore) <= 8 {
		t.Fatalf("expected row to be swaying before pan, got %.2f", swayBefore)
	}

	// Pan horizontally by more than one column pitch so visible columns shift
	// while row 0 and tile 歌005 stay in view.
	pan := a.wallState.pan.Peek()
	a.wallState.pan.Set(ui.Point{X: pan.X - wallPitch - 20, Y: pan.Y})
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	rAfter := find(t, tt, "歌005")
	swayAfter := rAfter.X - (a.wallState.shown.Peek().X + a.wallState.pan.Peek().X + 5*wallPitch)
	if abs32(swayAfter-swayBefore) > 6 {
		t.Fatalf("panning across column boundary reset row sway: before=%.2f after=%.2f", swayBefore, swayAfter)
	}
}
