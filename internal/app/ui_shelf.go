package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// Shelves are how Apple Music lays out its pages: sections in the order its
// service gives them, each in its style (music.Shelf…), of items of any
// kind. A page puts them in rows of its list, built only as they scroll into
// view, as a library's songs can be thousands.
//
// A section without a style is laid out as before shelves, by its kinds.

// shelfGap is the room between the items of a shelf, across and down.
const shelfGap = 20

// sectionGap is the room above a section's title, below the one before.
const sectionGap = 30

// shelfMetrics are how wide the items of each style are at the page's width:
// as many as fit across it, at least so wide, filling it.
type shelfMetrics struct {
	inner float32 // the width of the page's content
}

func shelfMetricsFor(w float32) shelfMetrics {
	return shelfMetrics{inner: max(w-sidebarWidth-2*pagePad, 200)}
}

func (a *app) shelfMetrics() shelfMetrics {
	return shelfMetricsFor(ui.Current().Size().Get().Width)
}

// fit returns how many items of at least min fit across, and how wide each is.
func (m shelfMetrics) fit(min float32) (int, float32) {
	n := max(1, int((m.inner+shelfGap)/(min+shelfGap)))
	return n, (m.inner - shelfGap*float32(n-1)) / float32(n)
}

// The cover that heads a section made from one thing, and the room around it.
const (
	seedCover  = 58
	seedRadius = 6
	seedGap    = 12
)

// The least widths of the items of each style.
const (
	// Five to a row in a window 1600 wide, as Apple Music's.
	portraitMin = 230
	squareMin   = 150
	circleMin   = 128
	brickMin    = 240
	// A brick in rows that wrap, as Search's categories.
	tileMin   = 190
	heroMin   = 360
	tracksMin = 260
)

// shelfLayoutFor lays sections out in rows for window width w. With wrap,
// bricks wrap in rows as Search shows its categories, rather than scroll sideways.
func (a *app) shelfLayoutFor(secs []music.Section, wrap bool, w float32) []browseRow {
	m := shelfMetricsFor(w)
	squares, _ := m.fit(squareMin)
	circles, _ := m.fit(circleMin)
	bricks, _ := m.fit(brickMin)
	tiles, _ := m.fit(tileMin)
	legacy := columnsFor(w, 156)
	var rows []browseRow
	for s := range secs {
		sec := &secs[s]
		titled := sec.Title != "" || sec.MorePage != ""
		if titled {
			rows = append(rows, browseRow{kind: rowTitle, section: s})
		}
		// The first row of a section without a title keeps it off the one
		// before, as a title would.
		at := len(rows)
		cards := func(kind rowKind, n, cols int) {
			for from := 0; from < n; from += cols {
				rows = append(rows, browseRow{kind: kind, section: s, from: from, to: min(from+cols, n)})
			}
		}
		switch sec.Style {
		case "":
			if !titled && s > 0 {
				// Untitled, as before shelves: nothing keeps it off.
				at = -1
			}
			for i := range sec.Tracks {
				rows = append(rows, browseRow{kind: rowTrack, section: s, from: i, to: i})
			}
			cards(rowAlbums, len(sec.Albums), legacy)
			cards(rowArtists, len(sec.Artists), legacy)
			cards(rowPlaylists, len(sec.Playlists), legacy)
			cards(rowStations, len(sec.Stations), legacy)
			cards(rowLinks, len(sec.Links), legacy)
			if sec.Empty != "" && len(sec.Tracks)+len(sec.Albums)+len(sec.Artists)+len(sec.Playlists)+len(sec.Stations)+len(sec.Links) == 0 {
				rows = append(rows, browseRow{kind: rowEmpty, section: s})
			}
		case music.ShelfText:
			if sec.Subtitle != "" {
				rows = append(rows, browseRow{kind: rowText, section: s})
			}
		case music.ShelfGrid:
			cols := squares
			switch {
			case allOf(sec.Items, music.ItemArtist):
				cols = circles
			case allOf(sec.Items, music.ItemVideo):
				cols = bricks
			}
			cards(rowGrid, len(sec.Items), cols)
		case music.ShelfList:
			tracks := a.sectionTracks(secs, s)
			for i := range tracks.tracks {
				rows = append(rows, browseRow{kind: rowSong, section: s, from: i, to: i})
			}
		case music.ShelfLinks:
			cards(rowLink, len(sec.Items), m.linkColumns())
		case music.ShelfFeatured:
			if len(sec.Items) > 0 {
				rows = append(rows, browseRow{kind: rowFeatured, section: s})
			}
		case music.ShelfBrick:
			if wrap {
				cards(rowTiles, len(sec.Items), tiles)
				break
			}
			fallthrough
		default:
			if len(sec.Items) > 0 {
				rows = append(rows, browseRow{kind: rowShelf, section: s})
			}
		}
		if sec.Empty != "" && sec.Style != "" && len(sec.Items) == 0 {
			rows = append(rows, browseRow{kind: rowEmpty, section: s})
		}
		if !titled && s > 0 && at >= 0 && at < len(rows) {
			rows[at].spaced = true
		}
	}
	return rows
}

// allOf reports whether items are all of kind.
func allOf(items []music.Item, kind string) bool {
	for i := range items {
		if items[i].Kind != kind {
			return false
		}
	}
	return len(items) > 0
}

// shelfRow shows a row that shelfLayout laid out of secs for a window w wide.
func (a *app) shelfRow(secs []music.Section, r browseRow, w float32) {
	a.shelfRowLive(secs, r, w, nil)
}

