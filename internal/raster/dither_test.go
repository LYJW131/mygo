package raster

import (
	"bytes"
	"math"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// Eight levels over two thousand pixels would otherwise make flat bands
// 256 pixels wide. Each column should recover the unrounded mix on average.
func TestGradientKeepsFractionalLevels(t *testing.T) {
	t.Parallel()
	const w, h = 2048, 64
	a, b := scene.Color{R: 17, G: 17, B: 17, A: 255}, scene.Color{R: 25, G: 25, B: 25, A: 255}
	s := &scene.Scene{Width: w, Height: h, Stops: []scene.Stop{{At: 0, Color: a}, {At: 1, Color: b}},
		Ops: []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: w, H: h}, Gradient: [4]float32{0, 0, w, 0}, Color: a, Color2: b, Stops: [2]int32{0, 2}}}}
	im := NewImage(w, h)
	for _, kind := range []scene.Paint{scene.PaintLinear, scene.PaintLinearStops, scene.PaintRadial} {
		s.Ops[0].Paint = kind
		Render(im, s)
		var worst float64
		for x := range w {
			var sum float64
			for y := range h {
				tp := float64(x) + .5
				if kind == scene.PaintRadial {
					tp = math.Hypot(tp, float64(y)+.5)
				}
				want := 17 + 8*min(tp/w, 1)
				v := at(im, x, y)
				if v[3] != 255 || v[0] != v[1] || v[1] != v[2] || math.Abs(float64(v[0])-want) > 1.001 {
					t.Fatalf("paint %d (%d,%d)=%v at grey %.3f", kind, x, y, v, want)
				}
				sum += float64(v[0]) - want
			}
			worst = max(worst, math.Abs(sum/h))
		}
		if worst > .09 {
			t.Errorf("paint %d: worst column error %.3f levels", kind, worst)
		}
		other := NewImage(w, h)
		Render(other, s)
		if !bytes.Equal(im.Pix, other.Pix) {
			t.Fatalf("paint %d changed between frames", kind)
		}
	}
}

// Fading through transparent colors must leave alpha usable by clip masks
// and never introduce a channel brighter than the coverage. Sampling a
// different point in a constant fill must not move the screen-space grain.
func TestGradientPreservesPremultiplication(t *testing.T) {
	t.Parallel()
	c := scene.Color{R: 255, G: 93, A: 47}
	p := newPainter(&scene.Op{Paint: scene.PaintLinear, Color: c, Color2: c, Gradient: [4]float32{0, 0, 100, 0}}, .75, nil)
	for x := range 256 {
		at := float32(x) + .5
		got := p.pixel(0, 0, at, 3.5)
		if got != p.pixel(100, 0, at, 3.5) {
			t.Fatalf("noise moved with the fill at pixel %d", x)
		}
		if got[3] != p.c1[3] || got[0] != got[3] || got[2] != 0 || got[1] < 0 || got[1] > got[3] {
			t.Fatalf("invalid premultiplied color: %v", got)
		}
	}
}
