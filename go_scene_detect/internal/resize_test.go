package imgmath

import "testing"

func TestResize_SameSizeCopies(t *testing.T) {
	src := []byte{1, 2, 3, 4, 5, 6}
	got := ResizeLinear(src, 2, 1, 3, 2, 1)
	for i := range src {
		if got[i] != src[i] {
			t.Fatalf("pixel %d changed", i)
		}
	}
	got[0] = 99
	if src[0] == 99 {
		t.Error("result aliases the source")
	}
}

func TestResize_BadInput(t *testing.T) {
	if ResizeLinear(make([]byte, 5), 2, 2, 1, 1, 1) != nil {
		t.Error("length mismatch should return nil")
	}
	if ResizeArea(make([]byte, 4), 2, 2, 1, 0, 1) != nil {
		t.Error("zero destination should return nil")
	}
}

func TestResize_UniformStaysUniform(t *testing.T) {
	const sw, sh = 480, 270
	src := make([]byte, sw*sh*3)
	for i := 0; i < sw*sh; i++ {
		src[i*3], src[i*3+1], src[i*3+2] = 17, 130, 251
	}
	for name, out := range map[string][]byte{
		"linear":       ResizeLinear(src, sw, sh, 3, 256, 144),
		"area":         ResizeArea(src, sw, sh, 3, 256, 144),
		"area integer": ResizeArea(src, sw, sh, 3, 160, 90),
		"area enlarge": ResizeArea(src, sw, sh, 3, 500, 300),
	} {
		for i := 0; i < len(out); i += 3 {
			if out[i] != 17 || out[i+1] != 130 || out[i+2] != 251 {
				t.Fatalf("%s: pixel %d = %v", name, i/3, out[i:i+3])
			}
		}
	}
}

// Halving in x only is not the 2×2 special case, so it runs the fixed-point
// bilinear path: sample centres fall midway between source pixels.
func TestResizeLinear_HalfWidth(t *testing.T) {
	got := ResizeLinear([]byte{10, 20, 30, 50}, 4, 1, 1, 2, 1)
	if got[0] != 15 || got[1] != 40 {
		t.Errorf("got %v, want [15 40]", got)
	}
}

// An exact 2× reduction with INTER_LINEAR is OpenCV's 2×2 box filter with a
// rounding shift, (a+b+c+d+2)>>2.
func TestResizeLinear_ExactHalfIsBox(t *testing.T) {
	src := []byte{
		1, 2, 10, 20,
		3, 5, 30, 41,
	}
	got := ResizeLinear(src, 4, 2, 1, 2, 1)
	if got[0] != 3 || got[1] != 25 { // (11+2)>>2, (101+2)>>2
		t.Errorf("got %v, want [3 25]", got)
	}
	// Three channels take the same path.
	bgr := []byte{
		0, 100, 200, 4, 100, 201,
		0, 100, 202, 4, 100, 203,
	}
	got = ResizeLinear(bgr, 2, 2, 3, 1, 1)
	if got[0] != 2 || got[1] != 100 || got[2] != 202 {
		t.Errorf("got %v, want [2 100 202]", got)
	}
}

// Integer-factor INTER_AREA is a box mean rounded half to even.
func TestResizeArea_IntegerFactor(t *testing.T) {
	src := []byte{
		0, 0, 0, 1, 1, 1,
		0, 0, 1, 1, 1, 2,
		0, 0, 1, 1, 2, 2,
	}
	got := ResizeArea(src, 6, 3, 1, 2, 1)
	// Sums 2 and 12 over 9 pixels: 0.22 → 0, 1.33 → 1.
	if got[0] != 0 || got[1] != 1 {
		t.Errorf("got %v, want [0 1]", got)
	}
	// 3×1 → 1×1: sum 3+4+5 = 12 → 4.
	if got := ResizeArea([]byte{3, 4, 5}, 3, 1, 1, 1, 1); got[0] != 4 {
		t.Errorf("got %v, want [4]", got)
	}
}

// Fractional INTER_AREA weights each source pixel by the part of it a
// destination cell covers.
func TestResizeArea_FractionalFactor(t *testing.T) {
	// 3 → 2: each cell spans 1.5 source pixels.
	got := ResizeArea([]byte{0, 90, 255}, 3, 1, 1, 2, 1)
	// (0 + 0.5*90)/1.5 = 30, (0.5*90 + 255)/1.5 = 200.
	if got[0] != 30 || got[1] != 200 {
		t.Errorf("got %v, want [30 200]", got)
	}
}

