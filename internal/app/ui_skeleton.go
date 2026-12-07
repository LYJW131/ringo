package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// Skeletons stand in for what is loading: gray blocks in its shape, which
// it takes the place of without moving anything, and over them a lighter
// band sweeping, across all the blocks of a view in step.

// shimmer is how the blocks of a skeleton look.
type shimmer struct {
	base, sheen style.Color
	sz          ui.Reader[ui.Size] // window size, peeked at paint time so resize updates sweep span
	span        float32            // fallback span when sz is nil
	still       bool               // the desktop asks for less motion: no band
}

const (
	shimmerPeriod = 1600 * time.Millisecond
	shimmerSweep  = 1100 * time.Millisecond // of the period, the band crossing; then it rests
	shimmerBand   = 260                     // DIPs
)

var (
	shimmerBase  = style.LightDark(style.RGBA(0, 0, 0, 0.06), white.Alpha(0.07))
	shimmerSheen = style.LightDark(style.RGBA(0, 0, 0, 0.022), white.Alpha(0.13))
)

// pageShimmer is the shimmer of the pages, on their background.
func (a *app) pageShimmer() shimmer {
	// The page is loading: what takes its place arrives later (footEdge).
	a.skelOf = a.route.Peek()
	return a.rowShimmer()
}

// rowShimmer is pageShimmer for blocks in the rows of a page that shows,
// standing in for those to come: the page isn't loading, only its end is.
func (a *app) rowShimmer() shimmer {
	return shimmer{base: shimmerBase, sheen: shimmerSheen}.in()
}

// npShimmer is the shimmer over the now playing view's backdrop.
func npShimmer() shimmer {
	return shimmer{base: white.Alpha(0.1), sheen: white.Alpha(0.2)}.in()
}

func (s shimmer) in() shimmer {
	c := ui.Current()
	s.sz = c.Size()
	s.span = s.sz.Peek().Width
	return s
}

// paint fills r, its corners rounded by radius, as a block of the skeleton.
func (s shimmer) paint(p *ui.Painter, r ui.Rect, radius float32) {
	if s.still || p.Preferences().ReduceMotion || r.W <= 0 {
		p.Fill(r, s.base, radius)
		return
	}
	span := s.span
	if s.sz != nil {
		if w := s.sz.Peek().Width; w > 0 {
			span = w
		}
	}
	at := time.Duration(p.Now().UnixNano() % int64(shimmerPeriod))
	if at >= shimmerSweep {
		p.Fill(r, s.base, radius)
		p.RepaintAfter(shimmerPeriod - at)
		return
	}
	p.AnimationFrameRate(60)
	t := float32(at) / float32(shimmerSweep)
	x := -shimmerBand/2 + t*(span+shimmerBand)
	if x+shimmerBand/2 < r.X || x-shimmerBand/2 > r.X+r.W {
		p.Fill(r, s.base, radius)
		return
	}
	// The band's place along the block, which it may lie partly beyond.
	along := func(x float32) float32 { return (x - r.X) / r.W }
	p.FillGradient(r, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: s.base, At: along(x - shimmerBand/2)},
		{Color: s.sheen, At: along(x)},
		{Color: s.base, At: along(x + shimmerBand/2)},
	}}, radius)
}

func (s shimmer) watchPrefs(el ui.Element) ui.Element {
	c := ui.Current()
	ui.Effect(func() {
		c.Preferences()
		el.Repaint()
	})
	return el
}

// bone is a block of the skeleton, as big as it is laid out.
func (s shimmer) bone(radius float32) ui.Element {
	el := ui.Box().Style(style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) { s.paint(p, r, radius) })
	return s.watchPrefs(el)
}

// text is a line of text at size, as tall as the line and as wide as it
// is laid out, its block the height of the letters.
func (s shimmer) text(size, lineHeight float32) ui.Element {
	el := ui.Box().Style(style.NoShrink(true), style.Height(size*lineHeight)).Draw(func(p *ui.Painter, r ui.Rect) {
		h := size * 0.78
		s.paint(p, ui.Rect{X: r.X, Y: r.Y + (r.H-h)/2, W: r.W, H: h}, h*0.32)
	})
	return s.watchPrefs(el)
}

