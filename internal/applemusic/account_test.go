package applemusic

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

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
	if err != nil || a == nil || a.Name != "Alex" || !a.Shared {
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

	old := newTestSource(t, f.serve(t))
	old.setSettings(map[string]string{"mediaUserToken": "tokCN"})
	old.storage.set(userTokenKey, "tokCN")
	old.storage.set(storefrontKey, "cn")
	if _, err := old.Account(); err != nil {
		t.Fatal(err)
	}
	manual := choiceByMethod(t, old, SignInMethodToken)
	if !manual.Current || old.userToken() != "tokCN" {
		t.Errorf("manual migration %+v", manual)
	}
}

func TestAccountMethodsAndSwitching(t *testing.T) {
	f := &fakeAccounts{
		accepted: map[string]fakeWho{
			"tokA": {sf: "us", social: "pA", name: "Alex"},
			"tokM": {sf: "hk", social: "pM", name: "Manual"},
		},
	}
	ts := newTestSource(t, f.serve(t))

	if got := accountName(ts.AddAccount(SignInMethodWeb, music.AccountFields{Token: "tokA"})); got != "Alex" {
		t.Fatalf("web: %s", got)
	}
	web := choiceByMethod(t, ts, SignInMethodWeb)
	if web.Lossless || web.Name != "Alex" || !web.Current {
		t.Errorf("web choice %+v", web)
	}
	if got := accountName(ts.AddAccount(SignInMethodToken, music.AccountFields{Token: "media-user-token=tokM"})); got != "Manual" {
		t.Fatalf("manual: %s", got)
	}
	manual := choiceByMethod(t, ts, SignInMethodToken)
	if manual.Lossless || ts.userToken() != "tokM" {
		t.Errorf("manual choice %+v token %q", manual, ts.userToken())
	}

	if _, err := ts.UseAccount(web.ID); err != nil {
		t.Fatal(err)
	}
	if ts.hasWrapper() || ts.userToken() != "tokA" {
		t.Errorf("web current: hasWrapper=%v token=%q", ts.hasWrapper(), ts.userToken())
	}
}

// Manually pasted tokens are never refreshed: Apple rejecting one marks the
// account until a new one is pasted.
func TestManualTokenRejected(t *testing.T) {
	f := &fakeAccounts{accepted: map[string]fakeWho{"tok": {sf: "us"}}}
	ts := newTestSource(t, f.serve(t))
	_, err := ts.AddAccount(SignInMethodToken, music.AccountFields{Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	delete(f.accepted, "tok")
	f.mu.Unlock()
	if _, err := ts.me("/library/songs", nil, reqOpts{}); !errors.Is(err, music.ErrSignIn) {
		t.Fatalf("asking Apple: %v", err)
	}
	ch := choiceByMethod(t, ts, SignInMethodToken)
	if !ch.TokenRejected {
		t.Errorf("choice %+v", ch)
	}
}

// Two tokens of one Apple Music profile are one account; the newer token
// replaces the older.
func TestSameProfileIsOneAccount(t *testing.T) {
	f := &fakeAccounts{accepted: map[string]fakeWho{
		"one": {sf: "us", social: "same", name: "Alex"}, "two": {sf: "us", social: "same", name: "Alex"},
	}}
	ts := newTestSource(t, f.serve(t))
	first, err := ts.AddAccount(SignInMethodToken, music.AccountFields{Token: "one"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := ts.AddAccount(SignInMethodToken, music.AccountFields{Token: "two"})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || ts.userToken() != "two" {
		t.Errorf("ids %q %q token %q", first.ID, second.ID, ts.userToken())
	}
	if _, n := currentChoice(t, ts); n != 1 {
		t.Errorf("%d accounts", n)
	}
}
