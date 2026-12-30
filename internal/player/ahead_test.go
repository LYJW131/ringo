package player

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SyngUp/amcore-hiro-go/playback"
	engine "github.com/SyngUp/amcore-hiro-go/player"
	"github.com/SyngUp/amcore-hiro-go/player/audio"
	"github.com/SyngUp/amcore-hiro-go/schedule"
	"ringo/internal/music"
)

// served answers each track as a song of its own address on a server, as a
// plugin does, counting what its source and the server are asked.
type served struct {
	nothing
	url string

	mu      sync.Mutex
	asked   map[string]int // streams, by track
	fetched map[string]int // requests, by path
}

func (s *served) Stream(id, _ string) (*music.Stream, error) {
	s.mu.Lock()
	s.asked[id]++
	s.mu.Unlock()
	return &music.Stream{URL: s.url + "/" + id, Type: "m4a"}, nil
}

func (s *served) count(of map[string]int, key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return of[key]
}

func servedQueue(t *testing.T, ids ...string) (*Player, chan func(), *served, []music.Track) {
	t.Helper()
	b, err := os.ReadFile("testdata/seek-aac-frag.m4a")
	if err != nil {
		t.Fatal(err)
	}
	src := &served{asked: map[string]int{}, fetched: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		src.mu.Lock()
		src.fetched[r.URL.Path]++
		src.mu.Unlock()
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	src.url = srv.URL
	ch := make(chan func(), 64)
	p := New(func(fn func()) { ch <- fn })
	p.SetVolume(0)
	p.Source = src
	t.Cleanup(p.stop)
	var q []music.Track
	for _, id := range ids {
		q = append(q, music.Track{ID: id})
	}
	return p, ch, src, q
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

// The next song is asked for once the current one plays, and comes in
// meanwhile: it then plays from that, its source asked for it once and its
// address fetched once, as a plugin's may answer only one request.
func TestNextSongComesInAhead(t *testing.T) {
	p, ch, src, q := servedQueue(t, "a", "b")
	p.PlayQueue(q, 0, music.Origin{})
	settle(t, ch, p)
	eventually(t, "the next song didn't come in ahead", func() bool { return src.count(src.fetched, "/b") == 1 })
	p.Next()
	settle(t, ch, p)
	if p.Current().ID != "b" || p.Err() != "" || !p.Playing() {
		t.Fatalf("on %s, playing %v, err %q", p.Current().ID, p.Playing(), p.Err())
	}
	if asked, fetched := src.count(src.asked, "b"), src.count(src.fetched, "/b"); asked != 1 || fetched != 1 {
		t.Errorf("b asked for %d times, fetched %d", asked, fetched)
	}
}

// What was asked for ahead goes once it isn't next: the last song has nothing
// after it, and the first again only with the queue repeating.
func TestAheadFollowsWhatsNext(t *testing.T) {
	p, ch, src, q := servedQueue(t, "a", "b", "c")
	p.PlayQueue(q, 0, music.Origin{})
	settle(t, ch, p)
	p.Jump(2)
	settle(t, ch, p)
	if p.engine().AheadKey() != "" {
		t.Errorf("still has %s ahead, after the last song", aheadID(p.engine().AheadKey()))
	}
	p.CycleRepeat() // to RepeatAll
	p.Jump(1)
	settle(t, ch, p)
	p.Jump(2)
	settle(t, ch, p)
	if p.engine().AheadKey() == "" || aheadID(p.engine().AheadKey()) != "a" {
		t.Errorf("repeating, has %+q ahead", p.engine().AheadKey())
	}
	// Once as it was picked, and once ahead of its turn after b, which played.
	if src.count(src.asked, "c") != 2 {
		t.Errorf("c was asked for %d times", src.count(src.asked, "c"))
	}
}

// The engine's handoff moves the queue once and reports each song at its own position.
func TestScheduledHandoffCommitsQueueOnce(t *testing.T) {
	for _, ap := range []bool{false, true} {
		ch := make(chan func(), 16)
		p := New(func(fn func()) { ch <- fn })
		defer p.engine().Close()
		p.Source = nothing{}
		p.SetVolume(0)
		a, b := music.Track{ID: "a"}, music.Track{ID: "b"}
		p.queue, p.order, p.at = []music.Track{a, b}, []int{0, 1}, 0
		if ap {
			p.queue, p.order, p.autoplay = p.queue[:1], p.order[:1], []music.Track{b}
			p.More = func(func([]music.Track)) bool { return false }
		}
		p.track, p.quality, p.playing, p.crossfade = &a, "high", true, time.Millisecond
		var events []music.PlayEvent
		p.Heard = func(ev music.PlayEvent) { events = append(events, ev) }
		h := &engine.TrackHandle{TrackID: a.ID, Player: audio.NewSound(48000, 2, make([]float32, 960)).NewPlayer()}
		act, err := p.engine().Activate(h, engine.ActivationRequest{Paused: true})
		if err != nil {
			t.Fatal(err)
		}
		p.activation, p.out = act.Token, h.Player
		p.started(music.Started, 0)
		next := &engine.TrackHandle{TrackID: b.ID, Player: audio.NewSound(48000, 2, make([]float32, 48000*4)).NewPlayer()}
		key := aheadKey(b.ID, "high", "")
		if err := <-p.engine().Prefetch(t.Context(), key, func(context.Context) (*engine.TrackHandle, error) { return next, nil }); err != nil {
			t.Fatal(err)
		}
		p.getAhead(p.quality)
		if _, err := p.engine().Resume(); err != nil {
			t.Fatal(err)
		}
		// The mixer has moved on, but the UI still shows a. Releasing a
		// drag now must neither seek b nor report a seek against a.
		eventually(t, "no engine handoff", func() bool { return p.engine().State().Token != act.Token })
		p.Seek(time.Second)
		if p.Position() >= time.Second || len(events) != 1 {
			t.Fatalf("stale drag moved the successor or reported a seek: %v, %v", p.Position(), events)
		}
		deadline := time.After(3 * time.Second)
		for p.at == 0 {
			select {
			case fn := <-ch:
				fn()
			case <-deadline:
				t.Fatal("no next track")
			}
		}
		p.transitioned(engine.TransitionEvent{Previous: engine.EndedEvent{Token: act.Token, TrackID: "a"}, Key: key, TrackID: "b", Token: p.activation})
		if p.Current().ID != "b" || p.out != next.Player || p.activation != act.Token+1 || p.at != 1 || len(p.queue) != 2 || len(p.autoplay) != 0 {
			t.Fatalf("current=%s at=%d queued=%v auto=%v", p.Current().ID, p.at, p.queue, p.autoplay)
		}
		if len(events) != 3 || events[1].Track.ID != "a" || events[1].Action != music.Stopped || events[1].Why != music.StopEnded || events[1].Position != 10*time.Millisecond || events[2].Track.ID != "b" || events[2].Action != music.Started || events[2].Position > p.Position() {
			for i, ev := range events {
				t.Logf("event %d: track=%s action=%v position=%s reason=%v", i, ev.Track.ID, ev.Action, ev.Position, ev.Why)
			}
			t.Fatal("unexpected handoff telemetry")
		}
		p.stop()
	}
}

type scopedSource struct {
	*served
	scope string
}

func (s *scopedSource) PlaybackCacheScope(string) string { return s.scope }
func (s *scopedSource) Stream(id, q string) (*music.Stream, error) {
	st, err := s.served.Stream(id, q)
	st.CacheScope = s.scope
	st.Quality = q
	return st, err
}

// Preloading a kept song avoids a second URL and switching accounts never reuses the first account's audio.
func TestScopedAheadCache(t *testing.T) {
	p, _, src, q := servedQueue(t, "a", "b")
	p.Cache = NewCache(t.TempDir(), 4<<20)
	p.engine().SetCache(p.Cache)
	p.queue, p.order, p.at, p.track = q, []int{0, 1}, 0, &q[0]
	for i, scope := range []string{"one", "one", "two"} {
		p.Source = &scopedSource{src, scope}
		p.getAhead("high")
		h := p.engine().ClaimAhead(t.Context(), aheadKey("b", "high", scope))
		if h == nil {
			t.Fatal("missing prepared song")
		}
		eventually(t, "not cached", func() bool { return p.Cache.Has(playback.ScopedID(scope, "b"), "high") })
		h.Close()
		if want := []int{1, 1, 2}[i]; src.count(src.asked, "b") != want || src.count(src.fetched, "/b") != want {
			t.Fatalf("round %d had %d resolutions and %d fetches", i, src.count(src.asked, "b"), src.count(src.fetched, "/b"))
		}
	}
}

type losslessFallbackSource struct {
	*served
	scope string
}

func (s *losslessFallbackSource) PlaybackCacheScope(string) string { return s.scope }
func (s *losslessFallbackSource) PlaybackOwner() string            { return s.scope }
func (s *losslessFallbackSource) Stream(id, q string) (*music.Stream, error) {
	st, err := s.served.Stream(id, q)
	if err != nil {
		return nil, err
	}
	st.CacheScope = s.scope
	st.RequestedQuality = q
	st.Quality = "lossless"
	if q == "hires" {
		st.FallbackReason = playback.FallbackUnavailable
	}
	return st, nil
}

// Replaying a 44.1/48 kHz track when Hi-Res Lossless is preferred must reuse
// the cached lossless file without re-resolving or re-downloading it.
func TestHiResReusesCachedLosslessWhenNoHiRes(t *testing.T) {
	p, _, src, q := servedQueue(t, "a", "b")
	p.Cache = NewCache(t.TempDir(), 4<<20)
	p.engine().SetCache(p.Cache)
	p.queue, p.order, p.at, p.track = q, []int{0, 1}, 0, &q[0]
	p.Source = &losslessFallbackSource{src, "acct-1"}

	for round := range 2 {
		h, err := prepare(t.Context(), p.engine(), p.Source, q[1], "hires", "b-"+strconv.Itoa(round), "acct-1", false)
		if err != nil {
			t.Fatalf("round %d prepare: %v", round, err)
		}
		eventually(t, "not cached", func() bool { return p.Cache.Has(playback.ScopedID("acct-1", "b"), "hires") })
		h.Close()
		if src.count(src.asked, "b") != 1 || src.count(src.fetched, "/b") != 1 {
			t.Fatalf("round %d re-resolved (%d) or re-downloaded (%d) a cached non-Hi-Res track",
				round, src.count(src.asked, "b"), src.count(src.fetched, "/b"))
		}
	}
}

func (s *scopedSource) PlaybackOwner() string { return s.scope }

// Switching listeners stops even fully decoded audio and asks again only on explicit resume.
func TestSwitchListenerDoesNotPlayFromPreviousCache(t *testing.T) {
	p, ch, src, q := servedQueue(t, "a", "b")
	p.Cache = NewCache(t.TempDir(), 4<<20)
	p.Source = &scopedSource{src, "first"}
	p.PlayQueue(q, 0, music.Origin{})
	settle(t, ch, p)
	cached := func(owner string) bool {
		return p.Cache.Has(playback.ScopedID(owner, "a"), "high") && p.Cache.Has(playback.ScopedID(owner, "b"), "high")
	}
	eventually(t, "first listener never cached both songs", func() bool { return cached("first") })
	if p.CheckAccount() {
		t.Fatal("unrelated change stopped playback")
	}
	p.Source = &scopedSource{src, "second"}
	if !p.CheckAccount() || p.Ready() || p.Playing() || p.engine().AheadKey() != "" || p.Current().ID != "a" {
		t.Fatal("old audio survived or lost the queue")
	}
	p.TogglePlay()
	settle(t, ch, p)
	if !p.Playing() || src.count(src.asked, "a") != 2 || p.Current().ID != "a" {
		t.Fatal("did not resolve for the next listener")
	}
	eventually(t, "new listener did not get their own files", func() bool { return cached("second") })
	p.Close()
}

// A preference change replaces the prepared song without restarting the current one.
func TestQualityChangeReplacesScheduledSong(t *testing.T) {
	p, ch, src, q := servedQueue(t, "a", "b")
	defer p.Close()
	qual := "high"
	p.Quality = func() string { return qual }
	p.PlayQueue(q, 0, music.Origin{})
	settle(t, ch, p)
	eventually(t, "no initial prefetch", func() bool { return src.count(src.fetched, "/b") == 1 })
	old := p.activation
	qual = "lossless"
	p.QualityChanged()
	eventually(t, "did not ask for the new quality", func() bool { return src.count(src.fetched, "/b") == 2 })
	if p.activation != old || p.engine().AheadKey() != aheadKey("b", qual, "") {
		t.Fatal("wrong activation after preference change")
	}
	p.Next()
	settle(t, ch, p)
	if !p.Playing() || p.Current().ID != "b" || src.count(src.asked, "b") != 2 {
		t.Fatal("did not use the new prefetch")
	}
}

// A live station keeps its own quality and cache scope when a song setting changes.
func TestLiveQualityIndependentOfSongs(t *testing.T) {
	p := &Player{track: &music.Track{ID: "ra.978194965"}, Quality: func() string { return "hires" }}
	if got := p.selectedQuality(); got != "live" {
		t.Fatal(got)
	}
	p.QualityChanged()
	if p.quality != "live" {
		t.Fatal(p.quality)
	}
	p.track = &music.Track{ID: "42"}
	if got := p.selectedQuality(); got != "hires" {
		t.Fatal(got)
	}
}

// A broken current stream must stay selected until Play retries it at the saved position.
func TestInterruptedQueueRetriesTheSameSong(t *testing.T) {
	b, err := os.ReadFile("testdata/seek-aac-frag.m4a")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := bytes.Cut(b, []byte("moof"))
	nextFragment := bytes.Index(rest, []byte("moof"))
	if !ok || nextFragment < 4 {
		t.Fatal("fixture needs two fragments")
	}
	cut := len(b) - len(rest) + nextFragment - 4
	var retry atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a" && !retry.Load() {
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			_, _ = w.Write(b[:cut])
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	ch := make(chan func(), 64)
	p := New(func(fn func()) { ch <- fn })
	defer p.Close()
	p.SetVolume(0)
	p.Source = &served{url: srv.URL, asked: map[string]int{}, fetched: map[string]int{}}
	var stops []music.PlayEvent
	p.Heard = func(ev music.PlayEvent) {
		if ev.Action == music.Stopped {
			stops = append(stops, ev)
		}
	}
	p.PlayQueue([]music.Track{{ID: "a"}, {ID: "b"}}, 0, music.Origin{})
	settle(t, ch, p)
	old := p.activation
	deadline := time.After(5 * time.Second)
	for p.Err() == "" {
		select {
		case fn := <-ch:
			fn()
		case <-deadline:
			t.Fatal("no interruption reported")
		}
	}
	pos := p.Position()
	if p.Playing() || p.Current().ID != "a" || pos <= 0 || len(stops) != 1 || stops[0].Why != music.StopOther {
		t.Fatalf("interruption %q position %v playing %v stops %+v", p.Current().ID, pos, p.Playing(), stops)
	}
	retry.Store(true)
	p.TogglePlay()
	settle(t, ch, p)
	p.interrupted(engine.ErrorEvent{Token: old, TrackID: "a"})
	if !p.Playing() || p.Current().ID != "a" || p.Position() < pos || p.Err() != "" || p.activation == old {
		t.Fatalf("retry %q position %v playing %v error %q", p.Current().ID, p.Position(), p.Playing(), p.Err())
	}
}

type aheadAwareSource struct {
	*served
	aheadCalls atomic.Int32
	fgCalls    atomic.Int32
}

func (s *aheadAwareSource) StreamContext(_ context.Context, id, q string) (*music.Stream, error) {
	s.fgCalls.Add(1)
	return s.served.Stream(id, q)
}

func (s *aheadAwareSource) StreamAheadContext(_ context.Context, id, q string) (*music.Stream, error) {
	s.aheadCalls.Add(1)
	return s.served.Stream(id, q)
}

// Speculative preparation uses StreamAheadContext with retries disabled while
// trackRequest preserves BitRate in Format for SignalPath reporting.
func TestAheadPrepareUsesStreamAheadContextAndBitRateFormat(t *testing.T) {
	refresh := func(context.Context) (*playback.Stream, error) { return nil, nil }
	st := &music.Stream{
		URL:        "http://127.0.0.1/s/song/1",
		Type:       "m4a",
		Codec:      "aac",
		SampleRate: 44100,
		BitRate:    256000,
		Refresh:    refresh,
	}
	fgReq := trackRequest(music.Track{ID: "1"}, "high", st, "k1", "scope", false)
	if fgReq.Format.BitRate != 256000 {
		t.Fatalf("foreground Format.BitRate = %d, want 256000", fgReq.Format.BitRate)
	}
	if fgReq.Recovery.Retries != 0 || fgReq.Recovery.Refresh == nil {
		t.Fatalf("foreground Recovery = %+v, want default retries with Refresh", fgReq.Recovery)
	}
	aheadReq := trackRequest(music.Track{ID: "1"}, "high", st, "k2", "scope", true)
	if aheadReq.Format.BitRate != 256000 {
		t.Fatalf("ahead Format.BitRate = %d, want 256000", aheadReq.Format.BitRate)
	}
	if aheadReq.Recovery.Retries != -1 || aheadReq.Recovery.Refresh != nil {
		t.Fatalf("ahead Recovery = %+v, want Retries=-1 and Refresh=nil", aheadReq.Recovery)
	}

	p, _, baseSrc, q := servedQueue(t, "a", "b")
	src := &aheadAwareSource{served: baseSrc}
	h, err := prepare(t.Context(), p.engine(), src, q[1], "high", "ahead-b", "", true)
	if err != nil {
		t.Fatalf("prepare(ahead=true): %v", err)
	}
	h.Close()
	if src.aheadCalls.Load() != 1 || src.fgCalls.Load() != 0 {
		t.Fatalf("ahead prepare calls: ahead=%d fg=%d, want 1 and 0", src.aheadCalls.Load(), src.fgCalls.Load())
	}
}

type observeAheadTransport struct {
	t     *testing.T
	calls atomic.Int32
}

func (o *observeAheadTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	o.calls.Add(1)
	p, hp := schedule.PriorityFromContext(r.Context())
	n, hn := schedule.MaxRetriesFromContext(r.Context())
	if !hp || !hn || p != schedule.BackgroundPriority || n != 0 {
		o.t.Errorf("ahead media GET context: priority=(%v,%t) maxRetries=(%d,%t), want (BackgroundPriority,true) and (0,true)", p, hp, n, hn)
	}
	return http.DefaultTransport.RoundTrip(r)
}

// Engine.Prefetch + prepare(ahead=true) must keep BackgroundPriority and
// MaxRetries(0) on the actual media HTTP GET performed by OpenTrack.
func TestAheadPreparePropagatesPrefetchContextToMediaGET(t *testing.T) {
	p, _, baseSrc, q := servedQueue(t, "a", "b")
	obs := &observeAheadTransport{t: t}
	p.SetHTTPClient(&http.Client{Transport: obs})
	src := &aheadAwareSource{served: baseSrc}
	eng := p.engine()
	defer eng.Close()

	done := eng.Prefetch(context.Background(), "ahead-media", func(ctx context.Context) (*engine.TrackHandle, error) {
		return prepare(ctx, eng, src, q[1], "high", "ahead-media", "", true)
	})
	if err := <-done; err != nil {
		t.Fatalf("Prefetch: %v", err)
	}
	if obs.calls.Load() == 0 {
		t.Fatal("observed zero media GET requests during prefetch")
	}
}
