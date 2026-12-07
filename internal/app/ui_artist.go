package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// artistLinks shows a track's artists as its credits read, each a link to
// their page in color, brightening to hover under the pointer, and then,
// with album, a link to its album. An artist credited by name alone is
// plain text.
func (a *app) artistLinks(tr *music.Track, color, hover style.Color, album ...bool) ui.Element {
	return ui.RichText(func() {
		for i, ar := range tr.Artists {
			if i > 0 {
				ui.Text(", ")
			}
			if ar.ID != "" {
				a.link(ar.Name, color, hover, route{page: pageArtist, id: ar.ID}).Key(ar.ID)
			} else {
				ui.Text(ar.Name)
			}
		}
		if len(album) > 0 && album[0] && tr.Album.Name != "" {
			if len(tr.Artists) > 0 {
				ui.Text(" — ")
			}
			if tr.Album.ID != "" {
				a.link(tr.Album.Name, color, hover, route{page: pageAlbum, id: tr.Album.ID}).Key(tr.Album.ID)
			} else {
				ui.Text(tr.Album.Name)
			}
		}
	}).Style(style.TextColor(color))
}

// link is text in a RichText that opens a page.
func (a *app) link(text string, color, hover style.Color, r route) ui.Element {
	return ui.Link(text, "").Style(
		style.TextColor(color),
		style.Hover(style.TextColor(hover)),
	).OnClick(func() { a.openPage(r) })
}

// openPage opens a page in the main window, from wherever a link to it
// shows: over Now Playing, which closes, or the notch.
func (a *app) openPage(r route) {
	a.open(r)
	a.showMain()
	a.redraw()
}

// openArtist opens an artist's page in the main window.
func (a *app) openArtist(id string) { a.openPage(route{page: pageArtist, id: id}) }

// artistData is what the app has of an artist: who they are, with their songs
// and albums, and their page's sections.
type artistData struct {
	page    *music.ArtistPage
	loading bool
	err     string
	tab     *ui.Signal[int] // what a page without sections lists: artistSongs or artistAlbums
	// secs are the page's sections, their biography not among them.
	secs []music.Section
}

func (d *artistData) tabSig() *ui.Signal[int] {
	if d.tab == nil {
		d.tab = ui.NewSignal(artistSongs)
	}
	return d.tab
}

// What an artist's page without sections lists.
const (
	artistSongs = iota
	artistAlbums
)

func (a *app) loadArtist(id string) {
	lib := a.library
	d := lib.artists[id]
	if d == nil {
		d = &artistData{}
		lib.artists[id] = d
	}
	if d.page != nil || d.loading {
		return
	}
	d.loading, d.err = true, ""
	a.bumpDetail()
	go func() {
		ar, err := answered(lib.src.Artist(id))
		a.post(func() {
			d.loading = false
			if err != nil {
				d.err = a.problem(err, T("Couldn't load this artist"))
				a.bumpDetail()
				return
			}
			d.page, d.secs = ar, artistSections(ar)
			a.bumpDetail()
		})
	}()
}

// artistSections are the sections of an artist's page, as the source gave
// them: their biography is behind the button by their name, as in Music on
// the Mac, not at the page's foot.
func artistSections(page *music.ArtistPage) []music.Section {
	return slices.DeleteFunc(slices.Clone(page.Sections), func(s music.Section) bool { return s.Style == music.ShelfText })
}

