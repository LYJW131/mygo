//go:build windows

package render

import (
	"github.com/egoist/mygo/internal/gpu/d3d11"
	"github.com/egoist/mygo/internal/scene"
)

// d3dDrawer draws frames with Direct3D 11, into a window that never shows,
// whose frames it reads back through a staging texture.
type d3dDrawer struct {
	f    *d3d11.Frames
	gpu  string
	pix  []byte
	w, h int
}

// newGPUDrawer returns a Direct3D 11 drawer. Without a GPU, Direct3D draws
// with WARP, on the CPU, slower than MyGo's own CPU renderer, which
// redraws only what changed: Auto takes that instead, GPU takes WARP.
func newGPUDrawer(w, h int, required bool) (drawer, error) {
	f, err := d3d11.NewFrames(w, h)
	if err != nil {
		return nil, err
	}
	if f.Software() && !required {
		f.Release()
		return nil, nil
	}
	return &d3dDrawer{f: f, gpu: f.Name(), w: w, h: h}, nil
}

func (d *d3dDrawer) submit(s *scene.Scene) error { return d.f.Draw(s) }

func (d *d3dDrawer) pixels() ([]byte, error) {
	if n := d.w * d.h * 4; len(d.pix) != n {
		d.pix = make([]byte, n)
	}
	return d.pix, d.f.Read(d.pix, d.w, d.h)
}

func (d *d3dDrawer) name() string { return "Direct3D 11 (" + d.gpu + ")" }
func (d *d3dDrawer) release()     { d.f.Release() }

type d3dTesterDrawer struct {
	f    *d3d11.Frames
	gpu  string
	pix  []byte
	w, h int
}

func newHardwareTesterDrawer() (testerDrawer, error) {
	f, err := d3d11.NewFrames(16, 16)
	if err != nil {
		return nil, err
	}
	if f.Software() {
		f.Release()
		return nil, ErrNoHardwareGPU
	}
	return &d3dTesterDrawer{f: f, gpu: f.Name(), w: 16, h: 16}, nil
}

func (d *d3dTesterDrawer) render(s *scene.Scene) ([]byte, error) {
	if d.f == nil || d.w != s.Width || d.h != s.Height {
		if d.f != nil {
			d.f.Release()
			d.f = nil
		}
		f, err := d3d11.NewFrames(s.Width, s.Height)
		if err != nil {
			return nil, err
		}
		if f.Software() {
			f.Release()
			return nil, ErrNoHardwareGPU
		}
		d.f, d.gpu, d.w, d.h = f, f.Name(), s.Width, s.Height
	}
	if err := d.f.Draw(s); err != nil {
		return nil, err
	}
	n := s.Width * s.Height * 4
	if len(d.pix) < n {
		d.pix = make([]byte, n)
	}
	if err := d.f.Read(d.pix[:n], s.Width, s.Height); err != nil {
		return nil, err
	}
	return d.pix[:n], nil
}

func (d *d3dTesterDrawer) name() string { return "Direct3D 11 (" + d.gpu + ")" }
func (d *d3dTesterDrawer) release() {
	if d.f != nil {
		d.f.Release()
		d.f = nil
	}
}
