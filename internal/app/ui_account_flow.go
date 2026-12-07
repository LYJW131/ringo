package app

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// openAddAccount opens the hidden settings page where a new account chooses
// its sign-in method and only that method's fields.
func (a *app) openAddAccount() {
	a.adding.reset(music.SignInMethodBuiltin, "")
	a.settingsPage.Set("add-account")
	a.settingsQuery.Set("")
	bump(a.addingRev)
}

// openEditAccount opens the same page for an account already in the list,
// filled with its own kept fields.
func (a *app) openEditAccount(ch music.AccountChoice) {
	a.adding.reset(ch.Method, ch.ID)
	if sw := a.library.switcher(); sw != nil {
		if fields, err := sw.FieldsOfAccount(ch.ID); err == nil {
			a.adding.token.Set(fields.Token)
			a.adding.wrapper.Set(fields.WrapperURL)
			a.adding.key.Set(fields.WrapperKey)
			a.adding.selector.Set(fields.Selector)
			a.adding.appleID.Set(fields.AppleID)
		}
	}
	a.settingsPage.Set("edit-account")
	a.settingsQuery.Set("")
	bump(a.addingRev)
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
// are plain settings cards in Ringo's style, not dialogs, as several methods
// need more than one field.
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

// accountAddForm is the shared three-way sign-in form used by both the main
// window onboarding page and Settings -> Add Account.
func (a *app) accountAddForm(p palette, inSettings bool) {
	form := &a.adding
	form.ensure()
	if form.method == "" {
		form.method = music.SignInMethodBuiltin
	}
	tabSig := ui.NewSignal(addAccountTab(form.method))
	ui.Watch(a.addingRev.Get, func(_, _ int) {
		if want := addAccountTab(form.method); tabSig.Peek() != want {
			tabSig.Set(want)
		}
	})
	segmentedFull(tabSig, func(v int) {
		form.err = ""
		form.probeGen++
		form.remoteProbing = false
		if a.signIn.here == inSettings {
			a.signIn.err = ""
			bump(a.signInRev)
		}
		switch v {
		case 0:
			form.method = music.SignInMethodBuiltin
		case 1:
			form.method = music.SignInMethodWeb
		case 2:
			form.method = music.SignInMethodRemote
		}
		bump(a.addingRev)
	}, T("Apple ID"), T("Web"), T("Remote Wrapper"))
	ui.DynamicOn(tabSig.Get, func(tab int) {
		a.addAccountTabFields(p, form, tab, inSettings)
	})
	a.accountFormStatus(p, form)
}

func (a *app) accountFormStatus(p palette, form *addingAccount) {
	type statusKind int
	const (
		statusNone statusKind = iota
		statusNative
		statusProbing
		statusBusy
		statusErr
	)
	ui.DynamicOn(func() statusKind {
		a.addingRev.Get()
		a.settingsRev.Get()
		switch {
		case form.busy && form.method == music.SignInMethodBuiltin && a.nativeRuntime.Active:
			return statusNative
		case form.remoteProbing:
			return statusProbing
		case form.busy && form.method != music.SignInMethodBuiltin:
			return statusBusy
		case form.err != "":
			return statusErr
		default:
			return statusNone
		}
	}, func(kind statusKind) {
		switch kind {
		case statusNative:
			statusText := func() string {
				a.settingsRev.Get()
				switch a.nativeRuntime.Phase {
				case "downloading":
					if a.nativeRuntime.Total > 0 {
						return Tf("Downloading built-in wrapper component (%.1f / %.1f MB)…",
							float64(a.nativeRuntime.Done)/(1024*1024),
							float64(a.nativeRuntime.Total)/(1024*1024))
					}
				case "verifying":
					return T("Verifying built-in wrapper component…")
				case "unpacking":
					return T("Unpacking built-in wrapper component…")
				}
				return T("Downloading built-in wrapper component…")
			}
			fracFn := func() float64 {
				a.settingsRev.Get()
				if a.nativeRuntime.Phase == "downloading" && a.nativeRuntime.Total > 0 {
					return float64(a.nativeRuntime.Done) / float64(a.nativeRuntime.Total)
				}
				return -1.0
			}
			ui.Column().Key("native-runtime-progress").Style(s.Gap(6)).Children(func() {
				ui.Text(statusText).Style(s.FontSize(12), s.TextColor(p.muted))
				ui.ProgressBar(fracFn).Style(s.Height(5))
			})
		case statusProbing:
			ui.Text(T("Connecting to wrapper…")).Style(s.FontSize(12), s.TextColor(p.muted))
		case statusBusy:
			ui.Text(T("Signing in…")).Style(s.FontSize(12), s.TextColor(p.muted))
		case statusErr:
			ui.Text(func() string {
				a.addingRev.Get()
				return form.err
			}).Style(s.FontSize(12), s.TextColor(p.accent), s.LineHeight(1.4))
		}
	})
}

func (a *app) webSignInAction(p palette, inSettings bool) {
	a.webSignInActionWith(p, inSettings, func() { a.startWebSignIn(inSettings) })
}

func (a *app) webSignInActionWith(p palette, inSettings bool, start func()) {
	d := &a.signIn
	ui.Show(func() bool {
		a.signInRev.Get()
		return d.here == inSettings && d.waiting
	}, func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				a.signInRev.Get()
				if a.signInWin != nil {
					return T("Continue in the window that opened.")
				}
				return T("Waiting for you to finish signing in…")
			}).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			ui.Button(T("Cancel")).Key("cancel-web").Style(s.NoShrink(true)).OnClick(func() {
				a.cancelSignIn()
			})
		})
	}, func() {
		ui.PrimaryButton(T("Sign In on Apple's Page")).Key("web-sign-in").OnClick(func() {
			start()
		})
		ui.Show(func() bool {
			a.signInRev.Get()
			return d.here == inSettings && d.err != ""
		}, func() {
			ui.Text(func() string {
				a.signInRev.Get()
				return d.err
			}).Style(s.FontSize(12), s.TextColor(p.accent), s.LineHeight(1.4))
		})
	})
}

