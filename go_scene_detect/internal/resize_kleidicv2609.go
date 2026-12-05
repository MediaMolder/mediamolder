// The arithmetic in this file follows KleidiCV
// <https://gitlab.arm.com/kleidi/kleidicv>, Copyright 2024 - 2026 Arm Limited
// and/or its affiliates, licensed under the Apache License 2.0. It was
// rewritten in Go and changed for this package.
// See ../NOTICE and ../LICENSE-APACHE-2.0.

package imgmath

// KleidiCV 26.09, the release OpenCV 5.1.0 builds against, replaced the
// 26.03 arithmetic of resize_kleidicv.go: weights have 15 bits, columns are
// blended before rows, each blend is a rounding doubling multiply, and the
// source column of each vector comes from a 32.32 coordinate. An exact 2×
// reduction is a 2×2 box, as in OpenCV's own code. Ported from
// kleidicv/src/resize/resize_linear_generic_u8_neon.h (the 3-channel
// generator and ResizeGenericU8Operation) and resize_linear_api.cpp.

// kleidi2609Path says which KleidiCV 26.09 code resizes a 3-channel image.
type kleidi2609Path int

const (
	kleidi2609None     kleidi2609Path = iota // declined: OpenCV resizes it
	kleidi2609Quarter                        // exact 2×: a 2×2 box
	kleidi2609Rows                           // same width: rows only
	kleidi2609Downsize                       // width shrinks by up to 3×
)

// kleidi2609Route mirrors resize_linear_u8_is_implemented and the dispatch
// in resize_linear_stripe_u8 for 3 channels. Enlarging is left to OpenCV's
// own code: KleidiCV 26.09 does it too, but only reductions are ported.
func kleidi2609Route(sw, sh, dw, dh int) kleidi2609Path {
	const channels = 3
	switch {
	case sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0:
		return kleidi2609None
	case sw == 2*dw && sh == 2*dh:
		return kleidi2609Quarter
	case dw == sw && dh < sh && sw*channels >= kleidiStep:
		return kleidi2609Rows
	case dw < sw && dw*3 >= sw && dw*channels >= kleidiHalfStep && sw*channels >= 2*kleidiStep:
		return kleidi2609Downsize
	}
	return kleidi2609None
}

const kleidi2609WeightBits = 15

// kleidi2609AlignedScale maps a destination coordinate to a centre-aligned
// source coordinate in 16.16, plus half a weight step for later rounding.
func kleidi2609AlignedScale(x, nom, denom int64) int64 {
	return int64(kleidiRoundingDiv(uint64(((x<<kleidiFixpBits)+kleidiFixpHalf)*nom), uint64(denom))) -
		kleidiFixpHalf + (1 << (kleidiFixpBits - kleidi2609WeightBits - 1))
}

// kleidi2609Fraction is the 15-bit weight of a 16.16 coordinate.
func kleidi2609Fraction(coordinate int64) int32 {
	return int32(uint16(coordinate) >> (kleidiFixpBits - kleidi2609WeightBits))
}

// kleidi2609Lerp is a + round((b-a)·w / 2^15): vqrdmulh on the difference,
// then a byte add.
func kleidi2609Lerp(a, b, w int32) int32 {
	return (a + (2*(b-a)*w+0x8000)>>16) & 0xFF
}

// Destination pixel of each lane relative to the first pixel of a 48-byte
// group, and its channel, for the group's three vectors.
var (
	kleidi2609LanePixel = [3][kleidiStep]uint64{
		{0, 0, 0, 1, 1, 1, 2, 2, 2, 3, 3, 3, 4, 4, 4, 5},
		{5, 5, 6, 6, 6, 7, 7, 7, 8, 8, 8, 9, 9, 9, 10, 10},
		{10, 11, 11, 11, 12, 12, 12, 13, 13, 13, 14, 14, 14, 15, 15, 15},
	}
	kleidi2609LaneChannel = [3][kleidiStep]int8{
		{0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0},
		{1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1},
		{2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2},
	}
)