// shelfRowLive renders a shelf row and, when latestSecs is non-nil, resolves
// track clicks against the latest section list so retained rows in sortable or
// paginated browse views never start playback from a stale slice.
func (a *app) shelfRowLive(secs []music.Section, r browseRow, w float32, latestSecs func() []music.Section) {
	sec := &secs[r.section]
	top := float32(0)
	if r.spaced {
		top = sectionGap
	}
	m := shelfMetricsFor(w)
	switch r.kind {
	case rowTitle:
		a.shelfTitle(sec, r.section == 0)
	case rowShelf:
		a.shelf(secs, r.section, m, top)
	case rowGrid, rowTiles:
		a.shelfGrid(secs, r, m, top)
	case rowSong:
		tracks := a.sectionTracks(secs, r.section)
		var resolve func() ([]music.Track, int)
		if latestSecs != nil && r.from >= 0 && r.from < len(tracks.tracks) {
			id := tracks.tracks[r.from].ID
			secIdx, fallback := r.section, r.from
			resolve = func() ([]music.Track, int) {
				cur := latestSecs()
				if secIdx < 0 || secIdx >= len(cur) {
					return nil, -1
				}
				return resolveTrack(a.sectionTracks(cur, secIdx).tracks, id, fallback)
			}
		}
		ui.Box().Style(style.Margin(top, 0, 0, 0)).Children(func() { a.trackRowLive(tracks.tracks, r.from, true, "", resolve) })
	case rowLink:
		cols := m.linkColumns()
		ui.Row().Style(style.Gap(shelfGap), style.Margin(0, 12)).Children(func() {
			for i := r.from; i < r.from+cols; i++ {
				if i < r.to {
					a.linkRow(secs, r.section, i).Key(i).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
				} else {
					// The last row's links keep the columns of those above.
					ui.Box().Key(i).Style(style.Grow(1), style.Basis(0))
				}
			}
		})
	case rowFeatured:
		a.featured(secs, r.section, top)
	case rowText:
		a.shelfText(sec, top)
	case rowTrack:
		var resolve func() ([]music.Track, int)
		if latestSecs != nil && r.from >= 0 && r.from < len(sec.Tracks) {
			id := sec.Tracks[r.from].ID
			secIdx, fallback := r.section, r.from
			resolve = func() ([]music.Track, int) {
				cur := latestSecs()
				if secIdx < 0 || secIdx >= len(cur) {
					return nil, -1
				}
				return resolveTrack(cur[secIdx].Tracks, id, fallback)
			}
		}
		a.trackRowLive(sec.Tracks, r.from, true, "", resolve)
	case rowEmpty:
		ui.Column().Style(style.Margin(0, 12, cardRowGap, 12)).Children(func() {
			if len(secs) == 1 && a.route.Peek().page == pageBrowse {
				// All a page of the library has: in the middle of it.
				a.empty(glyphNote, sec.Empty, browseHead)
				return
			}
			ui.Text(sec.Empty).Style(style.FontSize(13), style.TextColor(appPalette.muted), style.Padding(40, 0), style.AlignSelf(style.Center))
		})
	default:
		a.cardRow(sec, r, columnsFor(w, 156))
	}
}

// shelfTitle is a section's title, which opens the page with all of it, if
// there is one, as its arrow says.
func (a *app) shelfTitle(sec *music.Section, first bool) {
	p := appPalette
	margin := float32(sectionGap)
	if first {
		margin = 0
	}
	text, seed := sec.Title, sec.Seed
	if seed != nil {
		text = seed.Title
	}
	lines := func() {
		// A section made from one thing is headed by it: its cover, and
		// its name under what Apple says of the section.
		if seed != nil && sec.Kicker != "" {
			ui.Text(sec.Kicker).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
		}
		title := func(color style.Color, hover ...style.Attr) {
			attrs := []style.Attr{
				style.FontSize(18), style.FontWeight(700), style.LetterSpacing(-0.3),
				style.TextColor(color), style.SingleLine(true), style.Shrink(1), style.MinWidth(0),
			}
			attrs = append(attrs, hover...)
			ui.Text(text).Style(attrs...)
		}
		if sec.MorePage == "" {
			ui.Row().Children(func() { title(p.text) })
		} else {
			morePage := sec.MorePage
			b := ui.ButtonBase().Key("more").Group().Style(
				style.AlignSelf(style.Start), style.Gap(3), style.Align(style.Center),
			).FocusRing(false).Label(sec.Title)
			b.Children(func() {
				title(p.text, style.GroupHover(style.TextColor(p.muted)))
				ui.Icon(iconForward).Style(style.Width(15), style.Height(15), style.TextColor(p.muted), style.Margin(1, 0, 0, 0))
			})
			b.OnClick(func() {
				a.open(route{page: pageBrowse, id: morePage})
			})
		}
		if sec.Subtitle != "" && sec.Style != music.ShelfText {
			ui.Text(sec.Subtitle).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
		}
	}
	if seed == nil {
		ui.Column().Style(style.Margin(margin, 12, 10, 12), style.Gap(2)).Children(lines)
		return
	}
	ui.Row().Style(style.Margin(margin, 12, 12, 12), style.Gap(seedGap), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(seedCover), style.Height(seedCover), style.Radius(seedRadius), style.NoShrink(true), style.BorderWidth(0.5), style.BorderColor(p.hairline)).Children(func() {
			a.itemPicture(seed, false, 160, seedRadius)
		})
		ui.Column().Style(style.Gap(2), style.Shrink(1), style.MinWidth(0)).Children(lines)
	})
}

// shelfState is where the shelf of section s scrolls to.
func (a *app) shelfState(s int) *shelfScroll {
	if a.shelves == nil {
		a.shelves = map[int]*shelfScroll{}
	}
	st := a.shelves[s]
	if st == nil {
		st = &shelfScroll{focused: -1}
		a.shelves[s] = st
	}
	return st
}

