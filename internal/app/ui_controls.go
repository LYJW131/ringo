package app

import (
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
	"ringo/internal/player"
)

// The controls over a cover's colors, in Now Playing, are of two kinds.
// What plays, the buttons before and after it and the speaker are bare
// glyphs in white, lit by a soft disc under the pointer. What is beside
// them, adding the song, its menu, shuffling and repeating, the station
// and how the song sounds, is on glass: Liquid Glass, as the buttons of
// Apple Music's own player are, which lets the cover's colors through,
// bent and lit along its rim.

// The tints of Now Playing's glass: under the pointer, pressed, and lit,
// as a button that is on. At rest it has none.
var (
	glassHover = white.Alpha(0.1)
	glassPress = white.Alpha(0.2)
	glassLit   = white.Alpha(0.92)
)

// glassFlat is how much white glass is where the desktop asks for less
// transparency, under its tint.
const glassFlat = 0.12

// pressSpring is how a bare button of Now Playing gives as it is pressed
// and comes back as it is let go, a little past where it was.
var pressSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.32}}

// buttonLook is how a place draws its icon buttons: the button of an icon,
// and how far it reaches past the icon at each side.
type buttonLook struct {
	pad         float32
	icon        func(icon *ui.SVG, size float32, color style.Color, label string) ui.Element
	dynamicIcon func(icon func() *ui.SVG, size float32, color func() style.Color, label func() string) ui.Element
}

// glassPad is how far a disc of glass reaches past its icon.
const glassPad = 7

var (
	// plainLook is a page's, and the player bar's: iconButton.
	plainLook = buttonLook{8, iconButton, func(icon func() *ui.SVG, size float32, color func() style.Color, label func() string) ui.Element {
		b := roundButtonDynamic(size, color, label).Tooltip(label)
		b.Children(func() { ui.Icon(icon).Style(style.Width(size), style.Height(size)) })
		return b
	}}
	// bareLook is the notch's: plainLook without tips, which its window
	// has no room for.
	bareLook = buttonLook{8, bareIconButton, func(icon func() *ui.SVG, size float32, color func() style.Color, label func() string) ui.Element {
		b := roundButtonDynamic(size, color, label)
		b.Children(func() { ui.Icon(icon).Style(style.Width(size), style.Height(size)) })
		return b
	}}
	// glassLook is Now Playing's: glassButton.
	glassLook = buttonLook{glassPad, glassButton, func(icon func() *ui.SVG, size float32, color func() style.Color, label func() string) ui.Element {
		b := glassDiscDynamic(size+2*glassPad, nil, label).Style(style.TextColor(color))
		b.Children(func() { ui.Icon(icon).Style(style.Width(size), style.Height(size)) })
		return b
	}}
)

// glassButton is an icon button on a disc of glass, which lights under the
// pointer and grows a little as it is pressed.
func glassButton(icon *ui.SVG, size float32, color style.Color, label string) ui.Element {
	b := glassDisc(size+2*glassPad, nil, label).Style(style.TextColor(color))
	b.Children(func() { ui.Icon(icon).Style(style.Width(size), style.Height(size)) })
	return b
}

// glassToggle is a glassButton that is on or off: on, its disc is lit,
// and its icon is cut out of it in ink, the dark of what is under it.
func glassToggle(icon func() *ui.SVG, size float32, on func() bool, color style.Color, ink func() style.Color, label string) ui.Element {
	b := glassDisc(size+2*glassPad, on, label)
	fg := ui.AnimateColorTo(func() style.Color {
		if on() {
			return ink()
		}
		return color
	}, ui.Animation{Duration: hoverFade})
	b.Style(style.TextColor(fg.Get))
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(size), style.Height(size))
	})
	return b
}

// glassDisc is the disc of a glass button, across wide.
func glassDisc(across float32, lit func() bool, label string) ui.Element {
	return glassDiscBase(across, lit).Label(label)
}

func glassDiscDynamic(across float32, lit func() bool, label func() string) ui.Element {
	return glassDiscBase(across, lit).Label(label)
}

