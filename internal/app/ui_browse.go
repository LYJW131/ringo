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
				if d.page == nil && a.library.browses[page] == d {
					a.loadBrowse(page, true)
				}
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
	id := a.route.Peek().id
	if base, _ := music.ParseLibraryPage(id); libraryWords[base].find != "" {
		a.sortableBrowseView(base)
		return
	}
	a.browseView(id)
}

// sortableBrowseView keeps a library Albums or Songs page in one persistent
// list across sort, filter, loading, error, and empty states so libraryHeader
// and its filter input stay mounted with keyboard focus intact.
func (a *app) sortableBrowseView(base string) {
	c := ui.Current()
	sz := c.Size()
	idFn := func() string {
		r := a.route.Get()
		if r.page == pageBrowse {
			if b, _ := music.ParseLibraryPage(r.id); b == base {
				return r.id
			}
		}
		return a.libraryPage(base)
	}
	ui.Watch(idFn, func(cur, prev string) {
		if prev != "" && cur != prev && a.trackScroll != nil {
			a.trackScroll.ScrollTo(0, 0)
		}
	})
	var curPage *music.Browse
	var curSecs []music.Section
	var curData *browseData
	var curLoaded int
	var curRows int
	var curWidth float32

	itemsFn := func() []browseListItem {
		id := idFn()
		a.browseRev.Get()
		d := a.library.browses[id]
		w := sz.Get().Width
		curData, curWidth = d, w
		if d == nil || d.page == nil {
			curPage, curSecs, curLoaded = nil, nil, 1
			if d != nil && !d.loading {
				curRows = 2
				return []browseListItem{
					{key: browseListKey{kind: 0, index: 0}},
					{key: browseListKey{kind: 5, index: 1}, err: d.err, end: true},
				}
			}
			curRows = 2
			return []browseListItem{
				{key: browseListKey{kind: 0, index: 0}},
				{key: browseListKey{kind: 6, index: 1}, end: true},
			}
		}
		page := d.page
		secs := page.Sections
		layout := a.shelfLayoutFor(secs, false, w)
		pending := 0
		if d.next.more && d.next.err == "" {
			pending = a.pendingRowsFor(page, w)
		}
		foot := (d.next.more || d.next.err != "") && pending == 0
		empty := page.Next == "" && len(layout) == 0
		rows := len(layout) + 1 + pending
		if empty {
			rows++
		}
		if foot {
			rows++
		}
		curPage, curSecs, curLoaded, curRows = page, secs, len(layout)+1, rows

		items := make([]browseListItem, rows)
		items[0] = browseListItem{key: browseListKey{kind: 0, index: 0}}
		pos := 1
		if empty {
			items[pos] = browseListItem{key: browseListKey{kind: 4, index: pos}, end: pos == rows-1}
			pos++
		}
		for i, r := range layout {
			var songTracks []music.Track
			if r.kind == rowSong && r.section >= 0 && r.section < len(secs) {
				songTracks = a.sectionTracks(secs, r.section).tracks
			}
			items[pos] = browseListItem{
				key:        browseListKey{kind: 1, index: i + 1},
				row:        r,
				contentSig: browseRowSigWith(secs, r, w, songTracks),
				end:        pos == rows-1,
			}
			pos++
		}
		for i := range pending {
			items[pos] = browseListItem{
				key:        browseListKey{kind: 2, index: i},
				pendingIdx: i,
				end:        pos == rows-1,
			}
			pos++
		}
		if foot {
			items[pos] = browseListItem{key: browseListKey{kind: 3, index: 0}, end: true}
		}
		return items
	}

	list := ui.List(itemsFn, func(it browseListItem) browseListKey { return it.key }, func(it browseListItem, _ ui.ListRow) {
		switch it.key.kind {
		case 0:
			ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
				a.startMark()
				a.libraryHeader(&music.Browse{}, base)
			})
		case 6:
			ui.Column().Children(func() {
				a.librarySkeleton(a.pageShimmer(), base)
				a.endMark()
			})
		case 5:
			errMsg := it.err
			ui.Column().Children(func() {
				a.failure(ui.Column().Style(
					style.Dynamic(func() style.Attr {
						a.playRev.Get()
						return style.Padding(a.vacantUnder(browseHead, sz.Get().Height), 12, 40, 12)
					}),
				), errMsg, func() { a.loadBrowse(ui.Untrack(idFn), true) })
				a.endMark()
			})
		case 4:
			ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
				a.empty(glyphNote, T("No items"), browseHead)
				a.endMark()
			})
		default:
			ui.Column().Children(func() {
				switch it.key.kind {
				case 3:
					if curData != nil {
						d := curData
						a.pageFoot(&d.next, a.browseRev, func() { a.loadNext(d) })
					}
				case 2:
					if curPage != nil {
						a.pendingRow(curPage, it.pendingIdx)
					}
				default:
					a.shelfRowLive(curSecs, it.row, curWidth, func() []music.Section { return curSecs })
				}
				if it.end {
					a.endMark()
				}
			})
		}
	}).Style(
		style.Grow(1),
		style.Dynamic(func() style.Attr {
			a.playRev.Get()
			top, bottom := a.insets()
			return style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)
		}),
	)
	top, bottom := a.insets()
	list.Key(route{page: pageBrowse, id: base}).TrackScroll(a.trackScroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	a.trackListView = list
	a.watchPageEdges(a.trackScroll)
	a.pageBars(list.Element, a.trackScroll, func() int {
		a.browseRev.Get()
		_ = idFn()
		return curRows
	})
	checkMore := func() {
		if curData != nil && curPage != nil && curData.next.more && !curData.next.loading && curData.next.err == "" && a.wantsMore(curPage, curLoaded) {
			a.loadNext(curData)
		}
	}
	ui.Watch(func() [2]float32 {
		_ = idFn()
		return [2]float32{a.trackScroll.Y(), float32(a.browseRev.Get())}
	}, func(cur, prev [2]float32) {
		if curData == nil || curPage == nil || !curData.next.more || curData.next.loading || curData.next.err != "" {
			return
		}
		if a.wantsMore(curPage, curLoaded) {
			a.loadNext(curData)
			return
		}
		if dy := cur[0] - prev[0]; dy > 0 {
			first, last := a.trackListVisible()
			if h := list.Bounds().H; h > 0 && last >= first {
				span := last - first + 1
				estLast := last + int(dy/(h/float32(span))) + 1
				if curLoaded-1-estLast <= aheadScreens*span {
					a.loadNext(curData)
				}
			}
		}
	})
	c.Post(checkMore)
}