// shelf is a section's items in a row that scrolls sideways, out to the
// edges of the page: with a touchpad, or a screen at a time with the arrows
// that show as the pointer is over it.
func (a *app) shelf(secs []music.Section, s int, m shelfMetrics, top float32) {
	sec := &secs[s]
	st := a.shelfState(s)
	var w, artTop, artH float32
	rows := 0
	switch sec.Style {
	case music.ShelfHero:
		_, w = m.fit(heroMin)
		artTop, artH = heroHead(sec), w*9/16
	case music.ShelfPortrait:
		_, w = m.fit(portraitMin)
		artH = w * 4 / 3
	case music.ShelfLive:
		var n int
		n, w = m.fit(heroMin)
		if n == 1 {
			// One to a page would be half the window, and hide that there
			// are more: as narrow as bricks, a corner of the next showing.
			n, _ = m.fit(brickMin)
			w = (m.inner - shelfGap*float32(n)) / (float32(n) + 0.25)
		}
		artH = w * 9 / 16
	case music.ShelfBrick:
		_, w = m.fit(brickMin)
		artH = w * 9 / 16
	case music.ShelfCircle:
		_, w = m.fit(circleMin)
		artH = w
	case music.ShelfTracks:
		rows = a.tracksRows()
		var n int
		n, w = m.fit(tracksMin)
		if a.route.Peek().page == pageArtist && (len(sec.Items)+rows-1)/rows > n {
			// A corner of the next column shows, as Top Songs has it in
			// Music on the Mac.
			n, _ = shelfMetrics{inner: m.inner - tracksPeek}.fit(tracksMin)
			w = (m.inner - tracksPeek - shelfGap*float32(n)) / float32(n)
		}
		artH = float32(rows) * trackCellHeight
	default:
		_, w = m.fit(squareMin)
		artH = w
	}
	// Its items in a row as wide as they all are, shifted by how far it is
	// scrolled (shelfScroll) and clipped to the shelf; the tracks in columns.
	units := len(sec.Items)
	if sec.Style == music.ShelfTracks {
		units = (units + rows - 1) / rows
	}
	step := w + shelfGap
	st.MaxX = max(0, float32(units)*step-shelfGap-m.inner)
	anim := st.bind()
	hovered := ui.NewSignal(false)
	box := ui.Box().Key("shelf").Style(style.Margin(top, 12-pagePad, 0, 12-pagePad)).
		OnHover(hovered.Set).
		OnScroll(func(_ ui.ScrollEvent) bool {
			a.overShelf = st
			return false
		}).
		// The focus brings its item into view only as the keys move it: a press
		// on one half out of view must not slide it from under the pointer.
		OnKey(func(_ ui.KeyEvent) bool {
			st.keyed = true
			return false
		}).
		OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress {
				st.keyed = false
			}
		})
	box.Children(func() {
		ui.Watch(anim.Get, func(x, _ float32) {
			if st.smooth && abs32(x-st.to) < 0.5 {
				st.smooth = false
				anim.Jump(st.to)
				st.X = st.to
				return
			}
			st.X = x
		})
		ui.Box().Key("scroll").Style(style.Overflow(style.Clip)).Label(sec.Title).Children(func() {
			row := ui.Row().Key("row").Style(
				style.Width(2*pagePad+float32(units)*step-shelfGap), style.NoShrink(true),
				style.Padding(0, pagePad), style.Gap(shelfGap), style.Align(style.Start),
				ui.LivePose(func() style.Transform {
					x := anim.Get()
					if !st.smooth && abs32(x-st.to) < 0.5 {
						x = st.to
					}
					return style.Transform{X: -x}
				}),
			)
			row.Children(func() {
				revealOnFocus := func(el ui.Element, idx int) {
					ui.Watch(el.FocusWithin, func(in, _ bool) {
						if in && st.focused != idx {
							st.focused = idx
							if st.keyed {
								st.reveal(float32(idx)*step, float32(idx)*step+w, m.inner)
							}
						}
					})
				}
				switch sec.Style {
				case music.ShelfTracks:
					for col := range units {
						column := ui.Column().Key(col).Style(style.Width(w), style.NoShrink(true))
						column.Children(func() {
							for i := col * rows; i < min((col+1)*rows, len(sec.Items)); i++ {
								a.trackCell(secs, s, i).Key(i)
							}
						})
						revealOnFocus(column, col)
					}
				default:
					for i := range sec.Items {
						item := ui.Box().Key(i).Style(style.NoShrink(true))
						item.Children(func() { a.shelfItem(secs, s, i, w) })
						revealOnFocus(item, i)
					}
				}
			})
		})
		// A screen at a time, as far as there is more that way.
		page := m.inner + shelfGap
		y := artTop + artH/2 - 16
		ui.Show(func() bool {
			st.rev.Get()
			return hovered.Get() && anim.Get() > 0.5
		}, func() {
			a.shelfArrow(iconBack, T("Previous Page")).Key("prev").Style(
				style.Position(style.Absolute), style.Left(10), style.Top(y),
			).OnClick(func() {
				st.glideTo(st.X - page)
			})
		})
		ui.Show(func() bool {
			st.rev.Get()
			return hovered.Get() && anim.Get() < st.MaxX-0.5
		}, func() {
			a.shelfArrow(iconForward, T("Next Page")).Key("next").Style(
				style.Position(style.Absolute), style.Right(10), style.Top(y),
			).OnClick(func() {
				st.glideTo(st.X + page)
			})
		})
	})
}

var (
	shelfArrowFill  = style.LightDark(lightPalette.bg.Mix(lightPalette.text, 0.08), darkPalette.bg.Mix(darkPalette.text, 0.08))
	shelfArrowHover = style.LightDark(lightPalette.bg.Mix(lightPalette.text, 0.16), darkPalette.bg.Mix(darkPalette.text, 0.16))
)

// shelfArrow is a button over a shelf's edge that scrolls it a screen.
func (a *app) shelfArrow(icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase().Style(
		style.Width(32), style.Height(32), style.Radius(999),
		style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(appPalette.text),
		style.Background(shelfArrowFill),
		style.Hover(style.Background(shelfArrowHover)),
		style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 10, Spread: 0, Color: style.RGBA(0, 0, 0, 0.25)}),
	).Label(label).FocusRing(false)
	b.Children(func() { ui.Icon(icon).Style(style.Width(16), style.Height(16)) })
	return b
}

// shelfItem is an item of a shelf in its style, w wide.
func (a *app) shelfItem(secs []music.Section, s, i int, w float32) ui.Element {
	switch secs[s].Style {
	case music.ShelfHero:
		return a.heroCard(secs, s, i, w)
	case music.ShelfPortrait:
		return a.portraitCard(secs, s, i, w)
	case music.ShelfLive:
		return a.liveCard(secs, s, i, w)
	case music.ShelfBrick:
		return a.brickCard(secs, s, i, w)
	case music.ShelfCircle:
		return a.circleCard(secs, s, i, w)
	default:
		switch secs[s].Items[i].Kind {
		case music.ItemArtist:
			return a.circleCard(secs, s, i, w)
		case music.ItemVideo:
			return a.brickCard(secs, s, i, w)
		}
		return a.squareCard(secs, s, i, w)
	}
}

// shelfGrid is a row of a section's items in rows that wrap: cards in the
// columns they keep whatever the number in the last row.
func (a *app) shelfGrid(secs []music.Section, r browseRow, m shelfMetrics, top float32) {
	sec := &secs[r.section]
	min := float32(squareMin)
	switch {
	case r.kind == rowTiles:
		min = tileMin
	case allOf(sec.Items, music.ItemArtist):
		min = circleMin
	case allOf(sec.Items, music.ItemVideo):
		min = brickMin
	}
	_, w := m.fit(min)
	ui.Row().Style(style.Gap(shelfGap), style.Align(style.Start), style.Margin(top, 12, 24, 12)).Children(func() {
		for i := r.from; i < r.to; i++ {
			if r.kind == rowTiles {
				a.brickCard(secs, r.section, i, w).Key(i)
			} else {
				a.shelfItem(secs, r.section, i, w).Key(i)
			}
		}
	})
}

