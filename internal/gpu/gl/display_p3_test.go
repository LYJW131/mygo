//go:build linux && !android && (amd64 || arm64 || loong64)

package gl

import (
	"math"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func absByteDiff(a, b byte) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func bgraAt(pix []byte, w, x, y int) [4]byte {
	i := (y*w + x) * 4
	return [4]byte{pix[i], pix[i+1], pix[i+2], pix[i+3]}
}

// wantP3BGRA converts an sRGB straight color + alpha (0..255) to the expected
// premultiplied Display P3 BGRA bytes.
func wantP3BGRA(r, g, b, a byte) [4]byte {
	if a == 0 {
		return [4]byte{}
	}
	af := float64(a) / 255
	pr, pg, pb := srgbToP3RGB(float64(r)/255, float64(g)/255, float64(b)/255)
	return [4]byte{
		byte(math.Round(pb * af * 255)),
		byte(math.Round(pg * af * 255)),
		byte(math.Round(pr * af * 255)),
		a,
	}
}

func expectBGRA(t *testing.T, label string, got, want [4]byte, tol int) {
	t.Helper()
	for i := range 4 {
		if absByteDiff(got[i], want[i]) > tol {
			t.Errorf("%s: got BGRA %v, want %v (tol %d)", label, got, want, tol)
			return
		}
	}
}

func TestDisplayP3Math(t *testing.T) {
	t.Parallel()

	// Neutral grays must be exact identities across all 256 8-bit levels.
	for v := range 256 {
		x := float64(v) / 255
		pr, pg, pb := srgbToP3RGB(x, x, x)
		if math.Abs(pr-x) > 1e-6 || math.Abs(pg-x) > 1e-6 || math.Abs(pb-x) > 1e-6 {
			t.Fatalf("gray %d: srgbToP3RGB = (%g, %g, %g), want %g", v, pr, pg, pb, x)
		}
		sr, sg, sb := p3ToSrgbRGB(pr, pg, pb)
		if math.Abs(sr-x) > 1e-6 || math.Abs(sg-x) > 1e-6 || math.Abs(sb-x) > 1e-6 {
			t.Fatalf("gray %d: roundtrip = (%g, %g, %g), want %g", v, sr, sg, sb, x)
		}
	}

	// Authoritative W3C CSS Color 4 primaries (sRGB -> Display P3) + exact roundtrip.
	cases := []struct {
		name      string
		srgb, p3  [3]float64
		p3ByteTol int
	}{
		{"red", [3]float64{1, 0, 0}, [3]float64{0.917488, 0.200287, 0.138561}, 1},
		{"green", [3]float64{0, 1, 0}, [3]float64{0.458402, 0.985265, 0.298295}, 1},
		{"blue", [3]float64{0, 0, 1}, [3]float64{0, 0, 0.959588}, 1},
		{"cyan", [3]float64{0, 1, 1}, [3]float64{0.458402, 0.985265, 0.992425}, 1},
		{"magenta", [3]float64{1, 0, 1}, [3]float64{0.917488, 0.200286, 0.967476}, 1},
		{"yellow", [3]float64{1, 1, 0}, [3]float64{1, 1, 0.330897}, 1},
		{"midtone", [3]float64{0.75, 0.35, 0.20}, [3]float64{0.699723, 0.372635, 0.238368}, 1},
	}
	for _, tc := range cases {
		pr, pg, pb := srgbToP3RGB(tc.srgb[0], tc.srgb[1], tc.srgb[2])
		if math.Abs(pr-tc.p3[0]) > 1e-4 || math.Abs(pg-tc.p3[1]) > 1e-4 || math.Abs(pb-tc.p3[2]) > 1e-4 {
			t.Errorf("%s: srgbToP3RGB = (%.6f, %.6f, %.6f), want (%.6f, %.6f, %.6f)",
				tc.name, pr, pg, pb, tc.p3[0], tc.p3[1], tc.p3[2])
		}
		sr, sg, sb := p3ToSrgbRGB(pr, pg, pb)
		if math.Abs(sr-tc.srgb[0]) > 1e-5 || math.Abs(sg-tc.srgb[1]) > 1e-5 || math.Abs(sb-tc.srgb[2]) > 1e-5 {
			t.Errorf("%s: roundtrip = (%.6f, %.6f, %.6f), want (%.6f, %.6f, %.6f)",
				tc.name, sr, sg, sb, tc.srgb[0], tc.srgb[1], tc.srgb[2])
		}
	}

	// Premultiplied alpha preservation.
	if got := srgbToP3Premul([4]float32{0.5, 0.2, 0.1, 0}); got != ([4]float32{}) {
		t.Errorf("zero alpha premul = %v, want zero", got)
	}
	halfRed := srgbToP3Premul([4]float32{0.5, 0, 0, 0.5})
	pr, pg, pb := srgbToP3RGB(1, 0, 0)
	if math.Abs(float64(halfRed[0])-pr*0.5) > 1e-5 ||
		math.Abs(float64(halfRed[1])-pg*0.5) > 1e-5 ||
		math.Abs(float64(halfRed[2])-pb*0.5) > 1e-5 ||
		halfRed[3] != 0.5 {
		t.Errorf("half-alpha red premul = %v, want (%g, %g, %g, 0.5)", halfRed, pr*0.5, pg*0.5, pb*0.5)
	}
}

func solidRGBAImage(w, h int, r, g, b, a byte) *scene.Image {
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = r, g, b, a
	}
	return scene.NewImageRGBA(w, h, pix)
}

