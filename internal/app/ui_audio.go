package app

import (
	"context"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SyngUp/amcore-hiro-go/playback"
	engine "github.com/SyngUp/amcore-hiro-go/player"
	"github.com/SyngUp/amcore-hiro-go/player/audio"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var qualityModes = []playback.QualityMode{playback.PreferQuality, playback.PreferStability, playback.Strict}
var overlapSeconds = []int{0, 3, 6, 9}
var eqPresets = []string{"", "bass", "vocal"}

func (s settings) requiresQuality() bool { return s.QualityPolicy.Mode == playback.Strict }

func (a *app) qualityPreference(p palette, block settingsBlock) {
	desc := func() string {
		a.settingsRev.Get()
		switch a.settings.QualityPolicy.Mode {
		case playback.Strict:
			return T("Skip songs unavailable at the selected quality")
		case playback.PreferStability:
			return T("Try AAC first to reduce buffering")
		default:
			return T("Use a lower quality when needed")
		}
	}
	block(T("Quality Preference")+" "+ui.Untrack(desc), func() {
		settingsRowDesc(p, T("Quality Preference"), desc, func() {
			a.choice("quality-preference", T("Quality Preference"), []string{N("Prefer Quality"), N("Prefer Stability"), N("Exact Quality")}, func() int {
				return slices.Index(qualityModes, a.settings.QualityPolicy.Mode)
			}, func(i int) {
				policy := &a.settings.QualityPolicy
				policy.Mode = qualityModes[i]
				if src, ok := a.src.(interface{ SetQualityPolicy(playback.QualityPolicy) }); ok {
					src.SetQualityPolicy(*policy)
				}
				a.pl.QualityChanged()
				a.changed()
			})
		})
	})
}

func equalizer(preset string) audio.Equalizer {
	switch preset {
	case "bass":
		return audio.Equalizer{PreampDB: -3, Bands: []audio.EQBand{{Frequency: 85, Q: 0.8, GainDB: 3}}}
	case "vocal":
		return audio.Equalizer{PreampDB: -2, Bands: []audio.EQBand{{Frequency: 2400, Q: 0.9, GainDB: 2}}}
	}
	return audio.Equalizer{}
}

func (a *app) applyAudioSettings() {
	s := &a.settings
	if !slices.Contains(overlapSeconds, s.CrossfadeSeconds) {
		s.CrossfadeSeconds = 0
	}
	if !slices.Contains(eqPresets, s.Equalizer) {
		s.Equalizer = ""
	}
	a.pl.SetCrossfade(time.Duration(s.CrossfadeSeconds) * time.Second)
	if err := a.pl.SetEqualizer(equalizer(s.Equalizer)); err != nil {
		log.Printf("Equalizer: %v", err)
		s.Equalizer = ""
	}
}

func (a *app) audioChoices(p palette, row settingsRow, block settingsBlock) {
	block(T("Output Device"), func() {
		settingsRowDesc(p, T("Output Device"), a.outputDescription, func() {
			ui.Dynamic(a.deviceMenu)
		})
	})
	row(T("Song Transitions"), T("Play songs back to back or fade between them"), func() {
		a.choice("overlap", T("Song Transitions"), []string{N("Gapless"), N("3 seconds"), N("6 seconds"), N("9 seconds")}, func() int {
			return slices.Index(overlapSeconds, a.settings.CrossfadeSeconds)
		}, func(i int) {
			a.settings.CrossfadeSeconds = overlapSeconds[i]
			a.pl.SetCrossfade(time.Duration(overlapSeconds[i]) * time.Second)
			a.changed()
		})
	})
	row(T("Equalizer"), "", func() {
		a.choice("equalizer", T("Equalizer"), []string{N("Flat"), N("Bass Boost"), N("Vocal Boost")}, func() int {
			return slices.Index(eqPresets, a.settings.Equalizer)
		}, func(i int) {
			if err := a.pl.SetEqualizer(equalizer(eqPresets[i])); err != nil {
				log.Printf("Equalizer: %v", err)
				a.bumpSettings()
				return
			}
			a.settings.Equalizer = eqPresets[i]
			a.changed()
		})
	})
	block(T("Signal Path"), func() {
		settingsRowDesc(p, T("Signal Path"), func() string {
			a.playRev.Get()
			a.settingsRev.Get()
			if a.outputs.switching {
				return T("Switching output…")
			}
			if !a.pl.Ready() {
				return T("Play a song to see its audio format")
			}
			a.playPosRev.Get()
			return describePath(a.pl.SignalPath())
		}, func() {})
	})
}

func describePath(path engine.SignalPath) string {
	rate := func(hz int) string {
		if hz <= 0 {
			return "—"
		}
		return strconv.FormatFloat(float64(hz)/1000, 'f', -1, 64) + " kHz"
	}
	var parts []string
	if codec := strings.ToUpper(path.Source.Codec); codec != "" {
		parts = append(parts, codec)
	}
	if path.Source.BitDepth > 0 {
		parts = append(parts, Tf("%d-bit", path.Source.BitDepth))
	}
	if path.Source.SampleRate > 0 {
		parts = append(parts, rate(path.Source.SampleRate))
	}
	if kbps := path.Source.BitRate / 1000; kbps > 0 {
		parts = append(parts, Tf("%d kbps", kbps))
	}
	src := strings.Join(parts, " ")
	if src == "" {
		src = "—"
	}
	out := T("Output inactive")
	if path.Output.Active {
		if path.Output.HardwareRate > 0 {
			out = Tf("Device %s", rate(path.Output.HardwareRate))
		} else {
			out = Tf("Mixer %s", rate(path.Output.SampleRate))
		}
	}
	line := strings.Join([]string{src, "PCM " + rate(path.Decoded.SampleRate), out}, "  →  ")
	switch path.FallbackReason {
	case playback.FallbackStability:
		return line + "\n" + T("AAC preferred for stability")
	case playback.FallbackLimit:
		return line + "\n" + T("Quality limited by your settings")
	case playback.FallbackUnavailable:
		return line + "\n" + T("Selected quality unavailable for this song")
	case playback.FallbackTemporary:
		return line + "\n" + T("Selected quality temporarily unavailable")
	case playback.FallbackFixed:
		return line + "\n" + T("This recording has one audio format")
	}
	return line
}

// The output follows the OS on each launch. The menu can refresh when a
// listener connects a new device without restarting the app.
type audioOutputs struct {
	devices            []audio.Device
	loading, switching bool
	problem            string
}

func (a *app) findOutputs() {
	if a.outputs.loading || a.outputs.switching {
		return
	}
	a.outputs.loading = true
	a.bumpSettings()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		devices, err := engine.OutputDevices(ctx)
		a.post(func() {
			a.outputs.loading = false
			a.outputs.problem = ""
			if err != nil {
				log.Printf("Audio outputs: %v", err)
				a.outputs.problem = N("Couldn’t refresh the device list")
			}
			if len(devices) > 0 {
				a.outputs.devices = devices
			}
			a.bumpSettings()
		})
	}()
}

