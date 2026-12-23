//go:build (darwin && !ios) || windows || (linux && !android && (amd64 || arm64 || loong64)) || js

package aac_test

import (
	"bytes"
	_ "embed"
	"errors"
	"io"
	"math"
	"runtime"
	"testing"

	"github.com/egoist/mygo/audio/internal/audiotest"
	"github.com/egoist/mygo/audio/mp4"
)

// Embed the fixtures so the playback test runs in a browser too.
//
//go:embed testdata/he.m4a
var he []byte

//go:embed testdata/he-v2.m4a
var heV2 []byte

// 1.6 seconds, 48 kHz stereo, 440 Hz left and 660 Hz right, encoded with
// fdkaac -p 5 -b 64000 and -p 29 -b 32000. Both use an AAC-LC sync extension.
// The files have no edit list, so their priming plays too.
func TestHEAACPlayback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   []byte
		frames int64
	}{{"he.m4a", he, 40 * 2048}, {"he-v2.m4a", heV2, 41 * 2048}} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := mp4.NewDecoder(bytes.NewReader(tc.data))
			if runtime.GOOS == "js" && errors.Is(err, errors.ErrUnsupported) {
				t.Skip(err)
			}
			if err != nil {
				t.Fatal(err)
			}
			if d.SampleRate() != 48000 || d.Channels() != 2 || d.Len() != tc.frames {
				t.Fatalf("%d Hz, %d channels, %d frames", d.SampleRate(), d.Channels(), d.Len())
			}
			pcm := audiotest.ReadAll(t, d)
			if int64(len(pcm)) != tc.frames*2 {
				t.Fatalf("decoded %d frames, want %d", len(pcm)/2, tc.frames)
			}
			// PS must actually reconstruct stereo, not duplicate its mono core.
			for ch, freq := range []float64{440, 660} {
				var re, im, power float64
				for i := range 48000 {
					x := float64(pcm[(12000+i)*2+ch])
					s, c := math.Sincos(2 * math.Pi * freq * float64(i) / 48000)
					re += c * x
					im += s * x
					power += x * x
				}
				if strength := 2 * (re*re + im*im) / (48000 * power); !(strength > 0.55) {
					t.Errorf("channel %d: %.1f%% of power at %g Hz", ch, strength*100, freq)
				}
			}
			audiotest.SeekLands(t, d, pcm, 0.12, 37421, 0, tc.frames-1)
			if n, err := d.Read(make([]float32, 2)); n != 0 || err != io.EOF {
				t.Errorf("after the last frame: read %d, %v", n, err)
			}
		})
	}
}
