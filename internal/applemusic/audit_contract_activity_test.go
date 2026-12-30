package applemusic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/amhelper"
	amplayback "github.com/SyngUp/amcore-hiro-go/playback"
	"github.com/SyngUp/amcore-hiro-go/schedule"

	"ringo/internal/music"
)

// StreamAheadContext marks speculative resolution with Ahead, BackgroundPriority,
// and zero extra retries without mutating wantedQuality, triggering browse-ahead
// prefetch, or attaching a foreground refresh callback.
func TestStreamAheadContextContractAndNoQualityMutation(t *testing.T) {
	type prepCall struct {
		id         string
		ahead      string
		priority   int64
		hasPrio    bool
		maxRetries int
		hasRetries bool
	}
	var (
		mu    sync.Mutex
		calls []prepCall
	)
	ts := newTestSource(t, func(r *http.Request) *http.Response {
		if r.URL.Hostname() == "127.0.0.1" && strings.Contains(r.URL.Path, "/prepare/") {
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			prio, hasPrio := schedule.PriorityFromContext(r.Context())
			maxR, hasR := schedule.MaxRetriesFromContext(r.Context())
			mu.Lock()
			calls = append(calls, prepCall{
				id:         id,
				ahead:      r.URL.Query().Get("ahead"),
				priority:   prio,
				hasPrio:    hasPrio,
				maxRetries: maxR,
				hasRetries: hasR,
			})
			mu.Unlock()
			return answer(200, map[string]any{"sampleRate": 44100, "bitDepth": 16, "bandwidth": 256000})
		}
		return answer(404, "{}")
	})
	ts.migrate()
	ts.storage.set(accountsKey, []accountEntry{{ID: "native", Method: SignInMethodBuiltin, AppleID: "alice@example.com"}})
	ts.storage.set(currentKey, accountPrefix+"native")
	ts.storage.set(userTokenKey, "token")
	ts.storage.set(storefrontKey, "us")
	ts.storage.set(qualityKey, "lossless")

	ts.listed(tracksOf([]string{"5001", "5002"}), nil)
	ts.noteAudioMaster("5001", []string{"lossless"}, "https://aod.itunes.apple.com/5001.m3u8")
	ts.noteAudioMaster("5002", []string{"lossless"}, "https://aod.itunes.apple.com/5002.m3u8")

	st, err := ts.StreamAheadContext(t.Context(), "5001", "high")
	if err != nil {
		t.Fatalf("StreamAheadContext(5001, high): %v", err)
	}
	if st == nil {
		t.Fatal("StreamAheadContext returned nil stream")
	}
	if st.Refresh != nil {
		t.Fatal("StreamAheadContext attached a foreground Refresh callback")
	}
	if got := ts.wantedQuality(); got != "lossless" {
		t.Fatalf("wantedQuality() mutated to %q, want lossless", got)
	}
	if got := ts.storage.getString(qualityKey); got != "lossless" {
		t.Fatalf("storage qualityKey mutated to %q, want lossless", got)
	}

	ts.clk.settle(t)

	mu.Lock()
	gotCalls := append([]prepCall(nil), calls...)
	mu.Unlock()
	if len(gotCalls) != 1 {
		t.Fatalf("prepare calls = %+v, want exactly one call for 5001", gotCalls)
	}
	c := gotCalls[0]
	if c.id != "5001" || c.ahead != "1" {
		t.Fatalf("prepare call = %+v, want id=5001 ahead=1", c)
	}
	if !c.hasPrio || c.priority != schedule.BackgroundPriority {
		t.Fatalf("prepare priority = (%d, %v), want (%d, true)", c.priority, c.hasPrio, schedule.BackgroundPriority)
	}
	if !c.hasRetries || c.maxRetries != 0 {
		t.Fatalf("prepare maxRetries = (%d, %v), want (0, true)", c.maxRetries, c.hasRetries)
	}

	// Foreground StreamContext keeps Refresh and persists the chosen quality.
	fg, err := ts.StreamContext(t.Context(), "5001", "high")
	if err != nil {
		t.Fatalf("StreamContext(5001, high): %v", err)
	}
	if fg == nil || fg.Refresh == nil {
		t.Fatal("foreground StreamContext did not attach Refresh callback")
	}
	if got := ts.wantedQuality(); got != "high" || ts.storage.getString(qualityKey) != "high" {
		t.Fatalf("foreground StreamContext did not persist wantedQuality: mem=%q disk=%q", got, ts.storage.getString(qualityKey))
	}
	ts.clk.settle(t)
}

