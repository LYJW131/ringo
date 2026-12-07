package app

import (
	"math"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"ringo/internal/music"
)

// The cover of Now Playing is a thing to touch. It tilts toward the
// pointer in depth, a glare following the pointer over it as light over a
// card held up. Dragged or swiped across, it swings as it goes, and flung
// far enough it flies off: to the left for the next song, to the right
// for the one before, and the new cover comes in from the other side. A
// fling too weak springs back. Another song played by the buttons, the
// keys or the queue slides in the same way, the cover before sliding off.
// Asked for less motion, it neither tilts nor swings, and a song coming
// fades in over the one going.

// coverState is the cover as the pointer and the trackpad move it.
type coverState struct {
	off      *ui.Signal[ui.Point] // where Draggable rests it, from its place
	shown    *ui.Signal[ui.Point] // where Draggable currently shows it
	dragging *ui.Signal[bool]     // whether the pointer is dragging it
	gen      *ui.Signal[int]      // counts the flings, each cover after one a new element
	flung    int                  // 1 flying off for the next song, -1 for the one before
	enter    float32              // where the next cover comes in from, 0 for none
	// A trackpad's swipe: how far it has gone, when it last moved, and
	// whether it was decided, the momentum after it swallowed.
	swipe   float32
	swipeAt time.Time
	decided bool
	// The song the cover shows, where it is in the play order, and where
	// its cover goes as another comes.
	track         string
	at            int
	exitX         float32
	exitedByFling bool
	flungExitX    float32
}

func (cs *coverState) ensure() {
	if cs.off == nil {
		cs.off = ui.NewSignal(ui.Point{})
	}
	if cs.shown == nil {
		cs.shown = ui.NewSignal(ui.Point{})
	}
	if cs.dragging == nil {
		cs.dragging = ui.NewSignal(false)
	}
	if cs.gen == nil {
		cs.gen = ui.NewSignal(0)
	}
}

type coverKey struct {
	id  string
	gen int
}

// glareSource paints the glare as the shadow of a point, grown by Core
// and blurred by Sigma, would be: the blur of a square Core from Center
// each way. It rounds the cover's corners itself, where a clip would be
// rasterized anew each frame the cover tilts in depth.
const glareSource = `package main

var Center vec2
var Core float
var Sigma float
var Alpha float

// erf approximates the error function, within 0.0002.
func erf(x float) float {
	x2 := x * x
	return sign(x) * sqrt(1.0-exp(-x2*(1.2732395+0.147*x2)/(1.0+0.147*x2)))
}

// spread is how much of a line of length 2*Core around 0, blurred, is at d.
func spread(d float) float {
	k := 0.70710678 / Sigma
	return 0.5 * (erf((d+Core)*k) - erf((d-Core)*k))
}

func Fragment(dst vec4, pos vec2) vec4 {
	d := pos - Center
	a := Alpha * spread(d.x) * spread(d.y)
	return vec4(a, a, a, a)
}
`

var glareShader = sync.OnceValue(func() *shader.Shader { return shader.MustCompile(glareSource) })

// coverSwing is how the cover goes to rest, or off.
var coverSwing = ui.Animation{Spring: ui.SpringOptions{Duration: 480 * time.Millisecond, Bounce: 0.18}}

// coverSlide is how a cover slides in, or off, as the song changes.
var coverSlide = ui.Animation{Spring: ui.SpringOptions{Duration: 520 * time.Millisecond, Bounce: 0.12}}

// swipeRest is how long a swipe is still before it is let go, for a
// trackpad that sends no momentum after it.
const swipeRest = 140 * time.Millisecond

