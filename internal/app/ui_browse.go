package app

import (
	"hash/fnv"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// Pages a source makes up itself: what its Home shows, and any other, opened
// from a link, a section's "see all" or an entry it adds to the sidebar. A page
// goes in rows of a list, built only as they scroll into view: a library's
// albums can be thousands.

// browseData is what the app has of a page, kept as it loads anew.
type browseData struct {
	page    *music.Browse
	at      time.Time // when page came
	loading bool
	err     string
	// next is how the page's next part, its Next, is coming along.
	next paged
	// paged says the page has its next parts joined to it, which loading
	// it anew would drop: it is, only as asked again (loadBrowse).
	paged bool
	// dirty says a local library edit made this page out of date, so its
	// next open refreshes it in place regardless of listsFresh or paged.
	dirty bool
	// gen is bumped on local edits so an older in-flight load is dropped.
	gen int
}

// browseID is the page of the source's that r shows, if it shows one.
func browseID(r route) string {
	switch r.page {
	case pageBrowse:
		return r.id
	case pageSearch:
		if r.query == "" {
			return music.PageSearchLanding
		}
		return music.PageSearch + r.query
	}
	return ""
}

// loadBrowse loads a page, unless it has, or again. One loaded longer than
// listsFresh ago is asked for anew, as it may change as the app plays, such
// as songs played lately, and shows as it was while it is: but not one the
// listener paged through, which would go back to its first part as they
// come back to it.
func (a *app) loadBrowse(page string, again bool) {
	lib := a.library
	if lib == nil || page == "" {
		return
	}
	d := lib.browses[page]
	if d == nil {
		d = &browseData{}
		lib.browses[page] = d
	}
	if d.loading || d.page != nil && !again && !d.dirty && (d.paged || time.Since(d.at) <= listsFresh) {
		return
	}
	d.loading, d.err = true, ""
	a.bumpBrowse()
	gen := d.gen
	go func() {
		b, err := answered(lib.src.Browse(page))
		a.post(func() {
			d.loading = false
			if d.gen != gen {
				return
			}
			if err != nil {
				d.err = a.problem(err, T("Couldn't load this page"))
				a.bumpBrowse()
				return
			}
			d.page, d.at, d.next, d.paged, d.dirty = b, time.Now(), paged{loaded: true, more: b.Next != ""}, false, false
			a.keepPages()
			a.bumpBrowse()
		})
	}()
}

// loadNext loads the part of a page that follows what it has, its Next: its
// sections go on from the last one's, items after items.
func (a *app) loadNext(d *browseData) {
	if d.page == nil || d.page.Next == "" || d.next.loading {
		return
	}
	was := d.page
	gen := d.gen
	d.next.loading, d.next.err = true, ""
	a.bumpBrowse()
	go func() {
		b, err := answered(a.library.src.Browse(was.Next))
		a.post(func() {
			d.next.loading = false
			// Loaded anew or edited locally meanwhile.
			if d.page != was || d.gen != gen {
				return
			}
			if err != nil {
				d.next.err = a.problem(err, T("Couldn't load this page"))
				a.bumpBrowse()
				return
			}
			d.page, d.paged = joinPages(was, b), true
			d.next.more = d.page.Next != ""
			a.bumpBrowse()
		})
	}()
}

// joinPages is page and its next part, as one: the next one's first section
// goes on from page's last. Neither is changed, as page may be showing.
func joinPages(page, next *music.Browse) *music.Browse {
	joined := *page
	joined.Next = next.Next
	if next.Total > 0 {
		joined.Total = next.Total
	}
	joined.Sections = slices.Clone(page.Sections)
	more := next.Sections
	if n := len(joined.Sections); n > 0 && len(more) > 0 {
		last, add := joined.Sections[n-1], more[0]
		last.Items = slices.Concat(last.Items, add.Items)
		last.Tracks = slices.Concat(last.Tracks, add.Tracks)
		last.Albums = slices.Concat(last.Albums, add.Albums)
		last.Artists = slices.Concat(last.Artists, add.Artists)
		last.Playlists = slices.Concat(last.Playlists, add.Playlists)
		last.Stations = slices.Concat(last.Stations, add.Stations)
		last.Links = slices.Concat(last.Links, add.Links)
		joined.Sections[n-1] = last
		more = more[1:]
	}
	joined.Sections = append(joined.Sections, more...)
	return &joined
}

func (a *app) browsePage() {
	a.browseView(a.route.Peek().id)
}

// browseView shows the page id of the source's, as it loads.
func (a *app) browseView(id string) {
	sz := ui.Current().Size()
	type browseViewState struct {
		loaded bool
		failed bool
		err    string
		gen    int
	}
	ui.DynamicOn(func() browseViewState {
		a.browseRev.Get()
		d := a.library.browses[id]
		if d == nil {
			return browseViewState{}
		}
		return browseViewState{
			loaded: d.page != nil,
			failed: d.page == nil && !d.loading,
			err:    d.err,
			gen:    d.gen,
		}
	}, func(st browseViewState) {
		d := a.library.browses[id]
		if !st.loaded {
			a.scrollPage(func() {
				// Under the page's title, which says what didn't load.
				ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.browseHeader(&music.Browse{}, id) })
				switch {
				case st.failed:
					a.failure(ui.Column().Style(
						style.Dynamic(func() style.Attr {
							a.playRev.Get()
							return style.Padding(a.vacantUnder(browseHead, sz.Get().Height), 12, 40, 12)
						}),
					), st.err, func() { a.loadBrowse(id, true) })
				case strings.HasPrefix(id, "library:"):
					a.librarySkeleton(a.pageShimmer(), id)
				default:
					a.shelfSkeleton(a.pageShimmer())
				}
			})
			return
		}
		a.browseRows(func() *music.Browse {
			a.browseRev.Get()
			if cur := a.library.browses[id]; cur != nil {
				return cur.page
			}
			return nil
		}, id, func(p *music.Browse) { a.browseHeader(p, id) }, d)
	})
}

