package app

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

var white = style.RGB(255, 255, 255)

// npSpring is how Now Playing comes and goes, sliding or growing out of the
// player bar's cover and shrinking back into it, and how it springs back
// from a pull too short to close it.
var npSpring = ui.SpringOptions{Duration: 340 * time.Millisecond}

// npFade is how Now Playing comes and goes while the desktop asks for less
// motion: it fades, in place.
var npFade = ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true}

// npTVal returns the current animated openness of Now Playing (0..1).
func (a *app) npTVal() float32 {
	if a.npTAnim != nil {
		return a.npTAnim.Get()
	}
	return a.npT
}

// npState tracks Now Playing opening and closing, and returns reactive readers
// for whether it is open and whether it has come to rest, open or closed.
func (a *app) npState() (*ui.Memo[bool], *ui.Signal[bool]) {
	open := ui.NewMemo(func() bool {
		a.playRev.Get()
		return a.nowPlaying.Get() && a.pl.Current() != nil
	})
	settled := ui.NewSignal(!open.Peek())
	ui.Watch(open.Get, func(on, _ bool) {
		if on != a.npOpen {
			a.npOpen = on
			// The window buttons light over its dark backdrop, and as the
			// theme over the pages (Windows).
			if a.win != nil {
				buttons := mygo.ThemeSystem
				if on {
					buttons = mygo.ThemeDark
				}
				a.win.SetWindowButtonsTheme(buttons)
			}
		}
		if rest := a.npAtRest(on); rest != settled.Peek() {
			settled.Set(rest)
		}
	})
	return open, settled
}

// npAtRest reports whether Now Playing showed at rest: all open, with
// nothing pulling on it, or all gone.
func (a *app) npAtRest(open bool) bool {
	if open {
		return a.npT >= 1 && a.npShift == 0 && !a.npHeld
	}
	return a.npT <= 0
}

// nowPlayingLayer holds Now Playing over the whole window. It slides up
// from below the window as it opens, as it is, and back down out of it as
// it closes; with less motion, it only fades. Growing out of the cover, an
// experiment the listener turns on, it grows out of the cover in the
// player bar as it opens, a card that takes the window, the cover flying
// out of the bar to its place, and shrinks back into it as it closes.
// Pulled down, it follows the pointer, growing out of the cover smaller and
// rounder the farther it goes, and let go far or fast enough it falls the
// rest of the way; otherwise it springs back.
func (a *app) nowPlayingLayer(open *ui.Memo[bool], settled *ui.Signal[bool]) {
	c := ui.Current()
	sz := c.Size()
	initT := float32(0)
	if open.Peek() {
		initT = 1
	}
	tAnim := ui.NewAnimated(initT, ui.Animation{Spring: npSpring})
	pullAnim := ui.NewAnimated(0, ui.Animation{Spring: npSpring})
	heldSig := ui.NewSignal(false)
	a.npTAnim = tAnim
	a.npT = initT
	ui.OnCleanup(func() {
		if a.npTAnim == tAnim {
			a.npTAnim = nil
		}
	})

	ui.Watch(open.Get, func(on, _ bool) {
		reduce := c.Preferences().ReduceMotion
		a.npStill = reduce || !a.settings.GrowFromCover
		anim := ui.Animation{Spring: npSpring}
		if reduce {
			anim = npFade
		}
		if on {
			tAnim.Animate(1, anim)
		} else {
			tAnim.Animate(0, anim)
		}
	})

	// Keep a.npT, a.npShift, a.npHeld and settled in sync with the animations.
	ui.Watch(func() [3]float32 {
		return [3]float32{tAnim.Get(), pullAnim.Get(), b2f(heldSig.Get())}
	}, func(v, _ [3]float32) {
		a.npT, a.npShift, a.npHeld = v[0], v[1], v[2] != 0
		rest := a.npAtRest(open.Peek())
		if rest != settled.Peek() {
			settled.Set(rest)
		}
		if !open.Peek() && v[0] <= 0 {
			a.queueAt, a.wallState.track = -1, ""
		}
	})

	// Track pull-down gesture to dismiss Now Playing.
	var dragDown bool
	var lastY float32
	var lastAt time.Time
	var velY float32

	visible := func() bool {
		a.playRev.Get()
		return a.pl.Current() != nil && (open.Get() || tAnim.Get() > 0.001)
	}

	layer := ui.Box().Key("now-playing-layer").Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Invisible(func() bool { return !visible() }),
		ui.LiveOpacity(func() float32 {
			if !visible() {
				return 0
			}
			a.npStill = c.Preferences().ReduceMotion || !a.settings.GrowFromCover
			if c.Preferences().ReduceMotion {
				return max(tAnim.Get(), 0)
			}
			return 1
		}),
		ui.LivePose(func() style.Transform {
			if !visible() {
				return style.Transform{}
			}
			t := tAnim.Get()
			shift := pullAnim.Get()
			h := sz.Get().Height
			a.npStill = c.Preferences().ReduceMotion || !a.settings.GrowFromCover
			slide := a.npStill && !c.Preferences().ReduceMotion
			if slide {
				k := 1 - clamp01(t)
				if k > 0 || shift != 0 {
					return style.Transform{Y: h*k + shift}
				}
				return style.Transform{}
			}
			if !a.npStill && shift != 0 && h > 0 {
				pulled := clamp01(shift / h)
				sc := 1 - 0.12*pulled
				return style.Transform{Scale: sc, Y: shift}
			}
			return style.Transform{}
		}),
		style.Origin(0.5, 0),
		style.Dynamic(func() style.Attr {
			if !visible() {
				return style.Attr{}
			}
			a.npStill = c.Preferences().ReduceMotion || !a.settings.GrowFromCover
			if a.npStill {
				return style.Attr{}
			}
			t := tAnim.Get()
			shift := pullAnim.Get()
			k := 1 - clamp01(t)
			if k == 0 && shift == 0 {
				return style.Attr{}
			}
			s := sz.Get()
			from := a.npFromRect(s.Width, s.Height)
			radius := npFromRadius*k + 28*clamp01(shift/120)
			return style.ClipInset(style.Inset{
				Top:    from.Y * k,
				Right:  (s.Width - from.X - from.W) * k,
				Bottom: (s.Height - from.Y - from.H) * k,
				Left:   from.X * k,
				Radius: radius,
			})
		}),
	).PassThrough(func() bool { return !open.Get() })

	layer.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 || !open.Peek() {
				return
			}
			dragDown = true
			lastY = ev.Window.Y
			lastAt = c.Now()
			velY = 0
			a.npPull = 0
		case ui.PointerMove:
			if !dragDown || !open.Peek() {
				return
			}
			dy := ev.Window.Y - lastY
			now := c.Now()
			if dt := now.Sub(lastAt).Seconds(); dt > 0 {
				velY = dy / float32(dt)
			}
			lastY, lastAt = ev.Window.Y, now
			a.npPull += dy
			if !heldSig.Peek() && math.Abs(float64(a.npPull)) > 6 {
				heldSig.Set(true)
			}
			if heldSig.Peek() {
				h := sz.Peek().Height
				pullAnim.Jump(ui.Rubberband(a.npPull, 0, h, h))
			}
		case ui.PointerRelease, ui.PointerCancel:
			if !dragDown {
				return
			}
			wasHeld := heldSig.Peek()
			dragDown = false
			if wasHeld {
				heldSig.Set(false)
				if c.Now().Sub(lastAt) > 100*time.Millisecond {
					velY = 0
				}
				h := sz.Peek().Height
				if open.Peek() && (a.npPull > h*0.2 || a.npPull > 24 && velY > 700) {
					a.nowPlaying.Set(false)
				}
				a.npPull = 0
				pullAnim.Set(0)
			}
		}
	})

	layer.Children(func() {
		ui.Show(visible, func() {
			a.nowPlayingView()
		})
	})
}

