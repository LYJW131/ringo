package applemusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/amhelper"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// amhelper decrypts Apple Music streams in-process (FairPlay & Live Radio
// directly via *amcore.Manager) and serves them locally on 127.0.0.1 for the
// player. It also caches private playlist covers and iCloud uploads.

// helperServer is a running amhelper; tests may stand one in.
type helperServer interface {
	Base() string
	Close() error
	SetEngine(engine amhelper.FairPlayEngine)
	RoundTripper() http.RoundTripper
}

func startHelper(cfg amhelper.Config) (helperServer, error) { return amhelper.StartInProcess(cfg) }

// helperTransport dispatches requests targeting amhelper.InProcessHost directly
// to the in-process amhelper http.Handler (zero 127.0.0.1 TCP loopback), and
// forwards all other hosts to base (or http.DefaultTransport).
type helperTransport struct {
	s    *Source
	base http.RoundTripper
}

func (s *Source) newHelperTransport(base http.RoundTripper) http.RoundTripper {
	return &helperTransport{s: s, base: base}
}

func (t *helperTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req != nil && req.URL != nil && strings.EqualFold(req.URL.Hostname(), amhelper.InProcessHost) {
		t.s.helperMu.Lock()
		h := t.s.helper
		t.s.helperMu.Unlock()
		if h == nil {
			if _, err := t.s.helperBase(); err != nil {
				return nil, err
			}
			t.s.helperMu.Lock()
			h = t.s.helper
			t.s.helperMu.Unlock()
		}
		if h != nil {
			if rt := h.RoundTripper(); rt != nil {
				return rt.RoundTrip(req)
			}
		}
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

// StreamHTTPClient returns an http.Client for the audio player that routes
// in-process amhelper URLs directly without opening a 127.0.0.1 loopback socket.
func (s *Source) StreamHTTPClient() *http.Client {
	return &http.Client{Transport: s.newHelperTransport(nil)}
}

// nativeEngine returns the lazily-opened in-process *amcore.Manager storing
// native Apple ID sessions under <dataDir>/native.
func (s *Source) nativeEngine() (*amcore.Manager, error) {
	s.engineMu.Lock()
	defer s.engineMu.Unlock()
	if s.engine != nil {
		return s.engine, nil
	}
	// Let amcore use its own pooled Store HTTP client in production (avoiding
	// Ringo's AMP-only redirect policy and default 2-conn idle pool). Preserve
	// a test-injected Transport when present.
	var nativeHTTP *http.Client
	if s.client != nil && s.client.Transport != nil {
		if _, isProdHelper := s.client.Transport.(*helperTransport); !isProdHelper {
			timeout := s.client.Timeout
			if timeout <= 0 {
				timeout = 30 * time.Second
			}
			nativeHTTP = &http.Client{
				Transport: s.client.Transport,
				Timeout:   timeout,
			}
		}
	}
	mgr, err := amcore.Open(filepath.Join(s.dataDir, "native"), amcore.ManagerOptions{
		KeyCacheDir: filepath.Join(s.dataDir, "lossless", "keys"),
		HTTPClient:  nativeHTTP,
		AMPClient:   s.sharedAMPClient(),
	})
	if err != nil {
		return nil, err
	}
	s.engine = mgr
	return mgr, nil
}

// configureCurrentEngine synchronizes the active native account selector and
// attaches or detaches the in-process FairPlay engine on any running amhelper.
func (s *Source) configureCurrentEngine() error {
	a, ok := s.currentAccount()
	useNative := ok && a.Method == SignInMethodBuiltin
	var eng amhelper.FairPlayEngine
	if useNative {
		m, err := s.nativeEngine()
		if err != nil {
			return err
		}
		if sel := firstNonEmptyString(a.Selector, a.AppleID); sel != "" {
			_ = m.SetDefault(sel)
		}
		eng = m
	}
	s.helperMu.Lock()
	h := s.helper
	s.helperMu.Unlock()
	if h != nil {
		h.SetEngine(eng)
	}
	return nil
}

// accountLossless reports whether the account supports native FairPlay lossless/Atmos.
func (s *Source) accountLossless(a accountEntry) bool {
	return a.Method == SignInMethodBuiltin
}

// HasWrapper reports whether the current account can play lossless/Atmos natively.
func (s *Source) HasWrapper() bool {
	a, ok := s.currentAccount()
	return ok && s.accountLossless(a)
}

func (s *Source) hasWrapper() bool { return s.HasWrapper() }

// nativeError maps amcore sentinel errors into user-facing localized errors.
func nativeError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, amcore.ErrSessionExpired):
		return fail("signIn", i18n.T("Your Apple ID session expired. Sign in again."))
	case errors.Is(err, amcore.ErrReauthRequired):
		return fail("reauth", i18n.T("Apple requires a fresh Apple ID sign-in before viewing or unbinding authorized devices. Normal playback is unaffected — sign in again to continue."))
	case errors.Is(err, amcore.ErrDeviceLimitReached):
		return fail("deviceLimit", i18n.T("This Apple ID reached Apple's 10-device limit (3058). Open Manage Devices in Account settings to unbind an old device."))
	case errors.Is(err, amcore.ErrInvalidTwoStepCode):
		return fail("signIn", i18n.T("Invalid verification code. Try again."))
	case errors.Is(err, amcore.ErrLoginSessionNotFound):
		return fail("signIn", i18n.T("The verification session expired. Click Sign In to start again."))
	case errors.Is(err, amcore.ErrLoginSessionBusy):
		return fail("signIn", i18n.T("Sign-in is already in progress. Try again in a moment."))
	case errors.Is(err, amcore.ErrAccountLimit):
		return fail("setup", i18n.T("You've reached the maximum number of signed-in Apple IDs."))
	case errors.Is(err, amcore.ErrSubscriptionInactive):
		return fail("unavailable", i18n.T("This Apple ID doesn't have an active Apple Music subscription."))
	case errors.Is(err, amcore.ErrRegionalUnavailable):
		return fail("unavailable", i18n.T("This song isn't available in your country or region"))
	case errors.Is(err, amcore.ErrCredentialsUnusable):
		return fail("setup", i18n.T("Enter your Apple ID and password"))
	case errors.Is(err, amcore.ErrAuthenticationFailed):
		return fail("signIn", err.Error())
	case errors.Is(err, amcore.ErrNoAccount), errors.Is(err, amcore.ErrAccountNotFound):
		return fail("signIn", i18n.T("Sign in with your Apple ID again."))
	}
	return err
}

