package applemusic

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/ampapi"
	"ringo/internal/i18n"
	"ringo/internal/music"
)

// Accounts. Every account in the list carries the way it was signed in:
// Apple's page, a media-user-token pasted by hand, a remote wrapper that
// supplies the token, a pasted token with a remote wrapper only decrypting,
// or the wrapper built into the app. Several accounts may share a wrapper;
// which one is current decides the token, the storefront, and the wrapper
// playback uses.
//
// Whoever is current is the token in userTokenKey, with their storefront and
// profile kept beside it, as when there was one account: everything that
// asks Apple reads that. The accounts themselves are in accountsKey, each
// with the fields of its method. Tokens and wrapper keys are in the app's
// private storage in plain sight of whoever can read that storage, as they
// were before, and are never logged.

// The sign-in methods an account can carry. Their labels are the app's;
// these values are kept in storage and shown by the account list's badge.
const (
	SignInMethodWeb     = "web"
	SignInMethodToken   = "token"
	SignInMethodBuiltin = "builtin"
)

const (
	accountPrefix      = "account:"
	accountsVersionKey = "accountsVersion"
)

// accountEntry is one account as Ringo keeps it. Token is the account's own
// for web, token and remote-token; remote and built-in leave it empty, as
// their wrapper supplies the token while the account is current. Selector is
// the exact wrapper account (instance ID or Apple ID) for remote and the
// built-in wrapper's instance ID for built-in. WrapperURL and WrapperKey are
// the remote wrapper of remote and remote-token.
type accountEntry struct {
	ID         string `json:"id"`
	Method     string `json:"method"`
	Token      string `json:"token,omitempty"`
	WrapperURL string `json:"wrapperUrl,omitempty"`
	WrapperKey string `json:"wrapperKey,omitempty"`
	Selector   string `json:"selector,omitempty"`
	AppleID    string `json:"appleId,omitempty"`
	// Social is the ID of the account's Apple Music profile, the one thing
	// Apple's answers say that tells two accounts apart: /v1/me/account
	// answers the same ID for any. "" for an account without a profile.
	Social string `json:"social,omitempty"`
	// What the list shows of it, as it was when last current.
	Name       string `json:"name,omitempty"`
	ImageURL   string `json:"imageUrl,omitempty"`
	Storefront string `json:"storefront,omitempty"`
	// TokenRejected says Apple refused a manually pasted token and it has
	// to be replaced. Wrapper-supplied tokens are renewed instead.
	TokenRejected bool `json:"tokenRejected,omitempty"`
	// Used is when it was last switched to, in ms.
	Used int64 `json:"used,omitempty"`
}

func (a accountEntry) choiceID() string { return accountPrefix + a.ID }

func validSignInMethod(method string) bool {
	return method == SignInMethodBuiltin
}

func wrapperSuppliesToken(method string) bool {
	return method == SignInMethodBuiltin
}

var instanceID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (s *Source) accountList() []accountEntry {
	var list []accountEntry
	s.storage.get(accountsKey, &list)
	return list
}

func (s *Source) saveAccounts(list []accountEntry) {
	if list == nil {
		list = []accountEntry{}
	}
	s.storage.set(accountsKey, list)
}

func (s *Source) current() string { return s.storage.getString(currentKey) }

// currentAccount is the account that's current, if one is.
func (s *Source) currentAccount() (accountEntry, bool) {
	id, ok := strings.CutPrefix(s.current(), accountPrefix)
	if !ok {
		return accountEntry{}, false
	}
	for _, a := range s.accountList() {
		if a.ID == id {
			return a, true
		}
	}
	return accountEntry{}, false
}

func (s *Source) accountByChoiceID(id string) (accountEntry, bool) {
	raw, ok := strings.CutPrefix(id, accountPrefix)
	if !ok {
		return accountEntry{}, false
	}
	for _, a := range s.accountList() {
		if a.ID == raw {
			return a, true
		}
	}
	return accountEntry{}, false
}

// become makes the account named current active and forgets what was kept for
// whoever was before. Native media-user-tokens live in amcore.Manager rather
// than storage.json. Under acctMu.
func (s *Source) become(current, sf string) {
	s.storage.remove(userTokenKey, wrapperAcctKey, storefrontKey, profileKey)
	if sf != "" {
		s.storage.set(storefrontKey, sf)
	}
	if current == "" {
		s.storage.remove(currentKey)
	} else {
		s.storage.set(currentKey, current)
	}
	s.forgetLibrary()
}

