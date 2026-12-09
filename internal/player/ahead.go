package player

import (
	"context"
	"strings"

	engine "github.com/SyngUp/amcore-hiro-go/player"

	"ringo/internal/music"
)

// The next track's audio is asked for once the current one plays, and comes in
// meanwhile, so that it starts at once when its turn comes: a source may take
// seconds to give a stream, as one that works it out with programs does. The
// engine owns the download and the decoded stream; the queue owns when the
// next track is.

// aheadKey identifies one resolution of one track at one quality.
func aheadKey(id, quality string) string { return id + "\x00" + quality }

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

// getAhead asks the engine for the next track's audio at quality, unless it's
// kept already or the same one is on its way. What was asked for before that
// isn't next any more is let go.
func (p *Player) getAhead(quality string) {
	t, ok := p.upNext()
	key := ""
	if ok {
		key = aheadKey(t.ID, quality)
	}
	if p.engine().AheadKey() == key {
		return
	}
	p.engine().ClearAhead()
	if !ok {
		return
	}
	src := p.Source
	if src == nil || p.Cache.Has(t.ID, quality) {
		return
	}
	p.engine().SetCache(p.Cache)
	p.engine().Prefetch(context.Background(), key, func(ctx context.Context) (*engine.TrackHandle, error) {
		info, err := src.Stream(t.ID, quality)
		if err != nil {
			return nil, err
		}
		if info == nil {
			return nil, music.ErrUnavailable
		}
		return p.openResolved(ctx, t, quality, info)
	})
}

// dropAhead lets go of what was asked for ahead, stopping it if it's still
// coming in. What has all come in stays in the cache.
func (p *Player) dropAhead() { p.engine().ClearAhead() }
