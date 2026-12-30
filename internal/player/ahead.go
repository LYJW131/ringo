package player

import (
	"context"
	"strings"
	"time"

	engine "github.com/SyngUp/amcore-hiro-go/player"

	"ringo/internal/music"
)

// The next track's audio is asked for once the current one plays, and comes in
// meanwhile, so that it starts at once when its turn comes: a source may take
// seconds to give a stream, as one that works it out with programs does. The
// engine owns the download and the decoded stream; the queue owns when the
// next track is.

// aheadKey identifies one resolution of one track at one quality.
func aheadKey(id, quality, scope string) string {
	return id + "\x00" + quality + "\x00" + scope
}

// aheadID is the track of an ahead key, for the player's tests.
func aheadID(key string) string {
	id, _, _ := strings.Cut(key, "\x00")
	return id
}

// upNext is the track that plays when the current one ends, if one does by
// itself: not a radio's next, which its feed may not have given yet.
func (p *Player) upNext() (music.Track, bool) {
	if p.at < 0 || p.at >= len(p.order) || p.repeat == RepeatOne {
		return music.Track{}, false
	}
	at := p.at + 1
	if at >= len(p.order) {
		if p.repeat == RepeatAll && p.feed == nil {
			if p.at == 0 {
				return music.Track{}, false
			}
			return p.queue[p.order[0]], true
		}
		if p.autoplayAllowed() && len(p.autoplay) > 0 {
			return p.autoplay[0], true
		}
		return music.Track{}, false
	}
	if at == p.at {
		return music.Track{}, false
	}
	return p.queue[p.order[at]], true
}

// getAhead schedules the actual next song. A failed or late prefetch
// still leaves the ordinary natural-end path in charge of the queue.
func (p *Player) getAhead(quality string) {
	t, ok := p.upNext()
	eng, src := p.engine(), p.Source
	if !ok || src == nil || isLiveStream(t, nil) || p.track != nil && isLiveStream(*p.track, p.info) {
		eng.ClearAhead()
		return
	}
	scope := sourceScope(src, quality)
	key := aheadKey(t.ID, quality, scope)
	token, overlap, shuffle := p.activation, p.crossfade, p.shuffle
	if eng.AheadKey() == key {
		// A manual replacement of the outgoing track can leave the
		// same prepared song in the slot under a different token.
		if token != 0 && p.post != nil {
			_ = eng.QueueAhead(token, key, overlap)
		}
		return
	}
	eng.SetCache(p.Cache)
	done := eng.Prefetch(context.Background(), key, func(ctx context.Context) (*engine.TrackHandle, error) {
		h, err := prepare(ctx, eng, src, t, quality, key, scope, true)
		if h != nil {
			h.AlbumLoudness = albumLoudness(t, shuffle, musicInfo(h.Info))
		}
		return h, err
	})
	if token != 0 && p.post != nil {
		go func() {
			if err := <-done; err == nil && scope == sourceScope(src, quality) {
				_ = eng.QueueAhead(token, key, overlap)
			}
		}()
	}
}

// transitioned commits a decision made by upNext once the mixer has played
// the join. A manual skip may already have replaced this activation.
func (p *Player) transitioned(ev engine.TransitionEvent) {
	if p.track == nil || ev.Previous.Token != p.activation || ev.Previous.TrackID != p.track.ID || p.engine().State().Token != ev.Token {
		return
	}
	if p.CheckAccount() {
		return
	}
	if p.told {
		p.told = false
		p.tell(music.PlayEvent{Action: music.Stopped, Position: ev.Previous.Position, Why: music.StopEnded})
	}
	t, ok := p.upNext()
	if !ok || ev.TrackID != t.ID || ev.Key != aheadKey(t.ID, p.quality, sourceScope(p.Source, p.quality)) {
		// A reorder raced the mixer. Honor the new queue on the UI thread.
		p.stop()
		if p.repeat == RepeatOne {
			p.load(p.at)
		} else {
			p.ended()
		}
		return
	}
	at := p.at + 1
	if at >= len(p.order) && !p.takeAutoplay() {
		at = 0
	}
	p.gen++
	p.at, p.track = at, &t
	p.loading, p.awaiting, p.err = false, false, ""
	p.lyrics, p.lyricsLoaded, p.pending = nil, false, 0
	p.activation, p.out, p.info = ev.Token, ev.Player, musicInfo(ev.Info)
	p.announce(&t, nil)
	p.refill()
	p.loadCover(p.gen, &t)
	p.loadLyrics(p.gen, p.Source, t)
	p.started(music.Started, ev.Position)
	p.sync()
	p.getAhead(p.quality)
}

// SetCrossfade sets the overlap of adjacent songs. Zero joins them gaplessly.
func (p *Player) SetCrossfade(overlap time.Duration) {
	if overlap < 0 || p.crossfade == overlap {
		return
	}
	p.crossfade = overlap
	p.dropAhead()
	p.refreshAhead()
}

// dropAhead lets go of what was asked for ahead, stopping it if it's still
// coming in. What has all come in stays in the cache.
func (p *Player) dropAhead() { p.engine().ClearAhead() }

func (p *Player) selectedQuality() string {
	if p.track != nil && isLiveStream(*p.track, nil) {
		return "live"
	}
	if p.Quality != nil {
		return p.Quality()
	}
	return "high"
}

// QualityChanged keeps the current audio. A changed tier or policy
// invalidates a scheduled transition even when the song ID hasn't changed.
func (p *Player) QualityChanged() {
	p.quality = p.selectedQuality()
	p.refreshAhead()
}
