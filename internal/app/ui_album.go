package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// albumData is what the app has of an album.
type albumData struct {
	album   *music.AlbumPage
	loading bool
	err     string
}

func (a *app) loadAlbum(id string) { a.fetchAlbum(id, false) }

// fetchAlbum loads an album, for its page, or quietly, for its cover's play
// button: what fails quietly is forgotten, unless the listener has the
// album's page open by then or clicked play, and is asked again as they do.
// Once it's in, it plays if its play button was clicked meanwhile (toPlay).
func (a *app) fetchAlbum(id string, quiet bool) {
	lib := a.library
	d := lib.albums[id]
	if d == nil {
		d = &albumData{}
		lib.albums[id] = d
	}
	if d.album != nil || d.loading {
		return
	}
	d.loading, d.err = true, ""
	a.bumpDetail()
	go func() {
		al, err := answered(lib.src.Album(id))
		a.post(func() {
			d.loading = false
			play := lib.toPlay == albumOrigin(id)
			if play {
				lib.toPlay = music.Origin{}
			}
			if err != nil {
				if play {
					a.actionFailed(err, T("Couldn't load this album"))
				}
				r := a.route.Peek()
				if quiet && (r.page != pageAlbum || r.id != id) {
					if lib.albums[id] == d {
						delete(lib.albums, id)
					}
					a.bumpDetail()
					return
				}
				d.err = a.problem(err, T("Couldn't load this album"))
				a.bumpDetail()
				return
			}
			d.album = al
			if play {
				a.pl.PlayQueue(al.Tracks, firstPlayable(al.Tracks), albumOrigin(id))
			}
			a.bumpDetail()
		})
	}()
}

// The rows of an album's page, after its header.
const (
	albumDisc     = iota // "Disc 2", over its songs, of an album of more than one
	albumTrack           // a song
	albumFoot            // when it came out, how long it is, and its copyright
	albumComplete        // Show Complete Album, under a library album with some of its songs
	albumShelf           // a row of its sections
)

type albumRow struct {
	kind int
	i    int // the song, the disc, or the row of the sections
}

// albumRows lays an album's page out after its header: its songs, under
// their discs' numbers if there are several, its foot, Show Complete Album
// if the library has only some of it, and its sections.
func albumRows(tracks []music.Track, complete bool, shelves int) []albumRow {
	discs := false
	for i := range tracks {
		if tracks[i].Disc > 1 {
			discs = true
		}
	}
	var rows []albumRow
	disc := 0
	for i := range tracks {
		if d := max(tracks[i].Disc, 1); discs && d != disc {
			disc = d
			rows = append(rows, albumRow{albumDisc, d})
		}
		rows = append(rows, albumRow{albumTrack, i})
	}
	rows = append(rows, albumRow{albumFoot, 0})
	if complete {
		rows = append(rows, albumRow{albumComplete, 0})
	}
	for i := range shelves {
		rows = append(rows, albumRow{albumShelf, i})
	}
	return rows
}

