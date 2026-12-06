package applemusic

import (
	"cmp"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"ringo/internal/i18n"
	"ringo/internal/music"

	"github.com/AMDL-Web/amcore-go/wrapperhost"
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
	SignInMethodWeb         = "web"
	SignInMethodToken       = "token"
	SignInMethodRemote      = "remote"
	SignInMethodRemoteToken = "remote-token"
	SignInMethodBuiltin     = "builtin"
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
	switch method {
	case SignInMethodWeb, SignInMethodToken, SignInMethodRemote, SignInMethodRemoteToken, SignInMethodBuiltin:
		return true
	}
	return false
}

// wrapperSuppliesToken says the wrapper is the account: it supplies and
// refreshes the media-user-token. With remote-token the token is the account
// and the wrapper only decrypts.
func wrapperSuppliesToken(method string) bool {
	return method == SignInMethodRemote || method == SignInMethodBuiltin
}

func methodUsesWrapper(method string) bool {
	return wrapperSuppliesToken(method) || method == SignInMethodRemoteToken
}

func methodHasManualToken(method string) bool {
	return method == SignInMethodToken || method == SignInMethodRemoteToken
}

func cookieValue(cookie, name string) string {
	for _, part := range strings.Split(cookie, ";") {
		at := strings.Index(part, "=")
		if at > 0 && strings.TrimSpace(part[:at]) == name {
			v := strings.TrimSpace(part[at+1:])
			if d, err := url.PathUnescape(v); err == nil {
				return d
			}
			return v
		}
	}
	return ""
}

