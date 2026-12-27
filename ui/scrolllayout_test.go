package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// Decorations need the same position as the ink they cover. ScrollState
// still describes the last presentation when this frame paints.
func TestScrollLayoutBeforePaint(t *testing.T) {
	for _, virtual := range []bool{false, true} {
		st := NewScrollState()
		var paint ScrollLayout
		var presented float32
		tt := NewTester(func() {
			var el Element
			if virtual {
				rows := NewSignalFunc([]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, nil)
				el = List(rows, func(n int) int { return n }, func(int, ListRow) {}).RowHeight(50).Element
			} else {
				el = ScrollView().Children(func() { Box().Style(style.Height(500)) })
			}
			el.Style(style.Width(100), style.Height(100)).TrackScroll(st)
			pos := el.ScrollLayout()
			var current ScrollLayout
			Effect(func() { current = pos.Get() })
			el.DrawOver(func(*Painter, Rect) { paint = current; presented = st.Y() })
		}, 100, 100)
		tt.Frame()
		if paint.MaxY != 400 || paint.Height != 100 {
			t.Fatalf("virtual=%v: mount %+v", virtual, paint)
		}
		tt.Scroll(Point{50, 50}, 0, 80)
		if paint.Y != 80 || presented != 0 || st.Y() != 80 {
			t.Fatalf("virtual=%v: paint %+v, last %g, now %g", virtual, paint, presented, st.Y())
		}
		st.ScrollTo(0, 999)
		tt.Frame()
		if paint.Y != 400 || presented != 80 {
			t.Fatalf("virtual=%v: scroll to end %+v, last %g", virtual, paint, presented)
		}
		tt.Close()
	}
}

func TestScrollLayoutRetires(t *testing.T) {
	show := NewSignal(true)
	tt := NewTester(func() {
		Show(show.Get, func() {
			el := ScrollView()
			if el.ScrollLayout() != el.ScrollLayout() {
				t.Fatal("new observer for the same element")
			}
		})
	}, 100, 100)
	defer tt.Close()
	tt.Frame()
	show.Set(false)
	tt.Frame()
	if tt.e.scrollLayouts != nil {
		t.Error("retained a removed scroll view")
	}
}