func (a *app) albumPage() {
	id := a.route.Peek().id
	if a.albums[id] == nil {
		ui.Current().Post(func() { a.loadAlbum(id) })
	}
	sz := ui.Current().Size()
	type albumPageKey struct {
		album   *music.AlbumPage
		tracks  int
		loading bool
		err     string
	}
	ui.DynamicOn(func() albumPageKey {
		a.detailRev.Get()
		d := a.albums[id]
		if d == nil {
			return albumPageKey{loading: true}
		}
		tracks := 0
		if d.album != nil {
			tracks = len(d.album.Tracks)
		}
		return albumPageKey{album: d.album, tracks: tracks, loading: d.loading, err: d.err}
	}, func(_ albumPageKey) {
		d := a.albums[id]
		if d == nil || d.album == nil {
			if d != nil && !d.loading {
				a.centered(d.err, func() { a.loadAlbum(id) })
				return
			}
			a.albumSkeleton(a.pageShimmer())
			return
		}
		page := d.album
		various := variousArtists(page)
		baseRows := albumRows(page.Tracks, page.Complete != "", 0)
		type alRowKey struct {
			kind int // 0=header, 1=baseRow, 2=shelf
			idx  int
		}
		type alRowItem struct {
			key alRowKey
			row albumRow
			sig uint64
		}
		var curShelves []browseRow
		var curWidth float32
		itemsFn := func() []alRowItem {
			w := sz.Get().Width
			var shelves []browseRow
			if len(page.Sections) > 0 {
				shelves = a.shelfRowsFor(page.Sections, w)
			}
			curShelves, curWidth = shelves, w
			items := make([]alRowItem, 1+len(baseRows)+len(shelves))
			items[0] = alRowItem{key: alRowKey{kind: 0}}
			for i, r := range baseRows {
				items[1+i] = alRowItem{key: alRowKey{kind: 1, idx: i}, row: r}
			}
			for i, sr := range shelves {
				items[1+len(baseRows)+i] = alRowItem{
					key: alRowKey{kind: 2, idx: i},
					row: albumRow{kind: albumShelf, i: i},
					sig: browseRowSig(page.Sections, sr, w),
				}
			}
			return items
		}
		detailListDynamic(a, itemsFn, func(it alRowItem) alRowKey { return it.key }, page.Album.Colors, func(it alRowItem, _, _ bool) {
			if it.key.kind == 0 {
				a.albumHeader(page)
				return
			}
			r := it.row
			switch r.kind {
			case albumDisc:
				ui.Text(Tf("Disc %d", r.i)).Style(s.FontSize(13), s.FontWeight(700), s.TextColor(appPalette.muted), s.Margin(18, 12, 6, 12))
			case albumTrack:
				a.albumTrackRow(page.Tracks, r.i, various)
			case albumFoot:
				a.albumFoot(page)
			case albumComplete:
				a.albumComplete(page.Complete)
			case albumShelf:
				a.sectionsRow(page.Sections, curShelves, r.i, curWidth)
			}
		})
	})
}

// variousArtists reports whether an album's songs are by others than it is,
// whose rows then say by whom.
func variousArtists(page *music.AlbumPage) bool {
	by := artistNames(page.Album.Artists)
	for i := range page.Tracks {
		if names := page.Tracks[i].ArtistNames(); names != "" && names != by {
			return true
		}
	}
	return false
}

var accentHoverColor = s.LightDark(lightPalette.accent.Mix(lightPalette.text, 0.3), darkPalette.accent.Mix(darkPalette.text, 0.3))
var hoverPressMix = s.LightDark(lightPalette.hover.Mix(lightPalette.press, 0.5), darkPalette.hover.Mix(darkPalette.press, 0.5))

func (a *app) albumHeader(page *music.AlbumPage) {
	p := appPalette
	al := &page.Album
	lines := func() {
		a.detailTitle(al.Name, al.Explicit)
		ui.RichText(func() {
			for i, ar := range al.Artists {
				if i > 0 {
					ui.Text(", ")
				}
				if ar.ID != "" {
					a.link(ar.Name, p.accent, accentHoverColor, route{page: pageArtist, id: ar.ID}).Key(ar.ID)
				} else {
					ui.Text(ar.Name)
				}
			}
		}).Style(s.FontSize(22), s.TextColor(p.accent), s.MaxLines(1))
		// Short of room, the badges go under the genre and year rather than
		// be cut short.
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.GapY(5), s.Align(s.Center), s.Margin(4, 0, 0, 0)).Children(func() {
			var meta []string
			if al.Genre != "" {
				meta = append(meta, al.Genre)
			}
			if y := year(al.Released); y != "" {
				meta = append(meta, fmt.Sprintf(TC("%s", "year"), y))
			}
			if len(meta) > 0 {
				ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(p.muted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			}
			a.traitBadges(al.Traits, p.muted)
		})
	}
	a.detailHeader(al.ImageURL, albumMoving(al), lines, al.Notes, page.Tracks, func(compact bool) {
		a.libraryButton(music.ItemAlbum, al.ID, func() bool { return a.albumKept(al, page.Tracks) }, al.Favorite, compact)
		a.moreButton(a.albumItems(*al))
	})
}

