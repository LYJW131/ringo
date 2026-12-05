package video

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Cache keeps fetched animated-cover MP4s on disk under a byte-size limit with
// LRU eviction tracked by modification time. Every completed write trims the
// directory immediately so disk usage stays bounded without waiting for restart.
type Cache struct {
	dir   string
	limit int64
	mu    sync.Mutex
}

// NewCache returns a disk cache in dir bounded to limit bytes (limit <= 0
// disables size-based eviction).
func NewCache(dir string, limit int64) *Cache {
	return &Cache{dir: dir, limit: limit}
}

// Path returns the deterministic cache file path for key.
func (c *Cache) Path(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:16])+".mp4")
}

// GetPath returns the on-disk path of a cached MP4 for key if present and
// non-empty, refreshing its LRU timestamp.
func (c *Cache) GetPath(key string) (string, bool) {
	if c == nil || c.dir == "" {
		return "", false
	}
	p := c.Path(key)
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", false
	}
	now := time.Now()
	_ = os.Chtimes(p, now, now)
	return p, true
}

// Put atomically writes b for key, trims the cache immediately, and returns
// the cached file path.
func (c *Cache) Put(key string, b []byte) (string, error) {
	return c.PutStream(key, func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	})
}

// PutStream streams into a temporary file, atomically publishes it under key,
// trims the cache immediately, and returns the resulting file path.
func (c *Cache) PutStream(key string, write func(w io.Writer) error) (string, error) {
	if c == nil || c.dir == "" {
		return "", nil
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(c.dir, ".tmp-*.part")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := write(f); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return "", err
	}
	dst := c.Path(key)
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	cleanup = false
	c.Trim()
	return dst, nil
}

// Trim evicts the least-recently-used .mp4 entries until the cache is within
// its byte limit, and sweeps stale temporary .part files older than 10 minutes.
func (c *Cache) Trim() {
	if c == nil || c.dir == "" || c.limit <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		size int64
		used time.Time
	}
	var files []file
	var total int64
	staleCutoff := time.Now().Add(-10 * time.Minute)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name := e.Name()
		full := filepath.Join(c.dir, name)
		if strings.HasSuffix(name, ".part") {
			if info.ModTime().Before(staleCutoff) {
				_ = os.Remove(full)
			}
			continue
		}
		files = append(files, file{full, info.Size(), info.ModTime()})
		total += info.Size()
	}
	if total <= c.limit {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].used.Before(files[j].used) })
	for _, f := range files {
		if total <= c.limit {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}
