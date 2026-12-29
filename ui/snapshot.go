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
	return snapshotScene(e.prev, e.prevUnrecorded, e.spilledImages())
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

// spilledImages returns the set of mutable CPU path-spill images currently
// owned by e, or nil when none exist.
func (e *engine) spilledImages() map[*scene.Image]bool {
	if e == nil || e.paths == nil || len(e.paths.spill.layers) == 0 {
		return nil
	}
	out := make(map[*scene.Image]bool, len(e.paths.spill.layers))
	for _, l := range e.paths.spill.layers {
		if l != nil && l.img != nil {
			out[l.img] = true
		}
	}
	return out
}

// snapshotScene clones src into a standalone transient canvas Bitmap whose
// glyphs are copied into owned atlases (scene.Scene.Own), whose shader effect
// uniform/instance word slices are copied out of src.Words, and whose nested
// effect/blur canvases (and any mutable path-spill images) are cloned
// recursively so later frames cannot mutate them. Ops and glyphs in skip are
// omitted.
func snapshotScene(src *scene.Scene, skip []sceneRange, spilled map[*scene.Image]bool) *Bitmap {
	if src == nil || src.Width <= 0 || src.Height <= 0 {
		return nil
	}
	cache := map[*scene.Image]*scene.Image{}
	cloned := cloneScene(src, skip, cache, spilled)
	if cloned == nil {
		return nil
	}
	img := scene.NewCanvas(cloned.Width, cloned.Height)
	img.Transient = true
	img.Scene = cloned
	return &Bitmap{img: img, w: cloned.Width, h: cloned.Height}
}

func cloneScene(src *scene.Scene, skip []sceneRange, cache map[*scene.Image]*scene.Image, spilled map[*scene.Image]bool) *scene.Scene {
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
		op := &dst.Ops[i]
		if op.ImageIdx <= 0 {
			continue
		}
		img := src.ImageOf(op)
		if img == nil {
			op.ImageIdx = 0
			continue
		}
		if img.Scene != nil {
			img = cloneCanvasImage(img, cache, spilled)
		} else if spilled[img] {
			img = cloneRasterImage(img, cache)
		}
		dst.SetOpImage(op, img)
	}

	dst.Glyphs = slices.Clone(src.Glyphs)
	dst.GlyphTransforms = slices.Clone(src.GlyphTransforms)
	for _, r := range skip {
		a := max(r.glA, 0)
		b := min(r.glB, len(dst.Glyphs))
		if b > a {
			clear(dst.Glyphs[a:b])
		}
	}

	dst.Stops = slices.Clone(src.Stops)
	dst.Wide = slices.Clone(src.Wide)
	if len(src.Effects) > 0 {
		dst.Effects = slices.Clone(src.Effects)
		// EffectOp.Uniforms, WideUniforms, and Instances are sub-slices of
		// src.Words, which the next frame resets and overwrites in place.
		// Pack fresh copies into dst.Words so snapshots stay immutable.
		totalWords := 0
		for i := range dst.Effects {
			totalWords += len(dst.Effects[i].Uniforms) + len(dst.Effects[i].WideUniforms) + len(dst.Effects[i].Instances)
		}
		if totalWords > 0 {
			dst.Words = make([]uint32, 0, totalWords)
		}
		cloneWords := func(w []uint32) []uint32 {
			if w == nil {
				return nil
			}
			at := len(dst.Words)
			dst.Words = append(dst.Words, w...)
			return dst.Words[at : at+len(w) : at+len(w)]
		}
		for i := range dst.Effects {
			fx := &dst.Effects[i]
			fx.Uniforms = cloneWords(fx.Uniforms)
			fx.WideUniforms = cloneWords(fx.WideUniforms)
			fx.Instances = cloneWords(fx.Instances)
			for j, img := range fx.Images {
				if img == nil {
					continue
				}
				if img.Scene != nil {
					fx.Images[j] = cloneCanvasImage(img, cache, spilled)
				} else if spilled[img] {
					fx.Images[j] = cloneRasterImage(img, cache)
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

func cloneCanvasImage(orig *scene.Image, cache map[*scene.Image]*scene.Image, spilled map[*scene.Image]bool) *scene.Image {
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
	if cloned := cloneScene(orig.Scene, nil, cache, spilled); cloned != nil {
		c.Scene = cloned
	}
	return c
}

func cloneRasterImage(orig *scene.Image, cache map[*scene.Image]*scene.Image) *scene.Image {
	if c, ok := cache[orig]; ok {
		return c
	}
	c := scene.NewImageRGBA(orig.W, orig.H, slices.Clone(orig.Pixels()))
	c.Transient = true
	cache[orig] = c
	return c
}
