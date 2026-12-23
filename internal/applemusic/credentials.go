package applemusic

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"ringo/internal/credstore"
	"ringo/internal/i18n"
	"ringo/internal/music"
)

const lockedChoicePrefix = "locked:"

// CredentialStorageStatus reports how native Apple ID credentials are
// protected on disk.
func (s *Source) CredentialStorageStatus() music.CredentialStorageStatus {
	s.engineMu.Lock()
	cs, err := s.ensureCredStoreLocked(filepath.Join(s.dataDir, "native"))
	s.engineMu.Unlock()
	if err != nil || cs == nil {
		return music.CredentialStorageStatus{Mode: string(credstore.ModeFile0600)}
	}
	st := cs.Status()
	return music.CredentialStorageStatus{
		Mode:           string(st.Mode),
		Encrypted:      st.Encrypted,
		DegradedReason: st.DegradedReason,
	}
}

func (s *Source) lockedNativeInfos() []amcore.AccountInfo {
	s.engineMu.Lock()
	eng := s.engine
	s.engineMu.Unlock()
	if eng == nil {
		if len(s.accountList()) == 0 {
			if _, err := os.Stat(filepath.Join(s.dataDir, "native")); err != nil {
				return nil
			}
		}
		var err error
		eng, err = s.nativeEngine()
		if err != nil || eng == nil {
			return nil
		}
	}
	var out []amcore.AccountInfo
	for _, info := range eng.Accounts() {
		if info.Locked {
			out = append(out, info)
		}
	}
	return out
}

func (s *Source) lockedNativeSelectors() map[string]bool {
	infos := s.lockedNativeInfos()
	if len(infos) == 0 {
		return nil
	}
	locked := make(map[string]bool, len(infos)*2)
	for _, info := range infos {
		if info.ID != "" {
			locked[strings.ToLower(info.ID)] = true
		}
		if info.Name != "" {
			locked[strings.ToLower(info.Name)] = true
		}
	}
	return locked
}

// ExportAccountBundle exports validated plaintext credentials for choiceID as
// a portable ZIP archive compatible with Ringo, AMDL and Hiro.
func (s *Source) ExportAccountBundle(choiceID string) ([]byte, error) {
	defer s.asked(false)()
	sel, err := s.nativeSelectorFor(choiceID)
	if err != nil {
		return nil, err
	}
	eng, err := s.nativeEngine()
	if err != nil {
		return nil, err
	}
	files, err := eng.ExportAccountFiles(sel)
	if err != nil {
		return nil, nativeError(err)
	}
	return credstore.PackAccountBundle(files)
}

// ImportAccountBundle unpacks a ZIP bundle or raw JSON credential files,
// imports them into amcore.Manager, and activates the imported account.
func (s *Source) ImportAccountBundle(paths []string, overwrite bool) (*music.CredentialImportResult, error) {
	defer s.asked(true)()
	s.stopWarming()
	s.migrate()
	files, err := credstore.UnpackAccountBundlePaths(paths)
	if err != nil {
		return nil, fail("setup", err.Error())
	}
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()

	eng, err := s.nativeEngine()
	if err != nil {
		return nil, err
	}
	info, err := eng.ImportAccountFiles(s.ctx, files, overwrite)
	if err != nil {
		return nil, nativeError(err)
	}
	acc, activated, warn := s.adoptImportedNativeAccount(info)
	var warnings []string
	if warn != "" {
		warnings = append(warnings, warn)
	}
	return &music.CredentialImportResult{Account: acc, Activated: activated, Warnings: warnings}, nil
}

// ImportWrapperDir imports a legacy wrapper / native-lite account directory
// directly in-process via amcore.Manager.ImportWrapperDir without consuming a
// new Apple device slot.
func (s *Source) ImportWrapperDir(srcDir string, overwrite bool) (*music.CredentialImportResult, error) {
	defer s.asked(true)()
	s.stopWarming()
	s.migrate()
	resolved := credstore.ResolveWrapperDir(srcDir)
	if resolved == "" {
		return nil, fail("setup", i18n.T("Choose a Wrapper or Native Lite data folder."))
	}
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()

	eng, err := s.nativeEngine()
	if err != nil {
		return nil, err
	}
	res, err := eng.ImportWrapperDir(s.ctx, resolved, overwrite)
	if err != nil {
		return nil, nativeError(err)
	}
	acc, activated, warn := s.adoptImportedNativeAccount(res.Account)
	warnings := append([]string(nil), res.Warnings...)
	if warn != "" {
		warnings = append(warnings, warn)
	}
	return &music.CredentialImportResult{Account: acc, Activated: activated, Warnings: warnings}, nil
}

