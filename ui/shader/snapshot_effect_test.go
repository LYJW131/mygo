package shader_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// TestContextSnapshotPreservesShaderEffectUniforms verifies that Context.Snapshot
// deep-copies EffectOp.Uniforms out of the live scene's mutable Words slice so
// subsequent frames drawing different shader effects or box sizes never corrupt
// an earlier captured vector snapshot.
func TestContextSnapshotPreservesShaderEffectUniforms(t *testing.T) {
	t.Parallel()
	ui.TakeTurn(t)

	edgeFade := shader.MustCompile(`package main

var Top float
var Bottom float

func ColorEffect(pos vec2, color vec4) vec4 {
	k := 1.0
	if Top > 0 {
		k *= smoothstep(0, Top, pos.y)
	}
	if Bottom > 0 {
		k *= smoothstep(0, Bottom, rectSize().y-pos.y)
	}
	return color * k
}
`)
	uTop := edgeFade.Uniform("Top")
	uBottom := edgeFade.Uniform("Bottom")

	narrow := ui.NewSignal(false)
	replay := ui.NewSignal[ui.ImageSource](nil)
	var ctx *ui.Context

	tt := ui.NewTester(func() {
		ctx = ui.Current()
		v := edgeFade.NewValues()
		fx := edgeFade.Effect(shader.Options{Values: v})
		var host ui.Element
		ui.Box().Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Background(style.RGB(255, 255, 255)),
		).Children(func() {
			host = ui.Box().Style(
				style.Width(func() style.Length {
					if narrow.Get() {
						return style.Px(80)
					}
					return style.Px(200)
				}),
				style.Height(func() style.Length {
					if narrow.Get() {
						return style.Px(60)
					}
					return style.Px(160)
				}),
				style.Background(style.RGB(30, 120, 220)),
			)
			ui.Effect(func() {
				if narrow.Get() {
					v.Float(uTop, 0).Float(uBottom, 50)
				} else {
					v.Float(uTop, 0).Float(uBottom, 16)
				}
				host.Effect(fx)
				host.Repaint()
			})
		})
		ui.OverlayUnrecorded(func() {
			ui.Show(func() bool { return replay.Get() != nil }, func() {
				ui.Image(replay).Fit(ui.FillBox).Style(
					style.Position(style.Absolute),
					style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Width(style.Fill), style.Height(style.Fill),
				)
			})
		})
	}, 200, 160)
	defer tt.Close()
	tt.Frame()

	// Confirm the wide frame is blue at bottom-right (x=170, y=110) before snapshot.
	if px := tt.Image().RGBAAt(170, 110); px.B < 180 || px.R > 60 {
		t.Fatalf("expected live wide blue pixel at (170,110), got %v", px)
	}

	snap0 := ctx.Snapshot()
	if snap0 == nil {
		t.Fatalf("ctx.Snapshot() returned nil")
	}

	// Shrink the effect box and overwrite scene.Words on subsequent frames.
	narrow.Set(true)
	tt.Frame()
	tt.Frame()
	if px := tt.Image().RGBAAt(170, 110); px.R < 240 || px.G < 240 || px.B < 240 {
		t.Fatalf("expected live narrow frame to expose white at (170,110), got %v", px)
	}

	// Replaying snap0 must still show the wide blue box at (170,110), proving
	// snap0's EffectOp.Uniforms were not overwritten by the narrow frame.
	replay.Set(snap0)
	tt.Frame()
	if px := tt.Image().RGBAAt(170, 110); px.B < 180 || px.R > 60 {
		t.Fatalf("replayed snap0 pixel at (170,110) = %v, want blue (EffectOp.Uniforms corrupted by later frame)", px)
	}
}
