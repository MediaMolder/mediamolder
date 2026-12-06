// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build !with_turbojpeg

package jpegenc

import (
	"bytes"
	"image"
	"image/jpeg"
)

const engineName = EngineGo

func encode(pix []byte, width, height, quality int, bgr bool) ([]byte, error) {
	// image/jpeg has a fast path for *image.RGBA and none for 3-byte pixels.
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	r, b := 0, 2
	if bgr {
		r, b = 2, 0
	}
	dst := img.Pix
	for s, d := 0, 0; s < len(pix); s, d = s+3, d+4 {
		dst[d] = pix[s+r]
		dst[d+1] = pix[s+1]
		dst[d+2] = pix[s+b]
		dst[d+3] = 0xFF
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
