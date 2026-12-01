package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// openAddAccount opens the hidden settings page where a new account chooses
// its sign-in method and only that method's fields.
func (a *app) openAddAccount() {
	a.adding = addingAccount{method: music.SignInMethodBuiltin}
	a.settingsPage, a.settingsQuery = "add-account", ""
}

// openEditAccount opens the same page for an account already in the list,
// filled with its own kept fields.
func (a *app) openEditAccount(ch music.AccountChoice) {
	form := addingAccount{method: ch.Method, editing: ch.ID}
	if sw := a.library.switcher(); sw != nil {
		if fields, err := sw.FieldsOfAccount(ch.ID); err == nil {
			form.token, form.wrapper, form.key = fields.Token, fields.WrapperURL, fields.WrapperKey
			form.selector, form.appleID = fields.Selector, fields.AppleID
		}
	}
	a.adding = form
	a.settingsPage, a.settingsQuery = "edit-account", ""
}

// addAccountTab maps a sign-in method to one of the three Add Account tabs:
// Apple ID (0), Web (1), or Remote Wrapper (2).
func addAccountTab(method string) int {
	switch method {
	case music.SignInMethodWeb, music.SignInMethodToken:
		return 1
	case music.SignInMethodRemote, music.SignInMethodRemoteToken:
		return 2
	default:
		return 0
	}
}

// onboardingPage is the main window's full-page sign-in guide, shown on first
// launch when signed out or whenever an action asks the listener to sign in.
// It reuses the exact same three-way sign-in form as Settings -> Add Account.
func (a *app) onboardingPage(c *ui.Context, p palette) {
	c.OnShortcut(0, ui.KeyEscape, func() {
		a.signIn.open = false
	})
	top := max(48, topBar(c)+16)
	ui.Box(c.Key("onboarding")).Fill().Background(p.bg).DragWindow().Children(func() {
		scroll := ui.Scroll(c.Key("onboarding-scroll")).Fill().Padding(top, 32, 40, 32)
		scroll.Children(func() {
			ui.Column(c).AlignSelf(ui.Center).AlignItems(ui.Center).Width(480).Gap(16).Children(func() {
				ui.Column(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Image(c, markRingo).Size(64, 64).Margin(0, 0, 8, 0)
					ui.Text(c, Tf("Sign in to %s", a.library.name())).FontSize(22).FontWeight(700).LetterSpacing(-0.3).TextAlign(ui.Center)
				})

				ui.Column(c.Key("onboarding-card")).AlignSelf(ui.Stretch).Padding(16, 18).Gap(14).
					Radius(12).Background(p.bg).Border(1, p.hairline).Children(func() {
					a.accountAddForm(c, p, false)
				})

				skip := ui.ButtonBase(c.Key("not-now")).Padding(6, 12).Radius(8).FocusRing(false).Label(T("Not Now"))
				if skip.Hovered() {
					skip.Background(p.hover)
				}
				skip.Children(func() {
					ui.Text(c, T("Not Now")).FontSize(13).TextColor(p.muted)
				})
				if skip.Clicked() {
					a.signIn.open = false
				}
			})
		})
	})
}

// accountFormGroups are the hidden Add Account and Edit Account pages. They
// are plain settings cards in Ringo's style, not dialogs, as several methods
// need more than one field.
func (a *app) accountFormGroups(c *ui.Context, p palette, editing bool) []settingsGroup {
	form := &a.adding
	title := T("Add Account")
	if editing {
		title = T("Edit Account")
	}
	return []settingsGroup{{"", func(row settingsRow, block settingsBlock) {
		block(title, func() {
			ui.Column(c.Key("account-form")).Padding(14, 16).Gap(14).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Button(c.Key("back"), T("Back")).Clicked() {
						a.settingsPage = "account"
						a.adding = addingAccount{}
					}
					if editing {
						regionBadge(c, p, accountMethodName(form.method))
					}
				})

				if !editing {
					a.accountAddForm(c, p, true)
				} else {
					a.editAccountFields(c, p, form)
					a.accountFormStatus(c, p, form)
				}
			})
		})
	}}}
}

