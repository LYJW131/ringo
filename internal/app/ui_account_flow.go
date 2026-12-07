package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

func (a *app) openAddAccount() {
	a.adding.reset(music.SignInMethodBuiltin, "")
	a.settingsPage.Set("add-account")
	a.settingsQuery.Set("")
	bump(a.addingRev)
}

func (a *app) openEditAccount(ch music.AccountChoice) {
	a.adding.reset(ch.Method, ch.ID)
	if sw := a.library.switcher(); sw != nil {
		if fields, err := sw.FieldsOfAccount(ch.ID); err == nil {
			a.adding.selector.Set(fields.Selector)
			a.adding.appleID.Set(fields.AppleID)
		}
	}
	a.settingsPage.Set("edit-account")
	a.settingsQuery.Set("")
	bump(a.addingRev)
}

// onboardingPage is the main window's full-page sign-in guide, shown on first
// launch when signed out or whenever an action asks the listener to sign in.
// It reuses the exact same native Apple ID sign-in form as Settings -> Add Account.
func (a *app) onboardingPage(p palette) {
	tb := ui.Current().TitleBar()
	ui.Shortcut(0, ui.KeyEscape, func() {
		a.signIn.open.Set(false)
		bump(a.signInRev)
	})
	ui.Box().Key("onboarding").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).DragWindow().Children(func() {
		scroll := ui.ScrollView().Key("onboarding-scroll").Style(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Padding(func() s.Edges {
				return s.Pad(max(48, topBarHeightFor(tb)+16), 32, 40, 32)
			}),
		)
		scroll.Children(func() {
			ui.Column().Style(s.AlignSelf(s.Center), s.Align(s.Center), s.Width(480), s.Gap(16)).Children(func() {
				ui.Column().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Image(markRingo).Style(s.Width(64), s.Height(64), s.Margin(0, 0, 8, 0))
					ui.Text(Tf("Sign in to %s", a.library.name())).Style(s.FontSize(22), s.FontWeight(700), s.LetterSpacing(-0.3), s.TextAlign(s.Center))
				})

				ui.Column().Key("onboarding-card").Style(s.AlignSelf(s.Stretch), s.Padding(16, 18), s.Gap(14), s.Radius(12), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline)).Children(func() {
					a.accountAddForm(p, false)
				})

				skip := ui.ButtonBase().Key("not-now").Style(
					s.Padding(6, 12), s.Radius(8),
					s.Background(s.Transparent), s.Hover(s.Background(p.hover)),
				).FocusRing(false).Label(T("Not Now"))
				skip.Children(func() {
					ui.Text(T("Not Now")).Style(s.FontSize(13), s.TextColor(p.muted))
				})
				skip.OnClick(func() {
					a.signIn.open.Set(false)
					bump(a.signInRev)
				})
			})
		})
	})
}

// accountFormGroups are the hidden Add Account and Edit Account pages. They
// are plain settings cards in Ringo's style, not dialogs.
func (a *app) accountFormGroups(p palette, editing bool) []settingsGroup {
	form := &a.adding
	form.ensure()
	title := T("Add Account")
	if editing {
		title = T("Edit Account")
	}
	return []settingsGroup{{"", func(row settingsRow, block settingsBlock) {
		block(title, func() {
			ui.Column().Key("account-form").Style(s.Padding(14, 16), s.Gap(14)).Children(func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Button(T("Back")).Key("back").OnClick(func() {
						a.settingsPage.Set("account")
						a.adding.reset("", "")
						bump(a.addingRev)
					})
					if editing {
						ui.DynamicOn(func() string {
							a.addingRev.Get()
							return form.method
						}, func(method string) {
							regionBadge(p, accountMethodName(method))
						})
					}
				})

				if !editing {
					a.accountAddForm(p, true)
				} else {
					a.editAccountFields(p, form)
					a.accountFormStatus(p, form)
				}
			})
		})
	}}}
}

// accountAddForm is the native Apple ID sign-in form shared by the onboarding
// page and Settings -> Add Account.
func (a *app) accountAddForm(p palette, inSettings bool) {
	form := &a.adding
	form.ensure()
	form.method = music.SignInMethodBuiltin
	trackSpace := !inSettings
	ready := func() bool {
		a.addingRev.Get()
		return accountFormReady(form)
	}
	doSubmit := func() {
		if !form.busy && accountFormReadyPeek(form) {
			a.addAccount(music.SignInMethodBuiltin, form.fields())
		}
	}
	ui.Text(T("Sign in with Apple ID, password and verification code in the app. Plays lossless.")).
		Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
	a.accountInput(p, "apple-id", T("Apple ID"), form.appleID, false, !form.needsCode, trackSpace, doSubmit)
	a.accountInput(p, "password", T("Password"), form.password, true, false, trackSpace, doSubmit)
	ui.Show(func() bool {
		a.addingRev.Get()
		return form.needsCode
	}, func() {
		a.accountInput(p, "code", T("Verification Code"), form.code, false, true, trackSpace, doSubmit)
	})
	labelFn := func() string {
		a.addingRev.Get()
		if form.busy {
			return T("Signing in…")
		}
		if form.needsCode {
			return T("Verify")
		}
		return T("Sign In")
	}
	ui.PrimaryButton(labelFn).Key("submit").Disabled(func() bool {
		a.addingRev.Get()
		return form.busy || !ready()
	}).OnClick(doSubmit)
	a.accountFormStatus(p, form)
}

func (a *app) accountFormStatus(p palette, form *addingAccount) {
	ui.Show(func() bool {
		a.addingRev.Get()
		return form.err != ""
	}, func() {
		ui.Text(func() string {
			a.addingRev.Get()
			return form.err
		}).Style(s.FontSize(12), s.TextColor(p.accent), s.LineHeight(1.4))
	})
}

func (a *app) editAccountFields(p palette, _ *addingAccount) {
	ui.Text(T("An Apple ID account signs in inside the app and has nothing to edit.")).
		Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
}

func (a *app) accountInput(p palette, key, label string, value *ui.Signal[string], secret, autoFocus, trackSpace bool, onSubmit func()) {
	ui.Column().Key(key).Style(s.Gap(4)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.muted))
		in := ui.TextInput(value)
		if trackSpace {
			a.trackTextInput(in.Element)
		}
		if secret {
			in.Password(true)
		}
		if onSubmit != nil {
			in.OnSubmit(onSubmit)
		}
		el := in.Key("value").Label(label).Style(s.FontSize(13))
		if autoFocus {
			el.AutoFocus()
		}
	})
}

func accountFormReady(form *addingAccount) bool {
	return strings.TrimSpace(form.appleID.Get()) != "" && form.password.Get() != "" && (!form.needsCode || strings.TrimSpace(form.code.Get()) != "")
}

func accountFormReadyPeek(form *addingAccount) bool {
	return strings.TrimSpace(form.appleID.Peek()) != "" && form.password.Peek() != "" && (!form.needsCode || strings.TrimSpace(form.code.Peek()) != "")
}
