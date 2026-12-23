package app

import (
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// openSettings shows the settings window, opening it the first time.
func (a *app) openSettings() {
	if a.win == nil {
		return // no app to show a window in, as in tests
	}
	a.findOutputs()
	if a.settingsWin != nil {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		a.measureCache()
		return
	}
	a.measureCache()
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     T("Settings"),
		Width:     780,
		Height:    640,
		MinWidth:  640,
		MinHeight: 420,
		// Its sidebar reaches up under the window buttons, as the main window's does.
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       buttonsHeight,
		TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
		// A new key: the size kept for the old, narrower window doesn't fit this.
		StateKey:        "settings-pages",
		DisableMaximize: true,
		DisableMinimize: true,
		// The app's menu has nothing for this window: on Linux and
		// Windows it stays out of sight until Alt shows it.
		AutoHideMenuBar: true,
		BackgroundColor: "light-dark(#f4f4f6, #1c1c1f)",
		Content:         ui.View(a.settingsView),
	})
	a.settingsWin.OnClosed(func() {
		a.settingsWin = nil
		if a.settingsPage.Peek() == "add-account" && (a.signIn.open == nil || !a.signIn.open.Peek()) {
			a.cancelPendingLogin()
			a.adding.reset("", "")
			bump(a.addingRev)
		}
		// Its sign-in dialog goes with it; a sign-in on its way still counts.
		if a.signIn.here {
			a.signIn.open.Set(false)
			bump(a.signInRev)
		}
		a.syncDock()
	})
	a.syncDock()
}

// openAccountSettings shows the page of the settings where the listener signs
// in, which is where Apple Music's errors ask to be taken.
func (a *app) openAccountSettings() {
	a.settingsPage.Set("account")
	a.settingsQuery.Set("")
	a.openSettings()
}

// changed applies the settings everywhere and keeps them.
func (a *app) changed() {
	a.settings.save()
	a.settings.applyAppearance()
	if a.notch != nil {
		a.notch.setEnabled(a.settings.Notch)
	}
	a.bumpSettings()
	a.redraw()
}

// systemLanguages are the languages the system prefers; tests replace it.
var systemLanguages = func() []string { return mygo.App.PreferredLanguages() }

// setLanguage speaks another language from now on: the views say it as they
// redraw; the menus, and what the source wrote out in it, are made anew.
func (a *app) setLanguage(code string) {
	a.settings.Language = code
	lang := i18n.Resolve(code, systemLanguages())
	i18n.SetLanguage(lang)
	a.langSig.Set(lang)
	a.changed()
	if a.win != nil {
		a.setMenu()
		a.refreshTray()
	}
	if a.settingsWin != nil {
		a.settingsWin.SetTitle(T("Settings"))
	}
	// The source's pages are in the language they were asked in.
	a.libraryChanged()
}

// choice is a select of labels, to translate, calling onChange with the chosen index.
func (a *app) choice(key, label string, labels []string, atFn func() int, onChange func(int)) {
	names := make([]string, len(labels))
	for i, l := range labels {
		names[i] = T(l)
	}
	resolve := func() string {
		idx := max(0, min(atFn(), len(names)-1))
		return names[idx]
	}
	chosen := ui.NewSignal(ui.Untrack(resolve))
	ui.Watch(a.settingsRev.Get, func(_, _ int) {
		if v := resolve(); chosen.Peek() != v {
			chosen.Set(v)
		}
	})
	ui.Select(chosen, names).Key(key).Label(label).Style(style.Width(170)).OnChange(func() {
		cur := chosen.Peek()
		for i, n := range names {
			if n == cur {
				onChange(i)
				return
			}
		}
	})
}

func (a *app) switchSetting(key, label string, curFn func() bool, disabledFn func() bool, onChange func(bool)) {
	sig := ui.NewSignal(ui.Untrack(curFn))
	ui.Watch(a.settingsRev.Get, func(_, _ int) {
		if v := curFn(); sig.Peek() != v {
			sig.Set(v)
		}
	})
	sw := ui.Switch(sig, "").Key(key).Label(label)
	if disabledFn != nil {
		sw.Disabled(func() bool {
			a.settingsRev.Get()
			return disabledFn()
		})
	}
	sw.OnChange(func() {
		onChange(sig.Peek())
	})
}

