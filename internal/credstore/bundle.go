package credstore

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/account"
)

const (
	MaxBundleZipBytes  = 2 << 20
	MaxBundleFileBytes = 1 << 20
	MaxBundleEntries   = 16
)

// PackAccountBundle encodes validated plaintext device.json, session.json,
// optional identity.json, and optional IC-Info.sids payloads into a ZIP archive.
func PackAccountBundle(files amcore.AccountFiles) ([]byte, error) {
	if err := validatePlaintextBundleFiles(files); err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries := []struct {
		name string
		data []byte
	}{
		{name: "device.json", data: files.DeviceJSON},
		{name: "session.json", data: files.SessionJSON},
	}
	if len(bytes.TrimSpace(files.IdentityJSON)) > 0 {
		entries = append(entries, struct {
			name string
			data []byte
		}{name: "identity.json", data: files.IdentityJSON})
	}
	if len(files.SIDS) > 0 {
		entries = append(entries, struct {
			name string
			data []byte
		}{name: "IC-Info.sids", data: files.SIDS})
	}
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: zip.Deflate,
		}
		hdr.SetMode(0o600)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, fmt.Errorf("credstore: pack %s: %w", e.name, err)
		}
		if _, err := w.Write(e.data); err != nil {
			_ = zw.Close()
			return nil, fmt.Errorf("credstore: write %s: %w", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("credstore: finalize bundle zip: %w", err)
	}
	if buf.Len() > MaxBundleZipBytes {
		return nil, fmt.Errorf("credstore: packed bundle exceeds %d bytes", MaxBundleZipBytes)
	}
	return buf.Bytes(), nil
}

// UnpackAccountBundleZip extracts plaintext device.json, session.json (or
// store.json alias), optional identity.json, and optional IC-Info.sids from a
// ZIP archive with strict Zip Slip, symlink, entry-count, and size limits.
func UnpackAccountBundleZip(raw []byte) (amcore.AccountFiles, error) {
	if len(raw) == 0 {
		return amcore.AccountFiles{}, errors.New("credstore: credential bundle zip is empty")
	}
	if len(raw) > MaxBundleZipBytes {
		return amcore.AccountFiles{}, fmt.Errorf("credstore: credential bundle zip exceeds %d bytes", MaxBundleZipBytes)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return amcore.AccountFiles{}, fmt.Errorf("credstore: invalid credential bundle zip: %w", err)
	}
	if len(zr.File) > MaxBundleEntries {
		return amcore.AccountFiles{}, fmt.Errorf("credstore: credential bundle has too many entries (%d > %d)", len(zr.File), MaxBundleEntries)
	}

	var (
		out             amcore.AccountFiles
		seenDevice      bool
		seenSession     bool
		seenStore       bool
		seenIdentity    bool
		seenSIDS        bool
		havePrefix      bool
		commonPrefix    string
		totalDecompSize int64
	)

	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return amcore.AccountFiles{}, fmt.Errorf("credstore: symlink entry %q is not allowed in credential bundle", f.Name)
		}
		prefix, base, isDir, err := parseBundleEntryPath(f.Name, f.FileInfo().IsDir())
		if err != nil {
			return amcore.AccountFiles{}, err
		}
		if isDir {
			continue
		}
		if !havePrefix {
			havePrefix = true
			commonPrefix = prefix
		} else if prefix != commonPrefix {
			return amcore.AccountFiles{}, fmt.Errorf("credstore: inconsistent directory layout in credential bundle (%q)", f.Name)
		}

		data, err := readZipEntryBounded(f, &totalDecompSize)
		if err != nil {
			return amcore.AccountFiles{}, err
		}

		switch base {
		case "device.json":
			if seenDevice {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate device.json in credential bundle")
			}
			seenDevice = true
			out.DeviceJSON = data
		case "session.json":
			if seenSession {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate session.json in credential bundle")
			}
			if seenStore {
				return amcore.AccountFiles{}, errors.New("credstore: ambiguous credential bundle contains both session.json and store.json")
			}
			seenSession = true
			out.SessionJSON = data
		case "store.json":
			if seenStore {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate store.json in credential bundle")
			}
			if seenSession {
				return amcore.AccountFiles{}, errors.New("credstore: ambiguous credential bundle contains both session.json and store.json")
			}
			seenStore = true
			out.SessionJSON = data
		case "identity.json":
			if seenIdentity {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate identity.json in credential bundle")
			}
			seenIdentity = true
			out.IdentityJSON = data
		case "IC-Info.sids":
			if seenSIDS {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate IC-Info.sids in credential bundle")
			}
			seenSIDS = true
			out.SIDS = data
		default:
			return amcore.AccountFiles{}, fmt.Errorf("credstore: unexpected file %q in credential bundle", f.Name)
		}
	}

	if err := validatePlaintextBundleFiles(out); err != nil {
		return amcore.AccountFiles{}, err
	}
	return out, nil
}

