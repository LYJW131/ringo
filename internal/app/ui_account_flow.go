package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// openAddAccount opens the hidden settings page where a new account chooses
// its sign-in method and only that method's fields.
func (a *app) openAddAccount() {
	a.adding = addingAccount{method: music.SignInMethodWeb}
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

// accountFormGroups are the hidden Add Account and Edit Account pages. They
// are plain settings cards in Ringo's style, not dialogs, as several methods
// need more than one field.
func (a *app) accountFormGroups(c *ui.Context, p palette, editing bool) []settingsGroup {
	form := &a.adding
	methods := []struct {
		value string
		desc  string
	}{
		{music.SignInMethodWeb, T("Sign in on Apple's page. Plays AAC.")},
		{music.SignInMethodToken, T("Paste a media-user-token. Plays AAC.")},
		{music.SignInMethodRemote, T("The wrapper signs in, supplies the token and refreshes it. Plays lossless.")},
		{music.SignInMethodRemoteToken, T("Paste the token; the wrapper only decrypts. Plays lossless.")},
		{music.SignInMethodBuiltin, T("Sign in with Apple ID, password and verification code in the app. Plays lossless.")},
	}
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
					ui.Text(c, title).FontSize(15).FontWeight(700)
				})
				if !editing {
					ui.Column(c).Gap(7).AlignSelf(ui.Stretch).Children(func() {
						ui.Text(c, T("Sign-in Method")).FontSize(13).FontWeight(600)
						for _, m := range methods {
							name := accountMethodName(m.value)
							b := ui.ButtonBase(c.Key("method:"+m.value)).Radius(9).Padding(9, 11).Gap(9).AlignItems(ui.Center).Justify(ui.Start).
								FocusRing(false).Label(name + " " + m.desc)
							if form.method == m.value {
								b.Background(p.accent.Alpha(0.12)).Border(1, p.accent.Alpha(0.5))
							} else if b.Hovered() {
								b.Background(p.hover)
							} else {
								b.Border(1, p.hairline)
							}
							value := m.value
							b.Children(func() {
								ui.Text(c, name).FontSize(13).FontWeight(500).Shrink(0)
								ui.Text(c, m.desc).FontSize(12).TextColor(p.muted).LineHeight(1.3).Grow(1).Shrink(1).MinWidth(0)
							})
							if b.Clicked() {
								form.method, form.err = value, ""
							}
						}
					})
				} else {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						regionBadge(c, p, accountMethodName(form.method))
					})
				}

				switch form.method {
				case music.SignInMethodWeb:
					ui.Text(c, T("The account signs in on Apple's page. It plays AAC.")).
						FontSize(12).TextColor(p.muted).LineHeight(1.4)
					if ui.PrimaryButton(c.Key("web-sign-in"), T("Sign In on Apple's Page")).Clicked() {
						a.promptSignInInSettings()
						a.startSignIn()
					}
				case music.SignInMethodToken:
					accountInput(c, "token", T("Media User Token"), &form.token, true)
					ui.Text(c, T("For an Apple Account that signs in with a passkey or security key: sign in at music.apple.com in your browser, and paste the value of its media-user-token cookie here.")).
						FontSize(12).TextColor(p.muted).LineHeight(1.4)
				case music.SignInMethodRemote:
					accountInput(c, "wrapper", T("Wrapper Address"), &form.wrapper, false)
					accountInput(c, "key", T("Wrapper Key"), &form.key, true)
					accountInput(c, "selector", T("Account (Apple ID or instance ID)"), &form.selector, false)
					ui.Text(c, T("Leave Account empty to use the wrapper's only or first ready account.")).FontSize(12).TextColor(p.muted).LineHeight(1.4)
				case music.SignInMethodRemoteToken:
					accountInput(c, "token", T("Media User Token"), &form.token, true)
					accountInput(c, "wrapper", T("Wrapper Address"), &form.wrapper, false)
					accountInput(c, "key", T("Wrapper Key"), &form.key, true)
					ui.Text(c, T("The token is the account. The wrapper only decrypts lossless audio.")).FontSize(12).TextColor(p.muted).LineHeight(1.4)
				case music.SignInMethodBuiltin:
					if editing {
						ui.Text(c, T("A built-in wrapper account signs in inside the app and has nothing to edit.")).FontSize(12).TextColor(p.muted).LineHeight(1.4)
					} else {
						accountInput(c, "apple-id", T("Apple ID"), &form.appleID, false)
						accountInput(c, "password", T("Password"), &form.password, true)
						if form.needsCode {
							accountInput(c, "code", T("Verification Code"), &form.code, false)
						}
					}
				}

				switch {
				case form.busy:
					ui.Text(c, T("Signing in…")).FontSize(12).TextColor(p.muted)
				case form.err != "":
					ui.Text(c, form.err).FontSize(12).TextColor(p.accent).LineHeight(1.4)
				}
				if form.method == music.SignInMethodWeb {
					return
				}
				if editing && form.method == music.SignInMethodBuiltin {
					return
				}
				label := T("Add Account")
				if editing {
					label = T("Save")
				} else if form.method == music.SignInMethodBuiltin && form.needsCode {
					label = T("Verify")
				} else if form.method == music.SignInMethodBuiltin {
					label = T("Sign In")
				}
				if ui.PrimaryButton(c.Key("submit"), label).Disabled(form.busy || !accountFormReady(form)).Clicked() {
					if editing {
						a.updateAccount(form.editing, form.fields())
					} else {
						a.addAccount(form.method, form.fields())
					}
				}
			})
		})
	}}}
}

func accountInput(c *ui.Context, key, label string, value *string, secret bool) {
	in := ui.TextInput(c.Key(key), value).Label(label).Placeholder(label).FontSize(13)
	if secret {
		in.Password()
	}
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