// npFromRect is the player bar's cover, in a window w by h, that Now
// Playing grows out of: where the bar last showed it, or where the bar
// would, before it has.
func (a *app) npFromRect(w, h float32) ui.Rect {
	if a.npFromEl.Valid() {
		if b := a.npFromEl.Bounds(); b.W > 0 {
			a.npFrom = b
			a.npFromWin = ui.Size{Width: w, Height: h}
			return b
		}
	}
	if a.npFrom.W > 0 && (a.npFromWin.Width == 0 || a.npFromWin == (ui.Size{Width: w, Height: h})) {
		return a.npFrom
	}
	return ui.Rect{X: sidebarWidth + 21, Y: h - (playerBarHeight+48)/2, W: 48, H: 48}
}

// npMorph moves e, a cover of Now Playing, out of the player bar's cover
// to its place as Now Playing opens, and back into it as it closes: the
// song in the bar grows into the view.
func (a *app) npMorph(e ui.Element) ui.Element {
	sz := ui.Current().Size()
	elSz := e.Size()
	return e.Style(
		style.Origin(0, 0),
		ui.LivePose(func() style.Transform {
			t := a.npTVal()
			if t >= 1 || a.npStill {
				return style.Transform{}
			}
			_ = elSz.Get()
			b := e.LayoutBounds()
			if b.W <= 0 {
				return style.Transform{}
			}
			s := sz.Get()
			from := a.npFromRect(s.Width, s.Height)
			k := 1 - t
			sc := 1 + (from.W/b.W-1)*k
			return style.Transform{
				Scale: sc,
				X:     (from.X - b.X) * k,
				Y:     (from.Y - b.Y) * k,
			}
		}),
	)
}

// npRadius is the corner radius, r at rest, of a cover size across that
// npMorph moves: its corners, shrinking with it, stay as round on screen
// as they are on its way to the bar's cover's, and are that round as it
// gets there, rather than going sharp and rounding at once as the bar's
// cover takes its place.
func (a *app) npRadius(r, size float32) float32 {
	t := a.npTVal()
	if t >= 1 || a.npStill {
		return r
	}
	var s ui.Size
	if a.uiCtx != nil {
		if c := a.uiCtx.Load(); c != nil {
			s = c.Size().Get()
		}
	}
	if s.Width == 0 {
		s = ui.Size{Width: 1180, Height: 780}
	}
	k := 1 - clamp01(t)
	sc := 1 + (a.npFromRect(s.Width, s.Height).W/size-1)*k // as npMorph scales it
	return min(lerp(r, npFromRadius, k)/sc, size/2)
}

// npFromRadius is the corner radius of the player bar's cover.
const npFromRadius = 8

// npRise fades e in and lifts it into place as Now Playing opens, once the
// cover is on its way: the nth of the things that do, one after another,
// going again the other way as it closes.
func (a *app) npRise(e ui.Element, n int) ui.Element {
	from := 0.3 + 0.07*float32(n)
	return e.Style(
		ui.LiveOpacity(func() float32 {
			t := a.npTVal()
			if t >= 1 || a.npStill {
				return 1
			}
			return smoothstep(from, from+0.4, t)
		}),
		ui.LivePose(func() style.Transform {
			t := a.npTVal()
			if t >= 1 || a.npStill {
				return style.Transform{}
			}
			k := smoothstep(from, from+0.4, t)
			return style.Transform{Y: 24 * (1 - k)}
		}),
	)
}

