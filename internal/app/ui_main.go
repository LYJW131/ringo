package app

import (
	"errors"
	"log"
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

const sidebarWidth = 232

func (a *app) view() {
	a.initSignals()
	ui.DynamicOn(a.langSig.Get, func(_ string) {
		a.viewContent()
	})
}

func (a *app) viewContent() {
	c := ui.Current()
	a.initSignals()
	a.uiCtx.Store(c)
	a.pal = appPalette
	a.bars.bindWindow()

	// Follow window active state to freshen playlists when returning to the front.
	active := c.WindowActive()
	ui.Watch(active.Get, func(on, prev bool) {
		if on && a.wasBehind {
			a.freshen()
		}
		a.wasBehind = !on
	})

	// Follow window occlusion/hidden state so spectrum capture and the 1s
	// playback clock pause even when the window is covered by another app or
	// on another Space rather than explicitly hidden.
	hidden := c.WindowHidden()
	ui.Watch(hidden.Get, func(isHidden, _ bool) {
		a.mainHidden = isHidden
		a.syncMainVisibility()
	})

	// Keep root transparent while vibrancy is active, reverting if turned off.
	vib := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vib.Get() {
			return s.Background(s.Transparent)
		}
		return s.Attr{}
	}))

	// Prefetch neighbor covers and sync notch/windows when playback changes.
	ui.Watch(func() int {
		a.playRev.Get()
		a.settingsRev.Get()
		return a.playRev.Peek() + a.settingsRev.Peek()
	}, func(_, _ int) {
		a.prefetchNeighborCovers()
		a.syncWindows()
	})

	// Drain queued toast messages into the window's toast viewport once per bump.
	ui.Watch(a.toastRev.Get, func(rev, _ int) {
		if rev != a.shownToastRev && a.toast != "" {
			a.shownToastRev = rev
			c.Toast(a.toast)
		}
	})

	// Pump warm prefetch queue on initial mount and after library/account updates.
	ui.Watch(func() int {
		return a.accountRev.Get() + a.homeRev.Get() + a.mineRev.Get()
	}, func(_, _ int) {
		a.pumpWarm()
	})

	// Keep a 1-second ticker running only while audio is actively playing and a
	// clock is visible, so elapsed/remaining time labels update without idle or
	// background wakeups.
	var cancelTick func()
	var scheduleTick func()
	scheduleTick = func() {
		if cancelTick != nil {
			cancelTick()
			cancelTick = nil
		}
		clockVisible := a.winVisible.Peek() || (a.notch != nil && a.notch.open)
		if a.pl != nil && a.pl.Playing() && a.pl.Ready() && clockVisible {
			pos := a.pl.Position()
			wait := time.Second - pos%time.Second + 10*time.Millisecond
			cancelTick = c.After(wait, func() {
				cancelTick = nil
				a.bumpPlayPos()
				scheduleTick()
			})
		}
	}
	ui.Watch(func() [3]bool {
		a.playRev.Get()
		notchOpen := false
		if a.notch != nil {
			a.notch.ensure()
			a.notch.rev.Get()
			notchOpen = a.notch.open
		}
		return [3]bool{a.pl != nil && a.pl.Playing(), a.pl.Ready(), a.winVisible.Get() || notchOpen}
	}, func(_, _ [3]bool) {
		scheduleTick()
	})
	ui.OnCleanup(func() {
		if cancelTick != nil {
			cancelTick()
			cancelTick = nil
		}
	})

	// Show a restrained slow-connection notice when online playback takes more
	// than 4s to start or stays buffering mid-track for more than 2.5s.
	var cancelStall func()
	type stallKey struct {
		trackID string
		loading bool
		ready   bool
		hasErr  bool
	}
	ui.Watch(func() stallKey {
		a.playRev.Get()
		if a.pl == nil || a.pl.Current() == nil {
			return stallKey{}
		}
		return stallKey{
			trackID: a.pl.Current().ID,
			loading: a.pl.Loading(),
			ready:   a.pl.Ready(),
			hasErr:  a.pl.Err() != "",
		}
	}, func(k, prev stallKey) {
		if cancelStall != nil {
			cancelStall()
			cancelStall = nil
		}
		if k.trackID != prev.trackID && a.playStalled.Peek() {
			a.playStalled.Set(false)
		}
		if !k.loading || k.hasErr || k.trackID == "" {
			if a.playStalled.Peek() {
				a.playStalled.Set(false)
			}
			return
		}
		if a.playStalled.Peek() {
			return
		}
		wait := 4 * time.Second
		if k.ready {
			wait = 2500 * time.Millisecond
		}
		cancelStall = c.After(wait, func() {
			cancelStall = nil
			if a.pl != nil && a.pl.Loading() && a.pl.Err() == "" {
				a.playStalled.Set(true)
			}
		})
	})
	ui.OnCleanup(func() {
		if cancelStall != nil {
			cancelStall()
			cancelStall = nil
		}
	})

	npOpen, npSettled := a.npState()

	onboarding := func() bool {
		a.signInRev.Get()
		return a.signIn.open.Get() && !a.signIn.here
	}

	root := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	// Space plays and pauses wherever the focus is (except text inputs,
	// onboarding, and the music video overlay), as in Music.
	root.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods == 0 && k.Key == ui.KeySpace && !c.FocusTakesText() && !a.textInputFocusedPeek() && !(a.signIn.open.Peek() && !a.signIn.here) && !a.videoOpenPeek() {
			a.toggleActivePlay()
			return true
		}
		return false
	})
	root.Children(func() {
		a.shortcuts()
		ui.Show(func() bool { return !a.textInputFocused() && !onboarding() && !a.videoOpen() }, func() {
			ui.Shortcut(0, ui.KeySpace, a.toggleActivePlay)
		})

		ui.Show(onboarding, func() {
			a.onboardingPage(appPalette)
		}, func() {
			page := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
			page.Children(func() {
				// Covered by Now Playing: unmounted while settled open so the
				// background costs nothing during stage/lyrics frames.
				ui.Show(func() bool { return !(npOpen.Get() && npSettled.Get()) }, func() {
					side := ui.Column().Style(
						s.Width(sidebarWidth),
						s.Background(func() s.Color {
							if vib.Get() {
								return s.Transparent
							}
							return appPalette.sidebar
						}),
					)
					side.Children(func() { a.sidebar() })
					ui.Box().Key("main").Style(s.Grow(1), s.Background(appPalette.bg)).OnScroll(a.scrollInput).Children(func() {
						a.content()
						// The bars float over the page, which scrolls under them.
						a.pageTop()
						a.playerBar()
					})
				})
			})
			a.nowPlayingLayer(npOpen, npSettled)
			a.videoLayer()
		})
	})

	a.playlistNameDialog()
	a.deletePlaylistDialog()
	a.artistBioDialog()
	a.toasts(func() bool { return !npOpen.Get() && !a.videoOpen() })
	a.askLikes()
}

