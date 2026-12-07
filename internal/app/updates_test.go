package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// fakeUpdater swaps the update plugin's preferences for ones in memory,
// counting the checks asked for, until the returned function puts them
// back.
func fakeUpdater(checks, downloads *bool, checked *int) func() {
	check, getChecks, setChecks := checkForUpdates, updateChecks, setUpdateChecks
	getDownloads, setDownloads, last := updateDownloads, setUpdateDownloads, lastUpdateCheck
	enabled, dev, ver := updaterEnabled, isDevBuild, appVersion
	checkForUpdates = func() { *checked++ }
	updateChecks = func() bool { return *checks }
	setUpdateChecks = func(on bool) { *checks = on }
	updateDownloads = func() bool { return *downloads }
	setUpdateDownloads = func(on bool) { *downloads = on }
	lastUpdateCheck = func() time.Time { return time.Time{} }
	updaterEnabled = func() bool { return true }
	isDevBuild = func() bool { return false }
	appVersion = func() string { return "0.3.0" }
	return func() {
		checkForUpdates, updateChecks, setUpdateChecks = check, getChecks, setChecks
		updateDownloads, setUpdateDownloads, lastUpdateCheck = getDownloads, setDownloads, last
		updaterEnabled, isDevBuild, appVersion = enabled, dev, ver
	}
}

// Turning off checking for updates turns it off in the updater, and
// installing updates without asking can't be turned on without it.
func TestTurnOffUpdateChecks(t *testing.T) {
	checks, downloads, checked := true, false, 0
	defer fakeUpdater(&checks, &downloads, &checked)()
	a := newTestApp()
	a.updates = true
	a.settingsPage.Set("general")
	tt := ui.NewTester(a.settingsView, 760, 2000)
	tt.Frame()
	// The row's title is labelled as its switch is: click the switch, at
	// the row's end.
	toggle := func(title, desc string) {
		t.Helper()
		top, ok1 := tt.Find(title)
		bottom, ok2 := tt.Find(desc)
		if !ok1 || !ok2 {
			t.Fatalf("no row %s", title)
		}
		tt.ClickAt(ui.Point{X: 760 - 28 - 16 - 12, Y: (top.Y + bottom.Y + bottom.H) / 2})
		tt.Frame()
	}
	toggle("Check for Updates Automatically", "Check for a new version once a day")
	if checks {
		t.Fatal("checks for updates still")
	}
	toggle("Download and Install Automatically", "Download new versions in the background, to take effect the next time the app opens")
	if downloads {
		t.Fatal("turned on installing updates without checking for them")
	}
	// It does turn on while the updater checks.
	checks = true
	a.bumpSettings()
	tt.Frame()
	toggle("Download and Install Automatically", "Download new versions in the background, to take effect the next time the app opens")
	if !downloads {
		t.Fatal("didn't turn on installing updates")
	}
}

// Check for Updates in the settings checks for updates as the user asked.
func TestCheckForUpdatesFromSettings(t *testing.T) {
	checks, downloads, checked := true, false, 0
	defer fakeUpdater(&checks, &downloads, &checked)()
	a := newTestApp()
	a.updates = true
	a.settingsPage.Set("general")
	tt := ui.NewTester(a.settingsView, 760, 2000)
	tt.Frame()
	if err := tt.Click("Check for Updates"); err != nil {
		t.Fatal(err)
	}
	if checked != 1 {
		t.Fatalf("checked %d times", checked)
	}
}

