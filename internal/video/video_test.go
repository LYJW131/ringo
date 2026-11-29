package video

import (
	"io"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPlayAndOpenAdapter(t *testing.T) {
	if !Supported() {
		t.Skip("no decoder on this machine")
	}
	data, err := os.ReadFile("testdata/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		open func([]byte) (ui.VideoDecoder, error)
	}{
		{"Open", func(b []byte) (ui.VideoDecoder, error) { return Open(b) }},
		{"Play", Play},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := tc.open(data)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if c, ok := d.(io.Closer); ok {
				defer c.Close()
			}

			f, err := d.Next()
			if err != nil {
				t.Fatalf("first frame: %v", err)
			}
			if f.Image == nil || f.Image.Bounds().Empty() || f.Duration <= 0 {
				t.Fatalf("invalid frame: image=%v duration=%v", f.Image != nil, f.Duration)
			}
			n := 1
			for {
				_, err := d.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("frame %d: %v", n, err)
				}
				n++
			}
			if n < 2 {
				t.Fatalf("decoded only %d frames", n)
			}
			if err := d.Rewind(); err != nil {
				t.Fatalf("Rewind: %v", err)
			}
			if f2, err := d.Next(); err != nil || f2.Image == nil {
				t.Fatalf("after Rewind: %v", err)
			}
		})
	}
}
