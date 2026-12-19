<div align="center">

<img src="resources/icon.png" width="112" alt="Ringo">

# Ringo

**A native desktop client for Apple Music**

Written in Go, its windows drawn by [MyGo](https://github.com/egoist/mygo)'s native UI rather than a web page. For macOS, Windows and Linux.

[简体中文](README.md) · **English**

[![Test](https://github.com/LYJW131/ringo/actions/workflows/test.yml/badge.svg)](https://github.com/LYJW131/ringo/actions/workflows/test.yml)

</div>

> [!IMPORTANT]
> Ringo is a personal project. It has nothing to do with Apple and isn't endorsed by it. It uses the music.apple.com web player's own API, which isn't public and may change at any time; using Apple Music this way likely goes against Apple's terms of service, and an account may be restricted for it. Use only your own account with an active subscription, at your own risk.

## What it does

- **Home, New and Radio** as Apple Music lays them out: heroes, shelves of covers, songs in columns, what's on the air, each section with its See All.
- **Search** opens on Apple Music's categories, and lists top results, artists, albums, songs, playlists, stations and videos on one page.
- **The library & Pinned items**: Recently Added (headed by when things were added), Artists, Albums, Songs, Made for You, All Playlists, and sidebar **Pinned** items (pin, unpin, and reorder by dragging). Albums and Songs sort by title or by when they were added, keep to favorites, and can be searched; what comes next is fetched ahead, so scrolling doesn't wait. Songs you uploaded to your library play too.
- **Albums, artists and playlists** with the editors' notes, a background in the cover's colors, badges for how an album sounds at its best, the songs most played, and what else to hear. An album names its record label and opens its page, and one the library has only some of offers Show Complete Album. An artist's page is headed, and lists its Top Songs, as Music on the Mac does.
- **Animated Art**: where Apple Music has a cover moving, it plays without sound, over and over, at the head of an album's or a playlist's page, across the top of an artist's, and on Home's tall cards. It can be turned off in the settings, and stays still while the system asks for less motion.
- **Playback & quality**: powered by the pure-Go (`CGO_ENABLED=0`) native engine [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go) across all six platforms (`darwin/{arm64,amd64}`, `windows/{amd64,arm64}`, `linux/{amd64,arm64}`) with zero external wrapper daemons or VMs. Sign in directly with your **Apple ID** in the app to stream 256 kbps AAC, High Efficiency's 64 kbps HE-AAC, lossless up to 24-bit/192 kHz ALAC, and Dolby Atmos songs as their version for headphones (binaural rendering) or for speakers (stereo downmix), plus in-app subscription status and authorized device slot management. The player bar shows the active audio quality, and macOS supports matching hardware sample rate.
- **Sound Check** evens out how loud songs play, by the loudness Apple measured of each; an album played in order keeps the loudness of the album, and so how its songs stand to one another.
- **Lyrics** that follow the song word by word: the line being sung is sharp and the others soften with distance, a new line comes as a wave down the lines, and light sweeps through each word. A duet's singers take the two sides, backing vocals follow smaller, and dots breathe through an interlude. Translations show where there are any, and lyrics without timing are there to read.
- **Play Next and Play Last**, adding to the library and taking out of it, Favorite (a thing is added to the library before it's a favorite, as in Apple Music), adding to playlists, making and editing playlists, and AutoPlay.
- **What a desktop app has**: media keys, a tray icon, a notch player on macOS, light and dark, session restore, a song cache.
- English and Simplified Chinese, in Apple Music's own words.

Not there yet: playing music videos, Replay, social profiles, concerts.

## Screenshots

| | |
| --- | --- |
| ![Home (3:4 editorial cards, Pinned items & Recently Played)](docs/screenshots/home.jpg) | ![Playlist (cover-tinted backdrop & track list)](docs/screenshots/playlist.jpg) |
| ![Artist (full-bleed hero, Latest Release & Top Songs)](docs/screenshots/artist.jpg) | ![Album (cover-tinted backdrop, quality badge & more by artist)](docs/screenshots/album.jpg) |
| ![Library (sort, favorites filter & in-page search)](docs/screenshots/library.jpg) | ![Vinyl word-by-word lyrics stage](docs/screenshots/lyrics.jpg) |
| ![Multi-account & built-in Apple ID lossless sign-in](docs/screenshots/accounts.jpg) | ![Aggregated search](docs/screenshots/search.jpg) |

Screenshots of the real window on macOS (Simplified Chinese UI, personal account details redacted), highlighting the native Apple Music views unique to Ringo.

## Download & Auto-Updates

Get the package for your platform from [Releases](https://github.com/LYJW131/ringo/releases), or use the one-line install scripts (supports in-app Ed25519-verified delta auto-updates):

- **Windows**: run `ringo-setup-*.exe` (installs per-user and supports in-app auto-updates; not yet code-signed — choose "More info › Run anyway" if SmartScreen prompts), or run in PowerShell:
  ```powershell
  irm https://github.com/LYJW131/ringo/releases/latest/download/install.ps1 | iex
  ```
- **Linux** (requires GTK 4.14+; animated covers and AAC playback use GStreamer):
  - For AAC playback, including High Efficiency, install `gstreamer1.0-plugins-base` and `gstreamer1.0-libav` on Debian/Ubuntu, or `gst-plugins-base` and `gst-libav` on Arch.
  - **Recommended (supports in-app auto-updates)**: install into `~/.local/ringo.app` (or extract the `.tar.gz` into a user-writable folder):
    ```sh
    curl -fsSL https://github.com/LYJW131/ringo/releases/latest/download/install.sh | sh
    ```
  - **System packages (`.deb` / `.rpm`)**: install into `/opt/ringo` and update via your package manager; "Check for Updates" still checks for new releases and offers a direct link to GitHub Releases.
- **macOS**: download the `.dmg` and drag Ringo to Applications, or use the same `install.sh` one-liner above (supports in-app auto-updates). Packages are signed with an Apple Developer ID certificate and notarized, so they open directly.

> [!NOTE]
> `v0.3.0` and earlier builds didn't ship with an update feed embedded; install a newer release once manually to enable automatic updates going forward.

## Signing in

Sign in directly inside the app with your Apple ID, password, and two-factor verification code from the first-launch sign-in page or Settings › Account › Add Account…. Built-in pure-Go engine [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go) handles device provisioning, authentication, token refresh, and FairPlay decryption directly in-process with zero external wrappers, VMs, or native runtime binaries across macOS (arm64/amd64), Windows (amd64/arm64), and Linux (amd64/arm64), ready for lossless playback out of the box.

You can sign in to multiple Apple ID accounts, each keeping its own state, and switch between them with a click from the account menu at the foot of the sidebar or in Settings › Account. The top card displays the active account; below it, all added accounts appear side by side with their profile picture and name, region, `Apple ID` and `Lossless` badges, subscription status, and uniform **Active / Switch** buttons. Each row's `...` menu lets you manage authorized devices (view and unbind unused device slots) or remove the account.

Signed out, choose Not Now to browse the catalog, search, and open pages. Playing, the library, and personal recommendations require signing in.

## Lossless, High Efficiency and Dolby Atmos

Lossless, Hi-Res Lossless, High Efficiency, and Dolby Atmos are decrypted and streamed natively in-process by [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go) with zero loopback ports or background helper processes.

1. Sign in with your **Apple ID** on the first-launch page or in Settings › Account.
2. Set Streaming to High Efficiency (HE-AAC, 64 kbps), Lossless (up to 24-bit/48 kHz) or Hi-Res Lossless (up to 24-bit/192 kHz) in Settings › Playback.
3. Set Dolby Atmos to Headphones or Speakers: songs with a Dolby Atmos version then play as Apple's rendering of it for headphones (heard in space only through headphones, without head tracking), or as Dolby's mix of it down to stereo. Both are 256 kbps AAC, so those songs no longer play lossless. Ringo plays stereo only, and doesn't decode the 5.1 bed.

Quality Preference tries the selected tier first and falls back when needed. The default policy can also reuse a higher-quality cached copy. Prefer Stability tries AAC and then HE-AAC before lossless or Atmos, regardless of network speed. Exact Quality skips songs missing the selected tier. These preferences update the next song without interrupting the current one.

Under Settings › Playback › Audio Output, select a device for this session, refresh the list, choose an equalizer preset and inspect the source, decoder and output formats. Signal Path labels the mixer rate when the device rate is unknown. Prepared songs play back to back by default. You can choose a 3, 6 or 9 second crossfade. Late buffering can shorten the overlap.

The decoder removes AAC padding only when reliable timing or edit information is available. Silence in the recording is preserved. Ringo uses shared output. Matching the hardware rate alone does not establish bit-perfect playback.

Ringo automatically retries interrupted transfers. If recovery fails, the song stays selected. Press Play to retry from the last position or reconnect at the live edge for radio. Switching accounts stops playback and keeps the queue. Resume to request audio under the new account.

## Building

You need [Go](https://go.dev/dl/) 1.27 or later, and [Bun](https://bun.sh) to evaluate `mygo.config.ts`. There is no cgo, so any machine builds the apps of all three platforms.

```bash
go tool mygo dev
```

```bash
go tool mygo build -platform darwin/arm64,windows/amd64,linux/amd64
```

```bash
go test ./...
```

The apps land in `build/`: a `.app` and a `.dmg` for macOS, an `.exe` and an installer for Windows, an executable, a `.deb`, a `.rpm` and a `.tar.gz` for Linux.

Every push to `main` and every pull request runs [Test](.github/workflows/test.yml): the format, `go vet`, the build for all six platforms, and every test on Linux and macOS. Pushing a tag that starts with `v` has [Release](.github/workflows/release.yml) build the apps of the three platforms into a draft release, which is published by hand. What a coding agent should know of the project is in [AGENTS.md](AGENTS.md).

### Checking native playback

The [cold-cache playback report (in Chinese)](docs/performance/2026-12-14-cold-start/README.md) compares nine releases from v0.3.11 through v1.3.2. It includes timings for 600 interleaved starts across five releases and an offline tool to reproduce the results.

Point `APPLE_MUSIC_NATIVE_DIR` at an existing single-account session directory containing `device.json` and `session.json`. These tests use temporary copies with listening history off. They read audio from Apple Music without initiating login or provisioning.

```bash
go test -count=1 ./internal/applemusic -run '^TestLive(SignedIn|Lossless|QualityFallback|Qualities|SoundCheck|AlbumLoudness|Radio)$'
```

Availability varies by storefront. Use `APPLE_MUSIC_HIRES_SONG`, `APPLE_MUSIC_48K_SONG`, `APPLE_MUSIC_ATMOS_SONG` and `APPLE_MUSIC_SONG` to select a Hi-Res, 48 kHz, Atmos or general test track respectively. Keep credentials outside the repository.

## Ringo and the plugin

Ringo's Apple Music code began as a MyGo Music plugin, [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music). Today Ringo runs on the pure-Go native in-process engine [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go) across all six platforms, while owning the app itself—bringing Apple Music layouts, animated covers, sidebar Pinned items, library sorting and filtering, one-click multi-account switching, quality badges in the player bar, and AutoPlay. See [the plugin's README](https://github.com/LYJW131/mygo-music-apple-music/blob/main/README.en.md#ringo) for the feature table and visual side-by-side comparison.

## Privacy

- No analytics, no tracking. Aside from checking GitHub Releases for updates (which can be disabled in Settings) and any OpenTelemetry endpoint you explicitly configure, Ringo talks directly to Apple's servers and nothing else.
- Your Apple ID password is kept in memory only during sign-in and two-factor verification and is never written to disk. Session credentials, device provisioning state, and cached media-user-token are stored locally in the app's data folder and sent only to Apple; removing an account deletes this local copy only.
- With Use Listening History on, which it is by default, what plays is reported to Apple as its web player reports it: each song's start, pauses, resumes, seeking and end, and the album, playlist or station it plays from, for Recently Played, Replay and recommendations. Quitting waits up to 2 seconds to send the end of the song playing. Turn it off in Settings › General, and nothing is sent.
- Audio is decrypted on this computer. Ringo plays it; it has no way to save a song as a file.

## Credits & License

[AGPL-3.0](LICENSE). What Ringo is built on and ships with, and each one's license, is in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

- The player and the base of the interface come from [MyGo Music](https://github.com/egoist/mygo-music) (AGPL-3.0); the UI framework is [MyGo](https://github.com/egoist/mygo).
- The Apple Music code is a port of [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music); playback, native protocol, and lossless decryption are powered by [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go), whose original implementation comes from [Hiro](https://github.com/SyngUp/Hiro) (named after [Hiro Shinosawa (篠澤広)](https://bangumi.tv/character/153582)).
- For High Efficiency playback, the [MyGo fork](https://github.com/LYJW131/mygo) decodes HE-AAC using AudioToolbox on macOS, Media Foundation on Windows and GStreamer on Linux.
- The brand is described in [brand/README.md](brand/README.md). Ringo's name and mark use none of Apple's trademarks; Apple Music is a trademark of Apple Inc.