// browseHead is about how high the title heading a page of the source's is,
// with the room under it.
const browseHead = 60

// pageTitles are what the app calls the pages it opens of the source's
// itself, for those the source leaves untitled.
var pageTitles = map[string]string{
	music.PageNew:           N("New"),
	music.PageRadio:         N("Radio"),
	music.PageRecentlyAdded: N("Recently Added"),
	music.PageLibraryArtist: N("Artists"),
	music.PageLibraryAlbums: N("Albums"),
	music.PageLibrarySongs:  N("Songs"),
	music.PageMadeForYou:    N("Made for You"),
	music.PageAllPlaylists:  N("All Playlists"),
}

// browseHeader heads a page the source made up: its title, and what it says
// of it, a line to each line. With a picture, it's of someone, and headed as
// an artist's page is.
func (a *app) browseHeader(page *music.Browse, id string) {
	p := appPalette
	if a.libraryHeader(page, id) {
		return
	}
	if page.Title == "" && pageTitles[id] != "" {
		titled := *page
		titled.Title = T(pageTitles[id])
		page = &titled
	}
	if page.WideURL != "" {
		a.wideHeader(page)
		return
	}
	var lines []string
	for line := range strings.SplitSeq(page.Description, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	about := func() {
		for i, line := range lines {
			attrs := []style.Attr{style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2), style.LineHeight(1.45)}
			if i == 0 {
				attrs = append(attrs, style.Margin(2, 0, 0, 0))
			}
			ui.Text(line).Key(i).Style(attrs...)
		}
	}
	if page.ImageURL == "" {
		if len(lines) == 0 {
			if page.Title != "" {
				a.heading(page.Title, page.Subtitle)
			}
			return
		}
		ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
			if page.Subtitle != "" {
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.muted), style.LetterSpacing(0.4))
			}
			ui.Text(page.Title).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6))
			about()
		})
		return
	}
	// As far below as an artist's sections are, as its first title keeps
	// none of its own.
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Margin(0, 0, 34, 0)).Children(func() {
		ui.Box().Style(
			style.Width(artistPhotoSize), style.Height(artistPhotoSize),
			style.Radius(artistPhotoSize/2),
			style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade}),
		).Children(func() {
			a.coverFillWith(page.ImageURL, moving{}, 600, artistPhotoSize/2, iconUser)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			if page.Subtitle != "" {
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			}
			ui.Text(page.Title).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
			about()
			if page.Artist != "" {
				a.artistPageButton(page.Artist)
			}
		})
	})
}

// artistPageButton opens the page of the artist whom a page of the library
// is about: the library has only their albums there, and Apple Music has
// their songs, releases, videos and biography. In the accent, to be found.
func (a *app) artistPageButton(id string) {
	p := appPalette
	label := T("Go to Artist Page")
	b := ui.ButtonBase().Key("artist-page").Style(
		style.Direction(style.Horizontal), style.AlignSelf(style.Start), style.Align(style.Center),
		style.Gap(6), style.Height(34), style.Padding(0, 14, 0, 16), style.Radius(999),
		style.Background(p.accent), style.Hover(style.Background(pillHoverColor(p.accent))),
		style.TextColor(p.onAccent), style.Margin(6, 0, 0, 0),
	).Label(label).FocusRing(false)
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(13), style.FontWeight(600))
		ui.Icon(iconForward).Style(style.Width(14), style.Height(14))
	})
	b.OnClick(func() {
		a.openArtist(id)
	})
}

