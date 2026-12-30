package applemusic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/SyngUp/amcore-hiro-go/amhelper"
	"github.com/SyngUp/amcore-hiro-go/ampapi"

	"ringo/internal/music"
)

// Covers. Apple's catalog ones are templates the app sizes; those the
// listener uploaded or chose for private playlists are presigned blobstore
// links kept on this machine under a stable ringo-cover://<uuid> reference.

// art is a catalog cover, as the template the app fills in: {size} for both sides.
func art(a *artwork) string {
	if a == nil || a.URL == "" {
		return ""
	}
	u := strings.Replace(a.URL, "{w}x{h}", "{size}x{size}", 1)
	u = strings.Replace(u, "{w}", "{size}", 1)
	u = strings.Replace(u, "{h}", "{size}", 1)
	u = strings.Replace(u, "{c}", "cc", 1) // a crop, as profile pictures take
	return strings.Replace(u, "{f}", "jpg", 1)
}

// ImageHeaders answers the headers a picture at u is fetched with: Apple's
// image servers (*.mzstatic.com) are asked as Safari on music.apple.com
// would ask them. Other hosts get none.
func ImageHeaders(u *url.URL) map[string]string {
	if u == nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".mzstatic.com") {
		return nil
	}
	return map[string]string{"user-agent": userAgent, "referer": "https://music.apple.com/"}
}

// A cover the listener chose for their own playlist, or that came with songs
// they uploaded, is a presigned link to Apple's blobstore whose signature
// changes daily and whose downloads can take 20-70s. Rather than returning ""
// until downloaded (which forced every page, playlist, and queue to backfill
// missing URLs) or exposing raw presigned URLs (which starve normal covers and
// expire in cached pages), keptArt always returns a stable ringo-cover://<uuid>
// reference and registers the latest presigned URL in memory. ResolveCover
// serves the cached 600px JPEG from disk or fetches, decodes, downscales, and
// persists it in-process on an isolated slow lane (never touching amhelper or
// wrapperhost).

const (
	coversKept          = 500
	coverFetches        = 4
	coverMaxDim         = 600
	coverDownloadLimit  = 40 << 20
	coverDownloadTime   = 3 * time.Minute
	coverMaxRedirects   = 5
	coverTrimEvery      = 32
	coverNotifyDebounce = 250 * time.Millisecond
)

