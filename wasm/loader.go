// Package wasm provides the browser loader used by mygo build and mygo dev
// for applications that package their own web assets.
package wasm

import (
	"os"
	"path/filepath"
)

// Loader returns wasm_exec.js from the Go toolchain rooted at goroot,
// including MyGo's rendering helpers. Pass the GOROOT of the Go command that
// built the WebAssembly module. An unmodified wasm_exec.js still works.
func Loader(goroot string) ([]byte, error) {
	base, err := os.ReadFile(filepath.Join(goroot, "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return nil, err
	}
	return append(base, helpers...), nil
}

// Keep the helpers on the loader's own Go constructor, off the global
// namespace. The versioned key allows a new loader to run an older app.
const helpers = `
;(() => {
  const go = globalThis.Go;
  if (typeof go !== "function" || !Object.isExtensible(go)) return;

  function install(name, value) {
    const key = Symbol.for("github.com/egoist/mygo/" + name);
    if (!(key in go)) Object.defineProperty(go, key, {value});
  }
  install("gl/instancePointers.v1", (gl, count, offset) => {
    for (let i = 0; i < count; i++) {
      gl.vertexAttribPointer(i, 4, gl.FLOAT, false, count * 16, offset + i * 16);
    }
  });

  install("text/measureWidth.v1", (ctx, text) =>
    ctx.measureText(typeof text === "number" ? String.fromCodePoint(text) : text).width);

  // Mirror canvasEngine.glyph's padded ink box. Leave any resizing to Go.
  function glyphPixels(ctx, text, scale, dx, bytes) {
    if (typeof text === "number") text = String.fromCodePoint(text);
    const m = ctx.measureText(text);
    const left = Math.floor(dx - scale * m.actualBoundingBoxLeft) - 1;
    const top = Math.floor(-scale * m.actualBoundingBoxAscent) - 1;
    const w = Math.ceil(dx + scale * m.actualBoundingBoxRight) + 1 - left;
    const h = Math.ceil(scale * m.actualBoundingBoxDescent) + 1 - top;
    if (!(w > 2 && h > 2 && w <= 64 && h <= 64)) return null;
    ctx.clearRect(0, 0, w, h);
    ctx.setTransform(scale, 0, 0, scale, 0, 0);
    ctx.fillText(text, (dx - left) / scale, -top / scale);
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    const data = ctx.getImageData(0, 0, w, h).data;
    // A four-byte header and unmodified RGBA, in one copy to Go. An old
    // app supplies no buffer. Unusual bearings keep the full precision.
    if (bytes && left >= -128 && left < 128 && top >= -128 && top < 128) {
      bytes[0] = left;
      bytes[1] = top;
      bytes[2] = w;
      bytes[3] = h;
      bytes.set(data, 4);
      return 4 + data.length;
    }
    return [left, top, w, h, data];
  }
  install("text/glyphPixels.v1", glyphPixels);
  install("text/glyphBytes.v1", glyphPixels);

  // Crop to ink, detect color vs grayscale, and pack 1-byte coverage masks
  // (or premultiplied RGBA for color glyphs) inside JS so Go receives a
  // minimal slice without per-pixel Wasm scanning.
  function glyphMask(ctx, text, scale, dx, gray, bytes) {
    if (typeof text === "number") text = String.fromCodePoint(text);
    const m = ctx.measureText(text);
    const left = Math.floor(dx - scale * m.actualBoundingBoxLeft) - 1;
    const top = Math.floor(-scale * m.actualBoundingBoxAscent) - 1;
    const w = Math.ceil(dx + scale * m.actualBoundingBoxRight) + 1 - left;
    const h = Math.ceil(scale * m.actualBoundingBoxDescent) + 1 - top;
    if (!(w > 2 && h > 2 && w <= 64 && h <= 64)) return null;
    ctx.clearRect(0, 0, w, h);
    ctx.setTransform(scale, 0, 0, scale, 0, 0);
    ctx.fillText(text, (dx - left) / scale, -top / scale);
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    const data = ctx.getImageData(0, 0, w, h).data;
    let x0 = w, y0 = h, x1 = 0, y1 = 0;
    for (let y = 0; y < h; y++) {
      const row = y * w * 4;
      let x = 0;
      while (x < w && data[row + x * 4 + 3] === 0) x++;
      if (x === w) continue;
      let r = w;
      while (r > x + 1 && data[row + r * 4 - 1] === 0) r--;
      if (x < x0) x0 = x;
      if (y < y0) y0 = y;
      if (r > x1) x1 = r;
      y1 = y + 1;
    }
    if (x0 >= x1) return 0;
    const cw = x1 - x0, ch = y1 - y0;
    const cleft = left + x0, ctop = top + y0;
    if (!(bytes && cleft >= -128 && cleft < 128 && ctop >= -128 && ctop < 128)) {
      return [left, top, w, h, data];
    }
    let color = false;
    const lo = gray - 32, hi = gray + 32;
    for (let y = y0; y < y1 && !color; y++) {
      let off = (y * w + x0) * 4;
      for (let x = 0; x < cw; x++, off += 4) {
        if (data[off + 3] > 32 && (data[off] < lo || data[off] > hi || data[off + 1] < lo || data[off + 1] > hi || data[off + 2] < lo || data[off + 2] > hi)) {
          color = true;
          break;
        }
      }
    }
    bytes[0] = cleft;
    bytes[1] = ctop;
    bytes[2] = cw;
    bytes[3] = ch;
    bytes[4] = color ? 1 : 0;
    let dst = 5;
    if (!color) {
      for (let y = y0; y < y1; y++) {
        let off = (y * w + x0) * 4 + 3;
        for (let x = 0; x < cw; x++, off += 4) bytes[dst++] = data[off];
      }
      return dst;
    }
    for (let y = y0; y < y1; y++) {
      let off = (y * w + x0) * 4;
      for (let x = 0; x < cw; x++, off += 4) {
        const al = data[off + 3];
        bytes[dst++] = ((data[off] * al + 127) / 255) | 0;
        bytes[dst++] = ((data[off + 1] * al + 127) / 255) | 0;
        bytes[dst++] = ((data[off + 2] * al + 127) / 255) | 0;
        bytes[dst++] = al;
      }
    }
    return dst;
  }
  install("text/glyphMask.v1", glyphMask);
})();
`
