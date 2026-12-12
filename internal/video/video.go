// Package video fetches Apple Music animated-cover HLS renditions, caches them
// on disk, and opens them with MyGo's native system video player (ui/video).
package video

import (
	"context"
	"errors"
	"io"
	"net/http"
	"runtime"
	"time"

	"github.com/SyngUp/amcore-hiro-go/hls"
	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"
	sysvideo "github.com/egoist/mygo/ui/video"
)

// DefaultMaxFileBytes caps one animated-cover rendition download against
// malformed or unbounded playlists.
const DefaultMaxFileBytes int64 = hls.DefaultMaxVideoFileBytes

var (
	// ErrUnsupported reports a system without a native media framework that
	// MyGo's ui/video can play through (for example Linux without GStreamer).
	ErrUnsupported = sysvideo.ErrUnsupported
	// ErrNoVariant reports an HLS master playlist with no playable H.264 rendition.
	ErrNoVariant = errors.New("video: no suitable video variant")
	// ErrFileTooLarge reports a rendition whose media bytes exceed the safety limit.
	ErrFileTooLarge = hls.ErrVideoTooLarge
)

// Variant is one stream in an animated-cover HLS master playlist.
type Variant = hls.VideoVariant

// Supported reports whether this build target includes a native ui/video
// backend. Machines on supported targets may still report ErrUnsupported at
// runtime if required system libraries (such as GStreamer on Linux) are absent.
func Supported() bool {
	switch runtime.GOOS {
	case "darwin":
		return true
	case "windows", "linux":
		return runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
	default:
		return false
	}
}

// OpenFile opens a local video file with MyGo's native system video player.
func OpenFile(path string) (*ui.VideoPlayer, error) {
	return sysvideo.Open(path)
}

// OpenData opens an in-memory video payload with MyGo's native system video player.
func OpenData(data []byte) (*ui.VideoPlayer, error) {
	return sysvideo.OpenData(data)
}

// NewHTTPClient returns an HTTP client configured with the system proxy for
// fetching animated-cover playlists and segments.
func NewHTTPClient() *http.Client {
	return &http.Client{
		Transport: netproxy.Transport(),
		Timeout:   time.Minute,
	}
}

func videoDownloadOpts(client *http.Client, userAgent string, maxBytes int64) hls.VideoDownloadOptions {
	var headers http.Header
	if userAgent != "" {
		headers = http.Header{"User-Agent": {userAgent}}
	}
	return hls.VideoDownloadOptions{
		HTTPClient:   client,
		Headers:      headers,
		MaxFileBytes: maxBytes,
	}
}

// Choose selects the best H.264 variant of masterURL for a w×h display within
// maxW×maxH using get to fetch the master playlist.
func Choose(masterURL string, w, h, maxW, maxH int, get func(string) ([]byte, error)) (Variant, error) {
	text, err := get(masterURL)
	if err != nil {
		return Variant{}, err
	}
	vs, err := hls.ParseVideoMaster(string(text), masterURL)
	if err != nil {
		return Variant{}, err
	}
	return pickByBounds(vs, w, h, maxW, maxH)
}

// ChooseHTTP fetches masterURL over HTTP with ctx and selects the best H.264
// variant for a w×h display within maxW×maxH.
func ChooseHTTP(ctx context.Context, client *http.Client, userAgent, masterURL string, w, h, maxW, maxH int) (Variant, error) {
	vs, err := hls.FetchVideoMaster(ctx, masterURL, videoDownloadOpts(client, userAgent, 0))
	if err != nil {
		return Variant{}, err
	}
	return pickByBounds(vs, w, h, maxW, maxH)
}

func pickByBounds(vs []hls.VideoVariant, w, h, maxW, maxH int) (Variant, error) {
	v, ok := hls.PickVideoByBounds(vs, w, h, maxW, maxH)
	if !ok {
		return Variant{}, ErrNoVariant
	}
	return v, nil
}

// FetchVariant downloads a previously chosen variant as one fragmented MP4 in
// memory using get.
func FetchVariant(v Variant, get func(string) ([]byte, error)) ([]byte, error) {
	media, err := get(v.URI)
	if err != nil {
		return nil, err
	}
	pl, err := hls.ParseVideoMedia(string(media), v.URI)
	if err != nil {
		return nil, err
	}
	var out []byte
	for _, f := range pl.Files {
		b, err := get(f)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}

// Fetch selects and downloads an animated-cover variant as one fragmented MP4.
func Fetch(masterURL string, w, h, maxW, maxH int, get func(string) ([]byte, error)) ([]byte, error) {
	v, err := Choose(masterURL, w, h, maxW, maxH, get)
	if err != nil {
		return nil, err
	}
	return FetchVariant(v, get)
}

// DownloadVariant fetches the media playlist of v and streams its merged
// byte-range pieces into w, enforcing maxBytes (defaults to DefaultMaxFileBytes
// when <= 0).
func DownloadVariant(ctx context.Context, client *http.Client, userAgent string, v Variant, w io.Writer, maxBytes int64) (int64, error) {
	return hls.DownloadVideoVariant(ctx, v, w, videoDownloadOpts(client, userAgent, maxBytes))
}