// resetPlaybackResolver cancels a rate-limit-sleeping pump worker immediately,
// drops Account A's queued tracks so they never warm after switching to Account B,
// and lets Account B warm its own tracks without inheriting Account A's pace history.
func TestResetPlaybackResolverCancelsSleepingPumpAndIsolatesAccounts(t *testing.T) {
	type warmSeen struct {
		id         string
		ahead      string
		priority   int64
		hasPrio    bool
		maxRetries int
		hasRetries bool
	}
	var (
		mu   sync.Mutex
		seen []warmSeen
	)
	ts := newTestSource(t, func(r *http.Request) *http.Response {
		if r.URL.Hostname() == "127.0.0.1" && strings.Contains(r.URL.Path, "/prepare/") {
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			prio, hasPrio := schedule.PriorityFromContext(r.Context())
			maxR, hasR := schedule.MaxRetriesFromContext(r.Context())
			mu.Lock()
			seen = append(seen, warmSeen{
				id:         id,
				ahead:      r.URL.Query().Get("ahead"),
				priority:   prio,
				hasPrio:    hasPrio,
				maxRetries: maxR,
				hasRetries: hasR,
			})
			mu.Unlock()
			return answer(200, map[string]any{"sampleRate": 44100, "bitDepth": 16, "bandwidth": 1000000})
		}
		return answer(404, "{}")
	})
	ts.migrate()
	ts.storage.set(accountsKey, []accountEntry{
		{ID: "acct-a", Method: SignInMethodBuiltin, AppleID: "a@example.com", Storefront: "us"},
		{ID: "acct-b", Method: SignInMethodBuiltin, AppleID: "b@example.com", Storefront: "jp"},
	})
	ts.storage.set(currentKey, accountPrefix+"acct-a")
	ts.storage.set(userTokenKey, "token-a")
	ts.storage.set(storefrontKey, "us")
	ts.storage.set(qualityKey, "lossless")

	for _, id := range []string{"7001", "7002", "7003"} {
		ts.noteAudioMaster(id, []string{"lossless"}, "https://aod.itunes.apple.com/"+id+".m3u8")
	}

	// Saturate the per-minute pace window so pump enters its 1-minute sleep on 7001.
	ts.pfMu.Lock()
	ts.startedAt = make([]time.Time, perMinute)
	for i := range ts.startedAt {
		ts.startedAt[i] = ts.clk.Now()
	}
	ts.pfMu.Unlock()

	ts.enqueue([]string{"7001", "7002", "7003"})
	ts.clk.settle(t)

	mu.Lock()
	beforeSwitch := len(seen)
	mu.Unlock()
	if beforeSwitch != 0 {
		t.Fatalf("expected sleeping pump before switch, got %d prepares", beforeSwitch)
	}
	ts.pfMu.Lock()
	wasPumping := ts.pumping
	ts.pfMu.Unlock()
	if !wasPumping {
		t.Fatal("expected pump worker to be active and sleeping on rate limit")
	}

	// Switch to Account B and reset playback; sleeping pump must abort immediately
	// without advancing the clock and never warm Account A's queued tracks.
	ts.storage.set(currentKey, accountPrefix+"acct-b")
	ts.storage.set(userTokenKey, "token-b")
	ts.storage.set(storefrontKey, "jp")
	ts.resetPlaybackResolver()
	ts.clk.settle(t)

	ts.clk.advance(t, 2*time.Minute)
	ts.clk.settle(t)

	mu.Lock()
	afterSwitch := append([]warmSeen(nil), seen...)
	mu.Unlock()
	if len(afterSwitch) != 0 {
		t.Fatalf("Account A tracks warmed after account switch: %+v", afterSwitch)
	}

	// Account B can warm its own track immediately with prefetch priority and zero retries.
	ts.noteAudioMaster("8001", []string{"lossless"}, "https://aod.itunes.apple.com/8001.m3u8")
	ts.enqueue([]string{"8001"})
	ts.clk.settle(t)

	mu.Lock()
	finalSeen := append([]warmSeen(nil), seen...)
	mu.Unlock()
	if len(finalSeen) != 1 || finalSeen[0].id != "8001" || finalSeen[0].ahead != "1" {
		t.Fatalf("Account B warm = %+v, want single 8001 ahead=1", finalSeen)
	}
	if !finalSeen[0].hasPrio || finalSeen[0].priority != schedule.BackgroundPriority {
		t.Fatalf("Account B warm priority = (%d, %v), want BackgroundPriority", finalSeen[0].priority, finalSeen[0].hasPrio)
	}
	if !finalSeen[0].hasRetries || finalSeen[0].maxRetries != 0 {
		t.Fatalf("Account B warm maxRetries = (%d, %v), want (0, true)", finalSeen[0].maxRetries, finalSeen[0].hasRetries)
	}
}

