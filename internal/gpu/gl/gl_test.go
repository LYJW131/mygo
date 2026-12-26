//go:build linux && !android && (amd64 || arm64 || loong64)

package gl

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

// apis are the APIs the renderer draws with: OpenGL 3.3 and OpenGL ES 3.0.
var apis = []struct {
	name string
	es   bool
}{{"OpenGL", false}, {"OpenGL ES", true}}

// offscreen makes a context current on the calling thread, without a
// window, with a framebuffer of w×h pixels (see Offscreen), or skips t.
// read returns its pixels as the CPU renderer draws them.
func offscreen(t *testing.T, es bool, w, h int) (read func() []byte) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o, err := NewOffscreen(es, w, h)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(o.Release)
	t.Log(o.Info())
	return func() []byte {
		pix, err := ReadFramebuffer(w, h)
		if err != nil {
			t.Fatal(err)
		}
		return pix
	}
}

// A frame drawing straight into its target need not ask GL what it is.
// Passes that leave it must put it back, even when it isn't framebuffer 0,
// and a failed backdrop attachment must leave no stale size behind.
func TestFramebufferBindingQueries(t *testing.T) {
	shaderCanvasEffect := &scene.Effect{
		Name:   "canvas-sample",
		Shader: &scene.ShaderLayout{},
		GLSL: `
uniform sampler2D T0;
uniform ivec4 uShaderFlipRows;
vec4 effect(vec2 p, Effect e) {
	ivec2 q = ivec2(clamp(p - e.rect.xy, vec2(0.0), vec2(textureSize(T0, 0) - 1)));
	if (uShaderFlipRows.x > 0) {
		q.y = uShaderFlipRows.x - 1 - q.y;
	}
	return texelFetch(T0, q, 0);
}`,
	}
	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			const size = 32
			read := offscreen(t, api.es, size, size)
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Release()

			get := glGetIntegerv
			defer func() { glGetIntegerv = get }()
			queries := 0
			glGetIntegerv = func(name uint32, data *int32) {
				if name == glFramebufferBinding {
					queries++
				}
				get(name, data)
			}
			boundFB := func() int32 {
				var fb int32
				get(glFramebufferBinding, &fb)
				return fb
			}

			outer := boundFB()
			if outer == 0 {
				t.Fatal("offscreen test framebuffer is 0, want a non-zero outer FBO")
			}
			rect := scene.Rect{W: size, H: size}
			draw := func(name string, s *scene.Scene, wantFB int32, wantQueries int) {
				t.Helper()
				queries = 0
				if err := r.Render(s); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if fb := boundFB(); fb != wantFB || queries != wantQueries {
					t.Errorf("%s: framebuffer %d after %d queries, want %d after %d", name, fb, queries, wantFB, wantQueries)
				}
			}

			// Plain fill frame: 0 queries across 2 consecutive frames.
			plain := &scene.Scene{
				Width: size, Height: size,
				Ops: []scene.Op{{Kind: scene.OpFill, Rect: rect, Color: scene.Color{R: 30, G: 120, B: 210, A: 255}}},
			}
			for frame := range 2 {
				draw("plain fill", plain, outer, 0)
				gputest.Compare(t, "gl-fb-plain", read(), size*4, plain)
				if frame == 0 {
					plain.Ops[0].Color.G = 160
				}
			}

			// Two plain canvases: 1 query (lazy on first visited canvas), across 2 consecutive frames.
			c1, c2 := scene.NewCanvas(8, 8), scene.NewCanvas(12, 12)
			c1.Scene.Ops = []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: 8, H: 8}, Color: scene.Color{R: 220, G: 40, B: 40, A: 255}}}
			c2.Scene.Ops = []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: 12, H: 12}, Color: scene.Color{R: 40, G: 180, B: 60, A: 255}}}
			twoCanvases := &scene.Scene{
				Width: size, Height: size,
				Clear:    scene.Color{R: 240, G: 240, B: 240, A: 255},
				Canvases: []*scene.Image{c1, c2},
				Ops: []scene.Op{
					{Kind: scene.OpImage, Rect: scene.Rect{X: 2, Y: 2, W: 8, H: 8}, Image: c1, Src: scene.Rect{W: 8, H: 8}},
					{Kind: scene.OpImage, Rect: scene.Rect{X: 14, Y: 10, W: 12, H: 12}, Image: c2, Src: scene.Rect{W: 12, H: 12}},
				},
			}
			for range 2 {
				draw("two canvases", twoCanvases, outer, 1)
				gputest.Compare(t, "gl-fb-two-canvases", read(), size*4, twoCanvases)
			}

			// New backdrop and reused backdrop: 1 query each.
			backdropScene := &scene.Scene{
				Width: size, Height: size,
				Ops: []scene.Op{
					{Kind: scene.OpFill, Rect: rect, Color: scene.Color{R: 20, G: 80, B: 180, A: 255}},
					{Kind: scene.OpFill, Rect: scene.Rect{X: 4, Y: 4, W: 12, H: 24}, Color: scene.Color{R: 230, G: 90, B: 30, A: 255}},
					{Kind: scene.OpEffect, Rect: scene.Rect{X: 4, Y: 4, W: 16, H: 16}},
				},
				Effects: []scene.EffectOp{{Effect: gputest.LensEffect, Blur: 2, Params: [5][4]float32{{1}, {1, 1, 1, 0.25}}}},
			}
			draw("new backdrop", backdropScene, outer, 1)
			gputest.Compare(t, "gl-fb-new-backdrop", read(), size*4, backdropScene)
			draw("reused backdrop", backdropScene, outer, 1)
			gputest.Compare(t, "gl-fb-reused-backdrop", read(), size*4, backdropScene)

			// Explicit distinct non-zero outer FBO preserved across plain, canvas, and backdrop frames.
			extraTex := newTexture(glRGBA8, glRGBA, size, size, nil, 0)
			var extraFB uint32
			glGenFramebuffers(1, &extraFB)
			glBindFramebuffer(glFramebuffer, extraFB)
			glFramebufferTexture2D(glFramebuffer, glColorAttachment0, glTexture2D, extraTex, 0)
			defer func() {
				glBindFramebuffer(glFramebuffer, uint32(outer))
				glDeleteFramebuffers(1, &extraFB)
				glDeleteTextures(1, &extraTex)
			}()
			if int32(extraFB) == 0 || int32(extraFB) == outer {
				t.Fatalf("extra framebuffer = %d, want non-zero and distinct from %d", extraFB, outer)
			}
			draw("extra FBO plain", plain, int32(extraFB), 0)
			gputest.Compare(t, "gl-fb-extra-plain", read(), size*4, plain)
			c1.Changed()
			draw("extra FBO canvases", twoCanvases, int32(extraFB), 1)
			gputest.Compare(t, "gl-fb-extra-canvases", read(), size*4, twoCanvases)
			draw("extra FBO backdrop", backdropScene, int32(extraFB), 1)
			gputest.Compare(t, "gl-fb-extra-backdrop", read(), size*4, backdropScene)
			glBindFramebuffer(glFramebuffer, uint32(outer))

			// Nested canvas (discovered through another canvas's OpImage): 1 query across 2 frames.
			inner := scene.NewCanvas(8, 8)
			inner.Scene.Ops = []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: 8, H: 8}, Color: scene.Color{R: 250, G: 204, B: 21, A: 255}}}
			parent := scene.NewCanvas(16, 16)
			parent.Scene.Ops = []scene.Op{
				{Kind: scene.OpFill, Rect: scene.Rect{W: 16, H: 16}, Color: scene.Color{R: 37, G: 99, B: 235, A: 255}},
				{Kind: scene.OpImage, Rect: scene.Rect{X: 4, Y: 4, W: 8, H: 8}, Image: inner, Src: scene.Rect{W: 8, H: 8}},
			}
			nested := &scene.Scene{
				Width: size, Height: size,
				Clear: scene.Color{R: 245, G: 245, B: 245, A: 255},
				Ops:   []scene.Op{{Kind: scene.OpImage, Rect: scene.Rect{X: 8, Y: 8, W: 16, H: 16}, Image: parent, Src: scene.Rect{W: 16, H: 16}}},
			}
			for frame := range 2 {
				draw("nested canvas", nested, outer, 1)
				gputest.Compare(t, "gl-fb-nested-canvas", read(), size*4, nested)
				if frame == 0 {
					inner.Scene.Ops[0].Color = scene.Color{R: 30, G: 210, B: 120, A: 255}
					inner.Changed()
					parent.Changed()
				}
			}

			// Shader-referenced canvas (referenced only through EffectOp.Images, not s.Canvases or OpImage).
			shaderCanvas := scene.NewCanvas(16, 16)
			shaderCanvas.Scene.Ops = []scene.Op{
				{Kind: scene.OpFill, Rect: scene.Rect{W: 16, H: 8}, Color: scene.Color{R: 10, G: 200, B: 50, A: 255}},
				{Kind: scene.OpFill, Rect: scene.Rect{Y: 8, W: 16, H: 8}, Color: scene.Color{R: 210, G: 30, B: 40, A: 255}},
			}
			shaderScene := &scene.Scene{
				Width: size, Height: size,
				Clear:   scene.Color{A: 255},
				Ops:     []scene.Op{{Kind: scene.OpEffect, Rect: scene.Rect{W: 16, H: 16}}},
				Effects: []scene.EffectOp{{Effect: shaderCanvasEffect, Images: [4]*scene.Image{shaderCanvas}}},
			}
			for range 2 {
				draw("shader-referenced canvas", shaderScene, outer, 1)
				pix := read()
				// BGRA rows from the top: top half green, bottom half red.
				top := pix[(2*size+2)*4:][:4]
				bot := pix[(12*size+2)*4:][:4]
				if !bytes.Equal(top, []byte{50, 200, 10, 255}) || !bytes.Equal(bot, []byte{40, 30, 210, 255}) {
					t.Fatalf("shader-referenced canvas pixels top=%v bot=%v, want green/red", top, bot)
				}
			}

			// Backdrop inside a canvas: 1 query in drawCanvases + 1 query in canvas's drawBuilt (2 total)
			// when drawing the canvas, and 1 query when the cached canvas is reused.
			bkCanvas := scene.NewCanvas(16, 16)
			bkCanvas.Scene.Ops = []scene.Op{
				{Kind: scene.OpFill, Rect: scene.Rect{W: 16, H: 16}, Color: scene.Color{R: 20, G: 110, B: 200, A: 255}},
				{Kind: scene.OpFill, Rect: scene.Rect{W: 8, H: 16}, Color: scene.Color{R: 220, G: 180, B: 30, A: 255}},
				{Kind: scene.OpEffect, Rect: scene.Rect{X: 2, Y: 2, W: 12, H: 12}},
			}
			bkCanvas.Scene.Effects = []scene.EffectOp{{Effect: gputest.LensEffect, Blur: 2, Params: [5][4]float32{{1}, {1, 1, 1, 0.2}}}}
			canvasWithBackdrop := &scene.Scene{
				Width: size, Height: size,
				Clear:    scene.Color{R: 240, G: 240, B: 240, A: 255},
				Canvases: []*scene.Image{bkCanvas},
				Ops:      []scene.Op{{Kind: scene.OpImage, Rect: scene.Rect{X: 8, Y: 8, W: 16, H: 16}, Image: bkCanvas, Src: scene.Rect{W: 16, H: 16}}},
			}
			draw("backdrop inside canvas (draw)", canvasWithBackdrop, outer, 2)
			gputest.Compare(t, "gl-fb-canvas-backdrop", read(), size*4, canvasWithBackdrop)
			draw("backdrop inside canvas (cached)", canvasWithBackdrop, outer, 1)
			gputest.Compare(t, "gl-fb-canvas-backdrop-cached", read(), size*4, canvasWithBackdrop)
			bkCanvas.Changed()
			draw("backdrop inside canvas (redraw)", canvasWithBackdrop, outer, 2)
			gputest.Compare(t, "gl-fb-canvas-backdrop-redraw", read(), size*4, canvasWithBackdrop)

			// Context recovery: Release + forced re-init on next Render recreates objects and preserves query counts.
			r.Release()
			r.context = 0
			draw("recovered plain fill", plain, outer, 0)
			gputest.Compare(t, "gl-fb-recovered-plain", read(), size*4, plain)
			draw("recovered backdrop", backdropScene, outer, 1)
			gputest.Compare(t, "gl-fb-recovered-backdrop", read(), size*4, backdropScene)
			draw("recovered canvases", twoCanvases, outer, 1)
			gputest.Compare(t, "gl-fb-recovered-canvases", read(), size*4, twoCanvases)

			// Injected 1st and 2nd backdrop attachment failures (fresh renderer and growth from an existing backdrop):
			// verify outer FBO is restored, stale sizes are cleared, and same-size retry re-attaches both buffers.
			check := glCheckFramebufferState
			defer func() { glCheckFramebufferState = check }()
			for _, tc := range []struct {
				name   string
				warm   bool
				failAt int
			}{
				{"first attachment failure", false, 1},
				{"second attachment failure", false, 2},
				{"growth first attachment failure", true, 1},
				{"growth second attachment failure", true, 2},
			} {
				func() {
					fr, err := New()
					if err != nil {
						t.Fatalf("%s: %v", tc.name, err)
					}
					defer fr.Release()

					if tc.warm {
						small := &scene.Scene{
							Width: size, Height: size,
							Ops: []scene.Op{
								{Kind: scene.OpFill, Rect: rect, Color: scene.Color{R: 50, G: 90, B: 170, A: 255}},
								{Kind: scene.OpEffect, Rect: scene.Rect{X: 2, Y: 2, W: 6, H: 6}},
							},
							Effects: []scene.EffectOp{{Effect: gputest.LensEffect, Blur: 1, Params: [5][4]float32{{1}, {1, 1, 1, 0.25}}}},
						}
						if err := fr.Render(small); err != nil {
							t.Fatalf("%s warm backdrop: %v", tc.name, err)
						}
					}

					big := &scene.Scene{
						Width: size, Height: size,
						Ops: []scene.Op{
							{Kind: scene.OpFill, Rect: rect, Color: scene.Color{R: 20, G: 80, B: 180, A: 255}},
							{Kind: scene.OpFill, Rect: scene.Rect{X: 2, Y: 2, W: 14, H: 28}, Color: scene.Color{R: 230, G: 90, B: 30, A: 255}},
							{Kind: scene.OpEffect, Rect: rect},
						},
						Effects: []scene.EffectOp{{Effect: gputest.LensEffect, Blur: 2, Params: [5][4]float32{{1}, {1, 1, 1, 0.25}}}},
					}

					checks := 0
					failAt := tc.failAt
					glCheckFramebufferState = func(target uint32) uint32 {
						checks++
						status := check(target)
						if checks == failAt {
							return 0x8CD6 // GL_FRAMEBUFFER_INCOMPLETE_ATTACHMENT
						}
						return status
					}
					queries = 0
					err = fr.Render(big)
					glCheckFramebufferState = check
					if err == nil {
						t.Fatalf("%s: expected backdrop attachment error, got nil", tc.name)
					}
					if checks != failAt {
						t.Errorf("%s: framebuffer checks on failure = %d, want %d", tc.name, checks, failAt)
					}
					if queries != 1 {
						t.Errorf("%s: queries on failure = %d, want 1", tc.name, queries)
					}
					if fb := boundFB(); fb != outer {
						t.Errorf("%s: framebuffer after failure = %d, want outer %d", tc.name, fb, outer)
					}
					for i := range fr.backdrop {
						if fr.backdrop[i].w != 0 || fr.backdrop[i].h != 0 {
							t.Errorf("%s: backdrop[%d] size = %d×%d after failure, want 0×0", tc.name, i, fr.backdrop[i].w, fr.backdrop[i].h)
						}
					}

					// Same-size retry must re-attempt attaching both backdrop textures and succeed.
					checks = 0
					glCheckFramebufferState = func(target uint32) uint32 {
						checks++
						return check(target)
					}
					queries = 0
					err = fr.Render(big)
					glCheckFramebufferState = check
					if err != nil {
						t.Fatalf("%s: same-size retry failed: %v", tc.name, err)
					}
					if checks != 2 {
						t.Errorf("%s: framebuffer checks on same-size retry = %d, want 2", tc.name, checks)
					}
					if queries != 1 {
						t.Errorf("%s: queries on same-size retry = %d, want 1", tc.name, queries)
					}
					if fb := boundFB(); fb != outer {
						t.Errorf("%s: framebuffer after retry = %d, want outer %d", tc.name, fb, outer)
					}
					if fr.backdrop[0].w == 0 || fr.backdrop[0].h == 0 || fr.backdrop[1].w != fr.backdrop[0].w || fr.backdrop[1].h != fr.backdrop[0].h {
						t.Errorf("%s: backdrop sizes after retry = %d×%d and %d×%d", tc.name, fr.backdrop[0].w, fr.backdrop[0].h, fr.backdrop[1].w, fr.backdrop[1].h)
					}
					gputest.Compare(t, "gl-fb-retry", read(), size*4, big)
				}()
			}
		})
	}
}