// artistPage shows an artist as Apple Music does: their picture and name
// over the sections of their page. A page without sections, as of an
// artist of the library, lists their songs or their albums.
func (a *app) artistPage() {
	c := ui.Current()
	id := a.route.Peek().id
	if a.artists[id] == nil {
		c.Post(func() { a.loadArtist(id) })
	}
	type artistPageKey struct {
		page    *music.ArtistPage
		secsLen int
		loading bool
		err     string
	}
	ui.DynamicOn(func() artistPageKey {
		a.detailRev.Get()
		d := a.artists[id]
		if d == nil {
			return artistPageKey{loading: true}
		}
		return artistPageKey{page: d.page, secsLen: len(d.secs), loading: d.loading, err: d.err}
	}, func(_ artistPageKey) {
		d := a.artists[id]
		if d == nil || d.page == nil {
			if d != nil && !d.loading {
				a.centered(d.err, func() { a.loadArtist(id) })
				return
			}
			// Most artists' pages are of shelves.
			s := a.pageShimmer()
			a.scrollPage(func() {
				a.artistHeaderSkeleton(s)
				a.shelfSkeleton(s)
			})
			return
		}
		if len(d.secs) == 0 {
			a.artistLists(d)
			return
		}
		secs := d.secs
		// Tinted from their photo where it heads the page; their picture
		// moving fades into the page as it is.
		tint := d.page.Artist.Colors
		if d.page.Artist.WideURL != "" {
			tint = music.Colors{}
		}
		sz := ui.Current().Size()
		type arRowKey struct {
			kind int // 0=header, 1=pair, 2=shelf
			idx  int
		}
		type arRowItem struct {
			key arRowKey
			row artistRow
			sig uint64
			w   int
		}
		var curWidth float32
		itemsFn := func() []arRowItem {
			w := sz.Get().Width
			curWidth = w
			rows := a.artistRowsFor(secs, w)
			items := make([]arRowItem, len(rows)+1)
			items[0] = arRowItem{key: arRowKey{kind: 0}}
			for i, r := range rows {
				if r.pair {
					items[i+1] = arRowItem{key: arRowKey{kind: 1}, row: r, w: int(w)}
				} else {
					items[i+1] = arRowItem{
						key: arRowKey{kind: 2, idx: i},
						row: r,
						sig: browseRowSig(secs, r.browseRow, w),
					}
				}
			}
			return items
		}
		detailListDynamic(a, itemsFn, func(it arRowItem) arRowKey { return it.key }, tint, func(it arRowItem, _, _ bool) {
			switch it.key.kind {
			case 0:
				a.artistHeader(d)
			case 1:
				a.latestAndTop(secs, curWidth)
			default:
				a.shelfRow(secs, it.row.browseRow, curWidth)
			}
		})
	})
}

// artistRow is a row of an artist's page: one of its sections', or the
// latest release beside the top songs.
type artistRow struct {
	browseRow
	pair bool
}

// pairWidth is the least width of a page that has the latest release
// beside the top songs, as Apple Music does; narrower, they go one over
// the other.
const pairWidth = 780

// artistRows lays the sections of an artist's page out in rows.
func (a *app) artistRows(secs []music.Section) []artistRow {
	return a.artistRowsFor(secs, ui.Current().Size().Get().Width)
}

func (a *app) artistRowsFor(secs []music.Section, w float32) []artistRow {
	pair := len(secs) >= 2 && secs[0].Style == music.ShelfFeatured && len(secs[0].Items) > 0 &&
		secs[1].Style == music.ShelfTracks && shelfMetricsFor(w).inner >= pairWidth
	var rows []artistRow
	if pair {
		rows = append(rows, artistRow{pair: true})
	}
	for _, r := range a.shelfLayoutFor(secs, false, w) {
		if !pair || r.section >= 2 {
			rows = append(rows, artistRow{browseRow: r})
		}
	}
	return rows
}

// latestAndTop is an artist's latest release beside their top songs, the
// release as small as leaves the songs two columns, as Apple Music has them.
func (a *app) latestAndTop(secs []music.Section, w float32) {
	m := shelfMetricsFor(w)
	left := max(270, m.inner*0.3)
	const gap = 40
	ui.Row().Style(style.Align(style.Start), style.Gap(gap)).Children(func() {
		ui.Column().Style(style.Width(left), style.NoShrink(true)).Children(func() {
			a.shelfTitle(&secs[0], true)
			a.latestCard(secs)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
			a.shelfTitle(&secs[1], true)
			a.shelf(secs, 1, shelfMetrics{inner: m.inner - left - gap}, 0)
		})
	})
}

