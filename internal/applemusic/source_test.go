package applemusic

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SyngUp/amcore-hiro-go/amhelper"
	"ringo/internal/i18n"
	"ringo/internal/music"
)

// The source as the app calls it, without asking Apple anything: what it
// says signed out, and the token given in the settings.

func nowhere(t *testing.T) func(*http.Request) *http.Response {
	return func(r *http.Request) *http.Response {
		if r.Method != "HEAD" {
			t.Errorf("asked Apple %s %s", r.Method, r.URL)
		}
		return answer(404, "")
	}
}

func TestSignedOut(t *testing.T) {
	ts := newTestSource(t, nowhere(t))
	if a, err := ts.Account(); a != nil || err != nil {
		t.Errorf("account %+v %v", a, err)
	}
	for name, call := range map[string]func() error{
		"playlists":     func() error { _, err := ts.Playlists(); return err },
		"liked":         func() error { _, err := ts.Liked(0); return err },
		"recentlyAdded": func() error { _, err := ts.Browse(music.PageRecentlyAdded); return err },
		"stream":        func() error { _, err := ts.Stream("1783644604", ""); return err },
	} {
		if err := call(); !errors.Is(err, music.ErrSignIn) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if l, err := ts.Lyrics("1783644604"); l != nil || err != nil {
		t.Errorf("lyrics %v %v", l, err)
	}
	if _, err := ts.Stream("i.abc", ""); !errors.Is(err, music.ErrSignIn) {
		t.Errorf("an upload: %v", err)
	}
}

// Non-native sign-in methods (web/token) are rejected in native-only mode.
func TestUnsupportedWebAndTokenSignIn(t *testing.T) {
	ts := newTestSource(t, nowhere(t))
	for _, method := range []string{SignInMethodWeb, SignInMethodToken} {
		if _, err := ts.AddAccount(method, music.AccountFields{Token: "tok"}); !errors.Is(err, music.ErrUnsupported) {
			t.Errorf("AddAccount(%q) = %v, want ErrUnsupported", method, err)
		}
	}
	if _, err := ts.SignIn(); !errors.Is(err, music.ErrUnsupported) {
		t.Errorf("SignIn() = %v, want ErrUnsupported", err)
	}
	if fi, err := os.Stat(filepath.Join(ts.dataDir, "storage.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("storage.json: %v %v", fi.Mode(), err)
	}
}

// A change of identity must revoke the old private URL and audio namespace.
func TestHelperFollowsSettings(t *testing.T) {
	s := New(Options{DataDir: t.TempDir()})
	defer s.Close()
	base, err := s.helperBase()
	if err != nil || !strings.HasPrefix(base, "http://"+amhelper.InProcessHost+"/") {
		t.Fatalf("base %q %v", base, err)
	}
	res, err := s.StreamHTTPClient().Get(base + "/status")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadGateway {
		t.Errorf("status without a native account: %d", res.StatusCode)
	}
	if again, _ := s.helperBase(); again != base {
		t.Error("started again with the same settings")
	}
	oldScope := s.PlaybackCacheScope("lossless")
	oldSession, err := s.playbackSession()
	if err != nil {
		t.Fatal(err)
	}
	s.storage.set(accountsKey, []accountEntry{{ID: "native", Method: SignInMethodBuiltin, AppleID: "alice@example.com", Storefront: "jp"}})
	s.storage.set(currentKey, accountPrefix+"native")
	if err := s.configureCurrentEngine(); err != nil {
		t.Fatal(err)
	}
	next, err := s.helperBase()
	if err != nil || base == next || oldScope == s.PlaybackCacheScope("lossless") {
		t.Fatalf("session was reused: %v", err)
	}
	if res, err := oldSession.HTTPClient().Get(base + "/status"); err == nil {
		res.Body.Close()
		t.Fatal("revoked session accepted a request")
	}
	res, err = s.StreamHTTPClient().Get(base + "/status")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("obsolete private URL: %d", res.StatusCode)
	}
	res, err = s.StreamHTTPClient().Get(next + "/status")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadGateway {
		t.Errorf("a legacy entry without a native session borrowed a different engine: %d", res.StatusCode)
	}
	s.storage.set(storefrontKey, "us")
	if changed, err := s.helperBase(); err != nil || changed == next {
		t.Fatalf("storefront change reused the session: %v", err)
	}
}

func TestSpeaksTheListenersLanguage(t *testing.T) {
	ts := newTestSource(t, nowhere(t))
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(i18n.English)
	if _, err := ts.Stream("pl.abc", ""); err == nil || !strings.Contains(err.Error(), "Apple Music 无法播放这首歌") {
		t.Errorf("error %v", err)
	}
}

// Replacing a login leaves its cache scope intact and retires the in-process host.
func TestReopenRetiredPlaybackSession(t *testing.T) {
	s := New(Options{DataDir: t.TempDir()})
	defer s.Close()
	first, err := s.playbackSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := s.playbackSession()
	if err != nil {
		t.Fatal(err)
	}
	if next == first || first.Scope() != next.Scope() || !next.Ready() {
		t.Fatal("retired host was reused")
	}
}
