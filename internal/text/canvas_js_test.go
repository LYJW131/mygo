package text

import (
	"slices"
	"strconv"
	"strings"
	"syscall/js"
	"testing"
	"unicode/utf8"
)

// fakeCanvas has the canvas engine measure every character 10 DIPs wide,
// where no browser gives it a canvas, as Node.js.
func fakeCanvas(t *testing.T) {
	g := js.Global()
	if !g.Get("document").IsUndefined() || !g.Get("OffscreenCanvas").IsUndefined() {
		return
	}
	measure := js.FuncOf(func(this js.Value, args []js.Value) any {
		return map[string]any{
			"width":                    10 * utf8.RuneCountInString(args[0].String()),
			"fontBoundingBoxAscent":    8,
			"fontBoundingBoxDescent":   2,
			"actualBoundingBoxAscent":  5,
			"actualBoundingBoxDescent": 2,
			"actualBoundingBoxLeft":    0,
			"actualBoundingBoxRight":   10,
		}
	})
	getContext := js.FuncOf(func(this js.Value, args []js.Value) any {
		ctx := g.Get("Object").New()
		ctx.Set("measureText", measure)
		return ctx
	})
	canvas := js.FuncOf(func(this js.Value, args []js.Value) any {
		c := g.Get("Object").New()
		c.Set("getContext", getContext)
		return c
	})
	g.Set("OffscreenCanvas", canvas)
	t.Cleanup(func() {
		g.Delete("OffscreenCanvas")
		canvas.Release()
		getContext.Release()
		measure.Release()
	})
}

// The canvas engine breaks Korean between words (#1403).
func TestCanvasKeepAll(t *testing.T) {
	fakeCanvas(t)
	e := newCanvas()
	ends := func(text, lang string, width float32, wholeWords bool) []int {
		var out []int
		for _, l := range e.shape([]rune(text), Style{Size: 16, Lang: lang}, nil, width, false, wholeWords) {
			out = append(out, l.end)
		}
		return out
	}
	// Allow five syllables in the actual font. Only the Node stand-in
	// measures every syllable and space as 10 DIPs.
	width := e.measure(e.font(Style{Size: 16}), "가나다라마", false) + 0.5
	const text = "안녕하세요 반갑습니다 오늘은 날씨가 좋네요"
	for _, c := range []struct {
		text, lang string
		wholeWords bool
		want       []int
	}{
		{text, "ko", false, []int{6, 12, 16, 20, 23}},
		{text, "ko-KR", false, []int{6, 12, 16, 20, 23}},
		{text, "en", false, []int{6, 12, 17, 22, 23}},
		// A word longer than a line breaks within itself.
		{"가나 다라마바사아자 차", "ko", false, []int{3, 8, 12}},
		{"가나 다라마바사아자 차", "ko", true, []int{3, 11, 12}},
	} {
		if got := ends(c.text, c.lang, width, c.wholeWords); !slices.Equal(got, c.want) {
			t.Errorf("%q in %q, whole words %v: lines end at %v, want %v", c.text, c.lang, c.wholeWords, got, c.want)
		}
	}
}

// A bracket in a right-to-left run is drawn right to left, in which the
// browser mirrors it: "(ar)" in Arabic reads "(ar)", not ")ar(".
func TestCanvasMirrorsRightToLeft(t *testing.T) {
	fakeCanvas(t)
	e := newCanvas()
	drawn := func(text string, rtl bool) map[int]string {
		out := map[int]string{}
		for _, l := range e.shape([]rune(text), Style{Size: 16}, nil, 0, rtl, false) {
			for _, r := range l.runs {
				for _, g := range r.glyphs {
					out[g.Cluster] = e.glyphs.texts[g.ID]
				}
			}
		}
		return out
	}
	for _, c := range []struct {
		text string
		rtl  bool
		want map[int]string
	}{
		{"عربي (ar)", true, map[int]string{5: "⁧(⁩", 6: "a", 8: "⁧)⁩"}},
		{"(ar) عربي", false, map[int]string{0: "(", 1: "a", 3: ")"}},
	} {
		got := drawn(c.text, c.rtl)
		for k, want := range c.want {
			if got[k] != want {
				t.Errorf("%q, right to left %v: rune %d drawn as %q, want %q", c.text, c.rtl, k, got[k], want)
			}
		}
	}
}

