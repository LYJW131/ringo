package video

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	amclassic "github.com/SyngUp/amcore-hiro-go/classic"
	"github.com/SyngUp/amcore-hiro-go/hls"
	"github.com/SyngUp/amcore-hiro-go/hls/fmp4"
	"github.com/SyngUp/amcore-hiro-go/subtitles"
	"github.com/egoist/mygo/ui"
	sysvideo "github.com/egoist/mygo/ui/video"
)

// InitCache caches unmodified CDN initialization segments across quality
// switches for the active music video session.
type InitCache = fmp4.InitCache

// OpenURL opens a local loopback or remote video URL with MyGo's native system
// video player.
func OpenURL(url string) (*ui.VideoPlayer, error) {
	return sysvideo.OpenURL(url)
}

// HLSStreamOptions configures StartHLS.
type HLSStreamOptions struct {
	HTTPClient    *http.Client
	InitCache     *InitCache
	StartAt       time.Duration
	OnCaptions    func([]subtitles.Cue)
	OnMediaOrigin func(time.Duration)
}

// StartHLS serves decrypted dual-track fMP4 HLS VOD playlists and segments on
// an ephemeral 127.0.0.1 loopback URL under an unguessable random prefix so
// MyGo's native system video player owns A/V sync and seeking.
func StartHLS(ctx context.Context, plan *fmp4.Plan, opts HLSStreamOptions) (string, func(), error) {
	if plan == nil {
		return "", nil, errors.New("video: missing HLS plan")
	}
	reader, err := fmp4.OpenWithOptions(ctx, plan, fmp4.OpenOptions{
		HTTPClient: opts.HTTPClient,
		InitCache:  opts.InitCache,
	})
	if err != nil {
		return "", nil, err
	}
	var startSec float64
	if total := reader.Duration(); opts.StartAt > 2*time.Second && total > 2*time.Second {
		clamped := min(opts.StartAt, total-time.Second)
		if clamped > 2*time.Second {
			startSec = clamped.Seconds()
		}
	}
	var startTag string
	if startSec > 0 {
		startTag = fmt.Sprintf("#EXT-X-START:TIME-OFFSET=%.3f,PRECISE=YES\n", startSec)
	}
	master := fmt.Sprintf(`#EXTM3U
#EXT-X-VERSION:7
%s#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Default",DEFAULT=YES,AUTOSELECT=YES,URI="audio/index.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=%d,CODECS="%s,%s",AUDIO="audio"
video/index.m3u8
`, startTag, max(1, plan.Bandwidth), plan.Video.Codec, plan.Audio.Codec)

	mux := http.NewServeMux()
	servePlaylist := func(route, body string) {
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			http.ServeContent(w, r, "index.m3u8", time.Time{}, strings.NewReader(body))
		})
	}
	servePlaylist("/master.m3u8", master)

	slots := make(chan struct{}, 4)
	var (
		ccCollector    subtitles.CC1Collector
		originMu       sync.Mutex
		lastOriginSent bool
		lastOrigin     time.Duration
	)
	collectCaptions := func(segIdx int, decrypted []byte) {
		if (opts.OnCaptions == nil && opts.OnMediaOrigin == nil) || len(decrypted) == 0 {
			return
		}
		var cues []subtitles.Cue
		var segDur time.Duration
		if segIdx >= 0 && segIdx < len(plan.Video.Segments) && plan.Video.Segments[segIdx].Duration > 0 {
			segDur = time.Duration(plan.Video.Segments[segIdx].Duration * float64(time.Second))
		}
		if fragOrigin, ok := reader.Video.SegmentOrigin(decrypted); ok {
			cues = ccCollector.ObserveOriginWithDuration(segIdx, reader.Video.SegmentStart(segIdx), segDur, fragOrigin)
			if opts.OnMediaOrigin != nil {
				if origin, has := ccCollector.Origin(); has {
					originMu.Lock()
					emit := !lastOriginSent || origin != lastOrigin
					if emit {
						lastOriginSent = true
						lastOrigin = origin
					}
					originMu.Unlock()
					if emit {
						opts.OnMediaOrigin(origin)
					}
				}
			}
		}
		if opts.OnCaptions != nil {
			if pkts, cerr := reader.Video.ExtractCC1(decrypted); cerr == nil && len(pkts) > 0 {
				cues = ccCollector.Add(segIdx, pkts)
			}
			if len(cues) > 0 {
				opts.OnCaptions(cues)
			}
		}
	}

	guardedRead := func(name string, src *fmp4.TrackReader) func(context.Context, int) ([]byte, error) {
		return func(rctx context.Context, i int) ([]byte, error) {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-rctx.Done():
				return nil, rctx.Err()
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			data, rerr := src.Read(rctx, i)
			if rerr == nil && name == "video" {
				collectCaptions(i, data)
			}
			return data, rerr
		}
	}

	serveTrack := func(name string, track fmp4.Track, src *fmp4.TrackReader, window *prerollWindow) {
		root := "/" + name + "/"
		read := guardedRead(name, src)
		servePlaylist(root+"index.m3u8", vodPlaylist(track, startSec))
		mux.HandleFunc("GET "+root+"init.mp4", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", name+"/mp4")
			http.ServeContent(w, r, "init.mp4", time.Time{}, bytes.NewReader(src.Init()))
		})
		mux.HandleFunc("GET "+root+"{segment}", func(w http.ResponseWriter, r *http.Request) {
			n, ok := strings.CutSuffix(r.PathValue("segment"), ".m4s")
			i, err := strconv.Atoi(n)
			if !ok || err != nil || i < 0 || i >= len(track.Segments) {
				http.NotFound(w, r)
				return
			}
			data, err := window.read(r.Context(), i, read)
			if err != nil {
				http.Error(w, "media segment unavailable", http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", name+"/mp4")
			http.ServeContent(w, r, n+".m4s", time.Time{}, bytes.NewReader(data))
		})
	}

	videoWin, audioWin := &prerollWindow{budget: 16 << 20}, &prerollWindow{budget: 2 << 20}
	serveTrack("video", plan.Video, reader.Video, videoWin)
	serveTrack("audio", plan.Audio, reader.Audio, audioWin)

	url, stop, err := startLoopbackServer(ctx, mux, "master.m3u8")
	if err != nil {
		return "", nil, err
	}
	if startSec > 0 {
		prefetch := func(name string, track fmp4.Track, src *fmp4.TrackReader, window *prerollWindow) {
			idx := trackSegmentAt(track, startSec)
			if idx < 0 || idx >= len(track.Segments) {
				return
			}
			read := guardedRead(name, src)
			go func() { _, _ = window.read(ctx, idx, read) }()
		}
		prefetch("video", plan.Video, reader.Video, videoWin)
		prefetch("audio", plan.Audio, reader.Audio, audioWin)
	}
	expire := func() { videoWin.expire(); audioWin.expire() }
	timer := time.AfterFunc(8*time.Second, expire)
	return url, func() { timer.Stop(); expire(); stop() }, nil
}

