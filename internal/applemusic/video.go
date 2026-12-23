package applemusic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	amcore "github.com/SyngUp/amcore-hiro-go"
	"github.com/SyngUp/amcore-hiro-go/ampapi"
	amclassic "github.com/SyngUp/amcore-hiro-go/classic"
	"github.com/SyngUp/amcore-hiro-go/hls"
	"github.com/SyngUp/amcore-hiro-go/hls/fmp4"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

type cachedVideoMaster struct {
	scope, id    string
	expires      time.Time
	playlist     *hls.MasterPlaylist
	keyServerURL string
	keyCertURL   string
}

type videoMasterCache struct {
	mu    sync.Mutex
	entry *cachedVideoMaster
}

func (c *videoMasterCache) clear() {
	c.mu.Lock()
	c.entry = nil
	c.mu.Unlock()
}

func (c *videoMasterCache) get(scope, id string, now time.Time) (*cachedVideoMaster, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entry != nil && c.entry.scope == scope && c.entry.id == id && now.Before(c.entry.expires) {
		return c.entry, true
	}
	return nil, false
}

func (c *videoMasterCache) put(e *cachedVideoMaster) {
	c.mu.Lock()
	c.entry = e
	c.mu.Unlock()
}

func normalizeVideoQuality(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "best", "highest", "auto":
		return "best"
	case "2160p", "2160", "4k":
		return "2160p"
	case "1080p", "1080", "fhd":
		return "1080p"
	case "720p", "720", "hdmv", "hd":
		return "720p"
	case "480p", "480", "sd", "sdmv":
		return "480p"
	default:
		return "best"
	}
}

func classicVideoQualityTier(flavor string) string {
	switch strings.ToLower(strings.TrimSpace(flavor)) {
	case "1080p":
		return "1080p"
	case "hdmv", "720p":
		return "720p"
	case "480p", "sdmv", "sd":
		return "480p"
	default:
		return strings.ToLower(strings.TrimSpace(flavor))
	}
}

func videoRangeTag(v hls.VideoVariant) string {
	switch {
	case v.IsDolbyVision():
		return "DV"
	case v.IsHDR():
		vr := strings.ToUpper(strings.TrimSpace(v.VideoRange))
		if vr == "HLG" {
			return "HLG"
		}
		return "HDR"
	default:
		return "SDR"
	}
}

func mvVideoAudioCodecs(master *hls.MasterPlaylist, v hls.VideoVariant, audioGroup string) (videoCodec, audioCodec string) {
	for tok := range strings.SplitSeq(v.Codecs, ",") {
		tok = strings.TrimSpace(tok)
		c := hls.VideoVariant{Codecs: tok}
		if c.IsAVC() || c.IsHEVC() {
			videoCodec = tok
			break
		}
	}
	for _, cand := range master.Variants {
		if cand.Audio != audioGroup {
			continue
		}
		for tok := range strings.SplitSeq(cand.Codecs, ",") {
			tok = strings.TrimSpace(tok)
			family, _, _ := strings.Cut(tok, ".")
			switch family {
			case "mp4a", "ec-3", "ac-3", "alac", "flac":
				return videoCodec, tok
			}
		}
	}
	return videoCodec, "mp4a.40.2"
}

func (s *Source) videoHTTPClient() *http.Client {
	return &http.Client{
		Transport: s.edge,
		Timeout:   30 * time.Second,
	}
}

