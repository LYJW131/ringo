package applemusic

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mp4ff "github.com/Eyevinn/mp4ff/mp4"
	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/amhelper"
	"github.com/SyngUp/amcore-hiro-go/ampapi"
	"github.com/SyngUp/amcore-hiro-go/fairplay"
	"github.com/SyngUp/amcore-hiro-go/hls"
	amplayback "github.com/SyngUp/amcore-hiro-go/playback"

	"ringo/internal/music"
	"ringo/internal/player"
)

// e2eLoop serializes player.Player callbacks on a single goroutine, matching
// the desktop app's main UI thread without races under -race.
type e2eLoop struct {
	ch   chan func()
	done chan struct{}
	once sync.Once
	wg   sync.WaitGroup
}

func newE2ELoop(t *testing.T) *e2eLoop {
	t.Helper()
	l := &e2eLoop{
		ch:   make(chan func(), 256),
		done: make(chan struct{}),
	}
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		for {
			select {
			case fn := <-l.ch:
				fn()
			case <-l.done:
				return
			}
		}
	}()
	t.Cleanup(l.close)
	return l
}

func (l *e2eLoop) post(fn func()) {
	select {
	case l.ch <- fn:
	case <-l.done:
	}
}

func (l *e2eLoop) do(fn func()) {
	done := make(chan struct{})
	select {
	case l.ch <- func() {
		defer close(done)
		fn()
	}:
		select {
		case <-done:
		case <-l.done:
		}
	case <-l.done:
	}
}

func (l *e2eLoop) close() {
	l.once.Do(func() {
		close(l.done)
		l.wg.Wait()
	})
}

func encryptCBCSBlocks(t *testing.T, keyBytes, ivBytes, plain []byte) []byte {
	t.Helper()
	blk, err := aes.NewCipher(keyBytes)
	if err != nil {
		t.Fatal(err)
	}
	ct := bytes.Clone(plain)
	aligned := len(ct) &^ (aes.BlockSize - 1)
	if aligned > 0 {
		cipher.NewCBCEncrypter(blk, ivBytes).CryptBlocks(ct[:aligned], ct[:aligned])
	}
	return ct
}

func makeLoudnessPayload(lkfsCode byte, truePeak uint16) []byte {
	peaks := uint32(truePeak & 0xfff)
	return []byte{
		1, 0, 0, 0, 1,
		0, 0, 0,
		byte(peaks >> 16), byte(peaks >> 8), byte(peaks),
		0x23, 1, 1, lkfsCode, 0x23,
	}
}

func encodeMP4Box(typ string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], typ)
	copy(out[8:], payload)
	return out
}

func injectLudtIntoInit(t *testing.T, initBytes []byte) []byte {
	t.Helper()
	ludt := encodeMP4Box("ludt", append(
		encodeMP4Box("tlou", makeLoudnessPayload(167, 782)),
		encodeMP4Box("alou", makeLoudnessPayload(176, 727))...,
	))
	udta := encodeMP4Box("udta", ludt)
	ftypSize := int(binary.BigEndian.Uint32(initBytes[0:4]))
	moovBody := initBytes[ftypSize+8:]
	var newMoov []byte
	injected := false
	for pos := 0; pos < len(moovBody); {
		sz := int(binary.BigEndian.Uint32(moovBody[pos : pos+4]))
		typ := string(moovBody[pos+4 : pos+8])
		box := moovBody[pos : pos+sz]
		if typ == "trak" && !injected {
			injected = true
			trakBody := append(bytes.Clone(box[8:]), udta...)
			newMoov = append(newMoov, encodeMP4Box("trak", trakBody)...)
		} else {
			newMoov = append(newMoov, box...)
		}
		pos += sz
	}
	return append(bytes.Clone(initBytes[:ftypSize]), encodeMP4Box("moov", newMoov)...)
}

