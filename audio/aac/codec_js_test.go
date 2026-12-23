package aac_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"syscall/js"
	"testing"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/audio/mp4"
)

func TestWebWithoutAudioDecoder(t *testing.T) {
	g := js.Global()
	original := g.Get("AudioDecoder")
	g.Set("AudioDecoder", js.Undefined())
	defer g.Set("AudioDecoder", original)
	if _, err := mp4.NewDecoder(bytes.NewReader(he)); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("without WebCodecs: %v", err)
	}
	lc := mp4.Track{Codec: "mp4a", Config: []byte{0x12, 0x10}}
	if !lc.Decodable() {
		t.Fatal("AAC-LC should not need WebCodecs")
	}
}

// Only the asynchronous probe is mocked. A callback waiting even for an
// already resolved Promise would deadlock the JS event loop.
func TestWebCallback(t *testing.T) {
	g := js.Global()
	decoder, chunk := g.Get("AudioDecoder"), g.Get("EncodedAudioChunk")
	defer g.Set("AudioDecoder", decoder)
	defer g.Set("EncodedAudioChunk", chunk)
	probes := 0
	probe := js.FuncOf(func(js.Value, []js.Value) any {
		probes++
		return g.Get("Promise").Call("resolve", map[string]any{"supported": false})
	})
	defer probe.Release()
	g.Set("AudioDecoder", map[string]any{"isConfigSupported": probe})
	g.Set("EncodedAudioChunk", g.Get("Object"))
	tr, err := mp4.ReadTrack(bytes.NewReader(he), int64(len(he)))
	if err != nil {
		t.Fatal(err)
	}
	if tr.Decodable() || probes != 1 {
		t.Fatal("ignored a negative WebCodecs capability probe")
	}
	var readErr error
	cb := js.FuncOf(func(js.Value, []js.Value) any {
		_ = tr.Decodable()
		_, readErr = audio.DecodeSound(he)
		return nil
	})
	defer cb.Release()
	cb.Invoke()
	if probes != 1 || readErr == nil || !strings.Contains(readErr.Error(), "separate goroutine") && !errors.Is(readErr, errors.ErrUnsupported) {
		t.Fatalf("callback: %d probes, %v", probes, readErr)
	}
}

// A decoder may fail after accepting a configuration. Wake the reader
// even when its input queue was full, and don't turn the failure into EOF.
func TestWebDecoderFailure(t *testing.T) {
	g := js.Global()
	decoder, chunk := g.Get("AudioDecoder"), g.Get("EncodedAudioChunk")
	defer g.Set("AudioDecoder", decoder)
	defer g.Set("EncodedAudioChunk", chunk)
	g.Set("EncodedAudioChunk", g.Get("Object"))
	probe := js.FuncOf(func(js.Value, []js.Value) any {
		return g.Get("Promise").Call("resolve", map[string]any{"supported": true})
	})
	defer probe.Release()
	var fail js.Value
	decode := js.FuncOf(func(js.Value, []js.Value) any {
		g.Call("queueMicrotask", fail.Call("bind", js.Null(), g.Get("Error").New("codec failure")))
		return nil
	})
	defer decode.Release()
	closed := 0
	closeDecoder := js.FuncOf(func(js.Value, []js.Value) any { closed++; return nil })
	defer closeDecoder.Release()
	construct := js.FuncOf(func(_ js.Value, args []js.Value) any {
		fail = args[1].Index(0).Get("error")
		return map[string]any{
			"configure": g.Get("Function").Get("prototype"), "decode": decode,
			"decodeQueueSize": 3, "close": closeDecoder,
		}
	})
	defer construct.Release()
	ctor := g.Get("Proxy").New(g.Get("Object"), map[string]any{"construct": construct})
	// Proxy assignments would mutate Object, so put the probe on a bound
	// constructor instead.
	ctor = ctor.Call("bind", js.Null())
	ctor.Set("isConfigSupported", probe)
	g.Set("AudioDecoder", ctor)
	_, err := audio.DecodeSound(he)
	if err == nil || !strings.Contains(err.Error(), "codec failure") || closed != 1 {
		t.Fatalf("decoder failure: %v, closed %d times", err, closed)
	}
}

func TestWebStreamFromCallback(t *testing.T) {
	tr, err := mp4.ReadTrack(bytes.NewReader(heV2), int64(len(heV2)))
	if err != nil {
		t.Fatal(err)
	}
	if !tr.Decodable() {
		t.Skip("no HE-AAC v2 in WebCodecs")
	}
	var d audio.Decoder
	var player *audio.Player
	var decodable bool
	cb := js.FuncOf(func(js.Value, []js.Value) any {
		decodable = tr.Decodable()
		player, err = audio.OpenStream(bytes.NewReader(heV2))
		if err == nil {
			d, err = mp4.NewDecoder(bytes.NewReader(heV2))
		}
		return nil
	})
	defer cb.Release()
	cb.Invoke()
	if err != nil || !decodable {
		t.Fatalf("opening in a callback: decodable=%v, %v", decodable, err)
	}
	defer player.Close()
	defer d.(io.Closer).Close()
	// Leave pending output in the first decoder, then seek before EOF.
	buf := make([]float32, 512)
	if n, err := d.Read(buf); err != nil || n == 0 {
		t.Fatalf("first read: %d, %v", n, err)
	}
	if err := d.SetPosition(37421); err != nil {
		t.Fatal(err)
	}
	var frames int64
	for {
		n, err := d.Read(buf)
		frames += int64(n / 2)
		if err == io.EOF {
			break
		}
		if err != nil || n == 0 {
			t.Fatalf("after seek: %d, %v", n, err)
		}
	}
	if frames != d.Len()-37421 || player.Err() != nil {
		t.Fatalf("after seek: %d frames, player error: %v", frames, player.Err())
	}
}
