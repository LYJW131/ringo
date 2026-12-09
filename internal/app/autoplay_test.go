package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

func autoplayNames(a *app) string {
	var names []string
	for _, tr := range a.pl.AutoplayQueue() {
		names = append(names, tr.Name)
	}
	return strings.Join(names, " ")
}

// Clicking AutoPlay while a song is already playing fetches and displays
// candidates at once instead of waiting for the next song, and clicking it
// again hides them without touching the queue.
func TestAutoPlayToggleShowsAndHidesCandidates(t *testing.T) {
	asked := make(chan []string, 4)
	release := make(chan struct{})
	a := newTestApp()
	ch := posts(a)
	fake(a).autoplay = func(ids []string) ([]music.Track, error) {
		asked <- ids
		<-release
		return []music.Track{
			song("a1", "相似曲一"),
			song("a2", "相似曲二"),
			song("a3", "相似曲三"),
		}, nil
	}
	a.pl.Cue([]music.Track{song("1", "正在播放")})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()

	// Turning AutoPlay on asks right away and shows the loading state until
	// the response lands.
	if err := tt.Click("AutoPlay"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ids := wait(t, asked, "autoplay candidates"); !slices.Equal(ids, []string{"1"}) {
		t.Fatalf("asked with %q", ids)
	}
	if !a.pl.AutoplayLoading() {
		t.Fatal("expected AutoplayLoading while request is in flight")
	}

	close(release)
	until(t, ch, func() bool { return len(a.pl.AutoplayQueue()) == 3 })
	tt.Frame()
	tt.Frame()

	if !tt.HasText("相似曲一") || !tt.HasText("相似曲三") {
		t.Fatalf("candidates not shown after toggle: %q", tt.Texts())
	}
	if len(a.pl.Queue()) != 1 {
		t.Errorf("queue grew to %d songs", len(a.pl.Queue()))
	}

	// Turning AutoPlay off clears the candidate section immediately while
	// leaving the playing song untouched.
	if err := tt.Click("AutoPlay"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if tt.HasText("相似曲一") || len(a.pl.AutoplayQueue()) != 0 {
		t.Errorf("candidates stayed after turning AutoPlay off: %q", autoplayNames(a))
	}
	if len(a.pl.Queue()) != 1 || a.pl.Current().ID != "1" {
		t.Errorf("queue changed after off: %d songs", len(a.pl.Queue()))
	}
}

// AutoPlay candidates in Up Next can be removed from the context menu,
// reordered within AutoPlay, dragged up into Up Next (surviving AutoPlay
// being switched off), and clicked to play immediately.
func TestAutoPlayCandidatesInteractive(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).autoplay = func(ids []string) ([]music.Track, error) {
		return []music.Track{
			song("a1", "推荐01"),
			song("a2", "推荐02"),
			song("a3", "推荐03"),
			song("a4", "推荐04"),
		}, nil
	}
	a.pl.Cue([]music.Track{song("1", "歌00"), song("2", "歌01")})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()

	if err := tt.Click("AutoPlay"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(a.pl.AutoplayQueue()) == 4 })
	tt.Frame()
	tt.Frame()

	// Remove a candidate via its context menu.
	if err := tt.RightClick("推荐02"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Remove from Up Next"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if got := autoplayNames(a); got != "推荐01 推荐03 推荐04" {
		t.Fatalf("after remove, autoplay = %q", got)
	}

	// Reorder within AutoPlay by dragging 推荐04 above 推荐01.
	queueDrag(tt, "推荐04", "推荐01", false)
	if got := autoplayNames(a); got != "推荐04 推荐01 推荐03" {
		t.Fatalf("after autoplay drag, autoplay = %q", got)
	}

	// Drag 推荐01 up above 歌01 to promote it into Up Next.
	queueDrag(tt, "推荐01", "歌01", false)
	if got := queueNames(a); got != "歌00 推荐01 歌01" {
		t.Fatalf("after promote drag, queue = %q", got)
	}
	if got := autoplayNames(a); got != "推荐04 推荐03" {
		t.Fatalf("after promote drag, autoplay = %q", got)
	}

	// Click 推荐03 to play it immediately.
	if err := tt.Click("推荐03"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Current().Name != "推荐03" {
		t.Fatalf("clicked 推荐03, playing %q", a.pl.Current().Name)
	}
	if got := queueNames(a); got != "歌00 推荐01 歌01 推荐03" {
		t.Errorf("after clicking candidate, queue = %q", got)
	}

	// Turning AutoPlay off keeps both promoted tracks in the queue.
	if err := tt.Click("AutoPlay"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := queueNames(a); got != "歌00 推荐01 歌01 推荐03" {
		t.Errorf("after off, queue = %q", got)
	}
	if len(a.pl.AutoplayQueue()) != 0 {
		t.Errorf("after off, autoplay = %q", autoplayNames(a))
	}
}