// TestCanvasBreakAll checks that BreakAll breaks lines at grapheme boundaries
// on the browser canvas engine as on the desktop engines (#2786).
func TestCanvasBreakAll(t *testing.T) {
	fakeCanvas(t)
	s := newSystem()
	s.eng = newCanvas()
	s.UseBreakAll()
	style := Style{Family: "monospace", Size: 16}

	if got := texts(s.Layout(Params{Text: "ab cdef", Style: style, Width: 50})); !slices.Equal(got, []string{"ab ", "cdef"}) {
		t.Errorf("without BreakAll: %q", got)
	}
	l := s.Layout(Params{Text: "ab cdef", Style: style, Width: 50, BreakAll: true})
	if got := texts(l); !slices.Equal(got, []string{"ab cd", "ef"}) {
		t.Errorf("with BreakAll: %q, want [\"ab cd\" \"ef\"]", got)
	}
	checkLines(t, l)

	// Emoji and combining marks stay whole even at width 1.
	graphemes := []string{"e\u0301", "👩‍👩‍👧", "x", "🇯🇵", "👍🏽", "a\u0308\u0323"}
	l = s.Layout(Params{Text: strings.Join(graphemes, ""), Style: style, Width: 1, BreakAll: true})
	if got := texts(l); !slices.Equal(got, graphemes) {
		t.Errorf("graphemes at width 1: %q, want %q", got, graphemes)
	}
	checkLines(t, l)

	// Korean words break between syllables under BreakAll.
	ko := Style{Size: 16, Lang: "ko"}
	width := s.Layout(Params{Text: "가나 다라", Style: ko}).Width + 0.5
	l = s.Layout(Params{Text: "가나 다라마바", Style: ko, Width: width, BreakAll: true})
	if got := texts(l); !slices.Equal(got, []string{"가나 다라", "마바"}) {
		t.Errorf("Korean with BreakAll: %q", got)
	}
	checkLines(t, l)

	// Arabic (shaped whole-word in clusterEngine) still breaks at grapheme boundaries.
	l = s.Layout(Params{Text: "مرحبا", Style: style, Width: 30, BreakAll: true})
	if got := texts(l); !slices.Equal(got, []string{"مرح", "با"}) {
		t.Errorf("Arabic with BreakAll: %q, want [\"مرح\" \"با\"]", got)
	}
	checkLines(t, l)
}

// An enlarged glyph grows the scratch canvas. Resizing resets the canvas
// state, including fontKerning. The next measurement must still honor
// the requested kerning even if it matches the previous setting.
func TestCanvasKerningAfterResize(t *testing.T) {
	g := js.Global()
	mock := g.Get("document").IsUndefined() && g.Get("OffscreenCanvas").IsUndefined()
	fakeCanvas(t)
	e := newCanvas()
	if mock {
		// Node has no canvas. A resize resets the drawing state even
		// when the new dimensions are the same.
		reset := js.FuncOf(func(js.Value, []js.Value) any {
			e.ctx.Set("fontKerning", "auto")
			return nil
		})
		defer reset.Release()
		for _, key := range []string{"width", "height"} {
			g.Get("Object").Call("defineProperty", e.canvas, key, map[string]any{"set": reset})
		}
		e.ctx.Set("fontKerning", "auto")
		noop := js.FuncOf(func(js.Value, []js.Value) any { return nil })
		defer noop.Release()
		for _, name := range []string{"clearRect", "setTransform", "fillText"} {
			e.ctx.Set(name, noop)
		}
		pixels := js.FuncOf(func(_ js.Value, args []js.Value) any {
			return map[string]any{"data": g.Get("Uint8ClampedArray").New(4 * args[2].Int() * args[3].Int())}
		})
		defer pixels.Release()
		e.ctx.Set("getImageData", pixels)
	}
	if e.ctx.Get("fontKerning").IsUndefined() {
		t.Skip("browser has no fontKerning")
	}
	f := e.font(Style{Size: 24})
	e.measure(f, "VA", true)
	e.glyph(f, e.glyphID("W", textRun{}), 8, 0, 0, false)
	if e.w <= 64 && e.h <= 64 {
		t.Fatal("glyph did not grow the canvas")
	}
	e.measure(f, "TA", true)
	if got := e.ctx.Get("fontKerning").String(); got != "none" {
		t.Fatalf("next measurement after resize used %q kerning", got)
	}
}

