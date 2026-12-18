package scene

import (
	"bytes"
	"image"
	"slices"
	"testing"
)

func TestAtlasZones(t *testing.T) {
	a := NewAtlas(1, 128, 128)
	lx, ly, ok := a.Alloc(10, 10)
	if !ok || lx != 0 || ly != 0 {
		t.Fatalf("lasting at %d,%d %v", lx, ly, ok)
	}
	tx, ty, ok := a.AllocTransient(10, 10)
	if !ok || tx != 0 || ty != 128-12 { // shelves round up to 4 rows
		t.Fatalf("transient at %d,%d %v", tx, ty, ok)
	}
	// The zones share the rows between them and never overlap.
	var lasting, transient []image.Rectangle
	for {
		x, y, ok := a.Alloc(20, 20)
		if !ok {
			break
		}
		lasting = append(lasting, image.Rect(x, y, x+21, y+21))
		x, y, ok = a.AllocTransient(20, 20)
		if !ok {
			break
		}
		transient = append(transient, image.Rect(x, y, x+21, y+21))
	}
	if len(lasting) == 0 || len(transient) == 0 {
		t.Fatalf("%d lasting, %d transient", len(lasting), len(transient))
	}
	for _, l := range lasting {
		for _, r := range transient {
			if l.Overlaps(r) {
				t.Fatalf("%v overlaps %v", l, r)
			}
		}
	}
	a.ResetTransient()
	if x, y, ok := a.AllocTransient(10, 10); !ok || x != tx || y != ty {
		t.Errorf("after ResetTransient at %d,%d %v, want %d,%d", x, y, ok, tx, ty)
	}
}

func TestAtlasPutClearsPadding(t *testing.T) {
	a := NewAtlas(1, 16, 16)
	x, y, _ := a.AllocTransient(3, 3)
	a.Put(x, y, 3, 3, []byte{9, 9, 9, 9, 9, 9, 9, 9, 9}, 3)
	a.ResetTransient()
	x, y, _ = a.AllocTransient(2, 2)
	a.Put(x, y, 2, 2, []byte{1, 1, 1, 1}, 2)
	for j := range 3 {
		for i := range 3 {
			want := byte(0)
			if i < 2 && j < 2 {
				want = 1
			}
			if got := a.Pix[(y+j)*a.W+x+i]; got != want {
				t.Errorf("pixel %d,%d is %d, want %d", i, j, got, want)
			}
		}
	}
	rects, full := a.Changes(a.Generation(), a.Version()-1)
	if full || len(rects) != 1 || rects[0] != image.Rect(x, y, x+3, y+3) {
		t.Errorf("changes %v %v", rects, full)
	}
}

func TestAtlasRepackAndGrow(t *testing.T) {
	a := NewAtlas(1, 32, 32)
	var rects []image.Rectangle
	for i := range 6 {
		w, h := 4+i, 6-i/2
		x, y, ok := a.Alloc(w, h)
		if !ok {
			t.Fatal("full")
		}
		pix := make([]byte, w*h)
		for k := range pix {
			pix[k] = byte(10*i + k%7)
		}
		a.Put(x, y, w, h, pix, w)
		rects = append(rects, image.Rect(x, y, x+w, y+h))
	}
	kept := []image.Rectangle{rects[1], rects[4], rects[5]}
	want := make([][]byte, len(kept))
	for i, r := range kept {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			want[i] = append(want[i], a.Pix[y*a.W+r.Min.X:y*a.W+r.Max.X]...)
		}
	}
	check := func(what string, pos []image.Point) {
		t.Helper()
		for i, r := range kept {
			var got []byte
			for y := pos[i].Y; y < pos[i].Y+r.Dy(); y++ {
				got = append(got, a.Pix[y*a.W+pos[i].X:y*a.W+pos[i].X+r.Dx()]...)
			}
			if string(got) != string(want[i]) {
				t.Errorf("%s: rectangle %d holds %v, want %v", what, i, got, want[i])
			}
		}
	}
	gen, placement := a.Generation(), a.Placement()
	pos, ok := a.Repack(kept, a.W, a.H)
	if !ok || a.Generation() == gen || a.Placement() == placement {
		t.Fatalf("Repack: %v, generation %d", ok, a.Generation())
	}
	check("repacked", pos)
	if _, ok := a.Repack([]image.Rectangle{image.Rect(0, 0, 40, 4)}, a.W, a.H); ok {
		t.Error("Repack placed a rectangle wider than the atlas")
	}
	check("after a failed repack", pos)
	gen, placement = a.Generation(), a.Placement()
	if !a.Grow() || a.W != 64 || a.H != 64 {
		t.Fatalf("Grow: %dx%d", a.W, a.H)
	}
	if a.Generation() == gen || a.Placement() != placement {
		t.Error("growth must replace the texture but keep the display list")
	}
	check("grown", pos)
	if _, _, ok := a.Alloc(40, 40); !ok {
		t.Error("no room after growing")
	}
}

