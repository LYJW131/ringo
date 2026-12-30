package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/credstore"
	"ringo/internal/music"
)

type credImportState struct {
	busy          bool
	err           string
	warning       string
	overwriteKind string // "bundle" or "wrapper"
	overwriteArgs []string
}

func (l *library) credentialManager() music.CredentialManager {
	cm, _ := l.src.(music.CredentialManager)
	return cm
}

var (
	openCredentialFilesDialog = func(parent *mygo.Window) ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   parent,
			Title:    T("Import Account"),
			Multiple: true,
			Filters: []mygo.FileFilter{{
				Name:       "Account credentials (.zip, device.json, session.json, identity.json, IC-Info.sids)",
				Extensions: []string{"zip", "json", "sids"},
			}},
		})
	}
	openWrapperDirDialog = func(parent *mygo.Window) ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    parent,
			Title:     T("Import from Wrapper / Native Lite"),
			Directory: true,
		})
	}
	saveCredentialBundleDialog = func(parent *mygo.Window, filename string) (string, error) {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       T("Export Account"),
			DefaultPath: filename,
			Filters:     []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}},
		})
	}
)

func credentialProtectionLabel(st music.CredentialStorageStatus) string {
	switch credstore.ProtectionMode(st.Mode) {
	case credstore.ModeKeychainDataProtection:
		return T("Encrypted with macOS Keychain")
	case credstore.ModeWindowsCredManager:
		return T("Encrypted with Windows Credential Manager")
	case credstore.ModeLinuxSecretService:
		return T("Encrypted with Linux Secret Service")
	case credstore.ModeEnvKey:
		return T("Encrypted with environment key")
	default:
		if st.DegradedReason != "" {
			return T("Stored in private local files (0600); OS vault unavailable")
		}
		return T("Stored in private local files (0600)")
	}
}

func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := createPrivateTempFile(dir, ".ringo-export-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func exportBundleFilename(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	stem := strings.Trim(b.String(), "-.")
	if stem == "" {
		stem = "account"
	}
	return "ringo-" + stem + "-credentials.zip"
}

func (a *app) exportAccount(ch music.AccountChoice) {
	cm := a.library.credentialManager()
	if cm == nil {
		return
	}
	parent := a.settingsWin
	if parent == nil {
		parent = a.win
	}
	filename := exportBundleFilename(ch.Name)
	go func() {
		dest, err := saveCredentialBundleDialog(parent, filename)
		if err != nil {
			a.post(func() { a.showToast(Tf("Couldn't export the account: %s", errText(err))) })
			return
		}
		if dest == "" {
			return
		}
		raw, err := cm.ExportAccountBundle(ch.ID)
		if err != nil {
			a.post(func() { a.showToast(Tf("Couldn't export the account: %s", errText(err))) })
			return
		}
		if err := writePrivateFile(dest, raw); err != nil {
			a.post(func() { a.showToast(Tf("Couldn't export the account: %s", err.Error())) })
			return
		}
		a.post(func() {
			a.showToast(Tf("Exported credentials to %s", filepath.Base(dest)))
		})
	}()
}

func (a *app) startAccountBundleImport() {
	lib := a.library
	if lib.credentialManager() == nil || lib.credImport.busy {
		return
	}
	parent := a.settingsWin
	if parent == nil {
		parent = a.win
	}
	lib.credImport = credImportState{busy: true}
	a.bumpAccount()
	go func() {
		paths, err := openCredentialFilesDialog(parent)
		if err != nil {
			a.post(func() {
				lib.credImport = credImportState{err: errText(err)}
				a.bumpAccount()
			})
			return
		}
		if len(paths) == 0 {
			a.post(func() {
				lib.credImport.busy = false
				a.bumpAccount()
			})
			return
		}
		a.runCredentialImport("bundle", paths, false)
	}()
}

func (a *app) startWrapperDirImport() {
	lib := a.library
	if lib.credentialManager() == nil || lib.credImport.busy {
		return
	}
	parent := a.settingsWin
	if parent == nil {
		parent = a.win
	}
	lib.credImport = credImportState{busy: true}
	a.bumpAccount()
	go func() {
		dirs, err := openWrapperDirDialog(parent)
		if err != nil {
			a.post(func() {
				lib.credImport = credImportState{err: errText(err)}
				a.bumpAccount()
			})
			return
		}
		if len(dirs) == 0 || strings.TrimSpace(dirs[0]) == "" {
			a.post(func() {
				lib.credImport.busy = false
				a.bumpAccount()
			})
			return
		}
		a.runCredentialImport("wrapper", []string{dirs[0]}, false)
	}()
}

