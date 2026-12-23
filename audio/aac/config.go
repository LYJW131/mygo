package aac

import (
	"encoding/binary"
	"errors"
	"math"
)

var adtsRates = [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

type aacConfig struct {
	rate, channels int // AAC-LC core, before SBR and parametric stereo
	sbrRate        int
	ps             bool
}

func (c aacConfig) SampleRate() int { return max(c.rate, c.sbrRate) }

func (c aacConfig) outputChannels() int {
	if c.ps {
		return 2
	}
	return c.channels
}

func (c aacConfig) PacketFrames() int {
	if c.sbrRate > c.rate {
		return 2 * FrameLength
	}
	return FrameLength
}

func (c aacConfig) Preroll() int {
	if c.ps {
		// PS headers and differentially coded parameters span packets.
		return 10
	}
	if c.sbrRate != 0 {
		// Warm the SBR filters and stereo synthesis as well as the LC overlap.
		return 3
	}
	return 1
}

// heaacWaveInfo is the fixed portion of MF_MT_USER_DATA for raw AAC input.
type heaacWaveInfo struct {
	payloadType                 uint16
	audioProfileLevelIndication uint16
	structType                  uint16
	reserved1                   uint16
	reserved2                   uint32
}

func parseASC(asc []byte) (aacConfig, error) {
	reader := ascBits{data: asc}
	objectType, ok := reader.read(5)
	if !ok {
		return aacConfig{}, errors.New("aac: AudioSpecificConfig is truncated")
	}
	if objectType == 31 {
		extension, ok := reader.read(6)
		if !ok {
			return aacConfig{}, errors.New("aac: AudioSpecificConfig is truncated")
		}
		objectType = 32 + extension
	}
	rate := reader.sampleRate()
	channelConfig, ok := reader.read(4)
	if !ok {
		return aacConfig{}, errors.New("aac: AudioSpecificConfig is truncated")
	}
	channelCounts := [...]int{0, 1, 2, 3, 4, 5, 6, 8}
	channels := 0
	if channelConfig < uint32(len(channelCounts)) {
		channels = channelCounts[channelConfig]
	}
	cfg := aacConfig{rate: rate, channels: channels}
	if objectType == 5 || objectType == 29 {
		cfg.ps = objectType == 29
		cfg.sbrRate = reader.sampleRate()
		objectType, ok = reader.read(5)
		if !ok || cfg.sbrRate == 0 {
			return aacConfig{}, errors.New("aac: invalid HE-AAC extension")
		}
	}
	if objectType != 2 {
		return aacConfig{}, errors.New("aac: expected an AAC-LC core")
	}
	if rate <= 0 || channels <= 0 || channels > 8 {
		return aacConfig{}, errors.New("aac: invalid AudioSpecificConfig")
	}
	// GASpecificConfig. Some short HE-AAC configurations omit the last
	// flag. The remaining bits then have to be zero.
	if short, _ := reader.read(1); short != 0 {
		return aacConfig{}, errors.New("aac: unsupported 960-frame packets")
	}
	if depends, _ := reader.read(1); depends != 0 {
		if _, ok := reader.read(14); !ok || reader.remaining() == 0 {
			return aacConfig{}, errors.New("aac: AudioSpecificConfig is truncated")
		}
	}
	if extension, _ := reader.read(1); extension != 0 {
		if flag3, ok := reader.read(1); !ok || flag3 != 0 {
			return aacConfig{}, errors.New("aac: invalid GASpecificConfig extension")
		}
	}
	// Backward-compatible signaling places SBR after GASpecificConfig,
	// followed by an optional PS sync extension (ISO/IEC 14496-3).
	if cfg.sbrRate == 0 {
		if err := reader.syncExtension(&cfg); err != nil {
			return aacConfig{}, err
		}
	}
	if cfg.sbrRate != 0 && cfg.sbrRate != rate && cfg.sbrRate != 2*rate {
		return aacConfig{}, errors.New("aac: invalid SBR rate ratio")
	}
	if cfg.ps && channels != 1 {
		return aacConfig{}, errors.New("aac: parametric stereo requires a mono core")
	}
	return cfg, nil
}

func (r *ascBits) syncExtension(cfg *aacConfig) error {
	sync, _ := r.read(11)
	if sync == 0x548 {
		return errors.New("aac: PS without SBR")
	}
	if sync != 0x2b7 {
		return nil
	}
	if ext, ok := r.read(5); !ok || ext != 5 {
		return errors.New("aac: expected an SBR sync extension")
	}
	present, ok := r.read(1)
	if !ok {
		return errors.New("aac: truncated SBR sync extension")
	}
	if present != 0 {
		cfg.sbrRate = r.sampleRate()
		if cfg.sbrRate == 0 {
			return errors.New("aac: invalid SBR sample rate")
		}
	}
	if sync, _ := r.read(11); sync == 0x548 {
		ps, ok := r.read(1)
		if !ok {
			return errors.New("aac: truncated PS extension")
		}
		if ps != 0 && present == 0 {
			return errors.New("aac: PS without SBR")
		}
		cfg.ps = ps != 0
	}
	return nil
}

func appendStereoFloat32(dst []float32, pcm []byte, channels int) []float32 {
	if channels <= 0 {
		return dst
	}
	frameBytes := channels * 4
	for len(pcm) >= frameBytes {
		left := math.Float32frombits(binary.LittleEndian.Uint32(pcm))
		right := left
		if channels > 1 {
			right = math.Float32frombits(binary.LittleEndian.Uint32(pcm[4:]))
		}
		dst = append(dst, left, right)
		pcm = pcm[frameBytes:]
	}
	return dst
}

func appendStereoInt16(dst []float32, pcm []byte, channels int) []float32 {
	if channels <= 0 {
		return dst
	}
	frameBytes := channels * 2
	for len(pcm) >= frameBytes {
		left := float32(int16(binary.LittleEndian.Uint16(pcm))) / 32768.0
		right := left
		if channels > 1 {
			right = float32(int16(binary.LittleEndian.Uint16(pcm[2:]))) / 32768.0
		}
		dst = append(dst, left, right)
		pcm = pcm[frameBytes:]
	}
	return dst
}

type ascBits struct {
	data []byte
	pos  int
}

func (r *ascBits) remaining() int { return len(r.data)*8 - r.pos }

func (r *ascBits) read(n int) (uint32, bool) {
	if n < 0 || r.remaining() < n {
		return 0, false
	}
	var value uint32
	for range n {
		value = value<<1 | uint32((r.data[r.pos/8]>>uint(7-r.pos%8))&1)
		r.pos++
	}
	return value, true
}

func (r *ascBits) sampleRate() int {
	index, ok := r.read(4)
	if !ok {
		return 0
	}
	if index == 15 {
		rate, _ := r.read(24)
		return int(rate)
	}
	if index >= uint32(len(adtsRates)) {
		return 0
	}
	return adtsRates[index]
}
