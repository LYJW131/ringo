package credstore

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/account"
)

type memVault struct {
	mode   ProtectionMode
	scope  string
	keys   map[string][]byte
	getErr error
	addErr error
}

func (v *memVault) Mode() ProtectionMode { return v.mode }
func (v *memVault) Scope() string        { return v.scope }

func (v *memVault) Get(key string) ([]byte, error) {
	if v.getErr != nil {
		return nil, v.getErr
	}
	b, ok := v.keys[key]
	if !ok {
		return nil, ErrSecretNotFound
	}
	return bytes.Clone(b), nil
}

func (v *memVault) Create(key string, value []byte) error {
	if v.addErr != nil {
		return v.addErr
	}
	if _, ok := v.keys[key]; ok {
		return ErrAlreadyExists
	}
	if v.keys == nil {
		v.keys = map[string][]byte{}
	}
	v.keys[key] = bytes.Clone(value)
	return nil
}

func (v *memVault) Delete(key string) error {
	delete(v.keys, key)
	return nil
}

// Seal and Open encrypt credentials into an envelope recognized by amcore and
// detect key mismatches, tampering, and truncated envelopes without clobbering.
func TestStoreSealOpenAndProtection(t *testing.T) {
	v := &memVault{mode: ModeLinuxSecretService, scope: "ringo.test"}
	st, err := Open(OpenOptions{StateDir: t.TempDir(), Vault: v})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got := st.Status(); !got.Encrypted || got.Mode != ModeLinuxSecretService {
		t.Fatalf("status = %+v, want encrypted linux_secret_service", got)
	}

	plain := []byte(`{"dsid":"123","musicToken":"secret"}`)
	sealed, err := st.Codec().Seal("session.json", plain)
	if err != nil {
		t.Fatal(err)
	}
	if !account.IsEncryptedEnvelope(sealed) {
		t.Fatalf("sealed payload not recognized as encrypted envelope: %s", sealed)
	}
	if bytes.Contains(sealed, []byte("secret")) {
		t.Fatal("plaintext leaked into sealed envelope")
	}

	got, err := st.Codec().Open("session.json", sealed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("opened = %q, want %q", got, plain)
	}

	// Wrong purpose (AAD mismatch) must fail as corrupt.
	if _, err := st.Codec().Open("device.json", sealed); !errors.Is(err, account.ErrCredentialCorrupt) {
		t.Fatalf("wrong purpose err = %v, want ErrCredentialCorrupt", err)
	}

	// Truncated envelope marker must fail as corrupt instead of plaintext.
	if _, err := st.Codec().Open("session.json", []byte(`{"$amdl_enc":1,"ct":"abc`)); !errors.Is(err, account.ErrCredentialCorrupt) {
		t.Fatalf("truncated envelope err = %v, want ErrCredentialCorrupt", err)
	}

	// Plaintext still passes through cleanly for first-boot migration.
	if pass, err := st.Codec().Open("session.json", plain); err != nil || !bytes.Equal(pass, plain) {
		t.Fatalf("plaintext passthrough = (%q, %v)", pass, err)
	}

	// Different KEK must fail with ErrCredentialLocked.
	otherKey := hex.EncodeToString(bytes.Repeat([]byte{0x42}, 32))
	st2, err := Open(OpenOptions{Env: []string{envCredentialsKey + "=" + otherKey}})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if _, err := st2.Codec().Open("session.json", sealed); !errors.Is(err, account.ErrCredentialLocked) {
		t.Fatalf("mismatched key err = %v, want ErrCredentialLocked", err)
	}

	// Unavailable vault degrades to file_0600 and still refuses sealed files.
	degraded, err := Open(OpenOptions{
		StateDir: t.TempDir(),
		Vault:    &memVault{mode: ModeKeychainDataProtection, getErr: errors.ErrUnsupported},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := degraded.Status(); s.Encrypted || s.Mode != ModeFile0600 || s.DegradedReason != "vault_unsupported" {
		t.Fatalf("degraded status = %+v", s)
	}
	if _, err := degraded.Codec().Open("session.json", sealed); !errors.Is(err, account.ErrCredentialLocked) {
		t.Fatalf("degraded open err = %v, want ErrCredentialLocked", err)
	}
}

// Account bundle ZIP and raw-file packing round-trips plaintext credentials
// including optional IC-Info.sids while rejecting Zip Slip and encrypted inputs.
func TestAccountBundleRoundTripAndValidation(t *testing.T) {
	in := amcore.AccountFiles{
		DeviceJSON:   []byte(`{"guid":"G1"}`),
		SessionJSON:  []byte(`{"dsid":"42"}`),
		IdentityJSON: []byte(`{"accountId":"a1"}`),
		SIDS:         []byte("sids-binary"),
	}
	rawZip, err := PackAccountBundle(in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := UnpackAccountBundleZip(rawZip)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.DeviceJSON, in.DeviceJSON) || !bytes.Equal(got.SessionJSON, in.SessionJSON) ||
		!bytes.Equal(got.IdentityJSON, in.IdentityJSON) || !bytes.Equal(got.SIDS, in.SIDS) {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	// Unpack from raw files including store.json alias and IC-Info.sids.
	dir := t.TempDir()
	devPath := filepath.Join(dir, "device.json")
	sessPath := filepath.Join(dir, "session.json")
	storePath := filepath.Join(dir, "store.json")
	identPath := filepath.Join(dir, "identity.json")
	sidsPath := filepath.Join(dir, "IC-Info.sids")
	_ = os.WriteFile(devPath, in.DeviceJSON, 0o600)
	_ = os.WriteFile(sessPath, in.SessionJSON, 0o600)
	_ = os.WriteFile(storePath, in.SessionJSON, 0o600)
	_ = os.WriteFile(identPath, in.IdentityJSON, 0o600)
	_ = os.WriteFile(sidsPath, in.SIDS, 0o600)
	rawGot, err := UnpackAccountBundlePaths([]string{devPath, storePath, sidsPath})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawGot.SessionJSON, in.SessionJSON) || !bytes.Equal(rawGot.SIDS, in.SIDS) {
		t.Fatalf("raw unpack mismatch: %+v", rawGot)
	}
	rawFour, err := UnpackAccountBundlePaths([]string{devPath, sessPath, identPath, sidsPath})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawFour.IdentityJSON, in.IdentityJSON) || !bytes.Equal(rawFour.SIDS, in.SIDS) {
		t.Fatalf("raw 4-file unpack mismatch: %+v", rawFour)
	}
	// Reject ambiguous selection containing both session.json and store.json.
	if _, err := UnpackAccountBundlePaths([]string{devPath, sessPath, storePath}); err == nil {
		t.Fatal("accepted ambiguous session.json and store.json")
	}

	// Reject Zip Slip paths.
	var bad bytes.Buffer
	zw := zip.NewWriter(&bad)
	w, _ := zw.Create("../device.json")
	_, _ = w.Write(in.DeviceJSON)
	_ = zw.Close()
	if _, err := UnpackAccountBundleZip(bad.Bytes()); err == nil {
		t.Fatal("accepted Zip Slip traversal entry")
	}

	// Reject symlink entries inside ZIP bundles.
	var sym bytes.Buffer
	zwSym := zip.NewWriter(&sym)
	hdr := &zip.FileHeader{Name: "device.json", Method: zip.Deflate}
	hdr.SetMode(os.ModeSymlink | 0o777)
	sw, _ := zwSym.CreateHeader(hdr)
	_, _ = sw.Write(in.DeviceJSON)
	sw2, _ := zwSym.Create("session.json")
	_, _ = sw2.Write(in.SessionJSON)
	_ = zwSym.Close()
	if _, err := UnpackAccountBundleZip(sym.Bytes()); err == nil {
		t.Fatal("accepted symlink entry in bundle")
	}

	// Reject encrypted envelopes inside export bundles.
	if _, err := PackAccountBundle(amcore.AccountFiles{
		DeviceJSON:  []byte(`{"$amdl_enc":1,"ct":"AAAA"}`),
		SessionJSON: in.SessionJSON,
	}); err == nil {
		t.Fatal("packed encrypted envelope as plaintext bundle")
	}
}

// aliasingVault retains and returns caller-owned byte slices without cloning
// to catch in-place zeroing or slice aliasing inside Open and Close.
type aliasingVault struct {
	mu    sync.Mutex
	mode  ProtectionMode
	items map[string][]byte
}

func (v *aliasingVault) Mode() ProtectionMode { return v.mode }

func (v *aliasingVault) Get(key string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, ok := v.items[key]
	if !ok {
		return nil, ErrSecretNotFound
	}
	return b, nil
}

func (v *aliasingVault) Create(key string, value []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, exists := v.items[key]; exists {
		return ErrAlreadyExists
	}
	v.items[key] = value
	return nil
}

func (v *aliasingVault) Delete(key string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.items, key)
	return nil
}

