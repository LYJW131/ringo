package app

import (
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/i18n"
	"ringo/internal/music"
	"ringo/internal/player"
)

const pagePad = 40

// columnsFor returns how many cards of at least min DIPs fit across a window of width w.
func columnsFor(w, min float32) int {
	inner := w - sidebarWidth - 2*pagePad
	return max(2, int((inner+20)/(min+20)))
}

// columns returns how many cards of at least min DIPs fit across the page.
func (a *app) columns(min float32) int {
	return columnsFor(ui.Current().Size().Peek().Width, min)
}

func (a *app) heading(title, sub string) {
	ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
		if sub != "" {
			ui.Text(sub).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(appPalette.muted), style.LetterSpacing(0.4))
		}
		ui.Text(title).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6))
	})
}

func (a *app) section(title string) ui.Element {
	return ui.Text(title).Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3), style.Margin(34, 0, 14, 0))
}

// homePage is what the source makes up itself, if it does; else what it played
// lately and its playlists; else, with nothing yet, a way to get started.
func (a *app) homePage() {
	type homePageKey struct {
		browse     bool
		loading    bool
		nothing    bool
		homeErr    string
		homeRev    int
		accountRev int
		mineRev    int
	}
	ui.DynamicOn(func() homePageKey {
		hRev := a.homeRev.Get()
		lib := a.library
		if lib.home != nil && len(lib.home.Sections) > 0 {
			// Once the source's browse Home is mounted, keep browseRows alive
			// across accountRev/mineRev/homeRev ticks; browseRows updates its
			// own virtualized list reactively.
			return homePageKey{browse: true}
		}
		accRev := a.accountRev.Get()
		mRev := a.mineRev.Get()
		loading := lib.homeLoading || !lib.started || lib.accountUnknown()
		nothing := len(lib.recent) == 0 && len(lib.mine) == 0 && len(lib.saved) == 0 || loading
		return homePageKey{
			loading:    loading,
			nothing:    nothing,
			homeErr:    lib.homeErr,
			homeRev:    hRev,
			accountRev: accRev,
			mineRev:    mRev,
		}
	}, func(hk homePageKey) {
		lib := a.library
		if hk.browse {
			a.browseRows(func() *music.Browse {
				a.homeRev.Get()
				return a.library.home
			}, "", func(*music.Browse) { a.heading(T("Home"), "") }, nil)
			return
		}
		loading := hk.loading
		// None of this shows until Home is known to have nothing: the playlists,
		// loaded first, would show here, then make way.
		nothing := hk.nothing
		if !loading && lib.homeErr != "" {
			a.centered(lib.homeErr, func() { a.loadHome() })
			return
		}
		if nothing && !loading {
			a.emptyHome()
			return
		}
		sz := ui.Current().Size()
		scroll := ui.ScrollView().Key(a.route.Peek()).TrackScroll(a.pageScroll).Style(
			style.Grow(1),
			style.Dynamic(func() style.Attr {
				a.playRev.Get()
				top, bottom := a.insets()
				return style.Padding(top+pageGap, pagePad-12, bottom+48, pagePad-12)
			}),
		)
		top, bottom := a.insets()
		scroll.ScrollbarInsets(style.Pad(top, 0, bottom, 0))
		a.watchPageEdges(a.pageScroll)
		a.pageBars(scroll, a.pageScroll, nil)
		scroll.Children(func() {
			a.startMark()
			ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.heading(T("Home"), "") })
			if nothing {
				a.homeSkeleton(a.pageShimmer())
				a.endMark()
				return
			}
			if len(lib.recent) > 0 {
				ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.section(T("Recently Played")).Style(style.Margin(0, 0, 8, 0)) })
				recent := lib.recent[:min(len(lib.recent), 8)]
				for i := range recent {
					a.trackRow(recent, i, true, "")
				}
			}
			lists := append(append([]music.Playlist(nil), lib.mine...), lib.saved...)
			if len(lists) > 0 {
				ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
					a.section(T("Playlists"))
					ui.Box().Style(
						style.Dynamic(func() style.Attr {
							return style.Columns(style.Repeat(columnsFor(sz.Get().Width, 168), style.Fr(1)))
						}),
						style.GapX(20), style.GapY(28),
					).Children(func() {
						for i := range lists {
							a.playlistCard(&lists[i]).Key(lists[i].ID)
						}
					})
				})
			}
			a.endMark()
		})
	})
}

// emptyHome invites the listener to do what gets the source going: under
// the app's mark, to sign in, which is all Home is without them.
func (a *app) emptyHome() {
	p := appPalette
	lib := a.library
	ui.Column().Key("empty-home").Style(
		style.Grow(1),
		style.Dynamic(func() style.Attr {
			a.playRev.Get()
			top, bottom := a.insets()
			return style.Padding(top, 40, bottom, 40)
		}),
		style.Align(style.Center), style.Justify(style.Center),
	).Children(func() {
		if !lib.signedOut() {
			a.vacant(glyphNote, T("Nothing here yet"), T("Search for something to play."), nil)
			return
		}
		a.vacant(markRingo, Tf("Sign in to %s", lib.name()),
			T("Your library and playlists show here once you sign in."), func() {
				pillButton(iconUser, T("Sign In"), p.accent, p.onAccent).Key("sign-in").OnClick(func() {
					a.promptSignIn()
				})
			})
	})
}

