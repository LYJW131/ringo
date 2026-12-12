package applemusic

import (
	"math"
	"testing"

	"github.com/SyngUp/amcore-hiro-go/mp4"
)

// Compare both gain and peak to the actual file. Different tracks of a
// single catalog release can carry different album loudness boxes.
func TestLiveAlbumLoudness(t *testing.T) {
	s := livePlaybackSource(t)
	// The albums of a quiet piano song and a loud rock one: Satie by Pascal
	// Rogé, and Metallica.
	for _, song := range []string{"1440721398", "1440736288"} {
		b, err := s.catalog("/songs/"+song, params{"include": "albums"})
		if err != nil {
			t.Fatal(err)
		}
		r, err := first(b)
		if err != nil {
			t.Fatal(err)
		}
		album := albumIDOf(r)
		page, err := s.Album(album)
		if err != nil {
			t.Fatal(err)
		}
		var gains []float64
		distinct := false
		for _, tr := range page.Tracks {
			st, err := s.Stream(tr.ID, "high")
			if err != nil {
				t.Fatalf("%s: %v", tr.ID, err)
			}
			t.Logf("album %s song %s: own gain %+6.2f dB, peak %6.2f dBTP; album gain %+6.2f dB, peak %6.2f dBTP",
				album, tr.ID, st.Gain, 20*math.Log10(st.Peak), st.AlbumGain, 20*math.Log10(st.AlbumPeak))
			res, err := s.StreamHTTPClient().Get(st.URL)
			if err != nil {
				t.Fatal(clean(err))
			}
			header, err := mp4.ReadHeader(res.Body)
			res.Body.Close()
			if err != nil {
				t.Fatal(clean(err))
			}
			loudness, ok := mp4.ReadLoudness(header)
			if !ok || loudness.Album == nil || loudness.Album.Peak <= 0 {
				t.Fatalf("%s: missing loudness metadata", tr.ID)
			}
			if st.AlbumGain != loudness.AlbumSoundCheckGain() || st.Gain != loudness.SoundCheckGain() || st.AlbumPeak != loudness.Album.Peak || st.Peak != loudness.Peak {
				t.Errorf("%s: playback levels differ from the track or album box", tr.ID)
			}
			distinct = distinct || st.AlbumGain != st.Gain
			gains = append(gains, st.Gain)
		}
		spread := func(v []float64) float64 {
			lo, hi := math.Inf(1), math.Inf(-1)
			for _, x := range v {
				lo, hi = min(lo, x), max(hi, x)
			}
			return hi - lo
		}
		if !distinct {
			t.Errorf("album %s: identical track and album measurements for every song", album)
		}
		if d := spread(gains); d < 1 {
			t.Errorf("album %s: its songs' own gains differ by only %.2f dB", album, d)
		}
	}
}
