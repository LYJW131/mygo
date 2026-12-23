//go:build darwin && !ios

package aac

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/audio/mp4"
)

const (
	kAudioFormatLinearPCM                   = 0x6c70636d // 'lpcm'
	kAudioFormatMPEG4AAC                    = 0x61616320 // 'aac '
	kAudioFormatMPEG4AACHE                  = 0x61616368 // 'aach'
	kAudioFormatMPEG4AACHEV2                = 0x61616370 // 'aacp'
	kAudioFormatFlagIsFloat                 = 1
	kAudioFormatFlagIsPacked                = 8
	kAudioConverterDecompressionMagicCookie = 0x646d6763 // 'dmgc'
	noMoreInput                             = 0x6e616461 // 'nada'
)

type audioStreamBasicDescription struct {
	sampleRate       float64
	formatID         uint32
	formatFlags      uint32
	bytesPerPacket   uint32
	framesPerPacket  uint32
	bytesPerFrame    uint32
	channelsPerFrame uint32
	bitsPerChannel   uint32
	reserved         uint32
}

type audioBuffer struct {
	numberChannels uint32
	dataByteSize   uint32
	data           unsafe.Pointer
}

type audioBufferList struct {
	numberBuffers uint32
	buffers       [1]audioBuffer
}

type audioStreamPacketDescription struct {
	startOffset            int64
	variableFramesInPacket uint32
	dataByteSize           uint32
}

type converterInput struct {
	packet   unsafe.Pointer
	size     uint32
	channels uint32
	fed      bool
	desc     audioStreamPacketDescription
}

var (
	converterInputs sync.Map
	nextInputID     atomic.Uint64
)

var converterInputCallback = purego.NewCallback(func(_ uintptr, packets *uint32, data *audioBufferList, descriptions **audioStreamPacketDescription, user uintptr) uintptr {
	value, ok := converterInputs.Load(user)
	if !ok {
		*packets = 0
		return 0
	}
	in := value.(*converterInput)
	if in.fed || in.packet == nil || in.size == 0 {
		*packets = 0
		return noMoreInput
	}
	in.fed = true
	*packets = 1
	data.numberBuffers = 1
	data.buffers[0] = audioBuffer{
		numberChannels: in.channels,
		dataByteSize:   in.size,
		data:           in.packet,
	}
	in.desc = audioStreamPacketDescription{dataByteSize: in.size}
	if descriptions != nil {
		*descriptions = &in.desc
	}
	return 0
})

var (
	converterOnce                   sync.Once
	converterErr                    error
	audioConverterNew               func(*audioStreamBasicDescription, *audioStreamBasicDescription, *uintptr) int32
	audioConverterSetProperty       func(uintptr, uint32, uint32, uintptr) int32
	audioConverterFillComplexBuffer func(uintptr, uintptr, uintptr, *uint32, *audioBufferList, **audioStreamPacketDescription) int32
	audioConverterReset             func(uintptr) int32
	audioConverterDispose           func(uintptr) int32
	nativeMalloc                    func(uintptr) unsafe.Pointer
	nativeFree                      func(unsafe.Pointer)
)

func loadAudioConverter() error {
	converterOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			converterErr = err
			return
		}
		purego.RegisterLibFunc(&audioConverterNew, lib, "AudioConverterNew")
		purego.RegisterLibFunc(&audioConverterSetProperty, lib, "AudioConverterSetProperty")
		purego.RegisterLibFunc(&audioConverterFillComplexBuffer, lib, "AudioConverterFillComplexBuffer")
		purego.RegisterLibFunc(&audioConverterReset, lib, "AudioConverterReset")
		purego.RegisterLibFunc(&audioConverterDispose, lib, "AudioConverterDispose")
		system, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			converterErr = err
			return
		}
		purego.RegisterLibFunc(&nativeMalloc, system, "malloc")
		purego.RegisterLibFunc(&nativeFree, system, "free")
	})
	return converterErr
}

type codec struct {
	aacConfig
	converter uintptr
}

func aacMagicCookie(asc []byte) []byte {
	// AudioToolbox's AAC converter consumes an MPEG-4 ES descriptor rather
	// than the bare ASC. Descriptor lengths use three continuation bytes.
	putLength := func(dst []byte, n int) []byte {
		return append(dst, byte(n>>21)|0x80, byte(n>>14)|0x80, byte(n>>7)|0x80, byte(n&0x7f))
	}
	esLength := 3 + 5 + 13 + 5 + len(asc)
	decoderLength := 13 + 5 + len(asc)
	cookie := []byte{3}
	cookie = putLength(cookie, esLength)
	cookie = append(cookie, 0, 0, 0, 4)
	cookie = putLength(cookie, decoderLength)
	cookie = append(cookie, 0x40, 0x15, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 5)
	cookie = putLength(cookie, len(asc))
	return append(cookie, asc...)
}

