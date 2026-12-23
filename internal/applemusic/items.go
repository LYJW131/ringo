package applemusic

import (
	"strings"
	"time"

	ambrowse "github.com/SyngUp/amcore-hiro-go/ampapi/browse"
	amplayback "github.com/SyngUp/amcore-hiro-go/playback"

	"ringo/internal/music"
)

// What Apple's pages hold, as the app's shelves show it: each of Apple's
// resources as an Item, and the links of its editors as the Browse pages
// they open.

// item is r as a shelf shows it, or false for what the app can't show or
// open, such as TV episodes.
func (s *Source) item(b *body, r *resource) (music.Item, bool) {
	if r == nil {
		return music.Item{}, false
	}
	a := r.Attrs()
	it := music.Item{
		ID:       r.ID,
		Title:    a.Name,
		ImageURL: s.keptArt(a.Artwork),
		Colors:   colors(a.Artwork),
		Explicit: explicit(a),
		URL:      a.URL,
	}
	if t, err := time.Parse(time.RFC3339, a.DateAdded); err == nil {
		it.Added = t
	}
	switch r.Type {
	case "albums", "library-albums":
		album := s.toAlbum(r)
		if r.Type == "library-albums" && album.CatalogID != "" {
			s.noteLibraryID(music.ItemAlbum, album.CatalogID, album.ID)
		}
		it.Kind, it.ID, it.Album, it.Subtitle, it.ImageURL = music.ItemAlbum, album.ID, &album, a.ArtistName, album.ImageURL
		it.VideoURL = album.VideoURL
		it.TallVideoURL, it.TallURL = tallMotion(a, "")
	case "playlists", "library-playlists":
		p := s.toPlaylist(r)
		if r.Type == "library-playlists" && p.CatalogID != "" {
			s.noteLibraryID(music.ItemPlaylist, p.CatalogID, p.ID)
		}
		if p.ImageURL == "" && a.Artwork == nil {
			p.ImageURL = s.ownCover(r.ID)
		}
		it.Kind, it.Playlist, it.Subtitle, it.ImageURL = music.ItemPlaylist, &p, a.CuratorName, p.ImageURL
		it.VideoURL = p.VideoURL
		it.Artists = a.ArtistNames
		it.TallURL, _ = wide(a, tallArt...)
		it.TallVideoURL, it.TallURL = tallMotion(a, it.TallURL)
	case "artists":
		artist := toArtist(r)
		it.Kind, it.Artist = music.ItemArtist, &artist
	case "library-artists":
		artist := toArtist(r)
		// What the library knows of them is their albums there.
		it.Kind, it.Artist, it.Page = music.ItemArtist, &artist, "library-artist:"+r.ID
		if cat := b.All(r.Related("catalog").Data); len(cat) > 0 {
			it.ImageURL = art(cat[0].Attrs().Artwork)
		}
	case "songs", "library-songs":
		t := s.toTrack(r)
		it.Kind, it.ID, it.Track, it.Subtitle, it.ImageURL = music.ItemSong, t.ID, &t, a.ArtistName, t.Album.ImageURL
	case "music-videos", "library-music-videos":
		t := s.toTrack(r)
		t.Video = true
		if r.Type == "library-music-videos" && isCatalogID(t.ID) && r.ID != "" && r.ID != t.ID {
			s.noteLibraryID(music.ItemVideo, t.ID, r.ID)
		}
		it.Kind, it.ID, it.Track, it.Subtitle, it.ImageURL = music.ItemVideo, t.ID, &t, a.ArtistName, t.Album.ImageURL
		it.WideURL = wideURL(a.Artwork)
	case "stations":
		st := toStation(r)
		if shows := b.All(r.Related("radio-show").Data); len(shows) > 0 && st.Subtitle == "" {
			st.Subtitle = shows[0].Attrs().Name
		}
		it.Kind, it.Station, it.Subtitle, it.WideURL = music.ItemStation, &st, st.Subtitle, st.WideURL
		it.TallURL, _ = wide(a, tallArt...)
		it.TallVideoURL, it.TallURL = tallMotion(a, it.TallURL)
	case "apple-curators", "curators":
		it.Kind, it.Page = music.ItemLink, "curator:"+r.ID
		it.Subtitle = a.ShowHostName
		it.WideURL, _ = wide(a, brickArt...)
	case "editorial-items":
		it.Kind = music.ItemLink
		it.Title = orT(a.Name, a.EditorialNotes.NameOf())
		if a.Link != nil {
			it.URL = a.Link.URL
			it.Page = linkPage(a.Link.URL)
		}
		if it.Page == "" {
			it.Page = linkPage(a.URL)
		}
		var w *artwork
		it.WideURL, w = wide(a, brickArt...)
		it.TallURL, _ = wide(a, tallArt...)
		it.TallVideoURL, it.TallURL = tallMotion(a, it.TallURL)
		if w != nil {
			it.Colors = colors(w)
		}
		if it.ImageURL == "" {
			it.ImageURL = art(w)
		}
	case "library-playlist-folders":
		it.Kind, it.Page = music.ItemLink, "library-folder:"+r.ID
	default:
		return music.Item{}, false
	}
	if it.Note == "" {
		it.Note = plain(a.PlainEditorialNotes.Brief())
	}
	return it, true
}

