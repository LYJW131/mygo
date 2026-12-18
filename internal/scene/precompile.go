package scene

import (
	"runtime"
	"sync"
	"weak"
)

// PrecompileEffect tells renderers which effects are likely to draw soon
// after a window opens. Keep only a few hints: a driver may serialize all
// their work before showing the first frame. A hint must not keep a
// program a window has dropped alive.
func PrecompileEffect(e *Effect) {
	if runtime.GOOS == "js" || runtime.GOOS == "linux" || runtime.GOOS == "windows" {
		earlyEffects.add(e, false)
	}
}

// PrecompileGlyphEffect hints that the effect fills text. A renderer
// specializing for masks can prepare those pipelines in place of the
// usual pair. Other renderers take the ordinary hint.
func PrecompileGlyphEffect(e *Effect) {
	if runtime.GOOS == "linux" || runtime.GOOS == "windows" || runtime.GOOS == "js" {
		earlyEffects.add(e, true)
	}
}

var earlyEffects effectHints

type effectHints struct {
	sync.Mutex
	list   [16]weak.Pointer[Effect]
	glyphs [16]bool
}

func (h *effectHints) add(e *Effect, glyphs bool) {
	h.Lock()
	defer h.Unlock()
	free := -1
	for i, p := range h.list {
		switch p.Value() {
		case e:
			h.glyphs[i] = h.glyphs[i] || glyphs
			return
		case nil:
			if free < 0 {
				free = i
			}
		}
	}
	if free >= 0 {
		h.list[free] = weak.Make(e)
		h.glyphs[free] = glyphs
	}
}

// EarlyEffect is a live hint for a new renderer.
type EarlyEffect struct {
	*Effect
	Glyphs bool
}

// EarlyEffects returns the live effects a new renderer can prepare.
func EarlyEffects() []EarlyEffect {
	earlyEffects.Lock()
	defer earlyEffects.Unlock()
	var effects []EarlyEffect
	for i, p := range earlyEffects.list {
		if e := p.Value(); e != nil {
			effects = append(effects, EarlyEffect{e, earlyEffects.glyphs[i]})
		}
	}
	return effects
}