var (
	cookiePrefix = regexp.MustCompile(`(?i)^cookie:\s*`)
	tokenCookie  = regexp.MustCompile(`(^|[\s;])media-user-token=`)
	quoted       = regexp.MustCompile(`^"(.*)"$`)
	notAToken    = regexp.MustCompile(`[\s;,]`)
	instanceID   = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// tokenIn is the token in what the listener pasted. The window can't sign
// in to an account that signs in with a passkey or a security key, as it has
// no WebAuthn: such a listener copies the media-user-token out of their own
// browser's cookies for music.apple.com, as the token alone or the cookies
// as copied.
func tokenIn(given string) string {
	given = strings.TrimSpace(given)
	cookie := cookiePrefix.ReplaceAllString(given, "")
	if tokenCookie.MatchString(cookie) {
		given = cookieValue(cookie, "media-user-token")
	}
	return strings.TrimSpace(quoted.ReplaceAllString(given, "$1"))
}

func cleanToken(token string) (string, error) {
	token = tokenIn(token)
	if token == "" || notAToken.MatchString(token) {
		return "", fail("setup", i18n.T("That isn't a media-user-token: paste the value of the media-user-token cookie"))
	}
	return token, nil
}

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

// become makes token the one used, for the account named current, and
// forgets what was kept for whoever was before. sf is the account's
// storefront, if it's known. Under acctMu.
func (s *Source) become(current, token, sf string) {
	s.storage.set(userTokenKey, token)
	s.storage.remove(storefrontKey, profileKey)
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
	s.storage.remove(userTokenKey, storefrontKey, profileKey, currentKey, wrapperAcctKey)
	s.forgetLibrary()
}

// activateAccount makes a current after its token has been accepted. The
// wrapper follows the account: its own remote one, the built-in one, or none.
func (s *Source) activateAccount(a accountEntry, token, sf string) error {
	s.acctMu.Lock()
	if sf == "" {
		sf = a.Storefront
	}
	s.become(a.choiceID(), token, sf)
	s.touchAccountLocked(a.ID)
	s.acctMu.Unlock()
	_, err := s.configureCurrentWrapper()
	return err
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

func endpointSame(a accountEntry, method, wrapperURL string) bool {
	if a.Method != method {
		return false
	}
	if !methodUsesWrapper(method) || method == SignInMethodBuiltin {
		return true
	}
	return strings.EqualFold(strings.TrimRight(a.WrapperURL, "/"), strings.TrimRight(wrapperURL, "/"))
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
		case SignInMethodWeb, SignInMethodToken:
			if entry.Social != "" && a.Social == entry.Social || entry.Token != "" && a.Token == entry.Token {
				at = i
			}
		case SignInMethodRemoteToken:
			if endpointSame(a, entry.Method, entry.WrapperURL) && (entry.Social != "" && a.Social == entry.Social || entry.Token != "" && a.Token == entry.Token) {
				at = i
			}
		case SignInMethodRemote, SignInMethodBuiltin:
			if entry.Selector != "" && a.Selector == entry.Selector && endpointSame(a, entry.Method, entry.WrapperURL) {
				at = i
			}
			if entry.AppleID != "" && a.AppleID != "" && strings.EqualFold(a.AppleID, entry.AppleID) && endpointSame(a, entry.Method, entry.WrapperURL) {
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
		return nil, fail("unsupported", i18n.T("This sign-in method isn't known"))
	}
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()
	switch method {
	case SignInMethodWeb, SignInMethodToken:
		return s.addTokenAccountLocked(method, fields)
	case SignInMethodRemoteToken:
		return s.addTokenAccountLocked(method, fields)
	case SignInMethodRemote:
		return s.addRemoteAccountLocked(fields)
	case SignInMethodBuiltin:
		return s.addBuiltinAccountLocked(fields)
	}
	panic("unreachable")
}

func (s *Source) addTokenAccountLocked(method string, fields music.AccountFields) (*music.Account, error) {
	token, err := cleanToken(fields.Token)
	if err != nil {
		return nil, err
	}
	entry := accountEntry{Method: method, Token: token}
	if method == SignInMethodRemoteToken {
		u, err := normalizeWrapperURL(fields.WrapperURL)
		if err != nil {
			return nil, err
		}
		entry.WrapperURL = u
		entry.WrapperKey = strings.TrimSpace(fields.WrapperKey)
	}
	w, err := s.whoIs(token)
	if errors.Is(err, music.ErrSignIn) {
		return nil, fail("setup", i18n.T("Apple Music didn't accept this Media User Token. Copy a new one and try again."))
	}
	if err != nil {
		return nil, err
	}
	rememberWho(&entry, token, w)
	entry = s.upsertAccount(entry)
	if err := s.activateAccount(entry, entry.Token, w.storefront); err != nil {
		return nil, err
	}
	s.storage.set(profileKey, w.profile)
	return s.account()
}

func (s *Source) addRemoteAccountLocked(fields music.AccountFields) (*music.Account, error) {
	u, err := normalizeWrapperURL(fields.WrapperURL)
	if err != nil {
		return nil, err
	}
	entry := accountEntry{
		Method:     SignInMethodRemote,
		WrapperURL: u,
		WrapperKey: strings.TrimSpace(fields.WrapperKey),
		Selector:   strings.TrimSpace(fields.Selector),
	}
	got, w, err := s.prepareWrapperAccount(entry)
	if err != nil {
		s.restoreWrapperAfterFailedAdd()
		return nil, err
	}
	entry.Selector = got.selector
	entry.AppleID = firstNonEmptyString(got.appleID, entry.AppleID)
	entry.Storefront = firstNonEmptyString(w.storefront, got.region)
	rememberWho(&entry, "", w)
	entry.Token = ""
	entry = s.upsertAccount(entry)
	if err := s.usePreparedWrapperAccount(entry, got, w); err != nil {
		return nil, err
	}
	return s.account()
}

func (s *Source) addBuiltinAccountLocked(fields music.AccountFields) (*music.Account, error) {
	appleID := strings.TrimSpace(fields.AppleID)
	if appleID == "" || fields.Password == "" {
		return nil, fail("setup", i18n.T("Enter your Apple ID and password"))
	}
	entry := accountEntry{Method: SignInMethodBuiltin, AppleID: appleID}
	if !s.usesLocalHiro() {
		if err := s.ensureNativeRuntime(s.ctx); err != nil {
			return nil, fail("setup", i18n.Tf("Couldn't download the built-in wrapper component: %s", err.Error()))
		}
	}
	if _, err := s.configureWrapperFor(entry); err != nil {
		return nil, wrapperHostError(err)
	}
	h, err := s.wrapperHost()
	if err != nil {
		return nil, err
	}
	var out struct {
		NeedsCode bool
		SignedIn  bool
		Message   string
		Token     string
		Region    string
		Account   string
		Instance  string
		Next      int64
	}
	var login wrapperhost.LoginResult
	if strings.TrimSpace(fields.Code) != "" {
		login, err = h.SubmitCode(s.ctx, appleID, fields.Password, fields.Code)
	} else {
		login, err = h.Login(s.ctx, appleID, fields.Password)
	}
	if err != nil {
		s.releaseBuiltinLogin()
		s.restoreWrapperAfterFailedAdd()
		return nil, wrapperHostError(err)
	}
	out.NeedsCode, out.SignedIn, out.Message = login.NeedsCode, login.SignedIn, login.Message
	out.Token, out.Region, out.Account, out.Instance, out.Next = login.Token, login.Region, login.Account, login.Instance, login.Next
	if out.NeedsCode {
		// Keep the local wrapper VM alive until the user submits the 2FA code;
		// restoring Mode "none" here would stop amdl-vz and drop the pending session.
		s.holdBuiltinLogin(h)
		message := out.Message
		if message == "" {
			message = i18n.T("Enter the verification code sent to your device.")
		}
		return nil, &music.NeedsCodeError{Message: message}
	}
	s.releaseBuiltinLogin()
	if !out.SignedIn || out.Token == "" {
		message := localizeWrapperMessage(out.Message)
		if message == "" {
			message = i18n.T("Apple Music didn't sign you in")
		}
		s.restoreWrapperAfterFailedAdd()
		return nil, fail("signIn", message)
	}
	entry.Selector = firstNonEmptyString(out.Instance, out.Account)
	if entry.AppleID == "" || instanceID.MatchString(entry.AppleID) {
		entry.AppleID = appleID
	}
	w, err := s.whoIs(out.Token)
	if err != nil {
		s.restoreWrapperAfterFailedAdd()
		if errors.Is(err, music.ErrSignIn) {
			return nil, fail("setup", i18n.T("Apple Music didn't accept the token of the wrapper's account. Log it in to the wrapper again."))
		}
		return nil, err
	}
	rememberWho(&entry, "", w)
	entry.Token = ""
	entry.Storefront = firstNonEmptyString(w.storefront, strings.ToLower(out.Region))
	entry = s.upsertAccount(entry)
	got := &preparedWrapper{
		selector: entry.Selector,
		appleID:  entry.AppleID,
		region:   strings.ToLower(out.Region),
		token: wrapperToken{
			Token: out.Token,
			Next:  out.Next,
		},
	}
	if err := s.usePreparedWrapperAccount(entry, got, w); err != nil {
		return nil, err
	}
	return s.account()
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
			if k := s.wrapperInUse(); k != nil && k.AccountID == a.ID {
				return s.account()
			}
		} else if s.userToken() == a.Token && !a.TokenRejected {
			return s.account()
		}
	}
	if wrapperSuppliesToken(a.Method) {
		got, w, err := s.prepareWrapperAccount(a)
		if err != nil {
			s.configureCurrentWrapper()
			return nil, err
		}
		if err := s.usePreparedWrapperAccount(a, got, w); err != nil {
			return nil, err
		}
		return s.account()
	}
	w, err := s.whoIs(a.Token)
	if errors.Is(err, music.ErrSignIn) {
		if methodHasManualToken(a.Method) {
			s.markTokenRejected(a.ID)
			return nil, fail("signIn", i18n.T("This token was rejected. Paste a new one."))
		}
		return nil, fail("signIn", i18n.T("Apple Music didn't accept this account's sign-in. Sign in again."))
	}
	if err != nil {
		return nil, err
	}
	s.acctMu.Lock()
	s.updateAccountLocked(a.ID, func(stored *accountEntry) { rememberWho(stored, a.Token, w) })
	a.Social, a.Storefront, a.Name, a.ImageURL = w.social, w.storefront, w.Name, w.ImageURL
	a.TokenRejected = false
	s.acctMu.Unlock()
	if err := s.activateAccount(a, a.Token, w.storefront); err != nil {
		return nil, err
	}
	s.storage.set(profileKey, w.profile)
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
		Token:      a.Token,
		WrapperURL: a.WrapperURL,
		WrapperKey: a.WrapperKey,
		Selector:   a.Selector,
		AppleID:    a.AppleID,
	}, nil
}

