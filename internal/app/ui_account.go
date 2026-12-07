package app

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// signInDialog is signing in to a source. The source does it its own way, in
// the listener's browser or wherever, which can take minutes.
type signInDialog struct {
	open    *ui.Signal[bool]
	lib     *library
	here    bool // asked in the settings window, which shows it, not the main one
	waiting bool
	gen     int // counts the ones started, to tell the last
	err     string

	// Built-in-wrapper sign-in fields. The password is kept only while the
	// two-factor step still needs it and is never written or logged.
	appleID   string
	password  string
	code      string
	needsCode bool

	// asked is when the dialog first showed this sign-in on its way, by the
	// view's clock, and last is the error of the one before.
	asked time.Time
	last  string
}

func (d *signInDialog) ensure() {
	if d.open == nil {
		d.open = ui.NewSignal(false)
	}
}

const signInSettle = 250 * time.Millisecond

// loadAccount asks a source who is signed in.
func (a *app) loadAccount() {
	lib := a.library
	if lib.accountBusy {
		lib.accountAgain = true
		return
	}
	lib.accountBusy = true
	go func() {
		acc, err := lib.src.Account()
		a.post(func() {
			lib.accountBusy = false
			first := !lib.accountAsked
			lib.accountAsked = true
			if err != nil {
				a.problem(err, T("Couldn't reach Apple Music"))
			} else {
				was := lib.account
				lib.account = acc
				a.adoptPages()
				a.loadAccounts(false)
				changed := (was == nil) != (acc == nil) || (was != nil && acc != nil && was.ID != acc.ID)
				switch {
				case first && was == nil && acc == nil:
					// First launch with no account signed in: greet with the
					// onboarding sign-in page instead of a popup dialog.
					a.openOnboarding()
				case first && was == nil && acc != nil && lib.homeErr == "" && !lib.needsSignIn:
					// Home, as it started, was already this listener's, and loading
					// it again could only move it. Their playlists wait for them
					// (loadMine). But hearts asked about before they were known are
					// dropped as someone else's.
					lib.liked = nil
					a.loadMine()
				case changed:
					a.afterAccount()
				}
				a.warmPages()
			}
			a.bumpAccount()
			if len(lib.wantKept) > 0 || len(lib.wantLikes) > 0 {
				a.scheduleAsk()
			}
			if lib.accountAgain {
				lib.accountAgain = false
				a.loadAccount()
			}
		})
	}()
}

// afterAccount loads anew what's personal to who listens to a source.
func (a *app) afterAccount() {
	if a.art != nil {
		a.art.clearFailed()
	}
	lib := a.library
	lib.accountAsked = true
	lib.forget()
	lib.mine, lib.saved, lib.pins, lib.mineAt = nil, nil, nil, time.Time{}
	lib.home, lib.recent, lib.homeKept, lib.homeErr = nil, nil, false, ""
	a.doubtPlayer()
	a.resetPages()
	lib.needsSignIn, lib.askedSignIn = false, false
	lib.needsSetup, lib.askedSetup, lib.setupReason = false, false, ""
	lib.switchErr = ""
	lib.choicesAt = time.Time{}
	a.bumpAllLibrary()
	a.loadAccounts(false)
	a.loadMine()
	a.loadHome()
	a.reload(a.route.Peek())
	a.warmPages()
}

// openOnboarding opens the main window's full-page sign-in guide, reusing the
// same three-way sign-in form as Settings -> Add Account.
func (a *app) openOnboarding() {
	a.signIn.ensure()
	a.adding.ensure()
	if a.adding.method == "" || a.adding.editing != "" {
		a.adding.reset(music.SignInMethodBuiltin, "")
	}
	a.signIn.lib = a.library
	a.signIn.here = false
	a.signIn.waiting = false
	a.signIn.err = ""
	a.signIn.gen++
	a.signIn.open.Set(true)
	bump(a.signInRev)
	bump(a.addingRev)
}