func TestDisplayP3RenderingAndNoDoubleConversion(t *testing.T) {
	red := scene.Color{R: 255, G: 0, B: 0, A: 255}
	green := scene.Color{R: 0, G: 255, B: 0, A: 255}
	blue := scene.Color{R: 0, G: 0, B: 255, A: 255}
	gray := scene.Color{R: 128, G: 128, B: 128, A: 255}

	wantRedP3 := wantP3BGRA(255, 0, 0, 255)
	wantGreenP3 := wantP3BGRA(0, 255, 0, 255)
	wantBlueP3 := wantP3BGRA(0, 0, 255, 255)
	wantGrayP3 := wantP3BGRA(128, 128, 128, 255)
	wantHalfRedP3 := wantP3BGRA(255, 0, 0, 128)

	// Double-converted red would be ~BGRA(49, 68, 216, 255), >15 levels away
	// from single-converted Display P3 red ~BGRA(35, 51, 234, 255).
	passthroughEffect := &scene.Effect{
		Name:     "p3-backdrop-passthrough",
		Backdrop: true,
		GLSL:     "vec4 effect(vec2 p, Effect e) { return vec4(sampleBackdrop(e, p), 1.0); }",
	}
	swizzleEffect := &scene.Effect{
		Name:     "p3-backdrop-swizzle",
		Backdrop: true,
		GLSL:     "vec4 effect(vec2 p, Effect e) { vec3 b = sampleBackdrop(e, p); return vec4(0.0, b.r, 0.0, 1.0); }",
	}

	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			const W, H = 192, 96
			read := offscreen(t, api.es, W, H)
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Release()

			if r.DisplayP3() {
				t.Fatal("default DisplayP3 is true, want false")
			}

			// 1. Clear color + solid fills (specialized & general paths) + premultiplied alpha.
			r.SetDisplayP3(true)
			for _, noClasses := range []bool{false, true} {
				r.b.NoClasses = noClasses
				mode := "classes"
				if noClasses {
					mode = "general"
				}
				s := &scene.Scene{
					Width: W, Height: H,
					Clear: red,
					Ops: []scene.Op{
						// Opaque fill core / plain fill (large enough for opaque core splitting)
						{Kind: scene.OpFill, Rect: scene.Rect{X: 32, Y: 0, W: 32, H: 32}, Color: green},
						// Rounded fill (CLASS_FRAGMENT plain / general)
						{Kind: scene.OpFill, Rect: scene.Rect{X: 64, Y: 0, W: 32, H: 32}, Radii: [4]float32{6, 6, 6, 6}, Color: blue},
						// Neutral gray (exact identity, R == G == B)
						{Kind: scene.OpFill, Rect: scene.Rect{X: 96, Y: 0, W: 32, H: 32}, Color: gray},
						// Premultiplied alpha fill over transparent black
						{Kind: scene.OpFill, Rect: scene.Rect{X: 128, Y: 0, W: 32, H: 32}, Color: scene.Color{A: 255}},
						{Kind: scene.OpFill, Rect: scene.Rect{X: 128, Y: 0, W: 32, H: 32}, Color: scene.Color{R: 255, A: 128}},
					},
				}
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				pix := read()
				expectBGRA(t, mode+" clear red", bgraAt(pix, W, 16, 16), wantRedP3, 1)
				expectBGRA(t, mode+" fill green", bgraAt(pix, W, 48, 16), wantGreenP3, 1)
				expectBGRA(t, mode+" fill blue", bgraAt(pix, W, 80, 16), wantBlueP3, 1)
				gotGray := bgraAt(pix, W, 112, 16)
				expectBGRA(t, mode+" fill gray", gotGray, wantGrayP3, 0)
				if gotGray[0] != gotGray[1] || gotGray[1] != gotGray[2] {
					t.Errorf("%s gray broke R==G==B: %v", mode, gotGray)
				}
				expectBGRA(t, mode+" half-alpha red over black", bgraAt(pix, W, 144, 16), [4]byte{wantHalfRedP3[0], wantHalfRedP3[1], wantHalfRedP3[2], 255}, 1)
			}
			r.b.NoClasses = false

			// 2. Uploaded sRGB bitmap vs offscreen Canvas (FBO) vs blurred image/canvas vs backdrop effect:
			// Verify NONE of the FBO / canvas / backdrop paths double-convert!
			srgbRedImg := solidRGBAImage(32, 32, 255, 0, 0, 255)
			canvas := scene.NewCanvas(32, 32)
			canvas.Scene.Ops = []scene.Op{
				{Kind: scene.OpFill, Rect: scene.Rect{W: 32, H: 32}, Color: red},
			}
			transient := scene.NewCanvas(32, 32)
			transient.Transient = true
			transient.Scene.Ops = []scene.Op{
				{Kind: scene.OpFill, Rect: scene.Rect{W: 32, H: 32}, Color: red},
			}

			for _, noClasses := range []bool{false, true} {
				r.b.NoClasses = noClasses
				mode := "classes"
				if noClasses {
					mode = "general"
				}
				s := &scene.Scene{
					Width: W, Height: H,
					Clear:    scene.Color{A: 255},
					Canvases: []*scene.Image{canvas, transient},
				}
				// (0..32, 0..32): sRGB bitmap via BLIT / image shader (converted ONCE)
				s.Ops = append(s.Ops, scene.Op{
					Kind: scene.OpImage, Rect: scene.Rect{X: 0, Y: 0, W: 32, H: 32},
					ImageIdx: s.AddImage(srgbRedImg), Src: scene.Rect{W: 32, H: 32},
				})
				// (32..64, 0..32): sRGB bitmap via BLIT_CLIP (tinted white / clipped)
				s.Ops = append(s.Ops, scene.Op{
					Kind: scene.OpImage, Rect: scene.Rect{X: 32, Y: 0, W: 32, H: 32},
					ImageIdx: s.AddImage(srgbRedImg), Src: scene.Rect{W: 32, H: 32},
					Opacity: 0.999,
				})
				// (64..96, 0..32): sRGB bitmap blurred (converted ONCE)
				s.Ops = append(s.Ops, scene.Op{
					Kind: scene.OpImage, Rect: scene.Rect{X: 64, Y: 0, W: 32, H: 32},
					ImageIdx: s.AddImage(srgbRedImg), Src: scene.Rect{W: 32, H: 32},
					Blur: 4,
				})
				// (96..128, 0..32): persistent Canvas via BLIT (must NOT double-convert!)
				s.Ops = append(s.Ops, scene.Op{
					Kind: scene.OpImage, Rect: scene.Rect{X: 96, Y: 0, W: 32, H: 32},
					ImageIdx: s.AddImage(canvas), Src: scene.Rect{W: 32, H: 32},
				})
				// (128..160, 0..32): transient opacity layer Canvas via BLIT_CLIP (must NOT double-convert!)
				s.Ops = append(s.Ops, scene.Op{
					Kind: scene.OpImage, Rect: scene.Rect{X: 128, Y: 0, W: 32, H: 32},
					ImageIdx: s.AddImage(transient), Src: scene.Rect{W: 32, H: 32},
					Opacity: 0.999,
				})
				// (160..192, 0..32): Canvas blurred (must NOT double-convert!)
				s.Ops = append(s.Ops, scene.Op{
					Kind: scene.OpImage, Rect: scene.Rect{X: 160, Y: 0, W: 32, H: 32},
					ImageIdx: s.AddImage(canvas), Src: scene.Rect{W: 32, H: 32},
					Blur: 4,
				})
				// (0..32, 32..64): Canvas with affine transform (XF_IMAGE_FRAGMENT, must NOT double-convert!)
				s.Ops = append(s.Ops, scene.Op{
					Kind: scene.OpImage, Rect: scene.Rect{X: 0, Y: 0, W: 32, H: 32},
					Radii:     [4]float32{4, 4, 4, 4},
					ImageIdx:  s.AddImage(canvas), Src: scene.Rect{W: 32, H: 32},
					Transform: scene.Translation(0, 32),
				})
				// (32..96, 32..64): red backdrop, then pass-through and channel-swizzle effects over it.
				s.Ops = append(s.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 32, Y: 32, W: 64, H: 32}, Color: red})
				s.Effects = []scene.EffectOp{
					{Effect: passthroughEffect, Blur: 0},
					{Effect: swizzleEffect, Blur: 0},
				}
				s.Ops = append(s.Ops,
					scene.Op{Kind: scene.OpEffect, Rect: scene.Rect{X: 32, Y: 32, W: 32, H: 32}, Start: 0},
					scene.Op{Kind: scene.OpEffect, Rect: scene.Rect{X: 64, Y: 32, W: 32, H: 32}, Start: 1},
				)

				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				pix := read()
				expectBGRA(t, mode+" sRGB bitmap blit", bgraAt(pix, W, 16, 16), wantRedP3, 1)
				expectBGRA(t, mode+" sRGB bitmap blit-clip", bgraAt(pix, W, 48, 16), wantRedP3, 1)
				expectBGRA(t, mode+" sRGB bitmap blurred", bgraAt(pix, W, 80, 16), wantRedP3, 1)
				expectBGRA(t, mode+" canvas blit (no double-convert)", bgraAt(pix, W, 112, 16), wantRedP3, 1)
				expectBGRA(t, mode+" transient layer blit-clip (no double-convert)", bgraAt(pix, W, 144, 16), wantRedP3, 1)
				expectBGRA(t, mode+" canvas blurred (no double-convert)", bgraAt(pix, W, 176, 16), wantRedP3, 1)
				expectBGRA(t, mode+" canvas affine xf-image (no double-convert)", bgraAt(pix, W, 16, 48), wantRedP3, 1)
				expectBGRA(t, mode+" backdrop passthrough (no double-convert)", bgraAt(pix, W, 48, 48), wantRedP3, 1)
				// Swizzle moved sRGB red (1.0) into green -> must become Display P3 green, proving sampleBackdrop decoded P3 -> sRGB!
				expectBGRA(t, mode+" backdrop decoded to sRGB before effect", bgraAt(pix, W, 80, 48), wantGreenP3, 2)
			}
			r.b.NoClasses = false

			// 3. Dynamic SetDisplayP3 toggle with Partial=true and an unchanged cached canvas:
			// Must invalidate both preserved framebuffer and cached canvas FBO.
			r.Partial = true
			r.SetDisplayP3(false)
			dynCanvas := scene.NewCanvas(32, 32)
			dynCanvas.Scene.Ops = []scene.Op{
				{Kind: scene.OpFill, Rect: scene.Rect{W: 32, H: 32}, Color: red},
			}
			dynScene := &scene.Scene{
				Width: W, Height: H,
				Clear:    scene.Color{A: 255},
				Canvases: []*scene.Image{dynCanvas},
				Ops: []scene.Op{
					{Kind: scene.OpFill, Rect: scene.Rect{X: 0, Y: 0, W: 32, H: 32}, Color: red},
					{Kind: scene.OpImage, Rect: scene.Rect{X: 32, Y: 0, W: 32, H: 32}, ImageIdx: 1, Src: scene.Rect{W: 32, H: 32}},
				},
			}
			dynScene.Images = []*scene.Image{dynCanvas}

			// Frame 1: sRGB
			if err := r.Render(dynScene); err != nil {
				t.Fatal(err)
			}
			pix := read()
			wantRedSRGB := [4]byte{0, 0, 255, 255}
			expectBGRA(t, "dynamic sRGB fill", bgraAt(pix, W, 16, 16), wantRedSRGB, 0)
			expectBGRA(t, "dynamic sRGB canvas", bgraAt(pix, W, 48, 16), wantRedSRGB, 0)

			// Frame 2: toggle to Display P3 without changing dynScene or dynCanvas.Version()
			r.SetDisplayP3(true)
			if err := r.Render(dynScene); err != nil {
				t.Fatal(err)
			}
			pix = read()
			expectBGRA(t, "dynamic P3 fill after toggle", bgraAt(pix, W, 16, 16), wantRedP3, 1)
			expectBGRA(t, "dynamic P3 canvas after toggle", bgraAt(pix, W, 48, 16), wantRedP3, 1)

			// Frame 3: toggle back to sRGB without changing dynScene
			r.SetDisplayP3(false)
			if err := r.Render(dynScene); err != nil {
				t.Fatal(err)
			}
			pix = read()
			expectBGRA(t, "dynamic sRGB fill after toggle back", bgraAt(pix, W, 16, 16), wantRedSRGB, 0)
			expectBGRA(t, "dynamic sRGB canvas after toggle back", bgraAt(pix, W, 48, 16), wantRedSRGB, 0)
		})
	}
}