func TestDrawsAsTheCPURenderer(t *testing.T) {
	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			s := gputest.Scene()
			read := offscreen(t, api.es, s.Width, s.Height)
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Release()
			if r.es != api.es {
				t.Fatalf("the renderer takes the context for OpenGL ES: %v", r.es)
			}
			// Twice: the second frame updates what the first uploaded.
			for range 2 {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, "gl", read(), s.Width*4, s)
			}

			s = gputest.TransformedScene()
			for range 2 {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, "gl-affine", read(), s.Width*4, s)
			}
			s = gputest.PerspectiveScene()
			for range 2 {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, "gl-perspective", read(), s.Width*4, s)
			}
			s = gputest.BehindOriginScene()
			for range 2 {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				pix := read()
				gputest.Compare(t, "gl-behind-origin", pix, s.Width*4, s)
				if p := pix[370*s.Width*4+160*4:][:4]; p[1] > 100 {
					t.Errorf("the card turned far from its origin does not show: %v at its center", p)
				}
			}
			for i, s := range gputest.TranslatedScenes() {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, "gl-translated"+[]string{"", "-between-pixels"}[i], read(), s.Width*4, s)
			}
			s = gputest.MaskedClipScene()
			// Twice: the second frame finds the clips' masks it made.
			for range 2 {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, "gl-masked-clips", read(), s.Width*4, s)
			}
			s = gputest.CornerClipScene()
			for range 2 {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, "gl-corner-clips", read(), s.Width*4, s)
			}
		})
	}
}

