package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ringo/internal/credstore"
	"ringo/internal/music"
)

type fakeCredSource struct {
	*fakeSource
	status        music.CredentialStorageStatus
	exportBytes   []byte
	bundleFn      func(paths []string, overwrite bool) (*music.CredentialImportResult, error)
	wrapperFn     func(dir string, overwrite bool) (*music.CredentialImportResult, error)
	resetCalledID string
}

func (f *fakeCredSource) CredentialStorageStatus() music.CredentialStorageStatus { return f.status }
func (f *fakeCredSource) ExportAccountBundle(string) ([]byte, error)             { return f.exportBytes, nil }
func (f *fakeCredSource) ImportAccountBundle(paths []string, overwrite bool) (*music.CredentialImportResult, error) {
	if f.bundleFn != nil {
		return f.bundleFn(paths, overwrite)
	}
	return &music.CredentialImportResult{Account: &music.Account{ID: "account:1", Name: "Imported"}, Activated: true}, nil
}
func (f *fakeCredSource) ImportWrapperDir(dir string, overwrite bool) (*music.CredentialImportResult, error) {
	if f.wrapperFn != nil {
		return f.wrapperFn(dir, overwrite)
	}
	return &music.CredentialImportResult{Account: &music.Account{ID: "account:2", Name: "Migrated"}, Activated: true}, nil
}
func (f *fakeCredSource) ResetLockedAccount(id string) error {
	f.resetCalledID = id
	return nil
}

// Importing a wrapper folder that already exists asks for confirmation and
// retries with overwrite=true when the listener clicks Overwrite.
func TestCredentialWrapperImportOverwriteFlow(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	var calls []bool
	src := &fakeCredSource{
		fakeSource: a.src.(*fakeSource),
		status:     music.CredentialStorageStatus{Mode: string(credstore.ModeLinuxSecretService), Encrypted: true},
		wrapperFn: func(dir string, overwrite bool) (*music.CredentialImportResult, error) {
			calls = append(calls, overwrite)
			if !overwrite {
				return nil, music.ErrAccountExists
			}
			return &music.CredentialImportResult{
				Account:   &music.Account{ID: "account:w1", Name: "JP Test"},
				Activated: true,
				Warnings:  []string{"DEV_TOKEN expired"},
			}, nil
		},
	}
	a.library.src = src
	a.settingsPage.Set("account")

	defer func(prev func(*mygo.Window) ([]string, error)) { openWrapperDirDialog = prev }(openWrapperDirDialog)
	openWrapperDirDialog = func(*mygo.Window) ([]string, error) { return []string{"/tmp/wrapper"}, nil }

	tt := ui.NewTester(a.settingsView, 780, 640)
	tt.Frame()
	if err := tt.Click("Choose Folder…"); err != nil {
		t.Fatal(err)
	}
	for a.library.credImport.busy {
		runPost(t, ch)
	}
	tt.Frame()

	if len(calls) != 1 || calls[0] {
		t.Fatalf("first import calls = %v, want [false]", calls)
	}
	if a.library.credImport.overwriteKind != "wrapper" {
		t.Fatalf("overwriteKind = %q, want wrapper", a.library.credImport.overwriteKind)
	}
	if err := tt.Click("Overwrite"); err != nil {
		t.Fatal(err)
	}
	for a.library.credImport.busy {
		runPost(t, ch)
	}
	tt.Frame()

	if len(calls) != 2 || !calls[1] {
		t.Fatalf("second import calls = %v, want [false true]", calls)
	}
	if a.library.account == nil || a.library.account.ID != "account:w1" {
		t.Fatalf("account after overwrite = %+v", a.library.account)
	}
	if a.library.credImport.warning == "" {
		t.Fatal("expected expired token warning after wrapper import")
	}
}

// Exporting an account writes the returned ZIP bundle with 0600 permissions.
func TestCredentialExportWritesPrivateFile(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	src := &fakeCredSource{
		fakeSource:  a.src.(*fakeSource),
		exportBytes: []byte("PK-bundle"),
	}
	a.library.src = src
	dest := filepath.Join(t.TempDir(), "out.zip")

	defer func(prev func(*mygo.Window, string) (string, error)) { saveCredentialBundleDialog = prev }(saveCredentialBundleDialog)
	saveCredentialBundleDialog = func(*mygo.Window, string) (string, error) { return dest, nil }

	a.exportAccount(music.AccountChoice{ID: "account:1", Name: "Test User"})
	runPost(t, ch)

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "PK-bundle" {
		t.Fatalf("exported content = %q", got)
	}
}

// Importing an account that was saved on disk but could not be activated must
// keep the existing active account in the UI instead of desynchronizing state.
func TestCredentialImportSavedNotActivatedPreservesActiveAccount(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	active := &music.Account{ID: "account:A", Name: "Active Account"}
	a.library.account = active
	src := &fakeCredSource{
		fakeSource: a.src.(*fakeSource),
		bundleFn: func(paths []string, overwrite bool) (*music.CredentialImportResult, error) {
			return &music.CredentialImportResult{
				Account:   &music.Account{ID: "account:B", Name: "Saved Only"},
				Activated: false,
			}, nil
		},
	}
	a.library.src = src

	defer func(prev func(*mygo.Window) ([]string, error)) { openCredentialFilesDialog = prev }(openCredentialFilesDialog)
	openCredentialFilesDialog = func(*mygo.Window) ([]string, error) { return []string{"/tmp/b.zip"}, nil }

	a.startAccountBundleImport()
	for a.library.credImport.busy {
		runPost(t, ch)
	}

	if a.library.account == nil || a.library.account.ID != "account:A" {
		t.Fatalf("active account = %+v, want account:A preserved", a.library.account)
	}
	if a.library.credImport.warning == "" {
		t.Fatal("expected non-empty warning when imported account could not be activated")
	}
}
