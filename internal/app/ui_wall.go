package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/lyrics"
	"ringo/internal/music"
)

// The wall lays the queue out as a wall of its covers, under the song
// playing: dragged, it moves every way and, thrown, glides on; swiped
// across the trackpad, it follows the fingers; a click on a cover plays
// it. Where the wall meets the song above, its covers fade into a frost
// as they go under it.

// The wall's covers, the gaps between them, and how far one is from the
// next.
const (
	wallTile  = 112
	wallGap   = 14
	wallPitch = wallTile + wallGap
)

// wallGlide is how the wall glides on once thrown, and to the song
// playing.
var wallGlide = ui.Animation{Spring: ui.SpringOptions{Duration: 800 * time.Millisecond}}

// wallState is the wall as the pointer and the trackpad move it.
type wallState struct {
	off      *ui.Signal[ui.Point] // where Draggable rests it
	pan      *ui.Signal[ui.Point] // where the trackpad moved it, besides
	shown    *ui.Signal[ui.Point] // where Draggable currently shows it
	dragging *ui.Signal[bool]     // whether the pointer drags the wall
	// The song the wall last brought into view, "" until it shows.
	track string
}

func (ws *wallState) ensure() {
	if ws.off == nil {
		ws.off = ui.NewSignal(ui.Point{})
	}
	if ws.pan == nil {
		ws.pan = ui.NewSignal(ui.Point{})
	}
	if ws.shown == nil {
		ws.shown = ui.NewSignal(ui.Point{})
	}
	if ws.dragging == nil {
		ws.dragging = ui.NewSignal(false)
	}
}

// wallLayout is how the wall lays out its covers in an area: as many
// columns as rows, and the offsets it rests at, within bounds.
type wallLayout struct {
	cols, rows int
	bounds     ui.Rect
}

// layWall lays n covers out in an area w×h, keeping the first row top
// down from the area's top, out of the frost, and the last foot up from
// its foot, above the controls. A long queue makes a wall wider than tall,
// and wider than the area, which the pointer then moves along both axes;
// a short one is centered, as wide as it needs.
func layWall(n int, w, h, top, foot float32) wallLayout {
	const pad = 48
	fit := max(1, int((w-2*pad+wallGap)/wallPitch))
	cols := max(min(n, fit), int(math.Ceil(math.Sqrt(float64(n)*2.5))))
	cols = max(1, min(cols, n))
	rows := (n + cols - 1) / cols
	cw, ch := float32(cols)*wallPitch-wallGap, float32(rows)*wallPitch-wallGap
	b := ui.Rect{X: w - pad - cw, W: cw + 2*pad - w, Y: h - foot - ch, H: ch + top + foot - h}
	if b.W < 0 {
		b.X, b.W = (w-cw)/2, 0
	}
	if b.H < 0 {
		b.Y, b.H = top, 0
	}
	return wallLayout{cols, rows, b}
}

// clamp returns p held within the offsets the wall rests at.
func (l wallLayout) clamp(p ui.Point) ui.Point {
	b := l.bounds
	return ui.Point{X: max(b.X, min(p.X, b.X+b.W)), Y: max(b.Y, min(p.Y, b.Y+b.H))}
}

// cell returns where the cover of the i-th song is on the wall.
func (l wallLayout) cell(i int) ui.Point {
	return ui.Point{X: float32(i%l.cols) * wallPitch, Y: float32(i/l.cols) * wallPitch}
}

// centre returns the offset that brings the i-th song's cover to the
// middle of the area w×h between top and foot, as near as the wall goes.
func (l wallLayout) centre(i int, w, h, top, foot float32) ui.Point {
	at := l.cell(i)
	return l.clamp(ui.Point{X: w/2 - at.X - wallTile/2, Y: (top+h-foot)/2 - at.Y - wallTile/2})
}

// shows reports whether the i-th song's cover is wholly in the area w×h
// between top and foot, with the wall at off.
func (l wallLayout) shows(i int, off ui.Point, w, h, top, foot float32) bool {
	at := l.cell(i)
	x, y := off.X+at.X, off.Y+at.Y
	return x >= 0 && x+wallTile <= w && y >= top && y+wallTile <= h-foot
}

