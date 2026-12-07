package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

// What can be done with an album, a playlist, an artist or a song wherever it
// shows, on its page, in its menu or on a shelf's card, in Apple Music's
// order and words: adding it to the library, playing it next or last,
// sharing it, making it a favorite, going to its album or artist.

// itemKey names what an item of kind is, for the library's overlays.
func itemKey(kind, id string) string { return kind + "\x00" + id }

// trackKind is the kind of item a track is: a song, or a music video.
func trackKind(tr *music.Track) string {
	if tr.Video {
		return music.ItemVideo
	}
	return music.ItemSong
}

// isFavorite reports whether the listener made what kind and id name a
// favorite: as they did in the app, or else as was says, what the source
// answered.
func (l *library) isFavorite(kind, id string, was bool) bool {
	if on, ok := l.favorites[itemKey(kind, id)]; ok {
		return on
	}
	return was
}

// inLibrary reports whether what kind and id name is in the listener's
// library, as isFavorite does of favorites.
func (l *library) inLibrary(kind, id string, was bool) bool {
	if on, ok := l.kept[itemKey(kind, id)]; ok {
		return on
	}
	return was
}

// overlay sets what kind and id name (and any paired catalog/library ID) on or
// off in marks at once, as the listener asked, runs opt for immediate UI sync,
// and then asks send to make it so: going back, saying so, if it refuses, or
// saying done of it if it does. Signed out, it asks the listener to sign in.
func (a *app) overlay(marks func() map[string]bool, kind, id string, on bool, opt func() func(), send func() error, done func()) {
	lib := a.library
	if lib.signedOut() {
		a.promptSignIn()
		return
	}
	ids := a.pairedIDs(kind, id)
	keys := make([]string, len(ids))
	for i, x := range ids {
		keys[i] = itemKey(kind, x)
		if lib.busy[keys[i]] {
			return
		}
	}
	type prev struct {
		key string
		val bool
		had bool
	}
	m := marks()
	saved := make([]prev, len(keys))
	for i, key := range keys {
		was, had := m[key]
		saved[i] = prev{key: key, val: was, had: had}
		m[key], lib.busy[key] = on, true
	}
	var undo func()
	if opt != nil {
		undo = opt()
	}
	a.bumpLikes()
	a.bumpInLib()
	a.bumpDetail()
	a.bumpBrowse()
	a.bumpMine()
	a.bumpPins()
	gen := lib.forgetGen
	go func() {
		err := send()
		a.post(func() {
			// Forgotten meanwhile, as the listener signed out or switched
			// accounts: drop the stale completion so it never touches the
			// next account's overlays or pages.
			if lib.forgetGen != gen {
				return
			}
			for _, key := range keys {
				delete(lib.busy, key)
			}
			now := marks()
			if err != nil {
				for _, p := range saved {
					if now != nil && now[p.key] == on {
						if p.had {
							now[p.key] = p.val
						} else {
							delete(now, p.key)
						}
					}
				}
				if undo != nil {
					undo()
				}
				a.bumpLikes()
				a.bumpInLib()
				a.bumpDetail()
				a.bumpBrowse()
				a.bumpMine()
				a.bumpPins()
				a.actionFailed(err, T("That didn't work. Try again later."))
				return
			}
			done()
			a.bumpLikes()
			a.bumpInLib()
			a.bumpDetail()
			a.bumpBrowse()
			a.bumpMine()
			a.bumpPins()
		})
	}()
}

// setFavorite makes what kind and id name a favorite, or no longer one. A
// song's favorite is its like (toggleLike).
func (a *app) setFavorite(kind, id string, on bool) {
	a.overlay(func() map[string]bool { return a.library.favorites }, kind, id, on,
		func() func() {
			lib := a.library
			ids := a.pairedIDs(kind, id)
			var undos []func()
			if on && (kind == music.ItemAlbum || kind == music.ItemPlaylist) {
				// Favoriting an album or playlist in Apple Music adds it to the library too.
				var keptPrev []struct {
					key string
					val bool
					had bool
				}
				wasIn := false
				for _, x := range ids {
					key := itemKey(kind, x)
					v, had := lib.kept[key]
					keptPrev = append(keptPrev, struct {
						key string
						val bool
						had bool
					}{key, v, had})
					if had && v {
						wasIn = true
					}
					lib.kept[key] = true
				}
				undos = append(undos, func() {
					for _, p := range keptPrev {
						if p.had {
							lib.kept[p.key] = p.val
						} else {
							delete(lib.kept, p.key)
						}
					}
				})
				if !wasIn {
					undos = append(undos, a.optimisticInLibrary(kind, id, true))
				}
			}
			if kind == music.ItemAlbum {
				if on {
					if al := a.findAlbum(id); al != nil {
						undos = append(undos, a.insertAlbumCard(*al, true))
					}
				} else {
					undos = append(undos, a.dropAlbumCards(ids, true))
				}
				a.markLibraryBrowsesDirty(music.PageLibraryAlbums)
			}
			return chainUndo(undos...)
		},
		func() error { return a.library.src.Favorite(kind, id, on) },
		func() {
			if on {
				a.showToast(T("Added to Favorites"))
			} else {
				a.showToast(T("Removed from Favorites"))
			}
			if on && kind == music.ItemPlaylist {
				a.loadMine()
			}
			a.keepPages()
		})
}

