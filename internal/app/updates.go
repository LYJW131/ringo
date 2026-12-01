package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"

	"ringo/internal/i18n"
)

const (
	ringoRepo           = "LYJW131/ringo"
	ringoReleasesURL    = "https://github.com/" + ringoRepo + "/releases/latest"
	ringoReleasesPrefix = "https://github.com/" + ringoRepo + "/releases/"
	maxUpdateRespBytes  = 1 << 20
)

// The update plugin's check and preferences, which tests swap: they don't
// use the plugin, whose functions panic without it.
var (
	checkForUpdates      = updater.CheckForUpdates
	updateChecks         = updater.AutomaticChecks
	setUpdateChecks      = updater.SetAutomaticChecks
	updateDownloads      = updater.AutomaticDownloads
	setUpdateDownloads   = updater.SetAutomaticDownloads
	lastUpdateCheck      = updater.LastCheck
	updaterEnabled       = mygo.Updater.Enabled
	isDevBuild           = mygo.IsDev
	appVersion           = mygo.App.Version
	appName              = mygo.App.Name
	showUpdateDialog     = mygo.Dialog.Message
	openReleaseURL       = func(_ *app, target string) { _ = mygo.Shell.OpenExternal(target) }
	fetchReadOnlyRelease = fetchLatestGitHubRelease
)

type latestRelease struct {
	Version string
	URL     string
}

// readOnlyUpdateState tracks update checks on installations that cannot update
// themselves (such as Linux .deb/.rpm packages in /opt). inFlight is a pointer
// so tests may copy app values, matching signInOver.
type readOnlyUpdateState struct {
	inFlight     *atomic.Bool
	modeResolved bool
	readOnly     bool
	checking     bool
	checked      bool
	available    string
	url          string
}

// isReadOnlyUpdates reports whether this build is a packaged release installed
// in a read-only location where MyGo's self-updater is disabled. Cached per app
// instance so Settings redraws don't repeat MyGo's filesystem write probe.
func (a *app) isReadOnlyUpdates() bool {
	if !a.updateCheck.modeResolved {
		a.updateCheck.readOnly = !updaterEnabled() && !isDevBuild()
		a.updateCheck.modeResolved = true
	}
	return a.updateCheck.readOnly
}

// useUpdater checks GitHub's releases for a new version soon after launch
// and then once a day, and offers it in an update window of native UI, in the
// listener's language as the app starts: the plugin takes it once. It must run
// before App.Run.
func (a *app) useUpdater(language string) {
	tag := "en"
	if language == i18n.Chinese {
		tag = "zh-Hans"
	}
	mygo.Use(native.New(updater.Options{Language: tag}))
	a.updates = true
	// A check or an answer in the update window changes what the settings
	// show.
	updater.OnChange(func() {
		if a.settingsWin != nil {
			a.settingsWin.Invalidate()
		}
	})
}

// checkForUpdates runs the native self-updater when the app can replace itself,
// or falls back to a read-only release check with a Releases link on
// package-manager installs.
func (a *app) checkForUpdates() {
	if !a.isReadOnlyUpdates() {
		checkForUpdates()
		return
	}
	a.checkReadOnlyUpdate(true)
}

// startReadOnlyUpdateCheck runs one quiet check shortly after launch on
// package-manager installs so Settings can surface an available release without
// popping an unsolicited dialog.
func (a *app) startReadOnlyUpdateCheck() {
	if !a.updates || !a.isReadOnlyUpdates() {
		return
	}
	time.AfterFunc(10*time.Second, func() {
		a.checkReadOnlyUpdate(false)
	})
}

