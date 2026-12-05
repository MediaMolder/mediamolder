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

import (
	"math"
	"slices"
)

// EstimatedKernelSize returns the morphological dilation kernel size for a
// frame of dimensions w×h.
//
// Ported from PySceneDetect content_detector._estimated_kernel_size():
//
//	size = 4 + round(sqrt(w*h) / 192); if size is even, size += 1
//
// where round is Python's (half to even). The returned value k is used to
// construct a k×k rectangular kernel.
func EstimatedKernelSize(w, h int) int {
	k := 4 + int(math.RoundToEven(math.Sqrt(float64(w*h))/192.0))
	if k%2 == 0 {
		k++
	}
	return k
}

// DetectEdges ports ContentDetector._detect_edges: Canny thresholds derived
// from the median of the luma plane (sigma = 1/3, truncated to integers),
// followed by dilation with a kernelSize×kernelSize kernel.
func DetectEdges(lum []byte, w, h, kernelSize int) []byte {
	// A variable, not a constant: 1.0-sigma must round like Python's float
	// arithmetic, which differs from the exact constant 2/3 by one ulp.
	var sigma float64 = 1.0 / 3.0
	median := Median(lum)
	low := int(math.Max(0, (1.0-sigma)*median))
	high := int(math.Min(255, (1.0+sigma)*median))
	return Dilate(Canny(lum, w, h, low, high), w, h, kernelSize)
}

// Median returns numpy.median(data) for a byte plane: the middle value, or
// the mean of the two middle values when the length is even.
func Median(data []byte) float64 {
	n := len(data)
	if n == 0 {
		return 0
	}
	var hist [256]int
	for _, v := range data {
		hist[v]++
	}
	// kth returns the k-th smallest value (0-based).
	kth := func(k int) float64 {
		cum := 0
		for i, c := range hist {
			cum += c
			if cum > k {
				return float64(i)
			}
		}
		return 255
	}
	if n%2 == 1 {
		return kth(n / 2)
	}
	return (kth(n/2-1) + kth(n/2)) / 2
}

// Canny applies the Canny edge detector to a GRAY8 image and returns a binary
// edge map (255 = edge, 0 = not). It is a port of OpenCV's cv::Canny with its
// defaults, as called by cv2.Canny(gray, low, high): a 3×3 Sobel with
// replicated borders, the L1 gradient magnitude |dx|+|dy|, integer
// non-maximum suppression, and hysteresis that follows weak edges
// transitively from every strong one.
func Canny(gray []byte, w, h, low, high int) []byte {
	out := make([]byte, w*h)
	if w <= 0 || h <= 0 || len(gray) != w*h {
		return out
	}
	if low > high {
		low, high = high, low
	}

	// Sobel derivatives, BORDER_REPLICATE.
	dx := make([]int32, w*h)
	dy := make([]int32, w*h)
	// mag is padded by one zero pixel on every side.
	mw := w + 2
	mag := make([]int32, mw*(h+2))
	for y := 0; y < h; y++ {
		ym, yp := max(y-1, 0), min(y+1, h-1)
		for x := 0; x < w; x++ {
			xm, xp := max(x-1, 0), min(x+1, w-1)
			p00, p01, p02 := int32(gray[ym*w+xm]), int32(gray[ym*w+x]), int32(gray[ym*w+xp])
			p10, p12 := int32(gray[y*w+xm]), int32(gray[y*w+xp])
			p20, p21, p22 := int32(gray[yp*w+xm]), int32(gray[yp*w+x]), int32(gray[yp*w+xp])
			gx := (p02 + 2*p12 + p22) - (p00 + 2*p10 + p20)
			gy := (p20 + 2*p21 + p22) - (p00 + 2*p01 + p02)
			dx[y*w+x], dy[y*w+x] = gx, gy
			mag[(y+1)*mw+x+1] = abs32(gx) + abs32(gy)
		}
	}

	// edgeMap values: 0 = might be an edge, 1 = not an edge, 2 = edge.
	// The one-pixel border is 1 so the flood fill needs no bounds checks.
	edgeMap := make([]byte, mw*(h+2))
	for i := range edgeMap {
		edgeMap[i] = 1
	}
	var stack []int

	const (
		cannyShift = 15
		tg22       = 13573 // tan(22.5°) * 2^15
	)
	for y := 0; y < h; y++ {
		row := (y + 1) * mw
		for x := 0; x < w; x++ {
			i := row + x + 1
			m := mag[i]
			if m <= int32(low) {
				continue
			}
			xs, ys := dx[y*w+x], dy[y*w+x]
			ax := abs32(xs)
			ay := abs32(ys) << cannyShift
			tg22x := ax * tg22

			var isMax bool
			switch {
			case ay < tg22x: // horizontal gradient
				isMax = m > mag[i-1] && m >= mag[i+1]
			case ay > tg22x+(ax<<(cannyShift+1)): // vertical gradient
				isMax = m > mag[i-mw] && m >= mag[i+mw]
			default: // diagonal
				s := 1
				if (xs ^ ys) < 0 {
					s = -1
				}
				isMax = m > mag[i-mw-s] && m > mag[i+mw+s]
			}
			if !isMax {
				continue
			}
			if m > int32(high) {
				edgeMap[i] = 2
				stack = append(stack, i)
			} else {
				edgeMap[i] = 0
			}
		}
	}

	// Hysteresis: grow from strong pixels through connected candidates.
	neighbours := [8]int{-mw - 1, -mw, -mw + 1, -1, 1, mw - 1, mw, mw + 1}
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, d := range neighbours {
			if j := i + d; edgeMap[j] == 0 {
				edgeMap[j] = 2
				stack = append(stack, j)
			}
		}
	}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if edgeMap[(y+1)*mw+x+1] == 2 {
				out[y*w+x] = 255
			}
		}
	}
	return out
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// Dilate applies morphological dilation to img with a kernelSize×kernelSize
// rectangular structuring element. Equivalent to:
//
//	cv2.dilate(img, numpy.ones((kernelSize, kernelSize), numpy.uint8))
//
// Each output pixel is the maximum of all input pixels within the window;
// pixels outside the image are ignored, as with OpenCV's default border.
func Dilate(img []byte, w, h, kernelSize int) []byte {
	if kernelSize <= 1 {
		return slices.Clone(img)
	}
	// A square kernel is separable: take the row maximum, then the column
	// maximum. The anchor is the kernel centre (kernelSize/2), so an even
	// kernel reaches one pixel further left/up than right/down.
	before, after := kernelSize/2, kernelSize-1-kernelSize/2
	tmp := make([]byte, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var m byte
			for xx := max(0, x-before); xx <= min(w-1, x+after); xx++ {
				m = max(m, img[y*w+xx])
			}
			tmp[y*w+x] = m
		}
	}
	out := make([]byte, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var m byte
			for yy := max(0, y-before); yy <= min(h-1, y+after); yy++ {
				m = max(m, tmp[yy*w+x])
			}
			out[y*w+x] = m
		}
	}
	return out
}