// buildRingoTwoKeyALAC turns the checked-in ALAC fixture into a two-fragment
// FairPlay cbcs fMP4 where moof #0 uses prefKey (PrefetchKey) and moof #1 uses
// trackKey (per-song key).
func buildRingoTwoKeyALAC(t *testing.T) (mp4Bytes []byte, headLen, seg1Len int, prefKey, trackKey *fairplay.Key) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "player", "testdata", "seek.m4a"))
	if err != nil {
		t.Fatalf("read seek.m4a: %v", err)
	}
	decoded, err := mp4ff.DecodeFile(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode seek.m4a: %v", err)
	}
	srcTrak := decoded.Moov.Traks[0]
	alacBox := srcTrak.Mdia.Minf.Stbl.Stsd.Alac
	if alacBox == nil {
		t.Fatal("seek.m4a missing alac sample entry")
	}
	stbl := srcTrak.Mdia.Minf.Stbl
	nrSamples := stbl.Stsz.SampleNumber
	var samples [][]byte
	var durations []uint32
	for i := uint32(1); i <= nrSamples; i++ {
		chunkNr, firstInChunk, err := stbl.Stsc.ChunkNrFromSampleNr(int(i))
		if err != nil {
			t.Fatal(err)
		}
		off, err := stbl.Stco.GetOffset(chunkNr)
		if err != nil {
			t.Fatal(err)
		}
		for s := firstInChunk; s < int(i); s++ {
			off += uint64(stbl.Stsz.GetSampleSize(s))
		}
		sz := stbl.Stsz.GetSampleSize(int(i))
		samples = append(samples, bytes.Clone(raw[off:off+uint64(sz)]))
		_, dur, err := stbl.Stts.GetDecodeTime(i)
		if err != nil {
			t.Fatal(err)
		}
		durations = append(durations, dur)
	}
	if len(samples) < 16 {
		t.Fatalf("expected >=16 ALAC frames in seek.m4a, got %d", len(samples))
	}

	prefKeyBytes := bytes.Repeat([]byte{0x12}, 16)
	prefIVBytes := bytes.Repeat([]byte{0x34}, 16)
	trackKeyBytes := bytes.Repeat([]byte{0x56}, 16)
	trackIVBytes := bytes.Repeat([]byte{0x78}, 16)
	prefKey, err = fairplay.NewKey(prefKeyBytes, prefIVBytes)
	if err != nil {
		t.Fatal(err)
	}
	trackKey, err = fairplay.NewKey(trackKeyBytes, trackIVBytes)
	if err != nil {
		t.Fatal(err)
	}

	makeEnca := func() *mp4ff.AudioSampleEntryBox {
		entry := mp4ff.NewAudioSampleEntryBox("enca")
		entry.SampleRate = alacBox.SampleRate
		entry.ChannelCount = alacBox.ChannelCount
		entry.SampleSize = alacBox.SampleSize
		if alacBox.Alac != nil {
			cp := *alacBox.Alac
			entry.AddChild(&cp)
		}
		sinf := &mp4ff.SinfBox{}
		sinf.AddChild(&mp4ff.FrmaBox{DataFormat: "alac"})
		sinf.AddChild(&mp4ff.SchmBox{SchemeType: "cbcs", SchemeVersion: 0x00010000})
		schi := &mp4ff.SchiBox{}
		schi.AddChild(&mp4ff.TencBox{
			Version:               1,
			DefaultCryptByteBlock: 1,
			DefaultIsProtected:    1,
			DefaultKID:            make(mp4ff.UUID, 16),
			DefaultConstantIV:     make([]byte, 16),
		})
		sinf.AddChild(schi)
		entry.AddChild(sinf)
		return entry
	}

	init := mp4ff.CreateEmptyInit()
	trak := init.AddEmptyTrack(srcTrak.Mdia.Mdhd.Timescale, "audio", "und")
	trak.Mdia.Minf.Stbl.Stsd.AddChild(makeEnca())
	trak.Mdia.Minf.Stbl.Stsd.AddChild(makeEnca())

	var initBuf bytes.Buffer
	if err := init.Encode(&initBuf); err != nil {
		t.Fatal(err)
	}
	head := injectLudtIntoInit(t, initBuf.Bytes())

	// Split after 12 samples (~1.11s at 44100/4096) so OutputRefragment flushes
	// a full playable 1s chunk from moof #0 before moof #1 is read.
	split := 12
	var out bytes.Buffer
	out.Write(head)

	var dt uint64
	encodeFrag := func(seq, sdIndex uint32, from, to int, kBytes, ivBytes []byte) int {
		before := out.Len()
		frag, err := mp4ff.CreateFragment(seq, trak.Tkhd.TrackID)
		if err != nil {
			t.Fatal(err)
		}
		frag.Moof.Traf.Tfhd.Flags |= mp4ff.TfhdSampleDescriptionIndexPresentFlag
		frag.Moof.Traf.Tfhd.SampleDescriptionIndex = sdIndex
		for i := from; i < to; i++ {
			ct := encryptCBCSBlocks(t, kBytes, ivBytes, samples[i])
			frag.AddFullSample(mp4ff.FullSample{
				Sample:     mp4ff.NewSample(mp4ff.SyncSampleFlags, durations[i], uint32(len(ct)), 0),
				DecodeTime: dt,
				Data:       ct,
			})
			dt += uint64(durations[i])
		}
		if err := frag.Encode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Len() - before
	}

	seg1Len = encodeFrag(1, 1, 0, split, prefKeyBytes, prefIVBytes)
	encodeFrag(2, 2, split, len(samples), trackKeyBytes, trackIVBytes)
	return out.Bytes(), len(head), seg1Len, prefKey, trackKey
}

