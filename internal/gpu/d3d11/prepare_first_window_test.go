//go:build windows

package d3d11

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/gpu/gputest"
)

// Opening another window must not let two workers race for the same
// driver's cache, or launch a worker again on a later window.
func TestOnlyTheFirstHardwareWindowCanPrepare(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gputest.Scene()
	a := newRendererFor(t, s)
	defer a.Release()
	b := newRendererFor(t, s)
	defer b.Release()
	if a.warp != b.warp {
		t.Skip("the device changed between windows")
	}
	before := pendingWarm.Swap(false)
	saved := firstShaderFrame
	defer func() {
		firstShaderFrame = saved
		pendingWarm.Store(before)
	}()
	calls := 0
	firstShaderFrame = func(r *Renderer) {
		calls++
		if r != a {
			t.Error("prepared a later window")
		}
	}
	pendingWarm.Store(true)
	for _, r := range []*Renderer{a, b, a} {
		if err := r.Render(s); err != nil {
			t.Fatal(err)
		}
	}
	want := 1
	if a.warp {
		want = 0
	}
	if calls != want {
		t.Fatalf("prepared %d times with software=%t, want %d", calls, a.warp, want)
	}
}