// streamFailure runs nativeError before amplayback.Diagnose so locked or corrupt
// credentials surface as localized music.ErrAccountLocked rather than raw setup
// errors, while typed Diagnose codes and ErrorCategory fallbacks stay intact.
func TestStreamFailureAndNativeErrorGuards(t *testing.T) {
	if got := streamFailure(nil); got != nil {
		t.Fatalf("streamFailure(nil) = %v, want nil", got)
	}
	if got := streamFailure(context.Canceled); !errors.Is(got, context.Canceled) {
		t.Fatalf("streamFailure(Canceled) = %v", got)
	}
	if got := streamFailure(context.DeadlineExceeded); !errors.Is(got, context.DeadlineExceeded) {
		t.Fatalf("streamFailure(DeadlineExceeded) = %v", got)
	}
	if got := streamFailure(amplayback.ErrQualityUnavailable); !errors.Is(got, music.ErrUnavailable) {
		t.Fatalf("streamFailure(ErrQualityUnavailable) = %v, want ErrUnavailable", got)
	}

	lockedCases := []struct {
		name string
		err  error
	}{
		{"locked sentinel", amcore.ErrCredentialLocked},
		{"corrupt sentinel", amcore.ErrCredentialCorrupt},
		{"wrapped locked", fmt.Errorf("bind playback: %w", amcore.ErrCredentialLocked)},
		{"playback setup-wrapped locked", &amplayback.Error{Op: "fairplay", Code: amplayback.DiagSetup, Err: amcore.ErrCredentialLocked}},
		{"playback setup-wrapped corrupt", &amplayback.Error{Op: "fairplay", Code: amplayback.DiagSetup, Err: amcore.ErrCredentialCorrupt}},
	}
	for _, tc := range lockedCases {
		got := streamFailure(tc.err)
		if !errors.Is(got, music.ErrAccountLocked) {
			t.Errorf("%s: streamFailure = %v, want music.ErrAccountLocked", tc.name, got)
		}
		if errors.Is(got, music.ErrSetup) {
			t.Errorf("%s: streamFailure leaked music.ErrSetup", tc.name)
		}
		if reason := music.Reason(got); reason == "" || strings.Contains(reason, "amcore:") {
			t.Errorf("%s: unexpected reason %q", tc.name, reason)
		}
	}

	diagCases := []struct {
		name string
		err  error
		want error
	}{
		{"signIn", &amplayback.Error{Code: amplayback.DiagSignIn}, music.ErrSignIn},
		{"setup", &amplayback.Error{Code: amplayback.DiagSetup, Message: "missing config"}, music.ErrSetup},
		{"unavailable region", &amplayback.Error{Code: amplayback.DiagUnavailable, Region: true}, music.ErrUnavailable},
		{"unavailable generic", &amplayback.Error{Code: amplayback.DiagUnavailable}, music.ErrUnavailable},
		{"unsupported", &amplayback.Error{Code: amplayback.DiagUnsupported, Message: "codec"}, music.ErrUnsupported},
	}
	for _, tc := range diagCases {
		if got := streamFailure(tc.err); !errors.Is(got, tc.want) {
			t.Errorf("diag %s: streamFailure = %v, want %v", tc.name, got, tc.want)
		}
	}

	// Unlisted typed SDK errors fall back to amcore.ErrorCategory cleanly.
	for _, err := range []error{amcore.ErrUnauthorized, amcore.ErrTwoFactorRequired, amcore.ErrTwoFactorCodeRejected} {
		got := nativeError(err)
		if !errors.Is(got, music.ErrSignIn) {
			t.Errorf("nativeError(%v) = %v, want music.ErrSignIn", err, got)
		}
		if music.Reason(got) == "" {
			t.Errorf("nativeError(%v) returned empty reason", err)
		}
	}
	plain := errors.New("unrelated transient error")
	if got := nativeError(plain); got != plain {
		t.Fatalf("nativeError(plain) = %v, want original error", got)
	}
}