// nowPlayingView fills the window with what plays: its cover over a slow
// drift of its own colors, the controls, and lyrics that follow the song.
func (a *app) nowPlayingView() {
	c := ui.Current()
	pl := a.pl
	sz := c.Size()

	curArt := func() (*artwork, style.Color) {
		a.playRev.Get()
		if a.art != nil {
			a.art.rev.Get()
		}
		tr := pl.Current()
		var art *artwork
		if tr != nil {
			art = a.art.getHigh(sized(tr.Album.ImageURL, 600), true)
		}
		// The colors stay the last song's while its cover loads, rather than
		// going gray between the two.
		shown := art
		if art == nil && tr != nil && tr.Album.ImageURL != "" {
			shown = a.npArt
		}
		a.npArt = shown
		tint := style.RGB(120, 120, 130)
		if shown != nil && !shown.failed {
			tint = shown.tint
		}
		return shown, tint
	}
	accentFn := func() style.Color {
		_, tint := curArt()
		return tint.Mix(white, 0.45)
	}
	artOnlyFn := func() *artwork {
		a.playRev.Get()
		if a.art != nil {
			a.art.rev.Get()
		}
		tr := pl.Current()
		if tr == nil {
			return nil
		}
		return a.art.getHigh(sized(tr.Album.ImageURL, 600), true)
	}

	pointerIn := ui.NewSignal(false)
	root := ui.Box().Key("now-playing").Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Background(func() style.Color {
			bg := style.Hex("#0b0b0d")
			if t := a.npTVal(); t < 1 && !a.npStill {
				return bg.Alpha(smoothstep(0, 0.35, t))
			}
			return bg
		}),
		style.TextColor(white),
	).OnHover(pointerIn.Set)

	root.Children(func() {
		// Its colors bloom out of the bar's cover as it opens.
		bloom := ui.Box().Key("bloom").Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
			ui.LiveOpacity(func() float32 {
				if t := a.npTVal(); t < 1 && !a.npStill {
					return smoothstep(0.05, 0.55, t)
				}
				return 1
			}),
			ui.LivePose(func() style.Transform {
				if t := a.npTVal(); t < 1 && !a.npStill {
					sc := 1 + 0.3*(1-clamp01(t))
					return style.Transform{Scale: sc}
				}
				return style.Transform{}
			}),
		).PassThrough(true)
		bloom.Children(func() { a.backdrop(curArt) })

		// The bodies of the panes in a layer of their own, over the backdrop.
		ui.Box().Key("np-bodies").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).Children(func() {
			ui.DynamicOn(func() string { return npBodyKind(a.npPane.Get()) }, func(kind string) {
				body := ui.Column().Key(kind).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0))
				a.paneFade(body)
				body.Children(func() {
					if kind == "cover-body" {
						a.nowPlayingCoverBody(artOnlyFn, accentFn, sz)
						return
					}
					a.nowPlayingBody(artOnlyFn, accentFn, sz, pointerIn)
				})
			})
		})
		a.npChrome(sz, pointerIn)
	})
}

// npBodyKind is the body of Now Playing that shows pane: the stage's, the
// wall's, or the cover's beside the lyrics or Up Next.
func npBodyKind(pane int) string {
	switch pane {
	case paneStage:
		return "stage-body"
	case paneWall:
		return "wall-body"
	}
	return "cover-body"
}

// paneFade crosses e, a pane of Now Playing or the body that holds it, over
// to the one taking its place as another tab is chosen, once Now Playing is
// open; its way in is its own. With less motion, they change at once.
func (a *app) paneFade(e ui.Element) {
	c := ui.Current()
	if a.npT < 1 || ui.Untrack(func() bool { return c.Preferences().ReduceMotion }) {
		return
	}
	e.Style(
		style.Enter(style.Opacity(0)),
		style.Exit(style.Opacity(0)),
		ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut}}),
	)
}

// npChrome is what every pane of Now Playing has in the same place, over
// whichever shows, and which stays as they cross: the top strip, which
// drags the window, with the chevron that closes the view, the tabs, and
// what the lyrics show under their lines. They show only while the pointer
// is in the window.
func (a *app) npChrome(sz ui.Reader[ui.Size], pointerIn ui.Reader[bool]) {
	a.npRise(ui.Row().Key("top-strip").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(topBar()), style.Justify(style.Center), style.Align(style.Center)).DragWindow(), 0).Children(func() {
		reveal(ui.Box().Key("close-reveal"), pointerIn).Children(func() {
			bareIconButton(iconDown, 22, white.Alpha(0.7), T("Close")).Key("close").OnClick(func() {
				a.nowPlaying.Set(false)
			})
		})
	})
	a.npRise(npTabsRow(sz), 0).Children(func() {
		reveal(ui.Row().Key("tabs-reveal").Style(style.Gap(6), style.Align(style.Center)), pointerIn).Children(func() {
			a.paneTabs()
			ui.Show(func() bool { return a.npPane.Get() == paneStage }, func() {
				a.stageStyleButton()
			})
		})
	})
	// Level with the tabs, at the other side: over the lyrics, and where
	// the stage and the wall end, which show them too.
	ui.Show(func() bool { return a.npPane.Get() != paneQueue }, func() {
		a.npRise(ui.Row().Key("lyrics-tools").Style(
			style.Position(style.Absolute), style.Top(topBar()),
			style.Right(func() float32 { return npSideX(sz.Get().Width) }),
			style.Height(npTabsHeight), style.Align(style.Center),
		), 0).Children(func() {
			reveal(ui.Row().Key("lyrics-tools-reveal").Style(style.Align(style.Center)), pointerIn).Children(func() {
				a.lyricsExtraButton()
			})
		})
	})
}

