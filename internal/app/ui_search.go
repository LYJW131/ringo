package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// search shows what Apple Music finds for q.
func (a *app) search(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	a.searchFor(route{page: pageSearch, query: q})
}

// searchFor opens the page of a search, remembering its query. Searched
// for again, it loads anew.
func (a *app) searchFor(r route) {
	a.rememberSearch(r.query)
	a.dismissSuggestions()
	if r == a.route.Peek() {
		a.nowPlaying.Set(false)
		a.loadBrowse(browseID(r), true)
		return
	}
	a.open(r)
}

// searchHistoryLimit is how many searches the history keeps.
const searchHistoryLimit = 20

// rememberSearch puts q first in the history of searches, once.
func (a *app) rememberSearch(q string) {
	history := []string{q}
	for _, s := range a.settings.SearchHistory {
		if s != q && len(history) < searchHistoryLimit {
			history = append(history, s)
		}
	}
	a.settings.SearchHistory = history
	a.settings.save()
	a.bumpSettings()
}

func (a *app) clearSearchHistory() {
	a.settings.SearchHistory = nil
	a.settings.save()
	a.bumpSettings()
}

// searchPage is what Search shows: Apple Music's categories before a word is
// typed, and what it found for one once it's searched for.
func (a *app) searchPage() {
	a.browseView(browseID(a.route.Peek()))
}

// artistCard is an artist's round photo over their name, opening their page.
func (a *app) artistCard(ar *music.Artist) ui.Element {
	p := appPalette
	hovered := ui.NewSignal(false)
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch)).FocusRing(false).Label(ar.Name).
		OnHover(hovered.Set)
	card.Children(func() {
		art := ui.Box().Style(
			style.AspectRatio(1), style.Radius(999),
			style.Shadow(func() style.BoxShadow {
				if hovered.Get() {
					return style.BoxShadow{Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}
				}
				return style.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}
			}),
		)
		art.Children(func() { a.coverFillWith(ar.ImageURL, moving{}, 400, 999, iconUser) })
		ui.Text(ar.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.AlignSelf(style.Center))
	})
	card.OnClick(func() {
		a.open(route{page: pageArtist, id: ar.ID})
	})
	return card
}
