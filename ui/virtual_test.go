package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// A page scrolls a list of 300 tiles, keyed by the last tile in each row.
// Resizing changes the pitch even when the number of columns stays the same.
func TestListMadeWhileShownResize(t *testing.T) {
	const view, gap = 800, 8
	cols := NewSignal(5)
	rows := func() []int {
		n := cols.Get()
		items := make([]int, 300/n)
		for i := range items {
			items[i] = (i + 1) * n
		}
		return items
	}
	scroll := NewScrollState()
	var l *ListElement[int, int]
	made := 0
	tt := NewTester(func() {
		ScrollView().TrackScroll(scroll).Style(style.Height(view), style.Width(style.Fill)).Children(func() {
			l = List(rows, self, func(i int, r ListRow) {
				made++
				textRow(i, r)
			}).RowHeight(220).MadeWhileShown(func(int) bool { return true }).Style(style.Gap(gap))
		})
	}, 1280, view)
	defer tt.Close()

	checkMounted := func() {
		t.Helper()
		// The screen and one more either side, including partial rows.
		if n := len(l.v.rows); n == 0 || n > 3*view/200+2 {
			t.Fatalf("%d rows mounted at %v, want only the rows near the view", n, scroll.Y())
		}
	}
	for _, step := range []struct {
		width, height float32
		cols          int
	}{{1280, 220, 5}, {1180, 200, 5}, {1090, 248, 4}, {1180, 200, 5}, {1280, 220, 5}} {
		cols.Set(step.cols)
		l.RowHeight(step.height)
		tt.Resize(step.width, view)
		n := 300 / step.cols
		want := float32(n)*(step.height+gap) - gap - view
		if got := scroll.MaxY(); got != want {
			t.Fatalf("width %v: MaxY = %v, want %v", step.width, got, want)
		}
		for _, jump := range []bool{true, false} {
			scroll.ScrollTo(0, 0)
			tt.Frame()
			if jump {
				scroll.ScrollTo(0, scroll.MaxY())
				tt.Frame()
			} else {
				for range n {
					tt.Scroll(Point{150, 400}, 0, 600)
					checkMounted()
					if scroll.Y() == want {
						break
					}
				}
			}
			checkMounted()
			r, ok := rowBox(l, n-1)
			if scroll.Y() != want || !ok || r.Y != view-step.height || r.H != step.height || !tt.HasExactText("Row 300") {
				t.Fatalf("width %v, jump %v: scroll %v/%v, last row %v (mounted %v), want tile 300 at bottom", step.width, jump, scroll.Y(), want, r, ok)
			}
		}
	}

	scroll.ScrollTo(0, 2400)
	tt.Frame()
	made = 0
	for i := range 5 {
		l.RowHeight(216 - 4*float32(i))
		tt.Resize(1260-20*float32(i), view)
		checkMounted()
		if scroll.Y() != 2400 {
			t.Fatalf("resize moved the page to %v, want 2400", scroll.Y())
		}
	}
	if made >= len(l.v.rows) {
		t.Fatalf("made %d rows over five small resizes, want fewer than a full window of %d", made, len(l.v.rows))
	}
	cols.Set(4)
	l.RowHeight(248)
	tt.Resize(1090, view)
	checkMounted()
	if scroll.Y() != 2400 {
		t.Fatalf("changing columns moved the page to %v, want 2400", scroll.Y())
	}
}

func TestListMadeWhileShownFirstFrame(t *testing.T) {
	clicked := -1
	var l *ListElement[int, int]
	tt := NewTester(func() {
		ScrollView().Style(style.Height(300)).Children(func() {
			l = List(ints(7), self, func(i int, r ListRow) {
				r.Element().OnClick(func() { clicked = i })
				textRow(i, r)
			}).RowHeight(40).MadeWhileShown(func(int) bool { return true })
		})
	}, 300, 300)
	defer tt.Close()
	for i := range 7 {
		if r, ok := rowBox(l, i); !ok || r.Y != float32(i*40) || r.H != 40 {
			t.Fatalf("first frame: row %d at %v, mounted %v", i, r, ok)
		}
	}
	tt.ClickAt(Point{100, 260})
	if clicked != 6 {
		t.Fatalf("clicked row %d, want 6", clicked)
	}
}

func TestListMadeWhileShownSwitchRowHeight(t *testing.T) {
	const n, view = 100, 200
	scroll := NewScrollState()
	var l *ListElement[int, int]
	tt := NewTester(func() {
		ScrollView().TrackScroll(scroll).Style(style.Height(view)).Children(func() {
			l = List(ints(n), self, func(i int, r ListRow) {
				Box().Style(style.Height(40))
			}).RowStyle(style.Padding(0)).RowHeight(80).MadeWhileShown(func(int) bool { return true })
		})
	}, 300, view)
	defer tt.Close()
	// Measure from the top with rows last made at the bottom off screen.
	scroll.ScrollTo(0, scroll.MaxY())
	tt.Frame()
	for _, h := range []float32{0, 64, 0} {
		scroll.ScrollTo(0, 0)
		tt.Frame()
		l.RowHeight(h)
		tt.Frame()
		pitch := h
		if h == 0 {
			pitch = 40
		}
		if got, want := scroll.MaxY(), n*pitch-view; got != want {
			t.Errorf("RowHeight(%v): MaxY = %v, want %v", h, got, want)
		}
		scroll.ScrollTo(0, scroll.MaxY())
		tt.Frame()
		if r, ok := rowBox(l, n-1); !ok || r.Y != view-pitch || r.H != pitch {
			t.Errorf("RowHeight(%v): last row %v, mounted %v, want height %v at bottom", h, r, ok, pitch)
		}
	}
}
