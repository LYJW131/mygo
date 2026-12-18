//go:build linux && !android && (amd64 || arm64 || loong64)

package text

import (
	"math"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Short single-line LTR strings mixing printable ASCII with non-combining CJK
// ideographs, Kana, Hangul syllables, and common UI separators (·, …) — album
// titles, artist names, track rows, settings labels — put together from cached
// ASCII glyph/kerning tables (asciiFont) and cached HarfBuzz/Pango CJK glyph
// advances (cjkFont).
//
// Just like asciiFont, the first strings of each style and one in every 256
// after them are verified glyph-for-glyph against Pango; any disagreement
// (e.g. OpenType locl/chws/kern contextual substitution) disables the fast
// path for that style permanently and returns Pango's exact output.

const (
	maxFastCJK   = 96
	cjkMaxCached = 4096
)

type cjkScriptCache struct {
	font   *Font
	hbFont uintptr
	round  bool
}

type cjkFont struct {
	han            cjkScriptCache
	hangul         cjkScriptCache
	hiragana       cjkScriptCache
	katakana       cjkScriptCache
	glyphs         map[rune]numberGlyph
	kanaPairs      map[uint32]numberPair
	lines, checked uint64
	disagreed      bool
}

func isHanRune(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF)
}

func isHangulRune(r rune) bool {
	return r >= 0xAC00 && r <= 0xD7AF
}

func isHiraganaRune(r rune) bool {
	return r >= 0x3041 && r <= 0x3096
}

func isKatakanaRune(r rune) bool {
	return (r >= 0x30A1 && r <= 0x30FA) || r == 0x30FC
}

func isKanaRune(r rune) bool {
	return isHiraganaRune(r) || isKatakanaRune(r)
}

func isFastCJKRune(r rune) bool {
	return isHanRune(r) || isHangulRune(r) || isKanaRune(r) || r == '·' || r == '…' || r == '・' || r == '\u3000'
}

func isLatinLetter(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}

func isSpecialLatinLang(lang string) bool {
	if lang == "" {
		return false
	}
	base, _, _ := strings.Cut(strings.ToLower(lang), "-")
	base, _, _ = strings.Cut(base, "_")
	switch base {
	case "tr", "az", "crh", "tt", "kk", "ba", "nl", "pl", "ca":
		return true
	}
	return false
}

func mayBeFastCJK(text []rune, style Style, spans []Span, rtl bool) bool {
	n := len(text)
	if n == 0 || n > maxFastCJK || rtl || len(spans) > 0 || style.LetterSpacing != 0 || style.tabStop > 0 {
		return false
	}
	if style.Features != "" && style.Features != "tnum" {
		return false
	}
	if isSpecialLatinLang(style.Lang) {
		return false
	}
	hasNonASCII := false
	for i, r := range text {
		if r >= asciiFirst && r <= asciiLast {
			// Pango attaches a space directly between CJK and a Latin letter
			// to the preceding CJK fallback run; leave those rare boundaries
			// to Pango so run font assignment stays exact across fontconfigs.
			if r == ' ' && i > 0 && i+1 < n && text[i-1] >= 0x3040 && isLatinLetter(text[i+1]) {
				return false
			}
			continue
		}
		if !isFastCJKRune(r) {
			return false
		}
		hasNonASCII = true
	}
	return hasNonASCII
}

func (e *pangoEngine) cjkOf(key pangoStyleKey) *cjkFont {
	f := e.cjk[key]
	if f == nil {
		f = &cjkFont{
			glyphs:    make(map[rune]numberGlyph, 64),
			kanaPairs: make(map[uint32]numberPair, 64),
		}
		e.cjk[key] = f
	}
	return f
}

func (sc *cjkScriptCache) lookupHB(r rune) (numberGlyph, bool) {
	if sc.hbFont == 0 {
		return numberGlyph{}, false
	}
	l := &pangoLib
	var gid uint32
	if ok, _, _ := purego.SyscallN(l.hbNominalGlyph, sc.hbFont, uintptr(uint32(r)), uintptr(unsafe.Pointer(&gid))); int32(ok) == 0 || gid == 0 {
		return numberGlyph{}, false
	}
	adv, _, _ := purego.SyscallN(l.hbGlyphHAdvance, sc.hbFont, uintptr(gid))
	a := float32(int32(adv)) / pangoScale
	if sc.round {
		a = float32(math.Round(float64(a)))
	}
	return numberGlyph{font: sc.font, id: gid, advance: a, known: true, usable: true}, true
}