// Opening and playing what an item is.

// openExternal opens an address in the listener's browser; tests replace it.
var openExternal = func(url string) { go mygo.Shell.OpenExternal(url) }

// openItem does what a click on item i of section s does: opens its page,
// or plays it, a song with the songs of its section from it on.
func (a *app) openItem(secs []music.Section, s, i int) {
	it := &secs[s].Items[i]
	switch it.Kind {
	case music.ItemAlbum:
		a.open(route{page: pageAlbum, id: itemID(it, it.Album != nil, func() string { return it.Album.ID })})
	case music.ItemPlaylist:
		a.open(route{page: pagePlaylist, id: itemID(it, it.Playlist != nil, func() string { return it.Playlist.ID })})
	case music.ItemArtist:
		switch {
		case it.Page != "":
			// An artist of the library opens as what the library has of
			// them: their library ID isn't one the catalog's page takes.
			a.open(route{page: pageBrowse, id: it.Page})
		default:
			a.open(route{page: pageArtist, id: itemID(it, it.Artist != nil, func() string { return it.Artist.ID })})
		}
	case music.ItemStation:
		a.playStation(itemStation(it))
	case music.ItemSong, music.ItemVideo:
		t := a.sectionTracks(secs, s)
		if at := t.at[i]; at >= 0 && !t.tracks[at].Unavailable {
			a.playTrackOrVideo(t.tracks, at, a.pageOrigin())
		}
	case music.ItemLink:
		switch {
		case it.Page != "":
			a.open(route{page: pageBrowse, id: it.Page})
		case it.URL != "":
			openExternal(it.URL)
		}
	}
}

// itemID is the ID of what it holds, if it has, or else its own.
func itemID(it *music.Item, has bool, id func() string) string {
	if has && id() != "" {
		return id()
	}
	return it.ID
}

// itemStation is the station an item is.
func itemStation(it *music.Item) *music.Station {
	if it.Station != nil {
		return it.Station
	}
	return &music.Station{ID: it.ID, Name: it.Title, ImageURL: it.ImageURL}
}

// coverPlay is what a cover's play button does: play plays it; ahead, if
// there's one, gets it ready while the pointer rests on the cover; and
// waits says it was played and hasn't started yet, while the button spins.
type coverPlay struct {
	play  func()
	ahead func()
	waits func() bool
}

// playItem plays an item from its card without opening it, for what its
// card has a play button for: an album, a playlist or a station.
func (a *app) playItem(it *music.Item) *coverPlay {
	switch it.Kind {
	case music.ItemAlbum:
		id := itemID(it, it.Album != nil, func() string { return it.Album.ID })
		return a.albumPlay(id)
	case music.ItemPlaylist:
		id := itemID(it, it.Playlist != nil, func() string { return it.Playlist.ID })
		return a.playlistPlay(id)
	case music.ItemStation:
		return a.stationPlay(itemStation(it))
	}
	return nil
}

func (a *app) albumPlay(id string) *coverPlay {
	return &coverPlay{
		play:  func() { a.playAlbum(id) },
		ahead: func() { a.fetchAlbum(id, true) },
		waits: func() bool { return a.waitsFor(albumOrigin(id)) },
	}
}

func (a *app) playlistPlay(id string) *coverPlay {
	return &coverPlay{
		play:  func() { a.loadPlaylist(id, true) },
		ahead: func() { a.playlistAhead(id) },
		waits: func() bool { return a.waitsFor(music.Origin{Kind: music.FromPlaylist, ID: id}) },
	}
}

func (a *app) stationPlay(st *music.Station) *coverPlay {
	return &coverPlay{
		play: func() { a.playStation(st) },
		waits: func() bool {
			name := radioName(st)
			return a.radioStarting.Get() == name || a.pl.Radio() == name && a.songWaits()
		},
	}
}

// waitsFor reports whether what plays from o was played and hasn't started:
// it's loading to play (toPlay), or its song is on its way.
func (a *app) waitsFor(o music.Origin) bool {
	if a.library.toPlay == o {
		return true
	}
	tr := a.pl.Current()
	return tr != nil && tr.Origin.Kind == o.Kind && (tr.Origin.ID == o.ID || tr.Origin.CatalogID == o.ID) && a.songWaits()
}

// songWaits reports whether the song playing is waiting for its audio, with
// nothing gone wrong: what the play buttons spin for.
func (a *app) songWaits() bool {
	return a.pl.Current() != nil && a.pl.Playing() && a.pl.Loading() && a.pl.Err() == ""
}

// playAlbum plays an album from its first song, loading it first if it
// hasn't, or waiting for it if it's on its way.
func (a *app) playAlbum(id string) {
	lib := a.library
	if d := lib.albums[id]; d != nil && d.album != nil {
		lib.toPlay = music.Origin{}
		a.pl.PlayQueue(d.album.Tracks, firstPlayable(d.album.Tracks), albumOrigin(id))
		return
	}
	lib.toPlay = albumOrigin(id)
	a.bumpPlay()
	a.fetchAlbum(id, true)
}

// itemMenu is the menu of an item, as far as it has one: a song's, an
// album's, a playlist's or an artist's.
func (a *app) itemMenu(it *music.Item) func(m *ui.Menu) {
	switch it.Kind {
	case music.ItemSong, music.ItemVideo:
		if it.Track != nil {
			return a.songItems(it.Track, "")
		}
	case music.ItemAlbum:
		al := music.Album{ID: it.ID, Name: it.Title, URL: it.URL}
		if it.Album != nil {
			al = *it.Album
			al.ID = itemID(it, true, func() string { return it.Album.ID })
		}
		if al.Name == "" {
			al.Name = it.Title
		}
		if al.URL == "" {
			al.URL = it.URL
		}
		return a.albumItems(al)
	case music.ItemPlaylist:
		pl := music.Playlist{ID: it.ID, Name: it.Title, URL: it.URL}
		if it.Playlist != nil {
			pl = *it.Playlist
			pl.ID = itemID(it, true, func() string { return it.Playlist.ID })
		}
		if pl.Name == "" {
			pl.Name = it.Title
		}
		if pl.URL == "" {
			pl.URL = it.URL
		}
		return a.playlistItemsOf(pl)
	case music.ItemArtist:
		ar := music.Artist{ID: it.ID, Name: it.Title, URL: it.URL}
		if it.Artist != nil {
			ar = *it.Artist
			ar.ID = itemID(it, true, func() string { return it.Artist.ID })
		}
		if ar.URL == "" {
			ar.URL = it.URL
		}
		return a.artistItems(ar)
	}
	return nil
}

