// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

// sizeMultiple is what each side of the model's input must be a multiple of: the network
// halves the picture five times.
const sizeMultiple = 32

// pixels is a picture of packed 8-bit samples: bpp of them to a pixel, red, green and blue
// first, with rows stride bytes apart.
type pixels struct {
	pix           []byte
	stride, bpp   int
	width, height int
}

// inputSize returns the size of the model's input for a picture w by h whose long edge the
// model is to see as longEdge pixels, a multiple of sizeMultiple. The picture is scaled by
// longEdge over its long edge, in both directions, and takes the top-left picW by picH of
// the input; the input is that rounded up to the multiple.
func inputSize(w, h, longEdge int) (inW, inH, picW, picH int) {
	long := max(w, h)
	scaled := func(side int) int {
		// Half up, and never to nothing.
		return max(int((2*int64(side)*int64(longEdge)+int64(long))/(2*int64(long))), 1)
	}
	picW, picH = scaled(w), scaled(h)
	up := func(n int) int { return (n + sizeMultiple - 1) / sizeMultiple * sizeMultiple }
	return up(picW), up(picH), picW, picH
}

// tap is where one input column or row reads the picture: two neighbours and the weight
// of the second, out of 1<<tapBits.
type tap struct {
	a, b   int32
	weight int32
}

const tapBits = 11

// taps fills t with the taps of n input columns (or rows) over a picture side of size
// pixels, where the picture's long edge long is seen as longEdge. Input position x has its
// middle at the picture's (x+0.5)*long/longEdge. A position off either end reads the end
// pixel, which is also what fills the input beyond the picture.
func taps(t []tap, size, long, longEdge int) {
	for x := range t {
		// The picture position less a half, as num over den.
		num := (2*int64(x)+1)*int64(long) - int64(longEdge)
		den := 2 * int64(longEdge)
		switch {
		case num <= 0:
			t[x] = tap{}
		case num/den >= int64(size-1):
			t[x] = tap{a: int32(size - 1), b: int32(size - 1)}
		default:
			a := num / den
			w := ((num-a*den)<<tapBits + den/2) / den
			t[x] = tap{a: int32(a), b: int32(a + 1), weight: int32(w)}
		}
	}
}

// scaler holds what one picture size needs to be scaled into the model's input, kept from
// call to call.
type scaler struct {
	w, h, longEdge int
	inW, inH       int
	cols, rows     []tap
}

// set readies s for a picture w by h, and reports the input size.
func (s *scaler) set(w, h, longEdge int) (inW, inH int) {
	if s.w == w && s.h == h && s.longEdge == longEdge {
		return s.inW, s.inH
	}
	s.w, s.h, s.longEdge = w, h, longEdge
	s.inW, s.inH, _, _ = inputSize(w, h, longEdge)
	if cap(s.cols) < s.inW {
		s.cols = make([]tap, s.inW)
	}
	if cap(s.rows) < s.inH {
		s.rows = make([]tap, s.inH)
	}
	s.cols, s.rows = s.cols[:s.inW], s.rows[:s.inH]
	long := max(w, h)
	taps(s.cols, w, long, longEdge)
	taps(s.rows, h, long, longEdge)
	return s.inW, s.inH
}

// fill writes the model's input for p into dst, three planes of inW by inH. Each sample is
// the bilinear mix of four of the picture's, rounded to 8 bits as a resized picture would
// be, then looked up in lut, which holds each plane's value for each 8-bit sample. Plane i
// takes the picture's channel order[i]. All of it is integer arithmetic and table lookups,
// so the input is the same on every machine. p must be the size s was set for.
func (s *scaler) fill(dst []float32, p pixels, lut *[3][256]float32, order [3]int) {
	plane := s.inW * s.inH
	const one, half = 1 << tapBits, 1 << (2*tapBits - 1)
	for c := 0; c < 3; c++ {
		out, table, ch := dst[c*plane:(c+1)*plane], &lut[c], order[c]
		for y, ry := range s.rows {
			rowA := p.pix[int(ry.a)*p.stride:]
			rowB := p.pix[int(ry.b)*p.stride:]
			wy := ry.weight
			line := out[y*s.inW : (y+1)*s.inW]
			for x, cx := range s.cols {
				ia, ib := int(cx.a)*p.bpp+ch, int(cx.b)*p.bpp+ch
				top := int32(rowA[ia])*(one-cx.weight) + int32(rowA[ib])*cx.weight
				bottom := int32(rowB[ia])*(one-cx.weight) + int32(rowB[ib])*cx.weight
				line[x] = table[(top*(one-wy)+bottom*wy+half)>>(2*tapBits)]
			}
		}
	}
}

// planeTable returns the lookup table for an input whose planes hold (sample/255 - mean)
// divided by std.
func planeTable(mean, std [3]float64) *[3][256]float32 {
	var lut [3][256]float32
	for c := range lut {
		for v := range lut[c] {
			lut[c][v] = float32((float64(v)/255 - mean[c]) / std[c])
		}
	}
	return &lut
}
