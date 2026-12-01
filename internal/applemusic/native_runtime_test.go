package applemusic

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func buildFakeNativeRuntimeZip(t *testing.T, goos string, withSymlink bool) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	addFile := func(name, content string, mode os.FileMode) {
		t.Helper()
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(mode)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	addFile("native-runtime/"+nativeRuntimeServerName(goos), "#!/bin/sh\necho ok\n", 0o755)
	addFile("native-runtime/libdrm_client.so", "fake-so-bytes", 0o755)
	if withSymlink {
		hdr := &zip.FileHeader{Name: "native-runtime/libdrm_link.so", Method: zip.Store}
		hdr.SetMode(os.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("libdrm_client.so")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

// Installing native-runtime downloads, verifies SHA-256, unpacks executables
// and symlinks into DataDir, and reuses the cached directory without hitting
// the network again.
func TestNativeRuntimeDownloadVerifyAndReuse(t *testing.T) {
	payload, sum := buildFakeNativeRuntimeZip(t, "linux", true)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	pin := NativeRuntimePin{
		Tag:    "runtime-test123",
		Asset:  "native-runtime-linux-amd64.zip",
		URL:    srv.URL + "/native-runtime-linux-amd64.zip",
		SHA256: sum,
		Size:   int64(len(payload)),
	}
	dataDir := t.TempDir()
	var phases []string
	root, err := installNativeRuntime(context.Background(), srv.Client(), "linux", dataDir, pin, func(p NativeRuntimeProgress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
	})
	if err != nil {
		t.Fatalf("installNativeRuntime: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 download hit, got %d", hits.Load())
	}
	if strings.Join(phases, ",") != "downloading,verifying,unpacking" {
		t.Fatalf("unexpected phases: %v", phases)
	}
	linkTarget, err := os.Readlink(filepath.Join(root, "native-runtime", "libdrm_link.so"))
	if err != nil || linkTarget != "libdrm_client.so" {
		t.Fatalf("symlink = %q, err = %v", linkTarget, err)
	}

	// Second call must reuse the verified cache without any HTTP request.
	root2, err := installNativeRuntime(context.Background(), srv.Client(), "linux", dataDir, pin, nil)
	if err != nil {
		t.Fatalf("second installNativeRuntime: %v", err)
	}
	if root2 != root || hits.Load() != 1 {
		t.Fatalf("expected cached root %q with 1 hit, got %q with %d hits", root, root2, hits.Load())
	}
}

// An interrupted download resumes from the partial file via HTTP Range and
// prunes older runtime tags after activation.
func TestNativeRuntimeResumesPartialDownloadAndPrunesStale(t *testing.T) {
	payload, sum := buildFakeNativeRuntimeZip(t, "linux", false)
	split := len(payload) / 2
	var gotRange string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		if gotRange == "bytes="+strconv.Itoa(split)+"-" {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[split:])
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	baseDir := filepath.Join(dataDir, nativeRuntimeDirName)
	staleDir := filepath.Join(baseDir, "runtime-old")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	partPath := filepath.Join(baseDir, ".download-runtime-new.zip.part")
	if err := os.WriteFile(partPath, payload[:split], 0o644); err != nil {
		t.Fatal(err)
	}

	pin := NativeRuntimePin{
		Tag:    "runtime-new",
		Asset:  "native-runtime-linux-amd64.zip",
		URL:    srv.URL + "/native-runtime-linux-amd64.zip",
		SHA256: sum,
		Size:   int64(len(payload)),
	}
	if _, err := installNativeRuntime(context.Background(), srv.Client(), "linux", dataDir, pin, nil); err != nil {
		t.Fatalf("resumed installNativeRuntime: %v", err)
	}
	if gotRange != "bytes="+strconv.Itoa(split)+"-" {
		t.Fatalf("Range header = %q, want bytes=%d-", gotRange, split)
	}
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Fatalf("expected stale dir %q to be pruned", staleDir)
	}
	if _, err := os.Stat(partPath); !os.IsNotExist(err) {
		t.Fatalf("expected part file %q to be removed after unpack", partPath)
	}
}

// A corrupted archive whose SHA-256 does not match the pin is rejected and its
// partial file is cleaned up so no unverified binary can be unpacked.
func TestNativeRuntimeRejectsBadSHA256(t *testing.T) {
	payload, _ := buildFakeNativeRuntimeZip(t, "linux", false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	pin := NativeRuntimePin{
		Tag:    "runtime-bad",
		Asset:  "native-runtime-linux-amd64.zip",
		URL:    srv.URL + "/native-runtime-linux-amd64.zip",
		SHA256: strings.Repeat("0", 64),
		Size:   int64(len(payload)),
	}
	if _, err := installNativeRuntime(context.Background(), srv.Client(), "linux", dataDir, pin, nil); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	partPath := filepath.Join(dataDir, nativeRuntimeDirName, ".download-runtime-bad.zip.part")
	if _, err := os.Stat(partPath); !os.IsNotExist(err) {
		t.Fatalf("expected corrupted part file %q to be deleted", partPath)
	}
}

// Source.ensureNativeRuntime downloads the pinned runtime into DataDir on demand
// and localWrapperArtifactRoots picks it up dynamically even after earlier calls.
func TestSourceEnsureNativeRuntimeIntegration(t *testing.T) {
	payload, sum := buildFakeNativeRuntimeZip(t, "linux", false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	origGOOS, origGOARCH, origPin := nativeRuntimeGOOS, nativeRuntimeGOARCH, nativeRuntimePinFn
	nativeRuntimeGOOS, nativeRuntimeGOARCH = "linux", "amd64"
	nativeRuntimePinFn = func(goos, goarch string) (NativeRuntimePin, bool) {
		return NativeRuntimePin{
			Tag:    "runtime-src",
			Asset:  "native-runtime-linux-amd64.zip",
			URL:    srv.URL + "/native-runtime-linux-amd64.zip",
			SHA256: sum,
			Size:   int64(len(payload)),
		}, true
	}
	t.Cleanup(func() {
		nativeRuntimeGOOS, nativeRuntimeGOARCH, nativeRuntimePinFn = origGOOS, origGOARCH, origPin
	})
	t.Setenv("WRAPPERHOST_NATIVE_RUNTIME", "")
	t.Setenv("AMHELPER_NATIVE_RUNTIME", "")

	var sawActive atomic.Bool
	s := New(Options{
		DataDir: t.TempDir(),
		OnNativeRuntimeProgress: func(p NativeRuntimeProgress) {
			if p.Active {
				sawActive.Store(true)
			}
		},
	})
	defer s.Close()

	// Before download, localWrapperArtifactRoots has no runtime yet, while
	// accountLossless still reports true for a built-in account on a supported OS.
	_ = s.localWrapperArtifactRoots()
	if !s.accountLossless(accountEntry{Method: SignInMethodBuiltin}) {
		t.Fatal("expected accountLossless to report true when runtime can be downloaded")
	}

	if err := s.ensureNativeRuntime(context.Background()); err != nil {
		t.Fatalf("ensureNativeRuntime: %v", err)
	}
	if !sawActive.Load() {
		t.Fatal("expected progress callback to report active download")
	}
	roots := s.localWrapperArtifactRoots()
	if len(roots) == 0 || !isRegularFile(filepath.Join(roots[0], "native-runtime", "native-lite-server")) {
		t.Fatalf("localWrapperArtifactRoots did not return installed runtime: %v", roots)
	}
}