// accountAddForm is the shared three-way sign-in form used by both the main
// window onboarding page and Settings -> Add Account.
func (a *app) accountAddForm(c *ui.Context, p palette, inSettings bool) {
	form := &a.adding
	if form.method == "" {
		form.method = music.SignInMethodBuiltin
	}
	tab := addAccountTab(form.method)
	if segmentedFull(c.Key("method-tab"), &tab, T("Apple ID"), T("Web"), T("Remote Wrapper")) {
		form.err = ""
		form.probeGen++
		form.remoteProbing = false
		if a.signIn.here == inSettings {
			a.signIn.err = ""
		}
		switch tab {
		case 0:
			form.method = music.SignInMethodBuiltin
		case 1:
			form.method = music.SignInMethodWeb
		case 2:
			form.method = music.SignInMethodRemote
		}
	}
	a.addAccountTabFields(c, p, form, tab, inSettings)
	a.accountFormStatus(c, p, form)
}

func (a *app) accountFormStatus(c *ui.Context, p palette, form *addingAccount) {
	switch {
	case form.busy && form.method == music.SignInMethodBuiltin && a.nativeRuntime.Active:
		status, frac := T("Downloading built-in wrapper component…"), -1.0
		switch a.nativeRuntime.Phase {
		case "downloading":
			if a.nativeRuntime.Total > 0 {
				frac = float64(a.nativeRuntime.Done) / float64(a.nativeRuntime.Total)
				status = Tf("Downloading built-in wrapper component (%.1f / %.1f MB)…",
					float64(a.nativeRuntime.Done)/(1024*1024),
					float64(a.nativeRuntime.Total)/(1024*1024))
			}
		case "verifying":
			status = T("Verifying built-in wrapper component…")
		case "unpacking":
			status = T("Unpacking built-in wrapper component…")
		}
		ui.Column(c.Key("native-runtime-progress")).Gap(6).Children(func() {
			ui.Text(c, status).FontSize(12).TextColor(p.muted)
			ui.Progress(c, frac).Height(5)
		})
	case form.remoteProbing:
		ui.Text(c, T("Connecting to wrapper…")).FontSize(12).TextColor(p.muted)
	case form.busy && form.method != music.SignInMethodBuiltin:
		ui.Text(c, T("Signing in…")).FontSize(12).TextColor(p.muted)
	case form.err != "":
		ui.Text(c, form.err).FontSize(12).TextColor(p.accent).LineHeight(1.4)
	}
}

func (a *app) webSignInAction(c *ui.Context, p palette, inSettings bool) {
	a.webSignInActionWith(c, p, inSettings, func() { a.startWebSignIn(inSettings) })
}

func (a *app) webSignInActionWith(c *ui.Context, p palette, inSettings bool, start func()) {
	d := &a.signIn
	active := d.here == inSettings
	waiting := active && d.waiting
	if waiting {
		text := T("Waiting for you to finish signing in…")
		if a.signInWin != nil {
			text = T("Continue in the window that opened.")
		}
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, text).FontSize(12.5).TextColor(p.muted).Grow(1).Shrink(1).MinWidth(0)
			if ui.Button(c.Key("cancel-web"), T("Cancel")).Shrink(0).Clicked() {
				a.cancelSignIn()
			}
		})
		return
	}
	if ui.PrimaryButton(c.Key("web-sign-in"), T("Sign In on Apple's Page")).Clicked() {
		start()
	}
	if active && d.err != "" {
		ui.Text(c, d.err).FontSize(12).TextColor(p.accent).LineHeight(1.4)
	}
}

