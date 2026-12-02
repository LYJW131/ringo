package music

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Agent is who the app says it is when fetching what it plays and shows.
const Agent = "Ringo/1.0"

// PrivateCoverScheme is the stable URL scheme for private covers kept locally
// by a source (such as Apple's presigned blobstore links, whose signatures
// expire daily).
const PrivateCoverScheme = "ringo-cover://"

// fetchClient gets covers: they're small, and a slow one shouldn't hold a
// slot for long. A tuned transport keeps enough idle connections per CDN host
// so parallel page covers don't churn TLS handshakes.
var fetchClient = newFetchClient()

func newFetchClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 64
	tr.MaxIdleConnsPerHost = 16
	tr.MaxConnsPerHost = 24
	tr.IdleConnTimeout = 90 * time.Second
	return &http.Client{
		Transport: tr,
		Timeout:   30 * time.Second,
	}
}

// maxFetch is the most a cover may take.
const maxFetch = 64 << 20

const (
	coverRetryWait  = 300 * time.Millisecond
	coverDiskLimit  = 100 << 20
	coverDiskTarget = 75 << 20
	coverTrimEvery  = 64
)

// ImageHeaders, when set, answers the headers to fetch the picture at u with,
// such as the cookie of a source that keeps its covers behind its session.
// It may answer nil.
var ImageHeaders func(u *url.URL) map[string]string

// CoverResolver, when set, resolves source-managed covers (such as
// ringo-cover:// private covers or legacy raw blobstore links) before normal
// HTTP fetching. Returning handled=false falls through to standard fetching.
var CoverResolver func(ctx context.Context, u string) (data []byte, handled bool, err error)

// CoverCacheDir, when non-empty, keeps fetched HTTP cover bytes on disk so
// restarts, account switches, and track changes don't hit the CDN again.
var CoverCacheDir string

var (
	coverWrites  atomic.Int64
	coverTrimMu  sync.Mutex
	coverTriming bool
)

// IsSlowCoverURL reports whether u refers to a private/blobstore cover that
// should run on an isolated slow lane rather than blocking fast CDN covers.
func IsSlowCoverURL(u string) bool {
	if strings.HasPrefix(u, PrivateCoverScheme) {
		return true
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".blobstore.apple.com")
}

// SizedImage returns the URL to fetch the picture at u with to show it px
// pixels across: u with its size filled in, where it says it goes with
// {size}, else u itself.
func SizedImage(u string, px int) string {
	if px <= 0 {
		px = placeholderSize
	}
	if !strings.Contains(u, "size") {
		return u
	}
	return sizePlaceholder.ReplaceAllLiteralString(u, strconv.Itoa(px))
}

// placeholderSize is the size a picture whose URL says where its size goes
// is fetched at where nothing asks for one: the most the app shows one at.
const placeholderSize = 600

// sizePlaceholder is where a picture's URL says its size goes, in the URL
// as a source gives it or escaped, as a URL parsed and written again has it.
var sizePlaceholder = regexp.MustCompile(`\{size\}|%7[Bb]size%7[Dd]`)

// Fetch returns what's at url, of the web, a private cover resolver, or a
// file:// (a cover kept on this machine).
func Fetch(u string) ([]byte, error) {
	return FetchContext(context.Background(), u)
}

