// Copyright (C) 2003-2025 x264 project
// SPDX-License-Identifier: GPL-2.0-only
//
// Ported from x264/common/mc.c:
//   x264_frame_init_lowres, frame_init_lowres_core,
//   x264_frame_expand_border_lowres → plane_expand_border.

package imgmath

import (
	"encoding/binary"
	"fmt"
)

// InitLowres creates a populated LowresFrame from a full-resolution 8-bit
// luma plane.
//
//   - src is a packed, row-major byte slice of size ≥ srcH × srcStride.
//   - srcW, srcH are the active pixel dimensions (width and height).
//   - srcStride is the byte stride of src (must be ≥ srcW).
//
// The output has dimensions (srcW/2) × (srcH/2) (truncated). Each of the
// four lowres planes is filled with filtered samples and its border is
// replicated for motion-estimation padding up to LowresPadH/LowresPadV.
//
// Mirrors x264_frame_init_lowres (common/mc.c).
func InitLowres(src []byte, srcW, srcH, srcStride int) (*LowresFrame, error) {
	if srcStride < srcW {
		return nil, fmt.Errorf("InitLowres: srcStride %d < srcW %d", srcStride, srcW)
	}
	if len(src) < srcH*srcStride {
		return nil, fmt.Errorf("InitLowres: src len %d too small for %dx%d stride %d",
			len(src), srcW, srcH, srcStride)
	}
	if srcW < 2 || srcH < 2 {
		return nil, fmt.Errorf("InitLowres: source too small (%dx%d)", srcW, srcH)
	}

	lrW := srcW / 2
	lrH := srcH / 2

	f, err := NewLowresFrame(lrW, lrH)
	if err != nil {
		return nil, err
	}
	f.Stride = lrW + 2*LowresPadH
	totalRows := lrH + 2*LowresPadV
	for p := 0; p < 4; p++ {
		f.planeBuf[p] = make([]byte, f.Stride*totalRows)
	}

	// frame_init_lowres_core: for each lowres position (x, y), read three
	// consecutive source rows (2y, 2y+1, 2y+2) and compute four
	// half-pixel-filtered samples using the FILTER macro.
	//
	//   dst0[x] = FILTER(row0[2x],   row1[2x],   row0[2x+1], row1[2x+1])
	//   dsth[x] = FILTER(row0[2x+1], row1[2x+1], row0[2x+2], row1[2x+2])
	//   dstv[x] = FILTER(row1[2x],   row2[2x],   row1[2x+1], row2[2x+1])
	//   dstc[x] = FILTER(row1[2x+1], row2[2x+1], row1[2x+2], row2[2x+2])
	//
	// FILTER(a,b,c,d) averages a with b and c with d, then the two results,
	// each time rounding up. So every output is the average of two
	// neighbours in the row of vertical averages of its two source rows,
	// and that row is built once for both outputs that use it, eight pixels
	// at a time, which is how x264's assembly does it.
	//
	// x264 pads the source with a copy of its last column and last row so
	// that 2x+2 and 2y+2 can be read at the right and bottom edges. Here the
	// last row is read twice and the last vertical average is repeated.
	//
	// Source: x264/common/mc.c, frame_init_lowres_core.
	va := make([]byte, 2*(2*lrW+1))
	va, vb := va[:len(va)/2], va[len(va)/2:]
	for y := 0; y < lrH; y++ {
		row0 := src[(2*y)*srcStride:][:srcW]
		row1 := src[(2*y+1)*srcStride:][:srcW]
		row2 := row1
		if 2*y+2 < srcH {
			row2 = src[(2*y+2)*srcStride:][:srcW]
		}
		avgRows(va, row0, row1)
		avgRows(vb, row1, row2)
		if 2*lrW == srcW {
			va[srcW], vb[srcW] = va[srcW-1], vb[srcW-1]
		}

		off := f.planeOffset(0, y)
		avgPairs(f.planeBuf[0][off:off+lrW], f.planeBuf[1][off:off+lrW], va)
		avgPairs(f.planeBuf[2][off:off+lrW], f.planeBuf[3][off:off+lrW], vb)
	}

	// Expand borders by replication so that ME can access any position in
	// [−LowresPadH, Width+LowresPadH) × [−LowresPadV, Height+LowresPadV)
	// without bounds checks.
	// Mirrors x264_frame_expand_border_lowres → plane_expand_border.
	for p := 0; p < 4; p++ {
		expandBorder(f.planeBuf[p], f.Stride, lrW, lrH, LowresPadH, LowresPadV)
	}

	// Compute average luma from the active region of planeBuf[0] (integer-pel
	// lowres luma).  This is cheap — one pass over the same pixels already
	// written above — and gives the fade detector a direct brightness signal.
	var lumaSum uint64
	for y := 0; y < lrH; y++ {
		off := f.planeOffset(0, y)
		for _, v := range f.planeBuf[0][off : off+lrW] {
			lumaSum += uint64(v)
		}
	}
	if lrW > 0 && lrH > 0 {
		f.AvgLuma = float32(lumaSum) / float32(lrW*lrH)
	}

	return f, nil
}