func (a *app) textInputFocused() bool {
	if a.textFocused != nil && a.textFocused.Get() > 0 {
		return true
	}
	if a.searchBox != nil && a.searchBox.Valid() && a.searchBox.Focused() {
		return true
	}
	if a.libFindBox != nil && a.libFindBox.Valid() && a.libFindBox.Focused() {
		return true
	}
	return false
}

func (a *app) textInputFocusedPeek() bool {
	if a.textFocused != nil && a.textFocused.Peek() > 0 {
		return true
	}
	if a.searchBox != nil && a.searchBox.Valid() && a.searchBox.Focused() {
		return true
	}
	if a.libFindBox != nil && a.libFindBox.Valid() && a.libFindBox.Focused() {
		return true
	}
	return false
}

// toastWidth is how wide a toast goes at most, its words taking two lines
// beyond.
const toastWidth = 480

// toastFade is how long a toast takes to fade in and out, as MyGo's own.
const toastFade = 200 * time.Millisecond

// toasts shows the window's toasts as MyGo would, but above the player,
// which they'd cover, and over the pages if the sidebar shows, not across
// it.
func (a *app) toasts(sidebar func() bool) {
	ui.ToastViewportBase(func(viewport ui.Element) {
		viewport.Style(
			s.Position(s.Absolute), s.Bottom(playerBarHeight+12), s.Right(16),
			s.Left(func() float32 {
				if sidebar() {
					return sidebarWidth + 16
				}
				return 16
			}),
			s.Align(s.Center), s.Gap(8),
		).PassThrough(true)
	}, func(p ui.ToastParts) {
		p.Root.Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(16),
			s.Padding(10, 16), s.Radius(8), s.MaxWidth(toastWidth),
			s.Background(s.Palette.Inverse), s.TextColor(s.Palette.InverseText),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.25)}),
			s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
			ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: toastFade}}),
		).Children(func() {
			ui.Text(p.Title).Style(s.MaxLines(2), s.Shrink(1), s.MinWidth(0))
		})
	})
}

