package app

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// Clicking the account row drops its menu, which takes the focus so the
// arrows walk its items, and Escape or a second click puts it away.
func TestAccountMenu(t *testing.T) {
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "小明"}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	if err := tt.Click("小明"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.accountOpen.Peek() || !tt.HasText("Sign Out") {
		t.Fatalf("menu not open: %v", a.accountOpen.Peek())
	}
	if !tt.Focused("Settings…") {
		t.Fatal("the first item has no focus")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("Sign Out") {
		t.Fatal("Down did not move to signing out")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.accountOpen.Peek() {
		t.Fatal("Escape left the menu open")
	}

	tt.Click("小明")
	tt.Frame()
	tt.Click("小明")
	tt.Frame()
	if a.accountOpen.Peek() {
		t.Fatal("a second click left the menu open")
	}
}

// My Page in the account menu opens the listener's own page at the source,
// and loads it anew each time, as what they follow changes on other pages.
func TestAccountMyPage(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.account = &music.Account{ID: "1", Name: "小明", Page: "user:1"}
	asked := make(chan string, 4)
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		return &music.Browse{Title: "小明", ImageURL: "https://example.com/a.jpg", Description: "3 关注 · 5 粉丝\n你好",
			Sections: []music.Section{{Title: "创建的歌单", Empty: "暂无公开歌单"}}}, nil
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	tt.Click("小明")
	tt.Frame()
	if !tt.Focused("Profile") {
		t.Fatal("My Page isn't first in the menu")
	}
	if err := tt.Click("Profile"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if want := (route{page: pageBrowse, id: "user:1"}); a.route.Peek() != want || a.accountOpen.Peek() {
		t.Fatalf("route %+v, menu open %v", a.route.Peek(), a.accountOpen.Peek())
	}
	if got := wait(t, asked, "the page"); got != "user:1" {
		t.Fatalf("asked for %q", got)
	}
	runPost(t, ch)
	tt.Frame()

	a.open(route{page: pageHome})
	tt.Frame()
	tt.Click("小明")
	tt.Frame()
	tt.Click("Profile")
	wait(t, asked, "the page again")
}

// With MM_FRAMES set, saves the foot of the sidebar with the account menu
// open, light and dark.
func TestAccountMenuFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, dark := range []bool{false, true} {
		a := newTestApp()
		a.account = &music.Account{ID: "1", Name: "小明"}
		tt := ui.NewTester(a.view, 1000, 600)
		tt.SetDark(dark)
		tt.Frame()
		tt.Click("小明")
		tt.Advance(time.Second)
		tt.Frame()
		img := tt.Image()
		s := float32(img.Bounds().Dx()) / 1000
		crop := image.Rect(0, int(400*s), int((sidebarWidth+20)*s), img.Bounds().Dy())
		out := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
		draw.Draw(out, out.Bounds(), img, crop.Min, draw.Src)
		name := "account-light.png"
		if dark {
			name = "account-dark.png"
		}
		saveFrame(t, dir, name, out)
	}
}

// withAccounts gives the app of newTestApp accounts to switch to: Alex and
// Sam, signed in to here, and two the wrapper lends, of which current is
// the one signed in with. Made up: none is anyone's.
func withAccounts(a *app, current string) []music.AccountChoice {
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	list := []music.AccountChoice{
		{ID: "own:1", Name: "Alex", ImageURL: "avatar:alex", Region: "us", Method: music.SignInMethodWeb, Used: at.Add(3 * time.Hour)},
		{ID: "own:2", Name: "Sam", Region: "jp", Method: music.SignInMethodToken, Used: at.Add(2 * time.Hour)},
		{ID: "wrapper:a", Name: "jamie@example.com", Region: "cn", Method: music.SignInMethodRemote, Shared: true, Lossless: true, Used: at.Add(time.Hour)},
		{ID: "wrapper:rt", Name: "Token Plus", Region: "us", Method: music.SignInMethodRemoteToken, Lossless: true},
		{ID: "wrapper:b", Name: "Account in GB", Region: "gb", Method: music.SignInMethodBuiltin, Shared: true, Lossless: true},
	}
	for i := range list {
		if list[i].ID == current {
			list[i].Current = true
			a.account = &music.Account{ID: current, Name: list[i].Name, ImageURL: list[i].ImageURL, Shared: list[i].Shared}
		}
	}
	img := coverImage(style.RGB(240, 150, 90), style.RGB(170, 60, 120))
	for _, px := range []int{54, 78, 90, 120} {
		a.art.art[sized("avatar:alex", px)] = &artwork{bmp: ui.NewBitmap(img)}
	}
	a.library.choices, a.library.choicesAt = list, time.Now()
	fake(a).accounts = func(bool) ([]music.AccountChoice, error) { return list, nil }
	return list
}

// Choosing another account in the account menu switches to it and closes the
// menu, loads what's personal anew once it's there, and leaves what plays
// playing.
func TestSwitchFromAccountMenu(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	withAccounts(a, "own:1")
	a.pl.Cue([]music.Track{song("1", "One"), song("2", "Two")})
	used := make(chan string, 1)
	homes := make(chan struct{}, 4)
	f := fake(a)
	f.useAccount = func(id string) (*music.Account, error) {
		used <- id
		return &music.Account{ID: id, Name: "Sam"}, nil
	}
	f.home = func() (*music.Browse, error) {
		homes <- struct{}{}
		return &music.Browse{}, nil
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	tt.Click("Alex")
	tt.Frame()
	if err := tt.Click("Sam"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	if got := wait(t, used, "the switch"); got != "own:2" || a.accountOpen.Peek() {
		t.Fatalf("switched to %q, menu open %v", got, a.accountOpen.Peek())
	}
	until(t, ch, func() bool { return a.account.ID == "own:2" })
	wait(t, homes, "Home anew")
	if cur := a.pl.Current(); cur == nil || cur.ID != "1" || len(a.pl.Queue()) != 2 {
		t.Errorf("the queue went: %+v", a.pl.Queue())
	}
}

// An account the wrapper lends has no Sign Out in the sidebar menu; one signed
// in to here has. The top account card in Settings is display-only and never
// shows a Sign Out button.
func TestWrapperAccountHasNoSignOut(t *testing.T) {
	for current, want := range map[string]bool{"wrapper:a": false, "own:1": true} {
		a := newTestApp()
		withAccounts(a, current)
		tt := ui.NewTester(a.view, 1000, 700)
		tt.Frame()
		tt.Click(a.account.Name)
		tt.Frame()
		if _, ok := tt.Find("Sign Out"); ok != want {
			t.Errorf("%s: Sign Out in the menu %v", current, ok)
		}
		a.settingsPage.Set("account")
		settings := ui.NewTester(a.settingsView, 780, 900)
		settled(settings)
		if _, ok := settings.Find("Sign Out"); ok {
			t.Errorf("%s: top account card in settings should not show Sign Out", current)
		}
	}
}

// A row of the settings' list switches to its account; a switch that fails
// says why there, and whoever was signed in stays.
func TestSwitchInSettings(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	withAccounts(a, "own:1")
	used := make(chan string, 1)
	fake(a).useAccount = func(id string) (*music.Account, error) {
		used <- id
		return nil, music.Fail(music.ErrSetup, "The wrapper is asleep")
	}
	a.settingsPage.Set("account")
	tt := ui.NewTester(a.settingsView, 780, 900)
	settled(tt)
	if err := tt.Click("jamie@example.com"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, used, "the switch"); got != "wrapper:a" {
		t.Fatalf("switched to %q", got)
	}
	runPost(t, ch)
	settled(tt)
	if _, ok := tt.Find("The wrapper is asleep"); !ok || a.account.ID != "own:1" {
		t.Errorf("account %q, says %q", a.account.ID, tt.Texts())
	}
}

// Add Account… with a Media User Token adds it with what was pasted, and
// switches to it.
func TestAddAccountWithToken(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	withAccounts(a, "own:1")
	added := make(chan string, 1)
	fake(a).addAccount = func(method string, fields music.AccountFields) (*music.Account, error) {
		added <- fields.Token
		return &music.Account{ID: "own:3", Name: "Robin"}, nil
	}
	a.openAddAccount()
	a.adding.method = music.SignInMethodToken
	a.adding.token.Set("not-a-real-token")
	a.addAccount(a.adding.method, a.adding.fields())
	if got := wait(t, added, "the adding"); got != "not-a-real-token" {
		t.Fatalf("added %q", got)
	}
	until(t, ch, func() bool { return a.account.ID == "own:3" })
	if a.adding.method != "" || a.adding.token.Peek() != "" {
		t.Errorf("still adding: %+v", a.adding)
	}
}

// Removing the last (current) account signs the UI out completely: the top
// account card returns to signed-out, playlists and stale switch errors clear,
// and the list is empty.
func TestRemoveCurrentLastAccountSignsOutUI(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	withAccounts(a, "wrapper:b")
	a.library.choices = []music.AccountChoice{{ID: "wrapper:b", Name: "Account in GB", Region: "gb", Method: music.SignInMethodBuiltin, Shared: true, Current: true}}
	a.library.mine = []music.Playlist{{ID: "pl:1", Name: "My List", Mine: true}}
	a.library.switchErr = "The wrapper holds no ready account."
	a.library.needsSetup, a.library.setupReason = true, "old reason"

	f := fake(a)
	f.removeAccount = func(id string) error {
		f.account = func() (*music.Account, error) { return nil, nil }
		f.accounts = func(bool) ([]music.AccountChoice, error) { return nil, nil }
		return nil
	}

	a.removeAccount("wrapper:b")
	until(t, ch, func() bool { return a.account == nil && len(a.library.choices) == 0 && len(a.mine) == 0 })
	if a.library.switchErr != "" {
		t.Fatalf("stale switchErr stayed: %q", a.library.switchErr)
	}
	if a.library.needsSetup || a.library.setupReason != "" {
		t.Fatalf("stale setup state stayed: %v %q", a.library.needsSetup, a.library.setupReason)
	}

	a.settingsPage.Set("account")
	tt := ui.NewTester(a.settingsView, 780, 640)
	settled(tt)
	if _, ok := tt.Find("Sign In"); !ok {
		t.Errorf("signed-out top card didn't offer Sign In: %q", tt.Texts())
	}
	if _, ok := tt.Find("Account in GB"); ok {
		t.Errorf("deleted account still shown: %q", tt.Texts())
	}
}

// Removing the current account when the source falls back to another account
// updates lib.account and reloads personal pages for the fallback account.
func TestRemoveCurrentAccountSwitchesToFallback(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	withAccounts(a, "own:1")
	homes := make(chan struct{}, 4)
	f := fake(a)
	f.home = func() (*music.Browse, error) {
		homes <- struct{}{}
		return &music.Browse{}, nil
	}
	f.removeAccount = func(id string) error {
		f.account = func() (*music.Account, error) {
			return &music.Account{ID: "own:2", Name: "Sam"}, nil
		}
		f.accounts = func(bool) ([]music.AccountChoice, error) {
			return []music.AccountChoice{{ID: "own:2", Name: "Sam", Current: true}}, nil
		}
		return nil
	}

	a.removeAccount("own:1")
	until(t, ch, func() bool { return a.account != nil && a.account.ID == "own:2" })
	wait(t, homes, "Home reloaded for fallback account")
}

// An account signed in to here, not the current one, is removed from its
// row's menu; the current one and the wrapper's have none.
func TestRemoveAccount(t *testing.T) {
	a := newTestApp()
	withAccounts(a, "own:1")
	removed := make(chan string, 1)
	fake(a).removeAccount = func(id string) error { removed <- id; return nil }
	a.removeAccount("own:2")
	if got := wait(t, removed, "the removing"); got != "own:2" {
		t.Fatalf("removed %q", got)
	}
}

// Of many accounts the menu lists the six used last, the current one
// always, in the list's order, and says there are more; of one, none.
func TestMenuChoices(t *testing.T) {
	var all []music.AccountChoice
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i := range 8 {
		all = append(all, music.AccountChoice{ID: fmt.Sprint(i), Used: at.Add(time.Duration(i) * time.Hour)})
	}
	all[0].Current = true
	shown, more := menuChoices(all)
	var ids []string
	for _, c := range shown {
		ids = append(ids, c.ID)
	}
	if want := []string{"0", "3", "4", "5", "6", "7"}; !slices.Equal(ids, want) || !more {
		t.Errorf("shown %q, more %v", ids, more)
	}
	if shown, _ := menuChoices(all[:1]); shown != nil {
		t.Errorf("one alone: %+v", shown)
	}
}

// With MM_FRAMES set, saves the settings' account page with two accounts
// signed in to here and two the wrapper lends: one of them current, then a
// wrapper's; at the narrowest; in Chinese; with Add Account… open; and
// without the wrapper answering. And the account menu, light and dark.
func TestAccountsFrames(t *testing.T) {
	dir := framesDir(t)
	settingsShot := func(name string, w, h int, dark bool, set func(a *app)) {
		a := newTestApp()
		fake(a).vals["wrapper"] = "http://wrapper.example"
		withAccounts(a, "own:1")
		a.settingsPage.Set("account")
		if set != nil {
			set(a)
		}
		tt := ui.NewTester(a.settingsView, float32(w), float32(h))
		tt.SetDark(dark)
		settled(tt)
		saveFrame(t, dir, name, tt.Image())
	}
	settingsShot("accounts-dark.png", 780, 640, true, nil)
	settingsShot("accounts-light.png", 780, 640, false, nil)
	settingsShot("accounts-min-dark.png", 640, 420, true, nil)
	settingsShot("accounts-wrapper-current-dark.png", 780, 640, true, func(a *app) { withAccounts(a, "wrapper:a") })
	for _, m := range []string{music.SignInMethodWeb, music.SignInMethodToken, music.SignInMethodRemote, music.SignInMethodRemoteToken, music.SignInMethodBuiltin} {
		settingsShot("accounts-add-"+m+"-dark.png", 780, 640, true, func(a *app) {
			a.adding = addingAccount{method: m}
			a.adding.ensure()
			a.adding.token.Set("not-a-real-token")
			a.adding.wrapper.Set("https://wrapper.example")
			a.adding.selector.Set("jamie@example.com")
			a.adding.appleID.Set("jamie@example.com")
			a.adding.password.Set("password")
			a.settingsPage.Set("add-account")
		})
	}
	settingsShot("accounts-no-wrapper-dark.png", 780, 640, true, func(a *app) {
		a.library.choices = a.library.choices[:2]
		a.library.choicesErr = "amhelper: wrapper /status: connection refused"
	})
	func() {
		defer i18n.SetLanguage(i18n.English)
		i18n.SetLanguage(i18n.Chinese)
		settingsShot("accounts-zh-dark.png", 780, 640, true, func(a *app) {
			a.library.choices[3].Name = i18n.Tf("Account in %s", "GB")
		})
		settingsShot("accounts-add-web-zh-light.png", 780, 640, false, func(a *app) {
			a.adding = addingAccount{method: music.SignInMethodWeb}
			a.adding.ensure()
			a.settingsPage.Set("add-account")
		})
		settingsShot("accounts-add-remote-zh-light.png", 780, 640, false, func(a *app) {
			a.adding = addingAccount{method: music.SignInMethodRemote}
			a.adding.ensure()
			a.adding.wrapper.Set("https://wrapper.example")
			a.settingsPage.Set("add-account")
		})
		settingsShot("accounts-add-remote-step2-accounts-zh-dark.png", 780, 640, true, func(a *app) {
			a.adding = addingAccount{
				method:          music.SignInMethodRemote,
				remoteConnected: true,
				remoteURL:       "https://wrapper.example",
				remoteAccounts: []music.RemoteWrapperAccount{
					{ID: "inst-1", Name: "alice@icloud.com", Region: "cn", Ready: true},
					{ID: "inst-2", Name: "bob@icloud.com", Region: "jp", Ready: true},
				},
				remoteSelected: map[int]bool{0: true, 1: true},
			}
			a.adding.ensure()
			a.adding.wrapper.Set("https://wrapper.example")
			a.settingsPage.Set("add-account")
		})
		settingsShot("accounts-add-remote-step2-decrypt-zh-dark.png", 780, 640, true, func(a *app) {
			a.adding = addingAccount{
				method:          music.SignInMethodRemote,
				remoteConnected: true,
				remoteURL:       "https://decrypt-only.example",
				showToken:       true,
			}
			a.adding.ensure()
			a.adding.wrapper.Set("https://decrypt-only.example")
			a.settingsPage.Set("add-account")
		})
		for _, dark := range []bool{false, true} {
			a := newTestApp()
			a.openOnboarding()
			tt := ui.NewTester(a.view, 960, 680)
			tt.SetDark(dark)
			settled(tt)
			name := "onboarding-zh-light.png"
			if dark {
				name = "onboarding-zh-dark.png"
			}
			saveFrame(t, dir, name, tt.Image())
		}
	}()

	for _, dark := range []bool{false, true} {
		a := newTestApp()
		withAccounts(a, "own:1")
		tt := ui.NewTester(a.view, 1000, 600)
		tt.SetDark(dark)
		tt.Frame()
		tt.Click("Alex")
		tt.Advance(time.Second)
		tt.Frame()
		img := tt.Image()
		s := float32(img.Bounds().Dx()) / 1000
		crop := image.Rect(0, int(260*s), int((sidebarWidth+20)*s), img.Bounds().Dy())
		out := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
		draw.Draw(out, out.Bounds(), img, crop.Min, draw.Src)
		name := "account-menu-light.png"
		if dark {
			name = "account-menu-dark.png"
		}
		saveFrame(t, dir, name, out)
	}
}

// Sign in to X in the account row opens the dialog, whose Sign In calls the source,
// and the account shows; Sign Out goes back.
func TestSignInAndOut(t *testing.T) {
	asked := make(chan struct{}, 1)
	signedOut := make(chan struct{}, 1)
	a := newTestApp()
	ch := posts(a)
	f := fake(a)
	f.signIn = func() (*music.Account, error) {
		asked <- struct{}{}
		return &music.Account{ID: "1", Name: "小明"}, nil
	}
	f.signOut = func() error { signedOut <- struct{}{}; return nil }
	a.homeLoading = true // for the dialog's Sign In to be the one that shows
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Sign in to Apple Music"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if !a.signIn.open.Peek() {
		t.Fatal("onboarding didn't open")
	}
	if err := tt.Click("Web"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click("Sign In on Apple's Page"); err != nil {
		t.Fatal(err)
	}
	wait(t, asked, "signing in")
	until(t, ch, func() bool { return a.account != nil })
	if a.signIn.open.Peek() || a.signIn.waiting {
		t.Errorf("the dialog stayed: %+v", a.signIn)
	}
	settled(tt)
	if _, ok := tt.Find("小明"); !ok {
		t.Fatalf("no account in %q", tt.Texts())
	}
	if _, ok := tt.Find("Sign in to Apple Music"); ok {
		t.Error("still offers to sign in")
	}

	if err := tt.Click("小明"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Sign Out"); err != nil {
		t.Fatal(err)
	}
	wait(t, signedOut, "signing out")
	settled(tt)
	if a.account != nil {
		t.Error("still signed in")
	}
	if _, ok := tt.Find("Sign in to Apple Music"); !ok {
		t.Errorf("doesn't offer to sign in again: %q", tt.Texts())
	}
}

// Sign In in the settings opens Settings -> Add Account directly instead of
// popping a dialog in the main window.
func TestSignInFromSettingsAsksThere(t *testing.T) {
	a := newTestApp()
	a.settingsPage.Set("account")
	main := ui.NewTester(a.view, 1200, 800)
	settings := ui.NewTester(a.settingsView, 780, 1000)
	main.Frame()
	settings.Frame()
	if err := settings.Click("Sign In"); err != nil {
		t.Fatal(err)
	}
	settled(settings)
	settled(main)
	if a.settingsPage.Peek() != "add-account" {
		t.Fatalf("settingsPage = %q, want add-account", a.settingsPage.Peek())
	}
	if _, ok := settings.Find("Apple ID"); !ok || !settings.HasText("Sign In") {
		t.Errorf("settings didn't show Add Account form: %q", settings.Texts())
	}
	if a.signIn.open.Peek() {
		t.Error("opened main-window onboarding from settings")
	}
}

// Sign In from Add Account in settings anchors the web sign-in window to the
// settings window so it opens above Settings instead of behind it.
func TestSignInFromSettingsTargetsSettingsWindow(t *testing.T) {
	a := newTestApp()
	mainWin := &mygo.Window{}
	settingsWin := &mygo.Window{}
	a.win = mainWin
	a.settingsWin = settingsWin
	asked := make(chan struct{}, 1)
	fake(a).signIn = func() (*music.Account, error) {
		asked <- struct{}{}
		return nil, errors.New("cancelled")
	}
	a.openAddAccount()
	tt := ui.NewTester(a.settingsView, 780, 640)
	settled(tt)
	if err := tt.Click("Web"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click("Sign In on Apple's Page"); err != nil {
		t.Fatal(err)
	}
	wait(t, asked, "web sign-in")
	if got := a.signInOver.Load(); got != settingsWin {
		t.Fatalf("signInOver = %p, want settingsWin %p (mainWin %p)", got, settingsWin, mainWin)
	}
}

// Add Account defaults to Apple ID and switches cleanly between Apple ID, Web
// (with collapsible manual token), and the two-step Remote Wrapper flow:
//  1. Connect -> lists ready accounts from the wrapper for multi-select batch add.
//  2. Connect to a wrapper without accounts -> offers Apple Web sign-in and
//     Media User Token (decrypt-only) sign-in.
func TestAddAccountTabsAndRemoteOptionalToken(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	withAccounts(a, "own:1")
	type req struct {
		method string
		fields music.AccountFields
	}
	got := make(chan req, 4)
	fake(a).addAccount = func(method string, fields music.AccountFields) (*music.Account, error) {
		got <- req{method: method, fields: fields}
		return &music.Account{ID: "own:9", Name: fields.Selector}, nil
	}
	fake(a).probeRemoteWrapper = func(wrapperURL, wrapperKey string) (*music.RemoteWrapperInfo, error) {
		return &music.RemoteWrapperInfo{
			URL:             wrapperURL,
			StatusSupported: true,
			Accounts: []music.RemoteWrapperAccount{
				{ID: "inst-1", Name: "alice@example.com", Region: "cn", Ready: true},
				{ID: "inst-2", Name: "bob@example.com", Region: "jp", Ready: true},
				{ID: "inst-3", Name: "offline@example.com", Region: "us", Ready: false},
			},
		}, nil
	}

	a.openAddAccount()
	tt := ui.NewTester(a.settingsView, 780, 640)
	settled(tt)
	if a.adding.method != music.SignInMethodBuiltin {
		t.Fatalf("default method = %q, want builtin", a.adding.method)
	}
	if err := tt.Click("Web"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if _, ok := tt.Find("Media User Token"); ok {
		t.Fatal("manual token field should start collapsed")
	}
	if err := tt.Click("Use a Media User Token"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if !a.adding.showToken {
		t.Fatal("toggle did not expand manual token")
	}
	if err := tt.Click("Remote Wrapper"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.adding.method != music.SignInMethodRemote {
		t.Fatalf("method = %q, want remote", a.adding.method)
	}

	// Step 1: enter address and connect.
	a.adding.wrapper.Set("https://wrapper.example")
	settled(tt)
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.adding.remoteConnected })
	settled(tt)

	// Step 2 (with accounts): both ready accounts shown and pre-selected; unready omitted.
	if _, ok := tt.Find("alice@example.com"); !ok {
		t.Fatalf("alice@example.com missing: %q", tt.Texts())
	}
	if _, ok := tt.Find("bob@example.com"); !ok {
		t.Fatalf("bob@example.com missing: %q", tt.Texts())
	}
	if _, ok := tt.Find("offline@example.com"); ok {
		t.Fatalf("unready account shouldn't be offered: %q", tt.Texts())
	}
	if err := tt.Click("Add 2 Accounts"); err != nil {
		t.Fatal(err)
	}
	// Added in reverse order so the first selected (inst-1) ends up active.
	r1 := wait(t, got, "remote add #1")
	r2 := wait(t, got, "remote add #2")
	if r1.method != music.SignInMethodRemote || r1.fields.Selector != "inst-2" {
		t.Fatalf("first add = %+v, want inst-2", r1)
	}
	if r2.method != music.SignInMethodRemote || r2.fields.Selector != "inst-1" {
		t.Fatalf("second add = %+v, want inst-1", r2)
	}
	until(t, ch, func() bool { return a.settingsPage.Peek() == "account" })

	// Step 2 (decrypt-only / no ready accounts): offers Web sign-in and MUT.
	remoteWebCalled := make(chan string, 1)
	fake(a).probeRemoteWrapper = func(wrapperURL, wrapperKey string) (*music.RemoteWrapperInfo, error) {
		return &music.RemoteWrapperInfo{URL: wrapperURL, StatusSupported: false}, nil
	}
	fake(a).signInRemoteWeb = func(wrapperURL, wrapperKey string) (*music.Account, error) {
		remoteWebCalled <- wrapperURL
		return &music.Account{ID: "own:10", Name: "WebRemote"}, nil
	}

	a.openAddAccount()
	a.adding.method = music.SignInMethodRemote
	a.adding.wrapper.Set("https://decrypt-only.example")
	bump(a.addingRev)
	settled(tt)
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.adding.remoteConnected })
	settled(tt)
	if err := tt.Click("Use a Media User Token"); err != nil {
		t.Fatal(err)
	}
	a.adding.token.Set("manual-token")
	settled(tt)
	if err := tt.Click("Add Account"); err != nil {
		t.Fatal(err)
	}
	r3 := wait(t, got, "remote-token add")
	if r3.method != music.SignInMethodRemoteToken || r3.fields.WrapperURL != "https://decrypt-only.example" || r3.fields.Token != "manual-token" {
		t.Fatalf("remote-token add = %+v", r3)
	}
	until(t, ch, func() bool { return a.settingsPage.Peek() == "account" })

	// Same decrypt-only wrapper using Apple's web sign-in page.
	a.openAddAccount()
	a.adding.method = music.SignInMethodRemote
	a.adding.wrapper.Set("https://decrypt-only.example")
	bump(a.addingRev)
	settled(tt)
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.adding.remoteConnected })
	settled(tt)
	if err := tt.Click("Sign In on Apple's Page"); err != nil {
		t.Fatal(err)
	}
	if u := wait(t, remoteWebCalled, "remote web sign-in"); u != "https://decrypt-only.example" {
		t.Fatalf("remote web wrapper = %q", u)
	}
	until(t, ch, func() bool { return a.settingsPage.Peek() == "account" })
}

// A sign-in that fails says why in its dialog, ready to try again.
func TestSignInFails(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).signIn = func() (*music.Account, error) { return nil, errors.New("the code expired") }
	a.promptSignIn()
	a.startSignIn()
	if !a.signIn.waiting {
		t.Fatal("not waiting")
	}
	runPost(t, ch)
	if !a.signIn.open.Peek() || a.signIn.waiting || a.signIn.err != "the code expired" || a.account != nil {
		t.Errorf("the dialog is %+v, account %+v", a.signIn, a.account)
	}
}

// Web sign-in on the onboarding page shows its error inline when it fails and
// shows waiting + Cancel while an active sign-in is in flight.
func TestSignInFailingAtOnceStaysPut(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	msg := "Paste your session's cookie in Settings > Plugins > Example, which says how to find it"
	slow := make(chan struct{})
	var hold chan struct{}
	fake(a).signIn = func() (*music.Account, error) {
		if hold != nil {
			<-hold
		}
		return nil, errors.New(msg)
	}
	tt := ui.NewTester(a.view, 900, 700)
	a.promptSignIn()
	settled(tt)
	if err := tt.Click(T("Web")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click(T("Sign In on Apple's Page")); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	settled(tt)
	if _, ok := tt.Find(msg); !ok {
		t.Fatalf("doesn't say why: %q", tt.Texts())
	}

	hold = slow
	if err := tt.Click(T("Sign In on Apple's Page")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find(T("Waiting for you to finish signing in…")); !ok {
		t.Errorf("doesn't say it's waiting: %q", tt.Texts())
	}
	close(slow)
	runPost(t, ch)
}

// A sign-in that ends after the dialog was put away still counts, with what's the
// listener's loaded anew.
func TestSignInEndsAfterDialog(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	f := fake(a)
	f.signIn = func() (*music.Account, error) { return &music.Account{ID: "1", Name: "小明"}, nil }
	f.playlists = func() ([]music.Playlist, error) { return []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}, nil }
	a.promptSignIn()
	a.startSignIn()
	a.signIn.open.Set(false)
	until(t, ch, func() bool { return a.account != nil && len(a.mine) > 0 })
	if a.signIn.open.Peek() {
		t.Error("the dialog came back")
	}
}

// Who's signed in is asked of the source once it starts: signed in already, it's
// known without the dialog, and one who isn't asks nothing of the listener.
func TestAccountAskedOnStart(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).account = func() (*music.Account, error) { return &music.Account{ID: "1", Name: "小明"}, nil }
	a.library.started = false
	a.startLibrary()
	until(t, ch, func() bool { return a.account != nil })
	if a.signIn.open.Peek() {
		t.Error("asked the listener to sign in")
	}
}

// Who's signed in, said for the first time, changes nothing listed as the source
// started: Home loaded twice at each launch, its picks changing under the listener.
func TestFirstAccountLoadsNothingAgain(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	f := fake(a)
	f.account = func() (*music.Account, error) { return &music.Account{ID: "1", Name: "小明"}, nil }
	asked, answer := make(chan struct{}, 4), make(chan struct{})
	f.home = func() (*music.Browse, error) {
		asked <- struct{}{}
		<-answer
		return &music.Browse{Sections: []music.Section{{Title: "Picks"}}}, nil
	}
	a.library.started, a.library.accountAsked = false, false
	a.startLibrary()
	wait(t, asked, "Home")
	until(t, ch, func() bool { return a.account != nil })
	close(answer)
	until(t, ch, func() bool { return a.home != nil })
	select {
	case <-asked:
		t.Error("Home was asked for again")
	case <-time.After(50 * time.Millisecond):
	}
}

// What the source refused as it started, not knowing the listener yet, it's asked
// again once it says who they are.
func TestFirstAccountLoadsAgainWhatFailed(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	f := fake(a)
	answer := make(chan struct{})
	f.account = func() (*music.Account, error) {
		<-answer
		return &music.Account{ID: "1", Name: "小明"}, nil
	}
	f.home = func() (*music.Browse, error) { return nil, errors.New("not yet") }
	a.library.started, a.library.accountAsked = false, false
	a.startLibrary()
	until(t, ch, func() bool { return a.homeErr != "" })
	f.home = func() (*music.Browse, error) {
		return &music.Browse{Sections: []music.Section{{Title: "Picks"}}}, nil
	}
	close(answer)
	until(t, ch, func() bool { return a.home != nil })
}

// A heart asked about before the source said who's signed in is asked about again
// after: its answer is dropped, which left it empty for good.
func TestLikeAskedBeforeAccountAskedAgain(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	f := fake(a)
	accountGo, likedGo := make(chan struct{}), make(chan struct{})
	f.account = func() (*music.Account, error) {
		<-accountGo
		return &music.Account{ID: "1", Name: "小明"}, nil
	}
	f.isLiked = func(ids []string) (map[string]bool, error) {
		<-likedGo
		return map[string]bool{"1": true}, nil
	}
	a.library.started, a.library.accountAsked = false, false
	a.startLibrary()
	tr := song("1", "Song")
	a.wantLike(&tr)
	a.askLikes()
	close(accountGo)
	until(t, ch, func() bool { return a.account != nil })
	close(likedGo)
	a.wantLike(&tr)
	a.askLikes()
	until(t, ch, func() bool { return a.isLiked(&tr) })
}

// Started signed out, the app asks for no playlists and opens the onboarding
// sign-in guide instead of leaving the listener stranded. Signed in, it skips
// onboarding and asks for playlists.
func TestSignedOutStartAsksNothing(t *testing.T) {
	asked := make(chan struct{}, 4)
	a := newTestApp()
	ch := posts(a)
	lib := a.library
	lib.started, lib.accountAsked = false, false
	fake(a).playlists = func() ([]music.Playlist, error) {
		asked <- struct{}{}
		return nil, music.ErrSignIn
	}
	tt := ui.NewTester(a.view, 1200, 800)
	a.startLibrary()
	until(t, ch, func() bool { return lib.accountAsked && !lib.homeLoading })
	settled(tt)
	if !a.signIn.open.Peek() || len(asked) > 0 {
		t.Fatalf("signed out: onboarding open %v, playlists asked %d times", a.signIn.open.Peek(), len(asked))
	}
	if _, ok := tt.Find("Apple ID"); !ok || !tt.HasText("Sign In") {
		t.Fatalf("onboarding page didn't render default Apple ID tab: %q", tt.Texts())
	}

	b := newTestApp()
	ch = posts(b)
	b.library.started, b.library.accountAsked = false, false
	fake(b).account = func() (*music.Account, error) { return &music.Account{ID: "1", Name: "Alex"}, nil }
	fake(b).playlists = func() ([]music.Playlist, error) {
		asked <- struct{}{}
		return nil, nil
	}
	b.startLibrary()
	until(t, ch, func() bool { return len(asked) > 0 })
}

// The account's row says nothing of who is signed in until the source has
// said: it said "sign in" to someone signed in, moving what's around it.
func TestAccountRowWaitsForTheAccount(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	answer := make(chan struct{})
	fake(a).account = func() (*music.Account, error) {
		<-answer
		return &music.Account{ID: "1", Name: "小明"}, nil
	}
	a.started, a.accountAsked = false, false
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	check := func() {
		t.Helper()
		if tt.HasText("Sign in to Apple Music") {
			t.Error("the account's row says what isn't known yet")
		}
	}
	check()
	a.startLibrary()
	tt.Frame()
	check()
	close(answer)
	until(t, ch, func() bool { return a.account != nil })
	tt.Frame()
	if !tt.HasText("小明") {
		t.Error("who's signed in doesn't show")
	}
}

// Built-in sign-in shows "Signing in…" directly on the submit button instead of
// adding a separate status line below it.
func TestBuiltinSignInBusyButton(t *testing.T) {
	a := newTestApp()
	a.signIn.open.Set(true)
	a.adding = addingAccount{
		method: music.SignInMethodBuiltin,
		busy:   true,
	}
	a.adding.ensure()
	a.adding.appleID.Set("user@example.com")
	a.adding.password.Set("secret")
	tt := ui.NewTester(a.view, 900, 680)
	tt.SetDark(true)
	tt.Frame()

	count := 0
	for _, txt := range tt.Texts() {
		if txt == "Signing in…" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 \"Signing in…\" text (on button only), got %d in %q", count, tt.Texts())
	}
	if tt.HasText("Sign In") {
		t.Fatalf("submit button should say Signing in… while busy, got %q", tt.Texts())
	}

	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		i18n.SetLanguage(i18n.Chinese)
		t.Cleanup(func() { i18n.SetLanguage(i18n.English) })
		tt.Frame()
		saveFrame(t, dir, "builtin-signin-busy-zh.png", tt.Image())
	}
}

