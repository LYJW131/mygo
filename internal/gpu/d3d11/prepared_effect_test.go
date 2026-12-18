//go:build windows

package d3d11

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// A hint must survive until the first window can dispatch the driver's
// work. D3DCompile alone cannot ask the driver to build a pipeline.
func TestPreparedEffectReachesTheDriver(t *testing.T) {
	e := &scene.Effect{Name: "hint", HLSL: scene.EffectCode{Source: testEffect}}
	defer runtime.KeepAlive(e)
	scene.PrecompileEffect(e)
	scene.PrecompileEffect(e)
	n := 0
	for _, hint := range scene.EarlyEffects() {
		if hint.Effect == e {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("explicitly prepared effect reached the window %d times, want once", n)
	}
}
