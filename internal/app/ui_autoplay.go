package app

import (
	"log"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// AutoPlay goes on with music like what played once the queue ends, as Apple
// Music's does. The player asks for it as its queue nears its end
// (player.More), but not under repeat, which goes round the queue instead,
// or while a station plays, which goes on with its own songs.

// autoplayFrom is how many of the last songs queued autoplay goes on from.
const autoplayFrom = 5

// station is the name of the station playing, as the player knows it, or "".
func (a *app) station() string { return a.pl.Radio() }

// autoplay gives the player songs like the last ones of its queue, if
// AutoPlay is on.
func (a *app) autoplay(got func([]music.Track)) bool {
	tr := a.pl.Current()
	if tr == nil || !a.settings.Autoplay {
		return false
	}
	var ids []string
	order, _ := a.pl.PlayOrder()
	queue := a.pl.Queue()
	for i := len(order) - 1; i >= 0 && len(ids) < autoplayFrom; i-- {
		ids = append([]string{queue[order[i]].ID}, ids...)
	}
	go func() {
		tracks, err := a.src.Autoplay(ids)
		a.post(func() {
			if err != nil {
				log.Printf("autoplay: %v", err)
			}
			if !a.settings.Autoplay {
				// Switched off meanwhile.
				tracks = nil
			}
			got(playable(tracks))
		})
	}()
	return true
}

// queueFoot ends Up Next with two buttons on glass. Clear takes out what was
// to play after the song playing, which plays on: with nothing after it,
// there is nothing to clear. AutoPlay is lit while it is on, as shuffle and
// repeat are under the cover, and a click turns it on and off; what it
// does is said under the pointer.
func (a *app) queueFoot() {
	ui.Show(func() bool {
		a.playRev.Get()
		return a.pl.Current() != nil
	}, func() {
		ui.Row().Key("queue-foot").Style(s.Padding(18, 10, 0, 10), s.Gap(8), s.Align(s.Center)).Children(func() {
			glassPill(nil, T("Clear"), func() bool { return false }, a.npInk).Key("clear").
				Disabled(func() bool {
					a.playRev.Get()
					order, at := a.pl.PlayOrder()
					return at+1 >= len(order)
				}).OnClick(func() {
				a.pl.ClearNext()
			})
			autoOn := func() bool {
				a.settingsRev.Get()
				return a.settings.Autoplay
			}
			glassPill(iconInfinity, T("AutoPlay"), autoOn, a.npInk).Key("autoplay").
				Checked(autoOn).Tooltip(T("Similar music will keep playing")).
				OnClick(func() {
					a.settings.Autoplay = !a.settings.Autoplay
					a.settings.save()
					a.bumpSettings()
				})
		})
	})
}
