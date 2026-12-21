package render

import (
	"errors"
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestHardwareTesterRendersAcrossSizes(t *testing.T) {
	rt, err := NewTester()
	if errors.Is(err, ErrNoHardwareGPU) {
		t.Skip("no hardware GPU available")
	}
	if err != nil {
		t.Fatalf("NewTester: %v", err)
	}
	defer rt.Close()
	if rt.Name() == "" {
		t.Fatal("expected non-empty hardware GPU name")
	}

	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGB(20, 40, 220))).Children(func() {
			ui.Box().Style(s.Width(40), s.Height(40), s.Background(s.RGB(240, 50, 30)))
		})
	}, 120, 80)
	defer tt.Close()
	tt.Frame()

	img, err := rt.Image(tt)
	if err != nil {
		t.Fatalf("Image(120x80): %v", err)
	}
	if img.Bounds() != image.Rect(0, 0, 120, 80) {
		t.Fatalf("bounds = %v, want (0,0)-(120,80)", img.Bounds())
	}
	if d := maxDiff(img, tt.Image()); d > 1 {
		t.Fatalf("GPU vs CPU max channel diff = %d, want <= 1", d)
	}
	boxPx := img.RGBAAt(10, 10)
	bgPx := img.RGBAAt(100, 60)
	if boxPx.R < 220 || boxPx.B > 50 {
		t.Fatalf("box pixel = %v, want red", boxPx)
	}
	if bgPx.B < 200 || bgPx.R > 40 {
		t.Fatalf("background pixel = %v, want blue", bgPx)
	}

	sub, err := rt.ImageRegion(tt, image.Rect(5, 5, 25, 25))
	if err != nil {
		t.Fatalf("ImageRegion: %v", err)
	}
	if sub.Bounds() != image.Rect(5, 5, 25, 25) {
		t.Fatalf("region bounds = %v, want (5,5)-(25,25)", sub.Bounds())
	}
	if sub.RGBAAt(10, 10) != boxPx {
		t.Fatalf("region pixel %v != full pixel %v", sub.RGBAAt(10, 10), boxPx)
	}

	// Dynamic resize on the same GPU context.
	tt.Resize(200, 100)
	tt.Frame()
	img2, err := rt.Image(tt)
	if err != nil {
		t.Fatalf("Image(200x100): %v", err)
	}
	if img2.Bounds() != image.Rect(0, 0, 200, 100) {
		t.Fatalf("resized bounds = %v, want (0,0)-(200,100)", img2.Bounds())
	}
	if d := maxDiff(img2, tt.Image()); d > 1 {
		t.Fatalf("resized GPU vs CPU max channel diff = %d, want <= 1", d)
	}
}
