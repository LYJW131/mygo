//go:build js

package web

import "testing"

func TestSurfacePixelsRoundsFractionalDPRToBrowserDevicePixels(t *testing.T) {
	for _, tc := range []struct {
		w, h, scale float64
		wantW       int
		wantH       int
	}{
		{1437, 897, 1.6, 2299, 1435},
		{1366, 768, 1.6, 2186, 1229},
		{1440, 900, 1.6, 2304, 1440},
		{1022, 700, 1.6, 1635, 1120},
		{2400, 1350, 1.6, 3840, 2160},
		{0.2, 0.2, 1.0, 1, 1},
		{0, 0, 1.6, 0, 0},
	} {
		s := &surface{width: tc.w, height: tc.h, scale: tc.scale}
		if gotW, gotH := s.PixelSize(); gotW != tc.wantW || gotH != tc.wantH {
			t.Errorf("PixelSize(%.1fx%.1f @ %.2f) = %dx%d, want %dx%d", tc.w, tc.h, tc.scale, gotW, gotH, tc.wantW, tc.wantH)
		}
	}
}
