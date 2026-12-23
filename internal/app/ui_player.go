package app

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
	"ringo/internal/player"
)

// scrubState is a progress bar's own: the value dragged, while it is, and
// the levels of the music its smoke follows.
type scrubState struct {
	v *ui.Signal[float64]
	// held is set while the pointer pressed on the bar is down, wherever
	// it has gone since: Pressed is false off the bar, which is thin.
	held   bool
	active bool // dragged since the last frame, to seek once let go
	level  barState
	rev    *ui.Signal[int]
}

func (st *scrubState) ensure() {
	if st.v == nil {
		st.v = ui.NewSignal(0.0)
	}
	if st.rev == nil {
		st.rev = ui.NewSignal(0)
	}
}

func (st *scrubState) isActive() bool {
	if st.rev != nil {
		st.rev.Get()
	}
	return st.active
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// at returns where the bar says the song is: where it is dragged to, while
// it is, and where the song plays otherwise.
func (st *scrubState) at(pl *player.Player) time.Duration {
	if st.rev != nil {
		st.rev.Get()
	}
	if st.active && st.v != nil {
		return secs(min(st.v.Get(), pl.Duration().Seconds()))
	}
	return pl.Position()
}

// scrubber shows how far the track is, and seeks where it is dragged or
// clicked: a tube part full, which thickens and brightens under the
// pointer and while it is dragged. With a smoke color, the bar is a comet
// while music plays: what has played is a streak brightening to the
// playhead, which glows and trails smoke that rises and fades, thicker as
// the music is louder.
func (a *app) scrubber(st *scrubState, look barLook, height float32, smokeFn func() style.Color) ui.Element {
	st.ensure()
	pl := a.pl
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	var smokeCur style.Color
	var track *music.Track // even two plays of the same song are distinct
	current := func() bool { return track != nil && track == pl.Current() }
	target := func() time.Duration {
		return secs(min(st.v.Peek(), max(0, pl.Duration().Seconds()-1)))
	}
	cancel := func() {
		if current() {
			pl.PrepareSeek(-1)
		}
		track = nil
	}

	ui.OnCleanup(func() {
		cancel()
		if st.held || st.active {
			st.held = false
			st.active = false
			bump(st.rev)
		}
	})

	maxDur := func() float64 {
		a.playRev.Get()
		return max(pl.Duration().Seconds(), 1)
	}
	syncPos := func() {
		if st.held || st.active {
			return
		}
		pos := pl.Position().Seconds()
		if dur := pl.Duration().Seconds(); dur > 0 {
			pos = min(max(pos, 0), dur)
		} else {
			pos = 0
		}
		st.v.Set(pos)
	}
	ui.Current().Post(syncPos)
	ui.Watch(func() [2]int {
		return [2]int{a.playRev.Get(), a.playPosRev.Get()}
	}, func(_, _ [2]int) {
		syncPos()
	})
	s := ui.SliderBase(st.v, 0.0, maxDur).Style(style.Height(height), style.Cursor(style.CursorPointer)).FocusRing(false).Label(T("Playback Progress"))
	s.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods == 0 {
			switch k.Key {
			case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyPageUp, ui.KeyPageDown, ui.KeyHome, ui.KeyEnd:
				syncPos()
			}
		}
		return false
	})
	s.OnHover(hovered.Set)
	setAt := func(x float32) {
		dur := pl.Duration().Seconds()
		if dur <= 0 {
			return
		}
		w := max(s.Bounds().W, 1)
		f := float64(max(0, min(1, x/w)))
		st.v.Set(f * dur)
		if current() {
			pl.PrepareSeek(target())
		}
		bump(st.rev)
	}
	s.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				track = pl.Current()
				st.held = true
				st.active = true
				pressed.Set(true)
				setAt(ev.X)
			}
		case ui.PointerMove:
			if st.held {
				setAt(ev.X)
			}
		case ui.PointerRelease, ui.PointerCancel:
			if st.held {
				st.held = false
				pressed.Set(false)
				st.active = false
				if ev.Kind == ui.PointerRelease && current() {
					track = nil
					pl.Seek(target())
					a.bumpPlayPos()
				} else {
					cancel()
					syncPos()
				}
				bump(st.rev)
			}
		}
	})
	s.OnChange(func() {
		if !st.held {
			pl.Seek(target())
			a.bumpPlayPos()
		} else {
			bump(st.rev)
		}
	})

	grown := look.grownAnim(func() bool { return hovered.Get() || pressed.Get() })
	smoking := ui.AnimateTo(func() float32 {
		a.playRev.Get()
		a.settingsRev.Get()
		st.rev.Get()
		var smoke style.Color
		if smokeFn != nil {
			smoke = smokeFn()
		}
		if smoke.A > 0 && a.settings.Smoke && pl.Playing() && !pl.Loading() && !st.active {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 600 * time.Millisecond})

	s.Draw(func(p *ui.Painter, r ui.Rect) {
		dur := pl.Duration().Seconds()
		at := pl.Position().Seconds()
		if st.active {
			at = st.v.Peek()
		}
		frac := float32(0)
		if dur > 0 {
			frac = float32(min(1, max(0, at/dur)))
		}
		g := grown.Peek()
		thick := look.thin + (look.thick-look.thin)*g
		sm := smoking.Peek()

		bar := ui.Rect{X: r.X, Y: r.Y + (r.H-thick)/2, W: r.W, H: thick}
		head, cy := r.X+r.W*frac, r.Y+r.H/2
		t := p.Theme()
		fill := t.Resolve(look.fill).Mix(t.Resolve(look.bright), g)
		smokeColor := t.Resolve(smokeCur)
		p.Fill(bar, look.track, thick/2)
		// What fills it is cut straight where it ends, within the track's
		// round ends.
		p.Clip(bar, thick/2, func() {
			// What has downloaded, a shade lighter.
			if got, ok := pl.Downloaded(); ok && float32(got) < 1 {
				p.Fill(ui.Rect{X: bar.X, Y: bar.Y, W: bar.W * float32(got), H: thick}, look.track, 0)
			}
			played := ui.Rect{X: bar.X, Y: bar.Y, W: head - bar.X, H: thick}
			if sm > 0.01 {
				// A streak of light, brightest at the head.
				p.FillGradient(played, ui.LinearGradient{Angle: 90, Oklab: true,
					From: fill.Mix(smokeColor, sm).Alpha(0.3), To: fill.Mix(smokeColor, 0.8*sm)}, 0)
			} else {
				p.Fill(played, fill, 0)
			}
		})
		if sm > 0.01 {
			lv, live := pl.Levels()
			st.level.step(p.Now(), lv, live)
			bass := st.level.group(0, 6)
			drawSmoke(p, head, cy, p.Now(), bass, smokeColor, sm)
			// The glow of the head, swelling with the bass, and its core.
			glow := 9 + 8*bass
			p.Shadow(ui.Rect{X: head, Y: cy}, 0, 0, 0, glow, 2.5+2.5*bass, smokeColor.Alpha(0.95*sm))
			core := thick * (1 + 0.25*bass)
			p.Fill(ui.Rect{X: head - core/2, Y: cy - core/2, W: core, H: core}, white.Mix(smokeColor, 0.15).Alpha(sm), core/2)
		}
		switch {
		case sm > 0.01 && (pl.Playing() || sm < 1):
			p.RepaintAfter(time.Second / 30)
		case pl.Playing() && !st.active && dur > 0:
			perPixel := dur / float64(r.W*p.Scale())
			p.RepaintAfter(max(16*time.Millisecond, secs(perPixel)))
		}
	})
	ui.Effect(func() {
		a.playRev.Get()
		a.playPosRev.Get()
		st.rev.Get()
		grown.Get()
		smoking.Get()
		if smokeFn != nil {
			smokeCur = smokeFn()
		} else {
			smokeCur = style.Color{}
		}
		s.Repaint()
	})
	return s
}

