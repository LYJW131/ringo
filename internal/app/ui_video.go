package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// videoLayer mounts the full-bleed Music Video cinema overlay over the main
// window whenever expanded, and keeps volume synchronized with the active
// native video player even while minimized into the bottom player bar.
func (a *app) videoLayer() {
	c := ui.Current()
	sz := c.Size()
	a.video.ensure()

	// Sync window volume changes live into the active native video player
	// regardless of whether the cinema overlay is expanded or minimized.
	ui.Watch(a.volume.Get, func(vol, _ float64) {
		if a.video.player != nil {
			a.video.player.SetVolume(vol)
		}
	})

	initT := float32(0)
	if a.video.open.Peek() {
		initT = 1
	}
	tAnim := ui.NewAnimated(initT, ui.Animation{Spring: npSpring})
	ui.Watch(a.video.open.Get, func(on, _ bool) {
		anim := ui.Animation{Spring: npSpring}
		if c.Preferences().ReduceMotion {
			anim = npFade
		}
		if on {
			tAnim.Animate(1, anim)
		} else {
			tAnim.Animate(0, anim)
		}
	})

	visible := func() bool {
		return a.video.active.Get() && (a.video.open.Get() || tAnim.Get() > 0.001)
	}

	layer := ui.Box().Key("video-layer").Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
		style.Invisible(func() bool { return !visible() }),
		ui.LiveOpacity(func() float32 {
			if !visible() {
				return 0
			}
			if c.Preferences().ReduceMotion {
				return max(tAnim.Get(), 0)
			}
			return 1
		}),
		ui.LivePose(func() style.Transform {
			if !visible() || c.Preferences().ReduceMotion {
				return style.Transform{}
			}
			k := 1 - clamp01(tAnim.Get())
			if k > 0 {
				return style.Transform{Y: sz.Get().Height * k}
			}
			return style.Transform{}
		}),
	).PassThrough(func() bool { return !a.video.open.Get() })

	layer.Children(func() {
		ui.Show(visible, func() {
			a.videoView()
		})
	})
}