func (a *app) nowPlayingBody(artFn func() *artwork, accentFn func() style.Color, sz ui.Reader[ui.Size], pointerIn ui.Reader[bool]) {
	paneKind := a.npPane.Peek()
	if paneKind != paneQueue {
		a.queueAt = -1
	}
	if paneKind != paneWall {
		a.wallState.track = ""
	}
	// Room for the top strip, which is over the body (npChrome).
	ui.Box().Style(style.Height(topBar()))
	if paneKind == paneStage {
		// The stage takes the whole view: the lyrics are the show, the
		// controls a slim bar at the foot.
		a.stage(accentFn)
		a.stageBar(artFn, accentFn)
		return
	}
	// The wall takes the whole view too, under the song playing.
	a.wallPane(artFn, accentFn, sz, pointerIn)
}

func (a *app) nowPlayingCoverBody(artFn func() *artwork, accentFn func() style.Color, sz ui.Reader[ui.Size]) {
	pl := a.pl
	a.wallState.track = ""
	// Room for the top strip, which is over the body (npChrome).
	ui.Box().Style(style.Height(topBar()))

	type coverLayout struct {
		side, coverSize, coverSunk, padX float32
	}
	lay := ui.NewMemo(func() coverLayout {
		s := sz.Get()
		w, h := s.Width, s.Height
		side := float32(math.Min(float64(w)*0.36, 440))
		// The cover leaves room above it for the tabs, starting as far
		// under them as the wall's song does.
		coverRoom := h - 436
		coverSize := max(120, min(side, coverRoom))
		// In a window taller than the cover grows, the column is shorter
		// than the window by what the cover falls short of its room, and,
		// centred, sits half of that lower.
		coverSunk := (coverRoom - coverSize) / 2
		// The column is as wide as the cover, for the cover, what plays
		// and the tabs over it to start at one edge, but wide enough for
		// the controls.
		side = max(coverSize, 280)
		return coverLayout{side: side, coverSize: coverSize, coverSunk: coverSunk, padX: npSideX(w)}
	})

	paneTop := ui.NewSignal(a.npPaneTop)
	var coverTopEl, paneEl ui.Element

	ui.Row().Style(
		style.Grow(1), style.Gap(72), style.Align(style.Stretch),
		style.Dynamic(func() style.Attr {
			padX := lay.Get().padX
			return style.Padding(0, padX, 44, padX)
		}),
	).Children(func() {
		ui.Column().Style(
			style.Width(func() float32 { return lay.Get().side }),
			style.Justify(style.Center), style.Gap(0),
		).Children(func() {
			coverTopEl = ui.Box().Key("cover-top").Style(style.Height(0))
			// The cover flies out of the bar's as Now Playing opens. Kept
			// smaller than the column by a short window, it centers on
			// what's under it.
			coverSizeFn := func() float32 { return lay.Get().coverSize }
			a.npMorph(ui.Box().Key("cover-morph").Style(
				style.Width(coverSizeFn), style.Height(coverSizeFn),
				style.Dynamic(func() style.Attr {
					l := lay.Get()
					if l.coverSize < l.side {
						return style.AlignSelf(style.Center)
					}
					return style.AlignSelf(style.Start)
				}),
			)).Children(func() {
				a.npCover(artFn, coverSizeFn)
			})

			// Every row of the column starts at the cover's left and ends
			// at its right. The station first, over what plays, and beside
			// that the buttons that keep it, level with its two lines.
			a.npRise(ui.Column().Style(style.Margin(32, 0, 14, 0)), 1).Children(func() {
				ui.DynamicOn(func() string {
					a.playRev.Get()
					return a.station()
				}, func(r string) {
					if r != "" {
						a.radioChip(r)
					}
				})
				ui.DynamicOn(func() string {
					a.playRev.Get()
					if tr := pl.Current(); tr != nil {
						return tr.ID
					}
					return ""
				}, func(id string) {
					tr := pl.Current()
					if tr == nil {
						return
					}
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						names := ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2), style.Margin(0, 6, 0, 0))
						namesSize := names.Size()
						names.Children(func() {
							fadingTitle(tr.Name, 23, 700, namesSize)
							a.artistLinks(tr, white.Alpha(0.62), white, true).Style(style.FontSize(16), style.FontWeight(500), style.SingleLine(true))
						})
						a.likeButtonAs(tr, 16, white.Alpha(0.92), glassLook).Key("like")
						a.songMenuAs(tr, 16, white.Alpha(0.92), glassLook).Key("menu")
					})
				})
			})
			// Taller than it looks, for the pointer, over the rows beside it.
			a.npRise(a.scrubber(&a.npScrub, glassBar(6, 10), 24, func() style.Color { return accentFn().Mix(white, 0.35) }).Key("np-scrub").Style(style.Margin(-3, 0)), 2)
			// As tall with the quality's badge as without it: the badge goes
			// while the next song loads, and the column would move with it.
			a.npRise(ui.Row().Style(style.Height(18), style.Margin(4, 0, 0, 0), style.Align(style.Center)), 2).Children(func() {
				scrubTime(func() string {
					a.playRev.Get()
					a.playPosRev.Get()
					return clock(a.npScrub.at(pl))
				}, a.npScrub.isActive).Key("elapsed").Style(style.FontSize(11.5))
				ui.Spacer()
				ui.DynamicOn(func() [2]string {
					a.playRev.Get()
					st := pl.Stream()
					l := qualityLabel(st)
					if l == "" {
						return [2]string{}
					}
					return [2]string{l, streamSpec(st)}
				}, func(k [2]string) {
					if k[0] != "" {
						glassBadge(pl.Stream())
					}
				})
				ui.Spacer()
				scrubTime(func() string {
					a.playRev.Get()
					a.playPosRev.Get()
					stalled := a.playStalled != nil && a.playStalled.Get()
					if pl.Loading() {
						if stalled {
							return T("Slow connection…")
						}
						return T("Buffering…")
					}
					return "-" + clock(pl.Duration()-a.npScrub.at(pl))
				}, a.npScrub.isActive).Key("remaining").Style(style.FontSize(11.5))
			})
			a.npRise(ui.Box().Style(style.Margin(16, 0, 11, 0)), 3).Children(func() {
				a.transport(transportLook{color: white, onFn: func() style.Color { return glassInk(accentFn()) }, size: 28, glass: true, spread: true})
			})
			a.npRise(ui.Box(), 4).Children(func() {
				a.volumeSlider(glassBar(4, 7).dimmed(), white.Alpha(0.6))
			})
		})

		paneEl = ui.Column().Key("pane").Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		paneSz := paneEl.Size()
		a.npRise(paneEl, 2)
		ui.Watch(func() [2]ui.Size {
			return [2]ui.Size{paneSz.Get(), sz.Get()}
		}, func(v, _ [2]ui.Size) {
			if v[0].Height <= 0 || !coverTopEl.Valid() || !paneEl.Valid() {
				return
			}
			coverTop := coverTopEl.LayoutBounds().Y
			b := paneEl.LayoutBounds()
			if b.H > 0 && coverTop > 0 {
				if top := max(coverTop-lay.Peek().coverSunk-b.Y, npTabsHeight+8); top != a.npPaneTop {
					a.npPaneTop = top
					paneTop.Set(top)
				}
			}
		})
		paneEl.Children(func() {
			ui.Box().Style(style.Height(paneTop))
			// The lyrics and Up Next cross beside the cover, which stays.
			ui.DynamicOn(a.npPane.Get, func(pane int) {
				if pane != paneQueue {
					a.queueAt = -1
				}
				inner := ui.Column().Key(pane).Style(style.Grow(1), style.Basis(0), style.MinHeight(0))
				a.paneFade(inner)
				inner.Children(func() {
					switch pane {
					case paneLyrics:
						a.lyricsPane()
					default:
						a.queuePane()
					}
				})
			})
		})
	})
}