type ringoFakeEngine struct {
	m3u8URL  string
	prefKey  *fairplay.Key
	trackKey *fairplay.Key

	m3u8Hits atomic.Int32
	keyHits  atomic.Int32

	mu       sync.Mutex
	keyHooks map[string]func(ctx context.Context, adamID, uri string) (*fairplay.Key, error)
}

func (e *ringoFakeEngine) Ready() bool       { return true }
func (e *ringoFakeEngine) Regions() []string { return []string{"us"} }
func (e *ringoFakeEngine) Accounts() []amcore.AccountInfo {
	return []amcore.AccountInfo{{ID: "acct-1", Region: "us", Ready: true}}
}
func (e *ringoFakeEngine) MediaUserToken(context.Context, string, bool) (amcore.Token, error) {
	return amcore.Token{MusicToken: "mut-e2e", Region: "us", AccountID: "acct-1", NextRefreshAt: time.Now().Add(time.Hour)}, nil
}
func (e *ringoFakeEngine) M3U8(context.Context, string) (string, error) {
	e.m3u8Hits.Add(1)
	return e.m3u8URL, nil
}
func (e *ringoFakeEngine) Key(ctx context.Context, adamID, uri string) (*fairplay.Key, error) {
	e.keyHits.Add(1)
	e.mu.Lock()
	hook := e.keyHooks[adamID]
	e.mu.Unlock()
	if hook != nil {
		return hook(ctx, adamID, uri)
	}
	if uri == hls.PrefetchKey {
		return e.prefKey, nil
	}
	return e.trackKey, nil
}
func (e *ringoFakeEngine) InvalidateKey(string) {}

func (e *ringoFakeEngine) setKeyHook(adamID string, fn func(context.Context, string, string) (*fairplay.Key, error)) {
	e.mu.Lock()
	if e.keyHooks == nil {
		e.keyHooks = map[string]func(context.Context, string, string) (*fairplay.Key, error){}
	}
	if fn == nil {
		delete(e.keyHooks, adamID)
	} else {
		e.keyHooks[adamID] = fn
	}
	e.mu.Unlock()
}

type ringoE2EStack struct {
	cdn          *httptest.Server
	amp          *httptest.Server
	eng          *ringoFakeEngine
	songCache    *player.Cache
	songHits     atomic.Int32
	metaSongHits atomic.Int32
	prepareHits  atomic.Int32
	songSawAhead atomic.Bool

	mu          sync.Mutex
	onAheadPrep func(*http.Request) error
}

