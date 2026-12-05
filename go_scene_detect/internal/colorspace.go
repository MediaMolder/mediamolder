//
//            PySceneDetect: Python-Based Video Scene Detector
//  -------------------------------------------------------------------
//     [  Site:   https://scenedetect.com                           ]
//     [  Docs:   https://scenedetect.com/docs/                     ]
//     [  Github: https://github.com/Breakthrough/PySceneDetect/    ]
//
// Copyright (C) 2014-2024 Brandon Castellano <http://www.bcastell.com>.
// PySceneDetect is licensed under the BSD 3-Clause License; see the
// included LICENSE file, or visit one of the above pages for details.
// License: https://github.com/Breakthrough/PySceneDetect/blob/main/LICENSE

// Parts of this file reproduce arithmetic from OpenCV <https://opencv.org>,
// Copyright (C) 2000-2025 Intel Corporation, Willow Garage Inc., NVIDIA
// Corporation, Itseez Inc., OpenCV Foundation and others, licensed under the
// Apache License 2.0. They were rewritten in Go and changed for this package.
// The AArch64 HSV conversion follows Carotene (OpenCV hal/carotene),
// Copyright (C) 2012-2015 NVIDIA Corporation, under the 3-clause BSD licence
// reproduced in ../NOTICE.
// See ../NOTICE and ../LICENSE-APACHE-2.0.

// Package imgmath provides image processing primitives used by PySceneDetect
// detectors: colorspace conversion, pixel distance, DCT, edge detection,
// frame resize, and histogram comparison.
package imgmath

import "math"

// The 8-bit conversions below are ports of OpenCV's integer code paths, not of
// the textbook floating-point formulas: cv2.cvtColor on uint8 input uses
// fixed-point arithmetic, and PySceneDetect's scores depend on those exact
// byte values.

const (
	hsvShift  = 12 // color_hsv.simd.hpp: hsv_shift
	yuvShift  = 14 // color.simd_helpers.hpp: yuv_shift
	grayShift = 15 // color.simd_helpers.hpp: gray_shift

	// BGR2YUV luma coefficients (R2Y, G2Y, B2Y; 14-bit).
	r2y, g2y, b2y = 4899, 9617, 1868
	// BGR2GRAY coefficients (RY15, GY15, BY15; 15-bit).
	ry15, gy15, by15 = 9798, 19235, 3735
)

// sdivTable and hdivTable180 mirror RGB2HSV_b::TablesSingleton.
var sdivTable, hdivTable180 [256]int32

func init() {
	for i := 1; i < 256; i++ {
		// saturate_cast<int>(double) rounds half to even (cvRound).
		sdivTable[i] = int32(math.RoundToEven(float64(255<<hsvShift) / float64(i)))
		hdivTable180[i] = int32(math.RoundToEven(float64(180<<hsvShift) / (6 * float64(i))))
	}
}

// HSVKernel selects which OpenCV build's 8-bit BGR→HSV arithmetic is
// reproduced. OpenCV is not bit-identical across architectures here: AArch64
// builds route cvtColor(BGR2HSV) through the Carotene HAL, whose saturation
// differs by one level from the portable code for 6,582 of the 16,777,216
// colours. Hue and value are identical in both.
type HSVKernel int

const (
	// HSVGeneric is OpenCV's portable implementation (RGB2HSV_b), used by
	// x86-64 builds.
	HSVGeneric HSVKernel = iota
	// HSVCarotene is the Carotene NEON implementation used by AArch64 builds.
	HSVCarotene
)

// caroteneSdiv and caroteneHdiv are the per-value reciprocal multipliers the
// Carotene NEON kernel derives with vrecpe/vrecps instead of a division.
var caroteneSdiv, caroteneHdiv [256]uint32

func init() {
	for i := 0; i < 256; i++ {
		caroteneSdiv[i] = roundU32(neonRecip(float32(i)) * float32(255<<hsvShift))
		caroteneHdiv[i] = roundU32(neonRecip(float32(6*i)) * float32(180<<hsvShift))
	}
}

// vrecpe emulates the AArch64 FRECPE reciprocal estimate for x >= 0.
func vrecpe(x float32) float32 {
	if x == 0 {
		return float32(math.Inf(1))
	}
	bits := math.Float32bits(x)
	exp := (bits >> 23) & 0xff
	scaled := 256 | ((bits & 0x7fffff) >> 15)
	r := (uint32(1<<19)/(scaled*2+1) + 1) / 2
	return math.Float32frombits(((253 - exp) << 23) | ((r & 0xff) << 15))
}

// neonRecip is vrecpe refined by one vrecps Newton-Raphson step, as in
// carotene/src/colorconvert.cpp convertToHSV.
func neonRecip(x float32) float32 {
	est := vrecpe(x)
	if x == 0 {
		return est // FRECPS(inf, 0) = 2; inf*2 = inf
	}
	step := float32(2 - float64(est)*float64(x)) // fused: exact in float64
	return est * step
}

// roundU32 emulates vcvtnq_u32_f32: round to nearest even, saturating.
func roundU32(f float32) uint32 {
	if f >= 4294967296 {
		return math.MaxUint32
	}
	return uint32(math.RoundToEven(float64(f)))
}

