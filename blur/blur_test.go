// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package blur

import (
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"math"
	"math/rand"
	"sync"
	"testing"
)

var scenes = []struct {
	name  string
	scene func() *plane
}{{"leaves", leaves}, {"features", features}}

func mustMeasure(t *testing.T, s shot) Measure {
	t.Helper()
	m, err := s.measure()
	if err != nil {
		t.Fatalf("%+v: %v", s, err)
	}
	if math.IsNaN(m.Blurriness) || m.Blurriness < 0 || m.Blurriness > 1 || math.IsNaN(m.Noise) || m.Noise < 0 {
		t.Fatalf("%+v: measure %+v is out of range", s, m)
	}
	return m
}

// More blur is more blurriness, at every step of the ladder.
func TestBlurLadder(t *testing.T) {
	for _, sc := range scenes {
		prev := -1.0
		for _, sigma := range []float64{0, 1, 2, 4, 8} {
			m := mustMeasure(t, shot{scene: sc.scene, n: 128, sigma: sigma})
			if m.Blurriness < prev+0.01 {
				t.Errorf("%s: blurriness %.3f at sigma %v does not rise from %.3f", sc.name, m.Blurriness, sigma, prev)
			}
			if m.Sharpness() != 1-m.Blurriness {
				t.Errorf("%s: sharpness %v is not 1 - %v", sc.name, m.Sharpness(), m.Blurriness)
			}
			prev = m.Blurriness
		}
	}
}

// The same scene, and the same blur as a fraction of it, measure alike whatever the size in
// pixels, including sizes that do not divide down to the grid evenly.
func TestSizeDoesNotMatter(t *testing.T) {
	for _, sc := range scenes {
		for _, n := range []int{64, 70, 80, 100, 126, 127, 200, 354} {
			sharp := mustMeasure(t, shot{scene: sc.scene, n: n})
			blurred := mustMeasure(t, shot{scene: sc.scene, n: n, sigma: float64(n) / 42})
			if sharp.Blurriness > 0.09 {
				t.Errorf("%s at %d: sharp measures %.3f, want under 0.09", sc.name, n, sharp.Blurriness)
			}
			if blurred.Blurriness < 0.20 || blurred.Blurriness > 0.35 {
				t.Errorf("%s at %d: blurred measures %.3f, want 0.20 to 0.35", sc.name, n, blurred.Blurriness)
			}
		}
	}
}

// Blurriness is relative to the region: a blur of the same width in pixels is less of a larger
// region, and measures less.
func TestBlurIsRelativeToTheRegion(t *testing.T) {
	for _, sc := range scenes {
		prev := 1.0
		for _, n := range []int{64, 126, 200, 354} {
			m := mustMeasure(t, shot{scene: sc.scene, n: n, sigma: 2})
			if m.Blurriness >= prev {
				t.Errorf("%s: a 2 pixel blur measures %.3f at %d, not less than %.3f at the size before", sc.name, m.Blurriness, n, prev)
			}
			prev = m.Blurriness
		}
	}
}

// A dim picture measures as its bright self does, down to a quarter of the light, where the
// 8-bit steps are a fair part of its contrast.
func TestBrightnessDoesNotMatter(t *testing.T) {
	for _, sc := range scenes {
		bright := mustMeasure(t, shot{scene: sc.scene, n: 128})
		for _, gain := range []float64{0.5, 0.25} {
			dim := mustMeasure(t, shot{scene: sc.scene, n: 128, gain: gain})
			if math.Abs(dim.Blurriness-bright.Blurriness) > 0.01 {
				t.Errorf("%s at gain %v: %.3f, want %.3f as at full brightness", sc.name, gain, dim.Blurriness, bright.Blurriness)
			}
		}
		dimSharp := mustMeasure(t, shot{scene: sc.scene, n: 128, gain: 0.25})
		brightBlurred := mustMeasure(t, shot{scene: sc.scene, n: 128, sigma: 2})
		if dimSharp.Blurriness > brightBlurred.Blurriness-0.05 {
			t.Errorf("%s: dim and sharp %.3f is not clearly under bright and blurred %.3f", sc.name, dimSharp.Blurriness, brightBlurred.Blurriness)
		}
	}
}

