package app

import (
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
	"ringo/internal/player"
)

// notch is the quick player around the camera housing at the top of the
// screen: black like the housing, it grows out of it as music plays (the
// cover on the left, the music's levels on the right) and opens into the
// player under the pointer. On a display without a notch it hangs from the
// top of the screen all the same.
type notch struct {
	a   *app
	win *mygo.Window

	w0, h0     float32 // the housing's size
	real       bool    // the display has one: else the notch hides until wanted
	winW, winH float32
	screenX    float32 // the window's left on the screen
	screenY    float32

	open         bool // the pointer is over it: it shows the player
	hello        bool // it shows itself, turned off, with a way to keep it
	activity     bool // the cover and levels beside the housing are shown
	pausedAt     time.Time
	pauseTimer   *time.Timer
	compactTimer *time.Timer
	enteredAt    time.Time
	lastInside   time.Time
	lastMovePoll time.Time
	passing      bool   // clicks pass through to what is under the window
	watched      bool   // the pointer's moves poll
	unwatch      func() // stops them polling, nil while they don't
	active       bool   // the app is active, when they go unseen over the menu bar
	polling      bool   // a poll is due

	rev   *ui.Signal[int]
	bars  barState
	scrub scrubState
}

func (n *notch) ensure() {
	if n.rev == nil {
		n.rev = ui.NewSignal(0)
	}
	n.scrub.ensure()
}

func (n *notch) bump() {
	if n == nil {
		return
	}
	n.ensure()
	bump(n.rev)
}

const (
	notchOpenW        = 468
	notchFullW        = notchOpenW + 60
	notchFullH        = 240
	notchIdleW        = 330
	notchHelloW       = 340
	notchPauseGrace   = 15 * time.Second
	notchCompactDelay = 900 * time.Millisecond
)

// compactSize returns a tight window frame that fits the collapsed notch,
// its activity wings, flares, and spring bounce without paying for the full
// expanded panel's transparent Metal backing store.
func (n *notch) compactSize() (w, h float32) {
	wings := n.w0 + 2*max(0, n.h0-12) + 20
	// Round up to an even point width so horizontal centering matches notchFullW.
	w = float32((int(wings+41) + 1) &^ 1)
	h = float32(int(n.h0 + 12))
	return min(w, notchFullW), min(h, notchFullH)
}

func (n *notch) resizeWindow(w, h float32) {
	if n.winW == w && n.winH == h {
		return
	}
	n.winW, n.winH = w, h
	if n.win == nil {
		return
	}
	n.place()
	pinToTop(n.win.NativeHandle(), float64(n.winW), float64(n.winH))
}

func (n *notch) ensureFullFrame() {
	n.stopCompactTimer()
	n.resizeWindow(notchFullW, notchFullH)
}

func (n *notch) scheduleCompactFrame() {
	n.stopCompactTimer()
	if n.win == nil || n.open || n.hello {
		return
	}
	cw, ch := n.compactSize()
	if n.winW == cw && n.winH == ch {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(notchCompactDelay, func() {
		mygo.RunOnMain(func() {
			if n.compactTimer != timer {
				return
			}
			n.compactTimer = nil
			if n.open || n.hello || n.win == nil || !n.win.IsVisible() {
				return
			}
			cw, ch := n.compactSize()
			n.resizeWindow(cw, ch)
		})
	})
	n.compactTimer = timer
}

func (n *notch) stopCompactTimer() {
	if n.compactTimer != nil {
		n.compactTimer.Stop()
		n.compactTimer = nil
	}
}

func newNotch(a *app) *notch {
	n := &notch{a: a}
	n.ensure()
	n.measure()
	n.winW, n.winH = n.compactSize()
	n.place()
	n.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         Tf("%s Mini Player", mygo.App.Name()),
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   true,
		DisableShadow: true,
		DisableResize: true,
		X:             int(n.screenX),
		Y:             int(n.screenY),
		Width:         int(n.winW),
		Height:        int(n.winH),
		Content:       ui.View(n.view),
	})
	// Escape and the like close a panel: this one stays, until the app quits.
	n.win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
		}
	})
	raiseAboveMenuBar(n.win.NativeHandle())
	n.win.SetIgnoreMouseEvents(true)
	n.passing = true
	if a.settings.Notch {
		n.win.ShowInactive()
		pinToTop(n.win.NativeHandle(), float64(n.winW), float64(n.winH))
	}
	mygo.Screen.OnDisplaysChanged(func() {
		n.measure()
		if n.open || n.hello {
			n.winW, n.winH = notchFullW, notchFullH
		} else {
			n.winW, n.winH = n.compactSize()
		}
		n.place()
		pinToTop(n.win.NativeHandle(), float64(n.winW), float64(n.winH))
	})
	// The pointer's moves wake the notch: it polls only while one may
	// soon open or close it, and costs nothing at rest.
	n.active = true
	mygo.App.OnDidBecomeActive(func() { n.active = true; n.poll() })
	mygo.App.OnDidResignActive(func() { n.active = false })
	n.watch()
	n.poll()
	return n
}

