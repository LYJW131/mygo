package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/internal/platform"
)

// engine-level element query and hit-test helpers shared by Tester and Recorder.

func (e *engine) find(s string) nodeID {
	var found nodeID
	e.walkLabeled(s, func(id nodeID) bool { found = id; return true })
	return found
}

func (e *engine) findAll(s string) []nodeID {
	var out []nodeID
	e.walkLabeled(s, func(id nodeID) bool { out = append(out, id); return false })
	return out
}

func (e *engine) walkLabeled(s string, fn func(nodeID) bool) {
	var walk func(nodeID) bool
	walk = func(id nodeID) bool {
		n := e.n(id)
		if n.flags&(flagHidden|flagExiting) != 0 && !e.runShown(id) {
			return false
		}
		if x := e.ext[id]; x != nil && x.label == s || (n.kind == kindText || n.kind == kindRun) && e.texts[id] == s ||
			n.kind == kindRun && x != nil && x.more.run != nil && x.more.run.spans && runSpansMatch(x.more.run.list, s) {
			if fn(id) {
				return true
			}
		}
		for c := n.first; c != 0; c = e.n(c).next {
			if walk(c) {
				return true
			}
		}
		return false
	}
	// The layers on top first: what shows above is what a user reaches.
	for i := len(e.layers) - 1; i >= 0; i-- {
		if walk(e.layers[i].root) {
			return
		}
	}
	walk(e.root)
}

func (e *engine) reachable(r Rect) bool {
	c := r.Center()
	return r.W > 0 && r.H > 0 && c.X >= 0 && c.Y >= 0 && c.X < e.width && c.Y < e.height
}

func (e *engine) webViewAt(p Point) *webElem {
	w, ok := e.web.(*webViews)
	if !ok {
		return nil
	}
	for i, pl := range slices.Backward(w.placed) {
		if i < len(w.shown) && pl.At(float64(p.X), float64(p.Y)) {
			return w.shown[i]
		}
	}
	return nil
}

func (e *engine) pageTakes(id nodeID, r Rect) (taken, own bool) {
	w := e.webViewAt(e.windowPoint(r.Center()))
	if w == nil {
		return false, false
	}
	return true, e.inside(id, w.id) || e.inside(w.id, id)
}

func (e *engine) clickTarget(s string) (nodeID, error) {
	ids := e.findAll(s)
	if len(ids) == 0 {
		return 0, fmt.Errorf("ui: no element labeled %q among %q", s, e.shownTexts())
	}
	var plain nodeID
	var miss clickMiss
	for _, id := range ids {
		r := e.shownBox(id)
		if !e.reachable(r) {
			miss |= e.unreachableMiss(id, r)
			continue
		}
		if taken, own := e.pageTakes(id, r); taken {
			if own {
				return id, nil
			}
			miss |= missCovered
			continue
		}
		if _, under := e.hitUnder(r.Center()); under != 0 {
			if bar, _, _ := e.barAt(under, r.Center()); bar != 0 {
				miss |= missScrollbar
				continue
			}
		}
		h := e.hit(r.Center())
		e.hitScroller = 0
		want, got := e.pressTarget(id), e.pressTarget(h)
		if e.n(id).kind == kindRun && h != 0 && h == e.paraOf(e.n(id).parent) {
			got = want
		}
		if want != 0 && got == want {
			return id, nil
		}
		if want == 0 && got == 0 && plain == 0 {
			plain = id
		}
		if m := e.clipMiss(id, r.Center()); m != 0 {
			miss |= m
		} else {
			miss |= missCovered
		}
	}
	if plain != 0 {
		return plain, nil
	}
	return 0, fmt.Errorf("ui: no element labeled %q takes a click at its middle: %s", s, miss)
}

