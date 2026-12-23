package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// The sidebar is Music's: the search field, the pages of Apple Music, then
// the listener's library and their playlists, which show once they are
// signed in, as Music has no library to show before.

// sidebarItem is an entry of the sidebar.
type sidebarItem struct {
	icon  *ui.SVG
	label string
	route route
}

// storeItems are the pages of Apple Music the sidebar opens.
func (a *app) storeItems() []sidebarItem {
	return []sidebarItem{
		{iconHome, T("Home"), route{page: pageHome}},
		{iconNew, T("New"), route{page: pageBrowse, id: music.PageNew}},
		{iconRadio, T("Radio"), route{page: pageBrowse, id: music.PageRadio}},
	}
}

// libraryItems are the pages of the listener's library.
func (a *app) libraryItems() []sidebarItem {
	return []sidebarItem{
		{iconClock, T("Recently Added"), route{page: pageBrowse, id: music.PageRecentlyAdded}},
		{iconMic, T("Artists"), route{page: pageBrowse, id: music.PageLibraryArtist}},
		{iconAlbumStack, T("Albums"), route{page: pageBrowse, id: a.libraryPage(music.PageLibraryAlbums)}},
		{iconNote, T("Songs"), route{page: pageBrowse, id: a.libraryPage(music.PageLibrarySongs)}},
		{iconVideo, T("Music Videos"), route{page: pageBrowse, id: music.PageLibraryVideos}},
		{iconForYou, T("Made for You"), route{page: pageBrowse, id: music.PageMadeForYou}},
	}
}

// hasLibrary reports whether the listener has a library to show: once they
// are signed in.
func (a *app) hasLibrary() bool {
	lib := a.library
	return lib.account != nil
}

func (a *app) sidebar() {
	// Under the window buttons where they sit over the sidebar, as the
	// traffic lights do; elsewhere, as close to the top as to the sides.
	tb := ui.Current().TitleBar()
	// Where nothing in it takes the press, the sidebar moves the window, as
	// the title bar it reaches up into would.
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Gap(4),
		s.Padding(func() s.Edges {
			top := float32(14)
			if tb.Get().Left > 0 {
				top = topBarHeightFor(tb) + 4
			}
			return s.Pad(top, 14, 14, 14)
		}),
	).DragWindow().Children(func() {
		a.searchField()

		nav := ui.ScrollView().Key("nav").TrackScroll(a.navScroll).Style(s.Grow(1), s.Margin(0, -6), s.Padding(0, 6), s.Gap(2))
		a.bars.attach(nav, "nav", a.navScroll, nil)
		a.navFade(nav)
		nav.Children(func() {
			for _, n := range a.storeItems() {
				a.navItem(n.icon, n.label, n.route)
			}
			ui.Show(func() bool {
				a.accountRev.Get()
				return a.hasLibrary()
			}, func() {
				a.sidebarGroup(T("Library"), a.libraryCollapsed, nil).Key("group-library")
				ui.Show(func() bool { return !a.libraryCollapsed.Get() }, func() {
					a.sidebarPins()
					for _, n := range a.libraryItems() {
						a.navItem(n.icon, n.label, n.route)
					}
				})
				a.sidebarPlaylists()
			})
		})

		a.accountRow()
	})
}

// navFadeHeight is how far the sidebar's list fades out at an edge it is
// scrolled away from.
const navFadeHeight = 12

// navFade fades nav, the sidebar's list, out at its edges where there is
// more of it beyond, rather than cut a row in half there.
func (a *app) navFade(nav ui.Element) {
	st := a.navScroll
	sz := nav.Size()
	ui.Effect(func() {
		h := sz.Get().Height
		y, maxY := st.Y(), st.MaxY()
		if h <= 2*navFadeHeight || maxY <= 0.5 {
			nav.Mask()
			return
		}
		black := s.RGB(0, 0, 0)
		edge := navFadeHeight / h
		top, bottom := black, black
		if y > 0.5 {
			top = s.Transparent
		}
		if y < maxY-0.5 {
			bottom = s.Transparent
		}
		nav.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: top, At: 0}, {Color: black, At: edge}, {Color: black, At: 1 - edge}, {Color: bottom, At: 1},
		}}})
	})
}

