package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

func TestRecorderInputAndQueries(t *testing.T) {
	clicked := 0
	hovered := false
	typed := ""
	scrolledY := float32(0)

	rec := NewRecorder(func() {
		txt := NewSignal("")
		Column().Style(style.Width(400), style.Height(300), style.Padding(16), style.Gap(8)).Children(func() {
			Button("Go").OnClick(func() {
				clicked++
			})
			Box().
				Label("HoverBox").
				Style(style.Width(120), style.Height(40)).
				OnHover(func(on bool) { hovered = on }).
				OnScroll(func(ev ScrollEvent) bool {
					scrolledY += ev.DY
					return true
				})
			TextInput(txt).Label("NameInput").OnChange(func() {
				typed = txt.Get()
			})
		})
	}, RecorderOptions{Width: 800, Height: 600, Scale: 2, Dark: true})
	defer rec.Close()

	if rec.Scale() != 2 {
		t.Fatalf("Scale() = %v, want 2", rec.Scale())
	}

	// Lay out frame 0 so hit boxes exist.
	rec.Frame(0, nil)

	if !rec.HasText("Go") || !rec.HasExactText("Go") {
		t.Fatalf("expected Go in Texts() = %q", rec.Texts())
	}
	goRect, ok := rec.Find("Go")
	if !ok || goRect.W <= 0 || goRect.H <= 0 {
		t.Fatalf("Find(Go) = (%+v, %v), want non-empty rect", goRect, ok)
	}
	allGo := rec.FindAll("Go")
	if len(allGo) < 1 || allGo[0] != goRect {
		t.Fatalf("FindAll(Go) = %+v, want first element %+v", allGo, goRect)
	}

	// Advance clock to frame 3 and click "Go".
	frame3 := 3 * time.Second / 60
	rec.AdvanceTo(frame3)
	if rec.Now().Sub(recordEpoch) != frame3 {
		t.Fatalf("AdvanceTo clock = %v, want %v", rec.Now().Sub(recordEpoch), frame3)
	}
	pt, err := rec.Click("Go")
	if err != nil {
		t.Fatalf("Click(Go) error: %v", err)
	}
	if pt != goRect.Center() {
		t.Fatalf("Click(Go) point = %+v, want center %+v", pt, goRect.Center())
	}
	rec.Frame(frame3, nil)
	if clicked != 1 {
		t.Fatalf("clicked = %d, want 1", clicked)
	}

	// Hover and scroll on HoverBox.
	hpt, err := rec.Hover("HoverBox")
	if err != nil {
		t.Fatalf("Hover(HoverBox) error: %v", err)
	}
	rec.Scroll(hpt, 0, -48)
	rec.Frame(4*time.Second/60, nil)
	if !hovered {
		t.Fatal("expected HoverBox to be hovered")
	}
	if scrolledY != -48 {
		t.Fatalf("scrolledY = %v, want -48", scrolledY)
	}

	// Focus + Type into input.
	if err := rec.Focus("NameInput"); err != nil {
		t.Fatalf("Focus(NameInput) error: %v", err)
	}
	rec.Type("amdl")
	rec.Frame(5*time.Second/60, nil)
	if typed != "amdl" {
		t.Fatalf("typed = %q, want %q", typed, "amdl")
	}

	// Missing element returns error without panicking.
	if _, err := rec.Click("DoesNotExist"); err == nil {
		t.Fatal("expected error clicking missing element")
	}
}
