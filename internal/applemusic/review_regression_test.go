package applemusic

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/SyngUp/amcore-hiro-go/account"
	"github.com/SyngUp/amcore-hiro-go/ampapi"

	"ringo/internal/credstore"
	"ringo/internal/music"
)

// A library-music-videos resource whose numeric catalog ID is present only in
// relationships.catalog must resolve to that catalog ID and remain playable.
func TestLibraryMusicVideoCatalogRelationshipPlayable(t *testing.T) {
	s := New(Options{DataDir: t.TempDir(), Region: "jp"})
	defer s.Close()

	raw := `{
		"id": "v.1234567",
		"type": "library-music-videos",
		"attributes": {
			"name": "Racing into the Night",
			"artistName": "YOASOBI",
			"durationInMillis": 261000
		},
		"relationships": {
			"catalog": {
				"data": [{"id": "1579611772", "type": "music-videos"}]
			}
		}
	}`
	var res ampapi.Resource
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		t.Fatal(err)
	}
	tr := s.toTrack(&res)
	if tr.ID != "1579611772" {
		t.Fatalf("resolved track ID = %q, want 1579611772", tr.ID)
	}
	if !tr.Video {
		t.Fatal("expected Video=true")
	}
	if tr.Unavailable {
		t.Fatal("expected library-music-videos with catalog relationship to be playable (Unavailable=false)")
	}
}

// Locked native accounts cannot be removed via RemoveAccount (preserving the
// in-app reset path), are never reported as signed in or current, and remain
// visible and resettable even if orphaned from Ringo's account list.
func TestLockedNativeAccountLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	nativeDir := filepath.Join(dataDir, "native")
	acctDir := filepath.Join(nativeDir, "accounts", "locked-inst-1")
	if err := os.MkdirAll(acctDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Write a valid encrypted credential envelope using key A, then open Ringo
	// with key B so amcore reports the account as Locked.
	t.Setenv("RINGO_CREDENTIALS_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	csA, err := credstore.Open(credstore.OpenOptions{StateDir: nativeDir, Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"guid":"ABCDEF012345","device_name":"Ringo"}`)
	sealed, err := csA.Codec().Seal(account.PurposeDevice, payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(acctDir, "device.json"), sealed, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(acctDir, "identity.json"), []byte(`{"username":"locked@example.com"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("RINGO_CREDENTIALS_KEY", "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=")
	s := New(Options{DataDir: dataDir, Region: "jp"})
	defer s.Close()

	// Seed Ringo's account list pointing at the locked native selector as current.
	entry := accountEntry{
		ID:         "acc1",
		Method:     SignInMethodBuiltin,
		Selector:   "locked-inst-1",
		AppleID:    "locked@example.com",
		Storefront: "jp",
	}
	s.acctMu.Lock()
	s.saveAccounts([]accountEntry{entry})
	s.storage.set(currentKey, entry.choiceID())
	s.acctMu.Unlock()

	if s.signedIn() {
		t.Fatal("locked account must not report signedIn() == true")
	}
	if _, err := s.Stream("1440763351", "lossless"); !errors.Is(err, music.ErrAccountLocked) {
		t.Fatalf("Stream(locked) err = %v, want ErrAccountLocked", err)
	}

	choices, err := s.Accounts(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(choices) != 1 || !choices[0].Locked || choices[0].Current {
		t.Fatalf("choices = %+v, want single locked non-current account", choices)
	}

	// Normal RemoveAccount must refuse locked accounts.
	if err := s.RemoveAccount(entry.choiceID()); !errors.Is(err, music.ErrAccountLocked) {
		t.Fatalf("RemoveAccount(locked) err = %v, want ErrAccountLocked", err)
	}

	// Even if Ringo's list were cleared externally, the orphaned locked native
	// account must still surface so the user retains an in-app reset entry.
	s.acctMu.Lock()
	s.saveAccounts(nil)
	s.storage.set(currentKey, "")
	s.acctMu.Unlock()

	orphans, err := s.Accounts(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(orphans) != 1 || !orphans[0].Locked {
		t.Fatalf("orphaned locked accounts = %+v, want 1 locked entry", orphans)
	}

	// Resetting the orphaned locked account cleans up its on-disk files.
	if err := s.ResetLockedAccount(orphans[0].ID); err != nil {
		t.Fatalf("ResetLockedAccount(orphan) = %v", err)
	}
	after, err := s.Accounts(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 0 {
		t.Fatalf("accounts after reset = %+v, want empty", after)
	}
}