// playlistCard is a square cover with the playlist's name below: it lifts
// under the pointer, where a play button shows on it.
func (a *app) playlistCard(pl *music.Playlist) ui.Element {
	id := pl.ID
	return a.coverCard(pl.Name, pl.ImageURL, playlistMoving(pl), playlistLine(pl), a.playlistPlay(id), func() {
		a.open(route{page: pagePlaylist, id: id})
	})
}

// playlistLine is what a playlist's card says under its name: how many songs
// it has and who made it, as strangers' playlists are told apart by their
// makers.
func playlistLine(pl *music.Playlist) string {
	var meta []string
	if pl.TrackCount > 0 {
		meta = append(meta, i18n.Songs(pl.TrackCount))
	}
	if pl.Owner != "" {
		meta = append(meta, pl.Owner)
	}
	return strings.Join(meta, " · ")
}

// coverCard is a playlist's card, or a show's or a station's: its cover over
// its name and a line under that. The button on the cover, if there's something
// for it to do, does play; clicking the rest runs onClick.
func (a *app) coverCard(name, cover string, mv moving, sub string, play *coverPlay, onClick func()) ui.Element {
	return a.coverCardWith(name, cover, mv, iconNote, sub, play, onClick)
}

// coverCardWith is a card that shows icon if there's no cover to show, as a
// source needn't have one.
func (a *app) coverCardWith(name, cover string, mv moving, icon *ui.SVG, sub string, play *coverPlay, onClick func()) ui.Element {
	p := appPalette
	hovered := ui.NewSignal(false)
	// From the top: a grid stretches the cards of a row as tall as the
	// tallest, whose name or line under it takes two lines.
	card := ui.ButtonBase().Style(
		style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch), style.Justify(style.Start),
	).FocusRing(false).Label(name).OnHover(hovered.Set)
	if onClick != nil {
		card.OnClick(onClick)
	}
	card.Children(func() {
		art := ui.Box().Style(
			style.AspectRatio(1), style.Radius(10),
			style.Shadow(func() style.BoxShadow {
				if hovered.Get() {
					return style.BoxShadow{Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}
				}
				return style.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}
			}),
			style.Y(func() float32 {
				if hovered.Get() {
					return -3
				}
				return 0
			}),
			ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}),
		)
		art.Children(func() {
			a.coverFillWith(cover, mv, 400, 10, icon)
			if play != nil {
				a.coverPlayButton(hovered, play)
			}
		})
		ui.Text(name).Style(style.FontSize(13), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.35))
		if sub != "" {
			ui.Text(sub).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Margin(-6, 0, 0, 0))
		}
	})
	return card
}

// coverFill fills its parent with a cover, its corners rounded by radius.
// The cover rounds itself rather than its parent clipping it: a clip moved
// by a transform, as a card lifting under the pointer, is drawn on the CPU.
func (a *app) coverFill(url string, mv moving, px int, radius float32) {
	a.coverFillWith(url, mv, px, radius, iconNote)
}

// coverFillWith is coverFill showing icon in the cover's place until it
// comes, or for good where there's none. Over it, the cover of mv plays
// moving where it moves, if it is a large one (motionLeast); as a page's
// head, one asked for as large as that is (px over 400).
func (a *app) coverFillWith(url string, mv moving, px int, radius float32, icon *ui.SVG) {
	key := sized(url, px)
	if key == "" {
		box := ui.Box().Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
			style.Radius(radius),
			style.Background(appPalette.blank),
		)
		box.Children(func() {
			a.blankIconStatic(icon)
			if px >= motionLeast {
				size := motionSquare
				if px > 400 {
					size = motionHead
				}
				a.motionOver(box, mv, float32(px)/2, float32(px)/2, size, radius)
			}
		})
		return
	}
	sig := a.art.signal(key)
	getBmp := func() *ui.Bitmap {
		if sig != nil {
			sig.Get()
		}
		return bitmap(a.art.get(key, false))
	}
	in := artIn(getBmp)
	box := ui.Box().Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Radius(radius),
		style.Background(func() style.Color {
			if in.Get() < 1 {
				return appPalette.blank
			}
			return style.Transparent
		}),
	)
	box.Children(func() {
		ui.Show(func() bool { return in.Get() < 1 }, func() {
			a.blankIcon(icon, func() float32 { return clamp01(1 - in.Get()) })
		})
		ui.Show(func() bool { return getBmp() != nil }, func() {
			ui.Image(func() ui.ImageSource { return getBmp() }).Fit(ui.Cover).Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Radius(radius),
				ui.LiveOpacity(in),
			)
		})
		if px >= motionLeast {
			size := motionSquare
			if px > 400 {
				size = motionHead
			}
			a.motionOver(box, mv, float32(px)/2, float32(px)/2, size, radius)
		}
	})
}

// blankIcon is icon in the middle of a picture's place, a third as wide, as
// far shown as shown.
func (a *app) blankIcon(icon *ui.SVG, shown func() float32) {
	ui.Row().Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Justify(style.Center), style.Align(style.Center),
	).IgnoreInput(true).Children(func() {
		ui.Icon(icon).Style(
			style.Width(style.Percent(30)), style.AspectRatio(1),
			style.TextColor(appPalette.faint),
			ui.LiveOpacity(shown),
		)
	})
}

func (a *app) blankIconStatic(icon *ui.SVG) {
	ui.Row().Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Justify(style.Center), style.Align(style.Center),
	).IgnoreInput(true).Children(func() {
		ui.Icon(icon).Style(
			style.Width(style.Percent(30)), style.AspectRatio(1),
			style.TextColor(appPalette.faint),
		)
	})
}

