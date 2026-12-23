package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// accountGroups are the account page of the settings: who's signed in, and
// every account added here, each with its sign-in method shown with it.
func (a *app) accountGroups(p palette) []settingsGroup {
	groups := []settingsGroup{
		{"", func(row settingsRow, block settingsBlock) {
			block(T("Apple Account")+" "+T("Sign In")+" "+T("Sign Out"), func() { a.accountCard(p) })
		}},
	}
	lib := a.library
	if lib.switcher() == nil {
		return groups
	}
	groups = append(groups, settingsGroup{T("Accounts"), func(row settingsRow, block settingsBlock) {
		if lib.choices == nil && lib.choicesBusy {
			block(T("Loading…"), func() { a.accountNote(p, T("Loading…"), false) })
		}
		for _, ch := range lib.choices {
			choice := ch
			text := choice.Name + " " + choice.Region + " " + accountMethodName(choice.Method)
			if choice.Lossless {
				text += " " + T("Lossless")
			}
			block(text, func() { a.choiceRow(p, choice) })
		}
		if lib.choicesErr != "" {
			text := Tf("Couldn't list every account: %s", lib.choicesErr)
			block(text+" "+T("Try Again"), func() { a.accountNote(p, text, true) })
		}
		if lib.switchErr != "" {
			errMsg := lib.switchErr
			block(errMsg, func() {
				ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(p.accent), s.LineHeight(1.4), s.Padding(10, 16))
			})
		}
		block(T("Add Account…"), func() { a.addAccountEntry(p) })
	}})
	if lib.credentialManager() != nil {
		groups = append(groups, a.credentialSettingsGroup(p))
	}
	return groups
}

// accountNote is a line of the account list that says what it waits on, or
// what kept some of it out, with a way to ask again.
func (a *app) accountNote(p palette, text string, retry bool) {
	ui.Row().Key("account-note").Style(s.Padding(10, 16), s.Gap(12), s.Align(s.Center), s.MinHeight(40)).Children(func() {
		ui.Text(text).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if retry {
			ui.Button(T("Try Again")).Key("retry").Style(s.NoShrink(true)).Disabled(a.library.choicesBusy).OnClick(func() {
				a.loadAccounts(true)
			})
		}
	})
}

func accountMethodName(method string) string {
	if method == music.SignInMethodBuiltin {
		return T("Apple ID")
	}
	return T("Sign-in")
}

// choiceRow is an account of the list: its own picture, name, region, method
// and whether it can play lossless. Choosing it switches to it; its menu
// edits or removes it.
func (a *app) choiceRow(p palette, ch music.AccountChoice) {
	if ch.Method == music.SignInMethodBuiltin {
		ui.Current().Post(func() { a.loadSubscription(ch.ID, false) })
	}
	ui.Row().Key("choice:"+ch.ID).Style(s.Align(s.Center), s.Gap(8), s.PaddingEnd(12)).Children(func() {
		b := ui.ButtonBase().Key("use").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(56), s.Padding(10, 8, 10, 16), s.Gap(12), s.Align(s.Center), s.Justify(s.Start)).FocusRing(false).Label(ch.Name)
		b.Children(func() {
			a.choiceAvatar(p, ch, 30, false)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(ch.Name).Style(s.FontSize(13.5), s.FontWeight(500), s.SingleLine(true))
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					if ch.Region != "" {
						regionBadge(p, strings.ToUpper(ch.Region))
					}
					regionBadge(p, accountMethodName(ch.Method))
					if ch.Lossless {
						regionBadge(p, T("Lossless"))
					}
					if badge := subscriptionBadgeText(a.library.subs[ch.ID]); badge != "" {
						regionBadge(p, badge)
					}
					if ch.Locked {
						regionBadge(p, T("Locked"))
					}
					if ch.TokenRejected {
						regionBadge(p, T("Token rejected"))
					}
				})
			})
		})
		b.OnClick(func() {
			if !ch.Current {
				a.useAccount(ch.ID)
			}
		})
		const switchBtnWidth = 96
		switch {
		case a.library.switching == ch.ID:
			ui.Button(T("Switching…")).Key("switch").Style(s.Width(switchBtnWidth), s.NoShrink(true)).Disabled(true)
		case ch.Current:
			ui.PrimaryButton(T("Active")).Key("switch").Style(s.Width(switchBtnWidth), s.NoShrink(true))
		default:
			ui.Button(T("Switch")).Key("switch").Style(s.Width(switchBtnWidth), s.NoShrink(true)).OnClick(func() {
				a.useAccount(ch.ID)
			})
		}
		m := ui.ButtonBase().Key("more").Style(
			s.Width(28), s.Height(28), s.NoShrink(true), s.Radius(14),
			s.Align(s.Center), s.Justify(s.Center), s.TextColor(p.muted),
			s.Background(s.Transparent), s.Hover(s.Background(p.hover)),
		).FocusRing(false).Label(T("More"))
		m.Children(func() { ui.Icon(iconMore).Style(s.Width(14), s.Height(14)) })
		m.Menu(func(menu *ui.Menu) {
			if ch.Method == music.SignInMethodBuiltin && a.library.accountManager() != nil && !ch.Locked {
				menu.Item(T("Manage Devices…")).OnClick(func() {
					a.openDeviceSlots(ch.ID, ch.Name)
				})
			}
			if ch.Method == music.SignInMethodBuiltin && a.library.credentialManager() != nil && !ch.Locked {
				menu.Item(T("Export Account…")).OnClick(func() {
					a.exportAccount(ch)
				})
			}
			if ch.Locked && a.library.credentialManager() != nil {
				menu.Item(T("Reset & Sign In Again")).OnClick(func() {
					a.resetLockedAccount(ch)
				})
			}
			if !ch.Locked {
				menu.Item(T("Remove Account")).OnClick(func() {
					a.removeAccount(ch.ID)
				})
			}
		})
	})
}

