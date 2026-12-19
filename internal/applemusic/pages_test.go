package applemusic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// Apple Music's pages, from answers Apple gave (testdata/, cut short; see
// live_pages_test.go for the real thing): what each page's sections are,
// how they show, and where their See All and next parts lead.

// apple is a stand-in for amp-api that answers from testdata by path, and
// keeps what it was asked.
type apple struct {
	t      *testing.T
	mu     sync.Mutex
	asked  []*url.URL
	routes []route
}

type route struct {
	path   *regexp.Regexp
	answer func(r *http.Request) any // a testdata file's name, or what to answer as JSON
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func isAMPHost(host string) bool {
	return host == "amp-api.music.apple.com" || host == "amp-api-edge.music.apple.com"
}

func (a *apple) serve(r *http.Request) *http.Response {
	if r.Method == "HEAD" || !isAMPHost(r.URL.Hostname()) {
		return answer(404, "")
	}
	a.mu.Lock()
	a.asked = append(a.asked, r.URL)
	a.mu.Unlock()
	for _, rt := range a.routes {
		if rt.path.MatchString(r.URL.Path) {
			switch v := rt.answer(r).(type) {
			case string:
				if strings.HasSuffix(v, ".json") {
					return answer(200, fixture(a.t, v))
				}
				return answer(404, "")
			case *http.Response:
				return v
			default:
				return answer(200, v)
			}
		}
	}
	return answer(404, "")
}

// last is the last request made to a path matching p.
func (a *apple) last(p string) *url.URL {
	a.mu.Lock()
	defer a.mu.Unlock()
	re := regexp.MustCompile(p)
	for i := len(a.asked) - 1; i >= 0; i-- {
		if re.MatchString(a.asked[i].Path) {
			return a.asked[i]
		}
	}
	return nil
}

func fixed(name string) func(*http.Request) any { return func(*http.Request) any { return name } }

var usStorefront = map[string]any{"data": []any{map[string]any{"id": "us", "type": "storefronts", "attributes": map[string]any{
	"defaultLanguageTag": "en-US", "supportedLanguageTags": []string{"en-US", "es-MX"},
}}}}

// newApple is the catalog of the US, signed out, as testdata has it.
func newApple(t *testing.T) (*testSource, *apple) {
	a := &apple{t: t}
	a.routes = []route{
		{regexp.MustCompile(`^/v1/storefronts/us$`), func(*http.Request) any { return usStorefront }},
		{regexp.MustCompile(`^/v1/storefronts/cn$`), fixed("storefront-cn.json")},
		{regexp.MustCompile(`^/v1/editorial/\w+/groupings$`), func(r *http.Request) any {
			if r.URL.Query().Get("name") == "radio" {
				return "radio-us.json"
			}
			return "new-us.json"
		}},
		{regexp.MustCompile(`^/v1/editorial/us/rooms/\d+$`), fixed("room-us.json")},
		{regexp.MustCompile(`^/v1/editorial/us/multirooms/\d+$`), fixed("multiroom-us.json")},
		{regexp.MustCompile(`^/v1/catalog/us/charts$`), fixed("charts-us.json")},
		{regexp.MustCompile(`^/v1/catalog/us/search$`), func(r *http.Request) any {
			if r.URL.Query().Get("groups") != "" {
				return "search-more-us.json"
			}
			return "search-us.json"
		}},
		{regexp.MustCompile(`^/v1/recommendations/us$`), fixed("search-landing-us.json")},
		{regexp.MustCompile(`^/v1/catalog/us/artists/159260351$`), fixed("artist-us.json")},
		{regexp.MustCompile(`^/v1/catalog/us/albums/1440935467$`), fixed("album-us.json")},
	}
	return newTestSource(t, a.serve), a
}

func styles(b *music.Browse) []string {
	var out []string
	for _, s := range b.Sections {
		out = append(out, s.Style)
	}
	return out
}

func browse(t *testing.T, ts *testSource, page string) *music.Browse {
	t.Helper()
	b, err := ts.Browse(page)
	if err != nil {
		t.Fatalf("%s: %v", page, err)
	}
	return b
}

// New is its editors' elements in order, each in its style, the heroes with
// their badges over wide pictures, a row's See All its own room, and the
// genres' links their pages.
func TestNewPage(t *testing.T) {
	ts, a := newApple(t)
	b := browse(t, ts, music.PageNew)
	want := []string{"hero", "square", "tracks", "square", "square", "square", "square", "tracks", "square", "square", "square", "square", "square", "square", "square", "square", "brick", "square", "links", "links"}
	if got := styles(b); !slices.Equal(got, want) {
		t.Errorf("styles %q", got)
	}
	// The first a feature's own picture, the next a playlist's.
	heroes := b.Sections[0].Items
	if h := heroes[0]; h.Badge == "" || !strings.Contains(h.WideURL, "{w}x{h}") || h.Colors.BG == "" || h.Kind != music.ItemLink || h.Page != "multiroom:6820621614" {
		t.Errorf("hero %+v", h)
	}
	// A HeroCustom's words are its title, under its badge, as the web player
	// has them: it showed its badge twice, and its words over the picture.
	if h := heroes[0]; h.Badge != "THE WOMAN WE NEEDED" || h.Title != "In 2026, Olivia Dean was the sound of unconditional love." || h.Note != "" || h.Subtitle != "" {
		t.Errorf("HeroCustom: badge %q, title %q, subtitle %q, note %q", h.Badge, h.Title, h.Subtitle, h.Note)
	}
	if h := heroes[1]; h.Badge == "" || !strings.Contains(h.WideURL, "{w}x{h}") || h.Kind != music.ItemPlaylist || h.Playlist == nil || h.Title == "" {
		t.Errorf("hero %+v", h)
	}
	songs := b.Sections[2].Items
	if songs[0].Kind != music.ItemSong || songs[0].Track == nil || songs[0].Track.Name == "" {
		t.Errorf("a song of Best New Songs: %+v", songs[0])
	}
	if b.Sections[1].MorePage != "room:6827375194" {
		t.Fatalf("See All: %q", b.Sections[1].MorePage)
	}
	room := browse(t, ts, b.Sections[1].MorePage)
	if u := a.last(`/rooms/`); u == nil || u.Path != "/v1/editorial/us/rooms/6827375194" {
		t.Errorf("asked %v", u)
	}
	if len(room.Sections) != 1 || room.Sections[0].Style != music.ShelfGrid || len(room.Sections[0].Items) == 0 {
		t.Errorf("room %s", shape(room))
	}
	genres := b.Sections[len(b.Sections)-1].Items
	if genres[0].Page != "grouping:168981" {
		t.Errorf("a genre: %+v", genres[0])
	}
	// Signed out, the page for those who don't subscribe.
	if u := a.last(`/groupings$`); u.Query().Get("tabs") != "nonsubscriber" || u.Query().Get("format[resources]") != "map" {
		t.Errorf("asked %v", u)
	}
}

// Home's picks are cards three to four whoever Apple says they're for: a
// reason sits on the reference and not on the thing it points at, a playlist's
// artists and tall picture come with it, and a "more like" shelf keeps its
// seed apart from the sentence that names it, unless Apple didn't give the
// seed.
func TestListenNowPortraits(t *testing.T) {
	ts, a := newApple(t)
	ts.storage.set(userTokenKey, "token")
	a.routes = append(a.routes, route{regexp.MustCompile(`^/v1/me/recommendations$`), fixed("listen-now-us.json")})
	b, err := ts.Home()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{music.ShelfPortrait, music.ShelfPortrait, music.ShelfSquare, music.ShelfSquare, music.ShelfSquare}
	if got := styles(b); !slices.Equal(got, want) {
		t.Fatalf("styles %q", got)
	}
	picks := b.Sections[0].Items
	if len(picks) != 3 || picks[0].Badge != "Listen Again" || picks[1].Badge != "Made for You" {
		t.Fatalf("picks %+v", picks)
	}
	if picks[0].TallURL != "" || picks[0].ImageURL == "" || picks[0].Colors.BG != "304a6e" {
		t.Errorf("an album is its cover and colors: %+v", picks[0])
	}
	if !strings.Contains(picks[1].TallURL, "p1tall") || !strings.Contains(picks[2].TallURL, "r1tall") {
		t.Errorf("tall pictures: %q, %q", picks[1].TallURL, picks[2].TallURL)
	}
	mix := b.Sections[1].Items[0]
	if mix.Badge != "" || mix.Artists != "The Polar Lights, Quiet Hours, Paper Sails and more" || !strings.Contains(mix.TallURL, "p2static") {
		t.Errorf("a made-for-you playlist: %+v", mix)
	}
	seeded := b.Sections[2]
	if seeded.Seed == nil || seeded.Seed.Title != "Paper Boats" || seeded.Seed.ImageURL == "" || seeded.Kicker != "More Like" || seeded.Title != "More Like Paper Boats" {
		t.Errorf("a seeded shelf: seed %+v, kicker %q, title %q", seeded.Seed, seeded.Kicker, seeded.Title)
	}
	if lonely := b.Sections[4]; lonely.Seed != nil || lonely.Kicker != "" || lonely.Title != "Fans of Nobody Like" {
		t.Errorf("a shelf whose seed Apple left out: %+v", lonely)
	}
	if u := a.last(`/recommendations$`); !strings.Contains(u.Query().Get("extend[playlists]"), "editorialArtwork") {
		t.Errorf("asked %v", u)
	}
	// Their moving pictures, which Home sends only when asked: three to four
	// over the card's own still, or with only a video, its first frame the
	// still; and a playlist's cover moving, square, for its page.
	if p := picks[1]; !strings.Contains(p.TallVideoURL, "p1motion") || !strings.Contains(p.TallURL, "p1tall") || !strings.Contains(p.VideoURL, "p1square") {
		t.Errorf("a playlist's moving pictures: tall %q over %q, square %q", p.TallVideoURL, p.TallURL, p.VideoURL)
	}
	if p := picks[2]; !strings.Contains(p.TallVideoURL, "r1motion") || !strings.Contains(p.TallURL, "r1tall") {
		t.Errorf("a station's: %q over %q", p.TallVideoURL, p.TallURL)
	}
	if al := seeded.Items[0]; !strings.Contains(al.TallVideoURL, "a3motion") || !strings.Contains(al.TallURL, "a3motionframe") {
		t.Errorf("an album with only a video: %q over %q", al.TallVideoURL, al.TallURL)
	}
	if picks[0].TallVideoURL != "" || picks[0].TallURL != "" {
		t.Errorf("an album without: %+v", picks[0])
	}
	u := a.last(`/recommendations$`).Query()
	for _, k := range []string{"extend[albums]", "extend[playlists]", "extend[stations]"} {
		if !strings.Contains(u.Get(k), "editorialVideo") {
			t.Errorf("%s: %q", k, u.Get(k))
		}
	}
}

// Radio leads with Apple Music 1 as a hero, and what's on the air as a live shelf.
func TestRadioPage(t *testing.T) {
	ts, _ := newApple(t)
	b := browse(t, ts, music.PageRadio)
	if got := styles(b); len(got) < 2 || got[0] != music.ShelfHero || got[1] != music.ShelfLive {
		t.Fatalf("styles %q", got)
	}
	for _, it := range b.Sections[1].Items {
		if it.Kind != music.ItemStation || it.Station == nil || !it.Station.Live {
			t.Errorf("on the air: %+v", it)
		}
	}
}

// A feature is headed by its own picture, kept as a template, in its colors.
func TestMultiroom(t *testing.T) {
	ts, _ := newApple(t)
	b := browse(t, ts, "multiroom:6820621614")
	if !strings.Contains(b.WideURL, "{w}x{h}") || b.Colors.BG != "92a8b6" || b.Title == "" {
		t.Errorf("head %q %+v %q", b.WideURL, b.Colors, b.Title)
	}
	if got := styles(b); len(got) == 0 || got[0] != music.ShelfText || b.Sections[0].Subtitle == "" {
		t.Errorf("styles %q", got)
	}
}

// The charts are in Apple's order, a city's and the world's daily charts
// playlists, each with all of it a page of its own, from its start.
func TestCharts(t *testing.T) {
	ts, _ := newApple(t)
	b := browse(t, ts, "charts")
	want := []string{"tracks", "square", "square", "square", "square", "brick"}
	if got := styles(b); !slices.Equal(got, want) {
		t.Errorf("styles %q", got)
	}
	kinds := []string{music.ItemSong, music.ItemPlaylist, music.ItemPlaylist, music.ItemPlaylist, music.ItemAlbum, music.ItemVideo}
	for i, s := range b.Sections[:min(len(b.Sections), len(kinds))] {
		if s.Items[0].Kind != kinds[i] {
			t.Errorf("%d: %s", i, s.Items[0].Kind)
		}
		if !strings.HasPrefix(s.MorePage, "chart|/v1/catalog/us/charts?") || strings.Contains(s.MorePage, "offset") {
			t.Errorf("%d: See All %q", i, s.MorePage)
		}
	}
}

// A search is its groups in Apple's order, each in its style; a group's See
// All asks for that group, and its next part is asked for at the address
// Apple gave, whose offset isn't the count so far.
func TestSearchPage(t *testing.T) {
	ts, a := newApple(t)
	b := browse(t, ts, music.PageSearch+"taylor swift")
	want := []string{"square", "circle", "square", "tracks", "square", "square", "square", "brick", "brick"}
	if got := styles(b); !slices.Equal(got, want) {
		t.Errorf("styles %q", got)
	}
	kinds := map[string]bool{}
	for _, it := range b.Sections[0].Items {
		kinds[it.Kind] = true
	}
	if len(kinds) < 2 {
		t.Errorf("top results of one kind: %v", kinds)
	}
	more := ""
	for _, s := range b.Sections {
		if strings.HasPrefix(s.MorePage, "search-more:album:") {
			more = s.MorePage
		}
	}
	if more != "search-more:album:taylor swift" {
		t.Fatalf("See All of the albums: %q", more)
	}
	all := browse(t, ts, more)
	if u := a.last(`/search$`); u.Query().Get("groups") != "album" || u.Query().Get("term") != "taylor swift" || u.Query().Get("offset") != "" {
		t.Errorf("asked %v", u)
	}
	if all.Sections[0].Style != music.ShelfGrid || all.Sections[0].Items[0].Kind != music.ItemAlbum {
		t.Errorf("all albums: %s", shape(all))
	}
	// Apple's next, as it gave it.
	var given struct {
		Results map[string]struct{ Next string } `json:"results"`
	}
	jsonOf(t, fixture(t, "search-more-us.json"), &given)
	next := given.Results["album"].Next
	if next == "" || all.Next != more+"|"+next {
		t.Fatalf("next %q, Apple's %q", all.Next, next)
	}
	browse(t, ts, all.Next)
	asked := a.last(`/search$`)
	nu, _ := url.Parse(next)
	for k, v := range nu.Query() {
		if asked.Query().Get(k) != v[0] {
			t.Errorf("%s: asked %q, Apple's next %q", k, asked.Query().Get(k), v[0])
		}
	}
}

// Search's categories are wide, each opening its page.
func TestSearchLanding(t *testing.T) {
	ts, _ := newApple(t)
	b := browse(t, ts, music.PageSearchLanding)
	if len(b.Sections) == 0 {
		t.Fatal("no categories")
	}
	for _, s := range b.Sections {
		if s.Style != music.ShelfBrick {
			t.Errorf("style %s", s.Style)
		}
		for _, it := range s.Items {
			if it.Kind != music.ItemLink || it.Page == "" {
				t.Errorf("category %+v", it)
			}
		}
	}
}

// An artist's page is Apple's shelves in order, in their styles, each See
// All its view, and the biography last; its Play button plays the top songs.
func TestArtistPage(t *testing.T) {
	ts, _ := newApple(t)
	page, err := ts.Artist("159260351")
	if err != nil {
		t.Fatal(err)
	}
	b := &music.Browse{Sections: page.Sections}
	want := []string{"featured", "tracks", "square", "square", "square", "brick", "square", "square", "square", "square", "square", "circle"}
	if got := styles(b); !slices.Equal(got, want) {
		t.Errorf("styles %q", got)
	}
	views := map[string]bool{}
	for _, s := range page.Sections {
		if v, ok := strings.CutPrefix(s.MorePage, "artist-view:159260351:"); ok {
			views[v] = true
		}
	}
	for _, v := range []string{"top-songs", "full-albums", "similar-artists"} {
		if !views[v] {
			t.Errorf("no See All of %s: %v", v, views)
		}
	}
	a := page.Artist
	if len(page.Tracks) == 0 || a.Bio == "" || a.Born == "" || a.Origin == "" || a.Colors.BG == "" || a.Genre == "" || a.Group {
		t.Errorf("artist %+v, %d top songs", a, len(page.Tracks))
	}
	// Without a video, Music on the Mac heads their page with their round
	// photo, though Apple has banners of them: the banner was shown.
	if a.WideURL != "" || a.VideoURL != "" {
		t.Errorf("the head's picture is %q, moving %q", a.WideURL, a.VideoURL)
	}
}

// An album's songs have their place on it, the clear hits are starred and
// no others, and the shelves after it are Apple's views, in order.
func TestAlbumPage(t *testing.T) {
	ts, _ := newApple(t)
	page, err := ts.Album("1440935467")
	if err != nil {
		t.Fatal(err)
	}
	var popular []int
	for i, tr := range page.Tracks {
		if tr.Number != i+1 || tr.Disc != 1 {
			t.Errorf("song %d: number %d disc %d", i, tr.Number, tr.Disc)
		}
		if tr.Popular {
			popular = append(popular, i)
		}
	}
	// 1989's popularity: 0.42, 1, 0.86, 0.42, 0.31, 0.97, 0.18, 0.73, 0.70, …
	if !slices.Equal(popular, []int{1, 2, 5}) {
		t.Errorf("popular %v", popular)
	}
	a := page.Album
	if a.Colors.BG == "" || a.Copyright == "" || a.Label == "" || a.Genre == "" || !a.Traits.Lossless || a.TrackCount != 13 {
		t.Errorf("album %+v", a)
	}
	var titles []string
	for _, s := range page.Sections {
		titles = append(titles, s.Title)
	}
	if len(titles) == 0 || titles[0] != "More By Taylor Swift" {
		t.Errorf("shelves %q", titles)
	}
	// The label as its page names it, not as the album's line has it.
	if a.Label != "Big Machine Label Group" || a.LabelPage != "label:1552967199" {
		t.Errorf("label %q, page %q", a.Label, a.LabelPage)
	}
	// See All on a shelf Apple has more of: the album asked for with that
	// shelf alone, which has its title, then the shelf's next parts.
	if page.Sections[0].MorePage != "view:albums:1440935467:more-by-artist" {
		t.Fatalf("See All of the first shelf: %q", page.Sections[0].MorePage)
	}
	all := browse(t, ts, page.Sections[0].MorePage)
	if all.Title != "More By Taylor Swift" || len(all.Sections) != 1 || len(all.Sections[0].Items) == 0 || !strings.HasPrefix(all.Next, "view:albums:1440935467:more-by-artist|/v1/catalog/us/albums/1440935467/view/more-by-artist") {
		t.Errorf("all of it: %q, %d sections, next %q", all.Title, len(all.Sections), all.Next)
	}
}

// A record label's page is its banner, its name, what it says of itself and
// its releases, top first as in Music, each shelf's See All the label asked
// for with that shelf alone, which has its title.
func TestRecordLabelPage(t *testing.T) {
	ts, a := newApple(t)
	label := func(views map[string]any) map[string]any {
		return map[string]any{
			"data": []any{map[string]any{"id": "77", "type": "record-labels"}},
			"resources": map[string]any{
				"record-labels": map[string]any{"77": map[string]any{"id": "77", "type": "record-labels",
					"attributes": map[string]any{"name": "JVR Music", "description": map[string]any{"standard": "Just Very Romantic."},
						"editorialArtwork": map[string]any{"bannerUber": map[string]any{"url": "b/{w}x{h}sr.{f}", "bgColor": "1a1718"}}},
					"views": views}},
				"albums": map[string]any{"1": map[string]any{"id": "1", "type": "albums", "attributes": map[string]any{"name": "Fantasy"}}},
			},
		}
	}
	shelf := func(title, next string) map[string]any {
		return map[string]any{"attributes": map[string]any{"title": title}, "next": next, "data": []any{map[string]any{"id": "1", "type": "albums"}}}
	}
	a.routes = append(a.routes, route{regexp.MustCompile(`^/v1/catalog/us/record-labels/77$`), func(r *http.Request) any {
		if r.URL.Query().Get("views") == "top-releases" {
			return label(map[string]any{"top-releases": shelf("Top Releases", "/v1/catalog/us/record-labels/77/view/top-releases?offset=30")})
		}
		return label(map[string]any{
			"latest-releases": shelf("Latest Releases", ""),
			"top-releases":    shelf("Top Releases", "/v1/catalog/us/record-labels/77/view/top-releases?offset=10"),
		})
	}})
	b := browse(t, ts, "label:77")
	if b.Title != "JVR Music" || b.Description != "Just Very Romantic." || !strings.Contains(b.WideURL, "{w}x{h}") {
		t.Errorf("label %q, %q, banner %q", b.Title, b.Description, b.WideURL)
	}
	if len(b.Sections) != 2 || b.Sections[0].Title != "Top Releases" || b.Sections[1].Title != "Latest Releases" {
		t.Fatalf("shelves %+v", b.Sections)
	}
	if b.Sections[0].MorePage != "view:record-labels:77:top-releases" || b.Sections[1].MorePage != "" {
		t.Errorf("See All: %q, %q", b.Sections[0].MorePage, b.Sections[1].MorePage)
	}
	all := browse(t, ts, b.Sections[0].MorePage)
	if all.Title != "Top Releases" || len(all.Sections) != 1 || len(all.Sections[0].Items) != 1 || !strings.HasPrefix(all.Next, "view:record-labels:77:top-releases|/v1/catalog/us/record-labels/77/view/top-releases") {
		t.Errorf("all of it: %q, %+v, next %q", all.Title, all.Sections, all.Next)
	}
}

// A library album with some of its songs has its catalog album's shelves
// and the ID that Show Complete Album opens; found by a song of it when the
// library album doesn't say, as of Ao No Hako's second soundtrack it didn't.
// One with all its songs has the shelves and nothing to complete. Either
// takes when it came out and how it sounds from the catalog's, as its own
// may not say.
func TestLibraryAlbumOfCatalog(t *testing.T) {
	whole := func(count int) map[string]any {
		return map[string]any{
			"data": []any{map[string]any{"id": "900", "type": "albums"}},
			"resources": map[string]any{"albums": map[string]any{
				"900": map[string]any{"id": "900", "type": "albums",
					"attributes": map[string]any{
						"name":           "Whole",
						"artistName":     "Hiroaki",
						"trackCount":     count,
						"releaseDate":    "2025-03-20",
						"contentRating":  "explicit",
						"audioTraits":    []string{"lossy-stereo", "lossless"},
						"genreNames":     []string{"Soundtrack"},
						"recordLabel":    "Fallback Label",
						"copyright":      "℗ 2025 Studio",
						"isSingle":       true,
						"url":            "https://music.apple.com/us/album/whole/900",
						"artwork":        map[string]any{"url": "https://example.test/900/{w}x{h}bb.{f}", "bgColor": "1a2b3c", "textColor1": "ffffff"},
						"editorialNotes": map[string]any{"standard": "Editor <i>note</i>.", "tagline": "Featured"},
						"editorialVideo": map[string]any{"motionDetailSquare": map[string]any{"video": "https://example.test/900.m3u8"}},
					},
					"relationships": map[string]any{
						"artists":       map[string]any{"data": []any{map[string]any{"id": "55", "type": "artists"}}},
						"record-labels": map[string]any{"data": []any{map[string]any{"id": "77", "type": "record-labels"}}},
					},
					"views": map[string]any{"more-by-artist": map[string]any{
						"attributes": map[string]any{"title": "More By Hiroaki"},
						"data":       []any{map[string]any{"id": "901", "type": "albums"}}}}},
				"901": map[string]any{"id": "901", "type": "albums", "attributes": map[string]any{"name": "Another"}},
			}, "record-labels": map[string]any{
				"77": map[string]any{"id": "77", "type": "record-labels", "attributes": map[string]any{"name": "JVR Music"}},
			}},
		}
	}
	song := func(n int) string {
		return fmt.Sprintf(`{"id":"i.%d","type":"library-songs","attributes":{"name":"s%d","trackNumber":%d,"playParams":{"id":"i.%d","kind":"song","isLibrary":true,"catalogId":"8%02d"}}}`, n, n, n, n, n)
	}
	for _, c := range []struct {
		name, catalog string
		have, count   int
		complete      string
	}{
		{"some, said by a song", `[]`, 2, 27, "900"},
		{"some, said by the album", `[{"id":"900","type":"albums"}]`, 2, 27, "900"},
		{"all", `[{"id":"900","type":"albums"}]`, 4, 4, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts, a := newApple(t)
			ts.storage.set(userTokenKey, "token")
			var songs []string
			for n := 26; n < 26+c.have; n++ {
				songs = append(songs, song(n))
			}
			list := "[" + strings.Join(songs, ",") + "]"
			a.routes = append(a.routes,
				route{regexp.MustCompile(`^/v1/me/storefront$`), func(*http.Request) any { return usStorefront }},
				route{regexp.MustCompile(`^/v1/me/library/albums/l\.part$`), func(*http.Request) any {
					return json.RawMessage(`{"data":[{"id":"l.part","type":"library-albums","attributes":{"name":"Part","trackCount":` + fmt.Sprint(c.have) + `},"relationships":{"catalog":{"data":` + c.catalog + `},"tracks":{"data":` + list + `}}}]}`)
				}},
				route{regexp.MustCompile(`^/v1/me/library/albums/l\.part/tracks$`), func(*http.Request) any { return json.RawMessage(`{"data":` + list + `}`) }},
				route{regexp.MustCompile(`^/v1/catalog/us/songs/826$`), func(*http.Request) any {
					return json.RawMessage(`{"data":[{"id":"826","type":"songs","relationships":{"albums":{"data":[{"id":"900","type":"albums"}]}}}]}`)
				}},
				route{regexp.MustCompile(`^/v1/catalog/us/albums/900$`), func(*http.Request) any { return whole(c.count) }},
			)
			page, err := ts.Album("l.part")
			if err != nil {
				t.Fatal(err)
			}
			if page.Complete != c.complete {
				t.Errorf("complete %q", page.Complete)
			}
			if len(page.Sections) != 1 || page.Sections[0].Title != "More By Hiroaki" || len(page.Sections[0].Items) != 1 {
				t.Errorf("sections %+v", page.Sections)
			}
			if page.Album.ID != "l.part" || len(page.Tracks) != c.have || page.Tracks[0].Number != 26 {
				t.Errorf("album %+v, songs %+v", page.Album, page.Tracks)
			}
			// What the library's album doesn't say, the catalog's does.
			al := page.Album
			if al.Released != "2025-03-20" || !al.Traits.Lossless || !al.Explicit || !al.Single ||
				al.Colors.BG != "1a2b3c" || al.Colors.Text1 != "ffffff" ||
				al.Notes != "Editor note." || al.Tagline != "Featured" || al.Genre != "Soundtrack" ||
				al.Label != "JVR Music" || al.LabelPage != "label:77" || al.Copyright != "℗ 2025 Studio" ||
				al.VideoURL != "https://example.test/900.m3u8" || al.URL != "https://music.apple.com/us/album/whole/900" ||
				len(al.Artists) != 1 || al.Artists[0].ID != "55" {
				t.Errorf("album %+v, songs %+v", al, page.Tracks)
			}
		})
	}
}

