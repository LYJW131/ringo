package music

import (
	"context"
	"net/http"
	"time"

	"github.com/SyngUp/amcore-hiro-go/classic"
	"github.com/SyngUp/amcore-hiro-go/hls/fmp4"
)

// VideoRequest describes a music video playback stream request.
type VideoRequest struct {
	ID         string
	Quality    string // "best", "2160p", "1080p", "720p", "480p"
	StreamID   string // explicit "hls:<idx>" or "classic:<flavor>"
	AudioGroup string // explicit HLS audio GROUP-ID
	Enhanced   bool   // prefer FairPlay Enhanced HLS before Classic fallback
	Refresh    bool   // bypass cached MV master playlist
}

// VideoStreamOption describes one selectable quality/codec variant for an MV.
type VideoStreamOption struct {
	ID         string
	Protocol   string // "hls", "classic", "preview"
	Label      string
	Quality    string // "2160p", "1080p", "720p", "480p", "preview"
	Width      int
	Height     int
	VideoCodec string
	VideoRange string // "DV", "HDR", "HLG", "SDR"
	FrameRate  float64
	Bandwidth  int
	HDCP       string
}

// VideoAudioOption describes one selectable audio rendition for an HLS MV.
type VideoAudioOption struct {
	GroupID  string
	Label    string
	Spec     string
	Language string
	Default  bool
}

// VideoSubtitleOption describes one WebVTT or embedded CEA-608 CC1 track.
type VideoSubtitleOption struct {
	ID       string
	Kind     string // "webvtt" or "cc1"
	Label    string
	Language string
	URL      string
	Default  bool
}

// ResolvedVideo holds the ready-to-stream plan for a music video.
type ResolvedVideo struct {
	Protocol       string // "hls", "classic", "preview"
	Quality        string
	StreamID       string
	AudioGroup     string
	Codec          string
	FallbackReason string
	Duration       time.Duration

	// HLS carries the decrypted dual-track fMP4 plan when Protocol == "hls".
	HLS *fmp4.Plan
	// MediaURL, FileSize, and ClassicKeys back Classic MP4 Range playback
	// (Protocol == "classic") or a direct preview MP4 (Protocol == "preview").
	MediaURL    string
	FileSize    int64
	ClassicKeys map[string]classic.TrackKey

	// HTTPClient is the pooled CDN client used for segment and subtitle reads.
	HTTPClient *http.Client

	Streams     []VideoStreamOption
	AudioTracks []VideoAudioOption
	Subtitles   []VideoSubtitleOption
}

// VideoSource is an optional capability for sources that can resolve playable
// Apple Music music videos (Enhanced HLS, Classic MP4, or Preview).
type VideoSource interface {
	ResolveVideo(ctx context.Context, req VideoRequest) (*ResolvedVideo, error)
}
