package app

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// speakNow is an album's page as Apple Music has it: its songs on two
// discs, the last a video, and a section after them.
func speakNow() *music.AlbumPage {
	ts := music.Artist{ID: "159260351", Name: "Taylor Swift", URL: "https://music.apple.com/cn/artist/159260351"}
	al := music.Album{ID: "1440755169", Name: "Speak Now", Artists: []music.Artist{ts}, ImageURL: "cover:1",
		Released: "2010-01-01", Genre: "Pop", Copyright: "℗ 2010 Taylor Swift", TrackCount: 6,
		Label: "Big Machine Records", LabelPage: "label:1",
		Traits: music.Traits{Lossless: true, DigitalMaster: true}, Colors: music.Colors{BG: "2b1a14", Text1: "f7e9e1"},
		Notes: "Taylor Swift's third album is named for its songs' theme: things she should have said, and now says.\nIt was going to be called Enchanted.",
		URL:   "https://music.apple.com/cn/album/1440755169"}
	var tracks []music.Track
	for i, name := range []string{"Mine (POP Mix)", "Sparks Fly", "Back To December", "Speak Now", "Dear John", "Mine"} {
		disc, n := 1, i+1
		if i >= 4 {
			disc, n = 2, i-3
		}
		tracks = append(tracks, music.Track{ID: fmt.Sprint("t", i), Name: name, Artists: []music.Artist{ts},
			Album: al, Duration: int64(200000 + 30000*i), Number: n, Disc: disc, Popular: i == 1 || i == 2, Video: i == 5})
	}
	more := []music.Item{}
	for i, name := range []string{"Speak Now (Taylor's Version)", "Speak Now World Tour Live", "Red", "1989"} {
		more = append(more, music.Item{Kind: music.ItemAlbum, ID: fmt.Sprint("m", i), Title: name, Subtitle: "Taylor Swift", ImageURL: fmt.Sprintf("cover:%d", i%5)})
	}
	return &music.AlbumPage{Album: al, Tracks: tracks, Sections: []music.Section{
		{Title: "More By Taylor Swift", Style: music.ShelfSquare, Items: more},
	}}
}

// albumApp is signed in and shows speakNow's page.
func albumApp() *app {
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "Alex"}
	page := speakNow()
	a.albums[page.Album.ID] = &albumData{album: page}
	a.route.Set(route{page: pageAlbum, id: page.Album.ID})
	return a
}

// The artist's name heading an album's page opens their page.
func TestAlbumArtistOpensTheirPage(t *testing.T) {
	a := albumApp()
	fake(a).artist = func(string) (*music.ArtistPage, error) { return nil, errors.New("not now") }
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	r, ok := tt.Find("Taylor Swift")
	if !ok {
		t.Fatal("no artist")
	}
	tt.ClickAt(ui.Point{X: r.X + 4, Y: r.Y + r.H/2})
	tt.Frame()
	if a.route.Peek() != (route{page: pageArtist, id: "159260351"}) {
		t.Fatalf("opened %+v", a.route.Peek())
	}
}

// A click on a song of an album plays the album from it.
func TestAlbumSongPlaysAlbum(t *testing.T) {
	a := albumApp()
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	if err := tt.Click("Back To December"); err != nil {
		t.Fatal(err)
	}
	cur := a.pl.Current()
	if cur == nil || cur.ID != "t2" || len(a.pl.Queue()) != 6 || a.pl.Queue()[0].ID != "t0" {
		t.Fatalf("playing %+v of %d", cur, len(a.pl.Queue()))
	}
}

