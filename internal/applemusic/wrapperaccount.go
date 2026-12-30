package applemusic

import (
	"context"
	"errors"
	"strings"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"ringo/internal/i18n"
	"ringo/internal/music"
)

// fetchNativeToken wraps ensureNativeToken so tests can deterministically
// exercise token refresh and mid-refresh account switching without SAP network I/O.
var fetchNativeToken = func(s *Source, ctx context.Context, selector string, forceRefresh bool) (amcore.Token, error) {
	return s.ensureNativeToken(ctx, selector, forceRefresh)
}

// Native Apple ID token lifecycle: amcore.Manager mints, caches, persists
// (session.json), and refreshes each Apple ID account's media-user-token
// directly in-process via SAP + createMusicToken. Ringo does not mirror native
// tokens into storage.json.

type preparedNative struct {
	selector string
	appleID  string
	region   string
	token    amcore.Token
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
	s.setNativeToken(a.ID, got.token.MusicToken)
	s.acctMu.Unlock()
	if err := s.activateAccount(a, w.storefront); err != nil {
		return err
	}
	s.storage.set(profileKey, w.profile)
	return nil
}

// renewRefused asks amcore.Manager to mint a fresh media-user-token after Apple
// rejects refused. ctx is forwarded so tokenctx.WithRejection reaches SDK CAS,
// and amcore.Client.MediaUserToken handles single-flighting and session.json
// persistence internally.
func (s *Source) renewRefused(ctx context.Context, refused string) bool {
	if ctx == nil {
		ctx = s.ctx
	}
	a, ok := s.currentAccount()
	if !ok || a.Method != SignInMethodBuiltin {
		return false
	}
	sel := firstNonEmptyString(a.Selector, a.AppleID)
	if sel == "" {
		return false
	}
	tok, err := fetchNativeToken(s, ctx, sel, true)
	if err != nil || tok.MusicToken == "" || tok.MusicToken == refused {
		s.clearNativeTokenIf(a.ID, refused)
		return false
	}
	s.acctMu.Lock()
	cur, ok := s.currentAccount()
	same := ok && cur.ID == a.ID
	if same {
		s.setNativeToken(a.ID, tok.MusicToken)
	}
	s.acctMu.Unlock()
	return same
}