func (a *app) navItem(icon *ui.SVG, label string, r route) {
	p := appPalette
	// A list of the library is itself however it's sorted.
	selected := func() bool {
		if a.nowPlaying.Get() {
			return false
		}
		cur := a.route.Get()
		return cur.page == r.page && (cur.id == r.id || r.page == pageBrowse && sameLibraryPage(cur.id, r.id))
	}
	b := ui.ButtonBase().Key(label).Style(
		s.Height(32), s.Padding(0, 10, 0, 10), s.Gap(10), s.Radius(8),
		s.Align(s.Center), s.Justify(s.Start),
		s.Background(func() s.Color {
			if selected() {
				return p.press
			}
			return s.Transparent
		}),
		s.Hover(s.Background(p.hover)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: hoverFade}}),
	).FocusRing(false)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(17), s.Height(17), s.TextColor(p.accent))
		ui.Text(label).Style(
			s.FontSize(13.5),
			s.FontWeight(func() s.Weight {
				if selected() {
					return s.Semibold
				}
				return s.Medium
			}),
			s.TextColor(p.text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
		)
	})
	b.OnClick(func() {
		// Re-resolve library page route dynamically in case sort view changed.
		target := r
		if target.page == pageBrowse {
			if base, _ := music.ParseLibraryPage(target.id); base == music.PageLibraryAlbums || base == music.PageLibrarySongs {
				target.id = a.libraryPage(base)
			}
		}
		a.open(target)
	})
}

// sidebarGroup heads a group of the sidebar, as Music's do: its title opens
// and closes it, and add, if set, is a button beside it that makes one more.
func (a *app) sidebarGroup(title string, collapsed *ui.Signal[bool], add func()) ui.Element {
	p := appPalette
	return ui.Row().Style(s.Align(s.Center), s.Margin(16, 4, 4, 6)).Children(func() {
		hovered := ui.NewSignal(false)
		b := ui.ButtonBase().Key("toggle").Style(
			s.Grow(1), s.Height(24), s.Padding(0, 4, 0, 4), s.Gap(6), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Start),
			s.Hover(s.Background(p.hover)),
		).Role(ui.RoleDisclosure).Label(title).
			Expanded(func() bool { return !collapsed.Get() }).
			OnHover(hovered.Set).
			OnClick(func() {
				collapsed.Set(!collapsed.Peek())
			})
		b.Children(func() {
			ui.Text(title).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(p.faint), s.Grow(1))
			// The arrow shows under the pointer or closed, as Music's does.
			ui.Show(func() bool { return hovered.Get() || collapsed.Get() }, func() {
				ui.Icon(func() *ui.SVG {
					if collapsed.Get() {
						return iconForward
					}
					return iconDown
				}).Style(s.Width(12), s.Height(12), s.TextColor(p.faint))
			})
		})
		if add != nil {
			iconButton(iconPlus, 13, p.faint, T("New Playlist")).Key("add").
				Style(s.Width(26), s.Height(26), s.Radius(6)).
				OnClick(add)
		}
	})
}

// sidebarPlaylists is the group of the listener's playlists: all of them on
// a page, their favorite songs, then each of those they made, with a button
// to make one and a menu to rename them, and those they saved, with a menu
// to unsave them.
func (a *app) sidebarPlaylists() {
	a.sidebarGroup(T("Playlists"), a.mineCollapsed, func() { a.newPlaylist(nil) }).Key("group-playlists")
	ui.Show(func() bool { return !a.mineCollapsed.Get() }, func() {
		a.navItem(iconGrid, T("All Playlists"), route{page: pageBrowse, id: music.PageAllPlaylists})
		a.navItem(iconStar, T("Favorite Songs"), route{page: pageLiked})
		a.playlistRows(true)
		a.playlistRows(false)
	})
}

