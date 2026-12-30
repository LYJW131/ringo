package video

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	mp4ff "github.com/Eyevinn/mp4ff/mp4"
	"github.com/SyngUp/amcore-hiro-go/hls/fmp4"
)

// StartHLS serves master and media VOD playlists with #EXT-X-START, streams
// init and media segments from the upstream CDN, and closes cleanly on stop.
func TestStartHLSLoopbackPlaylistsSegmentsAndStop(t *testing.T) {
	t.Parallel()

	var initBuf bytes.Buffer
	if err := mp4ff.CreateEmptyInit().Encode(&initBuf); err != nil {
		t.Fatal(err)
	}
	initBytes := initBuf.Bytes()

	payloads := map[string][]byte{
		"/init.mp4": initBytes,
		"/v0.m4s":   []byte("video-segment-0"),
		"/v1.m4s":   []byte("video-segment-1"),
		"/v2.m4s":   []byte("video-segment-2"),
		"/a0.m4s":   []byte("audio-segment-0"),
		"/a1.m4s":   []byte("audio-segment-1"),
		"/a2.m4s":   []byte("audio-segment-2"),
	}
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := payloads[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer cdn.Close()

	plan := &fmp4.Plan{
		Bandwidth: 4_000_000,
		Video: fmp4.Track{
			Codec: "avc1.640028",
			Init:  fmp4.Piece{URL: cdn.URL + "/init.mp4"},
			Segments: []fmp4.Piece{
				{URL: cdn.URL + "/v0.m4s", Duration: 6.0},
				{URL: cdn.URL + "/v1.m4s", Duration: 6.0},
				{URL: cdn.URL + "/v2.m4s", Duration: 4.5},
			},
		},
		Audio: fmp4.Track{
			Codec: "mp4a.40.2",
			Init:  fmp4.Piece{URL: cdn.URL + "/init.mp4"},
			Segments: []fmp4.Piece{
				{URL: cdn.URL + "/a0.m4s", Duration: 6.0},
				{URL: cdn.URL + "/a1.m4s", Duration: 6.0},
				{URL: cdn.URL + "/a2.m4s", Duration: 4.5},
			},
		},
	}

	masterURL, stop, err := StartHLS(t.Context(), plan, HLSStreamOptions{
		HTTPClient: cdn.Client(),
		InitCache:  &InitCache{},
		StartAt:    8250 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("StartHLS: %v", err)
	}
	defer stop()

	loopClient := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   5 * time.Second,
	}
	getBytes := func(rawURL string) []byte {
		t.Helper()
		resp, err := loopClient.Get(rawURL)
		if err != nil {
			t.Fatalf("GET %s: %v", rawURL, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d, want 200", rawURL, resp.StatusCode)
		}
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read %s: %v", rawURL, err)
		}
		return b
	}
	resolve := func(rel string) string {
		t.Helper()
		base, err := url.Parse(masterURL)
		if err != nil {
			t.Fatalf("parse masterURL %q: %v", masterURL, err)
		}
		ref, err := url.Parse(rel)
		if err != nil {
			t.Fatalf("parse rel %q: %v", rel, err)
		}
		return base.ResolveReference(ref).String()
	}

	masterBody := string(getBytes(masterURL))
	for _, want := range []string{
		"#EXTM3U",
		"#EXT-X-VERSION:7",
		"#EXT-X-START:TIME-OFFSET=8.250,PRECISE=YES",
		`CODECS="avc1.640028,mp4a.40.2"`,
		"BANDWIDTH=4000000",
		"audio/index.m3u8",
		"video/index.m3u8",
	} {
		if !strings.Contains(masterBody, want) {
			t.Fatalf("master playlist missing %q:\n%s", want, masterBody)
		}
	}

	for _, mediaRel := range []string{"video/index.m3u8", "audio/index.m3u8"} {
		body := string(getBytes(resolve(mediaRel)))
		for _, want := range []string{
			"#EXT-X-VERSION:7",
			"#EXT-X-TARGETDURATION:6",
			"#EXT-X-PLAYLIST-TYPE:VOD",
			"#EXT-X-START:TIME-OFFSET=8.250,PRECISE=YES",
			`#EXT-X-MAP:URI="init.mp4"`,
			"0.m4s",
			"1.m4s",
			"2.m4s",
			"#EXT-X-ENDLIST",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s missing %q:\n%s", mediaRel, want, body)
			}
		}
	}

	if got := getBytes(resolve("video/init.mp4")); !bytes.Equal(got, initBytes) {
		t.Fatalf("video/init.mp4 length = %d, want %d", len(got), len(initBytes))
	}
	for rel, want := range map[string]string{
		"video/1.m4s": "video-segment-1",
		"audio/1.m4s": "audio-segment-1",
		"video/2.m4s": "video-segment-2",
	} {
		if got := string(getBytes(resolve(rel))); got != want {
			t.Fatalf("GET %s = %q, want %q", rel, got, want)
		}
	}

	stop()
	stop() // Idempotent shutdown.

	resp, err := loopClient.Get(masterURL)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("loopback server still answered after stop: status %d", resp.StatusCode)
	}
}