// promptSignIn asks the listener to sign in, showing the main window's
// onboarding sign-in page.
func (a *app) promptSignIn() {
	a.showMain()
	a.openOnboarding()
}

// promptSignInInSettings navigates to Settings -> Add Account so signing in
// from Settings reuses the same form without a separate popup dialog.
func (a *app) promptSignInInSettings() {
	a.openAddAccount()
}

// startWebSignIn starts web sign-in directly from the onboarding page or
// Settings -> Add Account, anchoring the WebView window over the window it
// was requested from.
func (a *app) startWebSignIn(inSettings bool) {
	a.signIn.ensure()
	a.signIn.lib = a.library
	a.signIn.here = inSettings
	a.signIn.waiting = false
	a.signIn.err = ""
	a.signIn.gen++
	a.signIn.open.Set(!inSettings && a.signIn.open.Peek())
	bump(a.signInRev)
	a.startSignIn()
}

// startRemoteWebSignIn opens Apple's web sign-in page and binds the resulting
// account to a remote wrapper for decrypt-only lossless playback.
func (a *app) startRemoteWebSignIn(inSettings bool, wrapperURL, wrapperKey string) {
	conn := a.library.remoteConnector()
	if conn == nil {
		a.adding.err = T("This source doesn't support web sign-in with a remote wrapper.")
		bump(a.addingRev)
		return
	}
	a.signIn.ensure()
	a.signIn.lib = a.library
	a.signIn.here = inSettings
	a.signIn.waiting = false
	a.signIn.err = ""
	a.signIn.gen++
	a.signIn.open.Set(!inSettings && a.signIn.open.Peek())
	bump(a.signInRev)
	a.startSignInWith(func() (*music.Account, error) {
		return conn.SignInRemoteWeb(wrapperURL, wrapperKey)
	})
}

// cancelSignIn aborts an in-flight web sign-in and closes its window.
func (a *app) cancelSignIn() {
	a.signIn.gen++
	a.signIn.waiting = false
	a.signIn.err = ""
	a.closeSignInPage()
	bump(a.signInRev)
}

// startSignIn begins the web sign-in flow. The source opens its own page and
// answers once it finishes there; the form shows waiting status inline and
// reports any error if it fails.
func (a *app) startSignIn() {
	if a.signIn.lib == nil {
		return
	}
	lib := a.signIn.lib
	a.startSignInWith(lib.src.SignIn)
}

func (a *app) startSignInWith(run func() (*music.Account, error)) {
	d := &a.signIn
	d.ensure()
	if d.waiting || d.lib == nil {
		return
	}
	a.closeSignInPage()
	gen := d.gen + 1
	d.gen, d.waiting, d.err, d.last, d.asked = gen, true, "", d.err, time.Time{}
	bump(a.signInRev)
	over := a.win
	if d.here && a.settingsWin != nil {
		over = a.settingsWin
	}
	if a.signInOver != nil {
		a.signInOver.Store(over)
	}
	lib := d.lib
	go func() {
		acc, err := run()
		a.post(func() {
			if d.gen != gen {
				return
			}
			d.waiting = false
			if err != nil {
				d.err = errText(err)
				bump(a.signInRev)
				return
			}
			current := d.lib == a.library
			if current {
				d.open.Set(false)
				if pg := a.settingsPage.Peek(); pg == "add-account" || pg == "edit-account" {
					a.settingsPage.Set("account")
					a.adding.reset("", "")
					bump(a.addingRev)
				}
			}
			lib.account = acc
			bump(a.signInRev)
			if current {
				a.closeSignInPage()
				a.afterAccount()
			}
		})
	}()
}

// signOut signs out of a source. One that goes on as another account the
// listener signed in to says so as it's asked who's signed in after.
func (a *app) signOut() {
	lib := a.library
	lib.account = nil
	a.afterAccount()
	go func() {
		err := lib.src.SignOut()
		a.post(func() {
			if err != nil {
				a.actionFailed(err, T("Couldn't sign out"))
			}
			lib.choicesAt = time.Time{}
			a.loadAccount()
		})
	}()
}

