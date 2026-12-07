package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

func (a *app) openAddAccount() {
	a.adding = addingAccount{method: music.SignInMethodBuiltin}
	a.settingsPage, a.settingsQuery = "add-account", ""
}

func (a *app) openEditAccount(ch music.AccountChoice) {
	form := addingAccount{method: ch.Method, editing: ch.ID}
	if sw := a.library.switcher(); sw != nil {
		if fields, err := sw.FieldsOfAccount(ch.ID); err == nil {
			form.selector, form.appleID = fields.Selector, fields.AppleID
		}
	}
	a.adding = form
	a.settingsPage, a.settingsQuery = "edit-account", ""
}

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

func (a *app) accountAddForm(c *ui.Context, p palette, _ bool) {
	form := &a.adding
	form.method = music.SignInMethodBuiltin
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
		label = T("Signing in…")
	}
	ready := accountFormReady(form)
	if ui.PrimaryButton(c.Key("submit"), label).Disabled(form.busy || !ready).Clicked() || (submit && !form.busy && ready) {
		a.addAccount(music.SignInMethodBuiltin, form.fields())
	}
	a.accountFormStatus(c, p, form)
}

func (a *app) accountFormStatus(c *ui.Context, p palette, form *addingAccount) {
	if form.err != "" {
		ui.Text(c, form.err).FontSize(12).TextColor(p.accent).LineHeight(1.4)
	}
}

func (a *app) editAccountFields(c *ui.Context, p palette, _ *addingAccount) {
	ui.Text(c, T("An Apple ID account signs in inside the app and has nothing to edit.")).FontSize(12).TextColor(p.muted).LineHeight(1.4)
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
	return strings.TrimSpace(form.appleID) != "" && form.password != "" && (!form.needsCode || strings.TrimSpace(form.code) != "")
}