// Pressing Enter in the built-in sign-in inputs submits both the initial Sign
// In step and the 2FA Verify step (whose code input auto-focuses).
func TestBuiltinSignInEnterSubmits(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	calls := make(chan music.AccountFields, 4)
	fake(a).addAccount = func(method string, fields music.AccountFields) (*music.Account, error) {
		if method != music.SignInMethodBuiltin {
			t.Errorf("unexpected method %q", method)
		}
		calls <- fields
		if fields.Code == "" {
			return nil, &music.NeedsCodeError{}
		}
		return &music.Account{ID: "1", Name: fields.AppleID}, nil
	}
	a.signIn.open.Set(true)
	a.adding = addingAccount{
		method: music.SignInMethodBuiltin,
	}
	a.adding.ensure()
	a.adding.appleID.Set("user@example.com")
	a.adding.password.Set("secret")
	tt := ui.NewTester(a.view, 900, 680)
	tt.Frame()

	// Apple ID auto-focuses; Tab moves to Password; Enter submits Sign In.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	first := wait(t, calls, "first Enter submit")
	if first.AppleID != "user@example.com" || first.Password != "secret" || first.Code != "" {
		t.Fatalf("unexpected first submit: %+v", first)
	}
	until(t, ch, func() bool { return a.adding.needsCode && !a.adding.busy })
	tt.Frame()

	// Verification Code auto-focuses; typing digits and pressing Enter submits Verify.
	tt.Type("123456")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	second := wait(t, calls, "second Enter submit (verify)")
	if second.Code != "123456" {
		t.Fatalf("expected verification code 123456, got %+v", second)
	}
	until(t, ch, func() bool { return a.account != nil })
}