// wallPane fills Now Playing with the wall, the song playing over it and
// the controls along its foot.
func (a *app) wallPane(tr *music.Track, artFn func() *artwork, accentFn func() s.Color, sz ui.Reader[ui.Size], pointerIn ui.Reader[bool]) {
	ui.DynamicOn(sz.Get, func(winSz ui.Size) {
		w, h := winSz.Width, winSz.Height
		// The song starts under the tabs, which are over its left.
		top := topBar() + npTabsHeight
		songH := min(max(h*0.36, 200), 320)
		// The wall goes on under the foot of the song, into the frost; at
		// rest, its first row is clear of the frost and its last of the
		// controls' blur, which only covers going by pass under.
		const frost, foot = 72, 112
		wallY := top + songH - frost/2
		a.wall(wallY, w, h-wallY, frost, foot, frost)
		// Up into the frost, covers blur more and more and fade into the
		// backdrop, painted again over them, opaque by the frost's top: there
		// it shows what shows above it, so that no edge does.
		a.npRise(ui.Box().Key("wall-frost"), 2).Style(s.Position(s.Absolute), s.Top(wallY), s.Left(0), s.Right(0), s.Height(frost)).PassThrough(true).
			Material(glass.Blur{Radius: 16, Mask: &ui.LinearGradient{From: s.RGB(0, 0, 0), To: s.Transparent, Angle: 180}}).
			Draw(func(p *ui.Painter, r ui.Rect) {
				a.backdropOver(p, ui.Rect{W: w, H: h}, r, func(t float32) float32 {
					return 1 - smoothstep(0.1, 0.85, t)
				})
			})
		// Down under the controls, they blur and fade most of the way, for
		// the controls to read over them.
		a.npRise(ui.Box().Key("wall-foot"), 2).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(foot)).PassThrough(true).
			Material(glass.Blur{Radius: 14, Mask: &ui.LinearGradient{From: s.RGB(0, 0, 0), To: s.Transparent, Angle: 0}}).
			Draw(func(p *ui.Painter, r ui.Rect) {
				a.backdropOver(p, ui.Rect{W: w, H: h}, r, func(t float32) float32 { return 0.7 * smoothstep(0, 0.9, t) })
			})
		a.wallSong(tr, artFn, top, songH)
		a.wallBar(accentFn)
	})
}

