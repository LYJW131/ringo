package applemusic

import (
	"regexp"
	"strings"

	"github.com/SyngUp/amcore-hiro-go/ampapi"

	"ringo/internal/music"
)

// What Apple's API answers, as far as the source reads it, and what Apple
// calls things, as the app calls them. JSON:API graph decoding and resource
// models live in github.com/SyngUp/amcore-hiro-go/ampapi.

type (
	flexString   = ampapi.FlexString
	text         = ampapi.DisplayText
	notes        = ampapi.EditorialNotes
	artwork      = ampapi.Artwork
	playParams   = ampapi.PlayParams
	video        = ampapi.EditorialVideoClip
	link         = ampapi.Link
	attributes   = ampapi.Attributes
	relationship = ampapi.Relationship
	resource     = ampapi.Resource
	body         = ampapi.Document
)

// operationID is the library resource ID Apple returned for adding catalog id of typ.
func operationID(b *body, typ, id string) string { return b.OperationID(typ, id) }

// songID is a song's catalog ID, which is what plays: library songs carry it in their playParams.
func songID(item *resource) string { return ampapi.ResolveSongID(item) }

// uploaded says item is a song the listener uploaded to their library,
// which the catalog doesn't have: it plays by its library ID alone. A song
// the catalog no longer has comes without playParams, and doesn't play.
func uploaded(item *resource) bool { return ampapi.IsUploadedLibrarySong(item) }

var albumInURL = regexp.MustCompile(`/album/[^/]+/(\d+)`)

func albumIDOf(item *resource) string {
	if d := item.Related("albums").Data; len(d) > 0 && d[0] != nil {
		return d[0].ID
	}
	if m := albumInURL.FindStringSubmatch(item.Attrs().URL); m != nil {
		return m[1]
	}
	return ""
}

func artistIDOf(item *resource) string {
	if d := item.Related("artists").Data; len(d) > 0 && d[0] != nil {
		return d[0].ID
	}
	return ""
}

// byName is an artist without an ID, by name: the artist page looks them up.
func byName(name string) music.Artist { return music.Artist{ID: "name:" + name, Name: name} }

// artistOf is the artist of a catalog song or album (typ is songs or
// albums) that came without its artists: the artist page asks the catalog
// who that song's or album's are, which a search for the name can't tell
// (LiSA is not LISA). Of what isn't in the catalog, they're known by name.
func artistOf(typ, id, name string) music.Artist {
	if !isCatalogID(id) {
		return byName(name)
	}
	return music.Artist{ID: "of:" + typ + ":" + id + ":" + name, Name: name}
}

// artistOfParts takes an artistOf ID apart.
func artistOfParts(id string) (typ, of, name string, ok bool) {
	parts := strings.SplitN(id, ":", 4)
	if len(parts) != 4 || parts[0] != "of" {
		return "", "", "", false
	}
	return parts[1], parts[2], parts[3], true
}

// colors are those Apple gives with a picture.
func colors(a *artwork) music.Colors {
	if a == nil {
		return music.Colors{}
	}
	return music.Colors{BG: a.BgColor, Text1: a.TextColor1, Text2: a.TextColor2, Text3: a.TextColor3, Text4: a.TextColor4}
}

// traits are how it sounds at its best: the web player shows a badge for
// each of these audioTraits, and Digital Master for either flag.
func traits(a *attributes) music.Traits {
	return traitsFrom(a.AudioTraits, a.IsAppleDigitalMaster || a.IsMasteredForItunes)
}

func traitsFrom(audioTraits []string, digitalMaster bool) music.Traits {
	var t music.Traits
	for _, x := range audioTraits {
		switch x {
		case "lossless":
			t.Lossless = true
		case "hi-res-lossless":
			t.HiRes = true
		case "atmos":
			t.Atmos = true
		}
	}
	t.DigitalMaster = digitalMaster
	return t
}

func explicit(a *attributes) bool { return a.ContentRating == "explicit" }

func genre(a *attributes) string {
	if len(a.GenreNames) > 0 {
		return a.GenreNames[0]
	}
	return ""
}

// wide is the first of the editorial pictures named that there is, as its
// template with {w}, {h}, {c} and {f} left for music.Wide.
func wide(a *attributes, names ...string) (string, *artwork) {
	for _, n := range names {
		if w := a.EditorialArtwork[n]; w != nil && w.URL != "" {
			return w.URL, w
		}
	}
	return "", nil
}

// motion is the first of the moving pictures named that there is.
func motion(a *attributes, names ...string) string {
	v, _ := moving(a, names...)
	return v
}

