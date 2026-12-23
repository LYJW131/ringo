package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SyngUp/amcore-hiro-go/hls/fmp4"
	"github.com/SyngUp/amcore-hiro-go/subtitles"
	"github.com/egoist/mygo"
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

	// Minimize button sits centered at the top of the window, matching Ringo's
	// Now Playing top-strip rather than top-left over macOS traffic lights.
	settled(tt)
	minRect, ok := tt.Find("Minimize")
	if !ok {
		t.Fatal("Minimize button not found on MV overlay")
	}
	if diff := (minRect.X + minRect.W/2) - 1180.0/2; diff < -2 || diff > 2 {
		t.Fatalf("Minimize button center X = %.1f, want centered near 590.0", minRect.X+minRect.W/2)
	}
	if minRect.Y+minRect.H > 64 {
		t.Fatalf("Minimize button Y range [%.1f, %.1f] outside top strip", minRect.Y, minRect.Y+minRect.H)
	}

	// Escape minimizes the MV overlay into the bottom player bar without
	// stopping playback.
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.videoOpenPeek() {
		t.Fatal("Escape did not minimize the video overlay")
	}
	if !a.videoActivePeek() || !a.video.playing {
		t.Fatalf("expected MV to stay active & playing in bottom player bar after minimize: active=%v playing=%v", a.videoActivePeek(), a.video.playing)
	}
	if _, ok := tt.Find("Open Music Video"); !ok {
		t.Fatal("minimized MV controls not shown in bottom player bar")
	}

	// Clicking the minimized MV in the bottom player bar re-expands the cinema
	// overlay seamlessly without triggering another ResolveVideo request.
	if err := tt.Click("Open Music Video"); err != nil {
		t.Fatalf("click Open Music Video: %v", err)
	}
	settled(tt)
	if !a.videoOpenPeek() {
		t.Fatal("clicking Open Music Video did not re-expand the overlay")
	}
	if len(reqs) != 2 {
		t.Fatalf("re-expanding minimized MV unexpectedly re-resolved video: reqs=%d", len(reqs))
	}

	// Clicking the top-center Minimize button collapses again, and Stop Music
	// Video in the bottom player bar stops playback completely.
	if err := tt.Click("Minimize"); err != nil {
		t.Fatalf("click Minimize: %v", err)
	}
	settled(tt)
	if a.videoOpenPeek() || !a.videoActivePeek() {
		t.Fatalf("after top-center Minimize: open=%v active=%v, want false/true", a.videoOpenPeek(), a.videoActivePeek())
	}
	if err := tt.Click("Stop Music Video"); err != nil {
		t.Fatalf("click Stop Music Video: %v", err)
	}
	settled(tt)
	if a.videoActivePeek() || a.videoOpenPeek() {
		t.Fatalf("after Stop Music Video: open=%v active=%v, want false/false", a.videoOpenPeek(), a.videoActivePeek())
	}
}

