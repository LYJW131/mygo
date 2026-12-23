package aac

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"syscall/js"

	"github.com/egoist/mygo/audio/mp4"
)

// NewCodec keeps AAC-LC on the synchronous Go decoder. HE-AAC uses the
// browser's AudioDecoder. Opening a stream is synchronous; read its packets
// on a goroutine of their own, as audio.OpenStream does.
func NewCodec(asc []byte) (mp4.Codec, error) {
	cfg, err := parseASC(asc)
	if err != nil {
		return nil, err
	}
	if cfg.sbrRate == 0 {
		return newLCCodec(asc)
	}
	g := js.Global()
	decoder := g.Get("AudioDecoder")
	if !decoder.Truthy() || !decoder.Get("isConfigSupported").Truthy() || !g.Get("EncodedAudioChunk").Truthy() {
		return nil, fmt.Errorf("aac: HE-AAC requires WebCodecs in a secure context: %w", errors.ErrUnsupported)
	}
	name := "mp4a.40.5"
	if cfg.ps {
		name = "mp4a.40.29"
	}
	config := js.ValueOf(map[string]any{
		"codec": name, "sampleRate": cfg.SampleRate(),
		"numberOfChannels": cfg.outputChannels(), "description": jsBytes(asc),
	})
	// isConfigSupported needs a turn of the JS event loop. Inside an
	// event, use the synchronous media type hint and let configure make
	// the final check on the stream's decoding goroutine.
	if inCallback() {
		if doc := g.Get("document"); doc.Truthy() {
			audio := doc.Call("createElement", "audio")
			if audio.Call("canPlayType", `audio/mp4; codecs="`+name+`"`).String() == "" {
				return nil, fmt.Errorf("aac: %s: %w", name, errors.ErrUnsupported)
			}
		}
	} else {
		support, err := awaitAudio(decoder.Call("isConfigSupported", config))
		if err != nil {
			return nil, err
		}
		if !support.Get("supported").Bool() {
			return nil, fmt.Errorf("aac: WebCodecs %s: %w", name, errors.ErrUnsupported)
		}
	}
	return &webCodec{aacConfig: cfg, config: config}, nil
}

// syscall/js callbacks must return before a Promise can settle. MyGo can
// also dispatch the callback synchronously to its main goroutine. Check
// the caller, not a global flag: a stream started by the same event can
// safely wait on its own goroutine.
func inCallback() bool {
	var pcs [128]uintptr
	n := runtime.Callers(2, pcs[:])
	stack := runtime.CallersFrames(pcs[:n])
	for {
		f, more := stack.Next()
		if f.Function == "syscall/js.handleEvent" || strings.Contains(f.Function, "/internal/web.(*Backend).sync.") {
			return true
		}
		if !more {
			return n == len(pcs) // don't block on a truncated stack
		}
	}
}

func jsBytes(b []byte) js.Value {
	v := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(v, b)
	return v
}

func awaitAudio(promise js.Value) (js.Value, error) {
	done := make(chan js.Value, 1)
	var err error
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- args[0]
		return nil
	})
	defer ok.Release()
	fail := js.FuncOf(func(_ js.Value, args []js.Value) any {
		err = webError(args[0])
		done <- js.Undefined()
		return nil
	})
	defer fail.Release()
	promise.Call("then", ok, fail)
	result := <-done
	return result, err
}

func webError(v js.Value) error {
	return fmt.Errorf("aac: WebCodecs: %s", js.Global().Get("String").Invoke(v).String())
}

type webCodec struct {
	aacConfig
	config  js.Value
	active  *webDecoder
	cleanup runtime.Cleanup
	frames  int64
	err     error
}

// The callbacks and the cleanup own the queues, never the codec. Dropping
// a partially read stream can then release its decoder and pending frames.
type webDecoder struct {
	decoder, output js.Value
	wake            js.Func
	ready           chan struct{}
	err             error
}

func (c *webCodec) start() {
	d := &webDecoder{output: js.Global().Get("Array").New(), ready: make(chan struct{}, 1)}
	d.wake = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if args[0].Type() != js.TypeObject || args[0].Get("type").String() != "dequeue" {
			d.err = webError(args[0])
		}
		select {
		case d.ready <- struct{}{}:
		default:
		}
		return nil
	})
	c.active = d
	c.cleanup = runtime.AddCleanup(c, (*webDecoder).close, d)
	d.decoder = js.Global().Get("AudioDecoder").New(map[string]any{
		"output": d.output.Get("push").Call("bind", d.output),
		"error":  d.wake,
	})
	d.decoder.Set("ondequeue", d.wake)
	d.decoder.Call("configure", c.config)
}