// A click on a greyed-out song plays nothing, and says why, rather than
// doing nothing at all.
func TestAlbumUnavailableSongSaysWhy(t *testing.T) {
	a := albumApp()
	a.albums["1440755169"].album.Tracks[2].Unavailable = true
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	if err := tt.Click("Back To December"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if a.pl.Current() != nil {
		t.Fatalf("playing %+v", a.pl.Current())
	}
	if _, ok := tt.Find("This song isn't available in your country or region"); !ok {
		t.Fatal("no word of why")
	}
}

// An album of several discs has each disc's number over its songs, and one
// of a disc none.
func TestAlbumRowsByDisc(t *testing.T) {
	tracks := speakNow().Tracks
	var got []string
	for _, r := range albumRows(tracks, false, 2) {
		got = append(got, fmt.Sprint(r.kind, ":", r.i))
	}
	want := []string{"0:1", "1:0", "1:1", "1:2", "1:3", "0:2", "1:4", "1:5", "2:0", "4:0", "4:1"}
	if !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	for i := range tracks {
		tracks[i].Disc = 1
	}
	for _, r := range albumRows(tracks, false, 0) {
		if r.kind == albumDisc {
			t.Fatal("a disc's number on an album of one")
		}
	}
}

// The label under an album's copyright opens the label's page.
func TestAlbumLabelOpensItsPage(t *testing.T) {
	a := albumApp()
	fake(a).browse = func(string) (*music.Browse, error) { return nil, errors.New("not now") }
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	if err := tt.Click("Big Machine Records"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.Peek().page != pageBrowse || a.route.Peek().id != "label:1" {
		t.Fatalf("opened %+v", a.route.Peek())
	}
}

// An album of the library with some of its songs has Show Complete Album
// after them, which opens the whole album; one with all of them hasn't.
func TestShowCompleteAlbum(t *testing.T) {
	a := albumApp()
	page := a.albums["1440755169"].album
	page.Album.ID, page.Complete = "l.part", "1440755169"
	a.albums["l.part"] = a.albums["1440755169"]
	delete(a.albums, "1440755169")
	a.route.Set(route{page: pageAlbum, id: "l.part"})
	fake(a).album = func(string) (*music.AlbumPage, error) { return nil, errors.New("not now") }
	tt := ui.NewTester(a.view, 1180, 1200)
	tt.Frame()
	if err := tt.Click(T("Show Complete Album")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.Peek() != (route{page: pageAlbum, id: "1440755169"}) {
		t.Fatalf("opened %+v", a.route.Peek())
	}

	b := albumApp()
	tt = ui.NewTester(b.view, 1180, 900)
	tt.Frame()
	if _, ok := tt.Find(T("Show Complete Album")); ok {
		t.Error("Show Complete Album on an album that is whole")
	}
}

// Add to Library adds the album with the source at once, and the star that
// makes it a favorite takes the button's place: an album is added before
// it's a favorite. Deleting it is for its menu; a delete the source refuses
// goes back, saying so.
func TestAlbumAddToLibrary(t *testing.T) {
	type call struct {
		kind, id string
		on       bool
	}
	calls := make(chan call, 4)
	var answer error
	a := albumApp()
	ch := posts(a)
	fake(a).addToLibrary = func(kind, id string, on bool) error { calls <- call{kind, id, on}; return answer }
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	if _, ok := tt.Find("Favorite"); ok {
		t.Fatal("a star on an album that isn't in the library")
	}
	if err := tt.Click("Add to Library"); err != nil {
		t.Fatal(err)
	}
	if c := wait(t, calls, "the adding"); c != (call{music.ItemAlbum, "1440755169", true}) {
		t.Fatalf("asked for %+v", c)
	}
	tt.Frame()
	if _, ok := tt.Find("Favorite"); !ok {
		t.Fatal("no star at once")
	}
	// The pill's words fade as it narrows to the star.
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("Add to Library"); ok {
		t.Fatal("still offered to be added")
	}
	// Among what's posted is what the source said of the songs shown.
	for a.library.busy[itemKey(music.ItemAlbum, "1440755169")] {
		runPost(t, ch)
	}
	tt.Frame()

	answer = errors.New("offline")
	a.toast = ""
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Delete From Library"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	if c := wait(t, calls, "the deleting"); c.on {
		t.Fatalf("asked for %+v", c)
	}
	// Among what's posted is what the source said of the songs shown.
	for a.library.busy[itemKey(music.ItemAlbum, "1440755169")] {
		runPost(t, ch)
	}
	if a.toast == "" {
		t.Error("a delete the source refused said nothing")
	}
	tt.Frame()
	if _, ok := tt.Find("Favorite"); !ok {
		t.Error("a delete the source refused stayed")
	}
}

// In a narrow window, the header's buttons all stay in it, Add to Library
// down to its icon: they ran past the window's edge, which hid the page's
// menu. Narrower still, or with a system font as wide as Linux's fallback,
// where Play and Shuffle in words alone ran past it by a few points, Shuffle
// is down to its icon too.
func TestNarrowHeaderKeepsItsButtons(t *testing.T) {
	for _, w := range []int{840, 880} {
		tt := ui.NewTester(albumApp().view, float32(w), 580)
		tt.Frame()
		for _, label := range []string{"Play", "Shuffle", "Add to Library", "More"} {
			r, ok := tt.Find(label)
			if !ok || r.X+r.W > float32(w-pagePad+1) {
				t.Fatalf("%d wide: %s at %+v, past the page's edge at %d", w, label, r, w-pagePad)
			}
		}
	}
	a := albumApp()
	added := make(chan bool, 1)
	fake(a).addToLibrary = func(kind, id string, on bool) error { added <- on; return nil }
	const w = 880
	tt := ui.NewTester(a.view, w, 580)
	tt.Frame()
	if err := tt.Click("Add to Library"); err != nil {
		t.Fatal(err)
	}
	if !wait(t, added, "the adding") {
		t.Fatal("deleted, not added")
	}
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	if len(tt.Menu()) == 0 {
		t.Error("the page's menu didn't open")
	}
}

// A toast shows above the player, which it covered at the foot of the
// window.
func TestToastClearsThePlayer(t *testing.T) {
	a := albumApp()
	const h = 580
	tt := ui.NewTester(a.view, 880, h)
	tt.Frame()
	a.showToast("Link Copied")
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	r, ok := tt.Find("Link Copied")
	if !ok {
		t.Fatal("no toast")
	}
	if r.Y+r.H > h-playerBarHeight {
		t.Errorf("toast at %+v, over the player from %d", r, h-playerBarHeight)
	}
}

// A page that failed for want of an answer says why without the address it
// asked, which ran across the page.
func TestProblemLeavesOutTheAddress(t *testing.T) {
	a := newTestApp()
	err := fmt.Errorf("browse: %w", &url.Error{Op: "Get", URL: "https://amp-api.music.apple.com/v1/editorial/cn/groupings?platform=web", Err: errors.New("no such host")})
	if msg := a.problem(err, "Couldn't load this page"); strings.Contains(msg, "https://") || !strings.Contains(msg, "no such host") {
		t.Errorf("says %q", msg)
	}
}

// Favorite in an album's menu makes it a favorite with the source, and the
// menu then offers to undo it.
func TestAlbumFavorite(t *testing.T) {
	type call struct {
		kind, id string
		on       bool
	}
	calls := make(chan call, 4)
	a := albumApp()
	fake(a).favorite = func(kind, id string, on bool) error { calls <- call{kind, id, on}; return nil }
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Favorite"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, tt.Menu())
	}
	if c := wait(t, calls, "the favorite"); c != (call{music.ItemAlbum, "1440755169", true}) {
		t.Fatalf("asked for %+v", c)
	}
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(tt.Menu(), "Undo Favorite") {
		t.Errorf("the menu shows %q", tt.Menu())
	}
	tt.CloseMenu()
}

// An album in the library with songs the listener uploaded isn't offered to
// be deleted from it: the uploads couldn't be added back. One without is.
func TestAlbumWithUploadsStays(t *testing.T) {
	for _, uploads := range []bool{true, false} {
		a := albumApp()
		page := a.albums["1440755169"].album
		page.Album.Saved, page.Album.Uploaded = true, uploads
		tt := ui.NewTester(a.view, 1180, 900)
		tt.Frame()
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		if offered := slices.Contains(tt.Menu(), "Delete From Library"); offered == uploads {
			t.Errorf("uploads %v: the menu shows %q", uploads, tt.Menu())
		}
		tt.CloseMenu()
	}
}

// The star by an artist's name makes them a favorite with the source.
func TestArtistFavorite(t *testing.T) {
	asked := make(chan string, 1)
	a := artistApp(false)
	fake(a).favorite = func(kind, id string, on bool) error { asked <- kind + " " + id; return nil }
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	if err := tt.Click("Favorite"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, asked, "the favorite"); got != "artist 159260351" {
		t.Errorf("asked for %q", got)
	}
}

// Play Next puts a song after the one playing, and Play Last after the rest
// of the queue, the song playing playing on.
func TestPlayNextAndLast(t *testing.T) {
	a := albumApp()
	queue := []music.Track{song("q1", "一"), song("q2", "二"), song("q3", "三")}
	a.pl.Cue(queue)
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	for _, c := range []struct {
		item, song string
		want       []string
	}{
		{"Play Next", "Sparks Fly", []string{"q1", "t1", "q2", "q3"}},
		{"Play Last", "Dear John", []string{"q1", "t1", "q2", "q3", "t4"}},
	} {
		if err := tt.RightClick(c.song); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(c.item); err != nil {
			t.Fatalf("%v; the menu shows %q", err, tt.Menu())
		}
		tt.Frame()
		order, at := a.pl.PlayOrder()
		var got []string
		for _, i := range order {
			got = append(got, a.pl.Queue()[i].ID)
		}
		if !slices.Equal(got, c.want) || at != 0 || a.pl.Current().ID != "q1" {
			t.Errorf("%s: the queue plays %q from %d, playing %+v", c.item, got, at, a.pl.Current())
		}
	}
}

// With AutoPlay on, playing a queue asks the source for similar songs and
// lines them up apart from the queue; switched off, it asks for none.
func TestAutoplay(t *testing.T) {
	asked := make(chan []string, 4)
	a := newTestApp()
	ch := posts(a)
	a.settings.Autoplay = true
	fake(a).autoplay = func(ids []string) ([]music.Track, error) {
		asked <- ids
		return []music.Track{song("a1", "像这样"), song("q2", "二"), song("a2", "也像")}, nil
	}
	queue := []music.Track{song("q1", "一"), song("q2", "二")}
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	a.pl.PlayQueue(queue, 0, music.Origin{})
	tt.Frame()
	if ids := wait(t, asked, "songs to go on with"); !slices.Equal(ids, []string{"q1", "q2"}) {
		t.Fatalf("asked with %q", ids)
	}
	until(t, ch, func() bool { return len(a.pl.AutoplayQueue()) > 0 })
	var gotQ, gotAP []string
	for _, tr := range a.pl.Queue() {
		gotQ = append(gotQ, tr.ID)
	}
	for _, tr := range a.pl.AutoplayQueue() {
		gotAP = append(gotAP, tr.ID)
	}
	if !slices.Equal(gotQ, []string{"q1", "q2"}) {
		t.Errorf("the queue is %q", gotQ)
	}
	if !slices.Equal(gotAP, []string{"a1", "a2"}) {
		t.Errorf("autoplay is %q", gotAP)
	}
	if a.station() != "" {
		t.Errorf("autoplay reads as station %q", a.station())
	}

	// Off, a new queue asks for nothing.
	a.settings.Autoplay = false
	a.pl.SyncAutoplay()
	a.pl.Cue(queue)
	tt.Frame()
	a.pl.PlayQueue(queue, 1, music.Origin{})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	select {
	case ids := <-asked:
		t.Errorf("asked with %q while off", ids)
	default:
	}
}

// artistApp shows Taylor Swift's page, its sections as Apple Music lays them
// out, headed by her wide picture if wide.
func artistApp(wide bool) *app {
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "Alex"}
	page := speakNow()
	ar := page.Album.Artists[0]
	ar.ImageURL, ar.Genre, ar.Origin, ar.Born = "cover:3", "Pop", "West Reading, PA", "December 13, 1989"
	ar.Bio = "Taylor Swift writes songs about her life, and the world sings them back.\nShe began in country music, in Nashville, at fourteen."
	if wide {
		ar.WideURL, ar.Colors = "wide:2:{w}x{h}", music.Colors{BG: "202a3a", Text1: "ffffff"}
	}
	var top []music.Item
	for i := range page.Tracks {
		tr := page.Tracks[i]
		top = append(top, music.Item{Kind: music.ItemSong, ID: tr.ID, Title: tr.Name, Subtitle: "Speak Now · 2010", ImageURL: "cover:1", Track: &tr})
	}
	var albums, videos, similar []music.Item
	for i, name := range []string{"folklore (deluxe version)", "1989", "Red", "Fearless", "evermore", "Lover"} {
		albums = append(albums, music.Item{Kind: music.ItemAlbum, ID: fmt.Sprint("al", i), Title: name, Subtitle: fmt.Sprint(2008 + i*2), ImageURL: fmt.Sprintf("cover:%d", i%5)})
	}
	for i := range 4 {
		tr := page.Tracks[i]
		tr.Video = true
		videos = append(videos, music.Item{Kind: music.ItemVideo, ID: fmt.Sprint("v", i), Title: tr.Name, Subtitle: "2026", WideURL: fmt.Sprintf("wide:%d:{w}x{h}", i%5), Track: &tr})
	}
	for i, name := range []string{"Olivia Rodrigo", "Sabrina Carpenter", "Gracie Abrams", "Conan Gray", "Lorde", "Lana Del Rey"} {
		similar = append(similar, music.Item{Kind: music.ItemArtist, ID: fmt.Sprint("r", i), Title: name, ImageURL: fmt.Sprintf("cover:%d", i%5)})
	}
	a.artists[ar.ID] = &artistData{page: &music.ArtistPage{Artist: ar, Tracks: page.Tracks}}
	a.artists[ar.ID].page.Sections = []music.Section{
		{Title: "Latest Release", Style: music.ShelfFeatured, Items: []music.Item{
			{Kind: music.ItemAlbum, ID: "pz", Badge: "OCT 16, 2026", Title: "Patient Zero - Single", Subtitle: "3 Songs", ImageURL: "cover:4"},
		}},
		{Title: "Top Songs", MorePage: "top", Style: music.ShelfTracks, Items: top},
		{Title: "Albums", MorePage: "albums", Style: music.ShelfSquare, Items: albums},
		{Title: "Music Videos", MorePage: "videos", Style: music.ShelfBrick, Items: videos},
		{Title: "Similar Artists", Style: music.ShelfCircle, Items: similar},
	}
	d := a.artists[ar.ID]
	d.secs = artistSections(d.page)
	a.route.Set(route{page: pageArtist, id: ar.ID})
	return a
}

