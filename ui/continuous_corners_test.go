package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

func TestSetContinuousCornersOverridesRendering(t *testing.T) {
	prev := ContinuousCorners()
	t.Cleanup(func() { SetContinuousCorners(prev) })

	render := func(enabled bool) []byte {
		SetContinuousCorners(enabled)
		if ContinuousCorners() != enabled {
			t.Fatalf("ContinuousCorners() = %v, want %v", ContinuousCorners(), enabled)
		}
		tt := NewTester(func() {
			Box().Style(
				style.Width(120), style.Height(120),
				style.Padding(12),
				style.Background(style.RGB(18, 20, 26)),
			).Children(func() {
				Box().Style(
					style.Width(96), style.Height(96),
					style.Radius(28),
					style.Background(style.RGB(240, 244, 255)),
				)
			})
		}, 120, 120)
		defer tt.Close()
		tt.Frame()
		img := tt.Image()
		return append([]byte(nil), img.Pix...)
	}

	circular := render(false)
	continuous := render(true)
	diff := 0
	for i := 0; i < len(circular) && i < len(continuous); i += 4 {
		if circular[i] != continuous[i] || circular[i+1] != continuous[i+1] || circular[i+2] != continuous[i+2] {
			diff++
		}
	}
	if diff == 0 {
		t.Fatal("expected SetContinuousCorners(true) to change rendered corner pixels relative to false")
	}
}
