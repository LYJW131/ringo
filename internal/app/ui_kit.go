package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/player"
)

// palette holds the app's colors, for the light and the dark appearance.
type palette struct {
	dark      bool
	bg        style.Color // the content's background
	sidebar   style.Color // under the sidebar where no material shows
	text      style.Color
	muted     style.Color
	faint     style.Color
	hairline  style.Color
	hover     style.Color
	press     style.Color
	blank     style.Color // where a picture hasn't come or there is none
	accent    style.Color
	onAccent  style.Color
	cardShade style.Color
}

var (
	lightPalette = palette{
		bg:        style.Hex("#ffffff"),
		sidebar:   style.Hex("#f4f4f6"),
		text:      style.Hex("#1d1d1f"),
		muted:     style.RGBA(60, 60, 67, 0.62),
		faint:     style.RGBA(60, 60, 67, 0.32),
		hairline:  style.RGBA(0, 0, 0, 0.07),
		hover:     style.RGBA(0, 0, 0, 0.04),
		press:     style.RGBA(0, 0, 0, 0.08),
		blank:     style.RGBA(0, 0, 0, 0.075),
		accent:    style.Oklch(0.57, 0.215, 14),
		onAccent:  style.Hex("#ffffff"),
		cardShade: style.RGBA(0, 0, 0, 0.16),
	}
	darkPalette = palette{
		dark:      true,
		bg:        style.Hex("#141416"),
		sidebar:   style.Hex("#1c1c1f"),
		text:      style.Hex("#f5f5f7"),
		muted:     style.RGBA(235, 235, 245, 0.56),
		faint:     style.RGBA(235, 235, 245, 0.3),
		hairline:  style.RGBA(255, 255, 255, 0.07),
		hover:     style.RGBA(255, 255, 255, 0.06),
		press:     style.RGBA(255, 255, 255, 0.1),
		blank:     style.RGBA(255, 255, 255, 0.1),
		accent:    style.Oklch(0.66, 0.2, 14),
		onAccent:  style.Hex("#ffffff"),
		cardShade: style.RGBA(0, 0, 0, 0.45),
	}
	// appPalette resolves light or dark at paint time so styles follow theme
	// changes without reactive bindings.
	appPalette = palette{
		bg:        style.LightDark(lightPalette.bg, darkPalette.bg),
		sidebar:   style.LightDark(lightPalette.sidebar, darkPalette.sidebar),
		text:      style.LightDark(lightPalette.text, darkPalette.text),
		muted:     style.LightDark(lightPalette.muted, darkPalette.muted),
		faint:     style.LightDark(lightPalette.faint, darkPalette.faint),
		hairline:  style.LightDark(lightPalette.hairline, darkPalette.hairline),
		hover:     style.LightDark(lightPalette.hover, darkPalette.hover),
		press:     style.LightDark(lightPalette.press, darkPalette.press),
		blank:     style.LightDark(lightPalette.blank, darkPalette.blank),
		accent:    style.LightDark(lightPalette.accent, darkPalette.accent),
		onAccent:  style.Hex("#ffffff"),
		cardShade: style.LightDark(lightPalette.cardShade, darkPalette.cardShade),
	}
	// Static alpha variants of appPalette tokens: calling .Alpha on a LightDark
	// color blends against black rather than the resolved palette color.
	accentRingColor   = style.LightDark(lightPalette.accent.Alpha(0.25), darkPalette.accent.Alpha(0.25))
	accentBorderColor = style.LightDark(lightPalette.accent.Alpha(0.6), darkPalette.accent.Alpha(0.6))
	accentPlayingTint = style.LightDark(lightPalette.accent.Alpha(0.09), darkPalette.accent.Alpha(0.09))
	textSoftColor     = style.LightDark(lightPalette.text.Alpha(0.75), darkPalette.text.Alpha(0.75))
)

// useAccent makes the app's accent the theme's, with its hover and press: left
// alone, those stay MyGo's blue, which primary buttons turned under the pointer.
// They go darker in light mode; in dark mode hover goes lighter, as MyGo's do.
func useAccent(t *ui.Theme, p palette) {
	black, white := style.Hex("#000000"), style.Hex("#ffffff")
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.AccentHover, t.AccentPressed = p.accent.MixOklab(black, 0.1), p.accent.MixOklab(black, 0.2)
	if p.dark {
		t.AccentHover, t.AccentPressed = p.accent.MixOklab(white, 0.15), p.accent.MixOklab(black, 0.15)
	}
}

