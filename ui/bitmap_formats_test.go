package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"testing"

	"golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/egoist/mygo/style"
)

// TestDecodeBitmapOfWebPAndBMP decodes a WebP and a BMP, as an app that
// imports their decoders does (docs/ui/image.md).
func TestDecodeBitmapOfWebPAndBMP(t *testing.T) {
	webp, _ := base64.StdEncoding.DecodeString("UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA=")
	b, err := DecodeBitmap(webp)
	if err != nil || b.w != 1 || b.h != 1 {
		t.Errorf("WebP: %v", err)
	}
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, stripedImage(6, 4, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if b, err = DecodeBitmap(buf.Bytes()); err != nil || b.w != 6 || b.h != 4 || b.img.Pix[4] != 255 {
		t.Errorf("BMP: %v", err)
	}
}

// TestDecodeBitmapOfWebPColors decodes WebPs with losses, without and with
// transparency, in the colors Google's dwebp gives them: their planes go
// from 16 to 235, not from 0 to 255 as those of a JPEG.
func TestDecodeBitmapOfWebPColors(t *testing.T) {
	// White, black, red, blue, gray and green, 16×16 each (cwebp -q 90),
	// the second at half their opacity.
	const opaque = "UklGRnYAAABXRUJQVlA4IGoAAACQBQCdASpgABAAPi0Sh0KhoQ1SAAwBYliBigAqN8QvgH4AfsB/VecM0C7AfsBnfYsl8bLaAAD+/3yc35DveT+f//2dxIuY1//+TYAX9vM3DMmZTAsyQvVF+pyLDWdua18Koryldi1zLAAA"
	const half = "UklGRpYAAABXRUJQVlA4WAoAAAAQAAAAXwAADwAAQUxQSAUAAAABKGBEBABWUDggagAAAJAFAJ0BKmAAEAA+LRKHQqGhDVIADAFiWIGKACo3xC+AfgB+wH9V5wzQLsB+wGd9iyXxstoAAP7/fJzfkO95P5///Z3Ei5jX//5NgBf28zcMyZlMCzJC9UX6nIsNZ25rXwqivKV2LXMsAAA="
	want := [][3]int{{255, 255, 255}, {0, 0, 0}, {255, 0, 0}, {0, 0, 255}, {128, 128, 128}, {0, 161, 0}}
	for _, c := range []struct {
		file  string
		alpha int
	}{{opaque, 255}, {half, 128}} {
		data, err := base64.StdEncoding.DecodeString(c.file)
		if err != nil {
			t.Fatal(err)
		}
		check := func(b *Bitmap, err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			for i, rgb := range want {
				// The middle of each square.
				x, y := (2*i+1)*b.w/12, b.h/2
				px := b.img.Pix[(y*b.w+x)*4:][:4]
				for k, v := range rgb {
					v = v * c.alpha / 255 // premultiplied
					if d := int(px[k]) - v; d < -3 || d > 3 {
						t.Errorf("%d×%d, alpha %d, color %d: %v, want about %v", b.w, b.h, c.alpha, i, px, rgb)
						break
					}
				}
				if int(px[3]) != c.alpha {
					t.Errorf("color %d: alpha %d, want %d", i, px[3], c.alpha)
				}
			}
		}
		check(DecodeBitmap(data))
		check(DecodeBitmapScaled(data, 48))
	}
}

// TestImageRegion draws parts of a sheet of four: as they are, flipped,
// and tinted, and the whole sheet for an empty part; nothing of the parts
// around the one drawn shows at its edges.
func TestImageRegion(t *testing.T) {
	// A sheet of four 2×2 parts: red, green, blue and white.
	sheet := image.NewRGBA(image.Rect(0, 0, 4, 4))
	colors := [4]color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 255, 255}}
	for y := range 4 {
		for x := range 4 {
			sheet.Set(x, y, colors[y/2*2+x/2])
		}
	}
	// The left half of the green part red, to see it flip.
	sheet.Set(2, 0, colors[0])
	sheet.Set(2, 1, colors[0])
	bm := NewBitmap(sheet).Pixelated()
	green, white := Rect{X: 2, W: 2, H: 2}, Rect{X: 2, Y: 2, W: 2, H: 2}
	tt := NewTester(func() {
		Box().Style(style.Width(s(120)), style.Height(s(20))).Draw(func(p *Painter, r Rect) {
			p.ImageRegion(bm, green, Rect{X: r.X, Y: r.Y, W: 20, H: 20}, ImageOptions{})
			p.ImageRegion(bm, green, Rect{X: r.X + 30, Y: r.Y, W: 20, H: 20}, ImageOptions{FlipX: true})
			p.ImageRegion(bm, white, Rect{X: r.X + 60, Y: r.Y, W: 20, H: 20}, ImageOptions{Tint: style.RGB(255, 0, 0)})
			p.ImageRegion(bm, Rect{}, Rect{X: r.X + 90, Y: r.Y, W: 20, H: 20})
		})
	}, 120, 20)
	img := tt.Image()
	px := func(x, y int) color.RGBA { return img.RGBAAt(x, y) }
	for _, c := range []struct {
		x, y int
		want color.RGBA
	}{
		{5, 10, colors[0]}, {15, 10, colors[1]}, // red then green
		{35, 10, colors[1]}, {45, 10, colors[0]}, // flipped: green then red
		{65, 10, colors[0]}, {75, 10, colors[0]}, // white tinted red
		{92, 2, colors[0]}, {107, 7, colors[1]}, {92, 17, colors[2]}, {107, 17, colors[3]}, // the whole sheet
	} {
		if got := px(c.x, c.y); got != c.want {
			t.Errorf("pixel %d, %d = %v, want %v", c.x, c.y, got, c.want)
		}
	}
	// Nothing of the blue part below the green one shows at its edge.
	if got := px(15, 19); got != colors[1] {
		t.Errorf("the green part's bottom edge = %v", got)
	}
}