// switcher is the source as a music.Switcher, if it lets the listener switch accounts.
func (l *library) switcher() music.Switcher {
	sw, _ := l.src.(music.Switcher)
	return sw
}

// remoteConnector is the source as a music.RemoteWrapperConnector, if supported.
func (l *library) remoteConnector() music.RemoteWrapperConnector {
	c, _ := l.src.(music.RemoteWrapperConnector)
	return c
}

// choicesKept is how long the accounts listed are shown before they're
// asked for again, as the settings or the account menu show.
const choicesKept = time.Minute

// freshenAccounts asks the source for the accounts list if it is missing or
// stale, without queueing another pass while a request is already in flight.
func (a *app) freshenAccounts() {
	if a.library.choicesBusy {
		return
	}
	a.loadAccounts(false)
}

// loadAccounts asks the source for the accounts to switch to, again only
// after a while unless fresh, which also asks whoever lends them anew.
func (a *app) loadAccounts(fresh bool) {
	lib := a.library
	sw := lib.switcher()
	if sw == nil || !fresh && !lib.choicesAt.IsZero() && time.Since(lib.choicesAt) < choicesKept {
		return
	}
	// Asked again once the answer on its way is in, as it may be from before what changed.
	if lib.choicesBusy {
		lib.choicesAgain = true
		return
	}
	lib.choicesBusy = true
	a.bumpAccount()
	go func() {
		list, err := sw.Accounts(fresh)
		a.post(func() {
			lib.choicesBusy, lib.choicesAt = false, time.Now()
			lib.choices, lib.choicesErr = list, ""
			if err != nil {
				lib.choicesErr = errText(err)
			}
			a.bumpAccount()
			if lib.choicesAgain {
				lib.choicesAgain, lib.choicesAt = false, time.Time{}
				a.loadAccounts(false)
			}
		})
	}()
}

// errText is what the listener is told of err: what the source said of it, if anything.
func errText(err error) string {
	if r := music.Reason(err); r != "" {
		return r
	}
	return err.Error()
}

// useAccount switches to another account, off the main thread, as the
// wrapper may be asked for its token: the row shows it's on its way, and
// everything personal loads anew once it's there. What plays goes on.
func (a *app) useAccount(id string) {
	lib := a.library
	sw := lib.switcher()
	if sw == nil || lib.switching != "" {
		return
	}
	lib.switching, lib.switchErr = id, ""
	a.bumpAccount()
	go func() {
		acc, err := sw.UseAccount(id)
		a.post(func() {
			lib.switching = ""
			if err != nil {
				lib.switchErr = errText(err)
				a.showToast(Tf("Couldn't switch accounts: %s", lib.switchErr))
				a.bumpAccount()
				return
			}
			lib.account = acc
			lib.needsSetup, lib.setupReason = false, ""
			a.afterAccount()
		})
	}()
}

// addAccount adds an account by its method, off the main thread: a remote
// wrapper or Apple may be asked. The form stays open with what went wrong;
// a two-factor answer asked for is a state of the form, not a failure.
func (a *app) addAccount(method string, fields music.AccountFields) {
	lib := a.library
	sw := lib.switcher()
	add := &a.adding
	add.ensure()
	if sw == nil || add.busy {
		return
	}
	add.busy, add.err = true, ""
	bump(a.addingRev)
	go func() {
		acc, err := sw.AddAccount(method, fields)
		a.post(func() {
			add.busy = false
			if err != nil {
				var need *music.NeedsCodeError
				if errors.As(err, &need) {
					add.needsCode = true
					add.code.Set("")
					add.err = ""
					bump(a.addingRev)
					return
				}
				msg := errText(err)
				if add.needsCode && (strings.Contains(msg, "no pending login") || msg == T("The verification session expired. Click Sign In to start again.")) {
					add.needsCode = false
					add.code.Set("")
				}
				add.err = msg
				bump(a.addingRev)
				return
			}
			editing := add.editing
			add.reset("", "")
			if editing == "" {
				a.settingsPage.Set("account")
			}
			a.signIn.open.Set(false)
			bump(a.signInRev)
			bump(a.addingRev)
			lib.account = acc
			lib.needsSetup, lib.setupReason = false, ""
			a.afterAccount()
		})
	}()
}

