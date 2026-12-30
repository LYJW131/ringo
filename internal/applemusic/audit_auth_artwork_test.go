package applemusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/account"
	"github.com/SyngUp/amcore-hiro-go/ampapi"
	"github.com/SyngUp/amcore-hiro-go/fairplay"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

func seedBuiltinAccount(t *testing.T, ts *testSource, id, selector, appleID, sf, cachedTok string) accountEntry {
	t.Helper()
	entry := accountEntry{
		ID:         id,
		Method:     SignInMethodBuiltin,
		Selector:   selector,
		AppleID:    appleID,
		Storefront: sf,
	}
	ts.acctMu.Lock()
	list := append(ts.accountList(), entry)
	ts.saveAccounts(list)
	ts.storage.set(currentKey, entry.choiceID())
	ts.storage.set(storefrontKey, sf)
	if cachedTok != "" {
		ts.setNativeToken(entry.ID, cachedTok)
	}
	ts.acctMu.Unlock()
	return entry
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type zeroChunkReader struct {
	remaining int64
}

func (z *zeroChunkReader) Read(p []byte) (int, error) {
	if z.remaining <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > z.remaining {
		n = z.remaining
	}
	clear(p[:n])
	z.remaining -= n
	return int(n), nil
}

func serveSameDevToken(r *http.Request, devTok string) *http.Response {
	if r.URL.Host != "music.apple.com" {
		return nil
	}
	if r.URL.Path == "/" || r.URL.Path == "" {
		return answer(http.StatusOK, `<script src="/assets/index-1.js">`)
	}
	return answer(http.StatusOK, `const t="`+devTok+`";`)
}

// Expired user tokens on browse endpoints must refresh via WithUserTokenRefresh
// and return the authenticated response rather than silently degrading to
// anonymous fallback.
func TestCallBrowseRefreshesExpiredTokenBeforeAnonymousFallback(t *testing.T) {
	origFetch := fetchNativeToken
	t.Cleanup(func() { fetchNativeToken = origFetch })

	var (
		mu          sync.Mutex
		seenTokens  []string
		forceCalled atomic.Int32
		curToken    = "expired-tok"
		ts          *testSource
	)

	ts = newTestSource(t, func(r *http.Request) *http.Response {
		if res := serveSameDevToken(r, ts.storage.getString(devTokenKey)); res != nil {
			return res
		}
		if !strings.Contains(r.URL.Path, "/search/suggestions") {
			return answer(http.StatusOK, `{"data":[]}`)
		}
		tok := r.Header.Get("Media-User-Token")
		mu.Lock()
		seenTokens = append(seenTokens, tok)
		mu.Unlock()

		switch tok {
		case "expired-tok":
			return answer(http.StatusUnauthorized, `{"errors":[{"title":"Unauthorized"}]}`)
		case "fresh-tok":
			return answer(http.StatusOK, map[string]any{
				"results": map[string]any{
					"suggestions": []any{
						map[string]any{"kind": "terms", "searchTerm": "authenticated-hit"},
					},
				},
			})
		default:
			return answer(http.StatusOK, map[string]any{
				"results": map[string]any{
					"suggestions": []any{
						map[string]any{"kind": "terms", "searchTerm": "anonymous-fallback"},
					},
				},
			})
		}
	})
	acct := seedBuiltinAccount(t, ts, "acct-1", "sel-1", "user@example.com", "us", "expired-tok")

	fetchNativeToken = func(_ *Source, ctx context.Context, selector string, forceRefresh bool) (amcore.Token, error) {
		if selector != "sel-1" {
			return amcore.Token{}, fmt.Errorf("unexpected selector %q", selector)
		}
		mu.Lock()
		defer mu.Unlock()
		if forceRefresh {
			if ctx == nil || ctx == ts.ctx {
				t.Errorf("expected rejection-scoped refresh context, got %v", ctx)
			}
			forceCalled.Add(1)
			curToken = "fresh-tok"
		}
		return amcore.Token{MusicToken: curToken, AccountID: selector}, nil
	}

	got, err := ts.suggest("query")
	if err != nil {
		t.Fatalf("suggest() error = %v", err)
	}
	if !slices.Equal(got, []string{"authenticated-hit"}) {
		t.Fatalf("suggest() = %v, want [authenticated-hit]", got)
	}
	if forceCalled.Load() != 1 {
		t.Fatalf("force refresh calls = %d, want 1", forceCalled.Load())
	}
	mu.Lock()
	tokens := slices.Clone(seenTokens)
	mu.Unlock()
	if !slices.Equal(tokens, []string{"expired-tok", "fresh-tok"}) {
		t.Fatalf("seen Media-User-Token sequence = %q, want [expired-tok fresh-tok]", tokens)
	}
	if cached := ts.cachedNativeToken(acct.ID); cached != "fresh-tok" {
		t.Fatalf("cachedNativeToken = %q, want fresh-tok", cached)
	}
}

// Forwarding the WithUserTokenRefresh context lets amcore.Manager's tokenctx
// CAS return a newer cached session token without issuing a redundant Store
// exchange, while explicit external tokens passed to whoIs are never refreshed.
func TestCallBrowseSDKTokenRejectionCASAndExplicitTokenNoRefresh(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	nativeDir := filepath.Join(dataDir, "native")
	user := "cas-user@example.com"
	sel := amcore.AccountID(user)
	ad := filepath.Join(nativeDir, "accounts", sel)
	devID, err := fairplay.IdentityFromUsername(user)
	if err != nil {
		t.Fatal(err)
	}
	prof := &account.DeviceProfile{
		AndroidID:  devID.AndroidID,
		GUID:       devID.GUID,
		DeviceID:   devID.DeviceID,
		Storefront: "143441-1,31",
		State: account.StateBody{
			Profile:       account.ProfileStore,
			ProfileData:   make([]byte, 60),
			Secondary:     make([]byte, 272),
			EncryptedSeed: make([]byte, 32),
			ExtraData:     make([]byte, 8),
		},
	}
	sess := &account.StoreSession{
		DSID:                     "40001",
		PasswordToken:            "tok-40001",
		Storefront:               "143441-1,31",
		GUID:                     devID.GUID,
		Cookies:                  &account.CookieJar{},
		MediaUserToken:           "newer-sdk-tok",
		MediaUserTokenAcquiredAt: float64(time.Now().Unix()),
	}
	if err := account.SaveProfile(filepath.Join(ad, "device.json"), prof); err != nil {
		t.Fatal(err)
	}
	if err := account.SaveRunSession(filepath.Join(ad, "session.json"), sess); err != nil {
		t.Fatal(err)
	}
	rawID, _ := json.Marshal(map[string]string{"username": user})
	if err := os.WriteFile(filepath.Join(ad, "identity.json"), rawID, 0o600); err != nil {
		t.Fatal(err)
	}

	var (
		mu         sync.Mutex
		seenTokens []string
		storeHits  atomic.Int32
	)
	s := New(Options{DataDir: dataDir, Region: "us"})
	defer s.Close()
	s.gate = ampapi.NewRequestGate(8, 100000, 100000)
	devTok := devJWT(time.Now().AddDate(1, 0, 0))
	s.storage.set(devTokenKey, devTok)
	s.client.Transport = roundTripper(func(r *http.Request) (*http.Response, error) {
		if res := serveSameDevToken(r, devTok); res != nil {
			res.Request = r
			return res, nil
		}
		if r.URL.Host != "amp-api.music.apple.com" && r.URL.Host != "amp-api-edge.music.apple.com" {
			storeHits.Add(1)
			return nil, fmt.Errorf("unexpected non-AMP request to %s", r.URL.Host)
		}
		tok := r.Header.Get("Media-User-Token")
		mu.Lock()
		seenTokens = append(seenTokens, tok)
		mu.Unlock()
		switch tok {
		case "older-tok", "external-bad-tok":
			res := answer(http.StatusUnauthorized, `{"errors":[{"title":"Unauthorized"}]}`)
			res.Request = r
			return res, nil
		case "newer-sdk-tok":
			res := answer(http.StatusOK, `{"data":[{"id":"us"}]}`)
			res.Request = r
			return res, nil
		default:
			res := answer(http.StatusOK, `{"data":[{"id":"anon"}]}`)
			res.Request = r
			return res, nil
		}
	})

	entry := accountEntry{
		ID:         "acct-cas",
		Method:     SignInMethodBuiltin,
		Selector:   sel,
		AppleID:    user,
		Storefront: "us",
	}
	s.acctMu.Lock()
	s.saveAccounts([]accountEntry{entry})
	s.storage.set(currentKey, entry.choiceID())
	s.storage.set(storefrontKey, "us")
	s.acctMu.Unlock()

	// Simulate an in-flight request carrying an older token rejected by Apple
	// after amcore already holds "newer-sdk-tok" in session.json.
	reqCtx := s.userRefreshContextFor(s.ctx, "older-tok", entry.ID, true)
	raw, _, err := s.sharedAMPClient().DoRaw(reqCtx, ampapi.RequestOptions{
		Method:                 http.MethodGet,
		PathOrURL:              "/v1/catalog/us/search/hints",
		MediaUserToken:         "older-tok",
		AllowAnonymousFallback: true,
	})
	if err != nil {
		t.Fatalf("DoRaw with CAS renewal failed: %v", err)
	}
	if !strings.Contains(string(raw), `"us"`) {
		t.Fatalf("DoRaw body = %s, want authenticated response", string(raw))
	}
	if storeHits.Load() != 0 {
		t.Fatalf("SDK CAS should reuse newer-sdk-tok without Store calls, got %d", storeHits.Load())
	}

	// Explicit external tokens via whoIs must never refresh to the current account's token.
	mu.Lock()
	seenTokens = nil
	mu.Unlock()
	if _, err := s.whoIs("external-bad-tok"); err == nil {
		t.Fatal("whoIs(external-bad-tok) unexpectedly succeeded")
	}
	mu.Lock()
	whoTokens := slices.Clone(seenTokens)
	mu.Unlock()
	for _, tok := range whoTokens {
		if tok != "external-bad-tok" {
			t.Fatalf("whoIs refreshed explicit token: saw %q in %v", tok, whoTokens)
		}
	}
}

// renewRefused clears a matching stale cached token on refresh failure,
// preserves a newer cached token if one already replaced it, and refuses to
// overwrite a newly switched account's token when switching mid-refresh.
func TestRenewRefusedInvalidatesStaleAndGuardsAccountSwitch(t *testing.T) {
	origFetch := fetchNativeToken
	t.Cleanup(func() { fetchNativeToken = origFetch })

	t.Run("failure clears matching stale cache and preserves newer token", func(t *testing.T) {
		ts := newTestSource(t, func(*http.Request) *http.Response { return answer(http.StatusOK, `{}`) })
		acct := seedBuiltinAccount(t, ts, "acct-1", "sel-1", "a@example.com", "us", "stale-tok")

		fetchNativeToken = func(*Source, context.Context, string, bool) (amcore.Token, error) {
			return amcore.Token{}, errors.New("refresh failed")
		}
		if ts.renewRefused(ts.ctx, "stale-tok") {
			t.Fatal("renewRefused returned true on refresh error")
		}
		if got := ts.cachedNativeToken(acct.ID); got != "" {
			t.Fatalf("cachedNativeToken after failure = %q, want empty", got)
		}

		// Same token returned by engine is treated as refusal and cleared.
		ts.setNativeToken(acct.ID, "same-tok")
		fetchNativeToken = func(*Source, context.Context, string, bool) (amcore.Token, error) {
			return amcore.Token{MusicToken: "same-tok"}, nil
		}
		if ts.renewRefused(ts.ctx, "same-tok") {
			t.Fatal("renewRefused returned true when engine echoed refused token")
		}
		if got := ts.cachedNativeToken(acct.ID); got != "" {
			t.Fatalf("cachedNativeToken after same-token refusal = %q, want empty", got)
		}

		// A newer token already stored must not be cleared by an older refusal.
		ts.setNativeToken(acct.ID, "newer-tok")
		fetchNativeToken = func(*Source, context.Context, string, bool) (amcore.Token, error) {
			return amcore.Token{}, errors.New("transient error")
		}
		if ts.renewRefused(ts.ctx, "older-tok") {
			t.Fatal("renewRefused returned true on transient error")
		}
		if got := ts.cachedNativeToken(acct.ID); got != "newer-tok" {
			t.Fatalf("cachedNativeToken = %q, want newer-tok preserved", got)
		}
	})

	t.Run("mid-refresh account switch does not overwrite new account token", func(t *testing.T) {
		ts := newTestSource(t, func(*http.Request) *http.Response { return answer(http.StatusOK, `{}`) })
		a1 := seedBuiltinAccount(t, ts, "acct-1", "sel-1", "a1@example.com", "us", "stale-a1")
		a2 := accountEntry{
			ID:         "acct-2",
			Method:     SignInMethodBuiltin,
			Selector:   "sel-2",
			AppleID:    "a2@example.com",
			Storefront: "jp",
		}
		ts.acctMu.Lock()
		ts.saveAccounts([]accountEntry{a1, a2})
		ts.acctMu.Unlock()

		entered := make(chan struct{})
		release := make(chan struct{})
		fetchNativeToken = func(_ *Source, _ context.Context, selector string, force bool) (amcore.Token, error) {
			if selector == "sel-1" && force {
				close(entered)
				<-release
				return amcore.Token{MusicToken: "fresh-a1", AccountID: "sel-1"}, nil
			}
			return amcore.Token{}, errors.New("unexpected call")
		}

		resCh := make(chan bool, 1)
		go func() {
			resCh <- ts.renewRefused(ts.ctx, "stale-a1")
		}()

		<-entered
		ts.acctMu.Lock()
		ts.storage.set(currentKey, a2.choiceID())
		ts.setNativeToken(a2.ID, "tok-a2")
		ts.acctMu.Unlock()
		close(release)

		if ok := <-resCh; ok {
			t.Fatal("renewRefused returned true after current account switched mid-refresh")
		}
		if got := ts.cachedNativeToken(a2.ID); got != "tok-a2" {
			t.Fatalf("new account cachedNativeToken = %q, want tok-a2", got)
		}
		if got := ts.cachedNativeToken(a1.ID); got != "" {
			t.Fatalf("old account cachedNativeToken = %q, want empty", got)
		}
	})
}

// parseTTML preserves full BCP-47 language tags so zh-Hans-CN selects zh-Hans
// over zh-Hant even when zh-Hant appears first in the TTML metadata.
func TestParseTTMLBCP47PrefersZhHansOverZhHant(t *testing.T) {
	t.Parallel()

	ttml := `<tt xmlns="http://www.w3.org/ns/ttml" itunes:timing="Line">` +
		`<head><metadata><iTunesMetadata><translations>` +
		`<translation type="subtitle" xml:lang="zh-Hant"><text for="L1">traditional-sub</text></translation>` +
		`<translation type="subtitle" xml:lang="zh-Hans"><text for="L1">simplified-sub</text></translation>` +
		`<translation type="replacement" xml:lang="zh-Hant"><text for="L2">traditional-rep</text></translation>` +
		`<translation type="replacement" xml:lang="zh-Hans"><text for="L2">simplified-rep</text></translation>` +
		`</translations></iTunesMetadata></metadata></head>` +
		`<body><div>` +
		`<p begin="1.0" end="2.0" itunes:key="L1">original-one</p>` +
		`<p begin="2.0" end="3.0" itunes:key="L2">original-two</p>` +
		`</div></body></tt>`

	hans := parseTTML(ttml, "zh-Hans-CN")
	if hans == nil || len(hans.Lines) != 2 {
		t.Fatalf("parseTTML(zh-Hans-CN) = %+v, want 2 lines", hans)
	}
	if hans.Lines[0].Translation != "simplified-sub" {
		t.Errorf("zh-Hans-CN translation = %q, want simplified-sub", hans.Lines[0].Translation)
	}
	if hans.Lines[1].Text != "simplified-rep" {
		t.Errorf("zh-Hans-CN replacement = %q, want simplified-rep", hans.Lines[1].Text)
	}

	hant := parseTTML(ttml, "zh-Hant-TW")
	if hant == nil || len(hant.Lines) != 2 {
		t.Fatalf("parseTTML(zh-Hant-TW) = %+v, want 2 lines", hant)
	}
	if hant.Lines[0].Translation != "traditional-sub" {
		t.Errorf("zh-Hant-TW translation = %q, want traditional-sub", hant.Lines[0].Translation)
	}
	if hant.Lines[1].Text != "traditional-rep" {
		t.Errorf("zh-Hant-TW replacement = %q, want traditional-rep", hant.Lines[1].Text)
	}
}

// Song lyrics requests refresh expired user tokens via userRefreshContext and
// pass the full BCP-47 language tag to parseTTML.
func TestLyricsRefreshesTokenAndPreservesBCP47Script(t *testing.T) {
	origFetch := fetchNativeToken
	origLang := i18n.Language()
	t.Cleanup(func() {
		fetchNativeToken = origFetch
		i18n.SetLanguage(origLang)
	})
	i18n.SetLanguage(i18n.Chinese)

	ttml := `<tt xmlns="http://www.w3.org/ns/ttml" itunes:timing="Line">` +
		`<head><metadata><iTunesMetadata><translations>` +
		`<translation type="subtitle" xml:lang="zh-Hant"><text for="L1">traditional-sub</text></translation>` +
		`<translation type="subtitle" xml:lang="zh-Hans"><text for="L1">simplified-sub</text></translation>` +
		`</translations></iTunesMetadata></metadata></head>` +
		`<body><div><p begin="1.0" end="2.0" itunes:key="L1">hello</p></div></body></tt>`

	var curToken atomic.Value
	curToken.Store("expired-lyrics-tok")
	var ts *testSource
	ts = newTestSource(t, func(r *http.Request) *http.Response {
		if res := serveSameDevToken(r, ts.storage.getString(devTokenKey)); res != nil {
			return res
		}
		if r.Header.Get("Media-User-Token") == "expired-lyrics-tok" {
			return answer(http.StatusUnauthorized, `{"errors":[{"title":"Unauthorized"}]}`)
		}
		if r.Header.Get("Media-User-Token") == "fresh-lyrics-tok" {
			return answer(http.StatusOK, map[string]any{
				"data": []any{map[string]any{
					"id":   "12345",
					"type": "syllable-lyrics",
					"attributes": map[string]any{
						"ttml": ttml,
					},
				}},
			})
		}
		return answer(http.StatusForbidden, `{}`)
	})
	seedBuiltinAccount(t, ts, "acct-lyrics", "sel-lyrics", "l@example.com", "us", "expired-lyrics-tok")

	fetchNativeToken = func(_ *Source, _ context.Context, _ string, force bool) (amcore.Token, error) {
		if force {
			curToken.Store("fresh-lyrics-tok")
		}
		return amcore.Token{MusicToken: curToken.Load().(string), AccountID: "sel-lyrics"}, nil
	}

	got, err := ts.Lyrics("12345")
	if err != nil || got == nil || len(got.Lines) != 1 {
		t.Fatalf("Lyrics() = (%+v, %v), want 1 line", got, err)
	}
	if got.Lines[0].Translation != "simplified-sub" {
		t.Fatalf("Lyrics() translation = %q, want simplified-sub", got.Lines[0].Translation)
	}
}

// fetchAndKeepCover on a closed Source must clean up its inflight entry and
// return context.Canceled immediately without deadlocking concurrent waiters.
func TestFetchAndKeepCoverClosedSourceNoDeadlock(t *testing.T) {
	t.Parallel()

	ts := newTestSource(t, func(*http.Request) *http.Response {
		t.Error("closed source must not hit network for covers")
		return answer(http.StatusInternalServerError, "")
	})
	ts.Close()

	const (
		coverID  = "22222222-3333-4444-5555-666666666666"
		coverURL = "https://store-033.blobstore.apple.com/" + coverID + "/image"
		waiters  = 8
	)

	errs := make(chan error, waiters)
	var wg sync.WaitGroup
	for range waiters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := ts.fetchAndKeepCover(context.Background(), coverID, coverURL)
			if data != nil {
				t.Errorf("closed fetchAndKeepCover returned non-nil data (%d bytes)", len(data))
			}
			errs <- err
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("fetchAndKeepCover deadlocked on closed Source")
	}
	close(errs)
	for err := range errs {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("fetchAndKeepCover err = %v, want context.Canceled", err)
		}
	}

	ts.coverMu.Lock()
	leftover := len(ts.coverInFlight)
	ts.coverMu.Unlock()
	if leftover != 0 {
		t.Fatalf("coverInFlight leftover = %d, want 0", leftover)
	}
}