// boneWidths vary the lines of a skeleton, as the lengths of what they
// stand for do, as percentages.
var boneWidths = [...]float32{62, 44, 78, 53, 70, 38, 66, 49, 82, 57, 41, 73}

func boneWidth(i int) float32 { return boneWidths[i%len(boneWidths)] }

// Skeletons of the pages, shaped as homePage, trackRows and the cards they
// show.

// homeSkeleton is Home's shelves while they load, as browseRows starts them.
// A listener's Home leads with cards three to four, Apple's picks.
func (a *app) homeSkeleton(s shimmer) {
	a.shelfSkeletonWith(s, a.account != nil)
}

// shelfSkeleton is a page of shelves while it loads: titles over rows of
// squares, as many as fit across.
func (a *app) shelfSkeleton(s shimmer) { a.shelfSkeletonWith(s, false) }

// shelfSkeletonWith is shelfSkeleton, its first row cards three to four,
// as portraitCard's, with no words under them, as they have none.
func (a *app) shelfSkeletonWith(s shimmer, portrait bool) {
	sz := ui.Current().Size()
	type shelfSkelKey struct {
		n, pn int
	}
	ui.DynamicOn(func() shelfSkelKey {
		m := shelfMetricsFor(sz.Get().Width)
		n, _ := m.fit(squareMin)
		pn, _ := m.fit(portraitMin)
		return shelfSkelKey{n: n, pn: pn}
	}, func(k shelfSkelKey) {
		cardW := func(minW float32) float32 {
			_, w := shelfMetricsFor(sz.Get().Width).fit(minW)
			return w
		}
		ui.Column().Key("shelf-skeleton").Style(style.Padding(0, 12, 0, 12)).Children(func() {
			for row := range 2 {
				ui.Column().Key(row).Style(style.Margin(float32(row)*sectionGap, 0, 0, 0), style.Gap(12)).Children(func() {
					s.text(18, 1.3).Style(style.Width(140))
					ui.Row().Style(style.Gap(shelfGap)).Children(func() {
						if portrait && row == 0 {
							for i := range k.pn {
								s.bone(portraitRadius).Key(i).Style(
									style.Width(func() float32 { return cardW(portraitMin) }),
									style.Height(func() float32 { return cardW(portraitMin) * 4 / 3 }),
								)
							}
							return
						}
						for i := range k.n {
							ui.Column().Key(i).Style(style.Width(func() float32 { return cardW(squareMin) }), style.Gap(7)).Children(func() {
								s.bone(artRadius).Style(
									style.Width(func() float32 { return cardW(squareMin) }),
									style.Height(func() float32 { return cardW(squareMin) }),
								)
								s.text(12.5, 1.3).Style(style.Width(style.Percent(boneWidth(i + row))))
							})
						}
					})
				})
			}
		})
	})
}

// librarySkeleton is a page of the listener's library, id, while it loads:
// its songs in rows, or its cards in a grid, without a title over them, as
// the page has none.
func (a *app) librarySkeleton(s shimmer, id string) {
	c := ui.Current()
	if base, _ := music.ParseLibraryPage(id); base == music.PageLibrarySongs {
		h := c.Size().Peek().Height
		for i := range max(8, int(h/54)) {
			a.trackRowSkeleton(s, i, true).Key(i)
		}
		return
	}
	artists := id == music.PageLibraryArtist
	ui.Column().Key("library-skeleton").Children(func() {
		for row := range 2 {
			a.cardsSkeletonRow(s, artists, row).Key(row)
		}
	})
}

// cardsSkeletonRow is row number row of a library's cards while they load, or
// of those yet to come.
func (a *app) cardsSkeletonRow(s shimmer, artists bool, row int) ui.Element {
	// As shelfGrid lays out the cards, squareCard and circleCard their
	// pictures and cardLines their words: an artist's name alone, under
	// their round picture.
	min, gap, align := float32(squareMin), float32(7), style.Start
	if artists {
		min, gap, align = circleMin, 8, style.Center
	}
	sz := ui.Current().Size()
	return ui.Row().Style(style.Gap(shelfGap), style.Align(style.Start), style.Margin(0, 12, 24, 12)).Children(func() {
		ui.DynamicOn(func() int {
			n, _ := shelfMetricsFor(sz.Get().Width).fit(min)
			return n
		}, func(n int) {
			cardW := func() float32 {
				_, w := shelfMetricsFor(sz.Get().Width).fit(min)
				return w
			}
			for i := range n {
				ui.Column().Key(i).Style(style.Width(cardW), style.Gap(gap), style.Align(align)).Children(func() {
					if artists {
						s.bone(artRadius).Style(style.Width(cardW), style.Height(cardW), style.Radius(func() float32 { return cardW() / 2 }))
					} else {
						s.bone(artRadius).Style(style.Width(cardW), style.Height(cardW))
					}
					ui.Column().Style(style.Gap(1), style.Width(cardW), style.Align(align)).Children(func() {
						s.text(12.5, 1.3).Style(style.Width(style.Percent(boneWidth(i + row))))
						if !artists {
							s.text(12, 1.3).Style(style.Width(style.Percent(boneWidth(i+row+4) * 0.7)))
						}
					})
				})
			}
		})
	})
}