// What a song or an album says of itself: explicit, and how it sounds at its best.
func TestTraits(t *testing.T) {
	s := New(Options{DataDir: t.TempDir()})
	tr := s.toTrack(resourceOf(t, `{"id":"1","type":"songs","attributes":{"name":"x","contentRating":"explicit","audioTraits":["lossy-stereo","lossless","hi-res-lossless","atmos","spatial"],"isAppleDigitalMaster":true,"trackNumber":3,"discNumber":2,"composerName":"C","playParams":{"id":"1","kind":"song"}}}`))
	if !tr.Explicit || tr.Traits != (music.Traits{Lossless: true, HiRes: true, Atmos: true, DigitalMaster: true}) || tr.Number != 3 || tr.Disc != 2 || tr.Composer != "C" {
		t.Errorf("song %+v", tr)
	}
	al := (&Source{}).toAlbum(resourceOf(t, `{"id":"2","type":"albums","attributes":{"name":"y","contentRating":"clean","audioTraits":["lossy-stereo"],"isMasteredForItunes":true,"artwork":{"url":"u/{w}x{h}bb.{f}","bgColor":"101010","textColor1":"f0f0f0","textColor4":"a0a0a0"},"editorialNotes":{"standard":"<i>One</i> &amp; two","tagline":"New Album"}}}`))
	if al.Explicit || al.Traits != (music.Traits{DigitalMaster: true}) || al.Colors != (music.Colors{BG: "101010", Text1: "f0f0f0", Text4: "a0a0a0"}) || al.Notes != "One & two" || al.Tagline != "New Album" {
		t.Errorf("album %+v", al)
	}
}