// helperBase returns amhelper's loopback URL, starting it on demand.
func (s *Source) helperBase() (string, error) {
	s.helperMu.Lock()
	if s.helper != nil {
		base := s.helper.Base()
		s.helperMu.Unlock()
		return base, nil
	}
	s.helperMu.Unlock()

	var eng amhelper.FairPlayEngine
	if a, ok := s.currentAccount(); ok && a.Method == SignInMethodBuiltin {
		m, err := s.nativeEngine()
		if err != nil {
			return "", err
		}
		if sel := firstNonEmptyString(a.Selector, a.AppleID); sel != "" {
			_ = m.SetDefault(sel)
		}
		eng = m
	}

	s.helperMu.Lock()
	defer s.helperMu.Unlock()
	if s.helper != nil {
		return s.helper.Base(), nil
	}
	h, err := s.startHelper(amhelper.Config{
		Engine:  eng,
		Cache:   filepath.Join(s.dataDir, "lossless"),
		Covers:  filepath.Join(s.dataDir, "covers"),
		Uploads: filepath.Join(s.dataDir, "uploads"),
	})
	if err != nil {
		return "", err
	}
	s.helper = h
	return h.Base(), nil
}

// warmHelper starts amhelper ahead of the first song.
func (s *Source) warmHelper() {
	s.spawn(func() { _, _ = s.helperBase() })
}

func (s *Source) stopHelper() {
	s.helperMu.Lock()
	h := s.helper
	s.helper = nil
	s.helperMu.Unlock()
	if h != nil {
		_ = h.Close()
	}

	s.engineMu.Lock()
	eng := s.engine
	s.engine = nil
	s.engineMu.Unlock()
	if eng != nil {
		_ = eng.Close()
	}
}

