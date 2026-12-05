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
// See ../NOTICE and ../LICENSE-APACHE-2.0.

package imgmath

// Ported from OpenCV modules/imgproc/src/resize.cpp (cv::hal::resize, 8-bit
// paths). PySceneDetect resizes with cv2.resize, so the detectors only match
// it when the resampling arithmetic is OpenCV's, including its fixed-point
// rounding. Every float32 product below is wrapped in a conversion so the Go
// compiler cannot fuse it into an FMA; the results are then the same on every
// architecture and equal to OpenCV's x86-64 builds.

import "math"

const (
	resizeCoefBits  = 11 // INTER_RESIZE_COEF_BITS
	resizeCoefScale = 1 << resizeCoefBits
)

// ResizeLinear resizes an interleaved 8-bit image with cn channels from
// sw×sh to dw×dh like cv2.resize(src, (dw, dh), interpolation=cv2.INTER_LINEAR).
func ResizeLinear(src []byte, sw, sh, cn, dw, dh int) []byte {
	return resize8U(src, sw, sh, cn, dw, dh, false, false)
}

// ResizeArea resizes an interleaved 8-bit image with cn channels from sw×sh
// to dw×dh like cv2.resize(src, (dw, dh), interpolation=cv2.INTER_AREA).
func ResizeArea(src []byte, sw, sh, cn, dw, dh int) []byte {
	return resize8U(src, sw, sh, cn, dw, dh, true, false)
}

// ResizeAreaFused is ResizeArea as OpenCV's AArch64 builds compute it. A
// reduction by a non-integer factor sums weighted pixels in float32, and
// compilers for AArch64 fuse each multiply-add into one rounding where
// x86-64 builds round twice. A sum that lands on a half then rounds the
// other way, which moves an output pixel by one level.
func ResizeAreaFused(src []byte, sw, sh, cn, dw, dh int) []byte {
	return resize8U(src, sw, sh, cn, dw, dh, true, true)
}

func resize8U(src []byte, sw, sh, cn, dw, dh int, area, fused bool) []byte {
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 || cn <= 0 || len(src) != sw*sh*cn {
		return nil
	}
	dst := make([]byte, dw*dh*cn)
	if sw == dw && sh == dh {
		copy(dst, src)
		return dst
	}

	invScaleX := float64(dw) / float64(sw)
	invScaleY := float64(dh) / float64(sh)
	scaleX, scaleY := 1/invScaleX, 1/invScaleY
	iscaleX, iscaleY := cvRound(scaleX), cvRound(scaleY)
	const dblEpsilon = 2.220446049250313e-16
	areaFast := math.Abs(scaleX-float64(iscaleX)) < dblEpsilon &&
		math.Abs(scaleY-float64(iscaleY)) < dblEpsilon

	// An exact 2× reduction with INTER_LINEAR is done as INTER_AREA.
	if !area && areaFast && iscaleX == 2 && iscaleY == 2 {
		area = true
	}

	// True area interpolation exists only for shrinking; otherwise INTER_AREA
	// falls through to a bilinear variant.
	if area && scaleX >= 1 && scaleY >= 1 {
		if areaFast {
			resizeAreaFast(src, dst, sw, sh, cn, dw, dh, iscaleX, iscaleY)
		} else {
			resizeAreaGeneric(src, dst, sw, sh, cn, dw, dh, scaleX, scaleY, fused)
		}
		return dst
	}

	resizeLinearFixed(src, dst, sw, sh, cn, dw, dh, scaleX, scaleY, invScaleX, invScaleY, area)
	return dst
}

// cvRound rounds half to even, like OpenCV's cvRound / saturate_cast<int>.
func cvRound(v float64) int { return int(math.RoundToEven(v)) }

// satU8 is saturate_cast<uchar>(float).
func satU8(v float32) byte {
	return byte(max(0, min(255, cvRound(float64(v)))))
}

// satS16 is saturate_cast<short>(float).
func satS16(v float32) int32 {
	return int32(max(-32768, min(32767, cvRound(float64(v)))))
}

