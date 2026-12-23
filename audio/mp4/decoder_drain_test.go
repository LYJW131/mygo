package mp4

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"testing"
)

type delayedCodec struct {
	pending    []float32
	drainCalls int
	resetCalls int
}

func (c *delayedCodec) SampleRate() int { return 1 }
func (c *delayedCodec) Preroll() int    { return 0 }
func (c *delayedCodec) PacketFrames() int {
	return 2
}

func (c *delayedCodec) Decode(dst []float32, packet []byte) ([]float32, error) {
	out := append(dst, c.pending...)
	c.pending = []float32{float32(packet[0]), float32(packet[0]), float32(packet[0]), float32(packet[0])}
	return out, nil
}

func (c *delayedCodec) Drain(dst []float32) ([]float32, error) {
	c.drainCalls++
	out := append(dst, c.pending...)
	c.pending = nil
	return out, nil
}

func (c *delayedCodec) Reset() {
	c.resetCalls++
	c.pending = nil
}

func readDecoder(t *testing.T, d *decoder) []float32 {
	t.Helper()
	var out []float32
	buf := make([]float32, 8)
	for {
		n, err := d.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
			return out
		}
		if n == 0 {
			t.Fatal("decoder returned no samples without an error")
		}
	}
}

// A delayed codec's final packet is drained once, and its output is still
// clipped to the track length. Seeking resets the drain state for another pass.
func TestDecoderDrainsAtEOFAndAfterSeek(t *testing.T) {
	codec := &delayedCodec{}
	d := &decoder{
		r:      bytes.NewReader([]byte{1, 2}),
		codec:  codec,
		rate:   1,
		offs:   []int64{0, 1},
		sizes:  []int{1, 1},
		ends:   []int64{2, 4},
		prime:  2,
		frames: 1,
		exact:  true,
		skip:   2,
	}

	want := []float32{2, 2}
	if got := readDecoder(t, d); !reflect.DeepEqual(got, want) {
		t.Fatalf("first read = %v, want %v", got, want)
	}
	if codec.drainCalls != 1 {
		t.Fatalf("Drain called %d times, want once", codec.drainCalls)
	}

	if err := d.SetPosition(0); err != nil {
		t.Fatal(err)
	}
	if got := readDecoder(t, d); !reflect.DeepEqual(got, want) {
		t.Fatalf("read after seek = %v, want %v", got, want)
	}
	if codec.drainCalls != 2 || codec.resetCalls != 1 {
		t.Fatalf("after seek Drain calls = %d, Reset calls = %d, want 2 and 1", codec.drainCalls, codec.resetCalls)
	}
}

type readErrorReader struct{}

var errPacketRead = errors.New("packet read failed")

func (readErrorReader) ReadAt([]byte, int64) (int, error) { return 0, errPacketRead }

// A packet read error returns before EOF handling, so it must not drain the codec.
func TestDecoderDoesNotDrainOnPacketReadError(t *testing.T) {
	codec := &delayedCodec{}
	d := &decoder{
		r:      readErrorReader{},
		codec:  codec,
		rate:   1,
		offs:   []int64{0},
		sizes:  []int{1},
		ends:   []int64{2},
		frames: 2,
		exact:  true,
	}

	buf := make([]float32, 4)
	if _, err := d.Read(buf); !errors.Is(err, errPacketRead) {
		t.Fatalf("Read error = %v, want %v", err, errPacketRead)
	}
	if codec.drainCalls != 0 {
		t.Fatalf("Drain called %d times after packet error, want none", codec.drainCalls)
	}
}

type failingCodec struct {
	delayedCodec
	failure error
	closed  bool
}

func (c *failingCodec) Decode(dst []float32, packet []byte) ([]float32, error) {
	if packet[0] == 1 {
		return dst, errors.New("bad packet")
	}
	c.failure = errors.New("decoder closed")
	return dst, c.failure
}

func (c *failingCodec) Err() error { return c.failure }
func (c *failingCodec) Close() error {
	c.closed = true
	return nil
}

func TestDecoderStopsOnCodecFailure(t *testing.T) {
	c := &failingCodec{}
	d := &decoder{
		r: bytes.NewReader([]byte{1, 2, 3}), codec: c,
		offs: []int64{0, 1, 2}, sizes: []int{1, 1, 1},
	}
	if n, err := d.Read(make([]float32, 4)); n != 0 || err == nil || err != c.failure {
		t.Fatalf("read %d, %v, want the decoder failure", n, err)
	}
	if d.next != 2 || c.drainCalls != 0 {
		t.Fatalf("read %d packets, drained %d times", d.next, c.drainCalls)
	}
	if err := d.Close(); err != nil || !c.closed {
		t.Fatalf("closing the decoder: %v, codec closed: %v", err, c.closed)
	}
}
