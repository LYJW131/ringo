package applemusic

import (
	"errors"
	"strings"
	"time"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"ringo/internal/i18n"
	"ringo/internal/music"
)

// Native Apple ID token lifecycle: amcore.Manager mints and refreshes each
// Apple ID account's media-user-token directly in-process via SAP +
// createMusicToken without any external wrapper.

type fromWrapper struct {
	AccountID string `json:"accountId"`
	Of        string `json:"of"`
	Token     string `json:"token"`
	Next      int64  `json:"next"`
}

type preparedNative struct {
	selector string
	appleID  string
	region   string
	token    amcore.Token
}

func nativeKeyOfAccount(a accountEntry) string {
	return a.Method + "\n" + firstNonEmptyString(a.Selector, a.AppleID)
}

func (s *Source) keptFromWrapper() *fromWrapper {
	var k fromWrapper
	if !s.storage.get(wrapperAcctKey, &k) {
		return nil
	}
	return &k
}

func (s *Source) wrapperInUse() *fromWrapper {
	k := s.keptFromWrapper()
	a, ok := s.currentAccount()
	if k == nil || !ok || k.AccountID != a.ID || k.Token != s.userToken() {
		return nil
	}
	return k
}

func tokenRefreshDelay(next time.Time, now time.Time) time.Duration {
	if next.IsZero() {
		return time.Hour
	}
	d := next.Sub(now)
	if d < time.Minute {
		return time.Minute
	}
	if d > time.Hour {
		return time.Hour
	}
	return d
}

// prepareNativeAccount switches the in-process engine to a's selector, mints a
// media-user-token, and verifies it with Apple before committing.
func (s *Source) prepareNativeAccount(a accountEntry) (*preparedNative, who, error) {
	if a.Method != SignInMethodBuiltin {
		return nil, who{}, fail("unsupported", i18n.T("This account isn't signed in with Apple ID"))
	}
	sel := firstNonEmptyString(a.Selector, a.AppleID)
	tok, err := s.ensureNativeToken(s.ctx, sel, false)
	if err != nil {
		return nil, who{}, err
	}
	w, err := s.whoIs(tok.MusicToken)
	if errors.Is(err, music.ErrSignIn) {
		// Retry once with a forced refresh in case the cached token expired.
		tok, err = s.ensureNativeToken(s.ctx, sel, true)
		if err != nil {
			return nil, who{}, err
		}
		w, err = s.whoIs(tok.MusicToken)
		if errors.Is(err, music.ErrSignIn) {
			return nil, who{}, fail("signIn", i18n.T("Apple Music didn't accept this account's sign-in. Sign in again."))
		}
	}
	if err != nil {
		return nil, who{}, err
	}
	return &preparedNative{
		selector: firstNonEmptyString(tok.AccountID, sel),
		appleID:  firstNonEmptyString(tok.AccountName, a.AppleID),
		region:   strings.ToLower(tok.Region),
		token:    tok,
	}, w, nil
}

func (s *Source) usePreparedNativeAccount(a accountEntry, got *preparedNative, w who) error {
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
	next := s.now() + tokenRefreshDelay(got.token.NextRefreshAt, s.clk.Now()).Milliseconds()
	s.storage.set(wrapperAcctKey, fromWrapper{
		AccountID: a.ID,
		Of:        nativeKeyOfAccount(a),
		Token:     got.token.MusicToken,
		Next:      next,
	})
	s.acctMu.Unlock()
	if err := s.activateAccount(a, got.token.MusicToken, w.storefront); err != nil {
		return err
	}
	s.storage.set(profileKey, w.profile)
	return nil
}

const renewRetry = 5 * time.Minute

type renewCall struct {
	done  chan struct{}
	token string
	err   error
}

func (s *Source) renew(force bool) (string, error) {
	s.renewMu.Lock()
	if c := s.renewing; c != nil {
		s.renewMu.Unlock()
		<-c.done
		return c.token, c.err
	}
	c := &renewCall{done: make(chan struct{})}
	s.renewing = c
	s.renewMu.Unlock()
	c.token, c.err = s.doRenew(force)
	s.renewMu.Lock()
	s.renewing = nil
	s.renewMu.Unlock()
	close(c.done)
	return c.token, c.err
}

func (s *Source) doRenew(force bool) (string, error) {
	was := s.wrapperInUse()
	if was == nil {
		return "", nil
	}
	a, ok := s.currentAccount()
	if !ok || a.Method != SignInMethodBuiltin || was.Of != nativeKeyOfAccount(a) {
		return "", nil
	}
	sel := firstNonEmptyString(a.Selector, a.AppleID)
	tok, err := s.ensureNativeToken(s.ctx, sel, force)
	if err != nil {
		if k := s.wrapperInUse(); k != nil && k.Token == was.Token {
			again := *was
			again.Next = s.now() + renewRetry.Milliseconds()
			s.storage.set(wrapperAcctKey, again)
		}
		return "", err
	}
	s.acctMu.Lock()
	defer s.acctMu.Unlock()
	if k := s.wrapperInUse(); k == nil || k.Token != was.Token || nativeKeyOfAccount(a) != was.Of {
		return "", nil
	}
	next := s.now() + tokenRefreshDelay(tok.NextRefreshAt, s.clk.Now()).Milliseconds()
	s.storage.set(wrapperAcctKey, fromWrapper{
		AccountID: a.ID,
		Of:        was.Of,
		Token:     tok.MusicToken,
		Next:      next,
	})
	s.storage.set(userTokenKey, tok.MusicToken)
	return tok.MusicToken, nil
}

func (s *Source) renewIfDue() {
	k := s.wrapperInUse()
	if k == nil || s.now() < k.Next {
		return
	}
	s.renewMu.Lock()
	busy := s.renewing != nil
	s.renewMu.Unlock()
	if !busy {
		s.spawn(func() { _, _ = s.renew(false) })
	}
}

func (s *Source) renewRefused(refused string) bool {
	if k := s.wrapperInUse(); k == nil || k.Token != refused {
		return false
	}
	got, err := s.renew(true)
	return err == nil && got != "" && got != refused
}