// resizeAreaFast ports resizeAreaFast_Invoker<uchar, int, ...>: an integer
// box filter, with a rounding shift for the 2×2 case.
func resizeAreaFast(src, dst []byte, sw, sh, cn, dw, dh, scaleX, scaleY int) {
	area := scaleX * scaleY
	scale := float32(1) / float32(area)
	srcW, dstW := sw*cn, dw*cn
	dwidth1 := (sw / scaleX) * cn
	fast2x2 := scaleX == 2 && scaleY == 2 && (cn == 1 || cn == 3 || cn == 4)

	for dy := 0; dy < dh; dy++ {
		D := dst[dy*dstW : (dy+1)*dstW]
		sy0 := dy * scaleY
		if sy0 >= sh {
			continue // row is already zero
		}
		w := 0
		if sy0+scaleY <= sh {
			w = dwidth1
		}
		dx := 0
		for ; dx < w; dx++ {
			sx0 := (dx/cn)*scaleX*cn + dx%cn
			if fast2x2 {
				S := src[sy0*srcW+sx0:]
				N := src[(sy0+1)*srcW+sx0:]
				D[dx] = byte((int(S[0]) + int(S[cn]) + int(N[0]) + int(N[cn]) + 2) >> 2)
				continue
			}
			sum := 0
			for sy := 0; sy < scaleY; sy++ {
				S := src[(sy0+sy)*srcW+sx0:]
				for sx := 0; sx < scaleX*cn; sx += cn {
					sum += int(S[sx])
				}
			}
			D[dx] = satU8(float32(sum) * scale)
		}
		// Cells that run past the right or bottom edge average what exists.
		for ; dx < dstW; dx++ {
			sx0 := (dx/cn)*scaleX*cn + dx%cn
			if sx0 >= srcW {
				continue
			}
			sum, count := 0, 0
			for sy := 0; sy < scaleY && sy0+sy < sh; sy++ {
				S := src[(sy0+sy)*srcW+sx0:]
				for sx := 0; sx < scaleX*cn && sx0+sx < srcW; sx += cn {
					sum += int(S[sx])
					count++
				}
			}
			D[dx] = satU8(float32(sum) / float32(count))
		}
	}
}

// decimateAlpha is one source→destination contribution (DecimateAlpha).
type decimateAlpha struct {
	si, di int
	alpha  float32
}

// computeResizeAreaTab ports the function of the same name.
func computeResizeAreaTab(ssize, dsize, cn int, scale float64) []decimateAlpha {
	tab := make([]decimateAlpha, 0, ssize*2)
	for dx := 0; dx < dsize; dx++ {
		fsx1 := float64(dx) * scale
		fsx2 := fsx1 + scale
		cellWidth := math.Min(scale, float64(ssize)-fsx1)

		sx1, sx2 := int(math.Ceil(fsx1)), int(math.Floor(fsx2))
		sx2 = min(sx2, ssize-1)
		sx1 = min(sx1, sx2)

		if float64(sx1)-fsx1 > 1e-3 {
			tab = append(tab, decimateAlpha{(sx1 - 1) * cn, dx * cn, float32((float64(sx1) - fsx1) / cellWidth)})
		}
		for sx := sx1; sx < sx2; sx++ {
			tab = append(tab, decimateAlpha{sx * cn, dx * cn, float32(1.0 / cellWidth)})
		}
		if fsx2-float64(sx2) > 1e-3 {
			a := math.Min(math.Min(fsx2-float64(sx2), 1.0), cellWidth) / cellWidth
			tab = append(tab, decimateAlpha{sx2 * cn, dx * cn, float32(a)})
		}
	}
	return tab
}

// mulAdd32 returns a*b + c in float32: rounded after the product and again
// after the sum, or once when fused. The fused form goes through float64,
// where the product of two float32 values is exact.
func mulAdd32(a, b, c float32, fused bool) float32 {
	if fused {
		return float32(math.FMA(float64(a), float64(b), float64(c)))
	}
	return c + float32(a*b)
}

