package applemusic

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func setFakeNativeArtifactsEnv(t *testing.T) {
	t.Helper()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	root := t.TempDir()
	rt := filepath.Join(root, "native-runtime")
	if err := os.MkdirAll(rt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rt, "native-lite-server"+ext), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WRAPPERHOST_NATIVE_RUNTIME", rt)
}

// The source chooses no wrapper for web sign-in, the bundled local wrapper,
// or a remote one; an explicit remote mode without an address is none. The
// artifacts here only have to exist: choosing a mode never boots the VM.
func TestWrapperModeSelection(t *testing.T) {
	setFakeNativeArtifactsEnv(t)

	ts := newTestSource(t, nowhere(t))
	if got := ts.wrapperMode(); got != "none" {
		t.Fatalf("web sign-in uses no wrapper: %s", got)
	}
	put := func(a accountEntry) {
		ts.storage.set(accountsKey, []accountEntry{a})
		ts.storage.set(currentKey, a.choiceID())
	}
	put(accountEntry{ID: "local", Method: SignInMethodBuiltin})
	if got := ts.wrapperMode(); got != "local" {
		t.Fatalf("local with artifacts: %s", got)
	}
	put(accountEntry{ID: "remote", Method: SignInMethodRemote, WrapperURL: "http://wrapper.example"})
	if got := ts.wrapperMode(); got != "remote" {
		t.Fatalf("remote with an address: %s", got)
	}
	put(accountEntry{ID: "manual", Method: SignInMethodToken})
	if got := ts.wrapperMode(); got != "none" {
		t.Fatalf("a manual-token account uses no wrapper: %s", got)
	}
}

func TestLocalHiroZeroRuntimeBoot(t *testing.T) {
	ts := New(Options{DataDir: t.TempDir()})
	defer ts.Close()
	a := accountEntry{ID: "local", Method: SignInMethodBuiltin}
	ts.storage.set(accountsKey, []accountEntry{a})
	ts.storage.set(currentKey, a.choiceID())

	if !ts.usesLocalHiro() {
		t.Fatal("expected local Hiro backend enabled")
	}
	if !ts.HasWrapper() {
		t.Fatal("HasWrapper = false, want true without external runtime")
	}
	if err := ts.ensureWrapper(ts.ctx); err != nil {
		t.Fatalf("ensureWrapper: %v", err)
	}
	h, err := ts.configuredWrapperHost()
	if err != nil {
		t.Fatalf("configuredWrapperHost: %v", err)
	}
	if got := h.LocalBackend(); got != "hiro" {
		t.Fatalf("LocalBackend = %q, want hiro", got)
	}
	st, err := h.Status(ts.ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.Mode != "local" || !st.Ready {
		t.Fatalf("Status = %+v, want local/ready", st)
	}
}

// TestLocalWrapperSmoke exercises Ringo's own source path against the real
// amdl-vz artifacts: lazy boot, status, the loopback sign-in page, and shutdown.
// It enters no credentials. RINGO_VZ_SMOKE=1 runs it, with WRAPPERHOST_VZ_BIN
// and WRAPPERHOST_VZ_RUNTIME naming the built bundle's artifacts.
func TestLocalWrapperSmoke(t *testing.T) {
	if os.Getenv("RINGO_VZ_SMOKE") != "1" {
		t.Skip("set RINGO_VZ_SMOKE=1 and the WRAPPERHOST_VZ artifacts")
	}
	s := New(Options{DataDir: t.TempDir()})
	defer s.Close()
	s.storage.set(accountsKey, []accountEntry{{ID: "local", Method: SignInMethodBuiltin}})
	s.storage.set(currentKey, accountPrefix+"local")
	if !s.HasWrapper() {
		t.Fatal("the local wrapper artifacts are unavailable")
	}
	if err := s.ensureWrapper(s.ctx); err != nil {
		t.Fatal(err)
	}
	h, err := s.configuredWrapperHost()
	if err != nil {
		t.Fatal(err)
	}
	st, err := h.Status(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode != "local" || !st.Ready {
		t.Fatalf("status %+v", st)
	}
	loginURL, _, err := h.StartLogin()
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(loginURL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("login page: %d", res.StatusCode)
	}
	h.StopLocal()
}