func (d *webDecoder) close() {
	if d.decoder.Truthy() {
		d.decoder.Set("ondequeue", js.Null())
		if d.decoder.Get("state").String() != "closed" {
			d.decoder.Call("close")
		}
	}
	for d.output.Length() != 0 {
		d.output.Call("shift").Call("close")
	}
	d.wake.Release()
}

func (c *webCodec) Close() error {
	if c.active != nil {
		c.cleanup.Stop()
		c.active.close()
		c.active = nil
	}
	return nil
}

func (c *webCodec) Reset() {
	c.Close()
	c.frames, c.err = 0, nil
}

func (c *webCodec) Err() error { return c.err }

// A synchronous DOM exception (e.g. from decode or copyTo) and an
// asynchronous decoder failure both end the stream rather than losing
// one packet at a time until EOF.
func (c *webCodec) finish(err *error) {
	if p := recover(); p != nil {
		e, ok := p.(js.Error)
		if !ok {
			panic(p)
		}
		*err = webError(e.Value)
	}
	if *err != nil {
		c.err = *err
		c.Close()
	}
}

var errCallback = errors.New("aac: read HE-AAC on a separate goroutine, not in a JavaScript callback")

func (c *webCodec) Decode(dst []float32, packet []byte) (out []float32, err error) {
	if c.err != nil {
		return dst, c.err
	}
	if len(packet) == 0 {
		return dst, errors.New("aac: empty packet")
	}
	defer c.finish(&err)
	if inCallback() {
		return dst, errCallback
	}
	if c.active == nil {
		c.start()
	}
	d := c.active
	if d.err != nil {
		return dst, d.err
	}
	d.decoder.Call("decode", js.Global().Get("EncodedAudioChunk").New(map[string]any{
		"type": "key", "timestamp": c.frames * 1_000_000 / int64(c.SampleRate()), "data": jsBytes(packet),
	}))
	c.frames += int64(c.PacketFrames())
	// Bound requests without flushing: a flush can discard AAC overlap
	// and SBR history. Only flush at the end of the stream.
	for d.err == nil && d.decoder.Get("decodeQueueSize").Int() >= 3 {
		<-d.ready
	}
	return c.read(dst)
}

func (c *webCodec) Drain(dst []float32) (out []float32, err error) {
	if c.active == nil {
		return dst, c.err
	}
	defer c.finish(&err)
	defer c.Close()
	if inCallback() {
		return dst, errCallback
	}
	if c.active.err != nil {
		return dst, c.active.err
	}
	if _, err := awaitAudio(c.active.decoder.Call("flush")); err != nil {
		return dst, err
	}
	return c.read(dst)
}

func (c *webCodec) read(dst []float32) ([]float32, error) {
	d := c.active
	if d.err != nil {
		return dst, d.err
	}
	for d.output.Length() != 0 {
		frame := d.output.Index(0)
		n, channels := frame.Get("numberOfFrames").Int(), frame.Get("numberOfChannels").Int()
		if frame.Get("sampleRate").Int() != c.SampleRate() || channels != c.outputChannels() {
			return dst, errors.New("aac: unexpected WebCodecs output format")
		}
		// f32-planar is the only conversion required by WebCodecs.
		buf := js.Global().Get("Uint8Array").New(n * 4)
		pcm := make([]byte, n*4)
		start := len(dst)
		dst = append(dst, make([]float32, n*2)...)
		for ch := range min(2, channels) {
			frame.Call("copyTo", buf, map[string]any{"planeIndex": ch, "format": "f32-planar"})
			js.CopyBytesToGo(pcm, buf)
			for i := range n {
				v := math.Float32frombits(binary.LittleEndian.Uint32(pcm[i*4:]))
				dst[start+2*i+ch] = v
				if channels == 1 {
					dst[start+2*i+1] = v
				}
			}
		}
		d.output.Call("shift").Call("close")
	}
	return dst, nil
}
