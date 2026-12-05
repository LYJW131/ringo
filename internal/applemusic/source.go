// Package applemusic is Apple Music, the app's source: the catalog, the
// listener's library and playlists, charts, recommendations, stations and
// word-timed lyrics, from the same API the web player at music.apple.com
// uses.
//
// Songs play whole, as the 256 kbps AAC the web player plays. Apple encrypts
// it with Widevine: the source asks Apple's license server for the key as the
// web player would (package widevine), and amhelper takes the encryption
// off, copying the audio as it is into an .m4a the app plays itself. Nothing
// is re-encoded. With the listener's wrapper, songs play lossless as ALAC
// instead (lossless.go).
//
// It began as the MyGo Music plugin of the same name, written in TypeScript;
// each file here is the module of that name there, and what it keeps on disk
// is under the keys the plugin kept it under.
package applemusic

import (
	"context"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/AMDL-Web/amcore-go/activity"
	"github.com/AMDL-Web/amcore-go/amhelper"
	"github.com/AMDL-Web/amcore-go/ampapi"
	amplayback "github.com/AMDL-Web/amcore-go/playback"
	"github.com/AMDL-Web/amcore-go/wrapperhost"
	"ringo/internal/music"
)

// Options are what the app gives the source.
type Options struct {
	// DataDir is the source's own folder: storage.json, settings.json, the
	// lossless/ cache and playlist covers.
	DataDir string
	// WebSignIn shows Apple's sign-in page and answers the Cookie header of
	// CookiesOf's address once it's done.
	WebSignIn func(WebSignIn) (cookie string, err error)
	// OpenURL opens the local wrapper's one-time sign-in page in the
	// listener's browser.
	OpenURL func(string)
	// Region is the listener's country or region, as two letters, such as
	// jp: signed out, the catalog is the storefront there, if Apple has one,
	// and the US's otherwise.
	Region string
	// OnCoversReady is called (from a background goroutine, debounced) after
	// one or more uploaded/private playlist covers finish downloading to disk
	// so the UI can fill in newly available local cover URLs without waiting
	// for a window focus cycle or re-querying Apple.
	OnCoversReady func()
	// OnNativeRuntimeProgress is called from a background goroutine while the
	// built-in wrapper runtime is being downloaded, verified or unpacked.
	OnNativeRuntimeProgress func(NativeRuntimeProgress)
}

// WebSignIn is a sign-in page to show: URL, until a cookie of each name in
// Until is set for CookiesOf's address, as UserAgent.
type WebSignIn struct {
	Name      string
	URL       string
	CookiesOf string
	Until     []string
	UserAgent string
}

