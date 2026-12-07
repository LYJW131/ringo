package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// The library's Albums and Songs, sorted and filtered as Music's are: beside
// the list's title, a button opens the menu of how (All Albums or Favorites
// Only; Sort Options: Title or Recently Added, Ascending or Descending), and
// a field finds what has a word. How a list sorts and filters is its page
// (music.LibraryView), which the source answers and the app keeps as any
// other page; the last way each list was shown is kept in the settings,
// what was looked for isn't.

// libraryWords are a list's words for its menu and its field, Music's own.
var libraryWords = map[string]struct{ all, find string }{
	music.PageLibraryAlbums: {N("All Albums"), N("Find in Albums")},
	music.PageLibrarySongs:  {N("All Songs"), N("Find in Songs")},
}

// librarySorts are the ways a list sorts, as Apple's library can, and the
// way round each starts when it's chosen: titles from A, and what was added
// last first.
var librarySorts = []struct {
	key, label string
	descending bool
}{
	{"", N("Title"), false},
	{music.LibrarySortAdded, N("Recently Added"), true},
}

// findPause is how long the field waits after a key before it looks.
const findPause = 300 * time.Millisecond

// libraryFind is what the field of a list holds: text as typed, and applied,
// the word the page shown looks for.
type libraryFind struct {
	base, applied string
	text          *ui.Signal[string]
	cancel        func()
}

// libraryDefault is how a list shows until the listener says how: what was
// added last first, which is what they're likeliest to have come for.
var libraryDefault = music.LibraryView{Sort: music.LibrarySortAdded, Descending: true}

// libraryPage is the page of base the sidebar opens: shown as it was last,
// or as libraryDefault.
func (a *app) libraryPage(base string) string {
	if id := a.settings.LibraryViews[base]; id != "" {
		if b, _ := music.ParseLibraryPage(id); b == base {
			return id
		}
	}
	if _, sorts := libraryWords[base]; !sorts {
		return base
	}
	return music.LibraryPage(base, libraryDefault)
}

// sameLibraryPage says two pages are of one list, however each is shown.
func sameLibraryPage(x, y string) bool {
	bx, _ := music.ParseLibraryPage(x)
	by, _ := music.ParseLibraryPage(y)
	return bx == by
}

// showLibrary shows base as v in place of the page shown, keeping how it
// sorts and filters for the next time it opens, unless that's libraryDefault.
func (a *app) showLibrary(base string, v music.LibraryView) {
	kept := v
	kept.Term = ""
	if kept != libraryDefault {
		if a.settings.LibraryViews == nil {
			a.settings.LibraryViews = map[string]string{}
		}
		a.settings.LibraryViews[base] = music.LibraryPage(base, kept)
	} else {
		delete(a.settings.LibraryViews, base)
	}
	a.settings.save()
	a.show(route{page: pageBrowse, id: music.LibraryPage(base, v)})
}

// libraryHeader heads a list that sorts: its title, then its button and its
// field, as Music's toolbar has them. It reports whether page is one.
func (a *app) libraryHeader(page *music.Browse, id string) bool {
	base, _ := music.ParseLibraryPage(id)
	w, ok := libraryWords[base]
	if !ok {
		return false
	}
	viewFn := func() music.LibraryView {
		r := a.route.Get()
		if r.page == pageBrowse {
			if b, v := music.ParseLibraryPage(r.id); b == base {
				return v
			}
		}
		_, v := music.ParseLibraryPage(id)
		return v
	}
	title := page.Title
	if title == "" {
		title = T(pageTitles[base])
	}
	ui.Row().Style(style.Align(style.Center), style.Gap(10), style.Margin(0, 0, 18, 0)).Children(func() {
		ui.Text(title).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		a.libraryMenu(base, viewFn, w.all)
		a.libraryField(base, viewFn, w.find)
	})
	return true
}

// libraryMenu is the button of a list's menu of how it shows.
func (a *app) libraryMenu(base string, viewFn func() music.LibraryView, all string) {
	b := iconButton(iconFilter, 17, appPalette.muted, T("Sort Options")).Key("sort")
	b.Menu(func(m *ui.Menu) {
		v := ui.Untrack(viewFn)
		with := func(change func(*music.LibraryView)) {
			next := v
			change(&next)
			a.showLibrary(base, next)
		}
		m.Item(T(all)).Checked(!v.Favorites).OnClick(func() {
			with(func(n *music.LibraryView) { n.Favorites = false })
		})
		m.Item(T("Favorites Only")).Checked(v.Favorites).OnClick(func() {
			with(func(n *music.LibraryView) { n.Favorites = true })
		})
		m.Separator()
		m.Submenu(T("Sort Options"), func(m *ui.Menu) {
			for _, s := range librarySorts {
				s := s
				m.Item(T(s.label)).Checked(v.Sort == s.key).OnClick(func() {
					with(func(n *music.LibraryView) { n.Sort, n.Descending = s.key, s.descending })
				})
			}
			m.Separator()
			m.Item(T("Ascending")).Checked(!v.Descending).OnClick(func() {
				with(func(n *music.LibraryView) { n.Descending = false })
			})
			m.Item(T("Descending")).Checked(v.Descending).OnClick(func() {
				with(func(n *music.LibraryView) { n.Descending = true })
			})
		})
	})
}

