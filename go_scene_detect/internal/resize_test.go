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
