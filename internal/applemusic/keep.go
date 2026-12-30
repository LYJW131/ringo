package applemusic

import (
	"context"
	"strings"

	amlibrary "github.com/SyngUp/amcore-hiro-go/ampapi/library"

	"ringo/internal/music"
)

// Favorites, the library, and songs to go on with: delegated to ampapi/library
// with Ringo's local read-your-writes overlays and cache invalidation.

// catalogTypes are Apple's names of the kinds of Item.
var catalogTypes = map[string]string{
	music.ItemSong:     "songs",
	music.ItemAlbum:    "albums",
	music.ItemPlaylist: "playlists",
	music.ItemArtist:   "artists",
	music.ItemVideo:    "music-videos",
	music.ItemStation:  "stations",
}

// libraryTypes are what a library ID's start says it is.
var libraryTypes = map[string]string{"i.": "library-songs", "l.": "library-albums", "p.": "library-playlists", "r.": "library-artists"}

// typeOf is Apple's type of id, of kind.
func typeOf(kind, id string) string {
	for prefix, typ := range libraryTypes {
		if strings.HasPrefix(id, prefix) {
			return typ
		}
	}
	return catalogTypes[kind]
}

func (s *Source) favorite(kind, id string, on bool) error {
	if kind == music.ItemSong {
		return s.like(id, on)
	}
	typ := typeOf(kind, id)
	if typ == "" || kind == music.ItemVideo || kind == music.ItemStation {
		return fail("unsupported", "")
	}
	_, err := callWithUserToken(s, func(ctx context.Context, tok string) (struct{}, error) {
		if on {
			return struct{}{}, s.libraryClient().AddFavorite(ctx, tok, kind, id)
		}
		return struct{}{}, s.libraryClient().RemoveFavorite(ctx, tok, kind, id)
	})
	if err != nil {
		return err
	}
	s.forget("library")
	s.forget("recentlyAdded")
	if kind == music.ItemPlaylist {
		s.forget("playlists")
	}
	var inLib *bool
	if on && (kind == music.ItemAlbum || kind == music.ItemPlaylist) {
		inLib = boolPtr(true)
	}
	s.noteLibChange(kind, id, inLib, boolPtr(on))
	return nil
}

// addToLibrary adds what id is to the library, or takes it out. An album or
// a playlist goes as SaveAlbum and SavePlaylist have it, which never take out
// a playlist the listener made.
func (s *Source) addToLibrary(kind, id string, on bool) error {
	switch kind {
	case music.ItemAlbum:
		return s.saveAlbum(id, on)
	case music.ItemPlaylist:
		return s.savePlaylist(id, on)
	case music.ItemSong, music.ItemVideo:
	default:
		return fail("unsupported", "")
	}
	defer s.forget("library")
	defer s.forget("recentlyAdded")
	typ := catalogTypes[kind]
	if on {
		if !isCatalogID(id) {
			return nil // a library song is in the library
		}
		own, err := callWithUserToken(s, func(ctx context.Context, tok string) (string, error) {
			return s.libraryClient().AddToLibrary(ctx, tok, typ, id)
		})
		if err != nil {
			return err
		}
		if own != "" {
			s.noteLibraryID(kind, id, own)
		}
		s.noteLibChange(kind, id, boolPtr(true), nil)
		return nil
	}
	own := id
	if isCatalogID(id) {
		own = s.libraryIDOf(kind, id)
		if own == "" {
			if libID := s.inLibrary(typ, id); libID != "" {
				own = libID
				s.noteLibraryID(kind, id, own)
			}
		}
	}
	if own == "" {
		s.noteLibChange(kind, id, boolPtr(false), nil)
		return nil
	}
	// By the catalog's type name, as an album's and a playlist's go.
	if _, err := s.me("/library/"+typ+"/"+own, nil, reqOpts{method: "DELETE"}); err != nil {
		return err
	}
	s.noteLibChange(kind, id, boolPtr(false), nil)
	if own != id {
		s.noteLibChange(kind, own, boolPtr(false), nil)
	}
	return nil
}

// autoplayMost is how many songs to go on with are asked for at a time.
const autoplayMost = 10

// autoplay is songs to go on with after ids, from the station Apple makes
// of them, as the web player's autoplay does.
func (s *Source) autoplay(ids []string) ([]music.Track, error) {
	hasCatalog := false
	for _, id := range ids {
		if isCatalogID(id) {
			hasCatalog = true
			break
		}
	}
	if !hasCatalog {
		return []music.Track{}, nil
	}
	res, err := callWithUserToken(s, func(ctx context.Context, tok string) (amlibrary.ContinuousResult, error) {
		return s.libraryClient().ContinuousStation(ctx, tok, ids, autoplayMost)
	})
	if err != nil {
		return nil, err
	}
	tracks := make([]music.Track, 0, len(res.Tracks))
	for _, song := range res.Tracks {
		tr := s.trackFromAMPSong(song)
		if res.StationID != "" {
			// What goes on is played from the station Apple made.
			tr.Origin = music.Origin{Kind: music.FromStation, ID: res.StationID}
		}
		tracks = append(tracks, tr)
	}
	s.listed(tracks, nil)
	return tracks, nil
}