// settingsRowDesc renders a settings row whose description updates reactively
// without rebuilding the row or its control.
func settingsRowDesc(p palette, label string, descFn func() string, control func()) {
	ui.Row().Style(style.Padding(12, 16), style.Gap(16), style.Align(style.Center), style.MinHeight(48)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500))
			whatFn := func() string {
				what, _, _ := strings.Cut(descFn(), "\n")
				return what
			}
			waitsFn := func() string {
				_, waits, _ := strings.Cut(descFn(), "\n")
				return waits
			}
			ui.Show(func() bool { return whatFn() != "" }, func() {
				ui.Text(whatFn).Style(style.FontSize(12), style.TextColor(p.muted), style.LineHeight(1.4))
			})
			ui.Show(func() bool { return waitsFn() != "" }, func() {
				ui.Text(waitsFn).Style(style.FontSize(12), style.TextColor(p.accent), style.LineHeight(1.4), style.Margin(2, 0, 0, 0))
			})
		})
		control()
	})
}

// settingsRow is a setting of the settings window: what it is, what it means,
// and its control. It shows if a search finds it.
type settingsRow func(label, desc string, control func())

// settingsBlock is anything else in the settings, which a search finds by text.
type settingsBlock func(text string, draw func())

// settingsGroup is a card of a page of the settings, under a small title if it
// has one. Its build only says what it has through row and block, for a
// search to go through them without drawing.
type settingsGroup struct {
	title string
	build func(row settingsRow, block settingsBlock)
}

// settingsPage is a page of the settings, a column of groups.
type settingsPage struct {
	id, title string
	icon      *ui.SVG
	groups    []settingsGroup
	hidden    bool
	dynamic   bool // rebuild groups on accountRev/addingRev/signInRev inside the retained scroll view
}

// settingsMatch reports whether a search, lower case, finds any of the texts.
func settingsMatch(query string, texts ...string) bool {
	for _, t := range texts {
		if strings.Contains(strings.ToLower(t), query) {
			return true
		}
	}
	return false
}

func (a *app) settingsView() {
	a.initSignals()
	ui.DynamicOn(a.langSig.Get, func(_ string) {
		a.settingsViewContent()
	})
}