// latestCard is an artist's latest release: its cover, and beside it when
// it came out, its title and what it holds.
func (a *app) latestCard(secs []music.Section) {
	p := appPalette
	it := &secs[0].Items[0]
	const size = 118
	hovered := ui.NewSignal(false)
	b := a.itemButton(secs, 0, 0).Style(
		style.Direction(style.Horizontal), style.Gap(14), style.Align(style.Center), style.Margin(0, 12),
	).OnHover(hovered.Set)
	b.Children(func() {
		ui.Box().Style(style.Width(size), style.Height(size), style.Radius(artRadius), style.NoShrink(true), style.BorderWidth(0.5), style.BorderColor(p.hairline)).Children(func() {
			a.itemPicture(it, false, 400, artRadius)
			a.hoverShade(hovered, artRadius)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			if it.Badge != "" {
				ui.Text(it.Badge).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true))
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(it.Title).Style(style.FontSize(13.5), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.3), style.Shrink(1), style.MinWidth(0))
				if it.Explicit {
					a.explicitMark()
				}
			})
			if it.Subtitle != "" {
				ui.Text(it.Subtitle).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
			}
			// The plus that adds it to the library, as Music on the Mac has
			// it here, then its star; neither until the library says which.
			if it.Kind == music.ItemAlbum {
				ui.Show(func() bool {
					a.accountRev.Get()
					a.inLibRev.Get()
					if a.library.signedOut() {
						return false
					}
					_, known := a.albumInLibrary(it.ID)
					return known
				}, func() {
					fav := it.Album != nil && it.Album.Favorite
					ui.Box().Style(style.Margin(8, 0, 0, 0)).Children(func() {
						a.libraryButton(music.ItemAlbum, it.ID, func() bool { in, _ := a.albumInLibrary(it.ID); return in }, fav, true)
					})
				})
			}
		})
	})
}

// The head of an artist's page, as Music on the Mac has it. Where Apple
// made their picture moving, it plays across the page from its top edge,
// sixteen to nine, fading into the page, their name and the buttons in the
// middle over its foot. Others have their round photo over their name, on
// the page tinted from the photo (detailList), though Apple has banners of
// many of them.
const (
	// artistHeadMax is how much of the window's height the moving head
	// takes at most, so a wide window still shows the page under it.
	artistHeadMax = 0.75
	// artistPlaySize and artistButtonSize are the round buttons under their
	// name: the one that plays, and those beside it.
	artistPlaySize   = 72
	artistButtonSize = 46
)

var (
	artistBtnFill       = style.LightDark(lightPalette.text.Alpha(0.08), style.RGBA(255, 255, 255, 0.14))
	artistBtnFillHover  = style.LightDark(lightPalette.text.Alpha(0.08).Mix(white, 0.12), style.RGBA(255, 255, 255, 0.14).Mix(white, 0.12))
	artistBtnInk        = style.LightDark(lightPalette.text, white)
	artistPlayFill      = style.LightDark(lightPalette.text, white)
	artistPlayFillHover = style.LightDark(lightPalette.text.Mix(lightPalette.bg, 0.08), white.Mix(style.RGB(0, 0, 0), 0.08))
	artistPlayInk       = style.LightDark(lightPalette.bg, style.RGB(0, 0, 0))
)