func glassDiscBase(across float32, lit func() bool) ui.Element {
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	b := ui.ButtonBase().Style(
		style.Width(across), style.Height(across), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center), style.Radius(999),
	).OnHover(hovered.Set).OnPress(pressed.Set)
	return glassOn(b, func() style.Color {
		switch {
		case lit != nil && lit():
			return glassLit
		case pressed.Get():
			return glassPress
		case hovered.Get():
			return glassHover
		default:
			return style.Transparent
		}
	}, true)
}

// glassOn makes e a pane of glass, tinted with tint, which it goes to
// over a moment: clear glass, which lightens what is under it whatever
// the theme, as Now Playing is dark in both. Pressed, a pane that is a
// button grows a little, as AppKit's do. Where the desktop asks for less
// transparency, it is a flat tint.
func glassOn(e ui.Element, tintFn func() style.Color, button bool) ui.Element {
	c := ui.Current()
	var tint *ui.AnimatedColor
	if tintFn != nil {
		tint = ui.AnimateColorTo(tintFn, ui.Animation{Duration: hoverFade})
	}
	getTint := func() style.Color {
		if tint == nil {
			return style.Transparent
		}
		return tint.Get()
	}
	// Both Background and MaterialFunc track ReduceTransparency reactively so
	// toggling the desktop preference updates mounted glass panes live.
	e.Style(style.Background(func() style.Color {
		if !c.Preferences().ReduceTransparency {
			return style.Transparent
		}
		// The tints are white, as the flat glass is: one over the other.
		t := getTint()
		return white.Alpha(1 - (1-glassFlat)*(1-float32(t.A)/255))
	}))
	return e.MaterialFunc(func() ui.Material {
		if c.Preferences().ReduceTransparency {
			return nil
		}
		return glass.Glass{Style: glass.Clear, Tint: getTint(), Interactive: button}
	})
}

// glassPill is a button of words on a slip of glass, after an icon if it
// has one: lit, as a glassToggle that is on, its words are in ink.
func glassPill(icon *ui.SVG, text string, lit func() bool, ink func() style.Color) ui.Element {
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	b := ui.ButtonBase().Style(
		style.Height(30), style.Padding(0, 13, 0, 13), style.Gap(6),
		style.Radius(999), style.Align(style.Center), style.NoShrink(true),
	).Label(text).OnHover(hovered.Set).OnPress(pressed.Set)
	var textAttr style.Attr
	if lit != nil {
		fg := ui.AnimateColorTo(func() style.Color {
			if lit() {
				return ink()
			}
			return white.Alpha(0.9)
		}, ui.Animation{Duration: hoverFade})
		textAttr = style.TextColor(fg.Get)
	} else {
		textAttr = style.TextColor(white.Alpha(0.9))
	}
	glassOn(b, func() style.Color {
		switch {
		case lit != nil && lit():
			return glassLit
		case pressed.Get():
			return glassPress
		case hovered.Get():
			return glassHover
		default:
			return style.Transparent
		}
	}, true).Style(textAttr)
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(style.Width(15), style.Height(15))
		}
		ui.Text(text).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
	})
	return b
}

// glyphButton is a bare icon button over a cover's colors: a disc of
// light shows under the pointer, pad past the icon at each side, and it
// gives as it is pressed.
func glyphButton(icon *ui.SVG, size, pad float32, color style.Color, label string) ui.Element {
	b := glyphDisc(size, pad, color, label)
	b.Children(func() { ui.Icon(icon).Style(style.Width(size), style.Height(size)) })
	return b
}

// glyphButtonDynamic is glyphButton whose icon follows icon().
func glyphButtonDynamic(icon func() *ui.SVG, size, pad float32, color style.Color, label string) ui.Element {
	b := glyphDisc(size, pad, color, label)
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(size), style.Height(size))
	})
	return b
}

// glyphDisc is the button of glyphButton, without its icon.
func glyphDisc(size, pad float32, color style.Color, label string) ui.Element {
	return ui.ButtonBase().Style(
		style.Width(size+2*pad), style.Height(size+2*pad), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center), style.Radius(999),
		style.TextColor(color), style.Background(style.Transparent),
		style.Hover(style.Background(white.Alpha(0.09))),
		style.Pressed(style.Background(white.Alpha(0.16)), style.Scale(0.88)),
		ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: pressSpring}),
	).Label(label)
}

