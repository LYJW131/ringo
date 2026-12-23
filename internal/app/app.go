package app

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/SyngUp/amcore-hiro-go/player/audio"
	"ringo/internal/i18n"
	"ringo/internal/music"
	"ringo/internal/player"
	"ringo/internal/telemetry"
)

type pageKind int

const (
	pageHome pageKind = iota
	pagePlaylist
	pageSearch
	pageArtist
	pageAlbum
	pageLiked
	pageBrowse
)

type route struct {
	page pageKind
	// id is the playlist, artist, album or browse page shown.
	id string
	// query is what a search page searched for: none for what Search shows
	// before a word is typed.
	query string
}

// app is the state both windows show. Everything in it is read and changed
// on the main thread: by the views, and by goroutines through post.
type app struct {
	appSignals

	win   *mygo.Window
	notch *notch
	tray  *mygo.Tray // the icon in the menu bar or notification area, while it shows
	art   *artCache
	pl    *player.Player
	plays *telemetry.Plays // what plays, sent to the listener's own collector
	pal   palette

	// library is what the app has of its one source, Apple Music, embedded:
	// a.mine is what it lists.
	*library

	wasBehind  bool // the window wasn't at the front as last built
	mainHidden bool // the main window is occluded, minimized, or off-screen

	// pagesDir is where what the pages showed is kept for the next start
	// (pagecache.go), or empty to keep none.
	pagesDir string

	route   *ui.Signal[route]
	history []route
	forward []route // the pages gone back from, the last first to go to

	accountOpen   *ui.Signal[bool]              // the dropdown of the account row shows
	signIn        signInDialog                  // signing in to a source
	adding        addingAccount                 // adding an account, in the settings
	uiCtx         *atomic.Pointer[ui.Context]   // context of a window
	naming        nameDialog                    // the name of a playlist asked for
	deleting      deleteDialog                  // whether to delete a playlist, asked
	toast         string                        // a message to show once
	shownToastRev int                           // toastRev already shown in the main window
	settingText   map[string]*ui.Signal[string] // the text settings, as being typed

	trackScroll   *ui.ScrollState
	trackListView listView
	// Where the page and the sidebar are scrolled, kept while Now Playing
	// covers them, unbuilt.
	pageScroll *ui.ScrollState
	navScroll  *ui.ScrollState
	scrolled   route // the page trackScroll and pageScroll are of
	// notesOpen is the page whose editors' notes or biography show whole,
	// past their first lines.
	notesOpen *ui.Signal[route]
	// bioOpen shows the biography of the artist whose page this is.
	bioOpen *ui.Signal[bool]
	// shelves are where the shelves of the page that scroll sideways are
	// scrolled, by their section: kept here, as a shelf scrolled out of the
	// list is not built.
	shelves map[int]*shelfScroll
	// touch is the way the touchpad's scrolling goes, and overShelf the
	// shelf under the pointer as it scrolls, if there is one: the page asks
	// the first which of them it scrolls.
	touch     touchGesture
	overShelf *shelfScroll
	// shelfSongs are the songs of the page's sections, by their section.
	shelfSongs map[int]*shelfTracks
	// pagePlaces are where the pages back and forward lead to were scrolled
	// as they were left, for them to show again as they were.
	pagePlaces map[route]pagePlace
	// returning is the page back or forward went to, which shows where it
	// was left rather than at its top.
	returning route

	libraryCollapsed, mineCollapsed, pinsCollapsed *ui.Signal[bool]

	query     *ui.Signal[string]
	searchBox *ui.TextInputElement
	// searchFocused says the search field had the focus as last built: it
	// opens Search as it takes it.
	searchFocused bool

	settingsPage      *ui.Signal[string] // the settings' page that shows
	settingsQuery     *ui.Signal[string] // what's searched for in the settings
	settingsSearchBox *ui.TextInputElement
	libFind           libraryFind // what a list of the library looks for (ui_libsort.go)
	libFindBox        *ui.TextInputElement
	settingsUnderTop  *ui.Signal[bool] // the settings' page has scrolled under its top edge

	suggestions suggestState // what the search field's query may be after

	nowPlaying  *ui.Signal[bool]
	npOpen      bool            // Now Playing as it last showed: open or not
	npT         float32         // how far open Now Playing last showed, 0 to 1
	npTAnim     *ui.Animated    // live animated value of npT while Now Playing mounts
	npShift     float32         // how far down it last showed, pulled
	npPull      float32         // how far the pointer has pulled it down
	npHeld      bool            // whether the pointer presses on it, to pull it
	npStill     bool            // whether it comes and goes in place, sliding or fading, rather than out of the bar's cover
	npFrom      ui.Rect         // the player bar's cover, which it grows out of
	npFromEl    ui.Element      // mounted mini-cover element, read lazily after layout
	npFromWin   ui.Size         // window size at which npFrom was measured
	npPane      *ui.Signal[int] // paneLyrics, paneQueue, paneStage or paneWall
	npPaneTop   float32         // how far the cover beside the pane starts below its top
	lyricScroll *ui.ScrollState
	lyricFlow   lyricFlow
	lyricType   lyricType
	lyricGPU    *ui.Signal[bool] // whether the lyrics last painted on a GPU
	lyricSoft   bool             // blurs the lyrics wherever they paint, for a look at them
	lyricTrack  string
	queueScroll *ui.ScrollState
	pinScroll   *ui.ScrollState // the sidebar's pins
	queueAt     int             // the row of the queue pane last scrolled to, -1 while it is hidden

	radioStarting *ui.Signal[string] // the radio asked for its first songs, or ""

	motion *motionArt // the covers playing, made as the first one shows

	volume     *ui.Signal[float64]
	volumeOpen *ui.Signal[bool] // the volume popover of the player bar shows
	mutedFrom  float64

	rowBars barState
	// marked says the page's start mark was laid out as it was built, and
	// so underTop is where the page is.
	marked bool
	// markY is where the start mark was as it was last built, and
	// markBuilt that it was since the page's scroll bars last looked
	// (pageBars): a list that doesn't say how far it's scrolled shows it.
	markY     float32
	markBuilt bool
	// bars are the main window's scroll bars, and settingsBars those of
	// the settings' window: shown as each is scrolled.
	bars, settingsBars barSet
	// edgeSnap counts down the builds in which the edge over a page turned
	// to goes where it should at once (topEdge), and topShown is how much
	// of it last showed.
	edgeSnap int
	topShown float32

	// skelOf is the page whose skeleton shows as it is built, skelShown
	// the page whose skeleton the page last built showed, endMarked says
	// its end mark was laid out, and footSnap and footShown are to the edge
	// over its foot what edgeSnap and topShown are to the top's (footEdge).
	skelOf    route
	skelShown route
	endMarked bool
	footSnap  int
	footShown float32

	// underTop and underBottom say whether the page has content under its
	// bars, which show their scroll edges then.
	underTop, underBottom *ui.Signal[bool]
	barScrub              scrubState
	npScrub               scrubState
	backdropCache         backdropCache // the backdrop of Now Playing, as last painted
	deck                  deck          // the deck of the stage's Vinyl, as last painted
	vinyl                 *vinylSet     // the lyrics playing, as Vinyl sets them
	npArt                 *artwork      // the cover whose colors Now Playing shows
	npCoverState          coverState    // the cover of Now Playing, as it is tilted and flicked
	wallState             wallState     // the wall of the queue's covers, as it is dragged
	video                 videoState    // the music video player overlay
	sig                   playerSig
	quitting              bool

	settings    settings
	outputs     audioOutputs
	settingsWin *mygo.Window
	cacheUsed   int64 // the bytes the song cache takes, -1 until measured
	updates     bool  // the update plugin is used (useUpdater)
	updateCheck readOnlyUpdateState

	restored     bool   // playback picked up where it was left
	savedSession string // the session as last kept
	sessionDue   bool   // a save of the session is due
	artAheadSig  string // current + neighbor track cover URLs last prefetched

	// postFn, if set, takes what post would run on the main thread, as in
	// tests, which have no window.
	postFn func(func())
}