// coverPlayButton plays a playlist or a show from its card, without
// opening it.
func (a *app) coverPlayButton(shown ui.Reader[bool], cp *coverPlay) {
	white := style.RGB(255, 255, 255)
	selfHover := ui.NewSignal(false)
	waits := func() bool {
		a.playRev.Get()
		a.radioStarting.Get()
		return cp.waits != nil && cp.waits()
	}
	visible := func() bool {
		return shown.Get() || selfHover.Get() || waits()
	}
	opacity := ui.AnimateTo(func() float32 {
		if visible() {
			return 1
		}
		return 0
	}, ui.Snappy)
	scale := ui.AnimateTo(func() float32 {
		if selfHover.Get() {
			return 1.05
		}
		if visible() {
			return 1
		}
		return 0.8
	}, ui.Snappy)
	yOff := ui.AnimateTo(func() float32 {
		if visible() {
			return 0
		}
		return 6
	}, ui.Snappy)

	b := ui.ButtonBase().Key("play").Style(
		style.Position(style.Absolute), style.Bottom(10), style.Right(10),
		style.Width(38), style.Height(38), style.Radius(999),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(appPalette.accent), style.TextColor(white),
		style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: style.RGBA(0, 0, 0, 0.3)}),
		style.Invisible(func() bool { return !visible() && opacity.Get() < 0.01 }),
		ui.LiveOpacity(opacity),
		ui.LivePose(func() style.Transform {
			return style.Transform{Scale: scale.Get(), Y: yOff.Get()}
		}),
	).Label(T("Play")).FocusRing(false).OnHover(selfHover.Set)

	b.Children(func() {
		ui.Show(waits, func() {
			ui.Spinner().Style(style.FontSize(16), style.TextColor(white))
		}, func() {
			ui.Icon(iconPlay).Style(style.Width(15), style.Height(15), style.Margin(0, 0, 0, 2))
		})
	})
	if cp.ahead != nil {
		aheadOnHover(func() bool { return shown.Get() || selfHover.Get() }, cp.ahead)
	}
	b.OnClick(func() {
		cp.play()
	})
}

// What a cover's play button plays is loaded as the pointer rests on the
// cover for aheadAfter, and with it the source gets its first songs ready
// (applemusic's prefetch.go): the button is then a click away, and the song
// a moment, where a song nobody played yet would wait seconds for its keys.
// Passing over covers on the way elsewhere loads nothing.
const aheadAfter = 200 * time.Millisecond

// aheadOnHover calls ahead once on has been true for aheadAfter, and
// again after it has been false.
func aheadOnHover(on func() bool, ahead func()) {
	c := ui.Current()
	var cancel func()
	ui.Watch(on, func(in, _ bool) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if in {
			cancel = c.After(aheadAfter, func() {
				cancel = nil
				ahead()
			})
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	})
}

var accentLinkHover = style.LightDark(
	lightPalette.accent.Mix(lightPalette.text, 0.3),
	darkPalette.accent.Mix(darkPalette.text, 0.3),
)

func playlistFingerprint(pl *music.Playlist) uint64 {
	if pl == nil {
		return 0
	}
	h := fnv.New64a()
	write := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	write(pl.Name)
	write(pl.Description)
	write(pl.ImageURL)
	write(pl.Owner)
	write(pl.Modified)
	write(pl.VideoURL)
	for i := range pl.Tracks {
		write(pl.Tracks[i].ID)
	}
	for i := range pl.Sections {
		write(pl.Sections[i].Title)
	}
	return h.Sum64()
}

// playlistPage shows a playlist as Apple Music does: its header, its songs
// in a table of their titles, artists, albums and lengths, and its sections
// after them.
func (a *app) playlistPage() {
	id := a.route.Peek().id
	sz := ui.Current().Size()
	type playlistPageKey struct {
		pl      *music.Playlist
		loading bool
		err     string
		tracks  int
		secs    int
		hash    uint64
	}
	ui.DynamicOn(func() playlistPageKey {
		a.detailRev.Get()
		pl := a.playlists[id]
		if pl == nil {
			return playlistPageKey{loading: a.loadingPl[id], err: a.plErr[id]}
		}
		return playlistPageKey{
			pl:      pl,
			loading: a.loadingPl[id],
			err:     a.plErr[id],
			tracks:  len(pl.Tracks),
			secs:    len(pl.Sections),
			hash:    playlistFingerprint(pl),
		}
	}, func(_ playlistPageKey) {
		pl := a.playlists[id]
		if pl == nil {
			if !a.loadingPl[id] {
				a.centered(a.plErr[id], func() { a.loadPlaylist(id, false) })
				return
			}
			a.playlistSkeleton(a.pageShimmer())
			return
		}
		type plRowKey struct {
			kind int // 0=header, 1=cols, 2=track/empty, 3=shelf
			idx  int
		}
		type plRowItem struct {
			key plRowKey
			sig uint64
		}
		songs := max(len(pl.Tracks), 1)
		var curShelves []browseRow
		var curWidth float32
		itemsFn := func() []plRowItem {
			w := sz.Get().Width
			var shelves []browseRow
			if len(pl.Sections) > 0 {
				shelves = a.shelfRowsFor(pl.Sections, w)
			}
			curShelves, curWidth = shelves, w
			items := make([]plRowItem, 2+songs+len(shelves))
			items[0] = plRowItem{key: plRowKey{kind: 0}}
			items[1] = plRowItem{key: plRowKey{kind: 1}}
			for i := range songs {
				items[2+i] = plRowItem{key: plRowKey{kind: 2, idx: i}}
			}
			for i, r := range shelves {
				items[2+songs+i] = plRowItem{
					key: plRowKey{kind: 3, idx: i},
					sig: browseRowSig(pl.Sections, r, w),
				}
			}
			return items
		}
		detailListDynamic(a, itemsFn, func(it plRowItem) plRowKey { return it.key }, pl.Colors, func(it plRowItem, _, _ bool) {
			switch it.key.kind {
			case 0:
				a.playlistHeader(pl)
			case 1:
				a.playlistColumns()
			case 2:
				if len(pl.Tracks) == 0 {
					a.empty(glyphNote, T("Empty Playlist"), detailCover+90)
					return
				}
				a.playlistRow(pl.Tracks, it.key.idx, pl.ID)
			default:
				a.sectionsRow(pl.Sections, curShelves, it.key.idx, curWidth)
			}
		})
	})
}

