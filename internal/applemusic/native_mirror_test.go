package applemusic

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func writeFakeNativeRuntime(t *testing.T, installDir, payload string) {
	t.Helper()
	rt := filepath.Join(installDir, "native-runtime")
	for rel, content := range map[string]string{
		"native-lite-server.exe":       "exe-" + payload + ` --authenticate {"event":"authResult","ok":true}`,
		"libdrm_client.dll":            "dll-" + payload,
		"hybris-linker/q.so":           "linker-" + payload,
		"rootfs/system/lib64/libFP.so": "fp-" + payload,
	} {
		p := filepath.Join(rt, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// Non-Windows platforms leave the bundled native-runtime roots untouched so
// Linux and macOS incur no copy overhead.
func TestMirrorNativeRuntimeSkipsNonWindows(t *testing.T) {
	installDir := t.TempDir()
	dataDir := t.TempDir()
	writeFakeNativeRuntime(t, installDir, "v1")

	for _, goos := range []string{"linux", "darwin"} {
		roots := []string{installDir}
		got := mirrorNativeRuntime(goos, dataDir, roots)
		if len(got) != 1 || got[0] != installDir {
			t.Fatalf("%s: got %v, want [%s]", goos, got, installDir)
		}
	}
	if _, err := os.Stat(filepath.Join(dataDir, nativeMirrorCacheDir)); !os.IsNotExist(err) {
		t.Fatalf("unexpected cache directory created on non-Windows: %v", err)
	}
}

// Windows mirrors native-runtime into DataDir, reuses the cached mirror when
// unchanged, and replaces and prunes the old mirror after an update changes a
// bundled file.
func TestMirrorNativeRuntimeCopiesReusesAndPrunesOnWindows(t *testing.T) {
	installDir := t.TempDir()
	dataDir := t.TempDir()
	writeFakeNativeRuntime(t, installDir, "v1")

	got1 := mirrorNativeRuntime("windows", dataDir, []string{installDir})
	if len(got1) != 2 || got1[1] != installDir {
		t.Fatalf("first mirror roots = %v", got1)
	}
	firstRoot := got1[0]
	if !sameOrInside(firstRoot, filepath.Join(dataDir, nativeMirrorCacheDir)) {
		t.Fatalf("mirrored root %q is not under dataDir cache", firstRoot)
	}
	if b, err := os.ReadFile(filepath.Join(firstRoot, "native-runtime", "rootfs", "system", "lib64", "libFP.so")); err != nil || string(b) != "fp-v1" {
		t.Fatalf("mirrored file = %q, err = %v", b, err)
	}

	// Re-running with identical contents reuses the same directory without
	// rewriting the marker file.
	marker := filepath.Join(firstRoot, nativeMirrorReady)
	markerInfo1, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	got2 := mirrorNativeRuntime("windows", dataDir, []string{installDir})
	if len(got2) != 2 || got2[0] != firstRoot {
		t.Fatalf("second mirror roots = %v, want %q first", got2, firstRoot)
	}
	markerInfo2, err := os.Stat(marker)
	if err != nil || !markerInfo1.ModTime().Equal(markerInfo2.ModTime()) {
		t.Fatalf("mirror was unexpectedly rewritten")
	}

	// Changing a bundled file mirrors to a new hash directory and prunes the
	// old one.
	writeFakeNativeRuntime(t, installDir, "v2")
	got3 := mirrorNativeRuntime("windows", dataDir, []string{installDir})
	if len(got3) != 2 || got3[0] == firstRoot {
		t.Fatalf("updated mirror roots = %v, want a new hash dir", got3)
	}
	if b, err := os.ReadFile(filepath.Join(got3[0], "native-runtime", "native-lite-server.exe")); err != nil || !bytes.Contains(b, []byte("exe-v2")) {
		t.Fatalf("updated mirrored exe = %q, err = %v", b, err)
	}
	if _, err := os.Stat(firstRoot); !os.IsNotExist(err) {
		t.Fatalf("stale mirror %q was not pruned: %v", firstRoot, err)
	}
}

// A legacy v1 bundled native-runtime left in the install folder (for example
// after an in-place upgrade from v0.3.3) is never mirrored into DataDir.
func TestMirrorNativeRuntimeIgnoresStaleV1Bundle(t *testing.T) {
	installDir := t.TempDir()
	dataDir := t.TempDir()
	rt := filepath.Join(installDir, "native-runtime")
	if err := os.MkdirAll(rt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rt, "native-lite-server.exe"), []byte("legacy-v1 --login --serve"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := mirrorNativeRuntime("windows", dataDir, []string{installDir})
	if len(got) != 1 || got[0] != installDir {
		t.Fatalf("got %v, want [%s]", got, installDir)
	}
	if _, err := os.Stat(filepath.Join(dataDir, nativeMirrorCacheDir)); !os.IsNotExist(err) {
		t.Fatalf("unexpected mirror cache created for legacy v1 bundle: %v", err)
	}
}

// When no native-runtime exists under the candidate roots, mirroring falls back
// cleanly to the original roots.
func TestMirrorNativeRuntimeFallsBackWithoutBundle(t *testing.T) {
	installDir := t.TempDir()
	dataDir := t.TempDir()
	got := mirrorNativeRuntime("windows", dataDir, []string{installDir})
	if len(got) != 1 || got[0] != installDir {
		t.Fatalf("got %v, want [%s]", got, installDir)
	}
}
