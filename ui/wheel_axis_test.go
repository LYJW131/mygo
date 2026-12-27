package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// nestedAxisTester builds a horizontal-only scroll strip (ScrollX) inside a
// vertical-only ScrollView, with tracked scroll states for both.
func nestedAxisTester() (*Tester, *ScrollState, *ScrollState) {
	outer, inner := NewScrollState(), NewScrollState()
	tt := NewTester(func() {
		ScrollView().TrackScroll(outer).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Row().TrackScroll(inner).Style(
				style.Width(style.Fill), style.Height(100),
				style.Overflow(style.ScrollX), style.NoShrink(true),
			).Children(func() {
				Box().Style(style.Width(600), style.Height(80), style.NoShrink(true))
			})
			Box().Style(style.Height(1000), style.NoShrink(true))
		})
	}, 200, 200)
	tt.Frame()
	return tt, outer, inner
}

// TestScrollAxisVerticalOverNestedHorizontal verifies that a trackpad vertical
// swipe carrying slight horizontal jitter over a ScrollX nested inside a
// ScrollY scrolls only the vertical container.
func TestScrollAxisVerticalOverNestedHorizontal(t *testing.T) {
	tt, outer, inner := nestedAxisTester()
	defer tt.Close()

	p := Point{100, 50}
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
	tt.SendScroll(p, ScrollEvent{DX: 2, DY: 20, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{DX: -1.5, DY: 24, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})

	if inner.X() != 0 {
		t.Errorf("inner ScrollX drifted to %v during vertical swipe, want 0", inner.X())
	}
	if outer.Y() != 44 {
		t.Errorf("outer ScrollY = %v, want 44", outer.Y())
	}
}

// TestScrollAxisHorizontalOverNestedVerticalAtEdge verifies that a trackpad
// horizontal swipe carrying slight vertical jitter scrolls only the inner
// ScrollX and never causes vertical page drift even after hitting ScrollX's
// left or right boundary.
func TestScrollAxisHorizontalOverNestedVerticalAtEdge(t *testing.T) {
	tt, outer, inner := nestedAxisTester()
	defer tt.Close()

	p := Point{100, 50}
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
	tt.SendScroll(p, ScrollEvent{DX: 20, DY: 2, Precise: true, Phase: ScrollMoved})
	if inner.X() != 20 || outer.Y() != 0 {
		t.Fatalf("after first horizontal step: inner.X=%v outer.Y=%v, want 20 and 0", inner.X(), outer.Y())
	}

	// Scroll past the right edge of ScrollX (maxX = 400).
	for range 25 {
		tt.SendScroll(p, ScrollEvent{DX: 20, DY: 2, Precise: true, Phase: ScrollMoved})
	}
	if inner.X() != inner.MaxX() || inner.MaxX() <= 0 {
		t.Fatalf("inner.X=%v, want at MaxX=%v (> 0)", inner.X(), inner.MaxX())
	}
	if outer.Y() != 0 {
		t.Errorf("outer ScrollY drifted to %v at right edge of ScrollX, want 0", outer.Y())
	}

	// At the right edge, a macOS Swipe event returns false (not taken sideways)
	// so system back/forward swipe still works, while outer ScrollY stays at 0.
	if tt.e.event(platform.SurfaceEvent{
		Kind: platform.PointerScroll, X: float64(p.X), Y: float64(p.Y),
		DX: 20, DY: 2, Precise: true, Swipe: true, Phase: platform.ScrollMoved,
	}) {
		t.Error("horizontal swipe past ScrollX edge reported taken sideways")
	}
	tt.Frame()
	if outer.Y() != 0 {
		t.Errorf("outer ScrollY drifted to %v during edge Swipe, want 0", outer.Y())
	}
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})

	// Reverse all the way back past the left edge: still no vertical drift.
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
	for range 25 {
		tt.SendScroll(p, ScrollEvent{DX: -20, DY: 2, Precise: true, Phase: ScrollMoved})
	}
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
	if inner.X() != 0 {
		t.Errorf("inner.X=%v after swiping back to left edge, want 0", inner.X())
	}
	if outer.Y() != 0 {
		t.Errorf("outer ScrollY drifted to %v at left edge of ScrollX, want 0", outer.Y())
	}
}

