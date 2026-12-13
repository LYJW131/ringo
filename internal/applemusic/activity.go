package applemusic

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/SyngUp/amcore-hiro-go/activity"
	"github.com/SyngUp/amcore-hiro-go/amsdk"
	"ringo/internal/music"
)

// Plays are reported through amcore-go/activity, as the web player's
// MusicKit reports them. What stays here is Ringo's part: the source's
// settings, tokens, catalog lengths, and the album/playlist/station the
// player says the song came from.

var offWords = regexp.MustCompile(`(?i)^(off|no|false|0)$`)

// reporting says whether plays are reported: unless the setting says off.
func (s *Source) reporting() bool {
	return !offWords.MatchString(strings.TrimSpace(s.Setting("listeningHistory")))
}

// noteDuration notes a song's length, from the pages it was listed on, as
// the app's word that it plays may come without one.
func (s *Source) noteDuration(id string, ms int64) {
	if s.storage == nil || ms <= 0 || id == "" {
		return
	}
	s.reporterMu.Lock()
	if s.reporter == nil {
		s.reporterOwner = s.PlaybackOwner()
		s.reporter = s.newReporter(s.reporterOwner)
	}
	r := s.reporter
	s.reporterMu.Unlock()
	r.NoteDuration(id, time.Duration(ms)*time.Millisecond)
}

// uuid makes an account's stable local ID. It lived beside the old play
// reporter only because both needed random identifiers.
func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func activityContainer(o music.Origin) activity.Container {
	switch o.Kind {
	case music.FromAlbum:
		return activity.AlbumContainer(o.ID)
	case music.FromPlaylist:
		return activity.PlaylistContainer(o.ID, o.CatalogID, o.Version)
	case music.FromStation:
		return activity.StationContainer(o.ID)
	case music.FromArtist:
		return activity.Container{Type: activity.ContainerArtist}
	default:
		return activity.Container{}
	}
}

// containerOf is what MusicKit says of where a song is played from, kept
// small for the tests that pin its identifiers.
func containerOf(o music.Origin) (typ int, ids map[string]any, feature string) {
	c := activityContainer(o)
	if c.Feature == "" {
		c.Feature = activity.DefaultFeature
	}
	return c.Type, c.IDs, c.Feature
}

func stopReason(why music.StopReason) int {
	switch why {
	case music.StopPaused:
		return activity.EndPaused
	case music.StopEnded:
		return activity.EndNaturalEnd
	case music.StopNext:
		return activity.EndSkippedForward
	case music.StopPrev:
		return activity.EndSkippedBackward
	case music.StopChanged:
		return activity.EndChangedItem
	case music.StopQuit:
		return activity.EndExited
	default:
		return activity.EndOther
	}
}

func activityRepeat(r music.RepeatMode) int {
	switch r {
	case music.RepeatAll:
		return 1
	case music.RepeatOne:
		return 2
	default:
		return 0
	}
}

// Played is the player's word of what happens to the song that plays. It
// answers at once: Apple is told in the background, in order.
func (s *Source) Played(ev music.PlayEvent) {
	owner := s.PlaybackOwner()
	s.reporterMu.Lock()
	if s.reporter == nil || owner != s.reporterOwner {
		s.reporterOwner = owner
		s.reporter = s.newReporter(owner)
	}
	r := s.reporter
	s.reporterMu.Unlock()
	r.NoteDuration(ev.Track.ID, time.Duration(ev.Track.Duration)*time.Millisecond)
	song := activity.Song{
		ID:        ev.Track.ID,
		Duration:  time.Duration(ev.Track.Duration) * time.Millisecond,
		Container: activityContainer(ev.Track.Origin),
		Mode: activity.Mode{
			Autoplay: ev.Mode.Autoplay,
			Shuffle:  ev.Mode.Shuffle,
			Repeat:   activityRepeat(ev.Mode.Repeat),
		},
	}
	switch ev.Action {
	case music.Started:
		r.Start(song, ev.Position, false)
		s.ensurePlaybackLeaseAsync(ev.Track.ID)
	case music.Resumed:
		r.Resume(song, ev.Position)
		s.ensurePlaybackLeaseAsync(ev.Track.ID)
	case music.Stopped:
		r.End(ev.Track.ID, ev.Position, stopReason(ev.Why), song.Duration)
	case music.Sought:
		r.Seek(ev.Track.ID, ev.From, ev.Position, song.Duration)
	}
}

// ensurePlaybackLeaseAsync best-effort starts or renews the native account's
// subscription playback lease (sync_type=308) off the playback hot path.
func (s *Source) ensurePlaybackLeaseAsync(trackID string) {
	if !isCatalogID(trackID) {
		return
	}
	a, ok := s.currentAccount()
	if !ok || a.Method != SignInMethodBuiltin || !s.hasNativeAccount(a) {
		return
	}
	sel := firstNonEmptyString(a.Selector, a.AppleID)
	if sel == "" {
		return
	}
	s.spawn(func() {
		eng, err := s.nativeEngine()
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
		defer cancel()
		if _, err := eng.EnsurePlaybackLease(ctx, sel, trackID); err != nil && s.ctx.Err() == nil {
			log.Printf("Apple Music: playback lease keepalive: %v", err)
		}
	})
}

// Flush waits, up to d, for what the player has said to be sent, for the
// app to quit without losing the end of what plays.
func (s *Source) Flush(d time.Duration) {
	s.reporterMu.Lock()
	r := s.reporter
	s.reporterMu.Unlock()
	if r != nil {
		r.Flush(d)
	}
}

// lengthOf is a song's length, from the catalog, for one the app plays
// without listing it first, as after a restart.
func (s *Source) lengthOf(id string) int64 {
	b, err := s.catalog("/songs/"+id, nil)
	if err != nil {
		return 0
	}
	r, err := first(b)
	if err != nil {
		return 0
	}
	ms := r.Attrs().DurationInMillis
	s.noteDuration(id, ms)
	return ms
}

// newReporter makes the shared reporter. It is a method so tests can replace
// the source's transport, endpoints and clock before the first event.
func (s *Source) newReporter(owner string) *activity.Reporter {
	return activity.New(activity.Config{
		HTTPClient:   s.client,
		UserAgent:    userAgent,
		WebURL:       s.web,
		BuildVersion: s.webBuild,
		DeveloperToken: func(context.Context) (string, error) {
			return s.developerToken(false)
		},
		MediaUserToken: func(context.Context) (string, error) {
			if s.PlaybackOwner() != owner {
				return "", amsdk.ErrStaleAccount
			}
			token := s.userToken()
			if s.PlaybackOwner() != owner {
				return "", amsdk.ErrStaleAccount
			}
			return token, nil
		},
		Storefront: func(context.Context) (string, error) {
			if s.PlaybackOwner() != owner {
				return "", amsdk.ErrStaleAccount
			}
			return s.storefront()
		},
		Enabled: func() bool { return s.reporting() && s.PlaybackOwner() == owner },
		Duration: func(_ context.Context, id string) time.Duration {
			return time.Duration(s.lengthOf(id)) * time.Millisecond
		},
		OnError: func(err error) {
			log.Printf("Apple Music: reporting a play: %v", err)
		},
		Now: s.clk.Now,
	})
}
