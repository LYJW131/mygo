//go:build linux && !android && (amd64 || arm64 || loong64)

package text

import (
	"testing"
)

// Mixed ASCII and CJK/Kana/Hangul single-line strings put together by shapeCJK
// must match what Pango shapes glyph-for-glyph across sizes, weights, and locales.
func TestPangoMixedCJK(t *testing.T) {
	samples := []string{
		"周杰伦",
		"周杰伦 · 12 首歌曲",
		"最伟大的作品",
		"晴天 (Live) - 周杰伦",
		"下载队列 · 356 张专辑",
		"バンドリ! カバーコレクション",
		"夜に駆ける - YOASOBI",
		"ヨルシカ · だから僕は音楽を辞めた",
		"アイネクライネ",
		"사랑해요 · BTS",
		"播放列表 2024 · 共 48 首…",
		"设置",
		"外观与主题",
		"Apple Music 资料库同步",
		"高解析度无损 · 24-bit/192kHz",
		"第 1 盘 · 共 14 首",
	}
	styles := []Style{
		{Size: 11},
		{Size: 11, Features: "tnum"},
		{Size: 12.5, Weight: 500},
		{Size: 13},
		{Size: 13, Weight: 600},
		{Size: 13, Features: "tnum"},
		{Size: 15},
		{Size: 17, Weight: 600},
		{Size: 22, Weight: 700},
		{Size: 30, Weight: 700},
		{Size: 13, Lang: "zh-Hans"},
		{Size: 13, Lang: "zh-Hant"},
		{Size: 13, Lang: "ja"},
		{Size: 13, Lang: "en"},
	}
	s := newSystem()
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.engine().(*pangoEngine)
	put := 0
	for _, style := range styles {
		for _, sample := range samples {
			runes := []rune(sample)
			e.resetScratch()
			lines := e.shapeCJK(runes, style, nil, 0, false)
			if lines == nil {
				continue
			}
			put++
			want := e.layoutLines(runes, style, nil, 0, false, false, nil)
			if !sameSingleLineGlyphs(lines, want) {
				t.Errorf("%q in %+v put together differs from Pango", sample, style)
			}
			if f := e.cjk[styleKey(style)]; f != nil && f.disagreed {
				t.Logf("DISAGREED on %q style=%+v: wantRuns=%d", sample, style, len(want[0].runs))
				for ri, r := range want[0].runs {
					t.Logf("  want run[%d] [%d:%d] font=%p glyphs=%+v", ri, r.start, r.end, r.font, r.glyphs)
				}
				break
			}
		}
	}
	if put < len(styles)*len(samples)*3/4 {
		t.Errorf("only %d of %d mixed CJK strings put together by shapeCJK", put, len(styles)*len(samples))
	}
	for k, f := range e.cjk {
		if f.disagreed {
			t.Errorf("cjkFont %+v disagreed with Pango", k)
		}
	}
}

func TestPangoMixedCJKLeftOut(t *testing.T) {
	s := newSystem()
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.engine().(*pangoEngine)
	style := Style{Size: 13}
	for _, c := range []struct {
		text  string
		style Style
		spans []Span
		width float32
		rtl   bool
	}{
		{text: "plain ascii only", style: style},
		{text: "周杰伦", style: style, rtl: true},
		{text: "周杰伦", style: style, spans: []Span{{End: 1, Weight: 700}}},
		{text: "周杰伦", style: Style{Size: 13, LetterSpacing: 1}},
		{text: "周杰伦", style: Style{Size: 13, Features: "smcp"}},
		{text: "周杰伦最伟大的作品", style: style, width: 20},
		{text: "「括号」", style: style}, // CJK brackets may trigger chws
	} {
		e.resetScratch()
		if e.shapeCJK([]rune(c.text), c.style, c.spans, c.width, c.rtl) != nil {
			t.Errorf("%q in %+v (width %v, RTL %v) should be left to Pango", c.text, c.style, c.width, c.rtl)
		}
	}
}
