// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand"
	"testing"
)

// lbSources builds one picture of noise as each kind of image the
// letterbox reads: packed RGB and RGBA, which it reads from memory, and
// two kinds it reads through the image.Image interface.
func lbSources(w, h int, seed int64) map[string]image.Image {
	rng := rand.New(rand.NewSource(seed))
	rgb := make([]byte, w*h*3)
	rng.Read(rgb)

	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	// A view into a larger picture: its Rect does not start at the origin
	// and its rows are longer than its width.
	big := image.NewRGBA(image.Rect(0, 0, w+7, h+5))
	rng.Read(big.Pix)
	sub := big.SubImage(image.Rect(3, 2, 3+w, 2+h)).(*image.RGBA)
	// Not premultiplied, so its colours change on the way through RGBA().
	nrgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	rng.Read(nrgba.Pix)
	gray := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			// Alpha below a colour is not a valid RGBA pixel, and the old
			// code read it anyway.
			rgba.SetRGBA(x, y, color.RGBA{R: rgb[i], G: rgb[i+1], B: rgb[i+2], A: uint8(rng.Intn(256))})
			gray.SetGray(x, y, color.Gray{Y: rgb[i]})
		}
	}
	return map[string]image.Image{
		"rgb":      rgbImage{pix: rgb, w: w, h: h},
		"rgba":     rgba,
		"rgba-sub": sub,
		"nrgba":    nrgba,
		"gray":     gray,
	}
}

// lbCheck holds letterboxTensorInto to the code it replaced, bit for bit.
func lbCheck(t *testing.T, img image.Image, tw, th int, pad uint8, mode ResizeMode) {
	t.Helper()
	want := letterboxTensorRef(img, tw, th, pad, mode)
	if len(want) != 3*tw*th {
		t.Fatalf("reference gave %d values, want %d", len(want), 3*tw*th)
	}
	// Start from values no picture holds, with room to spare, to show
	// that every value is written and nothing beyond the tensor is.
	const spare = 16
	got := make([]float32, len(want)+spare)
	nan := float32(math.NaN())
	for i := range got {
		got[i] = nan
	}
	letterboxTensorInto(got, img, tw, th, pad, mode)
	for i, w := range want {
		if math.Float32bits(got[i]) != math.Float32bits(w) {
			plane, o := i/(tw*th), i%(tw*th)
			t.Fatalf("plane %d, x %d, y %d: got %v (%08x), want %v (%08x)",
				plane, o%tw, o/tw, got[i], math.Float32bits(got[i]), w, math.Float32bits(w))
		}
	}
	for i := len(want); i < len(got); i++ {
		if !math.IsNaN(float64(got[i])) {
			t.Fatalf("value %d, past the tensor, was written", i)
		}
	}
	if pub := LetterboxTensorRect(img, tw, th, pad, mode); len(pub) != len(want) {
		t.Fatalf("LetterboxTensorRect gave %d values, want %d", len(pub), len(want))
	} else {
		for i, w := range want {
			if math.Float32bits(pub[i]) != math.Float32bits(w) {
				t.Fatalf("LetterboxTensorRect value %d: got %v, want %v", i, pub[i], w)
			}
		}
	}
}

var lbModes = map[string]ResizeMode{"bilinear": ResizeBilinear, "nearest": ResizeNearest}

// The sizes a 1280×736 model is fed, at full size, for the packed RGB a
// detector is handed.
func TestLetterboxTensorInto_ModelSizes(t *testing.T) {
	for _, s := range [][2]int{
		{1280, 720},  // unscaled, bars above and below
		{1280, 736},  // unscaled, no bars
		{720, 736},   // unscaled, bars left and right
		{960, 540},   // enlarged by 4/3
		{1024, 576},  // enlarged by 5/4
		{1920, 1080}, // reduced by 2/3
		{960, 720},   // 4:3
		{540, 960},   // 9:16
		{1279, 719},  // odd sides
		{1, 1},
	} {
		for name, mode := range lbModes {
			t.Run(fmt.Sprintf("%dx%d/%s", s[0], s[1], name), func(t *testing.T) {
				t.Parallel()
				lbCheck(t, lbSources(s[0], s[1], int64(s[0]*7919+s[1]))["rgb"], 1280, 736, 114, mode)
			})
		}
	}
}