// Smoke from the playhead: wisps shed one after another, each drifting
// back along the bar and rising, growing and fading over its life. Where a
// wisp is follows from the time alone, so nothing is kept between frames.
const (
	smokeLife  = 1.4 // seconds
	smokeWisps = 36  // alive at once, at most
)

// drawSmoke draws the smoke of a playhead at (x, y) at now, thicker as
// loud (0 to 1) is higher, at opacity shown.
func drawSmoke(p *ui.Painter, x, y float32, now time.Time, loud float32, color style.Color, shown float32) {
	t := float64(now.UnixMilli()) / 1000
	interval := smokeLife / smokeWisps
	first := math.Floor(t / interval)
	for j := range smokeWisps {
		k := first - float64(j)
		age := float32(t - k*interval)
		if age < 0 || age > smokeLife {
			continue
		}
		// A wisp of its own: how fast it drifts and rises, how it curls,
		// how large it grows. Quiet music sheds fewer of them.
		r := func(o float64) float32 { return lineRandom(k, o) }
		if r(5) > 0.6+0.4*loud {
			continue
		}
		f := age / smokeLife
		wx := x - age*(12+22*r(1))
		wy := y - age*(12+18*r(2)) + float32(math.Sin(float64(age)*(2.5+2*float64(r(3)))+float64(r(4))*2*math.Pi))*6*f
		size := 3 + f*(12+10*r(4))
		alpha := 0.5 * float32(math.Pow(float64(1-f), 1.4)) * shown * (0.75 + 0.5*loud)
		p.Shadow(ui.Rect{X: wx, Y: wy}, 0, 0, 0, size, size*0.45, color.Alpha(alpha))
	}
}

