package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// videoLayer mounts the full-bleed Music Video cinema player over the main
// window whenever a music video is active.
func (a *app) videoLayer() {
	a.video.ensure()
	ui.Show(a.video.open.Get, func() {
		a.videoView()
	})
}

func (a *app) videoView() {
	c := ui.Current()
	v := &a.video

	// Sync window volume changes live into the active native video player.
	ui.Watch(a.volume.Get, func(vol, _ float64) {
		if v.player != nil {
			v.player.SetVolume(vol)
		}
	})

	// Keyboard shortcuts while the cinema overlay is active.
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.win != nil && a.win.IsFullScreen() {
			a.win.SetFullScreen(false)
			return
		}
		a.stopVideo()
	})
	ui.Shortcut(0, ui.KeySpace, a.videoTogglePlay)
	ui.Shortcut(0, ui.KeyLeft, func() { a.videoSeek(a.videoPosition() - 10*time.Second) })
	ui.Shortcut(0, ui.KeyRight, func() { a.videoSeek(a.videoPosition() + 10*time.Second) })

	// Auto-hide controls after brief inactivity while playing; keep controls
	// visible whenever paused, loading, errored, or hovering chrome.
	awake := ui.NewSignal(true)
	chromeHovered := ui.NewSignal(false)
	var cancelIdle func()
	wake := func() {
		awake.Set(true)
		if cancelIdle != nil {
			cancelIdle()
			cancelIdle = nil
		}
		cancelIdle = c.After(2800*time.Millisecond, func() {
			cancelIdle = nil
			awake.Set(false)
		})
	}
	ui.OnCleanup(func() {
		if cancelIdle != nil {
			cancelIdle()
			cancelIdle = nil
		}
	})

	showChrome := func() bool {
		v.rev.Get()
		if v.loading || v.err != "" || !v.playing || chromeHovered.Get() {
			return true
		}
		return awake.Get()
	}
	chromeOp := ui.AnimateTo(func() float32 {
		if showChrome() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 200 * time.Millisecond})

	root := ui.Box().Key("video-overlay").Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Background(style.Hex("#09090b")),
		style.TextColor(white),
	).OnPointerMove(func(_, _ float32) {
		wake()
	}).OnHover(func(in bool) {
		if in {
			wake()
		}
	})

	root.Children(func() {
		// Video surface filling the viewport while preserving original aspect ratio.
		stage := ui.Box().Key("video-stage").Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
			style.Align(style.Center), style.Justify(style.Center),
		).OnClick(func() {
			wake()
			a.videoTogglePlay()
		})
		stage.Children(func() {
			ui.DynamicOn(func() *ui.VideoPlayer {
				v.rev.Get()
				return v.player
			}, func(vp *ui.VideoPlayer) {
				if vp == nil {
					return
				}
				ui.Video(vp).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill)).PassThrough(true)
			})
		})

		// Center loading / error overlay.
		ui.Dynamic(func() {
			v.rev.Get()
			v.posRev.Get()
			buffering := v.loading || (v.player != nil && v.player.Buffering() && v.playing)
			switch {
			case v.err != "":
				ui.Column().Key("video-error").Style(
					style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Align(style.Center), style.Justify(style.Center), style.Gap(14), style.Padding(0, 48),
				).Children(func() {
					ui.Text(v.err).Style(style.FontSize(15), style.FontWeight(500), style.TextColor(white.Alpha(0.88)), style.TextAlign(style.Center))
					ui.Row().Style(style.Gap(10)).Children(func() {
						if v.needsSignIn {
							ui.PrimaryButton(T("Sign In")).Key("video-signin").OnClick(func() {
								a.stopVideo()
								a.promptSignIn()
							})
						}
						ui.Button(T("Try Again")).Key("video-retry").OnClick(func() {
							a.loadCurrentVideo(true, true)
						})
					})
				})
			case buffering:
				ui.Box().Key("video-loading").Style(
					style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Align(style.Center), style.Justify(style.Center),
				).PassThrough(true).Children(func() {
					pill := ui.Box().Style(style.Padding(8, 16), style.Radius(999))
					glassOn(pill, nil, false)
					pill.Children(func() {
						ui.Text(T("Loading video…")).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(white.Alpha(0.9)))
					})
				})
			}
		})

		// Active subtitle caption line above the bottom control bar.
		ui.Dynamic(func() {
			v.rev.Get()
			v.posRev.Get()
			text := a.activeSubtitleText()
			if text == "" {
				return
			}
			ui.Row().Key("video-subtitles").Style(
				style.Position(style.Absolute), style.Left(48), style.Right(48),
				style.Bottom(func() float32 {
					if showChrome() {
						return 118
					}
					return 36
				}),
				style.Justify(style.Center),
			).PassThrough(true).Children(func() {
				ui.Box().Style(
					style.Padding(6, 14), style.Radius(8),
					style.Background(style.RGBA(0, 0, 0, 0.68)),
				).Children(func() {
					ui.Text(text).Style(style.FontSize(18), style.FontWeight(600), style.LineHeight(1.35), style.TextColor(white), style.TextAlign(style.Center))
				})
			})
		})

		// Top bar: close button, title/artist, quality badge.
		topChrome := ui.Row().Key("video-top").Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0),
			style.Padding(max(14, topBar()-28), 24, 16, 24), style.Gap(12), style.Align(style.Center),
			style.Background(style.RGBA(0, 0, 0, 0.42)),
			ui.LiveOpacity(chromeOp),
		).DragWindow().OnHover(chromeHovered.Set).PassThrough(func() bool { return chromeOp.Get() < 0.05 })
		topChrome.Children(func() {
			glassButton(iconDown, 17, white.Alpha(0.9), T("Close")).Key("video-close").OnClick(a.stopVideo)
			ui.Dynamic(func() {
				v.rev.Get()
				tr := v.track
				if tr == nil {
					return
				}
				trCopy := *tr
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(trCopy.Name).Style(style.FontSize(15), style.FontWeight(700), style.SingleLine(true))
					a.artistLinks(&trCopy, white.Alpha(0.68), white).Style(style.FontSize(12.5), style.SingleLine(true))
				})
				if badge := videoQualityBadge(v.resolved); badge != "" {
					pill := ui.Text(badge).Key("video-badge").Style(
						style.FontSize(10.5), style.FontWeight(700), style.LetterSpacing(0.3),
						style.TextColor(badgeGold), style.SingleLine(true),
						style.Padding(4, 10), style.Radius(999), style.NoShrink(true),
					)
					glassOn(pill, nil, false)
				}
			})
		})

		// Bottom bar: scrubber + transport + volume + quality/audio/subtitles/PiP/fullscreen.
		bottomChrome := ui.Column().Key("video-bottom").Style(
			style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0),
			style.Padding(16, 28, 22, 28), style.Gap(10),
			style.Background(style.RGBA(0, 0, 0, 0.56)),
			ui.LiveOpacity(chromeOp),
		).OnHover(chromeHovered.Set).PassThrough(func() bool { return chromeOp.Get() < 0.05 })
		bottomChrome.Children(func() {
			a.videoScrubberRow()
			ui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
				// Left: transport + volume.
				ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					ui.Show(func() bool {
						v.rev.Get()
						return len(v.tracks) > 1
					}, func() {
						glyphButton(iconPrev, 18, 7, white, T("Previous")).Key("video-prev").OnClick(a.videoPrev)
					})
					playBtn := glyphDisc(22, 8, white, T("Play/Pause")).Key("video-play").OnClick(a.videoTogglePlay)
					playBtn.Children(func() {
						playPause(func() bool {
							v.rev.Get()
							return v.playing
						}, 22)
					})
					ui.Show(func() bool {
						v.rev.Get()
						return len(v.tracks) > 1
					}, func() {
						glyphButton(iconNext, 18, 7, white, T("Next")).Key("video-next").OnClick(a.videoNext)
					})
					ui.Box().Style(style.Width(136), style.Margin(0, 0, 0, 8)).Children(func() {
						a.volumeSlider(glassBar(4, 7).dimmed(), white.Alpha(0.7))
					})
				})

				ui.Spacer()

				// Right: quality, audio tracks, subtitles, PiP, fullscreen.
				ui.Dynamic(func() {
					v.rev.Get()
					res := v.resolved
					ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						if res != nil && len(res.Streams) > 1 {
							qBtn := glassPill(nil, videoTierLabel(res.Quality), nil, nil).Key("video-quality").Label(T("Video Quality"))
							qBtn.Menu(func(m *ui.Menu) {
								for _, opt := range res.Streams {
									o := opt
									m.Item(videoStreamMenuLabel(o)).Radio(o.ID == res.StreamID).OnClick(func() {
										a.videoSelectStream(o.ID)
									})
								}
							})
						}
						if res != nil && len(res.AudioTracks) > 1 {
							aBtn := glassButton(iconAudioTrack, 16, white.Alpha(0.9), T("Audio Track")).Key("video-audio")
							aBtn.Menu(func(m *ui.Menu) {
								for _, tr := range res.AudioTracks {
									t := tr
									lbl := t.Label
									if t.Spec != "" {
										lbl += " · " + t.Spec
									}
									m.Item(lbl).Radio(t.GroupID == res.AudioGroup).OnClick(func() {
										a.videoSelectAudio(t.GroupID)
									})
								}
							})
						}
						if res != nil && len(res.Subtitles) > 0 {
							ccBtn := glassToggle(func() *ui.SVG { return iconCaptions }, 16, func() bool {
								v.rev.Get()
								return v.subID != ""
							}, white.Alpha(0.9), func() style.Color { return style.Hex("#141416") }, T("Subtitles")).Key("video-cc")
							ccBtn.Menu(func(m *ui.Menu) {
								m.Item(T("Off")).Radio(v.subID == "").OnClick(func() {
									a.videoSelectSubtitle("")
								})
								for _, sub := range res.Subtitles {
									s := sub
									m.Item(s.Label).Radio(v.subID == s.ID).OnClick(func() {
										a.videoSelectSubtitle(s.ID)
									})
								}
							})
						}
						if v.player != nil {
							glassButton(iconPiP, 16, white.Alpha(0.9), T("Picture in Picture")).Key("video-pip").OnClick(func() {
								if v.player != nil {
									v.player.TogglePictureInPicture()
								}
							})
						}
						if a.win != nil {
							fsIcon := iconFullscreen
							if a.win.IsFullScreen() {
								fsIcon = iconFullscreenExit
							}
							glassButton(fsIcon, 16, white.Alpha(0.9), T("Full Screen")).Key("video-fs").OnClick(func() {
								if a.win != nil {
									a.win.SetFullScreen(!a.win.IsFullScreen())
									a.bumpVideo()
								}
							})
						}
					})
				})
			})
		})
	})
}

