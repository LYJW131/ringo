package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/lyrics"
)

// The lyrics beside the cover follow the song as Apple Music's do: the line
// sung stands whole and sharp at its full size, and the others fall away
// from it into a blur, fainter and softer the farther they are, so that
// the eye rests on the one line. A line gives way to the next as a wave
// down the column (lyricflow.go), light crosses the line sung word by word
// (lyrictype.go), the vocals behind a line follow it in smaller type, a
// duet's other singer keeps to the right, and a break in the song shows
// three dots that breathe until the next line. Scrolled by the listener,
// the lines stay put and sharp, to read, and follow again a moment after.
// Under a line is its translation or how it is said, as the listener
// chooses, where Apple Music has it for the song.

// linePadX is the room on either side of a line's text, inside the line.
const linePadX = 12

type lyricsViewKey struct {
	track  string
	count  int
	loaded bool
	still  bool
	extra  string
	size   int
}

func (a *app) lyricsPane() {
	pl := a.pl
	key := func() lyricsViewKey {
		a.playRev.Get()
		a.settingsRev.Get()
		tr := pl.Current()
		id := ""
		if tr != nil {
			id = tr.ID
		}
		lines, loaded := pl.Lyrics()
		return lyricsViewKey{
			track:  id,
			count:  len(lines),
			loaded: loaded,
			still:  len(lines) > 0 && lyrics.Still(lines),
			extra:  a.settings.lyricsExtra(),
			size:   a.settings.lyricSizePercent(),
		}
	}
	ui.DynamicOn(key, func(k lyricsViewKey) {
		if k.track == "" {
			return
		}
		lines, loaded := pl.Lyrics()
		if len(lines) == 0 {
			attrs := []style.Attr{style.Grow(1)}
			if loaded {
				attrs = append(attrs, style.Align(style.Center), style.Justify(style.Center))
			}
			ui.Column().Style(attrs...).Children(func() {
				if !loaded {
					lyricsSkeleton(npShimmer())
					return
				}
				ui.Text(T("No lyrics. Enjoy the music.")).Style(style.FontSize(24), style.FontWeight(700), style.TextColor(white.Alpha(0.4)))
			})
			return
		}
		a.lyricsOf(k.track)
		scale := a.settings.lyricSizeScale()
		if k.still {
			a.stillLines(lines, linesStyle{size: 24 * scale, weight: 700, lineHeight: 1.35}, 96)
			return
		}
		a.timedLyricsView(lines, linesStyle{size: 30 * scale, weight: 800, lineHeight: 1.25})
	})
}

