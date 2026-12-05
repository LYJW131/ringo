package applemusic

import (
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"ringo/internal/music"
)

// Creating a playlist and adding songs after a prior edit stay visible when
// Apple's list endpoints haven't caught up yet: previously CreatePlaylist was
// missing from Playlists() until Apple indexed it, and AddToPlaylist after a
// remove or move was hidden for editSettles by stale e.tracks.
func TestCreateAndAddToPlaylistReadYourWrites(t *testing.T) {
	const tracksBefore = `{"data":[
		{"id":"i.a","type":"library-songs","attributes":{"name":"A","playParams":{"id":"i.a","kind":"song","catalogId":"1"}}},
		{"id":"i.b","type":"library-songs","attributes":{"name":"B","playParams":{"id":"i.b","kind":"song","catalogId":"2"}}}]}`
	const tracksAfterAdd = `{"data":[
		{"id":"i.a","type":"library-songs","attributes":{"name":"A","playParams":{"id":"i.a","kind":"song","catalogId":"1"}}},
		{"id":"i.b","type":"library-songs","attributes":{"name":"B","playParams":{"id":"i.b","kind":"song","catalogId":"2"}}},
		{"id":"i.c","type":"library-songs","attributes":{"name":"C","playParams":{"id":"i.c","kind":"song","catalogId":"3"}}}]}`
	var added3 atomic.Bool

	ts := newTestSource(t, func(r *http.Request) *http.Response {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/me/library/playlists":
			return answer(201, `{"data":[{"id":"p.new","type":"library-playlists","attributes":{"name":"Fresh","canEdit":true,"canDelete":true}}]}`)
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/playlists":
			// Apple's list endpoint lags and still returns empty.
			return answer(200, `{"data":[]}`)
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/playlist-folders/p.playlistsroot/children":
			return answer(200, `{"data":[]}`)
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/playlists/p.new":
			return answer(200, `{"data":[{"id":"p.new","type":"library-playlists","attributes":{"name":"Fresh","canEdit":true,"canDelete":true}}]}`)
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/playlists/p.new/tracks":
			if added3.Load() {
				return answer(200, tracksAfterAdd)
			}
			return answer(200, tracksBefore)
		case r.Method == "DELETE" && r.URL.Path == "/v1/me/library/playlists/p.new/tracks":
			return answer(204, nil)
		case r.Method == "POST" && r.URL.Path == "/v1/me/library/playlists/p.new/tracks":
			added3.Store(true)
			return answer(204, nil)
		}
		return answer(404, "")
	})
	ts.storage.set(userTokenKey, "token")
	ts.storage.set(storefrontKey, "us")

	pl, err := ts.CreatePlaylist("Fresh")
	if err != nil || pl.ID != "p.new" {
		t.Fatalf("CreatePlaylist: %+v %v", pl, err)
	}
	lists, err := ts.Playlists()
	if err != nil || !slices.ContainsFunc(lists, func(p music.Playlist) bool { return p.ID == "p.new" && p.Name == "Fresh" }) {
		t.Fatalf("Playlists() omitted newly created playlist: %+v %v", lists, err)
	}
	all, err := ts.Browse(music.PageAllPlaylists)
	if err != nil || len(all.Sections) == 0 || !slices.ContainsFunc(all.Sections[0].Items, func(it music.Item) bool { return it.ID == "p.new" }) {
		t.Fatalf("All Playlists omitted newly created playlist: %+v %v", all, err)
	}

	// Remove song 1 (sets e.tracks = [i.b]), then add song 3.
	if err := ts.RemoveFromPlaylist("p.new", []string{"1"}); err != nil {
		t.Fatalf("RemoveFromPlaylist: %v", err)
	}
	if err := ts.AddToPlaylist("p.new", []string{"3"}); err != nil {
		t.Fatalf("AddToPlaylist: %v", err)
	}
	got, err := ts.Playlist("p.new")
	if err != nil {
		t.Fatalf("Playlist: %v", err)
	}
	var ids []string
	for _, tr := range got.Tracks {
		ids = append(ids, tr.ID)
	}
	if !slices.Equal(ids, []string{"2", "3"}) {
		t.Errorf("tracks after remove+add = %v, want [2 3]", ids)
	}
}

