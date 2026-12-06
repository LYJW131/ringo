package player

import (
	"context"

	engine "github.com/SyngUp/amcore-hiro-go/player"

	"ringo/internal/music"
)

// The playback engine below is the shared amcore-go player's. These aliases
// and conversions are the boundary at which Ringo's music.Source metadata
// becomes the engine's UI-agnostic stream metadata.

type Cache = engine.Cache

const Bands = engine.Bands

// NewCache returns the shared song cache, downloading as Ringo.
func NewCache(dir string, limit int64) *Cache {
	c := engine.NewCache(dir, limit)
	c.UserAgent = music.Agent
	return c
}

// engineInfo copies what the source says of a stream into the engine's type.
func engineInfo(st *music.Stream) *engine.StreamInfo {
	if st == nil {
		return nil
	}
	return &engine.StreamInfo{
		URL: st.URL, Type: st.Type, Quality: st.Quality, NoAtmos: st.NoAtmos,
		BitRate: st.BitRate, SampleRate: st.SampleRate, BitDepth: st.BitDepth, Size: st.Size,
		Peak: st.Peak, Gain: st.Gain, AlbumPeak: st.AlbumPeak, AlbumGain: st.AlbumGain,
	}
}

// musicInfo copies a stream kept in the cache back into the source's type.
func musicInfo(st *engine.StreamInfo) *music.Stream {
	if st == nil {
		return nil
	}
	return &music.Stream{
		URL: st.URL, Type: st.Type, Quality: st.Quality, NoAtmos: st.NoAtmos,
		BitRate: st.BitRate, SampleRate: st.SampleRate, BitDepth: st.BitDepth, Size: st.Size,
		Peak: st.Peak, Gain: st.Gain, AlbumPeak: st.AlbumPeak, AlbumGain: st.AlbumGain,
	}
}

// trackRequest converts what Ringo's source resolved into the engine's open
// request. Ringo has no per-request headers; the source's loopback serves the
// stream it resolved.
func trackRequest(t music.Track, quality string, st *music.Stream, key string) engine.TrackRequest {
	format := engine.Format{}
	var info *engine.StreamInfo
	url := ""
	if st != nil {
		info = engineInfo(st)
		url = st.URL
		format.SampleRate = st.SampleRate
		format.BitDepth = st.BitDepth
	}
	return engine.TrackRequest{
		Key: key, TrackID: t.ID, CacheID: t.ID, Quality: quality,
		URL: url, ExpectedDuration: t.Length(), Info: info, Format: format,
	}
}

// openResolved opens an already resolved stream through the engine.
func (p *Player) openResolved(ctx context.Context, t music.Track, quality string, st *music.Stream) (*engine.TrackHandle, error) {
	return p.engine().OpenTrack(ctx, trackRequest(t, quality, st, aheadKey(t.ID, quality)))
}