// wallSong is the song playing, over the wall: its cover, which breathes
// as Now Playing's does, its name, and the line of its lyrics sung, with
// the next.
func (a *app) wallSong(tr *music.Track, artFn func() *artwork, top, h float32) {
	c := ui.Current()
	pl := a.pl
	ui.Row().Key("wall-song").Style(
		s.Position(s.Absolute), s.Top(top), s.Left(0), s.Right(0), s.Height(h),
		s.Padding(0, 72), s.Gap(36), s.Justify(s.Center), s.Align(s.Center),
	).Children(func() {
		// Not Now Playing's cover, which the pointer tilts and flings: here
		// the wall is what the pointer moves.
		size := h - 48
		radiusFn := func() float32 { return a.npRadius(16, size) }
		breatheScale := ui.AnimateTo(func() float32 {
			a.playRev.Get()
			if !pl.Playing() {
				return 0.92
			}
			return 1
		}, ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.25}})
		in := artIn(func() *ui.Bitmap { return bitmap(artFn()) })
		// It flies out of the bar's cover as Now Playing opens, and
		// breathes within: two boxes, for the breath to scale it about its
		// middle, where the flight scales it about its corner.
		fly := ui.Box().Key(coverKey{tr.ID, 0}).Style(s.Width(size), s.Height(size), s.NoShrink(true))
		a.npMorph(fly).Children(func() {
			cov := ui.Box().Style(
				s.Width(s.Fill), s.Height(s.Fill), s.Radius(radiusFn),
				s.Shadow(s.BoxShadow{X: 0, Y: 24, Blur: 50, Spread: -12, Color: s.RGBA(0, 0, 0, 0.55)}),
				s.Background(func() s.Color {
					if in.Get() < 1 {
						return white.Alpha(0.08)
					}
					return s.Transparent
				}),
				ui.LivePose(func() s.Transform {
					t := a.npTVal()
					sc := breatheScale.Get()
					if t < 1 && !a.npStill {
						sc = lerp(1, sc, clamp01(t))
					}
					return s.Transform{Scale: sc}
				}),
			)
			cov.Children(func() {
				ui.Show(func() bool { return bitmap(artFn()) != nil }, func() {
					ui.Image(func() ui.ImageSource { return bitmap(artFn()) }).Fit(ui.Cover).Style(
						s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
						s.Radius(radiusFn),
						ui.LiveOpacity(in),
					)
				})
				a.motionOver(cov, songMoving(tr), size, size, stageMotion(), 16)
			})
		})
		a.npRise(ui.Column().Style(s.Width(440), s.Shrink(1), s.MinWidth(0), s.Gap(4)), 1).Children(func() {
			ui.Dynamic(func() {
				a.playRev.Get()
				if r := a.station(); r != "" {
					a.radioChip(r)
				}
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(tr.Name).Style(s.FontSize(26), s.FontWeight(800), s.LetterSpacing(-0.4), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				a.likeButtonAs(tr, 16, white.Alpha(0.92), glassLook).Key("like").Style(s.Margin(0, 0, 0, 4))
				a.songMenuAs(tr, 16, white.Alpha(0.92), glassLook).Key("menu")
			})
			a.artistLinks(tr, white.Alpha(0.6), white, true).Style(s.FontSize(14), s.SingleLine(true))
			// Live lyric line under the title, advancing via a timer only when lines change.
			lineTick := ui.NewSignal(0)
			var cancelLine func()
			var scheduleLine func()
			scheduleLine = func() {
				if cancelLine != nil {
					cancelLine()
					cancelLine = nil
				}
				lines, _ := pl.Lyrics()
				if !pl.Playing() || len(lines) == 0 || lyrics.Still(lines) {
					return
				}
				pos := pl.Position()
				cur := lyrics.Index(lines, pos)
				if cur+1 < len(lines) {
					wait := max(20*time.Millisecond, lines[cur+1].At-pos+20*time.Millisecond)
					cancelLine = c.After(wait, func() {
						cancelLine = nil
						bump(lineTick)
						scheduleLine()
					})
				}
			}
			ui.Watch(a.playRev.Get, func(_, _ int) { scheduleLine() })
			ui.OnCleanup(func() {
				if cancelLine != nil {
					cancelLine()
					cancelLine = nil
				}
			})
			ui.Dynamic(func() {
				lineTick.Get()
				a.playRev.Get()
				a.settingsRev.Get()
				lines, _ := pl.Lyrics()
				// Lyrics without times have no line being sung to show.
				if len(lines) == 0 || lyrics.Still(lines) {
					return
				}
				pos := pl.Position()
				cur := lyrics.Index(lines, pos)
				sung, under := "", ""
				if cur >= 0 {
					sung, under = lines[cur].Text, a.under(&lines[cur])
				}
				lang := lyrics.Lang(lines)
				ui.Text(sung).Lang(lang).Style(s.FontSize(17), s.FontWeight(700), s.TextColor(white.Alpha(0.85)), s.MaxLines(2), s.Margin(14, 0, 0, 0))
				// Its translation or how it is said, as the listener chose.
				if under != "" {
					ui.Text(under).Key("under").Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(white.Alpha(0.6)), s.SingleLine(true))
				}
				if cur+1 < len(lines) {
					ui.Text(lines[cur+1].Text).Lang(lang).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(white.Alpha(0.38)), s.SingleLine(true))
				}
			})
		})
	})
}