func (a *app) addAccountTabFields(c *ui.Context, p palette, form *addingAccount, tab int, inSettings bool) {
	switch tab {
	case 0:
		ui.Text(c, T("Sign in with Apple ID, password and verification code in the app. Plays lossless.")).
			FontSize(12).TextColor(p.muted).LineHeight(1.4)
		submit := accountInput(c, p, "apple-id", T("Apple ID"), &form.appleID, false, !form.needsCode)
		submit = accountInput(c, p, "password", T("Password"), &form.password, true, false) || submit
		if form.needsCode {
			submit = accountInput(c, p, "code", T("Verification Code"), &form.code, false, true) || submit
		}
		label := T("Sign In")
		if form.needsCode {
			label = T("Verify")
		}
		if form.busy {
			if a.nativeRuntime.Active {
				label = T("Preparing…")
			} else {
				label = T("Signing in…")
			}
		}
		ready := strings.TrimSpace(form.appleID) != "" && form.password != "" && (!form.needsCode || strings.TrimSpace(form.code) != "")
		if ui.PrimaryButton(c.Key("submit"), label).Disabled(form.busy || !ready).Clicked() || (submit && !form.busy && ready) {
			a.addAccount(music.SignInMethodBuiltin, form.fields())
		}

	case 1:
		ui.Text(c, T("Sign in on Apple's page. Plays AAC.")).
			FontSize(12).TextColor(p.muted).LineHeight(1.4)
		a.webSignInAction(c, p, inSettings)
		ui.Box(c).Height(1).Background(p.hairline)
		toggle := ui.ButtonBase(c.Key("toggle-token")).AlignSelf(ui.Start).Padding(2, 0).Gap(6).AlignItems(ui.Center).FocusRing(false).Label(T("Use a Media User Token"))
		toggle.Children(func() {
			ui.Text(c, T("Use a Media User Token")).FontSize(12.5).FontWeight(500).TextColor(p.accent)
		})
		if toggle.Clicked() {
			form.showToken = !form.showToken
			form.err = ""
		}
		if form.showToken || form.method == music.SignInMethodToken {
			submit := accountInput(c, p, "token", T("Media User Token"), &form.token, true, false)
			ui.Text(c, T("For passkey or security key accounts: paste the media-user-token cookie from music.apple.com.")).
				FontSize(12).TextColor(p.muted).LineHeight(1.4)
			ready := strings.TrimSpace(form.token) != ""
			if ui.PrimaryButton(c.Key("submit"), T("Add Account")).Disabled(form.busy || !ready).Clicked() || (submit && !form.busy && ready) {
				a.addAccount(music.SignInMethodToken, form.fields())
			}
		}

	case 2:
		a.remoteWrapperStepFields(c, p, form, inSettings)
	}
}

