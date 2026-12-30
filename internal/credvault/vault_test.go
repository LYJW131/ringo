package credvault

import (
	"runtime"
	"testing"

	"ringo/internal/credstore"
)

// ServiceName returns Ringo's stable reverse-DNS OS keyring namespace.
func TestServiceName(t *testing.T) {
	t.Parallel()
	if got := ServiceName(); got != "io.github.lyjw131.ringo" {
		t.Fatalf("ServiceName() = %q, want %q", got, "io.github.lyjw131.ringo")
	}
}

// New returns a scoped platform Vault on desktop targets and nil on js/ios
// without touching the host OS keychain.
func TestNewPlatformContract(t *testing.T) {
	t.Parallel()
	v := New()
	switch runtime.GOOS {
	case "js", "ios":
		if v != nil {
			t.Fatalf("New() on %s = %v, want nil", runtime.GOOS, v)
		}
		return
	}
	if v == nil {
		t.Fatalf("New() on %s returned nil", runtime.GOOS)
	}
	var wantMode credstore.ProtectionMode
	switch runtime.GOOS {
	case "darwin":
		wantMode = credstore.ModeKeychainDataProtection
	case "windows":
		wantMode = credstore.ModeWindowsCredManager
	default:
		wantMode = credstore.ModeLinuxSecretService
	}
	if got := v.Mode(); got != wantMode {
		t.Fatalf("Mode() = %q, want %q", got, wantMode)
	}
	scoped, ok := v.(credstore.VaultScopeProvider)
	if !ok {
		t.Fatalf("New() (%T) does not implement credstore.VaultScopeProvider", v)
	}
	if got := scoped.Scope(); got != ServiceName() {
		t.Fatalf("Scope() = %q, want %q", got, ServiceName())
	}
}
