package applemusic

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// The listener's library: what they played lately, their songs, albums and
// playlists, and what they favorite.

// listKept is how long what can't tell when it changed is kept: favorites, albums, stations.
const listKept = 10 * time.Minute

// What the source knows of the listener's playlists: as last listed, each
// with when it last changed, which tells whether a playlist fetched before is
// still as it was; and Favorite Songs, the playlist Apple keeps of the songs
// they favorite, which can't be deleted and isn't in the catalog.
type libraryState struct {
	changed map[string]string
	// favoritesKnown says the list was read since the listener signed in;
	// favoritesID is then Favorite Songs' ID, or "" when there's none.
	favoritesKnown bool
	favoritesID    string
}

// forgetLibrary forgets what was kept of the listener, who signed out or in.
func (s *Source) forgetLibrary() {
	s.forgetAll()
	s.resetPlaybackResolver()
	s.libMu.Lock()
	s.lib = libraryState{changed: map[string]string{}}
	s.edits = nil
	s.libIDs = nil
	s.catIDs = nil
	s.libChanges = nil
	if s.knownTracks != nil {
		s.knownTracks.clear()
	}
	if s.knownAlbums != nil {
		s.knownAlbums.clear()
	}
	if s.albumTracks != nil {
		s.albumTracks.clear()
	}
	s.libMu.Unlock()
	s.subMu.Lock()
	s.subscribed = nil
	s.subMu.Unlock()
	s.pinMu.Lock()
	s.pinned = nil
	s.pinMu.Unlock()
}

// libChange is a recent library or favorite mutation that Apple's API may not
// reflect on subsequent list reads for a few seconds.
type libChange struct {
	at    time.Time
	inLib *bool
	fav   *bool
}

func libPairKey(kind, id string) string { return kind + "\x00" + id }

func boolPtr(v bool) *bool { return &v }

func (s *Source) noteTrack(tr music.Track) {
	if tr.ID == "" || s.knownTracks == nil {
		return
	}
	s.libMu.Lock()
	s.knownTracks.set(tr.ID, tr)
	s.knownTracks.trim(256)
	s.libMu.Unlock()
}

func (s *Source) knownTrack(id string) (music.Track, bool) {
	if id == "" || s.knownTracks == nil {
		return music.Track{}, false
	}
	s.libMu.Lock()
	defer s.libMu.Unlock()
	return s.knownTracks.get(id)
}

func (s *Source) noteAlbum(al music.Album) {
	if al.ID == "" || s.knownAlbums == nil {
		return
	}
	s.libMu.Lock()
	s.knownAlbums.set(al.ID, al)
	if al.CatalogID != "" {
		s.knownAlbums.set(al.CatalogID, al)
	}
	s.knownAlbums.trim(256)
	s.libMu.Unlock()
}

func (s *Source) knownAlbum(id string) (music.Album, bool) {
	if id == "" || s.knownAlbums == nil {
		return music.Album{}, false
	}
	s.libMu.Lock()
	defer s.libMu.Unlock()
	return s.knownAlbums.get(id)
}

