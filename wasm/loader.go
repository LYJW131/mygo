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
  install("text/glyphPixels.v1", (ctx, text, scale, dx) => {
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
    return [left, top, w, h, ctx.getImageData(0, 0, w, h).data];
  });
})();
`