// The catalog speaks the app's language among those of the storefront.
func TestPickLanguage(t *testing.T) {
	cn := []string{"zh-Hans-CN", "en-GB"}
	for _, c := range []struct {
		app, def string
		tags     []string
		want     string
	}{
		{i18n.Chinese, "zh-Hans-CN", cn, "zh-Hans-CN"},
		{i18n.English, "zh-Hans-CN", cn, "en-GB"},
		{i18n.Chinese, "en-US", []string{"en-US", "es-MX"}, "en-US"},
		{i18n.English, "en-US", []string{"en-US", "es-MX"}, "en-US"},
		{i18n.Chinese, "ja-JP", []string{"ja-JP", "en-US", "zh-Hans-CN"}, "zh-Hans-CN"},
		{i18n.Chinese, "zh-Hant-TW", []string{"zh-Hant-TW", "en-GB"}, "zh-Hant-TW"},
		{i18n.Chinese, "en-SG", []string{"en-SG", "zh-Hans-SG"}, "zh-Hans-SG"},
	} {
		if got := pickLanguage(c.app, c.def, c.tags); got != c.want {
			t.Errorf("%s in %v: %s", c.app, c.tags, got)
		}
	}
}

// Signed out, the catalog is the region's, if Apple has a storefront there,
// in the app's language; a page asked for again in another language is
// asked for again.
func TestRegionAndLanguage(t *testing.T) {
	defer i18n.SetLanguage(i18n.English)
	i18n.SetLanguage(i18n.Chinese)
	a := &apple{t: t}
	a.routes = []route{
		{regexp.MustCompile(`^/v1/storefronts/cn$`), fixed("storefront-cn.json")},
		{regexp.MustCompile(`^/v1/storefronts/us$`), func(*http.Request) any { return usStorefront }},
		{regexp.MustCompile(`^/v1/storefronts/`), fixed("none")},
		{regexp.MustCompile(`^/v1/editorial/\w+/groupings$`), fixed("new-us.json")},
	}
	ts := newTestSource(t, a.serve)
	ts.region = "CN"
	browse(t, ts, music.PageNew)
	if u := a.last(`/groupings$`); u.Path != "/v1/editorial/cn/groupings" || u.Query().Get("l") != "zh-Hans-CN" {
		t.Errorf("asked %v", u)
	}
	n := len(a.asked)
	browse(t, ts, music.PageNew)
	if len(a.asked) != n {
		t.Errorf("asked again in the same language: %v", a.asked[n:])
	}
	i18n.SetLanguage(i18n.English)
	browse(t, ts, music.PageNew)
	if u := a.last(`/groupings$`); u.Query().Get("l") != "en-GB" {
		t.Errorf("in English: %v", u)
	}

	other := newTestSource(t, a.serve)
	other.region = "xx"
	browse(t, other, music.PageNew)
	if u := a.last(`/groupings$`); u.Path != "/v1/editorial/us/groupings" {
		t.Errorf("a region without a storefront: %v", u)
	}
}

func jsonOf(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}
