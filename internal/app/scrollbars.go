package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Scroll bars show while what they're of is scrolled, and a moment after,
// then fade, as macOS's do. MyGo shows a container's while the pointer is
// over it, which here is nearly always: the sidebar's bar stood there for as
// long as the pointer was on the sidebar, scrolled or not. So each container
// is told to hide its bars (Scrollbars) or to keep them (KeepScrollbars) by
// whether the listener has just scrolled it.

const (
	// barLinger is how long a bar stays after the last scroll.
	barLinger = 900 * time.Millisecond
	// barFade is how long it takes to go.
	barFade = 250 * time.Millisecond
	// barEdge is how near the edge its bar is on the pointer keeps one
	// that shows, to be pressed and dragged.
	barEdge = 16
)

// barPlace is where a container is scrolled to, as far as the app can tell.
type barPlace struct {
	of          any
	x, y        float32
	first, last int
	mark        float32
	marked      bool
}

// scrolled reports whether now is from scrolled away, both of the same
// thing. A place the app can't tell (no rows shown, no mark) says nothing.
func (from barPlace) scrolled(now barPlace) bool {
	if from.of != now.of {
		return false
	}
	far := func(a, b float32) bool { return a-b > 1 || b-a > 1 }
	if far(from.x, now.x) || far(from.y, now.y) {
		return true
	}
	if from.marked && now.marked && far(from.mark, now.mark) {
		return true
	}
	return from.first <= from.last && now.first <= now.last && (from.first != now.first || from.last != now.last)
}

// barCalm is how many updates after a container shows something else its
// place says nothing: the app puts it where it was, or where the song
// playing is.
const barCalm = 2

// bar is one container's: where it was, and till when its bars show.
type bar struct {
	place     barPlace
	seen      bool
	calm      int
	settling  bool
	until     time.Time
	overEdge  bool
	el        ui.Element
	cancelTmr func()
}

// barSet are the bars of a window. They fade together, by the theme's
// color for scroll bars, which is the window's.
type barSet struct {
	each      map[string]*bar
	alpha     float32
	ctx       *ui.Context
	bindGen   int
	fadeLoop  *ui.FrameLoop
	calmLoop  *ui.FrameLoop
	cancelTmr func()
}

func (s *barSet) bar(name string) *bar {
	if s.each == nil {
		s.each = map[string]*bar{}
	}
	b := s.each[name]
	if b == nil {
		b = &bar{}
		s.each[name] = b
	}
	return b
}

// bindWindow associates s with the current window context and applies its
// initial hidden-scrollbar theme.
func (s *barSet) bindWindow() {
	c := ui.Current()
	if s.cancelTmr != nil {
		s.cancelTmr()
		s.cancelTmr = nil
	}
	s.bindGen++
	gen := s.bindGen
	s.ctx = c
	s.alpha = 0
	lt, dt := ringoThemes(0)
	c.SetThemes(lt, dt)
	fade := ui.OnFrame(func(_ ui.Frame) bool {
		return s.stepFade()
	})
	fade.Stop()
	s.fadeLoop = fade
	calm := ui.OnFrame(func(_ ui.Frame) bool {
		more := false
		for _, b := range s.each {
			if b.calm > 0 {
				b.calm--
				if b.calm > 0 {
					more = true
				}
			}
		}
		return more
	})
	calm.Stop()
	s.calmLoop = calm
	ui.OnCleanup(func() {
		fade.Stop()
		if s.fadeLoop == fade {
			s.fadeLoop = nil
		}
		calm.Stop()
		if s.calmLoop == calm {
			s.calmLoop = nil
		}
		if s.bindGen == gen && s.cancelTmr != nil {
			s.cancelTmr()
			s.cancelTmr = nil
		}
	})
}

// note takes where the container name is, and has its bars show if the
// listener scrolled it there since last seen.
func (s *barSet) note(name string, place barPlace) {
	c := s.ctx
	if c == nil {
		return
	}
	b := s.bar(name)
	switch {
	case b.place.of != place.of:
		wasShown := !b.until.IsZero()
		b.until = time.Time{}
		b.overEdge = false
		b.calm = barCalm
		if s.calmLoop != nil {
			s.calmLoop.Start()
		}
		if wasShown {
			s.refresh()
		}
	case b.settling:
		// Programmatic scroll: update place without treating it as listener scrolling.
	case b.calm > 0:
		// Wait for calmLoop to clear the initial layout/restore frames.
	case b.seen && b.place.scrolled(place):
		b.until = c.Now().Add(barLinger)
		s.refresh()
	}
	b.place, b.seen = place, true
}

// without runs fn while programmatic scrolls of name are ignored by note.
func (s *barSet) without(name string, fn func()) {
	b := s.bar(name)
	prev := b.settling
	b.settling = true
	defer func() { b.settling = prev }()
	fn()
}

// settle takes where the app itself put the container, as lyrics that
// follow a song are, which is not the listener scrolling.
func (s *barSet) settle(name string, place barPlace) {
	b := s.bar(name)
	b.place, b.seen = place, true
}