func TestResizeLinear_Gradient(t *testing.T) {
	// A horizontal ramp stays a monotonic ramp and keeps its end values
	// within the interpolation margin.
	const sw, sh, dw, dh = 480, 4, 256, 2
	src := make([]byte, sw*sh)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			src[y*sw+x] = byte(x * 255 / (sw - 1))
		}
	}
	got := ResizeLinear(src, sw, sh, 1, dw, dh)
	for x := 1; x < dw; x++ {
		if got[x] < got[x-1] {
			t.Fatalf("not monotonic at %d: %d < %d", x, got[x], got[x-1])
		}
	}
	if got[0] > 1 || got[dw-1] < 254 {
		t.Errorf("ends = %d, %d", got[0], got[dw-1])
	}
}

// KleidiCV blends rows, rounds, then blends columns and rounds again; at an
// exact 2× reduction OpenCV's own code averages the four pixels and rounds
// once. A lone 1 among zeros shows the difference: 1 against 0.
func TestResizeLinearKernel_KleidiCVRoundsTwice(t *testing.T) {
	const sw, sh, dw, dh = 12, 2, 6, 1
	src := make([]byte, sw*sh*3)
	src[0], src[1], src[2] = 1, 1, 1
	generic := ResizeLinearKernel(src, sw, sh, 3, dw, dh, ResizeGeneric)
	kleidi := ResizeLinearKernel(src, sw, sh, 3, dw, dh, ResizeKleidiCV2603)
	if generic[0] != 0 || kleidi[0] != 1 {
		t.Errorf("first byte: generic %d, KleidiCV %d; want 0 and 1", generic[0], kleidi[0])
	}
	for i := 3; i < len(kleidi); i++ {
		if kleidi[i] != 0 || generic[i] != 0 {
			t.Fatalf("byte %d: generic %d, KleidiCV %d; want 0", i, generic[i], kleidi[i])
		}
	}
}

// KleidiCV only takes a 3-channel image whose width shrinks by up to 3×;
// OpenCV resizes anything else itself, so both kernels must then agree.
func TestResizeLinearKernel_KleidiCVRange(t *testing.T) {
	noise := func(n int) []byte {
		b := make([]byte, n)
		h := uint32(1)
		for i := range b {
			h = h*1664525 + 1013904223
			b[i] = byte(h >> 24)
		}
		return b
	}
	cases := []struct {
		sw, sh, cn, dw, dh int
		same               bool
	}{
		{480, 270, 3, 256, 144, false}, // 1.875×
		{767, 40, 3, 256, 13, false},   // just under 3×
		{770, 40, 3, 256, 13, true},    // just over 3×
		{1280, 720, 3, 256, 144, true}, // 5×
		{480, 270, 1, 256, 144, true},  // one channel
		{10, 300, 3, 9, 256, true},     // too narrow for a vector
		{300, 200, 3, 400, 100, true},  // wider, not narrower
	}
	for _, c := range cases {
		src := noise(c.sw * c.sh * c.cn)
		a := ResizeLinearKernel(src, c.sw, c.sh, c.cn, c.dw, c.dh, ResizeGeneric)
		b := ResizeLinearKernel(src, c.sw, c.sh, c.cn, c.dw, c.dh, ResizeKleidiCV2603)
		if len(a) != c.dw*c.dh*c.cn || len(b) != len(a) {
			t.Fatalf("%d×%d→%d×%d: lengths %d and %d", c.sw, c.sh, c.dw, c.dh, len(a), len(b))
		}
		same := true
		for i := range a {
			d := int(a[i]) - int(b[i])
			if d != 0 {
				same = false
			}
			// 8-bit weights against 11-bit ones, each rounded twice.
			if d < -3 || d > 3 {
				t.Fatalf("%d×%d→%d×%d: byte %d differs by %d; the kernels only differ in precision",
					c.sw, c.sh, c.dw, c.dh, i, d)
			}
		}
		if same != c.same {
			t.Errorf("%d×%d×%d→%d×%d: kernels agree = %v, want %v", c.sw, c.sh, c.cn, c.dw, c.dh, same, c.same)
		}
	}
}