// trackSkeleton is trackRows while its tracks load: rows of blocks under
// the header, which may hold blocks of its own.
func (a *app) trackSkeleton(s shimmer, covers bool, header func()) {
	h := ui.Current().Size().Peek().Height
	a.rowsSkeleton(header, func() {
		for i := range max(8, int(h/54)) {
			a.trackRowSkeleton(s, i, covers).Key(i)
		}
	})
}

// rowsSkeleton is a page of rows while they load, rows under header.
func (a *app) rowsSkeleton(header func(), rows func()) {
	c := ui.Current()
	tb := c.TitleBar()
	c.Post(func() {
		a.setEdges(false, true)
	})
	ui.Column().Key("skeleton").Style(
		style.Grow(1),
		style.Dynamic(func() style.Attr {
			a.playRev.Get()
			top, bottom := insetsFor(tb)
			return style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)
		}),
	).Children(func() {
		a.startMark()
		header()
		rows()
	})
}

// trackRowSkeleton is trackRow's row i while it loads.
func (a *app) trackRowSkeleton(s shimmer, i int, covers bool) ui.Element {
	sz := ui.Current().Size()
	return ui.Row().Style(style.Height(54), style.NoShrink(true), style.Padding(0, 12, 0, 12), style.Gap(14), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(26), style.Align(style.Center), style.Justify(style.Center)).Children(func() { s.text(13, 1.3).Style(style.Width(12)) })
		if covers {
			s.bone(6).Style(style.Width(38), style.Height(38))
		}
		ui.Column().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
			s.text(14, 1.3).Style(style.Width(style.Percent(boneWidth(i) * 0.8)))
			s.text(12.5, 1.3).Style(style.Width(style.Percent(boneWidth(i+5) * 0.55)))
		})
		ui.Show(func() bool { return sz.Get().Width-sidebarWidth > 820 }, func() {
			ui.Box().Style(style.Grow(2), style.Basis(0), style.MinWidth(0)).Children(func() {
				s.text(12.5, 1.3).Style(style.Width(style.Percent(boneWidth(i+3) * 0.8)))
			})
		})
		ui.Box().Style(style.Width(32), style.Height(32))
		ui.Row().Style(style.Width(44), style.Justify(style.End)).Children(func() { s.text(12.5, 1.3).Style(style.Width(30)) })
	})
}

// playlistSkeleton is a playlist's page while it loads: its header, the
// head of its table and its songs, each where playlistColumns and
// playlistRow put theirs, so that nothing moves as the songs come.
func (a *app) playlistSkeleton(s shimmer) {
	sz := ui.Current().Size()
	a.rowsSkeleton(func() { a.playlistHeaderSkeleton(s) }, func() {
		// The head's hairline, without its words.
		ui.Row().Key("head").Style(style.Height(30), style.NoShrink(true), style.Margin(0, 12), style.BorderColor(appPalette.hairline), style.BorderWidth(0, 0, 0.5, 0))
		type plSkelKey struct {
			rows int
			wide bool
		}
		ui.DynamicOn(func() plSkelKey {
			st := sz.Get()
			return plSkelKey{
				rows: max(8, int(st.Height/52)),
				wide: shelfMetricsFor(st.Width).inner > 760,
			}
		}, func(k plSkelKey) {
			for i := range k.rows {
				ui.Row().Key(i).Style(style.Height(52), style.NoShrink(true), style.Margin(0, 12), style.Padding(0, 8, 0, 8), style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.Row().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
						s.bone(4).Style(style.Width(40), style.Height(40))
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							s.text(13.5, 1.3).Style(style.Width(style.Percent(boneWidth(i) * 0.8)))
							if !k.wide {
								s.text(12.5, 1.3).Style(style.Width(style.Percent(boneWidth(i+5) * 0.55)))
							}
						})
					})
					if k.wide {
						for j := range 2 {
							ui.Box().Key(j).Style(style.Grow(2), style.Basis(0), style.MinWidth(0)).Children(func() {
								s.text(13, 1.3).Style(style.Width(style.Percent(boneWidth(i+3+4*j) * 0.7)))
							})
						}
					}
					ui.Box().Style(style.Width(30), style.Height(30))
					ui.Row().Style(style.Width(44), style.Justify(style.End)).Children(func() { s.text(13, 1.3).Style(style.Width(30)) })
					ui.Box().Style(style.Width(24))
				})
			}
		})
	})
}