// wall lays the queue's covers out in an area from y down to the
// window's foot, w×h, its first row top down from the area's top and its
// last foot above its foot, frost the height of the frost over its top.
func (a *app) wall(y, w, h, top, foot, frost float32) {
	c := ui.Current()
	pl, ws := a.pl, &a.wallState
	ws.ensure()

	ui.DynamicOn(func() int {
		a.playRev.Get()
		return len(pl.Queue())
	}, func(_ int) {
		queue := pl.Queue()
		l := layWall(len(queue), w, h, top, foot)
		playingIdx := func() int {
			a.playRev.Get()
			if order, at := pl.PlayOrder(); at >= 0 && at < len(order) {
				return order[at]
			}
			return -1
		}
		// Shown, the wall brings the song playing to its middle; after, it
		// glides to the next as little as shows it, unless held.
		centerTrack := func() {
			playing := playingIdx()
			if tr := pl.Current(); tr != nil && tr.ID != ws.track && playing >= 0 {
				if ws.track == "" {
					ws.pan.Set(ui.Point{})
					pos := l.centre(playing, w, h, top, foot)
					ws.off.Set(pos)
					ws.shown.Set(pos)
				} else if !l.shows(playing, addPoint(ws.shown.Peek(), ws.pan.Peek()), w, h, top, foot) {
					ws.off.Set(subPoint(l.centre(playing, w, h, top, foot), ws.pan.Peek()))
				}
				ws.track = tr.ID
			}
		}
		ui.Watch(a.playRev.Get, func(_, _ int) {
			c.Post(centerTrack)
		})

		// Covers go only into the frost, never past it over the song: the area
		// clips them, standing still as they move in it.
		area := ui.Box().Key("wall").Style(s.Position(s.Absolute), s.Top(y), s.Left(0), s.Right(0), s.Bottom(0), s.Overflow(s.Clip))
		a.npRise(area, 2)
		// The trackpad and the wheel move it at once: the fingers carry it,
		// and their momentum, as far as it goes.
		area.OnScroll(func(ev ui.ScrollEvent) bool {
			shown := ws.shown.Peek()
			ws.off.Set(shown) // a glide stops where it shows
			at := addPoint(shown, ws.pan.Peek())
			ws.pan.Set(subPoint(l.clamp(ui.Point{X: at.X - ev.DX, Y: at.Y - ev.DY}), shown))
			return true
		})

		// Sway phase timer: fires only at sway half-period boundaries while playing.
		swayTick := ui.NewSignal(0)
		var cancelSway func()
		var scheduleSway func()
		scheduleSway = func() {
			if cancelSway != nil {
				cancelSway()
				cancelSway = nil
			}
			if !pl.Playing() || c.Preferences().ReduceMotion {
				return
			}
			_, turn := rowSwayTarget(0, c.Now())
			cancelSway = c.After(turn, func() {
				cancelSway = nil
				bump(swayTick)
				scheduleSway()
			})
		}
		ui.Watch(a.playRev.Get, func(_, _ int) { scheduleSway() })
		ui.OnCleanup(func() {
			if cancelSway != nil {
				cancelSway()
				cancelSway = nil
			}
		})

		hovered := ui.NewSignal(false)
		pressed := ui.NewSignal(false)
		hoverIdx := ui.NewSignal(-1)
		rowEls := map[int]ui.Element{}

		area.Children(func() {
			bounds := l.bounds
			plane := ui.Box().Key("wall-plane").Style(
				s.Position(s.Absolute), s.Top(0), s.Left(0),
				s.Width(float32(l.cols)*wallPitch), s.Height(float32(l.rows)*wallPitch),
				s.Cursor(func() s.CursorShape {
					if hoverIdx.Get() >= 0 {
						return s.CursorPointer
					}
					return s.CursorDefault
				}),
				ui.LivePose(func() s.Transform {
					pan := ws.pan.Get()
					return s.Transform{X: pan.X, Y: pan.Y}
				}),
			).
				Draggable(ws.off, ui.DraggableOptions{
					Bounds:    &bounds,
					Dragging:  ws.dragging,
					Shown:     ws.shown,
					Snap:      func(p ui.Point) ui.Point { return l.clamp(addPoint(p, ws.pan.Peek())) },
					Animation: wallGlide,
				}).
				OnHover(func(in bool) {
					hovered.Set(in)
					if !in {
						hoverIdx.Set(-1)
					}
				}).
				OnPress(pressed.Set)

			hitTile := func(areaX, areaY float32) int {
				at := addPoint(ws.shown.Peek(), ws.pan.Peek())
				lx, ly := areaX-at.X, areaY-at.Y
				if lx < 0 || ly < 0 || areaY <= frost/2 || areaY >= h-foot || ly-float32(int(ly/wallPitch))*wallPitch >= wallTile {
					return -1
				}
				r := int(ly / wallPitch)
				x := lx
				if rowEl, ok := rowEls[r]; ok && rowEl.Valid() {
					if b := rowEl.Bounds(); b.W > 0 {
						x -= b.X - plane.Bounds().X // how far it had swayed
					}
				}
				col := int(math.Floor(float64(x / wallPitch)))
				if i := r*l.cols + col; x >= 0 && col < l.cols && i < len(queue) && x-float32(col)*wallPitch < wallTile {
					return i
				}
				return -1
			}

			plane.OnPointerMove(func(px, py float32) {
				if !hovered.Peek() || ws.dragging.Peek() {
					hoverIdx.Set(-1)
					return
				}
				hoverIdx.Set(hitTile(px, py))
			})
			plane.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress {
					ab := area.Bounds()
					hoverIdx.Set(hitTile(ev.Window.X-ab.X, ev.Window.Y-ab.Y))
				}
			})

			plane.OnClick(func() {
				hIdx := hoverIdx.Peek()
				playing := playingIdx()
				if hIdx >= 0 && hIdx != playing && hIdx < len(queue) && !queue[hIdx].Unavailable {
					pl.Jump(hIdx)
				}
			})

			visibleRows := func() []int {
				at := addPoint(ws.shown.Get(), ws.pan.Get())
				r0 := max(0, int(math.Floor(float64(-at.Y/wallPitch))))
				r1 := min(l.rows-1, int(math.Floor(float64((h-at.Y)/wallPitch))))
				var rows []int
				for r := r0; r <= r1; r++ {
					// Under the frost's opaque top, a row is not built.
					if at.Y+float32(r)*wallPitch+wallTile < frost*0.1 {
						continue
					}
					rows = append(rows, r)
				}
				return rows
			}
			visibleCols := func(r int) []int {
				at := addPoint(ws.shown.Get(), ws.pan.Get())
				c0 := max(0, int(math.Floor(float64((-at.X-wallSway)/wallPitch))))
				c1 := min(l.cols-1, int(math.Floor(float64((w-at.X+wallSway)/wallPitch))))
				var cols []int
				for col := c0; col <= c1; col++ {
					if r*l.cols+col >= len(queue) {
						break
					}
					cols = append(cols, col)
				}
				return cols
			}

			plane.Children(func() {
				// Key rows and tiles individually via ui.For so panning across
				// a boundary preserves swayX and tile lift springs on every
				// row and cover that remains in view.
				ui.For(visibleRows, func(r int) wallRow { return wallRow(r) }, func(r int) {
					rr := r
					swayX := ui.AnimateTo(func() float32 {
						a.playRev.Get()
						swayTick.Get()
						if pl.Playing() && !c.Preferences().ReduceMotion {
							to, _ := rowSwayTarget(rr, c.Now())
							return to
						}
						return 0
					}, ui.Animation{Duration: wallSwayHalf, Ease: ui.EaseInOut})
					row := ui.Box().Key(wallRow(rr)).Style(
						s.Position(s.Absolute), s.Top(float32(rr)*wallPitch), s.Left(0),
						s.Width(float32(l.cols)*wallPitch), s.Height(wallTile),
						ui.LivePose(func() s.Transform { return s.Transform{X: swayX.Get()} }),
					)
					rowEls[rr] = row
					ui.OnCleanup(func() {
						if rowEls[rr] == row {
							delete(rowEls, rr)
						}
					})
					row.Children(func() {
						ui.For(func() []int { return visibleCols(rr) }, func(col int) int { return rr*l.cols + col }, func(col int) {
							i := rr*l.cols + col
							a.wallTile(&queue[i], i, float32(col)*wallPitch, playingIdx, hoverIdx, pressed)
						})
					})
				})
			})
		})
	})
}

