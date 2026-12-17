//go:build js

package gl

import (
	"os"

	"github.com/egoist/mygo/internal/scene"
)

func init() {
	takePrepared = func(fragment string) uint32 {
		p := cur.prepared[fragment]
		delete(cur.prepared, fragment)
		return p
	}
}

// Prepare starts linking the window's programs as soon as WebGL is
// available. Polling at frame boundaries leaves the event loop free to
// service input and the rest of the page while the driver works.
func (c *Context) Prepare() {
	if !c.parallel || c.prepared != nil || os.Getenv("MYGO_GPU") == "0" {
		return
	}
	saved := cur
	defer func() { cur = saved }()
	c.MakeCurrent()
	header, plain := headers(true, c.dual)
	c.prepared = map[string]uint32{}
	queue := func(vertex, fragment string) {
		if _, ok := c.prepared[fragment]; ok {
			return
		}
		p := startLink(vertex, fragment)
		c.prepared[fragment] = p
		c.waiting = append(c.waiting, p)
	}
	vertex := header + "#define VERTEX\n" + shaderSource
	queue(vertex, header+"#define FRAGMENT\n"+shaderSource)
	for _, pass := range []string{"DOWN", "BLUR"} {
		queue(header+"#define PASS_VERTEX\n"+shaderSource, header+"#define "+pass+"\n"+shaderSource)
	}
	queue(plain+"#define OPAQUE_VERTEX\n"+classSource, plain+"#define OPAQUE_FRAGMENT\n"+classSource)
	for _, e := range scene.EarlyEffects() {
		if e.GLSL != "" {
			queue(vertex, header+EffectSource(e.GLSL))
		}
	}
}

// Ready reports whether the context's first frame can draw without
// synchronizing with the shader compiler. An unavailable extension uses
// the usual synchronous link and error handling.
func (c *Context) Ready() bool {
	for len(c.waiting) > 0 {
		if !c.v.Call("getProgramParameter", object(c.waiting[0]), glCompletionStatusKHR).Truthy() {
			return false
		}
		c.waiting = c.waiting[1:]
	}
	return true
}

// DiscardPrepared releases unclaimed programs when the window closes.
func (c *Context) DiscardPrepared() {
	for _, p := range c.prepared {
		c.v.Call("deleteProgram", object(p))
		delete(objects, p)
	}
	c.prepared = nil
	c.waiting = nil
}