func (a *app) shortcuts() {
	// The side buttons of a mouse, the keys of keyboards that have them
	// and swipes between pages, and the keys of Music.
	ui.Shortcut(0, ui.KeyBack, a.back)
	ui.Shortcut(0, ui.KeyForward, a.goForward)
	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, a.back)
	ui.Shortcut(ui.Cmd, ui.KeyBracketRight, a.goForward)
	c := ui.Current()
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		a.nowPlaying.Set(false)
		if a.searchBox != nil && a.searchBox.Valid() {
			a.searchBox.Focus()
			return
		}
		// When Now Playing was settled open, the sidebar was unmounted; focus
		// search once the sidebar mounts on the next pass.
		c.Post(func() {
			if a.searchBox != nil && a.searchBox.Valid() {
				a.searchBox.Focus()
			}
		})
	})
	ui.Show(a.nowPlaying.Get, func() {
		ui.Shortcut(0, ui.KeyEscape, func() { a.nowPlaying.Set(false) })
		// ⌘ and a number choose Now Playing's tab of that place.
		ui.Dynamic(func() {
			a.playRev.Get()
			a.settingsRev.Get()
			if a.pl.Current() == nil {
				return
			}
			for i, t := range a.npTabs() {
				pane := t.pane
				ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { a.choosePane(pane) })
			}
		})
	})
}

// open opens a page, remembering the one before for the back button, and
// closes Now Playing over it, though it is the page open.
func (a *app) open(r route) {
	a.stopVideo()
	a.nowPlaying.Set(false)
	cur := a.route.Peek()
	if r == cur {
		return
	}
	a.history, a.forward = append(a.history, cur), nil
	a.bumpNav()
	a.show(r)
	// Opened anew, not gone back to, a page paged through starts over.
	if id := browseID(r); id != "" {
		if lib := a.library; lib.browses[id] != nil && lib.browses[id].paged {
			a.loadBrowse(id, true)
		}
	}
}

// show shows the page of r.
func (a *app) show(r route) {
	a.route.Set(r)
	if r.page == pageSearch {
		a.query.Set(r.query)
		a.searched = r
		a.bumpNav()
	}
	a.load(r)
}

// load loads what the page of r shows, unless it has.
func (a *app) load(r route) {
	lib := a.library
	switch r.page {
	case pageHome:
		a.freshenHome()
	case pagePlaylist:
		a.loadPlaylist(r.id, false)
	case pageSearch, pageBrowse:
		a.loadBrowse(browseID(r), false)
	case pageArtist:
		a.loadArtist(r.id)
	case pageAlbum:
		a.loadAlbum(r.id)
	case pageLiked:
		if !lib.likedPaged.loaded {
			a.loadLikedPage()
		} else {
			a.freshenLiked()
		}
	}
}

