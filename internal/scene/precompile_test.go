package scene

import (
	"runtime"
	"sync"
	"testing"
	"weak"
)

func TestEffectHints(t *testing.T) {
	t.Parallel()
	var h effectHints
	effects := make([]Effect, len(h.list)+1)
	defer runtime.KeepAlive(effects)
	// The first slot can be free after its shader is collected, even
	// though a later slot already holds the shader being registered.
	h.list[1] = weak.Make(&effects[1])
	h.add(&effects[1], true)
	if h.list[0].Value() != nil {
		t.Fatal("inserted a duplicate into a vacated slot")
	}
	var wg sync.WaitGroup
	for i := range h.list {
		wg.Go(func() { h.add(&effects[i], false) })
	}
	wg.Wait()
	h.add(&effects[len(h.list)], false)
	if !h.glyphs[1] {
		t.Error("lost the glyph hint on a repeat registration")
	}
	h.list[1] = weak.Pointer[Effect]{}
	h.add(&effects[1], false)
	if h.glyphs[1] {
		t.Error("a new effect inherited the old glyph hint")
	}
	seen := map[*Effect]bool{}
	for _, slot := range h.list {
		seen[slot.Value()] = true
	}
	for i := range h.list {
		if !seen[&effects[i]] {
			t.Errorf("hint %d lost after exceeding the limit", i)
		}
	}
}