// wallRow keys a row of the wall.
type wallRow int

// How far the rows sway across, either way, and how long one takes to
// sway from one side to the other.
const (
	wallSway     = 36
	wallSwayHalf = 7 * time.Second
)

// rowSwayTarget returns the side row r sways to at now, rows next to each
// other going opposite ways, and when it turns for the other.
func rowSwayTarget(r int, now time.Time) (float32, time.Duration) {
	half := int64(wallSwayHalf)
	k := now.UnixNano() / half
	to := float32(wallSway)
	if (k+int64(r))%2 != 0 {
		to = -to
	}
	return to, time.Duration(half - now.UnixNano()%half)
}

// wallTile is the cover of the i-th song of the queue, tr, x along its
// row, scaled to lift: the song playing stands out,
// ringed, and the one under the pointer says what it is.
func (a *app) wallTile(tr *music.Track, i int, x float32, playingIdx func() int, hoverIdx *ui.Signal[int], pressed *ui.Signal[bool]) {
	isPlaying := func() bool { return playingIdx() == i }
	isHovered := func() bool { return hoverIdx.Get() == i }
	lift := ui.AnimateTo(func() float32 {
		switch {
		case isPlaying():
			return 1.08
		case isHovered() && pressed.Get():
			return 0.96
		case isHovered():
			return 1.04
		default:
			return 1
		}
	}, ui.Animation{Spring: ui.SpringOptions{Duration: 400 * time.Millisecond, Bounce: 0.2}})
	attrs := []s.Attr{
		s.Position(s.Absolute), s.Left(x), s.Top(0), s.Width(wallTile), s.Height(wallTile), s.Radius(12),
		ui.LivePose(func() s.Transform { return s.Transform{Scale: lift.Get()} }),
		s.Shadow(func() s.BoxShadow {
			if isPlaying() {
				return s.BoxShadow{X: 0, Y: 14, Blur: 30, Spread: -8, Color: s.RGBA(0, 0, 0, 0.6)}
			}
			return s.BoxShadow{}
		}),
	}
	if tr.Unavailable {
		attrs = append(attrs, ui.LiveOpacity(0.4))
	}
	tile := ui.Box().Key(i).Style(attrs...).Label(tr.Name).ContextMenu(a.songItems(tr, ""))
	tile.Children(func() {
		a.cover(tr.Album.ImageURL, 240, wallTile, 12)
		ui.Show(isHovered, func() {
			// Its name and artists over a shade along its foot, on the
			// cover, so that they move with it.
			ui.Column().Key("caption").Style(
				s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
				s.Radius(12), s.Padding(8), s.Gap(1), s.Justify(s.End), s.TextColor(white),
				ui.GradientFill(ui.LinearGradient{From: s.RGBA(0, 0, 0, 0.78), To: s.Transparent, Angle: 0}),
			).PassThrough(true).Children(func() {
				ui.Text(tr.Name).Style(s.FontSize(12), s.FontWeight(700), s.SingleLine(true))
				if names := tr.ArtistNames(); names != "" {
					ui.Text(names).Style(s.FontSize(10.5), s.TextColor(white.Alpha(0.7)), s.SingleLine(true))
				}
			})
		})
		ui.Show(isPlaying, func() {
			ui.Box().Style(
				s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
				s.Radius(12), s.BorderWidth(2), s.BorderColor(white.Alpha(0.9)),
			).PassThrough(true)
		})
	})
}