// UnpackAccountBundlePaths reads either a single .zip archive or 2-4 raw
// credential files (device.json, session.json/store.json, optional
// identity.json, optional IC-Info.sids).
func UnpackAccountBundlePaths(paths []string) (amcore.AccountFiles, error) {
	if len(paths) == 0 {
		return amcore.AccountFiles{}, errors.New("credstore: no credential files selected")
	}
	if len(paths) == 1 {
		p := paths[0]
		if !strings.EqualFold(filepath.Ext(p), ".zip") {
			return amcore.AccountFiles{}, errors.New("credstore: select a .zip credential bundle or both device.json and session.json")
		}
		raw, err := readFileBounded(p, MaxBundleZipBytes)
		if err != nil {
			return amcore.AccountFiles{}, err
		}
		return UnpackAccountBundleZip(raw)
	}
	if len(paths) > 4 {
		return amcore.AccountFiles{}, fmt.Errorf("credstore: select 1 .zip bundle or 2-4 credential files (got %d)", len(paths))
	}

	var (
		out          amcore.AccountFiles
		seenDevice   bool
		seenSession  bool
		seenStore    bool
		seenIdentity bool
		seenSIDS     bool
	)
	for _, p := range paths {
		base := filepath.Base(p)
		switch base {
		case "device.json", "session.json", "store.json", "identity.json", "IC-Info.sids":
		default:
			return amcore.AccountFiles{}, fmt.Errorf("credstore: unexpected credential file %q", base)
		}
		data, err := readFileBounded(p, MaxBundleFileBytes)
		if err != nil {
			return amcore.AccountFiles{}, err
		}
		switch base {
		case "device.json":
			if seenDevice {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate device.json selected")
			}
			seenDevice = true
			out.DeviceJSON = data
		case "session.json":
			if seenSession {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate session.json selected")
			}
			if seenStore {
				return amcore.AccountFiles{}, errors.New("credstore: cannot select both session.json and store.json")
			}
			seenSession = true
			out.SessionJSON = data
		case "store.json":
			if seenStore {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate store.json selected")
			}
			if seenSession {
				return amcore.AccountFiles{}, errors.New("credstore: cannot select both session.json and store.json")
			}
			seenStore = true
			out.SessionJSON = data
		case "identity.json":
			if seenIdentity {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate identity.json selected")
			}
			seenIdentity = true
			out.IdentityJSON = data
		case "IC-Info.sids":
			if seenSIDS {
				return amcore.AccountFiles{}, errors.New("credstore: duplicate IC-Info.sids selected")
			}
			seenSIDS = true
			out.SIDS = data
		}
	}
	if err := validatePlaintextBundleFiles(out); err != nil {
		return amcore.AccountFiles{}, err
	}
	return out, nil
}

// ResolveWrapperDir locates a wrapper / native-lite account data folder when
// the listener selects either the data folder itself or a parent directory
// containing data/ or rootfs/data/.
func ResolveWrapperDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	hasMarker := func(candidate string) bool {
		for _, name := range []string{"IC-Info.sids", "account.db", "device.db", "store.db"} {
			if info, err := os.Stat(filepath.Join(candidate, name)); err == nil && !info.IsDir() {
				return true
			}
		}
		return false
	}
	if hasMarker(dir) {
		return dir
	}
	for _, sub := range []string{"data", filepath.Join("rootfs", "data")} {
		cand := filepath.Join(dir, sub)
		if info, err := os.Stat(cand); err == nil && info.IsDir() && hasMarker(cand) {
			return cand
		}
	}
	return dir
}

