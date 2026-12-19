package raster

import (
	"image"
	"sync/atomic"

	"github.com/egoist/mygo/internal/scene"
)

// RenderRegion returns the pixels of area as Render would. The drawing
// surface still spans the whole scene: transforms, clips and texture
// coordinates don't move. Only the requested pixels are converted to RGBA.
func RenderRegion(s *scene.Scene, area image.Rectangle) *image.RGBA {
	area = area.Intersect(image.Rect(0, 0, s.Width, s.Height))
	if area.Empty() {
		return image.NewRGBA(image.Rectangle{})
	}
	dst := NewImage(s.Width, s.Height)
	drawRegion(dst, s, area)
	dst.Pix = dst.Pix[area.Min.Y*dst.Stride+4*area.Min.X:]
	dst.W, dst.H = area.Dx(), area.Dy()
	return &image.RGBA{Pix: dst.RGBA(), Stride: 4 * dst.W, Rect: area}
}

func drawRegion(dst *Image, s *scene.Scene, area image.Rectangle) {
	var r Renderer
	// A blur mixes pixels before the effect reads them. For unblurred
	// backdrops, ask the CPU effect to report every texel it reads in
	// frame coordinates, including all taps of filtered samples. Unknown
	// effects and nonlocal reads both require the whole frame.
	var missed atomic.Bool
	check := func(x, y int) {
		if !image.Pt(x, y).In(area) {
			missed.Store(true)
		}
	}
	for _, fx := range s.Effects {
		if fx.Effect == nil || !fx.Effect.Backdrop {
			continue
		}
		p, ok := r.d.pixels(fx.Effect).(interface{ TrackBackdrop(func(int, int)) })
		if !ok || fx.Blur != 0 {
			Render(dst, s)
			return
		}
		p.TrackBackdrop(check)
	}
	r.drawCanvases(s)
	r.d.draw(dst, s, area, r.opBounds(s))
	if missed.Load() {
		Render(dst, s)
	}
}