// Activity reporting refuses HTTP redirects so tokens never leak to another host,
// and resetReporter or listeningHistory opt-out cancels in-flight and queued posts.
func TestActivityDoesNotFollowRedirectAndCancelsOnReset(t *testing.T) {
	t.Run("no redirect follow", func(t *testing.T) {
		var activityHits, evilHits atomic.Int32
		ts := newTestSource(t, func(r *http.Request) *http.Response {
			switch r.URL.String() {
			case activityURL:
				activityHits.Add(1)
				res := answer(http.StatusFound, "")
				res.Header.Set("Location", "https://evil.example.test/steal")
				return res
			case "https://evil.example.test/steal":
				evilHits.Add(1)
				return answer(http.StatusOK, "{}")
			default:
				return answer(http.StatusNotFound, "")
			}
		})
		ts.storage.set(userTokenKey, "secret-token")
		ts.storage.set(storefrontKey, "jp")

		ts.Played(music.PlayEvent{
			Action: music.Started,
			Track:  music.Track{ID: "1440763351", Duration: 300000},
		})
		ts.Flush(5 * time.Second)

		if got := activityHits.Load(); got != 1 {
			t.Fatalf("activityHits = %d, want 1", got)
		}
		if got := evilHits.Load(); got != 0 {
			t.Fatalf("redirect target was contacted %d times (token leak risk)", got)
		}
	})

	for _, mode := range []string{"resetReporter", "optOutSetting"} {
		t.Run(mode, func(t *testing.T) {
			started := make(chan struct{})
			canceled := make(chan struct{})
			var startedOnce, canceledOnce sync.Once
			var posts atomic.Int32

			ts := newTestSource(t, func(r *http.Request) *http.Response {
				if r.URL.String() != activityURL {
					return answer(http.StatusNotFound, "")
				}
				posts.Add(1)
				startedOnce.Do(func() { close(started) })
				<-r.Context().Done()
				canceledOnce.Do(func() { close(canceled) })
				return nil
			})
			ts.storage.set(userTokenKey, "token")
			ts.storage.set(storefrontKey, "jp")

			song := music.Track{ID: "1440763351", Duration: 300000}
			ts.Played(music.PlayEvent{Action: music.Started, Track: song})
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("in-flight activity POST never started")
			}

			// Queue a second event while the first POST is still blocked.
			ts.Played(music.PlayEvent{Action: music.Stopped, Track: song, Position: 10 * time.Second, Why: music.StopPaused})

			if mode == "resetReporter" {
				ts.resetReporter()
			} else {
				if err := ts.SetSetting("listeningHistory", "off"); err != nil {
					t.Fatalf("SetSetting: %v", err)
				}
			}

			select {
			case <-canceled:
			case <-time.After(3 * time.Second):
				t.Fatalf("%s did not cancel in-flight activity POST", mode)
			}

			// Give the drain goroutine a moment to exit and verify the queued
			// second event was never sent.
			time.Sleep(30 * time.Millisecond)
			if got := posts.Load(); got != 1 {
				t.Fatalf("activity POST count = %d, want 1 (queued event should not send after %s)", got, mode)
			}
		})
	}
}

