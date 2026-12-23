// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import (
	"math"
	"testing"
)

func TestInputSize(t *testing.T) {
	for _, c := range []struct{ w, h, longEdge, inW, inH, picW, picH int }{
		{1920, 1080, 960, 960, 544, 960, 540},
		{1080, 1920, 960, 544, 960, 540, 960},
		{960, 540, 960, 960, 544, 960, 540},
		{1920, 1080, 1920, 1920, 1088, 1920, 1080},
		{1920, 1080, 640, 640, 384, 640, 360},
		{640, 480, 960, 960, 736, 960, 720}, // a small picture is enlarged
		{100, 100, 64, 64, 64, 64, 64},
		{3, 1000, 64, 32, 64, 1, 64}, // a sliver keeps one pixel of width
		{1000, 7, 32, 32, 32, 32, 1}, // and one of height
		{1 << 24, 1 << 24, 4096, 4096, 4096, 4096, 4096},
	} {
		inW, inH, picW, picH := inputSize(c.w, c.h, c.longEdge)
		if inW != c.inW || inH != c.inH || picW != c.picW || picH != c.picH {
			t.Errorf("%d×%d at %d: input %d×%d holding %d×%d, want %d×%d holding %d×%d",
				c.w, c.h, c.longEdge, inW, inH, picW, picH, c.inW, c.inH, c.picW, c.picH)
		}
	}
}

// noise returns a picture of noise with bpp samples to a pixel and spare bytes on each row.
func noise(w, h, bpp int, seed uint32) pixels {
	stride := w*bpp + 5
	p := pixels{pix: make([]byte, h*stride), stride: stride, bpp: bpp, width: w, height: h}
	s := seed*2654435761 + 1
	for i := range p.pix {
		s = s*1664525 + 1013904223
		p.pix[i] = uint8(s >> 24)
	}
	return p
}

func (p pixels) at(x, y, c int) int { return int(p.pix[y*p.stride+x*p.bpp+c]) }

// plain is a table that gives each plane its sample unchanged, so tests read samples back.
func plain() *[3][256]float32 {
	return planeTable([3]float64{}, [3]float64{1.0 / 255, 1.0 / 255, 1.0 / 255})
}

func fillFor(p pixels, longEdge int, order [3]int) (dst []float32, inW, inH int) {
	var s scaler
	inW, inH = s.set(p.width, p.height, longEdge)
	dst = make([]float32, 3*inW*inH)
	for i := range dst {
		dst[i] = float32(math.NaN()) // every value must be written
	}
	s.fill(dst, p, plain(), order)
	return dst, inW, inH
}

// At the picture's own size every input sample is the picture's, and the input beyond the
// picture repeats its last row and column.
func TestFillAtFullSize(t *testing.T) {
	p := noise(70, 40, 3, 1)
	dst, inW, inH := fillFor(p, 70, [3]int{0, 1, 2})
	if inW != 96 || inH != 64 {
		t.Fatalf("input %d×%d, want 96×64", inW, inH)
	}
	for c := 0; c < 3; c++ {
		for y := 0; y < inH; y++ {
			for x := 0; x < inW; x++ {
				want := p.at(min(x, 69), min(y, 39), c)
				if got := dst[c*inW*inH+y*inW+x]; got != float32(want) {
					t.Fatalf("plane %d (%d,%d): %g, want %d", c, x, y, got, want)
				}
			}
		}
	}
}

// At half size every input sample is the mean of a 2 by 2 block, rounded half up.
func TestFillAtHalfSize(t *testing.T) {
	p := noise(128, 64, 3, 2)
	dst, inW, inH := fillFor(p, 64, [3]int{0, 1, 2})
	if inW != 64 || inH != 32 {
		t.Fatalf("input %d×%d, want 64×32", inW, inH)
	}
	for c := 0; c < 3; c++ {
		for y := 0; y < inH; y++ {
			for x := 0; x < inW; x++ {
				sum := p.at(2*x, 2*y, c) + p.at(2*x+1, 2*y, c) + p.at(2*x, 2*y+1, c) + p.at(2*x+1, 2*y+1, c)
				if got, want := dst[c*inW*inH+y*inW+x], float32((sum+2)/4); got != want {
					t.Fatalf("plane %d (%d,%d): %g, want %g", c, x, y, got, want)
				}
			}
		}
	}
}

