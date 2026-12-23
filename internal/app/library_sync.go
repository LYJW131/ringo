package app

import (
	"slices"
	"strings"
	"time"

	"ringo/internal/music"
)

// Real-time UI synchronization for Apple Music library mutations.
//
// Apple's library endpoints can lag several seconds behind a write, and Ringo
// prefetches library pages into lib.browses on startup. Every library action
// updates the loaded pages, sidebar lists, pins and caches optimistically
// (returning an undo closure if the source refuses), pairs catalog and library
// IDs so both views agree, and marks affected library browse pages dirty so
// their next open reconciles with Apple without flashing a skeleton.

// pairedIDs returns id together with any known counterpart catalog or library
// ID for the same album or playlist.
func (a *app) pairedIDs(kind, id string) []string {
	if id == "" {
		return nil
	}
	lib := a.library
	out := []string{id}
	add := func(x string) {
		if x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	switch kind {
	case music.ItemAlbum:
		if d := lib.albums[id]; d != nil && d.album != nil {
			add(d.album.Album.ID)
			add(d.album.Album.CatalogID)
		}
		for _, d := range lib.albums {
			if d != nil && d.album != nil && (d.album.Album.ID == id || d.album.Album.CatalogID == id) {
				add(d.album.Album.ID)
				add(d.album.Album.CatalogID)
			}
		}
		for _, d := range lib.browses {
			if d == nil || d.page == nil {
				continue
			}
			for _, sec := range d.page.Sections {
				for _, it := range sec.Items {
					if it.Kind == music.ItemAlbum && it.Album != nil && (it.ID == id || it.Album.ID == id || it.Album.CatalogID == id) {
						add(it.ID)
						add(it.Album.ID)
						add(it.Album.CatalogID)
					}
				}
			}
		}
	case music.ItemPlaylist:
		for _, list := range [][]music.Playlist{lib.mine, lib.saved} {
			for _, pl := range list {
				if pl.ID == id || pl.CatalogID == id {
					add(pl.ID)
					add(pl.CatalogID)
				}
			}
		}
		if pl := lib.playlists[id]; pl != nil {
			add(pl.ID)
			add(pl.CatalogID)
		}
		for _, pl := range lib.playlists {
			if pl != nil && (pl.ID == id || pl.CatalogID == id) {
				add(pl.ID)
				add(pl.CatalogID)
			}
		}
		for _, d := range lib.browses {
			if d == nil || d.page == nil {
				continue
			}
			for _, sec := range d.page.Sections {
				for _, it := range sec.Items {
					if it.Kind == music.ItemPlaylist && it.Playlist != nil && (it.ID == id || it.Playlist.ID == id || it.Playlist.CatalogID == id) {
						add(it.ID)
						add(it.Playlist.ID)
						add(it.Playlist.CatalogID)
					}
				}
			}
		}
	}
	for _, p := range lib.pins {
		if pinKind(p.Kind) == pinKind(kind) && (p.ID == id || p.Pin != nil && p.Pin.ID == id) {
			add(p.ID)
			if p.Pin != nil {
				add(p.Pin.ID)
			}
		}
	}
	return out
}

func (a *app) findAlbum(id string) *music.Album {
	lib := a.library
	if d := lib.albums[id]; d != nil && d.album != nil {
		cp := d.album.Album
		return &cp
	}
	for _, d := range lib.albums {
		if d != nil && d.album != nil && (d.album.Album.ID == id || d.album.Album.CatalogID == id) {
			cp := d.album.Album
			return &cp
		}
	}
	checkSections := func(secs []music.Section) *music.Album {
		for _, sec := range secs {
			for _, al := range sec.Albums {
				if al.ID == id || al.CatalogID == id {
					cp := al
					return &cp
				}
			}
			for _, it := range sec.Items {
				if it.Kind == music.ItemAlbum && (it.ID == id || it.Album != nil && (it.Album.ID == id || it.Album.CatalogID == id)) {
					if it.Album != nil {
						cp := *it.Album
						if cp.Name == "" {
							cp.Name = it.Title
						}
						if cp.ImageURL == "" {
							cp.ImageURL = it.ImageURL
						}
						return &cp
					}
					return &music.Album{ID: it.ID, Name: it.Title, ImageURL: it.ImageURL, Colors: it.Colors, URL: it.URL}
				}
			}
		}
		return nil
	}
	if lib.home != nil {
		if al := checkSections(lib.home.Sections); al != nil {
			return al
		}
	}
	for _, d := range lib.browses {
		if d != nil && d.page != nil {
			if al := checkSections(d.page.Sections); al != nil {
				return al
			}
		}
	}
	for _, d := range lib.artists {
		if d != nil && d.page != nil {
			if al := checkSections(d.page.Sections); al != nil {
				return al
			}
			for _, al := range d.page.Albums {
				if al.ID == id || al.CatalogID == id {
					cp := al
					return &cp
				}
			}
		}
	}
	return nil
}

func (a *app) findPlaylist(id string) *music.Playlist {
	lib := a.library
	if pl := lib.playlists[id]; pl != nil {
		cp := *pl
		cp.Tracks = nil
		return &cp
	}
	for _, list := range [][]music.Playlist{lib.mine, lib.saved} {
		for _, pl := range list {
			if pl.ID == id || pl.CatalogID == id {
				cp := pl
				return &cp
			}
		}
	}
	checkSections := func(secs []music.Section) *music.Playlist {
		for _, sec := range secs {
			for _, pl := range sec.Playlists {
				if pl.ID == id || pl.CatalogID == id {
					cp := pl
					return &cp
				}
			}
			for _, it := range sec.Items {
				if it.Kind == music.ItemPlaylist && (it.ID == id || it.Playlist != nil && (it.Playlist.ID == id || it.Playlist.CatalogID == id)) {
					if it.Playlist != nil {
						cp := *it.Playlist
						if cp.Name == "" {
							cp.Name = it.Title
						}
						if cp.ImageURL == "" {
							cp.ImageURL = it.ImageURL
						}
						return &cp
					}
					return &music.Playlist{ID: it.ID, Name: it.Title, ImageURL: it.ImageURL, Owner: it.Subtitle, Colors: it.Colors, URL: it.URL}
				}
			}
		}
		return nil
	}
	if lib.home != nil {
		if pl := checkSections(lib.home.Sections); pl != nil {
			return pl
		}
	}
	for _, d := range lib.browses {
		if d != nil && d.page != nil {
			if pl := checkSections(d.page.Sections); pl != nil {
				return pl
			}
		}
	}
	for _, d := range lib.artists {
		if d != nil && d.page != nil {
			if pl := checkSections(d.page.Sections); pl != nil {
				return pl
			}
		}
	}
	return nil
}

func (a *app) findTrack(id string) *music.Track {
	if a.pl != nil {
		if cur := a.pl.Current(); cur != nil && cur.ID == id {
			cp := *cur
			return &cp
		}
		for _, tr := range a.pl.Queue() {
			if tr.ID == id {
				cp := tr
				return &cp
			}
		}
	}
	lib := a.library
	for _, tr := range lib.likedList {
		if tr.ID == id {
			cp := tr
			return &cp
		}
	}
	for _, tr := range lib.recent {
		if tr.ID == id {
			cp := tr
			return &cp
		}
	}
	for _, d := range lib.albums {
		if d != nil && d.album != nil {
			for _, tr := range d.album.Tracks {
				if tr.ID == id {
					cp := tr
					return &cp
				}
			}
		}
	}
	for _, pl := range lib.playlists {
		if pl != nil {
			for _, tr := range pl.Tracks {
				if tr.ID == id {
					cp := tr
					return &cp
				}
			}
		}
	}
	checkSections := func(secs []music.Section) *music.Track {
		for _, sec := range secs {
			for _, tr := range sec.Tracks {
				if tr.ID == id {
					cp := tr
					return &cp
				}
			}
			for _, it := range sec.Items {
				if it.Track != nil && it.Track.ID == id {
					cp := *it.Track
					return &cp
				}
			}
		}
		return nil
	}
	if lib.home != nil {
		if tr := checkSections(lib.home.Sections); tr != nil {
			return tr
		}
	}
	for _, d := range lib.browses {
		if d != nil && d.page != nil {
			if tr := checkSections(d.page.Sections); tr != nil {
				return tr
			}
		}
	}
	for _, d := range lib.artists {
		if d != nil && d.page != nil {
			for _, tr := range d.page.Tracks {
				if tr.ID == id {
					cp := tr
					return &cp
				}
			}
			if tr := checkSections(d.page.Sections); tr != nil {
				return tr
			}
		}
	}
	return nil
}

func (a *app) findItemForPin(kind, id string) *music.Item {
	switch kind {
	case music.ItemAlbum:
		if al := a.findAlbum(id); al != nil {
			cp := *al
			sub := ""
			if len(cp.Artists) > 0 {
				sub = cp.Artists[0].Name
			}
			return &music.Item{
				Kind: music.ItemAlbum, ID: id, Title: cp.Name, Subtitle: sub,
				ImageURL: cp.ImageURL, Colors: cp.Colors, URL: cp.URL,
				Album: &cp, Pin: &music.PinPlace{ID: id},
			}
		}
	case music.ItemPlaylist:
		if pl := a.findPlaylist(id); pl != nil {
			cp := *pl
			return &music.Item{
				Kind: music.ItemPlaylist, ID: id, Title: cp.Name, Subtitle: cp.Owner,
				ImageURL: cp.ImageURL, Colors: cp.Colors, URL: cp.URL,
				Playlist: &cp, Pin: &music.PinPlace{ID: id},
			}
		}
	case music.ItemSong, music.ItemVideo:
		if tr := a.findTrack(id); tr != nil {
			cp := *tr
			return &music.Item{
				Kind: kind, ID: id, Title: cp.Name, Subtitle: cp.ArtistNames(),
				ImageURL: cp.Album.ImageURL, URL: cp.URL,
				Track: &cp, Pin: &music.PinPlace{ID: id},
			}
		}
	case music.ItemArtist:
		if d := a.library.browses["library-artist:"+id]; d != nil && d.page != nil {
			return &music.Item{
				Kind: music.ItemArtist, ID: id, Title: d.page.Title,
				ImageURL: d.page.ImageURL, Page: "library-artist:" + id,
				Pin: &music.PinPlace{ID: id},
			}
		}
		if d := a.library.browses[music.PageLibraryArtist]; d != nil && d.page != nil {
			for _, sec := range d.page.Sections {
				for _, it := range sec.Items {
					if it.Kind == music.ItemArtist && (it.ID == id || it.Artist != nil && it.Artist.ID == id) {
						cp := it
						cp.Pin = &music.PinPlace{ID: id}
						return &cp
					}
				}
			}
		}
	}
	return nil
}

// chainUndo combines multiple rollback closures, running them in reverse order.
func chainUndo(undos ...func()) func() {
	return func() {
		for i := len(undos) - 1; i >= 0; i-- {
			if undos[i] != nil {
				undos[i]()
			}
		}
	}
}

// markLibraryBrowsesDirty marks cached library browse pages whose base matches
// any of bases as stale so their next open reloads in place without dropping
// what's showing.
func (a *app) markLibraryBrowsesDirty(bases ...string) {
	lib := a.library
	for page, d := range lib.browses {
		if d == nil {
			continue
		}
		base, _ := music.ParseLibraryPage(page)
		match := false
		for _, want := range bases {
			if base == want || (want == "library-artist:" && strings.HasPrefix(page, "library-artist:")) {
				match = true
				break
			}
		}
		if match {
			d.dirty = true
			d.gen++
		}
	}
}

// isRecentAddedView reports whether a sortable library page is sorted newest
// first without a search term.
func isRecentAddedView(v music.LibraryView) bool {
	return v.Term == "" && v.Sort == music.LibrarySortAdded && v.Descending
}

// insertBrowseItem prepends it to the first section of each loaded browse page
// matching match (unless already present per exists), returning an undo closure.
func (a *app) insertBrowseItem(it music.Item, match func(page string, base string, v music.LibraryView) bool, exists func(x music.Item) bool) func() {
	lib := a.library
	type snap struct {
		d     *browseData
		secs  []music.Section
		total int
	}
	var snaps []snap
	for page, d := range lib.browses {
		if d == nil || d.page == nil {
			continue
		}
		base, v := music.ParseLibraryPage(page)
		if !match(page, base, v) {
			continue
		}
		already := false
		for _, sec := range d.page.Sections {
			if slices.ContainsFunc(sec.Items, exists) {
				already = true
				break
			}
		}
		if already {
			continue
		}
		snaps = append(snaps, snap{d: d, secs: d.page.Sections, total: d.page.Total})
		secs := slices.Clone(d.page.Sections)
		if len(secs) == 0 {
			style := music.ShelfGrid
			if base == music.PageLibrarySongs {
				style = music.ShelfList
			}
			secs = []music.Section{{Style: style, Items: []music.Item{it}}}
		} else {
			secs[0].Items = slices.Insert(slices.Clone(secs[0].Items), 0, it)
		}
		d.page.Sections = secs
		if d.page.Total > 0 {
			d.page.Total++
		}
		d.gen++
	}
	return func() {
		for _, s := range snaps {
			if s.d.page != nil {
				s.d.page.Sections = s.secs
				s.d.page.Total = s.total
				s.d.gen++
			}
		}
	}
}

// dropBrowseItems removes items matching drop from every loaded browse page
// matching match, returning an undo closure.
func (a *app) dropBrowseItems(match func(page string, base string, v music.LibraryView) bool, drop func(x music.Item) bool) func() {
	lib := a.library
	type snap struct {
		d     *browseData
		secs  []music.Section
		total int
	}
	var snaps []snap
	for page, d := range lib.browses {
		if d == nil || d.page == nil {
			continue
		}
		base, v := music.ParseLibraryPage(page)
		if !match(page, base, v) {
			continue
		}
		removed := 0
		secs := slices.Clone(d.page.Sections)
		for i := range secs {
			before := len(secs[i].Items)
			if before == 0 {
				continue
			}
			filtered := slices.DeleteFunc(slices.Clone(secs[i].Items), drop)
			if len(filtered) != before {
				removed += before - len(filtered)
				secs[i].Items = filtered
			}
		}
		if removed == 0 {
			continue
		}
		snaps = append(snaps, snap{d: d, secs: d.page.Sections, total: d.page.Total})
		d.page.Sections = secs
		if d.page.Total > 0 {
			d.page.Total = max(0, d.page.Total-removed)
		}
		d.gen++
	}
	return func() {
		for _, s := range snaps {
			if s.d.page != nil {
				s.d.page.Sections = s.secs
				s.d.page.Total = s.total
				s.d.gen++
			}
		}
	}
}

func (a *app) insertPlaylistCard(pl music.Playlist) func() {
	cp := pl
	cp.Tracks = nil
	now := time.Now()
	it := music.Item{
		Kind:     music.ItemPlaylist,
		ID:       cp.ID,
		Title:    cp.Name,
		Subtitle: cp.Owner,
		ImageURL: cp.ImageURL,
		Colors:   cp.Colors,
		URL:      cp.URL,
		Added:    now,
		Playlist: &cp,
	}
	match := func(page, base string, _ music.LibraryView) bool {
		return base == music.PageAllPlaylists || base == music.PageRecentlyAdded
	}
	exists := func(x music.Item) bool {
		if x.Kind != music.ItemPlaylist {
			return false
		}
		if x.ID == cp.ID || (cp.CatalogID != "" && x.ID == cp.CatalogID) {
			return true
		}
		if x.Playlist != nil {
			if x.Playlist.ID == cp.ID || (cp.CatalogID != "" && (x.Playlist.ID == cp.CatalogID || x.Playlist.CatalogID == cp.CatalogID)) {
				return true
			}
			if x.Playlist.CatalogID != "" && x.Playlist.CatalogID == cp.ID {
				return true
			}
		}
		return false
	}
	return a.insertBrowseItem(it, match, exists)
}

func (a *app) insertAlbumCard(al music.Album, favoritesOnly bool) func() {
	cp := al
	cp.Saved = true
	if favoritesOnly {
		cp.Favorite = true
	}
	sub := ""
	if len(cp.Artists) > 0 {
		sub = cp.Artists[0].Name
	}
	it := music.Item{
		Kind:     music.ItemAlbum,
		ID:       cp.ID,
		Title:    cp.Name,
		Subtitle: sub,
		ImageURL: cp.ImageURL,
		Colors:   cp.Colors,
		Explicit: cp.Explicit,
		URL:      cp.URL,
		VideoURL: cp.VideoURL,
		Added:    time.Now(),
		Album:    &cp,
	}
	ids := a.pairedIDs(music.ItemAlbum, cp.ID)
	if cp.CatalogID != "" && !slices.Contains(ids, cp.CatalogID) {
		ids = append(ids, cp.CatalogID)
	}
	match := func(page, base string, v music.LibraryView) bool {
		if favoritesOnly {
			return base == music.PageLibraryAlbums && v.Favorites && v.Term == ""
		}
		if base == music.PageRecentlyAdded {
			return true
		}
		return base == music.PageLibraryAlbums && !v.Favorites && isRecentAddedView(v)
	}
	exists := func(x music.Item) bool {
		if x.Kind != music.ItemAlbum {
			return false
		}
		if slices.Contains(ids, x.ID) {
			return true
		}
		return x.Album != nil && (slices.Contains(ids, x.Album.ID) || (x.Album.CatalogID != "" && slices.Contains(ids, x.Album.CatalogID)))
	}
	return a.insertBrowseItem(it, match, exists)
}

func (a *app) dropAlbumCards(ids []string, favoritesOnly bool) func() {
	match := func(page, base string, v music.LibraryView) bool {
		if favoritesOnly {
			return base == music.PageLibraryAlbums && v.Favorites
		}
		return base == music.PageRecentlyAdded || base == music.PageLibraryAlbums || strings.HasPrefix(page, "library-artist:")
	}
	drop := func(x music.Item) bool {
		if x.Kind != music.ItemAlbum {
			return false
		}
		if slices.Contains(ids, x.ID) {
			return true
		}
		return x.Album != nil && (slices.Contains(ids, x.Album.ID) || (x.Album.CatalogID != "" && slices.Contains(ids, x.Album.CatalogID)))
	}
	return a.dropBrowseItems(match, drop)
}

func (a *app) insertSongRow(tr music.Track, favoritesOnly bool) func() {
	cp := tr
	cp.Saved, cp.SavedKnown = true, true
	it := music.Item{
		Kind:     trackKind(&cp),
		ID:       cp.ID,
		Title:    cp.Name,
		Subtitle: cp.ArtistNames(),
		ImageURL: cp.Album.ImageURL,
		Explicit: cp.Explicit,
		URL:      cp.URL,
		Added:    time.Now(),
		Track:    &cp,
	}
	targetPage := music.PageLibrarySongs
	if cp.Video {
		targetPage = music.PageLibraryVideos
		it.WideURL = cp.Album.ImageURL
	}
	match := func(page, base string, v music.LibraryView) bool {
		if base != targetPage || v.Term != "" {
			return false
		}
		if favoritesOnly {
			return v.Favorites
		}
		if cp.Video {
			return !v.Favorites && (v.Sort == "" || isRecentAddedView(v))
		}
		return !v.Favorites && isRecentAddedView(v)
	}
	exists := func(x music.Item) bool {
		return (x.Kind == music.ItemSong || x.Kind == music.ItemVideo) && (x.ID == cp.ID || x.Track != nil && x.Track.ID == cp.ID)
	}
	return a.insertBrowseItem(it, match, exists)
}

func (a *app) dropSongRows(songIDs []string, albumIDs []string, favoritesOnly bool) func() {
	match := func(page, base string, v music.LibraryView) bool {
		if base != music.PageLibrarySongs && base != music.PageLibraryVideos {
			return false
		}
		return !favoritesOnly || v.Favorites
	}
	drop := func(x music.Item) bool {
		if x.Kind != music.ItemSong && x.Kind != music.ItemVideo {
			return false
		}
		if slices.Contains(songIDs, x.ID) {
			return true
		}
		if x.Track != nil {
			if slices.Contains(songIDs, x.Track.ID) {
				return true
			}
			if len(albumIDs) > 0 && x.Track.Album.ID != "" && slices.Contains(albumIDs, x.Track.Album.ID) {
				return true
			}
		}
		return false
	}
	return a.dropBrowseItems(match, drop)
}

func (a *app) dropPin(kind, id string) func() {
	lib := a.library
	ids := a.pairedIDs(kind, id)
	before := lib.pins
	filtered := slices.DeleteFunc(slices.Clone(before), func(it music.Item) bool {
		if pinKind(it.Kind) != pinKind(kind) {
			return false
		}
		if slices.Contains(ids, it.ID) {
			return true
		}
		return it.Pin != nil && slices.Contains(ids, it.Pin.ID)
	})
	if len(filtered) == len(before) {
		return nil
	}
	lib.pins = filtered
	lib.pinGen++
	return func() {
		lib.pins = before
		lib.pinGen++
	}
}

func (a *app) insertSavedPlaylist(pl music.Playlist) func() {
	lib := a.library
	cp := pl
	cp.Mine, cp.Saved = false, true
	cp.Tracks = nil
	ids := a.pairedIDs(music.ItemPlaylist, cp.ID)
	if cp.CatalogID != "" && !slices.Contains(ids, cp.CatalogID) {
		ids = append(ids, cp.CatalogID)
	}
	var undoSaved func()
	if !slices.ContainsFunc(lib.saved, func(s music.Playlist) bool {
		return slices.Contains(ids, s.ID) || (s.CatalogID != "" && slices.Contains(ids, s.CatalogID))
	}) {
		before := lib.saved
		lib.saved = slices.Insert(slices.Clone(before), 0, cp)
		lib.mineGen++
		undoSaved = func() {
			lib.saved = before
			lib.mineGen++
		}
	}
	undoCard := a.insertPlaylistCard(cp)
	return chainUndo(undoSaved, undoCard)
}

func (a *app) dropSavedPlaylist(ids []string) func() {
	lib := a.library
	var undoSaved func()
	before := lib.saved
	filtered := slices.DeleteFunc(slices.Clone(before), func(s music.Playlist) bool {
		return slices.Contains(ids, s.ID) || (s.CatalogID != "" && slices.Contains(ids, s.CatalogID))
	})
	if len(filtered) != len(before) {
		lib.saved = filtered
		lib.mineGen++
		undoSaved = func() {
			lib.saved = before
			lib.mineGen++
		}
	}
	undoCards := a.dropBrowseItems(
		func(page, base string, _ music.LibraryView) bool {
			return base == music.PageAllPlaylists || base == music.PageRecentlyAdded
		},
		func(x music.Item) bool {
			if x.Kind != music.ItemPlaylist {
				return false
			}
			if slices.Contains(ids, x.ID) {
				return true
			}
			return x.Playlist != nil && (slices.Contains(ids, x.Playlist.ID) || (x.Playlist.CatalogID != "" && slices.Contains(ids, x.Playlist.CatalogID)))
		},
	)
	return chainUndo(undoSaved, undoCards)
}

// optimisticInLibrary applies immediate UI updates for adding or removing an
// item from the library, returning an undo closure if the source refuses.
func (a *app) optimisticInLibrary(kind, id string, on bool) func() {
	ids := a.pairedIDs(kind, id)
	var undos []func()
	switch kind {
	case music.ItemAlbum:
		undos = append(undos, a.keepTracksUndo(ids, on))
		if on {
			if al := a.findAlbum(id); al != nil {
				undos = append(undos, a.insertAlbumCard(*al, false))
			}
			for _, aid := range ids {
				if d := a.library.albums[aid]; d != nil && d.album != nil {
					for i := len(d.album.Tracks) - 1; i >= 0; i-- {
						tr := d.album.Tracks[i]
						if a.library.canKeep(&tr) && !tr.Unavailable {
							undos = append(undos, a.insertSongRow(tr, false))
						}
					}
					break
				}
			}
		} else {
			var songIDs []string
			for _, aid := range ids {
				if d := a.library.albums[aid]; d != nil && d.album != nil {
					for _, tr := range d.album.Tracks {
						songIDs = append(songIDs, tr.ID)
					}
				}
			}
			undos = append(undos, a.dropAlbumCards(ids, false))
			undos = append(undos, a.dropSongRows(songIDs, ids, false))
			undos = append(undos, a.dropPin(music.ItemAlbum, id))
		}
		a.markLibraryBrowsesDirty(music.PageRecentlyAdded, music.PageLibraryAlbums, music.PageLibrarySongs, music.PageLibraryArtist, "library-artist:")
	case music.ItemPlaylist:
		if on {
			if pl := a.findPlaylist(id); pl != nil {
				undos = append(undos, a.insertSavedPlaylist(*pl))
			}
		} else {
			undos = append(undos, a.dropSavedPlaylist(ids))
			undos = append(undos, a.dropPin(music.ItemPlaylist, id))
		}
		a.markLibraryBrowsesDirty(music.PageAllPlaylists, music.PageRecentlyAdded)
	case music.ItemSong, music.ItemVideo:
		if on {
			if tr := a.findTrack(id); tr != nil {
				undos = append(undos, a.insertSongRow(*tr, false))
			}
		} else {
			undos = append(undos, a.dropSongRows(ids, nil, false))
			undos = append(undos, a.dropPin(kind, id))
		}
		dirty := []string{music.PageLibrarySongs, music.PageLibraryAlbums, music.PageRecentlyAdded, music.PageLibraryArtist, "library-artist:"}
		if kind == music.ItemVideo {
			dirty = append(dirty, music.PageLibraryVideos)
		}
		a.markLibraryBrowsesDirty(dirty...)
	}
	return chainUndo(undos...)
}

// keepTracksUndo updates lib.kept for all tracks of any loaded album matching
// albumIDs and returns a closure that restores their previous values.
func (a *app) keepTracksUndo(albumIDs []string, on bool) func() {
	lib := a.library
	type prev struct {
		key string
		val bool
		had bool
	}
	var saved []prev
	seen := map[string]bool{}
	for _, aid := range albumIDs {
		d := lib.albums[aid]
		if d == nil || d.album == nil {
			continue
		}
		for i := range d.album.Tracks {
			tr := &d.album.Tracks[i]
			if !lib.canKeep(tr) || tr.Unavailable {
				continue
			}
			key := itemKey(trackKind(tr), tr.ID)
			if seen[key] {
				continue
			}
			seen[key] = true
			v, had := lib.kept[key]
			saved = append(saved, prev{key: key, val: v, had: had})
			lib.kept[key] = on
		}
	}
	return func() {
		for _, p := range saved {
			if lib.kept == nil {
				return
			}
			if p.had {
				lib.kept[p.key] = p.val
			} else {
				delete(lib.kept, p.key)
			}
		}
	}
}