// setInLibrary adds what kind and id name to the listener's library, or
// deletes it from there. Loaded library pages, sidebar playlists and pins
// update at once, rolling back if the source refuses.
func (a *app) setInLibrary(kind, id string, on bool) {
	a.overlay(func() map[string]bool { return a.library.kept }, kind, id, on,
		func() func() { return a.optimisticInLibrary(kind, id, on) },
		func() error { return a.library.src.AddToLibrary(kind, id, on) },
		func() {
			if on {
				a.showToast(T("Added to Library"))
			} else {
				a.showToast(T("Deleted From Library"))
			}
			switch kind {
			case music.ItemPlaylist:
				a.loadMine()
			case music.ItemAlbum:
				a.keepTracks(id, on)
			}
			a.keepPages()
		})
}

// enqueue plays tracks, which from is where they're played from, after the
// song playing, if next, or after the rest of the queue, which go on as they
// were; what says what they are, for the toast. With nothing playing, they
// play now.
func (a *app) enqueue(tracks []music.Track, next bool, what string, from music.Origin) {
	tracks = playable(tracks)
	if len(tracks) == 0 {
		return
	}
	pl := a.pl
	if pl.Current() == nil {
		pl.PlayQueue(tracks, 0, from)
		return
	}
	if next {
		pl.PlayNext(tracks, from)
		a.showToast(Tf("“%s” will play next", what))
	} else {
		pl.PlayLast(tracks, from)
		a.showToast(Tf("“%s” will play last", what))
	}
}

// tracksOf gives the songs of an album or a playlist to then, loading them
// first if they haven't, and where they're played from.
func (a *app) tracksOf(kind, id string, then func([]music.Track, music.Origin)) {
	lib := a.library
	switch kind {
	case music.ItemAlbum:
		if d := lib.albums[id]; d != nil && d.album != nil {
			then(d.album.Tracks, albumOrigin(id))
			return
		}
		go func() {
			al, err := answered(lib.src.Album(id))
			a.post(func() {
				if err != nil {
					a.actionFailed(err, T("Couldn't load this album"))
					return
				}
				then(al.Tracks, albumOrigin(id))
			})
		}()
	case music.ItemPlaylist:
		if pl := lib.playlists[id]; pl != nil {
			then(pl.Tracks, playlistOrigin(pl))
			return
		}
		go func() {
			pl, err := answered(lib.src.Playlist(id))
			a.post(func() {
				if err != nil {
					a.actionFailed(err, T("Couldn't load this playlist"))
					return
				}
				then(pl.Tracks, playlistOrigin(pl))
			})
		}()
	}
}

// share puts the link to something's page on the clipboard.
func (a *app) share(url string) {
	if copyText(url) == nil {
		a.showToast(T("Link Copied"))
	}
}

// listItems are the items of the menu of an album or a playlist, as the
// listener's library has it or not, and their favorites; then, if more is
// set, what more its menu has, before Share and Favorite.
func (a *app) listItems(m *ui.Menu, kind, id, name, url string, saved, favorite, stays bool, more func()) {
	// What stays in the library, as an album with uploads, isn't offered
	// to be taken out.
	in := a.library.inLibrary(kind, id, saved || a.library.pinnedAt(kind, id) >= 0)
	if !(stays && in) {
		if in {
			m.Item(T("Delete From Library")).OnClick(func() {
				a.setInLibrary(kind, id, false)
			})
		} else {
			m.Item(T("Add to Library")).OnClick(func() {
				a.setInLibrary(kind, id, true)
			})
		}
	}
	// What's in the library can be pinned there, as Music's can.
	if in {
		a.pinItem(m, kind, id)
	}
	m.Separator()
	m.Item(T("Play Next")).OnClick(func() {
		a.tracksOf(kind, id, func(tracks []music.Track, from music.Origin) { a.enqueue(tracks, true, name, from) })
	})
	m.Item(T("Play Last")).OnClick(func() {
		a.tracksOf(kind, id, func(tracks []music.Track, from music.Origin) { a.enqueue(tracks, false, name, from) })
	})
	if more != nil {
		more()
	}
	a.shareAndFavorite(m, kind, id, url, favorite)
}