// Noise does not make a blurred region measure sharp. The plain re-blur measure fails this: the
// noise is all fine detail, so a blurred region with a little noise scores as a sharp one.
func TestNoiseDoesNotMatter(t *testing.T) {
	for _, sc := range scenes {
		for _, n := range []int{64, 126, 354} {
			for _, noise := range []float64{2, 4, 8} {
				sharp := mustMeasure(t, shot{scene: sc.scene, n: n, noise: noise})
				blurred := mustMeasure(t, shot{scene: sc.scene, n: n, sigma: float64(n) / 42, noise: noise})
				if sharp.Blurriness > 0.09 || blurred.Blurriness < 0.20 || blurred.Blurriness > 0.35 {
					t.Errorf("%s at %d, noise %v: sharp %.3f and blurred %.3f, want under 0.09 and 0.20 to 0.35",
						sc.name, n, noise, sharp.Blurriness, blurred.Blurriness)
				}
			}
		}
	}
}

// The noise the measure reports is the noise that was put in.
// Over many draws of noise, a sharp region does not move, and a blurred one moves little while
// the noise is light or the region large. A small blurred region under heavy noise is not
// asserted on: there the noise taken out is several times what is left, and a few percent of
// error in it moves the result a long way. docs/blur-measurement.md gives the figures.
func TestNoiseScatter(t *testing.T) {
	draws := int64(20)
	if testing.Short() {
		draws = 5
	}
	for _, sc := range scenes {
		for _, n := range []int{64, 70, 80, 100, 126, 127, 200, 354} {
			sharp := sc.scene().shrink(n)
			blurred := sharp.gauss(float64(n)/42, float64(n)/42)
			for _, c := range []struct {
				name    string
				picture *plane
				noise   float64
				most    float64
				minSide int
			}{
				{"sharp", sharp, 8, 0.02, 0},
				{"blurred", blurred, 2, 0.04, 0},
				{"blurred", blurred, 4, 0.04, 126},
			} {
				if n < c.minSide {
					continue
				}
				r := image.Rect(0, 0, n, n)
				clean, err := RegionRGB(c.picture.rgb(1, 0, 1), n, n, r)
				if err != nil {
					t.Fatalf("%s, %s at %d: %v", sc.name, c.name, n, err)
				}
				for seed := int64(1); seed <= draws; seed++ {
					m, err := RegionRGB(c.picture.rgb(1, c.noise, seed), n, n, r)
					if err != nil || math.Abs(m.Blurriness-clean.Blurriness) > c.most {
						t.Errorf("%s, %s at %d, noise %v, draw %d: %.3f (%v), want within %v of %.3f",
							sc.name, c.name, n, c.noise, seed, m.Blurriness, err, c.most, clean.Blurriness)
					}
				}
			}
		}
	}
}

func TestNoiseEstimate(t *testing.T) {
	for _, n := range []int{64, 70, 126, 354} {
		clean := mustMeasure(t, shot{scene: features, n: n, sigma: float64(n) / 42})
		if clean.Noise > 0.5 {
			t.Errorf("at %d: a clean picture reports noise %.2f, want under 0.5", n, clean.Noise)
		}
		for _, noise := range []float64{2, 4, 8} {
			m := mustMeasure(t, shot{scene: features, n: n, sigma: float64(n) / 42, noise: noise})
			if math.Abs(m.Noise-noise) > 0.15*noise {
				t.Errorf("at %d: reports noise %.2f for %v, want within 15%%", n, m.Noise, noise)
			}
		}
	}
}

// Blur along one direction only, as motion gives, counts in full: the measure is that of the
// blurrier direction.
func TestOneDirectionCountsInFull(t *testing.T) {
	for _, sc := range scenes {
		sharp := mustMeasure(t, shot{scene: sc.scene, n: 128})
		both := mustMeasure(t, shot{scene: sc.scene, n: 128, sigma: 4})
		for _, s := range []shot{
			{scene: sc.scene, n: 128, sigma: 4, sigmaY: 1e-9},
			{scene: sc.scene, n: 128, sigma: 1e-9, sigmaY: 4},
		} {
			m := mustMeasure(t, s)
			if m.Blurriness < 0.6*both.Blurriness || m.Blurriness < sharp.Blurriness+0.15 {
				t.Errorf("%s, blur %v by %v: %.3f, want near the %.3f of both ways and well over the sharp %.3f",
					sc.name, s.sigma, s.sigmaY, m.Blurriness, both.Blurriness, sharp.Blurriness)
			}
		}
	}
}