// signOut leaves nobody current. Under acctMu.
func (s *Source) signOut() {
	if a, ok := s.currentAccount(); ok && a.Method == SignInMethodBuiltin {
		s.engineMu.Lock()
		eng := s.engine
		s.engineMu.Unlock()
		if eng != nil {
			if sel := firstNonEmptyString(a.Selector, a.AppleID); sel != "" {
				eng.StopLease(sel)
			}
		}
	}
	s.clearNativeToken()
	s.storage.remove(userTokenKey, storefrontKey, profileKey, currentKey, wrapperAcctKey)
	s.forgetLibrary()
}

// activateAccount makes a current after its token has been accepted.
func (s *Source) activateAccount(a accountEntry, sf string) error {
	s.acctMu.Lock()
	if sf == "" {
		sf = a.Storefront
	}
	s.become(a.choiceID(), sf)
	s.touchAccountLocked(a.ID)
	s.acctMu.Unlock()
	return s.configureCurrentEngine()
}

func (s *Source) touchAccountLocked(id string) {
	list := s.accountList()
	for i := range list {
		if list[i].ID == id {
			list[i].Used = s.now()
		}
	}
	s.saveAccounts(list)
}

// who is what Apple says of the account a token signs in to.
type who struct {
	profile
	storefront string
	social     string
}

// whoIs asks Apple who token signs in to, without making it current. A
// token Apple refuses is ErrSignIn.
func (s *Source) whoIs(token string) (who, error) {
	o := reqOpts{token: token}
	var (
		wg sync.WaitGroup
		w  who
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.profile, w.social, _ = s.fetchProfile(o)
	}()
	b, err := s.api("/v1/me/storefront", nil, o)
	wg.Wait()
	if err != nil {
		return who{}, err
	}
	if len(b.Data) == 0 || b.Data[0] == nil || b.Data[0].ID == "" {
		return who{}, fail("signIn", i18n.T("Apple Music didn't accept the sign-in. Sign in again."))
	}
	w.storefront = b.Data[0].ID
	return w, nil
}

// rememberWho fills what a sign-in learned of an account.
func rememberWho(a *accountEntry, token string, w who) {
	if token != "" {
		a.Token = token
	}
	a.Social = w.social
	a.Storefront = w.storefront
	a.Name, a.ImageURL = w.Name, w.ImageURL
	a.TokenRejected = false
}

// upsertAccount inserts entry or replaces the one of the same method that is
// the same sign-in. It returns the stored copy. Under acctOpMu.
func (s *Source) upsertAccount(entry accountEntry) accountEntry {
	list := s.accountList()
	at := -1
	for i, a := range list {
		if a.Method != entry.Method {
			continue
		}
		switch entry.Method {
		case SignInMethodBuiltin:
			if entry.Selector != "" && a.Selector == entry.Selector {
				at = i
			}
			if entry.AppleID != "" && a.AppleID != "" && strings.EqualFold(a.AppleID, entry.AppleID) {
				at = i
			}
		}
		if at >= 0 {
			break
		}
	}
	if at < 0 {
		if entry.ID == "" {
			entry.ID = uuid()
		}
		list = append(list, entry)
		at = len(list) - 1
	} else {
		if entry.ID == "" {
			entry.ID = list[at].ID
		}
		if entry.Used == 0 {
			entry.Used = list[at].Used
		}
		list[at] = entry
	}
	s.saveAccounts(list)
	return list[at]
}

// addAccount adds an account by the method the listener chose. Under it are
// the method's own fields; the others are ignored. Signing in to one that's
// there already replaces its token or wrapper fields.
func (s *Source) addAccount(method string, fields music.AccountFields) (*music.Account, error) {
	s.migrate()
	if !validSignInMethod(method) {
		return nil, fail("unsupported", i18n.T("Sign in with your Apple ID in the app"))
	}
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()
	return s.addBuiltinAccountLocked(fields)
}