func (a *app) remoteWrapperStepFields(c *ui.Context, p palette, form *addingAccount, inSettings bool) {
	if !form.remoteConnected {
		ui.Text(c, T("Connect to a remote wrapper first to choose from its accounts, or sign in with your own account for lossless decryption.")).
			FontSize(12).TextColor(p.muted).LineHeight(1.4)
		submit := accountInput(c, p, "wrapper", T("Wrapper Address"), &form.wrapper, false, false)
		submit = accountInput(c, p, "key", T("Wrapper Key (optional)"), &form.key, true, false) || submit
		label := T("Connect")
		if form.remoteProbing {
			label = T("Connecting…")
		}
		ready := strings.TrimSpace(form.wrapper) != ""
		if ui.PrimaryButton(c.Key("connect"), label).Disabled(form.remoteProbing || form.busy || !ready).Clicked() || (submit && !form.remoteProbing && !form.busy && ready) {
			a.probeRemoteWrapper()
		}
		return
	}

	wrapperURL := form.remoteURL
	if wrapperURL == "" {
		wrapperURL = strings.TrimRight(strings.TrimSpace(form.wrapper), "/")
	}

	// Step 2 header: show connected address and let the user go back to edit it.
	ui.Row(c.Key("remote-connected-bar")).Padding(8, 12).Gap(10).AlignItems(ui.Center).
		Radius(8).Background(p.hover).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, T("Connected to Remote Wrapper")).FontSize(11.5).FontWeight(500).TextColor(p.muted)
			ui.Text(c, wrapperURL).FontSize(12.5).SingleLine().TextColor(p.text)
		})
		if ui.Button(c.Key("change-remote"), T("Change")).Disabled(form.busy).Shrink(0).Clicked() {
			if a.signIn.here == inSettings && a.signIn.waiting {
				a.cancelSignIn()
			}
			form.probeGen++
			form.remoteConnected = false
			form.remoteAccounts = nil
			form.remoteSelected = nil
			form.remoteOwnAccount = false
			form.showToken = false
			form.token = ""
			form.err = ""
		}
	})

	readyIdx := make([]int, 0, len(form.remoteAccounts))
	for i, acct := range form.remoteAccounts {
		if acct.Ready {
			readyIdx = append(readyIdx, i)
		}
	}

	if len(readyIdx) > 0 {
		ui.Text(c, T("Select accounts to add from this wrapper:")).FontSize(12).TextColor(p.muted)
		ui.Column(c.Key("remote-account-list")).Radius(10).Border(1, p.hairline).Clip().Children(func() {
			for pos, idx := range readyIdx {
				if pos > 0 {
					ui.Box(c).Height(1).Background(p.hairline)
				}
				acct := form.remoteAccounts[idx]
				checked := form.remoteSelected[idx]
				label := remoteAccountLabel(acct)
				row := ui.ButtonBase(c.Key("remote-acct:"+strconv.Itoa(idx))).AlignSelf(ui.Stretch).Padding(10, 12).Gap(10).
					AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(label)
				if row.Hovered() {
					row.Background(p.hover)
				}
				row.Children(func() {
					checkBox := ui.Box(c).Size(16, 16).Radius(4).Shrink(0).Center()
					if checked {
						checkBox.Background(p.accent)
						checkBox.Children(func() {
							ui.Icon(c, iconCheck).Size(11, 11).TextColor(ui.RGB(255, 255, 255))
						})
					} else {
						checkBox.Border(1.5, p.muted)
					}
					ui.Text(c, label).FontSize(13).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if acct.Region != "" {
						regionBadge(c, p, strings.ToUpper(acct.Region))
					}
				})
				if row.Clicked() {
					if form.remoteSelected == nil {
						form.remoteSelected = map[int]bool{}
					}
					form.remoteSelected[idx] = !checked
					form.err = ""
				}
			}
		})

		selectors := make([]string, 0, len(readyIdx))
		for _, idx := range readyIdx {
			if form.remoteSelected[idx] {
				acct := form.remoteAccounts[idx]
				sel := acct.ID
				if sel == "" {
					sel = acct.Name
				}
				selectors = append(selectors, sel)
			}
		}
		btnLabel := T("Add Selected Accounts")
		if len(selectors) == 1 {
			btnLabel = T("Add Account")
		} else if len(selectors) > 1 {
			btnLabel = Tf("Add %d Accounts", len(selectors))
		}
		if ui.PrimaryButton(c.Key("add-selected"), btnLabel).Disabled(form.busy || len(selectors) == 0).Clicked() {
			a.addRemoteWrapperAccounts(wrapperURL, form.key, selectors)
		}

		ui.Box(c).Height(1).Background(p.hairline)
		toggle := ui.ButtonBase(c.Key("toggle-remote-own")).AlignSelf(ui.Start).Padding(2, 0).Gap(6).
			AlignItems(ui.Center).FocusRing(false).Label(T("Or use your own Apple account (decrypt only)"))
		toggle.Children(func() {
			ui.Text(c, T("Or use your own Apple account (decrypt only)")).FontSize(12.5).FontWeight(500).TextColor(p.accent)
		})
		if toggle.Clicked() {
			form.remoteOwnAccount = !form.remoteOwnAccount
			form.err = ""
		}
		if form.remoteOwnAccount {
			a.remoteDecryptOnlySignIn(c, p, form, inSettings, wrapperURL)
		}
		return
	}

	ui.Text(c, T("This wrapper provides no ready accounts. Sign in with your own Apple account and this wrapper will only decrypt lossless audio.")).
		FontSize(12).TextColor(p.muted).LineHeight(1.4)
	a.remoteDecryptOnlySignIn(c, p, form, inSettings, wrapperURL)
}

func (a *app) remoteDecryptOnlySignIn(c *ui.Context, p palette, form *addingAccount, inSettings bool, wrapperURL string) {
	a.webSignInActionWith(c, p, inSettings, func() {
		a.startRemoteWebSignIn(inSettings, wrapperURL, form.key)
	})
	ui.Box(c).Height(1).Background(p.hairline)
	toggle := ui.ButtonBase(c.Key("toggle-remote-token")).AlignSelf(ui.Start).Padding(2, 0).Gap(6).
		AlignItems(ui.Center).FocusRing(false).Label(T("Use a Media User Token"))
	toggle.Children(func() {
		ui.Text(c, T("Use a Media User Token")).FontSize(12.5).FontWeight(500).TextColor(p.accent)
	})
	if toggle.Clicked() {
		form.showToken = !form.showToken
		form.err = ""
	}
	if form.showToken {
		submit := accountInput(c, p, "token", T("Media User Token"), &form.token, true, false)
		ui.Text(c, T("For passkey or security key accounts: paste the media-user-token cookie from music.apple.com.")).
			FontSize(12).TextColor(p.muted).LineHeight(1.4)
		ready := strings.TrimSpace(form.token) != ""
		if ui.PrimaryButton(c.Key("submit-remote-token"), T("Add Account")).Disabled(form.busy || !ready).Clicked() || (submit && !form.busy && ready) {
			fields := form.fields()
			fields.WrapperURL = wrapperURL
			a.addAccount(music.SignInMethodRemoteToken, fields)
		}
	}
}