// shelfTracks are the songs of a section's items, which play together, and
// where each item's is among them, -1 for an item that is no song.
type shelfTracks struct {
	first  *music.Item // the items they are of, as they were
	n      int
	tracks []music.Track
	at     []int
}

// sectionTracks returns the songs of section s, made once for its items as
// they are: a library's songs page through thousands.
func (a *app) sectionTracks(secs []music.Section, s int) *shelfTracks {
	items := secs[s].Items
	var first *music.Item
	if len(items) > 0 {
		first = &items[0]
	}
	if a.shelfSongs == nil {
		a.shelfSongs = map[int]*shelfTracks{}
	}
	if t := a.shelfSongs[s]; t != nil && t.first == first && t.n == len(items) {
		return t
	}
	t := &shelfTracks{first: first, n: len(items), at: make([]int, len(items))}
	for i := range items {
		t.at[i] = -1
		if tr := items[i].Track; tr != nil && (items[i].Kind == music.ItemSong || items[i].Kind == music.ItemVideo) {
			t.at[i] = len(t.tracks)
			t.tracks = append(t.tracks, *tr)
		}
	}
	a.shelfSongs[s] = t
	return t
}

// The cards.

// itemColor is the color of an item's picture, which shows while it loads.
func itemColor(it *music.Item, fallback style.Color) style.Color {
	return hexColor(it.Colors.BG, fallback)
}

// hexColor is a color as Apple Music gives it, rrggbb, or fallback.
func hexColor(s string, fallback style.Color) style.Color {
	if c, ok := hexColorOK(s); ok {
		return c
	}
	return fallback
}

// hexColorOK is the color s gives, and whether it gives one.
func hexColorOK(s string) (style.Color, bool) {
	v, err := strconv.ParseUint(s, 16, 32)
	if len(s) != 6 || err != nil {
		return style.Transparent, false
	}
	return style.RGB(uint8(v>>16), uint8(v>>8), uint8(v)), true
}

// wideArt is the size wide pictures are asked for at, the widest shown.
const wideArt = 1200

// itemPicture fills its parent with an item's picture, wide if wide and it
// has one, else its square one, corners rounded by radius.
func (a *app) itemPicture(it *music.Item, wide bool, px int, radius float32) {
	url := it.ImageURL
	if wide && it.WideURL != "" {
		url, px = music.Wide(it.WideURL, wideArt, wideArt*9/16), wideArt
	}
	a.pictureAt(it, url, px, radius)
}

// pictureAt is itemPicture of the picture at url, which it asks for as px
// wide.
func (a *app) pictureAt(it *music.Item, url string, px int, radius float32) {
	key := sized(url, px)
	// The picture's own color while it comes; without one, the blank and
	// what kind of thing goes there.
	_, colored := hexColorOK(it.Colors.BG)
	bg := itemColor(it, appPalette.blank)
	if key == "" {
		box := ui.Box().Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
			style.Radius(radius),
			style.Background(bg),
		)
		box.Children(func() {
			if !colored {
				icon := iconNote
				if it.Kind == music.ItemArtist {
					icon = iconUser
				}
				a.blankIconStatic(icon)
			}
			if px >= motionLeast {
				a.motionOver(box, itemMoving(it), float32(px)/2, float32(px)/2, motionSquare, radius)
			}
		})
		return
	}
	sig := a.art.signal(key)
	getBmp := func() *ui.Bitmap {
		if sig != nil {
			sig.Get()
		}
		return bitmap(a.art.get(key, false))
	}
	in := artIn(getBmp)
	box := ui.Box().Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Radius(radius),
		style.Background(func() style.Color {
			if in.Get() < 1 {
				return bg
			}
			return style.Transparent
		}),
	)
	box.Children(func() {
		if !colored {
			ui.Show(func() bool { return in.Get() < 1 }, func() {
				icon := iconNote
				if it.Kind == music.ItemArtist {
					icon = iconUser
				}
				a.blankIcon(icon, func() float32 { return clamp01(1 - in.Get()) })
			})
		}
		ui.Show(func() bool { return getBmp() != nil }, func() {
			ui.Image(func() ui.ImageSource { return getBmp() }).Fit(ui.Cover).Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Radius(radius),
				ui.LiveOpacity(in),
			)
		})
		// Its square cover moves where Apple has it so, if a large one
		// (motionLeast); a wide one or a tall one, which its own video
		// plays over, doesn't.
		if url == it.ImageURL && px >= motionLeast {
			size := motionSquare
			if px > 400 {
				size = motionHead
			}
			a.motionOver(box, itemMoving(it), float32(px)/2, float32(px)/2, size, radius)
		}
	})
}

// itemButton is the button of an item's card: it opens or plays the item as
// it is clicked, and has its menu.
func (a *app) itemButton(secs []music.Section, s, i int) ui.Element {
	it := &secs[s].Items[i]
	label := it.Title
	if label == "" && it.Track != nil {
		label = it.Track.Name
	}
	b := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start)).FocusRing(false).Label(label)
	if menu := a.itemMenu(it); menu != nil {
		b.ContextMenu(menu)
	}
	b.OnClick(func() {
		a.openItem(secs, s, i)
	})
	return b
}

// artRadius rounds the corners of a shelf's pictures, as Apple Music's.
const artRadius = 7

// hoverShade darkens a picture under the pointer, as Apple Music's do. It
// fades as the card's play button comes and goes, in step with it.
func (a *app) hoverShade(hovered ui.Reader[bool], radius float32) {
	bg := ui.AnimateColorTo(func() style.Color {
		if hovered.Get() {
			return style.RGBA(0, 0, 0, 0.18)
		}
		return style.Transparent
	}, ui.Snappy)
	ui.Box().Key("shade").Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Radius(radius), style.Background(bg.Get),
	).IgnoreInput(true)
}

