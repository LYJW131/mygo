package ui

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/style"
)

// An icon shown in one frame keeps its picture in the next, whose new
// icon takes the room in the atlas the first frame's masks had for it
// alone: the frame after one that drew such masks paints anew.
func TestIconKeepsItsMask(t *testing.T) {
	svg := func(shape string) *SVG {
		return MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">` + shape + `</svg>`))
	}
	plus, ring := svg(`<path d="M12 3v18M3 12h18"/>`), svg(`<circle cx="12" cy="12" r="8"/>`)
	more := NewSignal(false)
	tt := NewTester(func() {
		Row().Style(style.Gap(8), style.Padding(8)).Children(func() {
			Icon(plus).Label("plus").Style(style.Width(24), style.Height(24))
			Show(more, func() { Icon(ring).Style(style.Width(24), style.Height(24)) })
		})
	}, 200, 60)
	r := box(t, tt, "plus")
	pixels := func() []byte {
		img := tt.Image()
		var b []byte
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			o := img.PixOffset(int(r.X), y)
			b = append(b, img.Pix[o:o+int(r.W)*4]...)
		}
		return b
	}
	first := pixels()
	more.Set(true)
	tt.Frame()
	if !bytes.Equal(pixels(), first) {
		t.Error("the icon changed when another showed")
	}
	tt.Frame()
	if !bytes.Equal(pixels(), first) {
		t.Error("the icon changed in the frame after")
	}
}

// TestEffectLayerIconKeepsItsMask is TestIconKeepsItsMask for an icon inside
// an Element.Effect layer: when the layer's first paint allocates transient
// atlas masks, the next frame must redraw the layer so those masks promote to
// lasting atlas storage rather than letting new transient masks overwrite them.
func TestEffectLayerIconKeepsItsMask(t *testing.T) {
	svg := func(shape string) *SVG {
		return MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">` + shape + `</svg>`))
	}
	plus, ring := svg(`<path d="M12 3v18M3 12h18"/>`), svg(`<circle cx="12" cy="12" r="8"/>`)
	more := NewSignal(false)
	var layerEl Element
	tt := NewTester(func() {
		Row().Style(style.Gap(8), style.Padding(8)).Children(func() {
			layerEl = Row().Effect(imageEffect{}).Children(func() {
				Icon(plus).Label("plus").Style(style.Width(24), style.Height(24))
			})
			Show(more, func() { Icon(ring).Style(style.Width(24), style.Height(24)) })
		})
	}, 200, 60)
	r := box(t, tt, "plus")
	pixels := func() []byte {
		img := tt.Image()
		var b []byte
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			o := img.PixOffset(int(r.X), y)
			b = append(b, img.Pix[o:o+int(r.W)*4]...)
		}
		return b
	}
	first := pixels()
	st := layerOf(tt, layerEl)
	if st == nil || st.img == nil {
		t.Fatal("missing effect layer")
	}
	more.Set(true)
	// Simulate a GPU renderer whose transient layer texture is re-rasterized
	// from st.img.Scene on the following frame.
	st.img.Pix, st.img.PixVersion = nil, 0
	tt.Frame()
	if !bytes.Equal(pixels(), first) {
		t.Error("the icon inside Effect layer changed when another showed")
	}
	st.img.Pix, st.img.PixVersion = nil, 0
	tt.Frame()
	if !bytes.Equal(pixels(), first) {
		t.Error("the icon inside Effect layer changed in the frame after")
	}
}
