package app

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// What the pages of an album and a playlist share, as Apple Music lays them
// out: a header of the cover beside the title, who made it, what the editors
// say of it and the buttons that play it; the songs in rows; and after
// them, the sections of the page, as shelves. A page whose picture gives a
// color is tinted with it, fading down to the page's own.

// detailCover is the size of the cover heading an album's or a playlist's
// page.
const detailCover = 232

// tintHeight is how far down the window a page's tint fades out.
const tintHeight = 720

// detailListDynamic lists reactive rows over an optional top tint so page
// headers and motion covers stay mounted when window resizing changes shelf
// row layouts below them.
func detailListDynamic[T comparable, K comparable](a *app, itemsFn func() []T, keyFn func(T) K, tint music.Colors, row func(it T, first, last bool)) {
	type detailRow struct {
		it    T
		first bool
		last  bool
	}
	c := ui.Current()
	tb := c.TitleBar()
	var count int
	wrapped := func() []detailRow {
		items := itemsFn()
		count = len(items)
		out := make([]detailRow, len(items))
		for i, it := range items {
			out[i] = detailRow{it: it, first: i == 0, last: i == len(items)-1}
		}
		return out
	}
	ui.Box().Key("detail").Style(style.Grow(1)).Children(func() {
		// Under the list, positioned before it: what is positioned later
		// paints over it. Uses Dynamic (not LightDark) because each album has
		// its own hex tint.
		if tint.BG != "" {
			ui.Box().Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(tintHeight),
				style.Dynamic(func() style.Attr {
					p := paletteFor(c.Theme())
					color, ok := pageTint(tint.BG, p)
					if !ok {
						return style.Attr{}
					}
					return ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
						{Color: color, At: 0},
						{Color: color.Mix(p.bg, 0.5), At: 0.55},
						{Color: p.bg, At: 1},
					}})
				}),
			).IgnoreInput(true)
		}
		list := ui.List(wrapped, func(dr detailRow) K { return keyFn(dr.it) }, func(dr detailRow, _ ui.ListRow) {
			ui.Column().Children(func() {
				if dr.first {
					a.startMark()
				}
				row(dr.it, dr.first, dr.last)
				if dr.last {
					a.endMark()
				}
			})
		}).Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
			style.Dynamic(func() style.Attr {
				top, bottom := insetsFor(tb)
				return style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)
			}),
		)
		top, bottom := a.insets()
		list.Key(a.route.Peek()).TrackScroll(a.trackScroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
		a.trackListView = list
		a.watchPageEdges(a.trackScroll)
		a.pageBars(list.Element, a.trackScroll, func() int {
			_ = c.Size().Get()
			return count
		})
	})
}

// detailList lists the n rows of a page, which row builds, under its bars,
// tinted from the top of the window with tint if it has one.
func (a *app) detailList(n int, tint music.Colors, row func(i int)) {
	indices := make([]int, n)
	for i := range indices {
		indices[i] = i
	}
	detailListDynamic(a, func() []int { return indices }, func(i int) int { return i }, tint, func(i int, _, _ bool) {
		row(i)
	})
}

// pageTint is the color a page is tinted with from the color hex of its
// picture: as dark as keeps the light text of the dark appearance easy to
// read on it, or as light as keeps the dark text of the light one, and
// there no stronger than a pastel: a cover that is light already, a yellow
// one, would else tint the page with itself as it is.
func pageTint(hex string, p palette) (style.Color, bool) {
	c := hexColor(hex, style.Transparent)
	if c == style.Transparent {
		return c, false
	}
	toward, limit := style.RGB(255, 255, 255), 0.72
	if p.dark {
		toward, limit = style.RGB(0, 0, 0), 0.045
	}
	// Mixed in steps, as luminance is far from linear in the mix.
	for range 24 {
		l := luminance(c)
		if p.dark && l <= limit || !p.dark && l >= limit && chroma(c) <= lightTintChroma {
			break
		}
		c = c.Mix(toward, 0.12)
	}
	return c, true
}

// lightTintChroma is how colorful a page's tint may be in the light
// appearance, as chroma reckons it: about what the tints of covers of
// middling colors come to by themselves.
const lightTintChroma = 0.07

