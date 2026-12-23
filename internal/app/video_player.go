package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SyngUp/amcore-hiro-go/subtitles"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
	"ringo/internal/video"
)

// openVideoURL opens a resolved video URL with MyGo's native media player;
// tests replace it.
var openVideoURL = video.OpenURL

type videoState struct {
	active *ui.Signal[bool]
	open   *ui.Signal[bool]
	rev    *ui.Signal[int]
	posRev *ui.Signal[int]

	tracks []music.Track
	at     int
	track  *music.Track

	gen          int
	ctx          context.Context
	cancel       context.CancelFunc
	stopLoopback func()
	initCache    *video.InitCache
	player       *ui.VideoPlayer
	resolved     *music.ResolvedVideo

	loading     bool
	playing     bool
	err         string
	needsSignIn bool

	requestedQuality    string
	requestedStreamID   string
	requestedAudioGroup string
	pendingSeek         time.Duration
	seekApplied         bool
	endedHandled        bool

	subID       string
	subCues     []subtitles.Cue
	cc1Cues     []subtitles.Cue
	mediaOrigin *time.Duration
	subCache    map[string][]subtitles.Cue

	tickStop chan struct{}
	scrub    scrubState
	barScrub scrubState
}

func (v *videoState) ensure() {
	if v.active == nil {
		v.active = ui.NewSignal(false)
	}
	if v.open == nil {
		v.open = ui.NewSignal(false)
	}
	if v.rev == nil {
		v.rev = ui.NewSignal(0)
	}
	if v.posRev == nil {
		v.posRev = ui.NewSignal(0)
	}
	v.scrub.ensure()
	v.barScrub.ensure()
}

func (a *app) videoActive() bool {
	a.video.ensure()
	return a.video.active.Get()
}

func (a *app) videoActivePeek() bool {
	if a.video.active == nil {
		return false
	}
	return a.video.active.Peek()
}

func (a *app) videoOpen() bool {
	a.video.ensure()
	return a.video.open.Get()
}

func (a *app) videoOpenPeek() bool {
	if a.video.open == nil {
		return false
	}
	return a.video.open.Peek()
}

func (a *app) bumpVideo() {
	a.video.ensure()
	bump(a.video.rev)
}

func (a *app) bumpVideoPos() {
	a.video.ensure()
	bump(a.video.posRev)
}

// playTrackOrVideo plays an audio track via the audio player, or opens the
// Music Video player when tracks[i] is a music video and the source supports
// video playback.
func (a *app) playTrackOrVideo(tracks []music.Track, i int, origin music.Origin) {
	if i < 0 || i >= len(tracks) {
		return
	}
	if tracks[i].Video {
		if _, ok := a.library.src.(music.VideoSource); ok {
			var vids []music.Track
			at := 0
			for idx, tr := range tracks {
				if !tr.Video || tr.Unavailable {
					continue
				}
				if idx == i {
					at = len(vids)
				}
				vids = append(vids, tr)
			}
			if len(vids) == 0 {
				vids = []music.Track{tracks[i]}
				at = 0
			}
			a.playVideos(vids, at)
			return
		}
	}
	a.stopVideo()
	a.pl.PlayTrack(tracks, i, origin)
}

func (a *app) playVideos(tracks []music.Track, at int) {
	if len(tracks) == 0 || at < 0 || at >= len(tracks) {
		return
	}
	a.video.ensure()
	if a.pl != nil && a.pl.Playing() {
		a.pl.TogglePlay()
	}
	if a.nowPlaying != nil {
		a.nowPlaying.Set(false)
	}
	a.closeVideoMedia()
	tr := tracks[at]
	a.video.tracks = slices.Clone(tracks)
	a.video.at = at
	a.video.track = &tr
	a.video.resolved = nil
	a.video.initCache = &video.InitCache{}
	a.video.requestedQuality = "best"
	a.video.requestedStreamID = ""
	a.video.requestedAudioGroup = ""
	a.video.pendingSeek = 0
	a.video.seekApplied = false
	a.video.endedHandled = false
	a.video.subID = ""
	a.video.subCues = nil
	a.video.cc1Cues = nil
	a.video.mediaOrigin = nil
	a.video.subCache = map[string][]subtitles.Cue{}
	a.video.active.Set(true)
	a.video.open.Set(true)
	a.setVideoWindowButtons(true)
	a.loadCurrentVideo(true, false)
}