// wideHeader heads a page with a picture across it, its title over it in
// the picture's colors.
func (a *app) wideHeader(page *music.Browse) {
	p := appPalette
	sz := ui.Current().Size()
	hFn := func() float32 {
		return min(shelfMetricsFor(sz.Get().Width).inner*0.36, 320)
	}
	wideKey := sized(music.Wide(page.WideURL, wideArt, wideArt*9/16), wideArt)
	sig := a.art.signal(wideKey)
	getBmp := func() *ui.Bitmap {
		if sig != nil {
			sig.Get()
		}
		return bitmap(a.art.get(wideKey, false))
	}
	in := artIn(getBmp)
	ui.Box().Style(
		style.Height(hFn), style.Radius(artRadius+3), style.Margin(0, 0, 26, 0),
		style.Background(hexColor(page.Colors.BG, p.hover)),
	).Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(artRadius+3)).Children(func() {
			ui.Show(func() bool { return getBmp() != nil }, func() {
				ui.Image(func() ui.ImageSource { return getBmp() }).Fit(ui.Cover).Style(
					style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Radius(artRadius+3),
					ui.LiveOpacity(in),
				)
			})
		})
		ui.Box().Style(
			style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0),
			style.Height(func() float32 { return hFn() * 0.55 }),
			style.Radius(artRadius+3),
			ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: style.RGBA(0, 0, 0, 0), At: 0},
				{Color: style.RGBA(0, 0, 0, 0.45), At: 1},
			}}),
		)
		ui.Column().Style(style.Position(style.Absolute), style.Left(24), style.Right(24), style.Bottom(20), style.Gap(4)).Children(func() {
			if page.Subtitle != "" {
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(hexColor(page.Colors.Text2, white.Alpha(0.8))), style.SingleLine(true))
			}
			ui.Text(page.Title).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.TextColor(hexColor(page.Colors.Text1, white)), style.MaxLines(2))
		})
	})
}

// A browseRow is a row of a page: a section's title, a shelf of its items,
// a row of them where they wrap or are a line each, or, of a section without
// a style, its tracks one to a row or its cards so many to a row.
type browseRow struct {
	kind     rowKind
	section  int
	from, to int
	// spaced keeps the first row of a section without a title off the
	// section before.
	spaced bool
}

type rowKind int

const (
	rowTitle rowKind = iota
	rowTrack
	rowAlbums
	rowArtists
	rowPlaylists
	rowStations
	rowLinks
	rowEmpty
	// The rows of shelves.
	rowShelf
	rowGrid
	rowTiles
	rowSong
	rowLink
	rowFeatured
	rowText
)

// Going on through a page that comes in parts. The next part is asked for
// well before the listener scrolls to the end of what's loaded, so that the
// end is seldom in view: once the page opens, for a library's lists, which
// the source gives a few parts of at once, up to eagerItems; then as the last
// row in view comes within aheadScreens of the end of what's loaded.
const (
	eagerItems   = 400
	aheadScreens = 3
	// pendingItems is how many items stand in, as blocks in the shape of
	// the rows to come, past what's loaded: no more than the next ask brings,
	// so that the page doesn't show a length it can't back.
	pendingItems = 300
)

// nearEnd reports whether the list showed in the last frame is within
// aheadScreens of the end of its rows loaded, or didn't show one yet.
func (a *app) nearEnd(rows int) bool {
	first, last := a.trackListVisible()
	if last < first {
		return true
	}
	return rows-1-last <= aheadScreens*(last-first+1)
}

// loadedItems is how many items a page's sections hold.
func loadedItems(page *music.Browse) int {
	n := 0
	for i := range page.Sections {
		n += len(page.Sections[i].Items)
	}
	return n
}

// wantsMore reports whether a page of rows loaded rows long should ask for its
// next part now.
func (a *app) wantsMore(page *music.Browse, rows int) bool {
	return a.wantsMoreOf(page.Total, loadedItems(page), rows)
}

// wantsMoreOf is wantsMore for a list of which the source says it has total
// items, 0 if it doesn't say, of which loaded are loaded.
func (a *app) wantsMoreOf(total, loaded, rows int) bool {
	return total > 0 && loaded < eagerItems || a.nearEnd(rows)
}