// artistHeader heads an artist's page: their picture moving across it with
// their name over its foot, or their round photo over their name; and under
// the name, the buttons that show their biography, play their top songs and
// make them a favorite.
func (a *app) artistHeader(d *artistData) {
	c := ui.Current()
	p := appPalette
	ar := &d.page.Artist
	if ar.WideURL == "" {
		ui.Column().Style(style.Align(style.Center), style.Margin(32, 12, 28, 12)).Children(func() {
			ui.Box().Style(
				style.Width(artistPhotoSize), style.Height(artistPhotoSize),
				style.Radius(artistPhotoSize/2),
				style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade}),
			).ContextMenu(a.artistItems(*ar)).Children(func() {
				a.coverFillWith(ar.ImageURL, moving{}, 600, artistPhotoSize/2, iconUser)
			})
			ui.Text(ar.Name).Style(style.FontSize(40), style.FontWeight(800), style.LetterSpacing(-0.8), style.MaxLines(2), style.TextAlign(style.Center), style.Margin(26, 0, 0, 0))
			ui.Row().Style(style.Gap(24), style.Align(style.Center), style.Margin(20, 0, 0, 0)).Children(func() { a.artistButtons(d, false) })
		})
		return
	}
	// Across the page from edge to edge, from under the bar at its top.
	sz := c.Size()
	headHeight := func() float32 {
		s := sz.Get()
		w := s.Width - sidebarWidth
		return min(w*9/16, s.Height*artistHeadMax)
	}
	w0 := sz.Peek().Width - sidebarWidth
	h0 := min(w0*9/16, sz.Peek().Height*artistHeadMax)
	head := ui.Box().Style(
		style.Height(headHeight),
		style.Dynamic(func() style.Attr {
			a.playRev.Get()
			top, _ := a.insets()
			return style.Margin(-(top + pageGap), 12-pagePad, 6, 12-pagePad)
		}),
		style.Background(hexColor(ar.Colors.BG, p.hover)),
	).ContextMenu(a.artistItems(*ar))
	head.Children(func() {
		// The video's first frame until it plays: cut as it is.
		wideKey := sized(music.Wide(ar.WideURL, wideArt, wideArt*9/16), wideArt)
		if wideKey != "" {
			sig := a.art.signal(wideKey)
			getBmp := func() *ui.Bitmap {
				if sig != nil {
					sig.Get()
				}
				return bitmap(a.art.get(wideKey, false))
			}
			in := artIn(getBmp)
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).Children(func() {
				ui.Show(func() bool { return getBmp() != nil }, func() {
					ui.Image(func() ui.ImageSource { return getBmp() }).Fit(ui.Cover).ObjectPosition(0.5, 0.4).Style(
						style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
						ui.LiveOpacity(in),
					)
				})
			})
		}
		a.motionOver(head, movingVideo(ar.VideoURL), w0, h0, artistMotion(), 0, 0.5, 0.4)
		// Darker toward its foot, where their name is, and then the page.
		ui.Box().Style(
			style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0),
			style.Height(func() float32 { return headHeight() * 0.6 }),
			ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: style.RGBA(0, 0, 0, 0), At: 0},
				{Color: style.RGBA(0, 0, 0, 0.35), At: 0.55},
				{Color: p.bg, At: 1},
			}}),
		)
		ui.Column().Style(style.Position(style.Absolute), style.Left(pagePad), style.Right(pagePad), style.Bottom(54), style.Align(style.Center)).Children(func() {
			ui.Text(ar.Name).Style(style.FontSize(40), style.FontWeight(800), style.LetterSpacing(-0.8), style.TextColor(white), style.SingleLine(true), ui.TextShadow(0, 1, 12, style.RGBA(0, 0, 0, 0.35)))
			ui.Row().Style(style.Gap(24), style.Align(style.Center), style.Margin(18, 0, 0, 0)).Children(func() { a.artistButtons(d, true) })
		})
	})
}

// artistButtons show an artist's biography, play their top songs and make
// them a favorite, round and in the middle: the one that plays large and white, the others in a
// shade. Over their picture moving, they're in its colors whatever the
// appearance.
func (a *app) artistButtons(d *artistData, over bool) {
	p := appPalette
	ar := &d.page.Artist
	fill, fillHover, ink := artistBtnFill, artistBtnFillHover, artistBtnInk
	playFill, playHover, playInk := artistPlayFill, artistPlayFillHover, artistPlayInk
	if over {
		fill = style.RGBA(255, 255, 255, 0.14)
		fillHover = fill.Mix(white, 0.12)
		ink = white
		playFill = white
		playInk = style.RGB(0, 0, 0)
		playHover = playFill.Mix(playInk, 0.08)
	}
	// Their biography, born or formed, and genre, over the window; greyed
	// out for an artist Apple wrote nothing of.
	about := a.artistRound(T("About"), fill, fillHover).Key("about")
	about.Tooltip(T("About")).Children(func() {
		ui.Icon(iconInfo).Style(style.Width(20), style.Height(20), style.TextColor(ink))
	})
	if strings.TrimSpace(ar.Bio) == "" {
		about.Disabled(true).Style(style.Disabled(style.Opacity(0.4)))
	} else {
		about.OnClick(func() { a.bioOpen.Set(true) })
	}
	if songs := d.page.Tracks; len(songs) > 0 {
		b := ui.ButtonBase().Key("play").Style(
			style.Width(artistPlaySize), style.Height(artistPlaySize), style.Radius(999),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(playFill), style.Hover(style.Background(playHover)),
			style.TextColor(playInk),
			style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: -4, Color: style.RGBA(0, 0, 0, 0.3)}),
		).Label(T("Play")).FocusRing(false)
		b.Children(func() { ui.Icon(iconPlay).Style(style.Width(30), style.Height(30), style.Margin(0, 0, 0, 4)) })
		b.OnClick(func() {
			if a.pl.Shuffle() {
				a.pl.ToggleShuffle()
			}
			a.pl.PlayQueue(songs, firstPlayable(songs), artistOrigin(ar.ID))
		})
	}
	favOn := func() bool {
		a.likesRev.Get()
		return a.library.isFavorite(music.ItemArtist, ar.ID, ar.Favorite)
	}
	favLabel := func() string {
		if favOn() {
			return T("Undo Favorite")
		}
		return T("Favorite")
	}
	favBtn := ui.ButtonBase().Key("favorite").Style(
		style.Width(artistButtonSize), style.Height(artistButtonSize), style.NoShrink(true),
		style.Radius(999), style.Align(style.Center), style.Justify(style.Center),
		style.Background(fill), style.Hover(style.Background(hoverColor(fillHover))),
	).Label(favLabel).Tooltip(favLabel).FocusRing(false)
	favBtn.Children(func() {
		ui.Icon(func() *ui.SVG {
			if favOn() {
				return iconStarFill
			}
			return iconStar
		}).Style(style.Width(20), style.Height(20), style.TextColor(func() style.Color {
			if favOn() {
				return p.accent
			}
			return ink
		}))
	})
	favBtn.OnClick(func() {
		a.setFavorite(music.ItemArtist, ar.ID, !ui.Untrack(favOn))
	})
}