// tallMotion is an item's picture three to four moving, if Apple has one,
// and the still under it: still, the one made for the card, else the
// video's first frame, which makes the card a tall one, as the web
// player's is. Without a video, still is as it was.
func tallMotion(a *attributes, still string) (string, string) {
	v, first := moving(a, tallMove...)
	if still == "" {
		still = first
	}
	return v, still
}

// items are those of refs the app can show.
func (s *Source) items(b *body, refs []*resource) []music.Item {
	out := []music.Item{}
	for _, r := range b.All(refs) {
		if it, ok := s.item(b, r); ok {
			out = append(out, it)
		}
	}
	return out
}

// wideURL is a picture wider than tall as its template, for Wide.
func wideURL(a *artwork) string {
	if a == nil {
		return ""
	}
	return a.URL
}

// shelfStyle is how a row of items shows when Apple says no more than
// what's in it: songs in columns, videos and categories wide, artists
// round, and the rest as covers.
func shelfStyle(items []music.Item) string {
	if len(items) == 0 {
		return music.ShelfSquare
	}
	count := map[string]int{}
	for _, it := range items {
		count[it.Kind]++
	}
	switch len(items) {
	case count[music.ItemSong]:
		return music.ShelfTracks
	case count[music.ItemVideo], count[music.ItemLink]:
		return music.ShelfBrick
	case count[music.ItemArtist]:
		return music.ShelfCircle
	}
	return music.ShelfSquare
}

// gridStyle is shelfStyle for all of something, on a page of its own: songs
// a row each, the rest in rows that wrap.
func gridStyle(items []music.Item) string {
	if shelfStyle(items) == music.ShelfTracks {
		return music.ShelfList
	}
	return music.ShelfGrid
}

// songItems are the songs of items, which the app plays on from the one
// picked on.
func songItems(items []music.Item) []music.Track {
	var out []music.Track
	for _, it := range items {
		if it.Track != nil && it.Kind == music.ItemSong {
			out = append(out, *it.Track)
		}
	}
	return out
}

// storeTargetPage converts an ampapi/browse.StoreTarget to Ringo's internal Browse page route.
func storeTargetPage(tgt *ambrowse.StoreTarget) string {
	if tgt == nil {
		return ""
	}
	switch tgt.Kind {
	case ambrowse.TargetGrouping:
		return "grouping:" + tgt.ID
	case ambrowse.TargetRoom:
		return "room:" + tgt.ID
	case ambrowse.TargetMultiRoom:
		return "multiroom:" + tgt.ID
	case ambrowse.TargetCharts:
		if tgt.GenreID != "" {
			return "charts:" + tgt.GenreID
		}
		return "charts"
	case ambrowse.TargetChart:
		return "chart|" + tgt.Path
	case ambrowse.TargetCurator:
		return "curator:" + tgt.ID
	case ambrowse.TargetArtistView:
		return "artist-view:" + tgt.ID + ":" + tgt.View
	case ambrowse.TargetLabel:
		return "label:" + tgt.ID
	case ambrowse.TargetResourceView:
		return "view:" + tgt.ResourceType + ":" + tgt.ID + ":" + tgt.View
	case ambrowse.TargetRecommendation:
		return "rec:" + tgt.ID
	case ambrowse.TargetLibraryArtist:
		return "library-artist:" + tgt.ID
	case ambrowse.TargetLibraryFolder:
		return "library-folder:" + tgt.ID
	default:
		return ""
	}
}