func (a *app) timedLyricsView(lines []lyrics.Line, st linesStyle) {
	c := ui.Current()
	pl := a.pl
	winSz := c.Size()
	scroll := ui.ScrollView().Key("lyrics").Style(
		style.Grow(1),
		style.Dynamic(func() style.Attr { return style.Padding(0, 8, winSz.Get().Height*0.5, 0) }),
	).TrackScroll(a.lyricScroll)
	scrollSize := scroll.Size()
	fadeEdges(scroll, a.lyricScroll, scrollSize)

	initFocus, _ := focusAt(lines, pl.Position())
	focusSig := ui.NewSignal(initFocus)
	browsingSig := ui.NewSignal(false)
	waveNow := ui.NewSignal(c.Now())
	typeRev := ui.NewSignal(0)

	var cancelNext, cancelBrowse func()
	var flowLoop *ui.FrameLoop

	// Drive the wave/scroll animation only while lyricFlow is moving.
	flowLoop = ui.OnFrame(func(f ui.Frame) bool {
		a.bars.note("lyrics", barPlace{of: a.lyricTrack, y: a.lyricScroll.Y(), last: -1})
		var moving bool
		a.bars.without("lyrics", func() {
			moving = a.lyricFlow.step(a.lyricScroll, len(lines))
		})
		setY := a.lyricScroll.Y()
		if a.lyricFlow.seen {
			setY = a.lyricFlow.set
		}
		a.bars.settle("lyrics", barPlace{of: a.lyricTrack, y: setY, last: -1})
		waveNow.Set(f.Now)
		return moving
	})
	flowLoop.Stop()

	var syncFocus func()
	syncFocus = func() {
		if cancelNext != nil {
			cancelNext()
			cancelNext = nil
		}
		pos := pl.Position()
		f, next := focusAt(lines, pos)
		if focusSig.Peek() != f {
			focusSig.Set(f)
		}
		if pl.Playing() && next > 0 {
			cancelNext = c.After(next+20*time.Millisecond, func() {
				cancelNext = nil
				syncFocus()
			})
		}
	}
	ui.Watch(a.playRev.Get, func(_, _ int) {
		syncFocus()
	})

	// Follow manual scrolling for bars and browsing mode.
	a.bars.attach(scroll, "lyrics", a.lyricScroll, func() any { return a.lyricTrack })
	checkBrowsing := func() {
		if cancelBrowse != nil {
			cancelBrowse()
			cancelBrowse = nil
		}
		now := c.Now()
		b, left := a.lyricFlow.browsing(now, a.bars.bar("lyrics").until)
		if browsingSig.Peek() != b {
			browsingSig.Set(b)
		}
		if b && left > 0 {
			cancelBrowse = c.After(left, func() {
				cancelBrowse = nil
				browsingSig.Set(false)
			})
		}
	}
	ui.Watch(a.lyricScroll.Y, func(_, _ float32) {
		checkBrowsing()
	})
	ui.OnCleanup(func() {
		if cancelNext != nil {
			cancelNext()
		}
		if cancelBrowse != nil {
			cancelBrowse()
		}
	})

	// Re-shape lyrics whenever pane width changes.
	ui.Watch(scrollSize.Get, func(sz, _ ui.Size) {
		width := a.lyricType.width
		if sz.Width > 0 {
			width = sz.Width - 8 - 2*linePadX
		}
		if width <= 0 {
			return
		}
		if a.lyricType.set(lines, width, st, a.settings.lyricsExtra()) || sz.Height != a.lyricFlow.height {
			a.lyricFlow.seen, a.lyricFlow.jumped, a.lyricFlow.height = false, true, sz.Height
			bump(typeRev)
		}
	})
	if a.lyricType.width > 0 {
		a.lyricType.set(lines, a.lyricType.width, st, a.settings.lyricsExtra())
	} else {
		// Shape with an initial estimate so lines render before first Size() callback.
		a.lyricType.set(lines, 520, st, a.settings.lyricsExtra())
	}

	var alignLoop *ui.FrameLoop
	var forceAlign bool
	lineEls := make([]ui.Element, len(lines))
	scroll.Children(func() {
		ui.Box().Key("head").Style(style.Height(func() float32 {
			return max(0, scrollSize.Get().Height*lyricFocusY-lyricBreath)
		}))
		ui.DynamicOn(typeRev.Get, func(_ int) {
			ui.Column().Style(style.Gap(6)).Children(func() {
				for i := range lines {
					lineEls[i] = a.lyricLine(lines, i, focusSig, browsingSig, waveNow, func() {
						if cancelBrowse != nil {
							cancelBrowse()
							cancelBrowse = nil
						}
						a.lyricFlow.browse = time.Time{}
						browsingSig.Set(false)
						forceAlign = true
						if alignLoop != nil {
							alignLoop.Start()
						}
					})
				}
			})
		})
	})

	// Scroll active line to a third of the way down when focus or layout settles.
	type alignKey struct {
		line     int
		rest     bool
		browsing bool
		rev      int
		sz       ui.Size
	}
	alignLoop = ui.OnFrame(func(fr ui.Frame) bool {
		if browsingSig.Peek() {
			return false
		}
		f := focusSig.Peek()
		if !forceAlign && a.lyricFlow.seen && a.lyricFlow.focus == f {
			return false
		}
		box := scroll.Bounds()
		if box.H <= 0 {
			return true
		}
		target := float32(0)
		if anc := f.anchor(); anc >= 0 && anc < len(lineEls) {
			if !lineEls[anc].Valid() {
				return true
			}
			lb := lineEls[anc].LayoutBounds()
			if lb.H <= 0 {
				return true
			}
			target = lb.Y - box.Y + a.lyricScroll.Y() + lyricBreath - box.H*lyricFocusY
		}
		forceAlign = false
		a.lyricFlow.to(f, min(max(0, target), a.lyricScroll.MaxY()))
		a.bars.note("lyrics", barPlace{of: a.lyricTrack, y: a.lyricScroll.Y(), last: -1})
		var moving bool
		a.bars.without("lyrics", func() {
			moving = a.lyricFlow.step(a.lyricScroll, len(lines))
		})
		a.bars.settle("lyrics", barPlace{of: a.lyricTrack, y: a.lyricFlow.set, last: -1})
		waveNow.Set(fr.Now)
		if moving && flowLoop != nil {
			flowLoop.Start()
		}
		return false
	})

	ui.Watch(func() alignKey {
		f := focusSig.Get()
		return alignKey{
			line:     f.line,
			rest:     f.rest,
			browsing: browsingSig.Get(),
			rev:      typeRev.Get(),
			sz:       scrollSize.Get(),
		}
	}, func(k, prev alignKey) {
		f := focusSig.Peek()
		if k.browsing {
			return
		}
		if prev.browsing && abs32(a.lyricScroll.Y()-a.lyricFlow.set) > 1 {
			forceAlign = true
		}
		if !forceAlign && a.lyricFlow.seen && a.lyricFlow.focus == f {
			return
		}
		if alignLoop != nil {
			alignLoop.Start()
		}
	})
}