func (st *ringoE2EStack) setAheadPrepHook(fn func(*http.Request) error) {
	st.mu.Lock()
	st.onAheadPrep = fn
	st.mu.Unlock()
}

type ringoCountingHost struct {
	inner *amhelper.Server
	st    *ringoE2EStack
}

func (h *ringoCountingHost) Base() string { return h.inner.Base() }
func (h *ringoCountingHost) Close() error { return h.inner.Close() }
func (h *ringoCountingHost) WrapTransport(base http.RoundTripper) http.RoundTripper {
	wrapped := h.inner.WrapTransport(base)
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL != nil && r.URL.Hostname() == amhelper.InProcessHost {
			switch {
			case strings.Contains(r.URL.Path, "/prepare/"):
				h.st.prepareHits.Add(1)
				if r.URL.Query().Get("ahead") == "1" {
					h.st.mu.Lock()
					hook := h.st.onAheadPrep
					h.st.mu.Unlock()
					if hook != nil {
						if err := hook(r); err != nil {
							return nil, err
						}
					}
				}
			case strings.Contains(r.URL.Path, "/song/"):
				if r.URL.Query().Get("ahead") == "1" {
					h.st.songSawAhead.Store(true)
				}
			}
		}
		return wrapped.RoundTrip(r)
	})
}

