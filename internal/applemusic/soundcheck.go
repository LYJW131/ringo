package applemusic

import (
	"github.com/SyngUp/amcore-hiro-go/amhelper"
	ammp4 "github.com/SyngUp/amcore-hiro-go/mp4"
	amplayer "github.com/SyngUp/amcore-hiro-go/player"

	"ringo/internal/music"
)

// soundCheckLKFS is how loud Sound Check plays every song: -16 LKFS, by
// ITU-R BS.1770, the level Apple Music's is known to bring songs to since
// it moved to LUFS in 2022, and the measure Apple gives of each song
// (amhelper.Loudness).
const soundCheckLKFS = ammp4.SoundCheckTargetLKFS

// soundCheck sets the stream's gain to bring it to soundCheckLKFS, and its
// peak, by the loudness Apple measured of the very file it plays, and the
// same of its album. A song it says nothing of is left as it is.
func soundCheck(st *music.Stream, l *amhelper.Loudness) {
	if l == nil || l.LKFS == 0 {
		return
	}
	info := amplayer.LoudnessInfo(l)
	if info == nil {
		return
	}
	st.Gain = info.Gain
	st.Peak = info.Peak
	if l.Album != nil && l.Album.LKFS != 0 {
		st.AlbumGain = info.AlbumGain
		st.AlbumPeak = info.AlbumPeak
	}
}