// updateAccount saves an account's edited fields off the main thread.
func (a *app) updateAccount(id string, fields music.AccountFields) {
	lib := a.library
	sw := lib.switcher()
	add := &a.adding
	add.ensure()
	if sw == nil || add.busy {
		return
	}
	add.busy, add.err = true, ""
	bump(a.addingRev)
	go func() {
		err := sw.UpdateAccount(id, fields)
		a.post(func() {
			add.busy = false
			if err != nil {
				add.err = errText(err)
				bump(a.addingRev)
				return
			}
			add.reset("", "")
			a.settingsPage.Set("account")
			bump(a.addingRev)
			lib.switchErr = ""
			lib.needsSetup, lib.askedSetup, lib.setupReason = false, false, ""
			lib.choicesAt = time.Time{}
			if lib.account != nil && lib.account.ID == id {
				a.afterAccount()
			}
			a.loadAccount()
			a.loadAccounts(false)
		})
	}()
}

// removeAccount forgets an account. Removing the current one may switch to
// the account used last, or sign out, which loadAccount sees.
func (a *app) removeAccount(id string) {
	lib := a.library
	sw := lib.switcher()
	if sw == nil {
		return
	}
	lib.switchErr = ""
	lib.choices = slices.DeleteFunc(slices.Clone(lib.choices), func(c music.AccountChoice) bool { return c.ID == id })
	a.bumpAccount()
	go func() {
		err := sw.RemoveAccount(id)
		a.post(func() {
			if err != nil {
				a.showToast(Tf("Couldn't remove the account: %s", errText(err)))
			}
			lib.choicesAt = time.Time{}
			a.loadAccount()
			a.loadAccounts(false)
		})
	}()
}

// probeRemoteWrapper connects to the remote wrapper in step 1 without altering
// the currently active wrapper, then advances the form to step 2 with its
// ready accounts (or the decrypt-only sign-in options when it provides none).
func (a *app) probeRemoteWrapper() {
	conn := a.library.remoteConnector()
	add := &a.adding
	add.ensure()
	if conn == nil || add.remoteProbing || add.busy {
		return
	}
	wrapperURL := strings.TrimSpace(add.wrapper.Peek())
	wrapperKey := strings.TrimSpace(add.key.Peek())
	add.probeGen++
	gen := add.probeGen
	add.remoteProbing, add.err = true, ""
	bump(a.addingRev)
	go func() {
		info, err := conn.ProbeRemoteWrapper(wrapperURL, wrapperKey)
		a.post(func() {
			if add.probeGen != gen {
				return
			}
			add.remoteProbing = false
			if err != nil {
				add.err = errText(err)
				bump(a.addingRev)
				return
			}
			add.remoteConnected = true
			add.remoteURL = info.URL
			if add.remoteURL == "" {
				add.remoteURL = strings.TrimRight(wrapperURL, "/")
			}
			add.wrapper.Set(add.remoteURL)
			add.remoteAccounts = info.Accounts
			add.remoteSelected = map[int]bool{}
			for i, acct := range info.Accounts {
				if acct.Ready {
					add.remoteSelected[i] = true
				}
			}
			add.remoteOwnAccount = false
			add.showToken = false
			add.token.Set("")
			add.err = ""
			bump(a.addingRev)
		})
	}()
}