// watch follows the pointer's moves while the notch shows, turned on or
// greeting. Otherwise it lets them be: each, anywhere on the screen, would
// wake the app for nothing.
func (n *notch) watch() {
	on := n.a.settings.Notch || n.hello
	switch {
	case on && n.unwatch == nil:
		n.unwatch, n.watched = watchPointer(n.onPointerMove)
	case !on && n.unwatch != nil:
		n.unwatch()
		n.unwatch, n.watched = nil, false
	}
}

// onPointerMove throttles background global mouse-move callbacks while the
// notch is closed and passing clicks through, so high-polling mice do not wake
// the main thread hundreds of times per second.
func (n *notch) onPointerMove() {
	if !n.open && n.passing && !n.hello {
		now := time.Now()
		if now.Sub(n.lastMovePoll) < 40*time.Millisecond {
			return
		}
		n.lastMovePoll = now
	}
	n.poll()
}

// measure finds the housing of the display with the menu bar.
func (n *notch) measure() {
	n.w0, n.h0, n.real = 200, 32, false
	if w, h, ok := notchSize(); ok {
		n.w0, n.h0, n.real = float32(w), float32(h), true
	} else if h := menuBarHeight(); h > 0 {
		// A notch of its own, as high as the menu bar it hangs over.
		n.h0 = float32(h)
	}
	n.bump()
	n.a.syncSpectrum()
}

// place centers the window at the top of the display with the menu bar,
// where the pointer finds it.
func (n *notch) place() {
	d := mygo.Screen.PrimaryDisplay()
	n.screenX = float32(d.Bounds.X) + (float32(d.Bounds.Width)-n.winW)/2
	n.screenY = float32(d.Bounds.Y)
}

// setEnabled shows the notch player, or hides it for good, as the
// settings say.
func (n *notch) setEnabled(on bool) {
	if n.win == nil {
		return // as in tests
	}
	if on == n.win.IsVisible() {
		n.bump()
		n.watch()
		return
	}
	if on {
		n.stopCompactTimer()
		if n.open || n.hello {
			n.winW, n.winH = notchFullW, notchFullH
		} else {
			n.winW, n.winH = n.compactSize()
		}
		n.place()
		n.win.ShowInactive()
		pinToTop(n.win.NativeHandle(), float64(n.winW), float64(n.winH))
		n.watch()
		n.poll()
		n.bump()
		n.a.syncSpectrum()
		return
	}
	n.open, n.hello, n.activity = false, false, false
	n.pausedAt = time.Time{}
	n.stopPauseTimer()
	n.stopCompactTimer()
	n.win.Hide()
	n.watch()
	n.bump()
	n.a.syncSpectrum()
}

// greet shows the notch once, as the first song plays, to a listener who
// never turned it on: it grows out of the housing, or the top of a screen
// without one, with the song and a way to keep it, and goes back in.
func (n *notch) greet() {
	s := &n.a.settings
	if runtime.GOOS != "darwin" || s.Notch || s.NotchGreeted {
		return
	}
	s.NotchGreeted = true
	s.save()
	n.hello = true
	n.ensureFullFrame()
	n.bump()
	if n.win == nil {
		return // as in tests
	}
	n.win.ShowInactive()
	pinToTop(n.win.NativeHandle(), float64(n.winW), float64(n.winH))
	n.watch()
	n.poll()
	n.byeSoon(7 * time.Second)
}