// explicitMark is the E an explicit song or album has after its title.
func (a *app) explicitMark() {
	p := appPalette
	ui.Box().Style(
		style.Width(12), style.Height(12), style.Radius(2),
		style.Align(style.Center), style.Justify(style.Center),
		style.NoShrink(true), style.Background(p.muted),
	).Label(T("Explicit")).Children(func() {
		ui.Text("E").Style(style.FontSize(8.5), style.FontWeight(700), style.TextColor(p.bg))
	})
}

// cardLines are the title and line under a card's picture.
func (a *app) cardLines(it *music.Item, center bool) {
	p := appPalette
	rowAttrs := []style.Attr{style.Gap(5), style.Align(style.Start)}
	if center {
		rowAttrs = append(rowAttrs, style.Justify(style.Center))
	}
	ui.Row().Style(rowAttrs...).Children(func() {
		tAttrs := []style.Attr{style.FontSize(12.5), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.3), style.Shrink(1), style.MinWidth(0)}
		if center {
			tAttrs = append(tAttrs, style.TextAlign(style.Center), style.MaxLines(1))
		}
		ui.Text(it.Title).Style(tAttrs...)
		if it.Explicit {
			ui.Box().Style(style.Margin(2, 0, 0, 0)).Children(func() { a.explicitMark() })
		}
	})
	if it.Subtitle != "" {
		subAttrs := []style.Attr{style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)}
		if center {
			subAttrs = append(subAttrs, style.TextAlign(style.Center))
		}
		ui.Text(it.Subtitle).Style(subAttrs...)
	}
}

// squareCard is a square picture over the item's title and a line under it:
// a play button shows on it under the pointer, for what plays.
func (a *app) squareCard(secs []music.Section, s, i int, w float32) ui.Element {
	it := &secs[s].Items[i]
	hovered := ui.NewSignal(false)
	b := a.itemButton(secs, s, i).Style(style.Width(w), style.NoShrink(true), style.Gap(7)).OnHover(hovered.Set)
	b.Children(func() {
		ui.Box().Style(style.Width(w), style.Height(w), style.Radius(artRadius), style.BorderWidth(0.5), style.BorderColor(appPalette.hairline)).Children(func() {
			a.itemPicture(it, false, 400, artRadius)
			a.hoverShade(hovered, artRadius)
			if play := a.playItem(it); play != nil {
				a.coverPlayButton(hovered, play)
			}
		})
		ui.Column().Style(style.Gap(1)).Children(func() { a.cardLines(it, false) })
	})
	return b
}

// circleCard is an artist's round picture over their name.
func (a *app) circleCard(secs []music.Section, s, i int, w float32) ui.Element {
	it := &secs[s].Items[i]
	hovered := ui.NewSignal(false)
	b := a.itemButton(secs, s, i).Style(style.Width(w), style.NoShrink(true), style.Gap(8)).OnHover(hovered.Set)
	b.Children(func() {
		ui.Box().Style(style.Width(w), style.Height(w), style.Radius(w/2)).Children(func() {
			a.itemPicture(it, false, 400, w/2)
			a.hoverShade(hovered, w/2)
		})
		ui.Column().Style(style.Gap(1)).Children(func() { a.cardLines(it, true) })
	})
	return b
}

// brickCard is a picture wider than tall: a video's, its title under it, or
// a category's, its title over it.
func (a *app) brickCard(secs []music.Section, s, i int, w float32) ui.Element {
	it := &secs[s].Items[i]
	over := it.Kind == music.ItemLink
	h := w * 9 / 16
	hovered := ui.NewSignal(false)
	b := a.itemButton(secs, s, i).Style(style.Width(w), style.NoShrink(true), style.Gap(7)).OnHover(hovered.Set)
	b.Children(func() {
		ui.Box().Style(style.Width(w), style.Height(h), style.Radius(artRadius)).Children(func() {
			a.itemPicture(it, true, 600, artRadius)
			if over {
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(h*0.5), style.Radius(artRadius), ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{Color: style.RGBA(0, 0, 0, 0), At: 0},
					{Color: style.RGBA(0, 0, 0, 0.45), At: 1},
				}}))
				ui.Text(it.Title).Style(style.Position(style.Absolute), style.Left(12), style.Right(12), style.Bottom(10), style.FontSize(14), style.FontWeight(600), style.TextColor(white), style.SingleLine(true))
			}
			a.hoverShade(hovered, artRadius)
		})
		if !over {
			ui.Column().Style(style.Gap(1)).Children(func() { a.cardLines(it, false) })
		}
	})
	return b
}

// heroClear is how far what a hero says keeps from its picture.
const heroClear = 12

// heroHead is the height of what the heroes of a section say over their
// pictures: that of the one that says most, for the pictures to stand in a
// row, and heroClear under it. Its lines are measured, as fonts differ in
// how tall theirs are: a head as high as three lines of Latin text ran the
// last line of a Chinese one down to the picture on Linux.
func heroHead(sec *music.Section) float32 {
	line := func(text string, size float32, weight int) float32 {
		if text == "" {
			return 0
		}
		var attrs []style.Attr
		attrs = append(attrs, style.FontSize(size))
		if weight != 0 {
			attrs = append(attrs, style.FontWeight(style.Weight(weight)))
		}
		return ui.ShapeText(text, style.Of(attrs...), 0).Height
	}
	var most float32
	for i := range sec.Items {
		it := &sec.Items[i]
		h := line(it.Title, 15, 0) + line(it.Subtitle, 15, 0)
		if it.Badge != "" {
			h += line(it.Badge, 10.5, 600) + heroBadgeGap
		}
		most = max(most, h)
	}
	return most + heroClear
}

// heroBadgeGap is the gap under a hero's badge.
const heroBadgeGap = 3

