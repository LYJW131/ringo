package applemusic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/amhelper"
	"github.com/SyngUp/amcore-hiro-go/ampapi"
	"github.com/SyngUp/amcore-hiro-go/amsdk"
	"github.com/SyngUp/amcore-hiro-go/hls"
	amplayback "github.com/SyngUp/amcore-hiro-go/playback"
	amplayer "github.com/SyngUp/amcore-hiro-go/player"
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

// SetQualityPolicy changes the constraints on future resolutions, including
// background preparation. Already accepted streams keep their own policy.
func (s *Source) SetQualityPolicy(policy amplayback.QualityPolicy) {
	s.qualityMu.Lock()
	s.qualityPolicy = policy
	s.qualityMu.Unlock()
}

func (s *Source) currentPolicy() amplayback.QualityPolicy {
	s.qualityMu.Lock()
	defer s.qualityMu.Unlock()
	return s.qualityPolicy
}

// playbackScope never includes a raw token, even for a legacy sign-in.
func (s *Source) playbackScope() amplayback.Scope {
	a, _ := s.currentAccount()
	id := a.ID
	if id == "" {
		id = "guest"
		if token := s.storage.getString(userTokenKey); token != "" {
			hash := sha256.Sum256([]byte(token))
			id = "legacy-" + hex.EncodeToString(hash[:16])
		}
	}
	return amplayback.Scope{AccountID: id, Storefront: firstNonEmptyString(s.storage.getString(storefrontKey), a.Storefront)}
}

// PlaybackOwner remains stable when only a quality preference changes.
func (s *Source) PlaybackOwner() string { return s.playbackScope().Key() }

// PlaybackCacheScope lets the queue probe the right files before resolving.
func (s *Source) PlaybackCacheScope(quality string) string {
	return s.playbackScope().AudioKey(s.currentPolicy(), quality)
}

func (s *Source) playbackSession() (*amsdk.Session, error) {
	s.playbackMu.Lock()
	defer s.playbackMu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	scope := s.playbackScope()
	if old := s.playbackR; old != nil {
		if old.Scope() == scope && old.Ready() {
			return old, nil
		}
		s.playbackR = nil
		if err := old.Close(); err != nil {
			return nil, err
		}
	}
	var eng amhelper.FairPlayEngine
	if a, ok := s.currentAccount(); ok && a.Method == SignInMethodBuiltin {
		m, err := s.nativeEngine()
		if err != nil {
			return nil, err
		}
		if sel := firstNonEmptyString(a.Selector, a.AppleID); sel != "" && len(m.Accounts()) > 0 {
			bound, err := m.BindPlayback(sel)
			if err != nil {
				return nil, err
			}
			eng = bound
		}
	}
	cfg := amplayback.Config{
		Scope: scope, HTTPClient: s.client, API: s.sharedAMPClient(),
		Storefront: func(context.Context) (string, error) {
			if s.playbackScope() != scope {
				return "", amsdk.ErrStaleAccount
			}
			return s.storefront()
		},
		CacheDir: filepath.Join(s.dataDir, playbackKey),
	}
	if eng == nil {
		token := s.storage.getString(userTokenKey)
		cfg.MediaUserToken = func(context.Context, bool) (string, error) { return token, nil }
	}
	if s.playbackScope() != scope {
		return nil, amsdk.ErrStaleAccount
	}
	r, err := amsdk.NewSession(amsdk.SessionConfig{Playback: cfg, Helper: amhelper.Config{
		Engine: eng, Cache: filepath.Join(s.dataDir, "lossless"), Covers: filepath.Join(s.dataDir, "covers"), Uploads: filepath.Join(s.dataDir, "uploads"),
		CDNTransport: s.edge,
	}, Start: s.startHelper})
	if err != nil {
		return nil, err
	}
	s.playbackR = r
	if len(s.pendingAudio) > 0 {
		for id, hint := range s.pendingAudio {
			r.NoteAudioMaster(id, hint.traits, hint.master)
		}
		clear(s.pendingAudio)
	}
	// Warm the global FairPlay prefetch key (and play.itunes.apple.com HTTP/2 TLS
	// + FPS certificate) once per native session so the first uncached play can
	// stream moof #0 without blocking on /music/fps.
	if eng != nil {
		warmEng := eng
		s.spawn(func() {
			warmCtx, cancel := context.WithTimeout(ampapi.WithPriority(s.ctx, ampapi.BackgroundPriority), warmTimeout)
			defer cancel()
			_, _ = warmEng.Key(warmCtx, amcore.PrefetchAdamID, hls.PrefetchKey)
		})
	}
	return r, nil
}

