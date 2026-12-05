// The arithmetic in this file follows KleidiCV
// <https://gitlab.arm.com/kleidi/kleidicv>, Copyright 2024 - 2026 Arm Limited
// and/or its affiliates, licensed under the Apache License 2.0. It was
// rewritten in Go and changed for this package.
// See ../NOTICE and ../LICENSE-APACHE-2.0.

package imgmath

// OpenCV's AArch64 builds do not always resize with OpenCV's own code. From
// OpenCV 5.0 they hand a 3-channel INTER_LINEAR reduction of up to 3× in
// width to the KleidiCV library, whose arithmetic differs: 8-bit weights,
// rows blended before columns, and source columns stepped in 16.16 fixed
// point. This file reproduces KleidiCV 26.03, the release OpenCV 5.0.0 builds
// against (kleidicv/src/resize/resize_linear_generic_u8_neon.h, the 3-channel
// generator and ResizeGenericU8Operation).

// ResizeKernel selects whose INTER_LINEAR arithmetic ResizeLinearKernel
// reproduces.
type ResizeKernel int

const (
	// ResizeGeneric is OpenCV's own resize code. Every x86-64 build uses
	// it, and so does every build when the width shrinks by more than 3×.
	ResizeGeneric ResizeKernel = iota
	// ResizeKleidiCV2603 is what OpenCV 5.0 AArch64 builds use for a
	// 3-channel image whose width shrinks by up to 3×. Other images take
	// the ResizeGeneric path, as they do in OpenCV.
	ResizeKleidiCV2603
	// ResizeKleidiCV2609 is what OpenCV 5.1 AArch64 builds use for the
	// same images, with different arithmetic. Only reductions are
	// reproduced; an enlargement takes the ResizeGeneric path.
	ResizeKleidiCV2609
)

// ResizeLinearKernel is ResizeLinear with a choice of arithmetic.
func ResizeLinearKernel(src []byte, sw, sh, cn, dw, dh int, kernel ResizeKernel) []byte {
	if cn == 3 && len(src) == sw*sh*3 {
		switch kernel {
		case ResizeKleidiCV2603:
			if kleidiImplemented(sw, sh, dw, dh) {
				return kleidiResizeLinear3(src, sw, sh, dw, dh)
			}
		case ResizeKleidiCV2609:
			if dst := kleidi2609ResizeLinear3(src, sw, sh, dw, dh); dst != nil {
				return dst
			}
		}
	}
	return ResizeLinear(src, sw, sh, cn, dw, dh)
}

// kleidiImplemented mirrors resize_linear_u8_is_implemented for 3 channels:
// outside this range KleidiCV declines and OpenCV resizes the image itself.
func kleidiImplemented(sw, sh, dw, dh int) bool {
	return sw > 0 && sh > 0 && dw > 0 && dh > 0 &&
		dw*3 >= sw && dw < sw && dh < sh && dw*3 >= 8 && sw*3 >= 32
}

const (
	kleidiFixpBits = 16
	kleidiFixpHalf = 1 << (kleidiFixpBits - 1)
	kleidiStep     = 16 // bytes per vector
	kleidiHalfStep = 8
)

func kleidiRoundingDiv(nom, denom uint64) uint64 { return (nom + denom/2) / denom }

// kleidiAlignedScale maps a destination coordinate to a centre-aligned source
// coordinate in 16.16, plus half of the 8-bit weight step for later rounding.
func kleidiAlignedScale(x, nom, denom uint64) uint64 {
	return kleidiRoundingDiv(((x<<kleidiFixpBits)+kleidiFixpHalf)*nom, denom) -
		kleidiFixpHalf + (1 << (kleidiFixpBits - 9))
}

// kleidiTap is the pair of source bytes and the weight for one destination
// byte of a row. An offset of -1 reads as zero, which is what a NEON table
// lookup returns for an index past its table.
type kleidiTap struct {
	left, right int32
	frac        int32
}

