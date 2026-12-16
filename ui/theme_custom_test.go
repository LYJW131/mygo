package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

func TestCustomThemeSlotsResolveAndRepaint(t *testing.T) {
	slot := style.Custom(3)
	if !slot.Themed() {
		t.Fatal("style.Custom(3).Themed() = false, want true")
	}
	if slot.Token() != 0 {
		t.Fatalf("style.Custom(3).Token() = %d, want 0", slot.Token())
	}
	if idx, ok := slot.CustomIndex(); !ok || idx != 3 {
		t.Fatalf("style.Custom(3).CustomIndex() = (%d, %v), want (3, true)", idx, ok)
	}

	thA := DarkTheme()
	thA.Custom[3] = style.RGB(200, 40, 80)
	thB := DarkTheme()
	thB.Custom[3] = style.RGB(30, 180, 120)

	if got := thA.Resolve(slot); got != style.RGB(200, 40, 80) {
		t.Fatalf("thA.Resolve(slot) = %v, want (200,40,80)", got)
	}
	if got := thA.Resolve(slot.Alpha(0.5)); got.R != 200 || got.A < 126 || got.A > 129 {
		t.Fatalf("thA.Resolve(slot.Alpha(0.5)) = %v, want alpha ~128", got)
	}

	staticBox := style.Of(style.Width(40), style.Height(40), style.Background(slot))
	var ctx *Context
	tt := NewTester(func() {
		ctx = Current()
		ctx.SetTheme(thA)
		Row().Children(func() {
			Box().Style(staticBox)
			Themed(thB).Style(style.Width(40), style.Height(40)).Children(func() {
				Box().Style(staticBox)
			})
		})
	}, 80, 40)

	img := tt.Image()
	p1 := img.RGBAAt(20, 20)
	p2 := img.RGBAAt(60, 20)
	if p1.R != 200 || p1.G != 40 || p1.B != 80 {
		t.Fatalf("window box pixel = %v, want thA (200,40,80)", p1)
	}
	if p2.R != 30 || p2.G != 180 || p2.B != 120 {
		t.Fatalf("Themed(thB) box pixel = %v, want thB (30,180,120)", p2)
	}

	// Switching window theme repaints the staticBox without remounting.
	ctx.SetTheme(thB)
	tt.Frame()
	img2 := tt.Image()
	p1After := img2.RGBAAt(20, 20)
	if p1After.R != 30 || p1After.G != 180 || p1After.B != 120 {
		t.Fatalf("after SetTheme(thB), window box pixel = %v, want (30,180,120)", p1After)
	}
}