// FetchContext is Fetch bounded by ctx, with one quick retry on transient
// network or 5xx errors and an optional on-disk cache for CDN covers.
func FetchContext(ctx context.Context, u string) ([]byte, error) {
	if CoverResolver != nil {
		if data, handled, err := CoverResolver(ctx, u); handled {
			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("cover resolve %s: %v", coverLogHost(u), err)
			}
			return data, err
		}
	}
	if path, ok := PathOf(u); ok {
		return os.ReadFile(path)
	}
	cacheable := CoverCacheDir != "" && (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && !IsSlowCoverURL(u)
	if cacheable {
		if data, ok := readCoverDisk(CoverCacheDir, u); ok {
			return data, nil
		}
	}
	var lastErr error
	for attempt := range 2 {
		if attempt > 0 {
			timer := time.NewTimer(coverRetryWait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		data, retryable, err := fetchOnce(ctx, u)
		if err == nil {
			if cacheable && len(data) > 0 {
				writeCoverDisk(CoverCacheDir, u, data)
			}
			return data, nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			break
		}
	}
	if lastErr != nil && !errors.Is(lastErr, context.Canceled) {
		log.Printf("cover fetch %s: %v", coverLogHost(u), lastErr)
	}
	return nil, lastErr
}

func fetchOnce(ctx context.Context, u string) ([]byte, bool, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", Agent)
	var headers map[string]string
	if ImageHeaders != nil {
		headers = ImageHeaders(req.URL)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := HeadersStay(fetchClient, req.URL.Hostname(), headers).Do(req)
	if err != nil {
		return nil, ctx.Err() == nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		retryable := res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500
		return nil, retryable, errors.New(res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFetch))
	if err != nil {
		return nil, ctx.Err() == nil, err
	}
	if len(data) == 0 {
		return nil, true, errors.New("empty cover response")
	}
	return data, false, nil
}

// coverLogHost returns a log-safe label (scheme + host, never query or token)
// for a cover URL.
func coverLogHost(raw string) string {
	if strings.HasPrefix(raw, PrivateCoverScheme) {
		return PrivateCoverScheme + strings.TrimPrefix(raw, PrivateCoverScheme)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "cover"
	}
	return fmt.Sprintf("%s://%s", u.Scheme, u.Host)
}

func coverDiskPath(dir, raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return filepath.Join(dir, hex.EncodeToString(sum[:16])+".img")
}

func readCoverDisk(dir, raw string) ([]byte, bool) {
	path := coverDiskPath(dir, raw)
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return data, true
}

func writeCoverDisk(dir, raw string, data []byte) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".cov-*")
	if err != nil {
		return
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, coverDiskPath(dir, raw)); err != nil {
		_ = os.Remove(tmp)
		return
	}
	if coverWrites.Add(1)%coverTrimEvery == 0 {
		go trimCoverDisk(dir, coverDiskLimit, coverDiskTarget)
	}
}

func trimCoverDisk(dir string, limit, target int64) {
	coverTrimMu.Lock()
	if coverTriming {
		coverTrimMu.Unlock()
		return
	}
	coverTriming = true
	coverTrimMu.Unlock()
	defer func() {
		coverTrimMu.Lock()
		coverTriming = false
		coverTrimMu.Unlock()
	}()

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		size int64
		mod  time.Time
	}
	var files []item
	var total int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".img") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, item{
			path: filepath.Join(dir, e.Name()),
			size: info.Size(),
			mod:  info.ModTime(),
		})
	}
	if total <= limit {
		return
	}
	slices.SortFunc(files, func(a, b item) int { return a.mod.Compare(b.mod) })
	for _, f := range files {
		if total <= target {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

// HeadersStay returns client, or, with headers to send, one like it that
// asks a redirect to a host other than host, or one below it, without them,
// so that what a source asks with, such as its token, reaches no one else.
// It's the rule Go keeps for Cookie and Authorization, for every header.
func HeadersStay(client *http.Client, host string, headers map[string]string) *http.Client {
	if len(headers) == 0 {
		return client
	}
	host = strings.ToLower(host)
	c := *client
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if to := strings.ToLower(next.URL.Hostname()); to != host && !strings.HasSuffix(to, "."+host) {
			for k := range headers {
				next.Header.Del(k)
			}
		}
		return nil
	}
	return &c
}

// PathOf returns the path a file:// URL names, and whether u is one. The
// source writes them for the covers it keeps on this machine.
func PathOf(u string) (string, bool) {
	if !strings.HasPrefix(u, "file:") {
		return "", false
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Path == "" {
		return "", false
	}
	path := parsed.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	return filepath.FromSlash(path), true
}