// npMaxWidth is how wide the cover and the pane beside it go, at most.
const npMaxWidth = 1280

// npSideX is how far in from the sides of a view w wide the cover and the
// pane beside it are: in a wide window they keep together in the middle,
// rather than the pane taking all the width the cover leaves.
func npSideX(w float32) float32 {
	return max(72, (w-npMaxWidth)/2)
}

// npTabsHeight is how tall the row of Now Playing's tabs is, for what is
// under it to start below it.
const npTabsHeight = 28

// npTabsRow is the row of Now Playing's tabs, in the same place for every
// pane, so that they stay put going from one to another: at the top, level
// with the cover's left. They start from the left, so that only the last,
// the comments, moves as its count changes.
func npTabsRow(sz ui.Reader[ui.Size]) ui.Element {
	return ui.Row().Key("tabs").Style(
		style.Position(style.Absolute), style.Top(topBar()),
		style.Left(func() float32 { return npSideX(sz.Get().Width) }),
		style.Height(npTabsHeight), style.Gap(6), style.Align(style.Center),
	)
}

// reveal fades e in while the pointer is in the window, and out when it
// leaves.
func reveal(e ui.Element, shown ui.Reader[bool]) ui.Element {
	op := ui.AnimateTo(func() float32 {
		if shown.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 200 * time.Millisecond})
	return e.Style(ui.LiveOpacity(op))
}

// lyricsPaneChosen is the pane of lyrics the listener chose last: what
// the app starts on, before the player is made.
func (a *app) lyricsPaneChosen() int {
	if a.settings.LyricsStage {
		return paneStage
	}
	return paneLyrics
}

// The panes of Now Playing.
const (
	paneLyrics = iota
	paneQueue
	paneStage
	paneWall
)

// npTab is a tab of Now Playing: its pane, and what it says.
type npTab struct {
	pane  int
	label string
}

// npTabs returns the tabs of Now Playing, in order, for what plays: ⌘1
// chooses the first, ⌘2 the second, and on.
func (a *app) npTabs() []npTab {
	return []npTab{{paneLyrics, T("Lyrics")}, {paneStage, T("Stage")}, {paneQueue, T("Up Next")}, {paneWall, T("Wall")}}
}

func (a *app) paneTabs() {
	for _, t := range a.npTabs() {
		a.paneTab(t.pane, t.label)
	}
}

// choosePane shows pane i in Now Playing, remembering lyrics or the stage,
// whichever was chosen, for the next song.
func (a *app) choosePane(i int) {
	a.npPane.Set(i)
	if (i == paneLyrics || i == paneStage) && a.settings.LyricsStage != (i == paneStage) {
		a.settings.LyricsStage = i == paneStage
		a.settings.save()
		a.bumpSettings()
	}
}

