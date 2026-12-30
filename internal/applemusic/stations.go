package applemusic

import (
	"context"
	"strings"

	"github.com/SyngUp/amcore-hiro-go/ampapi"
	amplayback "github.com/SyngUp/amcore-hiro-go/playback"

	"ringo/internal/music"
)

// Stations go on with what Apple answers next. Live radio has no next
// tracks: it plays as it's on the air.

func (s *Source) stationNext(id string) ([]music.Track, error) {
	owner, gen := s.prefetchEpoch()
	raw, err := callWithUserToken(s, func(ctx context.Context, tok string) ([]ampapi.Song, error) {
		return s.sharedAMPClient().StationNextTracks(ctx, id, tok, 10)
	})
	if err != nil {
		return nil, err
	}
	sameEpoch := s.samePrefetchEpoch(owner, gen)
	songs := make([]music.Track, 0, len(raw))
	for _, song := range raw {
		tr := s.trackFromAMPSongState(song, sameEpoch)
		tr.Origin = music.Origin{Kind: music.FromStation, ID: id}
		songs = append(songs, tr)
	}
	if sameEpoch {
		s.stationSongsFor(id, songs, owner, gen)
	}
	return songs, nil
}

func (s *Source) trackFromAMPSong(song ampapi.Song) music.Track {
	return s.trackFromAMPSongState(song, true)
}

func (s *Source) trackFromAMPSongState(song ampapi.Song, record bool) music.Track {
	if record && isCatalogID(song.ID) {
		s.noteAudioHints(song.ID, amplayback.AudioHints{
			TraitsKnown: song.AudioTraits != nil,
			Traits:      song.AudioTraits,
			MasterKnown: song.ExtendedAssetURLsKnown || strings.TrimSpace(song.EnhancedHLS) != "",
			MasterURL:   song.EnhancedHLS,
		})
	}
	if record {
		s.noteDuration(song.ID, int64(song.DurationInMillis))
	}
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
	if record {
		s.noteTrack(tr)
	}
	return tr
}