// The lyrics fade out toward the top and the foot of their pane, over
// lyricEdgeTop and lyricEdgeFoot DIPs at most: a line leaves the pane into
// nothing, as in Music, where the pane's edge cut it through, half a line
// of type standing on a straight edge with nothing to show for one.
const (
	lyricEdgeTop  = 72
	lyricEdgeFoot = 112
)

// edgeFades is how far from its top and from its foot a pane of lyrics h
// tall fades, scrolled to y of most: no farther than a quarter of it, and
// than it is scrolled from either end, so that lyrics at their top show
// their first line whole, and at their end their last.
func edgeFades(h, y, most float32) (top, foot float32) {
	return max(0, min(lyricEdgeTop, y, h/4)), max(0, min(lyricEdgeFoot, most-y, h/4))
}

// fadeEdges fades what scroll, a pane of lyrics scrolled to s, shows toward
// its top and its foot. It is a mask over what the pane draws, not a layer
// of it: nothing is drawn twice for it, and no frame asked for.
func fadeEdges(scroll ui.Element, s *ui.ScrollState, sz ui.Reader[ui.Size]) {
	ui.Effect(func() {
		h := sz.Get().Height
		y, most := s.Y(), s.MaxY()
		if h <= 0 {
			scroll.Mask()
			return
		}
		top, foot := edgeFades(h, y, most)
		if top == 0 && foot == 0 {
			scroll.Mask()
			return
		}
		// Eased, at five places along each: a straight ramp shows where it
		// begins.
		black := style.RGB(0, 0, 0)
		stops := []ui.GradientStop{{Color: black, At: 0}}
		if top > 0 {
			stops = stops[:0]
			for _, t := range []float32{0, 0.25, 0.5, 0.75, 1} {
				stops = append(stops, ui.GradientStop{Color: black.Alpha(smoothstep(0, 1, t)), At: t * top / h})
			}
		}
		if foot > 0 {
			for _, t := range []float32{1, 0.75, 0.5, 0.25, 0} {
				stops = append(stops, ui.GradientStop{Color: black.Alpha(smoothstep(0, 1, t)), At: 1 - t*foot/h})
			}
		} else {
			stops = append(stops, ui.GradientStop{Color: black, At: 1})
		}
		scroll.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: stops}})
	})
}

// lyricsOf has the lyrics' place and type be those of track: another
// song's start at its top, set anew.
func (a *app) lyricsOf(track string) {
	if a.lyricTrack != track {
		a.lyricTrack = track
		a.lyricScroll.ScrollTo(0, 0)
		a.lyricFlow, a.lyricType = lyricFlow{}, lyricType{}
	}
}