// A region that cannot be measured says why, and never yields a number.
func TestNoMeasure(t *testing.T) {
	picture := shot{scene: leaves, n: 200}.rgb()
	for _, c := range []struct {
		name string
		r    image.Rectangle
	}{
		{"empty", image.Rectangle{}},
		{"outside the picture", image.Rect(300, 300, 500, 500)},
		{"one pixel short across", image.Rect(0, 0, 63, 200)},
		{"one pixel short down", image.Rect(0, 0, 200, 63)},
		{"clipped to under the minimum", image.Rect(150, 150, 400, 400)},
		{"inside out", image.Rectangle{Min: image.Pt(180, 180), Max: image.Pt(20, 20)}},
	} {
		if m, err := RegionRGB(picture, 200, 200, c.r); err != ErrTooSmall || m != (Measure{}) {
			t.Errorf("%s: %+v, %v; want ErrTooSmall", c.name, m, err)
		}
	}
	if _, err := RegionRGB(picture, 200, 200, image.Rect(-50, -50, 64, 64)); err != nil {
		t.Errorf("a region clipped to exactly the minimum: %v", err)
	}

	ramp := newPlane(128)
	for i := range ramp.p {
		ramp.p[i] = 100 + 16*float64(i%128)/128
	}
	for _, c := range []struct {
		name string
		rgb  []byte
	}{
		{"flat", flat(128, 120).rgb(1, 0, 1)},
		{"black", flat(128, 0).rgb(1, 0, 1)},
		{"white", flat(128, 255).rgb(1, 0, 1)},
		{"flat with a little noise", flat(128, 120).rgb(1, 1, 1)},
		{"flat with a lot of noise", flat(128, 120).rgb(1, 16, 1)},
		{"a gentle ramp", ramp.rgb(1, 0, 1)},
		{"a gentle ramp with noise", ramp.rgb(1, 3, 1)},
	} {
		if m, err := RegionRGB(c.rgb, 128, 128, image.Rect(0, 0, 128, 128)); err != ErrNoDetail || m != (Measure{}) {
			t.Errorf("%s: %+v, %v; want ErrNoDetail", c.name, m, err)
		}
	}
}

func TestBadArguments(t *testing.T) {
	r := image.Rect(0, 0, 64, 64)
	ok := make([]byte, 64*64*3)
	for _, c := range []struct {
		name          string
		rgb           []byte
		width, height int
	}{
		{"short buffer", ok[:len(ok)-1], 64, 64},
		{"long buffer", append(ok, 0), 64, 64},
		{"RGBA buffer", make([]byte, 64*64*4), 64, 64},
		{"nil buffer", nil, 64, 64},
		{"zero width", ok, 0, 64},
		{"zero height", ok, 64, 0},
		{"negative width", ok, -64, -64},
		{"a product that overflows", ok, math.MaxInt / 2, 4},
	} {
		_, err := RegionRGB(c.rgb, c.width, c.height, r)
		if err == nil || errors.Is(err, ErrTooSmall) || errors.Is(err, ErrNoDetail) {
			t.Errorf("%s: error %v, want one that is neither ErrTooSmall nor ErrNoDetail", c.name, err)
		}
	}
	if _, err := Region(nil, r); err == nil || errors.Is(err, ErrTooSmall) {
		t.Errorf("nil image: error %v", err)
	}
}