// NewCodec returns a decoder of raw AAC packets configured by asc. macOS
// delegates decoding to AudioToolbox and does not link an LGPL decoder.
func NewCodec(asc []byte) (mp4.Codec, error) {
	config, err := parseASC(asc)
	if err != nil {
		return nil, err
	}
	if err := loadAudioConverter(); err != nil {
		return nil, fmt.Errorf("aac: AudioToolbox unavailable: %w", err)
	}
	format := uint32(kAudioFormatMPEG4AAC)
	if config.ps {
		format = kAudioFormatMPEG4AACHEV2
	} else if config.sbrRate != 0 {
		format = kAudioFormatMPEG4AACHE
	}
	source := audioStreamBasicDescription{
		sampleRate:       float64(config.SampleRate()),
		formatID:         format,
		framesPerPacket:  uint32(config.PacketFrames()),
		channelsPerFrame: uint32(config.outputChannels()),
	}
	destination := audioStreamBasicDescription{
		sampleRate:       source.sampleRate,
		formatID:         kAudioFormatLinearPCM,
		formatFlags:      kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked,
		bytesPerPacket:   8,
		framesPerPacket:  1,
		bytesPerFrame:    8,
		channelsPerFrame: 2,
		bitsPerChannel:   32,
	}
	var converter uintptr
	if status := audioConverterNew(&source, &destination, &converter); status != 0 {
		return nil, fmt.Errorf("aac: AudioConverterNew failed (OSStatus %d)", status)
	}
	// The cookie is the AudioSpecificConfig from the MP4 sample entry.
	cookie := aacMagicCookie(asc)
	status := audioConverterSetProperty(converter, kAudioConverterDecompressionMagicCookie, uint32(len(cookie)), uintptr(unsafe.Pointer(&cookie[0])))
	runtime.KeepAlive(cookie)
	if status != 0 {
		audioConverterDispose(converter)
		return nil, fmt.Errorf("aac: AudioConverterSetProperty(kAudioConverterDecompressionMagicCookie) failed (OSStatus %d)", status)
	}
	c := &codec{converter: converter, aacConfig: config}
	runtime.AddCleanup(c, func(converter uintptr) { audioConverterDispose(converter) }, converter)
	return c, nil
}

func (c *codec) Reset() {
	audioConverterReset(c.converter)
	runtime.KeepAlive(c)
}

func (c *codec) Decode(dst []float32, packet []byte) ([]float32, error) {
	if len(packet) == 0 {
		return dst, fmt.Errorf("aac: empty packet")
	}
	inData := nativeMalloc(uintptr(len(packet)))
	if inData == nil {
		return dst, fmt.Errorf("aac: out of memory staging packet")
	}
	defer nativeFree(inData)
	copy(unsafe.Slice((*byte)(inData), len(packet)), packet)
	in := &converterInput{packet: inData, size: uint32(len(packet)), channels: uint32(c.outputChannels())}
	inputID := uintptr(nextInputID.Add(1))
	converterInputs.Store(inputID, in)
	defer converterInputs.Delete(inputID)
	return c.fill(dst, inputID)
}

func (c *codec) Drain(dst []float32) ([]float32, error) {
	// ID zero makes the input callback report EOF (zero packets, no error).
	return c.fill(dst, 0)
}

func (c *codec) fill(dst []float32, inputID uintptr) ([]float32, error) {
	defer runtime.KeepAlive(c)
	// Ask for more than a packet so the converter calls back for more
	// input before we free this packet. HE-AAC can buffer part of it.
	frames := uint32(c.PacketFrames() * 2)
	outData := nativeMalloc(uintptr(frames) * 8)
	if outData == nil {
		return dst, fmt.Errorf("aac: out of memory for decoded packet")
	}
	defer nativeFree(outData)
	for {
		output := audioBufferList{numberBuffers: 1}
		output.buffers[0] = audioBuffer{
			numberChannels: 2,
			dataByteSize:   frames * 8,
			data:           outData,
		}
		packets := frames
		status := audioConverterFillComplexBuffer(c.converter, converterInputCallback, inputID, &packets, &output, nil)
		if status != 0 && status != noMoreInput {
			return dst, fmt.Errorf("aac: AudioConverterFillComplexBuffer failed (OSStatus %d)", status)
		}
		if packets > frames {
			return dst, fmt.Errorf("aac: too many frames from AudioToolbox")
		}
		dst = append(dst, unsafe.Slice((*float32)(outData), packets*2)...)
		if status == noMoreInput || packets < frames {
			return dst, nil
		}
	}
}