// volumeButton is the speaker, which opens the volume in a popover above
// it, as an AppKit popover: a native slider standing up, the volume in
// percent over it. The wheel over the speaker turns it up and down
// without opening it.
func (a *app) volumeButton(color style.Color) {
	b := roundButton(16, color, T("Volume")).Key("volume-button").
		Tooltip(func() string {
			if a.volumeOpen.Get() {
				return ""
			}
			return T("Volume")
		}).
		OnClick(func() {
			a.volumeOpen.Set(!a.volumeOpen.Peek())
		}).
		OnScroll(a.scrollVolume)
	b.Children(func() {
		ui.Icon(func() *ui.SVG { return volumeIcon(a.volume.Get()) }).Style(style.Width(16), style.Height(16))
	})
	pop := popoverColors()
	ui.PopoverBase(b, a.volumeOpen, func(panel ui.Element) {
		const arrow = 7
		panel.Style(
			style.Width(52), style.Padding(11, 0, 12, 0),
			style.Radius(12), style.Background(pop.fill),
			style.BorderWidth(0.5), style.BorderColor(pop.edge),
			style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: style.RGBA(0, 0, 0, 0.2)}),
			style.Align(style.Center), style.Gap(8),
		).Label(T("Volume"))
		popIn(panel, 0.5)
		panel.Draw(func(p *ui.Painter, r ui.Rect) {
			// The arrow pointing at the speaker, its sides edged as the
			// panel is, over the panel's border.
			cx, foot := r.X+r.W/2, r.Y+r.H
			tip := (&ui.Path{}).MoveTo(cx-arrow-1, foot-0.75).LineTo(cx-1.2, foot+arrow-1.2).
				QuadTo(cx, foot+arrow, cx+1.2, foot+arrow-1.2).LineTo(cx+arrow+1, foot-0.75).Close()
			p.FillPath(tip, pop.fill)
			edge := (&ui.Path{}).MoveTo(cx-arrow-1, foot).LineTo(cx-1.2, foot+arrow-1.2).
				QuadTo(cx, foot+arrow, cx+1.2, foot+arrow-1.2).LineTo(cx+arrow+1, foot)
			p.StrokePath(edge, 0.5, pop.edge)
		})
		ui.Text(func() string {
			return fmt.Sprintf("%d%%", int(a.volume.Get()*100+0.5))
		}).Style(style.FontSize(11), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(appPalette.muted))
		a.nativeVolumeSlider(pop)
	}, ui.Placement{Side: ui.SideTop, Align: style.Center, Offset: 10})
}

// popIn brings a popover in as AppKit's come, fading in from a little
// smaller, growing from its foot at across (0 its left, 1 its right), where
// what opened it is, and takes it away a little quicker. With less motion,
// it comes and goes at once.
func popIn(panel ui.Element, across float32) {
	if ui.Untrack(func() bool { return ui.Current().Preferences().ReduceMotion }) {
		return
	}
	panel.Style(
		style.Origin(across, 1),
		style.Enter(style.Opacity(0), style.Scale(0.96)),
		style.Exit(style.Opacity(0), style.Scale(0.96)),
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Pose:         true,
			Animation:    ui.Animation{Duration: 150 * time.Millisecond},
			ExitDuration: 100 * time.Millisecond,
		}),
	)
}

