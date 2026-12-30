//go:build js

package gl

import (
	"bytes"
	"slices"
	"syscall/js"
	"testing"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

// canvas makes the WebGL 2 context of a w×h canvas current, or skips t
// where there is no page (Node) or no WebGL 2. read returns its pixels as
// the CPU renderer draws them.
func canvas(t *testing.T, w, h int) (c *Context, read func() []byte) {
	return canvasWithText(t, w, h, true)
}

func canvasWithText(t *testing.T, w, h int, subpixel bool) (c *Context, read func() []byte) {
	doc := js.Global().Get("document")
	if doc.IsUndefined() {
		t.Skip("no page to draw in")
	}
	el := doc.Call("createElement", "canvas")
	el.Set("width", w)
	el.Set("height", h)
	c, err := NewContext(el, subpixel)
	if err != nil {
		t.Skip(err)
	}
	c.MakeCurrent()
	t.Log(versionString(), "dual-source blending:", c.dual)
	return c, func() []byte {
		pix, err := ReadFramebuffer(w, h)
		if err != nil {
			t.Fatal(err)
		}
		return pix
	}
}

func TestWebGLDrawsAsTheCPURenderer(t *testing.T) {
	// Browsers without WEBGL_blend_func_extended blend with one color,
	// which cannot cover the channels of subpixel glyphs apart: the text
	// of browsers has none (package text's canvas engine).
	for _, dual := range []bool{true, false} {
		name := "dual-source blending"
		if !dual {
			name = "one color"
		}
		t.Run(name, func(t *testing.T) {
			s := gputest.Scene()
			if !dual {
				withoutSubpixelGlyphs(s)
			}
			c, read := canvasWithText(t, s.Width, s.Height, dual)
			if dual && !c.dual {
				t.Skip("no WEBGL_blend_func_extended")
			}
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Release()
			if !r.es || r.dual != dual {
				t.Fatalf("the renderer takes WebGL 2 for OpenGL ES %v, with dual-source blending %v", r.es, r.dual)
			}
			// Twice: the second frame updates what the first uploaded.
			for range 2 {
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, "webgl", read(), s.Width*4, s)
			}
			for name, s := range map[string]*scene.Scene{"webgl-affine": gputest.TransformedScene(), "webgl-perspective": gputest.PerspectiveScene(), "webgl-behind-origin": gputest.BehindOriginScene(), "webgl-masked-clips": gputest.MaskedClipScene(), "webgl-corner-clips": gputest.CornerClipScene()} {
				if !dual {
					withoutSubpixelGlyphs(s)
				}
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				gputest.Compare(t, name, read(), s.Width*4, s)
			}
		})
	}
}

// A video with non-square pixels can upload a picture narrower or wider
// than its display size. Use a canvas as the source to choose the exact
// pixels WebGL gets, without depending on a video decoder.
func TestWebGLAnamorphicVideo(t *testing.T) {
	_, read := canvas(t, 8, 4)
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	el := js.Global().Get("document").Call("createElement", "canvas")
	el.Set("readyState", 2)
	el.Set("height", 4)
	native := scene.AddElement(el)
	defer scene.RemoveElement(native)
	img := gputest.SurfaceImage(&scene.Surface{Format: scene.SurfaceBGRA, Native: native}, 8, 4)
	rect := scene.Rect{W: 8, H: 4}
	s := &scene.Scene{Width: 8, Height: 4, Images: []*scene.Image{img}, Ops: []scene.Op{{Kind: scene.OpImage, ImageIdx: 1, Rect: rect, Src: rect}}}
	// Keep the display size and the texture while the picture changes.
	for _, frame := range []struct {
		width int
		color string
		bgra  []byte
	}{
		{4, "red", []byte{0, 0, 255, 255}},
		{16, "blue", []byte{255, 0, 0, 255}},
	} {
		el.Set("width", frame.width)
		ctx := el.Call("getContext", "2d")
		ctx.Set("fillStyle", frame.color)
		ctx.Call("fillRect", 0, 0, frame.width, 4)
		img.Changed()
		if err := r.Render(s); err != nil {
			t.Fatal(err)
		}
		if got := read(); !bytes.Equal(got, bytes.Repeat(frame.bgra, 8*4)) {
			t.Errorf("a %d×4 picture did not fill its 8×4 box with %s: first row %v", frame.width, frame.color, got[:8*4])
		}
	}
}

