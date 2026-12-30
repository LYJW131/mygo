//go:build (amd64 || arm64 || loong64) && !android

package shader

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/gpu/gl"
	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/shader"
	"github.com/egoist/mygo/internal/shaderir"
)

// Linux's windows draw with Vulkan; the GL renderer, of browsers and
// Android, draws offscreen here in tests, from the GLSL shaders compile
// to for it too.
func init() {
	alsoCode = func(p *shaderir.Program, fx *scene.Effect) { glslCode(p, fx) }
}

// TestOpenGL checks that OpenGL 3.3 and OpenGL ES 3.0 draw a shader, its
// uniforms and its images, a bitmap and a canvas, as the CPU does.
func TestOpenGL(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := MustCompile(testSource)
	for _, es := range []bool{false, true} {
		sc := testScene(s)
		o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
		if err != nil {
			t.Skip(err)
		}
		t.Log(o.Info())
		pix, err := o.Render(sc)
		o.Release()
		if err != nil {
			t.Fatal(err)
		}
		name := "ui-shader-gl"
		if es {
			name += "-es"
		}
		gputest.Compare(t, name, pix, sc.Width*4, sc)
	}
}

// TestOpenGLBools checks that OpenGL reads bool uniforms as the CPU does.
func TestOpenGLBools(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sc := boolScene()
	o, err := gl.NewOffscreen(false, sc.Width, sc.Height)
	if err != nil {
		t.Skip(err)
	}
	defer o.Release()
	pix, err := o.Render(sc)
	if err != nil {
		t.Fatal(err)
	}
	gputest.Compare(t, "ui-shader-gl-bools", pix, sc.Width*4, sc)
}

// TestOpenGLDfdy checks that dfdy grows downward on OpenGL, in a canvas
// and in the frame, whose rows go up.
func TestOpenGLDfdy(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, es := range []bool{false, true} {
		sc := dfdyScene()
		o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
		if err != nil {
			t.Skip(err)
		}
		pix, err := o.Render(sc)
		o.Release()
		if err != nil {
			t.Fatal(err)
		}
		checkDfdy(t, pix, sc.Width*4)
	}
}

// TestOpenGLMasked checks that OpenGL fills mask glyphs with a shader, as
// text and paths, as the CPU does.
func TestOpenGLMasked(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, es := range []bool{false, true} {
		sc := maskedScene(MustCompile(maskedSource))
		o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
		if err != nil {
			t.Skip(err)
		}
		pix, err := o.Render(sc)
		o.Release()
		if err != nil {
			t.Fatal(err)
		}
		gputest.Compare(t, "ui-shader-gl-masked", pix, sc.Width*4, sc)
	}
}

// TestOpenGLEffect checks that OpenGL draws an effect's shader from its
// content, as the CPU does.
func TestOpenGLEffect(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, es := range []bool{false, true} {
		for name, sc := range effectScenes(MustCompile(effectSource)) {
			o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
			if err != nil {
				t.Skip(err)
			}
			pix, err := o.Render(sc)
			o.Release()
			if err != nil {
				t.Fatal(err)
			}
			gputest.Compare(t, "ui-shader-gl-effect-"+name, pix, sc.Width*4, sc)
		}
	}
}

// TestOpenGLBackdrop checks that OpenGL gives a shader its backdrop, as
// the CPU does.
func TestOpenGLBackdrop(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, es := range []bool{false, true} {
		for name, sc := range backdropCases() {
			o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
			if err != nil {
				t.Skip(err)
			}
			pix, err := o.Render(sc)
			o.Release()
			if err != nil {
				t.Fatal(err)
			}
			gputest.Compare(t, "ui-shader-gl-backdrop-"+name, pix, sc.Width*4, sc)
		}
	}
}

// TestOpenGLInstances checks that OpenGL draws the quads of one draw
// (DrawInstances), each with its data and index, as the CPU does.
func TestOpenGLInstances(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, es := range []bool{false, true} {
		sc := instancesScene(MustCompile(instancesSource))
		o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
		if err != nil {
			t.Skip(err)
		}
		pix, err := o.Render(sc)
		o.Release()
		if err != nil {
			t.Fatal(err)
		}
		gputest.Compare(t, "ui-shader-gl-instances", pix, sc.Width*4, sc)
	}
}

