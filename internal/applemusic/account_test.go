package applemusic

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"ringo/internal/music"
)

// fakeAccounts stands in for Apple and a remote wrapper. Apple accepts the
// tokens in accepted; the wrapper's /status and /token are those of
// wrapper-manager and hold tokens by instance ID.
type fakeAccounts struct {
	mu          sync.Mutex
	accepted    map[string]fakeWho
	held        []heldAccount
	tokens      map[string]string
	next        int64
	wrapperDown bool
	asked       []string
}

type fakeWho struct{ sf, social, name string }
type heldAccount struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Region string `json:"region"`
}

type recordingHelper struct {
	fakeHelper
	mu       sync.Mutex
	wrappers [][2]string
}

func (r *recordingHelper) SetWrapper(wrapperURL, wrapperKey string) error {
	r.mu.Lock()
	r.wrappers = append(r.wrappers, [2]string{wrapperURL, wrapperKey})
	r.mu.Unlock()
	return nil
}

func (r *recordingHelper) lastWrapper() [2]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.wrappers) == 0 {
		return [2]string{}
	}
	return r.wrappers[len(r.wrappers)-1]
}

func answerOf(status int, v any) *http.Response { return answer(status, v) }

func (f *fakeAccounts) serve(t *testing.T) func(*http.Request) *http.Response {
	return func(r *http.Request) *http.Response {
		f.mu.Lock()
		defer f.mu.Unlock()
		u := r.URL
		if u.Host == "wrapper.example" || u.Host == "other.example" {
			if f.wrapperDown {
				return nil
			}
			switch u.Path {
			case "/status":
				instances := make([]map[string]any, 0, len(f.held))
				regions := map[string]bool{}
				for _, h := range f.held {
					instances = append(instances, map[string]any{"id": h.ID, "name": h.Name, "region": h.Region, "ready": true})
					regions[h.Region] = true
				}
				var rs []string
				for r := range regions {
					rs = append(rs, r)
				}
				return answerOf(200, map[string]any{"code": 0, "data": map[string]any{"ready": true, "regions": rs, "instances": instances}})
			case "/token":
				named := u.Query().Get("instance")
				if named == "" {
					named = u.Query().Get("account")
				}
				f.asked = append(f.asked, "token "+u.Host+" "+named)
				key := named
				if key == "" && len(f.held) == 1 {
					key = f.held[0].ID
				}
				if f.tokens[key] == "" {
					return answerOf(404, map[string]any{"code": -1, "msg": "account not held"})
				}
				return answerOf(200, map[string]any{"code": 0, "data": map[string]any{"token": f.tokens[key], "region": "jp", "next_refresh_at": f.next, "account": key, "instance": key}})
			}
			return answerOf(404, "{}")
		}
		if r.Method == "HEAD" {
			return answerOf(404, "{}")
		}
		if u.Host == "music.apple.com" {
			if u.Path == "/" || u.Path == "" {
				return answerOf(200, `<script src="/assets/index-1.js">`)
			}
			return answerOf(200, "eyJhbGciOiJFUzI1NiJ9.e30.sig")
		}
		user := r.Header.Get("media-user-token")
		f.asked = append(f.asked, u.Path+" "+user)
		w, ok := f.accepted[user]
		if !ok {
			return answerOf(401, "")
		}
		switch u.Path {
		case "/v1/me/storefront":
			return answerOf(200, map[string]any{"data": []any{map[string]any{"id": w.sf}}})
		case "/v1/me/social-profile":
			if w.social == "" {
				return answerOf(200, map[string]any{"data": []any{}})
			}
			return answerOf(200, map[string]any{"data": []any{map[string]any{"id": w.social, "attributes": map[string]any{"name": w.name}}}})
		case "/v1/me/account", "/v1/me/library/songs":
			return answerOf(200, map[string]any{"data": []any{}})
		}
		t.Errorf("unexpected fetch %s", u)
		return answerOf(500, "")
	}
}

func (f *fakeAccounts) askedOf(prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, a := range f.asked {
		if strings.HasPrefix(a, prefix) {
			out = append(out, a)
		}
	}
	f.asked = nil
	return out
}

func accountName(a *music.Account, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	if a == nil {
		return "<none>"
	}
	return a.Name
}

func currentChoice(t *testing.T, ts *testSource) (string, int) {
	t.Helper()
	list, err := ts.Accounts(false)
	if err != nil {
		t.Fatal(err)
	}
	cur := ""
	for _, c := range list {
		if c.Current {
			cur = c.ID
		}
	}
	return cur, len(list)
}

func choiceByMethod(t *testing.T, ts *testSource, method string) music.AccountChoice {
	t.Helper()
	list, err := ts.Accounts(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Method == method {
			return c
		}
	}
	t.Fatalf("no %s account in %+v", method, list)
	return music.AccountChoice{}
}

