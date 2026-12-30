package applemusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/amhelper"
	"github.com/SyngUp/amcore-hiro-go/amsdk"

	"ringo/internal/credstore"
	"ringo/internal/i18n"
	"ringo/internal/music"
)

// The SDK owns the virtual media server for exactly one playback identity.
type helperServer = amsdk.Host

func startHelper(cfg amhelper.Config) (helperServer, error) { return amhelper.StartInProcess(cfg) }

// The marker distinguishes the application transport from an injected client.
type lazyHelperTransport struct{ http.RoundTripper }

func (s *Source) newHelperTransport(base http.RoundTripper) http.RoundTripper {
	return &lazyHelperTransport{amsdk.RouteTransport(base, func(*http.Request) (http.RoundTripper, error) {
		session, err := s.playbackSession()
		if err != nil {
			return nil, err
		}
		return session.HTTPClient().Transport, nil
	})}
}

// StreamHTTPClient returns an http.Client for the audio player that routes
// in-process amhelper URLs directly without opening a 127.0.0.1 loopback socket.
func (s *Source) StreamHTTPClient() *http.Client {
	return &http.Client{Transport: s.newHelperTransport(s.edge)}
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
		if _, isProdHelper := s.client.Transport.(*lazyHelperTransport); !isProdHelper {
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
	nativeDir := filepath.Join(s.dataDir, "native")
	cs, err := s.ensureCredStoreLocked(nativeDir)
	if err != nil {
		return nil, err
	}
	mgr, err := amcore.Open(nativeDir, amcore.ManagerOptions{
		KeyCacheDir:  filepath.Join(s.dataDir, "lossless", "keys"),
		HTTPClient:   nativeHTTP,
		AMPClient:    s.sharedAMPClient(),
		StorageCodec: cs.Codec(),
		// Ringo switches one active account at a time rather than pooling
		// multiple signed-in accounts concurrently, so cross-region EAFP stays
		// off and playback sessions bind strictly to the active login.
		CrossRegionMode: amcore.CrossRegionOff,
	})
	if err != nil {
		return nil, err
	}
	s.engine = mgr
	return mgr, nil
}

func (s *Source) ensureCredStoreLocked(nativeDir string) (*credstore.Store, error) {
	if s.credStore != nil {
		return s.credStore, nil
	}
	cs, err := credstore.Open(credstore.OpenOptions{
		StateDir:     nativeDir,
		Vault:        s.credVault,
		Env:          os.Environ(),
		DisableVault: s.credVault == nil,
		Logger:       slog.Default(),
	})
	if err != nil {
		return nil, err
	}
	s.credStore = cs
	return cs, nil
}

// A sign-in change revokes all existing URLs, including prepared audio.
func (s *Source) configureCurrentEngine() error {
	s.resetPlaybackResolver()
	a, ok := s.currentAccount()
	if !ok || a.Method != SignInMethodBuiltin {
		return nil
	}
	m, err := s.nativeEngine()
	if err != nil {
		return err
	}
	if len(m.Accounts()) == 0 {
		return nil
	} // read-only legacy snapshot
	return m.SetDefault(firstNonEmptyString(a.Selector, a.AppleID))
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
	mapped, _ := mapNativeError(err)
	return mapped
}

func mapNativeError(err error) (error, bool) {
	if err == nil {
		return nil, false
	}
	switch {
	case errors.Is(err, amcore.ErrCredentialLocked), errors.Is(err, amcore.ErrCredentialCorrupt):
		return music.Fail(music.ErrAccountLocked, i18n.T("This account's stored credentials are locked and can't be unlocked by this device's keychain. Reset the account and sign in again.")), true
	case errors.Is(err, amcore.ErrAccountExists):
		return music.Fail(music.ErrAccountExists, i18n.T("This account is already added in Ringo.")), true
	case errors.Is(err, amcore.ErrSessionExpired):
		return fail("signIn", i18n.T("Your Apple ID session expired. Sign in again.")), true
	case errors.Is(err, amcore.ErrReauthRequired):
		return fail("reauth", i18n.T("Apple requires a fresh Apple ID sign-in before viewing or unbinding authorized devices. Normal playback is unaffected — sign in again to continue.")), true
	case errors.Is(err, amcore.ErrDeviceLimitReached):
		return fail("deviceLimit", i18n.T("This Apple ID reached Apple's 10-device limit (3058). Open Manage Devices in Account settings to unbind an old device.")), true
	case errors.Is(err, amcore.ErrInvalidTwoStepCode):
		return fail("signIn", i18n.T("Invalid verification code. Try again.")), true
	case errors.Is(err, amcore.ErrLoginSessionNotFound):
		return fail("signIn", i18n.T("The verification session expired. Click Sign In to start again.")), true
	case errors.Is(err, amcore.ErrLoginSessionBusy):
		return fail("signIn", i18n.T("Sign-in is already in progress. Try again in a moment.")), true
	case errors.Is(err, amcore.ErrAccountLimit):
		return fail("setup", i18n.T("You've reached the maximum number of signed-in Apple IDs.")), true
	case errors.Is(err, amcore.ErrSubscriptionInactive):
		return fail("unavailable", i18n.T("This Apple ID doesn't have an active Apple Music subscription.")), true
	case errors.Is(err, amcore.ErrRegionalUnavailable):
		return fail("unavailable", i18n.T("This song isn't available in your country or region")), true
	case errors.Is(err, amcore.ErrCredentialsUnusable):
		return fail("setup", i18n.T("Enter your Apple ID and password")), true
	case errors.Is(err, amcore.ErrAuthenticationFailed):
		return fail("signIn", err.Error()), true
	case errors.Is(err, amcore.ErrNoAccount), errors.Is(err, amcore.ErrAccountNotFound):
		return fail("signIn", i18n.T("Sign in with your Apple ID again.")), true
	}
	switch amcore.ErrorCategory(err) {
	case amcore.ErrorCategorySignIn:
		return fail("signIn", i18n.T("Sign in with your Apple ID again.")), true
	case amcore.ErrorCategorySetup:
		return fail("setup", err.Error()), true
	case amcore.ErrorCategoryUnavailable:
		return fail("unavailable", i18n.T("Apple Music won't play this song")), true
	}
	return err, false
}

// helperBase returns the current session's private media prefix.
func (s *Source) helperBase() (string, error) {
	session, err := s.playbackSession()
	if err != nil {
		return "", err
	}
	return session.BaseURL(), nil
}

// warmHelper starts amhelper ahead of the first song.
func (s *Source) warmHelper() {
	s.spawn(func() { _, _ = s.helperBase() })
}

func (s *Source) stopHelper() {
	s.resetPlaybackResolver()
	s.engineMu.Lock()
	eng := s.engine
	cs := s.credStore
	s.engine = nil
	s.credStore = nil
	s.engineMu.Unlock()
	if eng != nil {
		_ = eng.Close()
	}
	if cs != nil {
		_ = cs.Close()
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