// transportLook is how a row of the controls looks: its icons' color, that
// of shuffle and repeat off and on, and the size the icons are sized from.
// On glass, over a cover's colors, shuffle and repeat are glass buttons,
// lit while they are on, their icons in on; spread, the row takes its
// place's width, shuffle at its start and repeat at its end.
type transportLook struct {
	color, dim, on style.Color
	onFn           func() style.Color
	size           float32
	glass, spread  bool
	// bare leaves the buttons without tips (bareIconButton).
	bare bool
}

// transport is the row of controls: shuffle, previous, play, next, repeat.
func (a *app) transport(l transportLook) {
	pl := a.pl
	rowAttrs := []style.Attr{style.Align(style.Center), style.Justify(style.Center)}
	switch {
	case l.spread:
		rowAttrs = append(rowAttrs, style.Justify(style.SpaceBetween), style.AlignSelf(style.Stretch))
	case l.glass:
		rowAttrs = append(rowAttrs, style.Gap(l.size*0.55))
	default:
		rowAttrs = append(rowAttrs, style.Gap(l.size*0.5))
	}
	onColor := l.onFn
	if onColor == nil {
		onColor = func() style.Color { return l.on }
	}
	toggle := func(key string, icon func() *ui.SVG, on func() bool, label string, click func()) {
		if l.glass {
			glassToggle(icon, l.size*0.57, on, l.color.Alpha(0.85), onColor, label).Key(key).OnClick(click)
			return
		}
		b := roundButton(l.size*0.62, l.dim, label).Key(key).Style(
			style.TextColor(func() style.Color {
				if on() {
					return onColor()
				}
				return l.dim
			}),
		)
		if !l.bare {
			b.Tooltip(label)
		}
		b.Children(func() {
			ui.Icon(icon).Style(style.Width(l.size*0.62), style.Height(l.size*0.62))
		})
		b.OnClick(click)
	}
	step := func(key string, icon *ui.SVG, label string, click func()) {
		var b ui.Element
		switch {
		case l.glass:
			b = glyphButton(icon, l.size*1.05, l.size*0.4, l.color, label)
		case l.bare:
			b = bareIconButton(icon, l.size*0.85, l.color, label)
		default:
			b = iconButton(icon, l.size*0.85, l.color, label)
		}
		b.Key(key).OnClick(click)
	}
	ui.Row().Style(rowAttrs...).Children(func() {
		toggle("shuffle", func() *ui.SVG { return iconShuffle }, func() bool {
			a.playRev.Get()
			return pl.Shuffle()
		}, T("Shuffle"), pl.ToggleShuffle)
		step("prev", iconPrev, T("Previous"), pl.Prev)
		playing := func() bool {
			a.playRev.Get()
			return pl.Playing()
		}
		var play ui.Element
		if l.glass {
			play = glyphDisc(l.size*1.3, l.size*0.42, l.color, T("Play/Pause")).Key("play")
			play.Children(func() { playPause(playing, l.size*1.3) })
		} else {
			play = playButton(playing, l.size*1.25, l.color).Key("play")
		}
		play.OnClick(pl.TogglePlay)
		step("next", iconNext, T("Next"), pl.Next)
		toggle("repeat", func() *ui.SVG {
			a.playRev.Get()
			if pl.Repeat() == player.RepeatOne {
				return iconRepeat1
			}
			return iconRepeat
		}, func() bool {
			a.playRev.Get()
			return pl.Repeat() != player.RepeatOff
		}, T("Repeat"), pl.CycleRepeat)
	})
}

// barLook is how a bar that fills looks, the progress or the volume: its
// track and what fills it, and how thick it is at rest and under the
// pointer or dragged, where what fills it brightens to bright.
type barLook struct {
	track, fill, bright style.Color
	thin, thick         float32
}

// grownAnim returns an animated 0..1 value following hot, quick out of the
// blocks: a spring starts still, and the bar grew only a few frames after
// the pointer came.
func (l barLook) grownAnim(hot func() bool) *ui.Animated {
	return ui.AnimateTo(func() float32 {
		if hot() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut})
}

// draw fills the bar along the middle of r, thick, to frac of the way, k
// of the way to bright: a tube part full, its ends round and what fills it
// cut straight where it ends.
func (l barLook) draw(p *ui.Painter, r ui.Rect, thick, frac, k float32) {
	bar := ui.Rect{X: r.X, Y: r.Y + (r.H-thick)/2, W: r.W, H: thick}
	p.Fill(bar, l.track, thick/2)
	fill := p.Theme().Resolve(l.fill)
	bright := p.Theme().Resolve(l.bright)
	p.Clip(bar, thick/2, func() {
		p.Fill(ui.Rect{X: bar.X, Y: bar.Y, W: bar.W * frac, H: thick}, fill.Mix(bright, k), 0)
	})
}