func TestWebGLPresentsFramesDrawnInMemory(t *testing.T) {
	s := gputest.Scene()
	_, read := canvas(t, s.Width, s.Height)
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
}

// A renewed context, as after the browser restored a lost one, has the
// renderer make its objects again.
func TestWebGLRenewedContext(t *testing.T) {
	s := gputest.Scene()
	c, read := canvas(t, s.Width, s.Height)
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	if err := r.Render(s); err != nil {
		t.Fatal(err)
	}
	c.Renew()
	if err := r.Render(s); err != nil {
		t.Fatal(err)
	}
	gputest.Compare(t, "webgl-renewed", read(), s.Width*4, s)
}

// withoutSubpixelGlyphs leaves the subpixel glyphs out of s.
func withoutSubpixelGlyphs(s *scene.Scene) {
	ops := s.Ops[:0]
	for _, op := range s.Ops {
		if op.Kind == scene.OpGlyphs {
			gs := s.Glyphs[op.Start:op.End]
			if !slices.ContainsFunc(gs, func(g scene.Glyph) bool { return !g.Subpixel }) {
				continue
			}
			for i := range gs {
				if gs[i].Subpixel {
					gs[i].Color = scene.Color{}
				}
			}
		}
		ops = append(ops, op)
	}
	s.Ops = ops
}

// A failed fill specialization silently falls back to the general shader,
// so rendering the right pixels alone does not catch a broken program.
func TestWebGLFillProgram(t *testing.T) {
	c, _ := canvas(t, 32, 32)
	if !c.parallel {
		t.Skip("no parallel compile")
	}
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	const mask = 1 << gpu.ClassFill
	p := r.classProgramFor(mask)
	awaitProgram(t, p.pending)
	r.finishClasses()
	if p.program == 0 {
		t.Error("could not link the WebGL fill program")
	}
	// A mixed batch can appear just as the window starts scrolling.
	// Do not queue a permutation for every such combination.
	if mixed := r.classProgramFor(mask | 1<<gpu.ClassGlyph); mixed.pending != 0 || mixed.program != 0 {
		t.Error("linked a one-off WebGL class combination")
	}
}

// A new combination of draw classes can appear on any scroll frame. That
// frame must draw the same pixels without waiting for the driver to link it.
func TestWebGLDoesNotWaitForNewClasses(t *testing.T) {
	c, _ := canvas(t, 32, 32)
	if !c.parallel {
		t.Skip("no parallel compile")
	}
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	p := r.classProgramFor(1 << gpu.ClassImage)
	if p.program != 0 || p.pending == 0 {
		t.Error("first use synchronously linked a new specialization")
	}
}

// Let the browser finish queued work. Completion, not elapsed time,
// determines when the test proceeds.
func awaitProgram(t *testing.T, program uint32) {
	t.Helper()
	if program == 0 {
		t.Fatal("no pending program")
	}
	tick := make(chan struct{}, 1)
	frame := js.FuncOf(func(js.Value, []js.Value) any { tick <- struct{}{}; return nil })
	defer frame.Release()
	for {
		var done int32
		glGetProgramiv(program, glCompletionStatusKHR, &done)
		if done != 0 {
			return
		}
		js.Global().Call("requestAnimationFrame", frame)
		<-tick
	}
}

func TestWebGLPreparedPrograms(t *testing.T) {
	c, _ := canvas(t, 32, 32)
	if !c.parallel {
		t.Skip("no parallel compile")
	}
	e := &scene.Effect{Name: "tint", GLSL: "vec4 effect(vec2 p, Effect e) { return e.p0; }"}
	scene.PrecompileEffect(e)
	c.Prepare()
	defer c.DiscardPrepared()
	header, plain := headers(true, c.dual)
	main := c.prepared[header+"#define FRAGMENT\n"+shaderSource]
	tint := c.prepared[header+EffectSource(e.GLSL)]
	for _, p := range c.waiting {
		awaitProgram(t, p)
	}
	if !c.Ready() {
		t.Fatal("completed links did not make the context ready")
	}
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	if main == 0 || r.program != main {
		t.Error("linked the window program again")
	}
	if tint == 0 || r.effectProgram(e).program != tint {
		t.Error("linked the effect again")
	}
	for _, image := range []struct {
		slot    **classProgram
		prefix  string
		helpers bool
	}{
		{&r.blit, "BLIT", false},
		{&r.blitClip, "BLIT_CLIP", true},
		{&r.xfImage, "XF_IMAGE", true},
	} {
		_, fs := imageSources(plain, image.prefix, image.helpers)
		saved := c.prepared[fs]
		if got := r.imageProgram(image.slot, image.prefix, image.helpers); saved == 0 || got.program != saved {
			t.Errorf("linked the %s image program on first use", image.prefix)
		}
	}
	opaque := c.prepared[plain+"#define OPAQUE_FRAGMENT\n"+classSource]
	if opaque == 0 || object(opaque).IsNull() {
		t.Fatal("lost an unclaimed program")
	}
	c.DiscardPrepared()
	if !object(opaque).IsNull() || object(main).IsNull() || object(tint).IsNull() {
		t.Error("discarding unused programs did not respect renderer ownership")
	}
}

