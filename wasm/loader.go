// Package wasm provides the browser loader used by mygo build and mygo dev
// for applications that package their own web assets.
package wasm

import (
	"os"
	"path/filepath"
)

// Loader returns wasm_exec.js from the Go toolchain rooted at goroot,
// including MyGo's WebGL helpers. Pass the GOROOT of the Go command that
// built the WebAssembly module. An unmodified wasm_exec.js still works.
func Loader(goroot string) ([]byte, error) {
	base, err := os.ReadFile(filepath.Join(goroot, "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return nil, err
	}
	return append(base, webGL...), nil
}

// Keep the helper on the loader's own Go constructor, off the global
// namespace. The versioned key allows a new loader to run an older app.
const webGL = `
;(() => {
  const go = globalThis.Go;
  if (typeof go !== "function" || !Object.isExtensible(go)) return;
  const key = Symbol.for("github.com/egoist/mygo/gl/instancePointers.v1");
  if (key in go) return;
  Object.defineProperty(go, key, {
    value(gl, count, offset) {
      for (let i = 0; i < count; i++) {
        gl.vertexAttribPointer(i, 4, gl.FLOAT, false, count * 16, offset + i * 16);
      }
    }
  });
})();
`