func hoverColor(c style.Color) style.Color { return c }

// artistRound is a round button beside the one that plays an artist's top
// songs.
func (a *app) artistRound(label string, fill, hover style.Color) ui.Element {
	return ui.ButtonBase().Style(
		style.Width(artistButtonSize), style.Height(artistButtonSize), style.NoShrink(true),
		style.Radius(999), style.Align(style.Center), style.Justify(style.Center),
		style.Background(fill), style.Hover(style.Background(hover)),
	).Label(label).FocusRing(false)
}

// artistLists is the page of an artist without sections: who they are over
// their songs or their albums. Keeping artistListsHeader in row 0 preserves
// the segmented control's sliding pill across Songs/Albums tab switches.
func (a *app) artistLists(d *artistData) {
	tabSig := d.tabSig()
	sz := ui.Current().Size()
	type alKey struct {
		kind int // 0=header, 1=track, 2=albumRow, 3=empty
		idx  int
	}
	type alItem struct {
		key   alKey
		from  int
		to    int
		cardW float32
		first bool
		last  bool
	}
	itemsFn := func() []alItem {
		tab := tabSig.Get()
		switch {
		case len(d.page.Tracks) == 0:
			tab = artistAlbums
		case len(d.page.Albums) == 0:
			tab = artistSongs
		}
		if tab == artistAlbums {
			if len(d.page.Albums) == 0 {
				return []alItem{
					{key: alKey{kind: 0}, first: true},
					{key: alKey{kind: 3}, last: true},
				}
			}
			w := sz.Get().Width
			cols := columnsFor(w, 156)
			inner := max(w-sidebarWidth-2*(pagePad-12), 1)
			cardW := max((inner-float32(cols-1)*20)/float32(cols), 1)
			nRows := (len(d.page.Albums) + cols - 1) / cols
			items := make([]alItem, 1+nRows)
			items[0] = alItem{key: alKey{kind: 0}, first: true}
			for r := range nRows {
				from := r * cols
				items[1+r] = alItem{
					key:   alKey{kind: 2, idx: r},
					from:  from,
					to:    min(from+cols, len(d.page.Albums)),
					cardW: cardW,
					last:  r == nRows-1,
				}
			}
			return items
		}
		items := make([]alItem, 1+len(d.page.Tracks))
		items[0] = alItem{key: alKey{kind: 0}, first: true, last: len(d.page.Tracks) == 0}
		for i := range d.page.Tracks {
			items[1+i] = alItem{key: alKey{kind: 1, idx: i}, last: i == len(d.page.Tracks)-1}
		}
		return items
	}
	var curCount int
	wrapped := func() []alItem {
		items := itemsFn()
		curCount = len(items)
		return items
	}
	list := ui.List(wrapped, func(it alItem) alKey { return it.key }, func(it alItem, _ ui.ListRow) {
		ui.Column().Children(func() {
			if it.first {
				a.startMark()
			}
			switch it.key.kind {
			case 0:
				a.artistListsHeader(d)
			case 1:
				a.trackRow(d.page.Tracks, it.key.idx, true, "")
			case 2:
				gapBottom := float32(28)
				if it.last {
					gapBottom = 0
				}
				ui.Row().Style(style.Gap(20), style.Align(style.Start), style.Margin(0, 0, gapBottom, 0)).Children(func() {
					for j := it.from; j < it.to; j++ {
						a.albumCardSized(&d.page.Albums[j], it.cardW).Key(d.page.Albums[j].ID)
					}
				})
			case 3:
				a.empty(glyphAlbums, T("No albums"), 280)
			}
			if it.last {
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
		tabSig.Get()
		return curCount
	})
}

// scrollPage scrolls a page of cards and rows, inset as one of tracks is:
// a tab of a page that lists tracks puts its header in the same place.
func (a *app) scrollPage(content func()) {
	scroll := ui.ScrollView().Key(a.route.Peek()).TrackScroll(a.pageScroll).Style(
		style.Grow(1),
		style.Dynamic(func() style.Attr {
			a.playRev.Get()
			top, bottom := a.insets()
			return style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)
		}),
	)
	top, bottom := a.insets()
	scroll.ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	a.watchPageEdges(a.pageScroll)
	a.pageBars(scroll, a.pageScroll, nil)
	scroll.Children(func() {
		a.startMark()
		content()
		a.endMark()
	})
}

// artistPhotoSize is the width of an artist's round photo on their page.
const artistPhotoSize = 180

// artistListsHeader heads the page of an artist without sections: their
// round photo and name over the buttons, and the switch between their songs
// and albums.
func (a *app) artistListsHeader(d *artistData) {
	p := appPalette
	songs := d.page.Tracks
	ar := &d.page.Artist
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 8, 0)).Children(func() {
		ui.Box().Style(
			style.Width(artistPhotoSize), style.Height(artistPhotoSize),
			style.Radius(artistPhotoSize/2),
			style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade}),
		).Children(func() {
			a.coverFillWith(ar.ImageURL, moving{}, 600, artistPhotoSize/2, iconUser)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			ui.Text(ar.Name).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
			var meta []string
			if len(songs) > 0 {
				meta = append(meta, songCount(len(songs)))
			}
			if n := len(d.page.Albums); n == 1 {
				meta = append(meta, T("1 album"))
			} else if n > 1 {
				meta = append(meta, Tf("%d albums", n))
			}
			ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(13), style.TextColor(p.muted))
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Margin(10, 0, 0, 0)).Children(func() {
				if len(songs) > 0 {
					a.playButtons(songs, false)
				}
				a.favoriteButton(music.ItemArtist, ar.ID, ar.Favorite, 18, p.muted).Key("favorite")
			})
		})
	})
	tabSig := d.tabSig()
	ui.Row().Style(style.Align(style.Center), style.Margin(34, 0, 14, 0)).Children(func() {
		ui.Text(func() string {
			if tabSig.Get() == artistAlbums || len(songs) == 0 {
				return T("Albums")
			}
			return T("Songs")
		}).Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3))
		ui.Spacer()
		if len(songs) > 0 && len(d.page.Albums) > 0 {
			segmented(tabSig, nil, T("Songs"), T("Albums"))
		}
	})
}