// downloadCover enforces Apple CDN HTTPS redirects (max 5 hops), blocks host
// escapes, HTTP downgrades, and loopback SSRF, and rejects bodies over 40 MiB.
func TestDownloadCoverRedirectPolicyAndSizeLimit(t *testing.T) {
	t.Parallel()

	pngBytes := tinyPNG(t)

	t.Run("rejects redirect to disallowed host", func(t *testing.T) {
		t.Parallel()
		ts := newTestSource(t, func(r *http.Request) *http.Response {
			if r.URL.Host == "evil.example" {
				t.Errorf("disallowed host evil.example was contacted")
				return answer(http.StatusOK, pngBytes)
			}
			res := &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": {"https://evil.example/cover.png"}},
				Body:       io.NopCloser(strings.NewReader("")),
			}
			return res
		})
		_, err := ts.downloadCover(context.Background(), "https://store-033.blobstore.apple.com/a/image")
		if !errors.Is(err, ampapi.ErrRedirectDisallowed) {
			t.Fatalf("downloadCover(evil redirect) err = %v, want ErrRedirectDisallowed", err)
		}
	})

	t.Run("rejects HTTP downgrade and loopback SSRF from Apple HTTPS", func(t *testing.T) {
		t.Parallel()
		for _, target := range []string{
			"http://is1-ssl.mzstatic.com/cover.png",
			"http://127.0.0.1:8080/internal",
			"https://localhost/internal",
		} {
			ts := newTestSource(t, func(r *http.Request) *http.Response {
				if r.URL.String() == target {
					t.Errorf("blocked redirect target %s was contacted", target)
				}
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": {target}},
					Body:       io.NopCloser(strings.NewReader("")),
				}
			})
			_, err := ts.downloadCover(context.Background(), "https://store-033.blobstore.apple.com/a/image")
			if !errors.Is(err, ampapi.ErrRedirectDisallowed) {
				t.Errorf("redirect to %s: err = %v, want ErrRedirectDisallowed", target, err)
			}
		}
	})

	t.Run("allows Apple CDN HTTPS redirect and enforces 5-hop cap", func(t *testing.T) {
		t.Parallel()
		ts := newTestSource(t, func(r *http.Request) *http.Response {
			if r.URL.Host == "store-033.blobstore.apple.com" {
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": {"https://is1-ssl.mzstatic.com/final.png"}},
					Body:       io.NopCloser(strings.NewReader("")),
				}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"image/png"}},
				Body:       io.NopCloser(bytes.NewReader(pngBytes)),
			}
		})
		data, err := ts.downloadCover(context.Background(), "https://store-033.blobstore.apple.com/a/image")
		if err != nil || len(data) == 0 {
			t.Fatalf("Apple CDN redirect failed: len=%d err=%v", len(data), err)
		}

		hop := 0
		tsLoop := newTestSource(t, func(r *http.Request) *http.Response {
			hop++
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": {fmt.Sprintf("https://is1-ssl.mzstatic.com/hop-%d", hop)}},
				Body:       io.NopCloser(strings.NewReader("")),
			}
		})
		_, err = tsLoop.downloadCover(context.Background(), "https://is1-ssl.mzstatic.com/start")
		if !errors.Is(err, ampapi.ErrRedirectLimit) {
			t.Fatalf("excessive redirects err = %v, want ErrRedirectLimit", err)
		}
	})

	t.Run("loopback test server permits same-host redirect and blocks off-host", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/same":
				http.Redirect(w, r, "/img", http.StatusFound)
			case "/img":
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(pngBytes)
			case "/evil":
				http.Redirect(w, r, "https://evil.example/cover.png", http.StatusFound)
			}
		}))
		defer srv.Close()

		s := New(Options{DataDir: t.TempDir()})
		defer s.Close()
		s.client = srv.Client()

		if data, err := s.downloadCover(context.Background(), srv.URL+"/same"); err != nil || len(data) == 0 {
			t.Fatalf("same-host loopback redirect failed: len=%d err=%v", len(data), err)
		}
		if _, err := s.downloadCover(context.Background(), srv.URL+"/evil"); !errors.Is(err, ampapi.ErrRedirectDisallowed) {
			t.Fatalf("loopback off-host redirect err = %v, want ErrRedirectDisallowed", err)
		}
	})

	t.Run("rejects cover exceeding 40 MiB limit explicitly", func(t *testing.T) {
		t.Parallel()
		ts := newTestSource(t, func(r *http.Request) *http.Response {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"image/png"}},
				Body:       io.NopCloser(&zeroChunkReader{remaining: coverDownloadLimit + 1}),
			}
		})
		_, err := ts.downloadCover(context.Background(), "https://store-033.blobstore.apple.com/big/image")
		if err == nil || !strings.Contains(err.Error(), "exceeded limit") {
			t.Fatalf("oversized cover err = %v, want limit exceeded error", err)
		}
	})
}

