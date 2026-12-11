package applemusic

import (
	"bytes"
	"encoding/json"
	"html"
	"regexp"
	"strings"

	"ringo/internal/music"
)

// What Apple's API answers, as far as the source reads it, and what Apple
// calls things, as the app calls them.

// flexString is an ID Apple gives as a string in one place and a number in another.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	if bytes.Equal(b, []byte("null")) {
		*f = ""
		return nil
	}
	*f = flexString(b)
	return nil
}

// text is a title Apple gives as a string in one place (rooms, the
// artist's shelves) and as {stringForDisplay} in another (recommendations).
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		var o struct {
			StringForDisplay string `json:"stringForDisplay"`
		}
		if err := json.Unmarshal(b, &o); err != nil {
			return err
		}
		*t = text(o.StringForDisplay)
		return nil
	}
	var s string
	json.Unmarshal(b, &s)
	*t = text(s)
	return nil
}

// notes are what editors wrote: an object of a short and a standard text
// on albums and playlists, a plain string on a page's paragraph.
type notes struct {
	Short    string `json:"short"`
	Standard string `json:"standard"`
	Name     string `json:"name"`
	Tagline  string `json:"tagline"`
}

func (n *notes) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &n.Standard)
	}
	type plain notes
	return json.Unmarshal(b, (*plain)(n))
}

// long is the fuller of the two texts.
func (n *notes) long() string {
	if n == nil {
		return ""
	}
	return orT(n.Standard, n.Short)
}

func (n *notes) tag() string {
	if n == nil {
		return ""
	}
	return n.Tagline
}

func (n *notes) brief() string {
	if n == nil {
		return ""
	}
	return orT(n.Short, n.Standard)
}

