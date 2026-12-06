// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

// Package jpegenc encodes packed 8-bit pixels as a baseline JPEG in memory.
//
// The package has two engines, chosen when it is built:
//
//   - With the build tag with_turbojpeg it calls libjpeg-turbo, the library
//     OpenCV's cv2.imencode uses, with the settings OpenCV uses. The bytes
//     are then the ones cv2.imencode(".jpg", image,
//     [cv2.IMWRITE_JPEG_QUALITY, quality]) returns for the same pixels.
//   - Without the tag it calls Go's image/jpeg, which needs no C library.
//     Its output decodes to slightly different pixels.
//
// Both write 4:2:0 chroma subsampling, the quantization tables of libjpeg's
// quality scale and the standard Huffman tables. Engine reports which one a
// program was built with. See docs/jpeg-encoding.md.
package jpegenc

import "fmt"

// Engine names.
const (
	EngineLibjpegTurbo = "libjpeg-turbo"
	EngineGo           = "image/jpeg"
)

// Quality limits, on libjpeg's scale.
const (
	MinQuality = 1
	MaxQuality = 100
)

// maxDimension is the largest width or height a JPEG can state.
const maxDimension = 65535

// Engine returns the name of the encoder this build uses: EngineLibjpegTurbo
// or EngineGo.
func Engine() string { return engineName }

// EncodeRGB encodes pix, width×height pixels of 3 bytes each in R, G, B
// order with no padding between rows, as a JPEG. quality runs from
// MinQuality to MaxQuality.
func EncodeRGB(pix []byte, width, height, quality int) ([]byte, error) {
	if err := check(pix, width, height, quality); err != nil {
		return nil, err
	}
	return encode(pix, width, height, quality, false)
}

// EncodeBGR is EncodeRGB for pixels in B, G, R order, the order of
// av.Frame.ToBGR24 and of OpenCV images.
func EncodeBGR(pix []byte, width, height, quality int) ([]byte, error) {
	if err := check(pix, width, height, quality); err != nil {
		return nil, err
	}
	return encode(pix, width, height, quality, true)
}

func check(pix []byte, width, height, quality int) error {
	if width < 1 || height < 1 || width > maxDimension || height > maxDimension {
		return fmt.Errorf("jpegenc: size %d×%d is outside 1 to %d", width, height, maxDimension)
	}
	if quality < MinQuality || quality > MaxQuality {
		return fmt.Errorf("jpegenc: quality %d is outside %d to %d", quality, MinQuality, MaxQuality)
	}
	if want := width * height * 3; len(pix) != want {
		return fmt.Errorf("jpegenc: %d bytes given, %d×%d needs %d", len(pix), width, height, want)
	}
	return nil
}