// pendingRows is how many rows stand in for the items of a page that are yet
// to come: as many as it says it has in all, but pendingItems at most. A
// page that doesn't say has none, and a foot instead.
func (a *app) pendingRows(page *music.Browse) int {
	return a.pendingRowsFor(page, ui.Current().Size().Get().Width)
}

func (a *app) pendingRowsFor(page *music.Browse, w float32) int {
	if page.Total <= 0 || len(page.Sections) == 0 {
		return 0
	}
	last := &page.Sections[len(page.Sections)-1]
	per := 1
	switch last.Style {
	case music.ShelfList:
	case music.ShelfGrid:
		m := shelfMetricsFor(w)
		per, _ = m.fit(squareMin)
		if allOf(last.Items, music.ItemArtist) {
			per, _ = m.fit(circleMin)
		}
	default:
		return 0
	}
	left := min(page.Total-loadedItems(page), pendingItems)
	if left <= 0 {
		return 0
	}
	return (left + per - 1) / per
}

// pendingRow is row i of those that stand in for what is yet to come, as
// high as the row of the real thing, so that nothing moves as it takes their
// place.
func (a *app) pendingRow(page *music.Browse, i int) {
	last := &page.Sections[len(page.Sections)-1]
	s := a.rowShimmer()
	if last.Style == music.ShelfList {
		a.trackRowSkeleton(s, i, true)
		return
	}
	a.cardsSkeletonRow(s, allOf(last.Items, music.ItemArtist), i)
}

type browseListKey struct {
	kind  int // 0=header, 1=row, 2=pending, 3=foot
	index int
	width int
	end   bool
	empty bool
}

type browseListItem struct {
	key        browseListKey
	page       *music.Browse
	row        browseRow
	coverSig   uint64
	pendingIdx int
	end        bool
}

// browseRowCoverSig hashes the image URLs referenced by r so in-place cover
// backfills (such as onCoversReady) invalidate only the affected row while
// unrelated browseRev bumps still retain unchanged rows.
func browseRowCoverSig(secs []music.Section, r browseRow) uint64 {
	if r.section < 0 || r.section >= len(secs) {
		return 0
	}
	sec := &secs[r.section]
	h := fnv.New64a()
	write := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	switch r.kind {
	case rowPlaylists:
		for i := max(0, r.from); i < min(r.to, len(sec.Playlists)); i++ {
			write(sec.Playlists[i].ImageURL)
		}
	case rowShelf, rowFeatured:
		for i := range sec.Items {
			write(sec.Items[i].ImageURL)
		}
	case rowGrid, rowTiles, rowSong:
		for i := max(0, r.from); i < min(r.to, len(sec.Items)); i++ {
			write(sec.Items[i].ImageURL)
		}
	}
	return h.Sum64()
}