// byeSoon ends the greeting after d, unless the pointer is on it then.
func (n *notch) byeSoon(d time.Duration) {
	time.AfterFunc(d, func() {
		mygo.RunOnMain(func() {
			switch {
			case !n.hello:
			case n.open || !n.passing:
				n.byeSoon(2 * time.Second)
			default:
				n.bye()
			}
		})
	})
}

// bye ends the greeting: the notch goes back into the housing and, still
// turned off, hides there.
func (n *notch) bye() {
	n.hello = false
	n.bump()
	if n.a.settings.Notch {
		if !n.open {
			n.scheduleCompactFrame()
		}
		return
	}
	n.open = false
	n.passing = true
	if n.win != nil {
		n.win.SetIgnoreMouseEvents(true)
	}
	time.AfterFunc(time.Second, func() {
		mygo.RunOnMain(func() {
			if !n.hello && !n.a.settings.Notch && n.win != nil {
				n.win.Hide()
				n.watch()
				n.a.syncSpectrum()
			}
		})
	})
}

// keep turns the notch player on, from its greeting.
func (n *notch) keep() {
	n.hello = false
	n.a.settings.Notch = true
	n.a.settings.save()
	n.a.bumpSettings()
	n.setEnabled(true)
}

// syncActivity keeps the activity wings shown while music plays, and for
// notchPauseGrace after it pauses, then tucks them back in so they stop
// covering menu bar icons.
func (n *notch) syncActivity() {
	s := n.a.settings
	tr := n.a.pl.Current()
	if tr == nil || !s.Notch || !s.NotchActivity || (!n.real && !s.NotchVirtual) {
		n.activity = false
		n.pausedAt = time.Time{}
		n.stopPauseTimer()
		return
	}
	if n.a.pl.Playing() {
		n.activity = true
		n.pausedAt = time.Time{}
		n.stopPauseTimer()
		return
	}
	if !n.activity {
		n.pausedAt = time.Time{}
		n.stopPauseTimer()
		return
	}
	now := notchNow()
	if n.pausedAt.IsZero() {
		n.pausedAt = now
		n.startPauseTimer(notchPauseGrace)
		return
	}
	if rem := notchPauseGrace - now.Sub(n.pausedAt); rem > 0 {
		if n.pauseTimer == nil {
			n.startPauseTimer(rem)
		}
		return
	}
	n.activity = false
	n.pausedAt = time.Time{}
	n.stopPauseTimer()
}

func (n *notch) startPauseTimer(d time.Duration) {
	n.stopPauseTimer()
	if n.win == nil {
		return // as in tests
	}
	var timer *time.Timer
	timer = time.AfterFunc(d, func() {
		mygo.RunOnMain(func() {
			if n.pauseTimer != timer {
				return
			}
			n.pauseTimer = nil
			n.syncActivity()
			n.bump()
			if n.win != nil {
				n.poll()
			}
		})
	})
	n.pauseTimer = timer
}

func (n *notch) stopPauseTimer() {
	if n.pauseTimer != nil {
		n.pauseTimer.Stop()
		n.pauseTimer = nil
	}
}

// target returns the size the shape goes to.
func (n *notch) target() (w, h float32) {
	n.syncActivity()
	tr := n.a.pl.Current()
	s := n.a.settings
	switch {
	case n.open && tr == nil:
		return notchIdleW, n.h0 + 72
	case n.open:
		return notchOpenW, n.h0 + 178
	case n.hello && tr != nil:
		return notchHelloW, n.h0 + 58
	case !n.real && !s.NotchVirtual:
		// Over a menu bar without a notch, it would hide the menus and
		// icons there: nothing shows until the pointer asks for it.
		return 0, 0
	case tr != nil && n.activity:
		// Wings just wide enough for the cover and the levels, so they
		// hide no more of the menu bar than they must.
		return n.w0 + 2*max(0, n.h0-12) + 20, n.h0
	default:
		return n.w0, n.h0
	}
}