func (a *app) settingsViewContent() {
	c := ui.Current()
	a.initSignals()
	p := appPalette
	a.settingsBars.bindWindow()
	c.Root().Style(style.Background(p.bg))
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if a.settingsWin != nil {
			a.settingsWin.Close()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if a.settingsSearchBox != nil && a.settingsSearchBox.Valid() {
			a.settingsSearchBox.Focus()
		}
	})

	sz := c.Size()
	headerHover := ui.NewSignal(false)
	edgeOp := ui.AnimateTo(func() float32 {
		if a.settingsUnderTop.Get() || headerHover.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 150 * time.Millisecond})

	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		tb := c.TitleBar()
		// Under the window buttons where they sit over the sidebar. Where nothing
		// takes the press, it moves the window, as the title bar it reaches into would.
		ui.Column().Style(
			style.Width(settingsSidebarWidth), style.NoShrink(true), style.Gap(2), style.Background(p.sidebar),
			style.Padding(func() style.Edges {
				top := float32(14)
				if tb.Get().Left > 0 {
					top = topBarHeightFor(tb) + 4
				}
				return style.Pad(top, 12, 14, 12)
			}),
		).DragWindow().Children(func() {
			a.settingsSearch(p)
			navPages := a.settingsPages(p)
			firstID := navPages[0].id
			for _, pg := range navPages {
				if !pg.hidden {
					a.settingsNavItem(p, pg, firstID)
				}
			}
		})
		ui.Box().Style(style.Width(1), style.NoShrink(true), style.Background(p.hairline))
		// The page's title is in the header, the strip the window buttons leave. What
		// scrolls goes under a hard edge there, showing only once there's something under it.
		ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			type settingsViewKey struct {
				page       string
				query      string
				accountRev int
			}
			// Keep the ScrollView and controls mounted across settingsRev
			// bumps so toggle switches and segmented capsules animate smoothly
			// and the scroll position does not jump back to the top.
			ui.DynamicOn(func() settingsViewKey {
				q := strings.ToLower(strings.TrimSpace(a.settingsQuery.Get()))
				accRev := 0
				if q != "" {
					accRev = a.accountRev.Get()
				}
				return settingsViewKey{
					page:       a.settingsPage.Get(),
					query:      q,
					accountRev: accRev,
				}
			}, func(vk settingsViewKey) {
				pages := a.settingsPages(p)
				current := pages[0]
				for _, pg := range pages {
					if pg.id == vk.page {
						current = pg
					}
				}
				query := vk.query
				scrollState := ui.NewScrollState()
				scroll := ui.ScrollView().Key(current.id+"\x00"+query).TrackScroll(scrollState).Style(
					style.Width(style.Fill), style.Height(style.Fill), style.Gap(8),
					style.Padding(func() style.Edges {
						return style.Pad(max(24, topBarHeightFor(tb)+6), 28, 32, 28)
					}),
				)
				ui.Watch(scrollState.Y, func(y, _ float32) {
					under := y > 0.5
					if a.settingsUnderTop.Peek() != under {
						a.settingsUnderTop.Set(under)
					}
				})
				a.settingsBars.attach(scroll, "settings", scrollState, func() any {
					s := sz.Get()
					return [3]any{current.id, query, [2]float32{s.Width, s.Height}}
				})
				renderPage := func(pg settingsPage, q string) {
					if !pg.dynamic {
						a.settingsPageView(p, pg, q)
						return
					}
					pgID := pg.id
					ui.Dynamic(func() {
						a.accountRev.Get()
						a.addingRev.Get()
						a.signInRev.Get()
						for _, fresh := range a.settingsPages(p) {
							if fresh.id == pgID {
								a.settingsPageView(p, fresh, q)
								return
							}
						}
					})
				}
				scroll.Children(func() {
					if query == "" {
						renderPage(current, "")
						return
					}
					found := false
					for _, pg := range pages {
						if !pg.hidden && settingsFinds(pg, query) {
							found = true
							renderPage(pg, query)
						}
					}
					if !found {
						ui.Text(T("No settings found")).Style(style.FontSize(13.5), style.TextColor(p.muted), style.Margin(8, 4, 0, 4))
					}
				})
			})
			ui.Box().Key("top-edge").Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0),
				style.Height(func() float32 { return topBarHeightFor(tb) }),
				ui.LiveOpacity(edgeOp),
			).DragWindow().Material(glass.ScrollEdge{Hard: true, Background: p.bg})
			// The + keeps clear of the window buttons where they sit at the
			// right (Linux, Windows).
			header := ui.Row().Key("header").Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0),
				style.Height(func() float32 { return topBarHeightFor(tb) }),
				style.Padding(func() style.Edges {
					return style.Pad(0, max(32, tb.Get().Right+12), 0, 32)
				}),
				style.Align(style.Center),
			).DragWindow().OnHover(headerHover.Set)
			header.Children(func() {
				ui.Text(func() string {
					if strings.TrimSpace(a.settingsQuery.Get()) != "" {
						return T("Search Results")
					}
					curID := a.settingsPage.Get()
					for _, pg := range a.settingsPages(p) {
						if pg.id == curID {
							return pg.title
						}
					}
					return T("General")
				}).Style(style.FontSize(15), style.FontWeight(700), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
		})
	})
}

// settingsSidebarWidth is the width of the list of the settings' pages.
const settingsSidebarWidth = 200

// settingsSearch is the field that finds settings across all the pages.
func (a *app) settingsSearch(p palette) {
	focused := ui.NewSignal(false)
	field := ui.Row().Style(
		style.Height(30), style.Radius(8), style.Align(style.Stretch), style.Margin(0, 0, 10, 0),
		style.Dynamic(func() style.Attr {
			if focused.Get() {
				return style.Of(
					style.Background(p.bg),
					style.Shadow(style.BoxShadow{Spread: 3, Color: accentRingColor}),
					style.BorderWidth(1), style.BorderColor(p.accent),
				)
			}
			return style.Of(style.Background(p.hover), style.BorderWidth(1), style.BorderColor(p.hairline))
		}),
	)
	field.Children(func() {
		// The input fills the field, under its icon, so a click anywhere on
		// the field focuses it.
		in := ui.TextInputBase(a.settingsQuery).Placeholder(T("Search"))
		a.settingsSearchBox = in
		in.Key("search").Style(style.Grow(1), style.MinWidth(0), style.PaddingStart(29), style.PaddingEnd(9), style.FontSize(13)).
			Label(T("Search Settings")).OnFocus(focused.Set)
		ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(9), style.Top(7.5)).IgnoreInput(true)
	})
}

