package applemusic

import (
	"context"
	"errors"
	"strings"

	ambrowse "github.com/SyngUp/amcore-hiro-go/ampapi/browse"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// Albums, artists and playlists, from the catalog or the library. Catalog and
// rich library album/artist/playlist views delegate to ampapi/browse while
// keeping Ringo's local caches, background pacing, and read-your-writes
// overlays intact.

func (s *Source) albumFromRich(rp *ambrowse.RichAlbumPage, library bool) music.Album {
	item := rp.Album
	var artists []music.Artist
	if item.Subtitle != "" || item.ArtistID != "" {
		artists = []music.Artist{artistOf("albums", item.ID, item.Subtitle)}
		if item.ArtistID != "" {
			artists[0].ID = item.ArtistID
		}
	}
	a := music.Album{
		ID:         item.ID,
		CatalogID:  item.CatalogID,
		Name:       item.Title,
		ImageURL:   s.keptArt(&artwork{URL: item.ImageURL}),
		Artists:    artists,
		Released:   rp.ReleaseDate,
		Saved:      library || item.InLibrary,
		Uploaded:   item.Uploaded,
		Explicit:   item.Explicit,
		Traits:     traitsFrom(rp.AudioTraits, false),
		Colors:     musicColors(item.Colors),
		Notes:      rp.Notes,
		Tagline:    rp.Tagline,
		Genre:      rp.Genre,
		Label:      rp.RecordLabel,
		Copyright:  rp.Copyright,
		TrackCount: rp.TrackCount,
		Single:     rp.IsSingle,
		VideoURL:   item.VideoURL,
		Favorite:   item.InFavorites,
		URL:        item.URL,
	}
	if rp.RecordLabelID != "" {
		a.LabelPage = "label:" + rp.RecordLabelID
	}
	return a
}

func (s *Source) browseSections(secs []ambrowse.Section) []music.Section {
	if len(secs) == 0 {
		return nil
	}
	out := make([]music.Section, 0, len(secs))
	for _, sec := range secs {
		out = append(out, s.browseSection(sec))
	}
	return out
}

func (s *Source) album(id string) (*music.AlbumPage, error) {
	s.warm()
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	owner, gen := s.prefetchEpoch()
	if strings.HasPrefix(id, "l.") {
		rp, err := callWithUserToken(s, func(ctx context.Context, tok string) (*ambrowse.RichAlbumPage, error) {
			return s.browseClient().RichAlbum(ctx, sf, id, ambrowse.DetailOptions{
				Language:       lang,
				MediaUserToken: tok,
			})
		})
		if err != nil {
			if errors.Is(err, music.ErrUnavailable) {
				if cat := s.catalogIDOf(music.ItemAlbum, id); cat != "" {
					return s.album(cat)
				}
			}
			return nil, err
		}
		songs := make([]music.Track, 0, len(rp.Tracks))
		for _, tr := range rp.Tracks {
			songs = append(songs, s.browseTrack(tr))
		}
		s.prefetchFor(songs, nil, owner, gen)
		a := s.albumFromRich(rp, true)
		a.ID, a.Saved = id, true
		if a.CatalogID != "" {
			s.noteLibraryID(music.ItemAlbum, a.CatalogID, id)
		}
		s.applyAlbumOverlay(&a)
		s.applyTrackOverlays(songs)
		s.noteAlbum(a)
		s.noteAlbumTracks(id, songs)
		if a.CatalogID != "" {
			s.noteAlbumTracks(a.CatalogID, songs)
		}
		return &music.AlbumPage{
			Album:    a,
			Tracks:   songs,
			Sections: s.browseSections(rp.Sections),
			Complete: rp.CompleteAlbumID,
		}, nil
	}
	asked := s.signedIn()
	rp, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.RichAlbumPage, error) {
		return s.browseClient().RichAlbum(ctx, sf, id, ambrowse.DetailOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	songs := make([]music.Track, 0, len(rp.Tracks))
	for _, tr := range rp.Tracks {
		songs = append(songs, s.browseTrack(tr))
	}
	libraryKnown(songs, asked)
	s.applyTrackOverlays(songs)
	s.prefetchFor(songs, nil, owner, gen)
	a := s.albumFromRich(rp, false)
	s.applyAlbumOverlay(&a)
	s.noteAlbum(a)
	s.noteAlbumTracks(id, songs)
	return &music.AlbumPage{
		Album:    a,
		Tracks:   songs,
		Sections: s.browseSections(rp.Sections),
	}, nil
}

// viewPage is all of one of the shelves of a catalog page of typ: the page
// asked for with that view alone, which has its title, then the view's
// next parts.
func (s *Source) viewPage(typ, id, view, next string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().ResourceView(ctx, sf, typ, id, view, next, ambrowse.DetailOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	if p.Next != "" {
		out.Next = "view:" + typ + ":" + id + ":" + view + "|" + p.Next
	}
	for _, sec := range out.Sections {
		s.listed(songItems(sec.Items), nil)
	}
	return out, nil
}

// recordLabel is a record label's page: its banner, its name and what it
// says of itself, and its releases.
func (s *Source) recordLabel(id string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().RecordLabel(ctx, sf, id, ambrowse.DetailOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.browsePage(p), nil
}

// named is the artist among found whose name is name, to the letter if one
// is, else whatever the case, else the first: a search for LiSA finds LISA
// too, and may list her first.
func named(found []*resource, name string) *resource {
	return ambrowse.MatchArtistByName(found, name)
}

func (s *Source) artist(id string) (*music.ArtistPage, error) {
	s.warm()
	if typ, of, name, ok := artistOfParts(id); ok {
		// The artists of the song or album itself; by name only if the
		// catalog doesn't say.
		id = "name:" + name
		if b, err := s.catalog("/"+typ+"/"+of+"/artists", params{"limit": "10"}); err == nil {
			if found := named(b.All(b.Data), name); found != nil {
				id = found.ID
			}
		}
	}
	if name, ok := strings.CutPrefix(id, "name:"); ok {
		var b struct {
			Results struct {
				Artists relationship `json:"artists"`
			} `json:"results"`
		}
		if err := s.catalogInto("/search", params{"term": name, "types": "artists", "limit": "10"}, &b); err != nil {
			return nil, err
		}
		found := named(b.Results.Artists.Data, name)
		if found == nil {
			return nil, fail("unavailable", i18n.T("Apple Music doesn't have this"))
		}
		id = found.ID
	}
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	owner, gen := s.prefetchEpoch()
	rp, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.RichArtistPage, error) {
		return s.browseClient().RichArtist(ctx, sf, id, ambrowse.DetailOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	ar := music.Artist{
		ID:       rp.Artist.ID,
		Name:     rp.Artist.Title,
		ImageURL: art(&artwork{URL: rp.Artist.ImageURL}),
		Genre:    rp.Artist.Genre,
		Bio:      rp.Bio,
		Born:     rp.BornOrFormed,
		Origin:   rp.Origin,
		Group:    rp.IsGroup,
		WideURL:  rp.Artist.WideURL,
		VideoURL: rp.Artist.VideoURL,
		Colors:   musicColors(rp.Artist.Colors),
		Favorite: rp.Artist.InFavorites,
		URL:      rp.Artist.URL,
	}
	s.applyArtistOverlay(&ar)
	sections := s.browseSections(rp.Sections)
	tracks := make([]music.Track, 0, len(rp.TopSongs))
	for _, tr := range rp.TopSongs {
		tracks = append(tracks, s.browseTrack(tr))
	}
	s.prefetchFor(tracks, nil, owner, gen)
	var albums []music.Album
	for _, sec := range sections {
		for _, it := range sec.Items {
			if it.Album != nil && sec.Style != music.ShelfFeatured {
				albums = append(albums, *it.Album)
			}
		}
	}
	return &music.ArtistPage{
		Artist:   ar,
		Tracks:   tracks,
		Albums:   albums,
		Sections: sections,
	}, nil
}

// artistView is all of one of an artist's shelves, or, with next, its next part.
func (s *Source) artistView(id, view, next string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().ArtistView(ctx, sf, id, view, next, ambrowse.DetailOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	if p.Next != "" {
		out.Next = "artist-view:" + id + ":" + view + "|" + p.Next
	}
	for _, sec := range out.Sections {
		s.listed(songItems(sec.Items), nil)
	}
	return out, nil
}

// libraryPlaylist is one of the listener's playlists, kept until it changes.
func (s *Source) libraryPlaylist(id string, ahead bool) (*music.Playlist, error) {
	return kept(s, "playlist:"+id, s.playlistFreshness(id), func(pause func()) (*music.Playlist, error) {
		b, err := s.me("/library/playlists/"+id, nil, reqOpts{})
		if err != nil {
			return nil, err
		}
		pause()
		tracks, err := s.allPages("/v1/me/library/playlists/"+id+"/tracks", params{"limit": "100"}, 5000, pause)
		if errors.Is(err, music.ErrUnavailable) {
			tracks, err = nil, nil // an empty playlist has no tracks to find
		}
		if err != nil {
			return nil, err
		}
		item, err := first(b)
		if err != nil {
			return nil, err
		}
		songs := s.songsOf(tracks)
		p := s.toPlaylist(item)
		p.TrackCount, p.Tracks = len(songs), songs
		return &p, nil
	}, ahead)
}

func (s *Source) playlist(id string) (*music.Playlist, error) {
	s.warm()
	return s.playlistAt(id, true)
}

// playlistAt is playlist, whose songs are worked out to play if work: not for
// a playlist the app asks for before the listener does.
func (s *Source) playlistAt(id string, work bool) (*music.Playlist, error) {
	owner, gen := s.prefetchEpoch()
	if strings.HasPrefix(id, "p.") {
		found, err := s.libraryPlaylist(id, false)
		e := s.edited(id)
		if err != nil {
			if errors.Is(err, music.ErrUnavailable) && e != nil && !e.deleted && e.created != nil {
				cp := *e.created
				found, err = &cp, nil
			} else {
				return nil, err
			}
		}
		if found.CatalogID != "" {
			s.noteLibraryID(music.ItemPlaylist, found.CatalogID, found.ID)
		}
		// As the listener last changed it, which Apple may not answer with yet.
		if e != nil {
			if e.deleted {
				return nil, fail("unavailable", i18n.T("Apple Music doesn't have this"))
			}
			edited := *found
			if e.name != "" {
				edited.Name = e.name
			}
			if e.tracks != nil {
				edited.Tracks = s.songsOf(e.tracks)
				edited.TrackCount = len(edited.Tracks)
			}
			if len(e.pendingAdd) > 0 {
				// Reconcile pendingAdd: keep only tracks not already present
				// in the list (or append them from knownTracks if Apple hasn't
				// indexed the POST yet).
				present := make(map[string]int, len(edited.Tracks))
				for _, tr := range edited.Tracks {
					present[tr.ID]++
				}
				var missing []music.Track
				var stillPending []string
				for _, tid := range e.pendingAdd {
					if present[tid] > 0 {
						present[tid]--
						continue
					}
					stillPending = append(stillPending, tid)
					if tr, ok := s.knownTrack(tid); ok {
						missing = append(missing, tr)
					}
				}
				if len(stillPending) != len(e.pendingAdd) {
					s.libMu.Lock()
					if cur := s.edits[id]; cur != nil {
						cur.pendingAdd = stillPending
					}
					s.libMu.Unlock()
				}
				if len(missing) > 0 {
					tracks := make([]music.Track, 0, len(edited.Tracks)+len(missing))
					tracks = append(tracks, edited.Tracks...)
					tracks = append(tracks, missing...)
					edited.Tracks = tracks
					edited.TrackCount = len(tracks)
				}
			}
			found = &edited
		}
		if work {
			s.prefetchFor(found.Tracks, nil, owner, gen)
		}
		return found, nil
	}
	// The listener's own playlist by its catalog ID, as Apple's Recently
	// Played lists it, is opened as their library's: the app then offers to
	// edit it, and not to unsave it, which would delete it.
	if strings.HasPrefix(id, "pl.u-") && s.signedIn() {
		if own, _, _ := s.personal("playlists", id); own != nil {
			s.noteLibraryID(music.ItemPlaylist, id, own.ID)
			if theirs, err := s.me("/library/playlists/"+own.ID, nil, reqOpts{}); err == nil && len(theirs.Data) > 0 && theirs.Data[0] != nil && theirs.Data[0].Attrs().CanEdit {
				return s.playlistAt(own.ID, work)
			}
		}
	}
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	rp, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.RichPlaylistPage, error) {
		return s.browseClient().RichPlaylist(ctx, sf, id, ambrowse.DetailOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	songs := make([]music.Track, 0, len(rp.Tracks))
	for _, tr := range rp.Tracks {
		songs = append(songs, s.browseTrack(tr))
	}
	libraryKnown(songs, s.signedIn() && len(songs) <= 300)
	s.applyTrackOverlays(songs)
	if work {
		s.prefetchFor(songs, nil, owner, gen)
	}
	p := music.Playlist{
		ID:          rp.Playlist.ID,
		CatalogID:   rp.Playlist.CatalogID,
		Name:        rp.Playlist.Title,
		ImageURL:    s.keptArt(&artwork{URL: rp.Playlist.ImageURL}),
		Description: rp.Description,
		Owner:       rp.CuratorName,
		TrackCount:  len(songs),
		Saved:       rp.Playlist.InLibrary,
		Favorite:    rp.Playlist.InFavorites,
		Version:     rp.VersionHash,
		Colors:      musicColors(rp.Playlist.Colors),
		Traits:      traitsFrom(rp.Playlist.AudioTraits, false),
		VideoURL:    rp.Playlist.VideoURL,
		URL:         rp.Playlist.URL,
		Tracks:      songs,
		Sections:    s.browseSections(rp.Sections),
	}
	if rp.CuratorID != "" {
		p.OwnerPage = "curator:" + rp.CuratorID
	}
	s.applyPlaylistOverlay(&p)
	return &p, nil
}