// browseRows shows a page under a header, which scrolls with it, and asks
// for its next part ahead of the listener's scrolling, if d says it has one.
// Where the page says how many items it has, blocks stand in for those to
// come; else its foot says it is loading.
func (a *app) browseRows(pageFn func() *music.Browse, pageID string, header func(*music.Browse), d *browseData) {
	c := ui.Current()
	sz := c.Size()
	var curPage *music.Browse
	var curSecs []music.Section
	var curLoaded int
	var curRows int

	itemsFn := func() []browseListItem {
		page := pageFn()
		if page == nil {
			curPage, curSecs, curLoaded, curRows = nil, nil, 0, 0
			return nil
		}
		w := sz.Get().Width
		wi := int(w)
		secs := page.Sections
		if pageID == music.PageRecentlyAdded {
			secs = addedSections(secs, c.Now())
		}
		layout := a.shelfLayoutFor(secs, pageID == music.PageSearchLanding, w)
		pending := 0
		if d != nil && d.next.more && d.next.err == "" {
			pending = a.pendingRowsFor(page, w)
		}
		foot := d != nil && (d.next.more || d.next.err != "") && pending == 0
		rows := len(layout) + 1 + pending
		if foot {
			rows++
		}
		curPage, curSecs, curLoaded, curRows = page, secs, len(layout)+1, rows

		items := make([]browseListItem, rows)
		items[0] = browseListItem{
			key:  browseListKey{kind: 0, index: 0, width: wi, empty: page.Next == "" && len(layout) == 0},
			page: page,
		}
		for i := 1; i < rows; i++ {
			end := i == rows-1
			switch {
			case i > len(layout)+pending:
				items[i] = browseListItem{
					key:  browseListKey{kind: 3, index: i, width: wi, end: end},
					page: page,
					end:  end,
				}
			case i > len(layout):
				items[i] = browseListItem{
					key:        browseListKey{kind: 2, index: i, width: wi, end: end},
					page:       page,
					pendingIdx: i - len(layout) - 1,
					end:        end,
				}
			default:
				r := layout[i-1]
				items[i] = browseListItem{
					key:      browseListKey{kind: 1, index: i, width: wi, end: end},
					page:     page,
					row:      r,
					coverSig: browseRowCoverSig(secs, r),
					end:      end,
				}
			}
		}
		return items
	}

	var checkMore func()
	if d != nil {
		checkMore = func() {
			if curPage != nil && d.next.more && !d.next.loading && d.next.err == "" && a.wantsMore(curPage, curLoaded) {
				a.loadNext(d)
			}
		}
	}

	list := ui.List(itemsFn, func(it browseListItem) browseListKey { return it.key }, func(it browseListItem, _ ui.ListRow) {
		if it.key.kind == 0 {
			ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
				a.startMark()
				header(it.page)
				if !it.key.empty {
					return
				}
				if strings.HasPrefix(pageID, music.PageSearch) {
					// A search that found nothing says so, as Apple Music's.
					a.vacant(glyphSearch, T("No Results"), T("Try a new search."), nil).Style(
						style.Dynamic(func() style.Attr {
							a.playRev.Get()
							return style.Padding(a.vacantUnder(0, sz.Get().Height), 0, 40, 0)
						}),
						style.AlignSelf(style.Center),
					)
					return
				}
				a.empty(glyphNote, T("No items"), browseHead)
			})
			return
		}
		ui.Column().Children(func() {
			switch it.key.kind {
			case 3:
				a.pageFoot(&d.next, a.browseRev, func() { a.loadNext(d) })
			case 2:
				a.pendingRow(it.page, it.pendingIdx)
			default:
				a.shelfRow(curSecs, it.row)
			}
			if it.end {
				a.endMark()
			}
		})
	}).Style(
		style.Grow(1),
		style.Dynamic(func() style.Attr {
			a.playRev.Get()
			top, bottom := a.insets()
			return style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)
		}),
	)
	top, bottom := a.insets()
	list.Key(a.route.Peek()).TrackScroll(a.trackScroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	a.trackListView = list
	a.watchPageEdges(a.trackScroll)
	a.pageBars(list.Element, a.trackScroll, func() int {
		a.browseRev.Get()
		return curRows
	})
	if checkMore != nil {
		ui.Watch(func() [2]float32 {
			return [2]float32{a.trackScroll.Y(), float32(a.browseRev.Get())}
		}, func(cur, prev [2]float32) {
			if curPage == nil || !d.next.more || d.next.loading || d.next.err != "" {
				return
			}
			if a.wantsMore(curPage, curLoaded) {
				a.loadNext(d)
				return
			}
			if dy := cur[0] - prev[0]; dy > 0 {
				first, last := a.trackListVisible()
				if h := list.Bounds().H; h > 0 && last >= first {
					span := last - first + 1
					estLast := last + int(dy/(h/float32(span))) + 1
					if curLoaded-1-estLast <= aheadScreens*span {
						a.loadNext(d)
					}
				}
			}
		})
		c.Post(checkMore)
	}
}

// cardRowGap is the room under a row of cards.
const cardRowGap = 28

// cardRow is a row of a section's cards, which keep their columns whatever
// the number in the last row.
func (a *app) cardRow(sec *music.Section, r browseRow, cols int) {
	ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.GapX(20), style.Margin(0, 12, cardRowGap, 12)).Children(func() {
		for i := r.from; i < r.to; i++ {
			switch r.kind {
			case rowAlbums:
				a.albumCard(&sec.Albums[i]).Key(sec.Albums[i].ID)
			case rowArtists:
				a.artistCard(&sec.Artists[i]).Key(sec.Artists[i].ID)
			case rowPlaylists:
				a.playlistCard(&sec.Playlists[i]).Key(sec.Playlists[i].ID)
			case rowStations:
				a.stationCard(&sec.Stations[i]).Key(sec.Stations[i].ID)
			case rowLinks:
				l := &sec.Links[i]
				page := l.Page
				a.coverCard(l.Title, l.ImageURL, moving{}, l.Subtitle, nil, func() {
					a.open(route{page: pageBrowse, id: page})
				}).Key(l.Page)
			}
		}
	})
}
