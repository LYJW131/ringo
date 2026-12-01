package applemusic

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AMDL-Web/amcore-go/amhelper"
)

type fakeCoverHelper struct {
	base string
}

func (f *fakeCoverHelper) Base() string                 { return f.base }
func (f *fakeCoverHelper) Close() error                 { return nil }
func (f *fakeCoverHelper) SetWrapper(_, _ string) error { return nil }

func TestKeepCoversNotifiesUIAndUpdatesCachedPlaylists(t *testing.T) {
	var apiHits atomic.Int32
	var coverDone atomic.Int32
	notified := make(chan struct{}, 4)

	coverURL := "https://is1-ssl.blobstore.apple.com/11111111-2222-3333-4444-555555555555/image"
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
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/cover/11111111-2222-3333-4444-555555555555"):
			coverDone.Add(1)
			return answer(200, map[string]any{"ok": true})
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
	ts.startHelper = func(amhelper.Config) (helperServer, error) {
		return &fakeCoverHelper{base: "http://127.0.0.1:1/sec"}, nil
	}

	// First call returns empty ImageURL while queueing the background cover fetch.
	lists, err := ts.Playlists()
	if err != nil {
		t.Fatal(err)
	}
	if len(lists) != 1 || lists[0].ImageURL != "" {
		t.Fatalf("first Playlists() = %+v, want 1 playlist with empty ImageURL", lists)
	}

	// Wait for keepCovers to finish and notify the UI.
	select {
	case <-notified:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for OnCoversReady (coverDone=%d)", coverDone.Load())
	}

	// CachedPlaylists returns the local file:// cover URL with ZERO extra Apple API calls.
	hitsBefore := apiHits.Load()
	cached, ok := ts.CachedPlaylists()
	if !ok || len(cached) != 1 {
		t.Fatalf("CachedPlaylists() = (%+v, %v), want 1 playlist", cached, ok)
	}
	want := fileURL(ts.coverPath("11111111-2222-3333-4444-555555555555"))
	if cached[0].ImageURL != want {
		t.Fatalf("CachedPlaylists()[0].ImageURL = %q, want %q", cached[0].ImageURL, want)
	}
	if apiHits.Load() != hitsBefore {
		t.Fatalf("CachedPlaylists hit Apple API (%d -> %d)", hitsBefore, apiHits.Load())
	}
}
