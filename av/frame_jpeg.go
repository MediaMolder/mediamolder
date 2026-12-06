// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"fmt"

	"github.com/MediaMolder/MediaMolder/jpegenc"
)

// EncodeJPEG encodes the frame as a baseline JPEG in memory and returns the
// bytes. quality runs from 1 to 100 on libjpeg's scale. The frame is
// converted with ToBGR24 and encoded with jpegenc.EncodeBGR, so the encoder
// is the one the program was built with; see jpegenc.Engine.
//
// To encode pixels that are already packed RGB or BGR, or a frame scaled
// with a Scaler, call the jpegenc package directly.
func (f *Frame) EncodeJPEG(quality int) ([]byte, error) {
	if f == nil || f.p == nil {
		return nil, fmt.Errorf("av: EncodeJPEG called on nil frame")
	}
	if quality < jpegenc.MinQuality || quality > jpegenc.MaxQuality {
		return nil, fmt.Errorf("av: EncodeJPEG: quality %d is outside %d to %d",
			quality, jpegenc.MinQuality, jpegenc.MaxQuality)
	}
	bgr, err := f.ToBGR24()
	if err != nil {
		return nil, fmt.Errorf("av: EncodeJPEG: %w", err)
	}
	return jpegenc.EncodeBGR(bgr, f.Width(), f.Height(), quality)
}
