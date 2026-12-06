package applemusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AMDL-Web/amcore-go/amhelper"
	"github.com/AMDL-Web/amcore-go/wrapperhost"

	"ringo/internal/i18n"
)

// amhelper takes the encryption off Apple's audio as it comes, the AAC with
// the key the source got (playback.go) and the ALAC with a wrapper's
// (lossless.go), and serves it on this machine as a fragmented MP4 the app
// plays itself. It also keeps private playlists' covers (artwork.go). It
// runs in this process, and is still asked over HTTP on 127.0.0.1, as the
// player fetches what it serves from there.
//
// wrapperhost chooses the wrapper amhelper works through: a remote
// wrapper-manager, or the local native-lite runtime (with macOS amdl-vz
// fallback). The local one boots only when a wrapper operation needs it and
// stops after its idle minutes; amhelper itself still answers AAC and covers
// without either.

// helperServer is a running amhelper; tests stand one in.
type helperServer interface {
	Base() string
	Close() error
	SetWrapper(wrapperURL, wrapperKey string) error
}

func startHelper(cfg amhelper.Config) (helperServer, error) { return amhelper.Start(cfg) }

func wrapperArtifactRoots() []string {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	exeDir := filepath.Dir(exe)
	// Linux and Windows ship resources next to the executable; in Ringo.app on
	// macOS the executable is Contents/MacOS/Ringo and resources live under
	// Contents/Resources.
	return []string{
		exeDir,
		filepath.Clean(filepath.Join(exeDir, "..", "Resources")),
	}
}

// localWrapperArtifactRoots returns the artifact roots for the built-in local
// wrapper, preferring a verified on-demand runtime under DataDir and otherwise
// mirroring any bundled native-runtime into DataDir on Windows so the running
// helper never locks the install directory against self-updates.
func (s *Source) localWrapperArtifactRoots() []string {
	if pin, ok := currentNativeRuntimePin(); ok {
		if root := installedNativeRuntimeRoot(nativeRuntimeGOOS, s.dataDir, pin); root != "" {
			return prependUniqueRoot(root, wrapperArtifactRootsFn())
		}
	}
	s.nativeMirrorOnce.Do(func() {
		s.nativeMirrorRoot = mirrorNativeRuntime(nativeMirrorGOOS, s.dataDir, wrapperArtifactRootsFn())
	})
	return s.nativeMirrorRoot
}

// wrapperConfigFor is the wrapper of one account: its own remote endpoint,
// the built-in local wrapper, or none for an AAC account. DataDir and the
// artifact roots are the source's either way.
func (s *Source) wrapperConfigFor(a accountEntry) wrapperhost.Config {
	cfg := wrapperhost.Config{
		DataDir:       s.dataDir,
		ArtifactRoots: wrapperArtifactRoots(),
		Mode:          "none",
	}
	switch a.Method {
	case SignInMethodRemote, SignInMethodRemoteToken:
		cfg.Mode = "remote"
		cfg.RemoteURL = strings.TrimRight(strings.TrimSpace(a.WrapperURL), "/")
		cfg.RemoteKey = strings.TrimSpace(a.WrapperKey)
	case SignInMethodBuiltin:
		cfg.Mode = "local"
		cfg.ArtifactRoots = s.localWrapperArtifactRoots()
		cfg.LocalAccount = firstNonEmptyString(a.Selector, a.AppleID)
	}
	return cfg
}

// sourceMode is the wrapper mode kept before accounts carried their own
// methods. Migration reads it; new settings no longer have one.
func sourceMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "local":
		return "local"
	case "remote":
		return "remote"
	default:
		return ""
	}
}

// wrapperHost is the source's one wrapper host, made when first needed so
// tests can stand amhelper in before then.
func (s *Source) wrapperHost() (*wrapperhost.Host, error) {
	s.wrapperHostMu.Lock()
	defer s.wrapperHostMu.Unlock()
	if s.wrapperHostV != nil {
		return s.wrapperHostV, nil
	}
	client := *s.client
	h, err := wrapperhost.New(wrapperhost.Options{
		HTTPClient: &client,
		EnableHiro: true,
		StartAmhelper: func(cfg amhelper.Config) (wrapperhost.AmhelperServer, error) {
			helper, err := s.startHelper(cfg)
			if err != nil {
				return nil, err
			}
			return helper, nil
		},
	})
	if err != nil {
		return nil, err
	}
	s.wrapperHostV = h
	return h, nil
}