// attach wires el (tracked by st) into barSet s so scrolling shows its bars
// for barLinger and then fades them out over barFade without idle frames.
func (s *barSet) attach(el ui.Element, name string, st *ui.ScrollState, of func() any) {
	b := s.bar(name)
	wasShown := b.el != el && !b.until.IsZero()
	b.el = el
	b.overEdge = false
	if b.el != (ui.Element{}) && wasShown {
		b.until = time.Time{}
	}
	el.Scrollbars(false)
	el.OnPointerMove(func(x, _ float32) {
		over := x >= el.Bounds().W-barEdge
		b.overEdge = over
		if over && s.ctx != nil && b.until.Add(barFade).After(s.ctx.Now()) {
			b.until = s.ctx.Now().Add(barLinger)
			s.refresh()
		}
	})
	el.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerRelease || ev.Kind == ui.PointerCancel {
			b.overEdge = ev.Kind == ui.PointerRelease && ev.X >= el.Bounds().W-barEdge
		}
	})
	el.OnHover(func(in bool) {
		if !in {
			b.overEdge = false
		}
	})
	if wasShown {
		s.refresh()
	}
	ui.Watch(func() barPlace {
		var key any
		if of != nil {
			key = of()
		}
		return barPlace{of: key, x: st.X(), y: st.Y(), last: -1}
	}, func(place, _ barPlace) {
		s.note(name, place)
	})
	ui.OnCleanup(func() {
		if b.el == el {
			b.el = ui.Element{}
			b.overEdge = false
		}
	})
}

func (s *barSet) refresh() {
	c := s.ctx
	if c == nil {
		return
	}
	now := c.Now()
	maxK := float32(0)
	fading := false
	nextWake := time.Duration(0)
	for _, b := range s.each {
		if !b.el.Valid() {
			continue
		}
		left := b.until.Sub(now) + barFade
		if left <= 0 {
			b.el.Scrollbars(false)
			continue
		}
		if b.overEdge {
			b.until = now.Add(barLinger)
			left = barLinger + barFade
		}
		b.el.Scrollbars(true)
		b.el.KeepScrollbars(true)
		k := float32(1)
		if left < barFade {
			k = float32(left) / float32(barFade)
			fading = true
		} else {
			wait := left - barFade
			if nextWake == 0 || wait < nextWake {
				nextWake = wait
			}
		}
		if k > maxK {
			maxK = k
		}
	}
	if maxK != s.alpha {
		s.alpha = maxK
		lt, dt := ringoThemes(maxK)
		c.SetThemes(lt, dt)
	}
	if s.cancelTmr != nil {
		s.cancelTmr()
		s.cancelTmr = nil
	}
	if fading {
		if s.fadeLoop != nil {
			s.fadeLoop.Start()
		}
	} else {
		if s.fadeLoop != nil {
			s.fadeLoop.Stop()
		}
		if nextWake > 0 {
			s.cancelTmr = c.After(nextWake, func() {
				s.cancelTmr = nil
				s.refresh()
			})
		}
	}
}

func (s *barSet) stepFade() bool {
	c := s.ctx
	if c == nil {
		return false
	}
	now := c.Now()
	maxK := float32(0)
	fading := false
	nextWake := time.Duration(0)
	for _, b := range s.each {
		if !b.el.Valid() {
			continue
		}
		left := b.until.Sub(now) + barFade
		if left <= 0 {
			b.el.Scrollbars(false)
			continue
		}
		if b.overEdge {
			b.until = now.Add(barLinger)
			left = barLinger + barFade
		}
		b.el.Scrollbars(true)
		b.el.KeepScrollbars(true)
		k := float32(1)
		if left < barFade {
			k = float32(left) / float32(barFade)
			fading = true
		} else {
			wait := left - barFade
			if nextWake == 0 || wait < nextWake {
				nextWake = wait
			}
		}
		if k > maxK {
			maxK = k
		}
	}
	if maxK != s.alpha {
		s.alpha = maxK
		lt, dt := ringoThemes(maxK)
		c.SetThemes(lt, dt)
	}
	if !fading && nextWake > 0 {
		if s.cancelTmr != nil {
			s.cancelTmr()
		}
		s.cancelTmr = c.After(nextWake, func() {
			s.cancelTmr = nil
			s.refresh()
		})
	}
	return fading
}

// pageOf is what a page's container shows: the page, how many rows of it
// there are, and the window's size, which changes the rows a list shows.
type pageOf struct {
	r    route
	rows int
	w, h float32
}

// pageBars attaches a page's scroll container to a.bars.
func (a *app) pageBars(el ui.Element, st *ui.ScrollState, rows func() int) {
	c := ui.Current()
	sz := c.Size()
	a.bars.attach(el, "page", st, func() any {
		s := sz.Get()
		n := -1
		if rows != nil {
			n = rows()
		}
		return pageOf{a.route.Get(), n, s.Width, s.Height}
	})
}