func TestGrowDropsTransientPositions(t *testing.T) {
	a := NewAtlas(1, 32, 32)
	pos := a.Placement()
	if _, _, ok := a.AllocTransient(5, 5); !ok {
		t.Fatal("no transient room")
	}
	if !a.Grow() || a.Placement() == pos {
		t.Error("a transient mask survived resizing")
	}
}

// A renderer switching to a different scene compares a cached texture's
// generation and version to the incoming atlas, even at matching sizes.
func TestAtlasSwitchSource(t *testing.T) {
	t.Parallel()
	a, b := NewAtlas(1, 16, 16), NewAtlas(1, 16, 16)
	a.Put(0, 0, 1, 1, []byte{255}, 1)
	b.Put(0, 0, 1, 1, []byte{1}, 1)
	check := func() {
		t.Helper()
		if _, full := b.Changes(a.Generation(), a.Version()); !full {
			t.Fatal("switching atlas sources at equal dimensions needs a full upload")
		}
	}
	check()
	a.Reset()
	b.Reset()
	check()
}

// Moving the retained glyphs straight to their new positions must give the
// same pixels, including padding and discarded glyphs, as growing first.
func TestRepackLargerAtlas(t *testing.T) {
	t.Parallel()
	for _, bpp := range []int{1, 4} {
		a := NewAtlas(bpp, 64, 32)
		b := NewAtlas(bpp, 64, 32)
		var kept []image.Rectangle
		for i := range 9 {
			w, h := i+4, 9-i/2
			x, y, ok := a.Alloc(w, h)
			if !ok {
				t.Fatal("unexpectedly full")
			}
			b.Alloc(w, h)
			pix := make([]byte, w*h*bpp)
			for j := range pix {
				pix[j] = byte(17*i + j)
			}
			a.Put(x, y, w, h, pix, w*bpp)
			b.Put(x, y, w, h, pix, w*bpp)
			if i%3 != 1 {
				kept = append(kept, image.Rect(x, y, x+w, y+h))
			}
		}
		gen, placement := a.Generation(), a.Placement()
		b.Grow()
		b.Grow()
		old, ok := b.Repack(kept, b.W, b.H)
		if !ok {
			t.Fatal("could not repack reference")
		}
		next, ok := a.Repack(kept, b.W, b.H)
		if !ok || a.W != b.W || a.H != b.H || !slices.Equal(next, old) || !bytes.Equal(a.Pix, b.Pix) {
			t.Errorf("different repack with %d bytes per pixel", bpp)
		}
		if a.Generation() == gen || a.Placement() == placement {
			t.Error("old atlas still valid after repack")
		}
		x, y, ok := a.AllocTransient(160, 64)
		if !ok || x+160 > a.W || y+64 > a.H {
			t.Error("lost new transient room")
		}
	}
}