// addRemoteWrapperAccounts adds one or more accounts selected from a connected
// remote wrapper. Accounts are added in reverse order so the first selected
// account becomes the active one.
func (a *app) addRemoteWrapperAccounts(wrapperURL, wrapperKey string, selectors []string) {
	lib := a.library
	sw := lib.switcher()
	add := &a.adding
	add.ensure()
	if sw == nil || add.busy || len(selectors) == 0 {
		return
	}
	add.busy, add.err = true, ""
	bump(a.addingRev)
	go func() {
		var (
			lastAcc *music.Account
			added   int
			firstEr error
		)
		for i := len(selectors) - 1; i >= 0; i-- {
			acc, err := sw.AddAccount(music.SignInMethodRemote, music.AccountFields{
				WrapperURL: wrapperURL,
				WrapperKey: wrapperKey,
				Selector:   selectors[i],
			})
			if err != nil {
				firstEr = err
				break
			}
			lastAcc = acc
			added++
		}
		a.post(func() {
			add.busy = false
			if firstEr != nil {
				if added > 0 {
					lib.choicesAt = time.Time{}
					a.loadAccounts(false)
					if lastAcc != nil {
						lib.account = lastAcc
						a.afterAccount()
					}
				}
				add.err = errText(firstEr)
				bump(a.addingRev)
				return
			}
			add.reset("", "")
			a.settingsPage.Set("account")
			a.signIn.open.Set(false)
			bump(a.signInRev)
			bump(a.addingRev)
			lib.account = lastAcc
			lib.needsSetup, lib.setupReason = false, ""
			a.afterAccount()
		})
	}()
}

// addingAccount is the Add Account… of the settings, opened: the ways to
// add one, and the token being pasted.
type addingAccount struct {
	method    string
	editing   string
	showToken bool
	token     *ui.Signal[string]
	wrapper   *ui.Signal[string]
	key       *ui.Signal[string]
	selector  *ui.Signal[string]
	appleID   *ui.Signal[string]
	password  *ui.Signal[string]
	code      *ui.Signal[string]
	needsCode bool
	busy      bool
	err       string

	// Two-step remote wrapper flow.
	probeGen         int
	remoteProbing    bool
	remoteConnected  bool
	remoteURL        string
	remoteAccounts   []music.RemoteWrapperAccount
	remoteSelected   map[int]bool
	remoteOwnAccount bool
}

func (a *addingAccount) ensure() {
	if a.token == nil {
		a.token = ui.NewSignal("")
	}
	if a.wrapper == nil {
		a.wrapper = ui.NewSignal("")
	}
	if a.key == nil {
		a.key = ui.NewSignal("")
	}
	if a.selector == nil {
		a.selector = ui.NewSignal("")
	}
	if a.appleID == nil {
		a.appleID = ui.NewSignal("")
	}
	if a.password == nil {
		a.password = ui.NewSignal("")
	}
	if a.code == nil {
		a.code = ui.NewSignal("")
	}
}

func (a *addingAccount) reset(method, editing string) {
	a.ensure()
	a.method = method
	a.editing = editing
	a.showToken = false
	a.token.Set("")
	a.wrapper.Set("")
	a.key.Set("")
	a.selector.Set("")
	a.appleID.Set("")
	a.password.Set("")
	a.code.Set("")
	a.needsCode = false
	a.busy = false
	a.err = ""
	a.probeGen++
	a.remoteProbing = false
	a.remoteConnected = false
	a.remoteURL = ""
	a.remoteAccounts = nil
	a.remoteSelected = nil
	a.remoteOwnAccount = false
}

func (a *addingAccount) fields() music.AccountFields {
	a.ensure()
	return music.AccountFields{
		Token:      a.token.Peek(),
		WrapperURL: a.wrapper.Peek(),
		WrapperKey: a.key.Peek(),
		Selector:   a.selector.Peek(),
		AppleID:    a.appleID.Peek(),
		Password:   a.password.Peek(),
		Code:       a.code.Peek(),
	}
}

