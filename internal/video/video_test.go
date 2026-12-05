package video

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testMasterPlaylist = `#EXTM3U
#EXT-X-VERSION:7
#EXT-X-I-FRAME-STREAM-INF:AVERAGE-BANDWIDTH=173111,BANDWIDTH=175343,CODECS="avc1.64001f",RESOLUTION=486x486,URI="trick.m3u8"
#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=362071,BANDWIDTH=403070,CODECS="avc1.64001f",FRAME-RATE=24.000,RESOLUTION=408x408
408.m3u8
#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=766367,BANDWIDTH=863074,CODECS="avc1.64001f",FRAME-RATE=24.000,RESOLUTION=486x486
486-low.m3u8
#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=1530132,BANDWIDTH=1727002,CODECS="avc1.64001f",FRAME-RATE=24.000,RESOLUTION=486x486
486-high.m3u8
#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=1549459,BANDWIDTH=1619026,CODECS="hvc1.2.20000000.L123.B0",FRAME-RATE=24.000,RESOLUTION=768x768
768-hevc.m3u8
#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=2109203,BANDWIDTH=2327896,CODECS="avc1.64001f",FRAME-RATE=24.000,RESOLUTION=768x768
768.m3u8
#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=3827361,BANDWIDTH=4138938,CODECS="avc1.640020",FRAME-RATE=24.000,RESOLUTION=1080x1080
1080.m3u8
`

// ChooseHTTP selects the smallest H.264 rendition covering the target size
// within maxW×maxH bounds, ignoring HEVC and trick-play variants.
func TestChooseHTTPByBounds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/master.m3u8" {
			_, _ = io.WriteString(w, testMasterPlaylist)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	v, err := ChooseHTTP(context.Background(), srv.Client(), "Ringo/1.0", srv.URL+"/master.m3u8", 450, 450, 486, 486)
	if err != nil {
		t.Fatalf("ChooseHTTP: %v", err)
	}
	if !strings.HasSuffix(v.URI, "/486-low.m3u8") || v.Width != 486 || v.Height != 486 {
		t.Fatalf("got %+v, want 486-low.m3u8", v)
	}
	// Target larger than maxW×maxH falls back to the largest rendition within bounds.
	v, err = ChooseHTTP(context.Background(), srv.Client(), "Ringo/1.0", srv.URL+"/master.m3u8", 900, 900, 768, 768)
	if err != nil {
		t.Fatalf("ChooseHTTP fallback: %v", err)
	}
	if !strings.HasSuffix(v.URI, "/768.m3u8") || v.Width != 768 {
		t.Fatalf("fallback got %+v, want 768.m3u8", v)
	}
}

// DownloadVariant merges contiguous HLS byte ranges, handles both 206 Partial
// Content and 200 OK range fallback, and enforces the maximum byte limit.
func TestDownloadVariantRangesAndLimit(t *testing.T) {
	payload := []byte("HEADER-BYTES-SEGMENT-ONE-SEGMENT-TWO")
	ignoreRange := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v.m3u8":
			fmt.Fprintf(w, "#EXTM3U\n#EXT-X-MAP:URI=\"clip.mp4\",BYTERANGE=\"13@0\"\n#EXTINF:1,\n#EXT-X-BYTERANGE:12@13\nclip.mp4\n#EXTINF:1,\n#EXT-X-BYTERANGE:11@25\nclip.mp4\n")
		case "/clip.mp4":
			if ignoreRange {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(payload)
				return
			}
			http.ServeContent(w, r, "clip.mp4", time.Time{}, bytes.NewReader(payload))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	v := Variant{URI: srv.URL + "/v.m3u8"}
	for _, tc := range []struct {
		name   string
		ignore bool
	}{{"206 partial", false}, {"200 fallback", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ignoreRange = tc.ignore
			var buf bytes.Buffer
			n, err := DownloadVariant(context.Background(), srv.Client(), "", v, &buf, 1024)
			if err != nil {
				t.Fatalf("DownloadVariant: %v", err)
			}
			if n != int64(len(payload)) || !bytes.Equal(buf.Bytes(), payload) {
				t.Fatalf("got %q (%d bytes), want %q", buf.String(), n, string(payload))
			}
		})
	}

	var limited bytes.Buffer
	if _, err := DownloadVariant(context.Background(), srv.Client(), "", v, &limited, 10); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("expected ErrFileTooLarge, got %v", err)
	}
}