// browseView shows the page id of the source's, as it loads.
func (a *app) browseView(id string) {
	sz := ui.Current().Size()
	type browseViewState struct {
		loaded bool
		failed bool
		err    string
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
	ui.Box().Style(
		style.Height(hFn), style.Radius(artRadius+3), style.Margin(0, 0, 26, 0),
		style.Background(hexColor(page.Colors.BG, p.hover)),
	).Children(func() {
		if wideKey != "" {
			sig := a.art.signal(wideKey)
			getBmp := func() *ui.Bitmap {
				if sig != nil {
					sig.Get()
				}
				return bitmap(a.art.get(wideKey, false))
			}
			in := artIn(getBmp)
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(artRadius+3)).Children(func() {
				ui.Show(func() bool { return getBmp() != nil }, func() {
					ui.Image(func() ui.ImageSource { return getBmp() }).Fit(ui.Cover).Style(
						style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
						style.Radius(artRadius+3),
						ui.LiveOpacity(in),
					)
				})
			})
		}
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
	kind  int // 0=header, 1=row, 2=pending, 3=foot, 4=empty, 5=failure, 6=skeleton
	index int
}

type browseListItem struct {
	key        browseListKey
	row        browseRow
	contentSig uint64
	pendingIdx int
	end        bool
	err        string
}

func browseHeaderSig(page *music.Browse, empty bool) uint64 {
	if page == nil {
		return 0
	}
	h := fnv.New64a()
	write := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	write(page.Title)
	write(page.Subtitle)
	write(page.Description)
	write(page.ImageURL)
	write(page.WideURL)
	write(page.Artist)
	if empty {
		_, _ = h.Write([]byte{1})
	}
	return h.Sum64()
}

// browseRowSig hashes the visible content and layout parameters of r so
// in-place updates (playlist renames, cover backfills, section changes) rebuild
// only the affected row while pagination and unrelated rev bumps preserve
// unchanged rows.
func browseRowSig(secs []music.Section, r browseRow, w float32) uint64 {
	return browseRowSigWith(secs, r, w, nil)
}

func browseRowSigWith(secs []music.Section, r browseRow, w float32, songTracks []music.Track) uint64 {
	if r.section < 0 || r.section >= len(secs) {
		return 0
	}
	sec := &secs[r.section]
	h := fnv.New64a()
	write := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	writeInt := func(n int) {
		var b [8]byte
		u := uint64(n)
		for i := range 8 {
			b[i] = byte(u >> (8 * i))
		}
		_, _ = h.Write(b[:])
	}
	writeTrack := func(tr *music.Track) {
		if tr == nil {
			return
		}
		write(tr.ID)
		write(tr.Name)
		write(tr.Album.Name)
		write(tr.Album.ImageURL)
		writeInt(int(tr.Duration))
		if tr.Unavailable {
			writeInt(1)
		}
		for i := range tr.Artists {
			write(tr.Artists[i].Name)
		}
	}
	writeItem := func(it *music.Item) {
		write(it.ID)
		write(it.Kind)
		write(it.Title)
		write(it.Subtitle)
		write(it.ImageURL)
		write(it.Badge)
		write(it.Note)
		write(it.Page)
	}
	writeInt(int(r.kind))
	writeInt(r.from)
	writeInt(r.to)
	if r.spaced {
		writeInt(1)
	}
	switch r.kind {
	case rowTitle:
		write(sec.Title)
		write(sec.Subtitle)
		write(sec.Kicker)
		write(sec.MorePage)
		if sec.Seed != nil {
			writeItem(sec.Seed)
		}
	case rowShelf, rowGrid, rowTiles:
		// These rows compute pixel card widths from the window width.
		writeInt(int(w))
		write(sec.Title)
		write(sec.Style)
		if r.kind == rowShelf {
			writeInt(len(sec.Items))
			for i := range sec.Items {
				writeItem(&sec.Items[i])
			}
		} else {
			for i := max(0, r.from); i < min(r.to, len(sec.Items)); i++ {
				writeItem(&sec.Items[i])
			}
		}
	case rowFeatured:
		writeInt(len(sec.Items))
		for i := range sec.Items {
			writeItem(&sec.Items[i])
		}
	case rowSong:
		// shelfLayoutFor emits one rowSong per converted track with from == to.
		if songTracks != nil {
			if r.from >= 0 && r.from < len(songTracks) {
				writeTrack(&songTracks[r.from])
			}
		} else if r.from >= 0 {
			seen := 0
			for i := range sec.Items {
				if tr := sec.Items[i].Track; tr != nil && (sec.Items[i].Kind == music.ItemSong || sec.Items[i].Kind == music.ItemVideo) {
					if seen == r.from {
						writeTrack(tr)
						break
					}
					seen++
				}
			}
		}
	case rowLink:
		writeInt(shelfMetricsFor(w).linkColumns())
		for i := max(0, r.from); i < min(r.to, len(sec.Items)); i++ {
			writeItem(&sec.Items[i])
		}
	case rowText:
		write(sec.Title)
		write(sec.Subtitle)
	case rowTrack:
		// Legacy track layout emits one rowTrack per track with from == to.
		if r.from >= 0 && r.from < len(sec.Tracks) {
			writeTrack(&sec.Tracks[r.from])
		}
	case rowEmpty:
		write(sec.Empty)
	case rowAlbums:
		writeInt(columnsFor(w, 156))
		for i := max(0, r.from); i < min(r.to, len(sec.Albums)); i++ {
			write(sec.Albums[i].ID)
			write(sec.Albums[i].Name)
			write(sec.Albums[i].ImageURL)
		}
	case rowArtists:
		writeInt(columnsFor(w, 156))
		for i := max(0, r.from); i < min(r.to, len(sec.Artists)); i++ {
			write(sec.Artists[i].ID)
			write(sec.Artists[i].Name)
			write(sec.Artists[i].ImageURL)
		}
	case rowPlaylists:
		writeInt(columnsFor(w, 156))
		for i := max(0, r.from); i < min(r.to, len(sec.Playlists)); i++ {
			write(sec.Playlists[i].ID)
			write(sec.Playlists[i].Name)
			write(sec.Playlists[i].ImageURL)
		}
	case rowStations:
		writeInt(columnsFor(w, 156))
		for i := max(0, r.from); i < min(r.to, len(sec.Stations)); i++ {
			write(sec.Stations[i].ID)
			write(sec.Stations[i].Name)
			write(sec.Stations[i].ImageURL)
		}
	case rowLinks:
		writeInt(columnsFor(w, 156))
		for i := max(0, r.from); i < min(r.to, len(sec.Links)); i++ {
			write(sec.Links[i].Page)
			write(sec.Links[i].Title)
			write(sec.Links[i].Subtitle)
			write(sec.Links[i].ImageURL)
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
	var curWidth float32

	itemsFn := func() []browseListItem {
		page := pageFn()
		if page == nil {
			curPage, curSecs, curLoaded, curRows = nil, nil, 0, 0
			return nil
		}
		w := sz.Get().Width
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
		empty := page.Next == "" && len(layout) == 0
		rows := len(layout) + 1 + pending
		if foot {
			rows++
		}
		curPage, curSecs, curLoaded, curRows, curWidth = page, secs, len(layout)+1, rows, w

		items := make([]browseListItem, rows)
		items[0] = browseListItem{
			key:        browseListKey{kind: 0, index: 0},
			contentSig: browseHeaderSig(page, empty),
			end:        rows == 1,
		}
		for i := 1; i < rows; i++ {
			end := i == rows-1
			switch {
			case i > len(layout)+pending:
				items[i] = browseListItem{
					key: browseListKey{kind: 3, index: 0},
					end: end,
				}
			case i > len(layout):
				items[i] = browseListItem{
					key:        browseListKey{kind: 2, index: i - len(layout) - 1},
					pendingIdx: i - len(layout) - 1,
					end:        end,
				}
			default:
				r := layout[i-1]
				var songTracks []music.Track
				if r.kind == rowSong && r.section >= 0 && r.section < len(secs) {
					songTracks = a.sectionTracks(secs, r.section).tracks
				}
				items[i] = browseListItem{
					key:        browseListKey{kind: 1, index: i},
					row:        r,
					contentSig: browseRowSigWith(secs, r, w, songTracks),
					end:        end,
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
			page := curPage
			empty := page != nil && page.Next == "" && curLoaded == 1
			ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
				a.startMark()
				if page != nil {
					header(page)
				}
				if !empty {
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
				if curPage != nil {
					a.pendingRow(curPage, it.pendingIdx)
				}
			default:
				a.shelfRowLive(curSecs, it.row, curWidth, func() []music.Section { return curSecs })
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
		a.homeRev.Get()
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