// TestOpenGLDisplayP3 checks that a compiled ui/shader reading an uploaded
// sRGB bitmap (image0), an offscreen Display P3 canvas (image1), and a
// Display P3 backdrop (backdropAt) sees canonical sRGB for all three and
// outputs single-converted Display P3 pixels without double conversion.
func TestOpenGLDisplayP3(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const src = `package main

func Fragment(dst vec4, pos vec2) vec4 {
	if pos.x < 32 {
		return image0At(vec2(4, 4))
	}
	if pos.x < 64 {
		return image1At(vec2(4, 4))
	}
	return backdropAt(pos)
}
`
	s := MustCompile(src)
	bmp := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			bmp.SetRGBA(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	canvas := scene.NewCanvas(16, 16)
	canvas.Scene.Ops = []scene.Op{
		{Kind: scene.OpFill, Rect: scene.Rect{W: 16, H: 16}, Color: scene.Color{R: 255, G: 0, B: 0, A: 255}},
	}
	sc := &scene.Scene{
		Width: 96, Height: 32,
		Clear:    scene.Color{R: 255, G: 0, B: 0, A: 255},
		Canvases: []*scene.Image{canvas},
	}
	r := scene.Rect{W: 96, H: 32}
	bk := sc.BackdropOf(r, 0, sc.Width, sc.Height)
	tw, th := bk.Size()
	images := [4]*scene.Image{scene.NewImage(bmp), canvas}
	words := make([]uint32, s.words)
	f := func(i int, v float32) { words[i] = math.Float32bits(v) }
	for i, img := range images {
		if img != nil {
			f(2*i, float32(img.W))
			f(2*i+1, float32(img.H))
		}
	}
	f(2*shader.BackdropImage, float32(tw))
	f(2*shader.BackdropImage+1, float32(th))
	f(scaleWord-2, r.W)
	f(scaleWord-1, r.H)
	f(scaleWord, 1)
	f(row0Word, 1)
	f(row1Word+1, 1)
	f(areaWord, float32(bk.Area.Min.X))
	f(areaWord+1, float32(bk.Area.Min.Y))
	f(areaWord+2, float32(bk.Down))
	sc.Ops = append(sc.Ops, scene.Op{Kind: scene.OpEffect, Rect: r, Start: 0})
	sc.Effects = append(sc.Effects, scene.EffectOp{Effect: s.fx, Uniforms: words, Images: images})

	// Single-converted Display P3 red is BGRA(35, 51, 234, 255);
	// double-converted would be BGRA(49, 68, 216, 255).
	want := [4]byte{35, 51, 234, 255}
	for _, es := range []bool{false, true} {
		o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
		if err != nil {
			t.Skip(err)
		}
		ren, err := gl.New()
		if err != nil {
			o.Release()
			t.Fatal(err)
		}
		ren.SetDisplayP3(true)
		if err := ren.Render(sc); err != nil {
			ren.Release()
			o.Release()
			t.Fatal(err)
		}
		pix, err := gl.ReadFramebuffer(sc.Width, sc.Height)
		ren.Release()
		o.Release()
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name string
			x    int
		}{{"sRGB bitmap image0", 16}, {"P3 canvas image1", 48}, {"P3 backdrop", 80}} {
			off := (16*sc.Width + tc.x) * 4
			got := [4]byte{pix[off], pix[off+1], pix[off+2], pix[off+3]}
			for c := range 4 {
				d := int(got[c]) - int(want[c])
				if d < 0 {
					d = -d
				}
				if d > 2 {
					t.Errorf("es=%v %s: got BGRA %v, want %v (+/-2)", es, tc.name, got, want)
					break
				}
			}
		}
	}
}

