package applemusic

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/SyngUp/amcore-hiro-go/ampapi"
	ambrowse "github.com/SyngUp/amcore-hiro-go/ampapi/browse"
	amlibrary "github.com/SyngUp/amcore-hiro-go/ampapi/library"
	"github.com/SyngUp/amcore-hiro-go/amsdk"
	"ringo/internal/i18n"
)

// Apple's API at amp-api.music.apple.com, as the web player asks it.
// Authenticated requests, redirect/host guards, 429 retry, and developer/user
// token refresh are delegated to ampapi.Client.

// params are a request's query. Empty values are left out.
type params map[string]string

func paramsToValues(p params) url.Values {
	if len(p) == 0 {
		return nil
	}
	v := url.Values{}
	for k, x := range p {
		if x != "" {
			v.Set(k, x)
		}
	}
	if len(v) == 0 {
		return nil
	}
	return v
}

func query(p params) string {
	v := paramsToValues(p)
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

type reqOpts struct {
	method string
	body   any
	// anonymous leaves the listener's token out.
	anonymous bool
	// userHeader is the header the listener's token goes in.
	userHeader string
	// token is the media-user-token to ask with instead of the current
	// account's, to learn who it is before switching to it.
	token string
}

func (s *Source) signInAgain() error {
	if a, ok := s.currentAccount(); ok && a.Method == SignInMethodBuiltin {
		return fail("signIn", i18n.T("Your Apple ID session expired. Sign in again."))
	}
	return fail("signIn", i18n.T("Apple Music didn't accept the sign-in. Sign in again."))
}

func (s *Source) ampReqOpts(pathOrURL string, q url.Values, o reqOpts) (opts ampapi.RequestOptions, hasUser, explicitToken bool) {
	opts = ampapi.RequestOptions{
		Method:          o.method,
		PathOrURL:       pathOrURL,
		Query:           q,
		Body:            o.body,
		UserTokenHeader: o.userHeader,
	}
	switch {
	case o.token != "":
		// Not the current account's: nothing to renew, and no one to sign in again.
		opts.MediaUserToken = o.token
		hasUser, explicitToken = true, true
	case !o.anonymous:
		if mine := s.userToken(); mine != "" {
			opts.MediaUserToken = mine
			hasUser = true
			opts.OnUserTokenRejected = func(_ context.Context, rejected string) (string, error) {
				if s.renewRefused(rejected) {
					return s.userToken(), nil
				}
				return "", nil
			}
		}
	}
	return opts, hasUser, explicitToken
}

func (s *Source) mapAMPError(err error, hasUser, explicitToken bool) error {
	if err == nil {
		return nil
	}
	var re *ampapi.RequestError
	if !errors.As(err, &re) {
		return err
	}
	switch {
	case re.StatusCode == 401 || re.StatusCode == 403:
		if explicitToken {
			return fail("signIn", i18n.T("Apple Music didn't accept the sign-in. Sign in again."))
		}
		if hasUser {
			return s.signInAgain()
		}
		return fmt.Errorf("Apple Music: HTTP %d", re.StatusCode)
	case re.StatusCode == 404:
		return fail("unavailable", i18n.T("Apple Music doesn't have this"))
	case re.StatusCode >= 400:
		why := orT(re.Detail, re.Title)
		if why != "" {
			why = " " + why
		}
		return fmt.Errorf("Apple Music: HTTP %d%s", re.StatusCode, why)
	default:
		return err
	}
}

func (s *Source) syncWebMeta() {
	s.ampMu.Lock()
	amp := s.ampClient
	s.ampMu.Unlock()
	if amp == nil {
		return
	}
	if b := amp.WebBuild(); b != "" && s.storage.getString(buildKey) != b {
		s.storage.set(buildKey, b)
	}
}

func (s *Source) libraryClient() *amlibrary.Client { return amlibrary.New(s.sharedAMPClient()) }
func (s *Source) browseClient() *ambrowse.Client   { return ambrowse.New(s.sharedAMPClient()) }

// Discovery also works signed out. Don't start a playback session just to
// open a page. Keep the chosen identity across every page and any renewal.
func dataPage[T any](s *Source, sf string, load func(*amsdk.Data) (T, error)) (T, error) {
	var zero T
	scope := s.playbackScope()
	token := s.userToken()
	if s.playbackScope() != scope {
		return zero, amsdk.ErrStaleAccount
	}
	identity := scope
	if sf != "" {
		identity.Storefront = sf
	}
	data := amsdk.NewData(amsdk.DataConfig{
		API: s.sharedAMPClient(), Scope: identity,
		MediaUserToken: func(_ context.Context, refresh bool) (string, error) {
			if !refresh {
				return token, nil
			}
			if s.playbackScope() != scope || !s.renewRefused(token) {
				return "", nil
			}
			fresh := s.userToken()
			if s.playbackScope() != scope {
				return "", amsdk.ErrStaleAccount
			}
			return fresh, nil
		},
	})
	res, err := load(data)
	s.syncWebMeta()
	if s.playbackScope() != scope {
		return zero, amsdk.ErrStaleAccount
	}
	if errors.Is(err, amlibrary.ErrMediaUserTokenRequired) {
		return zero, s.signInAgain()
	}
	return res, s.mapAMPError(err, token != "", false)
}

func callWithUserToken[T any](s *Source, fn func(tok string) (T, error)) (T, error) {
	var zero T
	if err := s.needAccount(); err != nil {
		return zero, err
	}
	tok := s.userToken()
	res, err := fn(tok)
	if err != nil && tok != "" && ampapi.IsUserTokenRejected(err) && s.renewRefused(tok) {
		if fresh := s.userToken(); fresh != "" && fresh != tok {
			res, err = fn(fresh)
		}
	}
	s.syncWebMeta()
	if err != nil {
		if errors.Is(err, amlibrary.ErrMediaUserTokenRequired) {
			return zero, s.signInAgain()
		}
		return zero, s.mapAMPError(err, tok != "", false)
	}
	return res, nil
}

func callBrowse[T any](s *Source, fn func(tok string) (T, error)) (T, error) {
	var zero T
	tok := s.userToken()
	res, err := fn(tok)
	if err != nil && tok != "" && ampapi.IsUserTokenRejected(err) && s.renewRefused(tok) {
		if fresh := s.userToken(); fresh != "" && fresh != tok {
			res, err = fn(fresh)
		}
	}
	s.syncWebMeta()
	if err != nil {
		return zero, s.mapAMPError(err, tok != "", false)
	}
	return res, nil
}

// request answers Apple's JSON, or nil for an empty answer.
func (s *Source) request(u string, o reqOpts) ([]byte, error) {
	opts, hasUser, explicit := s.ampReqOpts(u, nil, o)
	raw, _, err := s.sharedAMPClient().DoRaw(s.ctx, opts)
	s.syncWebMeta()
	if err != nil {
		return nil, s.mapAMPError(err, hasUser, explicit)
	}
	return raw, nil
}

// requestJSON is request, read into out; an empty answer leaves out as it is.
func (s *Source) requestJSON(u string, o reqOpts, out any) error {
	opts, hasUser, explicit := s.ampReqOpts(u, nil, o)
	err := s.sharedAMPClient().DoJSON(s.ctx, opts, out)
	s.syncWebMeta()
	return s.mapAMPError(err, hasUser, explicit)
}

// api asks amp-api for path, answering its body (empty, not nil, for no answer).
func (s *Source) api(path string, p params, o reqOpts) (*body, error) {
	var b body
	if err := s.requestJSON(s.amp+path+query(p), o, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// catalogPath is a path of Apple's catalog in the listener's storefront.
func (s *Source) catalogPath(path string) (string, error) {
	sf, err := s.storefront()
	if err != nil {
		return "", err
	}
	return "/v1/catalog/" + sf + path, nil
}

// withSongAssets adds what makes the catalog's songs come with the address
// of their lossless master playlist, which a song played lossless starts
// from (lossless.go).
func withSongAssets(p params) params {
	out := params{"extend[songs]": "extendedAssetUrls"}
	for k, v := range p {
		out[k] = v
	}
	return out
}

// catalog asks Apple's catalog, in the listener's storefront.
func (s *Source) catalog(path string, p params) (*body, error) {
	full, err := s.catalogPath(path)
	if err != nil {
		return nil, err
	}
	return s.api(full, s.withLanguage(withSongAssets(p)), reqOpts{})
}

// catalogInto is catalog, read into out, for the answers that aren't a page of resources.
func (s *Source) catalogInto(path string, p params, out any) error {
	full, err := s.catalogPath(path)
	if err != nil {
		return err
	}
	return s.requestJSON(s.amp+full+query(s.withLanguage(withSongAssets(p))), reqOpts{}, out)
}

// me asks for the listener's own: their library, ratings and recommendations.
func (s *Source) me(path string, p params, o reqOpts) (*body, error) {
	if err := s.needAccount(); err != nil {
		return nil, err
	}
	return s.api("/v1/me"+path, p, o)
}

// first is the one resource an answer is about.
func first(b *body) (*resource, error) {
	if b == nil || len(b.Data) == 0 || b.Data[0] == nil {
		return nil, fail("unavailable", i18n.T("Apple Music doesn't have this"))
	}
	return b.Data[0], nil
}

// allPages is every page of a list, up to most items, calling pause between pages.
func (s *Source) allPages(path string, p params, most int, pause func()) ([]*resource, error) {
	if strings.HasPrefix(path, "/v1/me") {
		if err := s.needAccount(); err != nil {
			return nil, err
		}
	}
	var out []*resource
	next := path + query(p)
	for next != "" && len(out) < most {
		if len(out) > 0 && pause != nil {
			pause()
		}
		var b body
		if err := s.requestJSON(s.amp+next, reqOpts{}, &b); err != nil {
			return nil, err
		}
		out = append(out, b.Data...)
		next = b.Next
		if next != "" && !strings.HasPrefix(next, "/") {
			if u, err := url.Parse(next); err == nil {
				next = u.RequestURI()
			}
		}
	}
	return out, nil
}

// storefront is the account's, once signed in; else the listener's
// region's (lang.go). Catalog requests made as the listener have to be in
// theirs.
func (s *Source) storefront() (string, error) {
	if !s.signedIn() {
		return s.regionStorefront()
	}
	if sf := s.storage.getString(storefrontKey); sf != "" {
		return sf, nil
	}
	b, err := s.api("/v1/me/storefront", nil, reqOpts{})
	if err != nil {
		return "", err
	}
	if len(b.Data) == 0 || b.Data[0] == nil || b.Data[0].ID == "" {
		return "", s.signInAgain()
	}
	s.storage.set(storefrontKey, b.Data[0].ID)
	return b.Data[0].ID, nil
}

// The web player's way of asking: in the listener's language, on the web,
// and with what's related given once, by type and ID, which the answer's
// pointers lead to (body.Resolve).
func (s *Source) mapped(p params) params {
	out := s.withLanguage(p)
	out["platform"] = "web"
	out["format[resources]"] = "map"
	return out
}

// continued is where next leads, asked as base was: Apple's next has its
// offset and little else, so what base asks for that next doesn't say is
// added. The offset is next's own; it isn't always the count so far.
func continued(next string, base params) string {
	return ampapi.ContinueNextURL(next, paramsToValues(base))
}

// follow asks for the next part of a list, at next, as base was asked.
func (s *Source) follow(next string, base params) (*body, error) {
	if !strings.HasPrefix(next, "/") {
		if u, err := url.Parse(next); err == nil {
			next = u.RequestURI()
		}
	}
	if strings.HasPrefix(next, "/v1/me") {
		if err := s.needAccount(); err != nil {
			return nil, err
		}
	}
	var b body
	if err := s.requestJSON(s.amp+continued(next, base), reqOpts{}, &b); err != nil {
		return nil, err
	}
	return &b, nil
}