// stillLines shows lyrics that have no times, as Apple Music has of some
// songs: all of them to read, scrolled by the listener from the top, none
// lit and none to seek to. Followed as timed lines are, they stood at their
// last line from the song's first second, every line having begun at 0.
// foot is the room left under the last line.
func (a *app) stillLines(lines []lyrics.Line, st linesStyle, foot float32) {
	lang := lyrics.Lang(lines)
	scroll := ui.ScrollView().Key("still-lyrics").Style(style.Grow(1), style.Padding(0, 8, foot, 0)).TrackScroll(a.lyricScroll)
	fadeEdges(scroll, a.lyricScroll, scroll.Size())
	a.bars.attach(scroll, "still-lyrics", a.lyricScroll, func() any { return a.lyricTrack })
	scroll.Children(func() {
		for i, l := range lines {
			ui.Column().Key(i).Style(style.Align(style.Start), style.Padding(7, 12), style.Gap(4)).Children(func() {
				ui.Text(l.Text).Lang(lang).Style(style.FontSize(st.size), style.FontWeight(style.Weight(st.weight)), style.LineHeight(st.lineHeight), style.LetterSpacing(-0.3), style.TextColor(white.Alpha(0.86)))
				if under := a.under(&l); under != "" {
					ui.Text(under).Style(style.FontSize(st.size*0.62), style.FontWeight(600), style.TextColor(white.Alpha(0.6)))
				}
			})
		}
	})
}

// under is what shows under line l, as the listener chose: its translation,
// how it is said, or nothing. A song that hasn't what was chosen shows
// nothing, rather than the other, which wasn't asked for.
func (a *app) under(l *lyrics.Line) string {
	switch a.settings.lyricsExtra() {
	case extraPronunciation:
		return l.Pronunciation
	case extraTranslation:
		return l.Translation
	}
	return ""
}

// lyricsOffer reports which of the two a song's lines come with, in any of
// them.
func lyricsOffer(lines []lyrics.Line) (pronunciation, translation bool) {
	for i := range lines {
		pronunciation = pronunciation || lines[i].Pronunciation != ""
		translation = translation || lines[i].Translation != ""
	}
	return pronunciation, translation
}

// lyricsExtraButton chooses what shows under the lines of the lyrics, in
// every pane that shows them: a menu of the three, those the song playing
// hasn't grayed out, there being nothing of them to show.
func (a *app) lyricsExtraButton() {
	label := T("Translation and Pronunciation")
	b := roundButton(17, white.Alpha(0.45), label).Key("lyrics-extra").Tooltip(label).Style(
		style.TextColor(func() style.Color {
			a.playRev.Get()
			a.settingsRev.Get()
			lines, _ := a.pl.Lyrics()
			pronunciation, translation := lyricsOffer(lines)
			chosen := a.settings.lyricsExtra()
			if chosen == extraPronunciation && pronunciation || chosen == extraTranslation && translation {
				return white.Alpha(0.85)
			}
			return white.Alpha(0.45)
		}),
	)
	b.Children(func() { ui.Icon(iconTranslate).Style(style.Width(17), style.Height(17)) })
	b.Menu(func(m *ui.Menu) {
		lines, _ := a.pl.Lyrics()
		pronunciation, translation := lyricsOffer(lines)
		has := map[string]bool{extraOff: true, extraPronunciation: pronunciation, extraTranslation: translation}
		chosen := a.settings.lyricsExtra()
		for _, e := range lyricsExtras {
			id := e.id
			m.Item(T(e.label)).Radio(chosen == id).Disabled(!has[id]).OnClick(func() {
				if a.settings.lyricsExtra() != id {
					a.settings.LyricsExtra = id
					a.settings.save()
					a.bumpSettings()
				}
			})
		}
	})
}

// linesStyle is how timedLines sets its lines: the size, weight and
// leading of their type.
type linesStyle struct {
	size       float32
	weight     int
	lineHeight float32
}

// lyricsSoft reports whether the lyrics blur: the lines away from the one
// sung, and the halo of what is lit. Each is a layer, which a GPU blurs and
// places for next to nothing, and which a renderer on the CPU draws pixel
// by pixel: there, a line giving way to the next took several times as
// long a frame, so the lines only dim. The line sung tells which it is as
// it paints, so the first frames of a window are without.
func (a *app) lyricsSoft() bool {
	gpu := a.lyricGPU != nil && a.lyricGPU.Get()
	return gpu || a.lyricSoft
}

// lineDepth is how a line n lines from the one sung shows: how much of it,
// and how blurred, in DIPs. The line sung is whole and sharp, and the rest
// fall away from it.
func lineDepth(n int) (alpha, blur float32) {
	if n <= 0 {
		return 1, 0
	}
	return max(0.22, 0.47-0.07*float32(n)), min(0.85*float32(n), 3.4)
}

