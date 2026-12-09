package player

import (
	"strings"
	"testing"

	"ringo/internal/music"
)

func apIDs(p *Player) string {
	var out []string
	for _, tr := range p.AutoplayQueue() {
		out = append(out, tr.ID)
	}
	return strings.Join(out, " ")
}

// Turning AutoPlay on fills its separate candidate list at once regardless of
// queue length; turning it off clears the list and drops stale answers without
// touching the queue, and cycling repeat hides and restores it cleanly.
func TestAutoplaySyncAndRepeat(t *testing.T) {
	p := &Player{at: -1, post: func(func()) {}}
	on := false
	p.Autoplay = func() bool { return on }
	var pending []func([]music.Track)
	p.More = func(got func([]music.Track)) bool {
		if !on {
			return false
		}
		pending = append(pending, got)
		return true
	}
	p.Cue(tracksOf("1", "2", "3", "4", "5"))

	// Turning AutoPlay on asks right away even with four songs still queued.
	on = true
	p.SyncAutoplay()
	if len(pending) != 1 || !p.AutoplayLoading() {
		t.Fatalf("asked %d times, loading %v", len(pending), p.AutoplayLoading())
	}

	// Turning it off before the answer arrives drops the stale batch.
	on = false
	p.SyncAutoplay()
	pending[0](tracksOf("stale"))
	if len(p.AutoplayQueue()) != 0 || p.AutoplayLoading() {
		t.Fatalf("off, autoplay has %q, loading %v", apIDs(p), p.AutoplayLoading())
	}

	// Back on, candidates arrive apart from the queue.
	on = true
	p.SyncAutoplay()
	if len(pending) != 2 {
		t.Fatalf("asked %d times", len(pending))
	}
	pending[1](tracksOf("2", "a1", "a2", "a3"))
	if got := strings.Join(ids(p), " "); got != "1 2 3 4 5" {
		t.Errorf("queue changed to %s", got)
	}
	if got := apIDs(p); got != "a1 a2 a3" {
		t.Errorf("autoplay = %q, want a1 a2 a3", got)
	}

	// Repeat hides AutoPlay; returning to RepeatOff restores it at once.
	p.CycleRepeat()
	if p.Repeat() != RepeatAll || len(p.AutoplayQueue()) != 0 {
		t.Errorf("under RepeatAll, autoplay = %q", apIDs(p))
	}
	p.CycleRepeat()
	if p.Repeat() != RepeatOne || len(p.AutoplayQueue()) != 0 {
		t.Errorf("under RepeatOne, autoplay = %q", apIDs(p))
	}
	p.CycleRepeat()
	if p.Repeat() != RepeatOff || apIDs(p) != "a1 a2 a3" {
		t.Errorf("back at RepeatOff, autoplay = %q", apIDs(p))
	}
}