// StartClassic serves an on-demand decrypted Classic MP4 stream over HTTP 206
// Range responses on an ephemeral 127.0.0.1 loopback URL.
func StartClassic(ctx context.Context, mediaURL string, fileSize int64, keys map[string]amclassic.TrackKey, hc *http.Client, cache *InitCache) (string, func(), error) {
	if mediaURL == "" || fileSize <= 0 || len(keys) == 0 {
		return "", nil, errors.New("video: classic loopback requires mediaURL, fileSize, and keys")
	}
	if hc == nil {
		hc = &http.Client{Timeout: 0}
	}
	rar, err := amclassic.OpenRandomAccess(ctx, httpRangeSource{client: hc, url: mediaURL, cache: cache}, fileSize, keys, amclassic.RandomAccessOptions{})
	if err != nil {
		return "", nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /mv.mp4", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "mv.mp4", time.Time{}, rar.NewReadSeeker(r.Context()))
	})
	return startLoopbackServer(ctx, mux, "mv.mp4")
}

// FetchWebVTT downloads and merges an HLS WebVTT subtitle rendition with
// optional presentation-origin rebasing.
func FetchWebVTT(ctx context.Context, hc *http.Client, playlistURL string, mediaOrigin *time.Duration) ([]subtitles.Cue, error) {
	return subtitles.FetchHLSWebVTTWithOrigin(ctx, hc, playlistURL, mediaOrigin)
}

type httpRangeSource struct {
	client *http.Client
	url    string
	cache  *InitCache
}