// moving is the first of the moving pictures named that there is, with the
// template of its first frame as a still, for where there's no still made
// for the place it plays in.
func moving(a *attributes, names ...string) (video, still string) {
	for _, n := range names {
		if v := a.EditorialVideo[n]; v != nil && v.Video != "" {
			if v.PreviewFrame != nil {
				still = v.PreviewFrame.URL
			}
			return v.Video, still
		}
	}
	return "", ""
}

// The pictures, by what shows them: wider than tall, across a hero or a
// page's head; taller than wide, for a card of Home's picks (superHeroTall
// has the picture's title and Apple's mark drawn in it, staticDetailTall
// neither). And the moving ones, as the web player picks them: the cover
// moving, square, for the head of an album's or a playlist's page; three to
// four for a card of Home's picks; sixteen to nine across the head of an
// artist's page, the wide one first, which Music on the Mac plays there
// (the fullscreen one is another film); and wide for a hero.
var (
	heroArt    = []string{"subscriptionHero", "superHeroWide", "storeFlowcase", "bannerUber", "epicStageWide", "centeredFullscreenBackground"}
	tallArt    = []string{"superHeroTall", "staticDetailTall"}
	brickArt   = []string{"subscriptionCover", "superHeroWide", "subscriptionHero", "storeFlowcase", "bannerUber"}
	squareMove = []string{"motionDetailSquare", "motionSquareVideo1x1", "motionArtistSquare1x1"}
	tallMove   = []string{"motionTallVideo3x4"}
	artistMove = []string{"motionArtistWide16x9", "motionArtistFullscreen16x9"}
	wideMove   = []string{"motionWideVideo21x9", "motionMediumVideo16x9", "motionArtistWide16x9", "motionArtistFullscreen16x9", "motionDetailTall"}
)

// plain is editors' HTML as text: tags off, entities read, paragraphs as
// they are.
func plain(s string) string { return ampapi.StripHTML(s) }

func (s *Source) toTrack(item *resource) music.Track {
	a := item.Attrs()
	id := songID(item)
	if item.Type == "songs" {
		s.noteAudio(id, a)
	}
	s.noteDuration(id, a.DurationInMillis)
	artists := []music.Artist{artistOf("songs", id, a.ArtistName)}
	if artistID := artistIDOf(item); artistID != "" {
		artists[0].ID = artistID
	}
	albumArtists := artists
	if a.AlbumArtistName != "" {
		albumArtists = []music.Artist{artistOf("albums", albumIDOf(item), a.AlbumArtistName)}
	}
	own := uploaded(item)
	tr := music.Track{
		ID:      id,
		Name:    a.Name,
		Artists: artists,
		Album: music.Album{
			ID:       albumIDOf(item),
			Name:     a.AlbumName,
			ImageURL: s.keptArt(a.Artwork),
			Artists:  albumArtists,
		},
		Duration:    a.DurationInMillis,
		URL:         a.URL,
		Unavailable: !own && (!isCatalogID(id) || (a.PlayParams == nil && !strings.HasPrefix(item.ID, "i."))),
		Uploaded:    own,
		Number:      a.TrackNumber,
		Disc:        a.DiscNumber,
		Explicit:    explicit(a),
		Traits:      traits(a),
		Composer:    a.ComposerName,
		Video:       strings.HasSuffix(item.Type, "music-videos"),
		// What the library lists is in it; the catalog's songs say so only
		// when asked (askInLibrary), and then only those that are.
		Saved:      strings.HasPrefix(item.Type, "library-") || a.InLibrary,
		SavedKnown: strings.HasPrefix(item.Type, "library-"),
	}
	s.noteTrack(tr)
	return tr
}

// songsOf is the songs among items, music videos left out.
func (s *Source) songsOf(items []*resource) []music.Track {
	out := []music.Track{}
	for _, i := range items {
		if i != nil && (i.Type == "songs" || i.Type == "library-songs") {
			out = append(out, s.toTrack(i))
		}
	}
	return out
}

