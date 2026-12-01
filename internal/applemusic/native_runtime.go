package applemusic

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

const (
	// PinnedAMDLNativeLiteTag is the verified AMDL-Web/native-lite release tag
	// that Ringo downloads on demand for built-in Apple ID lossless playback.
	PinnedNativeLiteTag = "runtime-ea6afb51cae5"

	nativeRuntimeDirName = "native-runtime"
	nativeRuntimeReady   = ".ready"
)

// NativeRuntimePin identifies one verified native-lite runtime archive.
type NativeRuntimePin struct {
	Tag    string
	Asset  string
	URL    string
	SHA256 string
	Size   int64
}

// NativeRuntimeProgress reports progress while fetching and installing the
// built-in wrapper runtime.
type NativeRuntimeProgress struct {
	Active bool
	Phase  string // "downloading", "verifying", "unpacking"
	Done   int64
	Total  int64
}

var (
	nativeRuntimeGOOS   = runtime.GOOS
	nativeRuntimeGOARCH = runtime.GOARCH
	nativeRuntimePinFn  = defaultNativeRuntimePin
)

func defaultNativeRuntimePin(goos, goarch string) (NativeRuntimePin, bool) {
	const base = "https://github.com/AMDL-Web/native-lite/releases/download/" + PinnedNativeLiteTag + "/"
	switch goos + "-" + goarch {
	case "darwin-arm64":
		return NativeRuntimePin{
			Tag:    PinnedNativeLiteTag,
			Asset:  "native-runtime-darwin-arm64.zip",
			URL:    base + "native-runtime-darwin-arm64.zip",
			SHA256: "8d2bad8e2bc6adb4efbc34226c11f58af32f169f584495ed5fcad6cd3f527242",
			Size:   32862990,
		}, true
	case "linux-amd64":
		return NativeRuntimePin{
			Tag:    PinnedNativeLiteTag,
			Asset:  "native-runtime-linux-amd64.zip",
			URL:    base + "native-runtime-linux-amd64.zip",
			SHA256: "0c9e9e83b24df94407a08ddf428d60b5beb08caf63a048780da40ad14f6860df",
			Size:   30368817,
		}, true
	case "windows-amd64":
		return NativeRuntimePin{
			Tag:    PinnedNativeLiteTag,
			Asset:  "native-runtime-windows-amd64.zip",
			URL:    base + "native-runtime-windows-amd64.zip",
			SHA256: "073d92196e8ecfe2487702145c176f24710f5fcf8e9422f90a13bbf161930b66",
			Size:   32157658,
		}, true
	default:
		return NativeRuntimePin{}, false
	}
}

func currentNativeRuntimePin() (NativeRuntimePin, bool) {
	return nativeRuntimePinFn(nativeRuntimeGOOS, nativeRuntimeGOARCH)
}

func nativeRuntimeServerName(goos string) string {
	if goos == "windows" {
		return "native-lite-server.exe"
	}
	return "native-lite-server"
}

// installedNativeRuntimeRoot returns the root directory containing
// native-runtime/native-lite-server(.exe) inside dataDir when the pinned tag is
// already verified and ready.
func installedNativeRuntimeRoot(goos, dataDir string, pin NativeRuntimePin) string {
	if strings.TrimSpace(dataDir) == "" || pin.Tag == "" {
		return ""
	}
	root := filepath.Join(dataDir, nativeRuntimeDirName, pin.Tag)
	ready, err := os.ReadFile(filepath.Join(root, nativeRuntimeReady))
	if err != nil || strings.TrimSpace(string(ready)) != pin.SHA256 {
		return ""
	}
	srv := filepath.Join(root, "native-runtime", nativeRuntimeServerName(goos))
	if !isRegularFile(srv) {
		return ""
	}
	return root
}

type nativeInstallCall struct {
	done chan struct{}
	root string
	err  error
}

type nativeRuntimeInstaller struct {
	mu   sync.Mutex
	call *nativeInstallCall
}

func (s *Source) canInstallNativeRuntime() bool {
	if strings.TrimSpace(s.dataDir) == "" {
		return false
	}
	_, ok := currentNativeRuntimePin()
	return ok
}