// cursorPoint is where the pointer is on the screen.
var cursorPoint = func() mygo.Point { return mygo.Screen.CursorScreenPoint() }

// notchNow returns the current time for the pause timer; tests swap it.
var notchNow = time.Now

// poll follows the pointer, which the window cannot always see: it lets
// clicks through where it draws nothing, and opens while over it.
func (n *notch) poll() {
	if !n.a.settings.Notch && !n.hello {
		return
	}
	pt := cursorPoint()
	w, h := n.target()
	x := n.screenX + (n.winW-w)/2
	px, py := float32(pt.X), float32(pt.Y)
	slack := float32(6)
	inside := px >= x-slack && px <= x+w+slack && py >= n.screenY-slack && py <= n.screenY+h+slack
	if !n.real && !n.a.settings.NotchVirtual && !n.open && !n.hello {
		// Without a notch, the pointer pressed against the top edge of
		// the screen, about its middle, opens it.
		cx := n.screenX + n.winW/2
		inside = px >= cx-n.w0/2 && px <= cx+n.w0/2 && py <= n.screenY+1
	}
	now := time.Now()
	changed := false
	if inside {
		if n.lastInside.IsZero() || now.Sub(n.lastInside) > 100*time.Millisecond {
			n.enteredAt = now
		}
		n.lastInside = now
		// A pointer passing by to the menu bar does not open it: one that
		// rests there does. While it greets it stays as it is, the pointer
		// on its button.
		if !n.open && !n.hello && now.Sub(n.enteredAt) >= 300*time.Millisecond {
			n.open, changed = true, true
		}
	} else if n.open && now.Sub(n.lastInside) > 300*time.Millisecond {
		n.open, changed = false, true
	}
	pass := !inside
	if n.win == nil {
		n.passing = pass
		return // as in tests
	}
	if pass != n.passing {
		n.passing = pass
		n.win.SetIgnoreMouseEvents(pass)
	}
	if changed {
		if n.open {
			n.ensureFullFrame()
		} else if !n.hello {
			n.scheduleCompactFrame()
		}
		n.bump()
		n.a.syncSpectrum()
	}
	n.pollAgain(inside)
}

// pollAgain polls again soon while the pointer is over the notch or it is
// open, for the times it rests and leaves; and, more slowly, while the app
// is active, when the pointer's moves outside its windows go unseen, or
// when they are never seen. Otherwise the next move polls.
func (n *notch) pollAgain(inside bool) {
	var d time.Duration
	switch {
	case inside || n.open:
		d = 33 * time.Millisecond
	case n.active || !n.watched:
		d = 100 * time.Millisecond
	}
	if d == 0 || n.polling {
		return
	}
	n.polling = true
	time.AfterFunc(d, func() {
		mygo.RunOnMain(func() {
			n.polling = false
			n.poll()
		})
	})
}

// shape returns the outline of the housing grown to w×h: straight sides
// that flare into the top edge, and a rounded foot.
func shape(cx, w, h, flare, foot float32) *ui.Path {
	const k = 0.5523 // a quarter circle's control points
	l, r := cx-w/2, cx+w/2
	p := &ui.Path{}
	p.MoveTo(l-flare, 0)
	p.CubeTo(l-flare+flare*k, 0, l, flare-flare*k, l, flare)
	p.LineTo(l, h-foot)
	p.CubeTo(l, h-foot+foot*k, l+foot-foot*k, h, l+foot, h)
	p.LineTo(r-foot, h)
	p.CubeTo(r-foot+foot*k, h, r, h-foot+foot*k, r, h-foot)
	p.LineTo(r, flare)
	p.CubeTo(r, flare-flare*k, r+flare-flare*k, 0, r+flare, 0)
	p.Close()
	return p
}

func (n *notch) view() {
	n.ensure()
	n.a.initSignals()
	ui.DynamicOn(n.a.langSig.Get, func(_ string) {
		n.viewContent()
	})
}