func (s *Source) toAlbum(item *resource) music.Album {
	a := item.Attrs()
	id := item.ID
	if a.PlayParams != nil && a.PlayParams.CatalogID != "" {
		id = string(a.PlayParams.CatalogID)
	}
	catID := ""
	if item.Type == "library-albums" {
		if d := item.Related("catalog").Data; len(d) > 0 && d[0] != nil && isCatalogID(d[0].ID) {
			catID = d[0].ID
		}
	}
	var artists []music.Artist
	if a.ArtistName != "" {
		artists = []music.Artist{artistOf("albums", id, a.ArtistName)}
		if artistID := artistIDOf(item); artistID != "" {
			artists[0].ID = artistID
		}
	}
	written := a.EditorialNotes
	if written == nil {
		written = a.PlainEditorialNotes
	}
	tagline := a.EditorialNotes.Tag()
	al := music.Album{
		ID: id, CatalogID: catID, Name: a.Name, ImageURL: s.keptArt(a.Artwork), Artists: artists, Released: a.ReleaseDate,
		Saved:      item.Type == "library-albums" || a.InLibrary,
		Favorite:   a.InFavorites,
		Explicit:   explicit(a),
		Traits:     traits(a),
		Colors:     colors(a.Artwork),
		Notes:      plain(written.Long()),
		Tagline:    tagline,
		Genre:      genre(a),
		Label:      a.RecordLabel,
		Copyright:  a.Copyright,
		TrackCount: a.TrackCount,
		Single:     a.IsSingle,
		VideoURL:   motion(a, squareMove...),
		URL:        a.URL,
	}
	s.noteAlbum(al)
	return al
}

func (s *Source) toAlbums(items []*resource) []music.Album {
	out := []music.Album{}
	for _, i := range items {
		if i != nil {
			out = append(out, s.toAlbum(i))
		}
	}
	return out
}

func toArtist(item *resource) music.Artist {
	a := item.Attrs()
	out := music.Artist{ID: item.ID, Name: a.Name, ImageURL: art(a.Artwork), Genre: genre(a), URL: a.URL, Colors: colors(a.Artwork)}
	out.Bio = plain(a.ArtistBio)
	if out.Bio == "" {
		out.Bio = plain(a.PlainEditorialNotes.Long())
	}
	out.Born, out.Origin, out.Group = a.BornOrFormed, a.Origin, a.IsGroup
	// The head of their page, as Music on the Mac has it: their picture
	// moving, across the page, where Apple made one for it, its first frame
	// the still until it plays; else their round photo. A banner made for
	// them, or their photo cut wide, isn't shown there.
	if u, w := wide(a, "centeredFullscreenBackground"); u != "" {
		out.WideURL, out.Colors = u, colors(w)
	}
	var still string
	out.VideoURL, still = moving(a, artistMove...)
	if out.VideoURL != "" && out.WideURL == "" {
		out.WideURL = still
	}
	return out
}

func (s *Source) toPlaylist(item *resource) music.Playlist {
	a := item.Attrs()
	library := item.Type == "library-playlists"
	image := s.keptArt(a.Artwork)
	description := a.Description.Long()
	if description == "" {
		description = a.EditorialNotes.Brief()
	}
	out := music.Playlist{
		ID:          item.ID,
		Name:        a.Name,
		ImageURL:    image,
		Description: plain(description),
		Owner:       a.CuratorName,
		TrackCount:  a.TrackCount,
		Mine:        library && a.CanEdit,
		Saved:       library && !a.CanEdit,
		Fixed:       library && a.CanDelete != nil && !*a.CanDelete && !a.HasCatalog,
		Modified:    a.LastModifiedDate,
		Colors:      colors(a.Artwork),
		Traits:      traits(a),
		VideoURL:    motion(a, squareMove...),
		URL:         a.URL,
	}
	if play := a.PlayParams; play != nil {
		out.Version = play.VersionHash
		if library {
			out.CatalogID = string(play.CatalogID)
			if out.CatalogID == "" {
				out.CatalogID = string(play.GlobalID)
			}
		}
	}
	if library && out.CatalogID == "" {
		if d := item.Related("catalog").Data; len(d) > 0 && d[0] != nil && strings.HasPrefix(d[0].ID, "pl.") {
			out.CatalogID = d[0].ID
		}
	}
	return out
}

func (s *Source) toPlaylists(items []*resource) []music.Playlist {
	out := []music.Playlist{}
	for _, i := range items {
		if i != nil {
			out = append(out, s.toPlaylist(i))
		}
	}
	return out
}

func toStation(item *resource) music.Station {
	a := item.Attrs()
	out := music.Station{ID: item.ID, Name: a.Name, ImageURL: art(a.Artwork), Description: plain(a.EditorialNotes.Brief()), Colors: colors(a.Artwork)}
	// Live radio is a stream, as Apple Music 1 is, not songs picked one by one.
	out.Live = a.IsLive || a.Kind == "streaming"
	out.Subtitle = orT(a.EditorialNotes.Tag(), a.ShowHostName)
	if out.Subtitle == "" && out.Live {
		out.Subtitle = out.Description
	}
	if u, w := wide(a, "bannerUber", "subscriptionHero", "superHeroWide", "storeFlowcase", "backgroundStatic1x1"); u != "" {
		out.WideURL = u
		if out.Colors.BG == "" {
			out.Colors = colors(w)
		}
	}
	return out
}
