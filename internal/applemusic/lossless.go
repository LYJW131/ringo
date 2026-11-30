package applemusic

import (
	"net/http"
	"time"
)

// The FairPlay part of stream resolution—audio traits, playlist choice,
// keys, fallback and negative caching—is amcore-go/playback's. What stays
// here is Ringo's wake policy: a remote wrapper may stop when idle and is
// nudged only while the listener is browsing, while a local VM is left to
// shut down instead of being kept awake.

const wakeEvery = 5 * time.Minute

// wakeWrapper wakes a remote wrapper ahead of browsing. Starting the local
// one here would defeat its idle shutdown, so only a configured remote one
// is asked.
func (s *Source) wakeWrapper() {
	if s.wrapperMode() != "remote" {
		return
	}
	s.llMu.Lock()
	if s.clk.Now().Sub(s.wokeAt) < wakeEvery {
		s.llMu.Unlock()
		return
	}
	s.wokeAt = s.clk.Now()
	s.llMu.Unlock()
	for _, u := range []string{"https://play.itunes.apple.com/", "https://aod-ssl.itunes.apple.com/"} {
		s.spawn(func() {
			req, err := http.NewRequestWithContext(s.ctx, "HEAD", u, nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", userAgent)
			if res, err := s.client.Do(req); err == nil {
				res.Body.Close()
			}
		})
	}
	s.spawn(func() {
		h, err := s.configuredWrapperHost()
		if err != nil {
			return
		}
		_, _ = h.Endpoint(s.ctx)
		base, err := h.AmhelperBase()
		if err != nil {
			return
		}
		req, err := http.NewRequestWithContext(s.ctx, "GET", base+"/wake", nil)
		if err == nil {
			if res, err := s.client.Do(req); err == nil {
				res.Body.Close()
			}
		}
	})
}

func (s *Source) warmLossless() {
	if s.throughWrapper() {
		s.warmHelper()
	}
}

// viaWrapper says whether quality is one the wrapper can supply: High
// Quality is the web player's Widevine AAC and never goes through it.
func viaWrapper(quality string) bool {
	return quality == "efficient" || quality == "lossless" || quality == "hires" || quality == "atmos-binaural" || quality == "atmos-downmix"
}

// noteAudio keeps catalog traits in the shared resolver when a page already
// carried them, saving one catalog lookup when the song is resolved.
func (s *Source) noteAudio(id string, a *attributes) {
	if s.playbackR == nil || a == nil {
		return
	}
	master := ""
	if a.ExtendedAssetUrls != nil {
		master = a.ExtendedAssetUrls.EnhancedHls
	}
	s.playbackR.NoteAudio(id, a.AudioTraits, master)
}