func (a *app) playlistHeader(pl *music.Playlist) {
	p := appPalette
	lines := func() {
		a.detailTitle(pl.Name, false)
		if pl.Owner != "" {
			ui.RichText(func() {
				if pl.OwnerPage != "" {
					a.link(pl.Owner, p.accent, accentLinkHover, route{page: pageBrowse, id: pl.OwnerPage}).Key("owner")
				} else {
					ui.Text(pl.Owner)
				}
			}).Style(style.FontSize(22), style.TextColor(p.accent), style.MaxLines(1))
		}
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.GapY(5), style.Align(style.Center), style.Margin(4, 0, 0, 0)).Children(func() {
			if u := updated(pl.Modified, time.Now()); u != "" {
				ui.Text(u).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true))
			}
			a.traitBadges(pl.Traits, p.muted)
		})
	}
	a.detailHeader(pl.ImageURL, playlistMoving(pl), lines, pl.Description, pl.Tracks, func(compact bool) {
		ui.Show(func() bool {
			a.mineRev.Get()
			return !pl.Mine && !pl.Fixed && !a.ownList(pl.ID)
		}, func() {
			a.libraryButton(music.ItemPlaylist, pl.ID, func() bool {
				a.mineRev.Get()
				return pl.Saved || a.isSaved(pl)
			}, pl.Favorite, compact)
		})
		a.moreButton(a.playlistItemsOf(*pl))
	})
}

// playlistWide reports whether a playlist's table has room for its albums
// and artists in columns of their own.
func (a *app) playlistWide() bool {
	return a.shelfMetrics().inner > 760
}

// playlistColumns heads a playlist's table: Song, Artist, Album and Time.
func (a *app) playlistColumns() {
	p := appPalette
	ui.Row().Style(
		style.Height(30), style.Margin(0, 12), style.Padding(0, 8, 0, 8), style.Gap(12),
		style.Align(style.Center), style.BorderColor(p.hairline), style.BorderWidth(0, 0, 0.5, 0),
	).Children(func() {
		head := func(label string, extra ...style.Attr) {
			attrs := append([]style.Attr{style.FontSize(11.5), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true)}, extra...)
			ui.Text(label).Style(attrs...)
		}
		head(T("Song"), style.Grow(3), style.Basis(0), style.MinWidth(0))
		ui.Show(func() bool { return a.playlistWide() }, func() {
			head(T("Artist"), style.Grow(2), style.Basis(0), style.MinWidth(0))
			head(T("Album"), style.Grow(2), style.Basis(0), style.MinWidth(0))
		})
		ui.Box().Style(style.Width(30))
		head(T("Time"), style.Width(44), style.TextAlign(style.End))
		ui.Box().Style(style.Width(30))
	})
}

// rowHoverTransition fades in what a song's row shows under the pointer, its
// cover's play button and its star, and fades it out, as its background does.
var rowHoverTransition = &ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 100 * time.Millisecond}}