// albumSkeleton is an album's page while it loads: its header, and its songs
// in albumTrackRow's rows of a line each. Most albums are of one disc, whose
// songs have no title over them.
func (a *app) albumSkeleton(s shimmer) {
	h := ui.Current().Size().Peek().Height
	a.rowsSkeleton(func() { a.playlistHeaderSkeleton(s) }, func() {
		for i := range max(10, int(h/44)) {
			ui.Row().Key(i).Style(style.Height(44), style.NoShrink(true), style.Margin(0, 12), style.Padding(0, 8, 0, 8), style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(12))
				ui.Box().Style(style.Width(24), style.Align(style.Center), style.Justify(style.Center)).Children(func() { s.text(13, 1.3).Style(style.Width(10)) })
				ui.Box().Style(style.Grow(3), style.Basis(0), style.MinWidth(0)).Children(func() {
					s.text(13.5, 1.3).Style(style.Width(style.Percent(boneWidth(i) * 0.6)))
				})
				ui.Box().Style(style.Width(30), style.Height(30))
				ui.Row().Style(style.Width(44), style.Justify(style.End)).Children(func() { s.text(13, 1.3).Style(style.Width(30)) })
				ui.Box().Style(style.Width(24))
			})
		}
	})
}

// playlistHeaderSkeleton is playlistHeader while the playlist loads.
func (a *app) playlistHeaderSkeleton(s shimmer) {
	ui.Row().Style(style.Gap(30), style.Align(style.End), style.Margin(0, 12, 28, 12)).Children(func() {
		s.bone(8).Style(style.Width(detailCover), style.Height(detailCover))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			s.text(12, 1.3).Style(style.Width(36))
			s.text(30, 1.2).Style(style.Width(style.Percent(48)))
			s.text(13, 1.3).Style(style.Width(180))
			ui.Column().Style(style.Margin(2, 0, 0, 0)).Children(func() {
				s.text(12.5, 1.45).Style(style.Width(style.Percent(78)))
				s.text(12.5, 1.45).Style(style.Width(style.Percent(52)))
			})
			ui.Row().Style(style.Gap(10), style.Margin(10, 0, 0, 0)).Children(func() {
				s.bone(18).Style(style.Width(92), style.Height(36))
				s.bone(18).Style(style.Width(120), style.Height(36))
			})
		})
	})
}

// Skeletons of the now playing view.

// lyricsSkeleton is lyricsPane's lines while they load.
func lyricsSkeleton(s shimmer) {
	ui.Column().Style(style.Gap(6), style.Padding(0, 8, 0, 0)).Children(func() {
		for i := range 7 {
			ui.Box().Key(i).Style(style.Padding(10, 12)).Children(func() {
				s.text(30, 1.25).Style(style.Width(style.Percent(boneWidth(i+1) * 0.9)))
			})
		}
	})
}

// stageSkeleton is stageLine's words while the lyrics load.
func stageSkeleton(s shimmer, f, w float32) {
	ui.Row().Style(style.Wrap(true), style.Justify(style.Center), style.Align(style.Center), style.Padding(0, w*0.1), style.Gap(f*0.35)).Children(func() {
		for i, n := range []float32{2.2, 1.3, 3.1, 1.8} {
			s.bone(f*0.22).Key(i).Style(style.Width(f*n), style.Height(f*0.85))
		}
	})
}