// radioChip says which radio plays, over the title, on a slip of glass: a
// click on it, or on its cross, leaves the radio, playing on the song.
func (a *app) radioChip(name string) {
	exit := Tf("Leave %s", radioLabel(name))
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	chip := ui.ButtonBase().Key("radio-chip").Style(
		style.Height(22), style.Gap(5), style.Padding(0, 7, 0, 8), style.Margin(0, 0, 8, 0),
		style.Radius(999), style.Align(style.Center), style.AlignSelf(style.Start),
	).FocusRing(false).Label(exit).Tooltip(exit).OnHover(hovered.Set).OnPress(pressed.Set)
	fg := ui.AnimateColorTo(func() style.Color {
		if pressed.Get() || hovered.Get() {
			return white
		}
		return white.Alpha(0.78)
	}, ui.Animation{Duration: hoverFade})
	glassOn(chip, func() style.Color {
		switch {
		case pressed.Get():
			return glassPress
		case hovered.Get():
			return glassHover
		default:
			return style.Transparent
		}
	}, true).Style(style.TextColor(fg.Get))
	chip.Children(func() {
		ui.Icon(iconRadio).Style(style.Width(12), style.Height(12))
		ui.Text(radioLabel(name)).Style(style.FontSize(11.5), style.FontWeight(600), style.LetterSpacing(0.2), style.SingleLine(true))
		ui.Icon(iconX).Style(style.Width(10), style.Height(10), style.Opacity(func() float32 {
			if pressed.Get() || hovered.Get() {
				return 1
			}
			return 0.55
		}))
	})
	chip.OnClick(func() {
		a.exitRadio()
	})
}

// qualityBadge marks a lossless stream, as it plays, with the badge of an
// album's page (traitBadge): Hi-Res Lossless past 48 kHz, as Apple Music
// has it, and Lossless up to that, or where the rate isn't known, whichever
// level it was asked at. A song's Dolby Atmos version, played as either of
// its stereo versions, has Dolby Atmos's. Its tooltip says what the stream
// is. The other AAC has none.
func qualityBadge(st *music.Stream, color style.Color) {
	if label := qualityLabel(st); label != "" {
		traitBadge(label, color).Style(style.NoShrink(true)).Tooltip(streamSpec(st))
	}
}

// qualityLabel is what the badge of a stream says, or "" for one without a
// badge: Dolby Atmos, lossless, or Hi-Res above 48 kHz.
func qualityLabel(st *music.Stream) string {
	switch {
	case st == nil:
		return ""
	case music.IsAtmos(st.Quality):
		return traitAtmos
	case !music.IsLossless(st.Quality):
		return ""
	case st.SampleRate > 48000:
		return traitHiRes
	}
	return traitLosless
}

// streamSpec says what a stream with a badge is, as 24-bit/96 kHz ALAC, or
// a Dolby Atmos version's as binaural rendering, AAC, 256 kbps; "" where
// the source doesn't know.
func streamSpec(st *music.Stream) string {
	if music.IsAtmos(st.Quality) {
		how := T("Binaural rendering")
		if st.Quality == music.AtmosQualities[music.AtmosSpeakers] {
			how = T("Stereo downmix")
		}
		if st.BitRate <= 0 {
			return how + " · AAC"
		}
		return Tf("%s · AAC · %d kbps", how, st.BitRate/1000)
	}
	if st.SampleRate <= 0 || st.BitDepth <= 0 {
		return ""
	}
	khz := strconv.FormatFloat(float64(st.SampleRate)/1000, 'f', -1, 64)
	return Tf("%d-bit/%s kHz ALAC", st.BitDepth, khz)
}

// stageBar is the slim bar along the foot of the stage: what plays, where
// it is, and the controls.
func (a *app) stageBar(artFn func() *artwork, accentFn func() style.Color) {
	pl := a.pl
	ui.Column().Style(style.Padding(0, 48, 28, 48), style.Gap(10)).Children(func() {
		a.npRise(a.scrubber(&a.npScrub, glassBar(5, 8), 16, func() style.Color { return accentFn().Mix(white, 0.35) }).Key("stage-scrub"), 2)
		ui.Row().Style(style.Gap(14), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(func() string {
					a.playRev.Get()
					if tr := pl.Current(); tr != nil {
						return tr.ID
					}
					return ""
				}, func(id string) {
					tr := pl.Current()
					if tr == nil || id == "" {
						return
					}
					trCopy := *tr
					rFn := func() float32 { return a.npRadius(8, 44) }
					in := artIn(func() *ui.Bitmap { return bitmap(artFn()) })
					cov := a.npMorph(ui.Box().Key(trCopy.ID).Style(
						style.Width(44), style.Height(44), style.Radius(rFn),
						style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
						style.Background(func() style.Color {
							if in.Get() < 1 {
								return white.Alpha(0.08)
							}
							return style.Transparent
						}),
					))
					cov.Children(func() {
						ui.Show(func() bool { return in.Get() < 1 }, func() {
							ui.Icon(iconNote).Style(
								style.Width(15), style.Height(15), style.TextColor(white.Alpha(0.32)),
								ui.LiveOpacity(func() float32 { return clamp01(1 - in.Get()) }),
							)
						})
						ui.Show(func() bool { return bitmap(artFn()) != nil }, func() {
							ui.Image(func() ui.ImageSource { return bitmap(artFn()) }).Fit(ui.Cover).Style(
								style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
								style.Radius(rFn),
								ui.LiveOpacity(in),
							)
						})
					})
					// All but the cover, which flies to the bar's, fade as the
					// rest of Now Playing does.
					a.npRise(ui.Row().Style(style.Shrink(1), style.MinWidth(0), style.Gap(12), style.Align(style.Center)), 3).Children(func() {
						ui.Column().Style(style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Text(trCopy.Name).Style(style.FontSize(14), style.FontWeight(700), style.SingleLine(true))
							a.artistLinks(&trCopy, white.Alpha(0.55), white).Style(style.FontSize(12), style.SingleLine(true))
						})
						a.likeButtonAs(&trCopy, 14, white.Alpha(0.92), glassLook).Key("like")
						a.songMenuAs(&trCopy, 14, white.Alpha(0.92), glassLook).Key("menu").Style(style.Margin(0, 0, 0, -4))
					})
				})
			})
			a.npRise(ui.Row(), 3).Children(func() {
				a.transport(transportLook{color: white, onFn: func() style.Color { return glassInk(accentFn()) }, size: 22, glass: true})
			})
			a.npRise(ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Justify(style.End)), 4).Children(func() {
				scrubTime(func() string {
					a.playRev.Get()
					a.playPosRev.Get()
					return clock(a.npScrub.at(pl)) + " / " + clock(pl.Duration())
				}, a.npScrub.isActive).Key("stage-time").Style(style.FontSize(11.5))
			})
		})
	})
}