// linear is the light a channel of a color gives, of all it can: v with
// sRGB's curve undone.
func linear(v uint8) float64 {
	s := float64(v) / 255
	if s <= 0.04045 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}

// luminance is the relative luminance of c, as WCAG reckons contrast.
func luminance(c style.Color) float64 {
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

// chroma is how colorful c is, as Oklab reckons it: 0 for a gray, and
// about 0.3 for the strongest colors a screen shows.
func chroma(c style.Color) float64 {
	r, g, b := linear(c.R), linear(c.G), linear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return math.Hypot(1.9779984951*l-2.4285922050*m+0.4505937099*s, 0.0259040371*l+0.7827717662*m-0.8086757660*s)
}

// detailHeader heads an album's or a playlist's page: its cover, moving
// where it has a video, and beside it what lines builds, its title and who made it and the rest, then the
// editors' words, notes, and the buttons that play it, with what extra adds
// at their end. extra is told whether the row is short of room for Add to
// Library in words, which then goes to its icon alone, as Apple Music's does.
func (a *app) detailHeader(cover string, mv moving, lines func(), notes string, tracks []music.Track, extra func(compact bool)) {
	p := appPalette
	sz := ui.Current().Size()
	ui.Row().Style(style.Gap(30), style.Align(style.End), style.Margin(0, 12, 28, 12)).Children(func() {
		box := ui.Box().Style(
			style.Width(detailCover), style.Height(detailCover), style.Radius(8), style.NoShrink(true),
			style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 34, Spread: -10, Color: p.cardShade}),
			style.BorderWidth(0.5), style.BorderColor(p.hairline),
		)
		box.Children(func() {
			a.coverFill(cover, mv, 600, 8)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			lines()
			if notes = strings.TrimSpace(notes); notes != "" {
				a.notes(notes)
			}
			// Recompute compact/tight mode when window width crosses thresholds.
			need := float32(4*pillGap + roundSize)
			if len(tracks) > 0 {
				need += pillWidth(T("Play"), true) + pillWidth(T("Shuffle"), true)
			}
			addW := pillWidth(T("Add to Library"), true)
			mode := func() [2]bool {
				room := shelfMetricsFor(sz.Get().Width).inner - detailCover - 30
				compact := need+addW > room
				tight := compact && need+roundSize > room
				return [2]bool{compact, tight}
			}
			ui.DynamicOn(mode, func(m [2]bool) {
				compact, tight := m[0], m[1]
				ui.Row().Style(style.Gap(pillGap), style.Align(style.Center), style.Margin(18, 0, 0, 0)).Children(func() {
					if len(tracks) > 0 {
						a.playButtons(tracks, tight)
					}
					ui.Spacer()
					if extra != nil {
						extra(compact)
					}
				})
			})
		})
	})
}

// pillGap is the room between the buttons of a page's header.
const pillGap = 10

// roundSize is the size of the round buttons of a page's header, as its
// dots.
const roundSize = 36

// detailTitle is the title of an album or a playlist, with the E of one
// that's explicit.
func (a *app) detailTitle(title string, explicit bool) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text(title).Style(style.FontSize(24), style.FontWeight(700), style.LetterSpacing(-0.4), style.MaxLines(2), style.LineHeight(1.2), style.Shrink(1), style.MinWidth(0))
		if explicit {
			a.explicitMark()
		}
	})
}

// notesLines is how many lines of what the editors say a header shows,
// until More shows it all.
const notesLines = 3

// notesWidth is how wide what the editors say goes, at most.
const notesWidth = 600

