// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package blur

import "image"

// sub is the number of parts a source pixel is divided into along one side. The grid's cells are
// laid out in these parts, which makes every averaging weight a whole number.
const sub = MinSide

// axis lays the grid's cells along one side of a region. Each cell spans span parts, which is
// the region's shorter side in pixels: the shorter side gets exactly [MinSide] cells, and the
// longer one as many whole cells as fit, centred.
type axis struct {
	cells int
	span  int
	first int // where cell 0 starts, in parts from the region's edge
}

func newAxis(pixels, short int) axis {
	cells := pixels * sub / short
	return axis{cells: cells, span: short, first: (pixels*sub - cells*short) / 2}
}

// cell returns the source pixels cell i covers, from lo to hi inclusive, and how many parts of
// the first and of the last are inside it. A cell inside one pixel has lo == hi and only head
// counts.
func (a axis) cell(i int) (lo, hi, head, tail int) {
	start := a.first + i*a.span
	end := start + a.span
	lo, hi = start/sub, (end-1)/sub
	if lo == hi {
		return lo, hi, a.span, 0
	}
	return lo, hi, (lo+1)*sub - start, end - hi*sub
}

// noiseGains fills in what averaging does to noise along this axis, for source noise of unit
// variance that is independent from pixel to pixel. Everything is in units of 1/span²:
// variance[i] is the variance of cell i, shared[i] the covariance of cells i and i+1, which
// have the pixel their boundary falls in in common, and second[i] the variance of the second
// difference centred on cell i, 0 for the first and last cells.
func (a axis) noiseGains(variance, shared, second []int64) {
	for i := range a.cells {
		lo, hi, head, tail := a.cell(i)
		variance[i] = int64(head*head+tail*tail) + int64(max(hi-lo-1, 0))*sub*sub
		shared[i] = 0
		if i+1 < a.cells {
			last := tail
			if lo == hi {
				last = head
			}
			if nextLo, _, nextHead, _ := a.cell(i + 1); nextLo == hi {
				shared[i] = int64(last * nextHead)
			}
		}
	}
	second[0], second[a.cells-1] = 0, 0
	for i := 1; i < a.cells-1; i++ {
		second[i] = variance[i-1] + 4*variance[i] + variance[i+1] - 4*shared[i-1] - 4*shared[i]
	}
}

// meanGains returns the variance of a cell and the covariance of two neighbours, averaged
// along the axis, as multiples of the source noise variance.
func (a axis) meanGains(variance, shared []int64) (g0, g1 float64) {
	var s0, s1 int64
	for i, v := range variance {
		s0 += v
		s1 += shared[i]
	}
	whole := float64(a.span) * float64(a.span)
	return float64(s0) / float64(float64(a.cells)*whole), float64(s1) / float64(float64(a.cells-1)*whole)
}

// span is the source pixels one cell covers along an axis; see axis.cell.
type span struct {
	lo, hi     int32
	head, tail int32
}

// resample averages the region r of p onto the grid and returns it, ax.cells wide and ay.cells
// high, in [unit]s. Each cell is the mean of the source area it covers, pixels on its edge
// counted by the part of them inside it.
func (s *scratch) resample(p *pixels, r image.Rectangle, ax, ay axis) []int32 {
	w, h := ax.cells, ay.cells
	s.luma = grow(s.luma, r.Dx())
	s.row = grow(s.row, w)
	s.acc = grow(s.acc, w)
	s.grid = grow(s.grid, w*h)
	s.cols = grow(s.cols, w)
	for i := range s.cols {
		lo, hi, head, tail := ax.cell(i)
		s.cols[i] = span{int32(lo), int32(hi), int32(head), int32(tail)}
	}
	whole := int64(ax.span) * int64(ay.span)
	have := -1 // the source row s.row holds
	for cy := range h {
		lo, hi, head, tail := ay.cell(cy)
		clear(s.acc)
		for y := lo; y <= hi; y++ {
			if y != have {
				p.row(s.luma, r.Min.X, r.Min.Y+y)
				average(s.row, s.luma, s.cols)
				have = y
			}
			weight := int64(sub)
			switch y {
			case lo:
				weight = int64(head)
			case hi:
				weight = int64(tail)
			}
			for x, v := range s.row {
				s.acc[x] += weight * v
			}
		}
		out := s.grid[cy*w : cy*w+w]
		for x, v := range s.acc {
			out[x] = int32((v + whole/2) / whole)
		}
	}
	return s.grid
}

// average sums one source row into the grid's columns, each pixel weighted by its parts.
func average(dst []int64, src []int32, cols []span) {
	for i, c := range cols {
		sum := int64(c.head) * int64(src[c.lo])
		if c.hi > c.lo {
			var mid int32 // at most 2^16 a pixel, so 2^15 pixels fit
			for _, v := range src[c.lo+1 : c.hi] {
				mid += v
			}
			sum += sub*int64(mid) + int64(c.tail)*int64(src[c.hi])
		}
		dst[i] = sum
	}
}

func grow[T int32 | int64 | float64 | span](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}

// pixels reads a picture's luma a row at a time.
type pixels struct {
	packed       []byte // 8-bit R, G, B first in every pixel; nil for img
	step, stride int    // bytes to the next pixel and to the next row of packed
	origin       image.Point
	img          image.Image
}

// row fills dst with the luma of the pixels from (x, y) rightwards, in [unit]s: full-range
// BT.601, 77 R + 150 G + 29 B, which is 256 times the 8-bit luma with nothing rounded away.
func (p *pixels) row(dst []int32, x, y int) {
	if p.packed != nil {
		src := p.packed[(y-p.origin.Y)*p.stride+(x-p.origin.X)*p.step:]
		for i := range dst {
			q := src[i*p.step : i*p.step+3 : i*p.step+3]
			dst[i] = 77*int32(q[0]) + 150*int32(q[1]) + 29*int32(q[2])
		}
		return
	}
	// The concrete At methods return a value, where At through the interface allocates one.
	switch m := p.img.(type) {
	case *image.NRGBA:
		for i := range dst {
			dst[i] = luma(m.NRGBAAt(x+i, y).RGBA())
		}
	case *image.YCbCr:
		for i := range dst {
			dst[i] = luma(m.YCbCrAt(x+i, y).RGBA())
		}
	case *image.Gray:
		for i := range dst {
			dst[i] = unit * int32(m.GrayAt(x+i, y).Y)
		}
	default:
		for i := range dst {
			dst[i] = luma(m.At(x+i, y).RGBA())
		}
	}
}

func luma(r, g, b, _ uint32) int32 {
	return 77*int32(r>>8) + 150*int32(g>>8) + 29*int32(b>>8)
}