// glassBar is the look of a bar over a cover's colors: white, a little
// let through until the pointer is on it.
func glassBar(thin, thick float32) barLook {
	return barLook{track: white.Alpha(0.2), fill: white.Alpha(0.86), bright: white, thin: thin, thick: thick}
}

// dimmed is the look a shade quieter at rest, for the bar that isn't the
// song's: the volume under the progress.
func (l barLook) dimmed() barLook {
	l.track, l.fill = white.Alpha(0.16), white.Alpha(0.58)
	return l
}

// glassInk is the color of an icon cut out of a lit disc of glass, over
// the colors of a cover whose accent is accent: their dark.
func glassInk(accent style.Color) style.Color {
	return accent.Mix(style.RGB(0, 0, 0), 0.78)
}

// npInk is glassInk over the colors of the cover Now Playing shows.
func (a *app) npInk() style.Color {
	a.playRev.Get()
	if a.art != nil {
		a.art.rev.Get()
	}
	tint := style.RGB(120, 120, 130)
	if a.npArt != nil && !a.npArt.failed {
		tint = a.npArt.tint
	}
	return glassInk(tint.Mix(white, 0.45))
}

// badgeGold is the color of the badge of how a stream sounds, on glass:
// white with a little of the gold its outline had on an album's page, to
// say it is the better sound without standing out of the column.
var badgeGold = white.Mix(style.Hex("#f5d58a"), 0.5).Alpha(0.94)

// glassBadge marks how a stream sounds, as qualityBadge does, on a slip
// of glass, in letters faintly gold.
func glassBadge(st *music.Stream) {
	if label := qualityLabel(st); label != "" {
		badge := ui.Text(T(label)).Key(label).Style(
			style.FontSize(9.5), style.FontWeight(700), style.LetterSpacing(0.3),
			style.TextColor(badgeGold), style.SingleLine(true), style.Padding(2.5, 7),
			style.Radius(999), style.NoShrink(true),
		).Tooltip(streamSpec(st))
		glassOn(badge, nil, false)
	}
}

// scrubTime is a time beside a progress bar, which brightens while the
// bar is dragged: it says where to, then.
func scrubTime(text func() string, dragged func() bool) ui.Element {
	color := ui.AnimateColorTo(func() style.Color {
		if dragged() {
			return white
		}
		return white.Alpha(0.55)
	}, ui.Animation{Duration: hoverFade})
	return ui.Text(text).Style(style.FontWeight(500), style.FontFeatures("tnum"), style.SingleLine(true), style.TextColor(color.Get))
}

// fadingTitle is a name on one line, size tall and of weight, in a place
// room wide: one too long for it fades out at its end, rather than ending
// in dots, and says the rest under the pointer.
func fadingTitle(name string, size float32, weight int, room ui.Reader[ui.Size]) ui.Element {
	const spacing = -0.015 // of its size, between letters
	measured := ui.ShapeText(name, style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight))), 0).Width +
		spacing*size*float32(utf8.RuneCountInString(name))
	fits := func() bool {
		w := room.Get().Width
		return w <= 0 || measured <= w
	}
	t := ui.Text(name).Style(
		style.FontSize(size), style.FontWeight(style.Weight(weight)),
		style.LetterSpacing(spacing*size),
		style.Dynamic(func() style.Attr {
			if fits() {
				return style.SingleLine(true)
			}
			return style.Of(style.NoWrap(true), style.MinWidth(0))
		}),
	).Tooltip(func() string {
		if fits() {
			return ""
		}
		return name
	})
	ui.Effect(func() {
		w := room.Get().Width
		if w <= 0 || measured <= w {
			t.Mask()
			return
		}
		black := style.RGB(0, 0, 0)
		t.Mask(ui.Mask{Image: ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: black, At: 0},
				{Color: black, At: max(0, 1-2*size/w)},
				{Color: style.Transparent, At: 1},
			},
		}})
	})
	return t
}