func parseBundleEntryPath(name string, infoIsDir bool) (prefix, base string, isDir bool, err error) {
	if name == "" {
		return "", "", false, errors.New("credstore: empty entry name in credential bundle")
	}
	if strings.ContainsRune(name, '\\') || strings.ContainsRune(name, 0) {
		return "", "", false, fmt.Errorf("credstore: unsafe entry path %q in credential bundle", name)
	}
	if strings.HasPrefix(name, "/") {
		return "", "", false, fmt.Errorf("credstore: absolute path %q is not allowed in credential bundle", name)
	}
	if len(name) >= 2 && name[1] == ':' && ((name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z')) {
		return "", "", false, fmt.Errorf("credstore: drive-prefixed path %q is not allowed in credential bundle", name)
	}

	trailingSlash := strings.HasSuffix(name, "/")
	trimmed := strings.TrimSuffix(name, "/")
	if trimmed == "" {
		return "", "", false, fmt.Errorf("credstore: unsafe entry path %q in credential bundle", name)
	}
	parts := strings.Split(trimmed, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", "", false, fmt.Errorf("credstore: unsafe path traversal %q in credential bundle", name)
		}
		if len(seg) >= 2 && seg[1] == ':' {
			return "", "", false, fmt.Errorf("credstore: unsafe path segment %q in credential bundle", name)
		}
	}

	if infoIsDir || trailingSlash {
		if len(parts) > 1 {
			return "", "", false, fmt.Errorf("credstore: nested directory %q exceeds single folder depth", name)
		}
		return parts[0], "", true, nil
	}

	switch len(parts) {
	case 1:
		return "", parts[0], false, nil
	case 2:
		return parts[0], parts[1], false, nil
	default:
		return "", "", false, fmt.Errorf("credstore: entry %q exceeds single nested directory depth", name)
	}
}

func readZipEntryBounded(f *zip.File, totalDecompSize *int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("credstore: open %s: %w", f.Name, err)
	}
	defer rc.Close()

	remaining := int64(MaxBundleZipBytes) - *totalDecompSize
	if remaining < 0 {
		remaining = 0
	}
	limit := min(int64(MaxBundleFileBytes), remaining)
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, fmt.Errorf("credstore: read %s: %w", f.Name, err)
	}
	if int64(len(data)) > int64(MaxBundleFileBytes) {
		return nil, fmt.Errorf("credstore: entry %q exceeds %d byte per-file limit", f.Name, MaxBundleFileBytes)
	}
	if *totalDecompSize+int64(len(data)) > int64(MaxBundleZipBytes) {
		return nil, fmt.Errorf("credstore: decompressed bundle exceeds %d byte limit", MaxBundleZipBytes)
	}
	*totalDecompSize += int64(len(data))
	return data, nil
}

func readFileBounded(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("credstore: open %s: %w", filepath.Base(path), err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("credstore: read %s: %w", filepath.Base(path), err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("credstore: %s exceeds %d byte limit", filepath.Base(path), maxBytes)
	}
	return data, nil
}

func validatePlaintextBundleFiles(files amcore.AccountFiles) error {
	if len(bytes.TrimSpace(files.DeviceJSON)) == 0 {
		return errors.New("credstore: credential bundle is missing device.json")
	}
	if len(bytes.TrimSpace(files.SessionJSON)) == 0 {
		return errors.New("credstore: credential bundle is missing session.json")
	}
	if len(files.DeviceJSON) > MaxBundleFileBytes || len(files.SessionJSON) > MaxBundleFileBytes ||
		len(files.IdentityJSON) > MaxBundleFileBytes || len(files.SIDS) > MaxBundleFileBytes {
		return fmt.Errorf("credstore: credential file exceeds %d byte limit", MaxBundleFileBytes)
	}
	totalUncompressed := int64(len(files.DeviceJSON)) + int64(len(files.SessionJSON)) + int64(len(files.IdentityJSON)) + int64(len(files.SIDS))
	if totalUncompressed > MaxBundleZipBytes {
		return fmt.Errorf("credstore: credential bundle uncompressed size exceeds %d byte limit", MaxBundleZipBytes)
	}
	if account.IsEncryptedEnvelope(files.DeviceJSON) || account.IsEncryptedEnvelope(files.SessionJSON) ||
		(len(files.IdentityJSON) > 0 && account.IsEncryptedEnvelope(files.IdentityJSON)) {
		return errors.New("credstore: credential bundle must contain plaintext JSON, not encrypted envelopes")
	}
	return nil
}
