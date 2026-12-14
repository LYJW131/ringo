package applemusic

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/account"
	"github.com/SyngUp/amcore-hiro-go/amhelper"
	"github.com/SyngUp/amcore-hiro-go/ampapi"
	ambrowse "github.com/SyngUp/amcore-hiro-go/ampapi/browse"
	"github.com/SyngUp/amcore-hiro-go/amsdk"
	"github.com/SyngUp/amcore-hiro-go/fairplay"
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

func seedNativeTestAccount(t *testing.T, nativeDir, user, storefront, dsid string) string {
	t.Helper()
	id := amcore.AccountID(user)
	ad := filepath.Join(nativeDir, "accounts", id)
	devID, err := fairplay.IdentityFromUsername(user)
	if err != nil {
		t.Fatal(err)
	}
	prof := &account.DeviceProfile{
		AndroidID:  devID.AndroidID,
		GUID:       devID.GUID,
		DeviceID:   devID.DeviceID,
		Storefront: storefront,
		State: account.StateBody{
			Profile:       account.ProfileStore,
			ProfileData:   make([]byte, 60),
			Secondary:     make([]byte, 272),
			EncryptedSeed: make([]byte, 32),
			ExtraData:     make([]byte, 8),
		},
	}
	sess := &account.StoreSession{
		DSID:          dsid,
		PasswordToken: "tok-" + dsid,
		Storefront:    storefront,
		GUID:          devID.GUID,
		Cookies:       &account.CookieJar{},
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
	return id
}

type testRoundTripper func(*http.Request) (*http.Response, error)

func (f testRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Playback requests stay strictly pinned to Ringo's currently active account
// even when same-region and cross-region native logins are signed in.
func TestPlaybackPinnedToCurrentAccountWithoutPoolingOrEAFP(t *testing.T) {
	dataDir := t.TempDir()
	nativeDir := filepath.Join(dataDir, "native")
	jpA := seedNativeTestAccount(t, nativeDir, "jp-a@example.com", "143462-1,31", "20001")
	jpB := seedNativeTestAccount(t, nativeDir, "jp-b@example.com", "143462-1,31", "20002")
	cnA := seedNativeTestAccount(t, nativeDir, "cn-a@example.com", "143465-2,31", "30001")

	var (
		mu       sync.Mutex
		seenDSID = map[string]int{}
	)
	resetSeen := func() {
		mu.Lock()
		clear(seenDSID)
		mu.Unlock()
	}
	snapshotSeen := func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		out := make(map[string]int, len(seenDSID))
		for k, v := range seenDSID {
			out[k] = v
		}
		return out
	}

	rt := testRoundTripper(func(r *http.Request) (*http.Response, error) {
		if dsid := r.Header.Get("X-Dsid"); dsid != "" {
			mu.Lock()
			seenDSID[dsid]++
			mu.Unlock()
		}
		// Respond with an XML plist containing a master HLS URL so M3U8 succeeds.
		body := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>songList</key><array><dict><key>hls-playlist-url</key><string>https://cdn.example/` + r.Header.Get("X-Dsid") + `/master.m3u8</string></dict></array></dict></plist>`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/xml"}},
			Body:       io.NopCloser(bytes.NewBufferString(body)),
		}, nil
	})

	s := New(Options{DataDir: dataDir})
	s.client = &http.Client{Transport: rt}
	defer s.Close()
	s.storage.set(accountsKey, []accountEntry{
		{ID: "acct-jp-a", Method: SignInMethodBuiltin, Selector: jpA, AppleID: "jp-a@example.com", Storefront: "jp"},
		{ID: "acct-jp-b", Method: SignInMethodBuiltin, Selector: jpB, AppleID: "jp-b@example.com", Storefront: "jp"},
		{ID: "acct-cn-a", Method: SignInMethodBuiltin, Selector: cnA, AppleID: "cn-a@example.com", Storefront: "cn"},
	})
	s.storage.set(currentKey, accountPrefix+"acct-jp-a")
	s.storage.set(storefrontKey, "jp")
	if err := s.configureCurrentEngine(); err != nil {
		t.Fatalf("configureCurrentEngine(jp-a): %v", err)
	}

	eng, err := s.nativeEngine()
	if err != nil {
		t.Fatalf("nativeEngine: %v", err)
	}
	ids := []string{"9701", "9702", "9703", "9704"}
	// Even if target playability is attested, Ringo keeps CrossRegionOff and binds playback strictly.
	eng.MarkTargetPlayable("jp", ids)

	sessionA, err := s.playbackSession()
	if err != nil {
		t.Fatalf("playbackSession(jp-a): %v", err)
	}
	resAccts, err := sessionA.HTTPClient().Get(sessionA.BaseURL() + "/accounts")
	if err != nil {
		t.Fatalf("sessionA /accounts: %v", err)
	}
	var acctPayload struct {
		Accounts []amcore.AccountInfo `json:"accounts"`
	}
	_ = json.NewDecoder(resAccts.Body).Decode(&acctPayload)
	resAccts.Body.Close()
	if len(acctPayload.Accounts) != 1 || acctPayload.Accounts[0].ID != jpA {
		t.Fatalf("sessionA /accounts = %+v, want only %s", acctPayload.Accounts, jpA)
	}
	for _, id := range ids {
		// Calling /find/{id} on the session's bound amhelper exercises FairPlayEngine.M3U8.
		req, _ := http.NewRequest(http.MethodGet, sessionA.BaseURL()+"/find/"+id, nil)
		res, err := sessionA.HTTPClient().Do(req)
		if err != nil {
			t.Fatalf("sessionA /find/%s: %v", id, err)
		}
		res.Body.Close()
	}
	gotA := snapshotSeen()
	if gotA["20001"] != len(ids) || gotA["20002"] != 0 || gotA["30001"] != 0 {
		t.Fatalf("active jp-a playback DSIDs = %v, want only 20001 (%d hits)", gotA, len(ids))
	}

	// Switching to cn-a revokes the old session and pins all new playback requests to cn-a.
	resetSeen()
	s.storage.set(currentKey, accountPrefix+"acct-cn-a")
	s.storage.set(storefrontKey, "cn")
	if err := s.configureCurrentEngine(); err != nil {
		t.Fatalf("configureCurrentEngine(cn-a): %v", err)
	}
	sessionC, err := s.playbackSession()
	if err != nil {
		t.Fatalf("playbackSession(cn-a): %v", err)
	}
	for i := range 3 {
		id := strconv.Itoa(9800 + i)
		req, _ := http.NewRequest(http.MethodGet, sessionC.BaseURL()+"/find/"+id, nil)
		res, err := sessionC.HTTPClient().Do(req)
		if err != nil {
			t.Fatalf("sessionC /find/%s: %v", id, err)
		}
		res.Body.Close()
	}
	gotC := snapshotSeen()
	if gotC["30001"] != 3 || gotC["20001"] != 0 || gotC["20002"] != 0 {
		t.Fatalf("active cn-a playback DSIDs = %v, want only 30001 (3 hits)", gotC)
	}
}

