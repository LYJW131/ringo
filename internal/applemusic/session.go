package applemusic

import (
	"context"
	"strings"
	"time"

	"github.com/SyngUp/amcore-hiro-go/ampapi"
)

// Apple's addresses, and who the source says it is to them: Safari, as the
// web player at music.apple.com would be.
const (
	userAgent      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"
	webBase        = "https://music.apple.com"
	ampBase        = "https://amp-api.music.apple.com"
	playbackURL    = "https://play.music.apple.com/WebObjects/MZPlay.woa/wa/webPlayback"
	activityURL    = "https://universal-activity-service.itunes.apple.com/play"
	devTokenLeeway = time.Hour
)

// The keys of storage.json, the plugin's host.storage keys.
const (
	devTokenKey    = "devToken"
	userTokenKey   = "mediaUserToken"
	storefrontKey  = "storefront"
	profileKey     = "profile"
	givenTokenKey  = "givenToken" // read only to forget it, as it's from before the list
	wrapperAcctKey = "wrapperAccount"
	accountsKey    = "accounts"
	currentKey     = "currentAccount"
	wrapperUsedKey = "wrapperUsed"
	resolvedKey    = "resolved"
	coversKey      = "covers"
	qualityKey     = "quality"
	losslessKey    = "lossless"
	buildKey       = "webBuild"
)

// Tokens. The developer token is the web player's own, acquired and cached by
// the shared ampapi.Client. The media-user-token for native Apple ID accounts
// is managed in-process by amcore.Manager without mirroring to storage.json.

// defaultBuild is the web player's version as it was on 2026-11-10, for
// before the script has been read, or when it didn't show one.
const defaultBuild = "2644.9.0-external"

// webBuild is the web player's version, as the plays reported say it.
func (s *Source) webBuild() string {
	s.ampMu.Lock()
	amp := s.ampClient
	s.ampMu.Unlock()
	if amp != nil {
		if b := amp.WebBuild(); b != "" {
			return b
		}
	}
	if b := s.storage.getString(buildKey); b != "" {
		return b
	}
	return defaultBuild
}

// sharedAMPClient returns the single ampapi.Client shared across Ringo's AMP
// calls, amcore.Manager, and playback.Resolver so developer JWT scraping and
// rate-limit/429 cooldown state are never duplicated.
func (s *Source) sharedAMPClient() *ampapi.Client {
	s.ampMu.Lock()
	defer s.ampMu.Unlock()
	if s.ampClient != nil {
		return s.ampClient
	}
	s.ampClient = ampapi.NewClient(ampapi.Config{
		HTTPClient:        s.client,
		Gate:              s.gate,
		RetryDelay:        s.retryDelay,
		APIBase:           s.amp,
		WebPlayerBase:     s.web,
		WebPlaybackURL:    s.playURL,
		AllowedAPIHosts:   []string{"universal-activity-service.itunes.apple.com"},
		AllowInsecureHTTP: s.allowInsecureHTTP,
		DeveloperTokenProvider: func(_ context.Context, forceRefresh bool) (string, time.Time, error) {
			if forceRefresh {
				return "", time.Time{}, nil
			}
			if tok := s.storage.getString(devTokenKey); tok != "" {
				if exp, ok := ampapi.ParseJWTExpiry(tok); ok && exp.After(s.clk.Now().Add(devTokenLeeway)) {
					return tok, exp, nil
				}
			}
			return "", time.Time{}, nil
		},
	})
	return s.ampClient
}