func (s *Source) setNativeRuntimeProgress(p NativeRuntimeProgress) {
	s.nativeProgressMu.Lock()
	s.nativeProgress = p
	cb := s.onNativeRuntimeProgress
	s.nativeProgressMu.Unlock()
	if cb != nil {
		cb(p)
	}
}

// NativeRuntimeProgress returns the current on-demand runtime download state.
func (s *Source) NativeRuntimeProgress() NativeRuntimeProgress {
	s.nativeProgressMu.Lock()
	defer s.nativeProgressMu.Unlock()
	return s.nativeProgress
}

// ensureNativeRuntime makes sure the local wrapper runtime artifacts are
// available, downloading and verifying the pinned archive into DataDir on
// demand when no bundled or cached copy exists.
func (s *Source) ensureNativeRuntime(ctx context.Context) error {
	// If already bundled (e.g. local dev/testing) or set via env, nothing to fetch.
	if os.Getenv("WRAPPERHOST_NATIVE_RUNTIME") != "" || os.Getenv("AMHELPER_NATIVE_RUNTIME") != "" {
		return nil
	}
	if dir, _ := findBundledNativeRuntime(wrapperArtifactRoots()); dir != "" {
		return nil
	}
	pin, ok := currentNativeRuntimePin()
	if !ok {
		return nil
	}
	if strings.TrimSpace(s.dataDir) == "" {
		return errors.New("data directory is required to install built-in wrapper runtime")
	}
	if installedNativeRuntimeRoot(nativeRuntimeGOOS, s.dataDir, pin) != "" {
		return nil
	}

	s.nativeInstall.mu.Lock()
	if call := s.nativeInstall.call; call != nil {
		s.nativeInstall.mu.Unlock()
		select {
		case <-call.done:
			return call.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	call := &nativeInstallCall{done: make(chan struct{})}
	s.nativeInstall.call = call
	s.nativeInstall.mu.Unlock()

	go func() {
		defer close(call.done)
		// Use s.ctx so a caller cancelling doesn't discard partial progress,
		// while still stopping when the Source itself closes.
		root, err := installNativeRuntime(s.ctx, s.client, nativeRuntimeGOOS, s.dataDir, pin, func(p NativeRuntimeProgress) {
			s.setNativeRuntimeProgress(p)
		})
		s.setNativeRuntimeProgress(NativeRuntimeProgress{Active: false})
		call.root, call.err = root, err

		s.nativeInstall.mu.Lock()
		if s.nativeInstall.call == call {
			s.nativeInstall.call = nil
		}
		s.nativeInstall.mu.Unlock()
	}()

	select {
	case <-call.done:
		return call.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func installNativeRuntime(
	ctx context.Context,
	client *http.Client,
	goos, dataDir string,
	pin NativeRuntimePin,
	report func(NativeRuntimeProgress),
) (string, error) {
	if report == nil {
		report = func(NativeRuntimeProgress) {}
	}
	if root := installedNativeRuntimeRoot(goos, dataDir, pin); root != "" {
		return root, nil
	}
	if client == nil {
		client = http.DefaultClient
	}
	baseDir := filepath.Join(dataDir, nativeRuntimeDirName)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return "", fmt.Errorf("create native-runtime dir: %w", err)
	}

	partPath := filepath.Join(baseDir, ".download-"+pin.Tag+".zip.part")
	if err := downloadNativeRuntimeZip(ctx, client, pin, partPath, report); err != nil {
		return "", err
	}

	report(NativeRuntimeProgress{Active: true, Phase: "verifying", Done: pin.Size, Total: pin.Size})
	if err := verifyFileSHA256(partPath, pin.SHA256, pin.Size); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}

	report(NativeRuntimeProgress{Active: true, Phase: "unpacking", Done: pin.Size, Total: pin.Size})
	staging, err := os.MkdirTemp(baseDir, ".staging-"+pin.Tag+"-*")
	if err != nil {
		return "", fmt.Errorf("create staging dir: %w", err)
	}
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = os.RemoveAll(staging)
		}
	}()

	if err := unzipNativeRuntime(partPath, staging); err != nil {
		return "", err
	}
	srv := filepath.Join(staging, "native-runtime", nativeRuntimeServerName(goos))
	if !isRegularFile(srv) {
		return "", fmt.Errorf("downloaded archive is missing %s", nativeRuntimeServerName(goos))
	}
	if err := os.WriteFile(filepath.Join(staging, nativeRuntimeReady), []byte(pin.SHA256+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("mark native-runtime ready: %w", err)
	}

	target := filepath.Join(baseDir, pin.Tag)
	if installedNativeRuntimeRoot(goos, dataDir, pin) == "" {
		_ = os.RemoveAll(target)
	}
	if err := os.Rename(staging, target); err != nil {
		if installedNativeRuntimeRoot(goos, dataDir, pin) != "" {
			_ = os.Remove(partPath)
			return target, nil
		}
		return "", fmt.Errorf("activate native-runtime: %w", err)
	}
	cleanupStaging = false
	_ = os.Remove(partPath)
	pruneStaleNativeRuntimes(baseDir, pin.Tag)
	return target, nil
}

func downloadNativeRuntimeZip(
	ctx context.Context,
	client *http.Client,
	pin NativeRuntimePin,
	partPath string,
	report func(NativeRuntimeProgress),
) error {
	var offset int64
	if st, err := os.Stat(partPath); err == nil {
		offset = st.Size()
		if pin.Size > 0 && offset == pin.Size {
			report(NativeRuntimeProgress{Active: true, Phase: "downloading", Done: offset, Total: pin.Size})
			return nil
		}
		if pin.Size > 0 && offset > pin.Size {
			offset = 0
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pin.URL, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	switch {
	case offset > 0 && resp.StatusCode == http.StatusPartialContent:
		flags |= os.O_APPEND
	case resp.StatusCode == http.StatusOK:
		offset = 0
		flags |= os.O_TRUNC
	case offset > 0 && resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && pin.Size > 0 && offset == pin.Size:
		return nil
	default:
		return fmt.Errorf("download %s: HTTP %s", pin.Asset, resp.Status)
	}

	f, err := os.OpenFile(partPath, flags, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	total := pin.Size
	if total <= 0 && resp.ContentLength > 0 {
		total = offset + resp.ContentLength
	}
	done := offset
	report(NativeRuntimeProgress{Active: true, Phase: "downloading", Done: done, Total: total})

	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			report(NativeRuntimeProgress{Active: true, Phase: "downloading", Done: done, Total: total})
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	return f.Close()
}

func verifyFileSHA256(path, wantSHA256 string, wantSize int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	if wantSize > 0 && n != wantSize {
		return fmt.Errorf("native-runtime size mismatch: got %d, want %d", n, wantSize)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, wantSHA256) {
		return fmt.Errorf("native-runtime sha256 mismatch: got %s, want %s", got, wantSHA256)
	}
	return nil
}

func unzipNativeRuntime(zipPath, dstDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open native-runtime archive: %w", err)
	}
	defer r.Close()

	cleanDst := filepath.Clean(dstDir)
	for _, zf := range r.File {
		rel := filepath.Clean(filepath.FromSlash(zf.Name))
		if rel == "." || rel == "" {
			continue
		}
		if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("unsafe path in archive: %s", zf.Name)
		}
		target := filepath.Join(cleanDst, rel)

		mode := zf.Mode()
		if mode&os.ModeSymlink != 0 {
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			linkBytes, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(string(linkBytes), target); err != nil {
				return err
			}
			continue
		}
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		perm := mode.Perm()
		if perm == 0 {
			perm = 0o644
		}
		// Ensure binaries and shared libraries remain executable when zip
		// metadata omits Unix mode bits (e.g. Windows-created archives).
		base := filepath.Base(target)
		if base == "native-lite-server" || base == "wrapper-main" || strings.HasSuffix(base, ".so") || strings.HasSuffix(base, ".dylib") {
			perm |= 0o755
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func pruneStaleNativeRuntimes(baseDir, keepTag string) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if name == keepTag || strings.HasPrefix(name, ".download-") {
			continue
		}
		if e.IsDir() {
			_ = os.RemoveAll(filepath.Join(baseDir, name))
		}
	}
}
