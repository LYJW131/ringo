package app

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"ringo/internal/applemusic"
	"ringo/internal/music"
)

// The app's one source is Apple Music, in Go like the rest of it: see
// package applemusic.

// signInPage is what the source asks for when the listener signs in on a
// page of Apple's (webSignIn).
type signInPage = applemusic.WebSignIn

// newSource makes the source, which starts nothing until it's first asked.
func (a *app) newSource() music.Source {
	music.ImageHeaders = applemusic.ImageHeaders
	if dir, err := mygo.App.Path(mygo.PathCache); err == nil && dir != "" {
		music.CoverCacheDir = filepath.Join(dir, "covers")
	}
	src := applemusic.New(applemusic.Options{
		DataDir:                 userDataDir("apple-music"),
		WebSignIn:               a.webSignIn,
		OpenURL:                 a.openURL,
		OnCoversReady:           a.onCoversReady,
		OnNativeRuntimeProgress: a.onNativeRuntimeProgress,
		Region:                  systemRegion(),
	})
	music.CoverResolver = src.ResolveCover
	return src
}

func (a *app) onNativeRuntimeProgress(p applemusic.NativeRuntimeProgress) {
	a.post(func() {
		a.nativeRuntime = p
		a.bumpSettings()
	})
}

// systemRegion is the country or region of the first of the system's
// languages that names one, in small letters, as cn of zh-Hans-CN: where the
// source browses Apple Music until the listener signs in. "" if none does.
func systemRegion() string {
	for _, tag := range systemLanguages() {
		parts := strings.Split(strings.ReplaceAll(tag, "_", "-"), "-")
		for _, p := range parts[1:] {
			if len(p) == 2 {
				return strings.ToLower(p)
			}
		}
	}
	return ""
}

// openURL opens url in the listener's browser through whichever window has
// drawn. The wrapper's sign-in page is loopback-only and one-time.
func (a *app) openURL(url string) {
	if c := a.uiCtx.Load(); c != nil {
		c.Post(func() { c.OpenURL(url) })
		return
	}
	_ = mygo.Shell.OpenExternal(url)
}