func (s *Source) developerToken(fresh bool) (string, error) {
	s.devMu.Lock()
	defer s.devMu.Unlock()
	amp := s.sharedAMPClient()
	prev := s.lastDevToken
	if !fresh && prev != "" {
		if exp, ok := ampapi.ParseJWTExpiry(prev); ok && !exp.After(s.clk.Now().Add(devTokenLeeway)) {
			fresh = true
		}
	}
	var (
		tok string
		err error
	)
	if fresh {
		tok, err = amp.RefreshDeveloperToken(s.ctx, prev)
	} else {
		tok, err = amp.DeveloperToken(s.ctx)
		if err == nil && tok != "" {
			if exp, ok := ampapi.ParseJWTExpiry(tok); ok && !exp.After(s.clk.Now().Add(devTokenLeeway)) {
				tok, err = amp.RefreshDeveloperToken(s.ctx, tok)
			}
		}
	}
	if err != nil {
		return "", err
	}
	s.lastDevToken = tok
	if s.storage.getString(devTokenKey) != tok {
		s.storage.set(devTokenKey, tok)
	}
	if b := amp.WebBuild(); b != "" && s.storage.getString(buildKey) != b {
		s.storage.set(buildKey, b)
	}
	return tok, nil
}

func (s *Source) setNativeToken(accountID, token string) {
	s.nativeTokMu.Lock()
	s.nativeTokAccountID = accountID
	s.nativeTok = token
	s.nativeTokMu.Unlock()
}

func (s *Source) clearNativeToken() {
	s.nativeTokMu.Lock()
	s.nativeTokAccountID = ""
	s.nativeTok = ""
	s.nativeTokMu.Unlock()
}

func (s *Source) clearNativeTokenIf(accountID, refused string) {
	s.nativeTokMu.Lock()
	if s.nativeTokAccountID == accountID && s.nativeTok == refused {
		s.nativeTokAccountID = ""
		s.nativeTok = ""
	}
	s.nativeTokMu.Unlock()
}

func (s *Source) cachedNativeToken(accountID string) string {
	s.nativeTokMu.RLock()
	defer s.nativeTokMu.RUnlock()
	if s.nativeTokAccountID != "" && s.nativeTokAccountID == accountID {
		return s.nativeTok
	}
	return ""
}

func (s *Source) hasNativeAccount(a accountEntry) bool {
	if a.Method != SignInMethodBuiltin {
		return false
	}
	sel := firstNonEmptyString(a.Selector, a.AppleID)
	if sel == "" {
		return false
	}
	eng, err := s.nativeEngine()
	if err != nil {
		return false
	}
	for _, info := range eng.Accounts() {
		if info.Locked {
			continue
		}
		if strings.EqualFold(info.ID, sel) || strings.EqualFold(info.Name, sel) || (a.AppleID != "" && strings.EqualFold(info.Name, a.AppleID)) {
			return true
		}
	}
	return false
}

func (s *Source) isNativeAccountLocked(a accountEntry) bool {
	if a.Method != SignInMethodBuiltin {
		return false
	}
	sel := firstNonEmptyString(a.Selector, a.AppleID)
	if sel == "" {
		return false
	}
	locked := s.lockedNativeSelectors()
	return locked[strings.ToLower(sel)] || (a.AppleID != "" && locked[strings.ToLower(a.AppleID)])
}

func (s *Source) userToken() string {
	if a, ok := s.currentAccount(); ok && a.Method == SignInMethodBuiltin {
		sel := firstNonEmptyString(a.Selector, a.AppleID)
		if sel != "" {
			if tok, err := fetchNativeToken(s, s.ctx, sel, false); err == nil && tok.MusicToken != "" {
				s.setNativeToken(a.ID, tok.MusicToken)
				return tok.MusicToken
			}
		}
		if tok := s.cachedNativeToken(a.ID); tok != "" {
			return tok
		}
		// Read-only fallback for pre-migration storage snapshots that have not
		// yet been backed by an on-disk amcore session.
		return s.storage.getString(userTokenKey)
	}
	return s.storage.getString(userTokenKey)
}

func (s *Source) signedIn() bool {
	if a, ok := s.currentAccount(); ok && a.Method == SignInMethodBuiltin {
		if s.isNativeAccountLocked(a) {
			return false
		}
		if s.cachedNativeToken(a.ID) != "" || s.hasNativeAccount(a) {
			return true
		}
		return s.storage.getString(userTokenKey) != ""
	}
	return s.storage.getString(userTokenKey) != ""
}

func (s *Source) needAccount() error {
	if !s.signedIn() {
		return fail("signIn", "")
	}
	return nil
}