// wallBar is the controls along the foot of the wall: where the song is,
// and the transport between how far it has gone and how far it has left.
func (a *app) wallBar(accentFn func() s.Color) {
	pl := a.pl
	a.npRise(ui.Column().Key("wall-bar").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Padding(0, 48, 24, 48), s.Gap(10)), 3).Children(func() {
		a.scrubber(&a.npScrub, glassBar(5, 8), 16, accentFn().Mix(white, 0.35)).Key("wall-scrub")
		ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				scrubTime(func() string {
					a.playRev.Get()
					a.playPosRev.Get()
					return clock(a.npScrub.at(pl))
				}, a.npScrub.isActive).Key("wall-elapsed").Style(s.FontSize(11.5))
			})
			a.transport(transportLook{color: white, onFn: func() s.Color { return glassInk(accentFn()) }, size: 22, glass: true})
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.End)).Children(func() {
				scrubTime(func() string {
					a.playRev.Get()
					a.playPosRev.Get()
					return "-" + clock(pl.Duration()-a.npScrub.at(pl))
				}, a.npScrub.isActive).Key("wall-remaining").Style(s.FontSize(11.5))
			})
		})
	})
}

func addPoint(p, q ui.Point) ui.Point { return ui.Point{X: p.X + q.X, Y: p.Y + q.Y} }

func subPoint(p, q ui.Point) ui.Point { return ui.Point{X: p.X - q.X, Y: p.Y - q.Y} }

// smoothstep goes from 0 at a to 1 at b, easing in and out.
func smoothstep(a, b, t float32) float32 {
	t = clamp01((t - a) / (b - a))
	return t * t * (3 - 2*t)
}
