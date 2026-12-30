package video

import (
	"context"
	"net/http"
	"time"

	amclassic "github.com/SyngUp/amcore-hiro-go/classic"
	"github.com/SyngUp/amcore-hiro-go/hls/fmp4"
	"github.com/SyngUp/amcore-hiro-go/subtitles"
	"github.com/SyngUp/amcore-hiro-go/videoloop"
	"github.com/egoist/mygo/ui"
	sysvideo "github.com/egoist/mygo/ui/video"
)

// InitCache caches unmodified CDN initialization segments across quality
// switches for the active music video session.
type InitCache = fmp4.InitCache

// HLSStreamOptions configures StartHLS.
type HLSStreamOptions = videoloop.HLSOptions

// OpenURL opens a local loopback or remote video URL with MyGo's native system
// video player.
func OpenURL(url string) (*ui.VideoPlayer, error) {
	return sysvideo.OpenURL(url)
}

// StartHLS serves decrypted dual-track fMP4 HLS VOD playlists and segments on
// an ephemeral 127.0.0.1 loopback URL under an unguessable random prefix so
// MyGo's native system video player owns A/V sync and seeking.
func StartHLS(ctx context.Context, plan *fmp4.Plan, opts HLSStreamOptions) (string, func(), error) {
	return videoloop.ServeHLS(ctx, plan, opts)
}

// StartClassic serves an on-demand decrypted Classic MP4 stream over HTTP 206
// Range responses on an ephemeral 127.0.0.1 loopback URL.
func StartClassic(ctx context.Context, mediaURL string, fileSize int64, keys map[string]amclassic.TrackKey, hc *http.Client, cache *InitCache) (string, func(), error) {
	return videoloop.ServeClassic(ctx, videoloop.ClassicOptions{
		MediaURL:   mediaURL,
		FileSize:   fileSize,
		Keys:       keys,
		HTTPClient: hc,
		InitCache:  cache,
	})
}

// FetchWebVTT downloads and merges an HLS WebVTT subtitle rendition with
// optional presentation-origin rebasing.
func FetchWebVTT(ctx context.Context, hc *http.Client, playlistURL string, mediaOrigin *time.Duration) ([]subtitles.Cue, error) {
	return subtitles.FetchHLSWebVTTWithOrigin(ctx, hc, playlistURL, mediaOrigin)
}