func newRingoE2EStack(t *testing.T) *ringoE2EStack {
	t.Helper()
	mp4Data, headLen, seg1Len, prefKey, trackKey := buildRingoTwoKeyALAC(t)
	seg2Off := headLen + seg1Len
	seg2Len := len(mp4Data) - seg2Off

	master48 := `#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio-alac-stereo-48000-24",NAME="ALAC48",SAMPLE-RATE=48000,BIT-DEPTH=24
#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=1500000,BANDWIDTH=1600000,AUDIO="audio-alac-stereo-48000-24"
alac48.m3u8
`
	mediaPlaylist := fmt.Sprintf(`#EXTM3U
#EXT-X-TARGETDURATION:15
#EXT-X-KEY:METHOD=SAMPLE-AES,URI="%s",KEYFORMAT="com.apple.streamingkeydelivery"
#EXT-X-MAP:URI="song.mp4",BYTERANGE="%d@0"
#EXTINF:1.11,
#EXT-X-BYTERANGE:%d@%d
song.mp4
#EXT-X-KEY:METHOD=SAMPLE-AES,URI="skd://itunes.apple.com/cat48/c23",KEYFORMAT="com.apple.streamingkeydelivery"
#EXTINF:0.89,
#EXT-X-BYTERANGE:%d@%d
song.mp4
#EXT-X-ENDLIST
`, hls.PrefetchKey, headLen, seg1Len, headLen, seg2Len, seg2Off)

	st := &ringoE2EStack{
		songCache: player.NewCache(t.TempDir(), 32<<20),
	}
	st.eng = &ringoFakeEngine{
		m3u8URL:  "https://aod-ssl.itunes.apple.com/cat48/master.m3u8",
		prefKey:  prefKey,
		trackKey: trackKey,
	}

	st.cdn = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cat48/master.m3u8":
			_, _ = w.Write([]byte(master48))
		case "/cat48/alac48.m3u8":
			_, _ = w.Write([]byte(mediaPlaylist))
		case "/cat48/song.mp4":
			if r.Header.Get("Range") == "" || r.Header.Get("Range") != fmt.Sprintf("bytes=0-%d", (256<<10)-1) {
				st.songHits.Add(1)
			}
			http.ServeContent(w, r, "song.mp4", time.Time{}, bytes.NewReader(mp4Data))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(st.cdn.Close)

	songJSON := func(id string) string {
		return fmt.Sprintf(
			`{"id":%q,"type":"songs","attributes":{"name":"Song %s","artistName":"Artist","albumName":"Album","durationInMillis":2000,"playParams":{"id":%q,"kind":"song"},"audioTraits":["lossless"],"extendedAssetUrls":{"enhancedHls":"https://aod-ssl.itunes.apple.com/cat48/master.m3u8"}}}`,
			id, id, id,
		)
	}
	trackListJSON := func(ids ...string) string {
		parts := make([]string, len(ids))
		for i, id := range ids {
			parts[i] = songJSON(id)
		}
		return strings.Join(parts, ",")
	}

	st.amp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/catalog/us/albums/9000":
			if r.URL.Query().Get("relate") != "" {
				_, _ = w.Write([]byte(`{"data":[{"id":"9000","type":"albums"}]}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"id":"9000","type":"albums","attributes":{"name":"E2E Album"},"relationships":{"tracks":{"data":[%s]}}}]}`,
				trackListJSON("9001", "9002", "9003", "9004", "9005"))
		case r.URL.Path == "/v1/catalog/us/albums/9100":
			if r.URL.Query().Get("relate") != "" {
				_, _ = w.Write([]byte(`{"data":[{"id":"9100","type":"albums"}]}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"id":"9100","type":"albums","attributes":{"name":"Warm Album"},"relationships":{"tracks":{"data":[%s]}}}]}`,
				trackListJSON("9101", "9102", "9103"))
		case r.URL.Path == "/v1/catalog/us/playlists/pl.9200":
			if r.URL.Query().Get("relate") != "" {
				_, _ = w.Write([]byte(`{"data":[{"id":"pl.9200","type":"playlists"}]}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"id":"pl.9200","type":"playlists","attributes":{"name":"E2E Playlist"},"relationships":{"tracks":{"data":[%s]}}}]}`,
				trackListJSON("9201", "9202", "9203", "9204", "9205"))
		case r.URL.Path == "/v1/me/stations/next-tracks/ra.9300":
			_, _ = fmt.Fprintf(w, `{"data":[%s]}`, trackListJSON("9301", "9302"))
		case strings.HasPrefix(r.URL.Path, "/v1/me/ratings"):
			_, _ = w.Write([]byte(`{"data":[]}`))
		case strings.HasSuffix(r.URL.Path, "/syllable-lyrics") || strings.HasSuffix(r.URL.Path, "/lyrics"):
			http.NotFound(w, r)
		case strings.HasPrefix(r.URL.Path, "/v1/catalog/us/songs"):
			st.metaSongHits.Add(1)
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(st.amp.Close)
	return st
}

func (st *ringoE2EStack) openSource(t *testing.T, dataDir string) *Source {
	t.Helper()
	s := New(Options{DataDir: dataDir})
	s.amp = st.amp.URL
	s.allowInsecureHTTP = true
	s.gate = ampapi.NewRequestGate(8, 100000, 100000)

	ampHost := st.amp.Listener.Addr().String()
	cdnHost := st.cdn.Listener.Addr().String()
	offlineBase := roundTripper(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case ampHost:
			return st.amp.Client().Transport.RoundTrip(r)
		case cdnHost:
			return st.cdn.Client().Transport.RoundTrip(r)
		}
		if r.Method == http.MethodHead {
			return answer(http.StatusOK, nil), nil
		}
		return nil, fmt.Errorf("unexpected outbound request in offline E2E test: %s %s", r.Method, r.URL)
	})
	s.client.Transport = s.newHelperTransport(offlineBase)
	s.startHelper = func(cfg amhelper.Config) (helperServer, error) {
		cfg.Engine = st.eng
		cfg.Apple = st.cdn.URL
		srv, err := amhelper.StartInProcess(cfg)
		if err != nil {
			return nil, err
		}
		return &ringoCountingHost{inner: srv, st: st}, nil
	}

	s.storage.set(devTokenKey, devJWT(time.Now().AddDate(1, 0, 0)))
	s.migrate()
	s.storage.set(accountsKey, []accountEntry{{ID: "native", Method: SignInMethodBuiltin, AppleID: "alice@example.com"}})
	s.storage.set(currentKey, accountPrefix+"native")
	s.storage.set(userTokenKey, "token")
	s.storage.set(storefrontKey, "us")
	s.storage.set(qualityKey, "hires")
	s.settings.set("listeningHistory", "off")
	t.Cleanup(s.Close)
	return s
}

func (st *ringoE2EStack) openPlayer(t *testing.T, loop *e2eLoop, s *Source) *player.Player {
	t.Helper()
	p := player.New(loop.post)
	p.Quiet = loop.post
	p.Source = s
	p.SetHTTPClient(s.StreamHTTPClient())
	p.Quality = func() string { return "hires" }
	p.Cache = st.songCache
	loop.do(func() { p.SetVolume(0) })
	t.Cleanup(func() { loop.do(p.Close) })
	return p
}

func waitPlayerStarts(t *testing.T, loop *e2eLoop, p *player.Player, requireUnstarved bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		var playing, ready, loading bool
		var pos time.Duration
		var errText string
		loop.do(func() {
			playing = p.Playing()
			ready = p.Ready()
			loading = p.Loading()
			pos = p.Position()
			errText = p.Err()
		})
		if errText != "" {
			t.Fatalf("player reported error while starting: %s", errText)
		}
		if playing && ready && (!requireUnstarved || !loading) && pos >= 50*time.Millisecond {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	var playing, ready, loading bool
	var pos time.Duration
	var errText string
	loop.do(func() {
		playing, ready, loading, pos, errText = p.Playing(), p.Ready(), p.Loading(), p.Position(), p.Err()
	})
	t.Fatalf("player did not advance past buffering: playing=%v ready=%v loading=%v pos=%v err=%q", playing, ready, loading, pos, errText)
}

// Playing an uncached track from a browsed album forwards enhancedHls into
// playback, plays moof #0 before TrackKey unblocks, and commits lossless audio
// so a fresh Source+Player replays under Hi-Res with zero network or prepare hits.
func TestE2ERingoAlbumColdStartPrefetchKeyAndHiResCacheReplay(t *testing.T) {
	st := newRingoE2EStack(t)
	loop := newE2ELoop(t)
	dataDir := t.TempDir()
	s := st.openSource(t, dataDir)
	p := st.openPlayer(t, loop, s)

	page, err := s.Album("9000")
	if err != nil || len(page.Tracks) != 5 {
		t.Fatalf("Album(9000) = (%d tracks, %v)", len(page.Tracks), err)
	}

	// Track 9005 (index 4) sits past firstFew so s.pump() leaves it uncached.
	releaseTrackKey := make(chan struct{})
	st.eng.setKeyHook("9005", func(ctx context.Context, _ string, uri string) (*fairplay.Key, error) {
		if uri == hls.PrefetchKey {
			return st.eng.prefKey, nil
		}
		select {
		case <-releaseTrackKey:
			return st.eng.trackKey, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})

	loop.do(func() { p.PlayQueue(page.Tracks, 4, music.Origin{}) })
	waitPlayerStarts(t, loop, p, false)

	if st.eng.m3u8Hits.Load() != 0 {
		t.Fatalf("enhancedHls fast path called M3U8 %d times", st.eng.m3u8Hits.Load())
	}
	if st.metaSongHits.Load() != 0 {
		t.Fatalf("cold album play fetched catalog song metadata %d times", st.metaSongHits.Load())
	}

	// Unblock TrackKey and wait for the full download to commit as Hi-Res cache hit.
	close(releaseTrackKey)
	scopedID := amplayback.ScopedID(s.PlaybackCacheScope("hires"), "9005")
	deadline := time.Now().Add(5 * time.Second)
	for !st.songCache.Has(scopedID, "hires") && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if !st.songCache.Has(scopedID, "hires") {
		t.Fatal("track 9005 did not commit to disk cache as Hi-Res hit after TrackKey unblocked")
	}

	// Simulate app restart with a fresh Source and Player against the same cache.
	loop.do(p.Close)
	s.Close()

	s2 := st.openSource(t, t.TempDir())
	p2 := st.openPlayer(t, loop, s2)
	prepBefore := st.prepareHits.Load()
	m3u8Before := st.eng.m3u8Hits.Load()
	keyBefore := st.eng.keyHits.Load()
	songBefore := st.songHits.Load()

	loop.do(func() { p2.PlayQueue([]music.Track{page.Tracks[4]}, 0, music.Origin{}) })
	waitPlayerStarts(t, loop, p2, true)

	if st.prepareHits.Load() != prepBefore || st.eng.m3u8Hits.Load() != m3u8Before ||
		st.eng.keyHits.Load() != keyBefore || st.songHits.Load() != songBefore {
		t.Fatalf("fresh-session Hi-Res replay missed disk cache: prepare +%d, m3u8 +%d, keys +%d, media +%d",
			st.prepareHits.Load()-prepBefore, st.eng.m3u8Hits.Load()-m3u8Before,
			st.eng.keyHits.Load()-keyBefore, st.songHits.Load()-songBefore)
	}
}

// Foreground playback via Player.PlayQueue cancels and supersedes a blocked
// Source.pump() speculative warm of the same track without leaking ahead=1 onto /song.
func TestE2ERingoForegroundSupersedesBlockedPumpWarm(t *testing.T) {
	st := newRingoE2EStack(t)
	loop := newE2ELoop(t)
	s := st.openSource(t, t.TempDir())
	p := st.openPlayer(t, loop, s)

	aheadEntered := make(chan struct{})
	aheadCanceled := make(chan struct{})
	var enteredOnce, canceledOnce sync.Once
	st.setAheadPrepHook(func(r *http.Request) error {
		if !strings.HasSuffix(r.URL.Path, "/prepare/9101") {
			return nil
		}
		enteredOnce.Do(func() { close(aheadEntered) })
		<-r.Context().Done()
		canceledOnce.Do(func() { close(aheadCanceled) })
		return r.Context().Err()
	})
	defer st.setAheadPrepHook(nil)

	page, err := s.Album("9100")
	if err != nil || len(page.Tracks) != 3 {
		t.Fatalf("Album(9100) = (%d tracks, %v)", len(page.Tracks), err)
	}
	select {
	case <-aheadEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("Source.pump() never issued /prepare/9101?ahead=1")
	}

	loop.do(func() { p.PlayQueue(page.Tracks, 0, music.Origin{}) })
	waitPlayerStarts(t, loop, p, true)

	select {
	case <-aheadCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked Source.pump() warm was not canceled when foreground PlayQueue superseded it")
	}
	if st.songSawAhead.Load() {
		t.Fatal("foreground /song request leaked ahead=1")
	}
}

// Playlist and station tracks also forward enhancedHls through Source into
// playback without calling M3U8 or refetching catalog song metadata.
func TestE2ERingoPlaylistAndStationForwardEnhancedHLS(t *testing.T) {
	st := newRingoE2EStack(t)
	loop := newE2ELoop(t)
	s := st.openSource(t, t.TempDir())
	p := st.openPlayer(t, loop, s)

	pl, err := s.Playlist("pl.9200")
	if err != nil || len(pl.Tracks) != 5 {
		t.Fatalf("Playlist(pl.9200) = (%d tracks, %v)", len(pl.Tracks), err)
	}
	loop.do(func() { p.PlayQueue(pl.Tracks, 4, music.Origin{}) })
	waitPlayerStarts(t, loop, p, true)

	stationTracks, err := s.StationNext("ra.9300")
	if err != nil || len(stationTracks) != 2 {
		t.Fatalf("StationNext(ra.9300) = (%d tracks, %v)", len(stationTracks), err)
	}
	loop.do(func() { p.PlayQueue(stationTracks, 0, music.Origin{}) })
	waitPlayerStarts(t, loop, p, true)

	if st.eng.m3u8Hits.Load() != 0 {
		t.Fatalf("playlist/station playback unexpectedly called M3U8 %d times", st.eng.m3u8Hits.Load())
	}
	if st.metaSongHits.Load() != 0 {
		t.Fatalf("playlist/station playback unexpectedly fetched song metadata %d times", st.metaSongHits.Load())
	}
}
