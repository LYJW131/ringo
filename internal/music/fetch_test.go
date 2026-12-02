package music

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

// useImageHeaders sets ImageHeaders for a test, putting back what was there.
func useImageHeaders(t *testing.T, f func(*url.URL) map[string]string) {
	was := ImageHeaders
	ImageHeaders = f
	t.Cleanup(func() { ImageHeaders = was })
}

// A picture is asked for with the headers its source gives for it, such as
// the cookie of the session it keeps its covers behind.
func TestFetchWithImageHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "music-token=abc" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte("cover"))
	}))
	defer srv.Close()
	useImageHeaders(t, func(u *url.URL) map[string]string {
		return map[string]string{"Cookie": "music-token=abc"}
	})
	if b, err := Fetch(srv.URL + "/cover?id=1"); err != nil || string(b) != "cover" {
		t.Fatalf("got %q, %v", b, err)
	}
}

// Headers given for a host go no further than it: a redirect to another is
// asked for without them, so a source's token never reaches a stranger.
// Go itself only kept Cookie and Authorization back.
func TestHeadersStayOnTheirHost(t *testing.T) {
	var leaked string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("X-Token")
		w.Write([]byte("cover"))
	}))
	defer other.Close()
	// 127.0.0.1 and localhost are other hosts, as far as headers go.
	port := must(url.Parse(other.URL)).Port()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://localhost:"+port+"/c.jpg", http.StatusFound)
	}))
	defer srv.Close()
	useImageHeaders(t, func(u *url.URL) map[string]string {
		if u.Hostname() != "127.0.0.1" {
			return nil
		}
		return map[string]string{"X-Token": "secret"}
	})
	if _, err := Fetch(srv.URL + "/c.jpg"); err != nil {
		t.Fatal(err)
	}
	if leaked != "" {
		t.Errorf("the redirect took the header along: %q", leaked)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// A picture whose URL says where its size goes, with {size}, as a source
// gives it or escaped, is asked for the size it shows; one shown at no size
// in particular is asked for at the most the app shows one at, and one
// without it as it is.
func TestSizedImageFillsItsPlaceholder(t *testing.T) {
	for _, c := range []struct {
		in   string
		px   int
		want string
	}{
		{"https://img.example.com/a.jpg?param={size}y{size}", 96, "https://img.example.com/a.jpg?param=96y96"},
		{"https://img.example.com/%7Bsize%7D/a.jpg", 240, "https://img.example.com/240/a.jpg"},
		{"https://img.example.com/a.jpg?w={size}", 0, "https://img.example.com/a.jpg?w=600"},
		{"https://img.example.com/a.jpg?size=big", 96, "https://img.example.com/a.jpg?size=big"},
	} {
		if got := SizedImage(c.in, c.px); got != c.want {
			t.Errorf("SizedImage(%q, %d) = %q, want %q", c.in, c.px, got, c.want)
		}
	}
}

// Fetch retries once on a transient 5xx response so a brief CDN hiccup doesn't
// leave a cover blank.
func TestFetchRetriesTransientError(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	b, err := Fetch(srv.URL + "/c.jpg")
	if err != nil || string(b) != "ok" {
		t.Fatalf("Fetch = (%q, %v), want (\"ok\", nil)", b, err)
	}
	if got := hits.Load(); got != 2 {
		t.Errorf("expected 2 requests (initial + 1 retry), got %d", got)
	}
}

// When CoverCacheDir is set, a fetched HTTP cover is persisted on disk and
// served from disk on subsequent fetches without hitting the network again.
func TestFetchDiskCache(t *testing.T) {
	was := CoverCacheDir
	CoverCacheDir = t.TempDir()
	t.Cleanup(func() { CoverCacheDir = was })

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("cached-cover"))
	}))
	defer srv.Close()

	u := srv.URL + "/disk.jpg"
	for range 2 {
		b, err := Fetch(u)
		if err != nil || string(b) != "cached-cover" {
			t.Fatalf("Fetch = (%q, %v)", b, err)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("expected 1 network fetch with disk cache, got %d", got)
	}
}

// CoverResolver handles private ringo-cover:// URLs before HTTP fetching.
func TestFetchCoverResolver(t *testing.T) {
	was := CoverResolver
	CoverResolver = func(_ context.Context, u string) ([]byte, bool, error) {
		if u == PrivateCoverScheme+"abc" {
			return []byte("private"), true, nil
		}
		return nil, false, nil
	}
	t.Cleanup(func() { CoverResolver = was })

	b, err := Fetch(PrivateCoverScheme + "abc")
	if err != nil || string(b) != "private" {
		t.Fatalf("Fetch private = (%q, %v)", b, err)
	}
}