// menuChoices are the accounts the account menu lists: none for one alone,
// and of many, the most recently used, as they're listed. more says some were left out.
func menuChoices(all []music.AccountChoice) (shown []music.AccountChoice, more bool) {
	if len(all) < 2 {
		return nil, false
	}
	if len(all) <= menuAccounts {
		return all, false
	}
	recent := slices.Clone(all)
	slices.SortStableFunc(recent, func(x, y music.AccountChoice) int {
		if x.Current != y.Current {
			if x.Current {
				return -1
			}
			return 1
		}
		return y.Used.Compare(x.Used)
	})
	keep := map[string]bool{}
	for _, c := range recent[:menuAccounts] {
		keep[c.ID] = true
	}
	for _, c := range all {
		if keep[c.ID] {
			shown = append(shown, c)
		}
	}
	return shown, true
}

// menuAccounts is how many accounts the account menu lists at most.
const menuAccounts = 6

// accountRow sits at the foot of the sidebar: who is signed in to the source,
// with a dropdown of the settings and signing out; or a way to sign in.
func (a *app) accountRow() {
	p := appPalette
	type accountRowKey struct {
		unknown  bool
		signedIn bool
		id       string
		name     string
		imageURL string
		region   string
	}
	ui.DynamicOn(func() accountRowKey {
		a.accountRev.Get()
		lib := a.library
		if lib.account == nil {
			return accountRowKey{unknown: lib.accountUnknown()}
		}
		acc := lib.account
		ch := a.accountChoice(acc)
		return accountRowKey{
			signedIn: true,
			id:       acc.ID,
			name:     acc.Name,
			imageURL: acc.ImageURL,
			region:   ch.Region,
		}
	}, func(k accountRowKey) {
		lib := a.library
		// As tall as what takes its place, and no way to sign in to whoever may be.
		if k.unknown {
			s := a.pageShimmer()
			ui.Row().Key("account-unknown").Style(style.Height(40), style.Padding(0, 8, 0, 8), style.Gap(10), style.Align(style.Center)).Children(func() {
				s.bone(13).Style(style.Width(26), style.Height(26))
				s.text(13, 1.3).Style(style.Width(96))
			})
			return
		}
		b := ui.ButtonBase().Key("account").Style(
			style.Height(40), style.Padding(0, 8, 0, 8), style.Gap(10), style.Radius(10),
			style.Align(style.Center), style.Justify(style.Start),
			style.Background(func() style.Color {
				if a.accountOpen.Get() && lib.account != nil {
					return p.hover
				}
				return style.Transparent
			}),
			style.Hover(style.Background(p.hover)),
		).FocusRing(false)
		if !k.signedIn || lib.account == nil {
			if a.accountOpen.Peek() {
				ui.Current().Post(func() { a.accountOpen.Set(false) })
			}
			label := Tf("Sign in to %s", lib.name())
			b.Label(label).Children(func() {
				ui.Box().Style(style.Width(26), style.Height(26), style.Radius(13), style.Background(p.press), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Icon(iconUser).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
				})
				ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
			b.OnClick(func() {
				a.promptSignIn()
			})
			return
		}
		acc := lib.account
		b.Label(acc.Name).Expanded(a.accountOpen).Children(func() {
			a.choiceAvatar(p, a.accountChoice(acc), 26, true)
			ui.Text(acc.Name).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			ui.Icon(iconUpDown).Style(style.Width(13), style.Height(13), style.TextColor(p.faint))
		})
		b.OnClick(func() {
			a.accountOpen.Set(!a.accountOpen.Peek())
		})
		a.accountMenu(b)
	})
}

// accountChoice is acc as the accounts to switch to list it, which know
// where it is: an account without a picture shows that in its place, as it
// does in the menu, not an empty circle. Not listed, it is a figure.
func (a *app) accountChoice(acc *music.Account) music.AccountChoice {
	for _, ch := range a.library.choices {
		if ch.Current || ch.ID == acc.ID {
			ch.ImageURL = acc.ImageURL
			return ch
		}
	}
	return music.AccountChoice{ID: acc.ID, Name: acc.Name, ImageURL: acc.ImageURL}
}

// accountMenu drops up from the account row, as wide as it, in the colors
// of the volume popover: the listener's own page, if the source has one, and
// the settings, then signing out.
func (a *app) accountMenu(row ui.Element) {
	pop := popoverColors()
	ui.PopoverBase(row, a.accountOpen, func(panel ui.Element) {
		attrs := []style.Attr{
			style.Margin(0, 0, 6, 0), style.Padding(5), style.Gap(1), style.Radius(12),
			style.Background(pop.fill), style.BorderWidth(0.5), style.BorderColor(pop.edge),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -4, Color: style.RGBA(0, 0, 0, 0.2)}),
		}
		panel.Key("account-menu").Style(attrs...).Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label(T("Account"))
		popIn(panel, 0)
		shortcut := "Ctrl+,"
		if runtime.GOOS == "darwin" {
			shortcut = "⌘,"
		}
		first := true
		if acc := a.library.account; acc != nil && acc.Page != "" {
			first = false
			a.menuItem(iconUser, T("Profile"), "").AutoFocus().OnClick(func() {
				a.accountOpen.Set(false)
				a.openMyPage()
			})
		}
		settings := a.menuItem(iconSettings, T("Settings…"), shortcut)
		if first {
			settings.AutoFocus()
		}
		settings.OnClick(func() {
			a.accountOpen.Set(false)
			a.openSettings()
		})
		lib := a.library
		// Listed as the account loads; here only asked again once it's been a while.
		if !lib.choicesAt.IsZero() {
			ui.Current().Post(func() { a.freshenAccounts() })
		}
		ui.Dynamic(func() {
			a.accountRev.Get()
			if shown, more := menuChoices(lib.choices); len(shown) > 0 {
				ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
				for _, ch := range shown {
					choice := ch
					a.accountItem(choice, lib.switching == choice.ID).OnClick(func() {
						a.accountOpen.Set(false)
						if !choice.Current {
							a.useAccount(choice.ID)
						}
					})
				}
				if more {
					a.menuItem(iconMore, T("More Accounts…"), "").OnClick(func() {
						a.accountOpen.Set(false)
						a.openAccountSettings()
					})
				}
			}
			// An account lent by a wrapper has nothing to sign out of: the way out
			// of it is to switch to another.
			if acc := lib.account; acc == nil || !acc.Shared {
				ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
				a.menuItem(iconSignOut, T("Sign Out"), "").OnClick(func() {
					a.accountOpen.Set(false)
					a.signOut()
				})
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, MatchWidth: true})
}

// accountItem is an account to switch to in the account menu: its picture,
// or where it is for one without, its name, and a check on the current one.
func (a *app) accountItem(ch music.AccountChoice, busy bool) ui.Element {
	p := appPalette
	b := ui.ButtonBase().Key("account:"+ch.ID).Role(ui.RoleMenuItem).Label(ch.Name).Style(
		style.Height(30), style.Padding(0, 8, 0, 8), style.Gap(9), style.Radius(7),
		style.Align(style.Center), style.Justify(style.Start),
		style.Background(style.Transparent),
		style.Hover(style.Background(p.press)),
		style.FocusVisible(style.Background(p.press)),
	).FocusRing(false)
	b.Children(func() {
		a.choiceAvatar(p, ch, 18, true)
		ui.Text(ch.Name).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		switch {
		case busy:
			ui.Text("…").Style(style.FontSize(13), style.TextColor(p.faint))
		case ch.Current:
			ui.Icon(iconCheck).Style(style.Width(13), style.Height(13), style.TextColor(p.accent))
		}
	})
	return b
}

// choiceAvatar is an account's picture, or, for one without, a circle with
// the letters of where it is if letters, as in a menu with no other place
// to say it, or else a figure.
func (a *app) choiceAvatar(p palette, ch music.AccountChoice, size float32, letters bool) {
	if ch.ImageURL != "" {
		a.avatar(ch.ImageURL, size, p.press)
		return
	}
	ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.NoShrink(true), style.Background(p.press), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		if !letters || ch.Region == "" {
			ui.Icon(iconUser).Style(style.Width(size*0.5), style.Height(size*0.5), style.TextColor(p.muted))
			return
		}
		ui.Text(strings.ToUpper(ch.Region)).Style(style.FontSize(size*0.4), style.FontWeight(700), style.TextColor(p.muted))
	})
}