func (a *app) addAccountTabFields(p palette, form *addingAccount, tab int, inSettings bool) {
	trackSpace := !inSettings
	switch tab {
	case 0:
		ui.Text(T("Sign in with Apple ID, password and verification code in the app. Plays lossless.")).
			Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		ready := func() bool {
			a.addingRev.Get()
			return strings.TrimSpace(form.appleID.Get()) != "" && form.password.Get() != "" && (!form.needsCode || strings.TrimSpace(form.code.Get()) != "")
		}
		doSubmit := func() {
			if !form.busy && strings.TrimSpace(form.appleID.Peek()) != "" && form.password.Peek() != "" && (!form.needsCode || strings.TrimSpace(form.code.Peek()) != "") {
				a.addAccount(music.SignInMethodBuiltin, form.fields())
			}
		}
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
			a.settingsRev.Get()
			if form.busy {
				if a.nativeRuntime.Active {
					return T("Preparing…")
				}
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

	case 1:
		ui.Text(T("Sign in on Apple's page. Plays AAC.")).
			Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		a.webSignInAction(p, inSettings)
		ui.Box().Style(s.Height(1), s.Background(p.hairline))
		toggle := ui.ButtonBase().Key("toggle-token").Style(s.AlignSelf(s.Start), s.Padding(2, 0), s.Gap(6), s.Align(s.Center)).FocusRing(false).Label(T("Use a Media User Token"))
		toggle.Children(func() {
			ui.Text(T("Use a Media User Token")).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(p.accent))
		})
		toggle.OnClick(func() {
			form.showToken = !form.showToken
			form.err = ""
			bump(a.addingRev)
		})
		ui.Show(func() bool {
			a.addingRev.Get()
			return form.showToken || form.method == music.SignInMethodToken
		}, func() {
			ready := func() bool { return strings.TrimSpace(form.token.Get()) != "" }
			doSubmit := func() {
				if !form.busy && strings.TrimSpace(form.token.Peek()) != "" {
					a.addAccount(music.SignInMethodToken, form.fields())
				}
			}
			a.accountInput(p, "token", T("Media User Token"), form.token, true, false, trackSpace, doSubmit)
			ui.Text(T("For passkey or security key accounts: paste the media-user-token cookie from music.apple.com.")).
				Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
			ui.PrimaryButton(T("Add Account")).Key("submit").Disabled(func() bool {
				a.addingRev.Get()
				return form.busy || !ready()
			}).OnClick(doSubmit)
		})

	case 2:
		a.remoteWrapperStepFields(p, form, inSettings)
	}
}