// Settings -> Account shows an Active badge on the current account, Switch
// buttons on inactive accounts, and no Sign Out button on the top card.
func TestAccountListButtonsAndFrames(t *testing.T) {
	a := newTestApp()
	withAccounts(a, "own:1")
	used := make(chan string, 1)
	fake(a).useAccount = func(id string) (*music.Account, error) {
		used <- id
		return &music.Account{ID: id, Name: "Sam"}, nil
	}
	a.settingsPage.Set("account")
	tt := ui.NewTester(a.settingsView, 780, 620)
	tt.SetDark(true)
	settled(tt)

	if _, ok := tt.Find("Sign Out"); ok {
		t.Fatal("top account card should not display Sign Out")
	}
	if !tt.HasText("Active") {
		t.Fatalf("missing Active badge: %q", tt.Texts())
	}
	if !tt.HasText("Switch") {
		t.Fatalf("missing Switch button: %q", tt.Texts())
	}

	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		a.library.switching = "own:2"
		i18n.SetLanguage(i18n.Chinese)
		t.Cleanup(func() { i18n.SetLanguage(i18n.English) })
		settled(tt)
		saveFrame(t, dir, "account-settings-zh-dark.png", tt.Image())
		a.library.switching = ""

		a.settingsPage.Set("playback")
		a.settings.Quality = "efficient"
		pb := ui.NewTester(a.settingsView, 780, 560)
		pb.SetDark(true)
		settled(pb)
		saveFrame(t, dir, "quality-settings-zh-dark.png", pb.Image())

		i18n.SetLanguage(i18n.English)
		a.settingsPage.Set("account")
		settled(tt)
	}

	if err := tt.Click("Switch"); err != nil {
		t.Fatalf("click Switch: %v", err)
	}
	if got := wait(t, used, "Switch click"); got == "own:1" || got == "" {
		t.Fatalf("unexpected switched account %q", got)
	}
}

// Opening Account settings with a stale account list refreshes it once:
// rebuilding the card for the loading state must not queue another pass.
func TestAccountSettingsDoesNotRepeatRefresh(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	var calls int
	release := make(chan struct{})
	fake(a).accounts = func(bool) ([]music.AccountChoice, error) {
		calls++
		if calls == 1 {
			<-release
		}
		return []music.AccountChoice{{ID: "own:1", Name: "Alex", Current: true}}, nil
	}
	a.library.choicesAt = time.Now().Add(-2 * choicesKept)
	a.settingsPage.Set("account")
	tt := ui.NewTester(a.settingsView, 780, 620)
	tt.Frame()
	tt.Frame()
	if !a.library.choicesBusy {
		t.Fatal("account refresh did not start")
	}
	if a.library.choicesAgain {
		t.Fatal("loading-state rebuild queued a repeat refresh")
	}
	close(release)
	runPost(t, ch)
	tt.Frame()
	tt.Frame()
	if calls != 1 {
		t.Errorf("Accounts called %d times, want 1", calls)
	}
}