// A slow non-refresh userToken lookup that completes after switching to a new
// native account must not overwrite the new account's cached token.
func TestUserTokenLookupDoesNotOverwriteAfterAccountSwitch(t *testing.T) {
	origFetch := fetchNativeToken
	t.Cleanup(func() { fetchNativeToken = origFetch })

	ts := newTestSource(t, func(*http.Request) *http.Response { return answer(http.StatusNotFound, "{}") })
	ts.migrate()
	seedBuiltinAccount(t, ts, "a", "a", "a@example.com", "us", "first")

	entered, release := make(chan struct{}), make(chan struct{})
	fetchNativeToken = func(*Source, context.Context, string, bool) (amcore.Token, error) {
		close(entered)
		<-release
		return amcore.Token{MusicToken: "first"}, nil
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ts.userToken()
	}()
	<-entered

	b := accountEntry{ID: "b", Selector: "b", Method: SignInMethodBuiltin, Storefront: "jp", AppleID: "b@example.com"}
	ts.saveAccounts(append(ts.accountList(), b))
	if err := ts.usePreparedNativeAccount(b, &preparedNative{selector: "b", token: amcore.Token{MusicToken: "second"}}, who{storefront: "jp"}); err != nil {
		t.Fatal(err)
	}
	if ts.cachedNativeToken(b.ID) != "second" {
		t.Fatalf("setup cachedNativeToken(b) = %q, want second", ts.cachedNativeToken(b.ID))
	}

	close(release)
	<-done

	if got := ts.cachedNativeToken(b.ID); got != "second" {
		t.Fatalf("cachedNativeToken(b) = %q after stale lookup completed, want second (old a cached=%t)", got, ts.cachedNativeToken("a") != "")
	}
}