type helperAnswer struct {
	status int
	body   []byte
}

func (a *helperAnswer) ok() bool { return a.status/100 == 2 }

type helperError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (a *helperAnswer) err() helperError {
	var e helperError
	_ = json.Unmarshal(a.body, &e)
	return e
}

func (s *Source) helperDo(method, u string, v any) (*helperAnswer, error) {
	var rd io.Reader
	if v != nil {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(s.ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	if v != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	return &helperAnswer{res.StatusCode, b}, nil
}

func (s *Source) ensureNativeToken(ctx context.Context, selector string, forceRefresh bool) (amcore.Token, error) {
	eng, err := s.nativeEngine()
	if err != nil {
		return amcore.Token{}, err
	}
	tok, err := eng.MediaUserToken(ctx, strings.TrimSpace(selector), forceRefresh)
	if err != nil {
		return amcore.Token{}, nativeError(err)
	}
	return tok, nil
}

func (s *Source) nativeSelectorFor(choiceID string) (string, error) {
	s.migrate()
	if strings.TrimSpace(choiceID) == "" {
		if a, ok := s.currentAccount(); ok && a.Method == SignInMethodBuiltin {
			return firstNonEmptyString(a.Selector, a.AppleID), nil
		}
		return "", fail("signIn", i18n.T("Sign in with your Apple ID first."))
	}
	if a, ok := s.accountByChoiceID(choiceID); ok {
		return firstNonEmptyString(a.Selector, a.AppleID), nil
	}
	return strings.TrimSpace(choiceID), nil
}

// SubscriptionStatus queries the Apple Music subscription status for choiceID.
func (s *Source) SubscriptionStatus(choiceID string) (*music.SubscriptionStatus, error) {
	sel, err := s.nativeSelectorFor(choiceID)
	if err != nil {
		return nil, err
	}
	eng, err := s.nativeEngine()
	if err != nil {
		return nil, err
	}
	st, err := eng.SubscriptionStatus(s.ctx, sel)
	if err != nil {
		return nil, nativeError(err)
	}
	return &music.SubscriptionStatus{
		Active:    st.Active,
		State:     st.State,
		RawStatus: st.RawStatus,
		ExpiresAt: st.ExpiresAt,
		Reason:    st.Reason,
	}, nil
}

// ListDeviceSlots lists all remote device slots bound to choiceID (10 max).
func (s *Source) ListDeviceSlots(choiceID string) (*music.DeviceSlotList, error) {
	sel, err := s.nativeSelectorFor(choiceID)
	if err != nil {
		return nil, err
	}
	eng, err := s.nativeEngine()
	if err != nil {
		return nil, err
	}
	list, err := eng.ListDeviceSlots(s.ctx, sel)
	if err != nil {
		return nil, nativeError(err)
	}
	slots := make([]music.DeviceSlot, 0, len(list.Slots))
	for _, sl := range list.Slots {
		slots = append(slots, music.DeviceSlot{
			GUID:            sl.GUID,
			DeviceName:      sl.DeviceName,
			ProductName:     sl.ProductName,
			RegisterDate:    sl.RegisterDate,
			UnlinkDisabled:  sl.UnlinkDisabled,
			Removable:       sl.Removable,
			DaysRemaining:   sl.DaysRemaining,
			IsCurrentDevice: sl.IsCurrentDevice,
		})
	}
	return &music.DeviceSlotList{
		Total:          list.Total,
		Limit:          list.Limit,
		RemovableCount: list.RemovableCount,
		LockedCount:    list.LockedCount,
		AtLimit:        list.AtLimit,
		Slots:          slots,
	}, nil
}

// RemoveDeviceSlot unbinds a remote device slot by GUID from choiceID.
func (s *Source) RemoveDeviceSlot(choiceID, guid string) error {
	sel, err := s.nativeSelectorFor(choiceID)
	if err != nil {
		return err
	}
	eng, err := s.nativeEngine()
	if err != nil {
		return err
	}
	if err := eng.RemoveDeviceSlot(s.ctx, sel, strings.TrimSpace(guid)); err != nil {
		return nativeError(err)
	}
	return nil
}