// settingsNavItem opens a page of the settings, leaving a search.
func (a *app) settingsNavItem(p palette, pg settingsPage, firstID string) {
	id := pg.id
	hovered := ui.NewSignal(false)
	selected := func() bool {
		if strings.TrimSpace(a.settingsQuery.Get()) != "" {
			return false
		}
		cur := a.settingsPage.Get()
		if cur == "" {
			cur = firstID
		}
		return cur == id
	}
	b := ui.ButtonBase().Key(id).Style(
		style.Height(32), style.Padding(0, 9, 0, 9), style.Gap(9), style.Radius(8),
		style.Align(style.Center), style.Justify(style.Start),
		style.Background(func() style.Color {
			if selected() {
				return p.press
			}
			if hovered.Get() {
				return p.hover
			}
			return style.Transparent
		}),
	).FocusRing(false).Label(pg.title).OnHover(hovered.Set)
	b.Children(func() {
		ui.Icon(pg.icon).Style(style.Width(15), style.Height(15), style.TextColor(func() style.Color {
			if selected() {
				return p.accent
			}
			return p.muted
		}))
		ui.Text(pg.title).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
	b.OnClick(func() {
		a.settingsPage.Set(id)
		a.settingsQuery.Set("")
	})
}

// settingsFinds reports whether a search finds anything in a page: all of it,
// if it's what the page is called.
func settingsFinds(pg settingsPage, query string) bool {
	if settingsMatch(query, pg.title) {
		return true
	}
	for _, g := range pg.groups {
		if groupFinds(g, query) {
			return true
		}
	}
	return false
}

// groupFinds reports whether a search finds anything in a group: all of it, if
// it's what the group is called.
func groupFinds(g settingsGroup, query string) bool {
	if settingsMatch(query, g.title) {
		return true
	}
	found := false
	g.build(func(label, desc string, _ func()) {
		found = found || settingsMatch(query, label, desc)
	}, func(text string, _ func()) {
		found = found || settingsMatch(query, text)
	})
	return found
}

// settingsPageView draws the groups of a page, or of what a search finds in
// it: those it finds, and the rows of them it finds. Each is under its title,
// which a search says with the page's.
func (a *app) settingsPageView(p palette, pg settingsPage, query string) {
	shown := false
	for i, g := range pg.groups {
		whole := query == "" || settingsMatch(query, pg.title, g.title)
		if !whole && !groupFinds(g, query) {
			continue
		}
		title := g.title
		if query != "" {
			title = pg.title
			if g.title != "" {
				title += " › " + g.title
			}
		}
		// What follows another group is set apart from it.
		apart := float32(0)
		if shown {
			apart = 12
		}
		shown = true
		if title != "" {
			ui.Text(title).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.muted), style.Margin(apart+2, 4, 0, 4))
			apart = 0
		}
		ui.Column().Key(pg.id+"\x00"+strconv.Itoa(i)).Style(style.Margin(apart, 0, 0, 0), style.Radius(12), style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline)).Dividers(style.Rule{Width: 1, Color: p.hairline}).Children(func() {
			g.build(func(label, desc string, control func()) {
				if !whole && !settingsMatch(query, label, desc) {
					return
				}
				ui.Row().Style(style.Padding(12, 16), style.Gap(16), style.Align(style.Center), style.MinHeight(48)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500))
						// A second paragraph is what the setting waits on, said
						// in the accent for it not to read as more of the first.
						what, waits, _ := strings.Cut(desc, "\n")
						if what != "" {
							ui.Text(what).Style(style.FontSize(12), style.TextColor(p.muted), style.LineHeight(1.4))
						}
						if waits != "" {
							ui.Text(waits).Style(style.FontSize(12), style.TextColor(p.accent), style.LineHeight(1.4), style.Margin(2, 0, 0, 0))
						}
					})
					control()
				})
			}, func(text string, draw func()) {
				if whole || settingsMatch(query, text) {
					draw()
				}
			})
		})
	}
}