// Saving and unsaving a catalog playlist update Playlists(), All Playlists and
// Playlist().Saved immediately even while Apple's list endpoints lag behind.
func TestSaveUnsavePlaylistReadYourWrites(t *testing.T) {
	var serverHasSaved atomic.Bool
	ts := newTestSource(t, func(r *http.Request) *http.Response {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/me/library" && r.URL.Query().Get("ids[playlists]") == "pl.cat":
			return answer(200, map[string]any{
				"data": []any{map[string]any{"id": "p.saved", "type": "library-playlists"}},
				"meta": map[string]any{"operation": map[string]any{"playlists": map[string]any{
					"pl.cat": []any{map[string]any{"id": "p.saved", "type": "library-playlists"}},
				}}},
			})
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/playlists/p.saved":
			return answer(200, map[string]any{"data": []any{map[string]any{
				"id": "p.saved", "type": "library-playlists",
				"attributes": map[string]any{"name": "Curated", "canEdit": false, "playParams": map[string]any{"id": "p.saved", "kind": "playlist", "globalId": "pl.cat"}},
			}}})
		case r.Method == "DELETE" && r.URL.Path == "/v1/me/library/playlists/p.saved":
			return answer(204, nil)
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/playlists":
			if serverHasSaved.Load() {
				return answer(200, map[string]any{"data": []any{map[string]any{
					"id": "p.saved", "type": "library-playlists",
					"attributes": map[string]any{"name": "Curated", "canEdit": false, "playParams": map[string]any{"id": "p.saved", "kind": "playlist", "globalId": "pl.cat"}},
				}}})
			}
			return answer(200, `{"data":[]}`)
		case r.Method == "GET" && r.URL.Path == "/v1/catalog/us/playlists/pl.cat":
			return answer(200, map[string]any{"data": []any{map[string]any{
				"id": "pl.cat", "type": "playlists",
				"attributes":    map[string]any{"name": "Curated"},
				"relationships": map[string]any{"tracks": map[string]any{"data": []any{}}},
			}}})
		}
		return answer(404, "")
	})
	ts.storage.set(userTokenKey, "token")
	ts.storage.set(storefrontKey, "us")

	// Save while Apple's /library/playlists still returns empty.
	if err := ts.AddToLibrary(music.ItemPlaylist, "pl.cat", true); err != nil {
		t.Fatalf("save: %v", err)
	}
	lists, err := ts.Playlists()
	if err != nil || !slices.ContainsFunc(lists, func(p music.Playlist) bool { return p.ID == "p.saved" && p.CatalogID == "pl.cat" }) {
		t.Fatalf("Playlists() omitted newly saved playlist: %+v %v", lists, err)
	}
	if pl, err := ts.Playlist("pl.cat"); err != nil || !pl.Saved {
		t.Errorf("Playlist(pl.cat) saved=%v err=%v, want true", pl != nil && pl.Saved, err)
	}

	// Now Apple lists it, and the listener unsaves it while Apple still returns it.
	serverHasSaved.Store(true)
	if err := ts.AddToLibrary(music.ItemPlaylist, "pl.cat", false); err != nil {
		t.Fatalf("unsave: %v", err)
	}
	lists, err = ts.Playlists()
	if err != nil || len(lists) != 0 {
		t.Fatalf("Playlists() still listed unsaved playlist: %+v %v", lists, err)
	}
	if pl, err := ts.Playlist("pl.cat"); err != nil || pl.Saved {
		t.Errorf("Playlist(pl.cat) saved=%v err=%v, want false", pl != nil && pl.Saved, err)
	}
}