func (n *notch) viewContent() {
	c := ui.Current()
	a := n.a
	pl := a.pl
	c.Root().Style(style.Background(style.Transparent))

	spring := ui.Animation{Spring: ui.SpringOptions{Duration: 520 * time.Millisecond, Bounce: 0.22}}
	wAnim := ui.AnimateTo(func() float32 {
		n.rev.Get()
		a.playRev.Get()
		a.settingsRev.Get()
		tw, _ := n.target()
		return tw
	}, spring)
	hAnim := ui.AnimateTo(func() float32 {
		n.rev.Get()
		a.playRev.Get()
		a.settingsRev.Get()
		_, th := n.target()
		return th
	}, spring)
	openAnim := ui.AnimateTo(func() float32 {
		n.rev.Get()
		return b2f(n.open)
	}, spring)
	helloAnim := ui.AnimateTo(func() float32 {
		n.rev.Get()
		return b2f(n.hello)
	}, spring)
	activityAnim := ui.AnimateTo(func() float32 {
		n.rev.Get()
		a.playRev.Get()
		a.settingsRev.Get()
		return b2f(n.activity || n.hello)
	}, spring)

	size := c.Size()
	stage := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
		w := max(0, wAnim.Peek())
		h := max(0, hAnim.Peek())
		if w < 1 || h < 1 {
			return
		}
		cx := r.X + r.W/2
		open := openAnim.Peek()
		foot := 10 + 18*open
		flare := 6 + 8*open
		path := shape(cx, w, h, flare, foot)
		if open > 0.05 {
			p.Shadow(ui.Rect{X: cx - w/2, Y: r.Y + h - 40, W: w, H: 40}, foot, 0, 14, 30, -6, style.RGBA(0, 0, 0, 0.45*open))
		}
		p.FillPath(path, style.RGB(0, 0, 0))
	})
	ui.Effect(func() {
		size.Get()
		wAnim.Get()
		hAnim.Get()
		openAnim.Get()
		stage.Repaint()
	})

	stage.Children(func() {
		body := ui.Box().Style(
			style.Position(style.Absolute), style.Top(0),
			style.Left(func() float32 { return size.Get().Width/2 - max(0, wAnim.Get())/2 }),
			style.Width(func() float32 { return max(0, wAnim.Get()) }),
			style.Height(func() float32 { return max(0, hAnim.Get()) }),
			style.Overflow(style.Clip), style.TextColor(white),
			style.Dynamic(func() style.Attr {
				foot := 10 + 18*openAnim.Get()
				return style.Radius(0, 0, foot, foot)
			}),
		)
		body.Children(func() {
			curID := func() string {
				a.playRev.Get()
				if tr := pl.Current(); tr != nil {
					return tr.ID
				}
				return ""
			}
			ui.DynamicOn(curID, func(id string) {
				tr := pl.Current()
				if tr == nil {
					n.idle(openAnim, wAnim)
					return
				}
				n.compact(tr, activityAnim, openAnim)
				n.helloRow(helloAnim, openAnim, wAnim)
				ui.Show(func() bool { return openAnim.Get() > 0.02 }, func() {
					n.expanded(tr, openAnim, wAnim)
				})
			})
		})
	})
}

// compact shows the cover on the housing's left and the levels on its right.
func (n *notch) compact(tr *music.Track, activityAnim, openAnim *ui.Animated) {
	shown := func() float32 { return activityAnim.Get() * (1 - openAnim.Get()) }
	ui.Show(func() bool { return shown() >= 0.02 }, func() {
		s := n.h0 - 12
		ui.Row().Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0),
			style.Height(func() float32 { n.rev.Get(); return n.h0 }),
			style.Padding(0, 7, 0, 7), style.Align(style.Center),
			ui.LiveOpacity(shown),
		).Children(func() {
			n.a.coverHigh(tr.Album.ImageURL, 96, s, s*0.28)
			ui.Spacer()
			n.levels(tr, 16, s*0.7, 4, 15)
		})
	})
}

