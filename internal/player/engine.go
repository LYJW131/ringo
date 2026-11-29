package player

import (
	"time"

	engine "github.com/AMDL-Web/amcore-go/player"
	"github.com/AMDL-Web/amcore-go/player/audio"

	"ringo/internal/music"
)

// The playback engine below is the shared amcore-go player's. These aliases
// and conversions are the boundary at which Ringo's music.Source metadata
// becomes the engine's UI-agnostic stream metadata.

type Cache = engine.Cache
type download = engine.Download
type stream = engine.Stream
type decodedStream = engine.DecodedStream
type watched = engine.Watched
type fader = engine.Fader

const (
	Bands        = engine.Bands
	starvedAfter = engine.StarvedAfter
	fadeOut      = engine.FadeOut
	fadeIn       = engine.FadeIn
	fadeInAtOnce = engine.FadeInAtOnce
)

// NewCache returns the shared song cache, downloading as Ringo.
func NewCache(dir string, limit int64) *Cache {
	c := engine.NewCache(dir, limit)
	c.UserAgent = music.Agent
	return c
}

func openMP4Stream(dl *download) (*decodedStream, error) { return engine.OpenMP4Stream(dl) }

func watchStream(s stream, now func() time.Time, ended func()) *watched {
	return engine.Watch(s, now, ended)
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

// normGain is the shared normalizing gain of st, at its album's loudness when
// album is true.
func normGain(st *music.Stream, album bool) float64 {
	return engine.StreamGain(engineInfo(st), album)
}

// pauseAtOnce pauses out where it is heard, if the output can. Tests
// replace it: whether it can is the machine's they run on.
var pauseAtOnce = (*audio.Player).PauseAtOnce