// Enlarged, a sample stays between its neighbours, and a flat picture stays flat.
func TestFillEnlarged(t *testing.T) {
	flat := noise(20, 12, 3, 3)
	for i := range flat.pix {
		flat.pix[i] = 137
	}
	dst, _, _ := fillFor(flat, 96, [3]int{0, 1, 2})
	for i, v := range dst {
		if v != 137 {
			t.Fatalf("flat picture: value %d is %g, want 137", i, v)
		}
	}
	// A ramp along x: enlarged three times, it still rises and ends at its ends.
	ramp := pixels{pix: make([]byte, 32*3), stride: 32 * 3, bpp: 3, width: 32, height: 1}
	for x := 0; x < 32; x++ {
		ramp.pix[x*3] = uint8(x * 8)
	}
	dst, inW, _ := fillFor(ramp, 96, [3]int{0, 1, 2})
	if dst[0] != 0 || dst[95] != 248 {
		t.Errorf("ramp ends at %g and %g, want 0 and 248", dst[0], dst[95])
	}
	for x := 1; x < inW; x++ {
		if dst[x] < dst[x-1] {
			t.Fatalf("ramp falls at %d: %g after %g", x, dst[x], dst[x-1])
		}
	}
}

// Four samples to a pixel read as three, and the plane order is the caller's.
func TestFillChannels(t *testing.T) {
	rgba := noise(50, 30, 4, 4)
	rgb := pixels{pix: make([]byte, 50*30*3), stride: 150, bpp: 3, width: 50, height: 30}
	for y := 0; y < 30; y++ {
		for x := 0; x < 50; x++ {
			for c := 0; c < 3; c++ {
				rgb.pix[y*150+x*3+c] = uint8(rgba.at(x, y, c))
			}
		}
	}
	a, inW, inH := fillFor(rgba, 96, [3]int{0, 1, 2})
	b, _, _ := fillFor(rgb, 96, [3]int{0, 1, 2})
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("value %d: %g from RGBA, %g from RGB", i, a[i], b[i])
		}
	}
	bgr, _, _ := fillFor(rgb, 96, [3]int{2, 1, 0})
	plane := inW * inH
	for i := 0; i < plane; i++ {
		if bgr[i] != a[2*plane+i] || bgr[plane+i] != a[plane+i] || bgr[2*plane+i] != a[i] {
			t.Fatalf("value %d: blue-first planes are not the red-first ones reversed", i)
		}
	}
}

func TestPlaneTable(t *testing.T) {
	lut := planeTable([3]float64{0.485, 0.456, 0.406}, [3]float64{0.229, 0.224, 0.225})
	for c, want := range [3][2]float64{{-0.485 / 0.229, (1 - 0.485) / 0.229}, {-0.456 / 0.224, (1 - 0.456) / 0.224}, {-0.406 / 0.225, (1 - 0.406) / 0.225}} {
		if lut[c][0] != float32(want[0]) || lut[c][255] != float32(want[1]) {
			t.Errorf("plane %d: %g to %g, want %g to %g", c, lut[c][0], lut[c][255], want[0], want[1])
		}
	}
}

// A scaler set for one size and then another gives what a new one gives.
func TestScalerIsReset(t *testing.T) {
	var s scaler
	big, small := noise(200, 120, 3, 5), noise(90, 160, 3, 6)
	for _, p := range []pixels{big, small, big} {
		inW, inH := s.set(p.width, p.height, 96)
		got := make([]float32, 3*inW*inH)
		s.fill(got, p, plain(), [3]int{0, 1, 2})
		want, _, _ := fillFor(p, 96, [3]int{0, 1, 2})
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%d×%d: value %d is %g, want %g", p.width, p.height, i, got[i], want[i])
			}
		}
	}
}
