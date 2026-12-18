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
	const test = `
const assert = require("node:assert/strict");
const bind = Go[Symbol.for("github.com/egoist/mygo/gl/instancePointers.v1")];
for (const start of [224, 0]) {
  const actual = [];
  const gl = { FLOAT: 5126, vertexAttribPointer(...args) { actual.push(args); } };
  bind(gl, 14, start);
  assert.deepEqual(actual, Array.from({length:14}, (_,i) => [i,4,5126,false,224,start + 16*i]));
}
`
	if out, err := exec.Command(node, "--disallow-code-generation-from-strings", "-e", string(loader)+test).CombinedOutput(); err != nil {
		t.Fatalf("run loader: %v\n%s", err, out)
	}
}