// back goes to the page before, as the back button of a mouse does, or
// closes Now Playing, which covers the pages.
func (a *app) back() {
	if a.nowPlaying.Peek() {
		a.nowPlaying.Set(false)
		return
	}
	if len(a.history) == 0 {
		return
	}
	a.forward = append(a.forward, a.route.Peek())
	r := a.history[len(a.history)-1]
	a.history = a.history[:len(a.history)-1]
	a.returning = r
	a.bumpNav()
	a.show(r)
}

// goForward goes to the page back left, as the forward button of a mouse
// does.
func (a *app) goForward() {
	if len(a.forward) == 0 {
		return
	}
	a.history = append(a.history, a.route.Peek())
	r := a.forward[len(a.forward)-1]
	a.forward = a.forward[:len(a.forward)-1]
	a.nowPlaying.Set(false)
	a.returning = r
	a.bumpNav()
	a.show(r)
}

// clearSearch empties the field and forgets the search last shown, which
// the sidebar goes back to; on its page, it goes to what Search shows before
// a word is typed.
func (a *app) clearSearch() {
	a.searched = route{}
	a.query.Set("")
	a.bumpNav()
	a.dismissSuggestions()
	r := a.route.Peek()
	if r.page == pageSearch && r.query != "" && !a.nowPlaying.Peek() {
		a.open(route{page: pageSearch})
	}
}

// playerBarHeight is the height of the player along the foot of the pages.
const playerBarHeight = 84

// pageGap is the room between the bar over a page and its content.
const pageGap = 12

// insets returns the room the bars over a page take at its top and its
// bottom: pages pad their content by it, and scroll under the bars.
func (a *app) insets() (top, bottom float32) {
	top = a.topBar()
	if runtime.GOOS == "darwin" {
		// The edge reaches a little below the traffic lights' strip.
		top += topEdgePad
	}
	return top, playerBarHeight
}

// topEdgePad is the room the edge over a page leaves below the strip, on
// macOS.
const topEdgePad = 6

// buttonsHeight is the height of the window buttons off macOS, which fill
// the edge over a page.
const buttonsHeight = topBarHeight + topEdgePad

// topBarFor returns the height of the strip along the top of c's window.
func topBarFor(c *ui.Context) float32 {
	if runtime.GOOS != "darwin" {
		// The whole edge, which the buttons fill: what sits in the strip
		// centers on their glyphs.
		return buttonsHeight
	}
	if c == nil {
		return topBarHeight
	}
	return max(c.TitleBar().Peek().Height, topBarHeight)
}

// topBar returns the height of the strip along the top of the current window.
func topBar() float32 {
	return topBarFor(ui.Current())
}

// topBar returns the height of the strip along the top of a's main window,
// safe to call from reactive closures that may flush outside a view build.
func (a *app) topBar() float32 {
	if a.uiCtx != nil {
		return topBarFor(a.uiCtx.Load())
	}
	return topBarFor(nil)
}

// topBarHeight is the least height of the strip along the top.
const topBarHeight = 40

// setEdges updates underTop and underBottom signals.
func (a *app) setEdges(top, bottom bool) {
	if a.underTop != nil {
		a.underTop.Set(top)
	}
	if a.underBottom != nil {
		a.underBottom.Set(bottom)
	}
}

// watchPageEdges binds a scroll container's scroll state to a.underTop and
// a.underBottom so the top and bottom scroll edges follow content cleanly.
func (a *app) watchPageEdges(st *ui.ScrollState) {
	ui.Watch(func() [2]bool {
		y, maxY := st.Y(), st.MaxY()
		return [2]bool{y > 0.5, maxY > 0.5 && y < maxY-0.5}
	}, func(v, _ [2]bool) {
		a.setEdges(v[0], v[1])
	})
}

// startMark and endMark mark the bounds of a scrolling page; kept as minimal
// zero-height anchors for callers while ScrollState drives scroll edges.
func (a *app) startMark() {
	ui.Box().Key("start-mark").Style(s.Height(0))
}