// Destination pixel of each lane, and its channel offset, for the three
// vectors of a 48-byte group, which start on channel 0, 1 and 2 of a pixel
// (gen_vsx_r/g/b and gen_vsx_idx_diff_r/g/b).
var (
	kleidiLanePixel = [3][kleidiStep]uint64{
		{0, 0, 0, 1, 1, 1, 2, 2, 2, 3, 3, 3, 4, 4, 4, 5},
		{0, 0, 1, 1, 1, 2, 2, 2, 3, 3, 3, 4, 4, 4, 5, 5},
		{0, 1, 1, 1, 2, 2, 2, 3, 3, 3, 4, 4, 4, 5, 5, 5},
	}
	kleidiLaneChannel = [3][kleidiStep]uint8{
		{0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0},
		{0, 1, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1},
		{0, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2},
	}
)

// kleidiTaps reproduces RowInterpolationConstantsGenerator<kRatio, 3>. The
// library computes the constants one vector at a time and steps the source
// coordinate between vectors by a rounded increment, so a column can land one
// weight step away from the directly scaled coordinate; vectors at the end of
// the row are pulled back to stay inside it and overwrite earlier results.
// Following the same order gives the same bytes.
func kleidiTaps(sw, dw int) []kleidiTap {
	const channels = 3
	usw, udw := uint64(sw), uint64(dw)
	inverseScale := float64(sw) / float64(dw)
	ratio := 3 // source vectors loaded per destination vector
	if inverseScale < 1.8 {
		ratio = 2
	}
	setRightmost := inverseScale >= 2.8

	scaleX := func(dx uint64) uint32 {
		return uint32(kleidiRoundingDiv((dx*usw)<<kleidiFixpBits, udw))
	}
	toSrcX := func(dx uint64) uint64 { return kleidiAlignedScale(dx, usw, udw) }
	onePixel := kleidiRoundingDiv(usw<<kleidiFixpBits, udw)

	rowLen := int32(sw * channels)
	taps := make([]kleidiTap, dw*channels)
	set := func(e int, base uint64, rel uint8, frac uint32, table int, directRight bool) {
		t := kleidiTap{left: -1, right: -1, frac: int32(frac)}
		if int(rel) < table {
			t.left = int32(base) + int32(rel)
		}
		if directRight {
			t.right = int32(base) + int32(rel) + channels
		} else if r := rel + channels; int(r) < table {
			t.right = int32(base) + int32(r)
		}
		// The byte after the last pixel only ever has weight zero.
		if t.right >= rowLen {
			t.right = t.left
		}
		taps[e] = t
	}

	// fill_idx_xfrac: lanes of one vector, one source step per pixel.
	scalar := func(lanes, inPixel int, srcElem, base, sx uint64, dst, table int, directLast bool) {
		j := 0
		idx := uint8(srcElem - base)
		frac := uint32(sx&(1<<kleidiFixpBits-1)) >> 8
		for ; j < channels-inPixel; j++ {
			set(dst+j, base, idx+uint8(j), frac, table, directLast && j == lanes-1)
		}
		for j < lanes {
			sx += onePixel
			idx = uint8((sx>>kleidiFixpBits)*channels - base)
			frac = uint32(sx&(1<<kleidiFixpBits-1)) >> 8
			for k := 0; j < lanes && k < channels; j, k = j+1, k+1 {
				set(dst+j, base, idx+uint8(k), frac, table, directLast && j == lanes-1)
			}
		}
	}

	twoX := 0
	if sw*channels >= kleidiStep*ratio {
		twoX = dw * channels / (2 * kleidiStep)
	}
	half := (dw*channels - twoX*2*kleidiStep + kleidiHalfStep - 1) / kleidiHalfStep
	full := twoX * 2
	fullTable := kleidiStep * ratio

	dst := 0
	handled := 0
	if full > 3 {
		needsPullback := func(d int) bool {
			src := (toSrcX(uint64(d/channels))>>kleidiFixpBits)*channels + uint64(d%channels)
			return src+uint64(kleidiStep*ratio) > usw*channels
		}
		last := full - 1
		for {
			if !needsPullback(last * kleidiStep) {
				break
			}
			last--
			if last <= 0 {
				break
			}
		}
		noPullback := last + 1
		if last == 0 && needsPullback(0) {
			noPullback = 0
		}

		sx := toSrcX(0)
		five := kleidiRoundingDiv((usw*5)<<kleidiFixpBits, udw)
		six := kleidiRoundingDiv((usw*6)<<kleidiFixpBits, udw)
		recalibrate := 0
		for i := 0; i < noPullback/3; i++ {
			if recalibrate == 170 {
				sx = toSrcX(uint64(dst / channels))
				recalibrate = 0
			} else {
				recalibrate++
			}
			for v := 0; v < 3; v++ {
				base := (sx>>kleidiFixpBits)*channels + uint64(v)
				frac0 := uint32(sx & (1<<kleidiFixpBits - 1))
				for j := 0; j < kleidiStep; j++ {
					s := scaleX(kleidiLanePixel[v][j]) + frac0
					rel := uint8(s>>kleidiFixpBits) * channels
					if rel < uint8(v) { // vqsubq_u8
						rel = 0
					} else {
						rel -= uint8(v)
					}
					rel += kleidiLaneChannel[v][j]
					set(dst+v*kleidiStep+j, base, rel, (s>>8)&0xFF, fullTable,
						setRightmost && j == kleidiStep-1)
				}
				if v == 2 {
					sx += six
				} else {
					sx += five
				}
			}
			handled += 3
			dst += 3 * kleidiStep
		}
	}
	maxBase := uint64(max(sw*channels-kleidiStep*ratio, 0))
	for ; handled < full; handled++ {
		inPixel := dst % channels
		sx := toSrcX(uint64(dst / channels))
		srcElem := (sx>>kleidiFixpBits)*channels + uint64(inPixel)
		scalar(kleidiStep, inPixel, srcElem, min(maxBase, srcElem), sx, dst, fullTable, setRightmost)
		dst += kleidiStep
	}

	// Half vectors finish the row; the last is pulled back to end on it.
	const halfTable = 2 * kleidiStep
	maxBase = uint64(max(sw*channels-halfTable, 0))
	maxDst := dw*channels - kleidiHalfStep
	for i := 0; i < half; i++ {
		dst = min(dst, maxDst)
		inPixel := dst % channels
		sx := toSrcX(uint64(dst / channels))
		srcElem := (sx>>kleidiFixpBits)*channels + uint64(inPixel)
		scalar(kleidiHalfStep, inPixel, srcElem, min(maxBase, srcElem), sx, dst, halfTable, false)
		dst += kleidiHalfStep
	}
	return taps
}

