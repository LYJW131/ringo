package applemusic

import (
	"net/http"
	"time"
)

// The FairPlay part of stream resolution—audio traits, playlist choice,
// keys, fallback and negative caching—is amcore-go/playback's. Because native
// FairPlay runs in-process with zero cold boot, wakeWrapper only pre-connects
// Apple's TLS hosts periodically while browsing.

const wakeEvery = 5 * time.Minute

func (s *Source) wakeWrapper() {
	if !s.hasWrapper() {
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
}

func (s *Source) warmLossless() {
	if s.throughWrapper() {
		s.warmHelper()
	}
}

func viaWrapper(quality string) bool {
	return quality == "efficient" || quality == "lossless" || quality == "hires" || quality == "atmos-binaural" || quality == "atmos-downmix"
}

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
