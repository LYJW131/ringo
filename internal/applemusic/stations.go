package applemusic

import (
	"strings"

	"github.com/SyngUp/amcore-hiro-go/ampapi"

	"ringo/internal/music"
)

// Stations go on with what Apple answers next. Live radio has no next
// tracks: it plays as it's on the air.

func (s *Source) stationNext(id string) ([]music.Track, error) {
	if err := s.needAccount(); err != nil {
		return nil, err
	}
	raw, err := s.sharedAMPClient().StationNextTracks(s.ctx, id, s.userToken(), 10)
	if err != nil {
		if ampapi.IsUserTokenRejected(err) {
			return nil, fail("signIn", "")
		}
		return nil, err
	}
	songs := make([]music.Track, 0, len(raw))
	for _, song := range raw {
		tr := s.trackFromAMPSong(song)
		tr.Origin = music.Origin{Kind: music.FromStation, ID: id}
		songs = append(songs, tr)
	}
	s.stationSongs(id, songs)
	return songs, nil
}

func (s *Source) trackFromAMPSong(song ampapi.Song) music.Track {
	if isCatalogID(song.ID) && s.playbackR != nil {
		s.playbackR.NoteAudio(song.ID, song.AudioTraits)
	}
	s.noteDuration(song.ID, int64(song.DurationInMillis))
	artists := []music.Artist{artistOf("songs", song.ID, song.ArtistName)}
	if song.ArtistID != "" {
		artists[0].ID = song.ArtistID
	}
	albumArtists := artists
	if song.AlbumArtist != "" {
		albumArtists = []music.Artist{artistOf("albums", song.AlbumID, song.AlbumArtist)}
	}
	var imgURL string
	if song.ArtworkURL != "" {
		imgURL = s.keptArt(&artwork{URL: song.ArtworkURL})
	}
	own := strings.HasPrefix(song.ID, "i.")
	tr := music.Track{
		ID:      song.ID,
		Name:    song.Name,
		Artists: artists,
		Album: music.Album{
			ID:       song.AlbumID,
			Name:     song.AlbumName,
			ImageURL: imgURL,
			Artists:  albumArtists,
		},
		Duration:    int64(song.DurationInMillis),
		URL:         song.URL,
		Unavailable: !own && !isCatalogID(song.ID),
		Uploaded:    own,
		Number:      song.TrackNumber,
		Disc:        song.DiscNumber,
		Explicit:    song.ContentRating == "explicit",
		Traits:      traitsFrom(song.AudioTraits, song.AppleDigitalMaster),
		Composer:    song.ComposerName,
		Saved:       own,
		SavedKnown:  own,
	}
	s.noteTrack(tr)
	return tr
}