// BGRToHSVPlanes converts a packed BGR24 image to three separate byte planes.
// Bit-exact with cv2.split(cv2.cvtColor(frame, cv2.COLOR_BGR2HSV)) for uint8
// input on OpenCV's portable code path (RGB2HSV_b, hrange 180):
//   - H: 0–179 (hue/2, OpenCV convention)
//   - S: 0–255 (saturation)
//   - V: 0–255 (value = max channel)
//
// Input bgr must have length w*h*3 with each pixel stored as [B, G, R].
func BGRToHSVPlanes(bgr []byte, w, h int) (H, S, V []byte) {
	return BGRToHSVPlanesKernel(bgr, w, h, HSVGeneric)
}

// BGRToHSVPlanesKernel is BGRToHSVPlanes for a chosen OpenCV kernel.
func BGRToHSVPlanesKernel(bgr []byte, w, h int, kernel HSVKernel) (H, S, V []byte) {
	n := w * h
	H = make([]byte, n)
	S = make([]byte, n)
	V = make([]byte, n)
	// Carotene vectorises 8 pixels at a time and finishes each row with a
	// scalar loop that uses yet another formula.
	vecW := 0
	if kernel == HSVCarotene && w >= 8 {
		vecW = w &^ 7
	}
	for i := 0; i < n; i++ {
		b := int32(bgr[i*3])
		g := int32(bgr[i*3+1])
		r := int32(bgr[i*3+2])

		v := max(b, g, r)
		diff := v - min(b, g, r)

		var hue int32
		switch v {
		case r:
			hue = g - b
		case g:
			hue = b - r + 2*diff
		default:
			hue = r - g + 4*diff
		}

		switch {
		case kernel != HSVCarotene:
			H[i], S[i] = hsvGeneric(hue, diff, v)
		case i%w < vecW:
			H[i], S[i] = hsvCaroteneNEON(hue, diff, v)
		default:
			H[i], S[i] = hsvCaroteneScalar(hue, diff, v)
		}
		V[i] = byte(v)
	}
	return
}

const hsvRound = 1 << (hsvShift - 1)

// hsvGeneric is the scalar tail of OpenCV's RGB2HSV_b::operator().
func hsvGeneric(hue, diff, v int32) (h, s byte) {
	sat := (diff*sdivTable[v] + hsvRound) >> hsvShift
	// Arithmetic shift: a small negative numerator rounds to 0, not 180.
	hue = (hue*hdivTable180[diff] + hsvRound) >> hsvShift
	if hue < 0 {
		hue += 180
	}
	return byte(min(hue, 255)), byte(sat)
}

// hsvCaroteneNEON is the vector body of Carotene's convertToHSV.
func hsvCaroteneNEON(hue, diff, v int32) (h, s byte) {
	x := uint32(diff)*caroteneSdiv[v] + hsvRound
	s = byte(int16(int32(x)>>8) >> 4)
	y := uint32(hue)*caroteneHdiv[diff] + hsvRound
	h16 := int16(int32(y) >> 8)
	h8 := int8(h16 >> 4)
	if h16 < 0 {
		h8 += -76 // (s8)180
	}
	return byte(h8), s
}

// hsvCaroteneScalar is Carotene's scalar convertToHSV, used for the last
// width%8 pixels of each row.
func hsvCaroteneScalar(hue, diff, v int32) (h, s byte) {
	var sat, hdiv int32
	if v != 0 {
		sat = int32(float32(diff*(255<<hsvShift)) * (float32(1) / float32(v)))
	}
	sat = (sat + hsvRound) >> hsvShift
	if diff != 0 {
		hdiv = int32(float64(float32(180<<hsvShift)/(float32(6)*float32(diff))) + 0.5)
	}
	hue = (hue*hdiv + hsvRound) >> hsvShift
	if hue < 0 {
		hue += 180
	}
	return byte(max(0, min(hue, 255))), byte(sat)
}

// BGRToLuma returns the Y channel of cv2.cvtColor(frame, cv2.COLOR_BGR2YUV)
// for a BGR24 image (OpenCV RGB2YCrCb_i<uchar>, 14-bit fixed point).
// Output has length w*h.
func BGRToLuma(bgr []byte, w, h int) []byte {
	n := w * h
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		b := int32(bgr[i*3])
		g := int32(bgr[i*3+1])
		r := int32(bgr[i*3+2])
		out[i] = byte((r*r2y + g*g2y + b*b2y + 1<<(yuvShift-1)) >> yuvShift)
	}
	return out
}

// BGRToGray returns cv2.cvtColor(frame, cv2.COLOR_BGR2GRAY) for a BGR24 image
// (OpenCV RGB2Gray<uchar>, 15-bit fixed point). It differs from BGRToLuma by
// one level for some colours. Output has length w*h.
func BGRToGray(bgr []byte, w, h int) []byte {
	n := w * h
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		b := int32(bgr[i*3])
		g := int32(bgr[i*3+1])
		r := int32(bgr[i*3+2])
		out[i] = byte((b*by15 + g*gy15 + r*ry15 + 1<<(grayShift-1)) >> grayShift)
	}
	return out
}