// popover holds the colors of a popover as AppKit draws them.
type popover struct {
	fill, edge, track, knob style.Color
}

func popoverColors() popover {
	return popover{
		fill:  style.LightDark(style.Hex("#f6f6f6"), style.Hex("#2b2b2e")),
		edge:  style.LightDark(style.RGBA(0, 0, 0, 0.12), style.RGBA(255, 255, 255, 0.14)),
		track: style.LightDark(style.RGBA(0, 0, 0, 0.12), style.RGBA(255, 255, 255, 0.16)),
		knob:  style.LightDark(style.Hex("#ffffff"), style.Hex("#ececec")),
	}
}

// nativeVolumeSlider is a vertical slider as AppKit draws one: a thin
// track, filled with the accent from the foot to a round knob.
func (a *app) nativeVolumeSlider(pop popover) {
	const knob, track = 20, 4
	pressed := ui.NewSignal(false)
	s := ui.SliderBase(a.volume, 0.0, 1.0, ui.SliderOptions{Orientation: ui.Vertical, Step: 0.01}).
		Key("volume").
		Style(style.Width(knob+8), style.Height(124), style.Padding(knob/2, 0, knob/2, 0)).
		AutoFocus().FocusRing(false).Label(T("Volume")).
		OnChange(func() { a.pl.SetVolume(a.volume.Peek()) }).
		OnScroll(a.scrollVolume).
		OnPress(pressed.Set)
	s.Draw(func(p *ui.Painter, r ui.Rect) {
		v := float32(a.volume.Peek())
		top, foot := r.Y+knob/2, r.Y+r.H-knob/2
		x := r.X + (r.W-track)/2
		y := foot - (foot-top)*v
		p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, pop.track, track/2)
		p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, appPalette.accent, track/2)
		k := ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}
		p.Shadow(k, knob/2, 0, 0.5, 1.5, 0, style.RGBA(0, 0, 0, 0.3))
		p.Shadow(k, knob/2, 0, 1, 4, 0, style.RGBA(0, 0, 0, 0.12))
		fill := p.Theme().Resolve(pop.knob)
		if pressed.Peek() {
			fill = fill.Mix(style.RGB(0, 0, 0), 0.06)
		}
		p.Fill(k, fill, knob/2)
		p.Border(k, style.RGBA(0, 0, 0, 0.08), 0.5, knob/2)
	})
	ui.Effect(func() {
		a.volume.Get()
		pressed.Get()
		s.Repaint()
	})
}

// scrollVolume turns the volume up as the wheel or the fingers scroll up.
func (a *app) scrollVolume(ev ui.ScrollEvent) bool {
	v := min(1, max(0, a.volume.Peek()-float64(ev.DY)/400))
	a.volume.Set(v)
	a.pl.SetVolume(v)
	return true
}

// volumeStep is how far Increase Volume and Decrease Volume turn the volume,
// a sixteenth of the way.
const volumeStep = 1.0 / 16

// nudgeVolume turns the volume by d of its whole range, as far as it goes.
func (a *app) nudgeVolume(d float64) {
	v := min(1, max(0, a.volume.Peek()+d))
	a.volume.Set(v)
	a.pl.SetVolume(v)
}

// volumeIcon is the speaker for volume v: silent, or with one or two waves.
func volumeIcon(v float64) *ui.SVG {
	switch {
	case v == 0:
		return iconMute
	case v < 0.4:
		return iconVolumeLow
	default:
		return iconVolume
	}
}

// muteButton is the speaker at the quiet end of the volume, which mutes
// and unmutes: a glyph, level with the edge of what is over it, its disc
// reaching past it.
func (a *app) muteButton(color style.Color) {
	const size, pad = 17, 5.5
	glyphButtonDynamic(func() *ui.SVG {
		if a.volume.Get() == 0 {
			return iconSpeakerMute
		}
		return iconSpeaker
	}, size, pad, color, T("Mute")).Key("mute").Style(style.Margin(0, 0, 0, -pad)).OnClick(func() {
		v := a.volume.Peek()
		if v > 0 {
			a.mutedFrom = v
			v = 0
		} else {
			v = max(a.mutedFrom, 0.5)
		}
		a.volume.Set(v)
		a.pl.SetVolume(v)
	})
}