func TestDisplayP3DitherProperties(t *testing.T) {
	solidGrayEffect := &scene.Effect{
		Name: "p3-solid-gray-128",
		GLSL: "vec4 effect(vec2 p, Effect e) { return vec4(128.0 / 255.0, 128.0 / 255.0, 128.0 / 255.0, 1.0); }",
	}

	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			const W, H = 256, 64
			read := offscreen(t, api.es, W, H)
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Release()

			// 1. Neutral gray gradient ramp: MUST stay strictly monochrome (R == G == B)
			// at every pixel in both sRGB and Display P3 modes.
			for _, p3 := range []bool{false, true} {
				r.SetDisplayP3(p3)
				s := &scene.Scene{
					Width: W, Height: H,
					Ops: []scene.Op{{
						Kind:     scene.OpFill,
						Rect:     scene.Rect{W: W, H: H},
						Paint:    scene.PaintLinear,
						Color:    scene.Color{R: 20, G: 20, B: 20, A: 255},
						Color2:   scene.Color{R: 120, G: 120, B: 120, A: 255},
						Gradient: [4]float32{0, 0, W, 0},
					}},
				}
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				pix := read()
				for y := range H {
					for x := range W {
						c := bgraAt(pix, W, x, y)
						if c[0] != c[1] || c[1] != c[2] {
							t.Fatalf("p3=%v gray ramp (%d,%d) broke monochrome R==G==B: BGRA=%v", p3, x, y, c)
						}
					}
				}
			}

			// 2. Exact 8-bit solid neutral gray through effect.glsl P3 dither:
			// amplitude < 0.5/255 guarantees ZERO +/-1 noise on exact k/255 values.
			r.SetDisplayP3(true)
			solidScene := &scene.Scene{
				Width: W, Height: H,
				Effects: []scene.EffectOp{{Effect: solidGrayEffect}},
				Ops:     []scene.Op{{Kind: scene.OpEffect, Rect: scene.Rect{W: 64, H: 64}, Start: 0}},
			}
			if err := r.Render(solidScene); err != nil {
				t.Fatal(err)
			}
			pix := read()
			for y := range 64 {
				for x := range 64 {
					c := bgraAt(pix, W, x, y)
					if c != ([4]byte{128, 128, 128, 255}) {
						t.Fatalf("exact 128/255 gray through P3 dither at (%d,%d) = %v, want [128 128 128 255]", x, y, c)
					}
				}
			}

			// 3. Colored gradient ramp in Display P3: verify 3-channel decorrelation
			// and accuracy against continuous Display P3 target values.
			colorRamp := &scene.Scene{
				Width: W, Height: H,
				Ops: []scene.Op{{
					Kind:     scene.OpFill,
					Rect:     scene.Rect{W: W, H: H},
					Paint:    scene.PaintLinear,
					Color:    scene.Color{R: 20, G: 60, B: 140, A: 255},
					Color2:   scene.Color{R: 80, G: 140, B: 220, A: 255},
					Gradient: [4]float32{0, 0, W, 0},
				}},
			}
			if err := r.Render(colorRamp); err != nil {
				t.Fatal(err)
			}
			pix = read()
			// Check that at a fixed column x with fractional channels, vertical neighbors
			// vary independently across R and B (decorrelated IGN) and stay within 1 level
			// of the analytical Display P3 value.
			decorrelated := 0
			for x := 16; x < W-16; x++ {
				u := (float64(x) + 0.5) / W
				sr := (20 + u*(80-20)) / 255
				sg := (60 + u*(140-60)) / 255
				sb := (140 + u*(220-140)) / 255
				pr, pg, pb := srgbToP3RGB(sr, sg, sb)
				er, eg, eb := pr*255, pg*255, pb*255
				for y := 1; y < H; y++ {
					c := bgraAt(pix, W, x, y)
					prev := bgraAt(pix, W, x, y-1)
					if math.Abs(float64(c[2])-er) > 1.05 ||
						math.Abs(float64(c[1])-eg) > 1.05 ||
						math.Abs(float64(c[0])-eb) > 1.05 {
						t.Fatalf("color ramp (%d,%d) BGRA=%v outside 1 level of P3 (%.2f, %.2f, %.2f)",
							x, y, c, eb, eg, er)
					}
					dr := int(c[2]) - int(prev[2])
					db := int(c[0]) - int(prev[0])
					if dr != 0 && db != 0 && dr != db {
						decorrelated++
					}
				}
			}
			if decorrelated == 0 {
				t.Fatal("colored gradient ramp showed no R/B channel dither decorrelation")
			}
		})
	}
}