func (e *engine) rightClickTarget(s string) (nodeID, error) {
	ids := e.findAll(s)
	if len(ids) == 0 {
		return 0, fmt.Errorf("ui: no element labeled %q among %q", s, e.shownTexts())
	}
	var miss clickMiss
	for _, id := range ids {
		r := e.shownBox(id)
		if !e.reachable(r) {
			miss |= e.unreachableMiss(id, r)
			continue
		}
		if taken, own := e.pageTakes(id, r); taken {
			if own {
				return id, nil
			}
			miss |= missCovered
			continue
		}
		d := e.deepHit(r.Center())
		e.hitScroller = 0
		want, got := e.menuOwner(id), e.menuOwner(d)
		if e.n(id).kind == kindRun && got != 0 && got == e.menuOwner(e.paraOf(e.n(id).parent)) {
			got = want
		}
		switch {
		case got == 0 && want == 0:
			if c, err := e.clickTarget(s); err == nil && c == id {
				return id, nil
			}
		case got == want:
			return id, nil
		case want == 0 && e.inside(d, id) && e.pressTarget(d) == e.pressTarget(id):
			return id, nil
		}
		if m := e.clipMiss(id, r.Center()); m != 0 {
			miss |= m
		} else {
			miss |= missCovered
		}
	}
	return 0, fmt.Errorf("ui: no element labeled %q opens its own menu at its middle: %s", s, miss)
}

func (e *engine) shownTexts() []string {
	var out []string
	var walk func(nodeID)
	walk = func(id nodeID) {
		n := e.n(id)
		if n.flags&(flagHidden|flagExiting) != 0 {
			return
		}
		if x := e.ext[id]; x != nil {
			if x.label != "" && !e.labelShown(id, x) {
				out = append(out, x.label)
			}
			if ed, ok := x.widget.(*textEdit); ok {
				if s := ed.shown(); s != "" {
					out = append(out, s)
				}
			}
		}
		if n.kind == kindText {
			out = append(out, e.texts[id])
		}
		for c := n.first; c != 0; c = e.n(c).next {
			walk(c)
		}
	}
	walk(e.root)
	for _, l := range e.layers {
		walk(l.root)
	}
	return out
}

func (e *engine) labelShown(id nodeID, x *nodeExt) bool {
	if _, ok := x.widget.(*textEdit); ok && !x.named {
		return true
	}
	var shown []string
	var walk func(nodeID)
	walk = func(id nodeID) {
		n := e.n(id)
		if n.flags&(flagHidden|flagExiting) != 0 {
			return
		}
		if n.kind == kindText && e.texts[id] != "" {
			shown = append(shown, e.texts[id])
		}
		for c := n.first; c != 0; c = e.n(c).next {
			walk(c)
		}
	}
	walk(id)
	return len(shown) > 0 && (x.label == strings.Join(shown, "") || x.label == strings.Join(shown, " "))
}

func composingKeyFor(in platform.TextInputState, mods Modifiers) bool {
	if !in.Active || in.NoInputMethod || in.Client == nil || platform.Modifiers(mods)&(platform.ModCtrl|platform.ModSuper) != 0 {
		return false
	}
	_, marked := in.Client.MarkedRange()
	return marked
}

// Recorder query, input, and appearance methods. Unlike Tester, these methods
// do not implicitly lay out or advance a frame; the caller drives frame times
// explicitly with Frame (or Composition.BeforeFrame in plugins/render).

func (r *Recorder) checkOpen() {
	if r.closed {
		panic("ui: Recorder used after Close")
	}
}

// Find returns the box of the element labeled or showing s, in the
// Recorder's DIPs, as last laid out.
func (r *Recorder) Find(s string) (Rect, bool) {
	r.checkOpen()
	var rect Rect
	var ok bool
	onGraph(func() {
		id := r.e.find(s)
		if id != 0 {
			rect, ok = r.e.windowRect(r.e.shownBox(id)), true
		}
	})
	return rect, ok
}

// FindAll returns the boxes of all shown elements labeled or showing s, in
// top-layer-first tree order, in the Recorder's DIPs.
func (r *Recorder) FindAll(s string) []Rect {
	r.checkOpen()
	var out []Rect
	onGraph(func() {
		ids := r.e.findAll(s)
		out = make([]Rect, 0, len(ids))
		for _, id := range ids {
			out = append(out, r.e.windowRect(r.e.shownBox(id)))
		}
	})
	return out
}

// Texts returns the texts the view shows and the labels of its elements.
func (r *Recorder) Texts() []string {
	r.checkOpen()
	var out []string
	onGraph(func() { out = r.e.shownTexts() })
	return out
}

// HasText reports whether the view shows a text or label containing s.
func (r *Recorder) HasText(s string) bool {
	for _, x := range r.Texts() {
		if strings.Contains(x, s) {
			return true
		}
	}
	return false
}