// An *image.RGBA is read from its buffer without going through its methods, so one whose
// buffer does not hold its rectangle has to be refused here, not found out by a panic.
func TestBrokenRGBA(t *testing.T) {
	r := image.Rect(0, 0, 64, 64)
	whole := image.NewRGBA(r)
	for _, c := range []struct {
		name string
		img  *image.RGBA
	}{
		{"a nil pointer", nil},
		{"no buffer", &image.RGBA{Stride: 4 * 64, Rect: r}},
		{"a buffer one byte short", &image.RGBA{Pix: whole.Pix[:len(whole.Pix)-1], Stride: whole.Stride, Rect: r}},
		{"a stride under the width", &image.RGBA{Pix: whole.Pix, Stride: 4*64 - 4, Rect: r}},
		{"a negative stride", &image.RGBA{Pix: whole.Pix, Stride: -4 * 64, Rect: r}},
		// 63 rows of this stride wrap round to a negative count of bytes.
		{"a stride whose rows overflow", &image.RGBA{Pix: whole.Pix, Stride: math.MaxInt/2 + 1, Rect: r}},
		{"a width whose bytes overflow", &image.RGBA{Pix: whole.Pix, Stride: 4 * 64, Rect: image.Rect(0, 0, math.MaxInt/2, 64)}},
		{"a rectangle wider than an int", &image.RGBA{Pix: whole.Pix, Stride: 4 * 64, Rect: image.Rect(-math.MaxInt, 0, math.MaxInt, 64)}},
	} {
		_, err := Region(c.img, r)
		if err == nil || errors.Is(err, ErrTooSmall) || errors.Is(err, ErrNoDetail) {
			t.Errorf("%s: error %v, want one that is neither ErrTooSmall nor ErrNoDetail", c.name, err)
		}
	}
	// A picture with nothing in it is not broken: it is too small.
	if _, err := Region(&image.RGBA{}, r); !errors.Is(err, ErrTooSmall) {
		t.Errorf("an empty picture: error %v, want ErrTooSmall", err)
	}
}

// hidden keeps Region from seeing what kind of picture it has, so the picture is read through
// At.
type hidden struct{ image.Image }

// Every kind of picture gives the measure its pixels give as packed RGB, to the bit.
func TestEveryPictureTypeMeasuresAlike(t *testing.T) {
	const w, h = 150, 110
	rng := rand.New(rand.NewSource(7))
	gray := shot{scene: leaves, n: w, noise: 2}.rgb()[:w*h*3]
	colour := make([]byte, w*h*3)
	for y := range h {
		for x := range w {
			// Blocks of colour with noise on them.
			i := 3 * (y*w + x)
			colour[i] = byte(40 + 150*((x/13+y/9)%2) + rng.Intn(9))
			colour[i+1] = byte(60 + 120*((x/7)%2) + rng.Intn(9))
			colour[i+2] = byte(30 + 190*((y/11)%2) + rng.Intn(9))
		}
	}
	r := image.Rect(10, 6, 140, 100)

	for _, c := range []struct {
		name string
		rgb  []byte
	}{{"gray", gray}, {"colour", colour}} {
		want, err := RegionRGB(c.rgb, w, h, r)
		if err != nil {
			t.Fatal(err)
		}
		// The same pixels with the picture's corner somewhere other than (0, 0).
		shift := image.Pt(-31, 17)
		rgba := image.NewRGBA(image.Rect(0, 0, w, h).Add(shift))
		nrgba := image.NewNRGBA(rgba.Rect)
		for i := 0; i < w*h; i++ {
			copy(rgba.Pix[4*i:], c.rgb[3*i:3*i+3])
			copy(nrgba.Pix[4*i:], c.rgb[3*i:3*i+3])
			rgba.Pix[4*i+3], nrgba.Pix[4*i+3] = 255, 255
		}
		pictures := map[string]image.Image{
			"RGBA": rgba, "RGBA through At": hidden{rgba},
			"NRGBA": nrgba, "NRGBA through At": hidden{nrgba},
			"RGBA sub-image": rgba.SubImage(r.Add(shift).Inset(-3)),
		}
		if c.name == "gray" {
			g := image.NewGray(rgba.Rect)
			ycc := image.NewYCbCr(rgba.Rect, image.YCbCrSubsampleRatio420)
			for i := range ycc.Cb {
				ycc.Cb[i], ycc.Cr[i] = 128, 128
			}
			for y := range h {
				for x := range w {
					v := c.rgb[3*(y*w+x)]
					g.SetGray(x+shift.X, y+shift.Y, color.Gray{Y: v})
					ycc.Y[ycc.YOffset(x+shift.X, y+shift.Y)] = v
				}
			}
			pictures["Gray"], pictures["Gray through At"] = g, hidden{g}
			pictures["YCbCr"], pictures["YCbCr through At"] = ycc, hidden{ycc}
		}
		for name, img := range pictures {
			got, err := Region(img, r.Add(shift))
			if err != nil || got != want {
				t.Errorf("%s, %s: %+v, %v; want %+v", c.name, name, got, err, want)
			}
		}
	}

	// A YCbCr picture with colour in it reads the same directly as through At.
	ycc := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio444)
	for i := 0; i < w*h; i++ {
		ycc.Y[i], ycc.Cb[i], ycc.Cr[i] = colour[3*i], colour[3*i+1], colour[3*i+2]
	}
	direct, err := Region(ycc, r)
	through, err2 := Region(hidden{ycc}, r)
	if err != nil || err2 != nil || direct != through {
		t.Errorf("YCbCr in colour: %+v, %v directly and %+v, %v through At", direct, err, through, err2)
	}
}