// linkPage is the Browse page an editor's link opens, delegated to ampapi/browse.ParseStoreLink.
func linkPage(raw string) string {
	tgt, ok := ambrowse.ParseStoreLink(raw)
	if !ok {
		return ""
	}
	return storeTargetPage(&tgt)
}

func (s *Source) browseTrack(item ambrowse.Item) music.Track {
	if item.RawType == "songs" {
		s.noteAudioHints(item.ID, amplayback.AudioHints{
			TraitsKnown: item.AudioTraits != nil,
			Traits:      item.AudioTraits,
			MasterKnown: item.ExtendedAssetURLsKnown || strings.TrimSpace(item.EnhancedHLS) != "",
			MasterURL:   item.EnhancedHLS,
		})
	} else if item.RawType == "library-songs" && !item.Uploaded && isCatalogID(item.ID) {
		s.noteAudioMaster(item.ID, item.AudioTraits, item.EnhancedHLS)
	}
	s.noteDuration(item.ID, item.DurationMS)
	artists := []music.Artist{artistOf("songs", item.ID, item.Subtitle)}
	if item.ArtistID != "" {
		artists[0].ID = item.ArtistID
	}
	imgURL := s.keptArt(&artwork{URL: item.ImageURL})
	tr := music.Track{
		ID:      item.ID,
		Name:    item.Title,
		Artists: artists,
		Album: music.Album{
			ID:       item.AlbumID,
			Name:     item.AlbumName,
			ImageURL: imgURL,
			Artists:  artists,
		},
		Duration:    item.DurationMS,
		URL:         item.URL,
		Unavailable: !item.Uploaded && !isCatalogID(item.ID),
		Uploaded:    item.Uploaded,
		Number:      item.TrackNumber,
		Disc:        item.DiscNumber,
		Explicit:    item.Explicit,
		Traits:      traitsFrom(item.AudioTraits, false),
		Popular:     item.Popular,
		Video:       item.Kind == ambrowse.ItemVideo,
		Saved:       item.InLibrary,
		SavedKnown:  strings.HasPrefix(item.RawType, "library-"),
	}
	s.noteTrack(tr)
	return tr
}

func (s *Source) fillLibraryPlaylistFlags(pl *music.Playlist) {
	s.keptMu.Lock()
	e, _ := s.entries.get("playlists")
	s.keptMu.Unlock()
	if e != nil && !e.at.IsZero() {
		if lists, ok := e.value.([]*resource); ok {
			for _, r := range lists {
				if r != nil && r.ID == pl.ID {
					a := r.Attrs()
					pl.Mine = a.CanEdit
					pl.Saved = !a.CanEdit
					pl.Fixed = a.CanDelete != nil && !*a.CanDelete && !a.HasCatalog
					return
				}
			}
		}
	}
}