// minimizeVideo collapses the full-bleed MV overlay into the bottom player bar
// while keeping playback, loopback decryption, and subtitles running seamlessly.
func (a *app) minimizeVideo() {
	v := &a.video
	if v.open == nil || !v.open.Peek() {
		return
	}
	if a.win != nil && a.win.IsFullScreen() {
		a.win.SetFullScreen(false)
	}
	v.open.Set(false)
	a.setVideoWindowButtons(false)
	a.bumpVideo()
}

// expandVideo restores the full-bleed MV overlay for an active minimized MV
// without interrupting or reloading playback.
func (a *app) expandVideo() {
	v := &a.video
	if !a.videoActivePeek() || v.track == nil {
		return
	}
	if a.nowPlaying != nil {
		a.nowPlaying.Set(false)
	}
	v.open.Set(true)
	a.setVideoWindowButtons(true)
	a.bumpVideo()
}

func (a *app) setVideoWindowButtons(dark bool) {
	if a.win == nil {
		return
	}
	theme := mygo.ThemeSystem
	if dark || a.npOpen {
		theme = mygo.ThemeDark
	}
	a.win.SetWindowButtonsTheme(theme)
}

func (a *app) closeVideoMedia() {
	v := &a.video
	v.gen++
	if v.tickStop != nil {
		close(v.tickStop)
		v.tickStop = nil
	}
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
	if v.player != nil {
		v.player.Close()
		v.player = nil
	}
	if v.stopLoopback != nil {
		v.stopLoopback()
		v.stopLoopback = nil
	}
}

func (a *app) stopVideo() {
	v := &a.video
	wasOpen := v.open != nil && v.open.Peek()
	wasActive := v.active != nil && v.active.Peek()
	a.closeVideoMedia()
	v.tracks = nil
	v.at = 0
	v.track = nil
	v.resolved = nil
	v.initCache = nil
	v.loading = false
	v.playing = false
	v.err = ""
	v.needsSignIn = false
	v.subID = ""
	v.subCues = nil
	v.cc1Cues = nil
	v.mediaOrigin = nil
	v.subCache = nil
	if v.open != nil && wasOpen {
		v.open.Set(false)
	}
	if v.active != nil && wasActive {
		v.active.Set(false)
	}
	if wasOpen || wasActive {
		if wasOpen && a.win != nil && a.win.IsFullScreen() {
			a.win.SetFullScreen(false)
		}
		a.setVideoWindowButtons(false)
		a.bumpVideo()
	}
}

func (a *app) videoPosition() time.Duration {
	v := &a.video
	if v.player != nil && (v.seekApplied || v.pendingSeek == 0) {
		return v.player.Position()
	}
	return v.pendingSeek
}

func (a *app) videoDuration() time.Duration {
	v := &a.video
	if v.player != nil {
		if d := v.player.Duration(); d > 0 {
			return d
		}
	}
	if v.resolved != nil && v.resolved.Duration > 0 {
		return v.resolved.Duration
	}
	if v.track != nil && v.track.Duration > 0 {
		return v.track.Length()
	}
	return 0
}

func (a *app) toggleActivePlay() {
	if a.videoActivePeek() {
		a.videoTogglePlay()
		return
	}
	if a.pl != nil {
		a.pl.TogglePlay()
	}
}

func (a *app) nextActive() {
	if a.videoActivePeek() {
		a.videoNext()
		return
	}
	if a.pl != nil {
		a.pl.Next()
	}
}

func (a *app) prevActive() {
	if a.videoActivePeek() {
		a.videoPrev()
		return
	}
	if a.pl != nil {
		a.pl.Prev()
	}
}

// handleMediaCommand routes system media keys and Control Center actions to
// the active Music Video player (expanded or minimized), preventing dual playback.
func (a *app) handleMediaCommand(cmd mygo.MediaCommand, pos time.Duration) bool {
	if !a.videoActivePeek() {
		return false
	}
	switch cmd {
	case mygo.MediaPlay:
		if !a.video.playing {
			a.videoTogglePlay()
		}
	case mygo.MediaPause:
		if a.video.playing {
			a.videoTogglePlay()
		}
	case mygo.MediaNext:
		a.videoNext()
	case mygo.MediaPrevious:
		a.videoPrev()
	case mygo.MediaSeek:
		a.videoSeek(pos)
	default:
		return false
	}
	return true
}

