package app

import (
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

// listView is the subset of a mounted ui.ListElement that scrollbars, pagination
// and tests inspect without naming the list's item type.
type listView interface {
	Visible() (first, last int)
	AtEnd() bool
}

// appSignals holds the reactive revision signals shared across the app's
// windows. Fine-grained widget inputs (query, volume, dialog open flags, etc.)
// live directly as *ui.Signal[T] fields on app and its sub-structs; these
// domain revision counters wake only the views reading that domain when model
// data changes.
type appSignals struct {
	navRev      *ui.Signal[int]
	playRev     *ui.Signal[int]
	playPosRev  *ui.Signal[int]
	accountRev  *ui.Signal[int]
	mineRev     *ui.Signal[int]
	pinsRev     *ui.Signal[int]
	homeRev     *ui.Signal[int]
	browseRev   *ui.Signal[int]
	detailRev   *ui.Signal[int]
	likesRev    *ui.Signal[int]
	inLibRev    *ui.Signal[int]
	suggestRev  *ui.Signal[int]
	motionRev   *ui.Signal[int]
	settingsRev *ui.Signal[int]
	toastRev    *ui.Signal[int]
	signInRev   *ui.Signal[int]
	addingRev   *ui.Signal[int]
	namingRev   *ui.Signal[int]
	deletingRev *ui.Signal[int]
	langSig     *ui.Signal[string]
	textFocused *ui.Signal[int]
	winVisible  *ui.Signal[bool]
	playStalled *ui.Signal[bool]
	askQueued   bool
}

// scheduleAsk batches per-row source queries (favorites, library membership,
// animated cover metadata) added during a mount pass into one callback.
func (a *app) scheduleAsk() {
	if a.askQueued {
		return
	}
	if a.uiCtx != nil {
		if c := a.uiCtx.Load(); c != nil {
			a.askQueued = true
			c.Post(func() {
				a.askQueued = false
				a.askLikes()
			})
			return
		}
	}
}

func bump(sig *ui.Signal[int]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

// initSignals initializes all reactive signals and scroll states on a so both
// Run and tests start from a valid reactive graph.
func (a *app) initSignals() {
	if a.uiCtx == nil {
		a.uiCtx = new(atomic.Pointer[ui.Context])
	}
	if a.route == nil {
		a.route = ui.NewSignal(route{page: pageHome})
	}
	if a.accountOpen == nil {
		a.accountOpen = ui.NewSignal(false)
	}
	if a.notesOpen == nil {
		a.notesOpen = ui.NewSignal(route{})
	}
	if a.bioOpen == nil {
		a.bioOpen = ui.NewSignal(false)
	}
	if a.libraryCollapsed == nil {
		a.libraryCollapsed = ui.NewSignal(false)
	}
	if a.mineCollapsed == nil {
		a.mineCollapsed = ui.NewSignal(false)
	}
	if a.pinsCollapsed == nil {
		a.pinsCollapsed = ui.NewSignal(false)
	}
	if a.query == nil {
		a.query = ui.NewSignal("")
	}
	if a.settingsPage == nil {
		a.settingsPage = ui.NewSignal("")
	}
	if a.settingsQuery == nil {
		a.settingsQuery = ui.NewSignal("")
	}
	if a.settingsUnderTop == nil {
		a.settingsUnderTop = ui.NewSignal(false)
	}
	if a.nowPlaying == nil {
		a.nowPlaying = ui.NewSignal(false)
	}
	if a.npPane == nil {
		a.npPane = ui.NewSignal(0)
	}
	if a.radioStarting == nil {
		a.radioStarting = ui.NewSignal("")
	}
	if a.volume == nil {
		a.volume = ui.NewSignal(0.8)
	}
	if a.volumeOpen == nil {
		a.volumeOpen = ui.NewSignal(false)
	}
	if a.underTop == nil {
		a.underTop = ui.NewSignal(false)
	}
	if a.underBottom == nil {
		a.underBottom = ui.NewSignal(false)
	}
	if a.pageScroll == nil {
		a.pageScroll = ui.NewScrollState()
	}
	if a.navScroll == nil {
		a.navScroll = ui.NewScrollState()
	}
	if a.lyricScroll == nil {
		a.lyricScroll = ui.NewScrollState()
	}
	if a.trackScroll == nil {
		a.trackScroll = ui.NewScrollState()
	}
	if a.queueScroll == nil {
		a.queueScroll = ui.NewScrollState()
	}
	if a.pinScroll == nil {
		a.pinScroll = ui.NewScrollState()
	}
	if a.settingText == nil {
		a.settingText = map[string]*ui.Signal[string]{}
	}
	if a.navRev == nil {
		a.navRev = ui.NewSignal(0)
		a.playRev = ui.NewSignal(0)
		a.playPosRev = ui.NewSignal(0)
		a.accountRev = ui.NewSignal(0)
		a.mineRev = ui.NewSignal(0)
		a.pinsRev = ui.NewSignal(0)
		a.homeRev = ui.NewSignal(0)
		a.browseRev = ui.NewSignal(0)
		a.detailRev = ui.NewSignal(0)
		a.likesRev = ui.NewSignal(0)
		a.inLibRev = ui.NewSignal(0)
		a.suggestRev = ui.NewSignal(0)
		a.motionRev = ui.NewSignal(0)
		a.settingsRev = ui.NewSignal(0)
		a.toastRev = ui.NewSignal(0)
		a.signInRev = ui.NewSignal(0)
		a.addingRev = ui.NewSignal(0)
		a.namingRev = ui.NewSignal(0)
		a.deletingRev = ui.NewSignal(0)
	}
	if a.langSig == nil {
		a.langSig = ui.NewSignal("")
	}
	if a.textFocused == nil {
		a.textFocused = ui.NewSignal(0)
	}
	if a.winVisible == nil {
		a.winVisible = ui.NewSignal(true)
	}
	if a.playStalled == nil {
		a.playStalled = ui.NewSignal(false)
	}
	if a.lyricGPU == nil {
		a.lyricGPU = ui.NewSignal(false)
	}
	a.initDialogSignals()
}

// trackTextInput counts focused text inputs reactively so global Space
// play/pause yields to Search, Library filter, and onboarding fields without
// overwriting any element's own OnFocus handler.
func (a *app) trackTextInput(el ui.Element) {
	held := false
	update := func(on bool) {
		if on == held {
			return
		}
		held = on
		if on {
			a.textFocused.Set(a.textFocused.Peek() + 1)
		} else if n := a.textFocused.Peek(); n > 0 {
			a.textFocused.Set(n - 1)
		}
	}
	ui.Watch(el.Focused, func(on, _ bool) { update(on) })
	ui.OnCleanup(func() { update(false) })
}

func (a *app) bumpNav()      { bump(a.navRev) }
func (a *app) bumpPlay()     { bump(a.playRev) }
func (a *app) bumpPlayPos()  { bump(a.playPosRev) }
func (a *app) bumpAccount()  { bump(a.accountRev) }
func (a *app) bumpMine()     { bump(a.mineRev) }
func (a *app) bumpPins()     { bump(a.pinsRev) }
func (a *app) bumpHome()     { bump(a.homeRev) }
func (a *app) bumpBrowse()   { bump(a.browseRev) }
func (a *app) bumpDetail()   { bump(a.detailRev) }
func (a *app) bumpLikes()    { bump(a.likesRev) }
func (a *app) bumpInLib()    { bump(a.inLibRev) }
func (a *app) bumpSuggest()  { bump(a.suggestRev) }
func (a *app) bumpMotion()   { bump(a.motionRev) }
func (a *app) bumpSettings() { bump(a.settingsRev) }

func (a *app) showToast(msg string) {
	if msg == "" {
		return
	}
	a.toast = msg
	bump(a.toastRev)
}

func (a *app) bumpAllLibrary() {
	a.bumpAccount()
	a.bumpMine()
	a.bumpPins()
	a.bumpHome()
	a.bumpBrowse()
	a.bumpDetail()
	a.bumpLikes()
	a.bumpInLib()
}

func (a *app) trackListVisible() (int, int) {
	if a.trackListView != nil {
		first, end := a.trackListView.Visible()
		return first, end - 1
	}
	return 0, -1
}

func (a *app) trackListAtEnd() bool {
	if a.trackListView != nil {
		return a.trackListView.AtEnd()
	}
	return false
}

func (a *app) initDialogSignals() {
	if a.naming.open == nil {
		a.naming.open = ui.NewSignal(false)
	}
	if a.naming.name == nil {
		a.naming.name = ui.NewSignal("")
	}
	if a.deleting.open == nil {
		a.deleting.open = ui.NewSignal(false)
	}
	if a.libFind.text == nil {
		a.libFind.text = ui.NewSignal("")
	}
	a.signIn.ensure()
	a.adding.ensure()
	a.wallState.ensure()
	a.npCoverState.ensure()
	a.barScrub.ensure()
	a.npScrub.ensure()
	a.video.ensure()
}