func paletteFor(t *ui.Theme) palette {
	if t != nil && t.Dark {
		return darkPalette
	}
	return lightPalette
}

// ringoThemes builds the app's light and dark themes with scrollbars scaled by
// scrollAlpha (0..1).
func ringoThemes(scrollAlpha float32) (light, dark *ui.Theme) {
	lt := *ui.LightTheme()
	useAccent(&lt, lightPalette)
	lt.Selection = lightPalette.accent.Alpha(0.3)
	lt.Scrollbar = lt.Scrollbar.Alpha(scrollAlpha)

	dt := *ui.DarkTheme()
	useAccent(&dt, darkPalette)
	dt.Selection = darkPalette.accent.Alpha(0.3)
	dt.Scrollbar = dt.Scrollbar.Alpha(scrollAlpha)
	return &lt, &dt
}

// iconButton is a borderless button showing an icon, which a soft circle
// marks under the pointer and which gives a little as it is pressed. With
// no words of its own, it says what it does in a tip once the pointer rests
// on it, as the buttons of a toolbar do.
func iconButton(icon *ui.SVG, size float32, color style.Color, label string) ui.Element {
	return bareIconButton(icon, size, color, label).Tooltip(label)
}

// bareIconButton is iconButton without its tip, for where one has no room
// to show, as in the notch, or would cover what the button opened.
func bareIconButton(icon *ui.SVG, size float32, color style.Color, label string) ui.Element {
	b := roundButton(size, color, label)
	b.Children(func() { ui.Icon(icon).Style(style.Width(size), style.Height(size)) })
	return b
}

// playButton is the icon button that plays and pauses, its icon turning
// from one into the other.
func playButton(playing func() bool, size float32, color style.Color) ui.Element {
	b := roundButton(size, color, T("Play/Pause"))
	b.Children(func() { playPause(playing, size) })
	return b
}

// playPause draws the icon of a button that plays and pauses: as it
// goes from one to the other, the icon going shrinks and fades as the one
// coming grows in, with a little spring.
func playPause(playing func() bool, size float32) {
	v := ui.AnimateTo(func() float32 {
		if playing() {
			return 1
		}
		return 0
	}, ui.Animation{Spring: ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.3}})
	ui.Box().Style(style.Width(size), style.Height(size)).Children(func() {
		ui.Icon(iconPlay).Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0),
			style.Width(size), style.Height(size),
			ui.LiveOpacity(func() float32 { return clamp01(1 - v.Get()) }),
			ui.LivePose(func() style.Transform {
				s := 0.4 + 0.6*clamp01(1-v.Get())
				return style.Transform{Scale: s}
			}),
		)
		ui.Icon(iconPause).Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0),
			style.Width(size), style.Height(size),
			ui.LiveOpacity(func() float32 { return clamp01(v.Get()) }),
			ui.LivePose(func() style.Transform {
				s := 0.4 + 0.6*clamp01(v.Get())
				return style.Transform{Scale: s}
			}),
		)
	})
}

// roundButton is the button of iconButton, without its icon.
func roundButton(size float32, color style.Color, label string) ui.Element {
	return ui.ButtonBase().Style(
		style.Width(size+16), style.Height(size+16),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(999), style.TextColor(color),
		style.Background(style.Transparent),
		style.Hover(style.Background(style.RGBA(128, 128, 128, 0.14))),
		style.Pressed(style.Scale(0.88)),
		ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: ui.Snappy}),
	).Label(label)
}

// roundButtonDynamic is roundButton with reactive color and accessible label.
func roundButtonDynamic(size float32, color func() style.Color, label func() string) ui.Element {
	return ui.ButtonBase().Style(
		style.Width(size+16), style.Height(size+16),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(999), style.TextColor(color),
		style.Background(style.Transparent),
		style.Hover(style.Background(style.RGBA(128, 128, 128, 0.14))),
		style.Pressed(style.Scale(0.88)),
		ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: ui.Snappy}),
	).Label(label)
}

