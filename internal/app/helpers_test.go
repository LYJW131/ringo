package app

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
	"ringo/internal/player"
)

// mainThread takes what has to run on the main thread, which TestMain keeps
// serving: a test runs on another.
var mainThread = make(chan func())

// onMainThread runs fn on the main thread. Without a window nothing else serves
// it, and what MyGo does there, as changing the theme, would wait forever.
func onMainThread(fn func()) {
	done := make(chan struct{})
	mainThread <- func() {
		defer close(done)
		fn()
	}
	<-done
}

// TestMain keeps what the tests write out of the listener's own data, and serves
// the main thread while they run.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ringo-test")
	if err != nil {
		panic(err)
	}
	mygo.App.SetPath(mygo.PathUserData, dir)
	result := make(chan int)
	go func() { result <- m.Run() }()
	code := 0
	for running := true; running; {
		select {
		case fn := <-mainThread:
			fn()
		case code = <-result:
			running = false
		}
	}
	os.RemoveAll(dir)
	os.Exit(code)
}

// fakeSource is a music.Source that does what its tests set, and answers
// ErrUnsupported to the rest. Asked about songs it wasn't set to answer,
// whether they're favorites or in the library, it fails, which the app takes
// quietly: a test of something else doesn't expect what an answer posts.
type fakeSource struct {
	vals map[string]string

	signIn      func() (*music.Account, error)
	signOut     func() error
	account     func() (*music.Account, error)
	suggest     func(query string) ([]string, error)
	playlists   func() ([]music.Playlist, error)
	playlist    func(id string) (*music.Playlist, error)
	album       func(id string) (*music.AlbumPage, error)
	artist      func(id string) (*music.ArtistPage, error)
	liked       func(offset int) (*music.Page, error)
	recent      func() ([]music.Track, error)
	pins        func() ([]music.Item, error)
	pin         func(kind, id string, on bool) error
	movePin     func(id, after string) error
	home        func() (*music.Browse, error)
	browse      func(page string) (*music.Browse, error)
	isLiked     func(ids []string) (map[string]bool, error)
	like        func(id string, on bool) error
	create      func(name string) (*music.Playlist, error)
	rename      func(id, name string) error
	remove      func(id string) error
	addTo       func(id string, tracks []string) error
	removeFrom  func(id string, tracks []string) error
	move        func(id string, from, to int) error
	stationNext func(id string) ([]music.Track, error)
	lyrics      func(id string) (*music.Lyrics, error)
	stream      func(id, quality string) (*music.Stream, error)
	setSetting  func(key, value string) error

	favorite     func(kind, id string, on bool) error
	addToLibrary func(kind, id string, on bool) error
	inLibrary    func(kind string, ids []string) (map[string]bool, error)
	autoplay     func(ids []string) ([]music.Track, error)

	// music.Switcher.
	accounts        func(fresh bool) ([]music.AccountChoice, error)
	useAccount      func(id string) (*music.Account, error)
	addAccount      func(method string, fields music.AccountFields) (*music.Account, error)
	fieldsOfAccount func(id string) (music.AccountFields, error)
	updateAccount   func(id string, fields music.AccountFields) error
	removeAccount   func(id string) error

	// music.RemoteWrapperConnector.
	probeRemoteWrapper func(wrapperURL, wrapperKey string) (*music.RemoteWrapperInfo, error)
	signInRemoteWeb    func(wrapperURL, wrapperKey string) (*music.Account, error)
}

func newFakeSource() *fakeSource { return &fakeSource{vals: map[string]string{}} }

// errNotSet is what fakeSource answers of what a test didn't set it to.
var errNotSet = errors.New("not set")

func (s *fakeSource) Setting(key string) string {
	return s.vals[key]
}
func (s *fakeSource) SetSetting(key, value string) error {
	if s.setSetting != nil {
		return s.setSetting(key, value)
	}
	s.vals[key] = value
	return nil
}

func (s *fakeSource) SignIn() (*music.Account, error) {
	if s.signIn == nil {
		return nil, music.ErrUnsupported
	}
	return s.signIn()
}
func (s *fakeSource) SignOut() error {
	if s.signOut == nil {
		return nil
	}
	return s.signOut()
}
func (s *fakeSource) Account() (*music.Account, error) {
	if s.account == nil {
		return nil, nil
	}
	return s.account()
}
func (s *fakeSource) Suggest(query string) ([]string, error) {
	if s.suggest == nil {
		return nil, nil
	}
	return s.suggest(query)
}
func (s *fakeSource) Playlists() ([]music.Playlist, error) {
	if s.playlists == nil {
		return nil, nil
	}
	return s.playlists()
}
func (s *fakeSource) Playlist(id string) (*music.Playlist, error) {
	if s.playlist == nil {
		return nil, music.ErrUnsupported
	}
	return s.playlist(id)
}
func (s *fakeSource) Album(id string) (*music.AlbumPage, error) {
	if s.album == nil {
		return nil, music.ErrUnsupported
	}
	return s.album(id)
}
func (s *fakeSource) Artist(id string) (*music.ArtistPage, error) {
	if s.artist == nil {
		return nil, music.ErrUnsupported
	}
	return s.artist(id)
}
func (s *fakeSource) Liked(offset int) (*music.Page, error) {
	if s.liked == nil {
		return &music.Page{}, nil
	}
	return s.liked(offset)
}
func (s *fakeSource) Pins() ([]music.Item, error) {
	if s.pins == nil {
		return nil, nil
	}
	return s.pins()
}