func (a *app) paneTab(i int, label string) {
	hovered := ui.NewSignal(false)
	active := func() bool { return a.npPane.Get() == i }
	bg := ui.AnimateColorTo(func() style.Color {
		if active() {
			return white.Alpha(0.14)
		}
		if hovered.Get() {
			return white.Alpha(0.06)
		}
		return style.Transparent
	}, ui.Animation{Duration: 120 * time.Millisecond})
	b := ui.ButtonBase().Key(i).Style(
		style.Padding(6, 14), style.Radius(999), style.Background(bg.Get),
	).FocusRing(false).Label(label).OnHover(hovered.Set).OnClick(func() {
		a.choosePane(i)
	})
	b.Children(func() {
		ui.Text(label).Style(
			style.FontSize(13), style.FontWeight(600),
			style.TextColor(func() style.Color {
				if active() {
					return white
				}
				return white.Alpha(0.55)
			}),
		)
	})
}

// queueItems is songItems for a row of the queue, with what takes it out of
// the queue first if it is still to play, as Apple Music's Up Next has.
func (a *app) queueItems(tr *music.Track, i int, toPlay bool) func(m *ui.Menu) {
	rest := a.songItems(tr, "")
	if !toPlay {
		return rest
	}
	id := tr.ID
	return func(m *ui.Menu) {
		// The queue may have changed while the menu was open: only the
		// song the menu was opened on goes.
		m.Item(T("Remove from Up Next")).OnClick(func() {
			if q := a.pl.Queue(); i < len(q) && q[i].ID == id {
				a.pl.Remove(i)
			}
		})
		m.Separator()
		rest(m)
	}
}

// queueAutoplayItems is songItems for a candidate AutoPlay row, offering to
// remove it from Up Next first.
func (a *app) queueAutoplayItems(tr *music.Track, i int) func(m *ui.Menu) {
	rest := a.songItems(tr, "")
	id := tr.ID
	return func(m *ui.Menu) {
		m.Item(T("Remove from Up Next")).OnClick(func() {
			if ap := a.pl.AutoplayQueue(); i < len(ap) && ap[i].ID == id {
				a.pl.RemoveAutoplay(i)
			}
		})
		m.Separator()
		rest(m)
	}
}