func (s *Source) noteAlbumTracks(albumID string, songs []music.Track) {
	if albumID == "" || s.albumTracks == nil || len(songs) == 0 {
		return
	}
	ids := make([]string, 0, len(songs))
	for _, tr := range songs {
		if tr.ID != "" && !tr.Unavailable {
			ids = append(ids, tr.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	s.libMu.Lock()
	s.albumTracks.set(albumID, ids)
	s.albumTracks.trim(64)
	s.libMu.Unlock()
}

func (s *Source) knownAlbumTracks(albumID string) []string {
	if albumID == "" || s.albumTracks == nil {
		return nil
	}
	s.libMu.Lock()
	defer s.libMu.Unlock()
	ids, _ := s.albumTracks.get(albumID)
	return slices.Clone(ids)
}

func (s *Source) noteLibraryID(kind, catalogID, libraryID string) {
	if kind == "" || catalogID == "" || libraryID == "" || catalogID == libraryID {
		return
	}
	s.libMu.Lock()
	if s.libIDs == nil {
		s.libIDs = map[string]string{}
	}
	if s.catIDs == nil {
		s.catIDs = map[string]string{}
	}
	s.libIDs[libPairKey(kind, catalogID)] = libraryID
	s.catIDs[libPairKey(kind, libraryID)] = catalogID
	s.libMu.Unlock()
}

func (s *Source) libraryIDOf(kind, id string) string {
	s.libMu.Lock()
	defer s.libMu.Unlock()
	return s.libIDs[libPairKey(kind, id)]
}

func (s *Source) catalogIDOf(kind, id string) string {
	s.libMu.Lock()
	defer s.libMu.Unlock()
	return s.catIDs[libPairKey(kind, id)]
}

func (s *Source) noteLibChange(kind, id string, inLib, fav *bool) {
	if kind == "" || id == "" {
		return
	}
	now := s.clk.Now()
	s.libMu.Lock()
	defer s.libMu.Unlock()
	if s.libChanges == nil {
		s.libChanges = map[string]*libChange{}
	}
	ids := []string{id}
	if libID := s.libIDs[libPairKey(kind, id)]; libID != "" && libID != id {
		ids = append(ids, libID)
	}
	if catID := s.catIDs[libPairKey(kind, id)]; catID != "" && catID != id {
		ids = append(ids, catID)
	}
	for _, x := range ids {
		key := libPairKey(kind, x)
		c := s.libChanges[key]
		if c == nil || now.Sub(c.at) > editSettles {
			c = &libChange{}
			s.libChanges[key] = c
		}
		if inLib != nil {
			v := *inLib
			c.inLib = &v
		}
		if fav != nil {
			v := *fav
			c.fav = &v
		}
		c.at = now
	}
}

func (s *Source) libChangeOf(kind, id string) *libChange {
	if kind == "" || id == "" {
		return nil
	}
	now := s.clk.Now()
	s.libMu.Lock()
	defer s.libMu.Unlock()
	key := libPairKey(kind, id)
	c := s.libChanges[key]
	if c == nil {
		return nil
	}
	if now.Sub(c.at) > editSettles {
		delete(s.libChanges, key)
		return nil
	}
	cp := *c
	return &cp
}

func (s *Source) applyAlbumOverlay(a *music.Album) {
	for _, id := range []string{a.ID, a.CatalogID} {
		if c := s.libChangeOf(music.ItemAlbum, id); c != nil {
			if c.inLib != nil {
				a.Saved = *c.inLib
			}
			if c.fav != nil {
				a.Favorite = *c.fav
			}
		}
	}
}

func (s *Source) applyPlaylistOverlay(p *music.Playlist) {
	for _, id := range []string{p.ID, p.CatalogID} {
		if c := s.libChangeOf(music.ItemPlaylist, id); c != nil {
			if c.inLib != nil && !p.Mine && !p.Fixed {
				p.Saved = *c.inLib
			}
			if c.fav != nil {
				p.Favorite = *c.fav
			}
		}
	}
}

func (s *Source) applyArtistOverlay(a *music.Artist) {
	if c := s.libChangeOf(music.ItemArtist, a.ID); c != nil && c.fav != nil {
		a.Favorite = *c.fav
	}
}

func (s *Source) applyTrackOverlays(songs []music.Track) {
	for i := range songs {
		kind := music.ItemSong
		if songs[i].Video {
			kind = music.ItemVideo
		}
		if c := s.libChangeOf(kind, songs[i].ID); c != nil && c.inLib != nil {
			songs[i].Saved = *c.inLib
			songs[i].SavedKnown = true
		}
	}
}

// applyLikedOverlay reconciles recent song like/unlike mutations onto the
// first page of Favorite Songs while Apple catches up.
func (s *Source) applyLikedOverlay(page *music.Page) *music.Page {
	now := s.clk.Now()
	type addedSong struct {
		id string
		at time.Time
	}
	s.libMu.Lock()
	var added []addedSong
	removed := map[string]bool{}
	for key, c := range s.libChanges {
		kind, id, ok := strings.Cut(key, "\x00")
		if !ok || kind != music.ItemSong || c.fav == nil {
			continue
		}
		if now.Sub(c.at) > editSettles {
			delete(s.libChanges, key)
			continue
		}
		if *c.fav {
			added = append(added, addedSong{id: id, at: c.at})
		} else {
			removed[id] = true
		}
	}
	s.libMu.Unlock()
	if len(added) == 0 && len(removed) == 0 {
		return page
	}
	sort.Slice(added, func(i, j int) bool { return added[i].at.After(added[j].at) })
	out := *page
	seen := make(map[string]bool, len(page.Tracks))
	tracks := make([]music.Track, 0, len(page.Tracks)+len(added))
	for _, tr := range page.Tracks {
		if removed[tr.ID] {
			continue
		}
		seen[tr.ID] = true
		tracks = append(tracks, tr)
	}
	var prepend []music.Track
	for _, a := range added {
		if seen[a.id] {
			continue
		}
		if tr, ok := s.knownTrack(a.id); ok {
			tr.Saved, tr.SavedKnown = true, true
			prepend = append(prepend, tr)
			seen[a.id] = true
		}
	}
	if len(prepend) > 0 {
		tracks = append(prepend, tracks...)
	}
	out.Tracks = tracks
	if out.Total > 0 {
		delta := len(tracks) - len(page.Tracks)
		out.Total = max(0, out.Total+delta)
	}
	return &out
}

func (s *Source) favorites() (id string, known bool) {
	s.libMu.Lock()
	defer s.libMu.Unlock()
	return s.lib.favoritesID, s.lib.favoritesKnown
}

// libraryPlaylists is the listener's playlists, Favorite Songs among them, from Apple.
func (s *Source) libraryPlaylists(ahead bool) ([]*resource, error) {
	// The app's own ask always goes to Apple: the list is what says what changed.
	maxAge := time.Duration(0)
	if ahead {
		maxAge = time.Minute
	}
	return kept(s, "playlists", freshness{maxAge: maxAge}, func(pause func()) ([]*resource, error) {
		lists, err := s.allPages("/v1/me/library/playlists", params{"limit": "100"}, 500, pause)
		if err != nil {
			return nil, err
		}
		st := libraryState{changed: map[string]string{}, favoritesKnown: true}
		for _, p := range lists {
			if p == nil {
				continue
			}
			a := p.Attrs()
			if a.LastModifiedDate != "" {
				st.changed[p.ID] = a.LastModifiedDate
			}
			if a.CanDelete != nil && !*a.CanDelete && !a.HasCatalog {
				st.favoritesID = p.ID
			}
		}
		s.libMu.Lock()
		s.lib = st
		s.libMu.Unlock()
		return lists, nil
	}, ahead)
}

// playlistFreshness is how a library playlist fetched before stays good: as long as it hasn't changed.
func (s *Source) playlistFreshness(id string) freshness {
	s.libMu.Lock()
	defer s.libMu.Unlock()
	if v := s.lib.changed[id]; v != "" {
		return freshness{version: v, maxAge: forever}
	}
	return freshness{maxAge: listKept}
}

// recentlyChanged is the listener's playlists by when they last changed, the latest first, but Favorite Songs.
func (s *Source) recentlyChanged() []string {
	s.libMu.Lock()
	defer s.libMu.Unlock()
	var ids []string
	for id := range s.lib.changed {
		if id != s.lib.favoritesID {
			ids = append(ids, id)
		}
	}
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := s.lib.changed[ids[i]], s.lib.changed[ids[j]]
		if a != b {
			return a > b
		}
		return ids[i] < ids[j]
	})
	return ids
}

func (s *Source) recentTracks() ([]music.Track, error) {
	out := []music.Track{}
	for offset := 0; offset < 50; offset += 10 {
		b, err := s.me("/recent/played/tracks", params{"limit": "10", "offset": strconv.Itoa(offset), "types": "songs,library-songs"}, reqOpts{})
		if err != nil {
			return nil, err
		}
		out = append(out, s.songsOf(b.Data)...)
		if b.Next == "" {
			break
		}
	}
	return out, nil
}

// recent is what the app lists in place of home, when it has nothing, and
// loads as it loads home.
func (s *Source) recent() ([]music.Track, error) {
	tracks, err := s.recentTracks()
	if err != nil {
		return nil, err
	}
	s.shown(tracks)
	return tracks, nil
}

// Liked songs are Favorite Songs, newest first, as Apple's apps list them.
// Liking a song favorites it, as the star in Apple's apps does, which puts it
// in Favorite Songs and the library. An account without Favorite Songs lists
// its library's songs.

func (s *Source) liked(offset int, ahead bool) (*music.Page, error) {
	return s.likedPage(offset, ahead, !ahead)
}

// likedPage is liked, whose songs are worked out to play if work.
func (s *Source) likedPage(offset int, ahead, work bool) (*music.Page, error) {
	if _, known := s.favorites(); !known {
		if _, err := s.libraryPlaylists(ahead); err != nil {
			return nil, err
		}
	}
	favorites, _ := s.favorites()
	version := ""
	if favorites != "" {
		s.libMu.Lock()
		version = s.lib.changed[favorites]
		s.libMu.Unlock()
	}
	page, err := kept(s, "liked:"+strconv.Itoa(offset), freshness{version: version, maxAge: listKept}, func(func()) (*music.Page, error) {
		path := "/library/songs"
		if favorites != "" {
			path = "/library/playlists/" + favorites + "/tracks"
		}
		// The first part comes alone, to show at once; those after it, a few
		// together, as a library's lists go on (libraryParts).
		parts := 1
		if offset > 0 {
			parts = libraryParts
		}
		return s.likedParts(path, offset, parts)
	}, ahead)
	if err != nil {
		return nil, err
	}
	if offset == 0 && !ahead {
		page = s.applyLikedOverlay(page)
	}
	if work {
		s.prefetch(page.Tracks, nil)
	}
	return page, nil
}

// likedPart is how many songs of Favorite Songs one request gives, the most
// Apple gives to one.
const likedPart = 100

// likedTotal is how many favorite songs Apple last said there were in all,
// as the first part of them came, or 0 before it has, or since the listener
// liked or unliked a song, which makes it out of date.
func (s *Source) likedTotal() int {
	s.keptMu.Lock()
	defer s.keptMu.Unlock()
	if e, _ := s.entries.get("liked:0"); e != nil {
		if p, ok := e.value.(*music.Page); ok {
			return p.Total
		}
	}
	return 0
}

// likedParts is parts parts of the favorite songs at path from offset, asked
// for together and joined. The first is the page's; if one after it fails, the
// page ends before it, with more to come, and the next ask begins there. A
// part past the end of the list isn't asked for where the total is known, and
// where it isn't comes empty.
func (s *Source) likedParts(path string, offset, parts int) (*music.Page, error) {
	total := s.likedTotal()
	var offsets []int
	for i := range parts {
		from := offset + i*likedPart
		if i > 0 && total > 0 && from >= total {
			break
		}
		offsets = append(offsets, from)
	}
	got := make([]*body, len(offsets))
	errs := make([]error, len(offsets))
	var wg sync.WaitGroup
	for i, from := range offsets {
		wg.Go(func() {
			p := params{"limit": strconv.Itoa(likedPart), "include": "catalog"}
			if from > 0 {
				p["offset"] = strconv.Itoa(from)
			}
			got[i], errs[i] = s.me(path, p, reqOpts{})
			if errors.Is(errs[i], music.ErrUnavailable) {
				got[i], errs[i] = &body{}, nil // none yet
			}
		})
	}
	wg.Wait()
	if errs[0] != nil {
		return nil, errs[0]
	}
	page := &music.Page{Total: total}
	for i, b := range got {
		if errs[i] != nil {
			page.More = true
			break
		}
		page.Tracks = append(page.Tracks, s.songsOf(b.Data)...)
		if n := b.Total(); n > 0 {
			page.Total = n
		}
		page.More = b.Next != ""
		if !page.More {
			break
		}
	}
	return page, nil
}

// ratingsOf is where a song's rating is: an upload, known by its library ID,
// is rated as a library song.
func ratingsOf(id string) string {
	if isLibrarySong(id) {
		return "/ratings/library-songs"
	}
	return "/ratings/songs"
}

func (s *Source) isLiked(ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	byKind := map[string][]string{}
	for _, id := range ids {
		out[id] = false
		if isCatalogID(id) || isLibrarySong(id) {
			byKind[ratingsOf(id)] = append(byKind[ratingsOf(id)], id)
		}
	}
	if !s.signedIn() {
		return out, nil
	}
	for path, some := range byKind {
		for i := 0; i < len(some); i += 100 {
			b, err := s.me(path, params{"ids": strings.Join(some[i:min(i+100, len(some))], ",")}, reqOpts{})
			if err != nil {
				return nil, err
			}
			for _, r := range b.Data {
				if r != nil {
					out[r.ID] = r.Attrs().Value == 1
				}
			}
		}
	}
	for _, id := range ids {
		if c := s.libChangeOf(music.ItemSong, id); c != nil && c.fav != nil {
			out[id] = *c.fav
		}
	}
	return out, nil
}

func (s *Source) like(id string, on bool) error {
	if !isCatalogID(id) && !isLibrarySong(id) {
		return fail("unsupported", "")
	}
	if on {
		if _, err := s.me(ratingsOf(id)+"/"+id, nil, reqOpts{method: "PUT", body: map[string]any{"type": "rating", "attributes": map[string]any{"value": 1}}}); err != nil {
			return err
		}
		if isCatalogID(id) {
			if b, err := s.me("/library", params{"ids[songs]": id, "representation": "ids"}, reqOpts{method: "POST"}); err == nil {
				if own := operationID(b, "songs", id); own != "" {
					s.noteLibraryID(music.ItemSong, id, own)
				}
			}
			s.forget("recentlyAdded")
		}
		s.noteLibChange(music.ItemSong, id, boolPtr(true), boolPtr(true))
	} else {
		if _, err := s.me(ratingsOf(id)+"/"+id, nil, reqOpts{method: "DELETE"}); err != nil {
			return err
		}
		s.noteLibChange(music.ItemSong, id, nil, boolPtr(false))
	}
	s.forget("liked:")
	s.forget("library")
	if favorites, _ := s.favorites(); favorites != "" {
		s.forget("playlist:" + favorites)
	} else if on {
		// Liking the first song creates the Favorite Songs playlist on Apple's side.
		s.libMu.Lock()
		s.lib.favoritesKnown = false
		s.libMu.Unlock()
	}
	return nil
}

var catalogOrPlaylistID = regexp.MustCompile(`^(\d+|pl\.[\w.-]+)$`)

// inLibrary is the library's own resource for what of the catalog is in the library.
func (s *Source) inLibrary(typ, id string) *resource {
	own, _, _ := s.personal(typ, id)
	return own
}

// inLibraryOf says which songs, music videos or albums of ids are in the
// library, a hundred to a request, as the web player asks for its rows' "in
// library" state: the catalog's resources by ID, with nothing but
// inLibrary. Those that aren't come with it false, or without it, and those
// the storefront doesn't have don't come at all. The library's own IDs are
// in it.
func (s *Source) inLibraryOf(kind string, ids []string) (map[string]bool, error) {
	if kind != music.ItemSong && kind != music.ItemVideo && kind != music.ItemAlbum {
		return nil, fail("unsupported", "")
	}
	typ := catalogTypes[kind]
	out := make(map[string]bool, len(ids))
	var ask []string
	for _, id := range ids {
		switch {
		case isCatalogID(id):
			ask = append(ask, id)
		case isLibrarySong(id), kind == music.ItemAlbum && strings.HasPrefix(id, "l."):
			out[id] = true
		}
	}
	if !s.signedIn() {
		return out, nil
	}
	for i := 0; i < len(ask); i += 100 {
		b, err := s.catalog("", params{"ids[" + typ + "]": strings.Join(ask[i:min(i+100, len(ask))], ","), "fields[" + typ + "]": "inLibrary", "omit[resource]": "autos"})
		if err != nil {
			return nil, err
		}
		for _, r := range b.Data {
			if r != nil && r.Attrs().InLibrary {
				out[r.ID] = true
			}
		}
	}
	for _, id := range ids {
		if c := s.libChangeOf(kind, id); c != nil && c.inLib != nil {
			out[id] = *c.inLib
		}
	}
	return out, nil
}

// askInLibrary has a page's songs say whether they're in the library, which
// Apple adds to their attributes for an extend asked of songs, and reports
// whether it did: signed out, there's no library to ask about.
func (s *Source) askInLibrary(p params) bool {
	if !s.signedIn() {
		return false
	}
	p["extend[songs]"] = "extendedAssetUrls,inLibrary"
	return true
}

// libraryKnown marks songs as having said whether they're in the library,
// if they were asked.
func libraryKnown(songs []music.Track, asked bool) {
	for i := range songs {
		songs[i].SavedKnown = songs[i].SavedKnown || asked
	}
}

// personal is what the listener has of what of the catalog: its library's
// own resource, if it's in the library, and whether it's a favorite. Apple
// answers these only when the fields are asked for by name.
func (s *Source) personal(typ, id string) (own *resource, favorite bool, err error) {
	if !s.signedIn() || !catalogOrPlaylistID.MatchString(id) {
		return nil, false, nil
	}
	b, err := s.catalog("/"+typ+"/"+id, params{"relate": "library", "fields[" + typ + "]": "inFavorites,inLibrary"})
	if err != nil {
		return nil, false, err
	}
	if len(b.Data) == 0 || b.Data[0] == nil {
		return nil, false, nil
	}
	favorite = b.Data[0].Attrs().InFavorites
	if d := b.Data[0].Related("library").Data; len(d) > 0 {
		return d[0], favorite, nil
	}
	return nil, favorite, nil
}

func (s *Source) saveAlbum(id string, on bool) error {
	s.forget("recentlyAdded")
	s.forget("library")
	if on {
		postID := id
		if strings.HasPrefix(id, "l.") {
			if cat := s.catalogIDOf(music.ItemAlbum, id); cat != "" {
				postID = cat
			}
		}
		b, err := s.me("/library", params{"ids[albums]": postID, "representation": "ids"}, reqOpts{method: "POST"})
		if err != nil {
			return err
		}
		if own := operationID(b, "albums", postID); own != "" {
			s.noteLibraryID(music.ItemAlbum, postID, own)
		}
		s.noteLibChange(music.ItemAlbum, postID, boolPtr(true), nil)
		if id != postID {
			s.noteLibChange(music.ItemAlbum, id, boolPtr(true), nil)
		}
		for _, sid := range s.knownAlbumTracks(postID) {
			s.noteLibChange(music.ItemSong, sid, boolPtr(true), nil)
		}
		return nil
	}
	own := id
	catID := ""
	if !strings.HasPrefix(id, "l.") {
		catID = id
		own = s.libraryIDOf(music.ItemAlbum, id)
		if own == "" {
			if r := s.inLibrary("albums", id); r != nil {
				own = r.ID
				s.noteLibraryID(music.ItemAlbum, id, own)
			}
		}
	} else {
		catID = s.catalogIDOf(music.ItemAlbum, id)
	}
	if own == "" {
		s.noteLibChange(music.ItemAlbum, id, boolPtr(false), nil)
		return nil
	}
	// Its songs first: Apple answers 204 for an album taken out with its
	// songs still in the library, and goes on listing it, as it lists an
	// album for the songs of it the library holds. An album just added may
	// briefly answer 404 for /tracks before Apple finishes indexing it.
	songs, err := s.allPages("/v1/me/library/albums/"+own+"/tracks", nil, 1000, nil)
	if errors.Is(err, music.ErrUnavailable) {
		songs, err = nil, nil
	}
	if err != nil {
		return err
	}
	// An album with songs the listener uploaded stays: those deleted
	// couldn't be added back. Its menu on a card, which doesn't know, still
	// offers it.
	for _, song := range songs {
		if uploaded(song) {
			return fail("unsupported", uploadsStay())
		}
	}
	for _, song := range songs {
		if song.Type != "library-songs" {
			continue
		}
		if _, err := s.me("/library/songs/"+song.ID, nil, reqOpts{method: "DELETE"}); err != nil && !errors.Is(err, music.ErrUnavailable) {
			return err
		}
		s.noteLibChange(music.ItemSong, songID(song), boolPtr(false), nil)
	}
	if len(songs) == 0 && catID != "" {
		// If /tracks wasn't indexed yet, still delete any song whose library ID
		// we already know and mark all known tracks of the album removed.
		for _, sid := range s.knownAlbumTracks(catID) {
			if libSong := s.libraryIDOf(music.ItemSong, sid); libSong != "" {
				_, _ = s.me("/library/songs/"+libSong, nil, reqOpts{method: "DELETE"})
			}
			s.noteLibChange(music.ItemSong, sid, boolPtr(false), nil)
		}
	}
	if _, err := s.me("/library/albums/"+own, nil, reqOpts{method: "DELETE"}); err != nil && !errors.Is(err, music.ErrUnavailable) {
		return err
	}
	s.noteLibChange(music.ItemAlbum, own, boolPtr(false), nil)
	if catID != "" {
		s.noteLibChange(music.ItemAlbum, catID, boolPtr(false), nil)
	}
	return nil
}

func uploadsStay() string {
	return i18n.T("Songs you uploaded can't be added back once deleted, so this album stays in your library")
}

func (s *Source) savePlaylist(id string, on bool) error {
	s.forget("playlists")
	s.forget("recentlyAdded")
	s.forget("library")
	if on {
		postID := id
		if strings.HasPrefix(id, "p.") {
			if cat := s.catalogIDOf(music.ItemPlaylist, id); cat != "" {
				postID = cat
			}
		}
		b, err := s.me("/library", params{"ids[playlists]": postID, "representation": "ids"}, reqOpts{method: "POST"})
		if err != nil {
			return err
		}
		own := operationID(b, "playlists", postID)
		if own != "" {
			s.noteLibraryID(music.ItemPlaylist, postID, own)
			var savedPl *music.Playlist
			if pb, err := s.me("/library/playlists/"+own, nil, reqOpts{}); err == nil {
				if item, err := first(pb); err == nil {
					p := s.toPlaylist(item)
					p.Saved = true
					if p.CatalogID == "" && postID != own {
						p.CatalogID = postID
					}
					savedPl = &p
				}
			}
			s.noteEdit(own, func(e *playlistEdit) {
				e.deleted = false
				if savedPl != nil {
					cp := *savedPl
					e.created = &cp
				}
			})
		}
		s.noteLibChange(music.ItemPlaylist, postID, boolPtr(true), nil)
		if own != "" {
			s.noteLibChange(music.ItemPlaylist, own, boolPtr(true), nil)
		}
		return nil
	}
	own := id
	catID := ""
	if !strings.HasPrefix(id, "p.") {
		catID = id
		own = s.libraryIDOf(music.ItemPlaylist, id)
		if own == "" {
			if r := s.inLibrary("playlists", id); r != nil {
				own = r.ID
				s.noteLibraryID(music.ItemPlaylist, id, own)
			}
		}
	} else {
		catID = s.catalogIDOf(music.ItemPlaylist, id)
	}
	if own == "" {
		s.noteLibChange(music.ItemPlaylist, id, boolPtr(false), nil)
		return nil
	}
	// Unsaving takes a playlist out of the library, which for one the
	// listener made deletes it: only one saved from someone else goes.
	b, err := s.me("/library/playlists/"+own, nil, reqOpts{})
	if errors.Is(err, music.ErrUnavailable) {
		// Already gone or not yet indexed; mark unsaved and attempt delete.
		_, _ = s.me("/library/playlists/"+own, nil, reqOpts{method: "DELETE"})
		s.noteEdit(own, func(e *playlistEdit) {
			e.deleted = true
			e.created = nil
		})
		s.noteLibChange(music.ItemPlaylist, own, boolPtr(false), nil)
		if catID != "" {
			s.noteLibChange(music.ItemPlaylist, catID, boolPtr(false), nil)
		}
		return nil
	}
	if err != nil {
		return err
	}
	item, err := first(b)
	if err != nil {
		return err
	}
	if item.Attrs().CanEdit {
		return fail("unsupported", "")
	}
	if p := s.toPlaylist(item); p.CatalogID != "" && catID == "" {
		catID = p.CatalogID
		s.noteLibraryID(music.ItemPlaylist, catID, own)
	}
	if _, err := s.me("/library/playlists/"+own, nil, reqOpts{method: "DELETE"}); err != nil {
		return err
	}
	s.noteEdit(own, func(e *playlistEdit) {
		e.deleted = true
		e.created = nil
	})
	s.noteLibChange(music.ItemPlaylist, own, boolPtr(false), nil)
	if catID != "" {
		s.noteLibChange(music.ItemPlaylist, catID, boolPtr(false), nil)
	}
	return nil
}

// playlists is the sidebar's: Favorite Songs is the app's own Liked page.
func (s *Source) playlists() ([]music.Playlist, error) {
	lists, err := s.libraryPlaylists(false)
	if err != nil {
		return nil, err
	}
	return s.mapPlaylists(lists), nil
}

// CachedPlaylists re-maps the last fetched library playlist resources without
// hitting Apple's API, picking up any private blobstore covers that finished
// downloading in the background since Playlists() last ran.
func (s *Source) CachedPlaylists() ([]music.Playlist, bool) {
	s.keptMu.Lock()
	e, _ := s.entries.get("playlists")
	s.keptMu.Unlock()
	if e == nil || e.at.IsZero() {
		return nil, false
	}
	lists, ok := e.value.([]*resource)
	if !ok {
		return nil, false
	}
	return s.mapPlaylists(lists), true
}

func (s *Source) mapPlaylists(lists []*resource) []music.Playlist {
	favorites, _ := s.favorites()
	out := []music.Playlist{}
	seen := map[string]bool{}
	for _, p := range lists {
		if p == nil || p.ID == favorites {
			continue
		}
		pl := s.toPlaylist(p)
		if pl.CatalogID != "" {
			s.noteLibraryID(music.ItemPlaylist, pl.CatalogID, pl.ID)
		}
		if pl, ok := s.asEdited(pl); ok {
			out = append(out, pl)
			seen[pl.ID] = true
			if pl.CatalogID != "" {
				seen[pl.CatalogID] = true
			}
		}
	}
	// Include playlists created or saved here that Apple hasn't listed yet.
	if pending := s.pendingCreatedPlaylists(seen); len(pending) > 0 {
		out = append(pending, out...)
	}
	return out
}

func (s *Source) pendingCreatedPlaylists(seen map[string]bool) []music.Playlist {
	now := s.clk.Now()
	type entry struct {
		at time.Time
		pl music.Playlist
	}
	var add []entry
	s.libMu.Lock()
	for id, e := range s.edits {
		if e == nil || e.created == nil {
			continue
		}
		if now.Sub(e.at) > editSettles {
			delete(s.edits, id)
			continue
		}
		if e.deleted {
			continue
		}
		if seen[e.created.ID] || (e.created.CatalogID != "" && seen[e.created.CatalogID]) {
			// Apple caught up and lists it now.
			e.created = nil
			continue
		}
		pl := *e.created
		if e.name != "" {
			pl.Name = e.name
		}
		add = append(add, entry{at: e.at, pl: pl})
	}
	s.libMu.Unlock()
	sort.Slice(add, func(i, j int) bool { return add[i].at.After(add[j].at) })
	out := make([]music.Playlist, len(add))
	for i := range add {
		out[i] = add[i].pl
	}
	return out
}

func (s *Source) createPlaylist(name string) (*music.Playlist, error) {
	b, err := s.me("/library/playlists", nil, reqOpts{method: "POST", body: map[string]any{"attributes": map[string]any{"name": name}}})
	if err != nil {
		return nil, err
	}
	if len(b.Data) == 0 || b.Data[0] == nil {
		return nil, errors.New("Apple Music didn't make the playlist")
	}
	p := s.toPlaylist(b.Data[0])
	p.Mine = true
	p.Tracks = []music.Track{}
	cp := p
	s.noteEdit(p.ID, func(e *playlistEdit) {
		e.created = &cp
		e.name = p.Name
		e.deleted = false
	})
	s.forget("playlists")
	s.forget("recentlyAdded")
	s.forget("library")
	return &p, nil
}

// absorbAddedTracks merges newly indexed library-song resources from fresh
// matching wanted IDs into tracks without duplicating existing resources,
// returning the updated track slice and any wanted IDs not yet present.
func absorbAddedTracks(tracks, fresh []*resource, wanted []string) (next []*resource, remaining []string) {
	existing := make(map[string]bool, len(tracks))
	for _, t := range tracks {
		if t != nil {
			existing[t.ID] = true
		}
	}
	want := make(map[string]int, len(wanted))
	for _, tid := range wanted {
		want[tid]++
	}
	next = slices.Clone(tracks)
	for _, t := range fresh {
		if t == nil || existing[t.ID] {
			continue
		}
		sid := songID(t)
		switch {
		case want[sid] > 0:
			want[sid]--
			existing[t.ID] = true
			next = append(next, t)
		case want[t.ID] > 0:
			want[t.ID]--
			existing[t.ID] = true
			next = append(next, t)
		}
	}
	for _, tid := range wanted {
		if want[tid] > 0 {
			want[tid]--
			remaining = append(remaining, tid)
		}
	}
	return next, remaining
}

func (s *Source) addToPlaylist(id string, trackIDs []string) error {
	var data []map[string]string
	var addedIDs []string
	for _, song := range trackIDs {
		switch {
		case isCatalogID(song):
			data = append(data, map[string]string{"id": song, "type": "songs"})
			addedIDs = append(addedIDs, song)
		case isLibrarySong(song):
			// An upload, which goes by its library ID, as Apple's API takes.
			data = append(data, map[string]string{"id": song, "type": "library-songs"})
			addedIDs = append(addedIDs, song)
		}
	}
	if len(data) == 0 {
		return nil
	}
	if _, err := s.me("/library/playlists/"+id+"/tracks", nil, reqOpts{method: "POST", body: map[string]any{"data": data}}); err != nil {
		return err
	}
	s.forget("playlist:" + id)
	s.forget("playlists")
	// If a recent remove or move pinned e.tracks, refresh from Apple to absorb
	// the newly added library-song resources (keeping the prior removal/order),
	// and hold any track Apple hasn't indexed yet in pendingAdd.
	if e := s.edited(id); e != nil && e.tracks != nil {
		var fresh []*resource
		if all, err := s.allPages("/v1/me/library/playlists/"+id+"/tracks", params{"limit": "100"}, 5000, nil); err == nil {
			fresh = all
		}
		s.noteEdit(id, func(ed *playlistEdit) {
			if ed.tracks == nil {
				ed.pendingAdd = append(slices.Clone(ed.pendingAdd), addedIDs...)
				return
			}
			next, left := absorbAddedTracks(ed.tracks, fresh, addedIDs)
			ed.tracks = next
			if len(left) > 0 {
				ed.pendingAdd = append(slices.Clone(ed.pendingAdd), left...)
			}
		})
	} else {
		s.noteEdit(id, func(ed *playlistEdit) {
			ed.pendingAdd = append(slices.Clone(ed.pendingAdd), addedIDs...)
		})
	}
	return nil
}

// Editing the listener's own playlists, as the web player does: a new name
// is PATCHed, a playlist is DELETEd, a song is taken out by its library ID,
// and a new order is PUT as the whole list of its tracks.
//
// Apple takes a change at once but may answer with the playlist as it was
// for a minute or two after. Until it catches up, the source answers with
// what the listener made of it, so that what the app shows isn't undone by
// reading it back, and the next change starts from it, not from the past.

// editSettles is how long the source keeps answering with a change: by then
// Apple has it, or someone changed the playlist again elsewhere.
const editSettles = 5 * time.Minute

// playlistEdit is what the listener changed of one of their playlists.
type playlistEdit struct {
	at      time.Time
	name    string // its new name, if it was renamed
	deleted bool
	// created is a playlist just made or saved here, until Apple lists it.
	created *music.Playlist
	// tracks are all its tracks as they are now, music videos among them,
	// if they changed; nil if they didn't.
	tracks []*resource
	// pendingAdd are track IDs just added to the playlist, until Apple lists them.
	pendingAdd []string
}

// edited is what the listener lately changed of playlist id, or nil.
func (s *Source) edited(id string) *playlistEdit {
	s.libMu.Lock()
	defer s.libMu.Unlock()
	e := s.edits[id]
	if e == nil {
		return nil
	}
	if s.clk.Now().Sub(e.at) > editSettles {
		delete(s.edits, id)
		return nil
	}
	c := *e
	c.tracks = slices.Clone(e.tracks)
	c.pendingAdd = slices.Clone(e.pendingAdd)
	return &c
}

// noteEdit keeps what change made of playlist id, which Apple took, and
// forgets the playlist as it was kept.
func (s *Source) noteEdit(id string, change func(e *playlistEdit)) {
	s.libMu.Lock()
	if s.edits == nil {
		s.edits = map[string]*playlistEdit{}
	}
	e := s.edits[id]
	if e == nil || s.clk.Now().Sub(e.at) > editSettles {
		e = &playlistEdit{}
		s.edits[id] = e
	}
	change(e)
	e.at = s.clk.Now()
	s.libMu.Unlock()
	s.forget("playlist:" + id)
}

// asEdited is pl with the name the listener last gave it, and false for one
// they deleted. Its tracks are left as they are, for a list of playlists.
func (s *Source) asEdited(pl music.Playlist) (music.Playlist, bool) {
	e := s.edited(pl.ID)
	switch {
	case e == nil:
	case e.deleted:
		return pl, false
	case e.name != "":
		pl.Name = e.name
	}
	return pl, true
}

// editedItems are a page's items with the listener's recent library edits
// applied: playlists renamed or gone, and albums or songs recently deleted.
func (s *Source) editedItems(items []music.Item) []music.Item {
	return s.editedLibraryItems("", music.LibraryView{}, false, items)
}

// editedLibraryItems applies recent playlist, library and favorite edits to a
// library page's items while Apple catches up.
func (s *Source) editedLibraryItems(page string, view music.LibraryView, firstPage bool, items []music.Item) []music.Item {
	out := make([]music.Item, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		switch it.Kind {
		case music.ItemPlaylist:
			if it.Playlist != nil {
				pl, ok := s.asEdited(*it.Playlist)
				if !ok {
					continue
				}
				if c := s.libChangeOf(music.ItemPlaylist, pl.ID); c != nil && c.inLib != nil && !*c.inLib {
					continue
				}
				if pl.CatalogID != "" {
					if c := s.libChangeOf(music.ItemPlaylist, pl.CatalogID); c != nil && c.inLib != nil && !*c.inLib {
						continue
					}
				}
				if pl.Name != it.Playlist.Name {
					it.Title, it.Playlist = pl.Name, &pl
				}
				seen[pl.ID] = true
				if pl.CatalogID != "" {
					seen[pl.CatalogID] = true
				}
			}
		case music.ItemAlbum:
			deleted, unfav := false, false
			ids := []string{it.ID}
			if it.Album != nil && it.Album.CatalogID != "" {
				ids = append(ids, it.Album.CatalogID)
			}
			for _, id := range ids {
				if c := s.libChangeOf(music.ItemAlbum, id); c != nil {
					if c.inLib != nil && !*c.inLib {
						deleted = true
					}
					if c.fav != nil && !*c.fav {
						unfav = true
					}
				}
			}
			if deleted || (view.Favorites && unfav) {
				continue
			}
			for _, id := range ids {
				seen[id] = true
			}
		case music.ItemSong, music.ItemVideo:
			if c := s.libChangeOf(it.Kind, it.ID); c != nil {
				if c.inLib != nil && !*c.inLib {
					continue
				}
				if view.Favorites && c.fav != nil && !*c.fav {
					continue
				}
			}
			seen[it.ID] = true
		}
		out = append(out, it)
	}
	if !firstPage {
		return out
	}
	if prepend := s.pendingLibraryPageItems(page, view, seen); len(prepend) > 0 {
		out = append(prepend, out...)
	}
	return out
}

func (s *Source) pendingLibraryPageItems(page string, view music.LibraryView, seen map[string]bool) []music.Item {
	if view.Term != "" {
		return nil
	}
	type staged struct {
		at time.Time
		it music.Item
	}
	var add []staged
	now := s.clk.Now()
	addCreatedPlaylists := func() {
		for _, pl := range s.pendingCreatedPlaylists(seen) {
			cp := pl
			seen[cp.ID] = true
			if cp.CatalogID != "" {
				seen[cp.CatalogID] = true
			}
			add = append(add, staged{
				at: now,
				it: music.Item{
					Kind:     music.ItemPlaylist,
					ID:       cp.ID,
					Title:    cp.Name,
					Subtitle: cp.Owner,
					ImageURL: cp.ImageURL,
					Added:    now,
					Playlist: &cp,
				},
			})
		}
	}
	addAlbums := func(onlyFav bool) {
		type entry struct {
			id string
			at time.Time
		}
		var cand []entry
		s.libMu.Lock()
		for key, c := range s.libChanges {
			kind, id, ok := strings.Cut(key, "\x00")
			if !ok || kind != music.ItemAlbum {
				continue
			}
			if now.Sub(c.at) > editSettles {
				delete(s.libChanges, key)
				continue
			}
			if c.inLib != nil && !*c.inLib {
				continue
			}
			if onlyFav {
				if c.fav == nil || !*c.fav {
					continue
				}
			} else if c.inLib == nil || !*c.inLib {
				continue
			}
			cand = append(cand, entry{id: id, at: c.at})
		}
		s.libMu.Unlock()
		sort.Slice(cand, func(i, j int) bool { return cand[i].at.After(cand[j].at) })
		for _, e := range cand {
			libID := s.libraryIDOf(music.ItemAlbum, e.id)
			catID := s.catalogIDOf(music.ItemAlbum, e.id)
			if seen[e.id] || (libID != "" && seen[libID]) || (catID != "" && seen[catID]) {
				continue
			}
			al, ok := s.knownAlbum(e.id)
			if !ok && catID != "" {
				al, ok = s.knownAlbum(catID)
			}
			if !ok && libID != "" {
				al, ok = s.knownAlbum(libID)
			}
			if !ok {
				continue
			}
			al.Saved = true
			if onlyFav {
				al.Favorite = true
			}
			// Keep the catalog ID on synthetic pending cards so opening the
			// album right after adding works even before Apple indexes l.*.
			if strings.HasPrefix(al.ID, "l.") && catID != "" {
				al.ID, al.CatalogID = catID, catID
			} else if catID != "" && al.CatalogID == "" {
				al.CatalogID = catID
			}
			seen[al.ID] = true
			if libID != "" {
				seen[libID] = true
			}
			if al.CatalogID != "" {
				seen[al.CatalogID] = true
			}
			seen[e.id] = true
			sub := ""
			if len(al.Artists) > 0 {
				sub = al.Artists[0].Name
			}
			cp := al
			add = append(add, staged{
				at: e.at,
				it: music.Item{
					Kind:     music.ItemAlbum,
					ID:       cp.ID,
					Title:    cp.Name,
					Subtitle: sub,
					ImageURL: cp.ImageURL,
					Colors:   cp.Colors,
					Explicit: cp.Explicit,
					URL:      cp.URL,
					VideoURL: cp.VideoURL,
					Added:    e.at,
					Album:    &cp,
				},
			})
		}
	}
	addSongs := func(onlyFav bool) {
		type entry struct {
			kind, id string
			at       time.Time
		}
		var cand []entry
		s.libMu.Lock()
		for key, c := range s.libChanges {
			kind, id, ok := strings.Cut(key, "\x00")
			if !ok || (kind != music.ItemSong && kind != music.ItemVideo) {
				continue
			}
			if now.Sub(c.at) > editSettles {
				delete(s.libChanges, key)
				continue
			}
			if c.inLib != nil && !*c.inLib {
				continue
			}
			if onlyFav {
				if c.fav == nil || !*c.fav {
					continue
				}
			} else if c.inLib == nil || !*c.inLib {
				continue
			}
			cand = append(cand, entry{kind: kind, id: id, at: c.at})
		}
		s.libMu.Unlock()
		sort.Slice(cand, func(i, j int) bool { return cand[i].at.After(cand[j].at) })
		for _, e := range cand {
			if seen[e.id] {
				continue
			}
			tr, ok := s.knownTrack(e.id)
			if !ok {
				continue
			}
			tr.Saved, tr.SavedKnown = true, true
			seen[e.id] = true
			cp := tr
			add = append(add, staged{
				at: e.at,
				it: music.Item{
					Kind:     e.kind,
					ID:       cp.ID,
					Title:    cp.Name,
					Subtitle: cp.ArtistNames(),
					ImageURL: cp.Album.ImageURL,
					Explicit: cp.Explicit,
					URL:      cp.URL,
					Added:    e.at,
					Track:    &cp,
				},
			})
		}
	}

	switch page {
	case music.PageAllPlaylists:
		addCreatedPlaylists()
	case music.PageRecentlyAdded:
		addCreatedPlaylists()
		addAlbums(false)
	case music.PageLibraryAlbums:
		if view.Favorites {
			addAlbums(true)
		} else if view.Sort == music.LibrarySortAdded && view.Descending {
			addAlbums(false)
		}
	case music.PageLibrarySongs:
		if view.Favorites {
			addSongs(true)
		} else if view.Sort == music.LibrarySortAdded && view.Descending {
			addSongs(false)
		}
	}
	if len(add) == 0 {
		return nil
	}
	sort.SliceStable(add, func(i, j int) bool { return add[i].at.After(add[j].at) })
	out := make([]music.Item, len(add))
	for i := range add {
		out[i] = add[i].it
	}
	return out
}

// changedElsewhere says a playlist isn't as the app showed it: it changed on
// another device, or Apple hasn't caught up with a song added here.
func changedElsewhere() error {
	return fail("unsupported", i18n.T("The playlist changed elsewhere. Try again in a moment."))
}

// playlistTracks are all of playlist id's tracks as they are now: as the
// listener last changed them, or else as Apple answers, asked anew.
func (s *Source) playlistTracks(id string) ([]*resource, error) {
	if e := s.edited(id); e != nil && e.tracks != nil {
		if len(e.pendingAdd) == 0 {
			return e.tracks, nil
		}
		// Pick up any newly added songs Apple has indexed since AddToPlaylist.
		if all, err := s.allPages("/v1/me/library/playlists/"+id+"/tracks", params{"limit": "100"}, 5000, nil); err == nil {
			var tracks []*resource
			s.noteEdit(id, func(ed *playlistEdit) {
				if ed.tracks == nil {
					return
				}
				ed.tracks, ed.pendingAdd = absorbAddedTracks(ed.tracks, all, ed.pendingAdd)
				tracks = ed.tracks
			})
			if tracks != nil {
				return tracks, nil
			}
		}
		return e.tracks, nil
	}
	all, err := s.allPages("/v1/me/library/playlists/"+id+"/tracks", params{"limit": "100"}, 5000, nil)
	if errors.Is(err, music.ErrUnavailable) {
		return nil, nil // an empty playlist has no tracks to find
	}
	if err != nil {
		return nil, err
	}
	tracks := make([]*resource, 0, len(all))
	for _, t := range all {
		if t != nil {
			tracks = append(tracks, t)
		}
	}
	return tracks, nil
}

func (s *Source) renamePlaylist(id, name string) error {
	if _, err := s.me("/library/playlists/"+id, nil, reqOpts{method: "PATCH", body: map[string]any{"attributes": map[string]any{"name": name}}}); err != nil {
		return err
	}
	s.noteEdit(id, func(e *playlistEdit) {
		e.name = name
		if e.created != nil {
			cp := *e.created
			cp.Name = name
			e.created = &cp
		}
	})
	s.forget("playlists")
	s.forget("recentlyAdded")
	s.forget("library")
	return nil
}

func (s *Source) deletePlaylist(id string) error {
	if _, err := s.me("/library/playlists/"+id, nil, reqOpts{method: "DELETE"}); err != nil {
		return err
	}
	s.noteEdit(id, func(e *playlistEdit) {
		e.deleted = true
		e.created = nil
	})
	s.forget("playlists")
	s.forget("recentlyAdded")
	s.forget("library")
	return nil
}

// removeFromPlaylist takes songs out by their library IDs, which the
// playlist's tracks are: the app knows a song by its catalog ID, and an
// upload by its library ID already. mode=all takes out every time a song is
// listed, as the app does.
func (s *Source) removeFromPlaylist(id string, trackIDs []string) error {
	tracks, err := s.playlistTracks(id)
	if err != nil {
		return err
	}
	out := map[string]bool{}
	for _, t := range trackIDs {
		out[t] = true
	}
	var gone []string
	for _, t := range tracks {
		if t.Type == "library-songs" && (out[songID(t)] || out[t.ID]) && !slices.Contains(gone, t.ID) {
			gone = append(gone, t.ID)
		}
	}
	if len(gone) == 0 {
		s.forget("playlist:" + id)
		return changedElsewhere()
	}
	var done []string
	for _, lid := range gone {
		if _, err = s.me("/library/playlists/"+id+"/tracks", params{"ids[library-songs]": lid, "mode": "all"}, reqOpts{method: "DELETE"}); err != nil {
			break
		}
		done = append(done, lid)
	}
	if len(done) > 0 {
		left := slices.DeleteFunc(slices.Clone(tracks), func(t *resource) bool { return slices.Contains(done, t.ID) })
		s.noteEdit(id, func(e *playlistEdit) {
			e.tracks = left
			if len(e.pendingAdd) > 0 {
				e.pendingAdd = slices.DeleteFunc(slices.Clone(e.pendingAdd), func(tid string) bool { return out[tid] })
			}
		})
	}
	return err
}

// movePlaylistTrack moves a song from and to places among the songs, which
// are what the app lists: music videos stay where they are.
func (s *Source) movePlaylistTrack(id string, from, to int) error {
	tracks, err := s.playlistTracks(id)
	if err != nil {
		return err
	}
	var at []int
	for i, t := range tracks {
		if t.Type == "songs" || t.Type == "library-songs" {
			at = append(at, i)
		}
	}
	if from < 0 || to < 0 || from >= len(at) || to >= len(at) {
		s.forget("playlist:" + id)
		return changedElsewhere()
	}
	songs := make([]*resource, len(at))
	for i, j := range at {
		songs[i] = tracks[j]
	}
	moving := songs[from]
	songs = slices.Insert(slices.Delete(songs, from, from+1), to, moving)
	order := slices.Clone(tracks)
	for i, j := range at {
		order[j] = songs[i]
	}
	data := make([]map[string]string, len(order))
	for i, t := range order {
		data[i] = map[string]string{"id": t.ID, "type": t.Type}
	}
	if _, err := s.me("/library/playlists/"+id+"/tracks", nil, reqOpts{method: "PUT", body: map[string]any{"data": data}}); err != nil {
		return err
	}
	s.noteEdit(id, func(e *playlistEdit) { e.tracks = order })
	return nil
}

// pins are what the listener pinned in their library, asked for as the web
// player does: a song with its album, which a pinned song opens, and an
// artist with what the catalog has of them, for their picture. Each says
// where it is among them, and the library's ID it's pinned by, which for a
// song isn't the ID the app knows it by: those are kept, to unpin it by.
func (s *Source) pins() ([]music.Item, error) {
	b, err := s.me("/library/pins", s.mapped(params{
		"meta": "libraryPin", "limit": "100",
		"include[library-songs]": "albums", "include[library-music-videos]": "albums",
		"include[library-artists]": "catalog", "fields[artists]": "artwork",
	}), reqOpts{})
	if err != nil {
		return nil, err
	}
	out := []music.Item{}
	pinned := map[string]string{}
	for _, r := range b.All(b.Data) {
		it, ok := s.item(b, r)
		if !ok {
			continue
		}
		it.Pin = &music.PinPlace{ID: r.ID}
		if r.Meta != nil && r.Meta.LibraryPin != nil {
			it.Pin.Position = r.Meta.LibraryPin.PositionUUID
		}
		pinned[it.ID] = r.ID
		out = append(out, it)
	}
	s.pinMu.Lock()
	s.pinned = pinned
	s.pinMu.Unlock()
	return out, nil
}

// pin pins what kind and id name, or unpins it, by the library's own ID:
// id itself if it's one, else the one it was last listed pinned by, else
// the library's for what of the catalog it is. Apple puts a new pin after
// the others, and answers as if it did for one already pinned, or unpinned
// for one that wasn't. It refuses one past the most it keeps.
func (s *Source) pin(kind, id string, on bool) error {
	own := id
	if typeOf(kind, id) == catalogTypes[kind] {
		s.pinMu.Lock()
		own = s.pinned[id]
		s.pinMu.Unlock()
		if own == "" {
			own = s.libraryIDOf(kind, id)
		}
		if own == "" {
			if r := s.inLibrary(catalogTypes[kind], id); r != nil {
				own = r.ID
				s.noteLibraryID(kind, id, own)
			}
		}
	}
	if own == "" {
		if !on {
			return nil
		}
		return fail("unsupported", i18n.T("Add it to your library to pin it."))
	}
	method := "DELETE"
	if on {
		method = "POST"
	}
	_, err := s.me("/library/pins/"+url.PathEscape(own), nil, reqOpts{method: method})
	if on && err != nil && strings.Contains(err.Error(), "HTTP 400") {
		return fail("unsupported", i18n.T("You've pinned as many items as you can. Unpin one to pin another."))
	}
	return err
}

// movePin moves the pin of id after the one at after, or to the top.
func (s *Source) movePin(id, after string) error {
	if after == "" {
		after = "top"
	}
	_, err := s.me("/library/pins/"+url.PathEscape(id), params{"after": after}, reqOpts{method: "POST"})
	return err
}