func (a *app) videoView() {
	c := ui.Current()
	v := &a.video

	// Keyboard shortcuts while the cinema overlay is expanded.
	ui.Show(v.open.Get, func() {
		ui.Shortcut(0, ui.KeyEscape, func() {
			if a.win != nil && a.win.IsFullScreen() {
				a.win.SetFullScreen(false)
				return
			}
			a.minimizeVideo()
		})
		ui.Shortcut(0, ui.KeySpace, a.videoTogglePlay)
		ui.Shortcut(0, ui.KeyLeft, func() { a.videoSeek(a.videoPosition() - 10*time.Second) })
		ui.Shortcut(0, ui.KeyRight, func() { a.videoSeek(a.videoPosition() + 10*time.Second) })
	})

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
		// Video surface filling the viewport while preserving original aspect
		// ratio; hidden while native Picture-in-Picture owns presentation.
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
				ui.Show(func() bool { return !vp.IsPictureInPictureActive().Get() }, func() {
					ui.Video(vp).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill)).PassThrough(true)
				})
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
						return 134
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

		// Top soft gradient scrim + centered minimize handle matching Ringo's
		// own Now Playing top-strip (no buttons on top-left over traffic lights).
		ui.Box().Key("video-top-scrim").Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(80),
			ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: style.RGBA(0, 0, 0, 0.52), At: 0},
				{Color: style.RGBA(0, 0, 0, 0), At: 1},
			}}),
			ui.LiveOpacity(chromeOp),
		).PassThrough(true)

		topStrip := ui.Row().Key("video-top").Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0),
			style.Height(topBar()), style.Justify(style.Center), style.Align(style.Center),
			ui.LiveOpacity(chromeOp),
		).DragWindow().OnHover(chromeHovered.Set).PassThrough(func() bool { return chromeOp.Get() < 0.05 })
		topStrip.Children(func() {
			bareIconButton(iconDown, 22, white.Alpha(0.75), T("Minimize")).Key("video-minimize").OnClick(a.minimizeVideo)
		})

		// Bottom gradient HUD matching Ringo's stageBar proportions and bare
		// glyph button hierarchy.
		bottomChrome := ui.Column().Key("video-bottom").Style(
			style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0),
			style.Padding(44, 44, 24, 44), style.Gap(10),
			ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: style.RGBA(0, 0, 0, 0), At: 0},
				{Color: style.RGBA(0, 0, 0, 0.45), At: 0.42},
				{Color: style.RGBA(0, 0, 0, 0.78), At: 1},
			}}),
			ui.LiveOpacity(chromeOp),
		).OnHover(chromeHovered.Set).PassThrough(func() bool { return chromeOp.Get() < 0.05 })
		bottomChrome.Children(func() {
			a.videoScrubberRow(&v.scrub, glassBar(5, 8), 20, true)

			ui.Row().Style(style.Align(style.Center), style.Gap(16)).Children(func() {
				// Left: MV title, artist links, favorite, and subtle quality spec.
				ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center), style.Gap(10)).Children(func() {
					ui.Dynamic(func() {
						v.rev.Get()
						tr := v.track
						if tr == nil {
							return
						}
						trCopy := *tr
						ui.Column().Style(style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
								ui.Text(trCopy.Name).Style(style.FontSize(14), style.FontWeight(700), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
								if badge := videoQualityBadge(v.resolved); badge != "" {
									ui.Text(badge).Key("video-badge").Style(
										style.FontSize(10.5), style.FontWeight(700), style.LetterSpacing(0.3),
										style.TextColor(badgeGold), style.SingleLine(true), style.NoShrink(true),
									)
								}
							})
							a.artistLinks(&trCopy, white.Alpha(0.6), white).Style(style.FontSize(12), style.SingleLine(true))
						})
						a.likeButtonAs(&trCopy, 15, white.Alpha(0.85), bareLook).Key("video-like")
					})
				})

				// Center: Ringo's native bare transport glyphs.
				ui.Row().Style(style.Align(style.Center), style.Gap(12), style.NoShrink(true)).Children(func() {
					ui.Show(func() bool {
						v.rev.Get()
						return len(v.tracks) > 1
					}, func() {
						glyphButton(iconPrev, 19, 8, white, T("Previous")).Key("video-prev").OnClick(a.videoPrev)
					})
					playBtn := glyphDisc(26, 9, white, T("Play/Pause")).Key("video-play").OnClick(a.videoTogglePlay)
					playBtn.Children(func() {
						playPause(func() bool {
							v.rev.Get()
							return v.playing
						}, 26)
					})
					ui.Show(func() bool {
						v.rev.Get()
						return len(v.tracks) > 1
					}, func() {
						glyphButton(iconNext, 19, 8, white, T("Next")).Key("video-next").OnClick(a.videoNext)
					})
				})

				// Right: volume slider + restrained Ringo-styled MV controls.
				ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Justify(style.End), style.Align(style.Center), style.Gap(6)).Children(func() {
					ui.Box().Style(style.Width(108), style.Margin(0, 6, 0, 0), style.NoShrink(true)).Children(func() {
						a.volumeSlider(glassBar(4, 7).dimmed(), white.Alpha(0.7))
					})
					ui.Dynamic(func() {
						v.rev.Get()
						res := v.resolved
						ui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
							if res != nil && len(res.Streams) > 1 {
								qBtn := videoQualityButton(videoTierLabel(res.Quality)).Key("video-quality").Label(T("Video Quality"))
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
								aBtn := glyphButton(iconAudioTrack, 16, 7, white.Alpha(0.84), T("Audio Track")).Key("video-audio")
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
								ccOn := func() bool {
									v.rev.Get()
									return v.subID != ""
								}
								ccHovered := ui.NewSignal(false)
								ccBtn := ui.ButtonBase().Key("video-cc").Style(
									style.Width(30), style.Height(30), style.NoShrink(true),
									style.Align(style.Center), style.Justify(style.Center), style.Radius(999),
									style.Background(func() style.Color {
										if ccOn() {
											if ccHovered.Get() {
												return white
											}
											return white.Alpha(0.9)
										}
										if ccHovered.Get() {
											return white.Alpha(0.09)
										}
										return style.Transparent
									}),
									style.TextColor(func() style.Color {
										if ccOn() {
											return style.Hex("#141416")
										}
										return white.Alpha(0.84)
									}),
									style.Pressed(style.Scale(0.9)),
									ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: pressSpring}),
								).OnHover(ccHovered.Set).FocusRing(false).Label(T("Subtitles"))
								ccBtn.Children(func() {
									ui.Icon(iconCaptions).Style(style.Width(16), style.Height(16))
								})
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
								glyphButton(iconPiP, 16, 7, white.Alpha(0.84), T("Picture in Picture")).Key("video-pip").OnClick(func() {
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
								glyphButton(fsIcon, 16, 7, white.Alpha(0.84), T("Full Screen")).Key("video-fs").OnClick(func() {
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
	})
}

// videoQualityButton is a clean bare-text selector button matching Ringo's
// glyphButton hover disc rhythm rather than heavy bordered pills.
func videoQualityButton(text string) ui.Element {
	b := ui.ButtonBase().Style(
		style.Height(28), style.Padding(0, 9), style.Radius(999),
		style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.TextColor(white.Alpha(0.84)), style.Background(style.Transparent),
		style.Hover(style.Background(white.Alpha(0.09)), style.TextColor(white)),
		style.Pressed(style.Background(white.Alpha(0.16)), style.Scale(0.92)),
		ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: pressSpring}),
	).FocusRing(false)
	b.Children(func() {
		ui.Text(text).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true))
	})
	return b
}

func (a *app) videoScrubberRow(st *scrubState, look barLook, height float32, remaining bool) {
	v := &a.video
	st.ensure()
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)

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

	timeW := float32(42)
	endW := float32(48)
	gap := float32(12)
	if !remaining {
		timeW, endW, gap = 34, 34, 10
	}

	ui.Row().Style(style.Gap(gap), style.Align(style.Center)).Children(func() {
		leftText := func() string {
			v.rev.Get()
			v.posRev.Get()
			st.rev.Get()
			if st.active {
				return clock(secs(st.v.Get()))
			}
			return clock(a.videoPosition())
		}
		if remaining {
			scrubTime(leftText, st.isActive).Style(style.FontSize(11.5), style.Width(timeW))
		} else {
			ui.Text(leftText).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(appPalette.faint), style.Width(timeW), style.TextAlign(style.End))
		}

		s := ui.SliderBase(st.v, 0.0, maxDur).Key("video-scrub").Style(style.Grow(1), style.Height(height), style.Cursor(style.CursorPointer)).FocusRing(false).Label(T("Video Progress"))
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

		if remaining {
			scrubTime(func() string {
				v.rev.Get()
				v.posRev.Get()
				st.rev.Get()
				at := a.videoPosition()
				if st.active {
					at = secs(st.v.Get())
				}
				return "-" + clock(max(0, a.videoDuration()-at))
			}, st.isActive).Style(style.FontSize(11.5), style.Width(endW), style.TextAlign(style.End))
		} else {
			ui.Text(func() string {
				v.rev.Get()
				return clock(a.videoDuration())
			}).Style(style.FontSize(10.5), style.FontFeatures("tnum"), style.TextColor(appPalette.faint), style.Width(endW))
		}
	})
}
