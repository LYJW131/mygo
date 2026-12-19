package aac

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"syscall/js"

	"github.com/egoist/mygo/audio/mp4"
)

// NewCodec keeps AAC-LC on the synchronous Go decoder. HE-AAC requires
// WebCodecs. Open and read it off the JS callback stack, like a stream.
func NewCodec(asc []byte) (mp4.Codec, error) {
	cfg, err := parseASC(asc)
	if err != nil {
		return nil, err
	}
	if cfg.sbrRate == 0 {
		return newLCCodec(asc)
	}
	if !js.Global().Get("AudioDecoder").Truthy() {
		return nil, errors.New("aac: HE-AAC requires WebCodecs in a secure context")
	}
	name := "mp4a.40.5"
	if cfg.ps {
		name = "mp4a.40.29"
	}
	desc := js.Global().Get("Uint8Array").New(len(asc))
	js.CopyBytesToJS(desc, asc)
	config := js.ValueOf(map[string]any{
		"codec": name, "sampleRate": cfg.SampleRate(), "numberOfChannels": cfg.outputChannels(), "description": desc,
	})
	support, err := awaitAudio(js.Global().Get("AudioDecoder").Call("isConfigSupported", config))
	if err != nil {
		return nil, err
	}
	if !support.Get("supported").Bool() {
		return nil, fmt.Errorf("aac: WebCodecs does not support %s", name)
	}
	return &webCodec{aacConfig: cfg, config: config}, nil
}

func awaitAudio(promise js.Value) (js.Value, error) {
	done := make(chan js.Value, 1)
	var err error
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any { done <- args[0]; return nil })
	fail := js.FuncOf(func(_ js.Value, args []js.Value) any {
		err = fmt.Errorf("aac: WebCodecs: %s", args[0].Get("message").String())
		done <- js.Undefined()
		return nil
	})
	promise.Call("then", ok, fail)
	result := <-done
	ok.Release()
	fail.Release()
	return result, err
}

type webCodec struct {
	aacConfig
	config, decoder, output js.Value
	ready                   chan struct{}
	frames                  int64
}

func (c *webCodec) Reset() {
	defer runtime.KeepAlive(c)
	if c.decoder.Truthy() && c.decoder.Get("state").String() != "closed" {
		c.decoder.Call("reset")
		closeFrames(c.output)
		c.decoder.Call("configure", c.config)
	}
	c.frames = 0
}

func closeFrames(output js.Value) {
	for output.Length() != 0 {
		output.Call("shift").Call("close")
	}
}

func (c *webCodec) Decode(dst []float32, packet []byte) ([]float32, error) {
	if len(packet) == 0 {
		return dst, errors.New("aac: empty packet")
	}
	if !c.decoder.Truthy() {
		// Bind JS callbacks to the queues, not the Go codec, so an abandoned
		// stream and its decoder can be collected independently.
		c.output = js.Global().Get("Array").New()
		ready := make(chan struct{}, 1)
		c.ready = ready
		wake := js.FuncOf(func(js.Value, []js.Value) any {
			select {
			case ready <- struct{}{}:
			default:
			}
			return nil
		})
		c.decoder = js.Global().Get("AudioDecoder").New(map[string]any{
			"output": c.output.Get("push").Call("bind", c.output),
			"error":  wake,
		})
		c.decoder.Set("ondequeue", wake)
		output := c.output
		runtime.AddCleanup(c, func(dec js.Value) {
			dec.Set("ondequeue", js.Null())
			if dec.Get("state").String() != "closed" {
				dec.Call("close")
			}
			closeFrames(output)
			wake.Release()
		}, c.decoder)
		c.decoder.Call("configure", c.config)
	}
	defer runtime.KeepAlive(c)
	if c.decoder.Get("state").String() == "closed" {
		return dst, errors.New("aac: WebCodecs decoder closed")
	}
	data := js.Global().Get("Uint8Array").New(len(packet))
	js.CopyBytesToJS(data, packet)
	c.decoder.Call("decode", js.Global().Get("EncodedAudioChunk").New(map[string]any{
		"type": "key", "timestamp": c.frames * 1000000 / int64(c.SampleRate()), "data": data,
	}))
	c.frames += int64(c.PacketFrames())
	// Bound requests without flushing: flush can discard AAC overlap and
	// SBR history, so only drain once, at the end of the stream.
	for c.decoder.Get("decodeQueueSize").Int() >= 3 {
		<-c.ready
	}
	return c.read(dst)
}

func (c *webCodec) Drain(dst []float32) ([]float32, error) {
	defer runtime.KeepAlive(c)
	if !c.decoder.Truthy() {
		return dst, nil
	}
	if c.decoder.Get("state").String() == "closed" {
		return dst, errors.New("aac: WebCodecs decoder closed")
	}
	if _, err := awaitAudio(c.decoder.Call("flush")); err != nil {
		return dst, err
	}
	return c.read(dst)
}

func (c *webCodec) read(dst []float32) ([]float32, error) {
	for c.output.Length() != 0 {
		frame := c.output.Call("shift")
		n, channels := frame.Get("numberOfFrames").Int(), frame.Get("numberOfChannels").Int()
		if frame.Get("sampleRate").Int() != c.SampleRate() || channels != c.outputChannels() {
			frame.Call("close")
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
		frame.Call("close")
	}
	return dst, nil
}
