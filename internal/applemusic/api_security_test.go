package applemusic

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SyngUp/amcore-hiro-go/ampapi"
)

func TestAPI429RetryRewindsBody(t *testing.T) {
	var hits atomic.Int32
	var seen []string
	ts := newTestSource(t, func(r *http.Request) *http.Response {
		b := readBody(r)
		if id, ok := b["universalLibraryId"].(string); ok {
			seen = append(seen, id)
		}
		if hits.Add(1) == 1 {
			res := answer(http.StatusTooManyRequests, `{"errors":[{"title":"Rate limit"}]}`)
			res.Header.Set("Retry-After", "1")
			return res
		}
		return answer(http.StatusOK, `{"songList":[{"assets":[{"URL":"https://us.blobstore.apple.com/upload.m4a","metadata":{"fileExtension":"m4a"}}]}]}`)
	})
	ts.retryDelay = func(http.Header) time.Duration { return time.Millisecond }
	ts.storage.set(userTokenKey, "test-user-token")

	cli := ampapi.NewClient(ampapi.Config{
		HTTPClient:        ts.client,
		Gate:              ts.gate,
		RetryDelay:        ts.retryDelay,
		APIBase:           ts.amp,
		WebPlaybackURL:    ts.playURL,
		WebPlayerBase:     ts.web,
		AllowInsecureHTTP: ts.allowInsecureHTTP,
		DeveloperTokenProvider: func(ctx context.Context, force bool) (string, time.Time, error) {
			tok, err := ts.developerToken(force)
			return tok, time.Time{}, err
		},
	})
	got, err := cli.UploadAsset(context.Background(), ts.userToken(), "i.12345")
	if err != nil {
		t.Fatalf("UploadAsset after 429: %v", err)
	}
	if got != "https://us.blobstore.apple.com/upload.m4a" {
		t.Fatalf("upload URL = %q", got)
	}
	if hits.Load() != 2 || len(seen) != 2 || seen[0] != "i.12345" || seen[1] != "i.12345" {
		t.Fatalf("hits=%d seen=%v, want 2 attempts with rewound body", hits.Load(), seen)
	}
}

func TestAPIInitialHopAndRedirectSecurity(t *testing.T) {
	ts := newTestSource(t, func(r *http.Request) *http.Response {
		t.Errorf("blocked request should not reach transport: %s", r.URL)
		return answer(http.StatusOK, `{}`)
	})
	ts.storage.set(userTokenKey, "secret-token")

	for _, u := range []string{
		"http://amp-api.music.apple.com/v1/me/storefront",
		"https://evil.example/v1/me/storefront",
	} {
		if _, err := ts.request(u, reqOpts{}); !errors.Is(err, ampapi.ErrDisallowedURL) {
			t.Errorf("request(%q) err = %v, want ErrDisallowedURL", u, err)
		}
	}

	evilSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("redirected evil server must never be contacted, auth=%q", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
	}))
	defer evilSrv.Close()

	apiSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := strings.Replace(evilSrv.URL, "127.0.0.1", "localhost", 1)
		http.Redirect(w, r, target, http.StatusFound)
	}))
	defer apiSrv.Close()

	s := New(Options{DataDir: t.TempDir()})
	defer s.Close()
	s.amp = apiSrv.URL
	s.client = apiSrv.Client()
	s.client.CheckRedirect = s.checkRedirect
	s.storage.set(devTokenKey, devJWT(time.Now().AddDate(1, 0, 0)))
	s.storage.set(userTokenKey, "secret-token")

	if _, err := s.request(s.amp+"/v1/me/storefront", reqOpts{}); !errors.Is(err, ampapi.ErrRedirectDisallowed) {
		t.Fatalf("off-allowlist redirect err = %v, want ErrRedirectDisallowed", err)
	}
}