func (s *Source) resetPlaybackResolver() {
	s.playbackMu.Lock()
	old := s.playbackR
	s.playbackR = nil
	clear(s.pendingAudio)
	s.playbackMu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}

func streamFailure(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, amplayback.ErrQualityUnavailable) {
		return fail("unavailable", i18n.T("This song is unavailable at the selected quality"))
	}
	diagnosis := amplayback.Diagnose(err)
	switch diagnosis.Code {
	case "signIn":
		return fail("signIn", "")
	case "setup":
		return fail("setup", err.Error())
	case "unavailable":
		if diagnosis.Region {
			return fail("unavailable", i18n.T("This song isn't available in your country or region"))
		}
		return fail("unavailable", i18n.T("Apple Music won't play this song"))
	case "unsupported":
		return fail("unsupported", err.Error())
	default:
		return err
	}
}

func isRadioID(id string) bool {
	return strings.HasPrefix(id, "ra.") && len(id) > 3
}

func playbackKind(id string) amplayback.Kind {
	if isRadioID(id) {
		return amplayback.KindRadio
	}
	if isLibrarySong(id) {
		return amplayback.KindUpload
	}
	return amplayback.KindCatalog
}

func playbackRequest(id, quality string, ahead bool) amplayback.Request {
	kind := playbackKind(id)
	if kind == amplayback.KindRadio {
		quality = "live"
	}
	return amplayback.Request{ID: id, Kind: kind, Quality: quality, Ahead: ahead}
}

func musicStream(st *amplayback.Stream) *music.Stream {
	info := amplayer.StreamInfoFromPlayback(st)
	if info == nil {
		return nil
	}
	out := &music.Stream{
		URL:        info.URL,
		CacheScope: st.CacheScope, Codec: st.Codec, RequestedQuality: st.RequestedQuality, FallbackReason: st.FallbackReason,
		Type:       info.Type,
		Quality:    info.Quality,
		NoAtmos:    info.NoAtmos,
		BitRate:    info.BitRate,
		SampleRate: info.SampleRate,
		BitDepth:   info.BitDepth,
		Size:       info.Size,
	}
	soundCheck(out, st.Loudness)
	return out
}

func (s *Source) stream(ctx context.Context, id, quality string) (*music.Stream, error) {
	if !isCatalogID(id) && !isLibrarySong(id) && !isRadioID(id) {
		return nil, fail("unavailable", i18n.T("Apple Music won't play this song"))
	}
	if !s.signedIn() {
		return nil, fail("signIn", "")
	}
	if !isRadioID(id) && quality != s.wantedQuality() {
		s.qualityMu.Lock()
		s.quality = &quality
		s.qualityMu.Unlock()
		s.storage.set(qualityKey, quality)
	}
	r, err := s.playbackSession()
	if err != nil {
		return nil, streamFailure(err)
	}
	req := playbackRequest(id, quality, false)
	req.Policy = s.currentPolicy()
	st, err := r.Resolve(ctx, req)
	if err != nil {
		return nil, streamFailure(err)
	}
	stream := musicStream(st)
	if stream != nil && !isRadioID(id) {
		stream.Refresh = amplayer.RefreshStream(r, req, st)
	}
	return stream, nil
}