func (s *fakeSource) Pin(kind, id string, on bool) error {
	if s.pin == nil {
		return nil
	}
	return s.pin(kind, id, on)
}

func (s *fakeSource) MovePin(id, after string) error {
	if s.movePin == nil {
		return nil
	}
	return s.movePin(id, after)
}

func (s *fakeSource) Recent() ([]music.Track, error) {
	if s.recent == nil {
		return nil, nil
	}
	return s.recent()
}
func (s *fakeSource) Home() (*music.Browse, error) {
	if s.home == nil {
		return nil, nil
	}
	return s.home()
}
func (s *fakeSource) Browse(page string) (*music.Browse, error) {
	if s.browse == nil {
		return nil, music.ErrUnsupported
	}
	return s.browse(page)
}
func (s *fakeSource) IsLiked(ids []string) (map[string]bool, error) {
	if s.isLiked == nil {
		return nil, errNotSet
	}
	return s.isLiked(ids)
}
func (s *fakeSource) Like(id string, on bool) error {
	if s.like == nil {
		return nil
	}
	return s.like(id, on)
}
func (s *fakeSource) CreatePlaylist(name string) (*music.Playlist, error) {
	if s.create == nil {
		return nil, music.ErrUnsupported
	}
	return s.create(name)
}
func (s *fakeSource) RenamePlaylist(id, name string) error {
	if s.rename == nil {
		return nil
	}
	return s.rename(id, name)
}
func (s *fakeSource) DeletePlaylist(id string) error {
	if s.remove == nil {
		return nil
	}
	return s.remove(id)
}
func (s *fakeSource) AddToPlaylist(id string, tracks []string) error {
	if s.addTo == nil {
		return nil
	}
	return s.addTo(id, tracks)
}
func (s *fakeSource) RemoveFromPlaylist(id string, tracks []string) error {
	if s.removeFrom == nil {
		return nil
	}
	return s.removeFrom(id, tracks)
}
func (s *fakeSource) MovePlaylistTrack(id string, from, to int) error {
	if s.move == nil {
		return nil
	}
	return s.move(id, from, to)
}
func (s *fakeSource) StationNext(id string) ([]music.Track, error) {
	if s.stationNext == nil {
		return nil, music.ErrUnsupported
	}
	return s.stationNext(id)
}
func (s *fakeSource) Lyrics(id string) (*music.Lyrics, error) {
	if s.lyrics == nil {
		return &music.Lyrics{}, nil
	}
	return s.lyrics(id)
}
func (s *fakeSource) Stream(id, quality string) (*music.Stream, error) {
	if s.stream == nil {
		return nil, music.ErrUnavailable
	}
	return s.stream(id, quality)
}

func (s *fakeSource) Favorite(kind, id string, on bool) error {
	if s.favorite == nil {
		return nil
	}
	return s.favorite(kind, id, on)
}
func (s *fakeSource) AddToLibrary(kind, id string, on bool) error {
	if s.addToLibrary == nil {
		return nil
	}
	return s.addToLibrary(kind, id, on)
}
func (s *fakeSource) InLibrary(kind string, ids []string) (map[string]bool, error) {
	if s.inLibrary == nil {
		return nil, errNotSet
	}
	return s.inLibrary(kind, ids)
}
func (s *fakeSource) Autoplay(ids []string) ([]music.Track, error) {
	if s.autoplay == nil {
		return nil, nil
	}
	return s.autoplay(ids)
}

func (s *fakeSource) Accounts(fresh bool) ([]music.AccountChoice, error) {
	if s.accounts == nil {
		return nil, nil
	}
	return s.accounts(fresh)
}
func (s *fakeSource) UseAccount(id string) (*music.Account, error) {
	if s.useAccount == nil {
		return nil, music.ErrUnsupported
	}
	return s.useAccount(id)
}
func (s *fakeSource) AddAccount(method string, fields music.AccountFields) (*music.Account, error) {
	if s.addAccount == nil {
		return nil, music.ErrUnsupported
	}
	return s.addAccount(method, fields)
}
func (s *fakeSource) FieldsOfAccount(id string) (music.AccountFields, error) {
	if s.fieldsOfAccount == nil {
		return music.AccountFields{}, nil
	}
	return s.fieldsOfAccount(id)
}
func (s *fakeSource) UpdateAccount(id string, fields music.AccountFields) error {
	if s.updateAccount == nil {
		return nil
	}
	return s.updateAccount(id, fields)
}
func (s *fakeSource) RemoveAccount(id string) error {
	if s.removeAccount == nil {
		return nil
	}
	return s.removeAccount(id)
}
func (s *fakeSource) ProbeRemoteWrapper(wrapperURL, wrapperKey string) (*music.RemoteWrapperInfo, error) {
	if s.probeRemoteWrapper == nil {
		return &music.RemoteWrapperInfo{URL: wrapperURL, StatusSupported: true}, nil
	}
	return s.probeRemoteWrapper(wrapperURL, wrapperKey)
}
func (s *fakeSource) SignInRemoteWeb(wrapperURL, wrapperKey string) (*music.Account, error) {
	if s.signInRemoteWeb == nil {
		return nil, music.ErrUnsupported
	}
	return s.signInRemoteWeb(wrapperURL, wrapperKey)
}