// regionBadge is the storefront or region of an account, as its code, in a small outline.
func regionBadge(p palette, text string) {
	ui.Box().Style(style.Height(16), style.Padding(0, 5, 0, 5), style.Radius(4), style.BorderWidth(1), style.BorderColor(p.hairline), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
		ui.Text(text).Style(style.FontSize(10), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true))
	})
}

// openMyPage opens the listener's own page, loaded anew each time: they
// follow and save on other pages, and it keeps up. What it had shows meanwhile.
func (a *app) openMyPage() {
	r := route{page: pageBrowse, id: a.library.account.Page}
	a.open(r)
	a.loadBrowse(r.id, true)
}

// menuItem is an item of a dropdown: an icon, its label, and the shortcut
// that does the same, if any.
func (a *app) menuItem(icon *ui.SVG, label, shortcut string) ui.Element {
	p := appPalette
	b := ui.ButtonBase().Key(label).Role(ui.RoleMenuItem).Label(label).Style(
		style.Height(30), style.Padding(0, 8, 0, 8), style.Gap(9), style.Radius(7),
		style.Align(style.Center), style.Justify(style.Start),
		style.Background(style.Transparent),
		style.Hover(style.Background(p.press)),
		style.FocusVisible(style.Background(p.press)),
	).FocusRing(false)
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(15), style.Height(15), style.TextColor(p.muted))
		ui.Text(label).Style(style.FontSize(13), style.Grow(1))
		if shortcut != "" {
			ui.Text(shortcut).Style(style.FontSize(12), style.TextColor(p.faint))
		}
	})
	return b
}