// heroCard is a picture that leads a page: over it, a badge, its title and a
// line, and on it, what the editors say of it.
func (a *app) heroCard(secs []music.Section, s, i int, w float32) ui.Element {
	p := appPalette
	it := &secs[s].Items[i]
	h := w * 9 / 16
	hovered := ui.NewSignal(false)
	b := a.itemButton(secs, s, i).Style(style.Width(w), style.NoShrink(true)).OnHover(hovered.Set)
	b.Children(func() {
		ui.Column().Style(style.Height(heroHead(&secs[s])), style.Justify(style.End), style.Padding(0, 0, heroClear, 0)).Children(func() {
			if it.Badge != "" {
				ui.Text(it.Badge).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true), style.Margin(0, 0, heroBadgeGap, 0))
			}
			ui.Text(it.Title).Style(style.FontSize(15), style.SingleLine(true))
			if it.Subtitle != "" {
				ui.Text(it.Subtitle).Style(style.FontSize(15), style.TextColor(p.muted), style.SingleLine(true))
			}
		})
		ui.Box().Style(style.Width(w), style.Height(h), style.Radius(artRadius+1), style.BorderWidth(0.5), style.BorderColor(p.hairline)).Children(func() {
			a.itemPicture(it, true, 600, artRadius+1)
			if it.Note != "" {
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(h*0.4), style.Radius(artRadius+1), ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{Color: style.RGBA(0, 0, 0, 0), At: 0},
					{Color: style.RGBA(0, 0, 0, 0.5), At: 1},
				}}))
				ui.Text(it.Note).Style(style.Position(style.Absolute), style.Left(14), style.Right(14), style.Bottom(12), style.FontSize(12), style.TextColor(white), style.MaxLines(2), style.LineHeight(1.35))
			}
			a.hoverShade(hovered, artRadius+1)
			if play := a.playItem(it); play != nil {
				a.coverPlayButton(hovered, play)
			}
		})
	})
	return b
}

// portraitRadius rounds the corners of a portrait card, as Apple Music's.
const portraitRadius = 8

// portraitInk is the color of the words over a portrait card's foot, in
// the picture's own for them if it gives one that can be read on ground,
// else white or black by how dark ground is.
func portraitInk(it *music.Item, ground style.Color) style.Color {
	read := func(ink style.Color) float64 {
		a, b := luminance(ink)+0.05, luminance(ground)+0.05
		return max(a, b) / min(a, b)
	}
	if ink, ok := hexColorOK(it.Colors.Text1); ok && read(ink) >= 4.5 {
		return ink
	}
	if dark := style.RGB(18, 18, 20); read(dark) > read(white) {
		return dark
	}
	return white
}

// portraitCard is a card of Home's picks, three to four. Its picture is a
// tall one that fills it, which has its own title, moving where it has a
// video, the words and their scrim over it still; or, without one, the
// cover over the card's own ground, the cover's color, that it fades into.
// The words stand on its foot: why it is there, then who's on it, or else
// its title and a line.
func (a *app) portraitCard(secs []music.Section, s, i int, w float32) ui.Element {
	c := ui.Current()
	it := &secs[s].Items[i]
	h := w * 4 / 3
	hovered := ui.NewSignal(false)
	b := a.itemButton(secs, s, i).Style(style.Width(w), style.NoShrink(true)).OnHover(hovered.Set)
	tall := it.TallURL != ""
	says := it.Badge != "" || it.Artists != "" || !tall
	groundFn := func() style.Color {
		return itemColor(it, paletteFor(c.Theme()).blank)
	}
	inkFn := func() style.Color {
		if tall {
			return white
		}
		return portraitInk(it, groundFn())
	}
	b.Children(func() {
		box := ui.Box().Style(style.Width(w), style.Height(h), style.Radius(portraitRadius), style.BorderWidth(0.5), style.BorderColor(appPalette.hairline))
		box.Children(func() {
			if !tall {
				// The ground is only the cover's lower part, that it
				// doesn't ring the cover's rounded corners.
				ui.Box().Key("ground").Style(
					style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Top(w*0.5),
					style.Radius(portraitRadius), style.Background(groundFn),
				)
			}
			if tall {
				a.pictureAt(it, music.Wide(it.TallURL, 900, 1200), 900, portraitRadius)
				a.motionOver(box, movingVideo(it.TallVideoURL), w, h, motionCard, portraitRadius)
				if says {
					// A scrim for the words, as the picture may be light
					// at its foot.
					ui.Box().Key("scrim").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(h*0.45), style.Radius(portraitRadius), ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
						{Color: style.RGBA(0, 0, 0, 0), At: 0},
						{Color: style.RGBA(0, 0, 0, 0.6), At: 1},
					}}))
				}
			} else {
				ui.Box().Key("cover").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(w)).Children(func() {
					a.itemPicture(it, false, 600, portraitRadius)
				})
				// The cover's foot melts into the ground it stands on, the
				// last of it past the cover's own edge.
				ui.Box().Key("melt").Style(
					style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(w*0.6), style.Height(w*0.4+1),
					style.Dynamic(func() style.Attr {
						g := groundFn()
						return ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
							{Color: g.Alpha(0), At: 0},
							{Color: g, At: 1},
						}})
					}),
				)
			}
			if says {
				ui.Column().Key("words").Style(style.Position(style.Absolute), style.Left(14), style.Right(14), style.Bottom(14), style.Gap(2)).Children(func() {
					if it.Badge != "" {
						ui.Text(it.Badge).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(func() style.Color { return inkFn().Alpha(0.7) }), style.SingleLine(true))
					}
					switch {
					case it.Artists != "":
						ui.Text(it.Artists).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(inkFn), style.MaxLines(3), style.LineHeight(1.3))
					case !tall:
						ui.Text(it.Title).Style(style.FontSize(14), style.FontWeight(700), style.TextColor(inkFn), style.MaxLines(2), style.LineHeight(1.25))
						if it.Subtitle != "" {
							ui.Text(it.Subtitle).Style(style.FontSize(12), style.TextColor(func() style.Color { return inkFn().Alpha(0.7) }), style.SingleLine(true))
						}
					}
				})
			}
			a.hoverShade(hovered, portraitRadius)
			if play := a.playItem(it); play != nil {
				a.coverPlayButton(hovered, play)
			}
		})
	})
	return b
}

// liveCard is a station on the air: its wide picture, under it the station,
// and what's on and when.
func (a *app) liveCard(secs []music.Section, s, i int, w float32) ui.Element {
	p := appPalette
	it := &secs[s].Items[i]
	h := w * 9 / 16
	hovered := ui.NewSignal(false)
	b := a.itemButton(secs, s, i).Style(style.Width(w), style.NoShrink(true), style.Gap(8)).OnHover(hovered.Set)
	b.Children(func() {
		ui.Box().Style(style.Width(w), style.Height(h), style.Radius(artRadius+1)).Children(func() {
			a.itemPicture(it, true, 600, artRadius+1)
			a.hoverShade(hovered, artRadius+1)
			if play := a.playItem(it); play != nil {
				a.coverPlayButton(hovered, play)
			}
		})
		ui.Column().Style(style.Gap(1)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if it.Badge != "" {
					ui.Text(it.Badge).Style(style.FontSize(10.5), style.FontWeight(700), style.TextColor(p.accent), style.SingleLine(true))
				}
				ui.Text(it.Title).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
			if it.Subtitle != "" {
				ui.Text(it.Subtitle).Style(style.FontSize(12), style.TextColor(p.muted), style.MaxLines(2), style.LineHeight(1.3))
			}
			if it.Note != "" {
				ui.Text(it.Note).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			}
		})
	})
	return b
}