// updateAccount replaces the editable fields of an account. The method itself
// doesn't change. Editing the current account applies it at once; a token or
// wrapper that fails leaves everything as it was.
func (s *Source) updateAccount(id string, fields music.AccountFields) error {
	s.migrate()
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()
	a, ok := s.accountByChoiceID(id)
	if !ok {
		return fail("unavailable", i18n.T("This account isn't here anymore"))
	}
	next := a
	switch a.Method {
	case SignInMethodWeb:
		return fail("unsupported", i18n.T("Sign in on Apple's page again to renew this account"))
	case SignInMethodToken, SignInMethodRemoteToken:
		token, err := cleanToken(fields.Token)
		if err != nil {
			return err
		}
		w, err := s.whoIs(token)
		if errors.Is(err, music.ErrSignIn) {
			return fail("setup", i18n.T("Apple Music didn't accept this Media User Token. Copy a new one and try again."))
		}
		if err != nil {
			return err
		}
		rememberWho(&next, token, w)
		if a.Method == SignInMethodRemoteToken {
			u, err := normalizeWrapperURL(fields.WrapperURL)
			if err != nil {
				return err
			}
			next.WrapperURL = u
			next.WrapperKey = strings.TrimSpace(fields.WrapperKey)
		}
	case SignInMethodRemote:
		u, err := normalizeWrapperURL(fields.WrapperURL)
		if err != nil {
			return err
		}
		next.WrapperURL = u
		next.WrapperKey = strings.TrimSpace(fields.WrapperKey)
		next.Selector = strings.TrimSpace(fields.Selector)
		if s.current() == id {
			got, w, err := s.prepareWrapperAccount(next)
			if err != nil {
				s.configureCurrentWrapper()
				return err
			}
			next.Selector = got.selector
			next.AppleID = firstNonEmptyString(got.appleID, next.AppleID)
			rememberWho(&next, "", w)
			next.Token = ""
			s.acctMu.Lock()
			s.updateAccountLocked(next.ID, func(stored *accountEntry) { *stored = next })
			s.acctMu.Unlock()
			return s.usePreparedWrapperAccount(next, got, w)
		}
		selector, appleID, _, err := s.probeWrapperAccount(next)
		s.configureCurrentWrapper()
		if err != nil {
			return err
		}
		next.Selector, next.AppleID = selector, firstNonEmptyString(appleID, next.AppleID)
	case SignInMethodBuiltin:
		return fail("unsupported", i18n.T("An Apple ID account has nothing to edit"))
	}
	s.acctMu.Lock()
	s.updateAccountLocked(next.ID, func(stored *accountEntry) { *stored = next })
	s.acctMu.Unlock()
	if s.current() == id {
		return s.activateAccount(next, next.Token, next.Storefront)
	}
	return nil
}