func kleidiResizeLinear3(src []byte, sw, sh, dw, dh int) []byte {
	const channels = 3
	taps := kleidiTaps(sw, dw)
	dst := make([]byte, dw*dh*channels)
	srcStride, dstStride := sw*channels, dw*channels
	at := func(row []byte, off int32) int32 {
		if off < 0 {
			return 0
		}
		return int32(row[off])
	}
	for dy := 0; dy < dh; dy++ {
		sy := kleidiAlignedScale(uint64(dy), uint64(sh), uint64(dh))
		y0 := int(sy >> kleidiFixpBits)
		yfrac := int32(sy&(1<<kleidiFixpBits-1)) >> 8
		// The row after the last one only ever has weight zero.
		y1 := min(y0+1, sh-1)
		top := src[y0*srcStride : (y0+1)*srcStride]
		bottom := src[y1*srcStride : (y1+1)*srcStride]
		out := dst[dy*dstStride : (dy+1)*dstStride]
		for e, t := range taps {
			a, b := at(top, t.left), at(top, t.right)
			c, d := at(bottom, t.left), at(bottom, t.right)
			// vraddhn_u16: round to nearest, keep the high byte.
			left := (a<<8 + (c-a)*yfrac + 128) >> 8
			right := (b<<8 + (d-b)*yfrac + 128) >> 8
			out[e] = byte((left<<8 + (right-left)*t.frac + 128) >> 8)
		}
	}
	return dst
}