func (a *app) videoTogglePlay() {
	v := &a.video
	if v.player == nil {
		if v.err != "" && v.track != nil {
			a.loadCurrentVideo(true, true)
		}
		return
	}
	if v.playing {
		v.playing = false
		v.player.Pause()
	} else {
		if v.player.Ended() {
			v.endedHandled = false
			v.player.Seek(0)
		}
		v.playing = true
		v.player.Play()
	}
	a.bumpVideo()
}

func (a *app) videoSeek(pos time.Duration) {
	v := &a.video
	if dur := a.videoDuration(); dur > 0 {
		pos = max(0, min(pos, dur))
	} else if pos < 0 {
		pos = 0
	}
	v.pendingSeek = pos
	v.endedHandled = false
	if v.player != nil {
		v.player.Seek(pos)
		v.seekApplied = true
	}
	a.bumpVideoPos()
}

func (a *app) videoNext() {
	v := &a.video
	if len(v.tracks) <= 1 {
		return
	}
	next := (v.at + 1) % len(v.tracks)
	a.playVideos(v.tracks, next)
}

func (a *app) videoPrev() {
	v := &a.video
	if len(v.tracks) <= 1 {
		return
	}
	prev := (v.at - 1 + len(v.tracks)) % len(v.tracks)
	a.playVideos(v.tracks, prev)
}

func (a *app) videoSelectStream(streamID string) {
	v := &a.video
	if v.track == nil || streamID == "" {
		return
	}
	if v.resolved != nil && v.resolved.StreamID == streamID {
		return
	}
	pos := a.videoPosition()
	wantPlay := v.playing
	v.requestedStreamID = streamID
	v.requestedQuality = ""
	v.pendingSeek = pos
	v.seekApplied = false
	v.playing = wantPlay
	a.loadCurrentVideo(true, false)
}

func (a *app) videoSelectAudio(groupID string) {
	v := &a.video
	if v.track == nil || groupID == "" {
		return
	}
	if v.resolved != nil && v.resolved.AudioGroup == groupID {
		return
	}
	pos := a.videoPosition()
	wantPlay := v.playing
	v.requestedAudioGroup = groupID
	v.pendingSeek = pos
	v.seekApplied = false
	v.playing = wantPlay
	a.loadCurrentVideo(true, false)
}

func (a *app) videoSelectSubtitle(id string) {
	v := &a.video
	v.subID = id
	if id == "" {
		v.subCues = nil
		a.bumpVideo()
		return
	}
	if id == "cc1" {
		v.subCues = v.cc1Cues
		a.bumpVideo()
		return
	}
	if cached, ok := v.subCache[id]; ok {
		v.subCues = cached
		a.bumpVideo()
		return
	}
	if v.resolved == nil {
		return
	}
	var targetURL string
	for _, opt := range v.resolved.Subtitles {
		if opt.ID == id && opt.Kind == "webvtt" {
			targetURL = opt.URL
			break
		}
	}
	if targetURL == "" {
		return
	}
	gen := v.gen
	hc := v.resolved.HTTPClient
	var originCopy *time.Duration
	if v.mediaOrigin != nil {
		d := *v.mediaOrigin
		originCopy = &d
	}
	ctx := v.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		cues, err := video.FetchWebVTT(ctx, hc, targetURL, originCopy)
		if err != nil {
			return
		}
		a.post(func() {
			if a.video.gen != gen {
				return
			}
			if a.video.subCache == nil {
				a.video.subCache = map[string][]subtitles.Cue{}
			}
			a.video.subCache[id] = cues
			if a.video.subID == id {
				a.video.subCues = cues
				a.bumpVideo()
			}
		})
	}()
	a.bumpVideo()
}