// pillHoverColor derives the hovered fill for pillButton without calling Mix on
// symbolic LightDark tokens (which would blend against black).
func pillHoverColor(bg style.Color) style.Color {
	w := style.RGB(255, 255, 255)
	switch bg {
	case appPalette.accent:
		return style.LightDark(lightPalette.accent.Mix(w, 0.12), darkPalette.accent.Mix(w, 0.12))
	case appPalette.hover:
		return style.LightDark(lightPalette.press, darkPalette.press)
	case appPalette.press:
		return style.LightDark(style.RGBA(0, 0, 0, 0.12), style.RGBA(255, 255, 255, 0.16))
	default:
		return bg.Mix(w, 0.12)
	}
}

// pillButton is a rounded button with an icon and a label.
func pillButton(icon *ui.SVG, label string, bg, fg style.Color) ui.Element {
	b := ui.ButtonBase().Style(
		style.Height(36), style.Padding(0, 18, 0, 18), style.Gap(8), style.Radius(999),
		style.Align(style.Center), style.TextColor(fg), style.Background(bg),
		style.Hover(style.Background(pillHoverColor(bg))),
		style.Pressed(style.Scale(0.96)),
		ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: ui.Snappy}),
	)
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(style.Width(14), style.Height(14))
		}
		ui.Text(label).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
	})
	return b
}

// pillWidth is how wide pillButton draws label, with an icon if icon.
func pillWidth(label string, icon bool) float32 {
	l := ui.ShapeText(label, style.Of(style.FontSize(14), style.FontWeight(600)), 0)
	w := l.Width + 2*18
	if icon {
		w += 14 + 8
	}
	return w
}

// cover shows an artwork, or a placeholder of the same size while it loads.
// It is a small one, in a row or a bar, which doesn't move.
func (a *app) cover(url string, px int, size, radius float32) ui.Element {
	return a.coverAt(url, px, size, radius, false)
}

// coverHigh is cover on the priority lane (player bar).
func (a *app) coverHigh(url string, px int, size, radius float32) ui.Element {
	return a.coverAt(url, px, size, radius, true)
}

// artIn fades artwork in once its bitmap arrives; a bitmap already ready when
// the slot mounts starts at 1 without a flash.
func artIn(bmp func() *ui.Bitmap) *ui.Animated {
	return ui.AnimateTo(func() float32 {
		if bmp() != nil {
			return 1
		}
		return 0
	}, artFade)
}

func (a *app) coverAt(url string, px int, size, radius float32, high bool) ui.Element {
	p := appPalette
	key := sized(url, px)
	if key == "" {
		box := ui.Box().Style(
			style.Width(size), style.Height(size), style.Radius(radius),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(p.hover),
		)
		box.Children(func() {
			ui.Icon(iconNote).Style(
				style.Width(size*0.3), style.Height(size*0.3),
				style.TextColor(p.faint),
			)
		})
		return box
	}
	sig := a.art.signal(key)
	getBmp := func() *ui.Bitmap {
		if sig != nil {
			sig.Get()
		}
		if high {
			return bitmap(a.art.getHigh(key, false))
		}
		return bitmap(a.art.get(key, false))
	}
	in := artIn(getBmp)
	box := ui.Box().Style(
		style.Width(size), style.Height(size), style.Radius(radius),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(func() style.Color {
			if in.Get() < 1 {
				return p.hover
			}
			return style.Transparent
		}),
	)
	box.Children(func() {
		ui.Show(func() bool { return in.Get() < 1 }, func() {
			ui.Icon(iconNote).Style(
				style.Width(size*0.3), style.Height(size*0.3),
				style.TextColor(p.faint),
				ui.LiveOpacity(func() float32 { return clamp01(1 - in.Get()) }),
			)
		})
		ui.Show(func() bool { return getBmp() != nil }, func() {
			ui.Image(func() ui.ImageSource { return getBmp() }).Fit(ui.Cover).Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Radius(radius),
				ui.LiveOpacity(in),
			)
		})
	})
	return box
}

