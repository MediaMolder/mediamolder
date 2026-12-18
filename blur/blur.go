// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

// Package blur measures how blurred a region of a picture is, on a scale that does not depend on
// the region's size, its brightness or its contrast.
//
// The measure is the re-blur comparison of Crété-Roffet et al. (2007) in energy form. The region
// is averaged down to a grid 64 cells on its shorter side, and the energy of the differences
// between neighbouring cells is compared with the energy of the differences between cells nine
// apart. A crisp edge puts all of its step into one neighbour difference, a blurred one spreads it
// over several, so the ratio of the two energies rises from near 0 to 1 as the region blurs. The
// energy that noise adds to both is estimated and subtracted first. A blurred region has little
// fine energy of its own, so under heavy noise, and most of all when it is small, its result
// rests on that estimate. Every measure therefore carries the range it can lie in, [Measure.Low]
// to [Measure.High], and two regions are best compared by their ranges.
//
// The arithmetic up to the final ratios is integer, and the floating-point steps are written so
// that they cannot be fused, so a result is the same to the bit on every architecture.
package blur

import (
	"errors"
	"image"
	"math"
	"slices"
	"sync"
)

// MinSide is the shorter side, in pixels, of the smallest region that is measured. A smaller
// region would have to be enlarged to fill the grid, and enlarging is itself a blur.
const MinSide = 64

const (
	// unit is the scale of the luma the measure works in: 256 units to one 8-bit code value.
	unit = 256
	// lag is the distance, in grid cells, of the coarse differences. It is the width of the
	// re-blur in the Crété-Roffet measure: the difference of two 9-cell means one cell apart is
	// the difference of two cells nine apart, divided by 9.
	lag = 9
	// blockSide is the side, in grid cells, of the blocks the noise estimate is taken over.
	blockSide = 8
	// minDetail is the least root-mean-square coarse difference, in 8-bit code values, that
	// counts as detail. Below it a direction has nothing to be sharp or blurred.
	minDetail = 3
	// quartileBias is what the lower quartile of the blocks' Laplacian energy comes to, as a
	// fraction of the mean, when the blocks hold nothing but noise. It is measured, not derived:
	// 0.76 to 0.79 over sixty noise pictures at each of eight region sizes. TestNoiseEstimate
	// holds it.
	quartileBias = 0.78
	// noiseDoubt is how far off the noise estimate is taken to be, either way, as a part of the
	// noise energy. The estimate itself is within 0.15 over sixty noise pictures at each of eight
	// sizes; the rest is for the noise that happens to fall in one region's differences.
	// TestRangeHoldsTheTruth holds it.
	noiseDoubt = 0.2
	// clipLow and clipHigh bound, in 8-bit code values, the mean luma of a block that may be used
	// for the noise estimate. A block outside them is crushed or blown out, and has lost its noise.
	clipLow, clipHigh = 2, 253
)

var (
	// ErrTooSmall reports a region whose shorter side, once clipped to the picture, is under
	// [MinSide] pixels.
	ErrTooSmall = errors.New("blur: region is under 64 pixels on its shorter side")
	// ErrNoDetail reports a region with nothing in it to be sharp or blurred: a flat area, or one
	// whose only variation is noise.
	ErrNoDetail = errors.New("blur: region has no detail to measure")
)

// Measure is the blur of one region.
type Measure struct {
	// Blurriness runs from 0, crisp, to 1, blurred until neighbouring cells of the grid no longer
	// differ. It is the larger of the values along rows and along columns, so motion blur in one
	// direction counts in full.
	Blurriness float64
	// Low and High bound the Blurriness the region would have without its noise. Noise adds to
	// what is measured, the estimate of it that is taken out can be off by a fifth either way,
	// and these are what Blurriness comes to at the two ends. On a clean or a sharp region they
	// lie close to it. On a blurred region with as much noise as detail they lie far apart, and
	// then only the range is to be trusted: one region is the sharper of two when its High is
	// under the other's Low.
	Low, High float64
	// Noise is the estimated noise of the region's luma, as a standard deviation in 8-bit code
	// values. Its energy has been taken out of Blurriness.
	Noise float64
}

// Sharpness is 1 - Blurriness: 1 is crisp, 0 is blurred.
func (m Measure) Sharpness() float64 {
	return 1 - m.Blurriness
}

