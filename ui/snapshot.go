package ui

import (
	"slices"

	"github.com/egoist/mygo/internal/scene"
)

// sceneRange marks the ops and glyphs contributed by an unrecorded overlay
// layer within a painted scene so scene snapshots can omit them without
// re-indexing the remaining ops.
type sceneRange struct {
	opA, opB int
	glA, glB int
}

// Snapshot returns a self-contained vector scene bitmap of the window's most
// recently painted frame, omitting any OverlayUnrecorded layers. Renderers
// (Metal, Vulkan, D3D11, OpenGL/WebGL, and CPU raster) draw the returned
// Bitmap natively from its cloned display list at full display resolution
// without CPU rasterization or PNG encoding, and automatically reclaim its
// transient GPU texture when it is no longer shown.
//
// Snapshot never re-enters layout or painting, so it is safe to call from
// event handlers and frame callbacks. It returns nil before the first frame
// has been painted, while painting is in progress, after the window closes,
// or if shared glyph atlases were repacked since the last frame.
func (c *Context) Snapshot() *Bitmap {
	if c == nil || c.e == nil {
		return nil
	}
	e := c.e
	if e.closed || e.painting || e.prev == nil || e.prev.Width <= 0 || e.prev.Height <= 0 {
		return nil
	}
	if e.atlasesMoved() {
		return nil
	}
	return snapshotScene(e.prev, e.prevUnrecorded)
}

// SnapshotNext delivers a self-contained vector scene bitmap of the next
// painted frame (or the current frame when called before paint, such as from
// OnFrame) to fn right after the frame presents. Any OverlayUnrecorded layers
// are omitted from the snapshot while still rendering normally on screen.
//
// Multiple calls before the same paint share one cloned snapshot.
func (c *Context) SnapshotNext(fn func(*Bitmap)) {
	if c == nil || c.e == nil || fn == nil {
		return
	}
	e := c.e
	if e.closed {
		return
	}
	e.snapNext = append(e.snapNext, fn)
	if !e.inFrame {
		e.wake()
	}
}

// snapshotScene clones src into a standalone transient canvas Bitmap whose
// glyphs are copied into owned atlases (scene.Scene.Own) and whose nested
// effect/blur canvases are cloned recursively so later frames cannot mutate
// them. Ops and glyphs in skip are omitted.
func snapshotScene(src *scene.Scene, skip []sceneRange) *Bitmap {
	if src == nil || src.Width <= 0 || src.Height <= 0 {
		return nil
	}
	cache := map[*scene.Image]*scene.Image{}
	cloned := cloneScene(src, skip, cache)
	if cloned == nil {
		return nil
	}
	img := scene.NewCanvas(cloned.Width, cloned.Height)
	img.Transient = true
	img.Scene = cloned
	return &Bitmap{img: img, w: cloned.Width, h: cloned.Height}
}

func cloneScene(src *scene.Scene, skip []sceneRange, cache map[*scene.Image]*scene.Image) *scene.Scene {
	if src == nil || src.Width <= 0 || src.Height <= 0 {
		return nil
	}
	dst := &scene.Scene{
		Width:      src.Width,
		Height:     src.Height,
		Scale:      src.Scale,
		Zoom:       src.Zoom,
		Clear:      src.Clear,
		Background: src.Background,
		Text:       src.Text,
		MaskAtlas:  src.MaskAtlas,
		ColorAtlas: src.ColorAtlas,
		Drawn:      src.Drawn,
		Frame:      scene.NewFrame(),
	}

	if len(skip) == 0 {
		dst.Ops = slices.Clone(src.Ops)
	} else {
		n := len(src.Ops)
		for _, r := range skip {
			if r.opB > r.opA {
				n -= min(r.opB, len(src.Ops)) - max(r.opA, 0)
			}
		}
		dst.Ops = make([]scene.Op, 0, max(n, 0))
		pos := 0
		for _, r := range skip {
			a := max(r.opA, pos)
			b := min(r.opB, len(src.Ops))
			if a > pos {
				dst.Ops = append(dst.Ops, src.Ops[pos:a]...)
			}
			if b > pos {
				pos = b
			}
		}
		if pos < len(src.Ops) {
			dst.Ops = append(dst.Ops, src.Ops[pos:]...)
		}
	}

	for i := range dst.Ops {
		if img := dst.Ops[i].Image; img != nil && img.Scene != nil {
			dst.Ops[i].Image = cloneCanvasImage(img, cache)
		}
	}

	dst.Glyphs = slices.Clone(src.Glyphs)
	for _, r := range skip {
		a := max(r.glA, 0)
		b := min(r.glB, len(dst.Glyphs))
		if b > a {
			clear(dst.Glyphs[a:b])
		}
	}

	dst.Stops = slices.Clone(src.Stops)
	dst.Words = slices.Clone(src.Words)
	dst.Wide = slices.Clone(src.Wide)
	if len(src.Effects) > 0 {
		dst.Effects = slices.Clone(src.Effects)
		for i := range dst.Effects {
			for j, img := range dst.Effects[i].Images {
				if img != nil && img.Scene != nil {
					dst.Effects[i].Images[j] = cloneCanvasImage(img, cache)
				}
			}
		}
	}

	// Copy only the glyphs referenced by this frame into self-contained atlases
	// so future atlas repacks or transient mask clears never affect playback.
	var owned scene.Owned
	dst.Own(&owned)
	return dst
}

func cloneCanvasImage(orig *scene.Image, cache map[*scene.Image]*scene.Image) *scene.Image {
	if c, ok := cache[orig]; ok {
		return c
	}
	w, h := orig.W, orig.H
	if w <= 0 {
		w = orig.Scene.Width
	}
	if h <= 0 {
		h = orig.Scene.Height
	}
	c := scene.NewCanvas(max(w, 1), max(h, 1))
	c.Transient = true
	// Register before recursing to guard against unexpected self-references.
	cache[orig] = c
	if cloned := cloneScene(orig.Scene, nil, cache); cloned != nil {
		c.Scene = cloned
	}
	return c
}
