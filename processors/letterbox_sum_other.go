//go:build !arm64

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

// The bilinear letterbox must give the bytes it has always given, and a
// sample can sit exactly between two bytes, where the last bit of the
// arithmetic decides. Here every product is rounded before it is added,
// which is what an amd64 build has always done. The conversions say so:
// Go does not fuse a multiply into an add across one. See the arm64 file
// for the other case.

// lbPos is the source position of fitted index d on one axis.
func lbPos(d int, scale float64) float64 {
	return float64((float64(d)+0.5)*scale) - 0.5
}

// lbSum is the weighted sum of the four samples around a position.
func lbSum(w00, w10, w01, w11, c00, c10, c01, c11 float64) float64 {
	return float64(w00*c00) + float64(w10*c10) + float64(w01*c01) + float64(w11*c11)
}
