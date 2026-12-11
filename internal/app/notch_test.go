package app

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/SyngUp/amcore-hiro-go/player/audio"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// The notch, turned off, shows itself as the first song plays, and only
// then; its button keeps it on.
func TestNotchGreetsOnce(t *testing.T) {
	macOnly(t)
	a := newTestApp()
	n := &notch{a: a, w0: 200, h0: 32, winW: notchOpenW + 60, winH: 240}
	a.notch = n
	a.pl.Cue([]music.Track{{ID: "7", Name: "宝船", Duration: 200000}})
	a.syncWindows()
	if n.hello {
		t.Fatal("greeted before the song played")
	}
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	a.pl.Attach(out)
	defer out.Close()
	a.syncWindows()
	if !n.hello || !a.settings.NotchGreeted {
		t.Fatal("did not greet as the song played")
	}

	tt := ui.NewTester(n.view, n.winW, n.winH)
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("Turn On the Notch Player"); err != nil {
		t.Fatal(err)
	}
	if !a.settings.Notch || n.hello {
		t.Fatalf("kept: notch %v, greeting %v", a.settings.Notch, n.hello)
	}

	// Turned off again, it does not greet the next song.
	a.settings.Notch = false
	a.pl.Cue([]music.Track{{ID: "8", Name: "下一首", Duration: 200000}})
	a.pl.Attach(out)
	a.syncWindows()
	if n.hello {
		t.Error("greeted twice")
	}
}

// The pointer resting on the greeting leaves it as it is, so its button can
// be clicked. It used to open the player, which hid the button, and leaving
// brought it back only to open again as the pointer came back to it.
func TestNotchGreetingKeptUnderPointer(t *testing.T) {
	macOnly(t)
	a := newTestApp()
	n := &notch{a: a, real: true, w0: 185, h0: 32, winW: notchOpenW + 60, winH: 240}
	a.notch = n
	a.pl.Cue([]music.Track{{ID: "7", Name: "宝船", Duration: 200000}})
	n.greet()
	if !n.hello {
		t.Fatal("did not greet")
	}

	defer func(f func() mygo.Point) { cursorPoint = f }(cursorPoint)
	cursorPoint = func() mygo.Point {
		return mygo.Point{X: int(n.screenX + n.winW/2 + 120), Y: int(n.screenY + n.h0 + 28)}
	}
	n.poll()
	n.enteredAt = n.lastInside.Add(-time.Second) // as if it had rested there
	n.poll()
	if n.open {
		t.Fatal("opened the player over the greeting")
	}

	tt := ui.NewTester(n.view, n.winW, n.winH)
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("Turn On the Notch Player"); err != nil {
		t.Fatal(err)
	}
	if !a.settings.Notch || n.hello {
		t.Fatalf("kept: notch %v, greeting %v", a.settings.Notch, n.hello)
	}
}

// With MM_FRAMES set, saves the notch as it greets, growing and grown.
func TestFirstUseFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	a := newTestApp()
	n := &notch{a: a, real: true, w0: 185, h0: 32, winW: notchOpenW + 60, winH: 240}
	a.notch = n
	a.pl.Cue([]music.Track{{ID: "7", Name: "NAINAINAI", Artists: []music.Artist{{Name: "ATARASHII GAKKO!"}}, Duration: 193877}})
	main := ui.NewTester(a.view, 1200, 800) // for the app's colors
	main.Frame()
	tt := ui.NewTester(n.view, n.winW, n.winH)
	tt.Frame()
	n.greet()
	for _, ms := range []int{120, 600} {
		tt.Advance(time.Duration(ms) * time.Millisecond)
		tt.Frame()
		saveFrame(t, dir, fmt.Sprintf("notch-hello-%d.png", ms), tt.Image())
	}
}