// playlistRow is song i of a playlist's table, pid: its cover, title,
// artists, album, length and menu. A click plays the playlist from it.
func (a *app) playlistRow(tracks []music.Track, i int, pid string) {
	p := appPalette
	tr := &tracks[i]
	hovered := ui.NewSignal(false)
	playing := func() bool {
		a.playRev.Get()
		return sameTrack(a.pl.Current(), tr)
	}
	attrs := []style.Attr{
		style.Height(52), style.Margin(0, 12), style.Padding(0, 8, 0, 8), style.Gap(12), style.Radius(6), style.Align(style.Center),
		style.Background(style.Transparent),
		style.Hover(style.Background(p.hover)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 100 * time.Millisecond}}),
	}
	if tr.Unavailable {
		attrs = append(attrs, ui.LiveOpacity(0.42))
	}
	row := ui.ButtonBase().Key(tr.ID).Style(attrs...).
		FocusRing(false).Label(tr.Name).ContextMenu(a.songItems(tr, pid)).
		OnHover(hovered.Set).
		OnClick(func() { a.playRow(tracks, i) })
	a.wantLike(tr)
	row.Children(func() {
		if i > 0 {
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(8), style.Right(8), style.Height(0.5), style.Background(p.hairline))
		}
		ui.Row().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(40), style.Height(40), style.NoShrink(true)).Children(func() {
				a.cover(tr.Album.ImageURL, 96, 40, 4)
				ui.Show(func() bool { return playing() || hovered.Get() && !tr.Unavailable }, func() {
					ui.Box().Key("cover-shade").Style(
						style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
						style.Radius(4), style.Align(style.Center), style.Justify(style.Center),
						style.Background(style.RGBA(0, 0, 0, 0.4)),
						style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)),
						ui.Animate(rowHoverTransition),
					).Children(func() {
						ui.Show(playing, func() {
							a.nowPlayingBarsIn(white)
						}, func() {
							ui.Icon(iconPlay).Style(style.Width(13), style.Height(13), style.TextColor(white))
						})
					})
				})
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Text(tr.Name).Style(
						style.FontSize(13.5),
						style.TextColor(func() style.Color {
							if playing() {
								return p.accent
							}
							return p.text
						}),
						style.SingleLine(true), style.Shrink(1), style.MinWidth(0),
					)
					if tr.Explicit {
						a.explicitMark()
					}
				})
				ui.Show(func() bool { return !a.playlistWide() }, func() {
					a.artistLinks(tr, p.muted, p.text).Style(style.FontSize(12.5), style.SingleLine(true))
				})
			})
		})
		ui.Show(func() bool { return a.playlistWide() }, func() {
			a.artistLinks(tr, p.muted, p.text).Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.FontSize(13), style.SingleLine(true))
			ui.RichText(func() {
				if tr.Album.ID == "" {
					ui.Text(tr.Album.Name)
				} else {
					a.link(tr.Album.Name, p.muted, p.text, route{page: pageAlbum, id: tr.Album.ID}).Key("album")
				}
			}).Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
		})
		ui.Box().Style(style.Width(30), style.Height(30), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Show(func() bool {
				a.likesRev.Get()
				return a.isLiked(tr) || hovered.Get()
			}, func() {
				ui.Box().Key("like-in").Style(
					style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)),
					ui.Animate(rowHoverTransition),
				).Children(func() {
					a.likeButton(tr, 14, p.muted).Key("like")
				})
			})
		})
		ui.Text(clock(tr.Length())).Style(style.FontSize(13), style.FontFeatures("tnum"), style.TextColor(p.muted), style.Width(44), style.TextAlign(style.End))
		a.songMenuIn(tr, pid, 15, p.muted).Key("menu").Style(style.Margin(0, -6, 0, 0))
	})
}

// playButtons are the buttons of a page that play what it lists, in order or
// shuffled. tight, Shuffle is its icon alone, where a header hasn't the room
// for its word.
func (a *app) playButtons(tracks []music.Track, tight bool) {
	p := appPalette
	pillButton(iconPlay, T("Play"), p.accent, p.onAccent).Key("play").OnClick(func() {
		if a.pl.Shuffle() {
			a.pl.ToggleShuffle()
		}
		a.pl.PlayQueue(tracks, firstPlayable(tracks), a.pageOrigin())
	})
	var shuffle ui.Element
	if tight {
		shuffle = a.roundHeaderButton(T("Shuffle")).Key("shuffle")
		shuffle.Tooltip(T("Shuffle")).Children(func() { ui.Icon(iconShuffle).Style(style.Width(14), style.Height(14)) })
	} else {
		shuffle = a.quietPill(iconShuffle, T("Shuffle")).Key("shuffle")
	}
	shuffle.OnClick(func() {
		a.pl.PlayShuffled(tracks, a.pageOrigin())
	})
}