func (a *app) activeSubtitleText() string {
	v := &a.video
	if v.subID == "" || len(v.subCues) == 0 {
		return ""
	}
	pos := a.videoPosition()
	var lines []string
	for _, c := range v.subCues {
		if pos >= c.Start && pos <= c.End {
			if t := strings.TrimSpace(c.Text); t != "" {
				lines = append(lines, t)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (a *app) loadCurrentVideo(enhanced, refresh bool) {
	v := &a.video
	if v.track == nil {
		return
	}
	vs, ok := a.library.src.(music.VideoSource)
	if !ok {
		v.err = T("Music video playback isn't supported by this source.")
		v.loading = false
		a.bumpVideo()
		return
	}
	a.closeVideoMedia()
	ctx, cancel := context.WithCancel(context.Background())
	v.ctx = ctx
	v.cancel = cancel
	gen := v.gen
	v.loading = true
	v.err = ""
	v.needsSignIn = false
	v.endedHandled = false
	if !v.seekApplied && v.pendingSeek == 0 {
		v.playing = true
	}
	wantPlay := v.playing
	startAt := v.pendingSeek
	trackID := v.track.ID
	req := music.VideoRequest{
		ID:         trackID,
		Quality:    v.requestedQuality,
		StreamID:   v.requestedStreamID,
		AudioGroup: v.requestedAudioGroup,
		Enhanced:   enhanced,
		Refresh:    refresh,
	}
	cache := v.initCache
	a.bumpVideo()

	go func() {
		resolved, err := vs.ResolveVideo(ctx, req)
		var (
			openURL       string
			stopLoopback  func()
			hlsInitFailed bool
		)
		if err == nil && resolved != nil {
			switch resolved.Protocol {
			case "hls":
				openURL, stopLoopback, err = video.StartHLS(ctx, resolved.HLS, video.HLSStreamOptions{
					HTTPClient: resolved.HTTPClient,
					InitCache:  cache,
					StartAt:    startAt,
					OnCaptions: func(cues []subtitles.Cue) {
						a.post(func() {
							if a.video.gen != gen {
								return
							}
							a.video.cc1Cues = cues
							if a.video.subID == "cc1" {
								a.video.subCues = cues
								a.bumpVideo()
							}
						})
					},
					OnMediaOrigin: func(origin time.Duration) {
						a.post(func() {
							if a.video.gen != gen {
								return
							}
							prev := a.video.mediaOrigin
							if prev == nil || *prev != origin {
								d := origin
								a.video.mediaOrigin = &d
								// Re-fetch active WebVTT if origin changed.
								if a.video.subID != "" && a.video.subID != "cc1" {
									delete(a.video.subCache, a.video.subID)
									a.videoSelectSubtitle(a.video.subID)
								}
							}
						})
					},
				})
				if err != nil {
					hlsInitFailed = true
				}
			case "classic":
				openURL, stopLoopback, err = video.StartClassic(ctx, resolved.MediaURL, resolved.FileSize, resolved.ClassicKeys, resolved.HTTPClient, cache)
			case "preview":
				openURL = resolved.MediaURL
			default:
				err = errors.New("unknown video protocol")
			}
		}
		if errors.Is(err, context.Canceled) {
			if stopLoopback != nil {
				stopLoopback()
			}
			return
		}
		a.post(func() {
			if a.video.gen != gen || !a.videoActivePeek() {
				if stopLoopback != nil {
					stopLoopback()
				}
				return
			}
			if err != nil {
				if stopLoopback != nil {
					stopLoopback()
				}
				if hlsInitFailed && enhanced && req.StreamID == "" && req.Quality != "2160p" {
					a.loadCurrentVideo(false, false)
					return
				}
				a.video.loading = false
				a.video.playing = false
				a.video.needsSignIn = errors.Is(err, music.ErrSignIn)
				a.video.err = errText(err)
				a.bumpVideo()
				return
			}
			vp, oerr := openVideoURL(openURL)
			if oerr != nil {
				if stopLoopback != nil {
					stopLoopback()
				}
				if enhanced && resolved.Protocol == "hls" && req.StreamID == "" && req.Quality != "2160p" {
					a.loadCurrentVideo(false, false)
					return
				}
				a.video.loading = false
				a.video.playing = false
				a.video.err = oerr.Error()
				a.bumpVideo()
				return
			}
			a.video.resolved = resolved
			a.video.stopLoopback = stopLoopback
			a.video.player = vp
			a.video.loading = false
			if vp != nil {
				if a.volume != nil {
					vp.SetVolume(a.volume.Peek())
				}
				if startAt > 0 && resolved.Protocol != "hls" {
					vp.Seek(startAt)
					a.video.seekApplied = true
				} else if resolved.Protocol == "hls" && startAt > 0 {
					a.video.seekApplied = true
				}
				if !wantPlay {
					vp.Pause()
					a.video.playing = false
				} else {
					vp.Play()
					a.video.playing = true
				}
				a.startVideoTicker(gen)
			} else {
				a.video.playing = wantPlay
			}
			a.bumpVideo()
		})
	}()
}

func (a *app) startVideoTicker(gen int) {
	if a.video.tickStop != nil {
		close(a.video.tickStop)
	}
	stop := make(chan struct{})
	a.video.tickStop = stop
	go func() {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				a.post(func() {
					if a.video.gen != gen || a.video.tickStop != stop {
						return
					}
					vp := a.video.player
					if vp == nil {
						return
					}
					if err := vp.Err(); err != nil && a.video.err == "" {
						// Automatic Classic fallback if the host decoder rejects an HLS codec/HDR stream.
						if a.video.resolved != nil && a.video.resolved.Protocol == "hls" &&
							a.video.requestedStreamID == "" && a.video.requestedQuality != "2160p" {
							a.video.pendingSeek = vp.Position()
							a.video.seekApplied = false
							a.loadCurrentVideo(false, false)
							return
						}
						a.video.err = err.Error()
						a.video.playing = false
						a.bumpVideo()
						return
					}
					if a.video.pendingSeek > 0 && !a.video.seekApplied && vp.Ready() {
						vp.Seek(a.video.pendingSeek)
						a.video.seekApplied = true
					}
					if vp.Ended() && !a.video.endedHandled {
						a.video.endedHandled = true
						if len(a.video.tracks) > 1 && a.video.at+1 < len(a.video.tracks) {
							a.videoNext()
							return
						}
						a.video.playing = false
						a.bumpVideo()
						return
					}
					if a.video.playing || vp.Buffering() {
						a.bumpVideoPos()
					}
				})
			}
		}
	}()
}

func videoQualityBadge(res *music.ResolvedVideo) string {
	if res == nil {
		return ""
	}
	switch res.Protocol {
	case "preview":
		return T("Preview")
	case "classic":
		return "Classic · " + videoTierLabel(res.Quality)
	}
	for _, opt := range res.Streams {
		if opt.ID == res.StreamID {
			tier := videoTierLabel(opt.Quality)
			switch opt.VideoRange {
			case "DV":
				return tier + " · DV"
			case "HDR":
				return tier + " · HDR"
			case "HLG":
				return tier + " · HLG"
			}
			if c := videoCodecShort(opt.VideoCodec); c != "" {
				return tier + " · " + c
			}
			return tier
		}
	}
	return videoTierLabel(res.Quality)
}

func videoTierLabel(q string) string {
	switch strings.ToLower(strings.TrimSpace(q)) {
	case "2160p", "4k":
		return "4K"
	case "1080p":
		return "1080p"
	case "720p", "hdmv":
		return "720p"
	case "480p", "sd", "sdmv":
		return "480p"
	case "preview":
		return T("Preview")
	default:
		if q != "" {
			return strings.ToUpper(q)
		}
		return "MV"
	}
}

func videoCodecShort(codec string) string {
	low := strings.ToLower(strings.TrimSpace(codec))
	switch {
	case strings.Contains(low, "dvh"), strings.Contains(low, "hvc"), strings.Contains(low, "hev"):
		return "HEVC"
	case strings.Contains(low, "avc"), strings.Contains(low, "h264"):
		return "H.264"
	default:
		return ""
	}
}

func videoStreamMenuLabel(opt music.VideoStreamOption) string {
	var parts []string
	if opt.Protocol == "classic" {
		parts = append(parts, "Classic")
	}
	parts = append(parts, videoTierLabel(opt.Quality))
	switch opt.VideoRange {
	case "DV":
		parts = append(parts, "Dolby Vision")
	case "HDR":
		parts = append(parts, "HDR")
	case "HLG":
		parts = append(parts, "HLG")
	}
	if c := videoCodecShort(opt.VideoCodec); c != "" {
		parts = append(parts, c)
	}
	if opt.FrameRate > 30.5 {
		parts = append(parts, fmt.Sprintf("%.0ffps", opt.FrameRate))
	}
	if opt.Bandwidth >= 1_000_000 {
		parts = append(parts, fmt.Sprintf("%.1fM", float64(opt.Bandwidth)/1_000_000))
	}
	return strings.Join(parts, " · ")
}