func (a *app) endMark() {
	ui.Box().Key("end-mark").Style(s.Height(0))
}

// topBarHeightFor returns the reactive strip height for tb.
func topBarHeightFor(tb ui.Reader[ui.TitleBar]) float32 {
	if runtime.GOOS != "darwin" {
		return buttonsHeight
	}
	if tb == nil {
		return topBarHeight
	}
	return max(tb.Get().Height, topBarHeight)
}

// insetsFor returns the reactive top and bottom insets for tb.
func insetsFor(tb ui.Reader[ui.TitleBar]) (top, bottom float32) {
	top = topBarHeightFor(tb)
	if runtime.GOOS == "darwin" {
		top += topEdgePad
	}
	return top, playerBarHeight
}

// pageTop is the strip over the top of a page, frosting what scrolls under
// it as macOS 26's hard scroll edge does: it drags the window, and holds
// the back button once there is a page to go back to.
func (a *app) pageTop() {
	tb := ui.Current().TitleBar()
	hovered := ui.NewSignal(false)
	shown := ui.AnimateTo(func() float32 {
		if a.underTop.Get() || hovered.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 180 * time.Millisecond})
	// Snap immediately when turning pages so the previous page's edge doesn't linger.
	ui.Watch(a.route.Get, func(_, _ route) {
		if a.underTop.Peek() || hovered.Peek() {
			shown.Jump(1)
		} else {
			shown.Jump(0)
		}
	})

	ui.Box().Key("top-edge").Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
		s.Height(func() float32 {
			top, _ := insetsFor(tb)
			return top
		}),
		ui.LiveOpacity(shown),
	).DragWindow().OnHover(hovered.Set).
		Material(glass.ScrollEdge{Hard: true, Background: appPalette.bg})

	ui.Show(func() bool {
		a.navRev.Get()
		return len(a.history) > 0 || len(a.forward) > 0
	}, func() {
		ui.Row().Style(
			s.Position(s.Absolute), s.Top(0), s.Left(20),
			s.Height(func() float32 { return topBarHeightFor(tb) }),
			s.Align(s.Center),
		).Children(func() {
			noHistory := func() bool {
				a.navRev.Get()
				return len(a.history) == 0
			}
			iconButton(iconBack, 18, appPalette.muted, T("Back")).Key("back").
				Disabled(noHistory).
				Style(s.Disabled(s.Opacity(0.35))).
				OnClick(func() { a.back() })
			ui.Show(func() bool {
				a.navRev.Get()
				return len(a.forward) > 0
			}, func() {
				iconButton(iconForward, 18, appPalette.muted, T("Forward")).Key("forward").
					OnClick(func() { a.goForward() })
			})
		})
	})
}

// pagePlace is where a page was scrolled, down and its shelves across.
type pagePlace struct {
	list       *ui.ScrollState
	scroll     *ui.ScrollState
	shelves    map[int]*shelfScroll
	shelfSongs map[int]*shelfTracks
}

// turnPage keeps where the page left was scrolled, and starts the page now
// shown where it was left if back or forward went to it, else at its top,
// as Music does. Only the pages there is a way back or forward to are kept.
func (a *app) turnPage(r route) {
	if a.pagePlaces == nil {
		a.pagePlaces = map[route]pagePlace{}
	}
	if a.scrolled != (route{}) {
		a.pagePlaces[a.scrolled] = pagePlace{a.trackScroll, a.pageScroll, a.shelves, a.shelfSongs}
	}
	var p pagePlace
	if a.returning == r {
		p = a.pagePlaces[r]
	}
	// What was kept goes back to the page, not shared with a copy here.
	delete(a.pagePlaces, r)
	if p.list == nil {
		p.list = ui.NewScrollState()
	}
	if p.scroll == nil {
		p.scroll = ui.NewScrollState()
	}
	a.trackScroll, a.pageScroll, a.shelves, a.shelfSongs = p.list, p.scroll, p.shelves, p.shelfSongs
	a.trackListView = nil
	a.scrolled, a.returning = r, route{}
	for k := range a.pagePlaces {
		if !slices.Contains(a.history, k) && !slices.Contains(a.forward, k) {
			delete(a.pagePlaces, k)
		}
	}
}