// TestScrollAxisGestureLockAcrossDriftAndMomentum verifies that once a gesture
// locks vertically it stays vertical across mid-gesture diagonal drift, across
// ScrollEnded, and through Momentum coasting, while ScrollCanceled resets it.
func TestScrollAxisGestureLockAcrossDriftAndMomentum(t *testing.T) {
	tt, outer, inner := nestedAxisTester()
	defer tt.Close()

	p := Point{100, 50}
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
	tt.SendScroll(p, ScrollEvent{DX: 1, DY: 18, Precise: true, Phase: ScrollMoved})
	// Mid-gesture drift where |dx| > |dy| must remain locked vertical.
	tt.SendScroll(p, ScrollEvent{DX: 5, DY: 3, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
	// Momentum coasting after ScrollEnded must preserve the locked axis even
	// when horizontal drift exceeds vertical delta and time elapses.
	tt.Advance(200 * time.Millisecond)
	tt.SendScroll(p, ScrollEvent{DX: 4, DY: 2, Precise: true, Momentum: true})

	if inner.X() != 0 {
		t.Errorf("inner ScrollX moved to %v during locked vertical gesture + momentum, want 0", inner.X())
	}
	if outer.Y() != 23 {
		t.Errorf("outer ScrollY = %v, want 23 (18 + 3 + 2)", outer.Y())
	}

	// ScrollCanceled resets the lock so a subsequent horizontal gesture works
	// immediately without waiting for timeout.
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollCanceled})
	tt.SendScroll(p, ScrollEvent{DX: 20, DY: 1, Precise: true, Phase: ScrollMoved})
	if inner.X() != 20 || outer.Y() != 23 {
		t.Errorf("after ScrollCanceled: inner.X=%v outer.Y=%v, want 20 and 23", inner.X(), outer.Y())
	}
}