// An artist's page with sections shows them, and its Play button plays
// their top songs.
func TestArtistPageSections(t *testing.T) {
	a := artistApp(false)
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	if _, ok := tt.Find("folklore (deluxe version)"); !ok {
		t.Fatal("no shelf of albums")
	}
	if err := tt.Click("Play"); err != nil {
		t.Fatal(err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "t0" || len(a.pl.Queue()) != 6 {
		t.Fatalf("playing %+v of %d", cur, len(a.pl.Queue()))
	}
}

// A playlist's maker on its page opens their page.
func TestPlaylistOwnerOpensTheirPage(t *testing.T) {
	a := newTestApp()
	fake(a).browse = func(string) (*music.Browse, error) { return &music.Browse{}, nil }
	a.playlists["pl.1"] = &music.Playlist{ID: "pl.1", Name: "Today's Hits", Owner: "Apple Music Hits", OwnerPage: "curator:976439548",
		Tracks: []music.Track{song("1", "Hong Kong")}}
	a.route.Set(route{page: pagePlaylist, id: "pl.1"})
	tt := ui.NewTester(a.view, 1180, 900)
	tt.Frame()
	r, ok := tt.Find("Apple Music Hits")
	if !ok {
		t.Fatal("no maker")
	}
	tt.ClickAt(ui.Point{X: r.X + 4, Y: r.Y + r.H/2})
	tt.Frame()
	if a.route.Peek() != (route{page: pageBrowse, id: "curator:976439548"}) {
		t.Fatalf("opened %+v", a.route.Peek())
	}
}

// A page paged through stays as it is, gone back to past the time pages
// load anew in; opened anew, it starts over. It went back to its first part
// as the listener came back to it from a song's album.
func TestPagedPageStays(t *testing.T) {
	asked := make(chan string, 8)
	a := newTestApp()
	ch := posts(a)
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		return &music.Browse{Sections: []music.Section{{Title: page}}, Next: "songs:2"}, nil
	}
	songs := route{page: pageBrowse, id: music.PageLibrarySongs}
	a.open(songs)
	wait(t, asked, "the first part")
	runPost(t, ch)
	d := a.browses[music.PageLibrarySongs]
	a.loadNext(d)
	wait(t, asked, "the next part")
	runPost(t, ch)
	if !d.paged {
		t.Fatal("not paged")
	}
	d.at = time.Now().Add(-time.Hour)

	a.open(route{page: pageAlbum, id: "8"})
	a.back()
	select {
	case page := <-asked:
		t.Fatalf("asked for %q anew, going back", page)
	default:
	}
	a.open(route{page: pageHome})
	a.open(songs)
	if page := wait(t, asked, "the page anew"); page != music.PageLibrarySongs {
		t.Errorf("asked for %q", page)
	}
}

// todaysHits is a playlist of Apple Music's, tinted gold.
func todaysHits() *music.Playlist {
	var tracks []music.Track
	for i, s := range []struct{ name, artist, album string }{
		{"Hong Kong (feat. Faye Wong)", "The Weeknd", "Hong Kong - Single"},
		{"Choosin' Texas", "Ella Langley", "Choosin' Texas - Single"},
		{"NEON", "A2O, A2O LITE", "NEON - Single"},
		{"SUPERSTAR", "A2O, A2O SOUL", "SUPERSTAR - EP"},
		{"With", "RESCENE", "PULSE - EP"},
		{"Been By Now", "Morgan Wallen", "Been By Now - Single"},
		{"CRASH", "ALLDAY PROJECT", "CRASH - EP"},
		{"You're Under Arrest", "ILLIT", "BREAK EVEN - EP"},
		{"Moonride", "Hearts2Hearts", "Moonride - Single"},
		{"FALLEN ANGEL", "JENNIE", "Fallen Angel - EP"},
	} {
		tracks = append(tracks, music.Track{ID: fmt.Sprint("h", i), Name: s.name, Artists: []music.Artist{{ID: fmt.Sprint("ar", i), Name: s.artist}},
			Album: music.Album{ID: fmt.Sprint("al", i), Name: s.album, ImageURL: fmt.Sprintf("cover:%d", i%5)}, Duration: int64(150000 + 13000*i), Explicit: i == 6})
	}
	return &music.Playlist{ID: "pl.f4d106fed2bd41149aaacabb233eb5eb", Name: "Today's Hits", Owner: "Apple Music Hits", OwnerPage: "curator:1",
		Modified: time.Now().Add(-26 * time.Hour).UTC().Format(time.RFC3339), ImageURL: "cover:1", Colors: music.Colors{BG: "e2b14a", Text1: "1d1d1f"},
		Description: "We search high and low for the songs everyone will be talking about, from pop to folk to hip-hop and R&B. Add this playlist to your library to keep up with what's new, updated every week.",
		Tracks:      tracks, Sections: []music.Section{{Title: "More from Apple Music Hits", Style: music.ShelfSquare, Items: speakNow().Sections[0].Items}}}
}

// With MM_FRAMES set, saves the pages of an album, an artist with and
// without a wide picture, and a playlist, in the light and the dark, to
// set beside Apple Music's (refs/web-player/shots).
func TestDetailFrames(t *testing.T) {
	dir := framesDir(t)
	for _, c := range []struct {
		name string
		app  func() *app
	}{
		{"album", albumApp},
		{"album-part", func() *app {
			a := albumApp()
			a.albums["1440755169"].album.Complete = "1"
			// In the library: the star in place of Add to Library.
			a.albums["1440755169"].album.Album.Saved = true
			return a
		}},
		{"artist-wide", func() *app { return artistApp(true) }},
		{"artist", func() *app { return artistApp(false) }},
		{"playlist", func() *app {
			a := newTestApp()
			a.account = &music.Account{ID: "1", Name: "Alex"}
			pl := todaysHits()
			a.playlists[pl.ID] = pl
			a.route.Set(route{page: pagePlaylist, id: pl.ID})
			return a
		}},
	} {
		for _, dark := range []bool{false, true} {
			a := c.app()
			shelfArt(a)
			h := 1000
			switch {
			case strings.HasPrefix(c.name, "album"):
				// Down to the shelves, past the foot.
				h = 1200
			case c.name != "playlist":
				// Down to the artist's biography.
				h = 1700
			}
			tt := ui.NewTester(a.view, 1180, float32(h))
			tt.SetDark(dark)
			settled(tt)
			name := c.name
			if dark {
				name += "-dark"
			}
			saveFrame(t, dir, name+".png", tt.Image())
		}
	}
}

// A cover that is light already tints the light page no stronger than a
// pastel, and as light as its dark text needs: a yellow one tinted it yellow
// as it was.
func TestLightTintIsAPastel(t *testing.T) {
	for _, hex := range []string{"f5e94a", "ff8a00", "00ff00", "c0283a"} {
		c, ok := pageTint(hex, palette{})
		if !ok || chroma(c) > lightTintChroma || luminance(c) < 0.72 {
			t.Errorf("%s tints the page #%02x%02x%02x: chroma %.3f, luminance %.2f", hex, c.R, c.G, c.B, chroma(c), luminance(c))
		}
	}
}

// An album whose songs are added one at a time from their menus is then in
// the library, its star in place of Add to Library, and deleting them all
// takes it out again. Its page had kept to what the source said as it
// loaded, so the album still offered to be added.
func TestAlbumKeptWithItsSongs(t *testing.T) {
	a := albumApp()
	ch := posts(a)
	fake(a).addToLibrary = func(kind, id string, on bool) error { return nil }
	page := a.albums["1440755169"].album
	page.Tracks = page.Tracks[:2]
	for i := range page.Tracks {
		page.Tracks[i].Saved, page.Tracks[i].SavedKnown = false, true
	}
	tt := ui.NewTester(a.view, 1180, 900)
	settle := func() {
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()
	for i, tr := range page.Tracks {
		if err := tt.RightClick(tr.Name); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("Add to Library"); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		runPost(t, ch)
		settle()
		_, plus := tt.Find("Add to Library")
		if last := i == len(page.Tracks)-1; plus == last {
			t.Fatalf("with %d of %d songs added, the album offers to be added: %v", i+1, len(page.Tracks), plus)
		}
	}
	for _, tr := range page.Tracks {
		if err := tt.RightClick(tr.Name); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("Delete From Library"); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		runPost(t, ch)
		settle()
	}
	if _, ok := tt.Find("Add to Library"); !ok {
		t.Fatal("an album with none of its songs left still in the library")
	}
}