// volumeSlider is the volume across its place, as Apple Music's is under
// what plays: a bar between a quiet speaker, which mutes, and a loud one.
func (a *app) volumeSlider(look barLook, color style.Color) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		a.muteButton(color)
		hovered := ui.NewSignal(false)
		pressed := ui.NewSignal(false)
		s := ui.SliderBase(a.volume, 0.0, 1.0).Key("volume").
			Style(style.Grow(1), style.Basis(0), style.Height(22)).
			FocusRing(false).Label(T("Volume")).
			OnChange(func() { a.pl.SetVolume(a.volume.Peek()) }).
			OnHover(hovered.Set).
			OnPress(pressed.Set)
		grown := look.grownAnim(func() bool { return hovered.Get() || pressed.Get() })
		s.Draw(func(p *ui.Painter, r ui.Rect) {
			g := grown.Peek()
			thick := look.thin + (look.thick-look.thin)*g
			look.draw(p, r, thick, float32(a.volume.Peek()), g)
		})
		ui.Effect(func() {
			a.volume.Get()
			grown.Get()
			s.Repaint()
		})
		ui.Icon(iconSpeakerLoud).Style(style.Width(17), style.Height(17), style.Margin(0, 0, 0, 2), style.TextColor(color))
	})
}

// The player bar's measures: its padding at each end and the gaps between
// its three parts, the buttons at its right (lyrics, the queue and the
// speaker), the star with its margin, the gap before the badge of how a song
// sounds, and how much of a long title is kept before that badge shows.
const (
	barPad       = 20
	barGap       = 20
	barControls  = 3*32 + 2*4
	barLikeWidth = 32 + 4
	barBadgeGap  = 6
	barTitleKept = 120
)

// barLayout shares w, the player bar's width without its padding and gaps,
// between what plays at the left and the controls in the middle; the buttons
// at the right take the rest. Wide, the controls are 440 DIPs in the middle
// of the bar. Narrower, what plays keeps 320: the right gives way first, down
// to its buttons, then the controls, down to 264, and only then what plays.
func barLayout(w float32) (left, mid float32) {
	const midWide, midMin, leftKept = 440, 264, 320
	if side := (w - midWide) / 2; side >= leftKept {
		return side, midWide
	}
	right := max(barControls, w-midWide-leftKept)
	mid = min(midWide, max(midMin, w-right-leftKept))
	return max(w-mid-right, 0), mid
}

// songIn fades e, the player bar's cover or title of the song playing, in
// as another song takes the last one's place.
func songIn(e ui.Element, crossed bool) ui.Element {
	if ui.Untrack(func() bool { return ui.Current().Preferences().ReduceMotion }) {
		return e
	}
	if crossed {
		return e.Style(
			style.Enter(style.Opacity(0)),
			style.Exit(style.Opacity(0)),
			ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 200 * time.Millisecond}}),
		)
	}
	return e.Style(
		style.Enter(style.Opacity(0.3)),
		ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 200 * time.Millisecond}}),
	)
}

