package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// Adding an album to the library updates cached Recently Added, Library Albums
// and Library Songs at once, and deleting it removes its cards, songs and pin
// immediately, rolling back if the source refuses.
func TestAddAndDeleteAlbumSyncsLibraryPages(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.account = &music.Account{ID: "1", Name: "Alex"}
	albumsPage := a.libraryPage(music.PageLibraryAlbums)
	songsPage := a.libraryPage(music.PageLibrarySongs)
	now := time.Now()
	a.browses[music.PageRecentlyAdded] = &browseData{at: now, page: &music.Browse{Title: "Recently Added", Sections: []music.Section{{Style: music.ShelfGrid}}}}
	a.browses[albumsPage] = &browseData{at: now, page: &music.Browse{Title: "Albums", Sections: []music.Section{{Style: music.ShelfGrid}}}}
	a.browses[songsPage] = &browseData{at: now, page: &music.Browse{Title: "Songs", Sections: []music.Section{{Style: music.ShelfList}}}}

	tr := music.Track{ID: "s1", Name: "First Track", Album: music.Album{ID: "100", Name: "New Album"}}
	al := music.Album{ID: "100", Name: "New Album", Artists: []music.Artist{{ID: "ar1", Name: "Band"}}}
	a.albums["100"] = &albumData{album: &music.AlbumPage{Album: al, Tracks: []music.Track{tr}}}
	a.route.Set(route{page: pageAlbum, id: "100"})

	var failNext bool
	fake(a).addToLibrary = func(kind, id string, on bool) error {
		if failNext {
			return errors.New("offline")
		}
		return nil
	}

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Add to Library"); err != nil {
		t.Fatal(err)
	}
	if len(a.browses[music.PageRecentlyAdded].page.Sections[0].Items) != 1 {
		t.Fatalf("Recently Added did not show added album immediately")
	}
	if len(a.browses[albumsPage].page.Sections[0].Items) != 1 {
		t.Fatalf("Library -> Albums did not show added album immediately")
	}
	if len(a.browses[songsPage].page.Sections[0].Items) != 1 {
		t.Fatalf("Library -> Songs did not show added album track immediately")
	}
	if !a.browses[albumsPage].dirty || !a.browses[music.PageRecentlyAdded].dirty {
		t.Errorf("library pages were not marked dirty for background reconcile")
	}
	until(t, ch, func() bool { return !a.busy[itemKey(music.ItemAlbum, "100")] })

	// Pin the album, then delete it from Library -> Albums: card, song and pin all vanish at once.
	a.pins = []music.Item{{Kind: music.ItemAlbum, ID: "100", Title: "New Album", Pin: &music.PinPlace{ID: "l.100"}}}
	a.setInLibrary(music.ItemAlbum, "100", false)
	if len(a.browses[albumsPage].page.Sections[0].Items) != 0 {
		t.Errorf("deleted album stayed in Library -> Albums")
	}
	if len(a.browses[music.PageRecentlyAdded].page.Sections[0].Items) != 0 {
		t.Errorf("deleted album stayed in Recently Added")
	}
	if len(a.browses[songsPage].page.Sections[0].Items) != 0 {
		t.Errorf("deleted album track stayed in Library -> Songs")
	}
	if len(a.pins) != 0 {
		t.Errorf("deleted album stayed in pins")
	}
	until(t, ch, func() bool { return !a.busy[itemKey(music.ItemAlbum, "100")] })

	// A refused add rolls back the optimistic cards and songs.
	failNext = true
	a.setInLibrary(music.ItemAlbum, "100", true)
	if len(a.browses[albumsPage].page.Sections[0].Items) != 1 {
		t.Fatal("optimistic add did not insert card")
	}
	until(t, ch, func() bool { return !a.busy[itemKey(music.ItemAlbum, "100")] })
	if len(a.browses[albumsPage].page.Sections[0].Items) != 0 || len(a.browses[songsPage].page.Sections[0].Items) != 0 {
		t.Errorf("refused add was not rolled back")
	}
}