// contentRouteKey collapses sortable library browse views onto their base
// page so filtering or changing sort order keeps libraryHeader and its text
// input mounted instead of dropping focus mid-typing.
func contentRouteKey(r route) route {
	if r.page == pageBrowse {
		if base, _ := music.ParseLibraryPage(r.id); libraryWords[base].find != "" {
			return route{page: pageBrowse, id: base}
		}
	}
	return r
}

func (a *app) content() {
	// Reset scroll-edge signals outside the DynamicOn view builder to avoid
	// OwnedWrites diagnostics on route transitions, and keep a.scrolled in sync
	// when sort/filter variants stay inside a retained sortable library view.
	ui.Watch(a.route.Get, func(r, prev route) {
		if r != prev {
			a.setEdges(false, false)
			if contentRouteKey(r) == contentRouteKey(prev) && a.scrolled != r {
				if slices.Contains(a.history, prev) && a.trackScroll != nil {
					if a.pagePlaces == nil {
						a.pagePlaces = map[route]pagePlace{}
					}
					saved := ui.NewScrollState()
					saved.ScrollTo(0, a.trackScroll.Y())
					a.pagePlaces[prev] = pagePlace{list: saved}
				}
				if a.returning == r {
					if p, ok := a.pagePlaces[r]; ok && p.list != nil && a.trackScroll != nil {
						a.trackScroll.ScrollTo(0, p.list.Y())
					}
					delete(a.pagePlaces, r)
					a.returning = route{}
				} else if a.trackScroll != nil {
					a.trackScroll.ScrollTo(0, 0)
				}
				a.shelfSongs = nil
				a.scrolled = r
			}
		}
	})
	ui.DynamicOn(func() route { return contentRouteKey(a.route.Get()) }, func(r route) {
		cur := a.route.Peek()
		if a.scrolled != cur {
			a.turnPage(cur)
		}
		switch r.page {
		case pageHome:
			a.homePage()
		case pagePlaylist:
			a.playlistPage()
		case pageSearch:
			a.searchPage()
		case pageArtist:
			a.artistPage()
		case pageAlbum:
			a.albumPage()
		case pageLiked:
			a.likedPage()
		case pageBrowse:
			a.browsePage()
		}
	})
}

// centered shows a message, with a retry button if retry is set: what a
// page shows in place of what failed to load. Where the source wants the
// listener to sign in or set it up, it offers that.
func (a *app) centered(err string, retry func()) {
	top, bottom := a.insets()
	a.failure(ui.Column().Style(s.Grow(1), s.Padding(top, 0, bottom, 0), s.Align(s.Center), s.Justify(s.Center)), err, retry)
}

// failure fills col with what centered shows: the message, and the buttons
// that may put it right.
func (a *app) failure(col ui.Element, err string, retry func()) {
	col.Style(s.Align(s.Center)).Children(func() {
		a.vacant(glyphAlert, "", err, func() {
			a.remedy()
			if retry != nil {
				a.quietPill(nil, T("Try Again")).Key("retry").OnClick(func() {
					retry()
				})
			}
		})
	})
}

// remedy is a button that takes the listener where the source's error can be
// fixed, if it said one.
func (a *app) remedy() {
	lib := a.library
	p := appPalette
	switch {
	case lib.needsSignIn && lib.signedOut():
		pillButton(iconUser, T("Sign In"), p.accent, p.onAccent).Key("sign-in").OnClick(func() {
			a.promptSignIn()
		})
	case lib.needsSetup:
		pillButton(iconSettings, T("Open Settings"), p.accent, p.onAccent).Key("open-settings").OnClick(func() {
			a.openAccountSettings()
		})
	}
}