// removeAccount forgets an account. Removing the current one goes on as the
// account used last, if there's another, or signs out.
func (s *Source) removeAccount(id string) error {
	s.migrate()
	s.acctOpMu.Lock()
	defer s.acctOpMu.Unlock()
	a, ok := s.accountByChoiceID(id)
	if !ok {
		return fail("unavailable", i18n.T("This account isn't here anymore"))
	}
	wasCurrent := s.current() == id
	list := slices.DeleteFunc(s.accountList(), func(x accountEntry) bool { return x.ID == a.ID })
	s.acctMu.Lock()
	s.saveAccounts(list)
	if wasCurrent {
		s.signOut()
	}
	s.acctMu.Unlock()
	if a.Method == SignInMethodBuiltin {
		selector := firstNonEmptyString(a.Selector, a.AppleID)
		stillUsed := false
		for _, other := range list {
			if other.Method == SignInMethodBuiltin && strings.EqualFold(firstNonEmptyString(other.Selector, other.AppleID), selector) {
				stillUsed = true
				break
			}
		}
		if selector != "" && !stillUsed {
			if h, err := s.wrapperHost(); err == nil {
				_ = h.LogoutAccount(s.ctx, selector)
			}
		}
	}
	if !wasCurrent {
		return nil
	}
	if len(list) == 0 {
		_, err := s.configureCurrentWrapper()
		return err
	}
	last := slices.MaxFunc(list, func(a, b accountEntry) int { return cmp.Compare(a.Used, b.Used) })
	_, err := s.useAccountLocked(last.choiceID())
	if err != nil {
		s.acctMu.Lock()
		s.signOut()
		s.acctMu.Unlock()
		s.configureCurrentWrapper()
	}
	return nil
}

// leave signs out of the current account, forgetting it, and goes on as the
// account used last, if there's another. An account whose wrapper holds its
// sign-in has nothing here to sign out of; remove it instead.
func (s *Source) leave() error {
	s.migrate()
	a, ok := s.currentAccount()
	if ok && wrapperSuppliesToken(a.Method) && s.signedIn() {
		return fail("unsupported", i18n.T("An account the wrapper holds can't be signed out of: switch to another account instead"))
	}
	if !ok {
		return nil
	}
	return s.removeAccount(a.choiceID())
}

