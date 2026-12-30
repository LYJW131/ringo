package player

import (
	"context"
	"errors"
	"strings"

	"github.com/SyngUp/amcore-hiro-go/playback"
	engine "github.com/SyngUp/amcore-hiro-go/player"
	"github.com/SyngUp/amcore-hiro-go/player/audio"
	"github.com/SyngUp/amcore-hiro-go/schedule"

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
		Codec: st.Codec, RequestedQuality: st.RequestedQuality, FallbackReason: st.FallbackReason,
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
		Codec: st.Codec, RequestedQuality: st.RequestedQuality, FallbackReason: st.FallbackReason,
		BitRate: st.BitRate, SampleRate: st.SampleRate, BitDepth: st.BitDepth, Size: st.Size,
		Peak: st.Peak, Gain: st.Gain, AlbumPeak: st.AlbumPeak, AlbumGain: st.AlbumGain,
	}
}

func isLiveStream(t music.Track, st *music.Stream) bool {
	return strings.HasPrefix(t.ID, "ra.") || (st != nil && st.Quality == "live")
}

// trackRequest converts what Ringo's source resolved into the engine's open
// request. Ringo has no per-request headers; the source's loopback serves the
// stream it resolved. Live radio streams leave Quality empty so the engine
// streams them continuously without writing them to the song cache. Speculative
// prefetch (ahead=true) disables extra media retries and foreground refresh.
func trackRequest(t music.Track, quality string, st *music.Stream, key, scope string, ahead bool) engine.TrackRequest {
	var recovery engine.Recovery
	format := engine.Format{}
	var info *engine.StreamInfo
	url := ""
	if st != nil {
		info = engineInfo(st)
		url = st.URL
		recovery.Refresh = st.Refresh
		format.Codec = st.Codec
		format.SampleRate = st.SampleRate
		format.BitDepth = st.BitDepth
		format.BitRate = st.BitRate
	}
	reqQuality := quality
	if isLiveStream(t, st) {
		reqQuality = ""
		recovery = engine.Recovery{Retries: -1}
	} else if ahead {
		recovery = engine.Recovery{Retries: -1}
	}
	return engine.TrackRequest{
		Key: key, TrackID: t.ID, CacheID: playback.ScopedID(scope, t.ID), Quality: reqQuality, Recovery: recovery,
		URL: url, ExpectedDuration: t.Length(), Info: info, Format: format,
	}
}

// sourceScope keeps the offline cache and the prepared song together when
// the listener switches accounts, countries or quality constraints.
func sourceScope(src music.Source, quality string) string {
	if scoped, ok := src.(interface{ PlaybackCacheScope(quality string) string }); ok {
		return scoped.PlaybackCacheScope(quality)
	}
	return ""
}

// prepare opens a kept song without asking the network for another URL.
// A song being prepared ahead follows the same cache-first route, but resolves
// speculatively with zero extra retries and no foreground refresh callback.
func prepare(ctx context.Context, eng *engine.Engine, src music.Source, t music.Track, quality, key, scope string, ahead bool) (*engine.TrackHandle, error) {
	if src == nil {
		return nil, errNoSource
	}
	if ahead {
		ctx = schedule.WithPrefetch(ctx)
	}
	if !isLiveStream(t, nil) {
		h, err := eng.OpenTrack(ctx, trackRequest(t, quality, nil, key, scope, ahead))
		if !errors.Is(err, engine.ErrCacheMiss) {
			return h, err
		}
	}
	var st *music.Stream
	var err error
	if ahead {
		if source, ok := src.(interface {
			StreamAheadContext(context.Context, string, string) (*music.Stream, error)
		}); ok {
			st, err = source.StreamAheadContext(ctx, t.ID, quality)
		} else if source, ok := src.(interface {
			StreamContext(context.Context, string, string) (*music.Stream, error)
		}); ok {
			st, err = source.StreamContext(ctx, t.ID, quality)
		} else {
			st, err = src.Stream(t.ID, quality)
		}
	} else if source, ok := src.(interface {
		StreamContext(context.Context, string, string) (*music.Stream, error)
	}); ok {
		st, err = source.StreamContext(ctx, t.ID, quality)
	} else {
		st, err = src.Stream(t.ID, quality)
	}
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, music.ErrUnavailable
	}
	if st.CacheScope != scope || scope != sourceScope(src, quality) {
		return nil, context.Canceled
	}
	return eng.OpenTrack(ctx, trackRequest(t, quality, st, key, scope, ahead))
}

func playbackOwner(src music.Source) string {
	if scoped, ok := src.(interface{ PlaybackOwner() string }); ok {
		return scoped.PlaybackOwner()
	}
	return ""
}

// CheckAccount stops the old audio when the source switches accounts.
// Changing an unrelated preference keeps playback running.
func (p *Player) CheckAccount() bool {
	if p.track == nil || p.owner == playbackOwner(p.Source) {
		return false
	}
	p.ReleaseAccount()
	return true
}

// ReleaseAccount retains the queue and position, but the next play must
// resolve under the current account. A delayed end cannot advance the queue.
func (p *Player) ReleaseAccount() {
	if p.track == nil {
		return
	}
	p.gen++
	p.pending = p.Position()
	p.told, p.sourceTold = false, false
	p.playing, p.loading, p.err = false, false, ""
	p.dropAhead()
	p.stop()
	p.endRadio()
	p.clearAutoplay()
	p.owner = playbackOwner(p.Source)
	p.lyrics, p.lyricsLoaded = nil, false
	p.sync()
}

// SignalPath reports the source, decoder and device separately.
func (p *Player) SignalPath() engine.SignalPath { return p.engine().SignalPath() }

// SetOutput changes only this application's route. The empty ID follows the OS.
func (p *Player) SetOutput(ctx context.Context, id string) error {
	return p.engine().SetOutput(ctx, engine.OutputOptions{DeviceID: id})
}

// SetEqualizer applies to the playing, prepared and future songs.
func (p *Player) SetEqualizer(eq audio.Equalizer) error {
	return p.engine().SetDSP(engine.DSPConfig{Equalizer: eq})
}