// coverDynamic shows an artwork whose URL comes from urlFn (for player bar,
// Now Playing, or any slot whose track changes in place).
func (a *app) coverDynamic(urlFn func() string, px int, size, radius float32, high bool) ui.Element {
	p := appPalette
	getBmp := func() *ui.Bitmap {
		if a.art != nil {
			a.art.rev.Get()
		}
		u := urlFn()
		if u == "" {
			return nil
		}
		if high {
			return bitmap(a.art.getHigh(sized(u, px), false))
		}
		return bitmap(a.art.get(sized(u, px), false))
	}
	in := ui.AnimateTo(func() float32 {
		if getBmp() != nil {
			return 1
		}
		return 0
	}, artFade)
	box := ui.Box().Style(
		style.Width(size), style.Height(size), style.Radius(radius),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(func() style.Color {
			if in.Get() < 1 {
				return p.hover
			}
			return style.Transparent
		}),
	)
	box.Children(func() {
		ui.Show(func() bool { return in.Get() < 1 }, func() {
			ui.Icon(iconNote).Style(
				style.Width(size*0.3), style.Height(size*0.3),
				style.TextColor(p.faint),
				ui.LiveOpacity(func() float32 { return clamp01(1 - in.Get()) }),
			)
		})
		ui.Show(func() bool { return getBmp() != nil }, func() {
			ui.Image(func() ui.ImageSource { return getBmp() }).Fit(ui.Cover).Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Radius(radius),
				ui.LiveOpacity(in),
			)
		})
	})
	return box
}

// bitmap returns the cover of art, nil while it loads.
func bitmap(art *artwork) *ui.Bitmap {
	if art == nil {
		return nil
	}
	return art.bmp
}

// hoverFade is how long what shows under the pointer takes to fade in and
// out, as the sidebar's rows fade their backgrounds.
const hoverFade = 120 * time.Millisecond

// artFade is how an artwork fades in over its placeholder.
var artFade = ui.Animation{Duration: 320 * time.Millisecond}

// clock formats a duration as minutes and seconds.
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// bars draws n bars of an equalizer in r, from the levels of what plays,
// smoothed in st between frames; idle bars rest low.
type barState struct {
	h    [player.Bands]float32
	last time.Time
}

func (st *barState) step(now time.Time, target [player.Bands]float32, live bool) {
	dt := float32(now.Sub(st.last).Seconds())
	if st.last.IsZero() || dt > 0.2 {
		dt = 0.016
	}
	st.last = now
	for i := range st.h {
		tg := target[i]
		if !live {
			tg = 0
		}
		k := float32(18) // rises fast
		if tg < st.h[i] {
			k = 6 // falls slowly
		}
		st.h[i] += (tg - st.h[i]) * min(1, k*dt)
	}
}

// group returns the mean of bands [from, to).
func (st *barState) group(from, to int) float32 {
	var s float32
	for i := from; i < to; i++ {
		s += st.h[i]
	}
	return s / float32(to-from)
}

func drawBars(p *ui.Painter, r ui.Rect, st *barState, n int, color style.Color, minH float32) {
	gap := r.W / float32(n) * 0.38
	w := (r.W - gap*float32(n-1)) / float32(n)
	per := player.Bands / n
	for i := range n {
		// Shape the response: low bands are loud already.
		v := st.group(i*per, (i+1)*per)
		v = v * v * 1.15
		h := max(minH, min(r.H, r.H*v))
		x := r.X + float32(i)*(w+gap)
		p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: w, H: h}, color, w/2)
	}
}

// segmented is a segmented control as AppKit draws one: segments of one
// width in a small gray track, divided by hairlines, the one chosen raised
// on a capsule that slides to the next as it changes.
func segmented(selected *ui.Signal[int], onChange func(int), labels ...string) {
	segmentedLayout(selected, false, onChange, labels...)
}

func segmentedFull(selected *ui.Signal[int], onChange func(int), labels ...string) {
	segmentedLayout(selected, true, onChange, labels...)
}