// Library album cards carry Saved=true and CatalogID, and adding/removing an
// album or liking/unliking a song is reflected immediately in library pages
// even when Apple's list endpoints return stale data.
func TestAlbumAndSongLibraryReadYourWrites(t *testing.T) {
	var serverHasAlbum atomic.Bool
	ts := newTestSource(t, func(r *http.Request) *http.Response {
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/catalog/us/albums/100":
			return answer(200, map[string]any{"data": []any{map[string]any{
				"id": "100", "type": "albums",
				"attributes": map[string]any{"name": "Blue", "artistName": "Artist"},
				"relationships": map[string]any{"tracks": map[string]any{"data": []any{
					map[string]any{"id": "200", "type": "songs", "attributes": map[string]any{"name": "Track 1", "playParams": map[string]any{"id": "200", "kind": "song"}}},
				}}},
			}}})
		case r.Method == "POST" && r.URL.Path == "/v1/me/library" && r.URL.Query().Get("ids[albums]") == "100":
			return answer(200, map[string]any{
				"data": []any{map[string]any{"id": "l.100", "type": "library-albums"}},
				"meta": map[string]any{"operation": map[string]any{"albums": map[string]any{
					"100": []any{map[string]any{"id": "l.100", "type": "library-albums"}},
				}}},
			})
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/albums/l.100/tracks":
			return answer(200, map[string]any{"data": []any{
				map[string]any{"id": "i.200", "type": "library-songs", "attributes": map[string]any{"name": "Track 1", "playParams": map[string]any{"id": "i.200", "kind": "song", "catalogId": "200"}}},
			}})
		case r.Method == "DELETE" && (r.URL.Path == "/v1/me/library/songs/i.200" || r.URL.Path == "/v1/me/library/albums/l.100"):
			return answer(204, nil)
		case r.Method == "GET" && (r.URL.Path == "/v1/me/library/albums" || r.URL.Path == "/v1/me/library/recently-added"):
			if serverHasAlbum.Load() {
				return answer(200, map[string]any{
					"data": []any{map[string]any{"id": "l.100", "type": "library-albums"}},
					"resources": map[string]any{
						"library-albums": map[string]any{
							"l.100": map[string]any{
								"id": "l.100", "type": "library-albums",
								"attributes":    map[string]any{"name": "Blue", "artistName": "Artist"},
								"relationships": map[string]any{"catalog": map[string]any{"data": []any{map[string]any{"id": "100", "type": "albums"}}}},
							},
						},
					},
				})
			}
			return answer(200, `{"data":[]}`)
		case r.Method == "PUT" && r.URL.Path == "/v1/me/ratings/songs/200":
			return answer(200, `{}`)
		case r.Method == "DELETE" && r.URL.Path == "/v1/me/ratings/songs/200":
			return answer(204, nil)
		case r.Method == "POST" && r.URL.Path == "/v1/me/library" && r.URL.Query().Get("ids[songs]") == "200":
			return answer(200, map[string]any{
				"data": []any{map[string]any{"id": "i.200", "type": "library-songs"}},
			})
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/playlists":
			return answer(200, `{"data":[]}`)
		case r.Method == "GET" && r.URL.Path == "/v1/me/library/songs":
			return answer(200, `{"data":[]}`)
		}
		return answer(404, "")
	})
	ts.storage.set(userTokenKey, "token")
	ts.storage.set(storefrontKey, "us")

	// Load catalog album first (populates knownAlbums/knownTracks).
	if _, err := ts.Album("100"); err != nil {
		t.Fatalf("Album(100): %v", err)
	}
	// Add album while Apple's list endpoints still return empty.
	if err := ts.AddToLibrary(music.ItemAlbum, "100", true); err != nil {
		t.Fatalf("AddToLibrary album true: %v", err)
	}
	laPage := music.LibraryPage(music.PageLibraryAlbums, music.LibraryView{Sort: music.LibrarySortAdded, Descending: true})
	b, err := ts.Browse(laPage)
	if err != nil || len(b.Sections) == 0 || len(b.Sections[0].Items) != 1 || b.Sections[0].Items[0].Title != "Blue" {
		t.Fatalf("LibraryAlbums omitted added album: %+v %v", b, err)
	}
	ra, err := ts.Browse(music.PageRecentlyAdded)
	if err != nil || len(ra.Sections) == 0 || len(ra.Sections[0].Items) != 1 {
		t.Fatalf("RecentlyAdded omitted added album: %+v %v", ra, err)
	}

	// Once Apple returns the library album, check it has Saved=true and CatalogID="100".
	serverHasAlbum.Store(true)
	ts.forget("library")
	b, err = ts.Browse(laPage)
	if err != nil || len(b.Sections[0].Items) != 1 {
		t.Fatalf("LibraryAlbums from server: %+v %v", b, err)
	}
	al := b.Sections[0].Items[0].Album
	if al == nil || al.ID != "l.100" || al.CatalogID != "100" || !al.Saved {
		t.Fatalf("library album card = %+v, want ID=l.100 CatalogID=100 Saved=true", al)
	}

	// Remove album while Apple's list still returns l.100.
	if err := ts.AddToLibrary(music.ItemAlbum, "100", false); err != nil {
		t.Fatalf("AddToLibrary album false: %v", err)
	}
	b, err = ts.Browse(laPage)
	if err != nil || len(b.Sections[0].Items) != 0 {
		t.Fatalf("LibraryAlbums still showed deleted album: %+v %v", b, err)
	}

	// Like song while Apple's Liked(0) still returns empty.
	if err := ts.Like("200", true); err != nil {
		t.Fatalf("Like true: %v", err)
	}
	liked, err := ts.Liked(0)
	if err != nil || len(liked.Tracks) != 1 || liked.Tracks[0].ID != "200" {
		t.Fatalf("Liked(0) omitted freshly liked song: %+v %v", liked, err)
	}
	if err := ts.Like("200", false); err != nil {
		t.Fatalf("Like false: %v", err)
	}
	liked, err = ts.Liked(0)
	if err != nil || len(liked.Tracks) != 0 {
		t.Fatalf("Liked(0) still showed unliked song: %+v %v", liked, err)
	}
}
