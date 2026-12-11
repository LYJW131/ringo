package applemusic

import "ringo/internal/music"

// Motion answers the square covers that move of what ids are, by an Item's
// kind: a song's is its album's. Most pages come without them, and a song's
// album often without an ID at all, as Liked's songs do, so the app asks
// about the covers it shows, a song's by the song. Those without one, or not
// in the catalog, are left out.
func (s *Source) Motion(kind string, ids []string) (map[string]string, error) {
	switch kind {
	case music.ItemSong, music.ItemAlbum, music.ItemPlaylist:
	default:
		return map[string]string{}, nil
	}
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	sf, err := s.storefront()
	if err != nil {
		return map[string]string{}, err
	}
	res, err := s.sharedAMPClient().MotionArtworkBatch(s.ctx, sf, kind, ids)
	out := make(map[string]string, len(res))
	for id, m := range res {
		if m.Square != "" {
			out[id] = m.Square
		}
	}
	if err != nil {
		return out, s.mapAMPError(err, false, false)
	}
	return out, nil
}
