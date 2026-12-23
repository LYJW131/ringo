package app

import (
	"context"
	"testing"
	"time"

	"github.com/SyngUp/amcore-hiro-go/subtitles"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

type fakeVideoSource struct {
	*fakeSource
	resolveFn func(ctx context.Context, req music.VideoRequest) (*music.ResolvedVideo, error)
}

func (f *fakeVideoSource) ResolveVideo(ctx context.Context, req music.VideoRequest) (*music.ResolvedVideo, error) {
	return f.resolveFn(ctx, req)
}

// Clicking a music video opens the cinema overlay, resolves the stream,
// supports quality switching, renders active captions, and closes on Escape.
func TestMusicVideoPlayerFlow(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	var reqs []music.VideoRequest
	src := &fakeVideoSource{
		fakeSource: a.src.(*fakeSource),
		resolveFn: func(ctx context.Context, req music.VideoRequest) (*music.ResolvedVideo, error) {
			reqs = append(reqs, req)
			streamID := "hls:0"
			quality := "2160p"
			if req.StreamID == "hls:1" {
				streamID = "hls:1"
				quality = "1080p"
			}
			return &music.ResolvedVideo{
				Protocol: "preview",
				Quality:  quality,
				StreamID: streamID,
				MediaURL: "https://example.test/mv.mp4",
				Duration: 3 * time.Minute,
				Streams: []music.VideoStreamOption{
					{ID: "hls:0", Protocol: "hls", Quality: "2160p", VideoCodec: "hvc1", VideoRange: "HDR", Bandwidth: 24_000_000},
					{ID: "hls:1", Protocol: "hls", Quality: "1080p", VideoCodec: "avc1", VideoRange: "SDR", Bandwidth: 8_000_000},
				},
				Subtitles: []music.VideoSubtitleOption{
					{ID: "cc1", Kind: "cc1", Label: "English (CC1)"},
				},
			}, nil
		},
	}
	a.library.src = src

	var opened []string
	defer func(prev func(string) (*ui.VideoPlayer, error)) { openVideoURL = prev }(openVideoURL)
	openVideoURL = func(u string) (*ui.VideoPlayer, error) {
		opened = append(opened, u)
		return nil, nil
	}

	mv := music.Track{
		ID:       "17000001",
		Name:     "Haruhikage (Music Video)",
		Artists:  []music.Artist{{ID: "ar1", Name: "MyGO!!!!!"}},
		Duration: 180000,
		Video:    true,
	}

	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()

	a.playTrackOrVideo([]music.Track{mv}, 0, music.Origin{})
	for a.video.loading {
		runPost(t, ch)
	}
	tt.Frame()

	if !a.videoOpenPeek() {
		t.Fatal("video overlay did not open")
	}
	if len(reqs) != 1 || reqs[0].ID != "17000001" || !reqs[0].Enhanced {
		t.Fatalf("unexpected resolve request: %+v", reqs)
	}
	if len(opened) != 1 || opened[0] != "https://example.test/mv.mp4" {
		t.Fatalf("opened urls = %v", opened)
	}

	// Select CC1 captions and verify active caption text appears.
	a.video.cc1Cues = []subtitles.Cue{{Start: 0, End: 5 * time.Second, Text: "Hello world"}}
	a.videoSelectSubtitle("cc1")
	tt.Frame()
	if got := a.activeSubtitleText(); got != "Hello world" {
		t.Fatalf("activeSubtitleText = %q, want Hello world", got)
	}
	if !tt.HasText("Hello world") {
		t.Fatal("caption text not rendered on video overlay")
	}

	// Switch quality stream and confirm a new resolve request is issued.
	a.videoSelectStream("hls:1")
	for a.video.loading {
		runPost(t, ch)
	}
	tt.Frame()
	if len(reqs) != 2 || reqs[1].StreamID != "hls:1" {
		t.Fatalf("quality switch requests = %+v", reqs)
	}

	// Escape closes the video overlay cleanly.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.videoOpenPeek() {
		t.Fatal("Escape did not close the video overlay")
	}
}