// albumTrackRow is song i of an album's page: its number, which turns to a
// play button under the pointer and dancing bars as it plays, a star if it
// is among the album's most played, its title, its artists if the album is
// of various, its length and its menu. A click plays the album from it.
func (a *app) albumTrackRow(tracks []music.Track, i int, various bool) {
	p := appPalette
	tr := &tracks[i]
	hovered := ui.NewSignal(false)
	playing := func() bool {
		a.playRev.Get()
		return sameTrack(a.pl.Current(), tr)
	}
	attrs := []s.Attr{
		s.Height(44), s.Margin(0, 12), s.Padding(0, 8, 0, 8), s.Gap(10), s.Radius(6), s.Align(s.Center),
		s.Background(s.Transparent),
		s.Hover(s.Background(p.hover)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 100 * time.Millisecond}}),
	}
	if tr.Unavailable {
		attrs = append(attrs, ui.LiveOpacity(0.42))
	}
	row := ui.ButtonBase().Key(tr.ID).Style(attrs...).
		FocusRing(false).Label(tr.Name).ContextMenu(a.songItems(tr, "")).
		OnHover(hovered.Set).
		OnClick(func() { a.playRow(tracks, i) })
	a.wantLike(tr)
	row.Children(func() {
		// The line between rows, as Music draws them, short of the ends.
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(8), s.Right(8), s.Height(0.5), s.Background(p.hairline))
		ui.Box().Style(s.Width(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if tr.Popular {
				ui.Icon(iconStarFill).Style(s.Width(9), s.Height(9), s.TextColor(p.faint)).Label(T("Popular Track"))
			}
		})
		ui.Box().Style(s.Width(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			n := tr.Number
			if n == 0 {
				n = i + 1
			}
			ui.Dynamic(func() {
				switch {
				case playing():
					a.nowPlayingBars()
				case hovered.Get() && !tr.Unavailable:
					ui.Icon(iconPlay).Style(s.Width(12), s.Height(12), s.TextColor(p.text))
				default:
					ui.Text(fmt.Sprintf("%d", n)).Style(s.FontSize(13), s.FontFeatures("tnum"), s.TextColor(p.muted))
				}
			})
		})
		ui.Row().Style(s.Grow(3), s.Basis(0), s.MinWidth(0), s.Gap(7), s.Align(s.Center)).Children(func() {
			if tr.Video {
				ui.Icon(iconVideo).Style(s.Width(15), s.Height(15), s.TextColor(p.muted), s.NoShrink(true)).Label(T("Music Video"))
			}
			ui.Text(tr.Name).Style(
				s.FontSize(13.5),
				s.TextColor(func() s.Color {
					if playing() {
						return p.accent
					}
					return p.text
				}),
				s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
			)
			if tr.Explicit {
				a.explicitMark()
			}
		})
		if various {
			a.artistLinks(tr, p.muted, p.text).Style(s.Grow(2), s.Basis(0), s.MinWidth(0), s.FontSize(13), s.SingleLine(true))
		}
		ui.Box().Style(s.Width(30), s.Height(30), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Show(func() bool {
				a.likesRev.Get()
				return a.isLiked(tr) || hovered.Get()
			}, func() {
				a.likeButton(tr, 14, p.muted).Key("like")
			})
		})
		ui.Text(clock(tr.Length())).Style(s.FontSize(13), s.FontFeatures("tnum"), s.TextColor(p.muted), s.Width(44), s.TextAlign(s.End))
		a.songMenu(tr, 15, p.muted).Key("menu").Style(s.Margin(0, -6, 0, 0))
	})
}

// albumFoot ends an album's songs: when it came out, how many there are
// and how long they play, and its copyright.
func (a *app) albumFoot(page *music.AlbumPage) {
	p := appPalette
	al := &page.Album
	ui.Column().Style(s.Margin(0, 20, 0, 20), s.Gap(3)).Children(func() {
		ui.Box().Style(s.Height(0.5), s.Margin(0, 0, 18, 0), s.Background(p.hairline))
		if al.Released != "" {
			ui.Text(released(al.Released)).Style(s.FontSize(12.5), s.TextColor(p.muted))
		}
		if len(page.Tracks) > 0 {
			ui.Text(listLength(page.Tracks)).Style(s.FontSize(12.5), s.TextColor(p.muted))
		}
		if al.Copyright != "" {
			ui.Text(al.Copyright).Style(s.FontSize(12.5), s.TextColor(p.muted))
		}
		if al.Label != "" {
			a.albumLabel(al)
		}
	})
}

