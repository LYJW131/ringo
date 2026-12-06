package applemusic

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"ringo/internal/i18n"
	"ringo/internal/music"

	"github.com/AMDL-Web/amcore-go/wrapperhost"
)

// The wrapper side of accounts. A remote or built-in wrapper account is the
// account the wrapper holds: the wrapper supplies its media-user-token and
// refreshes it. A remote-token account is the pasted token itself; the same
// remote wrapper only decrypts for it. In either case the active account's
// wrapper endpoint is the one amhelper decrypts through.

// fromWrapper is what the wrapper gave for the current account, kept in
// storage ("wrapperAccount"). The token itself is the current media-user-token
// too; Next is when to ask the wrapper again, in ms.
type fromWrapper struct {
	AccountID string `json:"accountId"`
	// Of is the account's wrapper configuration as wrapperOfAccount says it,
	// so an edited endpoint or selector doesn't look like the same sign-in.
	Of    string `json:"of"`
	Token string `json:"token"`
	Next  int64  `json:"next"`
}

type wrapperToken = wrapperhost.Token

// preparedWrapper is a wrapper account ready to switch to: its exact selector
// and what the wrapper and Apple said of it.
type preparedWrapper struct {
	selector string
	appleID  string
	region   string
	token    wrapperToken
}

func normalizeWrapperURL(rawurl string) (string, error) {
	u, err := wrapperhost.NormalizeRemoteURL(rawurl)
	if err != nil {
		return "", wrapperHostError(err)
	}
	return u, nil
}

// wrapperOfAccount is the wrapper configuration of an account as one string.
// The key participates only as its hash: it is already in the account's own
// fields, and needn't be duplicated here.
func wrapperOfAccount(a accountEntry) string {
	sum := sha256.Sum256([]byte(a.WrapperKey))
	return a.Method + "\n" + strings.TrimRight(a.WrapperURL, "/") + "\n" + hex.EncodeToString(sum[:8]) + "\n" + a.Selector
}

func (s *Source) keptFromWrapper() *fromWrapper {
	var k fromWrapper
	if !s.storage.get(wrapperAcctKey, &k) {
		return nil
	}
	return &k
}

// wrapperInUse is what the wrapper gave, while the listener is signed in with it.
func (s *Source) wrapperInUse() *fromWrapper {
	k := s.keptFromWrapper()
	a, ok := s.currentAccount()
	if k == nil || !ok || k.AccountID != a.ID || k.Token != s.userToken() {
		return nil
	}
	return k
}

// wrapperWatcher is the current account's wrapperhost AccountToken watcher.
// It is kept per account and wrapper configuration, so editing one starts the
// watch anew.
func (s *Source) wrapperWatcher(a accountEntry) (*wrapperhost.AccountToken, error) {
	h, err := s.wrapperHost()
	if err != nil {
		return nil, err
	}
	of := wrapperOfAccount(a)
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	if s.watch == nil || s.watchOf != of {
		s.watch = h.WatchAccountToken(a.Selector, nil, nil)
		s.watchOf = of
	}
	return s.watch, nil
}

func canonicalWrapperSelector(acct wrapperhost.Account, fallback string) string {
	if acct.ID != "" {
		return acct.ID
	}
	if acct.Name != "" {
		return acct.Name
	}
	return strings.TrimSpace(fallback)
}

func appleIDOfWrapperName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || instanceID.MatchString(name) {
		return ""
	}
	return name
}

// probeWrapperAccount asks the account's wrapper who its selector names,
// applying wrapperhost's exact selection: instance ID or Apple ID, and empty
// for the only or first ready account.
func (s *Source) probeWrapperAccount(a accountEntry) (selector, appleID, region string, err error) {
	if a.Method == SignInMethodBuiltin && !s.usesLocalHiro() {
		if err := s.ensureNativeRuntime(s.ctx); err != nil {
			return "", "", "", fail("setup", i18n.Tf("Couldn't download the built-in wrapper component: %s", err.Error()))
		}
	}
	if _, err := s.configureWrapperFor(a); err != nil {
		return "", "", "", wrapperHostError(err)
	}
	h, err := s.wrapperHost()
	if err != nil {
		return "", "", "", err
	}
	accts, _, err := h.Accounts(s.ctx)
	if err != nil {
		return "", "", "", wrapperHostError(err)
	}
	acct, err := wrapperhost.SelectAccount(accts, a.Selector)
	if err != nil {
		return "", "", "", wrapperHostError(err)
	}
	return canonicalWrapperSelector(acct, a.Selector), appleIDOfWrapperName(acct.Name), strings.ToLower(acct.Region), nil
}

// prepareWrapperAccount configures the account's wrapper, asks it for the
// account's token through its AccountToken watcher, and asks Apple who that
// token is. Nothing is committed: callers either switch to it or put the
// previous account's wrapper back.
func (s *Source) prepareWrapperAccount(a accountEntry) (*preparedWrapper, who, error) {
	if !wrapperSuppliesToken(a.Method) {
		return nil, who{}, fail("unsupported", i18n.T("This account's wrapper doesn't supply its token"))
	}
	selector, appleID, region, err := s.probeWrapperAccount(a)
	if err != nil {
		return nil, who{}, err
	}
	a.Selector = selector
	if appleID != "" {
		a.AppleID = appleID
	}
	watcher, err := s.wrapperWatcher(a)
	if err != nil {
		return nil, who{}, err
	}
	tok, err := watcher.Refresh(s.ctx)
	if err != nil {
		return nil, who{}, wrapperHostError(err)
	}
	if tok.Instance != "" {
		selector = tok.Instance
	}
	if tok.Account != "" && appleID == "" {
		appleID = appleIDOfWrapperName(tok.Account)
	}
	if tok.Region != "" {
		region = strings.ToLower(tok.Region)
	}
	w, err := s.whoIs(tok.Token)
	if errors.Is(err, music.ErrSignIn) {
		return nil, who{}, fail("setup", i18n.T("Apple Music didn't accept the token of the wrapper's account. Log it in to the wrapper again."))
	}
	if err != nil {
		return nil, who{}, err
	}
	return &preparedWrapper{selector: selector, appleID: appleID, region: region, token: tok}, w, nil
}

