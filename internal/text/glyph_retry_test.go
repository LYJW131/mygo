package text

import "testing"

// A text engine may reuse its pixels as soon as the next glyph is drawn.
type scratchEngine struct {
	squareEngine
	px [20 * 20 * 4]byte
}

func (e *scratchEngine) glyph(f *Font, id uint32, scale, dx float32, shade Shade, subpixel bool) bitmap {
	b := e.squareEngine.glyph(f, id, scale, dx, shade, subpixel)
	b.pix = e.px[:len(b.pix)]
	for i := range b.pix {
		b.pix[i] = byte(id%253 + 1)
	}
	return b
}

// A page that needs a larger atlas should query the platform once per
// glyph, including those that did not fit on the first paint.
func TestAtlasRetryReusesRasterizedGlyphs(t *testing.T) {
	t.Parallel()
	for _, color := range []bool{false, true} {
		s := newSystem()
		e := &scratchEngine{squareEngine: squareEngine{color: color}}
		s.eng = e
		f := e.font(Style{})
		const n = 300
		paintPage(s, f, 0, n)
		if e.drawn != n {
			t.Errorf("color %v: %d engine calls for %d glyphs", color, e.drawn, n)
		}
		a := s.MaskAtlas
		if color {
			a = s.ColorAtlas
		}
		for id := range uint32(n) {
			g := s.Glyph(f, id, 1, 0, 0, false, true)
			if !g.OK || a.Pix[(int(g.Y)*a.W+int(g.X))*a.BPP] != byte(id%253+1) {
				t.Fatalf("color %v: lost pixels for glyph %d", color, id)
			}
		}
	}
}

// An overflowing frame may be abandoned without any retry. It must not
// retain a whole large document or feed stale pixels to the next frame.
func TestAtlasRetryBoundedToFrame(t *testing.T) {
	t.Parallel()
	s := newSystem()
	e := &squareEngine{color: true}
	s.eng = e
	f := e.font(Style{})
	s.BeginFrame()
	for id := range uint32(1400) {
		s.Glyph(f, id, 1, 0, 0, false, true)
	}
	if !s.Full() || len(s.retryGlyphs) == 0 || len(s.retryGlyphs) >= len(s.outGlyphs) {
		t.Fatalf("kept %d of %d unplaced glyphs", len(s.retryGlyphs), len(s.outGlyphs))
	}
	if s.retryBytes > 512<<10 {
		t.Fatalf("retry storage grew to %d bytes", s.retryBytes)
	}
	s.EndFrame()
	if s.retryGlyphs != nil || s.retryBytes != 0 {
		t.Fatal("retry pixels survived EndFrame")
	}
	s.BeginFrame()
	drawn := e.drawn
	s.Glyph(f, 1, 1, 0, 0, false, true)
	if e.drawn != drawn+1 {
		t.Fatal("abandoned glyph was not rasterized again")
	}
	s.EndFrame()
}