// avatar shows a listener's picture, round, over empty while it loads.
func (a *app) avatar(url string, size float32, empty style.Color) {
	key := sized(url, int(size*3))
	if key == "" {
		ui.Box().Style(
			style.Width(size), style.Height(size), style.Radius(size/2), style.NoShrink(true),
			style.Background(empty),
		)
		return
	}
	sig := a.art.signal(key)
	getBmp := func() *ui.Bitmap {
		if sig != nil {
			sig.Get()
		}
		return bitmap(a.art.get(key, false))
	}
	in := artIn(getBmp)
	box := ui.Box().Style(
		style.Width(size), style.Height(size), style.Radius(size/2), style.NoShrink(true),
		style.Background(func() style.Color {
			if in.Get() < 1 {
				return empty
			}
			return style.Transparent
		}),
	)
	box.Children(func() {
		ui.Show(func() bool { return getBmp() != nil }, func() {
			ui.Image(func() ui.ImageSource { return getBmp() }).Fit(ui.Cover).Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Radius(size/2),
				ui.LiveOpacity(in),
			)
		})
	})
}

// playlistMenu has what can be done with a playlist of the listener's, as far
// as the source can, in Apple Music's words: Edit, for its name, and Delete
// From Library, which deletes it.
func (a *app) playlistMenu(m *ui.Menu, pl *music.Playlist) {
	m.Item(T("Edit…")).OnClick(func() {
		a.startRename(pl)
	})
	m.Separator()
	m.Item(T("Delete From Library…")).OnClick(func() {
		a.confirmDelete(pl)
	})
}