// libraryField finds what of a list has a word, as Music's field does, a
// moment after the last key: the page shown is then the list looking for it.
func (a *app) libraryField(base string, viewFn func() music.LibraryView, placeholder string) {
	c := ui.Current()
	p := appPalette
	f := &a.libFind
	if f.text == nil {
		f.text = ui.NewSignal("")
	}
	syncFromView := func(v music.LibraryView) {
		if f.base != base || v.Term != f.applied {
			// Another list, or this one opened anew from the sidebar.
			if f.cancel != nil {
				f.cancel()
				f.cancel = nil
			}
			f.base, f.applied = base, v.Term
			if strings.TrimSpace(f.text.Peek()) != v.Term {
				// Sync input outside reactive tracking via Post to avoid owned writes during mount.
				term := v.Term
				c.Post(func() {
					if f.base == base && f.applied == term {
						f.text.Set(term)
					}
				})
			}
		}
	}
	ui.Watch(viewFn, func(v, _ music.LibraryView) {
		syncFromView(v)
	})
	focused := ui.NewSignal(false)
	field := ui.Row().Style(
		style.Width(220), style.Height(30), style.Radius(8), style.Align(style.Stretch), style.NoShrink(true),
		style.Dynamic(func() style.Attr {
			if focused.Get() {
				return style.Of(
					style.Background(p.bg),
					style.Shadow(style.BoxShadow{Spread: 3, Color: accentRingColor}),
					style.BorderWidth(1), style.BorderColor(p.accent),
				)
			}
			return style.Of(style.Background(p.hover), style.BorderWidth(1), style.BorderColor(p.hairline))
		}),
	)
	field.Children(func() {
		in := ui.TextInputBase(f.text)
		a.libFindBox = in
		a.trackTextInput(in.Element)
		in.Placeholder(T(placeholder)).Key("find").Style(
			style.Grow(1), style.MinWidth(0), style.PaddingStart(29), style.FontSize(13),
			style.PaddingEnd(func() float32 {
				if f.text.Get() != "" {
					return 2
				}
				return 9
			}),
		).Label(T(placeholder)).OnFocus(focused.Set)
		ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(9), style.Top(7.5)).IgnoreInput(true)
		ui.Show(func() bool { return f.text.Get() != "" }, func() {
			hov := ui.NewSignal(false)
			x := ui.ButtonBase().Key("clear").Style(
				style.Width(22), style.Height(22), style.NoShrink(true),
				style.Align(style.Center), style.Justify(style.Center),
				style.AlignSelf(style.Center), style.Margin(0, 4, 0, 0),
			).KeepFocus().FocusRing(false).Label(T("Clear")).OnHover(hov.Set)
			x.Children(func() {
				ui.Box().Style(
					style.Width(14), style.Height(14), style.Radius(7),
					style.Align(style.Center), style.Justify(style.Center),
					style.Background(func() style.Color {
						if hov.Get() {
							return p.muted
						}
						return p.faint
					}),
				).Children(func() {
					ui.Icon(iconX).Style(style.Width(8), style.Height(8), style.TextColor(p.bg))
				})
			})
			x.OnClick(func() {
				f.text.Set("")
			})
		})
	})

	ui.Watch(f.text.Get, func(txt, _ string) {
		if f.cancel != nil {
			f.cancel()
			f.cancel = nil
		}
		trimmed := strings.TrimSpace(txt)
		if trimmed == strings.TrimSpace(f.applied) {
			return
		}
		apply := func() {
			f.cancel = nil
			next := ui.Untrack(viewFn)
			next.Term = trimmed
			f.applied = trimmed
			a.showLibrary(base, next)
		}
		// Emptied, the whole list comes back at once.
		if txt == "" {
			apply()
			return
		}
		f.cancel = c.After(findPause, apply)
	})
	ui.OnCleanup(func() {
		if f.cancel != nil {
			f.cancel()
			f.cancel = nil
		}
	})
}
