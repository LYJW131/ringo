// Package video adapts github.com/AMDL-Web/amcore-go/motionvideo to mygo/ui's
// VideoDecoder interface for Apple Music's animated covers.
package video

import (
	"github.com/AMDL-Web/amcore-go/hls"
	"github.com/AMDL-Web/amcore-go/motionvideo"
	"github.com/egoist/mygo/ui"
)

// Variant is one stream in an animated-cover HLS master playlist.
type Variant = hls.VideoVariant

// Cache keeps fetched animated-cover MP4s on disk under a byte-size limit.
type Cache = motionvideo.Cache

// NewCache returns a disk cache in dir bounded to limit bytes.
func NewCache(dir string, limit int64) *Cache { return motionvideo.NewCache(dir, limit) }

// Hardware reports whether AVFoundation hardware video decoding is available.
func Hardware() bool { return motionvideo.Hardware() }

// Supported reports whether this machine can decode animated covers at native speed.
func Supported() bool { return motionvideo.Supported() }

// SetCacheDir sets the directory used to persist wazero's compiled H.264 module.
func SetCacheDir(dir string) { motionvideo.SetCacheDir(dir) }

// Size reads the H.264 frame dimensions from an MP4 header without decoding frames.
func Size(data []byte) (w, h int, err error) { return motionvideo.Size(data) }

// Choose selects the best H.264 variant of masterURL for a w×h display within maxW×maxH.
func Choose(masterURL string, w, h, maxW, maxH int, get func(string) ([]byte, error)) (Variant, error) {
	return motionvideo.ChooseByBounds(masterURL, w, h, maxW, maxH, get)
}

// Fetch selects and downloads an animated-cover variant as one fragmented MP4.
func Fetch(masterURL string, w, h, maxW, maxH int, get func(string) ([]byte, error)) ([]byte, error) {
	return motionvideo.FetchByBounds(masterURL, w, h, maxW, maxH, get)
}

// FetchVariant downloads a previously chosen variant as one fragmented MP4.
func FetchVariant(v Variant, get func(string) ([]byte, error)) ([]byte, error) {
	return motionvideo.FetchVariant(v, get)
}

// Decoder wraps a motionvideo.Decoder as a ui.VideoDecoder and io.Closer.
type Decoder struct {
	dec motionvideo.Decoder
}

var _ ui.VideoDecoder = (*Decoder)(nil)

// Next decodes the next frame, returning io.EOF after the last.
func (d *Decoder) Next() (ui.VideoFrame, error) {
	f, err := d.dec.Next()
	return ui.VideoFrame{Image: f.Image, Duration: f.Duration}, err
}

// Rewind resets the decoder back to before the first frame.
func (d *Decoder) Rewind() error { return d.dec.Rewind() }

// Close releases decoder resources.
func (d *Decoder) Close() error { return d.dec.Close() }

// Play opens a fragmented H.264 MP4, preferring hardware decoding on macOS and
// falling back to the embedded WebAssembly decoder elsewhere.
func Play(data []byte) (ui.VideoDecoder, error) {
	d, err := motionvideo.Play(data)
	if err != nil {
		return nil, err
	}
	return &Decoder{dec: d}, nil
}

// Open opens a fragmented H.264 MP4 with the embedded WebAssembly decoder.
func Open(data []byte) (*Decoder, error) {
	d, err := motionvideo.Open(data)
	if err != nil {
		return nil, err
	}
	return &Decoder{dec: d}, nil
}