func (a *app) remoteWrapperStepFields(p palette, form *addingAccount, inSettings bool) {
	trackSpace := !inSettings
	type remoteStepKey struct {
		connected bool
		url       string
		readyCnt  int
	}
	ui.DynamicOn(func() remoteStepKey {
		a.addingRev.Get()
		if !form.remoteConnected {
			return remoteStepKey{}
		}
		ready := 0
		for _, acct := range form.remoteAccounts {
			if acct.Ready {
				ready++
			}
		}
		return remoteStepKey{connected: true, url: form.remoteURL, readyCnt: ready}
	}, func(st remoteStepKey) {
		if !st.connected {
			ui.Text(T("Connect to a remote wrapper first to choose from its accounts, or sign in with your own account for lossless decryption.")).
				Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
			ready := func() bool { return strings.TrimSpace(form.wrapper.Get()) != "" }
			doConnect := func() {
				if !form.remoteProbing && !form.busy && strings.TrimSpace(form.wrapper.Peek()) != "" {
					a.probeRemoteWrapper()
				}
			}
			a.accountInput(p, "wrapper", T("Wrapper Address"), form.wrapper, false, false, trackSpace, doConnect)
			a.accountInput(p, "key", T("Wrapper Key (optional)"), form.key, true, false, trackSpace, doConnect)
			ui.PrimaryButton(func() string {
				a.addingRev.Get()
				if form.remoteProbing {
					return T("Connecting…")
				}
				return T("Connect")
			}).Key("connect").Disabled(func() bool {
				a.addingRev.Get()
				return form.remoteProbing || form.busy || !ready()
			}).OnClick(doConnect)
			return
		}

		wrapperURL := form.remoteURL
		if wrapperURL == "" {
			wrapperURL = strings.TrimRight(strings.TrimSpace(form.wrapper.Peek()), "/")
		}

		// Step 2 header: show connected address and let the user go back to edit it.
		ui.Row().Key("remote-connected-bar").Style(s.Padding(8, 12), s.Gap(10), s.Align(s.Center), s.Radius(8), s.Background(p.hover)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(T("Connected to Remote Wrapper")).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(p.muted))
				ui.Text(wrapperURL).Style(s.FontSize(12.5), s.SingleLine(true), s.TextColor(p.text))
			})
			ui.Button(T("Change")).Key("change-remote").Disabled(func() bool {
				a.addingRev.Get()
				return form.busy
			}).Style(s.NoShrink(true)).OnClick(func() {
				if a.signIn.here == inSettings && a.signIn.waiting {
					a.cancelSignIn()
				}
				form.probeGen++
				form.remoteConnected = false
				form.remoteAccounts = nil
				form.remoteSelected = nil
				form.remoteOwnAccount = false
				form.showToken = false
				form.token.Set("")
				form.err = ""
				bump(a.addingRev)
			})
		})

		readyIdx := make([]int, 0, len(form.remoteAccounts))
		for i, acct := range form.remoteAccounts {
			if acct.Ready {
				readyIdx = append(readyIdx, i)
			}
		}

		if len(readyIdx) > 0 {
			ui.Text(T("Select accounts to add from this wrapper:")).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Column().Key("remote-account-list").Style(s.Radius(10), s.BorderWidth(1), s.BorderColor(p.hairline), s.Overflow(s.Clip)).Children(func() {
				for pos, idx := range readyIdx {
					if pos > 0 {
						ui.Box().Style(s.Height(1), s.Background(p.hairline))
					}
					i := idx
					acct := form.remoteAccounts[i]
					label := remoteAccountLabel(acct)
					isChecked := func() bool {
						a.addingRev.Get()
						return form.remoteSelected[i]
					}
					row := ui.ButtonBase().Key("remote-acct:"+strconv.Itoa(i)).Style(
						s.AlignSelf(s.Stretch), s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Justify(s.Start),
						s.Background(s.Transparent), s.Hover(s.Background(p.hover)),
					).FocusRing(false).Label(label)
					row.Children(func() {
						ui.Show(isChecked, func() {
							ui.Box().Style(s.Width(16), s.Height(16), s.Radius(4), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(p.accent)).Children(func() {
								ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(s.RGB(255, 255, 255)))
							})
						}, func() {
							ui.Box().Style(s.Width(16), s.Height(16), s.Radius(4), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1.5), s.BorderColor(p.muted))
						})
						ui.Text(label).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						if acct.Region != "" {
							regionBadge(p, strings.ToUpper(acct.Region))
						}
					})
					row.OnClick(func() {
						if form.remoteSelected == nil {
							form.remoteSelected = map[int]bool{}
						}
						form.remoteSelected[i] = !form.remoteSelected[i]
						form.err = ""
						bump(a.addingRev)
					})
				}
			})

			selectedSelectors := func() []string {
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
				return selectors
			}
			ui.PrimaryButton(func() string {
				a.addingRev.Get()
				n := len(selectedSelectors())
				if n == 1 {
					return T("Add Account")
				}
				if n > 1 {
					return Tf("Add %d Accounts", n)
				}
				return T("Add Selected Accounts")
			}).Key("add-selected").Disabled(func() bool {
				a.addingRev.Get()
				return form.busy || len(selectedSelectors()) == 0
			}).OnClick(func() {
				a.addRemoteWrapperAccounts(wrapperURL, form.key.Peek(), selectedSelectors())
			})

			ui.Box().Style(s.Height(1), s.Background(p.hairline))
			toggle := ui.ButtonBase().Key("toggle-remote-own").Style(s.AlignSelf(s.Start), s.Padding(2, 0), s.Gap(6), s.Align(s.Center)).FocusRing(false).Label(T("Or use your own Apple account (decrypt only)"))
			toggle.Children(func() {
				ui.Text(T("Or use your own Apple account (decrypt only)")).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(p.accent))
			})
			toggle.OnClick(func() {
				form.remoteOwnAccount = !form.remoteOwnAccount
				form.err = ""
				bump(a.addingRev)
			})
			ui.Show(func() bool {
				a.addingRev.Get()
				return form.remoteOwnAccount
			}, func() {
				a.remoteDecryptOnlySignIn(p, form, inSettings, wrapperURL)
			})
			return
		}

		ui.Text(T("This wrapper provides no ready accounts. Sign in with your own Apple account and this wrapper will only decrypt lossless audio.")).
			Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		a.remoteDecryptOnlySignIn(p, form, inSettings, wrapperURL)
	})
}