// configureWrapperFor points the host and a running amhelper at the wrapper of
// a. It is passive for a remote endpoint and doesn't boot the local VM.
func (s *Source) configureWrapperFor(a accountEntry) (*wrapperhost.Host, error) {
	h, err := s.wrapperHost()
	if err != nil {
		return nil, err
	}
	if err := h.Configure(s.wrapperConfigFor(a)); err != nil {
		return nil, err
	}
	return h, nil
}

const builtinLoginHoldTTL = 5 * time.Minute

func (s *Source) holdBuiltinLogin(h *wrapperhost.Host) {
	s.builtinLoginMu.Lock()
	defer s.builtinLoginMu.Unlock()
	if s.builtinLoginTimer != nil {
		s.builtinLoginTimer.Stop()
	}
	if !s.pendingBuiltinLogin {
		s.pendingBuiltinLogin = true
		if h != nil {
			s.builtinLoginRelease = h.HoldBusy()
		}
	}
	s.builtinLoginTimer = time.AfterFunc(builtinLoginHoldTTL, func() {
		s.releaseBuiltinLogin()
		_, _ = s.configureCurrentWrapper()
	})
}

func (s *Source) releaseBuiltinLogin() {
	s.builtinLoginMu.Lock()
	release := s.builtinLoginRelease
	timer := s.builtinLoginTimer
	s.pendingBuiltinLogin = false
	s.builtinLoginRelease = nil
	s.builtinLoginTimer = nil
	s.builtinLoginMu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	if release != nil {
		release()
	}
}

func (s *Source) isBuiltinLoginPending() bool {
	s.builtinLoginMu.Lock()
	defer s.builtinLoginMu.Unlock()
	return s.pendingBuiltinLogin
}

// configureCurrentWrapper points the host at the current account's wrapper,
// or at none for an AAC account and while signed out. While a built-in wrapper
// 2FA login is waiting for its verification code, the local wrapper stays
// configured so the VM isn't stopped before SubmitCode arrives.
func (s *Source) configureCurrentWrapper() (*wrapperhost.Host, error) {
	if s.isBuiltinLoginPending() {
		return s.wrapperHost()
	}
	a, ok := s.currentAccount()
	if !ok {
		return s.configureWrapperFor(accountEntry{})
	}
	return s.configureWrapperFor(a)
}

func (s *Source) configuredWrapperHost() (*wrapperhost.Host, error) {
	return s.configureCurrentWrapper()
}

func (s *Source) wrapperMode() string {
	a, ok := s.currentAccount()
	if !ok || !methodUsesWrapper(a.Method) {
		return "none"
	}
	h, err := s.configuredWrapperHost()
	if err != nil {
		if a.Method == SignInMethodRemote || a.Method == SignInMethodRemoteToken {
			return "remote"
		}
		return "none"
	}
	return h.Mode()
}

// accountLossless says whether the account can play lossless: a remote
// account with an endpoint, or a built-in one on a machine with the local
// wrapper's artifacts.
func (s *Source) accountLossless(a accountEntry) bool {
	switch a.Method {
	case SignInMethodRemote, SignInMethodRemoteToken:
		return strings.TrimSpace(a.WrapperURL) != ""
	case SignInMethodBuiltin:
		h, err := s.wrapperHost()
		return err == nil && (h.LocalSupported() || s.canInstallNativeRuntime())
	}
	return false
}

// HasWrapper says whether the current account can play through a wrapper.
func (s *Source) HasWrapper() bool {
	a, ok := s.currentAccount()
	return ok && methodUsesWrapper(a.Method) && s.accountLossless(a)
}

// hasWrapper says whether the current account can play through a wrapper.
func (s *Source) hasWrapper() bool { return s.HasWrapper() }

