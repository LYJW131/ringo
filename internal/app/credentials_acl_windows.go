//go:build windows

package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func ownerOnlySecurityDescriptor() (*windows.SECURITY_DESCRIPTOR, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("resolve current Windows user SID: %w", err)
	}
	sidStr := u.User.Sid.String()
	runtime.KeepAlive(u)
	// D:P(...) sets SE_DACL_PRESENT | SE_DACL_PROTECTED so NTFS creates the
	// file atomically with a single owner-only FILE_ALL_ACCESS ACE and zero
	// inherited parent ACEs from creation time. SecurityDescriptorFromString
	// returns a pointer-aligned self-relative SECURITY_DESCRIPTOR on the Go heap.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + sidStr + ")")
	if err != nil {
		return nil, fmt.Errorf("build protected owner-only security descriptor: %w", err)
	}
	return sd, nil
}

func splitPrivateTempPattern(pattern string) (prefix, suffix string, err error) {
	if strings.ContainsAny(pattern, `/\`) {
		return "", "", errors.New("pattern contains path separator")
	}
	if pos := strings.LastIndexByte(pattern, '*'); pos != -1 {
		return pattern[:pos], pattern[pos+1:], nil
	}
	return pattern, "", nil
}

// createPrivateTempFile atomically creates a brand-new temporary file in dir
// with a protected owner-only DACL attached at creation time so no plaintext
// bytes are ever exposed to other local Windows users.
func createPrivateTempFile(dir, pattern string) (*os.File, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	prefix, suffix, err := splitPrivateTempPattern(pattern)
	if err != nil {
		return nil, &os.PathError{Op: "createtemp", Path: pattern, Err: err}
	}
	sd, err := ownerOnlySecurityDescriptor()
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
		InheritHandle:      0,
	}

	const maxAttempts = 10000
	var rnd [8]byte
	for range maxAttempts {
		if _, err := rand.Read(rnd[:]); err != nil {
			return nil, fmt.Errorf("generate private temp filename: %w", err)
		}
		name := filepath.Join(dir, prefix+hex.EncodeToString(rnd[:])+suffix)
		namePtr, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return nil, &os.PathError{Op: "open", Path: name, Err: err}
		}
		h, err := windows.CreateFile(
			namePtr,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
			&sa,
			windows.CREATE_NEW,
			windows.FILE_ATTRIBUTE_NORMAL,
			0,
		)
		runtime.KeepAlive(sd)
		if err == nil {
			return os.NewFile(uintptr(h), name), nil
		}
		if errors.Is(err, windows.ERROR_FILE_EXISTS) || errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			continue
		}
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return nil, &os.PathError{Op: "createtemp", Path: filepath.Join(dir, pattern), Err: os.ErrExist}
}