// Without the completion query, issue the link commands together anyway.
// Otherwise the first use of each effect stalls the event loop in turn.
func TestWebGLPreparesWithoutCompletionQueries(t *testing.T) {
	c, _ := canvas(t, 32, 32)
	c.parallel = false
	e := &scene.Effect{Name: "pass", GLSL: "vec4 effect(vec2 p, Effect e) { return e.p1; }"}
	scene.PrecompileEffect(e)
	c.Prepare()
	defer c.DiscardPrepared()
	header, _ := headers(true, c.dual)
	id := c.prepared[header+EffectSource(e.GLSL)]
	if id == 0 || len(c.waiting) == 0 {
		t.Fatal("did not prepare effects without the extension")
	}
	for remaining := len(c.waiting); !c.Ready(); remaining = len(c.waiting) {
		if len(c.waiting) >= remaining {
			t.Fatal("waiting on an unavailable completion query")
		}
	}
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	if p := r.effectProgram(e); p.err != nil || p.program != id {
		t.Fatalf("prepared effect: %v, %v", p.program, p.err)
	}
}

func TestWebGLDisplayP3Context(t *testing.T) {
	// Mock WebGL2 context without drawingBufferColorSpace must not falsely report
	// Display P3 via JS expando properties.
	plain := js.ValueOf(map[string]any{
		"getExtension": js.FuncOf(func(js.Value, []js.Value) any { return js.Null() }),
	})
	c := &Context{v: plain, unpackAlign: 4}
	if c.SetDisplayP3(true) || c.DisplayP3() {
		t.Fatal("legacy context without drawingBufferColorSpace reported Display P3")
	}

	// Context with string drawingBufferColorSpace & unpackColorSpace accepts P3
	// and preserves the setting across Renew() after context loss.
	p3ctx := js.ValueOf(map[string]any{
		"drawingBufferColorSpace": "srgb",
		"unpackColorSpace":        "srgb",
		"getExtension":            js.FuncOf(func(js.Value, []js.Value) any { return js.Null() }),
	})
	c2 := &Context{v: p3ctx, unpackAlign: 4}
	if !c2.SetDisplayP3(true) || !c2.DisplayP3() || !c2.unpackP3 {
		t.Fatalf("SetDisplayP3(true): displayP3=%v unpackP3=%v, want true/true", c2.DisplayP3(), c2.unpackP3)
	}
	if got := p3ctx.Get("drawingBufferColorSpace").String(); got != "display-p3" {
		t.Fatalf("drawingBufferColorSpace = %q, want display-p3", got)
	}
	if got := p3ctx.Get("unpackColorSpace").String(); got != "display-p3" {
		t.Fatalf("unpackColorSpace = %q, want display-p3", got)
	}
	// Simulate browser resetting color spaces during context loss, then restoring.
	p3ctx.Set("drawingBufferColorSpace", "srgb")
	p3ctx.Set("unpackColorSpace", "srgb")
	c2.Renew()
	if !c2.DisplayP3() || !c2.unpackP3 || p3ctx.Get("drawingBufferColorSpace").String() != "display-p3" {
		t.Fatalf("Renew did not restore Display P3: displayP3=%v unpackP3=%v attr=%q",
			c2.DisplayP3(), c2.unpackP3, p3ctx.Get("drawingBufferColorSpace").String())
	}
	if c2.SetDisplayP3(false) || c2.DisplayP3() || c2.unpackP3 || p3ctx.Get("drawingBufferColorSpace").String() != "srgb" {
		t.Fatalf("SetDisplayP3(false) did not restore sRGB: displayP3=%v unpackP3=%v attr=%q",
			c2.DisplayP3(), c2.unpackP3, p3ctx.Get("drawingBufferColorSpace").String())
	}
}