// levels draws the music's levels in the cover's color at fps frames per second.
func (n *notch) levels(tr *music.Track, w, h float32, count int, fps float32) {
	a := n.a
	box := ui.Box().Style(style.Width(w), style.Height(h)).Draw(func(p *ui.Painter, r ui.Rect) {
		color := style.RGB(255, 255, 255)
		if art := a.art.getHigh(sized(tr.Album.ImageURL, 96), false); art != nil && !art.failed {
			color = art.tint.Mix(white, 0.35)
		}
		lv, live := a.pl.Levels()
		n.bars.step(p.Now(), lv, live)
		drawBars(p, r, &n.bars, count, color, 2.5)
		if (live || n.bars.group(0, player.Bands) > 0.01) && (n.win == nil || n.win.IsVisible()) {
			p.AnimationFrameRate(fps)
		}
	})
	artSig := a.art.signal(sized(tr.Album.ImageURL, 96))
	ui.Effect(func() {
		a.playRev.Get()
		if artSig != nil {
			artSig.Get()
		}
		box.Repaint()
	})
}

func (n *notch) expanded(tr *music.Track, openAnim, wAnim *ui.Animated) {
	a := n.a
	pl := a.pl
	col := ui.Column().Style(
		style.Position(style.Absolute),
		style.Top(func() float32 { n.rev.Get(); return n.h0 + 6 }),
		style.Left(func() float32 { return (max(0, wAnim.Get()) - notchOpenW) / 2 }),
		style.Width(notchOpenW), style.Padding(8, 22, 16, 22), style.Gap(12),
		ui.LiveOpacity(func() float32 { return max(0, openAnim.Get()*1.4-0.4) }),
		ui.LivePose(func() style.Transform { return style.Transform{Y: (1 - openAnim.Get()) * -10} }),
	)
	col.Children(func() {
		ui.Row().Style(style.Gap(14), style.Align(style.Center)).Children(func() {
			cov := ui.ButtonBase().Key("cover").Style(
				style.Width(60), style.Height(60), style.Radius(12),
				style.Hover(style.Scale(1.05)),
				ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}),
			).FocusRing(false).Label(T("Open Now Playing"))
			cov.Children(func() {
				a.coverHigh(tr.Album.ImageURL, 200, 60, 12)
			})
			cov.OnClick(func() {
				a.nowPlaying.Set(true)
				a.showMain()
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text(tr.Name).Style(style.FontSize(15), style.FontWeight(700), style.SingleLine(true))
				ui.Show(func() bool {
					a.playRev.Get()
					return pl.Loading()
				}, func() {
					ui.Text(T("Buffering…")).Style(style.FontSize(12.5), style.TextColor(white.Alpha(0.55)), style.SingleLine(true))
				}, func() {
					a.artistLinks(tr, white.Alpha(0.55), white).Style(style.FontSize(12.5), style.SingleLine(true))
				})
			})
			a.likeButtonAs(tr, 17, white.Alpha(0.6), bareLook).Key("like")
			n.levels(tr, 26, 22, 5, 24)
		})
		n.scrub.ensure()
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Text(func() string {
				a.playRev.Get()
				a.playPosRev.Get()
				n.scrub.rev.Get()
				return clock(n.scrub.at(pl))
			}).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.5)), style.Width(30))
			a.scrubber(&n.scrub, glassBar(4, 7), 14, nil).Key("notch-scrub").Style(style.Grow(1))
			ui.Text(func() string {
				a.playRev.Get()
				a.playPosRev.Get()
				n.scrub.rev.Get()
				return "-" + clock(pl.Duration()-n.scrub.at(pl))
			}).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.5)), style.Width(34), style.TextAlign(style.End))
		})
		ui.Box().Style(style.Margin(-6, 0, 0, 0)).Children(func() {
			a.transport(transportLook{color: white, dim: white.Alpha(0.4), on: appPalette.accent, size: 20, bare: true})
		})
	})
}