// Resetting the activity reporter cancels an in-progress MediaUserToken lookup
// immediately instead of letting it stay bound to the source's long-lived ctx.
func TestResetReporterCancelsInFlightTokenLookup(t *testing.T) {
	origFetch := fetchNativeToken
	t.Cleanup(func() { fetchNativeToken = origFetch })

	ts := newTestSource(t, func(*http.Request) *http.Response { return answer(http.StatusNotFound, "{}") })
	ts.migrate()
	seedBuiltinAccount(t, ts, "a", "a", "a@example.com", "us", "first")

	entered := make(chan context.Context, 1)
	release := make(chan struct{})
	fetchNativeToken = func(_ *Source, ctx context.Context, _ string, _ bool) (amcore.Token, error) {
		entered <- ctx
		select {
		case <-release:
		case <-ctx.Done():
			return amcore.Token{}, ctx.Err()
		}
		return amcore.Token{MusicToken: "first"}, nil
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		ts.Played(music.PlayEvent{Action: music.Started, Track: music.Track{ID: "1000", Duration: 10000}})
	}()

	var lookupCtx context.Context
	select {
	case lookupCtx = <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("MediaUserToken lookup never started")
	}

	ts.resetReporter()
	select {
	case <-lookupCtx.Done():
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("resetReporter did not cancel in-progress MediaUserToken lookup")
	}
	close(release)
	<-done
}