// albumLabel is who released an album, under its copyright as in Music:
// a heading, and the label's name, which opens its page if it has one.
func (a *app) albumLabel(al *music.Album) {
	p := appPalette
	ui.Text(T("Record Label")).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(p.muted), s.Margin(14, 0, 0, 0))
	if al.LabelPage == "" {
		ui.Text(al.Label).Style(s.FontSize(12.5), s.TextColor(p.text))
		return
	}
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("label").Style(s.AlignSelf(s.Start), s.Gap(2), s.Align(s.Center)).
		FocusRing(false).Label(al.Label).
		OnHover(hovered.Set).
		OnClick(func() { a.open(route{page: pageBrowse, id: al.LabelPage}) })
	col := func() s.Color {
		if hovered.Get() {
			return accentHoverColor
		}
		return p.accent
	}
	b.Children(func() {
		ui.Text(al.Label).Style(s.FontSize(12.5), s.TextColor(col))
		ui.Icon(iconForward).Style(s.Width(11), s.Height(11), s.TextColor(col))
	})
}

// albumComplete is the bar under an album of the listener's library that
// has only some of its songs, which opens the whole album, as Music's does.
func (a *app) albumComplete(id string) {
	p := appPalette
	label := T("Show Complete Album")
	bar := ui.ButtonBase().Key("complete").Style(
		s.Height(44), s.Margin(22, 12, 0, 12), s.Padding(0, 16, 0, 16), s.Radius(10),
		s.Align(s.Center), s.Justify(s.Start),
		s.Background(p.hover),
		s.Hover(s.Background(hoverPressMix)),
		s.Pressed(s.Background(p.press)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 100 * time.Millisecond}}),
	).FocusRing(false).Label(label).OnClick(func() {
		a.open(route{page: pageAlbum, id: id})
	})
	bar.Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.accent))
	})
}

// albumGrid shows albums as cards, each opening its page.
func (a *app) albumGrid(albums []music.Album) {
	sz := ui.Current().Size()
	ui.Box().Style(
		s.Columns(func() s.TrackList {
			return s.Repeat(columnsFor(sz.Get().Width, 156), s.Fr(1))
		}),
		s.GapX(20), s.GapY(28),
	).Children(func() {
		for i := range albums {
			a.albumCard(&albums[i]).Key(albums[i].ID)
		}
	})
}

// artistNames joins the names of an album's artists.
func artistNames(artists []music.Artist) string {
	names := make([]string, len(artists))
	for i, ar := range artists {
		names[i] = ar.Name
	}
	return strings.Join(names, ", ")
}

// albumCard is an album's cover, lifting under the pointer, over its name
// and the year it came out.
func (a *app) albumCard(al *music.Album) ui.Element {
	return a.albumCardSized(al, 0)
}

// albumCardSized renders an albumCard with an explicit square cover width when
// w > 0 so virtualized ui.List rows compute exact row heights without relying
// on CSS grid aspect-ratio sizing.
func (a *app) albumCardSized(al *music.Album, w float32) ui.Element {
	p := appPalette
	hovered := ui.NewSignal(false)
	cardStyle := []s.Attr{s.Direction(s.Vertical), s.Gap(10), s.Align(s.Stretch)}
	if w > 0 {
		cardStyle = append(cardStyle, s.Width(w), s.NoShrink(true))
	}
	card := ui.ButtonBase().Style(cardStyle...).
		FocusRing(false).Label(al.Name).
		ContextMenu(a.albumItems(*al)).
		OnHover(hovered.Set).
		OnClick(func() { a.open(route{page: pageAlbum, id: al.ID}) })
	card.Children(func() {
		artSize := s.AspectRatio(1)
		if w > 0 {
			artSize = s.Of(s.Width(w), s.Height(w))
		}
		art := ui.Box().Style(
			artSize, s.Radius(10),
			s.Shadow(func() s.BoxShadow {
				if hovered.Get() {
					return s.BoxShadow{Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}
				}
				return s.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}
			}),
			s.Pose(func() s.Transform {
				if hovered.Get() {
					return s.Transform{Y: -3}
				}
				return s.Transform{}
			}),
			ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}),
		)
		art.Children(func() { a.coverFill(al.ImageURL, albumMoving(al), 400, 10) })
		ui.Text(al.Name).Style(s.FontSize(13), s.FontWeight(500), s.MaxLines(2), s.LineHeight(1.35))
		var meta []string
		if a.route.Peek().page != pageArtist && len(al.Artists) > 0 {
			meta = append(meta, artistNames(al.Artists))
		}
		if len(al.Released) >= 4 {
			meta = append(meta, al.Released[:4])
		}
		ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Margin(-6, 0, 0, 0))
	})
	return card
}