// Tokens and wrapper settings kept before every account carried its method
// migrate without dropping the sign-in in use.
func TestAccountsMigrate(t *testing.T) {
	f := &fakeAccounts{accepted: map[string]fakeWho{"tokCN": {sf: "cn"}}}
	ts := newTestSource(t, f.serve(t))
	ts.setSettings(map[string]string{"wrapper": "http://wrapper.example", "source": "remote", "wrapperAccount": "inst-cn"})
	ts.storage.set(userTokenKey, "tokCN")
	ts.storage.set(wrapperAcctKey, legacyFromWrapper{Of: "remote\nhttp://wrapper.example\n\ninst-cn", Token: "tokCN", Next: ts.now() + time.Hour.Milliseconds(), Region: "cn"})
	ts.storage.set(storefrontKey, "cn")
	ts.storage.set(profileKey, profile{Name: "Alex", ImageURL: "image", At: ts.now()})

	a, err := ts.Account()
	if err != nil || a == nil || a.Name != "Alex" || a.Shared {
		t.Fatalf("account %+v, %v", a, err)
	}
	list, err := ts.Accounts(false)
	if err != nil || len(list) != 1 {
		t.Fatalf("listed %+v, %v", list, err)
	}
	if list[0].Method != SignInMethodBuiltin || list[0].Name != "Alex" || list[0].ImageURL != "image" || list[0].Region != "cn" || !list[0].Lossless {
		t.Errorf("migrated %+v", list[0])
	}
	if ts.Setting("wrapper") != "" || ts.Setting("wrapperAccount") != "" || ts.Setting("source") != "" {
		t.Error("global wrapper settings are still there")
	}

	// Legacy token-only accounts are not carried forward in native-only mode.
	old := newTestSource(t, f.serve(t))
	old.setSettings(map[string]string{"mediaUserToken": "tokCN"})
	old.storage.set(userTokenKey, "tokCN")
	old.storage.set(storefrontKey, "cn")
	if list, err := old.Accounts(false); err != nil || len(list) != 0 {
		t.Errorf("legacy token migration listed = %+v, err = %v; want empty", list, err)
	}
}

func TestNativeAccountNoStorageTokenMirrorAndSharedAMPClient(t *testing.T) {
	f := &fakeAccounts{accepted: map[string]fakeWho{"tokNative": {sf: "us", name: "Pat"}}}
	ts := newTestSource(t, f.serve(t))
	entry := ts.upsertAccount(accountEntry{
		Method:   SignInMethodBuiltin,
		AppleID:  "pat@example.com",
		Selector: "pat-sel",
	})
	got := &preparedNative{
		selector: "pat-sel",
		appleID:  "pat@example.com",
		region:   "us",
	}
	got.token.MusicToken = "tokNative"
	if err := ts.usePreparedNativeAccount(entry, got, who{
		profile:    profile{Name: "Pat", At: ts.now()},
		storefront: "us",
	}); err != nil {
		t.Fatalf("usePreparedNativeAccount: %v", err)
	}
	if raw := ts.storage.getString(userTokenKey); raw != "" {
		t.Errorf("storage userTokenKey = %q, want empty (no disk mirror)", raw)
	}
	if raw := ts.storage.getString(wrapperAcctKey); raw != "" {
		t.Errorf("storage wrapperAcctKey = %q, want empty (no disk mirror)", raw)
	}
	if tok := ts.userToken(); tok != "tokNative" {
		t.Errorf("userToken() = %q, want tokNative", tok)
	}
	if !ts.signedIn() {
		t.Error("signedIn() = false, want true")
	}
	eng, err := ts.nativeEngine()
	if err != nil {
		t.Fatalf("nativeEngine: %v", err)
	}
	if eng.AMPClient() != ts.sharedAMPClient() {
		t.Error("amcore.Manager and Ringo do not share the same ampapi.Client")
	}
	if eng.AMPClient().RequestGate() != ts.gate {
		t.Error("shared ampapi.Client does not reuse Ringo's RequestGate")
	}
}

// nativeError maps amcore v1.2.0 sentinel errors into the music.Err* kinds the UI handles.
func TestNativeErrorMappings(t *testing.T) {
	cases := []struct {
		in   error
		want error
	}{
		{amcore.ErrRegionalUnavailable, music.ErrUnavailable},
		{amcore.ErrSubscriptionInactive, music.ErrUnavailable},
		{amcore.ErrAccountLimit, music.ErrSetup},
		{amcore.ErrLoginSessionBusy, music.ErrSignIn},
		{amcore.ErrInvalidTwoStepCode, music.ErrSignIn},
		{amcore.ErrLoginSessionNotFound, music.ErrSignIn},
	}
	for _, tc := range cases {
		got := nativeError(tc.in)
		if !errors.Is(got, tc.want) {
			t.Errorf("nativeError(%v) = %v, want %v", tc.in, got, tc.want)
		}
		if music.Reason(got) == "" {
			t.Errorf("nativeError(%v) returned empty user-facing reason", tc.in)
		}
	}
}

// CancelLogin does not lazily initialize the native engine when none is open,
// and forwards cleanly once the engine is running.
func TestCancelLoginEngineLifecycle(t *testing.T) {
	f := &fakeAccounts{}
	ts := newTestSource(t, f.serve(t))
	ts.CancelLogin("user@example.com")
	if ts.engine != nil {
		t.Fatal("CancelLogin lazily opened native engine")
	}
	if _, err := ts.nativeEngine(); err != nil {
		t.Fatalf("nativeEngine: %v", err)
	}
	ts.CancelLogin("user@example.com")
}
