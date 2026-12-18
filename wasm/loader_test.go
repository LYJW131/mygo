package wasm

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Each batch starts partway through the instance buffer. Check the stride
// and byte offsets, including when the same loader starts a second canvas.
func TestLoaderInstancePointers(t *testing.T) {
	t.Parallel()
	runLoader(t, `
const assert = require("node:assert/strict");
const bind = Go[Symbol.for("github.com/egoist/mygo/gl/instancePointers.v1")];
for (const start of [224, 0]) {
  const actual = [];
  const gl = { FLOAT: 5126, vertexAttribPointer(...args) { actual.push(args); } };
  bind(gl, 14, start);
  assert.deepEqual(actual, Array.from({length:14}, (_,i) => [i,4,5126,false,224,start + 16*i]));
}
`)
}

// Negative bearings, a fractional origin and a scaled em must all be
// included in the padded box. Only Go grows the underlying canvas.
func TestLoaderGlyphPixels(t *testing.T) {
	t.Parallel()
	runLoader(t, `
const assert = require("node:assert/strict");
const pixels = Go[Symbol.for("github.com/egoist/mygo/text/glyphPixels.v1")];
let scale = 1;
const ctx = {
  measureText() {
    return {actualBoundingBoxLeft:1.5, actualBoundingBoxRight:6,
            actualBoundingBoxAscent:8.25, actualBoundingBoxDescent:2};
  },
  clearRect(x,y,w,h) { assert.deepEqual([x,y,w,h],[0,0,18,23]); },
  setTransform(s) { scale = s; },
  fillText(text,x,y) { assert.deepEqual([text,scale,x,y],["f",2,2.125,9]); },
  getImageData(x,y,w,h) { assert.deepEqual([x,y,w,h,scale],[0,0,18,23,1]); return {data:42}; }
};
assert.deepEqual(pixels(ctx,"f",2,.25), [-4,-18,18,23,42]);
assert.equal(pixels(ctx,"f",10,.25), null);
`)
}

func TestLoaderMeasureWidth(t *testing.T) {
	t.Parallel()
	runLoader(t, `
const assert = require("node:assert/strict");
const width = Go[Symbol.for("github.com/egoist/mygo/text/measureWidth.v1")];
const ctx = {
  measureText(text) {
    return {width: this.widths.get(text)};
  },
  widths: new Map([["𝄞",7.5],["旅",11],["AV",15.25],["",0]])
};
assert.equal(width(ctx,0x1d11e),7.5);
assert.equal(width(ctx,0x65c5),11);
assert.equal(width(ctx,"AV"),15.25);
assert.equal(width(ctx,""),0);
`)
}

func runLoader(t *testing.T, test string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("test needs Node.js")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "lib", "wasm")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wasm_exec.js"), []byte("globalThis.Go = class {} // no newline"), 0644); err != nil {
		t.Fatal(err)
	}
	loader, err := Loader(root)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--disallow-code-generation-from-strings", "-e", string(loader)+test).CombinedOutput(); err != nil {
		t.Fatalf("run loader: %v\n%s", err, out)
	}
}

// Bearings are signed bytes only on the packed path. The old loader's
// array remains available to callers without a buffer or with distant ink.
func TestLoaderGlyphBytes(t *testing.T) {
	t.Parallel()
	runLoader(t, `
const assert = require("node:assert/strict");
const render = Go[Symbol.for("github.com/egoist/mygo/text/glyphBytes.v1")];
const bytes = new Uint8Array(4 + 4*64*64);
const data = new Uint8ClampedArray(4*5*7);
data.set([17,23,14,32],data.length-4);
let left = -1;
const ctx = {
  measureText(text) {
    assert.equal(text, "𠮷");
    return {actualBoundingBoxLeft:-left-1, actualBoundingBoxRight:4+left,
            actualBoundingBoxAscent:4, actualBoundingBoxDescent:1};
  },
  clearRect() {}, setTransform() {}, fillText() {},
  getImageData() { return {data}; }
};
for (left of [-129,-128,-1,127,128]) {
  const result = render(ctx,0x20bb7,1,0,bytes);
  if (left < -128 || left > 127) {
    assert.deepEqual(result,[left,-5,5,7,data]);
  } else {
    assert.equal(result,4+data.length);
    assert.deepEqual(Array.from(bytes.subarray(0,result)),[left&255,251,5,7,...data]);
  }
}
`)
}

func TestLoaderGlyphMask(t *testing.T) {
	t.Parallel()
	runLoader(t, `
const assert = require("node:assert/strict");
const render = Go[Symbol.for("github.com/egoist/mygo/text/glyphMask.v1")];
const bytes = new Uint8Array(5 + 4*64*64);
let data = new Uint8ClampedArray(4*5*5);
const ctx = {
  measureText() {
    return {actualBoundingBoxLeft:1, actualBoundingBoxRight:2,
            actualBoundingBoxAscent:2, actualBoundingBoxDescent:1};
  },
  clearRect() {}, setTransform() {}, fillText() {},
  getImageData() { return {data}; }
};
// Empty ink returns 0.
assert.equal(render(ctx, 65, 1, 0, 200, bytes), 0);
// Grayscale ink crops to [x0..x1, y0..y1] and packs 1-byte alpha.
data.set([200, 200, 200, 128], 4*(1*5+2));
data.set([220, 220, 220, 255], 4*(3*5+3));
let n = render(ctx, 65, 1, 0, 200, bytes);
assert.equal(n, 5 + 2*3);
assert.deepEqual(Array.from(bytes.subarray(0, n)), [0, 254, 2, 3, 0, 128, 0, 0, 0, 0, 255]);
// Color pixel sets color=1 and premultiplies RGB.
data.set([255, 0, 0, 128], 4*(2*5+2));
n = render(ctx, 0x1f642, 1, 0, 200, bytes);
assert.equal(n, 5 + 4*2*3);
assert.equal(bytes[4], 1);
assert.deepEqual(Array.from(bytes.subarray(5 + 4*2, 5 + 4*3)), [128, 0, 0, 128]);
`)
}