// playlistRows are the sidebar's rows of lists, the listener's own if mine.
func (a *app) playlistRows(mine bool) {
	p := appPalette
	type sidebarPlaylistItem struct {
		id       string
		name     string
		imageURL string
		fixed    bool
	}
	items := func() []sidebarPlaylistItem {
		a.mineRev.Get()
		a.inLibRev.Get()
		if mine {
			out := make([]sidebarPlaylistItem, len(a.mine))
			for i := range a.mine {
				pl := &a.mine[i]
				out[i] = sidebarPlaylistItem{id: pl.ID, name: pl.Name, imageURL: pl.ImageURL, fixed: pl.Fixed}
			}
			return out
		}
		var out []sidebarPlaylistItem
		for i := range a.saved {
			pl := &a.saved[i]
			if a.isSaved(pl) {
				out = append(out, sidebarPlaylistItem{id: pl.ID, name: pl.Name, imageURL: pl.ImageURL, fixed: pl.Fixed})
			}
		}
		return out
	}
	ui.For(items, func(it sidebarPlaylistItem) string { return it.id }, func(it sidebarPlaylistItem) {
		selected := func() bool {
			if a.nowPlaying.Get() {
				return false
			}
			cur := a.route.Get()
			return cur.page == pagePlaylist && cur.id == it.id
		}
		// Its name starts where the pages' names above do: 8+22+7 is
		// navItem's 10+17+10.
		b := ui.ButtonBase().Key(it.id).Style(
			s.Height(32), s.Padding(0, 8, 0, 8), s.Gap(7), s.Radius(8),
			s.Align(s.Center), s.Justify(s.Start),
			s.Background(func() s.Color {
				if selected() {
					return p.press
				}
				return s.Transparent
			}),
			s.Hover(s.Background(p.hover)),
			ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: hoverFade}}),
		).FocusRing(false).Label(it.name)
		b.Children(func() {
			a.cover(it.imageURL, 80, 22, 4)
			ui.Text(it.name).Style(s.FontSize(13), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		})
		switch {
		case mine && it.fixed:
		case mine:
			b.ContextMenu(func(m *ui.Menu) {
				for i := range a.mine {
					if a.mine[i].ID == it.id {
						pl := a.mine[i]
						a.playlistMenu(m, &pl)
						return
					}
				}
			})
		case !mine:
			b.ContextMenu(func(m *ui.Menu) {
				m.Item(T("Delete From Library")).OnClick(func() {
					a.setInLibrary(music.ItemPlaylist, it.id, false)
				})
			})
		}
		b.OnClick(func() {
			a.open(route{page: pagePlaylist, id: it.id})
		})
	})
}

