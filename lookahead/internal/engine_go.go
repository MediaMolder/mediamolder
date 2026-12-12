// Copyright (C) 2025-2026 MediaMolder contributors.
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build !with_x264asm || !cgo || windows

package imgmath

// Engine names the code that computes the frame costs: "go", or "x264" when
// the package is built with the with_x264asm tag. The tag has no effect
// without cgo or on Windows, where the x264 engine is not built: the costs
// are the same either way.
const Engine = "go"

func lowresFrameCostDir(fenc, ref *LowresFrame, lag int, rev bool) (pCost, iCost int32) {
	return lowresFrameCostDirGo(fenc, ref, lag, rev)
}

func fillLowres(f *LowresFrame, src []byte, srcW, srcH, srcStride int) uint64 {
	return fillLowresGo(f, src, srcW, srcH, srcStride)
}

// LowresFrameACEnergy returns the frame's psy AC energy: the sum over
// interior macroblocks (same crop as the frame cost aggregation) of
// SATD8x8(block, zero) − SAD(block, zero)>>1. The raw interior-MB sum is
// returned (same convention as the frame intra cost): normalise by MB count
// before comparing across resolutions. int64 because a large lowres plane's
// sum exceeds int32.
func LowresFrameACEnergy(f *LowresFrame) int64 {
	return lowresFrameACEnergyGo(f)
}