// post runs fn on the main thread and redraws both windows. Without a
// window, as in tests, it drops fn.
func (a *app) post(fn func()) {
	if a.postFn != nil {
		a.postFn(fn)
		return
	}
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		fn()
		a.redraw()
	})
}

func (a *app) mainWindowVisible() bool {
	return a.win != nil && a.win.IsVisible() && !a.win.IsMinimized() && !a.mainHidden
}

func (a *app) redraw() {
	if a.mainWindowVisible() {
		a.win.Invalidate()
	}
	if a.notch != nil && a.notch.win != nil && a.notch.win.IsVisible() {
		a.notch.win.Invalidate()
	}
	if a.settingsWin != nil && a.settingsWin.IsVisible() && !a.settingsWin.IsMinimized() {
		a.settingsWin.Invalidate()
	}
}

// syncSpectrum enables audio spectrum capture only when a visible window or
// notch widget can actually render level bars or audio-reactive effects.
func (a *app) syncSpectrum() {
	if a.pl == nil {
		return
	}
	if a.win == nil {
		a.pl.SetSpectrumActive(true)
		return
	}
	mainVisible := a.mainWindowVisible()
	notchVisible := a.notch != nil && a.notch.win != nil && a.notch.win.IsVisible() &&
		(a.notch.open || a.notch.hello || (a.notch.activity && (a.notch.real || a.settings.NotchVirtual)))
	a.pl.SetSpectrumActive(mainVisible || notchVisible)
}

