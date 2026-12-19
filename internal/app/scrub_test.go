package app

import (
	"testing"
	"time"

	"github.com/SyngUp/amcore-hiro-go/player/audio"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// Dragging the progress bar seeks once, where it is let go: not as the
// pointer moves, even off the thin bar, and not to the end, which would
// play the next song, before it is let go.
func TestScrubSeeksOnRelease(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("7", "宝船"), {ID: "8", Name: "下一首"}})
	a.pl.SetLyrics(nil)
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	bar, ok := tt.Find("Playback Progress")
	if !ok {
		t.Fatal("no progress bar")
	}
	y := bar.Y + bar.H/2
	at := func(f float32) float32 { return bar.X + bar.W*f }

	tt.Press(ui.Point{X: at(0.25), Y: y}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: at(0.6), Y: y - 40}) // off the bar, above it
	tt.Frame()
	tt.MoveTo(ui.Point{X: at(1) + 30, Y: y + 30}) // past its end, below it
	tt.Frame()
	if pos := a.pl.Position(); pos > 10*time.Second {
		t.Fatalf("seeked to %v while dragging", pos)
	}
	if a.pl.Current().ID != "7" {
		t.Fatal("went to the next song while dragging")
	}
	tt.MoveTo(ui.Point{X: at(0.6), Y: y - 40})
	tt.Frame()
	tt.Release(ui.Point{X: at(0.6), Y: y - 40})
	tt.Frame()
	tt.Frame()
	if pos := a.pl.Position(); pos < 110*time.Second || pos > 130*time.Second {
		t.Errorf("let go at 60%%, at %v", pos)
	}
}

// Neither a canceled drag nor one held over a new play of the same song seeks.
func TestScrubCancelAndReplacement(t *testing.T) {
	a := newTestApp()
	cue := func() {
		a.pl.Cue([]music.Track{song("7", "Track")})
		a.pl.Hold(10 * time.Second)
	}
	cue()
	tt := ui.NewTester(func() {
		a.scrubber(&a.barScrub, glassBar(4, 7), 20, nil)
	}, 300, 100)
	defer tt.Close()
	tt.Frame()
	bar, ok := tt.Find(T("Playback Progress"))
	if !ok || bar.W <= 0 {
		t.Fatal("no progress bar")
	}
	rev, posRev := a.playRev.Peek(), a.playPosRev.Peek()
	tt.Press(bar.Center(), 0)
	tt.CancelPress()
	if a.pl.Position() != 10*time.Second || a.playRev.Peek() != rev || a.playPosRev.Peek() != posRev {
		t.Fatal("canceled drag moved the playhead or published playback changes")
	}
	tt.Press(bar.Center(), 0)
	cue()
	tt.Frame()
	tt.MoveTo(ui.Point{X: bar.X + bar.W*0.75, Y: bar.Center().Y})
	tt.Release(bar.Center())
	if pos := a.pl.Position(); pos != 10*time.Second {
		t.Fatalf("old drag sought the new play to %v", pos)
	}
	tt.ClickAt(bar.Center())
	if pos := a.pl.Position(); pos != a.pl.Duration()/2 {
		t.Fatalf("next click sought to %v, want half the song", pos)
	}
}

// Pressing Right or Left on a focused scrubber steps from the live playhead
// position, not from zero or a previous manual drag.
func TestScrubArrowKeysSeekFromPlayhead(t *testing.T) {
	a := newTestApp()
	tr := song("7", "宝船")
	tr.Duration = 240_000
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(nil)
	a.pl.Hold(120 * time.Second)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	for range 30 {
		if tt.Focused("Playback Progress") {
			break
		}
		tt.Key(0, ui.KeyTab)
	}
	if !tt.Focused("Playback Progress") {
		t.Fatal("could not focus Playback Progress")
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if pos := a.pl.Position(); pos < 121*time.Second || pos > 125*time.Second {
		t.Fatalf("Right from 120s sought to %v, want ~122.4s", pos)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if pos := a.pl.Position(); pos < 119*time.Second || pos > 121*time.Second {
		t.Fatalf("Left back sought to %v, want ~120s", pos)
	}
}
