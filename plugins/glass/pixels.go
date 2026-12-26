package glass

import (
	"math"

	"github.com/egoist/mygo/internal/scene"
)

// pixels draws the glass on the CPU, as its shaders do on the GPU.
type pixels struct {
	m          material
	rect       scene.Rect
	radii      [4]float32
	lx, ly     float32
	toneTable  [toneSteps + 1]float32
	toneLinear bool
}

// toneSteps is how many lightnesses the CPU keeps the tone curve at,
// between which it is a line, within 3e-5 of the curve: its power makes
// it slow on the CPU.
const toneSteps = 1024

// Begin reads the material of op and readies its tone curve.
func (px *pixels) Begin(op *scene.EffectOp, rect scene.Rect, radii [4]float32) {
	p := &op.Params
	px.m = material{
		blur:  op.Blur,
		bezel: p[0][0], refraction: p[0][1], rim: p[0][2], rimWidth: p[0][3],
		tint: p[1],
		low:  p[2][0], high: p[2][1], curve: p[2][2], saturation: p[2][3],
		fresnelRim: p[3][2], dispersion: p[3][3],
	}
	px.lx, px.ly = p[3][0], p[3][1]
	px.rect, px.radii = rect, radii
	px.toneLinear = px.m.curve == 1
	if !px.toneLinear {
		for i := range px.toneTable {
			px.toneTable[i] = 1 - pow(1-float32(i)/toneSteps, px.m.curve)
		}
	}
}

// tone is the material's tone from the table.
func (px *pixels) tone(c [3]float32) [3]float32 {
	m := &px.m
	l := 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
	var v float32
	if px.toneLinear {
		v = min(max(l, 0), 1)
	} else {
		x := min(max(l, 0), 1) * toneSteps
		i := min(int(x), toneSteps-1)
		f := x - float32(i)
		v = px.toneTable[i] + (px.toneTable[i+1]-px.toneTable[i])*f
	}
	return toneAt(c, l, m.low+(m.high-m.low)*v, m)
}

// Color returns the color of the glass at the pixel center (x, y), as the
// shaders' effect does.
func (px *pixels) Color(x, y float32, b *scene.BackdropImage) [4]float32 {
	m := &px.m
	t := max(-scene.SDRoundRect(px.rect, px.radii, x, y), 0)
	var nx, ny float32
	if t < m.bezel || t < 3*m.rimWidth {
		nx, ny = normal(x, y, px.rect, px.radii)
	}
	var bg [3]float32
	if t < m.bezel {
		d := m.refraction * lens(t, m.bezel)
		sx, sy := x-nx*d, y-ny*d
		if m.dispersion > 0 {
			ca := d * m.dispersion
			bg[0] = b.Sample(sx+nx*ca, sy+ny*ca)[0]
			bg[1] = b.Sample(sx, sy)[1]
			bg[2] = b.Sample(sx-nx*ca, sy-ny*ca)[2]
		} else {
			bg = b.Sample(sx, sy)
		}
	} else {
		bg = b.Sample(x, y)
	}
	c := px.tone(bg)
	for i := range c {
		c[i] += (m.tint[i] - c[i]) * m.tint[3]
	}
	if m.rim > 0 && t < 3*m.rimWidth {
		q := t / m.rimWidth
		a := m.rim * float32(math.Exp(float64(-q*q)))
		spec := abs(nx*px.lx + ny*px.ly)
		if m.fresnelRim > 0.5 {
			hi := pow(spec, 1.4)
			if m.low >= 0.30 {
				lift := a * (0.42 + 0.58*hi)
				edge := float32(math.Exp(float64(-q*q*1.8))) * (0.06 + 0.10*(1-hi))
				for i := range c {
					c[i] = (c[i] + (1-c[i])*lift) * (1 - edge)
				}
			} else {
				lift := a * (0.30 + 0.70*hi)
				for i := range c {
					c[i] += (1 - c[i]) * lift
				}
			}
		} else {
			for i := range c {
				c[i] += (spec - c[i]) * a
			}
		}
	}
	n := glassDither(x, y, b)
	for i := range c {
		c[i] = min(max(c[i]+n, 0), 1)
	}
	return [4]float32{c[0], c[1], c[2], 1}
}

// glassDither computes half-level interleaved gradient noise anchored to integer
// destination frame pixels (|n| <= 0.498/255), matching the GPU glass shaders.
func glassDither(x, y float32, b *scene.BackdropImage) float32 {
	fx, fy := b.Transform.Point(x, y)
	px := math.Floor(float64(fx))
	py := math.Floor(float64(fy))
	d := py*0.06711056 + px*0.00583715
	f1 := d - math.Floor(d)
	v := 52.982919 * f1
	f2 := v - math.Floor(v)
	return float32((f2 - 0.5) * (254.0 / 255.0) / 255.0)
}