func (sc *cjkScriptCache) initHB(r rune, s Glyph) {
	if sc.font != nil || s.Font == nil || s.Font.native == 0 {
		return
	}
	l := &pangoLib
	if l.fontGetHBFont == 0 || l.hbNominalGlyph == 0 || l.hbGlyphHAdvance == 0 {
		return
	}
	hb, _, _ := purego.SyscallN(l.fontGetHBFont, s.Font.native)
	if hb == 0 {
		return
	}
	var gid uint32
	if ok, _, _ := purego.SyscallN(l.hbNominalGlyph, hb, uintptr(uint32(r)), uintptr(unsafe.Pointer(&gid))); int32(ok) == 0 || gid != s.ID {
		return
	}
	adv, _, _ := purego.SyscallN(l.hbGlyphHAdvance, hb, uintptr(gid))
	raw := float32(int32(adv)) / pangoScale
	rounded := float32(math.Round(float64(raw)))
	switch {
	case math.Abs(float64(raw-s.Advance)) <= numberTolerance:
		*sc = cjkScriptCache{font: s.Font, hbFont: hb, round: false}
	case math.Abs(float64(rounded-s.Advance)) <= numberTolerance:
		*sc = cjkScriptCache{font: s.Font, hbFont: hb, round: true}
	}
}

func (f *cjkFont) glyph(e *pangoEngine, r rune, style Style) numberGlyph {
	if g, ok := f.glyphs[r]; ok {
		return g
	}
	var g numberGlyph
	g.known = true
	var sc *cjkScriptCache
	switch {
	case isHanRune(r):
		sc = &f.han
	case isHangulRune(r):
		sc = &f.hangul
	case isHiraganaRune(r):
		sc = &f.hiragana
	case isKatakanaRune(r):
		sc = &f.katakana
	}
	if sc != nil {
		if hg, ok := sc.lookupHB(r); ok {
			g = hg
		}
	}
	if !g.usable {
		shaped := e.shapeOne([]rune{r}, style)
		if run := oneRun(shaped); run != nil && len(run.glyphs) == 1 {
			if s := run.glyphs[0]; s.X == 0 && s.Y == 0 && s.Cluster == 0 && s.Font != nil {
				g = numberGlyph{font: s.Font, id: s.ID, advance: s.Advance, known: true, usable: true}
				if sc != nil {
					sc.initHB(r, s)
				}
			}
		}
	}
	if len(f.glyphs) >= cjkMaxCached {
		clear(f.glyphs)
	}
	f.glyphs[r] = g
	return g
}

func (f *cjkFont) kanaPair(e *pangoEngine, a, b rune, first, second numberGlyph, style Style) numberPair {
	k := uint32(a)<<16 | uint32(b)
	if p, ok := f.kanaPairs[k]; ok {
		return p
	}
	var p numberPair
	p.known = true
	run := oneRun(e.shapeOne([]rune{a, b}, style))
	if run != nil && len(run.glyphs) == 2 {
		x, y := run.glyphs[0], run.glyphs[1]
		if x.ID == first.id && y.ID == second.id && x.Font == first.font && y.Font == second.font &&
			x.X == 0 && x.Y == 0 && y.Y == 0 && x.Cluster == 0 && y.Cluster == 1 &&
			math.Abs(float64(y.X-x.Advance)) <= numberTolerance {
			p = numberPair{advance: x.Advance, known: true, usable: true}
		}
	}
	if len(f.kanaPairs) >= cjkMaxCached {
		clear(f.kanaPairs)
	}
	f.kanaPairs[k] = p
	return p
}

func (cf *cjkFont) coldCost(af *asciiFont, text []rune) int {
	cost := 0
	inLatin := false
	n := len(text)
	for i, r := range text {
		if isLatinLetter(r) {
			inLatin = true
		} else if r >= 0x3040 {
			inLatin = false
		}
		if r >= asciiFirst && r <= asciiLast {
			a := uint8(r - asciiFirst)
			if !af.glyphs[a].known {
				cost++
			}
			if i+1 < n {
				next := text[i+1]
				if next >= asciiFirst && next <= asciiLast && (inLatin || !isLatinLetter(next)) {
					b := uint8(next - asciiFirst)
					if row := af.pairs[a]; row == nil || !row[b].known {
						cost++
					}
				}
			}
		} else {
			if _, ok := cf.glyphs[r]; !ok {
				// Han/Hangul/Kana with an already-initialized HarfBuzz handle
				// resolve in ~200ns without Pango; only count real Pango misses.
				hasHB := (isHanRune(r) && cf.han.hbFont != 0) ||
					(isHangulRune(r) && cf.hangul.hbFont != 0) ||
					(isHiraganaRune(r) && cf.hiragana.hbFont != 0) ||
					(isKatakanaRune(r) && cf.katakana.hbFont != 0)
				if !hasHB {
					cost++
				}
			}
			if i+1 < n && isKanaRune(r) && isKanaRune(text[i+1]) {
				k := uint32(r)<<16 | uint32(text[i+1])
				if _, ok := cf.kanaPairs[k]; !ok {
					cost++
				}
			}
		}
	}
	return cost
}

