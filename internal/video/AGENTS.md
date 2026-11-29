# internal/video

- `internal/video`: thin adapter over `github.com/AMDL-Web/amcore-go/motionvideo` mapping its `motionvideo.Decoder` frames onto `github.com/egoist/mygo/ui.VideoDecoder` for Apple Music's animated covers (AVFoundation via purego on macOS, embedded `h264.wasm` via wazero elsewhere, plus HLS selection and disk caching).