func (a *app) selectOutput(id string) {
	if a.outputs.switching || a.outputs.loading {
		return
	}
	a.outputs.switching = true
	a.bumpSettings()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := a.pl.SetOutput(ctx, id)
		a.post(func() {
			a.outputs.switching = false
			a.outputs.problem = ""
			if err != nil {
				log.Printf("Audio output: %v", err)
				a.outputs.problem = N("Couldn’t switch to this device")
			}
			a.bumpSettings()
		})
	}()
}

func (a *app) outputDescription() string {
	a.settingsRev.Get()
	switch {
	case a.outputs.switching:
		return T("Switching output…")
	case a.outputs.loading:
		return T("Looking for devices…")
	case a.outputs.problem != "":
		return T(a.outputs.problem)
	default:
		return T("Applies until you quit Ringo")
	}
}

func (a *app) deviceMenu() {
	a.settingsRev.Get()
	devices := a.outputs.devices
	names := []string{T("System Default")}
	ids := []string{""}
	refresh := T("Refresh Devices")
	selected := audio.Status().DeviceID
	for _, d := range devices {
		if d.ID == "" {
			continue
		}
		name := strings.TrimSpace(d.Name)
		if name == "" {
			name = d.Backend
		}
		if d.Backend == "alsa" {
			name += " · ALSA"
		}
		base := name
		for n := 2; slices.Contains(names, name) || name == refresh; n++ {
			name = base + " (" + strconv.Itoa(n) + ")"
		}
		names = append(names, name)
		ids = append(ids, d.ID)
	}
	at := slices.Index(ids, selected)
	if at < 0 {
		at = len(ids)
		ids = append(ids, selected)
		names = append(names, T("Disconnected"))
	}
	chosen := ui.NewSignal(names[at])
	ui.Select(chosen, append(names, refresh)).Key("output-device").Label(T("Output Device")).Style(style.Width(170)).OnChange(func() {
		if a.outputs.switching || a.outputs.loading {
			chosen.Set(names[at])
			return
		}
		i := slices.Index(names, chosen.Peek())
		if i < 0 {
			a.findOutputs()
			return
		}
		if i != at {
			a.selectOutput(ids[i])
		}
	})
}