// Two words with a common prefix still have different pen positions.
// Compare them with the context's own measurements, counting only the
// calls made by the engine.
func TestCanvasSharedWidths(t *testing.T) {
	fakeCanvas(t)
	e := newCanvas()
	f := e.font(Style{Size: 24})
	ctx := e.ctx
	original := ctx.Get("measureText")
	calls := 0
	measure := js.FuncOf(func(_ js.Value, args []js.Value) any {
		calls++
		return original.Call("call", ctx, args[0])
	})
	defer measure.Release()
	ctx.Set("measureText", measure)
	width := func(text string) float32 {
		return float32(original.Call("call", ctx, text).Get("width").Float())
	}
	for _, word := range []string{"AVA", "AVB"} {
		c := e.measureClusters(nil, []rune(word), []int{0, 1, 2, 3}, f, 0, false, 0)
		x := width("AV") - width("V")
		y := width(word) - width(word[2:])
		if c[0].advance != x || c[1].advance != y-x || c[2].advance != width(word)-y {
			t.Fatalf("wrong advances for %q: %+v", word, c)
		}
	}
	if calls != 6 { // AVA, AV, V, A, AVB, B
		t.Errorf("measureText called %d times, want 6", calls)
	}
}

func TestCanvasWidthChanges(t *testing.T) {
	fakeCanvas(t)
	s := newSystem()
	e := newCanvas()
	s.eng = e
	s.hearFontLoads()
	large := e.font(Style{Size: 24})
	f := e.font(Style{Size: 12})
	font := e.ctx.Get("font").String()
	calls := 0
	measure := js.FuncOf(func(js.Value, []js.Value) any {
		calls++
		return map[string]any{"width": calls}
	})
	defer measure.Release()
	e.ctx.Set("measureText", measure)
	if e.measure(f, "AV", false) != 1 || e.measure(f, "AV", true) != 2 || e.measure(large, "AV", true) != 3 {
		t.Fatal("shared widths across fonts or kerning modes")
	}
	if e.measure(f, "AV", false) != 1 || calls != 3 {
		t.Fatal("measured the same text twice")
	}
	// Glyphs are drawn with this context, even after a cache hit.
	if e.ctx.Get("font").String() != font || e.ctx.Get("fontKerning").String() != "normal" {
		t.Fatal("cache hit left the previous font or kerning on the canvas")
	}
	e.loaded()
	if e.measure(f, "AV", false) != 4 {
		t.Fatal("kept a fallback width after the font loaded")
	}
}

func TestCanvasWidthBudget(t *testing.T) {
	fakeCanvas(t)
	e := newCanvas()
	f := e.font(Style{})
	e.measure(f, strings.Repeat("字", 9), false)
	if len(e.widths) != 0 {
		t.Fatal("cached more than 24 bytes of text")
	}
	e.measure(f, strings.Repeat("字", 8), false)
	if len(e.widths) != 1 {
		t.Fatal("did not cache a 24-byte prefix")
	}
	for i := range 1 << 13 {
		e.measure(f, strconv.Itoa(i), false)
	}
	if len(e.widths) != 1 {
		t.Fatalf("kept %d widths after reaching the limit", len(e.widths))
	}
}

