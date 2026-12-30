package applemusic

import (
	"testing"

	"github.com/SyngUp/amcore-hiro-go/hls"
)

// mvVideoAudioCodecs extracts Dolby Vision, HEVC, and AVC video codecs plus
// group-matched audio codecs including ec+3, falling back to mp4a.40.2 when
// the audio group declares no recognized audio codec.
func TestMVVideoAudioCodecs(t *testing.T) {
	t.Parallel()

	master := &hls.MasterPlaylist{
		Variants: []hls.VideoVariant{
			{Audio: "audio-ecplus", Codecs: "dvh1.05.06, ec+3"},
			{Audio: "audio-atmos", Codecs: "HVC1.2.4.L150.B0, EC-3"},
			{Audio: "audio-aac", Codecs: "avc1.640028, mp4a.40.2"},
		},
	}

	cases := []struct {
		name       string
		master     *hls.MasterPlaylist
		variant    hls.VideoVariant
		audioGroup string
		wantVideo  string
		wantAudio  string
	}{
		{
			name:       "dolby vision and ec+3",
			master:     master,
			variant:    hls.VideoVariant{Codecs: "dvh1.05.06, ec+3"},
			audioGroup: "audio-ecplus",
			wantVideo:  "dvh1.05.06",
			wantAudio:  "ec+3",
		},
		{
			name:       "mixed case hevc and ec-3",
			master:     master,
			variant:    hls.VideoVariant{Codecs: "HVC1.2.4.L150.B0, EC-3"},
			audioGroup: "audio-atmos",
			wantVideo:  "HVC1.2.4.L150.B0",
			wantAudio:  "EC-3",
		},
		{
			name:       "unknown group falls back to mp4a.40.2",
			master:     master,
			variant:    hls.VideoVariant{Codecs: "dvhe.05.07, mp4a.40.5"},
			audioGroup: "audio-missing",
			wantVideo:  "dvhe.05.07",
			wantAudio:  "mp4a.40.2",
		},
		{
			name:       "nil master falls back to mp4a.40.2",
			master:     nil,
			variant:    hls.VideoVariant{Codecs: "avc1.640028, mp4a.40.2"},
			audioGroup: "audio-aac",
			wantVideo:  "avc1.640028",
			wantAudio:  "mp4a.40.2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotV, gotA := mvVideoAudioCodecs(tc.master, tc.variant, tc.audioGroup)
			if gotV != tc.wantVideo || gotA != tc.wantAudio {
				t.Fatalf("mvVideoAudioCodecs = (%q, %q), want (%q, %q)", gotV, gotA, tc.wantVideo, tc.wantAudio)
			}
		})
	}
}

// selectMVAudio picks deterministically within an explicitly requested audio
// group (DEFAULT then AUTOSELECT then BitrateHint) and falls back to AAC when
// the requested group is absent.
func TestSelectMVAudioExplicitGroupAndFallback(t *testing.T) {
	t.Parallel()

	master := &hls.MasterPlaylist{
		Variants: []hls.VideoVariant{
			{Audio: "audio-atmos-768", Codecs: "hvc1.2.4.L150.B0, ec-3"},
			{Audio: "audio-aac-256", Codecs: "avc1.640028, mp4a.40.2"},
		},
		Media: []hls.MediaRendition{
			{Type: "AUDIO", GroupID: "audio-atmos-768", Name: "Atmos Plain", URI: "https://cdn.example/atmos-plain.m3u8"},
			{Type: "AUDIO", GroupID: "audio-atmos-768", Name: "Atmos Default", URI: "https://cdn.example/atmos-default.m3u8", Default: true},
			{Type: "AUDIO", GroupID: "audio-aac-256", Name: "AAC Stereo", URI: "https://cdn.example/aac-256.m3u8", Default: true},
		},
	}
	v := hls.VideoVariant{Audio: "audio-atmos-768", Codecs: "hvc1.2.4.L150.B0, ec-3"}

	r, ok := selectMVAudio(master, v, "audio-atmos-768")
	if !ok || r.URI != "https://cdn.example/atmos-default.m3u8" {
		t.Fatalf("explicit group got (%+v, %v), want atmos-default.m3u8", r, ok)
	}

	r, ok = selectMVAudio(master, v, "AUDIO-ATMOS-768")
	if !ok || r.URI != "https://cdn.example/atmos-default.m3u8" {
		t.Fatalf("case-insensitive explicit group got (%+v, %v), want atmos-default.m3u8", r, ok)
	}

	// Missing explicit group must fall back to AAC rather than picking Atmos.
	r, ok = selectMVAudio(master, v, "audio-does-not-exist")
	if !ok || r.GroupID != "audio-aac-256" {
		t.Fatalf("missing explicit group got (%+v, %v), want audio-aac-256", r, ok)
	}
}
