package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// suggestDelay is how long typing pauses before suggestions are asked for.
const suggestDelay = 220 * time.Millisecond

// suggestState is what a search may be after, as its query is typed.
type suggestState struct {
	query   string   // what they are for
	items   []string // what the source says it may be after
	loading bool
	failed  bool
	timer   *time.Timer // waiting for typing to pause
}

// suggest asks the source for suggestions for q, once typing pauses, if it has
// any to give.
func (a *app) suggest(q string) {
	s := &a.suggestions
	if q == s.query {
		return
	}
	a.dismissSuggestions()
	s.query = q
	lib := a.library
	s.loading = true
	a.bumpSuggest()
	s.timer = time.AfterFunc(suggestDelay, func() {
		items, err := lib.src.Suggest(q)
		a.post(func() {
			// Typed on, or searched since.
			if q != s.query {
				return
			}
			s.timer, s.loading, s.failed = nil, false, err != nil
			s.items = items[:min(len(items), 10)]
			a.bumpSuggest()
		})
	})
}

func (a *app) dismissSuggestions() {
	s := &a.suggestions
	if s.timer != nil {
		s.timer.Stop()
	}
	*s = suggestState{}
	a.bumpSuggest()
}

// searchField is the search field atop the sidebar, which suggests what
// its query may be after as it is typed, and, empty, lists the searches
// before.
func (a *app) searchField() {
	p := appPalette
	focused := ui.NewSignal(false)

	field := ui.Row().Style(
		style.Height(32), style.Radius(9), style.Align(style.Stretch), style.Margin(0, 0, 14, 0),
		style.Dynamic(func() style.Attr {
			if focused.Get() {
				return style.Of(
					style.Background(p.bg),
					style.Shadow(style.BoxShadow{Spread: 3, Color: accentRingColor}),
					style.BorderWidth(1), style.BorderColor(accentBorderColor),
				)
			}
			return style.Of(style.Background(p.hover), style.BorderWidth(1), style.BorderColor(p.hairline))
		}),
	)
	field.Children(func() {
		clearable := func() bool {
			a.navRev.Get()
			return a.query.Get() != "" || a.searched.query != ""
		}
		cb := ui.ComboboxBase(a.query)
		a.searchBox = cb.Input
		a.trackTextInput(cb.Input.Element)
		cb.Input.Placeholder(T("Search")).OnSubmit(func() {
			if q := strings.TrimSpace(a.query.Peek()); q != "" {
				cb.Close()
				a.search(q)
			}
		}).Key("search").Style(
			style.Grow(1), style.MinWidth(0), style.PaddingStart(31), style.FontSize(13),
			style.PaddingEnd(func() float32 {
				if clearable() {
					return 2
				}
				return 10
			}),
		).Label(T("Search"))
		// Watch Focused reactively rather than calling OnFocus, which would
		// overwrite ComboboxBase's own blur handler that closes the popup.
		ui.Watch(cb.Input.Focused, func(in, prev bool) {
			focused.Set(in)
			if in && !prev {
				r := a.route.Peek()
				if r.page != pageSearch || a.nowPlaying.Peek() {
					q := strings.TrimSpace(a.query.Peek())
					next := route{page: pageSearch}
					if a.searched.query != "" && q == a.searched.query {
						next = a.searched
					}
					a.open(next)
				}
			} else if !in && prev {
				a.dismissSuggestions()
			}
		})
		ui.Icon(iconSearch).Style(style.Width(14), style.Height(14), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(10), style.Top(8)).IgnoreInput(true)

		ui.Show(clearable, func() {
			// Beside the input rather than over it: a long query, out of
			// focus, runs to the input's edge whatever its padding.
			hov := ui.NewSignal(false)
			x := ui.ButtonBase().Key("clear-search").Style(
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
				cb.Close()
				a.clearSearch()
			})
		})

		// Watch query & popup open state to drive suggestions and empty-query navigation.
		type searchState struct {
			q    string
			open bool
			foc  bool
		}
		ui.Watch(func() searchState {
			return searchState{
				q:    strings.TrimSpace(a.query.Get()),
				open: cb.Open(),
				foc:  focused.Get(),
			}
		}, func(st, _ searchState) {
			r := a.route.Peek()
			if st.foc && st.q == "" && r.page == pageSearch && r.query != "" {
				a.open(route{page: pageSearch})
			}
			switch {
			case st.foc && st.open && st.q != "":
				a.suggest(st.q)
			case a.suggestions.query != "":
				a.dismissSuggestions()
			}
			if st.q == "" && len(a.settings.SearchHistory) == 0 && st.open {
				cb.Close()
			}
		})

		// Popup dropdown: recent searches when empty, query + suggestions otherwise.
		cb.Popup(func(panel ui.Element) {
			pop := popoverColors()
			panel.Style(
				style.Padding(5), style.Gap(1), style.MaxWidth(sidebarWidth+60),
				style.MaxHeight(400), style.Overflow(style.Scroll),
				style.Radius(12), style.Background(pop.fill),
				style.BorderWidth(0.5), style.BorderColor(pop.edge),
				style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: style.RGBA(0, 0, 0, 0.2)}),
			).Label(func() string {
				if strings.TrimSpace(a.query.Get()) == "" {
					return T("Recently Searched")
				}
				return T("Suggestions")
			})
			header := func(label string) {
				ui.Text(label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true), style.Padding(4, 8, 2, 8))
			}
			option := func(value, label string, weight style.Weight, onChoose func()) {
				row := cb.Item(value).Style(
					style.Height(26), style.NoShrink(true), style.Padding(0, 8), style.Radius(6), style.Align(style.Center),
					style.Checked(style.Background(p.press)),
				).Label(label).OnClick(onChoose)
				row.Children(func() {
					ui.Text(label).Style(style.FontSize(13), style.FontWeight(weight), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				})
			}
			ui.Dynamic(func() {
				q := strings.TrimSpace(a.query.Get())
				a.settingsRev.Get()
				a.suggestRev.Get()
				if q == "" {
					if len(a.settings.SearchHistory) == 0 {
						return
					}
					header(T("Recently Searched"))
					for _, h := range a.settings.SearchHistory {
						h := h
						option(h, h, style.Regular, func() { a.search(h) })
					}
					ui.Box().Style(style.Height(0.5), style.NoShrink(true), style.Margin(4, 8), style.Background(pop.edge))
					option("", T("Clear Searches"), style.Regular, func() { a.clearSearchHistory() })
					return
				}
				// The query first, which Enter searches as typed.
				option(q, Tf("Search for “%s”", q), style.Medium, func() { a.search(q) })
				s := &a.suggestions
				if s.query == q && len(s.items) > 0 {
					ui.Box().Style(style.Height(0.5), style.NoShrink(true), style.Margin(4, 8), style.Background(pop.edge))
					for _, item := range s.items {
						item := item
						option(item, item, style.Regular, func() { a.search(item) })
					}
				}
			})
		}, ui.Placement{Side: ui.SideBottom, Align: style.Start, Offset: 6})
	})
}

// choose goes where the option chosen in the search field's popup goes.
func (a *app) choose(key, q string) {
	if key == "clear" {
		a.clearSearchHistory()
		return
	}
	if h, ok := strings.CutPrefix(key, "history:"); ok {
		a.query.Set(h)
		a.search(h)
		return
	}
	if key == "query" {
		a.search(q)
		return
	}
	if item, ok := strings.CutPrefix(key, "suggest:"); ok {
		a.query.Set(item)
		a.search(item)
	}
}