// Creating a playlist updates All Playlists at once, keeps the added song
// visible without wiping lib.playlists[id], and drops a stale loadMine that
// started before creation.
func TestCreatePlaylistSyncsAllPlaylistsAndDropsStaleLoadMine(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.browses[music.PageAllPlaylists] = &browseData{at: time.Now(), page: &music.Browse{Sections: []music.Section{{Style: music.ShelfGrid}}}}

	releaseMine := make(chan struct{})
	mineCalls := 0
	fake(a).playlists = func() ([]music.Playlist, error) {
		mineCalls++
		if mineCalls == 1 {
			<-releaseMine
			return []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}, nil
		}
		return []music.Playlist{{ID: "p.new", Name: "Roadtrip", Mine: true}, {ID: "10", Name: "通勤", Mine: true}}, nil
	}
	fake(a).create = func(name string) (*music.Playlist, error) {
		return &music.Playlist{ID: "p.new", Name: name, Mine: true}, nil
	}
	releaseAdd := make(chan struct{})
	fake(a).addTo = func(pid string, songs []string) error {
		<-releaseAdd
		return nil
	}

	// Start a loadMine BEFORE creating the playlist.
	a.loadMine()

	tr := song("99", "New Song", "Artist")
	a.naming.open.Set(true)
	a.naming.name.Set("Roadtrip")
	a.naming.rename = ""
	a.naming.add = &tr
	a.submitName()
	// Run the CreatePlaylist callback.
	until(t, ch, func() bool { return a.playlists["p.new"] != nil })

	// All Playlists immediately has the new playlist, and the song is already on its page.
	items := a.browses[music.PageAllPlaylists].page.Sections[0].Items
	if !slices.ContainsFunc(items, func(it music.Item) bool { return it.ID == "p.new" }) {
		t.Errorf("All Playlists did not insert created playlist: %+v", items)
	}
	if len(a.playlists["p.new"].Tracks) != 1 || a.playlists["p.new"].Tracks[0].ID != "99" {
		t.Errorf("new playlist did not show added song optimistically: %+v", a.playlists["p.new"].Tracks)
	}
	if a.plAt["p.new"].IsZero() {
		t.Errorf("plAt was left zero on newly created playlist")
	}

	// Let the stale loadMine finish BEFORE addTo finishes: mineGen must drop it so p.new stays in sidebar.
	close(releaseMine)
	runPosts(ch)
	if a.editable("p.new") == nil {
		t.Errorf("stale loadMine wiped newly created playlist from lib.mine: %+v", a.mine)
	}
	close(releaseAdd)
	runPosts(ch)
}

// Saving or unsaving a catalog playlist keeps the catalog ID (pl.*) and
// library ID (p.*) in sync across the sidebar, All Playlists and its page.
func TestSaveAndUnsaveCatalogPlaylistSyncsCatalogAndLibraryIDs(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.saved = []music.Playlist{{ID: "p.saved", CatalogID: "pl.cat", Name: "Curated", Saved: true}}
	a.playlists["pl.cat"] = &music.Playlist{ID: "pl.cat", Name: "Curated", Saved: true}
	a.browses[music.PageAllPlaylists] = &browseData{at: time.Now(), page: &music.Browse{Sections: []music.Section{{Style: music.ShelfGrid, Items: []music.Item{
		{Kind: music.ItemPlaylist, ID: "p.saved", Title: "Curated", Playlist: &music.Playlist{ID: "p.saved", CatalogID: "pl.cat", Name: "Curated", Saved: true}},
	}}}}}
	fake(a).addToLibrary = func(kind, id string, on bool) error { return nil }
	fake(a).playlists = func() ([]music.Playlist, error) { return a.mine, nil }

	// Unsaving via the catalog ID removes p.saved from sidebar and All Playlists immediately.
	a.setInLibrary(music.ItemPlaylist, "pl.cat", false)
	if len(a.saved) != 0 {
		t.Errorf("p.saved stayed in lib.saved after unsaving pl.cat: %+v", a.saved)
	}
	if a.isSaved(a.playlists["pl.cat"]) {
		t.Errorf("pl.cat still reports saved after unsave")
	}
	if len(a.browses[music.PageAllPlaylists].page.Sections[0].Items) != 0 {
		t.Errorf("p.saved card stayed in All Playlists")
	}
	runPosts(ch)

	// Re-saving via catalog ID puts it back into lib.saved and All Playlists immediately.
	a.setInLibrary(music.ItemPlaylist, "pl.cat", true)
	if !slices.ContainsFunc(a.saved, func(s music.Playlist) bool { return s.ID == "pl.cat" || s.CatalogID == "pl.cat" }) {
		t.Errorf("re-saved playlist did not appear in lib.saved immediately")
	}
	if len(a.browses[music.PageAllPlaylists].page.Sections[0].Items) != 1 {
		t.Errorf("re-saved playlist did not appear in All Playlists immediately")
	}
}

// Renaming or deleting a pinned playlist updates or removes its sidebar pin at once.
func TestRenameAndDeletePinnedPlaylistSyncsPins(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.pins = []music.Item{{Kind: music.ItemPlaylist, ID: "11", Title: "睡前", Playlist: &music.Playlist{ID: "11", Name: "睡前", Mine: true}, Pin: &music.PinPlace{ID: "11"}}}
	fake(a).rename = func(id, name string) error { return nil }
	fake(a).remove = func(id string) error { return errors.New("offline") }

	a.naming.open.Set(true)
	a.naming.name.Set("助眠")
	a.naming.rename = "11"
	a.naming.add = nil
	a.submitName()
	if a.pins[0].Title != "助眠" || a.pins[0].Playlist.Name != "助眠" {
		t.Errorf("pinned playlist was not renamed immediately: %+v", a.pins[0])
	}

	// Deleting removes the pin immediately, and a refused delete restores it.
	a.deleting.id = "11"
	a.deleting.name = "助眠"
	a.deleting.open.Set(true)
	a.deleteChosen()
	if len(a.pins) != 0 {
		t.Fatalf("deleted playlist stayed pinned: %+v", a.pins)
	}
	until(t, ch, func() bool { return len(a.pins) == 1 })
}

