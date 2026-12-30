package applemusic

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/SyngUp/amcore-hiro-go/ampapi"
	ambrowse "github.com/SyngUp/amcore-hiro-go/ampapi/browse"
	"github.com/SyngUp/amcore-hiro-go/amsdk"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// The listener's own pages: Home's recommendations, and their library, a
// page at a time, as the web player lists it.

// listenNow is Home signed in: Apple's recommendations for the listener.
func (s *Source) listenNow() (*music.Browse, error) {
	tz := s.timezone()
	lang := s.language()
	if err := s.needAccount(); err != nil {
		return nil, err
	}
	p, err := withMusicData(s, "", func(data *amsdk.Data) (*ambrowse.Page, error) {
		return data.Home(s.ctx, ambrowse.ListenNowOptions{
			Timezone: tz,
			Language: lang,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	out.Title = i18n.T("Home")
	// The app loads Home again by itself, every hour, songs playing or not:
	// what's on it is noted, and worked out only as it plays, so that it
	// doesn't wake the wrapper.
	for _, sec := range out.Sections {
		s.shown(songItems(sec.Items))
	}
	return out, nil
}

// timezone is the listener's offset from UTC, as +08:00, without which
// Apple doesn't answer recommendations: they change at midnight there.
func (s *Source) timezone() string { return s.clk.Now().Local().Format("-07:00") }

// seeAll is all of one of Home's shelves.
func (s *Source) seeAll(id string) (*music.Browse, error) {
	tz := s.timezone()
	lang := s.language()
	p, err := callWithUserToken(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().RecommendationSeeAll(ctx, tok, id, ambrowse.ListenNowOptions{
			Timezone: tz,
			Language: lang,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	for _, sec := range out.Sections {
		s.listed(songItems(sec.Items), nil)
	}
	return out, nil
}

// A library page: where it is, how it's asked for, and how it shows.
type libraryList struct {
	path   string
	params params
	title  func() string
	style  string
	// empty is what the page says with nothing in it.
	empty func() string
}

// What the library's pages say with nothing in them, in Apple Music's words.
func emptyLibrary() string { return i18n.T("There are no items in your library.") }
func emptyMixes() string   { return i18n.T("Personal mixes you add will appear here.") }

var albumFields = "artistName,artistUrl,artwork,contentRating,editorialArtwork,name,playParams,releaseDate,url,trackCount"

var libraryLists = map[string]libraryList{
	music.PageRecentlyAdded: {"/library/recently-added", params{
		"limit": "25", "includeOnly": "catalog,artists", "include[library-albums]": "artists", "include[library-artists]": "catalog",
		"fields[artists]": "name,url", "fields[albums]": albumFields, "omit[resource]": "autos",
	}, func() string { return i18n.T("Recently Added") }, music.ShelfGrid, emptyLibrary},
	music.PageLibraryAlbums: {"/library/albums", params{
		"limit": "100", "includeOnly": "catalog,artists", "include[library-albums]": "artists", "include[albums]": "artists",
		"fields[artists]": "name,url", "fields[albums]": albumFields,
	}, func() string { return i18n.T("Albums") }, music.ShelfGrid, emptyLibrary},
	music.PageLibraryArtist: {"/library/artists", params{"limit": "100", "include": "catalog"},
		func() string { return i18n.TC("Artists", "Apple Music") }, music.ShelfGrid, emptyLibrary},
	music.PageLibrarySongs: {"/library/songs", params{"limit": "100", "include[library-songs]": "catalog"},
		func() string { return i18n.T("Songs") }, music.ShelfList, emptyLibrary},
	music.PageLibraryVideos: {"/library/music-videos", params{"limit": "100", "include[library-music-videos]": "catalog,artists"},
		func() string { return i18n.T("Music Videos") }, music.ShelfGrid, emptyLibrary},
	music.PageMadeForYou: {"/library/playlists", params{
		"limit": "100", "filter[featured]": "made-for-you", "include[library-playlists]": "catalog",
		"fields[library-playlists]": "artwork,dateAdded,name,playParams",
	}, func() string { return i18n.T("Made for You") }, music.ShelfGrid, emptyMixes},
	music.PageAllPlaylists: {"/library/playlist-folders/p.playlistsroot/children", params{
		"limit": "100", "include": "catalog", "extend": "hasCollaboration", "fields[playlists]": "curatorName", "omit[resource]": "autos",
	}, func() string { return i18n.T("Playlists") }, music.ShelfGrid, emptyLibrary},
}

// libraryParts is how many parts of a library's list one ask for the next
// brings. Apple gives a hundred at most to a request (twenty-five for what
// was added lately), and says where each part starts, so a few are asked for
// together, which takes as long as asking for one.
const libraryParts = 3

// libraryKept is how long a page of the library, as its first part came, is
// kept: the listener adds to it elsewhere, and the app asks again to show
// what's new as the page opens, a little after.
const libraryKept = time.Minute

// totalMark carries how many a list has in all in the address of its next
// part, after what Apple's own address says (a fragment, which a request
// leaves out), so that parts past the end aren't asked for.
const totalMark = "#"

// splitTotal is the address of a part, and the total that went with it, or 0.
func splitTotal(next string) (string, int) {
	addr, total, ok := strings.Cut(next, totalMark)
	if !ok {
		return next, 0
	}
	n, _ := strconv.Atoi(total)
	return addr, n
}

// followParts is the part of a list at next, and the parts after it, up to
// parts in all, asked for together and joined. total, if known, keeps it from
// asking past the end of the list. If a part after the first fails, what came
// before it is answered and Next is the address of the failed one.
func (s *Source) followParts(next string, base params, parts, total int) (*body, error) {
	if strings.HasPrefix(next, "/v1/me") {
		if err := s.needAccount(); err != nil {
			return nil, err
		}
	}
	reqCtx, opts, hasUser, explicit := s.ampReqOpts(s.ctx, next, nil, reqOpts{})
	stub := &ampapi.Document{Next: next}
	if total > 0 {
		stub.Meta = &ampapi.DocumentMeta{Total: total}
	}
	doc, err := ampapi.FollowParts(reqCtx, s.sharedAMPClient(), stub, paramsToValues(base), opts, parts)
	s.syncWebMeta()
	if err != nil {
		return nil, s.mapAMPError(err, hasUser, explicit)
	}
	return doc, nil
}

// libraryPage is the first part of a library page, or, with next, the part
// that goes on there and the parts after it (libraryParts).
func (s *Source) libraryPage(page, next string) (*music.Browse, error) {
	if err := s.needAccount(); err != nil {
		return nil, err
	}
	full := page
	page, view := music.ParseLibraryPage(page)
	list, ok := libraryLists[page]
	if folder, isFolder := strings.CutPrefix(page, "library-folder:"); isFolder {
		list, ok = libraryList{"/library/playlist-folders/" + folder + "/children", params{"limit": "100"}, func() string { return "" }, music.ShelfGrid, func() string { return "" }}, true
	}
	if !ok {
		return nil, fail("unavailable", i18n.T("No such page"))
	}
	p := s.mapped(list.params)
	if full != page {
		if !sortable[page] {
			return nil, fail("unavailable", i18n.T("No such page"))
		}
		viewParams(p, view)
		if view.Term != "" {
			return s.libraryFound(full, list, p, view)
		}
	}
	var b *body
	var err error
	total := 0
	if next != "" {
		next, total = splitTotal(next)
		b, err = s.followParts(next, p, libraryParts, total)
	} else {
		b, err = s.me(list.path, p, reqOpts{})
	}
	if err != nil {
		return nil, err
	}
	if n := b.Total(); n > 0 {
		total = n
	}
	rawItems := s.items(b, b.Data)
	items := s.editedLibraryItems(page, view, next == "", rawItems)
	if total > 0 && next == "" {
		total = max(len(items), total+(len(items)-len(rawItems)))
	}
	out := &music.Browse{Sections: []music.Section{{Style: list.style, Items: items}}, Total: total}
	if next == "" {
		out.Title = list.title()
		if !view.Favorites {
			out.Sections[0].Empty = list.empty()
		}
	}
	if b.Next != "" {
		out.Next = full + "|" + b.Next
		if total > 0 {
			out.Next += totalMark + strconv.Itoa(total)
		}
	}
	s.listed(songItems(items), nil)
	return out, nil
}

// libraryArtist is an artist of the library: their albums there.
func (s *Source) libraryArtist(id, next string) (*music.Browse, error) {
	p := s.mapped(params{
		"include[library-artists]": "albums,catalog",
		"include[library-albums]":  "catalog",
		"fields[library-artists]":  "name,url",
		"omit[resource]":           "autos",
	})
	if next != "" {
		return s.more("library-artist:"+id, next, p)
	}
	b, err := s.me("/library/artists/"+id, p, reqOpts{})
	if err != nil {
		return nil, err
	}
	a, err := first(b)
	if err != nil {
		return nil, err
	}
	if a = b.Resolve(a); a == nil {
		return nil, fail("unavailable", i18n.T("Apple Music doesn't have this"))
	}
	albums := a.Related("albums")
	items := s.editedItems(s.items(b, albums.Data))
	out := &music.Browse{Title: a.Attrs().Name, Sections: []music.Section{{Style: music.ShelfGrid, Items: items}}}
	if cat := b.All(a.Related("catalog").Data); len(cat) > 0 {
		out.ImageURL, out.Artist = art(cat[0].Attrs().Artwork), cat[0].ID
	}
	if albums.Next != "" {
		out.Next = "library-artist:" + id + "|" + albums.Next
	}
	return out, nil
}

// recentlyAdded is what the listener added lately, kept a while: the first
// part of its page, which the source fetches ahead.
func (s *Source) recentlyAdded(ahead bool) (*music.Browse, error) {
	if err := s.needAccount(); err != nil {
		return nil, err
	}
	return kept(s, s.pageKey(music.PageRecentlyAdded), freshness{maxAge: libraryKept}, func(func()) (*music.Browse, error) {
		return s.libraryPage(music.PageRecentlyAdded, "")
	}, ahead)
}