// TestScrollAxisSubThresholdAndTieBreak verifies that tiny deltas below the
// 3 DIP lock threshold do not prematurely lock the wrong axis, and that exact
// 45-degree ties favor vertical scrolling.
func TestScrollAxisSubThresholdAndTieBreak(t *testing.T) {
	tt, outer, inner := nestedAxisTester()
	defer tt.Close()

	p := Point{100, 50}
	// Sub-threshold horizontal jitter followed by vertical movement locks Y.
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
	tt.SendScroll(p, ScrollEvent{DX: 1, DY: 0.5, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{DX: 0.5, DY: 10, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{DX: 8, DY: 2, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
	if inner.X() != 1 {
		t.Errorf("inner.X = %v, want 1 (only the pre-lock 1 DIP tick)", inner.X())
	}
	if outer.Y() != 12 {
		t.Errorf("outer.Y = %v, want 12 (10 + 2)", outer.Y())
	}

	// Exact 45-degree tie favors vertical.
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
	tt.SendScroll(p, ScrollEvent{DX: 10, DY: 10, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
	if inner.X() != 1 || outer.Y() != 22 {
		t.Errorf("45-degree tie: inner.X=%v outer.Y=%v, want 1 and 22", inner.X(), outer.Y())
	}
}

// TestScrollAxisNoPhaseStreamLocksAndUnlocks verifies browser/Wasm/X11
// ScrollNoPhase precise scroll streams: axis stays locked within 150ms and
// 24 DIP pointer radius, then unlocks after advancing past 150ms or moving
// the pointer past 24 DIPs.
func TestScrollAxisNoPhaseStreamLocksAndUnlocks(t *testing.T) {
	tt, outer, inner := nestedAxisTester()
	defer tt.Close()

	p := Point{100, 50}
	tt.SendScroll(p, ScrollEvent{DX: 2, DY: 20, Precise: true})
	// Within 150ms at same position, diagonal drift stays locked vertical.
	tt.Advance(50 * time.Millisecond)
	tt.SendScroll(p, ScrollEvent{DX: 12, DY: 4, Precise: true})
	if inner.X() != 0 || outer.Y() != 24 {
		t.Fatalf("within 150ms lock: inner.X=%v outer.Y=%v, want 0 and 24", inner.X(), outer.Y())
	}

	// Advancing past 150ms unlocks so the perpendicular gesture works at once.
	tt.Advance(200 * time.Millisecond)
	tt.SendScroll(p, ScrollEvent{DX: 25, DY: 2, Precise: true})
	if inner.X() != 25 || outer.Y() != 24 {
		t.Fatalf("after 200ms unlock: inner.X=%v outer.Y=%v, want 25 and 24", inner.X(), outer.Y())
	}

	// Moving the pointer > 24 DIPs also unlocks immediately within 150ms.
	p2 := Point{130, 50}
	tt.SendScroll(p2, ScrollEvent{DX: 2, DY: 20, Precise: true})
	if inner.X() != 25 || outer.Y() != 44 {
		t.Errorf("after pointer move >24 DIPs: inner.X=%v outer.Y=%v, want 25 and 44", inner.X(), outer.Y())
	}
}

// TestScrollAxisShiftWheelHorizontal verifies that Shift + vertical mouse
// wheel still scrolls ScrollX horizontally, even immediately after a vertical
// trackpad gesture.
func TestScrollAxisShiftWheelHorizontal(t *testing.T) {
	tt, outer, inner := nestedAxisTester()
	defer tt.Close()

	p := Point{100, 50}
	// First lock vertical with a trackpad scroll.
	tt.SendScroll(p, ScrollEvent{DX: 1, DY: 20, Precise: true})
	if outer.Y() != 20 || inner.X() != 0 {
		t.Fatalf("setup vertical scroll: inner.X=%v outer.Y=%v, want 0 and 20", inner.X(), outer.Y())
	}

	// Discrete Shift + vertical wheel resets the lock and scrolls ScrollX.
	tt.Wheel(p, 0, 40, false, Shift)
	tt.Advance(2 * wheelDuration)
	if inner.X() != 40 || outer.Y() != 20 {
		t.Errorf("Shift + wheel: inner.X=%v outer.Y=%v, want 40 and 20", inner.X(), outer.Y())
	}

	// Plain vertical discrete wheel immediately scrolls ScrollY again.
	tt.Wheel(p, 0, 40, false, 0)
	tt.Advance(2 * wheelDuration)
	if inner.X() != 40 || outer.Y() != 60 {
		t.Errorf("plain wheel after Shift+wheel: inner.X=%v outer.Y=%v, want 40 and 60", inner.X(), outer.Y())
	}
}

// TestScrollAxisTwoDimensionalUnfiltered verifies that a 2D scroll container
// (Overflow(ScrollBoth)) keeps full free diagonal scrolling on trackpad input.
func TestScrollAxisTwoDimensionalUnfiltered(t *testing.T) {
	s := NewScrollState()
	tt := NewTester(func() {
		Box().TrackScroll(s).Style(
			style.Width(100), style.Height(100),
			style.Overflow(style.ScrollBoth),
		).Children(func() {
			Box().Style(style.Width(400), style.Height(400), style.NoShrink(true))
		})
	}, 200, 200)
	defer tt.Close()
	tt.Frame()

	p := Point{50, 50}
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
	tt.SendScroll(p, ScrollEvent{DX: 10, DY: 20, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{DX: 15, DY: 5, Precise: true, Phase: ScrollMoved})
	tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})

	if s.X() != 25 || s.Y() != 25 {
		t.Errorf("ScrollBoth scrolled to (%v, %v), want (25, 25)", s.X(), s.Y())
	}
}

// TestScrollAxisVirtualListNestedWithScrollX verifies consistent axis
// disambiguation when a virtual List surrounds a ScrollX strip, when a virtual
// List is inside a ScrollX strip, and when a List has RowWidth (2-axis).
func TestScrollAxisVirtualListNestedWithScrollX(t *testing.T) {
	t.Run("ScrollX inside vertical List", func(t *testing.T) {
		shelf := NewScrollState()
		var list *ListElement[int, int]
		tt := NewTester(func() {
			list = List(ints(30), self, func(i int, _ ListRow) {
				if i == 0 {
					Row().TrackScroll(shelf).Style(
						style.Width(style.Fill), style.Height(80),
						style.Overflow(style.ScrollX),
					).Children(func() {
						Box().Style(style.Width(600), style.Height(60), style.NoShrink(true))
					})
					return
				}
				Box().Style(style.Width(style.Fill), style.Height(80))
			}).RowHeight(80).Style(style.Width(200), style.Height(200), style.Padding(0))
		}, 200, 200)
		defer tt.Close()
		tt.Frame()

		p := Point{100, 40}
		// Horizontal swipe scrolls shelf only, and does not drift List at edge.
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
		for range 25 {
			tt.SendScroll(p, ScrollEvent{DX: 20, DY: 2, Precise: true, Phase: ScrollMoved})
		}
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
		if shelf.X() != shelf.MaxX() || shelf.MaxX() <= 0 {
			t.Fatalf("shelf.X=%v, want MaxX=%v (> 0)", shelf.X(), shelf.MaxX())
		}
		if y := listOffset(tt, list); y != 0 {
			t.Errorf("vertical List drifted to %v during horizontal swipe at shelf edge, want 0", y)
		}

		// Vertical swipe with horizontal jitter scrolls List only.
		beforeX := shelf.X()
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
		tt.SendScroll(p, ScrollEvent{DX: -2, DY: 30, Precise: true, Phase: ScrollMoved})
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
		if shelf.X() != beforeX {
			t.Errorf("shelf.X moved from %v to %v during vertical swipe", beforeX, shelf.X())
		}
		if y := listOffset(tt, list); y != 30 {
			t.Errorf("vertical List offset = %v, want 30", y)
		}
	})

	t.Run("vertical List inside ScrollX", func(t *testing.T) {
		outerX := NewScrollState()
		var list *ListElement[int, int]
		tt := NewTester(func() {
			Row().TrackScroll(outerX).Style(
				style.Width(200), style.Height(200),
				style.Overflow(style.ScrollX),
			).Children(func() {
				list = List(ints(30), self, func(int, ListRow) {
					Box().Style(style.Width(style.Fill), style.Height(40))
				}).RowHeight(40).Style(style.Width(200), style.Height(200), style.NoShrink(true), style.Padding(0))
				Box().Style(style.Width(400), style.Height(200), style.NoShrink(true))
			})
		}, 200, 200)
		defer tt.Close()
		tt.Frame()

		p := Point{100, 100}
		// Horizontal swipe skips inner vertical-only List and scrolls outer ScrollX.
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
		tt.SendScroll(p, ScrollEvent{DX: 25, DY: 2, Precise: true, Phase: ScrollMoved})
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
		if outerX.X() != 25 {
			t.Errorf("outer ScrollX = %v, want 25", outerX.X())
		}
		if y := listOffset(tt, list); y != 0 {
			t.Errorf("inner vertical List drifted to %v during horizontal swipe, want 0", y)
		}

		// Vertical swipe scrolls inner List and leaves outer ScrollX untouched.
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
		tt.SendScroll(p, ScrollEvent{DX: 2, DY: 30, Precise: true, Phase: ScrollMoved})
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
		if outerX.X() != 25 {
			t.Errorf("outer ScrollX moved to %v during vertical swipe, want 25", outerX.X())
		}
		if y := listOffset(tt, list); y != 30 {
			t.Errorf("inner vertical List offset = %v, want 30", y)
		}
	})

	t.Run("RowWidth List keeps horizontal scrolling", func(t *testing.T) {
		var list *ListElement[int, int]
		tt := NewTester(func() {
			list = List(ints(30), self, func(int, ListRow) {
				Box().Style(style.Width(600), style.Height(40), style.NoShrink(true))
			}).RowHeight(40).RowWidth(600).Style(style.Width(200), style.Height(200), style.Padding(0))
		}, 200, 200)
		defer tt.Close()
		tt.Frame()

		p := Point{100, 100}
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
		tt.SendScroll(p, ScrollEvent{DX: 50, DY: 2, Precise: true, Phase: ScrollMoved})
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
		if list.ScrollX() != 50 {
			t.Errorf("RowWidth List ScrollX = %v, want 50", list.ScrollX())
		}
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollBegan})
		tt.SendScroll(p, ScrollEvent{DX: 0, DY: 40, Precise: true, Phase: ScrollMoved})
		tt.SendScroll(p, ScrollEvent{Precise: true, Phase: ScrollEnded})
		if y := listOffset(tt, list); y != 40 {
			t.Errorf("RowWidth List vertical offset = %v, want 40", y)
		}
	})
}

// TestScrollAxisCustomOnScrollReceivesRawDeltas verifies that custom
// non-virtual OnScroll handlers still receive raw (dx, dy) untouched.
func TestScrollAxisCustomOnScrollReceivesRawDeltas(t *testing.T) {
	var got []ScrollEvent
	tt := NewTester(func() {
		ScrollView().Style(style.Width(200), style.Height(200)).Children(func() {
			Box().Style(style.Width(200), style.Height(100), style.NoShrink(true)).OnScroll(func(ev ScrollEvent) bool {
				got = append(got, ev)
				return true
			})
			Box().Style(style.Height(600), style.NoShrink(true))
		})
	}, 200, 200)
	defer tt.Close()
	tt.Frame()

	p := Point{100, 50}
	tt.SendScroll(p, ScrollEvent{DX: 2, DY: 20, Precise: true, Phase: ScrollBegan})
	tt.SendScroll(p, ScrollEvent{DX: 8, DY: 3, Precise: true, Phase: ScrollMoved})
	if len(got) != 2 || got[0].DX != 2 || got[0].DY != 20 || got[1].DX != 8 || got[1].DY != 3 {
		t.Errorf("custom OnScroll received %+v, want raw deltas (2,20) and (8,3)", got)
	}
}