// HasExactText reports whether the view shows a text or label equal to s.
func (r *Recorder) HasExactText(s string) bool {
	return slices.Contains(r.Texts(), s)
}

// Checked reports whether the element labeled s is checked.
func (r *Recorder) Checked(s string) bool {
	r.checkOpen()
	var checked bool
	onGraph(func() {
		id := r.e.find(s)
		checked = id != 0 && r.e.n(id).state&stateChecked != 0
	})
	return checked
}

// Click clicks the middle of the element labeled or showing s and returns the
// DIP point clicked. It returns an error without sending events when no
// reachable element matches s.
func (r *Recorder) Click(s string) (Point, error) {
	r.checkOpen()
	var pt Point
	var err error
	onGraph(func() {
		id, targetErr := r.e.clickTarget(s)
		if targetErr != nil {
			err = targetErr
			return
		}
		pt = r.e.windowRect(r.e.shownBox(id)).Center()
		r.clickAtLocked(pt)
	})
	return pt, err
}

// ClickAt presses and releases the primary pointer button at p (in DIPs).
func (r *Recorder) ClickAt(p Point) {
	r.checkOpen()
	onGraph(func() { r.clickAtLocked(p) })
}

func (r *Recorder) clickAtLocked(p Point) {
	m := platform.Modifiers(r.held)
	r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(p.X), Y: float64(p.Y), Mods: m})
	r.e.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: float64(p.X), Y: float64(p.Y), Clicks: 1, Mods: m})
	r.e.event(platform.SurfaceEvent{Kind: platform.PointerUp, X: float64(p.X), Y: float64(p.Y), Mods: m})
}

// RightClick clicks the middle of the element labeled or showing s with the
// secondary button and returns the DIP point clicked.
func (r *Recorder) RightClick(s string) (Point, error) {
	r.checkOpen()
	var pt Point
	var err error
	onGraph(func() {
		id, targetErr := r.e.rightClickTarget(s)
		if targetErr != nil {
			err = targetErr
			return
		}
		pt = r.e.windowRect(r.e.shownBox(id)).Center()
		r.rightClickAtLocked(pt)
	})
	return pt, err
}

// RightClickAt presses and releases the secondary pointer button at p (in DIPs).
func (r *Recorder) RightClickAt(p Point) {
	r.checkOpen()
	onGraph(func() { r.rightClickAtLocked(p) })
}

func (r *Recorder) rightClickAtLocked(p Point) {
	r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(p.X), Y: float64(p.Y)})
	r.e.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: float64(p.X), Y: float64(p.Y), Button: 1, Clicks: 1})
	r.e.event(platform.SurfaceEvent{Kind: platform.PointerUp, X: float64(p.X), Y: float64(p.Y), Button: 1})
}

// Hover moves the pointer to the middle of the element labeled or showing s
// and returns the DIP point hovered.
func (r *Recorder) Hover(s string) (Point, error) {
	r.checkOpen()
	var pt Point
	var err error
	onGraph(func() {
		id := r.e.find(s)
		if id == 0 {
			err = fmt.Errorf("ui: no element labeled %q", s)
			return
		}
		pt = r.e.windowRect(r.e.shownBox(id)).Center()
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(pt.X), Y: float64(pt.Y), Mods: platform.Modifiers(r.held)})
	})
	return pt, err
}

// MoveTo moves the pointer to p (in DIPs).
func (r *Recorder) MoveTo(p Point) {
	r.checkOpen()
	onGraph(func() {
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(p.X), Y: float64(p.Y), Mods: platform.Modifiers(r.held)})
	})
}

// PressButton presses button at p (in DIPs) without releasing it.
func (r *Recorder) PressButton(p Point, button, clicks int) {
	r.checkOpen()
	onGraph(func() {
		m := platform.Modifiers(r.held)
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(p.X), Y: float64(p.Y), Mods: m})
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: float64(p.X), Y: float64(p.Y), Button: button, Clicks: max(clicks, 1), Mods: m})
	})
}

// ReleaseButton releases button at p (in DIPs).
func (r *Recorder) ReleaseButton(p Point, button int) {
	r.checkOpen()
	onGraph(func() {
		m := platform.Modifiers(r.held)
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerUp, X: float64(p.X), Y: float64(p.Y), Button: button, Mods: m})
	})
}