// adoptImportedNativeAccount persists the newly committed amcore account in
// Ringo's account list immediately so SDK and Ringo state never diverge, then
// activates it only when a valid token and Apple Music profile can be fetched.
func (s *Source) adoptImportedNativeAccount(info amcore.AccountInfo) (*music.Account, bool, string) {
	selector := firstNonEmptyString(info.ID, info.Name)
	entry := s.upsertAccount(accountEntry{
		Method:     SignInMethodBuiltin,
		Selector:   selector,
		AppleID:    strings.TrimSpace(info.Name),
		Storefront: strings.ToLower(strings.TrimSpace(info.Region)),
	})

	tok, err := s.ensureNativeToken(s.ctx, selector, false)
	if err != nil || tok.MusicToken == "" {
		return &music.Account{ID: entry.choiceID(), Name: displayName(entry)}, false, ""
	}
	w, werr := s.whoIs(tok.MusicToken)
	if werr != nil {
		return &music.Account{ID: entry.choiceID(), Name: displayName(entry)}, false, werr.Error()
	}
	entry.Selector = firstNonEmptyString(selector, tok.AccountID)
	entry.AppleID = firstNonEmptyString(entry.AppleID, tok.AccountName)
	entry.Storefront = firstNonEmptyString(w.storefront, strings.ToLower(tok.Region), entry.Storefront)
	rememberWho(&entry, "", w)
	entry.Token = ""
	entry = s.upsertAccount(entry)
	got := &preparedNative{
		selector: entry.Selector,
		appleID:  entry.AppleID,
		region:   strings.ToLower(tok.Region),
		token:    tok,
	}
	if aerr := s.usePreparedNativeAccount(entry, got, w); aerr != nil {
		return &music.Account{ID: entry.choiceID(), Name: displayName(entry)}, false, aerr.Error()
	}
	cur, err := s.account()
	if err != nil || cur == nil {
		return &music.Account{ID: entry.choiceID(), Name: displayName(entry)}, true, ""
	}
	return cur, true, ""
}

// ResetLockedAccount deletes a locked account's unopenable encrypted files so
// the listener can sign in again cleanly. Supports both tracked Ringo accounts
// and orphaned locked native accounts surfaced with lockedChoicePrefix.
func (s *Source) ResetLockedAccount(choiceID string) error {
	defer s.asked(true)()
	s.stopWarming()
	s.migrate()
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()

	if sel, ok := strings.CutPrefix(choiceID, lockedChoicePrefix); ok && sel != "" {
		eng, err := s.nativeEngine()
		if err != nil {
			return err
		}
		if err := eng.ResetLockedAccount(sel); err != nil && !errors.Is(err, amcore.ErrAccountNotFound) {
			return nativeError(err)
		}
		return nil
	}

	a, ok := s.accountByChoiceID(choiceID)
	if !ok {
		return fail("unavailable", i18n.T("This account isn't here anymore"))
	}
	sel := firstNonEmptyString(a.Selector, a.AppleID)
	if sel != "" {
		eng, err := s.nativeEngine()
		if err != nil {
			return err
		}
		if err := eng.ResetLockedAccount(sel); err != nil && !errors.Is(err, amcore.ErrAccountNotFound) {
			return nativeError(err)
		}
	}
	return s.removeAccountLocked(choiceID)
}

func (s *Source) removeAccountLocked(id string) error {
	a, ok := s.accountByChoiceID(id)
	if !ok {
		return fail("unavailable", i18n.T("This account isn't here anymore"))
	}
	wasCurrent := s.current() == id
	var list []accountEntry
	for _, x := range s.accountList() {
		if x.ID != a.ID {
			list = append(list, x)
		}
	}
	s.acctMu.Lock()
	s.saveAccounts(list)
	if wasCurrent {
		s.signOut()
	}
	s.acctMu.Unlock()
	if !wasCurrent {
		return nil
	}
	return s.configureCurrentEngine()
}