// usePreparedWrapperAccount commits a wrapper account whose token Apple has
// accepted. The wrapper host is already configured for it from preparation.
func (s *Source) usePreparedWrapperAccount(a accountEntry, got *preparedWrapper, w who) error {
	if got.selector != "" {
		a.Selector = got.selector
	}
	if got.appleID != "" {
		a.AppleID = got.appleID
	}
	rememberWho(&a, "", w)
	a.Token = ""
	s.acctMu.Lock()
	s.updateAccountLocked(a.ID, func(stored *accountEntry) { *stored = a })
	next := s.now() + wrapperhost.TokenRefreshDelay(got.token.Next, s.clk.Now()).Milliseconds()
	s.storage.set(wrapperAcctKey, fromWrapper{AccountID: a.ID, Of: wrapperOfAccount(a), Token: got.token.Token, Next: next})
	s.acctMu.Unlock()
	if err := s.activateAccount(a, got.token.Token, w.storefront); err != nil {
		return err
	}
	s.storage.set(profileKey, w.profile)
	return nil
}

// restoreWrapperAfterFailedAdd puts the active wrapper back to whoever is
// current after adding an account through another wrapper failed.
func (s *Source) restoreWrapperAfterFailedAdd() {
	s.configureCurrentWrapper()
}

// Asked again a little after the wrapper refreshes the token, though not
// within a minute, nor later than an hour: a wrapper on Cloudflare that was
// asleep answers with a time long past. After a failure, in five minutes.
const renewRetry = 5 * time.Minute

type renewCall struct {
	done  chan struct{}
	token string
	err   error
}

// renew asks the wrapper again for the account signed in with, and takes
// what it gives: the same account, so nothing kept for it is forgotten. Not
// after the listener switched to another account, which account.go sees to.
// Asked twice at once, it asks once.
func (s *Source) renew() (string, error) {
	s.renewMu.Lock()
	if c := s.renewing; c != nil {
		s.renewMu.Unlock()
		<-c.done
		return c.token, c.err
	}
	c := &renewCall{done: make(chan struct{})}
	s.renewing = c
	s.renewMu.Unlock()
	c.token, c.err = s.doRenew()
	s.renewMu.Lock()
	s.renewing = nil
	s.renewMu.Unlock()
	close(c.done)
	return c.token, c.err
}

func (s *Source) doRenew() (string, error) {
	was := s.wrapperInUse()
	if was == nil {
		return "", nil
	}
	a, ok := s.currentAccount()
	if !ok || !wrapperSuppliesToken(a.Method) || was.Of != wrapperOfAccount(a) {
		return "", nil
	}
	if a.Method == SignInMethodBuiltin && !s.usesLocalHiro() {
		if err := s.ensureNativeRuntime(s.ctx); err != nil {
			return "", fail("setup", i18n.Tf("Couldn't download the built-in wrapper component: %s", err.Error()))
		}
	}
	if _, err := s.configureWrapperFor(a); err != nil {
		return "", wrapperHostError(err)
	}
	watcher, err := s.wrapperWatcher(a)
	if err != nil {
		return "", err
	}
	tok, err := watcher.Refresh(s.ctx)
	if err != nil {
		if k := s.wrapperInUse(); k != nil && k.Token == was.Token {
			again := *was
			again.Next = s.now() + renewRetry.Milliseconds()
			s.storage.set(wrapperAcctKey, again)
		}
		return "", wrapperHostError(err)
	}
	s.acctMu.Lock()
	defer s.acctMu.Unlock()
	if k := s.wrapperInUse(); k == nil || k.Token != was.Token || wrapperOfAccount(a) != was.Of {
		return "", nil
	}
	next := s.now() + wrapperhost.TokenRefreshDelay(tok.Next, s.clk.Now()).Milliseconds()
	s.storage.set(wrapperAcctKey, fromWrapper{AccountID: a.ID, Of: was.Of, Token: tok.Token, Next: next})
	s.storage.set(userTokenKey, tok.Token)
	return tok.Token, nil
}

// renewIfDue asks the wrapper again, in the background, once the token it gave is due.
func (s *Source) renewIfDue() {
	k := s.wrapperInUse()
	if k == nil || s.now() < k.Next {
		return
	}
	s.renewMu.Lock()
	busy := s.renewing != nil
	s.renewMu.Unlock()
	if !busy {
		s.spawn(func() { s.renew() })
	}
}

// renewRefused says, after Apple refused the token, whether the wrapper
// gives another, which is then used, as its own refresh may have replaced the
// one refused.
func (s *Source) renewRefused(refused string) bool {
	if k := s.wrapperInUse(); k == nil || k.Token != refused {
		return false
	}
	got, err := s.renew()
	return err == nil && got != "" && got != refused
}