// Activity wings show beside the notch while music plays and tuck back in
// after notchPauseGrace paused: they used to stay out forever once a track
// had been cued, covering menu bar icons beside the housing.
func TestNotchActivityTucksAfterPause(t *testing.T) {
	now := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)
	defer func(f func() time.Time) { notchNow = f }(notchNow)
	notchNow = func() time.Time { return now }
	defer func(f func() mygo.Point) { cursorPoint = f }(cursorPoint)
	cursorPoint = func() mygo.Point { return mygo.Point{X: 0, Y: 500} }

	a := newTestApp()
	a.settings.Notch, a.settings.NotchActivity = true, true
	n := &notch{a: a, real: true, w0: 185, h0: 32, winW: notchOpenW + 60, winH: 240}
	a.notch = n
	a.pl.Cue([]music.Track{{ID: "7", Name: "宝船", Duration: 200000}})

	// A restored paused session does not claim space beside the notch.
	if w, _ := n.target(); w != n.w0 || n.activity {
		t.Fatalf("paused before playing: w=%v activity=%v", w, n.activity)
	}

	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	a.pl.Attach(out)
	defer out.Close()

	wingsW := n.w0 + 2*max(0, n.h0-12) + 20
	if w, _ := n.target(); w != wingsW || !n.activity {
		t.Fatalf("while playing: w=%v want %v, activity=%v", w, wingsW, n.activity)
	}

	// Pausing keeps the wings during the grace period, and resuming resets it.
	a.pl.TogglePlay()
	if w, _ := n.target(); w != wingsW {
		t.Fatalf("just paused: w=%v want %v", w, wingsW)
	}
	now = now.Add(notchPauseGrace - time.Second)
	if w, _ := n.target(); w != wingsW {
		t.Fatalf("within grace period: w=%v want %v", w, wingsW)
	}

	a.pl.TogglePlay() // resume
	if w, _ := n.target(); w != wingsW || !n.pausedAt.IsZero() {
		t.Fatalf("resumed: w=%v pausedAt=%v", w, n.pausedAt)
	}
	a.pl.TogglePlay() // pause again
	n.target()
	now = now.Add(notchPauseGrace - 5*time.Second)
	if w, _ := n.target(); w != wingsW {
		t.Fatalf("within reset grace period: w=%v want %v", w, wingsW)
	}

	// Past the grace period, the wings tuck back into the housing.
	now = now.Add(5 * time.Second)
	if w, _ := n.target(); w != n.w0 || n.activity {
		t.Fatalf("past grace period: w=%v want %v, activity=%v", w, n.w0, n.activity)
	}

	// Resting the pointer over the housing still opens the mini player.
	cursorPoint = func() mygo.Point {
		return mygo.Point{X: int(n.screenX + n.winW/2), Y: int(n.screenY + n.h0/2)}
	}
	n.poll()
	n.enteredAt = n.lastInside.Add(-time.Second)
	n.poll()
	if !n.open {
		t.Fatal("hovering the tucked housing did not open the player")
	}
	if w, _ := n.target(); w != notchOpenW {
		t.Fatalf("opened while paused: w=%v want %v", w, notchOpenW)
	}

	// Resuming from there brings the wings back once the pointer leaves.
	a.pl.TogglePlay()
	n.syncActivity()
	cursorPoint = func() mygo.Point { return mygo.Point{X: 0, Y: 500} }
	n.lastInside = time.Now().Add(-time.Second)
	n.poll()
	if n.open {
		t.Fatal("did not close after pointer left")
	}
	if w, _ := n.target(); w != wingsW || !n.activity {
		t.Fatalf("after resuming: w=%v want %v, activity=%v", w, wingsW, n.activity)
	}

	// Pausing and expiring while hovered keeps the player open until the
	// pointer leaves, then tucks straight back into the housing.
	n.open = true
	a.pl.TogglePlay()
	n.syncActivity()
	now = now.Add(notchPauseGrace)
	if w, _ := n.target(); w != notchOpenW || n.activity {
		t.Fatalf("expired while open: w=%v want %v, activity=%v", w, notchOpenW, n.activity)
	}
	n.open = false
	if w, _ := n.target(); w != n.w0 {
		t.Fatalf("closed after expiring: w=%v want %v", w, n.w0)
	}
}

// The collapsed notch window uses a compact backing frame that fits the
// activity wings and flares while staying much smaller than the expanded panel,
// and expands to the full frame before opening.
func TestNotchCompactSizeFitsWings(t *testing.T) {
	a := newTestApp()
	a.settings.Notch, a.settings.NotchActivity = true, true
	n := &notch{a: a, real: true, w0: 185, h0: 37}
	a.notch = n
	a.pl.Cue([]music.Track{coveredSong(a)})
	a.pl.Hold(10 * time.Second)
	tw, th := n.target()
	cw, ch := n.compactSize()
	if int(cw)%2 != 0 {
		t.Fatalf("compact width %v is not even", cw)
	}
	if cw < tw+20 || ch < th+6 {
		t.Fatalf("compact frame %vx%v too small for wings %vx%v", cw, ch, tw, th)
	}
	if cw*ch >= notchFullW*notchFullH/4 {
		t.Fatalf("compact frame %vx%v did not shrink meaningfully below %vx%v", cw, ch, notchFullW, notchFullH)
	}
	n.winW, n.winH = cw, ch
	n.ensureFullFrame()
	if n.winW != notchFullW || n.winH != notchFullH {
		t.Fatalf("ensureFullFrame left %vx%v, want %vx%v", n.winW, n.winH, notchFullW, notchFullH)
	}
}

// With MM_FRAMES set, saves the notch's activity wings playing, tucking in
// after pause, opening on hover while tucked, and returning on resume.
func TestNotchActivityFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	now := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)
	defer func(f func() time.Time) { notchNow = f }(notchNow)
	notchNow = func() time.Time { return now }

	a := newTestApp()
	a.settings.Notch, a.settings.NotchActivity = true, true
	n := &notch{a: a, real: true, w0: 185, h0: 32, winW: notchOpenW + 60, winH: 240}
	a.notch = n
	a.pl.Cue([]music.Track{coveredSong(a)})
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	a.pl.Attach(out)
	defer out.Close()

	main := ui.NewTester(a.view, 1200, 800)
	main.Frame()
	tt := ui.NewTester(n.view, n.winW, n.winH)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	saveFrame(t, dir, "notch-activity-playing.png", tt.Image())

	a.pl.TogglePlay()
	tt.Frame()
	now = now.Add(notchPauseGrace)
	tt.Frame()
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	saveFrame(t, dir, "notch-activity-tucking-160.png", tt.Image())
	tt.Advance(time.Second)
	tt.Frame()
	saveFrame(t, dir, "notch-activity-paused-tucked.png", tt.Image())

	n.open = true
	n.bump()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	saveFrame(t, dir, "notch-activity-paused-hover.png", tt.Image())

	a.pl.TogglePlay()
	n.open = false
	n.bump()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	saveFrame(t, dir, "notch-activity-resumed.png", tt.Image())
}

// macOnly skips a test of the greeting, which only macOS shows: the notch
// is a Mac's.
func macOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("the notch greets only on macOS")
	}
}