func (s *Source) webSignInToken() (string, error) {
	if s.webSignIn == nil {
		return "", fail("unsupported", i18n.T("This computer can't show the page to sign in on"))
	}
	cookie, err := s.webSignIn(WebSignIn{
		Name:      "Apple Music",
		URL:       s.web + "/us/browse",
		CookiesOf: s.web,
		Until:     []string{"media-user-token"},
		UserAgent: userAgent,
	})
	if err != nil {
		return "", err
	}
	token := cookieValue(cookie, "media-user-token")
	if token == "" {
		return "", errors.New(i18n.T("Apple Music didn't sign you in"))
	}
	return token, nil
}

func (s *Source) signIn() (*music.Account, error) {
	token, err := s.webSignInToken()
	if err != nil {
		return nil, err
	}
	return s.addAccount(SignInMethodWeb, music.AccountFields{Token: token})
}

func (s *Source) signInRemoteWeb(wrapperURL, wrapperKey string) (*music.Account, error) {
	u, err := normalizeWrapperURL(wrapperURL)
	if err != nil {
		return nil, err
	}
	token, err := s.webSignInToken()
	if err != nil {
		return nil, err
	}
	return s.addAccount(SignInMethodRemoteToken, music.AccountFields{
		Token:      token,
		WrapperURL: u,
		WrapperKey: wrapperKey,
	})
}

func (s *Source) probeRemoteWrapper(wrapperURL, wrapperKey string) (*music.RemoteWrapperInfo, error) {
	if _, err := normalizeWrapperURL(wrapperURL); err != nil {
		return nil, err
	}
	h, err := s.wrapperHost()
	if err != nil {
		return nil, err
	}
	// Pass raw wrapperURL so ProbeRemote can try the alternate scheme when
	// the user omitted http:// or https://.
	probe, err := h.ProbeRemote(s.ctx, wrapperURL, wrapperKey)
	if err != nil {
		return nil, wrapperHostError(err)
	}
	accts := make([]music.RemoteWrapperAccount, 0, len(probe.Accounts))
	for _, a := range probe.Accounts {
		accts = append(accts, music.RemoteWrapperAccount{
			ID:     a.ID,
			Name:   a.Name,
			Region: strings.ToLower(a.Region),
			Ready:  a.Ready,
		})
	}
	return &music.RemoteWrapperInfo{
		URL:             probe.URL,
		StatusSupported: probe.StatusSupported,
		Accounts:        accts,
	}, nil
}