// Catalog and browsing audio hints collected before the playback session opens
// must feed the shared HintStore so uncached lossless plays hit enhancedHls
// without extra catalog lookups, while unexpanded items never poison the store.
func TestPendingAudioTraitsAvoidCatalogLookup(t *testing.T) {
	var catalogCalls atomic.Int32
	var prepareCalls atomic.Int32
	var mu sync.Mutex
	gotMaster := map[string]string{}
	gotKind := map[string]string{}

	const (
		hls1 = "https://aod-ssl.itunes.apple.com/1001/master.m3u8"
		hls2 = "https://aod-ssl.itunes.apple.com/1002/master.m3u8"
		hls3 = "https://aod-ssl.itunes.apple.com/1003/master.m3u8"
		hls4 = "https://aod-ssl.itunes.apple.com/1004/master.m3u8"
		hls5 = "https://aod-ssl.itunes.apple.com/1005/master.m3u8"
	)

	ts := newTestSource(t, func(r *http.Request) *http.Response {
		switch {
		case strings.Contains(r.URL.Path, "/v1/catalog/") && strings.Contains(r.URL.Path, "/albums/5001"):
			return answer(200, `{"data":[{"id":"5001","type":"albums","attributes":{"name":"Album"},"relationships":{"tracks":{"data":[{"id":"1005","type":"songs","attributes":{"name":"Data Song","audioTraits":["lossless"],"extendedAssetUrls":{"enhancedHls":"`+hls5+`"}}}]}}}]}`)
		case strings.Contains(r.URL.Path, "/v1/catalog/") && strings.Contains(r.URL.Path, "/songs/"):
			catalogCalls.Add(1)
			return answer(404, `{"errors":[]}`)
		case strings.Contains(r.URL.Path, "/prepare/"):
			prepareCalls.Add(1)
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			mu.Lock()
			gotMaster[id] = r.URL.Query().Get("master")
			gotKind[id] = r.URL.Query().Get("kind")
			mu.Unlock()
			return answer(200, `{"codec":"alac","sampleRate":48000,"bitDepth":24,"bandwidth":1200000,"seconds":189.5}`)
		default:
			return answer(404, `{}`)
		}
	})
	ts.storage.set(accountsKey, []accountEntry{{ID: "native", Method: SignInMethodBuiltin, AppleID: "alice@example.com"}})
	ts.storage.set(currentKey, accountPrefix+"native")
	ts.storage.set(userTokenKey, "tok")
	ts.storage.set(storefrontKey, "jp")

	// Production New() wires a bounded EdgeTransport instead of bare http.DefaultTransport.
	if ts.edge == nil {
		t.Fatal("expected Source to initialize an EdgeTransport")
	}

	// 1. Learn traits + enhancedHls for catalog songs, library songs, browse items,
	// station tracks, and amsdk.Data catalog pages while playbackR is still nil.
	if ts.playbackR != nil {
		t.Fatal("expected playback session to be lazily initialized")
	}
	ts.toTrack(&resource{
		ID:   "1001",
		Type: "songs",
		Attributes: &attributes{
			Name:        "Catalog Song",
			AudioTraits: []string{"lossless"},
			ExtendedAssetURLs: &struct {
				EnhancedHLS string `json:"enhancedHls"`
			}{EnhancedHLS: hls1},
		},
	})
	ts.toTrack(&resource{
		ID:   "i.lib1002",
		Type: "library-songs",
		Attributes: &attributes{
			Name:       "Library Song",
			PlayParams: &playParams{ID: "i.lib1002", CatalogID: "1002"},
		},
		Relationships: map[string]*ampapi.Relationship{
			"catalog": {Data: []*resource{{
				ID:   "1002",
				Type: "songs",
				Attributes: &attributes{
					Name:        "Library Song",
					AudioTraits: []string{"lossless"},
					ExtendedAssetURLs: &struct {
						EnhancedHLS string `json:"enhancedHls"`
					}{EnhancedHLS: hls2},
				},
			}}},
		},
	})
	ts.browseTrack(ambrowse.Item{
		ID:          "1003",
		RawType:     "library-songs",
		Title:       "Browse Library Song",
		AudioTraits: []string{"lossless"},
		EnhancedHLS: hls3,
	})
	ts.trackFromAMPSong(ampapi.Song{
		ID:          "1004",
		Name:        "Station Song",
		AudioTraits: []string{"lossless"},
		EnhancedHLS: hls4,
	})
	if _, err := withMusicData(ts.Source, "jp", func(data *amsdk.Data) (ampapi.Collection, error) {
		return data.Catalog().Album(ts.ctx, "5001")
	}); err != nil {
		t.Fatalf("withMusicData Album(5001): %v", err)
	}

	wantMasters := map[string]string{"1001": hls1, "1002": hls2, "1003": hls3, "1004": hls4, "1005": hls5}
	for _, id := range []string{"1001", "1002", "1003", "1004", "1005"} {
		st, err := ts.Stream(id, "hires")
		if err != nil {
			t.Fatalf("Stream(%s, hires): %v", id, err)
		}
		if st.Codec != "alac" || st.SampleRate != 48000 {
			t.Fatalf("Stream(%s) = %+v", id, st)
		}
		mu.Lock()
		got := gotMaster[id]
		mu.Unlock()
		if got != wantMasters[id] {
			t.Fatalf("Stream(%s) prepare master = %q, want %q", id, got, wantMasters[id])
		}
	}
	if catalogCalls.Load() != 0 {
		t.Fatalf("expected 0 catalog metadata lookups for noted songs, got %d", catalogCalls.Load())
	}
	if prepareCalls.Load() != 5 {
		t.Fatalf("expected 5 prepare calls, got %d", prepareCalls.Load())
	}

	// 2. Lightweight nodes and unexpanded library songs must not populate
	// HintStore with empty known traits that would skip lossless playback.
	ts.toTrack(&resource{
		ID:         "3001",
		Type:       "songs",
		Attributes: &attributes{Name: "Lightweight Catalog Song"},
	})
	ts.browseTrack(ambrowse.Item{
		ID:          "3002",
		RawType:     "library-songs",
		Title:       "Unexpanded Library Song",
		AudioTraits: []string{},
	})
	ts.browseTrack(ambrowse.Item{
		ID:      "3003",
		RawType: "songs",
		Title:   "Lightweight Browse Song",
	})
	ts.trackFromAMPSong(ampapi.Song{
		ID:   "3004",
		Name: "Lightweight AMP Song",
	})
	for _, id := range []string{"3001", "3002", "3003", "3004"} {
		if h, ok := ts.audioHints.Lookup("jp", id); ok {
			t.Fatalf("lightweight item %s unexpectedly populated audioHints: %+v", id, h)
		}
	}
	for _, id := range []string{"3001", "3002"} {
		st, err := ts.Stream(id, "hires")
		if err != nil {
			t.Fatalf("Stream(%s, hires): %v", id, err)
		}
		mu.Lock()
		kind := gotKind[id]
		mu.Unlock()
		if kind != "" || st.Codec != "alac" {
			t.Fatalf("Stream(%s, hires) skipped lossless: kind=%q stream=%+v", id, kind, st)
		}
	}

	// 3. Fresh shared hints override older stereo traits cached on disk.
	// Song 1005 was resolved above as stereo lossless and saved in playback.json.
	// Closing the session leaves that disk entry intact while clearing in-memory
	// hints; a fresh browse advertising Atmos must attempt binaural Atmos.
	ts.resetPlaybackResolver()
	ts.browseTrack(ambrowse.Item{
		ID:          "1005",
		RawType:     "songs",
		Title:       "Data Song (Now With Atmos)",
		AudioTraits: []string{"lossless", "atmos"},
		EnhancedHLS: hls5,
	})
	if _, err := ts.Stream("1005", "hires+headphones"); err != nil {
		t.Fatalf("Stream(1005, hires+headphones): %v", err)
	}
	mu.Lock()
	atmosKind := gotKind["1005"]
	mu.Unlock()
	if atmosKind != "binaural" {
		t.Fatalf("expected fresh Atmos hint to override disk stereo cache, got prepare kind=%q", atmosKind)
	}

	// 4. Switching accounts clears shared hints from the previous account.
	ts.resetPlaybackResolver()
	ts.noteAudioTraits("2001", []string{"lossless"})
	if _, ok := ts.audioHints.Lookup("jp", "2001"); !ok {
		t.Fatal("expected noteAudioTraits to record into audioHints before reset")
	}
	ts.resetPlaybackResolver()
	if _, ok := ts.audioHints.Lookup("jp", "2001"); ok {
		t.Fatal("expected resetPlaybackResolver to clear audioHints")
	}
}