// notes is what the editors say of an album or a playlist, as many lines
// as notesLines, the last of them fading out under More where there's more
// to it, as Music's does, which shows it all, with Less after it.
func (a *app) notes(text string) {
	p := appPalette
	sz := ui.Current().Size()
	curRoute := a.route.Peek()
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "\n", " \n ")), " ")
	text = strings.ReplaceAll(text, " \n ", "\n")
	const size, leading = 12.5, 1.45
	line := ui.ShapeText("M", style.FontSize(size), 0).Height
	notesWidthFn := func() float32 {
		return max(120, min(notesWidth, shelfMetricsFor(sz.Get().Width).inner-detailCover-30))
	}
	body := func(maxLines int) ui.Element {
		attrs := []style.Attr{style.FontSize(size), style.LineHeight(leading), style.TextColor(p.muted)}
		if maxLines > 0 {
			attrs = append(attrs, style.MaxLines(maxLines))
		}
		return ui.Text(text).Style(attrs...)
	}
	ui.Column().Key("notes").Style(style.MaxWidth(notesWidth), style.Margin(16, 0, 0, 0)).Children(func() {
		ui.DynamicOn(func() bool {
			w := notesWidthFn()
			h := ui.ShapeText(text, style.FontSize(size), w).Height
			return line > 0 && h/line > notesLines+0.5
		}, func(more bool) {
			if !more {
				body(notesLines)
				return
			}
			isOpen := func() bool { return a.notesOpen.Get() == curRoute }
			toggle := func(label string, extra ...style.Attr) ui.Element {
				hovered := ui.NewSignal(false)
				b := ui.ButtonBase().Key("more").Style(extra...).FocusRing(false).Label(label).
					OnHover(hovered.Set).
					OnClick(func() {
						if a.notesOpen.Peek() == curRoute {
							a.notesOpen.Set(route{})
						} else {
							a.notesOpen.Set(curRoute)
						}
					})
				b.Children(func() {
					ui.Text(label).Style(
						style.FontSize(11.5), style.FontWeight(700),
						style.TextColor(func() style.Color {
							if hovered.Get() {
								return p.accent
							}
							return p.text
						}),
					)
				})
				return b
			}
			ui.Show(isOpen, func() {
				body(0)
				toggle(T("Less"), style.AlignSelf(style.End), style.Margin(2, 0, 0, 0))
			}, func() {
				const pitch = size * leading
				above := float32(notesLines-1) * pitch
				ui.Box().Style(style.Height(above), style.Overflow(style.Clip)).Children(func() { body(notesLines) })
				last := ui.Box().Key("last").Style(style.Height(pitch))
				moreLabel := T("More")
				moreW := ui.ShapeText(moreLabel, style.Of(style.FontSize(11.5), style.FontWeight(700)), 0).Width
				black := style.RGB(0, 0, 0)
				last.Children(func() {
					masked := ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Overflow(style.Clip)).IgnoreInput(true)
					lastSz := last.Size()
					ui.Effect(func() {
						w := lastSz.Get().Width
						if w <= 0 {
							w = notesWidthFn()
						}
						masked.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
							{Color: black, At: 0},
							{Color: black, At: max(0, 1-(moreW+notesFade+6)/w)},
							{Color: style.Transparent, At: max(0, 1-(moreW+6)/w)},
							{Color: style.Transparent, At: 1},
						}}})
					})
					masked.Children(func() {
						body(notesLines).Style(style.Position(style.Absolute), style.Top(-above), style.Left(0), style.Right(0))
					})
					toggle(moreLabel, style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Align(style.Center))
				})
			})
		})
	})
}

// notesFade is how far the last line of what the editors say fades out
// before More.
const notesFade = 56

