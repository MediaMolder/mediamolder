// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import (
	"image"
	"math"
)

// tensorLUT gives, for each of the three planes of a spec's input tensor, the value a byte
// becomes: what inputTensor computes for one channel of one pixel, worked out once for the
// 256 bytes there are.
func tensorLUT(spec ModelSpec) *[3][256]float32 {
	scale := spec.Scale
	if scale == 0 {
		scale = 1
	}
	var lut [3][256]float32
	for k := range lut {
		for v := range lut[k] {
			lut[k][v] = float32(float64(v)*scale - spec.Mean[k])
		}
	}
	return &lut
}

// rgbaCovered reports whether src's pixel buffer holds every pixel of its rectangle, which
// is what letterboxRGBAInto reads without asking: h-1 whole strides and one row of 4*w
// bytes, or nothing at all for a rectangle that holds no points. Nothing is multiplied until
// it is known to fit, since a stride or a rectangle can be any int.
func rgbaCovered(src *image.RGBA) bool {
	if src.Rect.Empty() {
		return true
	}
	w, h, n := src.Rect.Dx(), src.Rect.Dy(), len(src.Pix)
	if w <= 0 || h <= 0 || w > n/4 || src.Stride < 4*w {
		return false
	}
	return (n-4*w)/src.Stride >= h-1
}

// letterboxRGBAInto fills dst, an n by n input tensor of three planes, with what
// inputTensor(letterbox(src, n, n), spec) holds, to the bit, where lut is tensorLUT(spec)
// and swapRB is spec.SwapRB. It reads src's bytes where they lie and writes each tensor
// value once: no picture, no tensor and no colour value is made on the way. cols is scratch
// of at least n entries. src must pass rgbaCovered.
func letterboxRGBAInto(dst []float32, src *image.RGBA, n int, lut *[3][256]float32, swapRB bool, cols []int) {
	plane := n * n
	p0, p1, p2 := dst[:plane], dst[plane:2*plane], dst[2*plane:3*plane]
	// pad writes the value of a zero pixel, which is what letterbox leaves around the
	// picture, to tensor values [from, to) of each plane.
	pad := func(from, to int) {
		a, b, c := p0[from:to], p1[from:to], p2[from:to]
		for i := range a {
			a[i], b[i], c[i] = lut[0][0], lut[1][0], lut[2][0]
		}
	}
	// A rectangle that holds no points is a picture of no pixels. Dx and Dy do not say so
	// by themselves: at the ends of the int range they wrap to a positive size.
	origW, origH := src.Rect.Dx(), src.Rect.Dy()
	if src.Rect.Empty() || origW <= 0 || origH <= 0 {
		pad(0, plane)
		return
	}

	scale := math.Min(float64(n)/float64(origW), float64(n)/float64(origH))
	newW := max(int(math.Round(float64(origW)*scale)), 1)
	newH := max(int(math.Round(float64(origH)*scale)), 1)
	offsetX := (n - newW) / 2
	offsetY := (n - newH) / 2
	// letterbox drops what falls outside the square. Nothing does while the picture is
	// scaled to fit, and these keep the writes inside dst whatever the arithmetic gives.
	x0, x1 := max(0, -offsetX), min(newW, n-offsetX)
	y0, y1 := max(0, -offsetY), min(newH, n-offsetY)
	if x0 >= x1 || y0 >= y1 {
		pad(0, plane)
		return
	}
	left, right := offsetX+x0, offsetX+x1 // the tensor columns the picture covers
	pad(0, (offsetY+y0)*n)
	pad((offsetY+y1)*n, plane)

	// The source column of each tensor column, as an offset into a row of pixels.
	cols = cols[:x1-x0]
	sourceCols(cols, x0, scale, origW)
	first, third := 0, 2 // the byte of a pixel that plane 0 and plane 2 take
	if swapRB {
		first, third = 2, 0
	}
	for dy := y0; dy < y1; dy++ {
		sy := min(int(float64(dy)/scale+0.5), origH-1)
		row := src.Pix[sy*src.Stride:]
		row = row[:4*origW]
		line := (offsetY + dy) * n
		pad(line, line+left)
		pad(line+right, line+n)
		d := line + left
		o0, o1, o2 := p0[d:d+len(cols)], p1[d:d+len(cols)], p2[d:d+len(cols)]
		for i, c := range cols {
			px := row[c : c+4 : c+4]
			o0[i] = lut[0][px[first]]
			o1[i] = lut[1][px[1]]
			o2[i] = lut[2][px[third]]
		}
	}
}

// sourceCols fills cols with the source column each tensor column from x0 on takes, as an
// offset into a row of origW pixels scaled by scale.
func sourceCols(cols []int, x0 int, scale float64, origW int) {
	for i := range cols {
		cols[i] = 4 * min(int(float64(x0+i)/scale+0.5), origW-1)
	}
}