// Liking a song before opening Favorite Songs does not shift the first page's
// offset from 0 to 1, and unliking updates Favorite Songs and Favorites Only
// Library Songs immediately.
func TestLikeBeforeOpeningFavoriteSongsLoadsOffsetZero(t *testing.T) {
	asked := make(chan int, 2)
	a := newTestApp()
	ch := posts(a)
	a.account = &music.Account{ID: "1"}
	favSongsPage := music.LibraryPage(music.PageLibrarySongs, music.LibraryView{Sort: music.LibrarySortAdded, Descending: true, Favorites: true})
	a.browses[favSongsPage] = &browseData{at: time.Now(), page: &music.Browse{Sections: []music.Section{{Style: music.ShelfList}}}}
	tr := song("42", "Star Song", "Artist")
	fake(a).like = func(id string, on bool) error { return nil }
	fake(a).liked = func(offset int) (*music.Page, error) {
		asked <- offset
		return &music.Page{Tracks: []music.Track{tr}}, nil
	}

	// Like BEFORE Favorite Songs has ever loaded.
	a.toggleLike(&tr)
	if len(a.likedList) != 0 {
		t.Fatalf("liking before Favorite Songs loaded polluted likedList: %d", len(a.likedList))
	}
	if len(a.browses[favSongsPage].page.Sections[0].Items) != 1 {
		t.Errorf("Favorites Only Songs did not show freshly liked song immediately")
	}
	runPost(t, ch)

	a.open(route{page: pageLiked})
	if off := wait(t, asked, "Favorite Songs load"); off != 0 {
		t.Fatalf("Favorite Songs requested offset %d, want 0", off)
	}
	runPost(t, ch)
	if len(a.likedList) != 1 || a.likedList[0].ID != "42" {
		t.Fatalf("likedList = %+v, want [42]", a.likedList)
	}

	// Unlike removes immediately from Favorite Songs and Favorites Only Songs.
	a.toggleLike(&tr)
	if len(a.likedList) != 0 || len(a.browses[favSongsPage].page.Sections[0].Items) != 0 {
		t.Errorf("unliked song stayed in likedList (%d) or Favorites Only (%d)", len(a.likedList), len(a.browses[favSongsPage].page.Sections[0].Items))
	}
}

// Favoriting and unfavoriting an album updates the Favorites Only albums page
// at once and rolls back on failure.
func TestFavoriteAlbumSyncsFavoritesOnlyPage(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.account = &music.Account{ID: "1"}
	favAlbumsPage := music.LibraryPage(music.PageLibraryAlbums, music.LibraryView{Sort: music.LibrarySortAdded, Descending: true, Favorites: true})
	a.browses[favAlbumsPage] = &browseData{at: time.Now(), page: &music.Browse{Sections: []music.Section{{Style: music.ShelfGrid}}}}
	al := music.Album{ID: "55", Name: "Fav Album", Saved: true}
	a.albums["55"] = &albumData{album: &music.AlbumPage{Album: al}}
	var failFav bool
	fake(a).favorite = func(kind, id string, on bool) error {
		if failFav {
			return errors.New("offline")
		}
		return nil
	}

	a.setFavorite(music.ItemAlbum, "55", true)
	if len(a.browses[favAlbumsPage].page.Sections[0].Items) != 1 {
		t.Fatalf("favorited album did not appear in Favorites Only immediately")
	}
	runPost(t, ch)

	failFav = true
	a.setFavorite(music.ItemAlbum, "55", false)
	if len(a.browses[favAlbumsPage].page.Sections[0].Items) != 0 {
		t.Fatalf("unfavorited album stayed in Favorites Only")
	}
	runPost(t, ch)
	if len(a.browses[favAlbumsPage].page.Sections[0].Items) != 1 {
		t.Errorf("refused unfavorite was not rolled back")
	}
}

// Pinning an item adds it to the sidebar pins immediately, and a stale
// loadPins that started earlier is dropped by pinGen.
func TestOptimisticPinDropsStaleLoadPins(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	releasePins := make(chan struct{})
	fake(a).pins = func() ([]music.Item, error) {
		<-releasePins
		return nil, nil
	}
	fake(a).pin = func(kind, id string, on bool) error { return nil }

	a.loadPins()
	a.setPinned(music.ItemPlaylist, "10", true)
	if a.pinnedAt(music.ItemPlaylist, "10") < 0 {
		t.Fatalf("pinning did not add playlist 10 to lib.pins immediately")
	}
	close(releasePins)
	// First post is the stale loadPins (must be dropped); do not let it wipe the optimistic pin.
	runPost(t, ch)
	if a.pinnedAt(music.ItemPlaylist, "10") < 0 {
		t.Errorf("stale loadPins wiped optimistic pin")
	}
}