// Every destination byte gets a tap, whatever the row width leaves over
// after whole vectors. The right-hand sample may fall outside the row or the
// lookup table, but only where its weight is zero.
func TestKleidiTaps_CoverEveryByte(t *testing.T) {
	for dw := 3; dw <= 300; dw++ {
		for _, sw := range []int{dw + 1, dw * 3 / 2, dw*2 - 1, dw * 2, dw*3 - 1, dw * 3} {
			if !kleidiImplemented(sw, 2, dw, 1) {
				continue
			}
			rowLen := int32(sw * 3)
			for e, tap := range kleidiTaps(sw, dw) {
				if tap.left < 0 || tap.left >= rowLen || tap.right >= rowLen {
					t.Fatalf("%d→%d: byte %d reads offsets %d and %d of a %d-byte row", sw, dw, e, tap.left, tap.right, rowLen)
				}
				if tap.left%3 != int32(e%3) {
					t.Fatalf("%d→%d: byte %d reads offset %d: wrong channel", sw, dw, e, tap.left)
				}
				if tap.right != tap.left+3 && tap.frac != 0 {
					t.Fatalf("%d→%d: byte %d has weight %d on a sample outside the row (offsets %d, %d)",
						sw, dw, e, tap.frac, tap.left, tap.right)
				}
				if tap.frac < 0 || tap.frac > 255 {
					t.Fatalf("%d→%d: byte %d has weight %d", sw, dw, e, tap.frac)
				}
			}
		}
	}
}

// A fused multiply-add rounds once where the plain sum rounds twice, so a
// column total that lands on a half can round the other way, by one level.
func TestResizeAreaFused_DiffersOnlyByRounding(t *testing.T) {
	const sw, sh, dw, dh = 256, 144, 32, 32
	differs := false
	for seed := uint32(1); seed <= 40; seed++ {
		src := make([]byte, sw*sh)
		h := seed
		for i := range src {
			h = h*1664525 + 1013904223
			src[i] = byte(h >> 24)
		}
		plain := ResizeArea(src, sw, sh, 1, dw, dh)
		fused := ResizeAreaFused(src, sw, sh, 1, dw, dh)
		for i := range plain {
			d := int(plain[i]) - int(fused[i])
			if d < -1 || d > 1 {
				t.Fatalf("seed %d byte %d: %d against %d", seed, i, plain[i], fused[i])
			}
			if d != 0 {
				differs = true
				if i%dw < dw-4 {
					t.Fatalf("seed %d: column %d differs; only the last four are summed in scalar code", seed, i%dw)
				}
			}
		}
	}
	if !differs {
		t.Errorf("fused and plain sums never differed in 40 images")
	}
	// An integer factor is an integer sum with one multiply: nothing to fuse.
	src := make([]byte, 64*64)
	for i := range src {
		src[i] = byte(i * 7)
	}
	a, b := ResizeArea(src, 64, 64, 1, 16, 16), ResizeAreaFused(src, 64, 64, 1, 16, 16)
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("integer factor: byte %d is %d against %d", i, a[i], b[i])
		}
	}
}

// KleidiCV 26.09 blends with a rounding multiply of the difference by a
// 15-bit weight: a + round((b-a)·w / 2^15), a half rounding toward +inf.
func TestKleidi2609Lerp(t *testing.T) {
	cases := []struct{ a, b, w, want int32 }{
		{0, 255, 0, 0},
		{0, 255, 32767, 255},
		{255, 0, 32767, 0},
		{0, 1, 16384, 1}, // 0.5 rounds up
		{1, 0, 16384, 1}, // -0.5 rounds toward +inf: delta 0
		{10, 20, 16384, 15},
		{200, 100, 8192, 175},
	}
	for _, c := range cases {
		if got := kleidi2609Lerp(c.a, c.b, c.w); got != c.want {
			t.Errorf("lerp(%d, %d, %d) = %d, want %d", c.a, c.b, c.w, got, c.want)
		}
	}
}

// Which KleidiCV 26.09 code takes an image decides its arithmetic.
func TestKleidi2609Route(t *testing.T) {
	cases := []struct {
		sw, sh, dw, dh int
		want           kleidi2609Path
	}{
		{512, 288, 256, 144, kleidi2609Quarter},
		{22, 8, 11, 4, kleidi2609Quarter},        // exact 2× has no minimum size
		{480, 270, 256, 144, kleidi2609Downsize}, // 1.875×
		{767, 40, 256, 13, kleidi2609Downsize},
		{300, 100, 150, 100, kleidi2609Downsize}, // only the width shrinks
		{770, 40, 256, 13, kleidi2609None},       // over 3×
		{1920, 1080, 256, 144, kleidi2609None},
		{10, 300, 9, 256, kleidi2609None},  // too narrow for a vector
		{13, 265, 13, 256, kleidi2609Rows}, // same width
		{5, 265, 5, 256, kleidi2609None},   // same width, too narrow
		{300, 200, 400, 100, kleidi2609None},
	}
	for _, c := range cases {
		if got := kleidi2609Route(c.sw, c.sh, c.dw, c.dh); got != c.want {
			t.Errorf("%d×%d→%d×%d: path %d, want %d", c.sw, c.sh, c.dw, c.dh, got, c.want)
		}
	}
}