// Open and Close must never zero or mutate KEK byte slices owned by the vault
// across Create, Get, and invalid-length paths (regression for KEK aliasing).
func TestOpenDoesNotMutateAliasedVaultSlice(t *testing.T) {
	t.Parallel()
	vault := &aliasingVault{mode: ModeLinuxSecretService, items: map[string][]byte{}}

	dir := t.TempDir()
	s1, err := Open(OpenOptions{StateDir: dir, Vault: vault})
	if err != nil {
		t.Fatalf("Open(create): %v", err)
	}
	storedAfterCreate := vault.items[DefaultKeyName]
	if len(storedAfterCreate) != kekSize || bytes.Equal(storedAfterCreate, make([]byte, kekSize)) {
		t.Fatalf("vault slice after Create was zeroed or corrupt: %x", storedAfterCreate)
	}
	wantKEK := bytes.Clone(storedAfterCreate)

	sealed, err := s1.Codec().Seal(account.PurposeSession, []byte(`{"dsid":"99"}`))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close s1: %v", err)
	}
	if !bytes.Equal(vault.items[DefaultKeyName], wantKEK) {
		t.Fatal("Close mutated vault-owned KEK slice")
	}

	s2, err := Open(OpenOptions{StateDir: dir, Vault: vault})
	if err != nil {
		t.Fatalf("Open(get): %v", err)
	}
	defer s2.Close()
	if !bytes.Equal(vault.items[DefaultKeyName], wantKEK) {
		t.Fatal("Open(get) mutated or zeroed vault-owned KEK slice")
	}
	plain, err := s2.Codec().Open(account.PurposeSession, sealed)
	if err != nil || string(plain) != `{"dsid":"99"}` {
		t.Fatalf("reopened decrypt = (%q, %v), want original plaintext", plain, err)
	}

	badSlice := []byte("too-short-secret")
	badCopy := bytes.Clone(badSlice)
	badVault := &aliasingVault{mode: ModeLinuxSecretService, items: map[string][]byte{DefaultKeyName: badSlice}}
	sBad, err := Open(OpenOptions{StateDir: t.TempDir(), Vault: badVault})
	if err != nil {
		t.Fatalf("Open(invalid len): %v", err)
	}
	defer sBad.Close()
	if !bytes.Equal(badVault.items[DefaultKeyName], badCopy) {
		t.Fatal("Open(invalid len) mutated vault-owned slice")
	}
}
