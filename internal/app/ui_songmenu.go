package app

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// copyText puts text on the clipboard; tests replace it.
var copyText = func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) }

// playRow plays tracks from the i-th, a row of them clicked; or says why it
// can't, for a song greyed out, as one the catalog no longer has in the
// listener's country.
func (a *app) playRow(tracks []music.Track, i int) {
	if tracks[i].Unavailable {
		a.showToast(T("This song isn't available in your country or region"))
		return
	}
	a.playTrackOrVideo(tracks, i, a.pageOrigin())
}

// songMenu is three dots that open the menu of tr.
func (a *app) songMenu(tr *music.Track, size float32, color s.Color) ui.Element {
	return a.songMenuIn(tr, "", size, color)
}

// songMenuAs is songMenu as look draws its buttons.
func (a *app) songMenuAs(tr *music.Track, size float32, color s.Color, look buttonLook) ui.Element {
	b := look.icon(iconMore, size, color, T("More"))
	b.Menu(a.songItems(tr, ""))
	return b
}

// songMenuIn is songMenu for a song listed in playlist pid, whose menu can
// take it out of there, as its row's right click does.
func (a *app) songMenuIn(tr *music.Track, pid string, size float32, color s.Color) ui.Element {
	b := iconButton(iconMore, size, color, T("More"))
	b.Menu(a.songItems(tr, pid))
	return b
}

// songItems builds the menu of what can be done with tr, behind its dots or
// a right click on its row, in the order of Apple Music's: adding it to the
// library or a playlist, or taking it out of pid, the playlist it is listed
// in, if set; playing it next or last; sharing it; making it a favorite; and
// going to its album's or artists' pages. What its source can't do isn't
// offered.
//
// The menu is built as it opens, at once, so whether tr is in the library
// is asked about already as its row, card or dots show. Not known yet, it
// offers to add it, which does no harm if it was.
func (a *app) songItems(tr *music.Track, pid string) func(m *ui.Menu) {
	a.wantInLibrary(tr)
	return func(m *ui.Menu) {
		lib := a.library
		kind := trackKind(tr)
		group := false
		if lib.canKeep(tr) {
			// What's pinned is in the library, whatever's known of it else.
			if in, _ := a.songInLibrary(tr); in || lib.pinnedAt(kind, tr.ID) >= 0 {
				m.Item(T("Delete From Library")).OnClick(func() {
					a.setInLibrary(kind, tr.ID, false)
				})
				a.pinItem(m, kind, tr.ID)
			} else {
				m.Item(T("Add to Library")).OnClick(func() {
					a.setInLibrary(kind, tr.ID, true)
				})
			}
			group = true
		}
		if a.playlistItems(m, tr, pid) {
			group = true
		}
		if group {
			m.Separator()
		}
		if !tr.Unavailable {
			m.Item(T("Play Next")).OnClick(func() {
				a.enqueue([]music.Track{*tr}, true, tr.Name, music.Origin{})
			})
			m.Item(T("Play Last")).OnClick(func() {
				a.enqueue([]music.Track{*tr}, false, tr.Name, music.Origin{})
			})
			m.Separator()
		}
		m.Submenu(T("Share"), func(m *ui.Menu) {
			if tr.URL != "" {
				m.Item(T("Copy Link")).OnClick(func() {
					a.share(tr.URL)
				})
			}
			m.Item(T("Copy Title")).OnClick(func() {
				copyText(tr.Name)
			})
			if names := tr.ArtistNames(); names != "" {
				m.Item(T("Copy Title and Artists")).OnClick(func() {
					copyText(tr.Name + " - " + names)
				})
			}
		})
		m.Separator()
		if a.isLiked(tr) {
			m.Item(T("Undo Favorite")).OnClick(func() {
				a.toggleLike(tr)
			})
		} else {
			m.Item(T("Favorite")).OnClick(func() {
				a.toggleLike(tr)
			})
		}
		// Its album's and artists' pages, those the source has.
		linked := tr.Album.ID != ""
		for _, ar := range tr.Artists {
			linked = linked || ar.ID != ""
		}
		if !linked {
			return
		}
		m.Separator()
		if tr.Album.ID != "" {
			m.Item(T("Show Album")).OnClick(func() {
				a.openPage(route{page: pageAlbum, id: tr.Album.ID})
			})
		}
		for _, ar := range tr.Artists {
			ar := ar
			if ar.ID != "" {
				m.Item(Tf("Go to Artist: %s", ar.Name)).OnClick(func() {
					a.openArtist(ar.ID)
				})
			}
		}
	}
}