// lyricLine is line i of lines, as it shows with the lyrics on focus:
// where the flow has it, as deep as it is from the line sung, and the dots
// of a break over it; browsing shows the lines sharp, for the listener
// reading them.
func (a *app) lyricLine(lines []lyrics.Line, i int, focusSig *ui.Signal[lyricFocus], browsingSig *ui.Signal[bool], waveNow *ui.Signal[time.Time], onSeek func()) ui.Element {
	l, ty := &lines[i], &a.lyricType
	side, originX := style.Start, float32(0)
	if l.Other {
		side, originX = style.End, 1
	}
	hovered := ui.NewSignal(false)
	onFn := func() bool {
		f := focusSig.Get()
		return !f.rest && i == f.line
	}
	depthFn := func() (alpha, blur float32) {
		f := focusSig.Get()
		on := !f.rest && i == f.line
		alpha, blur = lineDepth(f.away(i))
		if !a.lyricsSoft() {
			blur = 0
		}
		if browsingSig.Get() && !on {
			alpha, blur = 0.5, 0
		}
		if hovered.Get() && !on {
			alpha, blur = max(alpha, 0.72), 0
		}
		return alpha, blur
	}
	scaleAnim := ui.AnimateTo(func() float32 {
		if onFn() {
			return 1
		}
		return 0.94
	}, ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.1}})
	alphaAnim := ui.AnimateTo(func() float32 {
		alpha, _ := depthFn()
		return alpha
	}, ui.Animation{Duration: 380 * time.Millisecond})
	blurAnim := ui.AnimateTo(func() float32 {
		_, blur := depthFn()
		return blur
	}, ui.Animation{Duration: 420 * time.Millisecond, Ease: ui.EaseInOut, NonMotion: true})

	row := ui.Column().Key(i).Style(
		ui.LivePose(func() style.Transform {
			if y := a.lyricFlow.offset(i, waveNow.Get()); y != 0 {
				return style.Transform{Y: y}
			}
			return style.Transform{}
		}),
	)
	row.Children(func() {
		ui.Show(func() bool {
			f := focusSig.Get()
			return f.rest && i == f.line+1
		}, func() {
			f := focusSig.Peek()
			from, to, _ := breakAfter(lines, f.line)
			a.lyricDots(from, to)
		})
		line := ui.ButtonBase().Key("line").Style(
			style.Direction(style.Vertical), style.Align(side), style.Padding(10, linePadX), style.Radius(12),
			style.Background(style.Transparent),
			style.Hover(style.Background(white.Alpha(0.06))),
			style.Origin(originX, 0.5),
			ui.LivePose(func() style.Transform { return style.Transform{Scale: scaleAnim.Get()} }),
		).FocusRing(false).Label(l.Text).OnHover(hovered.Set).OnClick(func() {
			// The listener chose where the song goes: the lines follow it
			// there at once.
			if onSeek != nil {
				onSeek()
			}
			a.pl.Seek(l.At)
		})
		line.Children(func() {
			text := ui.Column().Key("text").Style(
				style.Align(side), style.Gap(4),
				ui.LiveOpacity(alphaAnim),
			).Blur(func() float64 {
				b := blurAnim.Get()
				if b <= 0.05 {
					return 0
				}
				return float64(b)
			})
			text.Children(func() {
				if i < len(ty.lines) && ty.lines[i] != nil {
					a.sungText(ty.lines[i], onFn, true).Key("main")
				}
				if i < len(ty.behind) && ty.behind[i] != nil {
					a.sungText(ty.behind[i], onFn, true).Key("behind").Style(style.Opacity(0.72))
				}
				// How the line is said follows the song as the line does, the
				// light crossing it word for word; its translation is to read,
				// and stays as it is.
				if i < len(ty.said) && ty.said[i] != nil {
					a.sungText(ty.said[i], onFn, false).Key("said")
				} else if under := a.under(l); under != "" && ty.extra == extraTranslation {
					ui.Text(under).Key("under").Style(style.FontSize(17*a.settings.lyricSizeScale()), style.FontWeight(600), style.TextColor(white.Alpha(0.7)), style.TextAlign(side), style.Margin(2, 0, 0, 0))
				}
			})
		})
	})
	return row
}