func (a *app) syncMainVisibility() {
	vis := a.win == nil || a.mainWindowVisible()
	if a.winVisible != nil && a.winVisible.Peek() != vis {
		a.winVisible.Set(vis)
		if vis {
			a.bumpPlayPos()
		}
	}
	a.syncSpectrum()
}

// The audio output sets the Mac's output device to each song's sample
// rate, where the listener lets it. Tests replace these.
var (
	setsDeviceRate = runtime.GOOS == "darwin"
	matchDevice    = audio.SetMatchesDevice
)

// shotHook, when set, drives the app to check its design.
var shotHook func(a *app)

func (a *app) showMain() {
	if a.win != nil {
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Show()
		a.win.Focus()
		// From the menu bar alone the app may be inactive.
		mygo.App.Focus()
	}
}

// userDataDir is where the app keeps what's the listener's.
func userDataDir(sub string) string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		dir = filepath.Join(os.TempDir(), "ringo")
	}
	return filepath.Join(dir, sub)
}

// makeSource makes the app's source, not started yet.
func (a *app) makeSource() {
	a.library = newLibrary(a.newSource())
	a.route.Set(route{page: pageHome})
}

// sendAtQuit is how long the app waits as it quits for what its source
// was told of what plays to be sent.
const sendAtQuit = 2 * time.Second

// flushSource waits, up to d, for the source to send what it was told,
// which for Apple is the end of the song that plays.
func (a *app) flushSource(d time.Duration) {
	if f, ok := a.src.(music.Flusher); ok {
		f.Flush(d)
	}
}

// closeSource stops what the source has running, which ends with the app.
func (a *app) closeSource() {
	if closer, ok := a.src.(interface{ Close() }); ok {
		closer.Close()
	}
}