// shareAndFavorite are the last items of a menu: sharing the link to its
// page, and making it a favorite or not.
func (a *app) shareAndFavorite(m *ui.Menu, kind, id, url string, favorite bool) {
	if url != "" {
		m.Separator()
		m.Submenu(T("Share"), func(m *ui.Menu) {
			m.Item(T("Copy Link")).OnClick(func() {
				a.share(url)
			})
		})
	}
	m.Separator()
	if a.library.isFavorite(kind, id, favorite) {
		m.Item(T("Undo Favorite")).OnClick(func() {
			a.setFavorite(kind, id, false)
		})
	} else {
		m.Item(T("Favorite")).OnClick(func() {
			a.setFavorite(kind, id, true)
		})
	}
}

// albumItems builds the menu of an album: behind its dots on its page, or a
// right click on its card.
func (a *app) albumItems(al music.Album) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		saved := al.Saved
		fav := al.Favorite
		if al.CatalogID != "" {
			saved = a.library.inLibrary(music.ItemAlbum, al.CatalogID, saved)
			fav = a.library.isFavorite(music.ItemAlbum, al.CatalogID, fav)
		}
		a.listItems(m, music.ItemAlbum, al.ID, al.Name, al.URL, saved, fav, al.Uploaded, func() {
			first := true
			for _, ar := range al.Artists {
				ar := ar
				if ar.ID == "" {
					continue
				}
				if first {
					m.Separator()
					first = false
				}
				m.Item(Tf("Go to Artist: %s", ar.Name)).OnClick(func() {
					a.openArtist(ar.ID)
				})
			}
		})
	}
}

// playlistItemsOf builds the menu of a playlist, with renaming and deleting it
// for one of the listener's own.
func (a *app) playlistItemsOf(pl music.Playlist) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		mine := a.editable(pl.ID)
		saved := pl.Saved || a.isSaved(&pl)
		if pl.Mine || pl.Fixed || a.ownList(pl.ID) {
			// Their own is in their library already, for good.
			a.pinItem(m, music.ItemPlaylist, pl.ID)
			m.Separator()
			m.Item(T("Play Next")).OnClick(func() {
				a.tracksOf(music.ItemPlaylist, pl.ID, func(tracks []music.Track, from music.Origin) { a.enqueue(tracks, true, pl.Name, from) })
			})
			m.Item(T("Play Last")).OnClick(func() {
				a.tracksOf(music.ItemPlaylist, pl.ID, func(tracks []music.Track, from music.Origin) { a.enqueue(tracks, false, pl.Name, from) })
			})
			a.shareAndFavorite(m, music.ItemPlaylist, pl.ID, pl.URL, pl.Favorite)
			if mine != nil {
				m.Separator()
				a.playlistMenu(m, mine)
			}
			return
		}
		a.listItems(m, music.ItemPlaylist, pl.ID, pl.Name, pl.URL, saved, pl.Favorite, false, nil)
	}
}

// artistItems builds the menu of an artist: sharing their page and making
// them a favorite.
func (a *app) artistItems(ar music.Artist) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		// An artist of the library, or one pinned, can be pinned or unpinned.
		if isLibraryArtist(ar.ID) || a.library.pinnedAt(music.ItemArtist, ar.ID) >= 0 {
			a.pinItem(m, music.ItemArtist, ar.ID)
		}
		a.shareAndFavorite(m, music.ItemArtist, ar.ID, ar.URL, ar.Favorite)
	}
}

// favoriteButton is the star that makes what kind and id name a favorite,
// filled once it is, as Apple Music's pages have by their Play buttons.
func (a *app) favoriteButton(kind, id string, was bool, size float32, color s.Color) ui.Element {
	on := func() bool {
		a.likesRev.Get()
		return a.library.isFavorite(kind, id, was)
	}
	b := roundButton(size, color, T("Favorite")).
		Style(s.TextColor(func() s.Color {
			if on() {
				return appPalette.accent
			}
			return color
		})).
		Label(func() string {
			if on() {
				return T("Undo Favorite")
			}
			return T("Favorite")
		}).
		Tooltip(func() string {
			if on() {
				return T("Undo Favorite")
			}
			return T("Favorite")
		}).
		OnClick(func() {
			a.setFavorite(kind, id, !a.library.isFavorite(kind, id, was))
		})
	b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if on() {
				return iconStarFill
			}
			return iconStar
		}).Style(s.Width(size), s.Height(size))
	})
	return b
}
