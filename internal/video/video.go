// Package video fetches Apple Music animated-cover HLS renditions, caches them
// on disk, and opens them with MyGo's native system video player (ui/video).
package video

import (
	"context"
	"errors"
	"fmt"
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
const DefaultMaxFileBytes int64 = 64 << 20

const maxPlaylistBytes int64 = 1 << 20

var (
	// ErrUnsupported reports a system without a native media framework that
	// MyGo's ui/video can play through (for example Linux without GStreamer).
	ErrUnsupported = sysvideo.ErrUnsupported
	// ErrNoVariant reports an HLS master playlist with no playable H.264 rendition.
	ErrNoVariant = errors.New("video: no suitable video variant")
	// ErrFileTooLarge reports a rendition whose media bytes exceed the safety limit.
	ErrFileTooLarge = errors.New("video: rendition exceeds size limit")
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

// Choose selects the best H.264 variant of masterURL for a w×h display within
// maxW×maxH using get to fetch the master playlist.
func Choose(masterURL string, w, h, maxW, maxH int, get func(string) ([]byte, error)) (Variant, error) {
	text, err := get(masterURL)
	if err != nil {
		return Variant{}, err
	}
	return pickByBounds(string(text), masterURL, w, h, maxW, maxH)
}

// ChooseHTTP fetches masterURL over HTTP with ctx and selects the best H.264
// variant for a w×h display within maxW×maxH.
func ChooseHTTP(ctx context.Context, client *http.Client, userAgent, masterURL string, w, h, maxW, maxH int) (Variant, error) {
	text, err := httpGetText(ctx, client, userAgent, masterURL)
	if err != nil {
		return Variant{}, err
	}
	return pickByBounds(text, masterURL, w, h, maxW, maxH)
}

func pickByBounds(body, masterURL string, w, h, maxW, maxH int) (Variant, error) {
	vs, err := hls.ParseVideoMaster(body, masterURL)
	if err != nil {
		return Variant{}, err
	}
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
	c := httpClient(client)
	if maxBytes <= 0 {
		maxBytes = DefaultMaxFileBytes
	}
	body, err := httpGetText(ctx, c, userAgent, v.URI)
	if err != nil {
		return 0, err
	}
	pl, err := hls.ParseVideoMedia(body, v.URI)
	if err != nil {
		return 0, err
	}
	var written int64
	for _, piece := range pl.Pieces {
		n, err := copyPiece(ctx, c, userAgent, w, piece, maxBytes-written)
		written += n
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

func httpClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return http.DefaultClient
}

func httpGetText(ctx context.Context, client *http.Client, userAgent, rawURL string) (string, error) {
	c := httpClient(client)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("video: GET %s: HTTP %d", rawURL, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPlaylistBytes+1))
	if err != nil {
		return "", err
	}
	if int64(len(b)) > maxPlaylistBytes {
		return "", fmt.Errorf("video: playlist %s exceeds %d bytes", rawURL, maxPlaylistBytes)
	}
	return string(b), nil
}

func copyPiece(ctx context.Context, c *http.Client, userAgent string, w io.Writer, piece hls.VideoPiece, budget int64) (int64, error) {
	if budget <= 0 {
		return 0, ErrFileTooLarge
	}
	if piece.Length > 0 && piece.Length > budget {
		return 0, ErrFileTooLarge
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, piece.URI, nil)
	if err != nil {
		return 0, err
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	if piece.Length > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", piece.Offset, piece.Offset+piece.Length-1))
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("video: GET %s: HTTP %d", piece.URI, resp.StatusCode)
	}

	var src io.Reader = resp.Body
	if piece.Length > 0 && resp.StatusCode == http.StatusOK {
		if piece.Offset > 0 {
			if _, err := io.CopyN(io.Discard, resp.Body, piece.Offset); err != nil {
				return 0, err
			}
		}
		src = io.LimitReader(resp.Body, piece.Length)
	}

	n, err := io.Copy(w, io.LimitReader(src, budget+1))
	if err != nil {
		return n, err
	}
	if n > budget {
		return n, ErrFileTooLarge
	}
	if piece.Length > 0 && n < piece.Length {
		return n, io.ErrUnexpectedEOF
	}
	return n, nil
}