// Run runs the app until it quits.
func Run() error {
	// Opening the app again shows the running one's window: Linux and
	// Windows would start another, with a second tray icon. Asked before
	// anything else, so the second one touches no data on its way out.
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	a := &app{
		settingText: map[string]*ui.Signal[string]{},
		queueAt:     -1,
		cacheUsed:   -1,
		updateCheck: readOnlyUpdateState{inFlight: new(atomic.Bool)},
	}
	a.initSignals()
	a.useUpdater(i18n.Resolve(loadSettings().Language, systemLanguages()))
	mygo.App.WhenReady(func() {
		a.settings = loadSettings()
		a.settings.applyAppearance()
		lang := i18n.Resolve(a.settings.Language, systemLanguages())
		i18n.SetLanguage(lang)
		a.langSig.Set(lang)
		a.npPane.Set(a.lyricsPaneChosen())
		a.makeSource()
		// Before the window: on Windows it lays out its content as it is
		// made, and the view asks the player what plays.
		a.art = newArtCache(a.post)
		matchDevice(a.settings.MatchSampleRate)
		a.pl = player.New(a.post)
		a.pl.Quiet = func(fn func()) { mygo.RunOnMain(fn) }
		a.pl.Source = a.src
		if sc, ok := a.src.(interface{ StreamHTTPClient() *http.Client }); ok {
			a.pl.SetHTTPClient(sc.StreamHTTPClient())
		}
		a.pl.Failed = a.sourceFailed
		a.pl.Quality = func() string { return a.settings.quality() }
		a.pl.Normalize = func() bool { return a.settings.Normalize }
		a.pl.Autoplay = func() bool { return a.settings.Autoplay }
		a.pl.Cache = newSongCache(a.settings.CacheMB)
		a.pl.Changed = func() {
			if a.pl.Playing() && a.videoActivePeek() {
				a.stopVideo()
			}
			a.keepSession()
		}
		a.pl.OnUI = a.bumpPlay
		a.pl.OnMediaCommand = a.handleMediaCommand
		a.pl.More = a.autoplay
		a.startTelemetry()
		a.volume.Set(a.settings.Volume)
		a.pl.SetVolume(a.settings.Volume)
		a.applyAudioSettings()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:         mygo.App.Name(),
			Width:         1180,
			Height:        780,
			MinWidth:      880,
			MinHeight:     580,
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHidden,
			// As tall as the edge over a page (Linux, Windows).
			TitleBarHeight: buttonsHeight,
			// Inset from the corner, within the sidebar, as macOS 26's
			// apps with a sidebar place them.
			TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
			Vibrancy:             mygo.VibrancySidebar,
			BackgroundColor:      "light-dark(#ffffff, #141416)",
			Content:              ui.View(a.view),
		})
		a.setMenu()
		a.pagesDir = userDataDir("pages")
		a.boot()
		a.warmTick()
		// The notch player is macOS's, over its menu bar: elsewhere it would
		// hang at the top of the screen as a black box.
		if runtime.GOOS == "darwin" {
			a.notch = newNotch(a)
		}
		// From the menu bar alone, the Dock icon shows while the window
		// does.
		a.syncDock()
		a.syncMainVisibility()
		a.win.OnShow(func() {
			a.syncDock()
			a.syncMainVisibility()
			a.bumpMotion()
		})
		a.win.OnHide(a.syncDock)
		// Hidden, it draws nothing for a while: stop active animated covers so
		// native video players do not stay resident, pause spectrum capture if
		// the notch does not need it, and give unused heap pages back to the
		// system, which Go would keep for minutes.
		a.win.OnHide(func() {
			a.syncMainVisibility()
			a.motion.stop()
			a.bumpMotion()
			go debug.FreeOSMemory()
		})
		a.win.OnMinimize(func() {
			a.syncMainVisibility()
			a.motion.stop()
			a.bumpMotion()
			go debug.FreeOSMemory()
		})
		a.win.OnRestore(func() {
			a.syncMainVisibility()
			a.bumpMotion()
		})
		// Shown or switched to a while after, it shows what's new.
		a.win.OnFocus(a.freshenHome)
		a.applyTray()
		a.startReadOnlyUpdateCheck()
		if shotHook != nil {
			shotHook(a)
		}
		// Closing the window hides it: music plays on, and the Dock icon
		// or the tray's brings it back. A Linux desktop without a tray
		// has neither, so there closing it quits.
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.quitting {
				return
			}
			e.PreventDefault()
			if runtime.GOOS == "darwin" || a.tray != nil {
				a.win.Hide()
			} else {
				mygo.App.Quit()
			}
		})
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.settings.Volume = a.volume.Peek()
		a.settings.save()
		a.saveSession()
		a.flushPages()
		// The end of what plays is sent before the app is, if Apple is quick.
		a.pl.Exit()
		a.flushSource(sendAtQuit)
		a.plays.Flush(sendAtQuit)
	})
	// Windows leaves an icon in the notification area after its app until
	// the pointer passes over it.
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		a.stopVideo()
		a.pl.Close()
		a.motion.close()
		if a.tray != nil {
			a.tray.Destroy()
		}
		a.closeSource()
	})
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(bool) { a.showMain() })
	mygo.App.OnSecondInstance(func([]string, string) { a.showMain() })
	return mygo.App.Run()
}