// Region measures the part of img inside r. r is clipped to the picture. The error is
// [ErrTooSmall] or [ErrNoDetail] when the region has no measure; neither is a fault in the call.
//
// The picture is read at 8 bits a channel. An [*image.RGBA] is read straight from its pixel
// buffer, which is much the fastest; alpha is ignored. One whose buffer does not hold every
// pixel of its rectangle is an error.
func Region(img image.Image, r image.Rectangle) (Measure, error) {
	if img == nil {
		return Measure{}, errors.New("blur: nil image")
	}
	p := pixels{img: img}
	if m, ok := img.(*image.RGBA); ok {
		if m == nil {
			return Measure{}, errors.New("blur: nil image")
		}
		if !rgbaHeld(m) {
			return Measure{}, errors.New("blur: the image's pixel buffer does not hold its rectangle")
		}
		p = pixels{packed: m.Pix, step: 4, stride: m.Stride, origin: m.Rect.Min}
	}
	return measure(&p, r.Intersect(img.Bounds()))
}

// rgbaHeld reports whether m's pixel buffer holds every pixel of its rectangle: h-1 whole
// strides and one row of 4*w bytes. Nothing is multiplied until it is known to fit, since a
// stride or a rectangle can be any int.
func rgbaHeld(m *image.RGBA) bool {
	if m.Rect.Empty() {
		return true
	}
	w, h, n := m.Rect.Dx(), m.Rect.Dy(), len(m.Pix)
	if w <= 0 || h <= 0 || w > n/4 || m.Stride < 4*w {
		return false
	}
	return (n-4*w)/m.Stride >= h-1
}

// RegionRGB is [Region] for a picture held as packed 8-bit RGB: width*height*3 bytes, rows top to
// bottom with no padding. A buffer of any other length is an error.
func RegionRGB(rgb []byte, width, height int, r image.Rectangle) (Measure, error) {
	if width <= 0 || height <= 0 || width > len(rgb)/3/height || len(rgb) != width*height*3 {
		return Measure{}, errors.New("blur: rgb must hold exactly width*height*3 bytes")
	}
	p := pixels{packed: rgb, step: 3, stride: width * 3}
	return measure(&p, r.Intersect(image.Rect(0, 0, width, height)))
}

// scratch is the working memory of one measurement.
type scratch struct {
	luma   []int32 // one source row
	row    []int64 // one source row, averaged onto the grid's columns
	acc    []int64 // one grid row being summed
	cols   []span
	grid   []int32
	blocks []float64
	// What the averaging does to noise, per grid column and per grid row; see axis.noiseGains.
	varX, sharedX, secondX []int64
	varY, sharedY, secondY []int64
}

var scratchPool = sync.Pool{New: func() any { return new(scratch) }}

func measure(p *pixels, r image.Rectangle) (Measure, error) {
	short := min(r.Dx(), r.Dy())
	if short < MinSide {
		return Measure{}, ErrTooSmall
	}
	ax, ay := newAxis(r.Dx(), short), newAxis(r.Dy(), short)
	s := scratchPool.Get().(*scratch)
	defer scratchPool.Put(s)
	g := s.resample(p, r, ax, ay)
	w, h := ax.cells, ay.cells

	// Noise. What a unit of noise variance in the source comes to in each sum depends only on
	// the averaging, which is known exactly.
	s.varX, s.sharedX, s.secondX = grow(s.varX, w), grow(s.sharedX, w), grow(s.secondX, w)
	s.varY, s.sharedY, s.secondY = grow(s.varY, h), grow(s.sharedY, h), grow(s.secondY, h)
	ax.noiseGains(s.varX, s.sharedX, s.secondX)
	ay.noiseGains(s.varY, s.sharedY, s.secondY)
	g0x, g1x := ax.meanGains(s.varX, s.sharedX)
	g0y, g1y := ay.meanGains(s.varY, s.sharedY)
	span2 := float64(short) * float64(short)
	variance := float64(s.blockQuartile(g, w, h)*span2) * float64(span2/quartileBias)
	cell := float64(g0x * g0y)
	coarseNoise := float64(2 * cell * variance)
	fineNoiseH := float64(2 * float64((g0x-g1x)*g0y) * variance)
	fineNoiseV := float64(2 * float64((g0y-g1y)*g0x) * variance)

	fineH, coarseH, fineV, coarseV := energies(g, w, h)
	rows, okH := ratio(fineH, coarseH, (w-1)*h, (w-lag)*h, fineNoiseH, coarseNoise)
	cols, okV := ratio(fineV, coarseV, w*(h-1), w*(h-lag), fineNoiseV, coarseNoise)
	switch {
	case okH && okV:
		// The region is as blurred as its blurrier direction, whichever that turns out to be.
		rows = [3]float64{max(rows[0], cols[0]), max(rows[1], cols[1]), max(rows[2], cols[2])}
	case okV:
		rows = cols
	case !okH:
		return Measure{}, ErrNoDetail
	}
	return Measure{Blurriness: rows[0], Low: rows[1], High: rows[2], Noise: math.Sqrt(variance) / unit}, nil
}

