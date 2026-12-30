package main

// A test setting: GAMEPAD_OSK_TEST_DUMP=path writes each keyboard frame (and
// the settings window's preview picture) to path as a PNG, so the two can be
// compared pixel for pixel

import (
	"image"
	"image/png"
	"os"
)

// dumpTarget writes the current render target to path; errors go to the debug log
func dumpTarget(r *SDLRenderer, path string) {
	w, h, px := SDL3ReadPixelsRGBA(r)
	if px == nil {
		Debugf("Dump: cannot read the frame")
		return
	}
	img := &image.NRGBA{Pix: px, Stride: int(w) * 4, Rect: image.Rect(0, 0, int(w), int(h))}
	tmp := path + ".tmp"
	f, err := os.Create(tmp) //nolint:gosec // G304: a path the tester names
	if err == nil {
		err = png.Encode(f, img)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		Debugf("Dump: %v", err)
	}
}