type artwork struct {
	URL        string `json:"url,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	BgColor    string `json:"bgColor,omitempty"`
	TextColor1 string `json:"textColor1,omitempty"`
	TextColor2 string `json:"textColor2,omitempty"`
	TextColor3 string `json:"textColor3,omitempty"`
	TextColor4 string `json:"textColor4,omitempty"`
}

type playParams struct {
	ID          string     `json:"id,omitempty"`
	Kind        string     `json:"kind,omitempty"`
	CatalogID   flexString `json:"catalogId,omitempty"`
	ReportingID string     `json:"reportingId,omitempty"`
	// GlobalID is a library playlist's catalog ID, as CatalogID is a library
	// song's, and VersionHash a catalog playlist's version.
	GlobalID    flexString `json:"globalId,omitempty"`
	VersionHash string     `json:"versionHash,omitempty"`
	// Reporting is false for a song the listener uploaded, whose plays Apple
	// isn't told of.
	Reporting *bool `json:"reporting,omitempty"`
}

type video struct {
	Video        string   `json:"video"`
	PreviewFrame *artwork `json:"previewFrame"`
}

type link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type attributes struct {
	Name             string      `json:"name"`
	ArtistName       string      `json:"artistName"`
	AlbumName        string      `json:"albumName"`
	AlbumArtistName  string      `json:"albumArtistName"`
	Artwork          *artwork    `json:"artwork"`
	DurationInMillis int64       `json:"durationInMillis"`
	URL              string      `json:"url"`
	PlayParams       *playParams `json:"playParams"`
	ReleaseDate      string      `json:"releaseDate"`
	// DateAdded is when a thing of the library came into it.
	DateAdded string `json:"dateAdded"`
	// Description is a playlist's, and a page's paragraph (a plain string).
	Description         *notes `json:"description"`
	EditorialNotes      *notes `json:"editorialNotes"`
	PlainEditorialNotes *notes `json:"plainEditorialNotes"`
	CuratorName         string `json:"curatorName"`
	TrackCount          int    `json:"trackCount"`
	CanEdit             bool   `json:"canEdit"`
	CanDelete           *bool  `json:"canDelete"`
	HasCatalog          bool   `json:"hasCatalog"`
	LastModifiedDate    string `json:"lastModifiedDate"`
	IsLive              bool   `json:"isLive"`
	// Title is a recommendation's, a room's or a shelf's. A recommendation
	// made from one thing the listener has (More Like …) also has its title
	// without that thing's name.
	Title             text     `json:"title"`
	TitleWithoutName  text     `json:"titleWithoutName"`
	ArtistNames       string   `json:"artistNames"` // of a playlist
	Value             int      `json:"value"`
	TTML              string   `json:"ttml"`
	TTMLLocalizations string   `json:"ttmlLocalizations"`
	AudioTraits       []string `json:"audioTraits"` // such as lossless, hi-res-lossless, atmos
	AvatarArtwork     *artwork `json:"avatarArtwork"`
	ExtendedAssetUrls *struct {
		EnhancedHls string `json:"enhancedHls"`
	} `json:"extendedAssetUrls"`

	ContentRating        string              `json:"contentRating"`
	IsAppleDigitalMaster bool                `json:"isAppleDigitalMaster"`
	IsMasteredForItunes  bool                `json:"isMasteredForItunes"`
	TrackNumber          int                 `json:"trackNumber"`
	DiscNumber           int                 `json:"discNumber"`
	ComposerName         string              `json:"composerName"`
	GenreNames           []string            `json:"genreNames"`
	Copyright            string              `json:"copyright"`
	RecordLabel          string              `json:"recordLabel"`
	IsSingle             bool                `json:"isSingle"`
	EditorialArtwork     map[string]*artwork `json:"editorialArtwork"`
	EditorialVideo       map[string]*video   `json:"editorialVideo"`

	// An artist's.
	ArtistBio    string `json:"artistBio"`
	BornOrFormed string `json:"bornOrFormed"`
	IsGroup      bool   `json:"isGroup"`
	Origin       string `json:"origin"`

	// An editorial element's: what it is, and the words over it.
	EditorialElementKind string   `json:"editorialElementKind"`
	DesignBadge          string   `json:"designBadge"`
	DesignTag            string   `json:"designTag"`
	ResourceTypes        []string `json:"resourceTypes"`
	Links                []link   `json:"links"`
	Link                 *link    `json:"link"`
	// A multiroom's head.
	Uber *struct {
		MasterArt        *artwork `json:"masterArt"`
		BackgroundColor  string   `json:"backgroundColor"`
		PrimaryTextColor string   `json:"primaryTextColor"`
		TitleTextColor   string   `json:"titleTextColor"`
	} `json:"uber"`
	// How a recommendation (kind) or an artist's shelf (style) shows.
	Display *struct {
		Kind  string `json:"kind"`
		Style string `json:"style"`
	} `json:"display"`
	HasSeeAll bool `json:"hasSeeAll"`
	// Kind is a station's (streaming, editorial, artistOnly) or a shelf's (TOP_SONGS).
	Kind         string `json:"kind"`
	ShowHostName string `json:"showHostName"`

	// What the listener has of it, asked for by name (personal).
	InFavorites bool `json:"inFavorites"`
	InLibrary   bool `json:"inLibrary"`

	// A storefront's.
	DefaultLanguageTag    string   `json:"defaultLanguageTag"`
	SupportedLanguageTags []string `json:"supportedLanguageTags"`
}

type relationship struct {
	Data []*resource `json:"data"`
	Next string      `json:"next"`
	Href string      `json:"href"`
	// Attributes are a view's: its title, in the language asked for.
	Attributes *struct {
		Title string `json:"title"`
	} `json:"attributes"`
}

func (r *relationship) title() string {
	if r == nil || r.Attributes == nil {
		return ""
	}
	return r.Attributes.Title
}

type resource struct {
	ID            string                   `json:"id"`
	Type          string                   `json:"type"`
	Href          string                   `json:"href"`
	Attributes    *attributes              `json:"attributes"`
	Relationships map[string]*relationship `json:"relationships"`
	Views         map[string]*relationship `json:"views"`
	// Meta is what a pointer says of what it points at in its place, such
	// as how much an album's song is played, or why a recommendation has it.
	Meta *struct {
		Popularity float64 `json:"popularity"`
		Reason     text    `json:"reason"`
		// LibraryPin is where a pin is among the listener's pins.
		LibraryPin *struct {
			PositionUUID string `json:"positionUUID"`
		} `json:"libraryPin"`
	} `json:"meta"`
}

// attrs never answers nil.
func (r *resource) attrs() *attributes {
	if r.Attributes == nil {
		return &attributes{}
	}
	return r.Attributes
}

func (r *resource) related(name string) *relationship {
	if rel := r.Relationships[name]; rel != nil {
		return rel
	}
	return &relationship{}
}

// body is most answers: a page of resources. Asked with
// format[resources]=map, as the web player asks, data and relationships
// only point into Resources, by type and ID.
type body struct {
	Data      []*resource                     `json:"data"`
	Next      string                          `json:"next"`
	Resources map[string]map[string]*resource `json:"resources"`
	Meta      *struct {
		Results struct {
			Order []string `json:"order"`
		} `json:"results"`
		// Total is how many a list has in all, which the library's lists say.
		Total int `json:"total"`
		// Operation holds the library IDs Apple created for POST /v1/me/library?representation=ids.
		Operation map[string]map[string][]*resource `json:"operation"`
	} `json:"meta"`
}

// operationID is the library resource ID Apple returned for adding catalog id of typ.
func operationID(b *body, typ, id string) string {
	if b == nil {
		return ""
	}
	if b.Meta != nil {
		if list := b.Meta.Operation[typ][id]; len(list) > 0 && list[0] != nil && list[0].ID != "" {
			return list[0].ID
		}
	}
	if len(b.Data) == 1 && b.Data[0] != nil && b.Data[0].ID != "" {
		return b.Data[0].ID
	}
	return ""
}

// total is how many the list has in all, or 0 where Apple didn't say.
func (b *body) total() int {
	if b == nil || b.Meta == nil {
		return 0
	}
	return b.Meta.Total
}

// get is what ref points at: itself, when Apple put it in place (no map),
// or nil when it points at nothing the answer has, as an answer cut short
// does. Nothing reads a nil.
func (b *body) get(ref *resource) *resource {
	if ref == nil {
		return nil
	}
	if b != nil {
		if r := b.Resources[ref.Type][ref.ID]; r != nil {
			return r
		}
	}
	if ref.Attributes != nil {
		return ref
	}
	return nil
}

// all is what refs point at, leaving out what they don't.
func (b *body) all(refs []*resource) []*resource {
	out := make([]*resource, 0, len(refs))
	for _, ref := range refs {
		if r := b.get(ref); r != nil {
			out = append(out, r)
		}
	}
	return out
}

// songID is a song's catalog ID, which is what plays: library songs carry it in their playParams.
func songID(item *resource) string {
	if play := item.attrs().PlayParams; play != nil {
		if play.CatalogID != "" {
			return string(play.CatalogID)
		}
		if play.ReportingID != "" && isCatalogID(play.ReportingID) {
			return play.ReportingID
		}
	}
	return item.ID
}

// uploaded says item is a song the listener uploaded to their library,
// which the catalog doesn't have: it plays by its library ID alone. A song
// the catalog no longer has comes without playParams, and doesn't play.
func uploaded(item *resource) bool {
	play := item.attrs().PlayParams
	return item.Type == "library-songs" && play != nil && play.Kind == "song" &&
		isLibrarySong(play.ID) && play.CatalogID == "" && !isCatalogID(play.ReportingID)
}

var albumInURL = regexp.MustCompile(`/album/[^/]+/(\d+)`)

func albumIDOf(item *resource) string {
	if d := item.related("albums").Data; len(d) > 0 && d[0] != nil {
		return d[0].ID
	}
	if m := albumInURL.FindStringSubmatch(item.attrs().URL); m != nil {
		return m[1]
	}
	return ""
}

func artistIDOf(item *resource) string {
	if d := item.related("artists").Data; len(d) > 0 && d[0] != nil {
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

var tags = regexp.MustCompile(`<[^>]*>`)

// plain is editors' HTML as text: tags off, entities read, paragraphs as
// they are.
func plain(s string) string {
	s = strings.ReplaceAll(s, "<br>", "\n")
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br />", "\n")
	return strings.TrimSpace(html.UnescapeString(tags.ReplaceAllString(s, "")))
}

func (s *Source) toTrack(item *resource) music.Track {
	a := item.attrs()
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
	a := item.attrs()
	id := item.ID
	if a.PlayParams != nil && a.PlayParams.CatalogID != "" {
		id = string(a.PlayParams.CatalogID)
	}
	catID := ""
	if item.Type == "library-albums" {
		if d := item.related("catalog").Data; len(d) > 0 && d[0] != nil && isCatalogID(d[0].ID) {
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
	tagline := a.EditorialNotes.tag()
	al := music.Album{
		ID: id, CatalogID: catID, Name: a.Name, ImageURL: s.keptArt(a.Artwork), Artists: artists, Released: a.ReleaseDate,
		Saved:      item.Type == "library-albums" || a.InLibrary,
		Favorite:   a.InFavorites,
		Explicit:   explicit(a),
		Traits:     traits(a),
		Colors:     colors(a.Artwork),
		Notes:      plain(written.long()),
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
	a := item.attrs()
	out := music.Artist{ID: item.ID, Name: a.Name, ImageURL: art(a.Artwork), Genre: genre(a), URL: a.URL, Colors: colors(a.Artwork)}
	out.Bio = plain(a.ArtistBio)
	if out.Bio == "" {
		out.Bio = plain(a.PlainEditorialNotes.long())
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
	a := item.attrs()
	library := item.Type == "library-playlists"
	image := s.keptArt(a.Artwork)
	description := a.Description.long()
	if description == "" {
		description = a.EditorialNotes.brief()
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
		if d := item.related("catalog").Data; len(d) > 0 && d[0] != nil && strings.HasPrefix(d[0].ID, "pl.") {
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
	a := item.attrs()
	out := music.Station{ID: item.ID, Name: a.Name, ImageURL: art(a.Artwork), Description: plain(a.EditorialNotes.brief()), Colors: colors(a.Artwork)}
	// Live radio is a stream, as Apple Music 1 is, not songs picked one by one.
	out.Live = a.IsLive || a.Kind == "streaming"
	out.Subtitle = orT(a.EditorialNotes.tag(), a.ShowHostName)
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