// playerBar runs along the foot of the content: what plays, its controls
// and its progress, and the volume.
func (a *app) playerBar() {
	c := ui.Current()
	p := appPalette
	pl := a.pl
	sz := c.Size()

	// Over the foot of the page: while content is under it, its edge frosts
	// it, with a hairline along the top.
	footShown := ui.AnimateTo(func() float32 {
		if a.underBottom.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 180 * time.Millisecond})
	ui.Box().Key("bottom-edge").Style(
		style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(playerBarHeight),
		ui.LiveOpacity(footShown),
	).Material(glass.ScrollEdge{Hard: true, Bottom: true, Background: p.bg})

	leftW := func() style.Length {
		l, _ := barLayout(sz.Get().Width - sidebarWidth - 2*barPad - 2*barGap)
		return style.Px(l)
	}
	midW := func() style.Length {
		_, m := barLayout(sz.Get().Width - sidebarWidth - 2*barPad - 2*barGap)
		return style.Px(m)
	}

	ui.Row().Style(
		style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0),
		style.Height(playerBarHeight), style.Padding(0, barPad, 0, barPad),
		style.Gap(barGap), style.Align(style.Center),
	).Children(func() {
		ui.Show(a.videoActive, func() {
			a.videoPlayerBar(p, leftW, midW)
		}, func() {
			// What plays.
			ui.Row().Style(style.Width(leftW), style.NoShrink(true)).Children(func() {
				hasTrack := func() bool {
					a.playRev.Get()
					return pl.Current() != nil
				}
				ui.Show(hasTrack, func() {
					curID := func() string {
						a.playRev.Get()
						if tr := pl.Current(); tr != nil {
							return tr.ID
						}
						return ""
					}
					hovered := ui.NewSignal(false)
					info := ui.ButtonBase().Key("info").Style(style.Gap(12), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).
						FocusRing(false).Label(T("Open Now Playing")).
						OnHover(hovered.Set).
						OnClick(func() {
							a.nowPlaying.Set(true)
						})
					info.Children(func() {
						// Now Playing grows out of the cover, which is gone from the
						// bar while it shows.
						mini := ui.Box().Key("mini-cover").Style(
							style.Width(48), style.Height(48), style.NoShrink(true),
							ui.LiveOpacity(func() float32 {
								a.settingsRev.Get()
								t := a.npTVal()
								if !c.Preferences().ReduceMotion && a.settings.GrowFromCover && (t > 0.001 || a.nowPlaying.Get()) {
									return 0
								}
								return 1
							}),
						)
						a.npFromEl = mini
						ui.OnCleanup(func() {
							if b := mini.Bounds(); b.W > 0 {
								a.npFrom = b
								a.npFromWin = sz.Peek()
							}
							if a.npFromEl == mini {
								a.npFromEl = ui.Element{}
							}
						})
						mini.Children(func() {
							ui.DynamicOn(curID, func(id string) {
								tr := pl.Current()
								if tr == nil || id == "" {
									return
								}
								songIn(ui.Box().Key(tr.ID).Style(style.Position(style.Absolute), style.Top(0), style.Left(0)), true).Children(func() {
									a.coverHigh(tr.Album.ImageURL, 120, 48, npFromRadius).Style(style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: p.cardShade}))
								})
							})
							shadeAlpha := ui.AnimateTo(func() float32 {
								if hovered.Get() {
									return 1
								}
								return 0
							}, ui.Animation{Duration: hoverFade})
							ui.Box().Key("open-shade").Style(
								style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
								style.Radius(8), style.Align(style.Center), style.Justify(style.Center),
								style.Background(style.RGBA(0, 0, 0, 0.35)), style.TextColor(style.RGB(255, 255, 255)),
								ui.LiveOpacity(shadeAlpha),
							).IgnoreInput(true).Children(func() {
								ui.Icon(iconDown).Style(style.Width(18), style.Height(18), style.Rotate(180))
							})
						})
						ui.DynamicOn(curID, func(id string) {
							tr := pl.Current()
							if tr == nil || id == "" {
								return
							}
							trCopy := *tr
							ui.Column().Style(style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
								ui.Row().Style(style.Gap(barBadgeGap), style.Align(style.Center), style.MinWidth(0)).Children(func() {
									songIn(ui.Text(trCopy.Name).Key(trCopy.ID), false).Style(style.FontSize(13.5), style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
									titleW := ui.ShapeText(trCopy.Name, style.Of(style.FontSize(13.5), style.FontWeight(600)), 0).Width
									type badgeKey struct {
										label string
										spec  string
										fits  bool
									}
									ui.DynamicOn(func() badgeKey {
										a.playRev.Get()
										st := pl.Stream()
										label := qualityLabel(st)
										if label == "" {
											return badgeKey{}
										}
										l, _ := barLayout(sz.Get().Width - sidebarWidth - 2*barPad - 2*barGap)
										room := l - 48 - 12 - barLikeWidth
										if room-traitBadgeWidth(label)-barBadgeGap < min(titleW, barTitleKept) {
											return badgeKey{}
										}
										return badgeKey{label: label, spec: streamSpec(st), fits: true}
									}, func(k badgeKey) {
										if k.fits {
											qualityBadge(pl.Stream(), p.muted)
										}
									})
								})
								// What it is waiting on shows in place of the artists.
								type subKey struct {
									sub     string
									isErr   bool
									stalled bool
								}
								ui.DynamicOn(func() subKey {
									a.playRev.Get()
									stalled := a.playStalled != nil && a.playStalled.Get()
									switch {
									case pl.Err() != "":
										return subKey{sub: pl.Err(), isErr: true}
									case pl.Loading() && stalled:
										return subKey{sub: T("Slow connection…"), stalled: true}
									case pl.Loading():
										return subKey{sub: T("Buffering…")}
									default:
										return subKey{}
									}
								}, func(k subKey) {
									if k.sub == "" {
										a.artistLinks(&trCopy, p.muted, p.text).Style(style.FontSize(12), style.SingleLine(true))
									} else {
										color := p.muted
										if k.isErr {
											color = p.accent
										} else if k.stalled {
											color = style.LightDark(style.Hex("#b45309"), style.Hex("#fbbf24"))
										}
										ui.Text(k.sub).Style(style.FontSize(12), style.TextColor(color), style.SingleLine(true))
									}
								})
							})
						})
					})
					ui.DynamicOn(curID, func(id string) {
						tr := pl.Current()
						if tr == nil || id == "" {
							return
						}
						trCopy := *tr
						a.likeButton(&trCopy, 16, p.muted).Key("bar-like").Style(style.Margin(0, 0, 0, 4), style.NoShrink(true))
					})
				}, func() {
					ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
						ui.Box().Style(style.Width(48), style.Height(48), style.Radius(8), style.Background(p.hover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Icon(iconNote).Style(style.Width(18), style.Height(18), style.TextColor(p.faint))
						})
						ui.Text(T("Not Playing")).Style(style.FontSize(13), style.TextColor(p.muted))
					})
				})
			})

			// Controls over the progress.
			ui.Column().Style(style.Width(midW), style.NoShrink(true), style.Gap(0), style.Align(style.Stretch)).Children(func() {
				a.transport(transportLook{color: p.text, dim: p.muted, on: p.accent, size: 18})
				ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Margin(-4, 0, 0, 0)).Children(func() {
					ui.Text(func() string {
						a.playRev.Get()
						a.playPosRev.Get()
						a.barScrub.ensure()
						a.barScrub.rev.Get()
						return clock(a.barScrub.at(pl))
					}).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(34), style.TextAlign(style.End))
					a.scrubber(&a.barScrub, barLook{track: p.press, fill: textSoftColor, bright: p.text, thin: 4, thick: 7}, 14, func() style.Color { return p.accent }).Key("bar-scrub").Style(style.Grow(1))
					ui.Text(func() string {
						a.playRev.Get()
						return clock(pl.Duration())
					}).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(34))
				})
			})

			// Lyrics and volume.
			ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(barControls), style.Justify(style.End), style.Align(style.Center), style.Gap(4)).Children(func() {
				iconButton(iconLyrics, 16, p.muted, T("Lyrics")).Key("bar-lyrics").
					Style(style.TextColor(func() style.Color {
						if a.nowPlaying.Get() {
							return p.accent
						}
						return p.muted
					})).
					OnClick(func() {
						if pl.Current() != nil {
							a.npPane.Set(a.lyricsPaneChosen())
							a.nowPlaying.Set(true)
						}
					})
				iconButton(iconQueue, 16, p.muted, T("Up Next")).Key("bar-queue").
					OnClick(func() {
						if pl.Current() != nil {
							a.npPane.Set(paneQueue)
							a.nowPlaying.Set(true)
						}
					})
				a.volumeButton(textSoftColor)
			})
		})
	})
}