// harvest learns CJK glyphs, script HarfBuzz handles, Kana pairs, and ASCII
// pairs from a single Pango layout so cold mixed strings never pay O(len)
// Pango calls.
func (cf *cjkFont) harvest(af *asciiFont, text []rune, shaped []shapedLine) {
	if len(shaped) != 1 {
		return
	}
	n := len(text)
	for _, run := range shaped[0].runs {
		if run.font == nil || len(run.glyphs) != run.end-run.start {
			continue
		}
		okRun := true
		for j, g := range run.glyphs {
			idx := run.start + j
			if idx >= n || g.Cluster != idx || g.Y != 0 || g.RTL || g.Font != run.font {
				okRun = false
				break
			}
		}
		if !okRun {
			continue
		}
		for j, g := range run.glyphs {
			idx := run.start + j
			r := text[idx]
			var sc *cjkScriptCache
			switch {
			case isHanRune(r):
				sc = &cf.han
			case isHangulRune(r):
				sc = &cf.hangul
			case isHiraganaRune(r):
				sc = &cf.hiragana
			case isKatakanaRune(r):
				sc = &cf.katakana
			}
			if sc != nil {
				// Non-Kana (Han/Hangul) never kern; Kana at end of run is unkerned.
				if !isKanaRune(r) || j == len(run.glyphs)-1 {
					if _, ok := cf.glyphs[r]; !ok {
						if len(cf.glyphs) >= cjkMaxCached {
							clear(cf.glyphs)
						}
						cf.glyphs[r] = numberGlyph{font: g.Font, id: g.ID, advance: g.Advance, known: true, usable: true}
					}
					sc.initHB(r, g)
				}
			} else if r < asciiFirst || r > asciiLast {
				if _, ok := cf.glyphs[r]; !ok {
					if len(cf.glyphs) >= cjkMaxCached {
						clear(cf.glyphs)
					}
					cf.glyphs[r] = numberGlyph{font: g.Font, id: g.ID, advance: g.Advance, known: true, usable: true}
				}
			}
			if j+1 < len(run.glyphs) {
				next := text[idx+1]
				ng := run.glyphs[j+1]
				if math.Abs(float64(ng.X-(g.X+g.Advance))) <= numberTolerance {
					if isKanaRune(r) && isKanaRune(next) {
						k := uint32(r)<<16 | uint32(next)
						if _, ok := cf.kanaPairs[k]; !ok {
							if len(cf.kanaPairs) >= cjkMaxCached {
								clear(cf.kanaPairs)
							}
							cf.kanaPairs[k] = numberPair{advance: g.Advance, known: true, usable: true}
						}
					} else if r >= asciiFirst && r <= asciiLast && next >= asciiFirst && next <= asciiLast {
						a, b := uint8(r-asciiFirst), uint8(next-asciiFirst)
						row := af.pairs[a]
						if row == nil {
							row = new([asciiCount]numberPair)
							af.pairs[a] = row
						}
						if !row[b].known {
							row[b] = numberPair{advance: g.Advance, known: true, usable: true}
						}
					}
				}
			}
		}
	}
}