func (a *app) videoScrubberRow() {
	v := &a.video
	st := &v.scrub
	st.ensure()
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	look := glassBar(5, 8)

	maxDur := func() float64 {
		v.rev.Get()
		v.posRev.Get()
		return max(a.videoDuration().Seconds(), 1)
	}
	syncPos := func() {
		if st.held || st.active {
			return
		}
		pos := a.videoPosition().Seconds()
		if dur := a.videoDuration().Seconds(); dur > 0 {
			pos = min(max(pos, 0), dur)
		} else {
			pos = 0
		}
		st.v.Set(pos)
	}
	ui.Current().Post(syncPos)
	ui.Watch(func() [2]int {
		return [2]int{v.rev.Get(), v.posRev.Get()}
	}, func(_, _ [2]int) {
		syncPos()
	})

	ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
		scrubTime(func() string {
			v.rev.Get()
			v.posRev.Get()
			st.rev.Get()
			if st.active {
				return clock(secs(st.v.Get()))
			}
			return clock(a.videoPosition())
		}, st.isActive).Style(style.FontSize(11.5), style.Width(42))

		s := ui.SliderBase(st.v, 0.0, maxDur).Key("video-scrub").Style(style.Grow(1), style.Height(20), style.Cursor(style.CursorPointer)).FocusRing(false).Label(T("Video Progress"))
		s.OnHover(hovered.Set)
		setAt := func(x float32) {
			dur := a.videoDuration().Seconds()
			if dur <= 0 {
				return
			}
			w := max(s.Bounds().W, 1)
			f := float64(max(0, min(1, x/w)))
			st.v.Set(f * dur)
			bump(st.rev)
		}
		s.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 {
					st.held = true
					st.active = true
					pressed.Set(true)
					setAt(ev.X)
				}
			case ui.PointerMove:
				if st.held {
					setAt(ev.X)
				}
			case ui.PointerRelease, ui.PointerCancel:
				if st.held {
					st.held = false
					st.active = false
					pressed.Set(false)
					if ev.Kind == ui.PointerRelease {
						a.videoSeek(secs(st.v.Peek()))
					} else {
						syncPos()
					}
					bump(st.rev)
				}
			}
		})
		s.OnChange(func() {
			if !st.held {
				a.videoSeek(secs(st.v.Peek()))
			} else {
				bump(st.rev)
			}
		})
		grown := look.grownAnim(func() bool { return hovered.Get() || pressed.Get() })
		s.Draw(func(p *ui.Painter, r ui.Rect) {
			dur := a.videoDuration().Seconds()
			at := a.videoPosition().Seconds()
			if st.active {
				at = st.v.Peek()
			}
			frac := float32(0)
			if dur > 0 {
				frac = float32(min(1, max(0, at/dur)))
			}
			g := grown.Peek()
			thick := look.thin + (look.thick-look.thin)*g
			look.draw(p, r, thick, frac, g)
		})
		ui.Effect(func() {
			v.rev.Get()
			v.posRev.Get()
			st.rev.Get()
			grown.Get()
			s.Repaint()
		})

		scrubTime(func() string {
			v.rev.Get()
			v.posRev.Get()
			st.rev.Get()
			at := a.videoPosition()
			if st.active {
				at = secs(st.v.Get())
			}
			return "-" + clock(max(0, a.videoDuration()-at))
		}, st.isActive).Style(style.FontSize(11.5), style.Width(48), style.TextAlign(style.End))
	})
}