// TestBorderedCardDrawsAsTheCPURenderer draws the card of #531 (a large
// opaque card with a border of 2 pixels at scale 2, and a small button like
// it) with round corners, as OpenGL draws continuous ones, and requires the
// CPU renderer's pixels along their straight edges, exactly.
func TestBorderedCardDrawsAsTheCPURenderer(t *testing.T) {
	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			s := gputest.BorderedCardScene(false)
			read := offscreen(t, api.es, s.Width, s.Height)
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Release()
			for range 2 {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.CompareStraightEdges(t, "gl-bordered-card", read(), s.Width*4, s)
			}
		})
	}
}

func TestPresentsFramesDrawnInMemory(t *testing.T) {
	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			s := gputest.Scene()
			read := offscreen(t, api.es, s.Width, s.Height)
			want := raster.NewImage(s.Width, s.Height)
			raster.Render(want, s)
			var p Presenter
			// Twice: the second frame reuses the texture.
			for range 2 {
				if err := p.Present(want.Pix, want.Stride, want.W, want.H); err != nil {
					t.Fatal(err)
				}
				if got := read(); !bytes.Equal(got, want.Pix[:len(got)]) {
					t.Fatal("the frame presented differs from the frame drawn")
				}
			}
		})
	}
}

// TestDrawsVideoAsTheCPURenderer draws frames of video in NV12 from their
// planes, which the shader converts as the CPU renderer does.
func TestDrawsVideoAsTheCPURenderer(t *testing.T) {
	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			s := gputest.VideoScene()
			read := offscreen(t, api.es, s.Width, s.Height)
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Release()
			// Twice: the second frame updates the planes in place.
			for i := range 2 {
				for _, op := range s.Ops {
					op.Image.Changed()
				}
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, "gl-video", read(), s.Width*4, s)
				if i == 0 {
					for _, op := range s.Ops {
						if t := r.images[op.Image.ID()]; t == nil || t.chroma == 0 {
							panic("a frame of video drew from RGBA, not its planes")
						}
					}
				}
			}
		})
	}
}

// An image larger than textures can be shows scaled down to fit (#3343).
func TestImageLargerThanTextures(t *testing.T) {
	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			read := offscreen(t, api.es, 8, 8)
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Release()
			r.maxSize = 16
			gputest.LargeImage(t, 64, func(s *scene.Scene) []byte {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				return read()
			})
		})
	}
}