func (s *Source) addBuiltinAccountLocked(fields music.AccountFields) (*music.Account, error) {
	appleID := strings.TrimSpace(fields.AppleID)
	if appleID == "" || fields.Password == "" {
		return nil, fail("setup", i18n.T("Enter your Apple ID and password"))
	}
	eng, err := s.nativeEngine()
	if err != nil {
		return nil, err
	}
	var res amcore.LoginResult
	if strings.TrimSpace(fields.Code) != "" {
		res, err = eng.SubmitTwoFactor(s.ctx, amcore.AccountID(appleID), strings.TrimSpace(fields.Code))
	} else {
		res, err = eng.StartLogin(s.ctx, appleID, fields.Password)
	}
	if err != nil {
		return nil, nativeError(err)
	}
	if res.Status == amcore.LoginStatusNeedsTwoStep {
		return nil, &music.NeedsCodeError{Message: i18n.T("Enter the verification code sent to your device.")}
	}
	selector := res.LoginID
	if res.Account != nil && res.Account.ID != "" {
		selector = res.Account.ID
	}
	tok, err := s.ensureNativeToken(s.ctx, selector, false)
	if err != nil {
		return nil, err
	}
	w, err := s.whoIs(tok.MusicToken)
	if err != nil {
		if errors.Is(err, music.ErrSignIn) {
			return nil, fail("signIn", i18n.T("Apple Music didn't accept the sign-in. Sign in again."))
		}
		return nil, err
	}
	entry := accountEntry{
		Method:     SignInMethodBuiltin,
		AppleID:    appleID,
		Selector:   firstNonEmptyString(selector, tok.AccountID, appleID),
		Storefront: firstNonEmptyString(w.storefront, strings.ToLower(tok.Region)),
	}
	rememberWho(&entry, "", w)
	entry.Token = ""
	entry = s.upsertAccount(entry)
	got := &preparedNative{
		selector: entry.Selector,
		appleID:  entry.AppleID,
		region:   strings.ToLower(tok.Region),
		token:    tok,
	}
	if err := s.usePreparedNativeAccount(entry, got, w); err != nil {
		return nil, err
	}
	return s.account()
}

// cancelLogin aborts any pending two-factor login for appleID in the in-process
// engine so its in-memory credentials are wiped immediately instead of waiting
// for the pending-login TTL.
func (s *Source) cancelLogin(appleID string) {
	id := strings.TrimSpace(appleID)
	if id == "" {
		return
	}
	s.engineMu.Lock()
	eng := s.engine
	s.engineMu.Unlock()
	if eng != nil {
		eng.CancelLogin(id)
	}
}

// useAccount switches to the account of id. Apple, or the wrapper, is asked
// first, so that one that fails leaves whoever was current.
func (s *Source) useAccount(id string) (*music.Account, error) {
	s.migrate()
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()
	return s.useAccountLocked(id)
}

func (s *Source) useAccountLocked(id string) (*music.Account, error) {
	a, ok := s.accountByChoiceID(id)
	if !ok {
		return nil, fail("unavailable", i18n.T("This account isn't here anymore"))
	}
	if s.current() == id {
		if wrapperSuppliesToken(a.Method) {
			if s.signedIn() {
				_ = s.configureCurrentEngine()
				return s.account()
			}
		} else if s.userToken() == a.Token && !a.TokenRejected {
			return s.account()
		}
	}
	if !wrapperSuppliesToken(a.Method) {
		return nil, fail("signIn", i18n.T("Sign in with your Apple ID in the app"))
	}
	got, w, err := s.prepareNativeAccount(a)
	if err != nil {
		_ = s.configureCurrentEngine()
		return nil, err
	}
	if err := s.usePreparedNativeAccount(a, got, w); err != nil {
		return nil, err
	}
	return s.account()
}

func (s *Source) updateAccountLocked(id string, change func(*accountEntry)) {
	list := s.accountList()
	for i := range list {
		if list[i].ID == id {
			change(&list[i])
		}
	}
	s.saveAccounts(list)
}

func (s *Source) markTokenRejected(id string) {
	s.acctMu.Lock()
	s.updateAccountLocked(id, func(a *accountEntry) { a.TokenRejected = true })
	s.acctMu.Unlock()
}

// fieldsOfAccount is what editing starts from: the account's own kept fields,
// never a password typed to sign in.
func (s *Source) fieldsOfAccount(id string) (music.AccountFields, error) {
	s.migrate()
	a, ok := s.accountByChoiceID(id)
	if !ok {
		return music.AccountFields{}, fail("unavailable", i18n.T("This account isn't here anymore"))
	}
	return music.AccountFields{
		Token:    a.Token,
		Selector: a.Selector,
		AppleID:  a.AppleID,
	}, nil
}

