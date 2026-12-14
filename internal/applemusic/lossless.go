package applemusic

import "slices"

// The FairPlay part of stream resolution—audio traits, playlist choice,
// keys, fallback and negative caching—is amcore-hiro-go/playback's. Because
// native FairPlay runs in-process with zero cold boot, warmLossless only
// starts the local amhelper listener ahead of the first track.

const maxPendingAudioTraits = 2048

func (s *Source) warmLossless() {
	if s.throughWrapper() {
		s.warmHelper()
	}
}

func (s *Source) noteAudio(id string, a *attributes) {
	if a == nil {
		return
	}
	s.noteAudioTraits(id, a.AudioTraits)
}

func (s *Source) noteAudioTraits(id string, audioTraits []string) {
	if s == nil || id == "" {
		return
	}
	s.playbackMu.Lock()
	r := s.playbackR
	if r == nil {
		if s.pendingAudio == nil {
			s.pendingAudio = make(map[string][]string)
		}
		if _, ok := s.pendingAudio[id]; ok || len(s.pendingAudio) < maxPendingAudioTraits {
			s.pendingAudio[id] = slices.Clone(audioTraits)
		}
		s.playbackMu.Unlock()
		return
	}
	s.playbackMu.Unlock()
	r.NoteAudio(id, audioTraits)
}