func (a *app) confirmCredentialOverwrite() {
	lib := a.library
	if lib.credImport.busy || lib.credImport.overwriteKind == "" || len(lib.credImport.overwriteArgs) == 0 {
		return
	}
	kind := lib.credImport.overwriteKind
	args := append([]string(nil), lib.credImport.overwriteArgs...)
	lib.credImport = credImportState{busy: true}
	a.bumpAccount()
	go a.runCredentialImport(kind, args, true)
}

func (a *app) cancelCredentialOverwrite() {
	a.library.credImport = credImportState{}
	a.bumpAccount()
}

func (a *app) runCredentialImport(kind string, args []string, overwrite bool) {
	lib := a.library
	cm := lib.credentialManager()
	if cm == nil {
		return
	}
	var (
		res *music.CredentialImportResult
		err error
	)
	if kind == "wrapper" {
		res, err = cm.ImportWrapperDir(args[0], overwrite)
	} else {
		res, err = cm.ImportAccountBundle(args, overwrite)
	}
	a.post(func() {
		if err != nil {
			if errors.Is(err, music.ErrAccountExists) && !overwrite {
				lib.credImport = credImportState{
					overwriteKind: kind,
					overwriteArgs: args,
				}
				a.bumpAccount()
				return
			}
			lib.credImport = credImportState{err: errText(err)}
			a.bumpAccount()
			return
		}
		warn := ""
		if res != nil {
			for _, w := range res.Warnings {
				if strings.Contains(strings.ToLower(w), "expired") {
					warn = T("Imported account token is expired; sign in again if playback fails.")
					break
				}
			}
			if warn == "" && !res.Activated {
				warn = T("Account saved, but could not be activated right now.")
			}
		}
		lib.credImport = credImportState{warning: warn}
		lib.choicesAt = lib.choicesAt.Add(-choicesKept)
		if res != nil && res.Activated && res.Account != nil {
			a.showToast(Tf("Imported account %s", res.Account.Name))
			lib.account = res.Account
			a.afterAccount()
		} else {
			if res != nil && res.Account != nil {
				a.showToast(Tf("Saved account %s; switch to it once ready", res.Account.Name))
			}
			a.loadAccounts(true)
		}
		a.bumpAccount()
	})
}

func (a *app) resetLockedAccount(ch music.AccountChoice) {
	cm := a.library.credentialManager()
	if cm == nil {
		return
	}
	go func() {
		err := cm.ResetLockedAccount(ch.ID)
		a.post(func() {
			if err != nil {
				a.showToast(Tf("Couldn't reset the account: %s", errText(err)))
				return
			}
			a.library.choicesAt = a.library.choicesAt.Add(-choicesKept)
			a.loadAccount()
			a.loadAccounts(true)
			a.openAddAccount()
		})
	}()
}

func (a *app) credentialSettingsGroup(p palette) settingsGroup {
	cm := a.library.credentialManager()
	st := cm.CredentialStorageStatus()
	statusText := credentialProtectionLabel(st)
	imp := a.library.credImport
	return settingsGroup{T("Credentials"), func(row settingsRow, block settingsBlock) {
		row(T("Storage Protection"), statusText, func() {})
		row(T("Import Account"), T("Import a credential ZIP bundle or JSON files from Ringo, AMDL or Hiro"), func() {
			ui.Button(T("Import…")).Key("import-bundle").Disabled(imp.busy).OnClick(func() {
				a.startAccountBundleImport()
			})
		})
		row(T("Import from Wrapper / Native Lite"), T("Migrate an existing device folder without using a new Apple device slot"), func() {
			ui.Button(T("Choose Folder…")).Key("import-wrapper").Disabled(imp.busy).OnClick(func() {
				a.startWrapperDirImport()
			})
		})
		if imp.overwriteKind != "" {
			msg := T("This account already exists in Ringo. Overwrite its stored credentials?")
			block(msg+" "+T("Overwrite"), func() {
				ui.Row().Key("import-overwrite").Style(s.Padding(12, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4), s.Grow(1), s.Shrink(1), s.MinWidth(0))
					ui.Button(T("Cancel")).Key("cancel-overwrite").OnClick(a.cancelCredentialOverwrite)
					ui.PrimaryButton(T("Overwrite")).Key("confirm-overwrite").OnClick(a.confirmCredentialOverwrite)
				})
			})
		}
		if imp.err != "" {
			errMsg := imp.err
			block(errMsg, func() {
				ui.Text(errMsg).Key("import-err").Style(s.FontSize(12), s.TextColor(p.accent), s.LineHeight(1.4), s.Padding(10, 16))
			})
		}
		if imp.warning != "" {
			warnMsg := imp.warning
			block(warnMsg, func() {
				ui.Text(warnMsg).Key("import-warn").Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4), s.Padding(10, 16))
			})
		}
	}}
}