var (
	_ music.Switcher               = (*fakeSource)(nil)
	_ music.RemoteWrapperConnector = (*fakeSource)(nil)
	_ music.Source                 = (*fakeSource)(nil)
)

// newTestApp is an app whose source is a fakeSource (fake), started as if
// it had answered. AutoPlay is off: it asks the source as soon as a queue
// nears its end, which a test of something else doesn't expect.
func newTestApp() *app {
	a := &app{signInOver: new(atomic.Pointer[mygo.Window]), settings: defaultSettings(), queueAt: -1}
	a.initSignals()
	a.settings.Autoplay = false
	a.library = newLibrary(newFakeSource())
	a.started, a.accountAsked = true, true
	a.route.Set(route{page: pageHome})
	a.art = newArtCache(func(func()) {})
	a.pl = player.New(func(func()) {})
	a.pl.OnUI = a.bumpPlay
	a.pl.Source = a.src
	a.pl.More = a.autoplay
	a.pl.SetVolume(0.5)
	a.volume.Set(0.5)
	return a
}

// fake is the source of an app newTestApp made.
func fake(a *app) *fakeSource { return a.src.(*fakeSource) }

// posts collects what the app posts to the main thread, for a test to run with
// runPost once what it waits for is on its way.
func posts(a *app) chan func() {
	ch := make(chan func(), 64)
	a.postFn = func(fn func()) { ch <- fn }
	return ch
}

// runPost runs the next thing posted, waiting for it.
func runPost(t *testing.T, ch chan func()) {
	t.Helper()
	select {
	case fn := <-ch:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("nothing was posted")
	}
}

// until runs what's posted until cond holds, for what posts more as it lands.
func until(t *testing.T, ch chan func(), cond func() bool) {
	t.Helper()
	for !cond() {
		runPost(t, ch)
	}
}

// wait returns the next value of ch, which something on its way sends.
func wait[T any](t *testing.T, ch chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(2 * time.Second):
		t.Fatalf("%s wasn't asked for", what)
		panic("unreachable")
	}
}

// song is a track of a source's, as its answers have them, and as a page of
// the listener's library has it: in the library, so that it shows its star.
// stray is one that hasn't said.
func song(id, name string, artists ...string) music.Track {
	tr := stray(id, name, artists...)
	tr.Saved, tr.SavedKnown = true, true
	return tr
}

// stray is a song that doesn't say whether it's in the listener's library,
// as one of a search or a station: its source is asked.
func stray(id, name string, artists ...string) music.Track {
	tr := music.Track{ID: id, Name: name, Duration: 200000}
	for _, ar := range artists {
		tr.Artists = append(tr.Artists, music.Artist{Name: ar})
	}
	return tr
}

// saveFrame saves img as a PNG named name in dir, for an MM_FRAMES test.
func saveFrame(t *testing.T, dir, name string, img image.Image) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// clockNow returns the current UI frame clock of a's window.
func (a *app) clockNow() time.Time {
	if a.uiCtx != nil {
		if c := a.uiCtx.Load(); c != nil {
			return c.Now()
		}
	}
	return time.Now()
}

// settled shows the view of tt at rest, whatever is on its way in.
func settled(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
}

// coverImage is a cover of its own, top to bottom from one color to another.
func coverImage(from, to style.Color) *image.RGBA {
	const size = 96
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		c := from.Mix(to, float32(y)/size)
		for x := range size {
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
		}
	}
	return img
}

// giveCover makes img the cover at url in the sizes the views ask for, as if
// it had loaded, its backdrop with it.
func giveCover(a *app, url string, img *image.RGBA) {
	art := &artwork{bmp: ui.NewBitmap(img), tint: dominantColor(img)}
	for _, px := range []int{80, 96, 120, 160, 240, 400, 600, bioArt} {
		k := sized(url, px)
		a.art.art[k] = art
		a.art.notify(k)
	}
	bd := *art
	bd.backdrop = ui.NewBitmap(blurImage(img))
	bk := sized(url, 600) + "#backdrop"
	a.art.art[bk] = &bd
	a.art.notify(bk)
}
