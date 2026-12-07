package app

import (
	"log"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// The listener's own playlists: making them, renaming them, deleting them,
// and adding songs to them, taking songs out or moving them; and saving
// others'. What a source can't do isn't offered.

// nameDialog asks for a playlist's name: a new one's, or one's new name.
type nameDialog struct {
	open   *ui.Signal[bool]
	name   *ui.Signal[string]
	rename string       // the playlist renamed, or "" to make one
	add    *music.Track // the song to add to the playlist made, if any
	busy   bool         // the source is making the playlist
}

// deleteDialog asks whether to delete one of the listener's playlists.
type deleteDialog struct {
	open *ui.Signal[bool]
	id   string
	name string
}

// editable returns the listener's playlist id if they may edit its songs
// and name, or nil: not one the source keeps itself.
func (a *app) editable(id string) *music.Playlist {
	for i := range a.mine {
		if a.mine[i].ID == id && !a.mine[i].Fixed {
			return &a.mine[i]
		}
	}
	return nil
}

// ownList reports whether playlist id is one of the listener's, as the
// sidebar lists them: one the source keeps for them too.
func (a *app) ownList(id string) bool {
	return slices.ContainsFunc(a.mine, func(m music.Playlist) bool { return m.ID == id })
}

// isSaved reports whether the listener saved playlist pl, as its page or
// the sidebar says, or as they since added it to their library or deleted
// it from there (setInLibrary). Both library and catalog IDs are checked.
func (a *app) isSaved(pl *music.Playlist) bool {
	lib := a.library
	if on, ok := lib.kept[itemKey(music.ItemPlaylist, pl.ID)]; ok {
		return on
	}
	if pl.CatalogID != "" {
		if on, ok := lib.kept[itemKey(music.ItemPlaylist, pl.CatalogID)]; ok {
			return on
		}
	}
	was := pl.Saved || slices.ContainsFunc(a.saved, func(s music.Playlist) bool {
		return s.ID == pl.ID ||
			(s.CatalogID != "" && s.CatalogID == pl.ID) ||
			(pl.CatalogID != "" && (s.ID == pl.CatalogID || s.CatalogID == pl.CatalogID))
	})
	return was
}

// loadMine loads the playlists the listener made and saved, once someone
// is signed in: signed out, there are none to ask for, and asking would only
// be told to sign in, which the listener didn't ask to.
func (a *app) loadMine() {
	lib := a.library
	if lib.account == nil {
		return
	}
	lib.mineAt = time.Now()
	lib.mineGen++
	gen := lib.mineGen
	a.loadPins()
	go func() {
		lists, err := lib.src.Playlists()
		a.post(func() {
			if lib.mineGen != gen {
				return
			}
			if err != nil {
				a.problem(err, T("Couldn't load your playlists"))
				return
			}
			lib.mine, lib.saved = nil, nil
			// The list is the source's word on which playlists are in the
			// library, over what the listener did here since, but for what's
			// still on its way: saved again elsewhere, one stays hidden no more.
			for key := range lib.kept {
				if _, id, ok := strings.Cut(key, "\x00"); ok && key == itemKey(music.ItemPlaylist, id) && !lib.busy[key] {
					delete(lib.kept, key)
				}
			}
			for _, pl := range lists {
				if pl.Mine {
					lib.mine = append(lib.mine, pl)
				} else {
					lib.saved = append(lib.saved, pl)
				}
			}
			a.bumpMine()
			a.bumpInLib()
			a.keepPages()
			a.warmPages()
		})
	}()
}

type cachedPlaylistSource interface {
	CachedPlaylists() ([]music.Playlist, bool)
}

// onCoversReady fills in newly downloaded local covers for playlists, pins, and
// browse shelves without waiting for a focus cycle or hitting Apple's API again.
func (a *app) onCoversReady() {
	a.post(func() {
		if a.art != nil {
			a.art.clearFailed()
		}
		lib := a.library
		if lib == nil || lib.account == nil {
			return
		}
		cs, ok := lib.src.(cachedPlaylistSource)
		if !ok {
			return
		}
		lists, ok := cs.CachedPlaylists()
		if !ok {
			return
		}
		coverByID := make(map[string]string, len(lists))
		var mine, saved []music.Playlist
		for _, pl := range lists {
			if pl.ImageURL != "" {
				coverByID[pl.ID] = pl.ImageURL
			}
			if pl.Mine {
				mine = append(mine, pl)
			} else {
				saved = append(saved, pl)
			}
		}
		lib.mine, lib.saved = mine, saved
		for i := range lib.pins {
			if lib.pins[i].ImageURL == "" {
				if img := coverByID[lib.pins[i].ID]; img != "" {
					lib.pins[i].ImageURL = img
				}
			}
		}
		for id, pl := range lib.playlists {
			if pl != nil && pl.ImageURL == "" {
				if img := coverByID[id]; img != "" {
					pl.ImageURL = img
				}
			}
		}
		fillBrowse := func(b *music.Browse) {
			if b == nil {
				return
			}
			for si := range b.Sections {
				sec := &b.Sections[si]
				for i := range sec.Playlists {
					if sec.Playlists[i].ImageURL == "" {
						if img := coverByID[sec.Playlists[i].ID]; img != "" {
							sec.Playlists[i].ImageURL = img
						}
					}
				}
				for i := range sec.Items {
					if sec.Items[i].Kind == music.ItemPlaylist && sec.Items[i].ImageURL == "" {
						if img := coverByID[sec.Items[i].ID]; img != "" {
							sec.Items[i].ImageURL = img
						}
					}
				}
			}
		}
		fillBrowse(lib.home)
		for _, d := range lib.browses {
			if d != nil {
				fillBrowse(d.page)
			}
		}
		a.bumpMine()
		a.bumpPins()
		a.bumpHome()
		a.bumpBrowse()
		a.bumpDetail()
		a.keepPages()
	})
}

// loadPins loads what the listener pinned, alongside their playlists. As
// pins are only a way to what's elsewhere in the sidebar, failing to load
// them says nothing, and those shown stay.
func (a *app) loadPins() {
	lib := a.library
	lib.pinGen++
	gen := lib.pinGen
	go func() {
		pins, err := lib.src.Pins()
		a.post(func() {
			if lib.pinGen != gen {
				return
			}
			if err != nil {
				log.Printf("pins: %v", err)
				return
			}
			lib.pins = pins
			a.bumpPins()
			a.keepPages()
		})
	}()
}

// playlistChanged forgets what was loaded of playlist id, which its source
// changed: loaded anew if shown, and the sidebar's covers with it.
func (a *app) playlistChanged(id string) {
	delete(a.library.playlists, id)
	a.bumpDetail()
	if r := a.route.Peek(); r.page == pagePlaylist && r.id == id {
		a.loadPlaylist(id, false)
	}
	a.loadMine()
}

// newPlaylist asks for the name of a playlist to make, then adds tr to it
// if set. Signed out, it asks the listener to sign in.
func (a *app) newPlaylist(tr *music.Track) {
	if a.library.signedOut() {
		a.promptSignIn()
		return
	}
	a.naming.rename = ""
	a.naming.add = tr
	a.naming.busy = false
	a.naming.name.Set("")
	a.naming.open.Set(true)
	bump(a.namingRev)
}

// startRename asks for a new name for the listener's playlist pl.
func (a *app) startRename(pl *music.Playlist) {
	a.naming.rename = pl.ID
	a.naming.add = nil
	a.naming.busy = false
	a.naming.name.Set(pl.Name)
	a.naming.open.Set(true)
	bump(a.namingRev)
}

// submitName makes the playlist named, or renames one: at once in the app,
// as its source may refuse, when renaming.
func (a *app) submitName() {
	d := &a.naming
	name := strings.TrimSpace(d.name.Peek())
	lib := a.library
	if name == "" || d.busy {
		return
	}
	if d.rename != "" {
		id := d.rename
		d.open.Set(false)
		pl := a.editable(id)
		if pl == nil || pl.Name == name {
			return
		}
		old := pl.Name
		lib.mineGen++
		lib.setPlaylistName(id, name)
		a.bumpMine()
		a.bumpPins()
		a.bumpDetail()
		a.bumpBrowse()
		a.bumpHome()
		go func() {
			err := lib.src.RenamePlaylist(id, name)
			a.post(func() {
				if err != nil {
					lib.mineGen++
					lib.setPlaylistName(id, old)
					a.bumpMine()
					a.bumpPins()
					a.bumpDetail()
					a.bumpBrowse()
					a.bumpHome()
					a.actionFailed(err, T("Couldn't rename the playlist. Try again later."))
					return
				}
				a.keepPages()
				a.loadMine()
			})
		}()
		return
	}
	d.busy = true
	bump(a.namingRev)
	add := d.add
	go func() {
		pl, err := answered(lib.src.CreatePlaylist(name))
		a.post(func() {
			a.naming.busy = false
			bump(a.namingRev)
			if err != nil {
				a.actionFailed(err, T("Couldn't create the playlist. Try again later."))
				return
			}
			a.naming.open.Set(false)
			pl.Mine = true
			lib.mineGen++
			lib.mine = slices.Insert(slices.Clone(lib.mine), 0, *pl)
			pl.Tracks = []music.Track{}
			lib.playlists[pl.ID] = pl
			lib.plAt[pl.ID] = time.Now()
			a.insertPlaylistCard(*pl)
			a.markLibraryBrowsesDirty(music.PageAllPlaylists, music.PageRecentlyAdded)
			a.bumpMine()
			a.bumpDetail()
			a.bumpBrowse()
			a.keepPages()
			a.open(route{page: pagePlaylist, id: pl.ID})
			if add != nil {
				a.addTo(pl.ID, add)
			}
		})
	}()
}

// confirmDelete asks whether to delete the listener's playlist pl.
func (a *app) confirmDelete(pl *music.Playlist) {
	a.deleting.id = pl.ID
	a.deleting.name = pl.Name
	a.deleting.open.Set(true)
	bump(a.deletingRev)
}

// deleteChosen deletes the playlist the dialog asked about: at once from
// the sidebar, leaving its page, and then with its source, which may refuse:
// it comes back then.
func (a *app) deleteChosen() {
	id := a.deleting.id
	lib := a.library
	a.deleting.open.Set(false)
	i := slices.IndexFunc(lib.mine, func(pl music.Playlist) bool { return pl.ID == id })
	if i < 0 {
		return
	}
	pl := lib.mine[i]
	lib.mineGen++
	lib.mine = slices.Delete(slices.Clone(lib.mine), i, i+1)
	undoCards := lib.dropPlaylistCards(id)
	undoPin := a.dropPin(music.ItemPlaylist, id)
	a.markLibraryBrowsesDirty(music.PageAllPlaylists, music.PageRecentlyAdded)
	a.bumpMine()
	a.bumpPins()
	a.bumpBrowse()
	a.bumpHome()
	// Leave no way back to its page, and leave it for the page before.
	gone := func(r route) bool { return r.page == pagePlaylist && r.id == id }
	a.history = slices.DeleteFunc(a.history, gone)
	a.forward = slices.DeleteFunc(a.forward, gone)
	a.bumpNav()
	if gone(a.route.Peek()) {
		r := route{page: pageHome}
		if n := len(a.history); n > 0 {
			r, a.history = a.history[n-1], a.history[:n-1]
			a.bumpNav()
		}
		a.show(r)
	}
	go func() {
		err := lib.src.DeletePlaylist(id)
		a.post(func() {
			if err != nil {
				lib.mineGen++
				lib.mine = slices.Insert(slices.Clone(lib.mine), min(i, len(lib.mine)), pl)
				undoCards()
				if undoPin != nil {
					undoPin()
				}
				a.bumpMine()
				a.bumpPins()
				a.bumpBrowse()
				a.bumpHome()
				a.actionFailed(err, T("Couldn't delete the playlist. Try again later."))
				return
			}
			delete(lib.playlists, id)
			a.showToast(T("Playlist deleted"))
			a.keepPages()
			a.loadMine()
		})
	}()
}

// setPlaylistName names the listener's playlist id wherever the app shows
// it: the sidebar, pins, its page, and its cards, as All Playlists has.
func (l *library) setPlaylistName(id, name string) {
	for i := range l.mine {
		if l.mine[i].ID == id {
			l.mine[i].Name = name
		}
	}
	for i := range l.pins {
		if it := &l.pins[i]; it.Kind == music.ItemPlaylist && (it.ID == id || it.Pin != nil && it.Pin.ID == id || it.Playlist != nil && it.Playlist.ID == id) {
			it.Title = name
			if it.Playlist != nil {
				it.Playlist.Name = name
			}
		}
	}
	if pl := l.playlists[id]; pl != nil {
		pl.Name = name
	}
	for _, sec := range l.playlistSections(id) {
		for i := range sec.Items {
			if it := &sec.Items[i]; isPlaylistCard(it, id) {
				it.Title = name
				if it.Playlist != nil {
					it.Playlist.Name = name
				}
			}
		}
	}
}

// isPlaylistCard reports whether it is a card of playlist id.
func isPlaylistCard(it *music.Item, id string) bool {
	if it.Kind != music.ItemPlaylist {
		return false
	}
	if itemID(it, it.Playlist != nil, func() string { return it.Playlist.ID }) == id {
		return true
	}
	return it.Playlist != nil && it.Playlist.CatalogID != "" && it.Playlist.CatalogID == id
}

// playlistSections are the sections of the pages loaded with a card of
// playlist id.
func (l *library) playlistSections(id string) []*music.Section {
	var out []*music.Section
	scan := func(page *music.Browse) {
		if page == nil {
			return
		}
		for i := range page.Sections {
			sec := &page.Sections[i]
			if slices.ContainsFunc(sec.Items, func(it music.Item) bool { return isPlaylistCard(&it, id) }) {
				out = append(out, sec)
			}
		}
	}
	scan(l.home)
	for _, d := range l.browses {
		if d == nil || d.page == nil {
			continue
		}
		n := len(out)
		scan(d.page)
		if len(out) > n {
			d.gen++
		}
	}
	return out
}

// dropPlaylistCards takes playlist id's cards off the pages loaded, and
// answers what puts them back.
func (l *library) dropPlaylistCards(id string) (undo func()) {
	secs := l.playlistSections(id)
	was := make([][]music.Item, len(secs))
	for i, sec := range secs {
		was[i] = sec.Items
		sec.Items = slices.DeleteFunc(slices.Clone(sec.Items), func(it music.Item) bool { return isPlaylistCard(&it, id) })
	}
	return func() {
		for i, sec := range secs {
			sec.Items = was[i]
		}
	}
}

// addTo adds tr to the listener's playlist pid: at once in the app if loaded,
// and then with its source, rolling back if it refuses.
func (a *app) addTo(pid string, tr *music.Track) {
	lib := a.library
	id := tr.ID
	added := *tr
	pl := lib.playlists[pid]
	var before []music.Track
	var beforeCount int
	if pl != nil {
		before, beforeCount = pl.Tracks, pl.TrackCount
		pl.Tracks = append(slices.Clone(before), added)
		pl.TrackCount = len(pl.Tracks)
		lib.plAt[pid] = time.Now()
		a.bumpDetail()
	}
	go func() {
		err := lib.src.AddToPlaylist(pid, []string{id})
		a.post(func() {
			if err != nil {
				if pl != nil && lib.playlists[pid] == pl {
					pl.Tracks, pl.TrackCount = before, beforeCount
					a.bumpDetail()
				}
				a.actionFailed(err, T("Couldn't add it to the playlist. Try again later."))
				return
			}
			a.showToast(T("Added to the playlist"))
			a.keepPages()
			if pl != nil && lib.playlists[pid] == pl {
				a.loadMine()
				return
			}
			a.playlistChanged(pid)
		})
	}()
}

// removeFrom takes tr out of the listener's playlist pid, at once in the
// app and then with its source, which may refuse: the song comes back then.
func (a *app) removeFrom(pid string, tr *music.Track) {
	lib := a.library
	id := tr.ID
	pl := lib.playlists[pid]
	var before []music.Track
	var beforeCount int
	if pl != nil {
		// A new list: the player may be playing the old one.
		before, beforeCount = pl.Tracks, pl.TrackCount
		pl.Tracks = slices.DeleteFunc(slices.Clone(before), func(t music.Track) bool { return t.ID == id })
		pl.TrackCount = len(pl.Tracks)
		lib.plAt[pid] = time.Now()
		a.bumpDetail()
	}
	go func() {
		err := lib.src.RemoveFromPlaylist(pid, []string{id})
		a.post(func() {
			if err != nil {
				if pl != nil && lib.playlists[pid] == pl {
					pl.Tracks, pl.TrackCount = before, beforeCount
					a.bumpDetail()
					a.playlistRefused(pid)
				}
				a.actionFailed(err, T("Couldn't remove it from the playlist. Try again later."))
				return
			}
			a.keepPages()
			a.loadMine()
		})
	}()
}

// moveTrack moves tr up or down the listener's playlist pid, at once in the
// app and then with its source, which may refuse: it goes back then.
func (a *app) moveTrack(pid string, tr *music.Track, by int) {
	lib := a.library
	pl := lib.playlists[pid]
	if pl == nil {
		return
	}
	from := slices.IndexFunc(pl.Tracks, func(t music.Track) bool { return t.ID == tr.ID })
	to := from + by
	if from < 0 || to < 0 || to >= len(pl.Tracks) {
		return
	}
	before := pl.Tracks
	moved := slices.Clone(before)
	moved[from], moved[to] = moved[to], moved[from]
	pl.Tracks = moved
	lib.plAt[pid] = time.Now()
	a.bumpDetail()
	go func() {
		err := lib.src.MovePlaylistTrack(pid, from, to)
		a.post(func() {
			if err != nil {
				if lib.playlists[pid] == pl {
					pl.Tracks = before
					a.bumpDetail()
					a.playlistRefused(pid)
				}
				a.actionFailed(err, T("Couldn't move the song. Try again later."))
				return
			}
			a.keepPages()
		})
	}()
}

// playlistRefused asks anew for playlist pid, whose source refused a change
// to its songs: it may have changed elsewhere since it loaded. It shows as
// it is until the answer comes.
func (a *app) playlistRefused(pid string) {
	if a.library.playlists[pid] != nil && !a.library.freshPl[pid] {
		a.freshenPlaylist(pid)
	}
}

// playlistItems are the items of a song's menu that put it in the
// listener's playlists, or take it out of pid or move it there, the one it is
// listed in, if set. It reports whether it added any.
func (a *app) playlistItems(m *ui.Menu, tr *music.Track, pid string) bool {
	lib := a.library
	if lib.signedOut() {
		return false
	}
	mine := lib.playlists[pid]
	editing := pid != "" && a.editable(pid) != nil
	m.Submenu(T("Add to Playlist"), func(m *ui.Menu) {
		m.Item(T("New Playlist…")).OnClick(func() {
			a.newPlaylist(tr)
		})
		var to []*music.Playlist
		for i := range lib.mine {
			if pl := &lib.mine[i]; pl.ID != pid && !pl.Fixed {
				to = append(to, pl)
			}
		}
		if len(to) > 0 {
			m.Separator()
		}
		for _, pl := range to {
			plID := pl.ID
			m.Item(pl.Name).OnClick(func() {
				a.addTo(plID, tr)
			})
		}
	})
	if !editing {
		return true
	}
	m.Item(T("Remove from Playlist")).OnClick(func() {
		a.removeFrom(pid, tr)
	})
	if mine != nil {
		at := slices.IndexFunc(mine.Tracks, func(t music.Track) bool { return t.ID == tr.ID })
		if at > 0 {
			m.Item(T("Move Up")).OnClick(func() {
				a.moveTrack(pid, tr, -1)
			})
		}
		if at >= 0 && at+1 < len(mine.Tracks) {
			m.Item(T("Move Down")).OnClick(func() {
				a.moveTrack(pid, tr, 1)
			})
		}
	}
	return true
}

// dialogFade is how long a dialog's backdrop takes to fade in, and out.
const dialogFade = 200 * time.Millisecond

// dialogIn brings a dialog in and takes it away: its backdrop fades in and
// out, and its panel grows to its size from a little smaller as it comes.
func dialogIn(backdrop, panel ui.Element) {
	if ui.Current().Preferences().ReduceMotion {
		return
	}
	backdrop.Style(
		style.Enter(style.Opacity(0)),
		style.Exit(style.Opacity(0)),
		ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: dialogFade}}),
	)
	panel.Style(
		style.Enter(style.Scale(0.94)),
		ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}),
	)
}

