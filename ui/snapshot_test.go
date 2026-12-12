package ui

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
)

func TestContextSnapshotAndOverlayUnrecorded(t *testing.T) {
	t.Parallel()
	TakeTurn(t)

	showRed := NewSignal(false)
	replay := NewSignal[ImageSource](nil)
	var ctx *Context

	tt := NewTester(func() {
		ctx = Current()
		Box().Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Background(func() style.Color {
				if showRed.Get() {
					return style.RGB(220, 40, 40)
				}
				return style.RGB(30, 120, 210)
			}),
			style.Padding(16),
		).Children(func() {
			Text(func() string {
				if showRed.Get() {
					return "After state"
				}
				return "Before state"
			}).Style(style.FontSize(18), style.TextColor(style.RGB(255, 255, 255)))
		})

		OverlayUnrecorded(func() {
			Show(func() bool { return replay.Get() != nil }, func() {
				Image(replay).Fit(FillBox).Style(
					style.Position(style.Absolute),
					style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Width(style.Fill), style.Height(style.Fill),
				)
			})
			// Unrecorded HUD badge in bottom-right: must NOT be baked into snapshots.
			Show(func() bool { return replay.Get() == nil }, func() {
				Box().Style(
					style.Position(style.Absolute),
					style.Right(0), style.Bottom(0),
					style.Width(40), style.Height(40),
					style.Background(style.RGB(0, 255, 0)),
				)
			})
		})
	}, 200, 120)
	defer tt.Close()
	tt.SetScale(2)
	tt.Frame()

	// Verify green unrecorded HUD is visible live at bottom-right (2x scale -> 400x240).
	liveBefore := tt.Image()
	if px := liveBefore.RGBAAt(380, 220); px.G < 200 || px.B > 50 {
		t.Fatalf("expected live green HUD at (380,220), got %v", px)
	}

	snap := ctx.Snapshot()
	if snap == nil {
		t.Fatalf("ctx.Snapshot() returned nil after first frame")
	}
	if w, h := snap.Size(); w != 400 || h != 240 {
		t.Fatalf("snapshot size = %dx%d, want 400x240 (2x Retina)", w, h)
	}
	if snap.img.Scene == nil || !snap.img.Transient {
		t.Fatalf("expected transient vector scene bitmap, got Scene=%v Transient=%v", snap.img.Scene != nil, snap.img.Transient)
	}

	// Mutate live view to red AND force shared glyph atlas repack.
	showRed.Set(true)
	tt.Frame()
	tt.e.text.MakeRoom()
	tt.Frame()

	// Replay snap inside OverlayUnrecorded (hiding the green HUD).
	replay.Set(snap)
	tt.Frame()
	replayed := tt.Image()

	// Top-left card background must be blue (Before state), not red.
	if px := replayed.RGBAAt(10, 10); px.B < 180 || px.R > 60 {
		t.Fatalf("replayed top-left pixel = %v, want blue Before state", px)
	}
	// Bottom-right corner must ALSO be blue (proving green OverlayUnrecorded HUD
	// was omitted from the snapshot).
	if px := replayed.RGBAAt(380, 220); px.B < 180 || px.R > 60 || px.G > 160 {
		t.Fatalf("replayed bottom-right pixel = %v, want blue (unrecorded HUD must not be baked in)", px)
	}
	// Verify white text pixels from "Before state" survived MakeRoom() via Scene.Own.
	whiteCount := 0
	for y := 30; y < 80; y++ {
		for x := 30; x < 240; x++ {
			c := replayed.RGBAAt(x, y)
			if c.R > 200 && c.G > 200 && c.B > 200 {
				whiteCount++
			}
		}
	}
	if whiteCount < 20 {
		t.Fatalf("expected crisp white text pixels in replayed snapshot after MakeRoom(), got %d", whiteCount)
	}
}

func TestContextSnapshotClonesNestedBlurCanvases(t *testing.T) {
	t.Parallel()
	TakeTurn(t)

	phase := NewSignal(0)
	replay := NewSignal[ImageSource](nil)
	var ctx *Context

	tt := NewTester(func() {
		ctx = Current()
		Box().Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Background(style.RGB(20, 20, 20)),
			style.Padding(20),
		).Children(func() {
			Box().Style(
				style.Width(80), style.Height(80),
				style.Blur(6),
				style.Background(func() style.Color {
					if phase.Get() == 0 {
						return style.RGB(40, 220, 60)
					}
					return style.RGB(220, 40, 180)
				}),
			)
		})
		OverlayUnrecorded(func() {
			Show(func() bool { return replay.Get() != nil }, func() {
				Image(replay).Fit(FillBox).Style(
					style.Position(style.Absolute),
					style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Width(style.Fill), style.Height(style.Fill),
				)
			})
		})
	}, 160, 160)
	defer tt.Close()
	tt.Frame()

	var (
		snap0     *Bitmap
		snapCalls int
	)
	ctx.SnapshotNext(func(bm *Bitmap) {
		snap0 = bm
		snapCalls++
	})
	tt.Frame()
	if snap0 == nil {
		t.Fatalf("SnapshotNext did not deliver snapshot on clean frame")
	}

	// Mutate the blurred box to magenta (reusing its effectState canvas in place).
	phase.Set(1)
	tt.Frame()
	tt.Frame()
	if snapCalls != 1 {
		t.Fatalf("SnapshotNext fired %d times across subsequent frames, want 1", snapCalls)
	}
	if px := tt.Image().RGBAAt(60, 60); px.R < 150 || px.G > 100 {
		t.Fatalf("expected live phase-1 magenta blur at (60,60), got %v", px)
	}

	// Replaying snap0 must still show phase-0 green blur, untouched by phase-1.
	replay.Set(snap0)
	tt.Frame()
	px := tt.Image().RGBAAt(60, 60)
	wantGreen := color.RGBA{R: 40, G: 220, B: 60, A: 255}
	if px.G < 160 || px.R > 100 {
		t.Fatalf("replayed snap0 blurred pixel at (60,60) = %v, want green near %v", px, wantGreen)
	}
}