func segmentedLayout(selected *ui.Signal[int], stretch bool, onChange func(int), labels ...string) {
	const height, inset, radius = 24, 2, 6
	width := float32(0)
	if !stretch {
		for _, l := range labels {
			tl := ui.ShapeText(l, style.FontSize(13), 0)
			width = max(width, tl.Width+26)
		}
	}
	track := style.LightDark(style.RGBA(0, 0, 0, 0.06), style.RGBA(255, 255, 255, 0.08))
	capsule := style.LightDark(style.RGB(255, 255, 255), style.RGBA(255, 255, 255, 0.24))
	divider := style.LightDark(style.RGBA(0, 0, 0, 0.13), style.RGBA(255, 255, 255, 0.13))

	parts := ui.SegmentedBase(selected)
	at := ui.AnimateTo(func() float32 { return float32(selected.Get()) },
		ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0.08}})
	if onChange != nil {
		first := true
		ui.Watch(selected.Get, func(v, _ int) {
			if first {
				first = false
				return
			}
			onChange(v)
		})
	}
	n := len(labels)
	groupAttrs := []style.Attr{style.Height(height), style.Padding(inset), style.Radius(radius), style.Background(track)}
	if stretch {
		groupAttrs = append(groupAttrs, style.AlignSelf(style.Stretch))
	}
	trackEl := parts.Group.Style(groupAttrs...).Draw(func(p *ui.Painter, r ui.Rect) {
		cur := at.Peek()
		segW := width
		if stretch && n > 0 {
			segW = (r.W - 2*inset) / float32(n)
		}
		dark := p.Theme().Dark
		// Hairlines between segments, but beside the capsule.
		for i := 1; i < n; i++ {
			if d := float32(i) - cur; d > -1 && d < 2 {
				continue
			}
			x := r.X + inset + float32(i)*segW
			p.Fill(ui.Rect{X: x - 0.5, Y: r.Y + 6, W: 1, H: r.H - 12}, divider, 0)
		}
		pill := ui.Rect{X: r.X + inset + cur*segW, Y: r.Y + inset, W: segW, H: r.H - 2*inset}
		if !dark {
			p.Shadow(pill, radius-1, 0, 0.5, 1, 0, style.RGBA(0, 0, 0, 0.2))
			p.Shadow(pill, radius-1, 0, 1, 3, 0, style.RGBA(0, 0, 0, 0.06))
		}
		p.Fill(pill, capsule, radius-1)
	})
	ui.Effect(func() {
		at.Get()
		trackEl.Repaint()
	})
	trackEl.Children(func() {
		for _, l := range labels {
			attrs := []style.Attr{
				style.Height(height - 2*inset),
				style.Align(style.Center), style.Justify(style.Center),
				style.Radius(radius - 1),
				style.Pressed(style.Background(divider)),
			}
			if stretch {
				attrs = append(attrs, style.Grow(1), style.MinWidth(0))
			} else {
				attrs = append(attrs, style.Width(width))
			}
			parts.Segment().Style(attrs...).Children(func() {
				ui.Text(l).Style(style.FontSize(13), style.TextColor(style.Palette.Text), style.SingleLine(true))
			})
		}
	})
}

// paged is how a list loaded a page at a time is coming along.
type paged struct {
	loaded  bool // whether the first page came
	loading bool
	more    bool   // whether there is a page after those loaded
	err     string // why the last page didn't load
}

// pageFoot ends a list loaded a page at a time, asking next for the next
// page once it is within a screen of coming into view: where the last
// failed, it says so, with a button to try again.
func (a *app) pageFoot(pg *paged, rev *ui.Signal[int], next func()) {
	foot := ui.Row().Key("foot").Style(style.Height(56), style.Gap(12), style.Align(style.Center), style.Justify(style.Center))
	foot.Children(func() {
		ui.Dynamic(func() {
			if rev != nil {
				rev.Get()
			}
			switch {
			case pg.loading:
				ui.Text(T("Loading…")).Style(style.FontSize(12.5), style.TextColor(appPalette.muted))
			case pg.err != "":
				ui.Text(pg.err).Style(style.FontSize(12.5), style.TextColor(appPalette.muted))
				ui.Button(T("Try Again")).Key("retry").OnClick(func() {
					next()
				})
			}
		})
	})
	inView := foot.InView(ui.InViewOptions{Margin: style.Pad(400)})
	ui.Watch(func() bool {
		if rev != nil {
			rev.Get()
		}
		return inView.Get() && pg.more && !pg.loading && pg.err == ""
	}, func(want, _ bool) {
		if want {
			next()
		}
	})
}