// TestOpenGLOutputDitheredSinglePass verifies that a shader consulting
// outputDithered() applies its own sRGB dither when Display P3 is off
// (uDisplayP3 == 0), skips pre-dithering when Display P3 is active
// (uDisplayP3 != 0) so effect.glsl dithers once in Display P3 without
// double-dither grain inflation, and switches dynamically without recompiling.
func TestOpenGLOutputDitheredSinglePass(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const body = `
func ditheredOut(c vec4, pixel vec2, honorTarget bool) vec4 {
	if honorTarget && outputDithered() {
		return c
	}
	n0 := fract(52.982919*fract(dot(pixel, vec2(0.06711056, 0.00583715)))) - 0.5
	n1 := n0
	n2 := n0
	if c.r != c.g || c.g != c.b {
		n1 = fract(52.982919*fract(dot(pixel+vec2(17.0, 29.0), vec2(0.06711056, 0.00583715)))) - 0.5
		n2 = fract(52.982919*fract(dot(pixel+vec2(41.0, 13.0), vec2(0.06711056, 0.00583715)))) - 0.5
	}
	scaled := c.rgb * 255.0
	frac := abs(scaled - floor(scaled+0.5))
	mask := clamp(frac*250.0, 0.0, 1.0)
	n := vec3(n0, n1, n2) * mask * ((254.0 / 255.0) / 255.0)
	room := min(c.rgb, vec3(c.a)-c.rgb)
	return vec4(c.rgb+clamp(n, -room, room), c.a)
}

func rampColor(pos vec2) vec4 {
	u := clamp(pos.x / 256.0, 0.0, 1.0)
	c := mix(vec3(17.0/255.0, 19.0/255.0, 34.0/255.0), vec3(35.0/255.0, 49.0/255.0, 86.0/255.0), u)
	return vec4(c, 1.0)
}
`
	singleShader := MustCompile("package main\n" + body + `
func Fragment(dst vec4, pos vec2) vec4 {
	return ditheredOut(rampColor(pos), dst.xy, true)
}
`)
	doubleShader := MustCompile("package main\n" + body + `
func Fragment(dst vec4, pos vec2) vec4 {
	return ditheredOut(rampColor(pos), dst.xy, false)
}
`)

	const w, h = 256, 64
	makeScene := func(sh *Shader) *scene.Scene {
		words := make([]uint32, sh.words)
		f := func(i int, v float32) { words[i] = math.Float32bits(v) }
		f(scaleWord-2, w)
		f(scaleWord-1, h)
		f(scaleWord, 1)
		sc := &scene.Scene{
			Width: w, Height: h,
			Clear:   scene.Color{A: 255},
			Ops:     []scene.Op{{Kind: scene.OpEffect, Rect: scene.Rect{W: w, H: h}, Start: 0}},
			Effects: []scene.EffectOp{{Effect: sh.fx, Uniforms: words}},
		}
		return sc
	}

	// Opponent-chroma vertical step RMS measures high-frequency color grain
	// along columns where the analytical ramp is constant in y.
	chromaGrainRMS := func(pix []byte) float64 {
		var sumSq float64
		var n int
		for x := range w {
			for y := range h - 1 {
				o0 := (y*w + x) * 4
				o1 := ((y+1)*w + x) * 4
				b0, g0, r0 := float64(pix[o0]), float64(pix[o0+1]), float64(pix[o0+2])
				b1, g1, r1 := float64(pix[o1]), float64(pix[o1+1]), float64(pix[o1+2])
				drg := (r1 - g1) - (r0 - g0)
				dgb := (g1 - b1) - (g0 - b0)
				dbr := (b1 - r1) - (b0 - r0)
				sumSq += (drg*drg + dgb*dgb + dbr*dbr) / 3.0
				n++
			}
		}
		return math.Sqrt(sumSq / float64(n))
	}

	for _, es := range []bool{false, true} {
		o, err := gl.NewOffscreen(es, w, h)
		if err != nil {
			t.Skip(err)
		}
		ren, err := gl.New()
		if err != nil {
			o.Release()
			t.Fatal(err)
		}

		// 1. sRGB (DisplayP3 == false): outputDithered() is false so the shader's
		// own sRGB dither remains active (columns vary in y instead of flat bands).
		ren.SetDisplayP3(false)
		if err := ren.Render(makeScene(singleShader)); err != nil {
			ren.Release()
			o.Release()
			t.Fatal(err)
		}
		pixSRGB, err := gl.ReadFramebuffer(w, h)
		if err != nil {
			ren.Release()
			o.Release()
			t.Fatal(err)
		}
		if g := chromaGrainRMS(pixSRGB); g < 0.35 || g > 1.05 {
			ren.Release()
			o.Release()
			t.Fatalf("es=%v sRGB single-dither chroma vertical RMS = %.3f, want in [0.35, 1.05]", es, g)
		}

		// 2. Display P3 (DisplayP3 == true): outputDithered() becomes true on the
		// already-linked program without recompiling, eliminating double-dither
		// grain inflation relative to doubleShader.
		ren.SetDisplayP3(true)
		if err := ren.Render(makeScene(singleShader)); err != nil {
			ren.Release()
			o.Release()
			t.Fatal(err)
		}
		pixSingleP3, err := gl.ReadFramebuffer(w, h)
		if err != nil {
			ren.Release()
			o.Release()
			t.Fatal(err)
		}
		if err := ren.Render(makeScene(doubleShader)); err != nil {
			ren.Release()
			o.Release()
			t.Fatal(err)
		}
		pixDoubleP3, err := gl.ReadFramebuffer(w, h)
		if err != nil {
			ren.Release()
			o.Release()
			t.Fatal(err)
		}

		rmsSingle := chromaGrainRMS(pixSingleP3)
		rmsDouble := chromaGrainRMS(pixDoubleP3)
		if rmsSingle < 0.35 {
			ren.Release()
			o.Release()
			t.Fatalf("es=%v Display P3 single-dither lost dithering: RMS = %.3f", es, rmsSingle)
		}
		if rmsSingle >= rmsDouble*0.85 {
			ren.Release()
			o.Release()
			t.Fatalf("es=%v Display P3 single-dither did not suppress double-dither grain: single=%.3f double=%.3f", es, rmsSingle, rmsDouble)
		}

		// 3. Toggling back to sRGB restores the exact sRGB dithered output.
		ren.SetDisplayP3(false)
		if err := ren.Render(makeScene(singleShader)); err != nil {
			ren.Release()
			o.Release()
			t.Fatal(err)
		}
		pixSRGBAgain, err := gl.ReadFramebuffer(w, h)
		ren.Release()
		o.Release()
		if err != nil {
			t.Fatal(err)
		}
		for i := range pixSRGB {
			if pixSRGB[i] != pixSRGBAgain[i] {
				t.Fatalf("es=%v sRGB output after P3->sRGB toggle differed at byte %d: got %d, want %d", es, i, pixSRGBAgain[i], pixSRGB[i])
			}
		}
	}
}

