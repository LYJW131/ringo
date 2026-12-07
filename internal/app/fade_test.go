package app

import (
	"image"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A cover that loads while its place shows fades in; one ready as its
// place first shows is there at once.
func TestArtFadesIn(t *testing.T) {
	bmp := ui.NewSignal[*ui.Bitmap](nil)
	var anim *ui.Animated
	tt := ui.NewTester(func() {
		anim = artIn(bmp.Get)
		ui.Box().Style(style.Width(40), style.Height(40), ui.LiveOpacity(anim))
	}, 100, 100)
	tt.Frame()
	if anim.Peek() != 0 {
		t.Fatalf("shown %v while loading", anim.Peek())
	}
	bmp.Set(ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 4, 4))))
	tt.Frame()
	tt.Advance(artFade.Duration / 3)
	if v := anim.Peek(); v <= 0 || v >= 1 {
		t.Errorf("shown %v a third of the way", v)
	}
	tt.Advance(artFade.Duration)
	if anim.Peek() != 1 {
		t.Errorf("shown %v once faded in", anim.Peek())
	}

	var readyAnim *ui.Animated
	ready := ui.NewTester(func() {
		readyAnim = artIn(bmp.Get)
		ui.Box().Style(style.Width(40), style.Height(40), ui.LiveOpacity(readyAnim))
	}, 100, 100)
	ready.Frame()
	if readyAnim.Peek() != 1 {
		t.Errorf("a cover ready at once shown %v", readyAnim.Peek())
	}
}