// Loading what the pages show.

// homeFresh is how long what Home shows stays good. Apple's picks may change
// by the hour; the app may stay open overnight. homeRetryAfter paces retries
// after a transient failure so focus/navigation recovers promptly once Apple
// or the network is back, without spamming requests during an outage.
const (
	homeFresh      = time.Hour
	homeRetryAfter = 30 * time.Second
)

// loadHome loads what Home shows: Apple Music's page, or what was played
// lately if that has nothing, the playlists being the sidebar's.
func (a *app) loadHome() {
	lib := a.library
	lib.homeGen++
	gen := lib.homeGen
	lib.homeLoading, lib.homeErr = true, ""
	a.bumpHome()
	at := time.Now()
	go func() {
		var home *music.Browse
		var recent []music.Track
		var homeErr, recentErr error
		home, homeErr = lib.src.Home()
		if errors.Is(homeErr, music.ErrUnsupported) {
			homeErr = nil
		}
		if homeErr == nil && (home == nil || len(home.Sections) == 0) {
			home = nil
			recent, recentErr = lib.src.Recent()
		}
		a.post(func() {
			if lib.homeGen != gen {
				return
			}
			lib.homeLoading = false
			// Keep whatever Home is already showing (staged from disk or loaded
			// earlier in this session) when a refresh fails transiently, instead
			// of wiping it into the Recently Played + Playlists fallback.
			if homeErr != nil && lib.home != nil && len(lib.home.Sections) > 0 {
				lib.homeFailAt = time.Now()
				if errors.Is(homeErr, music.ErrSignIn) || errors.Is(homeErr, music.ErrSetup) || errors.Is(homeErr, music.ErrDeviceLimit) {
					a.problem(homeErr, T("Couldn't load this page"))
				} else {
					log.Printf("Home: %v", homeErr)
				}
				a.bumpHome()
				return
			}
			if homeErr != nil {
				lib.home, lib.recent, lib.homeKept = nil, nil, false
				lib.homeFailAt = time.Now()
				lib.homeErr = a.problem(homeErr, T("Couldn't load this page"))
				a.bumpHome()
				return
			}
			lib.home, lib.recent, lib.homeKept = home, recent, false
			if recentErr != nil {
				lib.homeFailAt = time.Now()
				lib.homeErr = a.problem(recentErr, T("Couldn't load this page"))
			} else {
				lib.homeAt = at
				lib.homeFailAt = time.Time{}
				a.keepPages()
			}
			a.bumpHome()
		})
	}()
}

// freshenHome loads the home page again a while after it last did, or retries
// a failed load after a short backoff.
func (a *app) freshenHome() {
	lib := a.library
	if lib.homeLoading {
		return
	}
	if !lib.homeFailAt.IsZero() {
		if time.Since(lib.homeFailAt) >= homeRetryAfter {
			a.loadHome()
		}
		return
	}
	if !lib.homeAt.IsZero() && time.Since(lib.homeAt) > homeFresh {
		a.loadHome()
	}
}

// listsFresh is how long the listener's playlists and liked songs, as last
// loaded, are taken to be what the source has. They change elsewhere too, in
// its own apps and on its website: opened again after it, or as the window
// comes back to the front, they are asked for anew.
const listsFresh = 30 * time.Second

// loadPlaylist loads a playlist's page, and plays it once it has, if thenPlay.
// Loaded a while ago, it shows as it was while it's asked for anew.
func (a *app) loadPlaylist(id string, thenPlay bool) {
	lib := a.library
	if pl := lib.playlists[id]; pl != nil {
		if thenPlay {
			lib.toPlay = music.Origin{}
			a.pl.PlayQueue(pl.Tracks, firstPlayable(pl.Tracks), playlistOrigin(pl))
		}
		if !lib.freshPl[id] && time.Since(lib.plAt[id]) > listsFresh {
			a.freshenPlaylist(id)
		}
		return
	}
	if thenPlay {
		// Played as it comes, whoever asked for it first (fetchPlaylist).
		lib.toPlay = music.Origin{Kind: music.FromPlaylist, ID: id}
	}
	a.fetchPlaylist(id, false)
}

