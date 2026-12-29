//go:build js

package gl

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
)

// Static images can sit out a few page transitions. Video, memory pressure
// and a long absence still let the renderer retire the texture.
func TestWebGLImageRevisit(t *testing.T) {
	canvas(t, 64, 64)
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	a := scene.NewImageRGBA(64, 64, make([]byte, 64*64*4))
	if r.imageTexture(a) == 0 {
		t.Fatal("image did not upload")
	}
	original := r.images[a.ID()]
	frame := scene.NewImageRGBA(4, 4, make([]byte, 4*4*4))
	frame.Surface = &scene.Surface{Format: scene.SurfaceBGRA}
	if r.imageTexture(frame) == 0 {
		t.Fatal("frame did not upload")
	}
	r.frame += 360
	r.sweep()
	if r.images[frame.ID()] != nil {
		t.Fatal("video borrowed bitmap retention")
	}
	runtime.KeepAlive(frame)
	if r.images[a.ID()] != original {
		t.Fatal("a page turn dropped a live thumbnail")
	}
	if r.imageTexture(a) == 0 || original.lastFrame != r.frame {
		t.Fatal("returning to the image did not refresh it")
	}
	r.frame += 960
	r.sweep()
	if r.images[a.ID()] != nil {
		t.Fatal("kept an unused image indefinitely")
	}
	r.imageTexture(a)
	// Charge a large texture without allocating one in the browser.
	r.images[a.ID()].w, r.images[a.ID()].h = 4096, 4096
	r.frame += 360
	r.sweep()
	if r.images[a.ID()] != nil {
		t.Fatal("kept an oversized image past the ordinary sweep")
	}
	runtime.KeepAlive(a)
}

// A texture left by a faded group can back the next group. Reuse cannot
// change an older layer that is still visible or carry pixels across.
func TestWebGLReusesDepartedLayer(t *testing.T) {
	_, read := canvas(t, 32, 16)
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	first, second, third := scene.NewCanvas(16, 16), scene.NewCanvas(16, 16), scene.NewCanvas(16, 16)
	first.Scene.Clear = scene.Color{R: 255, A: 255}
	second.Scene.Clear = scene.Color{B: 255, A: 255}
	third.Scene.Ops = []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: 8, H: 16}, Color: scene.Color{G: 255, A: 255}}}
	s := &scene.Scene{Width: 32, Height: 16}
	compare := func(a, b *scene.Image) {
		t.Helper()
		s.Images = []*scene.Image{a, b}
		s.Ops = []scene.Op{
			{Kind: scene.OpImage, ImageIdx: 1, Rect: scene.Rect{W: 16, H: 16}, Src: scene.Rect{W: 16, H: 16}},
			{Kind: scene.OpImage, ImageIdx: 2, Rect: scene.Rect{X: 16, W: 16, H: 16}, Src: scene.Rect{W: 16, H: 16}},
		}
		if err := r.Render(s); err != nil {
			t.Fatal(err)
		}
		gputest.Compare(t, "layers", read(), 32*4, s)
	}
	compare(first, second)
	// A cached canvas may temporarily be off screen.
	kept := scene.NewCanvas(16, 16)
	s.Canvases = []*scene.Image{kept}
	compare(first, second)
	extra := r.canvases[kept.ID()]
	s.Canvases = nil
	left, right := r.canvases[first.ID()].tex, r.canvases[second.ID()].tex
	first.Transient, second.Transient = true, true
	compare(first, third)
	if r.canvases[first.ID()].tex != left || r.canvases[third.ID()].tex != right || r.canvases[second.ID()] != nil {
		t.Fatal("failed to recycle only the departed layer")
	}
	compare(third, second)
	if r.canvases[kept.ID()] != extra {
		t.Fatal("recycled a retained canvas")
	}
	// The only transient layer is still visible, after the incoming one.
	// Visiting the new layer first must not force the old one to redraw.
	next := scene.NewCanvas(16, 16)
	next.Scene.Clear = scene.Color{G: 255, B: 255, A: 255}
	live := r.canvases[second.ID()].tex
	compare(next, second)
	if r.canvases[second.ID()].tex != live {
		t.Fatal("recycled a layer shown later in the same frame")
	}
	runtime.KeepAlive(third)
	runtime.KeepAlive(kept)
	runtime.KeepAlive(first)
}