// sungText shows t, a line set in type: as it is sung while on, the light
// as far across it as the song has got, over the halo of what is lit if it
// glows, and else as it rests.
func (a *app) sungText(t *lyricText, on func() bool, glows bool) ui.Element {
	c := ui.Current()
	box := ui.Box().Style(style.Width(t.w), style.Height(t.h))
	box.Children(func() {
		ui.Show(on, func() {
			if glows {
				ui.Show(a.lyricsSoft, func() {
					// Keep Draw on a child of the blurred box so Repaint and
					// AnimationFrame mark the blur parent's cached layer dirty.
					haloWrap := ui.Box().Key("halo").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).Blur(float64(t.size * 0.22))
					var haloDraw ui.Element
					haloWrap.Children(func() {
						haloDraw = ui.Box().Key("halo-draw").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).
							Draw(func(p *ui.Painter, r ui.Rect) {
								pos := a.pl.Position()
								t.paintHalo(p, r, pos, p.ReduceMotion())
								if a.pl.Playing() && pos < t.until {
									p.AnimationFrame()
								}
							})
					})
					ui.Effect(func() {
						a.playRev.Get()
						_ = c.Preferences().ReduceMotion
						haloDraw.Repaint()
					})
				})
			}
			lit := ui.Box().Key("lit").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).
				Draw(func(p *ui.Painter, r ui.Rect) {
					if accel := p.Accelerated(); a.lyricGPU != nil && accel != a.lyricGPU.Peek() {
						c.Post(func() { a.lyricGPU.Set(accel) })
					}
					pos := a.pl.Position()
					t.paint(p, r, pos, p.ReduceMotion())
					// The light moves on in frames that only paint, until the
					// last word is sung and its halo has faded.
					if a.pl.Playing() && pos < t.until {
						p.AnimationFrame()
					}
				})
			ui.Effect(func() {
				a.playRev.Get()
				_ = c.Preferences().ReduceMotion
				lit.Repaint()
			})
		}, func() {
			ui.Box().Key("rest").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).
				Draw(func(p *ui.Painter, r ui.Rect) {
					if t.drawText != nil {
						t.drawText(p, r.X, r.Y, white)
					}
				})
		})
	})
	return box
}

// lyricDots shows the three dots of a break in the song, from from to to,
// over the line that follows it: they come in, fill one after another as
// the break goes by, breathing, and swell and go just before the line.
func (a *app) lyricDots(from, to time.Duration) {
	c := ui.Current()
	const (
		dot, gap = 11, 8
		leave    = 0.7 // how many seconds before the line they go
	)
	dots := ui.Box().Key("dots").Style(
		style.Position(style.Absolute), style.Left(linePadX+2), style.Top(-(dotsHeight + lyricBreath)),
		style.Width(3*dot+2*gap), style.Height(dotsHeight),
	).PassThrough(true).
		Draw(func(p *ui.Painter, r ui.Rect) {
			still := p.ReduceMotion()
			pos := a.pl.Position()
			t, left := float32((pos - from).Seconds()), float32((to - pos).Seconds())
			if t < 0 || left <= 0 {
				return
			}
			shown := smoothstep(0, 0.45, t)
			alpha, scale := shown, 0.7+0.3*shown
			if left < leave {
				u := 1 - left/leave
				alpha *= 1 - smoothstep(0.5, 1, u)
				scale *= 1 + 0.3*smoothstep(0, 0.5, u) - 0.7*smoothstep(0.5, 1, u)
			} else if !still {
				scale *= 1 + 0.09*float32(math.Sin(float64(t)*2*math.Pi/2.8))
			}
			if still {
				scale = 1
			}
			filled := clamp01(t/max(0.1, float32((to-from).Seconds())-leave)) * 3
			p.Transform(ui.Scaling(scale, scale).Around(r.X+r.W/2, r.Y+r.H/2), func() {
				for i := range 3 {
					lit := clamp01(filled - float32(i))
					at := ui.Rect{X: r.X + float32(i)*(dot+gap), Y: r.Y + (r.H-dot)/2, W: dot, H: dot}
					p.Fill(at, white.Alpha((0.3+0.7*lit)*alpha), dot/2)
				}
			})
			if a.pl.Playing() {
				p.AnimationFrameRate(30)
			}
		})
	ui.Effect(func() {
		a.playRev.Get()
		_ = c.Preferences().ReduceMotion
		dots.Repaint()
	})
}
