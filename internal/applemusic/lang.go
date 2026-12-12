package applemusic

import (
	"strings"

	"github.com/SyngUp/amcore-hiro-go/ampapi"

	"ringo/internal/i18n"
)

// Where the catalog is and what language it speaks are two things to Apple:
// the storefront in the path picks what there is, and l picks the words,
// among those the storefront has. Signed out, the storefront is the
// listener's region, if Apple has one there; signed in, their account's.

// storefrontOf asks Apple of sf once a run: positive metadata is cached inside
// ampapi.Client.Storefront, and 404 misses are remembered locally so invalid
// regions aren't re-queried.
func (s *Source) storefrontOf(sf string) (ampapi.StorefrontInfo, bool, error) {
	sf = strings.ToLower(strings.TrimSpace(sf))
	if !ampapi.ValidStorefront(sf) {
		return ampapi.StorefrontInfo{}, false, nil
	}
	s.sfMu.Lock()
	missing := s.sfMissing[sf]
	s.sfMu.Unlock()
	if missing {
		return ampapi.StorefrontInfo{}, false, nil
	}
	info, err := s.sharedAMPClient().Storefront(s.ctx, sf)
	if err != nil {
		if ampapi.IsNotFound(err) {
			s.sfMu.Lock()
			if s.sfMissing == nil {
				s.sfMissing = map[string]bool{}
			}
			s.sfMissing[sf] = true
			s.sfMu.Unlock()
			return ampapi.StorefrontInfo{}, false, nil
		}
		return ampapi.StorefrontInfo{}, false, s.mapAMPError(err, false, false)
	}
	return info, true, nil
}

// regionStorefront is the storefront of the region the app said the
// listener is in, when Apple has one there; else the US.
func (s *Source) regionStorefront() (string, error) {
	r := strings.ToLower(strings.TrimSpace(s.region))
	if r == "" || r == "us" || !ampapi.ValidStorefront(r) {
		return "us", nil
	}
	_, exists, err := s.storefrontOf(r)
	if err != nil {
		return "", err
	}
	if !exists {
		return "us", nil
	}
	return r, nil
}

// pickLanguage is the tag to ask in, for the app's language: Simplified
// Chinese where the storefront has it, English where it has some, and else
// what the storefront speaks first.
func pickLanguage(app, def string, tags []string) string {
	want := "en"
	if app == i18n.Chinese {
		want = "zh-Hans"
	}
	return ampapi.ResolveLanguage(want, ampapi.StorefrontInfo{
		DefaultLanguageTag:    def,
		SupportedLanguageTags: tags,
	})
}

// language is the l the catalog is asked with, for the storefront and the
// app's language as they are now; "" when the storefront's languages
// couldn't be found, which leaves it to Apple.
func (s *Source) language() string {
	sf, err := s.storefront()
	if err != nil {
		return ""
	}
	info, exists, err := s.storefrontOf(sf)
	if err != nil || !exists {
		return ""
	}
	return pickLanguage(i18n.Language(), info.DefaultLanguageTag, info.SupportedLanguageTags)
}

// withLanguage is p and the l to ask in.
func (s *Source) withLanguage(p params) params {
	out := params{}
	for k, v := range p {
		out[k] = v
	}
	if l := s.language(); l != "" {
		out["l"] = l
	}
	return out
}

// subscriber says the listener subscribes to Apple Music, which picks the
// editors' pages they're shown. Signed out, no one does. Asked once a
// sign-in; without an answer, a listener signed in is taken to, since
// songs play here only for those who do.
func (s *Source) subscriber() bool {
	if !s.signedIn() {
		return false
	}
	s.subMu.Lock()
	known := s.subscribed
	s.subMu.Unlock()
	if known != nil {
		return *known
	}
	var b ampapi.Document
	active := true
	if err := s.requestJSON(s.amp+"/v1/me/account"+query(params{"meta": "subscription"}), reqOpts{}, &b); err == nil && b.Meta != nil && b.Meta.Subscription != nil {
		active = b.Meta.Subscription.Active
	} else if err != nil {
		return true
	}
	s.subMu.Lock()
	s.subscribed = &active
	s.subMu.Unlock()
	return active
}
