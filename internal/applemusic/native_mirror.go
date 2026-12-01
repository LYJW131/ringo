package applemusic

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// nativeMirrorGOOS is the platform mirrorNativeRuntime checks; tests swap it
// to exercise the Windows mirroring path on Linux and macOS.
var nativeMirrorGOOS = runtime.GOOS

const (
	nativeMirrorCacheDir = "native-runtime-cache"
	nativeMirrorReady    = ".ready"
)

// mirrorNativeRuntime copies the bundled native-runtime directory out of the
// install folder into dataDir on Windows so native-lite-server.exe never holds
// open handles or a working directory inside the install tree. Windows forbids
// renaming an in-use directory, which would otherwise break MyGo's in-place
// self-update while the local lossless wrapper is active.
func mirrorNativeRuntime(goos, dataDir string, roots []string) []string {
	if goos != "windows" || strings.TrimSpace(dataDir) == "" || len(roots) == 0 {
		return roots
	}
	srcRuntime, serverName := findCompatibleBundledNativeRuntime(roots)
	if srcRuntime == "" {
		return roots
	}
	cacheRoot := filepath.Join(dataDir, nativeMirrorCacheDir)
	if sameOrInside(srcRuntime, cacheRoot) {
		return roots
	}

	hash, err := hashDirectory(srcRuntime)
	if err != nil {
		log.Printf("applemusic: hashing native-runtime for update-safe mirror: %v", err)
		return roots
	}
	dstRoot := filepath.Join(cacheRoot, hash)
	dstRuntime := filepath.Join(dstRoot, "native-runtime")
	readyFile := filepath.Join(dstRoot, nativeMirrorReady)

	if isRegularFile(readyFile) && isRegularFile(filepath.Join(dstRuntime, serverName)) {
		pruneStaleMirrors(cacheRoot, hash)
		return prependUniqueRoot(dstRoot, roots)
	}

	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		log.Printf("applemusic: creating native-runtime cache dir: %v", err)
		return roots
	}
	staging, err := os.MkdirTemp(cacheRoot, ".staging-*")
	if err != nil {
		log.Printf("applemusic: staging native-runtime mirror: %v", err)
		return roots
	}
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = os.RemoveAll(staging)
		}
	}()

	if err := copyDirectory(srcRuntime, filepath.Join(staging, "native-runtime")); err != nil {
		log.Printf("applemusic: copying native-runtime mirror: %v", err)
		return roots
	}
	if err := os.WriteFile(filepath.Join(staging, nativeMirrorReady), []byte(hash+"\n"), 0o644); err != nil {
		log.Printf("applemusic: marking native-runtime mirror ready: %v", err)
		return roots
	}
	// Remove an incomplete target without .ready before moving the staged copy
	// into place.
	if !isRegularFile(readyFile) {
		_ = os.RemoveAll(dstRoot)
	}
	if err := os.Rename(staging, dstRoot); err != nil {
		if isRegularFile(readyFile) && isRegularFile(filepath.Join(dstRuntime, serverName)) {
			pruneStaleMirrors(cacheRoot, hash)
			return prependUniqueRoot(dstRoot, roots)
		}
		log.Printf("applemusic: activating native-runtime mirror: %v", err)
		return roots
	}
	cleanupStaging = false
	pruneStaleMirrors(cacheRoot, hash)
	return prependUniqueRoot(dstRoot, roots)
}

func findCompatibleBundledNativeRuntime(roots []string) (dir, serverName string) {
	candidates := []string{"native-lite-server.exe", "native-lite-server"}
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		rt := filepath.Join(root, "native-runtime")
		for _, name := range candidates {
			if isCompatibleBundledNativeRuntime(rt, name) {
				return rt, name
			}
		}
	}
	return "", ""
}

func isRegularFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

func sameOrInside(path, parent string) bool {
	p, err1 := filepath.Abs(path)
	base, err2 := filepath.Abs(parent)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func prependUniqueRoot(first string, rest []string) []string {
	out := make([]string, 0, len(rest)+1)
	out = append(out, first)
	cleanFirst := filepath.Clean(first)
	for _, r := range rest {
		if filepath.Clean(r) == cleanFirst {
			continue
		}
		out = append(out, r)
	}
	return out
}

func hashDirectory(root string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		if d.IsDir() {
			_, _ = io.WriteString(h, "D\x00"+slashRel+"\x00")
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_, _ = io.WriteString(h, "L\x00"+slashRel+"\x00"+target+"\x00")
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		_, _ = io.WriteString(h, "F\x00"+slashRel+"\x00"+strconv.FormatInt(info.Size(), 10)+"\x00")
		return hashFileInto(h, path)
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

func hashFileInto(w io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func copyDirectory(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, target)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		return copyFile(path, target, mode)
	})
}

func copyFile(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", dst, err)
	}
	return nil
}

func pruneStaleMirrors(cacheRoot, keep string) {
	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if name == keep || strings.HasPrefix(name, ".staging-") {
			continue
		}
		_ = os.RemoveAll(filepath.Join(cacheRoot, name))
	}
}