func (a *app) remoteDecryptOnlySignIn(p palette, form *addingAccount, inSettings bool, wrapperURL string) {
	trackSpace := !inSettings
	a.webSignInActionWith(p, inSettings, func() {
		a.startRemoteWebSignIn(inSettings, wrapperURL, form.key.Peek())
	})
	ui.Box().Style(s.Height(1), s.Background(p.hairline))
	toggle := ui.ButtonBase().Key("toggle-remote-token").Style(s.AlignSelf(s.Start), s.Padding(2, 0), s.Gap(6), s.Align(s.Center)).FocusRing(false).Label(T("Use a Media User Token"))
	toggle.Children(func() {
		ui.Text(T("Use a Media User Token")).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(p.accent))
	})
	toggle.OnClick(func() {
		form.showToken = !form.showToken
		form.err = ""
		bump(a.addingRev)
	})
	ui.Show(func() bool {
		a.addingRev.Get()
		return form.showToken
	}, func() {
		ready := func() bool { return strings.TrimSpace(form.token.Get()) != "" }
		doSubmit := func() {
			if !form.busy && strings.TrimSpace(form.token.Peek()) != "" {
				fields := form.fields()
				fields.WrapperURL = wrapperURL
				a.addAccount(music.SignInMethodRemoteToken, fields)
			}
		}
		a.accountInput(p, "token", T("Media User Token"), form.token, true, false, trackSpace, doSubmit)
		ui.Text(T("For passkey or security key accounts: paste the media-user-token cookie from music.apple.com.")).
			Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		ui.PrimaryButton(T("Add Account")).Key("submit-remote-token").Disabled(func() bool {
			a.addingRev.Get()
			return form.busy || !ready()
		}).OnClick(doSubmit)
	})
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