// lrFilter is the FILTER(a,b,c,d) macro from x264/common/mc.c
// (frame_init_lowres_core):
//
//	FILTER(a,b,c,d) = ( ((a+b+1)>>1) + ((c+d+1)>>1) + 1 ) >> 1
//
// It computes a two-level bilinear average, consistent with the asm
// implementations (which operate in the same accumulation order).
func lrFilter(a, b, c, d byte) byte {
	return byte((((uint16(a) + uint16(b) + 1) >> 1) + ((uint16(c) + uint16(d) + 1) >> 1) + 1) >> 1)
}

// avgMask clears the top bit of each byte.
const avgMask = 0x7F7F7F7F7F7F7F7F

// avg8 returns the eight byte-wise averages of a and b, each rounded up:
// (x+y+1)>>1, the first step of the FILTER macro and what x264's assembly
// gets from pavgb.
func avg8(a, b uint64) uint64 {
	return (a | b) - ((a^b)>>1)&avgMask
}

// avgRows writes dst[k] = (a[k]+b[k]+1)>>1 for every k of a.
func avgRows(dst, a, b []byte) {
	b = b[:len(a)]
	dst = dst[:len(a)]
	k := 0
	for ; k+8 <= len(a); k += 8 {
		binary.LittleEndian.PutUint64(dst[k:], avg8(binary.LittleEndian.Uint64(a[k:]), binary.LittleEndian.Uint64(b[k:])))
	}
	for ; k < len(a); k++ {
		dst[k] = byte((uint16(a[k]) + uint16(b[k]) + 1) >> 1)
	}
}

// evenBytes returns bytes 0, 2, 4 and 6 of v.
func evenBytes(v uint64) uint32 {
	v &= 0x00FF00FF00FF00FF
	v = (v | v>>8) & 0x0000FFFF0000FFFF
	return uint32(v | v>>16)
}

// avgPairs writes the averages of neighbours in v, rounded up, the even
// ones to even and the odd ones to odd:
//
//	even[x] = (v[2x]+v[2x+1]+1)>>1
//	odd[x]  = (v[2x+1]+v[2x+2]+1)>>1
//
// v holds 2*len(even)+1 values. The eight-at-a-time loop reads no further:
// its last pair of loads ends at v[2*len(even)].
func avgPairs(even, odd, v []byte) {
	odd = odd[:len(even)]
	x := 0
	for ; x+4 <= len(even); x += 4 {
		h := avg8(binary.LittleEndian.Uint64(v[2*x:]), binary.LittleEndian.Uint64(v[2*x+1:]))
		binary.LittleEndian.PutUint32(even[x:], evenBytes(h))
		binary.LittleEndian.PutUint32(odd[x:], evenBytes(h>>8))
	}
	for ; x < len(even); x++ {
		a, b, c := uint16(v[2*x]), uint16(v[2*x+1]), uint16(v[2*x+2])
		even[x] = byte((a + b + 1) >> 1)
		odd[x] = byte((b + c + 1) >> 1)
	}
}

// expandBorder replicates the image border into the padding region of a single
// plane. The plane slice starts at the absolute top-left of the padded buffer
// (byte 0 = top-left padding corner). Active pixel (x, y) is at index
// (y+padV)*stride + (x+padH).
//
// Mirrors plane_expand_border in x264/common/frame.c.
func expandBorder(plane []byte, stride, width, height, padH, padV int) {
	// Step 1: horizontal padding for all active rows.
	for y := 0; y < height; y++ {
		rowBase := (y + padV) * stride
		left := plane[rowBase+padH]          // first active pixel
		right := plane[rowBase+padH+width-1] // last active pixel
		for x := 0; x < padH; x++ {
			plane[rowBase+x] = left
			plane[rowBase+padH+width+x] = right
		}
	}

	// Step 2: vertical padding — replicate the first and last active rows
	// (including the now-filled horizontal padding) upward and downward.
	firstRow := padV * stride
	lastRow := (height - 1 + padV) * stride
	for y := 0; y < padV; y++ {
		topDst := y * stride
		botDst := (height + padV + y) * stride
		copy(plane[topDst:topDst+stride], plane[firstRow:firstRow+stride])
		copy(plane[botDst:botDst+stride], plane[lastRow:lastRow+stride])
	}
}