var (
	blobstore = regexp.MustCompile(`^https://[^/]+\.blobstore\.apple\.com/`)
	coverUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f-]{27}$`)
)

type coverJob struct{ name, url string }

type coverFlight struct {
	done chan struct{}
	data []byte
	err  error
}

func privateCoverURL(name string) string {
	return music.PrivateCoverScheme + name
}

// keptArt returns a stable URL for a cover: catalog templates as-is, and
// Apple blobstore links as ringo-cover://<uuid> while queueing a background
// download if not yet cached on disk.
func (s *Source) keptArt(a *artwork) string {
	if a == nil || !blobstore.MatchString(a.URL) {
		return art(a)
	}
	name := coverName(a.URL)
	if name == "" {
		return ""
	}
	if s == nil {
		return privateCoverURL(name)
	}
	s.registerCoverURL(name, a.URL)
	if s.dataDir == "" || !fileNonEmpty(s.coverPath(name)) {
		s.queueCoverFetch(name, a.URL)
	}
	return privateCoverURL(name)
}

func (s *Source) registerCoverURL(name, rawURL string) {
	s.coverMu.Lock()
	if s.coverURLs == nil {
		s.coverURLs = map[string]string{}
	}
	prev := s.coverURLs[name]
	s.coverURLs[name] = rawURL
	s.coverMu.Unlock()
	if prev == "" && s.onCoversReady != nil {
		// Newly discovered presigned URL lets artCache retry any ringo-cover://
		// staged from pages.json before Apple answered.
		s.scheduleCoversReady()
	}
}

func (s *Source) queueCoverFetch(name, rawURL string) {
	if s.ctx == nil || s.ctx.Err() != nil {
		return
	}
	s.coverMu.Lock()
	if s.coverInFlight != nil && s.coverInFlight[name] != nil {
		s.coverMu.Unlock()
		return
	}
	queued := false
	for i := range s.coverQueue {
		if s.coverQueue[i].name == name {
			s.coverQueue[i].url = rawURL
			queued = true
			break
		}
	}
	if !queued {
		s.coverQueue = append(s.coverQueue, coverJob{name, rawURL})
	}
	start := coverFetches - s.coverFetching
	if start > 0 {
		s.coverFetching += start
	}
	s.coverMu.Unlock()
	for range start {
		if !s.trySpawn(s.keepCovers) {
			s.coverMu.Lock()
			s.coverFetching--
			s.coverMu.Unlock()
		}
	}
}

// ResolveCover resolves ringo-cover://<uuid> and legacy raw blobstore URLs for
// music.FetchContext. It returns handled=false for all other URLs.
func (s *Source) ResolveCover(ctx context.Context, raw string) ([]byte, bool, error) {
	name, directURL, ok := parsePrivateCover(raw)
	if !ok {
		return nil, false, nil
	}
	if s.dataDir != "" {
		if data, err := os.ReadFile(s.coverPath(name)); err == nil && len(data) > 0 {
			now := time.Now()
			_ = os.Chtimes(s.coverPath(name), now, now)
			return data, true, nil
		}
	}
	fetchURL := directURL
	if fetchURL == "" {
		s.coverMu.Lock()
		fetchURL = s.coverURLs[name]
		s.coverMu.Unlock()
	} else {
		s.registerCoverURL(name, fetchURL)
	}
	if fetchURL == "" {
		return nil, true, errors.New("private cover link not yet available")
	}
	data, err := s.fetchAndKeepCover(ctx, name, fetchURL)
	return data, true, err
}

func parsePrivateCover(raw string) (name, directURL string, ok bool) {
	if rest, has := strings.CutPrefix(raw, music.PrivateCoverScheme); has {
		if i := strings.IndexByte(rest, '#'); i >= 0 {
			rest = rest[:i]
		}
		rest = strings.ToLower(strings.TrimSpace(rest))
		if !coverUUID.MatchString(rest) {
			return "", "", false
		}
		return rest, "", true
	}
	if name, ok := amhelper.BlobstoreCoverName(raw); ok {
		return name, raw, true
	}
	return "", "", false
}

// fetchAndKeepCover downloads, decodes, downscales, and persists a private
// cover with singleflight deduplication per UUID on an isolated semaphore.
func (s *Source) fetchAndKeepCover(ctx context.Context, name, link string) ([]byte, error) {
	s.coverMu.Lock()
	if s.coverInFlight == nil {
		s.coverInFlight = map[string]*coverFlight{}
	}
	if fl := s.coverInFlight[name]; fl != nil {
		s.coverMu.Unlock()
		select {
		case <-fl.done:
			return fl.data, fl.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	fl := &coverFlight{done: make(chan struct{})}
	s.coverInFlight[name] = fl
	if s.coverSem == nil {
		s.coverSem = make(chan struct{}, coverFetches)
	}
	sem := s.coverSem
	s.coverMu.Unlock()

	if !s.trySpawn(func() {
		defer func() {
			s.coverMu.Lock()
			if s.coverInFlight[name] == fl {
				delete(s.coverInFlight, name)
			}
			s.coverMu.Unlock()
			close(fl.done)
		}()
		baseCtx := s.ctx
		if baseCtx == nil {
			baseCtx = context.Background()
		}
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-baseCtx.Done():
			fl.err = baseCtx.Err()
			return
		}
		if s.dataDir != "" {
			if data, err := os.ReadFile(s.coverPath(name)); err == nil && len(data) > 0 {
				fl.data = data
				return
			}
		}
		dlCtx, cancel := context.WithTimeout(baseCtx, coverDownloadTime)
		defer cancel()
		data, err := s.downloadCover(dlCtx, link)
		if err != nil {
			log.Printf("private cover %s: %v", name, err)
			fl.err = err
			return
		}
		if s.dataDir != "" {
			if err := writeCoverAtomic(s.coverPath(name), data); err != nil {
				log.Printf("save private cover %s: %v", name, err)
			} else {
				s.afterCoverSaved()
			}
		}
		fl.data = data
		s.scheduleCoversReady()
	}) {
		s.coverMu.Lock()
		if s.coverInFlight[name] == fl {
			delete(s.coverInFlight, name)
		}
		fl.err = context.Canceled
		s.coverMu.Unlock()
		close(fl.done)
		return nil, context.Canceled
	}

	select {
	case <-fl.done:
		return fl.data, fl.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func hasDomainSuffix(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func isAppleCoverURL(u *url.URL) bool {
	if u == nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if host == "" {
		return false
	}
	return hasDomainSuffix(host, "mzstatic.com") ||
		hasDomainSuffix(host, "apple.com") ||
		hasDomainSuffix(host, "cdn-apple.com") ||
		hasDomainSuffix(host, "icloud-content.com") ||
		hasDomainSuffix(host, "aaplimg.com")
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func checkCoverRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= coverMaxRedirects {
		return ampapi.ErrRedirectLimit
	}
	if req == nil || req.URL == nil {
		return fmt.Errorf("%w: empty cover redirect target", ampapi.ErrRedirectDisallowed)
	}
	if isAppleCoverURL(req.URL) {
		return nil
	}
	if len(via) > 0 && via[0].URL != nil && isLoopbackHost(via[0].URL.Hostname()) {
		orig := via[0].URL
		sameHost := strings.EqualFold(req.URL.Host, orig.Host)
		schemeOK := strings.EqualFold(req.URL.Scheme, "https") ||
			(strings.EqualFold(orig.Scheme, "http") && strings.EqualFold(req.URL.Scheme, "http"))
		if sameHost && schemeOK {
			return nil
		}
	}
	return fmt.Errorf("%w: cover redirect to %s://%s blocked", ampapi.ErrRedirectDisallowed, req.URL.Scheme, req.URL.Host)
}

func (s *Source) coverHTTPClient() *http.Client {
	c := &http.Client{
		Timeout:       coverDownloadTime,
		CheckRedirect: checkCoverRedirect,
	}
	if s != nil && s.client != nil && s.client.Transport != nil {
		c.Transport = s.client.Transport
	}
	return c
}

func (s *Source) downloadCover(ctx context.Context, link string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := s.coverHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	raw, err := ampapi.ReadLimited(res.Body, coverDownloadLimit)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, errors.New("empty cover")
	}
	img, _, err := image.Decode(bytes.NewReader(music.StillCover(raw)))
	if err != nil {
		return nil, err
	}
	img = shrinkCover(img, coverMaxDim)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func shrinkCover(img image.Image, maxDim int) image.Image {
	size := img.Bounds().Size()
	if max(size.X, size.Y) <= maxDim {
		return img
	}
	w, h := maxDim, max(1, size.Y*maxDim/size.X)
	if size.Y > size.X {
		w, h = max(1, size.X*maxDim/size.Y), maxDim
	}
	for max(size.X, size.Y) >= 4*max(w, h) {
		half := image.NewRGBA(image.Rect(0, 0, max(size.X/2, 1), max(size.Y/2, 1)))
		draw.ApproxBiLinear.Scale(half, half.Bounds(), img, img.Bounds(), draw.Src, nil)
		img, size = half, half.Bounds().Size()
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

func writeCoverAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".cover-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(tmp, 0o644)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func fileNonEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func (s *Source) afterCoverSaved() {
	s.coverMu.Lock()
	s.coverSaved++
	trim := s.coverSaved%coverTrimEvery == 0
	s.coverMu.Unlock()
	if trim {
		s.spawn(s.trimKeptCovers)
	}
}

func (s *Source) trimKeptCovers() {
	if s.dataDir == "" {
		return
	}
	entries, err := os.ReadDir(s.dataDir)
	if err != nil {
		return
	}
	type coverFile struct {
		path string
		mod  time.Time
	}
	var files []coverFile
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "cover-") || !strings.HasSuffix(name, ".jpg") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, coverFile{path: filepath.Join(s.dataDir, name), mod: info.ModTime()})
	}
	if len(files) <= coversKept {
		return
	}
	slices.SortFunc(files, func(a, b coverFile) int { return a.mod.Compare(b.mod) })
	for _, old := range files[:len(files)-coversKept] {
		_ = os.Remove(old.path)
	}
}

// ownCover is the cover of the listener's own playlist that Apple names by
// its catalog ID, id, as their library has it. Home's Recently Played lists
// a playlist the listener shared that way, with no artwork: the cover they
// chose is only on the library's copy, which names id as its globalId.
func (s *Source) ownCover(id string) string {
	if !strings.HasPrefix(id, "pl.u-") || !s.signedIn() {
		return ""
	}
	// The playlists as the sidebar last had them do; asking Apple again
	// for every page that shows one would cost a request each time.
	s.keptMu.Lock()
	e, _ := s.entries.get("playlists")
	s.keptMu.Unlock()
	lists, ok := []*resource(nil), false
	if e != nil && !e.at.IsZero() {
		lists, ok = e.value.([]*resource)
	}
	if !ok {
		var err error
		if lists, err = s.libraryPlaylists(false); err != nil {
			return ""
		}
	}
	for _, l := range lists {
		if l == nil {
			continue
		}
		if a := l.Attrs(); a.PlayParams != nil && string(a.PlayParams.GlobalID) == id {
			return s.keptArt(a.Artwork)
		}
	}
	return ""
}

// coverName is the blobstore object's own name, which stays as long as the
// picture does; the signature around it changes every day.
func coverName(u string) string {
	name, _ := amhelper.BlobstoreCoverName(u)
	return name
}

func (s *Source) coverPath(name string) string {
	return filepath.Join(s.dataDir, "cover-"+name+".jpg")
}

func fileURL(path string) string {
	path = strings.ReplaceAll(path, `\`, "/")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// keepCovers drains background private-cover prefetches without touching
// amhelper or wrapperhost.
func (s *Source) keepCovers() {
	defer func() {
		var notify func()
		s.coverMu.Lock()
		s.coverFetching--
		if s.coverFetching == 0 && len(s.coverQueue) == 0 && s.coverDirty {
			s.coverDirty = false
			if s.coverNotifyTimer != nil {
				s.coverNotifyTimer.Stop()
				s.coverNotifyTimer = nil
			}
			notify = s.onCoversReady
		}
		s.coverMu.Unlock()
		if notify != nil && s.ctx != nil && s.ctx.Err() == nil {
			notify()
		}
	}()
	for {
		if s.ctx != nil && s.ctx.Err() != nil {
			return
		}
		s.coverMu.Lock()
		if len(s.coverQueue) == 0 {
			s.coverMu.Unlock()
			return
		}
		next := s.coverQueue[0]
		s.coverQueue = s.coverQueue[1:]
		s.coverMu.Unlock()
		if s.dataDir != "" && fileNonEmpty(s.coverPath(next.name)) {
			continue
		}
		_, _ = s.fetchAndKeepCover(s.ctx, next.name, next.url)
	}
}

func (s *Source) scheduleCoversReady() {
	if s.onCoversReady == nil || s.ctx == nil || s.ctx.Err() != nil {
		return
	}
	s.coverMu.Lock()
	s.coverDirty = true
	if s.coverNotifyTimer == nil {
		s.coverNotifyTimer = time.AfterFunc(coverNotifyDebounce, func() {
			s.coverMu.Lock()
			s.coverNotifyTimer = nil
			dirty := s.coverDirty
			s.coverDirty = false
			notify := s.onCoversReady
			s.coverMu.Unlock()
			if dirty && notify != nil && s.ctx != nil && s.ctx.Err() == nil {
				notify()
			}
		})
	}
	s.coverMu.Unlock()
}