func (s *Source) browseItem(item ambrowse.Item) (music.Item, bool) {
	imgURL := s.keptArt(&artwork{URL: item.ImageURL})
	it := music.Item{
		ID:           item.ID,
		Title:        item.Title,
		Subtitle:     item.Subtitle,
		Badge:        item.Badge,
		Artists:      item.Artists,
		Note:         item.Note,
		ImageURL:     imgURL,
		WideURL:      item.WideURL,
		TallURL:      item.TallURL,
		VideoURL:     item.VideoURL,
		TallVideoURL: item.TallVideoURL,
		Colors:       musicColors(item.Colors),
		Explicit:     item.Explicit,
		Added:        item.Added,
		Page:         storeTargetPage(item.Target),
		URL:          item.URL,
	}
	switch item.Kind {
	case ambrowse.ItemAlbum:
		var artists []music.Artist
		if item.Subtitle != "" || item.ArtistID != "" {
			artists = []music.Artist{artistOf("albums", item.ID, item.Subtitle)}
			if item.ArtistID != "" {
				artists[0].ID = item.ArtistID
			}
		}
		al := music.Album{
			ID:         item.ID,
			CatalogID:  item.CatalogID,
			Name:       item.Title,
			ImageURL:   imgURL,
			Artists:    artists,
			Released:   item.ReleaseDate,
			Saved:      item.InLibrary,
			Uploaded:   item.Uploaded,
			Explicit:   item.Explicit,
			Traits:     traitsFrom(item.AudioTraits, false),
			Colors:     it.Colors,
			Genre:      item.Genre,
			TrackCount: item.TrackCount,
			VideoURL:   item.VideoURL,
			Favorite:   item.InFavorites,
			URL:        item.URL,
		}
		if item.RawType == "library-albums" && al.CatalogID != "" {
			s.noteLibraryID(music.ItemAlbum, al.CatalogID, al.ID)
		}
		s.noteAlbum(al)
		it.Kind, it.Album = music.ItemAlbum, &al
	case ambrowse.ItemPlaylist:
		if imgURL == "" {
			imgURL = s.ownCover(item.ID)
			it.ImageURL = imgURL
		}
		library := item.RawType == "library-playlists"
		pl := music.Playlist{
			ID:         item.ID,
			CatalogID:  item.CatalogID,
			Name:       item.Title,
			ImageURL:   imgURL,
			Owner:      item.Subtitle,
			TrackCount: item.TrackCount,
			Saved:      library || item.InLibrary,
			Colors:     it.Colors,
			Traits:     traitsFrom(item.AudioTraits, false),
			VideoURL:   item.VideoURL,
			Favorite:   item.InFavorites,
			URL:        item.URL,
		}
		if library {
			s.fillLibraryPlaylistFlags(&pl)
			if pl.CatalogID != "" {
				s.noteLibraryID(music.ItemPlaylist, pl.CatalogID, pl.ID)
			}
		}
		it.Kind, it.Playlist = music.ItemPlaylist, &pl
	case ambrowse.ItemArtist:
		ar := music.Artist{
			ID:       item.ID,
			Name:     item.Title,
			ImageURL: art(&artwork{URL: item.ImageURL}),
			Genre:    item.Genre,
			WideURL:  item.WideURL,
			VideoURL: item.VideoURL,
			Colors:   it.Colors,
			Favorite: item.InFavorites,
			URL:      item.URL,
		}
		it.Kind, it.Artist, it.ImageURL = music.ItemArtist, &ar, ar.ImageURL
	case ambrowse.ItemSong:
		tr := s.browseTrack(item)
		it.Kind, it.Track, it.ImageURL = music.ItemSong, &tr, tr.Album.ImageURL
	case ambrowse.ItemVideo:
		tr := s.browseTrack(item)
		it.Kind, it.Track, it.ImageURL = music.ItemVideo, &tr, tr.Album.ImageURL
	case ambrowse.ItemStation:
		st := music.Station{
			ID:       item.ID,
			Name:     item.Title,
			ImageURL: art(&artwork{URL: item.ImageURL}),
			Live:     item.IsLive,
			Subtitle: item.Subtitle,
			WideURL:  item.WideURL,
			Colors:   it.Colors,
		}
		it.Kind, it.Station, it.ImageURL = music.ItemStation, &st, st.ImageURL
	case ambrowse.ItemLink, ambrowse.ItemCurator, ambrowse.ItemFolder:
		it.Kind = music.ItemLink
	default:
		return music.Item{}, false
	}
	return it, true
}

func (s *Source) browseItems(items []ambrowse.Item) []music.Item {
	out := make([]music.Item, 0, len(items))
	for _, item := range items {
		if it, ok := s.browseItem(item); ok {
			out = append(out, it)
		}
	}
	return out
}

func (s *Source) browseSection(sec ambrowse.Section) music.Section {
	out := music.Section{
		Title:    sec.Title,
		Subtitle: sec.Subtitle,
		Style:    string(sec.Style),
		Items:    s.browseItems(sec.Items),
		MorePage: storeTargetPage(sec.MoreTarget),
		Kicker:   sec.Kicker,
	}
	if sec.Seed != nil {
		if seed, ok := s.browseItem(*sec.Seed); ok {
			out.Seed = &seed
		}
	}
	return out
}

func (s *Source) browsePage(p *ambrowse.Page) *music.Browse {
	if p == nil {
		return &music.Browse{}
	}
	out := &music.Browse{
		Title:       p.Title,
		Subtitle:    p.Subtitle,
		Description: p.Description,
		ImageURL:    art(&artwork{URL: p.ImageURL}),
		WideURL:     p.WideURL,
		Colors:      musicColors(p.Colors),
		Total:       p.Total,
	}
	if len(p.Sections) > 0 {
		out.Sections = make([]music.Section, 0, len(p.Sections))
		for _, sec := range p.Sections {
			out.Sections = append(out.Sections, s.browseSection(sec))
		}
	}
	return out
}