// The rows of songs.

// tracksRows is how many songs a column of a tracks shelf has: three on an
// artist's page, as Top Songs has them in Music on the Mac, four elsewhere.
func (a *app) tracksRows() int {
	if a.route.Peek().page == pageArtist {
		return 3
	}
	return 4
}

// tracksPeek is how much of the next column of an artist's Top Songs shows.
const tracksPeek = 36

// trackCellHeight is the height of a song in a tracks shelf.
const trackCellHeight = 52

// trackCell is a song of a tracks shelf: its cover, title and artists, and
// its menu at the end. A click plays its section from it.
func (a *app) trackCell(secs []music.Section, s, i int) ui.Element {
	p := appPalette
	it := &secs[s].Items[i]
	t := a.sectionTracks(secs, s)
	var tr *music.Track
	if at := t.at[i]; at >= 0 {
		tr = &t.tracks[at]
	}
	hovered := ui.NewSignal(false)
	playing := func() bool {
		a.playRev.Get()
		return tr != nil && sameTrack(a.pl.Current(), tr)
	}
	b := a.itemButton(secs, s, i).Style(
		style.Direction(style.Horizontal), style.Height(trackCellHeight), style.Gap(10), style.Align(style.Center), style.Padding(0, 0, 0, 0),
	).OnHover(hovered.Set)
	b.Children(func() {
		ui.Box().Style(style.Width(40), style.Height(40), style.Radius(4), style.NoShrink(true)).Children(func() {
			a.itemPicture(it, false, 96, 4)
			if tr != nil {
				ui.Show(hovered.Get, func() {
					ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Background(style.RGBA(0, 0, 0, 0.35))).Children(func() {
						ui.Icon(iconPlay).Style(style.Width(14), style.Height(14), style.TextColor(white))
					})
				})
			}
		})
		// The text and the menu share the line over them, as Music's rows.
		ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(trackCellHeight), style.Align(style.Center), style.BorderColor(p.hairline), style.BorderWidth(0.5, 0, 0, 0)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
					ui.Text(it.Title).Style(
						style.FontSize(13),
						style.TextColor(func() style.Color {
							if playing() {
								return p.accent
							}
							return p.text
						}),
						style.SingleLine(true), style.Shrink(1), style.MinWidth(0),
					)
					if it.Explicit {
						a.explicitMark()
					}
				})
				if it.Subtitle != "" {
					ui.Text(it.Subtitle).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
				}
			})
			if tr != nil {
				a.songMenu(tr, 15, p.muted).Key("menu")
			}
		})
	})
	return b
}

// linkColumns is how many columns a section of links takes: a line each
// would stretch a wide window's links across it.
func (m shelfMetrics) linkColumns() int {
	switch {
	case m.inner < 700:
		return 1
	case m.inner < 1100:
		return 2
	}
	return 3
}

// linkRow is a link of a section of links, a line each in its column, with
// an arrow to where it goes.
func (a *app) linkRow(secs []music.Section, s, i int) ui.Element {
	p := appPalette
	it := &secs[s].Items[i]
	b := a.itemButton(secs, s, i).Group().Style(
		style.Direction(style.Horizontal), style.Height(44), style.Align(style.Center),
		style.Gap(10), style.BorderColor(p.hairline), style.BorderWidth(0, 0, 0.5, 0),
	)
	b.Children(func() {
		ui.Text(it.Title).Style(
			style.FontSize(14), style.TextColor(p.text), style.GroupHover(style.TextColor(p.muted)),
			style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0),
		)
		if it.Subtitle != "" {
			ui.Text(it.Subtitle).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
		}
		icon := iconForward
		if it.Page == "" && it.URL != "" {
			icon = iconExternal
		}
		ui.Icon(icon).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
	})
	return b
}

// featured is one item shown large: its picture, and beside it what it is,
// its title and what the editors say of it, as an artist's latest release.
func (a *app) featured(secs []music.Section, s int, top float32) {
	p := appPalette
	it := &secs[s].Items[0]
	hovered := ui.NewSignal(false)
	b := a.itemButton(secs, s, 0).Style(
		style.Direction(style.Horizontal), style.Gap(18), style.Align(style.Center), style.Margin(top, 12, 0, 12),
	).OnHover(hovered.Set)
	b.Children(func() {
		ui.Box().Style(style.Width(180), style.Height(180), style.Radius(artRadius), style.NoShrink(true), style.BorderWidth(0.5), style.BorderColor(p.hairline)).Children(func() {
			a.itemPicture(it, false, 400, artRadius)
			a.hoverShade(hovered, artRadius)
			if play := a.playItem(it); play != nil {
				a.coverPlayButton(hovered, play)
			}
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			if it.Badge != "" {
				ui.Text(it.Badge).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true))
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(it.Title).Style(style.FontSize(17), style.FontWeight(600), style.MaxLines(2), style.LineHeight(1.25), style.Shrink(1), style.MinWidth(0))
				if it.Explicit {
					a.explicitMark()
				}
			})
			if it.Subtitle != "" {
				ui.Text(it.Subtitle).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
			}
			if it.Note != "" {
				ui.Text(it.Note).Style(style.FontSize(12.5), style.TextColor(p.muted), style.MaxLines(3), style.LineHeight(1.4), style.Margin(4, 0, 0, 0))
			}
		})
	})
}

// shelfText is a section's words, its Subtitle, as paragraphs.
func (a *app) shelfText(sec *music.Section, top float32) {
	p := appPalette
	ui.Column().Style(style.Margin(top, 12, 0, 12), style.Gap(10), style.MaxWidth(760)).Children(func() {
		i := 0
		for para := range strings.SplitSeq(sec.Subtitle, "\n") {
			if para = strings.TrimSpace(para); para != "" {
				ui.Text(para).Key(i).Style(style.FontSize(13.5), style.LineHeight(1.5), style.TextColor(p.muted))
				i++
			}
		}
	})
}