func (h httpRangeSource) ReadRange(ctx context.Context, offset, length int64) ([]byte, error) {
	if h.cache != nil && offset >= 0 && offset < 1<<20 && length > 0 && length <= 1<<20 {
		return h.cache.Read(ctx, h.url, &hls.ByteRange{Offset: offset, Length: length, HasOffset: true}, func() ([]byte, error) {
			return h.fetch(ctx, offset, length)
		})
	}
	return h.fetch(ctx, offset, length)
}

func (h httpRangeSource) fetch(ctx context.Context, offset, length int64) ([]byte, error) {
	if length <= 0 {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+length-1))
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("classic video upstream http %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusOK && offset > 0 {
		return nil, errors.New("classic video upstream ignored Range header")
	}
	return io.ReadAll(io.LimitReader(resp.Body, length))
}

func startLoopbackServer(ctx context.Context, handler http.Handler, name string) (string, func(), error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	prefix := "/" + rand.Text()
	mux := http.NewServeMux()
	mux.Handle(prefix+"/", http.StripPrefix(prefix, handler))
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go srv.Serve(ln)

	shutdown := sync.OnceFunc(func() { _ = srv.Close(); _ = ln.Close() })
	unregister := context.AfterFunc(ctx, shutdown)
	stop := func() { unregister(); shutdown() }
	if ctx.Err() != nil {
		stop()
		return "", nil, ctx.Err()
	}
	return "http://" + ln.Addr().String() + prefix + "/" + name, stop, nil
}

func vodPlaylist(track fmp4.Track, startSec float64) string {
	var maxDur float64
	for _, seg := range track.Segments {
		if seg.Duration > maxDur {
			maxDur = seg.Duration
		}
	}
	target := max(1, int(math.Ceil(maxDur)))
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", target)
	b.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n")
	if startSec > 0 {
		fmt.Fprintf(&b, "#EXT-X-START:TIME-OFFSET=%.3f,PRECISE=YES\n", startSec)
	}
	b.WriteString("#EXT-X-MAP:URI=\"init.mp4\"\n")
	for i, seg := range track.Segments {
		dur := seg.Duration
		if dur <= 0 {
			dur = 6
		}
		fmt.Fprintf(&b, "#EXTINF:%.6f,\n%d.m4s\n", dur, i)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

func trackSegmentAt(track fmp4.Track, sec float64) int {
	if len(track.Segments) == 0 || sec <= 0 {
		return 0
	}
	var elapsed float64
	for i, seg := range track.Segments {
		next := elapsed + seg.Duration
		if sec < next {
			return i
		}
		elapsed = next
	}
	return len(track.Segments) - 1
}

type prerollWindow struct {
	mu           sync.Mutex
	expired      bool
	budget, used int
	parts        []prerollPart
	inflight     map[int]*prerollFlight
}

type prerollPart struct {
	index int
	data  []byte
}

type prerollFlight struct {
	done chan struct{}
	data []byte
	err  error
}

func (w *prerollWindow) expire() {
	w.mu.Lock()
	w.expired = true
	w.parts = nil
	w.used = 0
	w.mu.Unlock()
}

func (w *prerollWindow) read(ctx context.Context, i int, fetch func(context.Context, int) ([]byte, error)) ([]byte, error) {
	w.mu.Lock()
	for _, p := range w.parts {
		if p.index == i {
			w.mu.Unlock()
			return p.data, nil
		}
	}
	if f := w.inflight[i]; f != nil {
		w.mu.Unlock()
		select {
		case <-f.done:
			return f.data, f.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f := &prerollFlight{done: make(chan struct{})}
	if w.inflight == nil {
		w.inflight = map[int]*prerollFlight{}
	}
	w.inflight[i] = f
	w.mu.Unlock()

	data, err := fetch(ctx, i)
	f.data, f.err = data, err
	close(f.done)

	w.mu.Lock()
	delete(w.inflight, i)
	if err == nil && !w.expired && len(data) <= w.budget {
		for len(w.parts) > 0 && w.used+len(data) > w.budget {
			w.used -= len(w.parts[0].data)
			w.parts = w.parts[1:]
		}
		w.parts = append(w.parts, prerollPart{index: i, data: data})
		w.used += len(data)
	}
	w.mu.Unlock()
	return data, err
}