// libraryButton adds what kind and id name to the listener's library; once
// it's there, it is the star that makes it a favorite instead, as Apple
// Music has it, where a thing is added before it's a favorite. Deleting it
// from the library is for its menu. compact, the button to add is its icon
// alone, its words its label and tooltip. was and favorite are what the
// source said of it.
func (a *app) libraryButton(kind, id string, wasFn func() bool, favorite, compact bool) {
	p := appPalette
	inFn := func() bool {
		a.inLibRev.Get()
		return a.library.inLibrary(kind, id, wasFn())
	}
	onFn := func() bool {
		a.likesRev.Get()
		return inFn() && a.library.isFavorite(kind, id, favorite)
	}
	add := T("Add to Library")
	full := pillWidth(add, true)

	labelFn := func() string {
		if inFn() {
			if onFn() {
				return T("Undo Favorite")
			}
			return T("Favorite")
		}
		return add
	}
	w := ui.AnimateTo(func() float32 {
		if !inFn() && !compact {
			return full
		}
		return roundSize
	}, libraryMorph)
	shown := ui.AnimateTo(func() float32 {
		if !inFn() && !compact {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})
	pop := ui.NewAnimated(1, pressSpring)

	b := ui.ButtonBase().Key("library").Style(
		style.Height(roundSize), style.NoShrink(true), style.Radius(999),
		style.Align(style.Center), style.Justify(style.Start), style.TextColor(p.text), style.Overflow(style.Clip),
		style.Width(func() style.Length { return style.Px(w.Get()) }),
		style.PaddingStart(func() float32 {
			size := float32(14)
			if inFn() {
				size = 15
			}
			t := max(0, min(1, (w.Get()-roundSize)/(full-roundSize)))
			return (roundSize-size)/2 + (18-(roundSize-size)/2)*t
		}),
		style.Background(quietPillBg),
		style.Hover(style.Background(pillHoverColor(quietPillBg))),
		style.Pressed(style.Scale(0.96)),
		ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: ui.Snappy}),
		ui.LivePose(ui.AnimatedPose{Scale: pop}),
	).Label(labelFn).Tooltip(func() string {
		if inFn() || compact {
			return labelFn()
		}
		return ""
	}).FocusRing(false)

	b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if !inFn() {
				return iconPlus
			}
			if onFn() {
				return iconStarFill
			}
			return iconStar
		}).Key("icon").Style(
			style.NoShrink(true),
			style.Width(func() style.Length {
				if inFn() {
					return 15
				}
				return 14
			}),
			style.Height(func() style.Length {
				if inFn() {
					return 15
				}
				return 14
			}),
			style.TextColor(func() style.Color {
				if onFn() {
					return p.accent
				}
				return p.text
			}),
		).ContentTransition(ui.ContentTransition{})
		ui.Show(func() bool { return w.Get() > roundSize+0.5 && shown.Get() > 0.01 }, func() {
			ui.Text(add).Style(
				style.FontSize(14), style.FontWeight(600), style.SingleLine(true),
				style.NoShrink(true), style.Margin(0, 0, 0, 8),
				ui.LiveOpacity(shown),
			).AccessHidden(true)
		})
	})
	b.OnClick(func() {
		in := a.library.inLibrary(kind, id, wasFn())
		if !in {
			a.setInLibrary(kind, id, true)
			return
		}
		pop.Jump(0.8)
		pop.Set(1)
		on := a.library.isFavorite(kind, id, favorite)
		a.setFavorite(kind, id, !on)
	})
}

// libraryMorph is how the button to add something narrows to its star, and
// widens again as it's deleted.
var libraryMorph = ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.12}}

// moreButton is the dots that open a page's menu, menu.
func (a *app) moreButton(menu func(m *ui.Menu)) {
	if menu == nil {
		return
	}
	b := a.roundHeaderButton(T("More")).Key("more")
	b.Children(func() { ui.Icon(iconMore).Style(style.Width(16), style.Height(16)) })
	b.Menu(menu)
}

// roundHeaderButton is a round button of a page's header, labeled label,
// filled as its pills are.
func (a *app) roundHeaderButton(label string) ui.Element {
	return ui.ButtonBase().Style(
		style.Width(roundSize), style.Height(roundSize), style.NoShrink(true),
		style.Radius(999), style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(appPalette.text),
		style.Background(quietPillBg),
		style.Hover(style.Background(pillHoverColor(quietPillBg))),
	).Label(label).FocusRing(false)
}

// The badges of how something sounds at its best (music.Traits), in our own
// words: Apple Music's words for them are not among its texts.
var (
	traitAtmos   = N("Dolby Atmos")
	traitHiRes   = N("Hi-Res Lossless")
	traitLosless = N("Lossless")
	traitMaster  = N("Apple Digital Master")
)

// traitLabels are the badges of traits, the best first.
func traitLabels(tr music.Traits) []string {
	var out []string
	if tr.Atmos {
		out = append(out, traitAtmos)
	}
	switch {
	case tr.HiRes:
		out = append(out, traitHiRes)
	case tr.Lossless:
		out = append(out, traitLosless)
	}
	if tr.DigitalMaster {
		out = append(out, traitMaster)
	}
	return out
}

