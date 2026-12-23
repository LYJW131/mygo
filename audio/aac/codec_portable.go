//go:build !js && ((!darwin && !windows && !(linux && !android && (amd64 || arm64 || loong64))) || ios)

package aac

import "github.com/egoist/mygo/audio/mp4"

// NewCodec returns a decoder of raw AAC-LC packets configured by asc.
func NewCodec(asc []byte) (mp4.Codec, error) { return newLCCodec(asc) }