// playlistNameDialog asks for the name of a playlist to make, or a new
// name for one.
func (a *app) playlistNameDialog() {
	p := appPalette
	d := &a.naming
	ui.DialogBase(d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Style(
			style.Width(360), style.Padding(24), style.Radius(18), style.Gap(16),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)}),
		)
		dialogIn(backdrop, panel)
		ui.Text(func() string {
			a.namingRev.Get()
			if d.rename != "" {
				return T("Edit Playlist")
			}
			return T("New Playlist")
		}).Style(style.FontSize(17), style.FontWeight(700))
		ui.TextInput(d.name).Placeholder(T("Playlist title")).OnSubmit(a.submitName).
			Key("name").Label(T("Playlist title")).Style(style.FontSize(14)).AutoFocus()
		ui.Row().Style(style.Gap(10), style.Justify(style.End)).Children(func() {
			pillButton(nil, T("Cancel"), quietPillBg, p.text).Key("cancel").OnClick(func() {
				d.open.Set(false)
			})
			actionLabel := func() string {
				a.namingRev.Get()
				if d.busy {
					return T("Creating…")
				}
				if d.rename != "" {
					return T("Done")
				}
				return T("Create")
			}
			empty := func() bool { return strings.TrimSpace(d.name.Get()) == "" }
			ok := ui.ButtonBase().Key("submit").Style(
				style.Height(36), style.Padding(0, 18, 0, 18), style.Gap(8), style.Radius(999),
				style.Align(style.Center), style.TextColor(p.onAccent), style.Background(p.accent),
				style.Hover(style.Background(pillHoverColor(p.accent))),
				style.Pressed(style.Scale(0.96)),
				ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: ui.Snappy}),
				ui.LiveOpacity(func() float32 {
					if empty() {
						return 0.5
					}
					return 1
				}),
			).Disabled(empty).OnClick(a.submitName)
			ok.Children(func() {
				ui.Text(actionLabel).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
			})
		})
	})
}

// deletePlaylistDialog asks whether to delete a playlist, which can't be
// undone, as Apple Music asks it: Delete From Library, with OK and Cancel.
func (a *app) deletePlaylistDialog() {
	p := appPalette
	d := &a.deleting
	ui.DialogBase(d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Style(
			style.Width(360), style.Padding(24), style.Radius(18), style.Gap(8),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)}),
		)
		dialogIn(backdrop, panel)
		ui.Text(T("Delete From Library")).Style(style.FontSize(17), style.FontWeight(700))
		ui.Text(T("Are you sure you want to delete this playlist from your Library? This will delete it from all your devices.")).Style(style.FontSize(13), style.TextColor(p.muted), style.LineHeight(1.45))
		ui.Row().Style(style.Gap(10), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
			pillButton(nil, T("Cancel"), quietPillBg, p.text).Key("cancel").OnClick(func() {
				d.open.Set(false)
			})
			pillButton(nil, T("OK"), p.accent, p.onAccent).Key("ok").OnClick(a.deleteChosen)
		})
	})
}