// helloRow says, under the housing, what the notch is, while it greets.
func (n *notch) helloRow(helloAnim, openAnim, wAnim *ui.Animated) {
	shown := func() float32 { return helloAnim.Get() * (1 - openAnim.Get()) }
	ui.Show(func() bool { return shown() >= 0.02 }, func() {
		row := ui.Row().Style(
			style.Position(style.Absolute),
			style.Top(func() float32 { n.rev.Get(); return n.h0 + 2 }),
			style.Left(func() float32 { return (max(0, wAnim.Get()) - notchHelloW) / 2 }),
			style.Width(notchHelloW), style.Padding(6, 14, 14, 20), style.Gap(12), style.Align(style.Center),
			ui.LiveOpacity(func() float32 { return max(0, shown()*1.4-0.4) }),
			ui.LivePose(func() style.Transform { return style.Transform{Y: (1 - shown()) * -8} }),
		)
		row.Children(func() {
			title, hint := T("Control playback from the notch"), T("Rest the pointer here to pause or skip")
			if !n.real {
				title, hint = T("Control playback from the top of the screen"), T("Move the pointer to the top center to pause or skip")
			}
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(title).Style(style.FontSize(13.5), style.FontWeight(700), style.SingleLine(true))
				ui.Text(hint).Style(style.FontSize(11.5), style.TextColor(white.Alpha(0.55)), style.SingleLine(true))
			})
			b := ui.ButtonBase().Key("keep").Style(style.Padding(6, 14), style.Radius(999), style.Background(appPalette.accent)).FocusRing(false).Label(T("Turn On the Notch Player"))
			b.Children(func() { ui.Text(T("Turn On")).Style(style.FontSize(12.5), style.FontWeight(600)) })
			b.OnClick(func() {
				n.keep()
			})
		})
	})
}

// idle is the notch with nothing to play: it opens on a way to the app.
func (n *notch) idle(openAnim, wAnim *ui.Animated) {
	a := n.a
	ui.Show(func() bool { return openAnim.Get() >= 0.02 }, func() {
		ui.Row().Style(
			style.Position(style.Absolute),
			style.Top(func() float32 { n.rev.Get(); return n.h0 + 4 }),
			style.Left(func() float32 { return (max(0, wAnim.Get()) - notchIdleW) / 2 }),
			style.Width(notchIdleW), style.Padding(10, 20, 14, 20), style.Gap(12), style.Align(style.Center),
			ui.LiveOpacity(func() float32 { return max(0, openAnim.Get()*1.4-0.4) }),
		).Children(func() {
			ui.Box().Style(style.Width(36), style.Height(36), style.Radius(10), style.Background(appPalette.accent), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(iconNote).Style(style.Width(18), style.Height(18), style.TextColor(white))
			})
			ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
				ui.Text(mygo.App.Name()).Style(style.FontSize(14), style.FontWeight(700))
				ui.Text(T("Not Playing")).Style(style.FontSize(12), style.TextColor(white.Alpha(0.5)))
			})
			b := ui.ButtonBase().Key("open").Style(style.Padding(6, 14), style.Radius(999), style.Background(white.Alpha(0.14))).FocusRing(false)
			b.Children(func() { ui.Text(T("Open")).Style(style.FontSize(12.5), style.FontWeight(600)) })
			b.OnClick(func() {
				a.showMain()
			})
		})
	})
}

// syncWindows syncs the notch when what plays changed.
func (a *app) syncWindows() {
	pl := a.pl
	var id string
	if tr := pl.Current(); tr != nil {
		id = tr.ID
	}
	sig := playerSig{id, pl.Playing(), pl.Loading(), pl.Shuffle(), pl.Repeat(), a.volume.Peek(), a.nowPlaying.Peek(), pl.Err()}
	if sig != a.sig {
		a.sig = sig
		if a.notch != nil {
			a.notch.syncActivity()
			a.notch.bump()
		}
		if sig.playing && !sig.loading && a.notch != nil {
			a.notch.greet()
		}
	}
	a.syncSpectrum()
}

type playerSig struct {
	track      string
	playing    bool
	loading    bool
	shuffle    bool
	repeat     player.RepeatMode
	volume     float64
	nowPlaying bool
	err        string
}