func (a *app) artistHeaderSkeleton(s shimmer) {
	ui.Column().Style(style.Align(style.Center), style.Gap(14), style.Margin(8, 12, 30, 12)).Children(func() {
		s.bone(artistPhotoSize/2).Style(style.Width(artistPhotoSize), style.Height(artistPhotoSize))
		s.text(34, 1.2).Style(style.Width(220))
		s.bone(22).Style(style.Width(44), style.Height(44))
	})
}

// The panel of an artist's biography, at most as Music on the Mac has it.
const (
	bioWidth  = 704
	bioHeight = 802
	// bioArt is how many pixels wide their photo is fetched for it.
	bioArt = 1200
)

// artistBioDialog is an artist's biography over the window, as the button
// by their name opens it in Music on the Mac: their photo across its top,
// fading into its color, their name over its foot; when they were born or
// formed, where they're from and their genre, those Apple has; and what
// Apple wrote of them, all of it, scrolling in the panel.
func (a *app) artistBioDialog() {
	c := ui.Current()
	sz := c.Size()
	currentArtist := func() *music.Artist {
		r := a.route.Get()
		a.detailRev.Get()
		if d := a.artists[r.id]; r.page == pageArtist && d != nil && d.page != nil && strings.TrimSpace(d.page.Artist.Bio) != "" {
			return &d.page.Artist
		}
		return nil
	}
	ui.Watch(currentArtist, func(ar, _ *music.Artist) {
		if ar == nil && a.bioOpen.Peek() {
			a.bioOpen.Set(false)
		}
	})
	ui.DialogBase(a.bioOpen, func(backdrop, panel ui.Element) {
		ar := ui.Untrack(currentArtist)
		if ar == nil {
			return
		}
		ground := hexColor(ar.Colors.BG, appPalette.bg)
		ink := hexColor(ar.Colors.Text1, appPalette.text)
		muted := hexColor(ar.Colors.Text2, appPalette.muted)
		bodyInk := style.LightDark(lightPalette.text.Alpha(0.9), darkPalette.text.Alpha(0.9))
		if ar.Colors.Text1 != "" {
			bodyInk = hexColor(ar.Colors.Text1, appPalette.text).Alpha(0.9)
		}
		pwFn := func() float32 { return min(bioWidth, sz.Get().Width-80) }
		phFn := func() float32 { return min(bioHeight, sz.Get().Height-80) }
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Key("artist-bio").Style(
			style.Width(pwFn), style.Height(phFn), style.Radius(18),
			style.Overflow(style.Clip), style.Background(ground),
			style.BorderWidth(1), style.BorderColor(appPalette.hairline),
			style.Shadow(style.BoxShadow{X: 0, Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.45)}),
		).Label(T("About"))
		dialogIn(backdrop, panel)
		ui.ScrollView().Key("scroll").Style(style.Grow(1)).Children(func() {
			ui.Box().Style(style.Width(pwFn), style.Height(pwFn), style.NoShrink(true)).Children(func() {
				a.coverFillWith(ar.ImageURL, moving{}, bioArt, 0, iconUser)
				ui.Box().Style(
					style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0),
					style.Height(func() float32 { return pwFn() * 0.45 }),
					style.Dynamic(func() style.Attr {
						g := hexColor(ar.Colors.BG, paletteFor(c.Theme()).bg)
						return ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
							{Color: g.Alpha(0), At: 0},
							{Color: g, At: 1},
						}})
					}),
				)
				ui.Text(ar.Name).Style(style.Position(style.Absolute), style.Left(26), style.Right(26), style.Bottom(8), style.FontSize(28), style.FontWeight(800), style.LetterSpacing(-0.5), style.TextColor(ink), style.MaxLines(2))
			})
			ui.Column().Style(style.Padding(14, 26, 30, 26), style.Gap(14)).Children(func() {
				born := T("Born")
				if ar.Group {
					born = T("Formed")
				}
				for i, f := range []struct{ label, value string }{
					{born, ar.Born},
					{T("From"), ar.Origin},
					{T("Genre"), ar.Genre},
				} {
					if f.value == "" {
						continue
					}
					ui.Column().Key(i).Style(style.Gap(3)).Children(func() {
						ui.Text(f.label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(muted))
						ui.Text(f.value).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(ink))
					})
				}
				ui.Text(T("About")).Style(style.FontSize(17), style.FontWeight(700), style.TextColor(ink), style.Margin(12, 0, 0, 0))
				i := 0
				for para := range strings.SplitSeq(strings.TrimSpace(ar.Bio), "\n") {
					if para = strings.TrimSpace(para); para != "" {
						ui.Text(para).Key(100+i).Style(style.FontSize(13.5), style.LineHeight(1.55), style.TextColor(bodyInk))
						i++
					}
				}
			})
		})
		closer := ui.ButtonBase().Key("close").Style(
			style.Position(style.Absolute), style.Top(16), style.Left(16),
			style.Width(30), style.Height(30), style.Radius(999),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(style.RGBA(0, 0, 0, 0.3)),
			style.Hover(style.Background(style.RGBA(0, 0, 0, 0.45))),
		).Label(T("Close")).FocusRing(false)
		closer.Children(func() { ui.Icon(iconX).Style(style.Width(15), style.Height(15), style.TextColor(white)) })
		closer.OnClick(func() {
			a.bioOpen.Set(false)
		})
	})
}
