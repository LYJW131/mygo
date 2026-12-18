//go:build windows

package d3d11

import (
	"testing"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/scene"
)

// Never queue a second copy of a program the first frame already drew.
// A warmed class may cover several more specific batches by the next frame.
func TestPrepareOnlyMissingPipelines(t *testing.T) {
	t.Parallel()
	drawn := &scene.Effect{Name: "shown", HLSL: scene.EffectCode{Source: testEffect}}
	missing := &scene.Effect{Name: "next", HLSL: scene.EffectCode{Source: testEffect + "\n"}, Shader: &scene.ShaderLayout{Size: 16}}
	r := &Renderer{effects: map[*scene.Effect]*effectShader{drawn: {ps: 1}}, classes: new([1 << gpu.NumClasses]*classPipe)}
	r.classes[classShaders[0].classes] = &classPipe{ps: 1}
	if work := r.missingPipelines(nil); len(work) > 0 {
		t.Fatalf("queued %d batches without an early effect", len(work))
	}
	work := r.missingPipelines([]scene.EarlyEffect{{Effect: drawn}, {Effect: missing}})
	if len(work) != len(classShaders) || work[0].Effect != missing || work[0].Shader == nil {
		t.Fatalf("queued %d batches, want the unseen effect and %d classes", len(work), len(classShaders)-1)
	}
	for i, b := range work[1:] {
		if got, want := b.Classes(), classShaders[i+1].classes; got != want {
			t.Fatalf("warm class %d: mask %d, want %d", i, got, want)
		}
	}
}
