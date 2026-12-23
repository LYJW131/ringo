package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// Lyric size settings clamp invalid values back to 100% and scale lyric layout
// live when changed.
func TestLyricTextSizeSetting(t *testing.T) {
	a := newTestApp()
	if got := a.settings.lyricSizePercent(); got != 100 {
		t.Fatalf("default lyricSizePercent = %d, want 100", got)
	}
	a.settings.LyricSize = 130
	if got := a.settings.lyricSizeScale(); got != 1.3 {
		t.Fatalf("lyricSizeScale(130) = %v, want 1.3", got)
	}
	a.settings.LyricSize = 999
	if got := a.settings.lyricSizePercent(); got != 100 {
		t.Fatalf("out-of-range lyricSizePercent = %d, want 100", got)
	}
}

// Stalled online playback switches the player bar subtitle from Buffering… to
// Slow connection… after 4s and clears immediately once playback settles.
func TestSlowConnectionStallNotice(t *testing.T) {
	a := newTestApp()
	unblock := make(chan struct{})
	defer close(unblock)
	fake(a).stream = func(string, string) (*music.Stream, error) {
		<-unblock
		return nil, music.ErrUnavailable
	}
	tr := music.Track{
		ID:       "s1",
		Name:     "Slow Song",
		Artists:  []music.Artist{{Name: "Artist"}},
		Duration: 180000,
	}
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()

	a.pl.PlayTrack([]music.Track{tr}, 0, music.Origin{})
	tt.Frame()
	if !tt.HasText("Buffering…") {
		t.Fatal("expected initial Buffering… subtitle")
	}

	tt.Advance(2 * time.Second)
	tt.Frame()
	if a.playStalled.Peek() {
		t.Fatal("stalled notice appeared before 4s startup threshold")
	}

	tt.Advance(2500 * time.Millisecond)
	tt.Frame()
	if !a.playStalled.Peek() || !tt.HasText("Slow connection…") {
		t.Fatal("expected Slow connection… after 4s initial load")
	}

	// Clearing loading clears the stalled indicator immediately.
	a.pl.ReleaseAccount()
	tt.Frame()
	if a.playStalled.Peek() {
		t.Fatal("stalled indicator did not clear after playback stopped")
	}
}
