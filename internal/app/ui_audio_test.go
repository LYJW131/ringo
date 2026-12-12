package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SyngUp/amcore-hiro-go/playback"
	"github.com/SyngUp/amcore-hiro-go/player/audio"
	"github.com/egoist/mygo/ui"
)

type recordingPreferences struct {
	*fakeSource
	last playback.QualityPolicy
}

func (s *recordingPreferences) SetQualityPolicy(q playback.QualityPolicy) { s.last = q }

// Choosing a preference affects the source or the running engine and survives a restart.
func TestPlaybackChoicesReachTheSourceAndEngine(t *testing.T) {
	a := newTestApp()
	defer a.pl.Close()
	src := &recordingPreferences{fakeSource: newFakeSource()}
	a.src, a.pl.Source = src, src
	a.settings.QualityPolicy.MaxSampleRate = 48000
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settingsPage.Set("playback")
	tt := ui.NewTester(a.settingsView, 780, 900)
	settled(tt)
	choose := func(shown, option string) {
		t.Helper()
		for _, label := range []string{shown, option} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			settled(tt)
		}
	}
	choose("Prefer Quality", "Exact Quality")
	if src.last.Mode != playback.Strict || src.last.MaxSampleRate != 48000 {
		t.Fatalf("source got %+v", src.last)
	}
	choose("Exact Quality", "Prefer Stability")
	choose("Gapless", "6 seconds")
	choose("Flat", "Bass Boost")
	if !a.pl.SignalPath().DSP {
		t.Fatal("engine did not apply the EQ")
	}
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var saved settings
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if src.last.Mode != playback.PreferStability || saved.QualityPolicy != src.last || saved.CrossfadeSeconds != 6 || saved.Equalizer != "bass" {
		t.Fatalf("changed preferences didn't survive: %+v", saved)
	}
	choose("Bass Boost", "Flat")
	if a.pl.SignalPath().DSP {
		t.Fatal("flat still processes samples")
	}
	b := newTestApp()
	defer b.pl.Close()
	b.settings = saved
	b.applyAudioSettings()
	if !b.pl.SignalPath().DSP {
		t.Fatal("restart did not restore the EQ")
	}
}

// If a selected route fails to open, the control returns to the device actually in use.
func TestFailedOutputSelectionKeepsTheCurrentRoute(t *testing.T) {
	a := newTestApp()
	defer a.pl.Close()
	posts := make(chan func(), 2)
	a.postFn = func(f func()) { posts <- f }
	a.outputs.devices = []audio.Device{{ID: "unavailable\x00", Name: "DAC"}, {ID: "absent\x00", Name: "DAC"}}
	before := audio.Status().DeviceID
	a.settingsPage.Set("playback")
	tt := ui.NewTester(a.settingsView, 780, 900)
	settled(tt)
	for _, label := range []string{"System Default", "DAC (2)"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	select {
	case apply := <-posts:
		apply()
	case <-time.After(2 * time.Second):
		t.Fatal("no device selection result")
	}
	settled(tt)
	if _, ok := tt.Find("System Default"); !ok || a.outputs.problem == "" || a.outputs.switching || audio.Status().DeviceID != before {
		t.Fatalf("failed switch changed the device, feedback=%q", a.outputs.problem)
	}
}
