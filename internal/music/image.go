package music

import "github.com/SyngUp/amcore-hiro-go/amhelper"

// StillCover returns the data of a cover that still-image decoders read. Some
// covers are animated WebP, whatever their name says, which Go's WebP decoder
// rejects: those return their first frame as a still WebP.
func StillCover(b []byte) []byte {
	return amhelper.StillCover(b)
}
