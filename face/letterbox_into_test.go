// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"testing"
)

// noisePicture returns a w by h picture of noise at the given origin, alpha included, in a
// buffer with a few spare bytes on every row.
func noisePicture(x0, y0, w, h int, seed uint32) *image.RGBA {
	stride := 4*w + 12
	img := &image.RGBA{Pix: make([]uint8, h*stride), Stride: stride, Rect: image.Rect(x0, y0, x0+w, y0+h)}
	s := seed*2654435761 + 1
	for i := range img.Pix {
		s = s*1664525 + 1013904223
		img.Pix[i] = uint8(s >> 24)
	}
	return img
}

// letterboxOld is the detector input as it was made before letterboxRGBAInto: a picture
// drawn through image.Image, then converted.
func letterboxOld(src image.Image, spec ModelSpec) []float32 {
	return inputTensor(letterbox(src, spec.InputSize, spec.InputSize), spec)
}

func letterboxNew(src *image.RGBA, spec ModelSpec) []float32 {
	n := spec.InputSize
	dst := make([]float32, 3*n*n)
	for i := range dst {
		dst[i] = float32(math.NaN()) // every value must be written
	}
	letterboxRGBAInto(dst, src, n, tensorLUT(spec), spec.SwapRB, make([]int, n))
	return dst
}

func firstDifference(a, b []float32) int {
	if len(a) != len(b) {
		return 0
	}
	for i := range a {
		if math.Float32bits(a[i]) != math.Float32bits(b[i]) {
			return i
		}
	}
	return -1
}

// The direct path gives the tensor the old two steps gave, to the bit: for pictures wider,
// taller, larger and smaller than the input, of one pixel, of none, and cut out of a larger
// picture; for the detector's spec and for one that swaps channels and subtracts a mean.
func TestLetterboxRGBAIntoMatchesOld(t *testing.T) {
	specs := map[string]ModelSpec{
		"detector":            DefaultDetectSpec,
		"swapped with a mean": {InputSize: 96, SwapRB: true, Scale: 1.0 / 128, Mean: [3]float64{0.3, -1.5, 0.99}},
		"no scale":            {InputSize: 64},
	}
	sizes := [][2]int{
		{1280, 720}, {1920, 1080}, {720, 1280}, {640, 640}, {641, 359}, {639, 640}, {17, 31},
		{1, 1}, {1, 900}, {900, 1}, {3000, 7}, {2, 2}, {96, 96}, {64, 64}, {0, 0}, {0, 5}, {5, 0},
	}
	for name, spec := range specs {
		for i, sz := range sizes {
			src := noisePicture(i*3, i*5, sz[0], sz[1], uint32(i))
			want, got := letterboxOld(src, spec), letterboxNew(src, spec)
			if d := firstDifference(got, want); d >= 0 {
				t.Errorf("%s, %dx%d: value %d is %g, want %g", name, sz[0], sz[1], d, got[d], want[d])
			}
		}
		// A picture that is part of a larger one: its rows start inside the buffer.
		whole := noisePicture(0, 0, 400, 300, 99)
		part := whole.SubImage(image.Rect(37, 21, 301, 257)).(*image.RGBA)
		want, got := letterboxOld(part, spec), letterboxNew(part, spec)
		if d := firstDifference(got, want); d >= 0 {
			t.Errorf("%s, part of a picture: value %d is %g, want %g", name, d, got[d], want[d])
		}
	}
}