// compareVersions orders semantic versions, handling "v" prefixes and numeric
// prerelease identifiers.
func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.3.1", "0.3.0", 1},
		{"v0.3.0", "0.3.0", 0},
		{"0.10.0", "0.3.9", 1},
		{"0.3.0", "0.3.0-beta.1", 1},
		{"0.3.0-beta.10", "0.3.0-beta.2", 1},
		{"0.2.9", "0.3.0", -1},
	}
	for _, tc := range cases {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// fetchLatestReleaseFrom reads the platform manifest when present and falls
// back to the GitHub Releases API when the manifest returns 404.
func TestFetchLatestReleaseFrom(t *testing.T) {
	t.Run("manifest", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/manifest.json" {
				t.Fatalf("unexpected fallback request %s", r.URL.Path)
			}
			_, _ = w.Write([]byte(`{"version":"0.4.0"}`))
		}))
		defer srv.Close()

		rel, err := fetchLatestReleaseFrom(context.Background(), srv.Client(), srv.URL+"/manifest.json", srv.URL+"/api")
		if err != nil {
			t.Fatal(err)
		}
		if rel.Version != "0.4.0" || rel.URL != "https://github.com/LYJW131/ringo/releases/tag/v0.4.0" {
			t.Fatalf("got %+v", rel)
		}
	})

	t.Run("api-fallback", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/manifest.json":
				http.NotFound(w, r)
			case "/api":
				_, _ = w.Write([]byte(`{"tag_name":"v0.4.1","html_url":"https://github.com/LYJW131/ringo/releases/tag/v0.4.1"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		rel, err := fetchLatestReleaseFrom(context.Background(), srv.Client(), srv.URL+"/manifest.json", srv.URL+"/api")
		if err != nil {
			t.Fatal(err)
		}
		if rel.Version != "0.4.1" || rel.URL != "https://github.com/LYJW131/ringo/releases/tag/v0.4.1" {
			t.Fatalf("got %+v", rel)
		}
	})
}

// On a read-only installation (such as a .deb in /opt), checking for updates
// offers to open GitHub Releases when a newer version exists and records it in
// Settings so the user can open Releases there too.
func TestReadOnlyUpdateCheckOpensReleasesPage(t *testing.T) {
	enabled, dev, ver, name := updaterEnabled, isDevBuild, appVersion, appName
	dialog, openFn, fetchFn := showUpdateDialog, openReleaseURL, fetchReadOnlyRelease
	defer func() {
		updaterEnabled, isDevBuild, appVersion, appName = enabled, dev, ver, name
		showUpdateDialog, openReleaseURL, fetchReadOnlyRelease = dialog, openFn, fetchFn
	}()

	enabledProbes := 0
	updaterEnabled = func() bool {
		enabledProbes++
		return false
	}
	isDevBuild = func() bool { return false }
	appVersion = func() string { return "0.3.0" }
	appName = func() string { return "Ringo" }
	fetchReadOnlyRelease = func(context.Context) (latestRelease, error) {
		return latestRelease{
			Version: "0.4.0",
			URL:     "https://github.com/LYJW131/ringo/releases/tag/v0.4.0",
		}, nil
	}

	var opened []string
	openDone := make(chan struct{}, 2)
	openReleaseURL = func(_ *app, target string) {
		opened = append(opened, target)
		openDone <- struct{}{}
	}
	var gotOpts mygo.MessageOptions
	showUpdateDialog = func(opts mygo.MessageOptions) (mygo.MessageResult, error) {
		gotOpts = opts
		return mygo.MessageResult{Button: 0}, nil
	}

	a := newTestApp()
	a.updates = true
	a.settingsPage.Set("general")
	posts := make(chan func(), 8)
	a.postFn = func(fn func()) { posts <- fn }

	tt := ui.NewTester(a.settingsView, 760, 2000)
	tt.Frame()
	if err := tt.Click("Check for Updates"); err != nil {
		t.Fatal(err)
	}

	// Drain both the state update and the URL open posted from the check goroutine.
	for range 2 {
		select {
		case fn := <-posts:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for read-only update check")
		}
	}
	<-openDone

	if gotOpts.Message != "Version 0.4.0 is available" {
		t.Fatalf("dialog message = %q", gotOpts.Message)
	}
	if len(opened) != 1 || opened[0] != "https://github.com/LYJW131/ringo/releases/tag/v0.4.0" {
		t.Fatalf("opened URLs = %v", opened)
	}

	// Settings now offers the inline Open Releases Page button as well.
	tt.Frame()
	if err := tt.Click("Open Releases Page"); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 2 || opened[1] != "https://github.com/LYJW131/ringo/releases/tag/v0.4.0" {
		t.Fatalf("inline button opened URLs = %v", opened)
	}
	if enabledProbes != 1 {
		t.Fatalf("updaterEnabled probed %d times across redraws, want 1", enabledProbes)
	}
}
