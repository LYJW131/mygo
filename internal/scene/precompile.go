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
	if runtime.GOOS == "js" || runtime.GOOS == "linux" {
		earlyEffects.add(e)
	}
}

var earlyEffects effectHints

type effectHints struct {
	sync.Mutex
	list [16]weak.Pointer[Effect]
}

func (h *effectHints) add(e *Effect) {
	h.Lock()
	defer h.Unlock()
	free := -1
	for i, p := range h.list {
		switch p.Value() {
		case e:
			return
		case nil:
			if free < 0 {
				free = i
			}
		}
	}
	if free >= 0 {
		h.list[free] = weak.Make(e)
	}
}

// EarlyEffects returns the live effects a new renderer can prepare.
func EarlyEffects() []*Effect {
	earlyEffects.Lock()
	defer earlyEffects.Unlock()
	var effects []*Effect
	for _, p := range earlyEffects.list {
		if e := p.Value(); e != nil {
			effects = append(effects, e)
		}
	}
	return effects
}