// Cache trims least-recently-used entries immediately after every write,
// refreshes LRU timestamps on GetPath, and cleans up failed or stale .part files.
func TestCacheTrimsAfterWriteAndCleansParts(t *testing.T) {
	dir := t.TempDir()
	c := NewCache(dir, 250)

	// Write a stale .part file that Trim should sweep, and a fresh .part file
	// that Trim must keep because another goroutine could still be writing it.
	stalePart := filepath.Join(dir, ".tmp-stale.part")
	freshPart := filepath.Join(dir, ".tmp-fresh.part")
	for _, p := range []string{stalePart, freshPart} {
		if err := os.WriteFile(p, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(stalePart, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	p1, err := c.Put("k1", bytes.Repeat([]byte("1"), 100))
	if err != nil {
		t.Fatal(err)
	}
	p2, err := c.Put("k2", bytes.Repeat([]byte("2"), 100))
	if err != nil {
		t.Fatal(err)
	}
	// Make k1 older than k2, then refresh k1 via GetPath so k2 becomes the LRU entry.
	t1 := time.Now().Add(-20 * time.Minute)
	t2 := time.Now().Add(-10 * time.Minute)
	_ = os.Chtimes(p1, t1, t1)
	_ = os.Chtimes(p2, t2, t2)
	if got, ok := c.GetPath("k1"); !ok || got != p1 {
		t.Fatalf("GetPath(k1) = %q, %v", got, ok)
	}

	// Writing k3 pushes total to 300 > 250, immediately evicting k2.
	if _, err := c.Put("k3", bytes.Repeat([]byte("3"), 100)); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.GetPath("k2"); ok {
		t.Error("k2 should have been evicted immediately after k3 was written")
	}
	if _, ok := c.GetPath("k1"); !ok {
		t.Error("k1 was refreshed by GetPath and should remain cached")
	}
	if _, ok := c.GetPath("k3"); !ok {
		t.Error("k3 should remain cached")
	}
	if _, err := os.Stat(stalePart); !os.IsNotExist(err) {
		t.Error("stale .part file was not swept")
	}
	if _, err := os.Stat(freshPart); err != nil {
		t.Errorf("fresh .part file should not be swept: %v", err)
	}

	// Failed PutStream removes its temporary file without publishing the key.
	wantErr := errors.New("network interrupted")
	if _, err := c.PutStream("k4", func(w io.Writer) error {
		_, _ = w.Write([]byte("partial"))
		return wantErr
	}); !errors.Is(err, wantErr) {
		t.Fatalf("PutStream error = %v, want %v", err, wantErr)
	}
	if _, ok := c.GetPath("k4"); ok {
		t.Error("failed PutStream published k4")
	}
}

// OpenFile and OpenData open an H.264 MP4 through MyGo's native ui/video
// backend when the host machine provides one.
func TestOpenFileAndOpenData(t *testing.T) {
	if !Supported() {
		t.Skip("ui/video unsupported on this target")
	}
	path := filepath.Join("testdata", "clip.mp4")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := OpenFile(path)
	if errors.Is(err, ErrUnsupported) {
		t.Skipf("native video framework unavailable on this machine: %v", err)
	}
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	p.Close()

	p2, err := OpenData(data)
	if errors.Is(err, ErrUnsupported) {
		t.Skipf("native video framework unavailable on this machine: %v", err)
	}
	if err != nil {
		t.Fatalf("OpenData: %v", err)
	}
	p2.Close()
}