// settingsPages are the pages of the settings, in the order Apple Music has
// them, with the groups that apply here.
func (a *app) settingsPages(p palette) []settingsPage {
	s := &a.settings

	general := settingsPage{id: "general", title: T("General"), icon: iconSettings}
	general.groups = append(general.groups, settingsGroup{"", func(row settingsRow, block settingsBlock) {
		row(T("Language"), "", func() {
			follow := T("Follow System")
			names := []string{follow}
			for _, l := range i18n.Languages {
				names = append(names, l.Name)
			}
			resolve := func() string {
				for _, l := range i18n.Languages {
					if l.Code == s.Language {
						return l.Name
					}
				}
				return follow
			}
			sig := ui.NewSignal(resolve())
			ui.Watch(a.settingsRev.Get, func(_, _ int) {
				if v := resolve(); sig.Peek() != v {
					sig.Set(v)
				}
			})
			ui.Select(sig, names).Key("language").Label(T("Language")).Style(style.Width(170)).OnChange(func() {
				cur := sig.Peek()
				code := i18n.System
				for _, l := range i18n.Languages {
					if l.Name == cur {
						code = l.Code
					}
				}
				a.setLanguage(code)
			})
		})
		row(T("Appearance"), "", func() {
			modes := []string{"system", "light", "dark"}
			resolve := func() int {
				for k, m := range modes {
					if m == s.Appearance {
						return k
					}
				}
				return 0
			}
			sig := ui.NewSignal(resolve())
			ui.Watch(a.settingsRev.Get, func(_, _ int) {
				if v := resolve(); sig.Peek() != v {
					sig.Set(v)
				}
			})
			segmented(sig, func(v int) {
				s.Appearance = modes[v]
				a.changed()
			}, T("System"), T("Light"), T("Dark"))
		})
		// Only on macOS: elsewhere the icon is always in the notification
		// area.
		if runtime.GOOS == "darwin" {
			row(T("App Icon"), T("Shown in the menu bar, it opens the window again after you close it"), func() {
				labels := make([]string, len(appIcons))
				for i, ic := range appIcons {
					labels[i] = ic.label
				}
				a.choice("app-icon", T("App Icon"), labels, func() int {
					for i, ic := range appIcons {
						if ic.id == s.AppIcon {
							return i
						}
					}
					return 0
				}, func(i int) {
					s.AppIcon = appIcons[i].id
					a.changed()
					a.changeAppIcon()
				})
			})
		}
	}}, settingsGroup{"", func(row settingsRow, block settingsBlock) {
		row(T("Use Listening History"), T("Songs you play here show in Recently Played and count toward Apple Music Replay and recommendations, as in Apple's own apps"), func() {
			lib := a.library
			// The source reads "off" for it: here it's a switch.
			a.switchSetting("history", T("Use Listening History"), func() bool {
				return !strings.EqualFold(strings.TrimSpace(lib.src.Setting(historySetting)), "off")
			}, nil, func(v bool) {
				value := ""
				if !v {
					value = "off"
				}
				a.keepSetting(historySetting, value)
			})
		})
		row(T("Animated Art"), T("Album, playlist and artist artwork that Apple Music has in motion plays on its own, without sound"), func() {
			a.switchSetting("animated-art", T("Animated Art"), func() bool { return s.AnimatedArt }, nil, func(v bool) {
				s.AnimatedArt = v
				a.changed()
				if !s.AnimatedArt {
					a.motion.stop()
				}
			})
		})
	}})
	// Only on macOS, the one with a notch player.
	if a.notch != nil {
		general.groups = append(general.groups, settingsGroup{T("Notch Player"), func(row settingsRow, block settingsBlock) {
			row(T("Show the Notch Player"), T("A small player at the notch on top of the screen, which opens as the pointer rests on it"), func() {
				a.switchSetting("notch", T("Show the Notch Player"), func() bool { return s.Notch }, nil, func(v bool) {
					s.Notch = v
					a.changed()
				})
			})
			row(T("Show Activity While Playing"), T("The cover and levels beside the notch, which can cover menu bar icons there"), func() {
				a.switchSetting("activity", T("Show Activity While Playing"), func() bool { return s.NotchActivity }, func() bool { return !s.Notch }, func(v bool) {
					s.NotchActivity = v
					a.changed()
				})
			})
			row(T("Keep It Showing Without a Notch"), T("When off, move the pointer to the top center of the screen to bring it up, without covering the menu bar"), func() {
				a.switchSetting("virtual", T("Keep It Showing Without a Notch"), func() bool { return s.NotchVirtual }, func() bool { return !s.Notch }, func(v bool) {
					s.NotchVirtual = v
					a.changed()
				})
			})
		}})
	}
	if a.updates {
		general.groups = append(general.groups, settingsGroup{T("Software Update"), func(row settingsRow, block settingsBlock) {
			if a.isReadOnlyUpdates() {
				roDesc := func() string {
					a.settingsRev.Get()
					switch {
					case a.updateCheck.checking:
						return T("Checking for updates…")
					case a.updateCheck.available != "":
						return Tf("Version %s is available. Download the new version from GitHub Releases.", a.updateCheck.available)
					case a.updateCheck.checked:
						return T("You're up to date.")
					default:
						return T("Installed by a package manager. Check GitHub Releases for new versions.")
					}
				}
				label := Tf("Current Version %s", appVersion())
				block(label+" "+ui.Untrack(roDesc), func() {
					settingsRowDesc(p, label, roDesc, func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Show(func() bool {
								a.settingsRev.Get()
								return a.updateCheck.available != ""
							}, func() {
								ui.Button(T("Open Releases Page")).Key("open-releases").OnClick(func() {
									openReleaseURL(a, safeReleaseURL(a.updateCheck.url, a.updateCheck.available))
								})
							})
							ui.Button(T("Check for Updates")).Key("check-updates").Disabled(func() bool {
								a.settingsRev.Get()
								return a.updateCheck.checking
							}).OnClick(func() {
								a.checkForUpdates()
							})
						})
					})
				})
				return
			}
			autoDesc := func() string {
				a.settingsRev.Get()
				if t := lastUpdateCheck(); !t.IsZero() {
					return Tf("Check for a new version once a day. Last checked: %s", i18n.Ago(t, time.Now()))
				}
				return T("Check for a new version once a day")
			}
			block(T("Check for Updates Automatically")+" "+ui.Untrack(autoDesc), func() {
				settingsRowDesc(p, T("Check for Updates Automatically"), autoDesc, func() {
					a.switchSetting("update-checks", T("Check for Updates Automatically"), updateChecks, nil, func(v bool) {
						setUpdateChecks(v)
						a.bumpSettings()
					})
				})
			})
			row(T("Download and Install Automatically"), T("Download new versions in the background, to take effect the next time the app opens"), func() {
				a.switchSetting("update-downloads", T("Download and Install Automatically"), updateDownloads, func() bool { return !updateChecks() }, func(v bool) {
					setUpdateDownloads(v)
					a.bumpSettings()
				})
			})
			row(Tf("Current Version %s", appVersion()), "", func() {
				ui.Button(T("Check for Updates")).Key("check-updates").OnClick(func() {
					a.checkForUpdates()
				})
			})
		}})
	}

	account := settingsPage{id: "account", title: T("Account"), icon: iconUser, groups: a.accountGroups(p), dynamic: true}

	playback := settingsPage{id: "playback", title: T("Playback"), icon: iconVolume}
	playback.groups = append(playback.groups, settingsGroup{T("Audio Quality"), func(row settingsRow, block settingsBlock) {
		noWrapper := func() bool {
			if src, ok := a.library.src.(interface{ HasWrapper() bool }); ok {
				return !src.HasWrapper()
			}
			return strings.TrimSpace(a.library.src.Setting("wrapper")) == ""
		}
		streamDesc := func() string {
			a.settingsRev.Get()
			a.accountRev.Get()
			desc := T("AAC, 256 kbps. From the next song on")
			switch s.level() {
			case "efficient":
				desc = T("HE-AAC, 64 kbps. From the next song on")
			case "lossless":
				desc = T("ALAC, up to 24-bit/48 kHz. From the next song on")
			case "hires":
				desc = T("ALAC, up to 24-bit/192 kHz. From the next song on")
			}
			if s.level() != "high" && noWrapper() && !s.requiresQuality() {
				desc += "\n" + T("High Efficiency, Lossless and Hi-Res Lossless require signing in with Apple ID in Account settings, or songs play in High Quality.")
			}
			return desc
		}
		block(T("Streaming")+" "+ui.Untrack(streamDesc), func() {
			settingsRowDesc(p, T("Streaming"), streamDesc, func() {
				labels := make([]string, len(qualityLevels))
				for i, q := range qualityLevels {
					labels[i] = q.label
				}
				a.choice("quality", T("Streaming"), labels, func() int {
					for i, q := range qualityLevels {
						if q.level == s.level() {
							return i
						}
					}
					return 0
				}, func(i int) {
					s.Quality = qualityLevels[i].level
					a.pl.QualityChanged()
					a.changed()
				})
			})
		})
		a.qualityPreference(p, block)
		atmosDescFn := func() string {
			a.settingsRev.Get()
			a.accountRev.Get()
			atmosDesc := T("Songs with a Dolby Atmos version play as Streaming is set.")
			switch s.atmos() {
			case music.AtmosHeadphones:
				atmosDesc = T("Songs with a Dolby Atmos version play as Apple renders it for headphones: heard in space only through headphones, and not following your head.")
			case music.AtmosSpeakers:
				atmosDesc = T("Songs with a Dolby Atmos version play as Dolby mixes it down to stereo, for speakers.")
			}
			if s.atmos() != music.AtmosOff {
				atmosDesc = Tf("%s These versions are AAC, 256 kbps, so those songs no longer play lossless.", atmosDesc)
				if noWrapper() {
					atmosDesc += "\n" + T("Dolby Atmos requires signing in with Apple ID in Account settings, or songs play as Streaming is set.")
				}
			}
			return atmosDesc
		}
		block(T("Dolby Atmos")+" "+ui.Untrack(atmosDescFn), func() {
			settingsRowDesc(p, T("Dolby Atmos"), atmosDescFn, func() {
				labels := make([]string, len(atmosModes))
				for i, m := range atmosModes {
					labels[i] = m.label
				}
				a.choice("atmos", T("Dolby Atmos"), labels, func() int {
					for i, m := range atmosModes {
						if m.mode == s.atmos() || (m.mode == "off" && s.atmos() == music.AtmosOff) {
							return i
						}
					}
					return 0
				}, func(i int) {
					s.Atmos = atmosModes[i].mode
					a.pl.QualityChanged()
					a.changed()
				})
			})
		})
	}}, settingsGroup{T("Audio Output"), func(row settingsRow, block settingsBlock) {
		a.audioChoices(p, row, block)
		row(T("Sound Check"), T("Plays every song at the same volume"), func() {
			a.switchSetting("normalize", T("Sound Check"), func() bool { return s.Normalize }, nil, func(v bool) {
				s.Normalize = v
				a.pl.SetVolume(a.volume.Peek())
				a.changed()
			})
		})
		if setsDeviceRate {
			row(T("Match Sample Rate"), T("Sets this Mac's audio output to each song's sample rate, where it can, so Hi-Res Lossless isn't converted. Other apps' sound may stop for a moment as it changes."), func() {
				a.switchSetting("match-rate", T("Match Sample Rate"), func() bool { return s.MatchSampleRate }, nil, func(v bool) {
					s.MatchSampleRate = v
					matchDevice(s.MatchSampleRate)
					a.changed()
				})
			})
		}
	}})

	playback.groups = append(playback.groups, settingsGroup{T("Lyrics"), func(row settingsRow, block settingsBlock) {
		row(T("Translation and Pronunciation"), T("What shows under each line of the lyrics. A song without the one you chose shows neither."), func() {
			labels := make([]string, len(lyricsExtras))
			for i, e := range lyricsExtras {
				labels[i] = e.label
			}
			a.choice("lyrics-extra", T("Translation and Pronunciation"), labels, func() int {
				for i, e := range lyricsExtras {
					if e.id == s.lyricsExtra() {
						return i
					}
				}
				return 0
			}, func(i int) {
				s.LyricsExtra = lyricsExtras[i].id
				a.changed()
			})
		})
		row(T("Lyric Text Size"), T("Scales synced and static lyrics in Now Playing"), func() {
			labels := make([]string, len(lyricSizes))
			for i, sz := range lyricSizes {
				labels[i] = sz.label
			}
			a.choice("lyric-size", T("Lyric Text Size"), labels, func() int {
				cur := s.lyricSizePercent()
				for i, sz := range lyricSizes {
					if sz.pct == cur {
						return i
					}
				}
				return 1
			}, func(i int) {
				s.LyricSize = lyricSizes[i].pct
				a.changed()
			})
		})
	}})

	advanced := settingsPage{id: "advanced", title: T("Advanced"), icon: iconFlask}
	advanced.groups = append(advanced.groups, settingsGroup{T("Cache"), func(row settingsRow, block settingsBlock) {
		cacheDescFn := func() string {
			a.settingsRev.Get()
			return Tf("Songs you've played are kept on this computer to play again at once. %s", a.cacheUsage())
		}
		block(T("Song Cache")+" "+ui.Untrack(cacheDescFn), func() {
			settingsRowDesc(p, T("Song Cache"), cacheDescFn, func() {
				labels := make([]string, len(cacheLimits))
				for i, l := range cacheLimits {
					labels[i] = l.label
				}
				a.choice("cache", T("Song Cache"), labels, func() int {
					for i, l := range cacheLimits {
						if l.mb == s.CacheMB {
							return i
						}
					}
					return 2
				}, func(i int) {
					s.CacheMB = cacheLimits[i].mb
					a.changed()
					a.applyCacheLimit()
				})
			})
		})
		row(T("Clear the Cache"), T("Delete all the songs kept here"), func() {
			ui.Button(T("Clear")).Key("clear-cache").Disabled(func() bool {
				a.settingsRev.Get()
				return a.cacheUsed <= 0
			}).OnClick(func() {
				a.clearCache()
			})
		})
	}}, settingsGroup{T("OpenTelemetry"), func(row settingsRow, block settingsBlock) {
		a.typedSetting(p, block, "telemetry-endpoint", T("OTLP Endpoint"), T("Each song you play is sent to this OpenTelemetry collector as it starts, pauses, ends or jumps, as log events over OTLP/HTTP, such as http://127.0.0.1:4318. Empty sends nothing."), false,
			func() string { return a.settings.TelemetryEndpoint }, func(v string) { a.keepTelemetry(v, a.settings.TelemetryHeaders) })
		a.typedSetting(p, block, "telemetry-headers", T("OTLP Headers"), T("Headers sent with each request, as key=value separated by commas, such as Authorization=Bearer and your token."), true,
			func() string { return a.settings.TelemetryHeaders }, func(v string) { a.keepTelemetry(a.settings.TelemetryEndpoint, v) })
	}}, settingsGroup{T("Experimental Features"), func(row settingsRow, block settingsBlock) {
		row(T("Smoke on the Progress Bar"), T("The progress bar turns into a light trailing smoke, moving with the music. Uses a little more power."), func() {
			a.switchSetting("smoke", T("Smoke on the Progress Bar"), func() bool { return s.Smoke }, nil, func(v bool) {
				s.Smoke = v
				a.changed()
			})
		})
		row(T("Fog Backdrop"), T("Now Playing's backdrop turns into fog in the cover's colors, rising with the bass. Still being polished; uses a little more power."), func() {
			a.switchSetting("fog", T("Fog Backdrop"), func() bool { return s.Fog }, nil, func(v bool) {
				s.Fog = v
				a.changed()
			})
		})
		row(T("Grow From the Cover"), T("Now Playing opens out of the cover in the player bar and shrinks back into it, rather than sliding up from the bottom"), func() {
			a.switchSetting("grow-from-cover", T("Grow From the Cover"), func() bool { return s.GrowFromCover }, nil, func(v bool) {
				s.GrowFromCover = v
				a.changed()
			})
		})
	}})

	add := settingsPage{id: "add-account", title: T("Add Account"), icon: iconPlus, hidden: true, groups: a.accountFormGroups(p)}
	devices := settingsPage{id: "devices", title: T("Authorized Devices"), icon: iconUser, hidden: true, groups: a.deviceSlotsGroups(p), dynamic: true}
	return []settingsPage{general, account, playback, advanced, add, devices}
}
