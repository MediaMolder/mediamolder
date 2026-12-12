// Copyright (C) 2003-2025 x264 project
// SPDX-License-Identifier: GPL-2.0-or-later

//go:build with_x264asm && cgo && !windows

package imgmath

// The frame costs on x264's own kernels, in the assembly it has for the
// CPU. x264_engine.c is the Go engine in C, calling them. The kernels are
// not part of x264's public interface: the tables that hold them are laid
// out by x264's internal headers, and a shared libx264 does not export
// them. So the headers and the static library are both taken from one
// built x264 source tree, beside this repository, where the ffstatic build
// also looks for it. The library is named by its path so that no other
// libx264 on the linker's path can be picked up in its place.

// #cgo CFLAGS: -I${SRCDIR}/../../../x264 -DHIGH_BIT_DEPTH=0 -DBIT_DEPTH=8 -std=gnu99 -D_GNU_SOURCE
// #cgo LDFLAGS: ${SRCDIR}/../../../x264/libx264.a -lm -lpthread
// #cgo linux LDFLAGS: -ldl
// #include "x264_engine.h"
import "C"

import "unsafe"

// Engine names the code that computes the frame costs: "go", or "x264" when
// the package is built with the with_x264asm tag (with cgo, and not on
// Windows, where the engine has not been built or tested).
const Engine = "x264"

func init() {
	C.mm_x264_init((*C.int32_t)(unsafe.Pointer(&mvCostTab[0])), C.int(len(mvCostTab)))
}

func bytePtr(b []byte) *C.uint8_t {
	return (*C.uint8_t)(unsafe.Pointer(&b[0]))
}

func lowresFrameCostDir(fenc, ref *LowresFrame, lag int, rev bool) (pCost, iCost int32) {
	inter := lag >= 0
	// The C engine takes one geometry for both frames. A reference of
	// another size, which the scanner never passes, goes to the Go engine.
	if inter && (ref.Stride != fenc.Stride || ref.Width != fenc.Width || ref.Height != fenc.Height) {
		return lowresFrameCostDirGo(fenc, ref, lag, rev)
	}
	var r [4]*C.uint8_t
	var mv *C.int16_t
	var mvCost *C.int32_t
	if inter {
		for p := range r {
			r[p] = bytePtr(ref.planeBuf[p])
		}
		mvs, costs := fenc.mvCacheDir(lag, rev)
		mv = (*C.int16_t)(unsafe.Pointer(&mvs[0]))
		mvCost = (*C.int32_t)(unsafe.Pointer(&costs[0]))
	}
	doIntra := 0
	if !fenc.IntraCalc {
		doIntra = 1
	}
	c := C.mm_x264_frame_cost(bytePtr(fenc.planeBuf[0]), r[0], r[1], r[2], r[3],
		C.int(fenc.Stride), C.int(fenc.Width), C.int(fenc.Height),
		C.int(fenc.MBW), C.int(fenc.MBH), LowresPadH, LowresPadV,
		(*C.int32_t)(unsafe.Pointer(&fenc.IntraCost[0])), C.int(doIntra), mv, mvCost)
	fenc.IntraCalc = true
	return int32(c.p), int32(c.i)
}

// fillLowres is fillLowresGo in C, sixteen pixels at a time.
func fillLowres(f *LowresFrame, src []byte, srcW, srcH, srcStride int) uint64 {
	off := f.planeOffset(0, 0)
	return uint64(C.mm_x264_lowres(bytePtr(src), C.int(srcStride), C.int(srcW), C.int(srcH),
		bytePtr(f.planeBuf[0][off:]), bytePtr(f.planeBuf[1][off:]),
		bytePtr(f.planeBuf[2][off:]), bytePtr(f.planeBuf[3][off:]), C.int(f.Stride)))
}

// LowresFrameACEnergy returns the frame's psy AC energy: the sum over
// interior macroblocks (same crop as the frame cost aggregation) of
// SATD8x8(block, zero) − SAD(block, zero)>>1. The raw interior-MB sum is
// returned (same convention as the frame intra cost): normalise by MB count
// before comparing across resolutions. int64 because a large lowres plane's
// sum exceeds int32.
func LowresFrameACEnergy(f *LowresFrame) int64 {
	return int64(C.mm_x264_ac_energy(bytePtr(f.planeBuf[0]), C.int(f.Stride),
		C.int(f.MBW), C.int(f.MBH), LowresPadH, LowresPadV))
}