// likedPage lists the songs the listener likes, loaded a page at a time.
func (a *app) likedPage() {
	c := ui.Current()
	type likedStateKey struct {
		loaded bool
		err    string
	}
	ui.DynamicOn(func() likedStateKey {
		a.detailRev.Get()
		lib := a.library
		return likedStateKey{loaded: lib.likedPaged.loaded, err: lib.likedPaged.err}
	}, func(st likedStateKey) {
		lib := a.library
		header := func() {
			p := appPalette
			// In from the page's edge as a playlist's header is.
			ui.Row().Style(style.Gap(28), style.Align(style.End), style.Margin(0, 12, 26, 12)).Children(func() {
				ui.Box().Style(
					style.Width(212), style.Height(212), style.Radius(14),
					style.Align(style.Center), style.Justify(style.Center),
					style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade}),
					style.TextColor(white),
					ui.GradientFill(ui.LinearGradient{Angle: 135, Oklab: true, From: style.Oklch(0.72, 0.17, 10), To: style.Oklch(0.58, 0.22, 350)}),
				).Children(func() { ui.Icon(iconStarFill).Style(style.Width(84), style.Height(84)) })
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
					ui.Text(T("Playlist")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
					ui.Text(T("Favorite Songs")).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6))
					ui.Show(func() bool {
						a.detailRev.Get()
						return a.library.likedPaged.loaded
					}, func() {
						ui.Text(func() string {
							a.detailRev.Get()
							a.likesRev.Get()
							return i18n.Songs(len(a.library.likedList))
						}).Style(style.FontSize(13), style.TextColor(p.muted))
					})
					ui.Show(func() bool {
						a.detailRev.Get()
						a.likesRev.Get()
						return len(a.library.likedList) > 0
					}, func() {
						ui.Row().Style(style.Gap(10), style.Margin(10, 0, 0, 0)).Children(func() {
							a.playButtonsFn(func() []music.Track { return a.library.likedList }, false)
						})
					})
				})
			})
		}
		if !st.loaded {
			if st.err != "" {
				a.centered(st.err, func() { a.loadLikedPage() })
				return
			}
			a.trackSkeleton(a.pageShimmer(), true, header)
			return
		}
		type likedRowKey struct {
			kind int // 0=header, 1=track, 2=pending, 3=foot
			id   string
			idx  int
		}
		type likedRowItem struct {
			key likedRowKey
			idx int
			end bool
		}
		var curTracks []music.Track
		var curRows int
		itemsFn := func() []likedRowItem {
			a.detailRev.Get()
			a.likesRev.Get()
			tracks := a.library.likedList
			curTracks = tracks
			pending := a.likedPending()
			foot := pending == 0
			total := 1 + len(tracks) + pending
			if foot {
				total++
			}
			curRows = total
			items := make([]likedRowItem, total)
			items[0] = likedRowItem{key: likedRowKey{kind: 0}, end: total == 1}
			pos := 1
			for i := range tracks {
				items[pos] = likedRowItem{
					key: likedRowKey{kind: 1, id: tracks[i].ID, idx: i},
					idx: i,
					end: pos == total-1,
				}
				pos++
			}
			for i := range pending {
				items[pos] = likedRowItem{
					key: likedRowKey{kind: 2, idx: i},
					idx: len(tracks) + i,
					end: pos == total-1,
				}
				pos++
			}
			if foot {
				items[pos] = likedRowItem{key: likedRowKey{kind: 3}, end: true}
			}
			return items
		}
		sh := a.rowShimmer()
		list := ui.List(itemsFn, func(it likedRowItem) likedRowKey { return it.key }, func(it likedRowItem, _ ui.ListRow) {
			switch it.key.kind {
			case 0:
				ui.Column().Children(func() {
					a.startMark()
					header()
				})
			case 1:
				ui.Column().Children(func() {
					if it.idx < len(curTracks) {
						id := curTracks[it.idx].ID
						idx := it.idx
						a.trackRowLive(curTracks, idx, true, "", func() ([]music.Track, int) {
							return resolveTrack(a.library.likedList, id, idx)
						})
					}
					if it.end {
						a.endMark()
					}
				})
			case 2:
				ui.Column().Children(func() {
					a.trackRowSkeleton(sh, it.idx, true)
					if it.end {
						a.endMark()
					}
				})
			default:
				ui.Column().Children(func() {
					a.pageFoot(&lib.likedPaged, a.detailRev, func() { a.loadLikedPage() })
					ui.Show(func() bool {
						a.detailRev.Get()
						a.likesRev.Get()
						return len(a.library.likedList) == 0
					}, func() {
						a.empty(glyphStar, T("Songs you favorite will show here"), detailCover+60)
					})
					a.endMark()
				})
			}
		}).Style(
			style.Grow(1),
			style.Dynamic(func() style.Attr {
				a.playRev.Get()
				top, bottom := a.insets()
				return style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)
			}),
		)
		top, bottom := a.insets()
		list.Key(a.route.Peek()).TrackScroll(a.trackScroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
		a.trackListView = list
		a.watchPageEdges(a.trackScroll)
		a.pageBars(list.Element, a.trackScroll, func() int {
			a.detailRev.Get()
			a.likesRev.Get()
			return curRows
		})
		checkMore := func() {
			if p := &lib.likedPaged; p.more && !p.loading && p.err == "" && a.wantsMoreOf(lib.likedTotal, len(lib.likedList), len(lib.likedList)+1) {
				a.loadLikedPage()
			}
		}
		ui.Watch(func() [2]float32 {
			return [2]float32{a.trackScroll.Y(), float32(a.detailRev.Get())}
		}, func(cur, prev [2]float32) {
			p := &lib.likedPaged
			if !p.more || p.loading || p.err != "" {
				return
			}
			loaded := len(lib.likedList) + 1
			if a.wantsMoreOf(lib.likedTotal, len(lib.likedList), loaded) {
				a.loadLikedPage()
				return
			}
			if dy := cur[0] - prev[0]; dy > 0 {
				first, last := a.trackListVisible()
				if h := list.Bounds().H; h > 0 && last >= first {
					span := last - first + 1
					estLast := last + int(dy/(h/float32(span))) + 1
					if loaded-1-estLast <= aheadScreens*span {
						a.loadLikedPage()
					}
				}
			}
		})
		c.Post(checkMore)
	})
}

func (a *app) playButtonsFn(tracksFn func() []music.Track, tight bool) {
	p := appPalette
	pillButton(iconPlay, T("Play"), p.accent, p.onAccent).Key("play").OnClick(func() {
		tracks := tracksFn()
		if len(tracks) == 0 {
			return
		}
		if a.pl.Shuffle() {
			a.pl.ToggleShuffle()
		}
		a.pl.PlayQueue(tracks, firstPlayable(tracks), a.pageOrigin())
	})
	var shuffle ui.Element
	if tight {
		shuffle = a.roundHeaderButton(T("Shuffle")).Key("shuffle")
		shuffle.Tooltip(T("Shuffle")).Children(func() { ui.Icon(iconShuffle).Style(style.Width(14), style.Height(14)) })
	} else {
		shuffle = a.quietPill(iconShuffle, T("Shuffle")).Key("shuffle")
	}
	shuffle.OnClick(func() {
		tracks := tracksFn()
		if len(tracks) == 0 {
			return
		}
		a.pl.PlayShuffled(tracks, a.pageOrigin())
	})
}

// likedPending is how many rows stand in for the liked songs yet to come: as
// many as the source says there are left, but pendingItems at most, and none
// where it didn't say, or the next part failed.
func (a *app) likedPending() int {
	lib := a.library
	if p := &lib.likedPaged; !p.more || p.err != "" {
		return 0
	}
	return max(min(lib.likedTotal-len(lib.likedList), pendingItems), 0)
}