// queuePane lists the whole queue in play order, the track playing marked
// among the others: a click plays one there, and the list stays as it is.
// Clear and AutoPlay sit below it on glass, followed by AutoPlay's candidates
// while AutoPlay is active.
func (a *app) queuePane() {
	c := ui.Current()
	pl := a.pl
	sz := c.Size()

	type queueKind uint8
	const (
		queueTrack queueKind = iota
		queueFooter
		queueAutoplayHeader
		queueAutoplayTrack
	)
	type queueEntry struct {
		kind queueKind
		idx  int // index into pl.Queue() or pl.AutoplayQueue()
		id   string
	}
	var curTracks []music.Track
	var curAutoplay []music.Track
	entriesFn := func() []queueEntry {
		a.playRev.Get()
		a.settingsRev.Get()
		order, _ := pl.PlayOrder()
		tracks := pl.Queue()
		auto := pl.AutoplayQueue()
		autoLoading := pl.AutoplayLoading()
		curTracks = tracks
		curAutoplay = auto

		showAuto := len(auto) > 0 || autoLoading
		capN := len(order) + 1
		if showAuto {
			capN += 1 + len(auto)
		}
		entries := make([]queueEntry, 0, capN)
		for _, idx := range order {
			id := ""
			if idx >= 0 && idx < len(tracks) {
				id = tracks[idx].ID
			}
			entries = append(entries, queueEntry{kind: queueTrack, idx: idx, id: id})
		}
		entries = append(entries, queueEntry{kind: queueFooter, idx: -1, id: "autoplay"})
		if showAuto {
			entries = append(entries, queueEntry{kind: queueAutoplayHeader, idx: -2, id: "autoplay-head"})
			for j, tr := range auto {
				entries = append(entries, queueEntry{kind: queueAutoplayTrack, idx: j, id: tr.ID})
			}
		}
		return entries
	}

	queue := ui.List(entriesFn, func(e queueEntry) queueEntry { return e }, func(e queueEntry, _ ui.ListRow) {
		switch e.kind {
		case queueFooter:
			a.queueFoot()
			return
		case queueAutoplayHeader:
			a.autoplayHead()
			return
		case queueAutoplayTrack:
			j := e.idx
			if j < 0 || j >= len(curAutoplay) {
				return
			}
			tr := curAutoplay[j]
			id := tr.ID
			hovered := ui.NewSignal(false)
			attrs := []style.Attr{
				style.Height(58), style.Padding(0, 10, 0, 10), style.Gap(14), style.Radius(12), style.Align(style.Center),
				style.Background(func() style.Color {
					if hovered.Get() {
						return white.Alpha(0.08)
					}
					return style.Transparent
				}),
			}
			if tr.Unavailable {
				attrs = append(attrs, ui.LiveOpacity(0.4))
			}
			row := ui.ButtonBase().Key(e).Style(attrs...).FocusRing(false).Label(tr.Name).
				OnHover(hovered.Set).
				ContextMenu(func(m *ui.Menu) {
					if ap := pl.AutoplayQueue(); j < len(ap) && ap[j].ID == id {
						a.queueAutoplayItems(&ap[j], j)(m)
					}
				})
			row.Children(func() {
				a.cover(tr.Album.ImageURL, 96, 42, 7)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					ui.Text(tr.Name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
					a.artistLinks(&tr, white.Alpha(0.55), white).Style(style.FontSize(12.5), style.SingleLine(true))
				})
				ui.Text(clock(tr.Length())).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.4)))
			})
			row.OnClick(func() {
				if tr.Unavailable {
					return
				}
				if ap := pl.AutoplayQueue(); j < len(ap) && ap[j].ID == id {
					pl.PlayAutoplay(j)
				}
			})
			return
		}
		i := e.idx
		if i < 0 || i >= len(curTracks) {
			return
		}
		tr := curTracks[i]
		hovered := ui.NewSignal(false)
		isPlaying := func() bool {
			a.playRev.Get()
			order, at := pl.PlayOrder()
			return at >= 0 && at < len(order) && order[at] == i
		}
		attrs := []style.Attr{
			style.Height(58), style.Padding(0, 10, 0, 10), style.Gap(14), style.Radius(12), style.Align(style.Center),
			style.Background(func() style.Color {
				switch {
				case isPlaying():
					return white.Alpha(0.12)
				case hovered.Get():
					return white.Alpha(0.08)
				default:
					return style.Transparent
				}
			}),
		}
		if tr.Unavailable {
			attrs = append(attrs, ui.LiveOpacity(0.4))
		}
		row := ui.ButtonBase().Key(i).Style(attrs...).FocusRing(false).Label(tr.Name).
			OnHover(hovered.Set).
			ContextMenu(func(m *ui.Menu) {
				order, at := pl.PlayOrder()
				pos := slices.Index(order, i)
				tracks := pl.Queue()
				if i < len(tracks) {
					a.queueItems(&tracks[i], i, pos > at)(m)
				}
			})
		row.Children(func() {
			a.cover(tr.Album.ImageURL, 96, 42, 7)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text(tr.Name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
				a.artistLinks(&tr, white.Alpha(0.55), white).Style(style.FontSize(12.5), style.SingleLine(true))
			})
			ui.Text(clock(tr.Length())).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.4)))
		})
		row.OnClick(func() {
			if !tr.Unavailable && !ui.Untrack(isPlaying) {
				pl.Jump(i)
			}
		})
	}).Reorder(func(rows []int, to int) {
		if len(rows) != 1 {
			return
		}
		order, _ := pl.PlayOrder()
		from := rows[0]
		if from < len(order) {
			// A queue row dragged among those still to play moves there; one
			// dragged past the queue's end goes to its end.
			dst := min(to, len(order))
			if dst > from {
				dst--
			}
			pl.Move(order[from], dst)
			return
		}
		apStart := len(order) + 2
		auto := pl.AutoplayQueue()
		if from < apStart || from-apStart >= len(auto) {
			return
		}
		apFrom := from - apStart
		if to <= len(order) {
			// Dragged above the footer into Up Next: promote into the queue.
			pl.PromoteAutoplay(apFrom, to)
			return
		}
		apTo := max(to-apStart, 0)
		if to > from {
			apTo--
		}
		apTo = min(apTo, len(auto)-1)
		pl.MoveAutoplay(apFrom, apTo)
	}).Style(style.Grow(1), style.Padding(8, 0, 40, 0), style.Gap(2))
	queue.Key("queue").TrackScroll(a.queueScroll)

	// Opened, it shows the track playing at its top; after, it follows it
	// as little as keeps it in view.
	scrollToAt := func(at int) {
		if at >= 0 && at != a.queueAt {
			was := a.queueAt
			a.queueAt = at
			if was < 0 {
				queue.ScrollTo(at, style.Start)
			} else {
				queue.ScrollTo(at, 0)
			}
		}
	}
	_, initAt := pl.PlayOrder()
	scrollToAt(initAt)
	ui.Watch(func() int {
		a.playRev.Get()
		_, at := pl.PlayOrder()
		return at
	}, func(at, _ int) {
		scrollToAt(at)
	})

	a.bars.attach(queue.Element, "queue", a.queueScroll, func() any {
		a.playRev.Get()
		a.settingsRev.Get()
		order, _ := pl.PlayOrder()
		s := sz.Get()
		return [5]float32{float32(len(order)), float32(len(pl.AutoplayQueue())), float32(a.queueAt), s.Width, s.Height}
	})
}
