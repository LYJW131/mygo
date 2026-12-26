//go:build windows

package d3d11

import (
	"fmt"
	"os"
	"time"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/gpu/d3d11/device"
	"github.com/egoist/mygo/internal/scene"
)

// prepareDraws runs on the first window's thread, after its first present.
// A driver's first real draw may build a pipeline even from bytecode. Ask it
// to do that on a short-lived hardware device, off the window thread. Calling
// into the window's immediate context here would serialize the next frame with
// this work. A window using DirectComposition can wait for Prepare itself,
// so making that device must not wait for these optional draws either.
func prepareDraws(r *Renderer) {
	// Ignore a normal startup, even when its swap chain costs a refresh or
	// two. A first frame that outlasts the whole display wait is where a
	// driver's pipeline cache may be cold. Only one window can claim it.
	if r.dev == nil || r.dev.lease == nil || (time.Since(r.resizedAt) <= 4*minRefresh && !effects.cold.Load()) {
		return
	}
	batches := r.missingPipelines(scene.EarlyEffects())
	if len(batches) == 0 {
		return
	}
	go func() {
		if err := prepareOnGPU(batches); err != nil {
			fmt.Fprintf(os.Stderr, "d3d11: preparing shaders: %v\n", err)
		}
	}()
}

// missingPipelines copies out only live hints and the classes the first frame
// left unused. A worker must never read a drawing renderer's caches.
func (r *Renderer) missingPipelines(hints []scene.EarlyEffect) []gpu.Batch {
	if len(hints) == 0 {
		return nil
	}
	sc := gpu.Scissor{Right: 1, Bottom: 1}
	var out []gpu.Batch
	for _, hint := range hints {
		e := hint.Effect
		if r.effects[e] != nil || e.HLSL.Source == "" {
			continue
		}
		b := gpu.Batch{Count: 1, Scissor: sc, Effect: e}
		if e.Shader != nil {
			b.Shader = &scene.EffectOp{Effect: e}
		}
		out = append(out, b)
	}
	for _, s := range classShaders {
		if r.classes[s.classes] == nil {
			out = append(out, gpu.Batch{Count: 1, Scissor: sc, Joined: s.classes})
		}
	}
	return out
}

func prepareOnGPU(batches []gpu.Batch) error {
	dev, ctx, err := device.NewOnGPU()
	if err != nil {
		return err
	}
	d, err := newSharedDevice(dev, ctx, false, nil)
	if err != nil {
		return err
	}
	defer d.free()
	return drawPipelines(d, batches)
}

// drawPipelines uses a private context and no window or swap chain. Keep the
// quad outside the viewport so the driver sets up each pipeline without
// executing a user fragment shader on dummy data.
func drawPipelines(d *sharedDevice, batches []gpu.Batch) error {
	var r Renderer
	r.useDevice(d)
	// This renderer has no window. Its resources never enter the shared
	// device pool, the settling timers or the window's Release path.
	defer func() {
		for _, p := range r.effects {
			free(&p.ps)
		}
		free(&r.shaderCB)
		free(&r.instBuf)
		free(&r.cbuf)
		free(&r.passCB)
	}()
	if err := r.init(); err != nil {
		return err
	}
	var target texture
	defer func() { free(&target.rtv); free(&target.srv); free(&target.tex) }()
	if err := r.newTarget(&target, 1, 1, true); err != nil {
		return err
	}
	b := gpu.Builder{
		Instances: []gpu.Instance{{Rect: [4]float32{-4, -4, 1, 1}, Params: [4]float32{6, 0, 0, 1},
			Transform0: [4]float32{1, 0, 0, 0}, Transform1: [4]float32{0, 1, 0, 0}}},
		Batches: batches,
	}
	return r.drawBuilt(&scene.Scene{Width: 1, Height: 1}, &b, target.rtv, nil)
}