// The three kernels agree where KleidiCV declines, and each pair differs,
// by rounding only, on an image KleidiCV takes.
func TestResizeLinearKernel_KleidiCV2609(t *testing.T) {
	noise := func(n int) []byte {
		b := make([]byte, n)
		h := uint32(7)
		for i := range b {
			h = h*1664525 + 1013904223
			b[i] = byte(h >> 24)
		}
		return b
	}
	differ := func(a, b []byte) (bool, int) {
		worst := 0
		for i := range a {
			d := int(a[i]) - int(b[i])
			worst = max(worst, d, -d)
		}
		return worst != 0, worst
	}
	src := noise(480 * 270 * 3)
	g := ResizeLinearKernel(src, 480, 270, 3, 256, 144, ResizeGeneric)
	k03 := ResizeLinearKernel(src, 480, 270, 3, 256, 144, ResizeKleidiCV2603)
	k09 := ResizeLinearKernel(src, 480, 270, 3, 256, 144, ResizeKleidiCV2609)
	for name, pair := range map[string][2][]byte{"generic/26.09": {g, k09}, "26.03/26.09": {k03, k09}} {
		d, worst := differ(pair[0], pair[1])
		if !d || worst > 3 {
			t.Errorf("%s: differ = %v by up to %d; want a difference of at most 3", name, d, worst)
		}
	}
	// The changelog of 26.09 bounds its error against exact bilinear
	// interpolation at one level; OpenCV's 11-bit weights are as close.
	if _, worst := differ(g, k09); worst > 2 {
		t.Errorf("generic against 26.09: differs by %d", worst)
	}

	src = noise(1280 * 720 * 3)
	g = ResizeLinearKernel(src, 1280, 720, 3, 256, 144, ResizeGeneric)
	if d, _ := differ(g, ResizeLinearKernel(src, 1280, 720, 3, 256, 144, ResizeKleidiCV2609)); d {
		t.Errorf("1280×720: KleidiCV 26.09 declines a 5× reduction, so the kernels must agree")
	}
	src = noise(512 * 288 * 3)
	g = ResizeLinearKernel(src, 512, 288, 3, 256, 144, ResizeGeneric)
	if d, _ := differ(g, ResizeLinearKernel(src, 512, 288, 3, 256, 144, ResizeKleidiCV2609)); d {
		t.Errorf("512×288: an exact 2× reduction is a 2×2 box in both")
	}
}

// Every destination byte gets a tap on its own channel, and a right-hand
// sample that falls outside the row or the lookup table has weight zero.
func TestKleidi2609Taps_CoverEveryByte(t *testing.T) {
	for dw := 3; dw <= 300; dw++ {
		for _, sw := range []int{dw + 1, dw * 3 / 2, dw*2 - 1, dw*2 + 1, dw*3 - 1, dw * 3} {
			if kleidi2609Route(sw, 4, dw, 3) != kleidi2609Downsize {
				continue
			}
			rowLen := int32(sw * 3)
			for e, tap := range kleidi2609Taps(sw, dw) {
				if tap.left < 0 || tap.left >= rowLen || tap.right >= rowLen {
					t.Fatalf("%d→%d: byte %d reads offsets %d and %d of a %d-byte row", sw, dw, e, tap.left, tap.right, rowLen)
				}
				if tap.left%3 != int32(e%3) {
					t.Fatalf("%d→%d: byte %d reads offset %d: wrong channel", sw, dw, e, tap.left)
				}
				if tap.right != tap.left+3 && tap.frac != 0 {
					t.Fatalf("%d→%d: byte %d has weight %d on a sample outside the row (offsets %d, %d)",
						sw, dw, e, tap.frac, tap.left, tap.right)
				}
				if tap.frac < 0 || tap.frac > 32767 {
					t.Fatalf("%d→%d: byte %d has weight %d", sw, dw, e, tap.frac)
				}
			}
		}
	}
}