// kleidi2609Taps reproduces RowInterpolationConstantsGenerator<kRatio, 3,
// false>. Full vectors come in groups of three that share one source
// coordinate, advanced in 32.32 between groups; half vectors finish the
// row from directly scaled coordinates, the last pulled back to end on it.
func kleidi2609Taps(sw, dw int) []kleidiTap {
	const channels = 3
	isw, idw := int64(sw), int64(dw)
	inverseScale := float64(sw) / float64(dw)
	ratio := 3 // source vectors loaded per destination vector
	if inverseScale < 1.8 {
		ratio = 2
	}
	setRightmost := ratio == 3 && inverseScale >= 2.8

	rowLen := int32(sw * channels)
	taps := make([]kleidiTap, dw*channels)
	set := func(e int, base int64, rel0, rel1 uint8, frac int32, table int, directRight bool) {
		t := kleidiTap{left: -1, right: -1, frac: frac}
		if int(rel0) < table {
			t.left = int32(base) + int32(rel0)
		}
		if directRight || int(rel1) < table {
			t.right = int32(base) + int32(rel1)
		}
		// The byte after the last pixel only ever has weight zero.
		if t.right >= rowLen {
			t.right = t.left
		}
		taps[e] = t
	}

	twoX := 0
	if sw*channels >= kleidiStep*ratio {
		twoX = dw * channels / (2 * kleidiStep)
	}
	half := (dw*channels - twoX*2*kleidiStep + kleidiHalfStep - 1) / kleidiHalfStep
	full := twoX * 2

	dst := 0
	if full > 0 {
		table := kleidiStep * ratio
		maxBase := int64(max(sw*channels-table, 0))
		// initial_coordinate and coordinate_step, in 32.32. The bias rounds
		// the narrowing to 16.16 and adds the half weight step.
		const coordinateBits = 32
		coordinate := int64(kleidiRoundingDiv(uint64(isw)<<(coordinateBits-1), uint64(idw))) -
			(1 << (coordinateBits - 1)) + (3 << (coordinateBits - kleidiFixpBits - 1))
		groupStep := int64(kleidiRoundingDiv(uint64(isw*kleidiStep)<<coordinateBits, uint64(idw)))
		var scaleX [kleidiStep]uint32
		for p := range scaleX {
			scaleX[p] = uint32(kleidiRoundingDiv(uint64(int64(p)*isw)<<kleidiFixpBits, uint64(idw)))
		}

		for handled := 0; handled < full; {
			sx := coordinate >> (coordinateBits - kleidiFixpBits)
			srcBase := (sx >> kleidiFixpBits) * channels
			frac0 := uint32(sx & (1<<kleidiFixpBits - 1))
			for v := 0; v < 3 && handled < full; v++ {
				var elem0, elem1 [kleidiStep]int8
				var frac [kleidiStep]int32
				for j := 0; j < kleidiStep; j++ {
					s := scaleX[kleidi2609LanePixel[v][j]] + frac0
					idx := int8(s >> kleidiFixpBits)
					elem0[j] = idx*channels + kleidi2609LaneChannel[v][j]
					elem1[j] = (idx+1)*channels + kleidi2609LaneChannel[v][j]
					frac[j] = kleidi2609Fraction(int64(s))
				}
				// The load address follows the first pixel, kept in the row.
				first := min(elem0[0], elem0[1], elem0[2])
				base := min(max(srcBase+int64(first), 0), maxBase)
				adjust := int8(base - srcBase)
				for j := 0; j < kleidiStep; j++ {
					set(dst+j, base, uint8(elem0[j]-adjust), uint8(elem1[j]-adjust), frac[j], table,
						setRightmost && j == kleidiStep-1)
				}
				handled++
				dst += kleidiStep
			}
			coordinate += groupStep
		}
	}

	const halfTable = 2 * kleidiStep
	maxBase := int64(max(sw*channels-halfTable, 0))
	maxDst := dw*channels - kleidiHalfStep
	onePixel := int64(kleidiRoundingDiv(uint64(isw)<<kleidiFixpBits, uint64(idw)))
	for i := 0; i < half; i++ {
		dst = min(dst, maxDst)
		dx, inPixel := int64(dst/channels), int64(dst%channels)
		sx := kleidi2609AlignedScale(dx, isw, idw)
		next := kleidi2609AlignedScale(dx+1, isw, idw)
		srcElem := (sx>>kleidiFixpBits)*channels + inPixel
		base := min(max(min(srcElem, (next>>kleidiFixpBits)*channels), 0), maxBase)

		frac := kleidi2609Fraction(sx)
		if srcElem < base {
			frac = 0
		}
		j := 0
		src0 := (sx >> kleidiFixpBits) * channels
		for ; j < channels-int(inPixel); j++ {
			off := src0 + inPixel + int64(j) - base
			set(dst+j, base, uint8(off), uint8(off+channels), frac, halfTable, false)
		}
		for j < kleidiHalfStep {
			sx += onePixel
			src0 = (sx >> kleidiFixpBits) * channels
			frac = kleidi2609Fraction(sx)
			for k := 0; j < kleidiHalfStep && k < channels; j, k = j+1, k+1 {
				off := src0 + int64(k) - base
				set(dst+j, base, uint8(off), uint8(off+channels), frac, halfTable, false)
			}
		}
		dst += kleidiHalfStep
	}
	return taps
}

// kleidi2609ResizeLinear3 resizes a 3-channel image the way KleidiCV 26.09
// does, or returns nil when KleidiCV leaves the image to OpenCV.
func kleidi2609ResizeLinear3(src []byte, sw, sh, dw, dh int) []byte {
	const channels = 3
	var taps []kleidiTap
	switch kleidi2609Route(sw, sh, dw, dh) {
	case kleidi2609None:
		return nil
	case kleidi2609Quarter:
		// resize_to_quarter is (a+b+c+d+2)>>2, which is what OpenCV's own
		// code does for an exact 2× reduction.
		return ResizeLinear(src, sw, sh, channels, dw, dh)
	case kleidi2609Rows:
		// The same width maps every column onto itself with weight zero.
		taps = make([]kleidiTap, dw*channels)
		for e := range taps {
			taps[e] = kleidiTap{left: int32(e), right: int32(e)}
		}
	case kleidi2609Downsize:
		taps = kleidi2609Taps(sw, dw)
	}

	dst := make([]byte, dw*dh*channels)
	srcStride, dstStride := sw*channels, dw*channels
	at := func(row []byte, off int32) int32 {
		if off < 0 {
			return 0
		}
		return int32(row[off])
	}
	for dy := 0; dy < dh; dy++ {
		sy := kleidi2609AlignedScale(int64(dy), int64(sh), int64(dh))
		y0 := int(sy >> kleidiFixpBits)
		yfrac := kleidi2609Fraction(sy)
		yTop, yBottom := min(max(y0, 0), sh-1), min(max(y0+1, 0), sh-1)
		top := src[yTop*srcStride : (yTop+1)*srcStride]
		bottom := src[yBottom*srcStride : (yBottom+1)*srcStride]
		out := dst[dy*dstStride : (dy+1)*dstStride]
		for e, t := range taps {
			upper := kleidi2609Lerp(at(top, t.left), at(top, t.right), t.frac)
			lower := kleidi2609Lerp(at(bottom, t.left), at(bottom, t.right), t.frac)
			out[e] = byte(kleidi2609Lerp(upper, lower, yfrac))
		}
	}
	return dst
}
