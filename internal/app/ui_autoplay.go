package app

import (
	"log"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// AutoPlay goes on with music like what played once the queue ends, as Apple
// Music's does. Its candidates are lined up apart from the queue as soon as
// AutoPlay is on, and dropped if it is turned off, except under repeat or
// while a station plays.

// autoplayFrom is how many of the last songs queued autoplay goes on from.
const autoplayFrom = 5

// station is the name of the station playing, as the player knows it, or "".
func (a *app) station() string { return a.pl.Radio() }

// autoplay gives the player songs like the last ones lined up, if AutoPlay is
// on.
func (a *app) autoplay(got func([]music.Track)) bool {
	tr := a.pl.Current()
	if tr == nil || !a.settings.Autoplay {
		return false
	}
	var ids []string
	add := func(id string) {
		if id != "" && len(ids) < autoplayFrom {
			ids = append([]string{id}, ids...)
		}
	}
	ap := a.pl.AutoplayQueue()
	for i := len(ap) - 1; i >= 0 && len(ids) < autoplayFrom; i-- {
		add(ap[i].ID)
	}
	order, _ := a.pl.PlayOrder()
	queue := a.pl.Queue()
	for i := len(order) - 1; i >= 0 && len(ids) < autoplayFrom; i-- {
		add(queue[order[i]].ID)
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
			glassPill(nil, T("Clear"), nil, a.npInk).Key("clear").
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
					a.pl.SyncAutoplay()
				})
		})
	})
}

// autoplayHead introduces the AutoPlay candidates under the queue controls,
// with a quiet loading label while the first batch is on its way.
func (a *app) autoplayHead() {
	ui.Row().Key("autoplay-head").Style(s.Padding(14, 10, 6, 10), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(T("Similar music will keep playing")).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(white.Alpha(0.45)))
		ui.Show(func() bool {
			a.playRev.Get()
			return a.pl.AutoplayLoading() && len(a.pl.AutoplayQueue()) == 0
		}, func() {
			ui.Spacer()
			ui.Text(T("Loading…")).Style(s.FontSize(12), s.TextColor(white.Alpha(0.35)))
		})
	})
}
