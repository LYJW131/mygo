//go:build linux && !android && (amd64 || arm64 || loong64)

package text

// Pango's short printable ASCII strings (including numbers), put together from
// their characters (ascii.go).

// pangoStyleKey identifies the font and shaping parameters Pango uses for a
// style without letter spacing or tabs.
type pangoStyleKey struct {
	family   string
	size     float32
	weight   int
	italic   bool
	lang     string
	features string
}

func styleKey(style Style) pangoStyleKey {
	return pangoStyleKey{style.Family, style.FontSize(), style.weight(), style.Italic, style.Lang, style.Features}
}

func mayBeLinuxASCII(text []rune, style Style, spans []Span, rtl bool) bool {
	n := len(text)
	if n == 0 || n > maxASCII || rtl || len(spans) > 0 || style.LetterSpacing != 0 || style.tabStop > 0 {
		return false
	}
	if style.Features != "" && style.Features != "tnum" {
		return false
	}
	for _, r := range text {
		if r < asciiFirst || r > asciiLast {
			return false
		}
	}
	return !languageShapes(text, style.Lang)
}

func (e *pangoEngine) asciiOf(key pangoStyleKey) *asciiFont {
	f := e.ascii[key]
	if f == nil {
		f = &asciiFont{}
		e.ascii[key] = f
	}
	return f
}

// asciiColdCost counts how many Pango calls f.measure would make to populate
// missing glyphs and kerning pairs for text.
func (f *asciiFont) coldCost(text []rune) int {
	cost := 0
	for i, r := range text {
		a := uint8(r - asciiFirst)
		if !f.glyphs[a].known {
			cost++
		}
		if i+1 < len(text) {
			b := uint8(text[i+1] - asciiFirst)
			if row := f.pairs[a]; row == nil || !row[b].known {
				cost++
			}
		}
	}
	return cost
}

// harvestASCII learns single-glyph metrics (from the final unkerned character)
// and adjacent pair advances from a single real Pango layout, avoiding O(len)
// cold Pango probe calls on unseen strings.
func (f *asciiFont) harvest(text []rune, shaped []shapedLine) {
	run := oneRun(shaped)
	n := len(text)
	if run == nil || len(run.glyphs) != n || run.font == nil {
		return
	}
	gs := run.glyphs
	for i := range n {
		if gs[i].Cluster != i || gs[i].Y != 0 || gs[i].RTL || gs[i].Font != run.font {
			return
		}
	}
	if last := gs[n-1]; last.Advance >= 0 {
		a := uint8(text[n-1] - asciiFirst)
		if !f.glyphs[a].known {
			f.glyphs[a] = numberGlyph{font: last.Font, id: last.ID, advance: last.Advance, known: true, usable: true}
		}
	}
	for i := 0; i+1 < n; i++ {
		dx := float64(gs[i+1].X - (gs[i].X + gs[i].Advance))
		if dx < -numberTolerance || dx > numberTolerance {
			continue
		}
		a := uint8(text[i] - asciiFirst)
		b := uint8(text[i+1] - asciiFirst)
		row := f.pairs[a]
		if row == nil {
			row = new([asciiCount]numberPair)
			f.pairs[a] = row
		}
		if !row[b].known {
			row[b] = numberPair{advance: gs[i].Advance, known: true, usable: true}
		}
	}
}

// shapeASCII puts a short printable ASCII string together from cached character
// and pair metrics, or returns nil for Pango to shape it.
func (e *pangoEngine) shapeASCII(text []rune, style Style, spans []Span, width float32, rtl bool) []shapedLine {
	if !mayBeLinuxASCII(text, style, spans, rtl) {
		return nil
	}
	f := e.asciiOf(styleKey(style))
	if f.disagreed {
		return nil
	}
	// If shaping from scratch would require >2 individual Pango probe calls,
	// shape the string once with Pango and harvest its pair/glyph metrics
	// instead of exploding a cold string into O(len) Pango calls.
	if f.coldCost(text) > 2 {
		if width > 0 && text[len(text)-1] == ' ' {
			return nil
		}
		shaped := e.layoutLines(text, style, nil, width, false, false, nil)
		if len(shaped) != 1 {
			return nil
		}
		f.harvest(text, shaped)
		return shaped
	}
	one, ok := f.measure(text, style, width, e.shapeOne)
	if !ok {
		return nil
	}
	n := len(text)
	glyphs := e.glyphRoom(n)
	f.put(text, glyphs)
	line := shapedLine{end: n, runs: e.addRun(len(e.shapeScratch.runs), shapedRun{font: one, end: n, glyphs: glyphs})}
	lines := e.addLine(len(e.shapeScratch.lines), line)
	if shaped := f.check(lines, func() []shapedLine {
		return e.layoutLines(text, style, nil, width, false, false, nil)
	}); shaped != nil {
		return shaped
	}
	return lines
}

// shapeOne has Pango shape text into one line, unwrapped, left to right.
func (e *pangoEngine) shapeOne(text []rune, style Style) []shapedLine {
	return e.layoutLines(text, style, nil, 0, false, false, nil)
}

func isPrintableASCII(text []rune) bool {
	for _, r := range text {
		if r < asciiFirst || r > asciiLast {
			return false
		}
	}
	return true
}

// shapeWholeASCII builds a shapedWhole for printable ASCII text of any length
// from cached character and pair metrics, returning nil if Pango must shape it.
func (e *pangoEngine) shapeWholeASCII(text []rune, style Style, key pangoStyleKey) *shapedWhole {
	if len(text) == 0 || !isPrintableASCII(text) {
		return nil
	}
	f := e.asciiOf(key)
	one, ok := f.measure(text, style, 0, e.shapeOne)
	if !ok {
		return nil
	}
	n := len(text)
	w := &shapedWhole{
		font:     one,
		ids:      make([]uint32, n),
		advances: make([]float32, n),
		pens:     make([]float64, n+1),
	}
	x := 0.0
	for i, r := range text {
		a := uint8(r - asciiFirst)
		g := &f.glyphs[a]
		advance := g.advance
		if i+1 < n {
			advance = f.pairs[a][uint8(text[i+1]-asciiFirst)].advance
		}
		w.ids[i] = g.id
		w.advances[i] = advance
		w.pens[i] = x
		x += float64(advance)
	}
	w.pens[n] = x
	return w
}