// AutoPlay candidates can be played, removed, reordered within AutoPlay, or
// promoted into Up Next (where they stay even after AutoPlay is turned off).
func TestAutoplayQueueOperations(t *testing.T) {
	p := &Player{at: -1, post: func(func()) {}}
	on := true
	p.Autoplay = func() bool { return on }
	asked := 0
	p.More = func(got func([]music.Track)) bool {
		asked++
		if asked == 1 {
			got(tracksOf("a1", "a2", "a3", "a4"))
		} else {
			got(tracksOf("a5", "a6"))
		}
		return true
	}
	p.Cue(tracksOf("1", "2"))
	p.SyncAutoplay()
	if got := apIDs(p); got != "a1 a2 a3 a4" {
		t.Fatalf("autoplay = %q", got)
	}

	// Reorder within AutoPlay.
	if !p.MoveAutoplay(2, 0) || apIDs(p) != "a3 a1 a2 a4" {
		t.Fatalf("after MoveAutoplay(2,0), autoplay = %q", apIDs(p))
	}

	// Promote a1 into the queue right after track 1; reject promoting before current.
	if p.PromoteAutoplay(1, 0) {
		t.Fatal("promoted onto the playing track")
	}
	if !p.PromoteAutoplay(1, 1) {
		t.Fatal("didn't promote a1")
	}
	if got := strings.Join(ids(p), " "); got != "1 a1 2" {
		t.Errorf("queue = %q, want 1 a1 2", got)
	}
	if got := apIDs(p); got != "a3 a2 a4" {
		t.Errorf("autoplay = %q, want a3 a2 a4", got)
	}

	// Removing a candidate drops count below low water and tops up from More.
	if !p.RemoveAutoplay(0) {
		t.Fatal("didn't remove a3")
	}
	if got := apIDs(p); got != "a2 a4 a5 a6" || asked != 2 {
		t.Errorf("after RemoveAutoplay, autoplay = %q (asked %d)", got, asked)
	}

	// Clicking an AutoPlay candidate promotes it onto the end of the queue and plays it.
	if !p.PlayAutoplay(1) {
		t.Fatal("didn't play a4")
	}
	if p.Current().ID != "a4" || strings.Join(ids(p), " ") != "1 a1 2 a4" {
		t.Errorf("current = %s, queue = %q", p.Current().ID, strings.Join(ids(p), " "))
	}
	if got := apIDs(p); got != "a5 a6" {
		t.Errorf("remaining autoplay = %q, want a5 a6", got)
	}

	// Turning AutoPlay off drops remaining candidates but keeps promoted tracks.
	on = false
	p.SyncAutoplay()
	if got := strings.Join(ids(p), " "); got != "1 a1 2 a4" {
		t.Errorf("after off, queue = %q", got)
	}
	if len(p.AutoplayQueue()) != 0 {
		t.Errorf("after off, autoplay = %q", apIDs(p))
	}
}

// At the end of the queue with AutoPlay on, the first AutoPlay candidate is
// prefetched ahead and dropped if AutoPlay is turned off; Session keeps and
// restores AutoPlay candidates.
func TestAutoplayAheadAndSession(t *testing.T) {
	p, ch, src, q := servedQueue(t, "a")
	on := false
	p.Autoplay = func() bool { return on }
	p.More = func(got func([]music.Track)) bool {
		if !on {
			return false
		}
		got(tracksOf("b", "c", "d"))
		return true
	}
	p.PlayQueue(q, 0, music.Origin{})
	settle(t, ch, p)
	if p.engine().AheadKey() != "" {
		t.Fatalf("with AutoPlay off, ahead is %q", p.engine().AheadKey())
	}

	on = true
	p.SyncAutoplay()
	eventually(t, "first AutoPlay track wasn't prefetched", func() bool { return src.count(src.fetched, "/b") == 1 })
	if aheadID(p.engine().AheadKey()) != "b" {
		t.Fatalf("ahead is %q, want b", p.engine().AheadKey())
	}

	s, ok := p.Session()
	if !ok || len(s.Autoplay) != 3 || s.Autoplay[0].ID != "b" {
		t.Fatalf("session autoplay = %+v", s.Autoplay)
	}

	// Turning AutoPlay off drops the prefetched candidate.
	on = false
	p.SyncAutoplay()
	if p.engine().AheadKey() != "" {
		t.Errorf("after off, still has %q ahead", aheadID(p.engine().AheadKey()))
	}

	// Restoring the saved session restores its AutoPlay candidates without re-asking.
	p2 := New(func(fn func()) { ch <- fn })
	p2.Source = src
	on2 := true
	p2.Autoplay = func() bool { return on2 }
	asked2 := 0
	p2.More = func(got func([]music.Track)) bool { asked2++; return true }
	p2.Restore(s)
	settle(t, ch, p2)
	if apIDs(p2) != "b c d" || asked2 != 0 {
		t.Errorf("restored autoplay = %q (asked %d)", apIDs(p2), asked2)
	}
}