// When HLS initialization fails (e.g. init segment HTTP 503), the video player
// retries with Enhanced=false so Classic MP4 playback can recover automatically.
func TestMusicVideoHLSInitFailureFallsBackToClassic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	a := newTestApp()
	ch := posts(a)
	var enhancedFlags []bool
	src := &fakeVideoSource{
		fakeSource: a.src.(*fakeSource),
		resolveFn: func(ctx context.Context, req music.VideoRequest) (*music.ResolvedVideo, error) {
			enhancedFlags = append(enhancedFlags, req.Enhanced)
			if req.Enhanced {
				return &music.ResolvedVideo{
					Protocol:   "hls",
					Quality:    "1080p",
					HTTPClient: srv.Client(),
					HLS: &fmp4.Plan{
						Video: fmp4.Track{
							Init:     fmp4.Piece{URL: srv.URL + "/init.mp4"},
							Segments: []fmp4.Piece{{URL: srv.URL + "/seg0.m4s", Duration: 4}},
						},
					},
				}, nil
			}
			return &music.ResolvedVideo{
				Protocol: "preview",
				Quality:  "720p",
				MediaURL: "https://example.test/classic-fallback.mp4",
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

	mv := music.Track{ID: "17000002", Name: "Fallback Test", Video: true}
	a.playVideos([]music.Track{mv}, 0)
	for a.video.loading {
		runPost(t, ch)
	}

	if len(enhancedFlags) != 2 || !enhancedFlags[0] || enhancedFlags[1] {
		t.Fatalf("enhanced resolve sequence = %v, want [true false]", enhancedFlags)
	}
	if len(opened) != 1 || opened[0] != "https://example.test/classic-fallback.mp4" {
		t.Fatalf("opened = %v", opened)
	}
}

// Switching to a second video clears previous resolved metadata immediately so
// a failed load never displays the previous video's duration or quality list.
func TestMusicVideoSwitchClearsPreviousResolved(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	src := &fakeVideoSource{
		fakeSource: a.src.(*fakeSource),
		resolveFn: func(ctx context.Context, req music.VideoRequest) (*music.ResolvedVideo, error) {
			if req.ID == "mv1" {
				return &music.ResolvedVideo{
					Protocol: "preview",
					Quality:  "1080p",
					MediaURL: "https://example.test/mv1.mp4",
					Duration: 60 * time.Second,
				}, nil
			}
			return nil, errors.New("resolve failed")
		},
	}
	a.library.src = src

	defer func(prev func(string) (*ui.VideoPlayer, error)) { openVideoURL = prev }(openVideoURL)
	openVideoURL = func(string) (*ui.VideoPlayer, error) { return nil, nil }

	tracks := []music.Track{
		{ID: "mv1", Name: "First", Duration: 60000, Video: true},
		{ID: "mv2", Name: "Second", Duration: 120000, Video: true},
	}
	a.playVideos(tracks, 0)
	for a.video.loading {
		runPost(t, ch)
	}
	if a.videoDuration() != 60*time.Second {
		t.Fatalf("first duration = %v, want 60s", a.videoDuration())
	}

	a.videoNext()
	for a.video.loading {
		runPost(t, ch)
	}
	if a.video.resolved != nil {
		t.Fatalf("expected resolved cleared after switching to failed mv2, got %+v", a.video.resolved)
	}
	if a.videoDuration() != 120*time.Second {
		t.Fatalf("second duration = %v, want 120s from track metadata", a.videoDuration())
	}
}

// Removing a music video from the library drops it from PageLibraryVideos and
// marks that browse page dirty.
func TestMusicVideoOptimisticLibraryRemovalUpdatesVideoPage(t *testing.T) {
	a := newTestApp()
	mv := music.Track{ID: "1579611772", Name: "Yoru ni Kakeru", Video: true}
	a.browses[music.PageLibraryVideos] = &browseData{
		page: &music.Browse{
			Title: "Music Videos",
			Sections: []music.Section{{
				Style: music.ShelfGrid,
				Items: []music.Item{{Kind: music.ItemVideo, ID: mv.ID, Title: mv.Name, Track: &mv}},
			}},
		},
	}

	undo := a.optimisticInLibrary(music.ItemVideo, mv.ID, false)
	if got := len(a.browses[music.PageLibraryVideos].page.Sections[0].Items); got != 0 {
		t.Fatalf("PageLibraryVideos items after delete = %d, want 0", got)
	}
	if !a.browses[music.PageLibraryVideos].dirty {
		t.Fatal("expected PageLibraryVideos marked dirty after delete")
	}
	undo()
	if got := len(a.browses[music.PageLibraryVideos].page.Sections[0].Items); got != 1 {
		t.Fatalf("PageLibraryVideos items after undo = %d, want 1", got)
	}

	// Optimistic addition to the default unsorted PageLibraryVideos inserts
	// the new video item immediately with WideURL populated.
	mv2 := music.Track{
		ID:    "1579611773",
		Name:  "Kaibutsu",
		Album: music.Album{ImageURL: "https://example.test/{w}x{h}bb.jpg"},
		Video: true,
	}
	a.browses["search:yoasobi"] = &browseData{
		page: &music.Browse{
			Sections: []music.Section{{
				Style: music.ShelfBrick,
				Items: []music.Item{{Kind: music.ItemVideo, ID: mv2.ID, Title: mv2.Name, Track: &mv2}},
			}},
		},
	}
	undoAdd := a.optimisticInLibrary(music.ItemVideo, mv2.ID, true)
	items := a.browses[music.PageLibraryVideos].page.Sections[0].Items
	if len(items) != 2 || items[0].ID != mv2.ID || items[0].WideURL == "" {
		t.Fatalf("PageLibraryVideos items after optimistic add = %+v", items)
	}
	undoAdd()
	if got := len(a.browses[music.PageLibraryVideos].page.Sections[0].Items); got != 1 {
		t.Fatalf("PageLibraryVideos items after undo add = %d, want 1", got)
	}
}

// While an MV is active (expanded OR minimized into the bottom player bar), OS
// media commands are handled by the video player instead of resuming audio.
func TestMusicVideoConsumesMediaCommands(t *testing.T) {
	a := newTestApp()
	a.video.ensure()
	a.video.active.Set(true)
	a.video.open.Set(true)
	a.video.tracks = []music.Track{
		{ID: "mv1", Name: "One", Video: true},
		{ID: "mv2", Name: "Two", Video: true},
	}
	a.video.at = 0

	if !a.handleMediaCommand(mygo.MediaPlay, 0) {
		t.Fatal("expected MediaPlay consumed while video overlay is open")
	}
	a.video.open.Set(false)
	if !a.handleMediaCommand(mygo.MediaPlay, 0) {
		t.Fatal("expected MediaPlay still consumed while MV is minimized in bottom player bar")
	}
	a.stopVideo()
	if a.handleMediaCommand(mygo.MediaPlay, 0) {
		t.Fatal("expected MediaPlay passed through after MV is stopped")
	}
}