// traitBadge is a small outlined label of how something sounds.
func traitBadge(label string, color style.Color) ui.Element {
	return ui.Text(T(label)).Key(label).Style(
		style.FontSize(9.5), style.FontWeight(700), style.LetterSpacing(0.3),
		style.TextColor(color), style.SingleLine(true), style.Padding(1, 5), style.Radius(3),
		style.BorderWidth(1), style.BorderColor(color.Alpha(0.55)),
	)
}

// traitBadgeWidth is how wide traitBadge draws label.
func traitBadgeWidth(label string) float32 {
	text := T(label)
	w := ui.ShapeText(text, style.Of(style.FontSize(9.5), style.FontWeight(700)), 0).Width
	return w + 0.3*float32(utf8.RuneCountInString(text)) + 2*5 + 2
}

// traitBadges are the badges of traits, in a row.
func (a *app) traitBadges(tr music.Traits, color style.Color) {
	labels := traitLabels(tr)
	if len(labels) == 0 {
		return
	}
	ui.Row().Key("traits").Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		for _, l := range labels {
			traitBadge(l, color)
		}
	})
}

// released is the day something came out, as the listener's language says
// a date, from as the source has it, such as 2024-03-01: a year alone stays
// one, and what isn't a date is as it was.
func released(s string) string {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format(T("January 2, 2006"))
	}
	return s
}

// year is the year of a date as the source has it, or "".
func year(s string) string {
	if len(s) >= 4 {
		if _, err := time.Parse("2006", s[:4]); err == nil {
			return s[:4]
		}
	}
	return ""
}

// listLength says how many songs tracks are and how long they play, as the
// foot of an album's page does.
func listLength(tracks []music.Track) string {
	var d time.Duration
	for i := range tracks {
		d += tracks[i].Length()
	}
	m := int(d.Round(time.Minute) / time.Minute)
	length := Tf("%d min", m)
	if m >= 60 {
		length = Tf("%d hr %d min", m/60, m%60)
	}
	return fmt.Sprintf(TC("%s, %s", "length"), songCount(len(tracks)), length)
}

// songCount says how many songs there are, as Apple Music does.
func songCount(n int) string {
	if n == 1 {
		return T("1 Song")
	}
	return Tf("%d Songs", n)
}

// weekdays are the days of the week, from Sunday, as an update is told.
var weekdays = [...]string{N("Sunday"), N("Monday"), N("Tuesday"), N("Wednesday"), N("Thursday"), N("Friday"), N("Saturday")}

// updated says when a playlist last changed, from modified as the source
// has it, such as 2026-03-01T08:00:00Z, as now is: today, yesterday, the day
// of the week within one, last week, or else the day. Unreadable, it says
// nothing.
func updated(modified string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, modified)
	if err != nil {
		return ""
	}
	t = t.In(now.Location())
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()) }
	days := int(day(now).Sub(day(t)).Hours()/24 + 0.5)
	switch {
	case days <= 0:
		return T("Updated Today")
	case days == 1:
		return T("Updated Yesterday")
	case days < 7:
		return Tf("Updated %s", T(weekdays[t.Weekday()]))
	case days < 14:
		return T("Updated Last Week")
	}
	return Tf("Updated %s", t.Format(T("January 2, 2006")))
}

// shelfRowsFor are the rows of a page's sections after its songs, laid out as
// shelves for window width w, which rows from from on of a page's list show (sectionsRow).
func (a *app) shelfRowsFor(secs []music.Section, w float32) []browseRow {
	if len(secs) == 0 {
		return nil
	}
	return a.shelfLayoutFor(secs, false, w)
}

// sectionsRow shows row r of the sections of a page after its songs, the
// first well below them.
func (a *app) sectionsRow(secs []music.Section, rows []browseRow, i int, w float32) {
	r := rows[i]
	if i == 0 {
		// The first title keeps no room above it of its own (shelfTitle).
		ui.Box().Style(style.Height(sectionGap + 10))
		if r.kind != rowTitle {
			r.spaced = false
		}
	}
	a.shelfRow(secs, r, w)
}