// playlistAhead loads a playlist under the pointer, before its cover's play
// button is clicked, quietly (fetchAlbum).
func (a *app) playlistAhead(id string) {
	if a.library.playlists[id] == nil {
		a.fetchPlaylist(id, true)
	}
}

func (a *app) fetchPlaylist(id string, quiet bool) {
	lib := a.library
	if lib.loadingPl[id] {
		return
	}
	lib.loadingPl[id] = true
	delete(lib.plErr, id)
	a.bumpDetail()
	at := time.Now()
	go func() {
		pl, err := answered(lib.src.Playlist(id))
		a.post(func() {
			delete(lib.loadingPl, id)
			play := lib.toPlay == music.Origin{Kind: music.FromPlaylist, ID: id}
			if play {
				lib.toPlay = music.Origin{}
			}
			if err != nil {
				if play {
					a.actionFailed(err, T("Couldn't load this playlist"))
				}
				r := a.route.Peek()
				if !quiet || play || r.page == pagePlaylist && r.id == id {
					lib.plErr[id] = a.problem(err, T("Couldn't load this playlist"))
				}
				a.bumpDetail()
				return
			}
			lib.playlists[id], lib.plAt[id] = pl, at
			if play {
				a.pl.PlayQueue(pl.Tracks, firstPlayable(pl.Tracks), playlistOrigin(pl))
			}
			a.keepPages()
			a.bumpDetail()
		})
	}()
}

// freshenPlaylist asks for a loaded playlist anew (refreshPlaylist).
func (a *app) freshenPlaylist(id string) { a.refreshPlaylist(id, false, nil) }

// refreshPlaylist asks for a loaded playlist anew, which shows as it was until
// the answer takes its place. Failing, it stays as it was. quiet asks as for
// the listener's sidebar before they open it (preloadPlaylist), and then is
// called when it's over.
func (a *app) refreshPlaylist(id string, quiet bool, then func()) {
	lib := a.library
	was := lib.playlists[id]
	before := *was
	lib.freshPl[id] = true
	at := time.Now()
	go func() {
		var pl *music.Playlist
		var err error
		if quiet {
			pl, err = preloadPlaylist(lib.src, id)
		} else {
			pl, err = answered(lib.src.Playlist(id))
		}
		a.post(func() {
			if then != nil {
				defer then()
			}
			delete(lib.freshPl, id)
			// Changed in the app meanwhile, its songs or name, or forgotten:
			// what's there is newer than what was asked for.
			if err != nil || lib.playlists[id] != was || !sameList(was.Tracks, before.Tracks) ||
				was.Name != before.Name || was.Saved != before.Saved {
				return
			}
			lib.playlists[id], lib.plAt[id] = pl, at
			a.keepPages()
			a.bumpDetail()
		})
	}()
}

// sameList reports whether x and y are one list, not two alike: the app's
// changes to a playlist's songs make a new one.
func sameList(x, y []music.Track) bool {
	return len(x) == len(y) && (len(x) == 0 || &x[0] == &y[0])
}

// freshen asks anew for what the listener keeps in Apple Music, as
// the window comes back to the front: their playlists, and the page showing
// if it's one of them.
func (a *app) freshen() {
	lib := a.library
	if lib == nil || !lib.started {
		return
	}
	if time.Since(lib.mineAt) > listsFresh {
		a.loadMine()
	}
	if r := a.route.Peek(); r.page == pagePlaylist || r.page == pageLiked {
		a.load(r)
	}
	a.warmPages()
}

func firstPlayable(tracks []music.Track) int {
	for i := range tracks {
		if !tracks[i].Unavailable {
			return i
		}
	}
	return 0
}
