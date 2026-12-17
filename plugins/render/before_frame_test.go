package render

import (
	"bytes"
	"context"
	"errors"
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCompositionBeforeFrameClick(t *testing.T) {
	active := ui.NewSignal(false)
	var clickPt ui.Point
	var beforeCalls []int

	comp := Composition{
		Width:  320,
		Height: 200,
		Scale:  1,
		FPS:    60,
		Frames: 6,
		Dark:   true,
		View: func(_ Frame) {
			ui.Column().Style(s.Dynamic(func() s.Attr {
				bg := s.Hex("#111111")
				if active.Get() {
					bg = s.Hex("#22aa66")
				}
				return s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg), s.Padding(20))
			})).Children(func() {
				ui.Button("Trigger").OnClick(func() {
					active.Set(true)
				})
			})
		},
		BeforeFrame: func(frame int, rec *ui.Recorder) error {
			beforeCalls = append(beforeCalls, frame)
			if frame == 3 {
				pt, err := rec.Click("Trigger")
				if err != nil {
					return err
				}
				clickPt = pt
			}
			return nil
		},
	}

	frames := make(map[int][]byte)
	err := Frames(context.Background(), comp, Options{Renderer: CPU}, func(i int, img *image.RGBA) error {
		frames[i] = bytes.Clone(img.Pix)
		return nil
	})
	if err != nil {
		t.Fatalf("Frames failed: %v", err)
	}

	// BeforeFrame must default to 1 worker, visiting frames 0..5 sequentially once.
	if len(beforeCalls) != 6 {
		t.Fatalf("BeforeFrame calls = %v, want 6 sequential frames", beforeCalls)
	}
	if clickPt.X <= 0 || clickPt.Y <= 0 {
		t.Fatalf("expected non-zero click point, got %+v", clickPt)
	}
	// Pre-trigger frames 0..2 must be identical; frame 3 must differ immediately.
	if !bytes.Equal(frames[0], frames[2]) {
		t.Fatal("expected pre-trigger frames 0 and 2 to match")
	}
	if bytes.Equal(frames[2], frames[3]) {
		t.Fatal("expected frame 3 to change immediately after click in BeforeFrame")
	}
}

func TestCompositionBeforeFrameErrorPropagates(t *testing.T) {
	want := errors.New("boom at frame 2")
	comp := Composition{
		Width:  160,
		Height: 120,
		FPS:    60,
		Frames: 5,
		View: func(_ Frame) {
			ui.Text("hello")
		},
		BeforeFrame: func(frame int, _ *ui.Recorder) error {
			if frame == 2 {
				return want
			}
			return nil
		},
	}
	err := Frames(context.Background(), comp, Options{Renderer: CPU}, func(_ int, _ *image.RGBA) error {
		return nil
	})
	if !errors.Is(err, want) {
		t.Fatalf("Frames error = %v, want %v", err, want)
	}
}