// ratio is the blurriness along one direction, and the least and the most it can be: the coarse
// energy over 81 times the fine energy, each a mean with its noise taken out. Nine neighbour
// differences add up to one coarse difference, so the coarse energy is at most 81 times the fine,
// and equal to it when the nine are alike. It reports false when the direction has no detail.
//
// The least and the most are the ratio with the noise taken out made smaller and larger by
// [noiseDoubt]. Both energies are corrected with the one estimate, so they move together, and the
// ratio between those ends has no turning point.
func ratio(fine, coarse uint64, fineCount, coarseCount int, fineNoise, coarseNoise float64) ([3]float64, bool) {
	c := float64(coarse)/float64(coarseCount) - coarseNoise
	f := float64(fine)/float64(fineCount) - fineNoise
	if c < minDetail*minDetail*unit*unit || c < float64(0.5*coarseNoise) {
		return [3]float64{}, false
	}
	dc, df := float64(noiseDoubt*coarseNoise), float64(noiseDoubt*fineNoise)
	b, x, y := share(c, f), share(c+dc, f+df), share(c-dc, f-df)
	return [3]float64{b, min(b, x, y), max(b, x, y)}, true
}

// share is the coarse energy c as a part of 81 times the fine energy f, and 1 when taking the
// noise out has left less fine energy than that.
func share(c, f float64) float64 {
	f81 := float64(lag * lag * f)
	if f81 <= c {
		return 1
	}
	return c / f81
}

// energies sums the squared differences between neighbouring cells, and between cells [lag]
// apart, along rows and along columns.
func energies(g []int32, w, h int) (fineH, coarseH, fineV, coarseV uint64) {
	const back, ahead = lag/2 + 1, lag / 2
	for y := range h {
		row := g[y*w : y*w+w]
		for x := 1; x < w; x++ {
			d := int64(row[x] - row[x-1])
			fineH += uint64(d * d)
		}
		for x := back; x < w-ahead; x++ {
			d := int64(row[x+ahead] - row[x-back])
			coarseH += uint64(d * d)
		}
	}
	for y := 1; y < h; y++ {
		row, above := g[y*w:y*w+w], g[(y-1)*w:(y-1)*w+w]
		for x, v := range row {
			d := int64(v - above[x])
			fineV += uint64(d * d)
		}
	}
	for y := back; y < h-ahead; y++ {
		far, near := g[(y+ahead)*w:(y+ahead)*w+w], g[(y-back)*w:(y-back)*w+w]
		for x, v := range far {
			d := int64(v - near[x])
			coarseV += uint64(d * d)
		}
	}
	return fineH, coarseH, fineV, coarseV
}

// blockQuartile estimates the variance of the source noise, in [unit]s squared, short of the
// factors the caller applies. For each 8×8 block of the grid it sums the squared Laplacian
// (Immerkær, 1996), which cancels flat areas and ramps and leaves the noise, and divides by what
// noise of unit variance would sum to in that block. It returns the lower quartile over the
// blocks, which is taken from those with the least picture detail in them. Blocks that are
// crushed or blown out are left out; it is 0 when no block is left.
func (s *scratch) blockQuartile(g []int32, w, h int) float64 {
	s.blocks = s.blocks[:0]
	for by := 1; by+blockSide <= h-1; by += blockSide {
		var gainY int64
		for _, v := range s.secondY[by : by+blockSide] {
			gainY += v
		}
		for bx := 1; bx+blockSide <= w-1; bx += blockSide {
			var energy, sum, gainX int64
			for y := by; y < by+blockSide; y++ {
				up, mid, down := g[(y-1)*w:], g[y*w:], g[(y+1)*w:]
				for x := bx; x < bx+blockSide; x++ {
					l := int64(up[x-1]) - 2*int64(up[x]) + int64(up[x+1]) -
						2*int64(mid[x-1]) + 4*int64(mid[x]) - 2*int64(mid[x+1]) +
						int64(down[x-1]) - 2*int64(down[x]) + int64(down[x+1])
					energy += l * l
					sum += int64(mid[x])
				}
			}
			if sum < clipLow*unit*blockSide*blockSide || sum > clipHigh*unit*blockSide*blockSide {
				continue
			}
			for _, v := range s.secondX[bx : bx+blockSide] {
				gainX += v
			}
			s.blocks = append(s.blocks, float64(energy)/float64(float64(gainX)*float64(gainY)))
		}
	}
	if len(s.blocks) == 0 {
		return 0
	}
	slices.Sort(s.blocks)
	return s.blocks[len(s.blocks)/4]
}
