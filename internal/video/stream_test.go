package video

import (
	"strings"
	"testing"

	"github.com/SyngUp/amcore-hiro-go/hls/fmp4"
)

// vodPlaylist emits a valid HLS v7 VOD playlist with optional #EXT-X-START
// offset for mid-playback quality switches.
func TestVODPlaylistAndSegmentLookup(t *testing.T) {
	tr := fmp4.Track{
		Codec: "avc1.640028",
		Segments: []fmp4.Piece{
			{Duration: 6.0},
			{Duration: 6.0},
			{Duration: 4.5},
		},
	}
	body := vodPlaylist(tr, 8.25)
	for _, want := range []string{
		"#EXT-X-VERSION:7",
		"#EXT-X-TARGETDURATION:6",
		"#EXT-X-PLAYLIST-TYPE:VOD",
		"#EXT-X-START:TIME-OFFSET=8.250,PRECISE=YES",
		`#EXT-X-MAP:URI="init.mp4"`,
		"0.m4s",
		"1.m4s",
		"2.m4s",
		"#EXT-X-ENDLIST",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("playlist missing %q:\n%s", want, body)
		}
	}
	if got := trackSegmentAt(tr, 8.25); got != 1 {
		t.Fatalf("trackSegmentAt(8.25) = %d, want 1", got)
	}
	if got := trackSegmentAt(tr, 15.0); got != 2 {
		t.Fatalf("trackSegmentAt(15.0) = %d, want 2", got)
	}
}
