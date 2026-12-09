// Copyright (C) 2003-2025 x264 project
// SPDX-License-Identifier: GPL-2.0-only
//
// Ported from x264/common/pixel.c:
//   x264_pixel_satd_4x4, x264_pixel_satd_8x4, x264_pixel_satd_8x8, abs2.
//
// x264's C reference does two 4×4 blocks at a time: it packs one value of
// each into the two halves of an integer and runs the Hadamard butterflies
// on the packed values (sum2_t in x264_pixel_satd_8x4). The blocks never
// mix, because the transform only adds and subtracts. The same packing is
// used here with four 16-bit lanes in a uint64, one lane for each of the
// four 4×4 blocks of the 8×8, so one pass of butterflies does all of them.

package imgmath

import "encoding/binary"

// satdBlock is an 8×8 block packed for the SATD. Element 4*i+j holds, in
// 16-bit lanes from the low end, the pixels at (row, column) = (i, j),
// (i+4, j), (i, j+4) and (i+4, j+4): the same position in each of the four
// 4×4 blocks.
type satdBlock [16]uint64

const (
	// satdLoad keeps bytes 0 and 4 of a row of eight pixels.
	satdLoad = 0x000000FF000000FF
	// satdSign has the low bit of every lane set.
	satdSign = 0x0001000100010001
)

// satdPack packs the 8×8 block whose row i is pix[i*stride : i*stride+8].
func satdPack(b *satdBlock, pix []byte, stride int) {
	for i := 0; i < 4; i++ {
		top := binary.LittleEndian.Uint64(pix[i*stride:])
		bot := binary.LittleEndian.Uint64(pix[(i+4)*stride:])
		b[4*i] = top&satdLoad | bot&satdLoad<<16
		b[4*i+1] = top>>8&satdLoad | bot>>8&satdLoad<<16
		b[4*i+2] = top>>16&satdLoad | bot>>16&satdLoad<<16
		b[4*i+3] = top>>24&satdLoad | bot>>24&satdLoad<<16
	}
}

// satdAbs returns the absolute value of each lane of a packed difference.
// A negative lane borrows one from the lane above it; the borrows cancel
// in the sum, as in x264's abs2. Each lane must be within ±32767: a
// transformed 4×4 block of 8-bit differences is within ±4080.
func satdAbs(a uint64) uint64 {
	s := (a >> 15 & satdSign) * 0xFFFF
	return (a + s) ^ s
}

// satdPacked returns the SATD of two packed blocks.
//
// The packed difference of two blocks is the difference of their packed
// values, a lane borrowing from the lane above it where it is negative.
// HADAMARD4 from x264, on the four values s0..s3 of a row and then of a
// column:
//
//	t0=s0+s1; t1=s0-s1; t2=s2+s3; t3=s2-s3
//	d0=t0+t2; d2=t0-t2; d1=t1+t3; d3=t1-t3
//
// The sum of a block's sixteen absolute values is at most 65280, so a lane
// holds it, and it is even, so halving the total of the four lanes is the
// same as halving each (x264_pixel_satd_4x4 returns sum>>1).
func satdPacked(x, y *satdBlock) int32 {
	var tmp [16]uint64
	for i := 0; i < 16; i += 4 {
		s0, s1, s2, s3 := x[i]-y[i], x[i+1]-y[i+1], x[i+2]-y[i+2], x[i+3]-y[i+3]
		t0, t1, t2, t3 := s0+s1, s0-s1, s2+s3, s2-s3
		tmp[i], tmp[i+1], tmp[i+2], tmp[i+3] = t0+t2, t1+t3, t0-t2, t1-t3
	}
	var sum uint64
	for j := 0; j < 4; j++ {
		s0, s1, s2, s3 := tmp[j], tmp[j+4], tmp[j+8], tmp[j+12]
		t0, t1, t2, t3 := s0+s1, s0-s1, s2+s3, s2-s3
		sum += satdAbs(t0+t2) + satdAbs(t1+t3) + satdAbs(t0-t2) + satdAbs(t1-t3)
	}
	return int32((sum&0xFFFF + sum>>16&0xFFFF + sum>>32&0xFFFF + sum>>48) >> 1)
}

// SATD8x8 returns the 8×8 Sum of Absolute Hadamard-Transformed Differences
// between two 8×8 pixel blocks.
//
//   - fenc[i*fencStride : i*fencStride+8] is row i of the source block.
//   - ref[i*refStride  : i*refStride+8]  is row i of the reference block.
//
// Mirrors x264_pixel_satd_8x8 (common/pixel.c), the sum of the SATDs of the
// four 4×4 blocks.
func SATD8x8(fenc []byte, fencStride int, ref []byte, refStride int) int32 {
	var x, y satdBlock
	satdPack(&x, fenc, fencStride)
	satdPack(&y, ref, refStride)
	return satdPacked(&x, &y)
}