// musicStream copies Sound Check track and album gain directly from the SDK
// without requiring a local soundcheck.go helper.
func TestMusicStreamSoundCheckViaSDK(t *testing.T) {
	st := musicStream(&amplayback.Stream{
		URL:        "http://127.0.0.1/s/song/1",
		Type:       "m4a",
		Quality:    "lossless",
		BitRate:    1500000,
		SampleRate: 48000,
		BitDepth:   24,
		Loudness: &amhelper.Loudness{
			LKFS: -12.0,
			Peak: 0.9,
			Album: &amhelper.Loudness{
				LKFS: -14.0,
				Peak: 0.85,
			},
		},
	})
	if st == nil {
		t.Fatal("musicStream returned nil")
	}
	if st.Gain != -4.0 || st.Peak != 0.9 || st.AlbumGain != -2.0 || st.AlbumPeak != 0.85 {
		t.Fatalf("loudness = track(%.2f, %.2f) album(%.2f, %.2f)", st.Gain, st.Peak, st.AlbumGain, st.AlbumPeak)
	}

	albumOnly := musicStream(&amplayback.Stream{
		URL:     "http://127.0.0.1/s/song/2",
		Type:    "m4a",
		Quality: "lossless",
		Loudness: &amhelper.Loudness{
			Album: &amhelper.Loudness{LKFS: -14.0, Peak: 0.8},
		},
	})
	if albumOnly.Gain != 0 || albumOnly.Peak != 0 || albumOnly.AlbumGain != -2.0 || albumOnly.AlbumPeak != 0.8 {
		t.Fatalf("album-only loudness = track(%.2f, %.2f) album(%.2f, %.2f)", albumOnly.Gain, albumOnly.Peak, albumOnly.AlbumGain, albumOnly.AlbumPeak)
	}
}

// A delayed stationNext response from account A that arrives after switching to
// account B must not record hints, lists, or warm tracks under account B.
func TestDelayedStationNextDoesNotWarmUnderNewAccount(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	warm := make(chan string, 8)
	var ts *testSource
	ts = newTestSource(t, func(r *http.Request) *http.Response {
		if strings.Contains(r.URL.Path, "/next-tracks/") {
			close(entered)
			<-release
			return answer(http.StatusOK, `{"data":[{"id":"7001","type":"songs","attributes":{"name":"Before","audioTraits":["lossless"],"extendedAssetUrls":{"enhancedHls":"https://example.com/7001.m3u8"}}}]}`)
		}
		if strings.Contains(r.URL.Path, "/prepare/") {
			warm <- ts.current() + " " + r.URL.Path
			return answer(http.StatusOK, `{"sampleRate":44100,"bitDepth":16,"bandwidth":1000000}`)
		}
		return answer(http.StatusNotFound, "{}")
	})
	ts.migrate()
	seedBuiltinAccount(t, ts, "a", "a", "a@example.com", "us", "first")
	ts.storage.set(qualityKey, "lossless")

	done := make(chan error, 1)
	go func() {
		_, err := ts.stationNext("ra.100")
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("stationNext completed early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("stationNext never issued request")
	}

	b := accountEntry{ID: "b", Selector: "b", Method: SignInMethodBuiltin, Storefront: "jp", AppleID: "b@example.com"}
	ts.saveAccounts(append(ts.accountList(), b))
	if err := ts.usePreparedNativeAccount(b, &preparedNative{selector: "b", token: amcore.Token{MusicToken: "second"}}, who{storefront: "jp"}); err != nil {
		t.Fatal(err)
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("stationNext: %v", err)
	}
	ts.clk.settle(t)

	select {
	case w := <-warm:
		t.Fatalf("stale station track warmed under new account: %s", w)
	default:
	}
	ts.pfMu.Lock()
	_, inLists := ts.lists.get("7001")
	ts.pfMu.Unlock()
	if inLists {
		t.Fatal("stale station track polluted new account's prefetch lists")
	}
}
