package applemusic

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	amplayback "github.com/SyngUp/amcore-hiro-go/playback"

	"ringo/internal/music"
	"ringo/internal/player"
	mvvideo "ringo/internal/video"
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

// Opt-in live Music Video FairPlay Enhanced HLS resolution and loopback
// decrypted segment smoke against an isolated copy of a test account.
func TestLiveMusicVideoResolve(t *testing.T) {
	if os.Getenv("LIVE_BENCH") != "1" {
		t.Skip("set LIVE_BENCH=1 and APPLE_MUSIC_NATIVE_DIR to run the live MV smoke")
	}
	s := livePlaybackSource(t)
	s.stopWarming()

	// Find a real catalog music video via search so the test works in any storefront.
	res, err := s.Browse(music.PageSearch + "YOASOBI")
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	var mvID, mvTitle string
	for _, sec := range res.Sections {
		for _, it := range sec.Items {
			if it.Kind == music.ItemVideo && it.Track != nil && isCatalogID(it.Track.ID) {
				mvID, mvTitle = it.Track.ID, it.Track.Name
				break
			}
		}
		if mvID != "" {
			break
		}
	}
	if mvID == "" {
		t.Fatal("no catalog music video found in search results")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rv, err := s.ResolveVideo(ctx, music.VideoRequest{ID: mvID, Quality: "best", Enhanced: true})
	if err != nil {
		t.Fatalf("ResolveVideo(%s) failed: %v", mvID, err)
	}
	t.Logf("[mv-live] id=%s title=%q protocol=%s quality=%s codec=%s streams=%d audio=%d subs=%d",
		mvID, mvTitle, rv.Protocol, rv.Quality, rv.Codec, len(rv.Streams), len(rv.AudioTracks), len(rv.Subtitles))

	if rv.Protocol != "hls" && rv.Protocol != "classic" {
		t.Fatalf("expected full hls or classic MV stream, got protocol=%q fallback=%q", rv.Protocol, rv.FallbackReason)
	}
	var (
		u    string
		stop func()
	)
	if rv.Protocol == "hls" {
		u, stop, err = mvvideo.StartHLS(ctx, rv.HLS, mvvideo.HLSStreamOptions{HTTPClient: rv.HTTPClient})
	} else {
		u, stop, err = mvvideo.StartClassic(ctx, rv.MediaURL, rv.FileSize, rv.ClassicKeys, rv.HTTPClient, &mvvideo.InitCache{})
	}
	if err != nil {
		t.Fatalf("start loopback failed: %v", err)
	}
	defer stop()

	fetch := func(target string) []byte {
		t.Helper()
		resp, err := http.Get(target)
		if err != nil {
			t.Fatalf("GET %s: %v", target, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status %d", target, resp.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			t.Fatalf("read %s: %v", target, err)
		}
		return b
	}
	if rv.Protocol == "hls" {
		base := strings.TrimSuffix(u, "master.m3u8")
		master := string(fetch(u))
		if !strings.Contains(master, "#EXTM3U") || !strings.Contains(master, "video/index.m3u8") {
			t.Fatalf("unexpected master.m3u8:\n%s", master)
		}
		vInit := fetch(base + "video/init.mp4")
		vSeg0 := fetch(base + "video/0.m4s")
		aInit := fetch(base + "audio/init.mp4")
		aSeg0 := fetch(base + "audio/0.m4s")
		if len(vInit) == 0 || len(vSeg0) == 0 || len(aInit) == 0 || len(aSeg0) == 0 {
			t.Fatalf("empty HLS bytes: vInit=%d vSeg0=%d aInit=%d aSeg0=%d", len(vInit), len(vSeg0), len(aInit), len(aSeg0))
		}
		t.Logf("[mv-live] loopback OK: vInit=%d vSeg0=%d aInit=%d aSeg0=%d", len(vInit), len(vSeg0), len(aInit), len(aSeg0))
	}
}