// resizeAreaGeneric ports ResizeArea_Invoker<uchar, float>: a weighted box
// filter accumulated in float32.
func resizeAreaGeneric(src, dst []byte, sw, sh, cn, dw, dh int, scaleX, scaleY float64, fused bool) {
	xtab := computeResizeAreaTab(sw, dw, cn, scaleX)
	ytab := computeResizeAreaTab(sh, dh, 1, scaleY)
	if len(ytab) == 0 {
		return
	}
	srcW, dstW := sw*cn, dw*cn
	buf := make([]float32, dstW)
	sum := make([]float32, dstW)
	store := func(dy int) {
		D := dst[dy*dstW : (dy+1)*dstW]
		for dx := range D {
			D[dx] = satU8(sum[dx])
		}
	}

	// OpenCV adds rows four columns at a time with separate multiply and add
	// instructions while four or more columns remain after the group, and
	// finishes with scalar code, which is what the compiler fuses.
	vectorEnd := 0
	for vectorEnd+4 < dstW {
		vectorEnd += 4
	}

	prevDy := ytab[0].di
	for _, yt := range ytab {
		S := src[yt.si*srcW : (yt.si+1)*srcW]
		clear(buf)
		for _, xt := range xtab {
			for c := 0; c < cn; c++ {
				buf[xt.di+c] = mulAdd32(float32(S[xt.si+c]), xt.alpha, buf[xt.di+c], fused)
			}
		}
		if yt.di != prevDy {
			store(prevDy)
			for dx := range sum {
				sum[dx] = float32(yt.alpha * buf[dx])
			}
			prevDy = yt.di
		} else {
			for dx := range sum {
				sum[dx] = mulAdd32(yt.alpha, buf[dx], sum[dx], fused && dx >= vectorEnd)
			}
		}
	}
	store(prevDy)
}

// resizeLinearFixed ports the INTER_LINEAR branch of cv::hal::resize for
// CV_8U: HResizeLinear and VResizeLinear with 11-bit fixed-point weights.
// areaMode selects the coefficient rule INTER_AREA uses when enlarging.
func resizeLinearFixed(src, dst []byte, sw, sh, cn, dw, dh int,
	scaleX, scaleY, invScaleX, invScaleY float64, areaMode bool) {
	xofs := make([]int, dw)
	ialpha := make([][2]int32, dw)
	xmax := dw
	for dx := 0; dx < dw; dx++ {
		sx, fx := linearCoef(dx, scaleX, invScaleX, areaMode)
		if sx < 0 {
			fx, sx = 0, 0
		}
		if sx+1 >= sw {
			xmax = min(xmax, dx)
			if sx >= sw-1 {
				fx, sx = 0, sw-1
			}
		}
		xofs[dx] = sx * cn
		ialpha[dx] = [2]int32{satS16((1 - fx) * resizeCoefScale), satS16(fx * resizeCoefScale)}
	}

	srcW, dstW := sw*cn, dw*cn
	rows := [2][]int32{make([]int32, dstW), make([]int32, dstW)}
	rowSy := [2]int{-1, -1}
	hresize := func(sy int, out []int32) {
		S := src[sy*srcW : (sy+1)*srcW]
		for dx := 0; dx < dw; dx++ {
			sx := xofs[dx]
			for c := 0; c < cn; c++ {
				if dx < xmax {
					out[dx*cn+c] = int32(S[sx+c])*ialpha[dx][0] + int32(S[sx+cn+c])*ialpha[dx][1]
				} else {
					out[dx*cn+c] = int32(S[sx+c]) * resizeCoefScale
				}
			}
		}
	}

	for dy := 0; dy < dh; dy++ {
		sy0, fy := linearCoef(dy, scaleY, invScaleY, areaMode)
		b0, b1 := satS16((1-fy)*resizeCoefScale), satS16(fy*resizeCoefScale)

		var want [2]int
		for k := range want {
			want[k] = max(0, min(sy0+k, sh-1))
		}
		// Reuse the second buffered row when the window advances by one.
		if want[0] == rowSy[1] && want[0] != rowSy[0] {
			rows[0], rows[1] = rows[1], rows[0]
			rowSy[0], rowSy[1] = rowSy[1], rowSy[0]
		}
		for k := range want {
			if rowSy[k] != want[k] {
				hresize(want[k], rows[k])
				rowSy[k] = want[k]
			}
		}

		D := dst[dy*dstW : (dy+1)*dstW]
		S0, S1 := rows[0], rows[1]
		for x := range D {
			D[x] = byte((((b0 * (S0[x] >> 4)) >> 16) + ((b1 * (S1[x] >> 4)) >> 16) + 2) >> 2)
		}
	}
}

// linearCoef returns the source index and fractional weight for destination
// index d, as computed in cv::hal::resize.
func linearCoef(d int, scale, invScale float64, areaMode bool) (int, float32) {
	if !areaMode {
		f := float32(float64((float64(d)+0.5)*scale) - 0.5)
		s := int(math.Floor(float64(f)))
		return s, f - float32(s)
	}
	s := int(math.Floor(float64(d) * scale))
	f := float32(float64(d+1) - float64(float64(s+1)*invScale))
	if f <= 0 {
		return s, 0
	}
	return s, f - float32(math.Floor(float64(f)))
}
