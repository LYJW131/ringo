package applemusic

// The FairPlay part of stream resolution—audio traits, playlist choice,
// keys, fallback and negative caching—is amcore-hiro-go/playback's. Because
// native FairPlay runs in-process with zero cold boot, warmLossless only
// starts the local amhelper listener ahead of the first track.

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
	if s == nil {
		return
	}
	s.playbackMu.Lock()
	r := s.playbackR
	s.playbackMu.Unlock()
	if r == nil {
		return
	}
	r.NoteAudio(id, audioTraits)
}
