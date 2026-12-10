# internal/video

- `internal/video`: fetches Apple Music animated-cover HLS renditions via `github.com/SyngUp/amcore-hiro-go/hls`, caches fragmented MP4s on disk with immediate post-write LRU trimming, and opens them with MyGo's native `github.com/egoist/mygo/ui/video` system video engine (AVFoundation on macOS, Media Foundation on Windows, GStreamer on Linux).
