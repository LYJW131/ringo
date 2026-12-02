package applemusic

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ringo/internal/music"
)

// Private playlist covers return a stable ringo-cover://<uuid> reference
// immediately, download in-process without starting amhelper, and notify the
// UI once ready.
func TestKeepCoversNotifiesUIAndResolvesInProcess(t *testing.T) {
	var apiHits atomic.Int32
	var coverHits atomic.Int32
	notified := make(chan struct{}, 4)

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 100, 100))); err != nil {
		t.Fatal(err)
	}

	const coverID = "11111111-2222-3333-4444-555555555555"
	coverURL := "https://is1-ssl.blobstore.apple.com/" + coverID + "/image"
	ts := newTestSource(t, func(r *http.Request) *http.Response {
		switch {
		case r.URL.Path == "/v1/me/library/playlists":
			apiHits.Add(1)
			return answer(200, map[string]any{
				"data": []any{map[string]any{
					"id":   "p.priv1",
					"type": "library-playlists",
					"attributes": map[string]any{
						"name":    "My Mix",
						"canEdit": true,
						"artwork": map[string]any{"url": coverURL},
					},
				}},
			})
		case strings.Contains(r.URL.Host, "blobstore.apple.com"):
			coverHits.Add(1)
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": {"image/png"}},
				Body:       io.NopCloser(bytes.NewReader(pngBuf.Bytes())),
			}
		default:
			return answer(404, "")
		}
	})
	ts.storage.set(userTokenKey, "token")
	ts.storage.set(storefrontKey, "cn")
	ts.onCoversReady = func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	}

	want := music.PrivateCoverScheme + coverID
	lists, err := ts.Playlists()
	if err != nil {
		t.Fatal(err)
	}
	if len(lists) != 1 || lists[0].ImageURL != want {
		t.Fatalf("first Playlists() = %+v, want 1 playlist with %q", lists, want)
	}

	select {
	case <-notified:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for OnCoversReady (coverHits=%d)", coverHits.Load())
	}

	data, handled, err := ts.ResolveCover(context.Background(), want)
	if !handled || err != nil || len(data) == 0 {
		t.Fatalf("ResolveCover(%q) = (len=%d, handled=%v, err=%v)", want, len(data), handled, err)
	}
	if hits := coverHits.Load(); hits != 1 {
		t.Errorf("blobstore fetched %d times, want 1", hits)
	}

	hitsBefore := apiHits.Load()
	cached, ok := ts.CachedPlaylists()
	if !ok || len(cached) != 1 || cached[0].ImageURL != want {
		t.Fatalf("CachedPlaylists() = (%+v, %v), want %q", cached, ok, want)
	}
	if apiHits.Load() != hitsBefore {
		t.Fatalf("CachedPlaylists hit Apple API (%d -> %d)", hitsBefore, apiHits.Load())
	}
}