// addAccountEntry opens the Add Account page.
func (a *app) addAccountEntry(p palette) {
	b := ui.ButtonBase().Key("add-account").Style(s.MinHeight(48), s.Padding(10, 16), s.Gap(12), s.Align(s.Center), s.Justify(s.Start)).
		FocusRing(false).Label(T("Add Account…"))
	b.Children(func() {
		ui.Box().Style(s.Width(30), s.Height(30), s.Radius(15), s.NoShrink(true), s.Background(p.press), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconPlus).Style(s.Width(15), s.Height(15), s.TextColor(p.accent))
		})
		ui.Text(T("Add Account…")).Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(p.accent))
	})
	b.OnClick(func() {
		a.openAddAccount()
	})
}

// accountCard is who is signed in, or a button to sign in when signed out.
func (a *app) accountCard(p palette) {
	c := ui.Current()
	lib := a.library
	if lib.account == nil && lib.accountUnknown() {
		c.Post(func() { a.loadAccount() })
	}
	c.Post(func() { a.freshenAccounts() })
	acc := lib.account
	name, status := T("Apple Account"), T("Sign in to play music and see your library")
	if acc != nil {
		if acc.Name != "" {
			name = acc.Name
		}
		status = T("Signed in to Apple Music")
	}
	if lib.needsSetup && lib.setupReason != "" {
		status = lib.setupReason
	}
	ui.Row().Key("account-card").Style(s.Padding(14, 16), s.Gap(12), s.Align(s.Center), s.MinHeight(68)).Children(func() {
		if acc != nil && acc.ImageURL != "" {
			a.avatar(acc.ImageURL, 40, p.press)
		} else {
			ui.Box().Style(s.Width(40), s.Height(40), s.Radius(20), s.NoShrink(true), s.Background(p.press), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(iconUser).Style(s.Width(20), s.Height(20), s.TextColor(p.muted))
			})
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(name).Style(s.FontSize(14), s.FontWeight(600))
			ui.Text(status).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		})
		if acc == nil {
			ui.PrimaryButton(T("Sign In")).Key("sign-in").Style(s.NoShrink(true)).OnClick(func() {
				a.promptSignInInSettings()
			})
		}
	})
}

// textSetting is a setting the listener types, in a row of its own: its name,
// the field the width of the card, and what it's for. A token or a key is
// hidden as it's typed. It's kept as it's submitted, or as the focus leaves it.
func (a *app) textSetting(p palette, block settingsBlock, key, label, desc string, secret bool) {
	lib := a.library
	a.typedSetting(p, block, key, label, desc, secret, func() string { return lib.src.Setting(key) }, func(v string) { a.keepSetting(key, v) })
}

// typedSetting is textSetting of a setting that get reads and keep keeps,
// wherever it lives.
func (a *app) typedSetting(p palette, block settingsBlock, key, label, desc string, secret bool, get func() string, keep func(string)) {
	block(label+" "+desc, func() {
		text := a.settingText[key]
		if text == nil {
			text = ui.NewSignal(get())
			a.settingText[key] = text
		}
		commit := func() {
			if v := text.Peek(); v != get() {
				keep(v)
			}
		}
		ui.Column().Key(key).Style(s.Padding(12, 16), s.Gap(6)).Children(func() {
			ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(500))
			in := ui.TextInput(text)
			if secret {
				in.Password(true)
			}
			in.OnSubmit(commit)
			in.Key("value").Label(label).Style(s.FontSize(13)).OnFocus(func(focused bool) {
				if !focused {
					commit()
				}
			})
			ui.Text(desc).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		})
	})
}

// keepSetting gives a source a setting, off the main thread, and loads anew
// what it may now be able to show.
func (a *app) keepSetting(key, value string) {
	lib := a.library
	if lib.src.Setting(key) == value {
		return
	}
	if key == historySetting && strings.EqualFold(strings.TrimSpace(value), "off") {
		// What plays is told to be over while the source still hears of it.
		a.pl.StopTelling()
	}
	go func() {
		err := lib.src.SetSetting(key, value)
		a.post(func() {
			if err != nil {
				a.showToast(Tf("Couldn't keep the setting: %s", err.Error()))
				a.bumpSettings()
				return
			}
			lib.needsSetup, lib.askedSetup, lib.setupReason = false, false, ""
			a.libraryChanged()
			a.loadAccount()
			a.bumpSettings()
		})
	}()
}

// historySetting is the source's setting that keeps what's played out of the
// account's listening history when it says off.
const historySetting = "listeningHistory"