// npCover shows the cover of the playing track, sizeFn across, which the pointer
// tilts, drags and flings.
func (a *app) npCover(artFn func() *artwork, sizeFn func() float32) {
	cs := &a.npCoverState
	cs.ensure()
	type coverStateKey struct {
		id  string
		gen int
	}
	ui.Box().Style(s.Width(sizeFn), s.Height(sizeFn), s.AlignSelf(s.Start)).ChildExit(s.Dynamic(func() s.Attr {
		if cs.exitedByFling {
			return s.Of(s.X(cs.flungExitX), s.Opacity(0))
		}
		return s.Of(s.X(cs.exitX), s.Scale(0.92), s.Opacity(0))
	})).Children(func() {
		ui.DynamicOn(func() coverStateKey {
			a.playRev.Get()
			id := ""
			if tr := a.pl.Current(); tr != nil {
				id = tr.ID
			}
			return coverStateKey{id: id, gen: cs.gen.Get()}
		}, func(k coverStateKey) {
			tr := a.pl.Current()
			if tr == nil {
				return
			}
			a.npCoverInner(tr, artFn, sizeFn, k.gen)
		})
	})
}

func (a *app) npCoverInner(tr *music.Track, artFn func() *artwork, sizeFn func() float32, gen int) {
	c := ui.Current()
	cs, pl := &a.npCoverState, a.pl
	curSize := func() float32 { return max(sizeFn(), 1) }
	farFn := func() float32 { return curSize() * 1.5 } // where a cover flies off to
	fling := func(dir int) {
		cs.flung = dir
		cs.off.Set(ui.Point{X: -float32(dir) * farFn()})
	}

	entering := cs.enter != 0
	var enterX float32
	var startX float32
	if entering {
		// A new cover starts where it comes in from and springs to rest once laid out.
		startX = cs.enter
		cs.enter = 0
		cs.dragging = ui.NewSignal(false)
		cs.off = ui.NewSignal(ui.Point{X: startX})
		cs.shown = ui.NewSignal(ui.Point{X: startX})
	} else {
		cs.exitedByFling = false
		cs.flung = 0
		cs.swipe = 0
		cs.decided = false
		cs.dragging = ui.NewSignal(false)
		cs.off = ui.NewSignal(ui.Point{})
		cs.shown = ui.NewSignal(ui.Point{})
	}
	// Another song, not flung to, comes in from the side it is on in the
	// play order, and the cover before goes off the other way.
	if order, at := pl.PlayOrder(); cs.track != tr.ID {
		if cs.track != "" && !entering {
			dir := float32(stepDir(cs.at, at, len(order)))
			sz0 := ui.Untrack(curSize)
			cs.exitX = -dir * sz0 * 0.5
			enterX = dir * sz0 * 0.5
		}
		cs.track, cs.at = tr.ID, at
	}

	overSig := ui.NewSignal(false)
	ptrPos := ui.NewSignal(ui.Point{})

	overFn := func() bool {
		return overSig.Get() && a.npTVal() >= 1
	}

	tilt := ui.Animation{Spring: ui.SpringOptions{Duration: 500 * time.Millisecond, Bounce: 0.2}}
	ry := ui.AnimateTo(func() float32 {
		if c.Preferences().ReduceMotion {
			return 0
		}
		sz := curSize()
		tx := float32(0)
		if overFn() && !cs.dragging.Get() {
			tx = clamp1(ptrPos.Get().X/sz*2 - 1)
		}
		swing := clamp1(cs.shown.Get().X/sz) * 16
		return tx*7 + swing
	}, tilt)
	rx := ui.AnimateTo(func() float32 {
		if c.Preferences().ReduceMotion || !overFn() || cs.dragging.Get() {
			return 0
		}
		ty := clamp1(ptrPos.Get().Y/curSize()*2 - 1)
		return -ty * 7
	}, tilt)
	shine := ui.AnimateTo(func() float32 {
		if overFn() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 300 * time.Millisecond})
	gx := ui.AnimateTo(func() float32 { return ptrPos.Get().X }, tilt)
	gy := ui.AnimateTo(func() float32 { return ptrPos.Get().Y }, tilt)

	slideAttrs := []s.Attr{
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(sizeFn), s.Height(sizeFn),
		ui.Animate(&ui.Transition{Pose: true, Colors: true, Opacity: true, Animation: coverSlide}),
		s.Exit(s.Opacity(0)),
	}
	if enterX != 0 {
		slideAttrs = append(slideAttrs, s.Enter(s.X(enterX), s.Scale(0.92), s.Opacity(0)))
	}

	var wrap ui.Element
	ui.Box().Key(coverKey{tr.ID, gen}).Style(slideAttrs...).Children(func() {
		wrap = ui.Box().Key("drag").Style(
			s.Width(sizeFn), s.Height(sizeFn),
			s.Cursor(func() s.CursorShape {
				if overFn() || cs.dragging.Get() {
					return s.CursorGrab
				}
				return s.CursorDefault
			}),
			ui.LiveOpacity(func() float32 {
				f := float32(math.Abs(float64(cs.shown.Get().X))) / farFn()
				if f > 0.01 {
					return 1 - 0.85*min(f, 1)
				}
				return 1
			}),
		).Label(T("Album Cover")).
			OnHover(overSig.Set).
			OnPointerMove(func(x, y float32) { ptrPos.Set(ui.Point{X: x, Y: y}) })
	})

	wrap.Draggable(cs.off, ui.DraggableOptions{
		Axis:     s.Horizontal,
		Dragging: cs.dragging,
		Shown:    cs.shown,
		Snap: func(p ui.Point) ui.Point {
			sz := ui.Untrack(curSize)
			switch {
			case p.X < -sz*0.4:
				fling(1)
			case p.X > sz*0.4:
				fling(-1)
			default:
				return ui.Point{}
			}
			return cs.off.Peek()
		},
		Animation: coverSwing,
	})
	if entering {
		off := cs.off
		ui.OnFrame(func(ui.Frame) bool {
			if wrap.Bounds().W <= 0 {
				return true
			}
			if !cs.dragging.Peek() {
				off.Set(ui.Point{})
			}
			return false
		})
	}

	// Two fingers swiping across the trackpad move it as a drag does.
	var cancelSwipe func()
	ui.OnCleanup(func() {
		if cancelSwipe != nil {
			cancelSwipe()
			cancelSwipe = nil
		}
	})
	wrap.OnScroll(func(ev ui.ScrollEvent) bool {
		if !ev.Precise || cs.flung != 0 {
			return false
		}
		sz := ui.Untrack(curSize)
		if ev.Momentum {
			if cs.swipe != 0 {
				if cancelSwipe != nil {
					cancelSwipe()
					cancelSwipe = nil
				}
				a.letSwipeGo(sz, fling)
			}
			return cs.decided
		}
		if cs.swipe == 0 && math.Abs(float64(ev.DX)) <= math.Abs(float64(ev.DY)) {
			return false
		}
		cs.decided = false
		cs.swipe -= ev.DX
		cs.swipeAt = c.Now()
		cs.off.Set(ui.Point{X: rubber(cs.swipe, sz)})
		if cancelSwipe != nil {
			cancelSwipe()
		}
		cancelSwipe = c.After(swipeRest, func() {
			cancelSwipe = nil
			if cs.swipe != 0 {
				a.letSwipeGo(ui.Untrack(curSize), fling)
			}
		})
		return true
	})

	ui.Watch(cs.shown.Get, func(at, _ ui.Point) {
		far := ui.Untrack(farFn)
		if cs.flung != 0 && math.Abs(float64(at.X)) >= float64(far)*0.97 {
			// Gone: the next cover comes in from the other side.
			dir := cs.flung
			cs.exitedByFling, cs.flungExitX = true, at.X
			cs.flung, cs.enter = 0, float32(dir)*far
			c.Post(func() {
				cs.gen.Set(cs.gen.Peek() + 1)
				if dir > 0 {
					pl.Next()
				} else {
					pl.Prev()
				}
			})
		}
	})

	wrap.Children(func() {
		breatheScale := ui.AnimateTo(func() float32 {
			a.playRev.Get()
			sc := float32(1)
			if !pl.Playing() {
				sc = 0.88
			}
			if overFn() {
				sc *= 1.02
			}
			return sc
		}, ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.25}})

		radiusFn := func() float32 { return a.npRadius(16, curSize()) }
		getArt := artFn
		in := artIn(func() *ui.Bitmap { return bitmap(getArt()) })
		missingFn := func() bool {
			art := getArt()
			return tr.Album.ImageURL == "" || (art != nil && art.failed)
		}

		box := ui.Box().Style(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Radius(radiusFn),
			s.Shadow(s.BoxShadow{X: 0, Y: 30, Blur: 60, Spread: -12, Color: s.RGBA(0, 0, 0, 0.55)}),
			ui.LivePose(func() s.Transform {
				t := a.npTVal()
				sc := breatheScale.Get()
				if t < 1 && !a.npStill {
					sc = lerp(1, sc, clamp01(t))
				}
				tr := s.Transform{Scale: sc}
				rxv, ryv := rx.Get(), ry.Get()
				if math.Abs(float64(rxv))+math.Abs(float64(ryv)) > 0.05 {
					tr.RotateX, tr.RotateY, tr.Perspective = rxv, ryv, 900
				}
				return tr
			}),
			s.Dynamic(func() s.Attr {
				if missingFn() {
					return s.Of(
						ui.GradientFill(ui.LinearGradient{Angle: 160, Oklab: true, From: s.RGB(84, 84, 92), To: s.RGB(38, 38, 44)}),
						s.BorderWidth(1), s.BorderColor(white.Alpha(0.07)),
						s.Align(s.Center), s.Justify(s.Center),
					)
				}
				if in.Get() < 1 {
					return s.Background(white.Alpha(0.08))
				}
				return s.Attr{}
			}),
		)
		box.Children(func() {
			ui.Show(missingFn, func() {
				ui.Icon(iconNote).Style(
					s.Width(func() float32 { return curSize() * 0.3 }),
					s.Height(func() float32 { return curSize() * 0.3 }),
					s.TextColor(white.Alpha(0.32)),
				)
			})
			ui.Show(func() bool { return bitmap(getArt()) != nil }, func() {
				ui.Image(func() ui.ImageSource { return bitmap(getArt()) }).Fit(ui.Cover).Style(
					s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
					s.Radius(radiusFn),
					ui.LiveOpacity(in),
				)
			})
			initSize := max(ui.Untrack(curSize), 440)
			a.motionOver(box, songMoving(tr), initSize, initSize, stageMotion(), 16)
			ui.Show(func() bool { return shine.Get() > 0.01 }, func() {
				var glareRadius float32
				glare := ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
					sh := shine.Peek()
					if sh <= 0.01 {
						return
					}
					glareShader().Draw(p, r, shader.Options{Radius: glareRadius, Uniforms: map[string]any{
						"Center": [2]float32{gx.Peek(), gy.Peek()}, "Core": r.W * 0.16, "Sigma": r.W * 0.225, "Alpha": 0.26 * sh,
					}})
				})
				ui.Effect(func() {
					shine.Get()
					gx.Get()
					gy.Get()
					glareRadius = radiusFn()
					glare.Repaint()
				})
			})
		})
	})
}

// letSwipeGo ends a trackpad's swipe: flung if it went far enough,
// springing back if not.
func (a *app) letSwipeGo(size float32, fling func(int)) {
	cs := &a.npCoverState
	switch {
	case cs.swipe < -size*0.3:
		fling(1)
	case cs.swipe > size*0.3:
		fling(-1)
	default:
		cs.off.Set(ui.Point{})
	}
	cs.swipe, cs.decided = 0, true
}

// stepDir tells which way the play order went from from to to, of n
// songs: 1 on, -1 back, around its end as Next and Prev go.
func stepDir(from, to, n int) int {
	switch {
	case n > 2 && from == n-1 && to == 0:
		return 1
	case n > 2 && from == 0 && to == n-1:
		return -1
	case to < from:
		return -1
	}
	return 1
}

// rubber holds a swipe's travel back past where it would fling, as a
// drag past an edge.
func rubber(d, size float32) float32 {
	return ui.Rubberband(d, -size*0.5, size*0.5, size)
}

func clamp1(v float32) float32 { return max(-1, min(v, 1)) }
