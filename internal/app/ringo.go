package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// accountGroups are the account page of the settings: who's signed in, and
// every account added here, each with its sign-in method shown with it.
func (a *app) accountGroups(c *ui.Context, p palette) []settingsGroup {
	groups := []settingsGroup{
		{"", func(row settingsRow, block settingsBlock) {
			block(T("Apple Account")+" "+T("Sign In")+" "+T("Sign Out"), func() { a.accountCard(c, p) })
		}},
	}
	lib := a.library
	if lib.switcher() == nil {
		return groups
	}
	return append(groups, settingsGroup{T("Accounts"), func(row settingsRow, block settingsBlock) {
		if lib.choices == nil && lib.choicesBusy {
			block(T("Loading…"), func() { a.accountNote(c, p, T("Loading…"), false) })
		}
		for _, ch := range lib.choices {
			text := ch.Name + " " + ch.Region + " " + accountMethodName(ch.Method)
			if ch.Lossless {
				text += " " + T("Lossless")
			}
			block(text, func() { a.choiceRow(c, p, ch) })
		}
		if lib.choicesErr != "" {
			text := Tf("Couldn't list every account: %s", lib.choicesErr)
			block(text+" "+T("Try Again"), func() { a.accountNote(c, p, text, true) })
		}
		if lib.switchErr != "" {
			block(lib.switchErr, func() {
				ui.Text(c, lib.switchErr).FontSize(12).TextColor(p.accent).LineHeight(1.4).Padding(10, 16)
			})
		}
		block(T("Add Account…"), func() { a.addAccountEntry(c, p) })
	}})
}

// accountNote is a line of the account list that says what it waits on, or
// what kept some of it out, with a way to ask again.
func (a *app) accountNote(c *ui.Context, p palette, text string, retry bool) {
	ui.Row(c.Key("account-note")).Padding(10, 16).Gap(12).AlignItems(ui.Center).MinHeight(40).Children(func() {
		ui.Text(c, text).FontSize(12).TextColor(p.muted).LineHeight(1.4).Grow(1).Shrink(1).MinWidth(0)
		if retry && ui.Button(c.Key("retry"), T("Try Again")).Shrink(0).Disabled(a.library.choicesBusy).Clicked() {
			a.loadAccounts(true)
		}
	})
}

func accountMethodName(method string) string {
	switch method {
	case music.SignInMethodWeb:
		return T("Web sign-in")
	case music.SignInMethodToken:
		return T("Manual token")
	case music.SignInMethodRemote:
		return T("Remote wrapper")
	case music.SignInMethodRemoteToken:
		return T("Remote wrapper + token")
	case music.SignInMethodBuiltin:
		return T("Apple ID")
	}
	return T("Sign-in")
}

// choiceRow is an account of the list: its own picture, name, region, method
// and whether it can play lossless. Choosing it switches to it; its menu
// edits or removes it.
func (a *app) choiceRow(c *ui.Context, p palette, ch music.AccountChoice) {
	ui.Row(c.Key("choice:" + ch.ID)).AlignItems(ui.Center).Gap(8).PaddingEnd(12).Children(func() {
		b := ui.ButtonBase(c.Key("use")).Grow(1).MinWidth(0).MinHeight(56).Padding(10, 8, 10, 16).Gap(12).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(ch.Name)
		b.Children(func() {
			a.choiceAvatar(c, p, ch, 30, false)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, ch.Name).FontSize(13.5).FontWeight(500).SingleLine()
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					if ch.Region != "" {
						regionBadge(c, p, strings.ToUpper(ch.Region))
					}
					regionBadge(c, p, accountMethodName(ch.Method))
					if ch.Lossless {
						regionBadge(c, p, T("Lossless"))
					}
					if ch.TokenRejected {
						regionBadge(c, p, T("Token rejected"))
					}
				})
			})
		})
		if b.Clicked() && !ch.Current {
			a.useAccount(ch.ID)
		}
		switch {
		case a.library.switching == ch.ID:
			ui.Button(c.Key("switch"), T("Switching…")).Disabled(true).Shrink(0)
		case ch.Current:
			ui.Row(c.Key("active")).Padding(5, 10).Gap(5).Radius(6).AlignItems(ui.Center).
				Background(p.accent.Alpha(0.12)).Border(1, p.accent.Alpha(0.32)).Shrink(0).Children(func() {
				ui.Icon(c, iconCheck).Size(12, 12).TextColor(p.accent)
				ui.Text(c, T("Active")).FontSize(12).FontWeight(600).TextColor(p.accent).SingleLine()
			})
		default:
			if ui.Button(c.Key("switch"), T("Switch")).Shrink(0).Clicked() {
				a.useAccount(ch.ID)
			}
		}
		m := ui.ButtonBase(c.Key("more")).Size(28, 28).Shrink(0).Radius(14).Center().FocusRing(false).Label(T("More")).TextColor(p.muted)
		if m.Hovered() {
			m.Background(p.hover)
		}
		m.Children(func() { ui.Icon(c, iconMore).Size(14, 14) })
		m.Menu(func(menu *ui.Menu) {
			if ch.Current && !ch.Shared {
				if menu.Item(T("Sign Out")).Chosen() {
					a.signOut()
				}
			}
			if menu.Item(T("Edit Account")).Chosen() {
				a.openEditAccount(ch)
			}
			if menu.Item(T("Remove Account")).Chosen() {
				a.removeAccount(ch.ID)
			}
		})
	})
}

