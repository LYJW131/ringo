package applemusic

import "slices"

// The FairPlay part of stream resolution—audio traits, playlist choice,
// keys, fallback and negative caching—is amcore-hiro-go/playback's. Because
// native FairPlay runs in-process with zero cold boot, warmLossless only
// starts the local amhelper listener ahead of the first track.

const maxPendingAudioTraits = 2048

type pendingAudioHint struct {
	traits []string
	master string
}

func (s *Source) warmLossless() {
	if s.throughWrapper() {
		s.warmHelper()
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
	s.noteAudioMaster(id, a.AudioTraits, master)
}

func (s *Source) noteAudioTraits(id string, audioTraits []string) {
	s.noteAudioMaster(id, audioTraits, "")
}

func (s *Source) noteAudioMaster(id string, audioTraits []string, masterURL string) {
	if s == nil || id == "" {
		return
	}
	s.playbackMu.Lock()
	r := s.playbackR
	if r == nil {
		if s.pendingAudio == nil {
			s.pendingAudio = make(map[string]pendingAudioHint)
		}
		if prev, ok := s.pendingAudio[id]; ok || len(s.pendingAudio) < maxPendingAudioTraits {
			master := masterURL
			if master == "" {
				master = prev.master
			}
			s.pendingAudio[id] = pendingAudioHint{
				traits: slices.Clone(audioTraits),
				master: master,
			}
		}
		s.playbackMu.Unlock()
		return
	}
	s.playbackMu.Unlock()
	r.NoteAudioMaster(id, audioTraits, masterURL)
}