// videoPlayerBar shows the active minimized Music Video inside the bottom
// player bar so collapsing the full-bleed MV overlay keeps playback alive,
// displays a live miniature video preview, and re-expands with one click.
func (a *app) videoPlayerBar(p palette, leftW, midW func() style.Length) {
	v := &a.video
	// Left: miniature live video / cover + title + artist + favorite.
	ui.Row().Style(style.Width(leftW), style.NoShrink(true)).Children(func() {
		curID := func() string {
			v.rev.Get()
			if v.track != nil {
				return v.track.ID
			}
			return ""
		}
		hovered := ui.NewSignal(false)
		info := ui.ButtonBase().Key("video-bar-info").Style(style.Gap(12), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).
			FocusRing(false).Label(T("Open Music Video")).
			OnHover(hovered.Set).
			OnClick(a.expandVideo)
		info.Children(func() {
			mini := ui.Box().Key("video-mini-cover").Style(
				style.Width(48), style.Height(48), style.Radius(npFromRadius), style.NoShrink(true),
				style.Background(p.hover),
				style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: p.cardShade}),
			)
			mini.Children(func() {
				ui.DynamicOn(curID, func(id string) {
					if v.track == nil || id == "" {
						return
					}
					a.coverHigh(v.track.Album.ImageURL, 120, 48, npFromRadius)
				})
				ui.DynamicOn(func() *ui.VideoPlayer {
					v.rev.Get()
					if v.open.Get() {
						return nil
					}
					return v.player
				}, func(vp *ui.VideoPlayer) {
					if vp == nil {
						return
					}
					ui.Show(func() bool { return !vp.IsPictureInPictureActive().Get() }, func() {
						ui.Video(vp).Fit(ui.Cover).Style(
							style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
							style.Radius(npFromRadius),
						).PassThrough(true)
					})
				})
				shadeAlpha := ui.AnimateTo(func() float32 {
					if hovered.Get() {
						return 1
					}
					return 0
				}, ui.Animation{Duration: hoverFade})
				ui.Box().Key("video-open-shade").Style(
					style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Radius(npFromRadius), style.Align(style.Center), style.Justify(style.Center),
					style.Background(style.RGBA(0, 0, 0, 0.35)), style.TextColor(white),
					ui.LiveOpacity(shadeAlpha),
				).IgnoreInput(true).Children(func() {
					ui.Icon(iconDown).Style(style.Width(18), style.Height(18), style.Rotate(180))
				})
			})
			ui.DynamicOn(curID, func(id string) {
				if v.track == nil || id == "" {
					return
				}
				trCopy := *v.track
				ui.Column().Style(style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					ui.Row().Style(style.Gap(barBadgeGap), style.Align(style.Center), style.MinWidth(0)).Children(func() {
						ui.Text(trCopy.Name).Style(style.FontSize(13.5), style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						ui.Dynamic(func() {
							v.rev.Get()
							badge := videoQualityBadge(v.resolved)
							if badge == "" {
								badge = "MV"
							}
							ui.Text(badge).Style(style.FontSize(10), style.FontWeight(700), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true))
						})
					})
					ui.Dynamic(func() {
						v.rev.Get()
						switch {
						case v.err != "":
							ui.Text(v.err).Style(style.FontSize(12), style.TextColor(p.accent), style.SingleLine(true))
						case v.loading:
							ui.Text(T("Loading video…")).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
						default:
							a.artistLinks(&trCopy, p.muted, p.text).Style(style.FontSize(12), style.SingleLine(true))
						}
					})
				})
			})
		})
		ui.DynamicOn(curID, func(id string) {
			if v.track == nil || id == "" {
				return
			}
			trCopy := *v.track
			a.likeButton(&trCopy, 16, p.muted).Key("bar-video-like").Style(style.Margin(0, 0, 0, 4), style.NoShrink(true))
		})
	})

	// Center: MV transport controls + progress scrubber.
	ui.Column().Style(style.Width(midW), style.NoShrink(true), style.Gap(0), style.Align(style.Stretch)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Justify(style.Center), style.Gap(9)).Children(func() {
			iconButton(iconPrev, 15.3, p.text, T("Previous")).Key("bar-video-prev").OnClick(a.videoPrev)
			playButton(func() bool {
				v.rev.Get()
				return v.playing
			}, 22.5, p.text).Key("bar-video-play").OnClick(a.videoTogglePlay)
			iconButton(iconNext, 15.3, p.text, T("Next")).Key("bar-video-next").OnClick(a.videoNext)
		})
		ui.Box().Style(style.Margin(-4, 0, 0, 0)).Children(func() {
			a.videoScrubberRow(&v.barScrub, barLook{track: p.press, fill: textSoftColor, bright: p.text, thin: 4, thick: 7}, 14, false)
		})
	})

	// Right: expand video, stop video, and volume (exact 3-button barControls slot).
	ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(barControls), style.Justify(style.End), style.Align(style.Center), style.Gap(4)).Children(func() {
		iconButton(iconVideo, 16, p.muted, T("Open Music Video")).Key("bar-video-open").OnClick(a.expandVideo)
		iconButton(iconX, 16, p.muted, T("Stop Music Video")).Key("bar-video-stop").OnClick(a.stopVideo)
		a.volumeButton(textSoftColor)
	})
}