// A region measures the same inside a larger picture as cut out and measured alone, and the
// same turned on its side.
func TestRegionAloneAndTurned(t *testing.T) {
	const side = 300
	picture := shot{scene: leaves, n: side, sigma: 1.5, noise: 2}.rgb()
	for _, r := range []image.Rectangle{
		image.Rect(40, 30, 168, 126), // wider than high
		image.Rect(7, 90, 103, 290),  // higher than wide
		image.Rect(100, 100, 164, 164),
		image.Rect(13, 21, 290, 111),
	} {
		want, err := RegionRGB(picture, side, side, r)
		if err != nil {
			t.Fatal(r, err)
		}
		w, h := r.Dx(), r.Dy()
		cut, turned := make([]byte, w*h*3), make([]byte, w*h*3)
		for y := range h {
			for x := range w {
				px := picture[3*((r.Min.Y+y)*side+r.Min.X+x):][:3]
				copy(cut[3*(y*w+x):], px)
				copy(turned[3*(x*h+y):], px)
			}
		}
		if got, err := RegionRGB(cut, w, h, image.Rect(0, 0, w, h)); err != nil || got != want {
			t.Errorf("%v cut out: %+v, %v; want %+v", r, got, err, want)
		}
		if got, err := RegionRGB(turned, h, w, image.Rect(0, 0, h, w)); err != nil || got != want {
			t.Errorf("%v turned: %+v, %v; want %+v", r, got, err, want)
		}
	}
}

// Crushed blacks carry no noise. Were they counted, they would be the quietest part of the
// region and the noise in the rest would go unseen.
func TestCrushedAreasAreNotTheNoise(t *testing.T) {
	const n = 128
	rgb := shot{scene: features, n: n, sigma: 3, noise: 4}.rgb()
	for y := range n {
		for x := range n * 2 / 5 {
			i := 3 * (y*n + x)
			rgb[i], rgb[i+1], rgb[i+2] = 0, 0, 0
		}
	}
	m, err := RegionRGB(rgb, n, n, image.Rect(0, 0, n, n))
	if err != nil || math.Abs(m.Noise-4) > 1 {
		t.Errorf("noise %.2f, %v; want 4 give or take 1", m.Noise, err)
	}
}

// integerPictures are drawn with whole-number arithmetic only, so they are the same pictures on
// every architecture.
func integerPictures() (rgb [][]byte, size []image.Point, regions []image.Rectangle) {
	rng := rand.New(rand.NewSource(42))
	for range 40 {
		w, h := 64+rng.Intn(260), 64+rng.Intn(260)
		p := make([]byte, w*h*3)
		for range 3 + rng.Intn(30) {
			x0, y0 := rng.Intn(w), rng.Intn(h)
			x1, y1 := x0+1+rng.Intn(w), y0+1+rng.Intn(h)
			c := [3]byte{byte(rng.Intn(256)), byte(rng.Intn(256)), byte(rng.Intn(256))}
			for y := y0; y < min(y1, h); y++ {
				for x := x0; x < min(x1, w); x++ {
					copy(p[3*(y*w+x):], c[:])
				}
			}
		}
		// A box blur of a random width, then noise of a random size.
		if k := rng.Intn(6); k > 0 {
			q := make([]byte, len(p))
			for i := range p {
				sum, n := 0, 0
				for d := -k; d <= k; d++ {
					if j := i + 3*d; j >= 0 && j < len(p) {
						sum += int(p[j])
						n++
					}
				}
				q[i] = byte(sum / n)
			}
			p = q
		}
		if amp := rng.Intn(12); amp > 0 {
			for i := range p {
				p[i] = byte(min(255, max(0, int(p[i])+rng.Intn(2*amp+1)-amp)))
			}
		}
		x0, y0 := rng.Intn(w/4), rng.Intn(h/4)
		rgb = append(rgb, p)
		size = append(size, image.Pt(w, h))
		regions = append(regions, image.Rect(x0, y0, x0+w/2+rng.Intn(w/2), y0+h/2+rng.Intn(h/2)))
	}
	return rgb, size, regions
}