// loadLikedPage loads the next page of the songs the listener likes.
func (a *app) loadLikedPage() {
	lib := a.library
	if lib.likedPaged.loading {
		return
	}
	lib.likedPaged.loading, lib.likedPaged.err = true, ""
	a.bumpDetail()
	offset := 0
	if lib.likedPaged.loaded {
		offset = len(lib.likedList)
	}
	if offset == 0 {
		lib.likedAt = time.Now()
	}
	who := lib.listener()
	go func() {
		page, err := answered(lib.src.Liked(offset))
		a.post(func() {
			lib.likedPaged.loading = false
			if lib.listener() != who {
				return
			}
			if err != nil {
				lib.likedPaged.err = a.problem(err, T("Couldn't load your favorite songs"))
				a.bumpDetail()
				return
			}
			if offset == 0 {
				lib.likedList = append([]music.Track(nil), page.Tracks...)
			} else {
				lib.likedList = append(lib.likedList, page.Tracks...)
			}
			lib.likedPaged.loaded, lib.likedPaged.more = true, page.More && len(page.Tracks) > 0
			lib.likedTotal = page.Total
			if lib.liked == nil {
				lib.liked = map[string]bool{}
			}
			for i := range page.Tracks {
				if on, known := lib.liked[page.Tracks[i].ID]; !known || on {
					lib.liked[page.Tracks[i].ID] = true
				}
			}
			a.keepPages()
			a.bumpDetail()
			a.bumpLikes()
		})
	}()
}

// freshenLiked asks for the first page of the liked songs anew, a while after
// it was: it takes the place of what's listed, which shows until it comes.
// Songs listed before and not now are asked about again as their hearts show.
func (a *app) freshenLiked() {
	lib := a.library
	if lib.likedFresh || lib.likedPaged.loading || time.Since(lib.likedAt) <= listsFresh {
		return
	}
	a.refreshLiked(false, nil)
}

// setLiked takes page as the first part of the songs the listener likes,
// before any was loaded, as one asked for ahead (prefetch.go) is.
func (a *app) setLiked(page *music.Page, at time.Time) {
	lib := a.library
	lib.likedList = append([]music.Track(nil), page.Tracks...)
	lib.likedPaged.loaded, lib.likedPaged.more = true, page.More && len(page.Tracks) > 0
	lib.likedTotal = page.Total
	lib.likedAt = at
	if lib.liked == nil {
		lib.liked = map[string]bool{}
	}
	for i := range page.Tracks {
		lib.liked[page.Tracks[i].ID] = true
	}
	a.bumpDetail()
	a.bumpLikes()
}

// refreshLiked is freshenLiked, whatever its age. quiet asks as for the
// listener's sidebar before they open it (preloadLiked), and then is called
// when it's over.
func (a *app) refreshLiked(quiet bool, then func()) {
	lib := a.library
	lib.likedFresh, lib.likedAt = true, time.Now()
	was := lib.likedList
	who := lib.listener()
	go func() {
		var page *music.Page
		var err error
		if quiet {
			page, err = preloadLiked(lib.src)
		} else {
			page, err = answered(lib.src.Liked(0))
		}
		a.post(func() {
			if then != nil {
				defer then()
			}
			lib.likedFresh = false
			// Liked or not in the app meanwhile, or more of it loaded, or
			// forgotten: what's there is newer than what was asked for.
			if err != nil || !sameList(lib.likedList, was) || lib.likedPaged.loading || lib.listener() != who {
				return
			}
			lib.likedList = page.Tracks
			lib.likedPaged.more = page.More && len(page.Tracks) > 0
			lib.likedTotal = page.Total
			if lib.liked == nil {
				lib.liked = map[string]bool{}
			}
			now := make(map[string]bool, len(page.Tracks))
			for i := range page.Tracks {
				now[page.Tracks[i].ID] = true
				lib.liked[page.Tracks[i].ID] = true
			}
			for i := range was {
				if !now[was[i].ID] {
					delete(lib.liked, was[i].ID)
				}
			}
			a.keepPages()
			a.bumpDetail()
			a.bumpLikes()
		})
	}()
}

// trackRows lists tracks under a header, which scrolls with them; a click
// plays the list from the track clicked.
func (a *app) trackRows(tracks []music.Track, covers bool, header func(), footer ...func()) {
	// A song's menu can take it out of the playlist it is listed in.
	r := a.route.Peek()
	var pid string
	if r.page == pagePlaylist {
		pid = r.id
	}
	rows := len(tracks) + 1 + len(footer)
	indices := make([]int, rows)
	for i := range indices {
		indices[i] = i
	}
	list := ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		if i == 0 {
			ui.Column().Children(func() {
				a.startMark()
				header()
			})
			return
		}
		ui.Column().Children(func() {
			if i > len(tracks) {
				footer[i-len(tracks)-1]()
			} else {
				a.trackRow(tracks, i-1, covers, pid)
			}
			if i == rows-1 {
				a.endMark()
			}
		})
	}).Style(
		style.Grow(1),
		style.Dynamic(func() style.Attr {
			a.playRev.Get()
			top, bottom := a.insets()
			return style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)
		}),
	)
	top, bottom := a.insets()
	list.Key(r).TrackScroll(a.trackScroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	a.trackListView = list
	a.watchPageEdges(a.trackScroll)
	a.pageBars(list.Element, a.trackScroll, func() int { return rows })
}

// sameTrack reports whether two tracks are one.
func sameTrack(x, y *music.Track) bool {
	return x != nil && y != nil && x.ID == y.ID
}