func (a *app) editAccountFields(p palette, form *addingAccount) {
	type editKey struct {
		editing string
		method  string
	}
	ui.DynamicOn(func() editKey {
		a.addingRev.Get()
		return editKey{editing: form.editing, method: form.method}
	}, func(k editKey) {
		doSave := func() {
			if !form.busy && accountFormReadyPeek(form) {
				a.updateAccount(form.editing, form.fields())
			}
		}
		switch k.method {
		case music.SignInMethodWeb:
			ui.Text(T("The account signs in on Apple's page. It plays AAC.")).
				Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
			a.webSignInAction(p, true)
			return
		case music.SignInMethodToken:
			a.accountInput(p, "token", T("Media User Token"), form.token, true, false, false, doSave)
			ui.Text(T("For passkey or security key accounts: paste the media-user-token cookie from music.apple.com.")).
				Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		case music.SignInMethodRemote:
			a.accountInput(p, "wrapper", T("Wrapper Address"), form.wrapper, false, false, false, doSave)
			a.accountInput(p, "key", T("Wrapper Key (optional)"), form.key, true, false, false, doSave)
			a.accountInput(p, "selector", T("Account (optional, Apple ID or instance ID)"), form.selector, false, false, false, doSave)
			ui.Text(T("Leave Account empty to use the wrapper's only or first ready account.")).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		case music.SignInMethodRemoteToken:
			a.accountInput(p, "wrapper", T("Wrapper Address"), form.wrapper, false, false, false, doSave)
			a.accountInput(p, "key", T("Wrapper Key (optional)"), form.key, true, false, false, doSave)
			a.accountInput(p, "token", T("Media User Token"), form.token, true, false, false, doSave)
			ui.Text(T("The token is the account. The wrapper only decrypts lossless audio.")).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		case music.SignInMethodBuiltin:
			ui.Text(T("An Apple ID account signs in inside the app and has nothing to edit.")).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
			return
		}
		ui.PrimaryButton(T("Save")).Key("submit").Disabled(func() bool {
			a.addingRev.Get()
			return form.busy || !accountFormReady(form)
		}).OnClick(doSave)
	})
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
	switch form.method {
	case music.SignInMethodToken:
		return strings.TrimSpace(form.token.Get()) != ""
	case music.SignInMethodRemote:
		return strings.TrimSpace(form.wrapper.Get()) != ""
	case music.SignInMethodRemoteToken:
		return strings.TrimSpace(form.token.Get()) != "" && strings.TrimSpace(form.wrapper.Get()) != ""
	case music.SignInMethodBuiltin:
		return strings.TrimSpace(form.appleID.Get()) != "" && form.password.Get() != "" && (!form.needsCode || strings.TrimSpace(form.code.Get()) != "")
	}
	return false
}

func accountFormReadyPeek(form *addingAccount) bool {
	switch form.method {
	case music.SignInMethodToken:
		return strings.TrimSpace(form.token.Peek()) != ""
	case music.SignInMethodRemote:
		return strings.TrimSpace(form.wrapper.Peek()) != ""
	case music.SignInMethodRemoteToken:
		return strings.TrimSpace(form.token.Peek()) != "" && strings.TrimSpace(form.wrapper.Peek()) != ""
	case music.SignInMethodBuiltin:
		return strings.TrimSpace(form.appleID.Peek()) != "" && form.password.Peek() != "" && (!form.needsCode || strings.TrimSpace(form.code.Peek()) != "")
	}
	return false
}
