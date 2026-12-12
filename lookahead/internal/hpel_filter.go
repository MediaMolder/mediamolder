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

	lumaSum := fillLowres(f, src, srcW, srcH, srcStride)

	// Expand borders by replication so that ME can access any position in
	// [−LowresPadH, Width+LowresPadH) × [−LowresPadV, Height+LowresPadV)
	// without bounds checks.
	// Mirrors x264_frame_expand_border_lowres → plane_expand_border.
	for p := 0; p < 4; p++ {
		expandBorder(f.planeBuf[p], f.Stride, lrW, lrH, LowresPadH, LowresPadV)
	}

	// The mean luma of the integer-pel plane gives the fade detector a
	// direct brightness signal.
	if lrW > 0 && lrH > 0 {
		f.AvgLuma = float32(lumaSum) / float32(lrW*lrH)
	}

	return f, nil
}

// fillLowresGo writes the active rows of f's four planes from the luma
// plane src and returns the sum of the pixels of the first.
func fillLowresGo(f *LowresFrame, src []byte, srcW, srcH, srcStride int) uint64 {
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
	// neighbours in the row of vertical averages of its two source rows.
	// filterRows builds that row eight pixels at a time, in a register, and
	// takes both outputs that use it from it, which is how x264's assembly
	// does it.
	//
	// x264 pads the source with a copy of its last column and last row so
	// that 2x+2 and 2y+2 can be read at the right and bottom edges. Here the
	// last row is read twice and the last column is repeated.
	//
	// Source: x264/common/mc.c, frame_init_lowres_core.
	lrW, lrH := srcW/2, srcH/2
	var lumaSum uint64
	for y := 0; y < lrH; y++ {
		row0 := src[(2*y)*srcStride:][:srcW]
		row1 := src[(2*y+1)*srcStride:][:srcW]
		row2 := row1
		if 2*y+2 < srcH {
			row2 = src[(2*y+2)*srcStride:][:srcW]
		}
		off := f.planeOffset(0, y)
		filterRows(f.planeBuf[0][off:off+lrW], f.planeBuf[1][off:off+lrW], row0, row1)
		filterRows(f.planeBuf[2][off:off+lrW], f.planeBuf[3][off:off+lrW], row1, row2)
		lumaSum += sumBytes(f.planeBuf[0][off : off+lrW])
	}
	return lumaSum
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

// avg1 is avg8 for one byte.
func avg1(a, b byte) byte {
	return byte((uint16(a) + uint16(b) + 1) >> 1)
}

// evenBytes returns bytes 0, 2, 4 and 6 of v.
func evenBytes(v uint64) uint32 {
	v &= 0x00FF00FF00FF00FF
	v = (v | v>>8) & 0x0000FFFF0000FFFF
	return uint32(v | v>>16)
}

// filterRows writes one row of two lowres planes from two source rows a
// and b of the same length. With v[k] = (a[k]+b[k]+1)>>1, and the last v
// repeated when the rows have an even length,
//
//	even[x] = (v[2x]+v[2x+1]+1)>>1
//	odd[x]  = (v[2x+1]+v[2x+2]+1)>>1
//
// The loop holds eight v in a word. v[2x+1..2x+8] is the word of
// v[2x..2x+7] shifted down a byte with the first byte of the next word on
// top, so each word of the source is loaded and averaged once.
func filterRows(even, odd, a, b []byte) {
	n := len(a)
	b = b[:n]
	odd = odd[:len(even)]
	x := 0
	if n >= 24 {
		cur := avg8(binary.LittleEndian.Uint64(a), binary.LittleEndian.Uint64(b))
		// Sixteen source pixels a turn, eight to each plane.
		for ; 2*x+24 <= n; x += 8 {
			aw, bw := a[2*x+8:2*x+24:2*x+24], b[2*x+8:2*x+24:2*x+24]
			mid := avg8(binary.LittleEndian.Uint64(aw), binary.LittleEndian.Uint64(bw))
			next := avg8(binary.LittleEndian.Uint64(aw[8:]), binary.LittleEndian.Uint64(bw[8:]))
			h0 := avg8(cur, cur>>8|mid<<56)
			h1 := avg8(mid, mid>>8|next<<56)
			binary.LittleEndian.PutUint64(even[x:x+8:x+8], uint64(evenBytes(h0))|uint64(evenBytes(h1))<<32)
			binary.LittleEndian.PutUint64(odd[x:x+8:x+8], uint64(evenBytes(h0>>8))|uint64(evenBytes(h1>>8))<<32)
			cur = next
		}
	}
	for ; x < len(even); x++ {
		i2 := 2*x + 2
		if i2 >= n {
			i2 = n - 1
		}
		v0, v1, v2 := avg1(a[2*x], b[2*x]), avg1(a[2*x+1], b[2*x+1]), avg1(a[i2], b[i2])
		even[x] = avg1(v0, v1)
		odd[x] = avg1(v1, v2)
	}
}

// sumBytes returns the sum of the bytes of p. Eight bytes are added as
// four 16-bit sums of two; a row's worth of those is folded before any of
// the four can overflow.
func sumBytes(p []byte) uint64 {
	const lanes = 0x00FF00FF00FF00FF
	var total uint64
	for len(p) >= 8 {
		// 128 words add at most 128*510 to a lane, under 65536.
		n := len(p) / 8
		if n > 128 {
			n = 128
		}
		var acc uint64
		for k := 0; k < n; k++ {
			v := binary.LittleEndian.Uint64(p[k*8:])
			acc += v&lanes + (v>>8)&lanes
		}
		total += acc&0xFFFF + (acc>>16)&0xFFFF + (acc>>32)&0xFFFF + acc>>48
		p = p[n*8:]
	}
	for _, v := range p {
		total += uint64(v)
	}
	return total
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
