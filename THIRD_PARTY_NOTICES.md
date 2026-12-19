# Third-party notices

Ringo is under the [GNU Affero General Public License v3.0](LICENSE). It is built on, and ships with, the work of
others, under the licenses below. Each is as its own project states it; where Ringo ships a built form of something,
this says where its source is and how that form is rebuilt.

## What Ringo began as

| Work | License | In Ringo |
| --- | --- | --- |
| [MyGo Music](https://github.com/egoist/mygo-music), by EGOIST | AGPL-3.0 | Ringo is a fork of it: the player, the windows and the views it keeps are MyGo Music's, and its commits are in Ringo's history. |
| [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music) | AGPL-3.0 | The Apple Music source (`internal/applemusic`) is this plugin, ported to Go. |

## Code translated or copied into Ringo

| Work | License | In Ringo |
| --- | --- | --- |
| [MyGo](https://github.com/egoist/mygo)'s package `audio` | MIT | `github.com/SyngUp/amcore-hiro-go/player/audio` is a copy of it, changed so that its output follows the music's own sample rate. |

## Go modules built into the app

| Module | License |
| --- | --- |
| [github.com/SyngUp/amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go), [github.com/SyngUp/amcore-hiro-go/player](https://github.com/SyngUp/amcore-hiro-go/tree/main/player) | AGPL-3.0 |
| [github.com/egoist/mygo](https://github.com/egoist/mygo) via [github.com/LYJW131/mygo](https://github.com/LYJW131/mygo) | MIT |
| [github.com/Eyevinn/mp4ff](https://github.com/Eyevinn/mp4ff) | MIT |
| [github.com/ebitengine/purego](https://github.com/ebitengine/purego) | Apache-2.0 |
| [github.com/go-text/typesetting](https://github.com/go-text/typesetting) | Unlicense or BSD-3-Clause |
| [github.com/tphakala/go-flac](https://github.com/tphakala/go-flac) | MIT |
| [github.com/tphakala/simd](https://github.com/tphakala/simd) | MIT |
| [golang.org/x/image](https://pkg.go.dev/golang.org/x/image), [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys), [golang.org/x/text](https://pkg.go.dev/golang.org/x/text), [golang.org/x/time](https://pkg.go.dev/golang.org/x/time) | BSD-3-Clause |

The list is what `go list -deps .` names; `go.mod` pins each module's version, and each module carries its license's
text. AAC decoding uses the platform's installed media libraries, not a decoder bundled with Ringo.

## Names and marks

Apple Music is a trademark of Apple Inc. Dolby and Dolby Atmos are trademarks of Dolby Laboratories. Ringo is not
affiliated with either, and draws neither's marks: where an Apple mark shows, it is in a picture Apple's service sent.