// resolveTrack finds id in tracks, falling back to fallback when in range.
func resolveTrack(tracks []music.Track, id string, fallback int) ([]music.Track, int) {
	if id != "" {
		for i := range tracks {
			if tracks[i].ID == id {
				return tracks, i
			}
		}
	}
	if fallback >= 0 && fallback < len(tracks) {
		return tracks, fallback
	}
	return nil, -1
}

// trackRow is a row of the list tracks, its track i, which plays the list from
// there as it's clicked.
func (a *app) trackRow(tracks []music.Track, i int, covers bool, pid string) {
	a.trackRowLive(tracks, i, covers, pid, nil)
}

// trackRowLive renders track i of tracks; when current is non-nil, clicking the
// row resolves the current track slice and index at click time so retained list
// rows never queue stale or removed songs.
func (a *app) trackRowLive(tracks []music.Track, i int, covers bool, pid string, current func() ([]music.Track, int)) {
	p := appPalette
	tr := &tracks[i]
	sz := ui.Current().Size()
	// An album's page has no column of the album its songs are on.
	isAlbumPage := a.route.Peek().page == pageAlbum
	wide := func() bool {
		return sz.Get().Width-sidebarWidth > 820 && !isAlbumPage
	}
	hovered := ui.NewSignal(false)
	playing := func() bool {
		a.playRev.Get()
		return sameTrack(a.pl.Current(), tr)
	}
	bgAnim := ui.AnimateColorTo(func() style.Color {
		switch {
		case playing():
			return accentPlayingTint
		case hovered.Get():
			return p.hover
		default:
			return style.Transparent
		}
	}, ui.Animation{Duration: 100 * time.Millisecond})
	attrs := []style.Attr{
		style.Height(54), style.Padding(0, 12, 0, 12), style.Gap(14), style.Radius(10), style.Align(style.Center),
		style.Background(bgAnim.Get),
	}
	if tr.Unavailable {
		attrs = append(attrs, ui.LiveOpacity(0.42))
	}
	row := ui.ButtonBase().Key(tr.ID).Style(attrs...).FocusRing(false).Label(tr.Name).
		ContextMenu(a.songItems(tr, pid)).
		OnHover(hovered.Set).
		OnClick(func() {
			if current != nil {
				if cur, idx := current(); idx >= 0 && idx < len(cur) {
					a.playRow(cur, idx)
					return
				}
			}
			a.playRow(tracks, i)
		})
	a.wantLike(tr)
	row.Children(func() {
		ui.Box().Style(style.Width(26), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Dynamic(func() {
				switch {
				case playing():
					a.nowPlayingBars()
				case hovered.Get() && !tr.Unavailable:
					ui.Icon(iconPlay).Style(style.Width(13), style.Height(13), style.TextColor(p.text))
				default:
					ui.Textf("%d", i+1).Style(style.FontSize(13), style.FontFeatures("tnum"), style.TextColor(p.faint))
				}
			})
		})
		if covers {
			a.cover(tr.Album.ImageURL, 96, 38, 6)
		}
		ui.Column().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(tr.Name).Style(
					style.FontSize(14), style.FontWeight(500),
					style.TextColor(func() style.Color {
						if playing() {
							return p.accent
						}
						return p.text
					}),
					style.SingleLine(true), style.Shrink(1), style.MinWidth(0),
				)
				if tr.Explicit {
					a.explicitMark()
				}
			})
			a.artistLinks(tr, p.muted, p.text).Style(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
		ui.Show(wide, func() {
			ui.RichText(func() {
				if tr.Album.ID == "" {
					ui.Text(tr.Album.Name)
				} else {
					a.link(tr.Album.Name, p.muted, p.text, route{page: pageAlbum, id: tr.Album.ID}).Key("album")
				}
			}).Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
		})
		// A liked song's heart shows; the others' as the pointer is on them.
		ui.Box().Style(style.Width(32), style.Height(32), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Show(func() bool {
				a.likesRev.Get()
				return a.isLiked(tr) || hovered.Get()
			}, func() {
				a.likeButton(tr, 15, p.muted).Key("like")
			})
		})
		ui.Text(clock(tr.Length())).Style(style.FontSize(12.5), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(44), style.TextAlign(style.End))
	})
}

// nowPlayingBars dance in the row of the track playing.
func (a *app) nowPlayingBars() { a.nowPlayingBarsIn(appPalette.accent) }

// nowPlayingBarsIn are nowPlayingBars in color.
func (a *app) nowPlayingBarsIn(color style.Color) {
	c := ui.Current()
	active := c.WindowActive()
	hidden := c.WindowHidden()
	box := ui.Box().Style(style.Width(16), style.Height(14)).Draw(func(p *ui.Painter, r ui.Rect) {
		lv, live := a.pl.Levels()
		if hidden.Peek() || !active.Peek() {
			live = false
		}
		a.rowBars.step(p.Now(), lv, live)
		drawBars(p, r, &a.rowBars, 4, color, 2.5)
		if live || a.rowBars.group(0, player.Bands) > 0.01 {
			p.AnimationFrameRate(24)
		}
	})
	ui.Effect(func() {
		a.playRev.Get()
		active.Get()
		hidden.Get()
		box.Repaint()
	})
}

// sized names a cover by the size it shows at: the cache keeps it no bigger.
func sized(url string, px int) string {
	if url == "" {
		return ""
	}
	return fmt.Sprintf("%s#%d", url, px)
}