// addAccountEntry opens the Add Account page.
func (a *app) addAccountEntry(c *ui.Context, p palette) {
	b := ui.ButtonBase(c.Key("add-account")).MinHeight(48).Padding(10, 16).Gap(12).AlignItems(ui.Center).Justify(ui.Start).
		FocusRing(false).Label(T("Add Account…"))
	b.Children(func() {
		ui.Box(c).Size(30, 30).Radius(15).Shrink(0).Background(p.press).Center().Children(func() {
			ui.Icon(c, iconPlus).Size(15, 15).TextColor(p.accent)
		})
		ui.Text(c, T("Add Account…")).FontSize(13.5).FontWeight(500).TextColor(p.accent)
	})
	if b.Clicked() {
		a.openAddAccount()
	}
}

// accountCard is who is signed in, with the way out of it or into it. An
// account the wrapper holds has no way out but switching to another.
func (a *app) accountCard(c *ui.Context, p palette) {
	lib := a.library
	if lib.account == nil && lib.accountUnknown() {
		a.loadAccount()
	}
	a.loadAccounts(false)
	acc := lib.account
	name, status := T("Apple Account"), T("Sign in to play music and see your library")
	if acc != nil {
		if acc.Name != "" {
			name = acc.Name
		}
		status = T("Signed in to Apple Music")
		if acc.Shared {
			status = T("Signed in through the wrapper")
		}
	}
	if lib.needsSetup && lib.setupReason != "" {
		status = lib.setupReason
	}
	ui.Row(c.Key("account-card")).Padding(14, 16).Gap(12).AlignItems(ui.Center).MinHeight(68).Children(func() {
		if acc != nil && acc.ImageURL != "" {
			a.avatar(c, acc.ImageURL, 40, p.press)
		} else {
			ui.Box(c).Size(40, 40).Radius(20).Shrink(0).Background(p.press).Center().Children(func() {
				ui.Icon(c, iconUser).Size(20, 20).TextColor(p.muted)
			})
		}
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(14).FontWeight(600)
			ui.Text(c, status).FontSize(12).TextColor(p.muted).LineHeight(1.4)
		})
		if acc == nil {
			if ui.PrimaryButton(c.Key("sign-in"), T("Sign In")).Shrink(0).Clicked() {
				a.promptSignInInSettings()
			}
		}
	})
}

// textSetting is a setting the listener types, in a row of its own: its name,
// the field the width of the card, and what it's for. A token or a key is
// hidden as it's typed. It's kept as it's submitted, or as the focus leaves it.
func (a *app) textSetting(c *ui.Context, p palette, block settingsBlock, key, label, desc string, secret bool) {
	lib := a.library
	a.typedSetting(c, p, block, key, label, desc, secret, func() string { return lib.src.Setting(key) }, func(v string) { a.keepSetting(key, v) })
}

// typedSetting is textSetting of a setting that get reads and keep keeps,
// wherever it lives.
func (a *app) typedSetting(c *ui.Context, p palette, block settingsBlock, key, label, desc string, secret bool, get func() string, keep func(string)) {
	block(label+" "+desc, func() {
		text := a.settingText[key]
		if text == nil {
			v := get()
			text = &v
			a.settingText[key] = text
		}
		ui.Column(c.Key(key)).Padding(12, 16).Gap(6).Children(func() {
			ui.Text(c, label).FontSize(13.5).FontWeight(500)
			in := ui.TextInput(c.Key("value"), text).Label(label).FontSize(13)
			if secret {
				in.Password()
			}
			if in.Submitted() || !in.Focused() && *text != get() {
				keep(*text)
			}
			ui.Text(c, desc).FontSize(12).TextColor(p.muted).LineHeight(1.4)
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
				a.toast = Tf("Couldn't keep the setting: %s", err.Error())
				return
			}
			lib.needsSetup, lib.askedSetup, lib.setupReason = false, false, ""
			a.libraryChanged()
			a.loadAccount()
		})
	}()
}

// historySetting is the source's setting that keeps what's played out of the
// account's listening history when it says off.
const historySetting = "listeningHistory"