// TestOpenGLImageSampleEmptyAndCanvas checks that hardware texture() lowering
// of image*Sample handles unbound zero-size images without NaN and matches the
// CPU renderer when sampling a flipped 4x4 FBO canvas across clamped edges.
func TestOpenGLImageSampleEmptyAndCanvas(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	s := MustCompile(`package main

func Fragment(dst vec4, pos vec2) vec4 {
	// image0 is unbound (zero size -> must return transparent black without NaN);
	// image1 is a 4x4 FBO canvas sampled with out-of-bounds clamping and smooth UV.
	u := (pos / rectSize() * 6.0) - vec2(1.0)
	return image0Sample(pos) + image1Sample(u)
}
`)
	canvas := scene.NewCanvas(4, 4)
	canvas.Scene.Ops = []scene.Op{
		{Kind: scene.OpFill, Rect: scene.Rect{X: 0, Y: 0, W: 2, H: 2}, Color: scene.Color{R: 220, G: 40, B: 30, A: 255}},
		{Kind: scene.OpFill, Rect: scene.Rect{X: 2, Y: 0, W: 2, H: 2}, Color: scene.Color{R: 30, G: 200, B: 70, A: 255}},
		{Kind: scene.OpFill, Rect: scene.Rect{X: 0, Y: 2, W: 2, H: 2}, Color: scene.Color{R: 40, G: 90, B: 230, A: 255}},
		{Kind: scene.OpFill, Rect: scene.Rect{X: 2, Y: 2, W: 2, H: 2}, Color: scene.Color{R: 235, G: 185, B: 35, A: 255}},
	}
	canvas.Changed()

	sc := &scene.Scene{
		Width: 64, Height: 64,
		Clear:    scene.Color{R: 16, G: 18, B: 24, A: 255},
		Canvases: []*scene.Image{canvas},
	}
	r := scene.Rect{W: 64, H: 64}
	words := make([]uint32, s.words)
	f := func(i int, v float32) { words[i] = math.Float32bits(v) }
	// Slot 0 intentionally nil (zero size); slot 1 is the 4x4 canvas.
	f(2*1, float32(canvas.W))
	f(2*1+1, float32(canvas.H))
	f(scaleWord-2, r.W)
	f(scaleWord-1, r.H)
	f(scaleWord, 1)
	sc.Ops = append(sc.Ops, scene.Op{Kind: scene.OpEffect, Rect: r, Start: 0})
	sc.Effects = append(sc.Effects, scene.EffectOp{Effect: s.fx, Uniforms: words, Images: [4]*scene.Image{nil, canvas}})

	for _, es := range []bool{false, true} {
		o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
		if err != nil {
			t.Skip(err)
		}
		pix, err := o.Render(sc)
		o.Release()
		if err != nil {
			t.Fatal(err)
		}
		name := "ui-shader-gl-sample-empty-canvas"
		if es {
			name += "-es"
		}
		gputest.Compare(t, name, pix, sc.Width*4, sc)
	}
}