// shapeCJK puts a short mixed ASCII+CJK single-line string together from cached
// ASCII and CJK glyph metrics, or returns nil for Pango to shape it.
func (e *pangoEngine) shapeCJK(text []rune, style Style, spans []Span, width float32, rtl bool) []shapedLine {
	if !mayBeFastCJK(text, style, spans, rtl) {
		return nil
	}
	key := styleKey(style)
	cf := e.cjkOf(key)
	if cf.disagreed {
		return nil
	}
	af := e.asciiOf(key)
	if af.disagreed {
		return nil
	}
	// Never explode a cold string into O(len) Pango probe calls: shape it once
	// with Pango and harvest its glyphs, HarfBuzz font handles, and pairs.
	if cf.coldCost(af, text) > 2 {
		if width > 0 && text[len(text)-1] == ' ' {
			return nil
		}
		shaped := e.layoutLines(text, style, nil, width, false, false, nil)
		if len(shaped) != 1 {
			return nil
		}
		cf.harvest(af, text, shaped)
		return shaped
	}
	n := len(text)
	var glyphsBuf [maxFastCJK]numberGlyph
	var advBuf [maxFastCJK]float32
	pen := 0.0
	for i, r := range text {
		var g numberGlyph
		if r >= asciiFirst && r <= asciiLast {
			gp := af.glyph(uint8(r-asciiFirst), style, e.shapeOne)
			if !gp.usable {
				return nil
			}
			g = *gp
		} else {
			g = cf.glyph(e, r, style)
			if !g.usable {
				return nil
			}
		}
		glyphsBuf[i] = g
	}
	inLatin := false
	for i, r := range text {
		if isLatinLetter(r) {
			inLatin = true
		} else if r >= 0x3040 {
			inLatin = false
		}
		adv := glyphsBuf[i].advance
		if i+1 < n {
			next := text[i+1]
			if r >= asciiFirst && r <= asciiLast {
				if next >= asciiFirst && next <= asciiLast && glyphsBuf[i].font == glyphsBuf[i+1].font {
					// Pango splits Common-script ASCII following CJK from an
					// upcoming Latin-letter run, so HarfBuzz does not kern
					// across that Common->Latin boundary.
					if inLatin || !isLatinLetter(next) {
						p := af.pair(uint8(r-asciiFirst), uint8(next-asciiFirst), style, e.shapeOne)
						if !p.usable {
							return nil
						}
						adv = p.advance
					}
				}
			} else if isKanaRune(r) && isKanaRune(next) && glyphsBuf[i].font == glyphsBuf[i+1].font {
				p := cf.kanaPair(e, r, next, glyphsBuf[i], glyphsBuf[i+1], style)
				if !p.usable {
					return nil
				}
				adv = p.advance
			}
		}
		advBuf[i] = adv
		pen += float64(adv)
	}
	if width > 0 && pen > float64(width)+1.0/1024 {
		return nil
	}
	// Emit contiguous runs grouped by Font.
	runMark := len(e.shapeScratch.runs)
	var runs []shapedRun
	x := 0.0
	for start := 0; start < n; {
		font := glyphsBuf[start].font
		end := start + 1
		for end < n && glyphsBuf[end].font == font {
			end++
		}
		gs := e.glyphRoom(end - start)
		for i := start; i < end; i++ {
			g := glyphsBuf[i]
			adv := advBuf[i]
			gs[i-start] = Glyph{Font: g.font, ID: g.id, X: float32(x), Advance: adv, Cluster: i}
			x += float64(adv)
		}
		runs = e.addRun(runMark, shapedRun{font: font, start: start, end: end, glyphs: gs})
		start = end
	}
	line := shapedLine{end: n, runs: runs}
	lines := e.addLine(len(e.shapeScratch.lines), line)
	cf.lines++
	if cf.checked < numbersCheckedFirst || cf.lines%numbersCheckedEvery == 0 {
		shaped := e.layoutLines(text, style, nil, width, false, false, nil)
		if !sameSingleLineGlyphs(lines, shaped) {
			cf.disagreed = true
			return shaped
		}
		cf.checked++
	}
	return lines
}

// sameSingleLineGlyphs reports whether two single-line shaped results produce
// the exact same sequence of positioned glyphs, regardless of internal script
// run boundaries within the same font.
func sameSingleLineGlyphs(a, b []shapedLine) bool {
	if len(a) != 1 || len(b) != 1 {
		return false
	}
	if a[0].start != b[0].start || a[0].end != b[0].end {
		return false
	}
	ri, gi := 0, 0
	for _, rb := range b[0].runs {
		for _, h := range rb.glyphs {
			for ri < len(a[0].runs) && gi >= len(a[0].runs[ri].glyphs) {
				ri++
				gi = 0
			}
			if ri >= len(a[0].runs) {
				return false
			}
			g := a[0].runs[ri].glyphs[gi]
			gi++
			if g.ID != h.ID || g.Font != h.Font || g.Cluster != h.Cluster || g.RTL != h.RTL || g.Y != h.Y ||
				math.Abs(float64(g.X-h.X)) > numberTolerance || math.Abs(float64(g.Advance-h.Advance)) > numberTolerance {
				return false
			}
		}
	}
	for ri < len(a[0].runs) && gi >= len(a[0].runs[ri].glyphs) {
		ri++
		gi = 0
	}
	return ri == len(a[0].runs)
}