// Source is Apple Music. Its methods may be called from several goroutines
// at once.
type Source struct {
	dataDir                 string
	webSignIn               func(WebSignIn) (string, error)
	openURL                 func(string)
	onCoversReady           func()
	onNativeRuntimeProgress func(NativeRuntimeProgress)
	region                  string

	// Where Apple is, and how it's reached; tests put stand-ins here.
	client                                     *http.Client
	gate                                       *ampapi.RequestGate
	retryDelay                                 func(http.Header) time.Duration
	allowInsecureHTTP                          bool
	web, amp, playURL, licenseURL, activityURL string
	clk                                        clock
	startHelper                                func(amhelper.Config) (helperServer, error)

	ctx    context.Context
	cancel context.CancelFunc
	bg     sync.WaitGroup
	bgMu   sync.Mutex
	closed bool

	storage  *jsonFile
	settings *jsonFile

	devMu    sync.Mutex
	devToken string

	// settle signs in as the current account, once, before the first answer.
	settle sync.Once
	// migrated turns the one account kept before into the list, once.
	migrated sync.Once
	acctMu   sync.Mutex
	acctOpMu sync.Mutex

	renewMu  sync.Mutex
	renewing *renewCall
	watchMu  sync.Mutex
	watch    *wrapperhost.AccountToken
	watchOf  string

	// While a built-in wrapper 2FA sign-in is waiting for the verification
	// code, the local VM must stay alive with its in-memory login session.
	builtinLoginMu      sync.Mutex
	pendingBuiltinLogin bool
	builtinLoginRelease func()
	builtinLoginTimer   *time.Timer

	// nativeMirror caches the update-safe copy of native-runtime in dataDir
	// on Windows so repeated Configure calls never re-hash or flap paths.
	nativeMirrorOnce sync.Once
	nativeMirrorRoot []string

	nativeInstall    nativeRuntimeInstaller
	nativeProgressMu sync.Mutex
	nativeProgress   NativeRuntimeProgress

	askMu     sync.Mutex
	asking    int
	lastAsked time.Time

	keptMu  sync.Mutex
	entries *omap[*keptEntry]

	libMu sync.Mutex
	lib   libraryState

	// pinned is the library's ID each pin was last listed pinned by, by the
	// ID the app knows it by.
	pinMu  sync.Mutex
	pinned map[string]string
	// edits are changes to the listener's playlists that Apple took but may
	// not answer with yet, by playlist (playlistEdit). libIDs/catIDs pair
	// catalog and library IDs learned from API responses, libChanges tracks
	// recent library/favorite mutations, and knownTracks keeps recently seen
	// tracks so Liked/playlist overlays can show them before Apple indexes.
	edits       map[string]*playlistEdit
	libIDs      map[string]string
	catIDs      map[string]string
	libChanges  map[string]*libChange
	knownTracks *omap[music.Track]
	knownAlbums *omap[music.Album]
	albumTracks *omap[[]string]

	warmMu      sync.Mutex
	warmTimer   *warmTimer
	warmRunning bool
	lastWarm    time.Time
	warmGen     int

	wrapperHostMu sync.Mutex
	wrapperHostV  *wrapperhost.Host

	coverMu          sync.Mutex
	coverURLs        map[string]string
	coverInFlight    map[string]*coverFlight
	coverQueue       []coverJob
	coverFetching    int
	coverDirty       bool
	coverNotifyTimer *time.Timer
	coverSem         chan struct{}
	coverSaved       int

	playbackMu sync.Mutex
	playbackR  *amplayback.Resolver

	qualityMu sync.Mutex
	quality   *string

	llMu   sync.Mutex
	wokeAt time.Time

	pfMu      sync.Mutex
	playedAt  time.Time
	warmed    time.Time
	lists     *omap[*songList]
	runs      *omap[[]string]
	stationAt *omap[time.Time]
	queue     []string
	pumping   bool
	startedAt []time.Time

	sfMu   sync.Mutex
	sfInfo map[string]*storefrontInfo

	subMu      sync.Mutex
	subscribed *bool

	// reporter is the shared play-activity state machine and sender.
	reporter *activity.Reporter
}

var (
	_ music.Source    = (*Source)(nil)
	_ music.Recorder  = (*Source)(nil)
	_ music.Flusher   = (*Source)(nil)
	_ music.Switcher  = (*Source)(nil)
	_ music.Preloader = (*Source)(nil)
)

// New makes the source. It asks nothing and starts nothing until it's first called.
func New(o Options) *Source {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Source{
		dataDir:                 o.DataDir,
		webSignIn:               o.WebSignIn,
		openURL:                 o.OpenURL,
		onCoversReady:           o.OnCoversReady,
		onNativeRuntimeProgress: o.OnNativeRuntimeProgress,
		region:                  o.Region,
		sfInfo:                  map[string]*storefrontInfo{},
		gate:                    ampapi.NewRequestGate(8, 20, 40),
		retryDelay:              ampapi.DefaultRetryDelay,
		web:                     webBase,
		amp:                     ampBase,
		playURL:                 playbackURL,
		licenseURL:              licenseURL,
		activityURL:             activityURL,
		clk:                     realClock{},
		startHelper:             startHelper,
		ctx:                     ctx,
		cancel:                  cancel,
		storage:                 &jsonFile{path: filepath.Join(o.DataDir, "storage.json")},
		settings:                &jsonFile{path: filepath.Join(o.DataDir, "settings.json")},
		entries:                 newOmap[*keptEntry](),
		lib:                     libraryState{changed: map[string]string{}},
		knownTracks:             newOmap[music.Track](),
		knownAlbums:             newOmap[music.Album](),
		albumTracks:             newOmap[[]string](),
		lists:                   newOmap[*songList](),
		runs:                    newOmap[[]string](),
		stationAt:               newOmap[time.Time](),
	}
	s.client = &http.Client{CheckRedirect: s.checkRedirect}
	s.reporter = s.newReporter()
	return s
}

