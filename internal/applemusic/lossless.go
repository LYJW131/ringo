package applemusic

import (
	"strings"

	"github.com/SyngUp/amcore-hiro-go/ampapi"
	amplayback "github.com/SyngUp/amcore-hiro-go/playback"
)

// The FairPlay part of stream resolution—audio traits, playlist choice,
// keys, fallback and negative caching—is amcore-hiro-go/playback's. Because
// native FairPlay runs in-process with zero cold boot, warmLossless only
// starts the local amhelper listener ahead of the first track.

func (s *Source) warmLossless() {
	if s.throughWrapper() {
		s.warmHelper()
	}
}

// hintStorefront returns the already-known storefront for recording optional
// catalog hints without issuing a network request.
func (s *Source) hintStorefront() string {
	if sf := s.playbackScope().Storefront; sf != "" {
		return sf
	}
	if !s.signedIn() {
		r := strings.ToLower(strings.TrimSpace(s.region))
		if r == "" || r == "us" || !ampapi.ValidStorefront(r) {
			return "us"
		}
		s.sfMu.Lock()
		missing := s.sfMissing[r]
		s.sfMu.Unlock()
		if missing {
			return "us"
		}
		return r
	}
	return ""
}

func (s *Source) noteAudioHints(id string, hints amplayback.AudioHints) {
	if s == nil || !isCatalogID(id) || (!hints.TraitsKnown && !hints.MasterKnown) {
		return
	}
	if sf := s.hintStorefront(); sf != "" {
		s.audioHints.Note(sf, id, hints)
		return
	}
	s.playbackMu.Lock()
	r := s.playbackR
	s.playbackMu.Unlock()
	if r != nil {
		r.NoteHints(id, hints)
	}
}

func (s *Source) noteAudio(id string, a *attributes) {
	if a == nil {
		return
	}
	var master string
	if a.ExtendedAssetURLs != nil {
		master = a.ExtendedAssetURLs.EnhancedHLS
	}
	s.noteAudioHints(id, amplayback.AudioHints{
		TraitsKnown: a.AudioTraits != nil,
		Traits:      a.AudioTraits,
		MasterKnown: a.ExtendedAssetURLs != nil,
		MasterURL:   master,
	})
}

func (s *Source) noteAudioTraits(id string, audioTraits []string) {
	s.noteAudioMaster(id, audioTraits, "")
}

func (s *Source) noteAudioMaster(id string, audioTraits []string, masterURL string) {
	s.noteAudioHints(id, amplayback.AudioHints{
		TraitsKnown: len(audioTraits) > 0,
		Traits:      audioTraits,
		MasterKnown: strings.TrimSpace(masterURL) != "",
		MasterURL:   masterURL,
	})
}