func (s *Source) fetchTextURL(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", music.Agent)
	resp, err := s.videoHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("video playlist http %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, hls.DefaultMaxVideoPlaylistBytes+1))
	if err != nil {
		return "", err
	}
	if int64(len(b)) > hls.DefaultMaxVideoPlaylistBytes {
		return "", hls.ErrVideoTooLarge
	}
	return string(b), nil
}

func (s *Source) resolveCatalogVideoID(ctx context.Context, id string) string {
	id = strings.TrimSpace(id)
	if isCatalogID(id) {
		return id
	}
	if cat := s.catalogIDOf(music.ItemVideo, id); isCatalogID(cat) {
		return cat
	}
	if strings.HasPrefix(id, "v.") || strings.HasPrefix(id, "i.") {
		b, err := s.me("/library/music-videos/"+id, params{"include": "catalog"}, reqOpts{})
		if err == nil && len(b.Data) > 0 && b.Data[0] != nil {
			if cid := songID(b.Data[0]); isCatalogID(cid) {
				s.noteLibraryID(music.ItemVideo, cid, id)
				return cid
			}
		}
	}
	return id
}

func (s *Source) boundPlaybackAccount() (*amcore.PlaybackAccount, error) {
	a, ok := s.currentAccount()
	if !ok || a.Method != SignInMethodBuiltin {
		return nil, fail("signIn", i18n.T("Sign in with your Apple ID in the app"))
	}
	m, err := s.nativeEngine()
	if err != nil {
		return nil, err
	}
	sel := firstNonEmptyString(a.Selector, a.AppleID)
	if sel == "" || len(m.Accounts()) == 0 {
		return nil, fail("signIn", i18n.T("Sign in with your Apple ID in the app"))
	}
	bound, err := m.BindPlayback(sel)
	if err != nil {
		return nil, nativeError(err)
	}
	return bound, nil
}

func (s *Source) resolveVideoPreviewURL(ctx context.Context, videoID string) (string, error) {
	var resp struct {
		Data []struct {
			Attributes struct {
				Previews []struct {
					URL string `json:"url"`
				} `json:"previews"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := s.catalogInto("/music-videos/"+videoID, nil, &resp); err != nil {
		return "", err
	}
	for _, d := range resp.Data {
		for _, p := range d.Attributes.Previews {
			if u := strings.TrimSpace(p.URL); u != "" {
				return u, nil
			}
		}
	}
	return "", nil
}

// ResolveVideo resolves a playable Apple Music music video stream using
// built-in FairPlay Enhanced HLS first, falling back to Classic MP4 and
// finally to the catalog preview when no signed-in full stream is available.
func (s *Source) ResolveVideo(ctx context.Context, req music.VideoRequest) (*music.ResolvedVideo, error) {
	defer s.asked(true)()
	videoID := s.resolveCatalogVideoID(ctx, req.ID)
	if !isCatalogID(videoID) {
		return nil, fail("unavailable", i18n.T("Apple Music won't play this music video"))
	}
	quality := normalizeVideoQuality(req.Quality)
	streamID := strings.TrimSpace(req.StreamID)
	wantClassicFlavor, explicitClassic := strings.CutPrefix(streamID, "classic:")
	explicitHLS := strings.HasPrefix(streamID, "hls:")

	bound, boundErr := s.boundPlaybackAccount()
	if boundErr != nil {
		if quality == "best" && !explicitHLS && !explicitClassic {
			if prev, perr := s.resolveVideoPreviewURL(ctx, videoID); perr == nil && prev != "" {
				return &music.ResolvedVideo{
					Protocol:       "preview",
					Quality:        "preview",
					StreamID:       "preview",
					FallbackReason: "account",
					MediaURL:       prev,
					HTTPClient:     s.videoHTTPClient(),
				}, nil
			}
		}
		return nil, boundErr
	}

	var enhancedOpts []music.VideoStreamOption
	if !explicitClassic && req.Enhanced {
		res, opts, err := s.resolveEnhancedVideo(ctx, bound, videoID, quality, streamID, req.AudioGroup, req.Refresh)
		enhancedOpts = opts
		if err == nil {
			return res, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if explicitHLS || quality == "2160p" {
			return nil, nativeError(err)
		}
	}

	res, err := s.resolveClassicVideo(ctx, bound, videoID, quality, wantClassicFlavor)
	if err == nil {
		if len(enhancedOpts) > 0 {
			res.Streams = append(append([]music.VideoStreamOption(nil), enhancedOpts...), res.Streams...)
		}
		return res, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if quality == "best" && !explicitClassic && !explicitHLS {
		if prev, perr := s.resolveVideoPreviewURL(ctx, videoID); perr == nil && prev != "" {
			return &music.ResolvedVideo{
				Protocol:       "preview",
				Quality:        "preview",
				StreamID:       "preview",
				FallbackReason: "unavailable",
				MediaURL:       prev,
				HTTPClient:     s.videoHTTPClient(),
			}, nil
		}
	}
	return nil, nativeError(err)
}

func (s *Source) loadVideoMaster(ctx context.Context, bound *amcore.PlaybackAccount, videoID string, refresh bool) (*cachedVideoMaster, error) {
	scope := s.PlaybackOwner()
	now := s.clk.Now()
	if !refresh {
		if cached, ok := s.videoCache.get(scope, videoID, now); ok {
			return cached, nil
		}
	} else {
		bound.InvalidateWebPlaybackMusicVideo(ctx, videoID)
	}
	vid, err := bound.WebPlaybackMusicVideo(ctx, videoID)
	if err != nil {
		return nil, err
	}
	body, err := s.fetchTextURL(ctx, vid.HLSPlaylistURL)
	if err != nil {
		return nil, err
	}
	pl, err := hls.ParseMasterPlaylist(body, vid.HLSPlaylistURL)
	if err != nil {
		return nil, err
	}
	entry := &cachedVideoMaster{
		scope:        scope,
		id:           videoID,
		expires:      now.Add(2 * time.Minute),
		playlist:     pl,
		keyServerURL: vid.KeyServerURL,
		keyCertURL:   vid.KeyCertURL,
	}
	s.videoCache.put(entry)
	return entry, nil
}

func hlsStreamOptions(variants []hls.VideoVariant) []music.VideoStreamOption {
	out := make([]music.VideoStreamOption, 0, len(variants))
	for i, v := range variants {
		tier := v.QualityTier()
		codec := ""
		for tok := range strings.SplitSeq(v.Codecs, ",") {
			tok = strings.TrimSpace(tok)
			c := hls.VideoVariant{Codecs: tok}
			if c.IsAVC() || c.IsHEVC() {
				codec = tok
				break
			}
		}
		rng := videoRangeTag(v)
		label := strings.ToUpper(tier)
		if rng != "SDR" {
			label += " " + rng
		}
		out = append(out, music.VideoStreamOption{
			ID:         "hls:" + strconv.Itoa(i),
			Protocol:   "hls",
			Label:      label,
			Quality:    tier,
			Width:      v.Width,
			Height:     v.Height,
			VideoCodec: codec,
			VideoRange: rng,
			FrameRate:  v.FrameRate,
			Bandwidth:  v.Bandwidth,
			HDCP:       v.HDCP,
		})
	}
	return out
}

func hlsAudioOptions(master *hls.MasterPlaylist) []music.VideoAudioOption {
	rends := master.AudioRenditions("")
	out := make([]music.VideoAudioOption, 0, len(rends))
	seen := map[string]bool{}
	for _, r := range rends {
		gid := strings.TrimSpace(r.GroupID)
		if gid == "" || strings.TrimSpace(r.URI) == "" || seen[gid] {
			continue
		}
		seen[gid] = true
		label := strings.TrimSpace(r.Name)
		if label == "" {
			label = gid
		}
		var specParts []string
		if ch := strings.TrimSpace(r.Channels); ch != "" {
			specParts = append(specParts, ch+"ch")
		}
		if kbps := r.BitrateHint(); kbps > 0 {
			specParts = append(specParts, fmt.Sprintf("%d kbps", kbps))
		}
		out = append(out, music.VideoAudioOption{
			GroupID:  gid,
			Label:    label,
			Spec:     strings.Join(specParts, " · "),
			Language: r.Language,
			Default:  r.Default,
		})
	}
	return out
}

func hlsSubtitleOptions(master *hls.MasterPlaylist, chosen hls.VideoVariant) []music.VideoSubtitleOption {
	var out []music.VideoSubtitleOption
	seen := map[string]bool{}
	for _, r := range master.SubtitleRenditions(chosen.Subtitles) {
		if strings.TrimSpace(r.URI) == "" {
			continue
		}
		id := "vtt:" + firstNonEmptyString(r.StableID, r.Language, r.Name, r.URI)
		if seen[id] {
			continue
		}
		seen[id] = true
		label := firstNonEmptyString(r.Name, strings.ToUpper(r.Language), "Subtitles")
		out = append(out, music.VideoSubtitleOption{
			ID:       id,
			Kind:     "webvtt",
			Label:    label,
			Language: r.Language,
			URL:      r.URI,
			Default:  r.Default,
		})
	}
	for _, r := range master.ClosedCaptionRenditions(chosen.ClosedCaptions) {
		if !strings.EqualFold(strings.TrimSpace(r.InstreamID), "CC1") {
			continue
		}
		id := "cc1"
		if seen[id] {
			continue
		}
		seen[id] = true
		label := firstNonEmptyString(r.Name, "Closed Captions (CC1)")
		out = append(out, music.VideoSubtitleOption{
			ID:       id,
			Kind:     "cc1",
			Label:    label,
			Language: r.Language,
			Default:  r.Default,
		})
	}
	return out
}

func (s *Source) resolveEnhancedVideo(ctx context.Context, bound *amcore.PlaybackAccount, videoID, quality, streamID, audioGroup string, refresh bool) (*music.ResolvedVideo, []music.VideoStreamOption, error) {
	master, err := s.loadVideoMaster(ctx, bound, videoID, refresh)
	if err != nil {
		return nil, nil, err
	}
	ordered, err := hls.OrderMVVideoVariants(master.playlist.Variants, hls.MVSelectOptions{
		Quality:       "best",
		Codec:         hls.VideoCodecHEVC,
		DynamicRange:  hls.VideoRangeHDR,
		Allow4K:       true,
		AllowFairPlay: true,
	})
	if err != nil || len(ordered) == 0 {
		return nil, nil, errors.New("no FairPlay-compatible MV variants")
	}
	streamOpts := hlsStreamOptions(ordered)

	// Filter candidates to the requested stream or quality tier.
	var candidates []int
	if idxStr, ok := strings.CutPrefix(streamID, "hls:"); ok {
		if idx, err := strconv.Atoi(idxStr); err == nil && idx >= 0 && idx < len(ordered) {
			candidates = []int{idx}
		} else {
			return nil, streamOpts, fail("unavailable", i18n.T("Selected video quality isn't available"))
		}
	} else if quality != "best" {
		for i, v := range ordered {
			if v.QualityTier() == quality {
				candidates = append(candidates, i)
			}
		}
		if len(candidates) == 0 {
			return nil, streamOpts, fail("unavailable", i18n.T("Selected video quality isn't available"))
		}
	} else {
		for i := range ordered {
			candidates = append(candidates, i)
		}
	}

	fpOpts := amcore.FairPlayMusicVideoKeyOptions{
		KeyServerURL: master.keyServerURL,
		KeyCertURL:   master.keyCertURL,
	}

	var lastErr error
	for _, idx := range candidates {
		v := ordered[idx]
		if !v.AllowsDRM(hls.FairPlayKeyFormat, false) {
			continue
		}
		r, ok := selectMVAudio(master.playlist, v, audioGroup)
		if !ok {
			lastErr = errors.New("mv master playlist has no audio rendition")
			continue
		}

		// Fetch video and audio encrypted playlists concurrently.
		var (
			vPL, aPL   hls.EncryptedMediaPlaylist
			vErr, aErr error
			wg         sync.WaitGroup
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			body, e := s.fetchTextURL(ctx, v.URI)
			if e != nil {
				vErr = e
				return
			}
			vPL, vErr = hls.ParseEncryptedMediaPlaylist(body, v.URI)
		}()
		go func() {
			defer wg.Done()
			body, e := s.fetchTextURL(ctx, r.URI)
			if e != nil {
				aErr = e
				return
			}
			aPL, aErr = hls.ParseEncryptedMediaPlaylist(body, r.URI)
		}()
		wg.Wait()
		if vErr != nil {
			lastErr = vErr
			continue
		}
		if aErr != nil {
			lastErr = aErr
			continue
		}

		vKey, vIV, vURI, kerr := acquireMVMediaKey(ctx, bound, videoID, vPL, fpOpts, refresh)
		if kerr != nil {
			if ctx.Err() != nil || isMVAccountError(kerr) {
				return nil, streamOpts, kerr
			}
			lastErr = kerr
			continue
		}
		var aKey, aIV []byte
		if afp, ok := aPL.KeyFor(hls.FairPlayKeyFormat); ok && strings.TrimSpace(afp.URI) != "" && strings.TrimSpace(afp.URI) == vURI {
			aKey, aIV = vKey, vIV
		} else {
			aKey, aIV, _, kerr = acquireMVMediaKey(ctx, bound, videoID, aPL, fpOpts, refresh)
			if kerr != nil {
				if ctx.Err() != nil || isMVAccountError(kerr) {
					return nil, streamOpts, kerr
				}
				lastErr = kerr
				continue
			}
		}

		vCodec, aCodec := mvVideoAudioCodecs(master.playlist, v, r.GroupID)
		vTrack, err := fmp4.NewTrack(v.URI, vCodec, vPL, vKey, vIV)
		if err != nil {
			lastErr = err
			continue
		}
		aTrack, err := fmp4.NewTrack(r.URI, aCodec, aPL, aKey, aIV)
		if err != nil {
			lastErr = err
			continue
		}
		plan := &fmp4.Plan{
			Video:     vTrack,
			Audio:     aTrack,
			Bandwidth: v.Bandwidth,
		}
		return &music.ResolvedVideo{
			Protocol:    "hls",
			Quality:     v.QualityTier(),
			StreamID:    "hls:" + strconv.Itoa(idx),
			AudioGroup:  r.GroupID,
			Codec:       vCodec,
			Duration:    fmp4.TrackDuration(vTrack),
			HLS:         plan,
			HTTPClient:  s.videoHTTPClient(),
			Streams:     streamOpts,
			AudioTracks: hlsAudioOptions(master.playlist),
			Subtitles:   hlsSubtitleOptions(master.playlist, v),
		}, streamOpts, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no playable FairPlay MV stream found")
	}
	return nil, streamOpts, lastErr
}

func selectMVAudio(master *hls.MasterPlaylist, v hls.VideoVariant, audioGroup string) (hls.MediaRendition, bool) {
	if ag := strings.TrimSpace(audioGroup); ag != "" {
		for _, cand := range master.AudioRenditions("") {
			if strings.EqualFold(strings.TrimSpace(cand.GroupID), ag) && strings.TrimSpace(cand.URI) != "" {
				return cand, true
			}
		}
	}
	return hls.SelectMVAudioRendition(master, v, hls.VideoAudioAAC)
}

func acquireMVMediaKey(ctx context.Context, bound *amcore.PlaybackAccount, videoID string, pl hls.EncryptedMediaPlaylist, opts amcore.FairPlayMusicVideoKeyOptions, refresh bool) (key, iv []byte, keyURI string, err error) {
	fpKey, ok := pl.KeyFor(hls.FairPlayKeyFormat)
	if !ok || strings.TrimSpace(fpKey.URI) == "" {
		// Unencrypted segment stream.
		return nil, nil, "", nil
	}
	uri := strings.TrimSpace(fpKey.URI)
	if refresh {
		bound.InvalidateMusicVideoKey(uri)
	}
	km, err := bound.AcquireFairPlayMusicVideoKey(ctx, videoID, uri, opts)
	if err != nil {
		return nil, nil, "", err
	}
	if km == nil || km.Key == nil {
		return nil, nil, "", errors.New("fairplay returned empty music video key")
	}
	key = km.Key.KeyBytes()
	iv = km.Key.IVBytes()
	if len(iv) == 0 && len(km.ContentIV) > 0 {
		iv = append([]byte(nil), km.ContentIV...)
	}
	if len(key) == 0 {
		return nil, nil, "", errors.New("fairplay returned empty music video key bytes")
	}
	return key, iv, uri, nil
}

func isMVAccountError(err error) bool {
	return errors.Is(err, amcore.ErrSessionExpired) ||
		errors.Is(err, amcore.ErrUnauthorized) ||
		errors.Is(err, amcore.ErrSubscriptionInactive) ||
		errors.Is(err, amcore.ErrNoAccount) ||
		errors.Is(err, amcore.ErrAccountNotFound)
}

func classicVideoStreamOptions(assets []amclassic.ClassicAsset) []music.VideoStreamOption {
	out := make([]music.VideoStreamOption, 0, len(assets))
	seen := map[string]bool{}
	for _, a := range assets {
		flavor := strings.TrimSpace(a.Flavor)
		key := strings.ToLower(flavor)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		tier := classicVideoQualityTier(flavor)
		out = append(out, music.VideoStreamOption{
			ID:         "classic:" + key,
			Protocol:   "classic",
			Label:      "Classic " + strings.ToUpper(tier),
			Quality:    tier,
			VideoCodec: "avc1",
			VideoRange: "SDR",
			Bandwidth:  a.BitRate(),
		})
	}
	return out
}

func (s *Source) resolveClassicVideo(ctx context.Context, bound *amcore.PlaybackAccount, videoID, quality, wantFlavor string) (*music.ResolvedVideo, error) {
	disp, err := bound.ClassicDispatch(ctx, videoID)
	if err != nil {
		return nil, err
	}
	if disp == nil || len(disp.Assets) == 0 {
		return nil, amcore.ErrNoClassicAssets
	}
	var videos []amclassic.ClassicAsset
	for _, a := range disp.Assets {
		if a.IsVideo() && strings.TrimSpace(a.URL) != "" && a.HasKeyMaterial() {
			videos = append(videos, a)
		}
	}
	if len(videos) == 0 {
		return nil, amcore.ErrNoClassicAssets
	}
	bestOrder, err := amclassic.OrderClassicAssets(videos, "best", true)
	if err != nil || len(bestOrder) == 0 {
		return nil, amcore.ErrNoClassicAssets
	}
	opts := classicVideoStreamOptions(bestOrder)

	ordered := bestOrder
	if wantFlavor != "" {
		ordered = slices.DeleteFunc(slices.Clone(bestOrder), func(a amclassic.ClassicAsset) bool {
			return !strings.EqualFold(strings.TrimSpace(a.Flavor), wantFlavor)
		})
	} else if quality != "best" {
		ordered = slices.DeleteFunc(slices.Clone(bestOrder), func(a amclassic.ClassicAsset) bool {
			return classicVideoQualityTier(a.Flavor) != quality
		})
	}
	if len(ordered) == 0 {
		return nil, fail("unavailable", i18n.T("Selected video quality isn't available"))
	}

	var (
		chosen    amclassic.ClassicAsset
		trackKeys map[string]amclassic.TrackKey
		lastErr   error
	)
	for _, cand := range ordered {
		tk, kerr := disp.DeriveKeys(cand, true)
		if kerr != nil {
			lastErr = kerr
			continue
		}
		if _, hasVideo := tk["video"]; !hasVideo {
			lastErr = errors.New("classic video asset missing video key")
			continue
		}
		chosen = cand
		trackKeys = tk
		break
	}
	if len(trackKeys) == 0 {
		return nil, lastErr
	}

	return &music.ResolvedVideo{
		Protocol:    "classic",
		Quality:     classicVideoQualityTier(chosen.Flavor),
		StreamID:    "classic:" + strings.ToLower(strings.TrimSpace(chosen.Flavor)),
		Codec:       "avc1",
		Duration:    time.Duration(chosen.DurationMS()) * time.Millisecond,
		MediaURL:    chosen.URL,
		FileSize:    chosen.FileSize,
		ClassicKeys: trackKeys,
		HTTPClient:  s.videoHTTPClient(),
		Streams:     opts,
	}, nil
}

// Keep ampapi import referenced for WebPlaybackVideo contract checks.
var _ = ampapi.IsCatalogID
