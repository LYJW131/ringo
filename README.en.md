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
- **Playback & quality**: built on [amcore-go](https://github.com/AMDL-Web/amcore-go) and [native-lite](https://github.com/AMDL-Web/native-lite). Web sign-in plays whole songs as 256 kbps AAC; with built-in **Apple ID** sign-in (native, no VM) or a remote wrapper, it plays lossless up to 24-bit/192 kHz ALAC, High Efficiency's 64 kbps HE-AAC, and Dolby Atmos songs as their version for headphones (binaural rendering) or for speakers (stereo downmix). The player bar shows the active audio quality, and macOS supports matching hardware sample rate.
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

- **Windows**: run `ringo-setup-*.exe` (installs per-user and supports in-app auto-updates), or run in PowerShell:
  ```powershell
  irm https://github.com/LYJW131/ringo/releases/latest/download/install.ps1 | iex
  ```
- **Linux**:
  - **Recommended (supports in-app auto-updates)**: install into `~/.local/ringo.app` (or extract the `.tar.gz` into a user-writable folder):
    ```sh
    curl -fsSL https://github.com/LYJW131/ringo/releases/latest/download/install.sh | sh
    ```
  - **System packages (`.deb` / `.rpm`)**: install into `/opt/ringo` and update via your package manager; "Check for Updates" still checks for new releases and offers a direct link to GitHub Releases.
- **macOS**: download the `.dmg` or use the same `install.sh` one-liner above (supports in-app auto-updates). The `.dmg` isn't notarized, so the first launch has to be allowed in System Settings › Privacy & Security.

> [!NOTE]
> `v0.3.0` and earlier builds didn't ship with an update feed embedded; install a newer release once manually to enable automatic updates going forward.

## Signing in

You can sign in to several accounts and switch between them with a click, in the account menu at the foot of the sidebar or in Settings › Account. The top card displays the active account, and Settings › Account › Add Account… offers three sign-in tabs (covering five account modes), with each account keeping its own:

1. **Apple ID (default, built-in local wrapper)**: sign in directly with Apple ID, password, and two-factor verification code inside the app. The bundled native [native-lite](https://github.com/AMDL-Web/native-lite) backend holds the account and plays lossless out of the box, with no VM or external setup required (macOS Apple silicon, Windows x64, and Linux x64).
2. **Web (web sign-in / manual token)**: sign in on Apple's own page (passkeys and security keys aren't supported), or paste the `media-user-token` cookie from [music.apple.com](https://music.apple.com). Plays 256 kbps AAC.
3. **Remote Wrapper (remote account / remote wrapper + token)**: connect to a remote [wrapper-manager](https://github.com/AMDL-Web/wrapper/tree/amdl/manager) using its address, optional key, and exact account (Apple ID or instance ID; empty uses the only or first ready account) so it supplies and refreshes the token; or also paste your own `media-user-token` so the wrapper only decrypts. Both modes play lossless.

All accounts stand side by side in the list with their profile picture and name, region, method badge (`Apple ID` / `Web Sign-In` / `Remote Wrapper`), lossless badge, and uniform **Active / Switch** buttons; each row's `...` menu edits fields, signs out, or removes the account.

Signed out, you can browse the catalog, search and open pages. Playing, the library and recommendations need an account.

## Lossless, High Efficiency and Dolby Atmos

Lossless, Hi-Res Lossless, High Efficiency and Dolby Atmos play through the current account's wrapper: either the built-in native wrapper (**Apple ID** sign-in) or a remote [wrapper-manager](https://github.com/AMDL-Web/wrapper/tree/amdl/manager). Switching accounts switches the wrapper used to decrypt; the built-in local wrapper starts on demand and shuts down after 5 idle minutes; an account without a wrapper plays AAC.

1. Add the account under **Apple ID** or **Remote Wrapper** in Settings › Account.
2. Set Streaming to High Efficiency (HE-AAC, 64 kbps), Lossless (up to 24-bit/48 kHz) or Hi-Res Lossless (up to 24-bit/192 kHz) in Settings › Playback.
3. Set Dolby Atmos to Headphones or Speakers: songs with a Dolby Atmos version then play as Apple's rendering of it for headphones (heard in space only through headphones, without head tracking), or as Dolby's mix of it down to stereo. Both are 256 kbps AAC, so those songs no longer play lossless. Ringo plays stereo only, and doesn't decode the 5.1 bed.

Without a wrapper, or where a song has none of what's asked, it plays as 256 kbps AAC. Anyone who can reach the wrapper's port can use the accounts it holds: don't expose one without a key to the internet.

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

The apps land in `build/`: a `.app` and a `.dmg` for macOS, an `.exe` and an installer for Windows, an executable, a `.deb` and a `.tar.gz` for Linux.

Every push to `main` and every pull request runs [Test](.github/workflows/test.yml): the format, `go vet`, the build for all six platforms, and every test on Linux and macOS. Pushing a tag that starts with `v` has [Release](.github/workflows/release.yml) build the apps of the three platforms into a draft release, which is published by hand. What a coding agent should know of the project is in [AGENTS.md](AGENTS.md).

## Ringo and the plugin

Ringo's Apple Music code began as a MyGo Music plugin, [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music). Today both share the same underlying playback, decryption, Sound Check, listening history, and local/remote wrapper stack via [amcore-go](https://github.com/AMDL-Web/amcore-go) and [native-lite](https://github.com/AMDL-Web/native-lite); the difference is mainly the UI layer and app-level integration. A plugin can only hand its host data through the plugin interface, while Ringo owns the app itself—bringing Apple Music layouts, animated covers, sidebar Pinned items, library sorting and filtering, one-click multi-account switching, quality badges in the player bar, and AutoPlay. See [the plugin's README](https://github.com/LYJW131/mygo-music-apple-music/blob/main/README.en.md#ringo) for the feature table and visual side-by-side comparison.

## Privacy

- No analytics, no tracking. Ringo talks to Apple's servers and to the wrapper you name, and nothing else.
- The media-user-token is kept in plain text in the app's data folder on this computer and sent only to Apple. Signing out removes this copy only.
- With Use Listening History on, which it is by default, what plays is reported to Apple as its web player reports it: each song's start, pauses, resumes, seeking and end, and the album, playlist or station it plays from, for Recently Played, Replay and recommendations. Quitting waits up to 2 seconds to send the end of the song playing. Turn it off in Settings › General, and nothing is sent.
- Audio is decrypted on this computer. Ringo plays it; it has no way to save a song as a file.

## Credits and license

[AGPL-3.0](LICENSE). What Ringo is built on and ships with, and each one's license, is in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

- The player and the base of the interface come from [MyGo Music](https://github.com/egoist/mygo-music) (AGPL-3.0); the UI framework is [MyGo](https://github.com/egoist/mygo).
- The Apple Music code is a port of [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music); playback and lossless share [amcore-go](https://github.com/AMDL-Web/amcore-go) and [native-lite](https://github.com/AMDL-Web/native-lite), building on [apple-music-downloader](https://github.com/AMDL-Web/apple-music-downloader), [wrapper](https://github.com/WorldObservationLog/wrapper) and [Temari](https://github.com/WorldObservationLog/Temari).
- Covers that move are decoded by [FFmpeg](https://ffmpeg.org)'s H.264 decoder (LGPL-2.1 or later), built as WebAssembly and run by [wazero](https://wazero.io) (Apache-2.0); `internal/video/wasm/build.sh` rebuilds it from sources at pinned versions.
- High Efficiency's HE-AAC is decoded by FFmpeg's AAC decoder (LGPL-2.1 or later), built as WebAssembly and run by wazero too; `player/heaac/wasm/build.sh` in `github.com/AMDL-Web/amcore-go` rebuilds it from sources at pinned versions.
- The brand is described in [brand/README.md](brand/README.md). Ringo's name and mark use none of Apple's trademarks; Apple Music is a trademark of Apple Inc.