// updateAccount replaces the editable fields of an account. The method itself
// doesn't change. Editing the current account applies it at once; a token or
// wrapper that fails leaves everything as it was.
func (s *Source) updateAccount(id string, _ music.AccountFields) error {
	s.migrate()
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()
	if _, ok := s.accountByChoiceID(id); !ok {
		return fail("unavailable", i18n.T("This account isn't here anymore"))
	}
	return fail("unsupported", i18n.T("An Apple ID account has nothing to edit"))
}

// removeAccount forgets an account. Removing the current one goes on as the
// account used last, if there's another, or signs out. Locked accounts must
// be reset via ResetLockedAccount so encrypted on-disk files are not orphaned.
func (s *Source) removeAccount(id string) error {
	s.migrate()
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()
	if strings.HasPrefix(id, lockedChoicePrefix) {
		return music.Fail(music.ErrAccountLocked, i18n.T("Reset this locked account to remove its encrypted files."))
	}
	a, ok := s.accountByChoiceID(id)
	if !ok {
		return fail("unavailable", i18n.T("This account isn't here anymore"))
	}
	wasCurrent := s.current() == id
	list := slices.DeleteFunc(s.accountList(), func(x accountEntry) bool { return x.ID == a.ID })
	if a.Method == SignInMethodBuiltin {
		selector := firstNonEmptyString(a.Selector, a.AppleID)
		if s.isNativeAccountLocked(a) {
			return music.Fail(music.ErrAccountLocked, i18n.T("Reset this locked account to remove its encrypted files."))
		}
		stillUsed := false
		for _, other := range list {
			if other.Method == SignInMethodBuiltin && strings.EqualFold(firstNonEmptyString(other.Selector, other.AppleID), selector) {
				stillUsed = true
				break
			}
		}
		if selector != "" && !stillUsed {
			if eng, err := s.nativeEngine(); err == nil {
				if rerr := eng.RemoveAccount(selector); rerr != nil {
					if errors.Is(rerr, amcore.ErrCredentialLocked) || errors.Is(rerr, amcore.ErrCredentialCorrupt) {
						return nativeError(rerr)
					}
				}
			}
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
	if len(list) == 0 {
		return s.configureCurrentEngine()
	}
	last := slices.MaxFunc(list, func(a, b accountEntry) int { return cmp.Compare(a.Used, b.Used) })
	_, err := s.useAccountLocked(last.choiceID())
	if err != nil {
		s.acctMu.Lock()
		s.signOut()
		s.acctMu.Unlock()
		_ = s.configureCurrentEngine()
	}
	return nil
}

// leave signs out of the current account, forgetting it, and goes on as the
// account used last, if there's another.
func (s *Source) leave() error {
	s.migrate()
	a, ok := s.currentAccount()
	if !ok {
		return nil
	}
	return s.removeAccount(a.choiceID())
}

func (s *Source) signIn() (*music.Account, error) {
	return nil, fail("unsupported", i18n.T("Sign in with your Apple ID in the app"))
}

// accounts lists the accounts signed in to here, in the order they were added,
// followed by any orphaned locked native accounts still present on disk so the
// listener always retains an in-app recovery/reset entry.
func (s *Source) accounts(fresh bool) ([]music.AccountChoice, error) {
	s.migrate()
	cur := s.current()
	lockedInfos := s.lockedNativeInfos()
	locked := map[string]bool{}
	for _, info := range lockedInfos {
		if info.ID != "" {
			locked[strings.ToLower(info.ID)] = true
		}
		if info.Name != "" {
			locked[strings.ToLower(info.Name)] = true
		}
	}
	seenSelectors := map[string]bool{}
	var out []music.AccountChoice
	for _, a := range s.accountList() {
		sel := firstNonEmptyString(a.Selector, a.AppleID)
		if sel != "" {
			seenSelectors[strings.ToLower(sel)] = true
		}
		if a.AppleID != "" {
			seenSelectors[strings.ToLower(a.AppleID)] = true
		}
		isLocked := a.Method == SignInMethodBuiltin && (locked[strings.ToLower(sel)] || (a.AppleID != "" && locked[strings.ToLower(a.AppleID)]))
		out = append(out, music.AccountChoice{
			ID: a.choiceID(), Name: displayName(a), ImageURL: a.ImageURL, Region: a.Storefront,
			Method: a.Method, Lossless: s.accountLossless(a), TokenRejected: a.TokenRejected,
			Locked:  isLocked,
			Current: cur == a.choiceID() && s.signedIn() && !isLocked, Used: usedAt(a.Used),
		})
	}
	for _, info := range lockedInfos {
		sel := firstNonEmptyString(info.ID, info.Name)
		if sel == "" {
			continue
		}
		if seenSelectors[strings.ToLower(sel)] || (info.Name != "" && seenSelectors[strings.ToLower(info.Name)]) {
			continue
		}
		seenSelectors[strings.ToLower(sel)] = true
		name := strings.TrimSpace(info.Name)
		if name == "" || instanceID.MatchString(name) {
			name = fallbackName(strings.ToLower(strings.TrimSpace(info.Region)))
		}
		out = append(out, music.AccountChoice{
			ID:     lockedChoicePrefix + sel,
			Name:   name,
			Region: strings.ToLower(strings.TrimSpace(info.Region)),
			Method: SignInMethodBuiltin,
			Locked: true,
		})
	}
	return out, nil
}

func usedAt(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// displayName is what an account goes by: its Apple Music profile name when
// known, then its Apple ID, then where it is. A wrapper instance ID is never
// a name.
func displayName(a accountEntry) string {
	if a.Name != "" {
		return a.Name
	}
	if a.AppleID != "" && !instanceID.MatchString(a.AppleID) {
		return a.AppleID
	}
	return fallbackName(a.Storefront)
}

// fallbackName is what an account without a profile goes by.
func fallbackName(sf string) string {
	if sf == "" {
		return i18n.T("Account in Apple Music")
	}
	return i18n.Tf("Account in %s", strings.ToUpper(sf))
}

// legacyFromWrapper is how the wrapper's current token was kept before every
// account carried its method. Migration reads it once and replaces it.
type legacyFromWrapper struct {
	Of     string `json:"of"`
	Token  string `json:"token"`
	Next   int64  `json:"next"`
	Name   string `json:"name,omitempty"`
	Region string `json:"region,omitempty"`
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func legacyWrapperPick(of string) string {
	parts := strings.Split(of, "\n")
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(parts[len(parts)-1])
}

// migrate turns how accounts and wrapper settings were kept before into
// per-account sign-in methods, once. A working sign-in is never dropped: the
// token in use stays in place while its account gains its method.
func (s *Source) migrate() {
	s.migrated.Do(func() {
		s.acctOpMu.Lock()
		defer s.acctOpMu.Unlock()
		s.acctMu.Lock()
		defer s.acctMu.Unlock()
		if s.storage.getString(accountsVersionKey) == "2" {
			return
		}
		var list []accountEntry
		s.storage.get(accountsKey, &list)
		var p profile
		s.storage.get(profileKey, &p)
		inUse := s.userToken()
		kept := legacyFromWrapper{}
		haveKept := s.storage.get(wrapperAcctKey, &kept)
		named := strings.TrimSpace(s.Setting("wrapperAccount"))
		var filtered []accountEntry
		for _, a := range list {
			if a.Method != SignInMethodBuiltin {
				continue
			}
			if a.ID == "" {
				a.ID = uuid()
			}
			filtered = append(filtered, a)
		}
		list = filtered
		oldCurrent := s.current()
		current := ""
		upsert := func(entry accountEntry) accountEntry {
			for i := range list {
				if list[i].Method == entry.Method && entry.Selector != "" && list[i].Selector == entry.Selector {
					return list[i]
				}
			}
			if entry.ID == "" {
				entry.ID = uuid()
			}
			list = append(list, entry)
			return entry
		}

		if inUse != "" && haveKept && kept.Token == inUse {
			pick := firstNonEmptyString(legacyWrapperPick(kept.Of), named)
			if oldPick, ok := strings.CutPrefix(oldCurrent, "wrapper:"); ok && oldPick != "" {
				pick = oldPick
			}
			entry := accountEntry{Method: SignInMethodBuiltin, Selector: pick, Used: s.now()}
			if kept.Name != "" && !instanceID.MatchString(kept.Name) && !strings.EqualFold(kept.Name, kept.Region) {
				entry.AppleID = kept.Name
			}
			entry.Name, entry.ImageURL = p.Name, p.ImageURL
			entry.Storefront = firstNonEmptyString(s.storage.getString(storefrontKey), kept.Region)
			entry = upsert(entry)
			current = entry.choiceID()
			s.setNativeToken(entry.ID, inUse)
		}
		if current == "" {
			if strings.HasPrefix(oldCurrent, accountPrefix) {
				for _, a := range list {
					if a.choiceID() == oldCurrent {
						current = oldCurrent
					}
				}
			}
		}
		s.saveAccounts(list)
		if current != "" {
			s.storage.set(currentKey, current)
		} else if strings.HasPrefix(oldCurrent, "own:") || strings.HasPrefix(oldCurrent, "wrapper:") {
			s.storage.remove(currentKey)
		}
		s.storage.remove(givenTokenKey, wrapperUsedKey, wrapperAcctKey)
		s.storage.set(accountsVersionKey, "2")
		s.settings.remove("mediaUserToken", "wrapperAccount", "wrapper", "wrapperKey", "source", "wrapperMode")
	})
}

// Who's signed in, as the web player shows them: the name and picture of
// their Apple Music profile, or, without one, the picture of their account.
// Kept for a day, as the app asks for the account often.

type profile struct {
	Name     string `json:"name,omitempty"`
	ImageURL string `json:"imageUrl,omitempty"`
	At       int64  `json:"at"`
}

const profileKept = 24 * time.Hour

func (s *Source) profile() profile {
	var kept profile
	if s.storage.get(profileKey, &kept) && s.now()-kept.At < profileKept.Milliseconds() {
		return kept
	}
	found, social, ok := s.fetchProfile(reqOpts{})
	// Apple not answering isn't who they are: try again next time.
	if ok {
		s.storage.set(profileKey, found)
		s.noteSocial(social)
	}
	return found
}

// noteSocial keeps the profile's ID of the current account, which may have
// made one since it was added.
func (s *Source) noteSocial(social string) {
	if social == "" {
		return
	}
	s.acctMu.Lock()
	defer s.acctMu.Unlock()
	a, ok := s.currentAccount()
	if !ok || a.Social == social {
		return
	}
	s.updateAccountLocked(a.ID, func(stored *accountEntry) { stored.Social = social })
}

// fetchProfile asks Apple for the profile, answering its ID too, and
// whether Apple answered.
func (s *Source) fetchProfile(o reqOpts) (found profile, social string, ok bool) {
	found = profile{At: s.now()}
	tok := o.token
	if tok == "" && !o.anonymous {
		tok = s.userToken()
	}
	if tok == "" {
		return found, "", false
	}
	prof, err := s.sharedAMPClient().UserProfile(s.ctx, tok)
	if err != nil && o.token == "" && ampapi.IsUserTokenRejected(err) && s.renewRefused(tok) {
		if refreshed := s.userToken(); refreshed != "" && refreshed != tok {
			prof, err = s.sharedAMPClient().UserProfile(s.ctx, refreshed)
		}
	}
	if err != nil {
		return found, "", false
	}
	found.Name = prof.Name
	if prof.AvatarURL != "" {
		found.ImageURL = strings.Replace(art(&artwork{URL: prof.AvatarURL}), "{size}x{size}", "300x300", 1)
	}
	return found, prof.SocialID, true
}

func (s *Source) account() (*music.Account, error) {
	s.migrate()
	if !s.signedIn() {
		return nil, nil
	}
	var (
		wg    sync.WaitGroup
		p     profile
		sf    string
		sfErr error
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		p = s.profile()
	}()
	sf, sfErr = s.storefront()
	wg.Wait()
	if sfErr != nil {
		return nil, sfErr
	}
	cur, hasEntry := s.currentAccount()
	name := p.Name
	if name == "" && hasEntry {
		name = displayName(cur)
	}
	if name == "" {
		name = fallbackName(sf)
	}
	if hasEntry {
		s.snapshot(p, sf)
	}
	id := s.current()
	return &music.Account{ID: id, Name: name, ImageURL: p.ImageURL}, nil
}

// snapshot keeps what the list shows of the current account, as it's now.
func (s *Source) snapshot(p profile, sf string) {
	s.acctMu.Lock()
	defer s.acctMu.Unlock()
	a, ok := s.currentAccount()
	if !ok || a.Name == p.Name && a.ImageURL == p.ImageURL && a.Storefront == sf {
		return
	}
	s.updateAccountLocked(a.ID, func(stored *accountEntry) {
		stored.Name, stored.ImageURL, stored.Storefront = p.Name, p.ImageURL, sf
	})
}
