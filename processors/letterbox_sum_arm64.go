// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import "math"

// The bilinear letterbox must give the bytes it has always given, and a
// sample can sit exactly between two bytes, where the last bit of the
// arithmetic decides. On arm64 the compiler is free to fuse a multiply
// into the add that follows it, and how the earlier code came out
// depended on which ones it chose to. The two functions here spell that
// choice out with math.FMA, so it no longer rests on the compiler:
// TestLetterboxTies holds them to tensors taken from the earlier code.

// lbPos is the source position of fitted index d on one axis:
// (d+0.5)*scale - 0.5, with the product fused into the subtraction.
func lbPos(d int, scale float64) float64 {
	return math.FMA(float64(d)+0.5, scale, -0.5)
}

// lbSum is the weighted sum of the four samples around a position. The
// second product is rounded and the other three are fused onto it, first
// to last.
func lbSum(w00, w10, w01, w11, c00, c10, c01, c11 float64) float64 {
	return math.FMA(w11, c11, math.FMA(w01, c01, math.FMA(w00, c00, float64(w10*c10))))
}
