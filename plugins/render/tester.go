package render

import (
	"errors"
	"image"
	"sync"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/ui"
)

// ErrNoHardwareGPU is returned by NewTester when no hardware GPU renderer
// is available (including when the system only offers software emulation
// such as Mesa Lavapipe or Direct3D WARP).
var ErrNoHardwareGPU = errors.New("render: no hardware GPU renderer on this system")

type testerDrawer interface {
	render(s *scene.Scene) ([]byte, error)
	name() string
	release()
}

// Tester renders frames of a ui.Tester on the system's hardware GPU
// (Vulkan on Linux, Metal on macOS, Direct3D 11 on Windows), reusing one
// offscreen GPU context across sizes and frames without falling back to
// CPU or software emulation. A Tester is safe for concurrent use.
type Tester struct {
	mu sync.Mutex
	d  testerDrawer
}

// NewTester opens a hardware-only offscreen GPU renderer for ui.Tester
// frames, or returns ErrNoHardwareGPU when no hardware GPU is available.
func NewTester() (*Tester, error) {
	d, err := newHardwareTesterDrawer()
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, ErrNoHardwareGPU
	}
	return &Tester{d: d}, nil
}

// Name names the hardware GPU renderer, as "Vulkan (AMD Radeon ...)".
func (r *Tester) Name() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.d == nil {
		return ""
	}
	return r.d.name()
}

// Image renders tt's last frame on the hardware GPU and returns its pixels
// in device coordinates, composited over any TestWebView pages as
// ui.Tester.Image does.
func (r *Tester) Image(tt *ui.Tester) (*image.RGBA, error) {
	s := tt.Scene()
	if s == nil || s.Width <= 0 || s.Height <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 0, 0)), nil
	}
	r.mu.Lock()
	if r.d == nil {
		r.mu.Unlock()
		return nil, ErrNoHardwareGPU
	}
	pix, err := r.d.render(s)
	if err != nil {
		r.mu.Unlock()
		return nil, err
	}
	out := image.NewRGBA(image.Rect(0, 0, s.Width, s.Height))
	bgraToRGBA(out.Pix, pix)
	r.mu.Unlock()
	tt.DrawPages(out)
	return out, nil
}

// ImageRegion renders tt's last frame on the hardware GPU and returns the
// sub-image inside rect, keeping device-pixel coordinates matching
// ui.Tester.ImageRegion.
func (r *Tester) ImageRegion(tt *ui.Tester, rect image.Rectangle) (*image.RGBA, error) {
	s := tt.Scene()
	if s == nil || s.Width <= 0 || s.Height <= 0 {
		return image.NewRGBA(image.Rectangle{}), nil
	}
	rect = rect.Intersect(image.Rect(0, 0, s.Width, s.Height))
	if rect.Empty() {
		return image.NewRGBA(image.Rectangle{}), nil
	}
	full, err := r.Image(tt)
	if err != nil {
		return nil, err
	}
	return full.SubImage(rect).(*image.RGBA), nil
}

// Close frees the underlying offscreen GPU resources.
func (r *Tester) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.d != nil {
		r.d.release()
		r.d = nil
	}
}