// Close stops what runs in the background, amhelper among it, and waits a
// little for it to end.
func (s *Source) Close() {
	s.stopWarming()
	s.coverMu.Lock()
	if s.coverNotifyTimer != nil {
		s.coverNotifyTimer.Stop()
		s.coverNotifyTimer = nil
	}
	s.coverDirty = false
	s.coverMu.Unlock()
	s.bgMu.Lock()
	s.closed = true
	s.bgMu.Unlock()
	s.cancel()
	done := make(chan struct{})
	go func() {
		s.bg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	s.releaseBuiltinLogin()
	s.stopHelper()
}

func (s *Source) Setting(key string) string { return s.settings.getString(key) }

// SetSetting keeps the setting. The app asks who's signed in after. None
// signs anyone in or out, but a new wrapper is listed and asked anew; the
// rest is read as it's used.
func (s *Source) SetSetting(key, value string) error {
	s.settings.set(key, value)
	defer s.asked(true)()
	return nil
}

// SignIn signs in, through the local wrapper where it is the wrapper in use,
// else with the window, adding the account and switching to it.
func (s *Source) SignIn() (*music.Account, error) {
	defer s.asked(true)()
	s.stopWarming()
	return s.signIn()
}

// SignOut signs out of the current account, forgetting it, and goes on as
// the one used last of those signed in to here, if there's another.
func (s *Source) SignOut() error {
	defer s.asked(true)()
	s.stopWarming()
	return s.leave()
}

func (s *Source) Accounts(fresh bool) ([]music.AccountChoice, error) {
	defer s.asked(false)()
	return s.accounts(fresh)
}

func (s *Source) UseAccount(id string) (*music.Account, error) {
	defer s.asked(true)()
	s.stopWarming()
	return s.useAccount(id)
}

func (s *Source) AddAccount(method string, fields music.AccountFields) (*music.Account, error) {
	defer s.asked(true)()
	s.stopWarming()
	return s.addAccount(method, fields)
}

func (s *Source) FieldsOfAccount(id string) (music.AccountFields, error) {
	defer s.asked(false)()
	return s.fieldsOfAccount(id)
}

func (s *Source) UpdateAccount(id string, fields music.AccountFields) error {
	defer s.asked(true)()
	s.stopWarming()
	return s.updateAccount(id, fields)
}

func (s *Source) RemoveAccount(id string) error {
	defer s.asked(true)()
	if s.current() == id {
		s.stopWarming()
	}
	return s.removeAccount(id)
}

func (s *Source) ProbeRemoteWrapper(wrapperURL, wrapperKey string) (*music.RemoteWrapperInfo, error) {
	defer s.asked(false)()
	return s.probeRemoteWrapper(wrapperURL, wrapperKey)
}

func (s *Source) SignInRemoteWeb(wrapperURL, wrapperKey string) (*music.Account, error) {
	defer s.asked(true)()
	s.stopWarming()
	return s.signInRemoteWeb(wrapperURL, wrapperKey)
}

func (s *Source) Account() (*music.Account, error) {
	defer s.asked(true)()
	return s.account()
}

func (s *Source) Suggest(q string) ([]string, error) {
	defer s.asked(true)()
	return s.suggest(q)
}

func (s *Source) Playlists() ([]music.Playlist, error) {
	defer s.asked(true)()
	lists, err := s.playlists()
	// The app lists them as it comes to the front: what changed is fetched again.
	s.warmLibrary(time.Second)
	return lists, err
}

func (s *Source) Playlist(id string) (*music.Playlist, error) {
	defer s.asked(true)()
	return s.playlist(id)
}

func (s *Source) Album(id string) (*music.AlbumPage, error) {
	defer s.asked(true)()
	return s.album(id)
}

func (s *Source) Artist(id string) (*music.ArtistPage, error) {
	defer s.asked(true)()
	return s.artist(id)
}

func (s *Source) Liked(offset int) (*music.Page, error) {
	defer s.asked(true)()
	return s.liked(offset, false)
}

func (s *Source) Pins() ([]music.Item, error) {
	defer s.asked(true)()
	return s.pins()
}

func (s *Source) Pin(kind, id string, on bool) error {
	defer s.asked(true)()
	return s.pin(kind, id, on)
}

func (s *Source) MovePin(id, after string) error {
	defer s.asked(true)()
	return s.movePin(id, after)
}

func (s *Source) Recent() ([]music.Track, error) {
	defer s.asked(true)()
	return s.recent()
}

func (s *Source) Home() (*music.Browse, error) {
	defer s.asked(true)()
	return s.home()
}

func (s *Source) Browse(page string) (*music.Browse, error) {
	defer s.asked(true)()
	return s.browse(page)
}

// What the app asks for before the listener does isn't the listener being
// about: it doesn't wake the wrapper, and the songs on what it fetches
// aren't worked out to play (music.Preloader).

func (s *Source) PreloadBrowse(page string) (*music.Browse, error) {
	defer s.asked(false)()
	return s.browseAt(page)
}

func (s *Source) PreloadPlaylist(id string) (*music.Playlist, error) {
	defer s.asked(false)()
	return s.playlistAt(id, false)
}

func (s *Source) PreloadLiked() (*music.Page, error) {
	defer s.asked(false)()
	return s.likedPage(0, false, false)
}

func (s *Source) Favorite(kind, id string, on bool) error {
	defer s.asked(true)()
	return s.favorite(kind, id, on)
}

func (s *Source) AddToLibrary(kind, id string, on bool) error {
	defer s.asked(true)()
	return s.addToLibrary(kind, id, on)
}

func (s *Source) InLibrary(kind string, ids []string) (map[string]bool, error) {
	defer s.asked(true)()
	return s.inLibraryOf(kind, ids)
}

func (s *Source) Autoplay(ids []string) ([]music.Track, error) {
	defer s.asked(true)()
	return s.autoplay(ids)
}

func (s *Source) IsLiked(ids []string) (map[string]bool, error) {
	defer s.asked(true)()
	return s.isLiked(ids)
}

func (s *Source) Like(id string, on bool) error {
	defer s.asked(true)()
	return s.like(id, on)
}

func (s *Source) CreatePlaylist(name string) (*music.Playlist, error) {
	defer s.asked(true)()
	return s.createPlaylist(name)
}

func (s *Source) AddToPlaylist(id string, trackIDs []string) error {
	defer s.asked(true)()
	return s.addToPlaylist(id, trackIDs)
}

func (s *Source) StationNext(id string) ([]music.Track, error) {
	defer s.asked(true)()
	return s.stationNext(id)
}

// Lyrics is asked for as a song starts, even one the app plays from its
// cache, without asking for its audio: a song plays, and the wrapper is left
// to sleep.
func (s *Source) Lyrics(id string) (*music.Lyrics, error) {
	defer s.asked(false)()
	s.heard()
	return s.lyrics(id)
}

func (s *Source) Stream(id, quality string) (*music.Stream, error) {
	defer s.asked(false)()
	// After the quality asked for is noted, which says how the songs coming up play.
	defer s.playing(id)
	return s.stream(id, quality)
}

func (s *Source) RenamePlaylist(id, name string) error {
	defer s.asked(true)()
	return s.renamePlaylist(id, name)
}

func (s *Source) DeletePlaylist(id string) error {
	defer s.asked(true)()
	return s.deletePlaylist(id)
}

func (s *Source) RemoveFromPlaylist(id string, trackIDs []string) error {
	defer s.asked(true)()
	return s.removeFromPlaylist(id, trackIDs)
}

func (s *Source) MovePlaylistTrack(id string, from, to int) error {
	defer s.asked(true)()
	return s.movePlaylistTrack(id, from, to)
}