// Every kind of source, both samplers and both pads, at sizes small
// enough to try many: unscaled, enlarged, reduced, by ratios that divide
// evenly and ones that do not, onto wide, tall and square targets.
func TestLetterboxTensorInto_AllSources(t *testing.T) {
	type size struct{ w, h, tw, th int }
	sizes := []size{
		{160, 90, 160, 92}, {160, 92, 160, 92}, {90, 92, 160, 92}, // unscaled
		{120, 68, 160, 92}, {128, 72, 160, 92}, {240, 135, 160, 92}, {320, 180, 160, 92},
		{120, 90, 160, 92}, {68, 120, 160, 92}, {159, 89, 160, 92},
		{1, 1, 160, 92}, {1, 50, 160, 92}, {50, 1, 160, 92}, {2, 2, 3, 3},
		{64, 64, 64, 64}, {100, 37, 64, 64}, {37, 100, 64, 64}, {300, 300, 7, 5},
		{33, 17, 1, 1}, {5, 400, 2, 9}, {400, 5, 9, 2}, {3, 1, 1, 1}, {1000, 3, 10, 1},
	}
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 24; i++ {
		sizes = append(sizes, size{1 + rng.Intn(200), 1 + rng.Intn(200), 1 + rng.Intn(200), 1 + rng.Intn(200)})
	}
	for _, s := range sizes {
		srcs := lbSources(s.w, s.h, int64(s.w*31+s.h))
		for kind, img := range srcs {
			for name, mode := range lbModes {
				for _, pad := range []uint8{0, 114} {
					t.Run(fmt.Sprintf("%dx%d-to-%dx%d/%s/%s/pad%d", s.w, s.h, s.tw, s.th, kind, name, pad), func(t *testing.T) {
						lbCheck(t, img, s.tw, s.th, pad, mode)
					})
				}
			}
		}
	}
}

// A fitted picture wider than the column table kept on the stack.
func TestLetterboxTensorInto_WiderThanStackTable(t *testing.T) {
	const tw, th = lbStackCols + 513, 40
	for kind, img := range lbSources(700, 9, 5) {
		if kind != "rgb" && kind != "rgba-sub" {
			continue
		}
		for name, mode := range lbModes {
			t.Run(kind+"/"+name, func(t *testing.T) {
				lbCheck(t, img, tw, th, 114, mode)
			})
		}
	}
}

// A picture with no pixels gives a tensor of pad, and a target with no
// pixels an empty tensor.
func TestLetterboxTensorInto_Empty(t *testing.T) {
	for _, img := range []image.Image{
		image.NewRGBA(image.Rect(0, 0, 0, 0)), image.NewRGBA(image.Rect(0, 0, 5, 0)),
		rgbImage{}, image.NewGray(image.Rect(0, 0, 0, 3)),
	} {
		for _, mode := range lbModes {
			lbCheck(t, img, 8, 6, 114, mode)
			lbCheck(t, img, 8, 6, 0, mode)
		}
	}
	for _, s := range [][2]int{{0, 0}, {0, 8}, {8, 0}, {-1, 8}, {8, -1}} {
		got := LetterboxTensorRect(image.NewRGBA(image.Rect(0, 0, 4, 4)), s[0], s[1], 114, ResizeBilinear)
		if got == nil || len(got) != 0 {
			t.Errorf("target %d×%d: got %d values (nil %v), want an empty tensor", s[0], s[1], len(got), got == nil)
		}
	}
}

