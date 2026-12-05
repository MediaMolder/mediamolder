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
	kleidi := ResizeLinearKernel(src, sw, sh, 3, dw, dh, ResizeKleidiCV)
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
		b := ResizeLinearKernel(src, c.sw, c.sh, c.cn, c.dw, c.dh, ResizeKleidiCV)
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