// TestOpenGLDisplayP3ImageSampleMatchesPerTexelDecode verifies that sampling a
// Display P3 FBO canvas between saturated primaries (red/green boundary) decodes
// each texel to canonical sRGB before bilinear interpolation, matching
// mix(image1At(...), image1At(...), 0.5) on both OpenGL Core and OpenGL ES.
func TestOpenGLDisplayP3ImageSampleMatchesPerTexelDecode(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	s := MustCompile(`package main

func Fragment(dst vec4, pos vec2) vec4 {
	if pos.x < rectSize().x*0.5 {
		return image1Sample(vec2(2.0, 2.5))
	}
	return mix(image1At(vec2(1.5, 2.5)), image1At(vec2(2.5, 2.5)), 0.5)
}
`)
	canvas := scene.NewCanvas(4, 4)
	canvas.Scene.Ops = []scene.Op{
		{Kind: scene.OpFill, Rect: scene.Rect{X: 0, Y: 0, W: 2, H: 4}, Color: scene.Color{R: 255, G: 0, B: 0, A: 255}},
		{Kind: scene.OpFill, Rect: scene.Rect{X: 2, Y: 0, W: 2, H: 4}, Color: scene.Color{R: 0, G: 255, B: 0, A: 255}},
	}
	canvas.Changed()

	sc := &scene.Scene{
		Width: 32, Height: 16,
		Clear:    scene.Color{R: 0, G: 0, B: 0, A: 255},
		Canvases: []*scene.Image{canvas},
	}
	r := scene.Rect{W: 32, H: 16}
	words := make([]uint32, s.words)
	f := func(i int, v float32) { words[i] = math.Float32bits(v) }
	f(2*1, float32(canvas.W))
	f(2*1+1, float32(canvas.H))
	f(scaleWord-2, r.W)
	f(scaleWord-1, r.H)
	f(scaleWord, 1)
	sc.Ops = append(sc.Ops, scene.Op{Kind: scene.OpEffect, Rect: r, Start: 0})
	sc.Effects = append(sc.Effects, scene.EffectOp{Effect: s.fx, Uniforms: words, Images: [4]*scene.Image{nil, canvas}})

	for _, es := range []bool{false, true} {
		o, err := gl.NewOffscreen(es, sc.Width, sc.Height)
		if err != nil {
			t.Skip(err)
		}
		ren, err := gl.New()
		if err != nil {
			o.Release()
			t.Fatal(err)
		}
		ren.SetDisplayP3(true)
		err = ren.Render(sc)
		var pix []byte
		if err == nil {
			pix, err = gl.ReadFramebuffer(sc.Width, sc.Height)
		}
		ren.Release()
		o.Release()
		if err != nil {
			t.Fatal(err)
		}
		leftOff := (8*sc.Width + 8) * 4
		rightOff := (8*sc.Width + 24) * 4
		got := [4]byte(pix[leftOff : leftOff+4])
		want := [4]byte(pix[rightOff : rightOff+4])
		for c := range 4 {
			d := int(got[c]) - int(want[c])
			if d < 0 {
				d = -d
			}
			if d > 1 {
				t.Fatalf("es=%v Display P3 image1Sample BGRA = %v, want per-texel decode reference %v (diff %d > 1)", es, got, want, d)
			}
		}
	}
}