// localizeWrapperMessage turns known English wrapperhost/wrapper errors into
// localized messages.
func localizeWrapperMessage(msg string) string {
	switch {
	case msg == "the wrapper holds no ready account":
		return i18n.T("The wrapper holds no ready account.")
	case strings.HasPrefix(msg, "the wrapper holds no account "):
		name := strings.TrimPrefix(msg, "the wrapper holds no account ")
		return i18n.Tf("The wrapper holds no account %s.", name)
	case msg == "no wrapper configured and local virtualization is unavailable":
		return i18n.T("No wrapper is configured and the built-in wrapper isn't available on this machine.")
	case msg == "local amdl-vz binary or vz-runtime artifacts not found",
		msg == "local wrapper runtime artifacts not found":
		return i18n.T("The built-in wrapper runtime files weren't found.")
	case msg == "wrapper returned empty token":
		return i18n.T("The wrapper didn't return a token.")
	case msg == "login session not found or expired":
		return i18n.T("The sign-in session expired. Try again.")
	case strings.Contains(msg, "no pending login for this account"):
		return i18n.T("The verification session expired. Click Sign In to start again.")
	case msg == "can't reach the wrapper; check the wrapper address and key":
		return i18n.T("Couldn't reach the wrapper. Check the address and key.")
	case msg == "wrapper rejected the key":
		return i18n.T("The wrapper rejected the key.")
	case msg == "enter the wrapper address":
		return i18n.T("Enter the wrapper address")
	case msg == "wrapper address must start with http:// or https://":
		return i18n.T("The wrapper address has to start with http:// or https://")
	case msg == "invalid wrapper address":
		return i18n.T("That wrapper address isn't valid.")
	}
	return msg
}

// wrapperHostError gives a wrapper host error the kind the app acts on.
func wrapperHostError(err error) error {
	var he *wrapperhost.Error
	if !errors.As(err, &he) {
		return err
	}
	return fail(he.Code, localizeWrapperMessage(he.Message))
}

// usesLocalHiro reports whether the built-in local wrapper uses the pure-Go
// in-process Hiro hub, which needs no external native-lite runtime download.
func (s *Source) usesLocalHiro() bool {
	h, err := s.wrapperHost()
	return err == nil && h.LocalBackend() == "hiro"
}

// ensureWrapper starts the local wrapper when it's the active one; a remote
// one is only named, not woken, here.
func (s *Source) ensureWrapper(ctx context.Context) error {
	if a, ok := s.currentAccount(); ok && a.Method == SignInMethodBuiltin && !s.usesLocalHiro() {
		if err := s.ensureNativeRuntime(ctx); err != nil {
			return fail("setup", i18n.Tf("Couldn't download the built-in wrapper component: %s", err.Error()))
		}
	}
	h, err := s.configuredWrapperHost()
	if err != nil {
		return err
	}
	_, err = h.Endpoint(ctx)
	return err
}

// helperBase is amhelper's address, starting it if it isn't running. The
// wrapper host keeps the same server pointed at the active wrapper as the
// settings change.
func (s *Source) helperBase() (string, error) {
	h, err := s.configuredWrapperHost()
	if err != nil {
		return "", err
	}
	return h.AmhelperBase()
}

// warmHelper starts amhelper ahead of the first song.
func (s *Source) warmHelper() {
	s.spawn(func() { s.helperBase() })
}

func (s *Source) stopHelper() {
	s.wrapperHostMu.Lock()
	h := s.wrapperHostV
	s.wrapperHostV = nil
	s.wrapperHostMu.Unlock()
	if h != nil {
		h.Close()
	}
}

type helperAnswer struct {
	status int
	body   []byte
}

// ok says whether amhelper answered 2xx.
func (a *helperAnswer) ok() bool { return a.status/100 == 2 }

// helperError is what amhelper answers when it fails: {code, message}.
type helperError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (a *helperAnswer) err() helperError {
	var e helperError
	json.Unmarshal(a.body, &e)
	return e
}

// helperDo asks amhelper, with v as JSON if there is one.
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