// sidebarPins heads the library with what the listener pinned: a row that
// opens and closes them, using the same trailing disclosure chevron as
// sidebarGroup, and under it a row of each, set in from the pages' rows.
func (a *app) sidebarPins() {
	p := appPalette
	hasPins := func() bool {
		a.pinsRev.Get()
		return len(a.library.pins) > 0
	}
	ui.Show(hasPins, func() {
		hovered := ui.NewSignal(false)
		b := ui.ButtonBase().Key("toggle-pins").Style(
			s.Height(32), s.Padding(0, 10, 0, 10), s.Gap(10), s.Radius(8),
			s.Align(s.Center), s.Justify(s.Start),
			s.Background(s.Transparent),
			s.Hover(s.Background(p.hover)),
			ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: hoverFade}}),
		).FocusRing(false).Role(ui.RoleDisclosure).Label(T("Pinned")).
			Expanded(func() bool { return !a.pinsCollapsed.Get() }).
			OnHover(hovered.Set).
			OnClick(func() {
				a.pinsCollapsed.Set(!a.pinsCollapsed.Peek())
			})
		b.Children(func() {
			ui.Icon(iconPin).Style(s.Width(17), s.Height(17), s.TextColor(p.accent))
			ui.Text(T("Pinned")).Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(p.text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			// Match sidebarGroup: show the trailing chevron on hover or while closed.
			ui.Show(func() bool { return hovered.Get() || a.pinsCollapsed.Get() }, func() {
				ui.Icon(func() *ui.SVG {
					if a.pinsCollapsed.Get() {
						return iconForward
					}
					return iconDown
				}).Style(s.Width(12), s.Height(12), s.TextColor(p.faint))
			})
		})

		ui.Show(func() bool { return !a.pinsCollapsed.Get() }, func() {
			// A list, for the pins to be dragged to another place, as Music's are.
			pinsFn := func() []music.Item {
				a.pinsRev.Get()
				return a.library.pins
			}
			ui.List(pinsFn, func(it music.Item) string { return pinKey(&it) }, func(it music.Item, _ ui.ListRow) {
				itCopy := it
				r, ok := pinRoute(&itCopy)
				selected := func() bool {
					if !ok || a.nowPlaying.Get() {
						return false
					}
					cur := a.route.Get()
					return cur.page == r.page && cur.id == r.id
				}
				// Set in from the pages' rows above, as Music's are: the cover
				// where their icons end, the name a little past theirs.
				row := ui.ButtonBase().Key(pinKey(&itCopy)).Style(
					s.Height(32), s.Padding(0, 18, 0, 18), s.Gap(8), s.Radius(8),
					s.Align(s.Center), s.Justify(s.Start),
					s.Background(func() s.Color {
						if selected() {
							return p.press
						}
						return s.Transparent
					}),
					s.Hover(s.Background(p.hover)),
					ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: hoverFade}}),
				).FocusRing(false).Label(itCopy.Title)
				row.Children(func() {
					radius := float32(4)
					if itCopy.Kind == music.ItemArtist {
						radius = 11
					}
					a.cover(itCopy.ImageURL, 80, 22, radius)
					ui.Text(itCopy.Title).Style(s.FontSize(13), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				})
				if menu := a.itemMenu(&itCopy); menu != nil {
					row.ContextMenu(menu)
				}
				if ok {
					row.OnClick(func() { a.open(r) })
				}
			}).Reorder(func(rows []int, to int) {
				if len(rows) == 1 {
					a.movePin(rows[0], to)
				}
			}).RowHeight(32).Style(
				s.Height(func() s.Length {
					a.pinsRev.Get()
					n := len(a.library.pins)
					return s.Px(float32(n)*32 + float32(max(n-1, 0))*2)
				}),
				s.Gap(2), s.NoShrink(true),
			).Key("list").TrackScroll(a.pinScroll)
		})
	})
}

// pinKey is what a pin is known by among them, as it moves.
func pinKey(it *music.Item) string {
	if it.Pin != nil {
		return it.Pin.ID
	}
	return it.Kind + ":" + it.ID
}

// pinRoute is the page a pin opens, as the web player's do: an album, a
// playlist or an artist its own, and a song or a video the album it's on.
func pinRoute(it *music.Item) (route, bool) {
	switch it.Kind {
	case music.ItemAlbum:
		return route{page: pageAlbum, id: itemID(it, it.Album != nil, func() string { return it.Album.ID })}, true
	case music.ItemPlaylist:
		return route{page: pagePlaylist, id: itemID(it, it.Playlist != nil, func() string { return it.Playlist.ID })}, true
	case music.ItemArtist:
		if it.Page != "" {
			return route{page: pageBrowse, id: it.Page}, true
		}
		return route{page: pageArtist, id: itemID(it, it.Artist != nil, func() string { return it.Artist.ID })}, true
	case music.ItemSong, music.ItemVideo:
		if it.Track != nil && it.Track.Album.ID != "" {
			return route{page: pageAlbum, id: it.Track.Album.ID}, true
		}
	}
	return route{}, false
}