func remoteAccountLabel(acct music.RemoteWrapperAccount) string {
	if strings.TrimSpace(acct.Name) != "" {
		return strings.TrimSpace(acct.Name)
	}
	if id := strings.TrimSpace(acct.ID); id != "" {
		if len(id) > 8 {
			return id[:8]
		}
		return id
	}
	if acct.Region != "" {
		return Tf("Account in %s", strings.ToUpper(acct.Region))
	}
	return T("Default account")
}

func (a *app) editAccountFields(c *ui.Context, p palette, form *addingAccount) {
	var submit bool
	switch form.method {
	case music.SignInMethodWeb:
		ui.Text(c, T("The account signs in on Apple's page. It plays AAC.")).
			FontSize(12).TextColor(p.muted).LineHeight(1.4)
		a.webSignInAction(c, p, true)
		return
	case music.SignInMethodToken:
		submit = accountInput(c, p, "token", T("Media User Token"), &form.token, true, false)
		ui.Text(c, T("For passkey or security key accounts: paste the media-user-token cookie from music.apple.com.")).
			FontSize(12).TextColor(p.muted).LineHeight(1.4)
	case music.SignInMethodRemote:
		submit = accountInput(c, p, "wrapper", T("Wrapper Address"), &form.wrapper, false, false)
		submit = accountInput(c, p, "key", T("Wrapper Key (optional)"), &form.key, true, false) || submit
		submit = accountInput(c, p, "selector", T("Account (optional, Apple ID or instance ID)"), &form.selector, false, false) || submit
		ui.Text(c, T("Leave Account empty to use the wrapper's only or first ready account.")).FontSize(12).TextColor(p.muted).LineHeight(1.4)
	case music.SignInMethodRemoteToken:
		submit = accountInput(c, p, "wrapper", T("Wrapper Address"), &form.wrapper, false, false)
		submit = accountInput(c, p, "key", T("Wrapper Key (optional)"), &form.key, true, false) || submit
		submit = accountInput(c, p, "token", T("Media User Token"), &form.token, true, false) || submit
		ui.Text(c, T("The token is the account. The wrapper only decrypts lossless audio.")).FontSize(12).TextColor(p.muted).LineHeight(1.4)
	case music.SignInMethodBuiltin:
		ui.Text(c, T("An Apple ID account signs in inside the app and has nothing to edit.")).FontSize(12).TextColor(p.muted).LineHeight(1.4)
		return
	}
	ready := accountFormReady(form)
	if ui.PrimaryButton(c.Key("submit"), T("Save")).Disabled(form.busy || !ready).Clicked() || (submit && !form.busy && ready) {
		a.updateAccount(form.editing, form.fields())
	}
}

func accountInput(c *ui.Context, p palette, key, label string, value *string, secret, autoFocus bool) bool {
	var submitted bool
	ui.Column(c.Key(key)).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(p.muted)
		in := ui.TextInput(c.Key("value"), value).Label(label).FontSize(13)
		if secret {
			in.Password()
		}
		if autoFocus {
			in.AutoFocus()
		}
		submitted = in.Submitted()
	})
	return submitted
}

func accountFormReady(form *addingAccount) bool {
	switch form.method {
	case music.SignInMethodToken:
		return strings.TrimSpace(form.token) != ""
	case music.SignInMethodRemote:
		return strings.TrimSpace(form.wrapper) != ""
	case music.SignInMethodRemoteToken:
		return strings.TrimSpace(form.token) != "" && strings.TrimSpace(form.wrapper) != ""
	case music.SignInMethodBuiltin:
		return strings.TrimSpace(form.appleID) != "" && form.password != "" && (!form.needsCode || strings.TrimSpace(form.code) != "")
	}
	return false
}
