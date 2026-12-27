package ui

// ScrollLayout describes the viewport, physical offset from the top left,
// and scroll limits of a scroll container or List in DIPs.
type ScrollLayout struct {
	Width, Height    float32
	X, Y, MaxX, MaxY float32
}

type scrollLayouts map[Element]*Signal[ScrollLayout]

// Layout has applied wheel and ScrollTo requests, clamped offsets,
// positioned virtual rows, and revealed the focused element.
func (views scrollLayouts) syncScrollLayout(e *engine) {
	for el, signal := range views {
		id := el.node()
		if id == 0 {
			delete(views, el)
			continue
		}
		x, y, mx, my, _ := e.scrollLimits(id)
		n := e.n(id)
		current := ScrollLayout{n.w, n.h, x, y, mx, my}
		if current != signal.Peek() {
			e.handle(func() { signal.Set(current) })
		}
	}
	if len(views) == 0 {
		e.scrollLayouts = nil
	}
}

// ScrollLayout returns the scroll geometry for paint-only decorations,
// such as fades over the ends of a list. It updates after layout and
// before painting, including the first frame and a restored ScrollTo.
// Bind only paint properties to it. For changes to layout or scrolling,
// use TrackScroll and read the last presented frame from ScrollState.
func (el Element) ScrollLayout() Reader[ScrollLayout] {
	if !el.Valid() {
		return NewSignal(ScrollLayout{})
	}
	e := el.c.e
	views, _ := e.scrollLayouts.(scrollLayouts)
	if views == nil {
		views = make(scrollLayouts)
		e.scrollLayouts = views
	}
	if signal := views[el]; signal != nil {
		return signal
	}
	signal := NewSignal(ScrollLayout{})
	views[el] = signal
	e.mark(el.id, dirtyRedraw)
	return signal
}
