package applemusic

import (
	"os"
	"testing"
	"time"

	amplayback "github.com/SyngUp/amcore-hiro-go/playback"

	"ringo/internal/music"
	"ringo/internal/player"
)

// Opt-in live pre-release playback startup smoke through the real Ringo
// Source -> Player -> Cache stack against an isolated copy of a test account.
//
// Run with:
//
//	LIVE_BENCH=1 APPLE_MUSIC_NATIVE_DIR=/path/to/test-account \
//	  go test -v -run TestLivePlaybackStart ./internal/applemusic
func TestLivePlaybackStart(t *testing.T) {
	if os.Getenv("LIVE_BENCH") != "1" {
		t.Skip("set LIVE_BENCH=1 and APPLE_MUSIC_NATIVE_DIR to run the live playback startup smoke")
	}
	s := livePlaybackSource(t)
	s.stopWarming()
	loop := newE2ELoop(t)
	cache := player.NewCache(t.TempDir(), 512<<20)

	p := player.New(loop.post)
	p.Quiet = loop.post
	p.Source = s
	p.SetHTTPClient(s.StreamHTTPClient())
	p.Quality = func() string { return "hires" }
	p.Cache = cache
	loop.do(func() { p.SetVolume(0) })
	t.Cleanup(func() { loop.do(p.Close) })

	page, err := s.Album("1440857781")
	if err != nil || len(page.Tracks) <= firstFew {
		page, err = s.Album("1783644603")
		if err != nil || len(page.Tracks) <= firstFew {
			t.Fatalf("browse catalog album failed: %T", err)
		}
	}
	// Pick a track past firstFew so s.pump() hasn't already prepared it.
	pick := firstFew
	tr := page.Tracks[pick]

	playAndTime := func(label string, tracks []music.Track, idx int) time.Duration {
		t.Helper()
		t0 := time.Now()
		loop.do(func() { p.PlayQueue(tracks, idx, music.Origin{}) })
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			var playing, ready, loading bool
			var pos time.Duration
			var errText string
			var info *music.Stream
			loop.do(func() {
				playing = p.Playing()
				ready = p.Ready()
				loading = p.Loading()
				pos = p.Position()
				errText = p.Err()
				info = p.Stream()
			})
			if errText != "" {
				t.Fatalf("%s playback failed: %s", label, errText)
			}
			if playing && ready && !loading && pos >= 50*time.Millisecond {
				dt := time.Since(t0)
				q, rate, bits := "", 0, 0
				if info != nil {
					q, rate, bits = info.Quality, info.SampleRate, info.BitDepth
				}
				t.Logf("[%s] id=%s quality=%s rate=%d/%d firstPlay=%dms", label, tracks[idx].ID, q, rate, bits, dt.Milliseconds())
				return dt
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("%s timed out waiting for playback to advance", label)
		return 0
	}

	playAndTime("cold-album-enhancedHls", page.Tracks, pick)

	scopedID := amplayback.ScopedID(s.PlaybackCacheScope("hires"), tr.ID)
	deadline := time.Now().Add(25 * time.Second)
	for !cache.Has(scopedID, "hires") && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if !cache.Has(scopedID, "hires") {
		t.Fatalf("track %s did not register as Hi-Res cache hit after cold play", tr.ID)
	}

	playAndTime("replay-hires-cache", []music.Track{tr}, 0)
}