// Exercise both loaders with the same browser and fonts. A large glyph
// grows the canvas between two ordinary ones, resetting its drawing state.
func TestCanvasGlyphPixels(t *testing.T) {
	if js.Global().Get("document").IsUndefined() && js.Global().Get("OffscreenCanvas").IsUndefined() {
		t.Skip("needs a browser canvas")
	}
	fast, plain := newCanvas(), newCanvas()
	if fast.glyphPixels.Type() != js.TypeFunction {
		t.Skip("needs the MyGo loader")
	}
	plain.glyphMask = js.Undefined()
	plain.glyphPixels = js.Undefined()
	for _, scale := range []float32{1, 1.25, 1.5, 2, 8, 2} {
		for i, text := range []string{"j", "旅", "🙂", "A\u0308", "مرحبا"} {
			draw := func(e *canvasEngine) bitmap {
				f := e.font(Style{Size: 19, Italic: i == 0})
				e.measure(f, text, i%2 == 0)
				return e.glyph(f, e.glyphID(text, textRun{}), scale, .25, Shade(i), false)
			}
			got, want := draw(fast), draw(plain)
			if got.left != want.left || got.top != want.top || got.w != want.w || got.h != want.h || got.color != want.color || !slices.Equal(got.pix, want.pix) {
				t.Fatalf("%q at scale %g: loader changed the glyph", text, scale)
			}
		}
	}
}

// The fast path passes single code points, including supplementary ones,
// as numbers. Clusters, whole words and empty strings stay strings.
func TestCanvasMeasureWidth(t *testing.T) {
	fakeCanvas(t)
	fast, plain := newCanvas(), newCanvas()
	if fast.measureWidth.Type() != js.TypeFunction {
		t.Skip("needs the MyGo loader")
	}
	plain.measureWidth = js.Undefined()
	for i, style := range []Style{{Size: 12}, {Size: 22, Italic: true}, {Size: 12}} {
		f, ref := fast.font(style), plain.font(style)
		for _, text := range []string{"", "0", "旅", "𝄞", "A\u0308", "AV", "مرحبا", "👨‍👧", "\uFEFF"} {
			noKern := i == 1
			if got, want := fast.measure(f, text, noKern), plain.measure(ref, text, noKern); got != want {
				t.Errorf("width of %q: got %g, want %g", text, got, want)
			}
		}
		if fast.ctx.Get("font").String() != plain.ctx.Get("font").String() || fast.ctx.Get("fontKerning").String() != plain.ctx.Get("fontKerning").String() {
			t.Fatal("changed font or kerning")
		}
	}
}

// The ink on the first and last rows can be one pixel wide. Transparent
// margins and gaps are cropped without changing faint or colored edges.
func TestCanvasBitmapInk(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		red, alpha byte
		colored    bool
	}{
		{255, 32, false}, {105, 33, false}, {169, 255, false}, {104, 33, true}, {170, 255, true},
	} {
		var px [5 * 5 * 4]byte
		copy(px[4*(1*5+3):], []byte{137, 137, 137, 1})
		copy(px[4*(3*5+1):], []byte{c.red, 137, 137, c.alpha})
		got := canvasBitmap(-4, -7, 5, 5, 137, px[:])
		if got.left != -3 || got.top != -6 || got.w != 3 || got.h != 3 || got.color != c.colored {
			t.Fatalf("red %d alpha %d: %+v", c.red, c.alpha, got)
		}
		want := []byte{0, 0, 1, 0, 0, 0, c.alpha, 0, 0}
		if c.colored {
			want = make([]byte, 3*3*4)
			copy(want[8:], []byte{1, 1, 1, 1})
			if c.alpha == 33 {
				copy(want[24:], []byte{13, 18, 18, 33})
			} else {
				copy(want[24:], []byte{170, 137, 137, 255})
			}
		}
		if !slices.Equal(got.pix, want) {
			t.Errorf("red %d alpha %d: got %v, want %v", c.red, c.alpha, got.pix, want)
		}
	}
}