// The measure is the same to the bit on every architecture. The digest is of every bit of every
// result over forty pictures; it was taken on arm64, where the compiler fuses a multiply and an
// add wherever the code lets it, and CI runs it on amd64, where it does not.
func TestSameToTheBitEverywhere(t *testing.T) {
	const want = uint64(0xa3bef2b0a0e80056)
	rgb, size, regions := integerPictures()
	digest := fnv.New64a()
	measured := 0
	for i, p := range rgb {
		m, err := RegionRGB(p, size[i].X, size[i].Y, regions[i])
		if err == nil {
			measured++
		}
		fmt.Fprintf(digest, "%x %x %v\n", math.Float64bits(m.Blurriness), math.Float64bits(m.Noise), err)
	}
	if measured < len(rgb)/2 {
		t.Fatalf("only %d of %d pictures were measured; the digest covers too little", measured, len(rgb))
	}
	if got := digest.Sum64(); got != want {
		t.Errorf("digest %#x, want %#x", got, want)
	}
}

// Measurements may run at once, sharing the pool of working memory.
func TestConcurrent(t *testing.T) {
	rgb, size, regions := integerPictures()
	type result struct {
		m   Measure
		err error
	}
	want := make([]result, len(rgb))
	for i, p := range rgb {
		want[i].m, want[i].err = RegionRGB(p, size[i].X, size[i].Y, regions[i])
	}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range 4 * len(rgb) {
				i := (k*7 + g) % len(rgb)
				if m, err := RegionRGB(rgb[i], size[i].X, size[i].Y, regions[i]); m != want[i].m || err != want[i].err {
					t.Errorf("picture %d: %+v, %v; want %+v, %v", i, m, err, want[i].m, want[i].err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestNoAllocations(t *testing.T) {
	if raceDetector {
		t.Skip("the race detector makes sync.Pool drop what is put in it")
	}
	const n = 200
	rgb := shot{scene: features, n: n, noise: 2}.rgb()
	rgba := image.NewRGBA(image.Rect(0, 0, n, n))
	for i := 0; i < n*n; i++ {
		copy(rgba.Pix[4*i:], rgb[3*i:3*i+3])
	}
	r := image.Rect(20, 20, 180, 180)
	for name, f := range map[string]func(){
		"RegionRGB":      func() { _, _ = RegionRGB(rgb, n, n, r) },
		"Region on RGBA": func() { _, _ = Region(rgba, r) },
	} {
		f() // fill the pool
		if allocs := testing.AllocsPerRun(50, f); allocs != 0 {
			t.Errorf("%s allocates %v times a call, want 0", name, allocs)
		}
	}
}

func BenchmarkRegionRGBA(b *testing.B) {
	const n = 200
	rgb := shot{scene: features, n: n, noise: 2}.rgb()
	rgba := image.NewRGBA(image.Rect(0, 0, n, n))
	for i := 0; i < n*n; i++ {
		copy(rgba.Pix[4*i:], rgb[3*i:3*i+3])
	}
	_, _ = Region(rgba, rgba.Rect) // the first call makes the scratch the rest reuse
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Region(rgba, rgba.Rect); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRegionRGB(b *testing.B) {
	for _, n := range []int{64, 126, 200, 354} {
		rgb := shot{scene: features, n: n, noise: 2}.rgb()
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			_, _ = RegionRGB(rgb, n, n, image.Rect(0, 0, n, n)) // makes the scratch the rest reuse
			b.ReportAllocs()
			for b.Loop() {
				if _, err := RegionRGB(rgb, n, n, image.Rect(0, 0, n, n)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