// A rectangle that holds no points is a picture of no pixels, whatever Dx and Dy say: at the
// ends of the int range they wrap, and a rectangle from MaxInt to MinInt has no points and
// a width of 1. Such a picture is covered whatever its buffer, the direct path reads none
// of that buffer, and it gives what the old path gives.
func TestLetterboxRGBAIntoNoPoints(t *testing.T) {
	spec := ModelSpec{InputSize: 16}
	rects := map[string]image.Rectangle{
		"no rectangle":       {},
		"backwards":          {Min: image.Pt(5, 0), Max: image.Pt(0, 1)},
		"wraps to 1 by 1":    {Min: image.Pt(math.MaxInt, 0), Max: image.Pt(math.MinInt, 1)},
		"wraps to 3 by 2":    {Min: image.Pt(math.MaxInt-1, 0), Max: image.Pt(math.MinInt+1, 2)},
		"wraps in both ways": {Min: image.Pt(math.MaxInt, math.MaxInt), Max: image.Pt(math.MinInt, math.MinInt)},
	}
	for name, r := range rects {
		if !r.Empty() {
			t.Fatalf("%s: the rectangle holds points", name)
		}
		for bufName, pix := range map[string][]uint8{"no buffer": nil, "short buffer": make([]uint8, 2), "long buffer": noisePicture(0, 0, 8, 6, 1).Pix} {
			src := &image.RGBA{Pix: pix, Stride: 44, Rect: r}
			if !rgbaCovered(src) {
				t.Errorf("%s, %s: not covered", name, bufName)
				continue
			}
			want := letterboxOld(src, spec)
			var got []float32
			func() {
				defer func() {
					if p := recover(); p != nil {
						t.Errorf("%s, %s: the direct path panicked: %v", name, bufName, p)
					}
				}()
				got = letterboxNew(src, spec)
			}()
			if got == nil {
				continue
			}
			if d := firstDifference(got, want); d >= 0 {
				t.Errorf("%s, %s: value %d is %g, want %g", name, bufName, d, got[d], want[d])
			}
		}
	}
}

// A picture whose buffer is shorter than its rectangle says is not read directly.
// A row can be too long for a byte offset into it to fit 32 bits. The offsets are held to
// whole-number arithmetic: column i of n takes pixel round(i*origW/n).
func TestSourceColsLongRow(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("a row this long does not fit in memory here")
	}
	const n, origW = 640, 1 << 30
	cols := make([]int, n)
	sourceCols(cols, 0, float64(n)/origW, origW)
	for i, c := range cols {
		if want := 4 * ((2*int64(i)*origW + n) / (2 * n)); int64(c) != want {
			t.Fatalf("column %d: offset %d, want %d", i, c, want)
		}
	}
}

func TestRGBACovered(t *testing.T) {
	good := noisePicture(0, 0, 8, 6, 1)
	if !rgbaCovered(good) {
		t.Error("a whole picture is not covered")
	}
	if part := good.SubImage(image.Rect(2, 1, 7, 6)).(*image.RGBA); !rgbaCovered(part) {
		t.Error("part of a picture is not covered")
	}
	if !rgbaCovered(&image.RGBA{}) {
		t.Error("a picture of no pixels is not covered")
	}
	short := *good
	short.Pix = short.Pix[:len(short.Pix)/2]
	narrow := *good
	narrow.Stride = 4
	// A stride or a rectangle can be any int, so the sizes below are ones whose products do
	// not fit in one: the check must refuse them without multiplying its way to a yes.
	hugeStride := *good
	hugeStride.Stride = math.MaxInt/2 + 1
	wrapStride := *good
	wrapStride.Rect = image.Rect(0, 0, 8, 5)
	wrapStride.Stride = math.MaxInt/4 + 1
	hugeWidth := *good
	hugeWidth.Rect = image.Rect(0, 0, math.MaxInt/4+1, 1)
	hugeWidth.Stride = math.MaxInt
	wideAsAnInt := *good
	wideAsAnInt.Rect = image.Rectangle{Min: image.Pt(math.MinInt, 0), Max: image.Pt(math.MaxInt, 1)}
	for name, img := range map[string]*image.RGBA{
		"short buffer":                 &short,
		"narrow stride":                &narrow,
		"stride that overflows":        &hugeStride,
		"stride that wraps to nothing": &wrapStride,
		"width that overflows":         &hugeWidth,
		"rectangle wider than an int":  &wideAsAnInt,
	} {
		if rgbaCovered(img) {
			t.Errorf("%s: covered", name)
		}
	}
}

func BenchmarkDetectorInput(b *testing.B) {
	spec := DefaultDetectSpec
	n := spec.InputSize
	for _, sz := range [][2]int{{1280, 720}, {1920, 1080}} {
		src := noisePicture(0, 0, sz[0], sz[1], 7)
		b.Run(fmt.Sprintf("old/%dx%d", sz[0], sz[1]), func(b *testing.B) {
			b.ReportAllocs()
			dst := make([]float32, 3*n*n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				copy(dst, letterboxOld(src, spec))
			}
		})
		b.Run(fmt.Sprintf("direct/%dx%d", sz[0], sz[1]), func(b *testing.B) {
			b.ReportAllocs()
			dst, lut, cols := make([]float32, 3*n*n), tensorLUT(spec), make([]int, n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				letterboxRGBAInto(dst, src, n, lut, spec.SwapRB, cols)
			}
		})
	}
}