// accounts lists the accounts signed in to here, in the order they were added.
func (s *Source) accounts(fresh bool) ([]music.AccountChoice, error) {
	s.migrate()
	cur := s.current()
	var out []music.AccountChoice
	for _, a := range s.accountList() {
		out = append(out, music.AccountChoice{
			ID: a.choiceID(), Name: displayName(a), ImageURL: a.ImageURL, Region: a.Storefront,
			Method: a.Method, Lossless: s.accountLossless(a), TokenRejected: a.TokenRejected,
			Shared: wrapperSuppliesToken(a.Method), Current: cur == a.choiceID() && s.signedIn(), Used: usedAt(a.Used),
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
		given := tokenIn(s.Setting("mediaUserToken"))
		if given != "" && notAToken.MatchString(given) {
			given = ""
		}
		var p profile
		s.storage.get(profileKey, &p)
		inUse := s.userToken()
		kept := legacyFromWrapper{}
		haveKept := s.storage.get(wrapperAcctKey, &kept)
		mode := sourceMode(s.Setting("source"))
		if mode == "" {
			mode = sourceMode(s.Setting("wrapperMode"))
		}
		remoteURL := strings.TrimRight(strings.TrimSpace(s.Setting("wrapper")), "/")
		remoteKey := strings.TrimSpace(s.Setting("wrapperKey"))
		named := strings.TrimSpace(s.Setting("wrapperAccount"))
		for i := range list {
			if list[i].ID == "" {
				list[i].ID = uuid()
			}
			if list[i].Method == "" {
				if remoteURL != "" && list[i].Token != "" {
					list[i].Method = SignInMethodRemoteToken
					list[i].WrapperURL, list[i].WrapperKey = remoteURL, remoteKey
				} else {
					list[i].Method = SignInMethodWeb
					if given != "" && list[i].Token == given {
						list[i].Method = SignInMethodToken
					}
				}
			}
		}
		oldCurrent := s.current()
		current := ""
		upsert := func(entry accountEntry) accountEntry {
			for i := range list {
				if list[i].Method == entry.Method && entry.Selector != "" && list[i].Selector == entry.Selector && endpointSame(list[i], entry.Method, entry.WrapperURL) {
					return list[i]
				}
				if list[i].Method == entry.Method && entry.Token != "" && list[i].Token == entry.Token {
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
			method := SignInMethodRemote
			if mode == SignInMethodBuiltin || mode == "local" || mode == "" && remoteURL == "" {
				method = SignInMethodBuiltin
			}
			entry := accountEntry{Method: method, Selector: pick, Used: s.now()}
			if method == SignInMethodRemote {
				entry.WrapperURL, entry.WrapperKey = remoteURL, remoteKey
			}
			if kept.Name != "" && !instanceID.MatchString(kept.Name) && !strings.EqualFold(kept.Name, kept.Region) {
				entry.AppleID = kept.Name
			}
			entry.Name, entry.ImageURL = p.Name, p.ImageURL
			entry.Storefront = firstNonEmptyString(s.storage.getString(storefrontKey), kept.Region)
			entry = upsert(entry)
			current = entry.choiceID()
			s.storage.set(wrapperAcctKey, fromWrapper{
				AccountID: entry.ID,
				Of:        wrapperOfAccount(entry),
				Token:     inUse,
				Next:      kept.Next,
			})
		} else if inUse != "" {
			var entry *accountEntry
			for i := range list {
				if list[i].Token == inUse {
					entry = &list[i]
					break
				}
			}
			if entry == nil {
				e := accountEntry{ID: uuid(), Token: inUse, Method: SignInMethodWeb}
				if remoteURL != "" {
					e.Method, e.WrapperURL, e.WrapperKey = SignInMethodRemoteToken, remoteURL, remoteKey
				} else if given == inUse {
					e.Method = SignInMethodToken
				}
				list = append(list, e)
				entry = &list[len(list)-1]
			}
			entry.Name, entry.ImageURL = firstNonEmptyString(entry.Name, p.Name), firstNonEmptyString(entry.ImageURL, p.ImageURL)
			entry.Storefront = firstNonEmptyString(entry.Storefront, s.storage.getString(storefrontKey))
			entry.Used = s.now()
			current = entry.choiceID()
		}

		// A configured remote wrapper becomes a remote-wrapper account even when
		// nothing signed in with it yet; its selector empty means the wrapper's
		// only or first account, as adding one does now.
		if remoteURL != "" {
			selector := ""
			if mode == "remote" {
				selector = named
			}
			upsert(accountEntry{Method: SignInMethodRemote, WrapperURL: remoteURL, WrapperKey: remoteKey, Selector: selector})
		} else if named != "" && inUse == "" {
			method := SignInMethodRemote
			if mode == "local" {
				method = SignInMethodBuiltin
			}
			upsert(accountEntry{Method: method, Selector: named})
		}
		if given != "" && given != inUse {
			if remoteURL != "" {
				upsert(accountEntry{Method: SignInMethodRemoteToken, WrapperURL: remoteURL, WrapperKey: remoteKey, Token: given})
			} else {
				upsert(accountEntry{Method: SignInMethodToken, Token: given})
			}
		}
		if current == "" {
			if own, ok := strings.CutPrefix(oldCurrent, "own:"); ok {
				for _, a := range list {
					if a.ID == own {
						current = a.choiceID()
					}
				}
			} else if strings.HasPrefix(oldCurrent, accountPrefix) {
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
		s.storage.remove(givenTokenKey, wrapperUsedKey)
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
	var (
		wg         sync.WaitGroup
		mine, own  *body
		errS, errO error
	)
	ask := func(path string, into **body, e *error) {
		defer wg.Done()
		*into, *e = s.api("/v1/me"+path, nil, o)
	}
	wg.Add(2)
	go ask("/social-profile", &mine, &errS)
	go ask("/account", &own, &errO)
	wg.Wait()
	found = profile{At: s.now()}
	var picture *artwork
	if mine != nil && len(mine.Data) > 0 && mine.Data[0] != nil {
		a := mine.Data[0].attrs()
		found.Name = a.Name
		picture = a.Artwork
		social = mine.Data[0].ID
	}
	if picture == nil && own != nil && len(own.Data) > 0 && own.Data[0] != nil {
		picture = own.Data[0].attrs().AvatarArtwork
	}
	found.ImageURL = strings.Replace(art(picture), "{size}x{size}", "300x300", 1)
	return found, social, errS == nil || errO == nil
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
	return &music.Account{ID: id, Name: name, ImageURL: p.ImageURL, Shared: hasEntry && wrapperSuppliesToken(cur.Method)}, nil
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
