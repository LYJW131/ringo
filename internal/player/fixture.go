package player

import (
	"time"

	engine "github.com/SyngUp/amcore-hiro-go/player"
	"github.com/SyngUp/amcore-hiro-go/player/audio"

	"ringo/internal/lyrics"
	"ringo/internal/music"
)

// These set a player up as it would be after loading, without loading
// anything, for the tests of the views that show it.

// Cue makes tracks the queue, in order, with the first current.
func (p *Player) Cue(tracks []music.Track) {
	p.queue = tracks
	p.order = make([]int, len(tracks))
	for i := range p.order {
		p.order[i] = i
	}
	p.at = 0
	p.track = &p.queue[0]
	p.notifyUI()
}

// SetLyrics gives the current track lines, as loaded.
func (p *Player) SetLyrics(lines []lyrics.Line) {
	p.lyrics, p.lyricsLoaded = lines, true
	p.notifyUI()
}

// Hold makes the player play at pos with nothing to play: its position
// stays there.
func (p *Player) Hold(pos time.Duration) {
	p.pending = pos
	p.playing = true
	p.notifyUI()
}

// Attach makes out the current track's audio, playing.
func (p *Player) Attach(out *audio.Player) {
	id := ""
	if p.track != nil {
		id = p.track.ID
	}
	h := &engine.TrackHandle{TrackID: id, Player: out, Duration: out.Duration()}
	act, _ := p.engine().Activate(h, engine.ActivationRequest{})
	p.activation = act.Token
	p.out = out
	p.playing = true
	p.notifyUI()
}

// SetStream makes st what the current track streams.
func (p *Player) SetStream(st *music.Stream) {
	p.info = st
	p.notifyUI()
}
