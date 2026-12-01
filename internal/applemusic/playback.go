package applemusic

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/AMDL-Web/amcore-go/ampapi"
	amplayback "github.com/AMDL-Web/amcore-go/playback"
	"ringo/internal/i18n"
	"ringo/internal/music"
)

const playbackKey = "playback"

// wantedQuality is what the app asked for last (music.Ask), kept: what the
// songs played next, and those worked out ahead, will want.
func (s *Source) wantedQuality() string {
	s.qualityMu.Lock()
	defer s.qualityMu.Unlock()
	if s.quality == nil {
		q := s.storage.getString(qualityKey)
		s.quality = &q
	}
	return *s.quality
}

// playbackResolver is the one stream resolver, shared with the plugin's
// helper. Ringo keeps its account, token renewal, wrapper host and API
// transport policies; the resolver keeps what song+quality becomes playable.
func (s *Source) playbackResolver() *amplayback.Resolver {
	s.playbackMu.Lock()
	defer s.playbackMu.Unlock()
	if s.playbackR != nil {
		return s.playbackR
	}
	cfg := ampapi.Config{
		HTTPClient:        s.client,
		Gate:              s.gate,
		RetryDelay:        s.retryDelay,
		APIBase:           s.amp,
		WebPlaybackURL:    s.playURL,
		WebLicenseURL:     s.licenseURL,
		WebPlayerBase:     s.web,
		AllowInsecureHTTP: s.allowInsecureHTTP,
		Language:          "en-US",
	}
	r, err := amplayback.New(amplayback.Config{
		HTTPClient: s.client,
		APIConfig:  cfg,
		DeveloperTokenProvider: func(ctx context.Context, force bool) (string, time.Time, error) {
			tok, err := s.developerToken(force)
			return tok, time.Time{}, err
		},
		MediaUserToken: func(ctx context.Context, refresh bool) (string, error) {
			if refresh {
				s.renewRefused(s.userToken())
			} else {
				s.renewIfDue()
			}
			return s.userToken(), nil
		},
		Storefront: func(ctx context.Context) (string, error) {
			return s.storefront()
		},
		WrapperEndpoint: func(ctx context.Context) (amplayback.Endpoint, error) {
			if !s.hasWrapper() {
				return amplayback.Endpoint{}, amplayback.ErrNoWrapper
			}
			if err := s.ensureWrapper(ctx); err != nil {
				return amplayback.Endpoint{}, err
			}
			h, err := s.configuredWrapperHost()
			if err != nil {
				return amplayback.Endpoint{}, err
			}
			ep, err := h.Endpoint(ctx)
			if err != nil {
				return amplayback.Endpoint{}, err
			}
			return amplayback.Endpoint{URL: ep.URL, Key: ep.Key, Mode: ep.Mode}, nil
		},
		HelperBase: func(ctx context.Context) (string, error) {
			return s.helperBase()
		},
		CacheDir: filepath.Join(s.dataDir, playbackKey),
	})
	if err != nil {
		// Configuration is fixed by New; an error here is a programmer error.
		panic(err)
	}
	s.playbackR = r
	return r
}

// resetPlaybackResolver drops in-memory stream plans when the active account
// or wrapper configuration changes so a web-only account never reuses a
// lossless plan prepared for a wrapper-backed account (and vice versa).
func (s *Source) resetPlaybackResolver() {
	s.playbackMu.Lock()
	s.playbackR = nil
	s.playbackMu.Unlock()
}

func streamFailure(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	switch amplayback.CodeOf(err) {
	case "signIn":
		return fail("signIn", "")
	case "setup":
		return fail("setup", err.Error())
	case "unavailable":
		if amplayback.InRegionError(err) {
			return fail("unavailable", i18n.T("This song isn't available in your country or region"))
		}
		return fail("unavailable", i18n.T("Apple Music won't play this song"))
	case "unsupported":
		return fail("unsupported", err.Error())
	default:
		return err
	}
}

func playbackKind(id string) amplayback.Kind {
	if isLibrarySong(id) {
		return amplayback.KindUpload
	}
	return amplayback.KindCatalog
}

func playbackRequest(id, quality string, ahead bool) amplayback.Request {
	return amplayback.Request{ID: id, Kind: playbackKind(id), Quality: quality, Ahead: ahead}
}

func musicStream(st *amplayback.Stream) *music.Stream {
	out := &music.Stream{
		URL:        st.URL,
		Type:       st.Type,
		Quality:    st.Quality,
		NoAtmos:    st.NoAtmos,
		BitRate:    st.BitRate,
		SampleRate: st.SampleRate,
		BitDepth:   st.BitDepth,
		Size:       st.Size,
	}
	soundCheck(out, st.Loudness)
	return out
}

func (s *Source) stream(id, quality string) (*music.Stream, error) {
	if !isCatalogID(id) && !isLibrarySong(id) {
		return nil, fail("unavailable", i18n.T("Apple Music won't play this song"))
	}
	if quality != s.wantedQuality() {
		s.qualityMu.Lock()
		s.quality = &quality
		s.qualityMu.Unlock()
		s.storage.set(qualityKey, quality)
	}
	st, err := s.playbackResolver().Resolve(s.ctx, playbackRequest(id, quality, false))
	if err != nil {
		return nil, streamFailure(err)
	}
	// A cached FairPlay plan returns the helper /song/ URL without invoking
	// WrapperEndpoint again. Ensure the local wrapper is awake in case it shut
	// down after idling.
	if s.hasWrapper() && strings.Contains(st.URL, "/song/") {
		if err := s.ensureWrapper(s.ctx); err != nil {
			return nil, streamFailure(err)
		}
	}
	return musicStream(st), nil
}

// webPlayback remains a narrow test/live-test hook around ampapi. Production
// stream resolution uses playbackResolver, which has the same endpoint and
// credential-protection configuration.
func (s *Source) webPlayback(id string) (string, error) {
	cli := ampapi.NewClient(ampapi.Config{
		HTTPClient:        s.client,
		Gate:              s.gate,
		RetryDelay:        s.retryDelay,
		APIBase:           s.amp,
		WebPlaybackURL:    s.playURL,
		WebLicenseURL:     s.licenseURL,
		WebPlayerBase:     s.web,
		AllowInsecureHTTP: s.allowInsecureHTTP,
		DeveloperTokenProvider: func(ctx context.Context, force bool) (string, time.Time, error) {
			tok, err := s.developerToken(force)
			return tok, time.Time{}, err
		},
	})
	return cli.WebPlayback(s.ctx, s.userToken(), id)
}