// The tensor is reused from one picture to the next, so a call must leave
// nothing of the picture before it.
func TestLetterboxTensorInto_ReusedTensor(t *testing.T) {
	const tw, th = 160, 92
	dst := make([]float32, 3*tw*th)
	for i, s := range [][2]int{{160, 90}, {40, 90}, {160, 20}, {300, 300}, {0, 0}, {160, 92}} {
		img := lbSources(s[0], s[1], int64(i))["rgb"]
		mode := ResizeBilinear
		if i%2 == 1 {
			mode = ResizeNearest
		}
		letterboxTensorInto(dst, img, tw, th, 114, mode)
		want := letterboxTensorRef(img, tw, th, 114, mode)
		for j := range want {
			if math.Float32bits(dst[j]) != math.Float32bits(want[j]) {
				t.Fatalf("picture %d (%d×%d): value %d is %v, want %v", i, s[0], s[1], j, dst[j], want[j])
			}
		}
	}
}

// The steady-state path a detector uses must not allocate.
//
// Built with -asan the count is four. Fitting the picture calls
// math.Round twice, and Round converts its argument through
// unsafe.Pointer. The sanitizer treats that conversion as escaping, so
// each call puts two values on the heap (golang.org/issue/70079). The
// ordinary build allocates nothing. Four is the bound a per-pixel
// allocation would exceed.
func TestLetterboxTensorInto_NoAllocs(t *testing.T) {
	const tw, th = 320, 184
	dst := make([]float32, 3*tw*th)
	limit := 0.0
	if asanOn {
		limit = 4
	}
	for _, s := range [][2]int{{320, 180}, {240, 135}, {480, 270}} {
		for kind, img := range lbSources(s[0], s[1], 1) {
			if kind != "rgb" && kind != "rgba" {
				continue
			}
			for name, mode := range lbModes {
				n := testing.AllocsPerRun(5, func() { letterboxTensorInto(dst, img, tw, th, 114, mode) })
				if n > limit {
					t.Errorf("%d×%d %s %s: %v allocations a call, want at most %v", s[0], s[1], kind, name, n, limit)
				}
			}
		}
	}
}

// lbMix rounds with int(v+0.5) where the code it replaces used
// math.Round and a clamp. Over the values a weighted sum of channels can
// take, [0, 65535.5), the byte kept is the same: at every boundary
// between two bytes and the floats on either side of it, at the powers of
// two where v+0.5 is itself rounded, and at random values.
func TestLetterboxRoundingShortcut(t *testing.T) {
	ref := func(v float64) uint8 {
		r := int(math.Round(v))
		if r < 0 {
			r = 0
		} else if r > 0xffff {
			r = 0xffff
		}
		return uint8(r >> 8)
	}
	fast := func(v float64) uint8 { return uint8(int(v+0.5) >> 8) }
	const top = 65535.5
	check := func(v float64) {
		if v < 0 || v >= top {
			return
		}
		if got, want := fast(v), ref(v); got != want {
			t.Fatalf("v = %v (%#x): byte %d, want %d", v, math.Float64bits(v), got, want)
		}
	}
	around := func(v float64) {
		lo, hi := v, v
		check(v)
		for i := 0; i < 4; i++ {
			lo, hi = math.Nextafter(lo, math.Inf(-1)), math.Nextafter(hi, math.Inf(1))
			check(lo)
			check(hi)
		}
	}
	around(0)
	around(0.5)
	around(math.SmallestNonzeroFloat64)
	around(math.Nextafter(top, 0))
	for k := 0; k <= 0xffff; k++ {
		around(float64(k))
		around(float64(k) + 0.5)
	}
	for e := -60; e <= 16; e++ {
		around(math.Ldexp(1, e))
		around(math.Ldexp(1, e) - 0.5)
	}
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 2_000_000; i++ {
		check(rng.Float64() * top)
		// Near a half, where the two could part.
		check(float64(rng.Intn(0x10000)) + 0.5 + (rng.Float64()-0.5)*1e-9)
	}
}