func (a *app) checkReadOnlyUpdate(interactive bool) {
	inFlight := a.updateCheck.inFlight
	if inFlight != nil {
		if !inFlight.CompareAndSwap(false, true) {
			return
		}
	} else if interactive && a.updateCheck.checking {
		return
	}
	var parent *mygo.Window
	if interactive {
		parent = a.settingsWin
		if parent == nil {
			parent = a.win
		}
		a.updateCheck.checking = true
		if a.settingsWin != nil {
			a.settingsWin.Invalidate()
		}
	}
	go func() {
		if inFlight != nil {
			defer inFlight.Store(false)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		rel, err := fetchReadOnlyRelease(ctx)
		current := appVersion()
		newer := err == nil && rel.Version != "" && compareVersions(rel.Version, current) > 0
		targetURL := safeReleaseURL(rel.URL, rel.Version)

		a.post(func() {
			a.updateCheck.checking = false
			if err == nil {
				a.updateCheck.checked = true
				if newer {
					a.updateCheck.available = rel.Version
					a.updateCheck.url = targetURL
				} else {
					a.updateCheck.available = ""
					a.updateCheck.url = ""
				}
			}
			if a.settingsWin != nil {
				a.settingsWin.Invalidate()
			}
		})
		if !interactive {
			return
		}

		var opts mygo.MessageOptions
		var openOnZero string
		switch {
		case err != nil:
			log.Printf("updates: read-only release check failed: %v", err)
			opts = mygo.MessageOptions{
				Parent:        parent,
				Title:         T("Software Update"),
				Message:       T("Couldn't check for updates"),
				Detail:        T("Check your internet connection, or open GitHub Releases to check manually."),
				Buttons:       []string{T("Open Releases Page"), T("OK")},
				DefaultButton: 1,
				CancelButton:  1,
			}
			openOnZero = ringoReleasesURL
		case newer:
			opts = mygo.MessageOptions{
				Parent:        parent,
				Title:         T("Software Update"),
				Message:       Tf("Version %s is available", rel.Version),
				Detail:        Tf("You're running %s. This installation can't update itself—download the new version from GitHub Releases.", current),
				Buttons:       []string{T("Open Releases Page"), T("Later")},
				DefaultButton: 0,
				CancelButton:  1,
			}
			openOnZero = targetURL
		default:
			opts = mygo.MessageOptions{
				Parent:        parent,
				Title:         T("Software Update"),
				Message:       T("You're up to date."),
				Detail:        Tf("%s %s is the latest version.", appName(), current),
				Buttons:       []string{T("OK")},
				DefaultButton: 0,
				CancelButton:  0,
			}
		}
		res, derr := showUpdateDialog(opts)
		if derr == nil && openOnZero != "" && res.Button == 0 {
			a.post(func() { openReleaseURL(a, openOnZero) })
		}
	}()
}

var (
	readOnlyClientOnce sync.Once
	readOnlyClient     *http.Client
)

func readOnlyHTTPClient() *http.Client {
	readOnlyClientOnce.Do(func() {
		tr := netproxy.Transport().Clone()
		tr.ResponseHeaderTimeout = 15 * time.Second
		readOnlyClient = &http.Client{Transport: tr}
	})
	return readOnlyClient
}

func fetchLatestGitHubRelease(ctx context.Context) (latestRelease, error) {
	manifestURL := fmt.Sprintf("https://github.com/%s/releases/latest/download/update-%s-%s.json", ringoRepo, runtime.GOOS, runtime.GOARCH)
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", ringoRepo)
	return fetchLatestReleaseFrom(ctx, readOnlyHTTPClient(), manifestURL, apiURL)
}

// fetchLatestReleaseFrom reads the platform update manifest first (no GitHub
// API rate limit), falling back to the GitHub Releases API when the manifest
// does not exist yet (404).
func fetchLatestReleaseFrom(ctx context.Context, client *http.Client, manifestURL, apiURL string) (latestRelease, error) {
	body, status, err := fetchUpdateJSON(ctx, client, manifestURL, "")
	if err == nil {
		var m struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(body, &m); err != nil {
			return latestRelease{}, fmt.Errorf("reading update manifest: %w", err)
		}
		v := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
		if v == "" {
			return latestRelease{}, fmt.Errorf("reading update manifest: missing version")
		}
		return latestRelease{
			Version: v,
			URL:     safeReleaseURL("", v),
		}, nil
	}
	if status != http.StatusNotFound || apiURL == "" {
		return latestRelease{}, err
	}

	body, _, err = fetchUpdateJSON(ctx, client, apiURL, "application/vnd.github+json")
	if err != nil {
		return latestRelease{}, err
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return latestRelease{}, fmt.Errorf("reading release info: %w", err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if v == "" {
		return latestRelease{}, fmt.Errorf("reading release info: missing tag")
	}
	return latestRelease{
		Version: v,
		URL:     safeReleaseURL(rel.HTMLURL, v),
	}, nil
}

func fetchUpdateJSON(ctx context.Context, client *http.Client, rawURL, accept string) ([]byte, int, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, 0, err
	}
	host := u.Hostname()
	if u.Scheme != "https" && !(u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1")) {
		return nil, 0, fmt.Errorf("refusing non-HTTPS update URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "ringo-updater")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpdateRespBytes))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func safeReleaseURL(raw, version string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, ringoReleasesPrefix) {
		return raw
	}
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v != "" && !strings.ContainsAny(v, "/?# \t\r\n") {
		return ringoReleasesPrefix + "tag/v" + v
	}
	return ringoReleasesURL
}

// compareVersions compares two semantic versions (with optional "v" prefix and
// prerelease identifiers), returning -1, 0, or 1.
func compareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := range 3 {
		if pa.core[i] != pb.core[i] {
			if pa.core[i] < pb.core[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case pa.pre == "" && pb.pre == "":
		return 0
	case pa.pre == "":
		return 1
	case pb.pre == "":
		return -1
	}
	ap := strings.Split(pa.pre, ".")
	bp := strings.Split(pb.pre, ".")
	for i := 0; i < len(ap) && i < len(bp); i++ {
		if ap[i] == bp[i] {
			continue
		}
		ai, aErr := strconv.Atoi(ap[i])
		bi, bErr := strconv.Atoi(bp[i])
		switch {
		case aErr == nil && bErr == nil:
			if ai < bi {
				return -1
			}
			return 1
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		default:
			if ap[i] < bp[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(ap) < len(bp):
		return -1
	case len(ap) > len(bp):
		return 1
	default:
		return 0
	}
}

type semver struct {
	core [3]int
	pre  string
}

func parseSemver(raw string) semver {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var out semver
	if i := strings.IndexByte(s, '-'); i >= 0 {
		out.pre = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil {
			out.core[i] = n
		}
	}
	return out
}