// HoldModifiers holds modifier keys for subsequent pointer events until
// HoldModifiers(0).
func (r *Recorder) HoldModifiers(mods Modifiers) {
	r.checkOpen()
	onGraph(func() {
		r.held = mods
		r.e.event(platform.SurfaceEvent{Kind: platform.ModifiersChanged, Mods: platform.Modifiers(mods)})
	})
}

// Drag presses at from, moves to to, and releases there (all in DIPs).
func (r *Recorder) Drag(from, to Point) {
	r.checkOpen()
	onGraph(func() {
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(from.X), Y: float64(from.Y)})
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: float64(from.X), Y: float64(from.Y), Clicks: 1})
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(to.X), Y: float64(to.Y)})
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerUp, X: float64(to.X), Y: float64(to.Y)})
	})
}

// Scroll scrolls by (dx, dy) DIPs at p, moving the pointer there first if needed.
func (r *Recorder) Scroll(p Point, dx, dy float32) {
	r.checkOpen()
	onGraph(func() {
		if !r.e.pointerIn || r.e.pointer != p {
			r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(p.X), Y: float64(p.Y), Mods: platform.Modifiers(r.held)})
		}
		r.e.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: float64(p.X), Y: float64(p.Y), DX: float64(dx), DY: float64(dy), Precise: true, Mods: platform.Modifiers(r.held)})
	})
}

// SendScroll scrolls at p with the detailed platform scroll event fields in ev.
func (r *Recorder) SendScroll(p Point, ev ScrollEvent) {
	r.checkOpen()
	onGraph(func() {
		if !r.e.pointerIn || r.e.pointer != p {
			r.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(p.X), Y: float64(p.Y), Mods: platform.Modifiers(ev.Mods)})
		}
		r.e.event(platform.SurfaceEvent{
			Kind: platform.PointerScroll, X: float64(p.X), Y: float64(p.Y),
			DX: float64(ev.DX), DY: float64(ev.DY),
			Precise: ev.Precise, Momentum: ev.Momentum,
			Phase: platform.ScrollPhase(ev.Phase), Mods: platform.Modifiers(ev.Mods),
		})
	})
}

// Key presses and releases key with mods.
func (r *Recorder) Key(mods Modifiers, key Key) {
	r.checkOpen()
	onGraph(func() {
		if !composingKeyFor(r.h.input, mods) {
			r.e.event(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.Key(key), Mods: platform.Modifiers(mods)})
			r.e.event(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.Key(key), Mods: platform.Modifiers(mods)})
		}
	})
}

// KeyDown presses key with mods without releasing it.
func (r *Recorder) KeyDown(mods Modifiers, key Key) {
	r.checkOpen()
	onGraph(func() {
		if !composingKeyFor(r.h.input, mods) {
			r.e.event(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.Key(key), Mods: platform.Modifiers(mods)})
		}
	})
}

// KeyUp releases key with mods.
func (r *Recorder) KeyUp(mods Modifiers, key Key) {
	r.checkOpen()
	onGraph(func() {
		r.e.event(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.Key(key), Mods: platform.Modifiers(mods)})
	})
}

// Type types s into the focused element.
func (r *Recorder) Type(s string) {
	r.checkOpen()
	onGraph(func() {
		r.e.event(platform.SurfaceEvent{Kind: platform.TextInput, Text: s})
	})
}

// Focus moves keyboard focus to the element labeled or showing s.
func (r *Recorder) Focus(s string) error {
	r.checkOpen()
	var err error
	onGraph(func() {
		id := r.e.find(s)
		if id == 0 {
			err = fmt.Errorf("ui: no element labeled %q", s)
			return
		}
		for id != 0 && r.e.n(id).flags&(flagFocusable|flagTextInput) == 0 {
			id = r.e.n(id).parent
		}
		if id == 0 {
			err = fmt.Errorf("ui: %q does not take the focus", s)
			return
		}
		r.e.setFocus(id, true)
	})
	return err
}

// SetDark switches the Recorder's system appearance between dark and light for
// subsequent frames without advancing a frame.
func (r *Recorder) SetDark(dark bool) {
	r.checkOpen()
	onGraph(func() {
		r.e.systemDark, r.e.systemDarkSet = dark, true
		if !r.e.themeSet {
			r.e.applySystemTheme(dark)
		}
	})
}
