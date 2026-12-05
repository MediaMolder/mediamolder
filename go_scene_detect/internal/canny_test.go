package imgmath

import "testing"

func TestEstimatedKernelSize(t *testing.T) {
	cases := []struct{ w, h, want int }{
		{256, 144, 5},    // 4 + round(1.0) = 5
		{1920, 1080, 13}, // 4 + round(7.5) = 4 + 8 = 12 → 13
		{96, 96, 5},      // 4 + round(0.5) = 4 (half to even) → 5
		{480, 270, 7},    // 4 + round(1.875) = 6 → 7
	}
	for _, c := range cases {
		if got := EstimatedKernelSize(c.w, c.h); got != c.want {
			t.Errorf("EstimatedKernelSize(%d, %d) = %d, want %d", c.w, c.h, got, c.want)
		}
	}
}

func TestMedian(t *testing.T) {
	cases := []struct {
		in   []byte
		want float64
	}{
		{[]byte{5}, 5},
		{[]byte{1, 9, 3}, 3},
		{[]byte{4, 1, 2, 3}, 2.5}, // numpy.median averages the middle pair
		{[]byte{10, 10, 20, 20}, 15},
		{nil, 0},
	}
	for _, c := range cases {
		if got := Median(c.in); got != c.want {
			t.Errorf("Median(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestCanny_Uniform(t *testing.T) {
	const w, h = 16, 16
	gray := make([]byte, w*h)
	for i := range gray {
		gray[i] = 128
	}
	for i, v := range Canny(gray, w, h, 50, 150) {
		if v != 0 {
			t.Fatalf("uniform image: edge at %d", i)
		}
	}
}

// A vertical step produces a one-pixel-wide edge line that reaches the top
// and bottom rows: OpenCV replicates the border instead of skipping it.
func TestCanny_StepEdge(t *testing.T) {
	const w, h = 16, 8
	gray := make([]byte, w*h)
	for y := 0; y < h; y++ {
		for x := w / 2; x < w; x++ {
			gray[y*w+x] = 255
		}
	}
	edges := Canny(gray, w, h, 50, 150)
	for y := 0; y < h; y++ {
		n := 0
		for x := 0; x < w; x++ {
			switch edges[y*w+x] {
			case 255:
				n++
				// Magnitude ties on both sides of the step; the rule
				// m > left && m >= right keeps the left pixel.
				if x != w/2-1 {
					t.Errorf("row %d: edge at x=%d, want %d", y, x, w/2-1)
				}
			case 0:
			default:
				t.Fatalf("non-binary output %d", edges[y*w+x])
			}
		}
		if n != 1 {
			t.Errorf("row %d: %d edge pixels, want 1", y, n)
		}
	}
}

// A weak edge is kept only where a chain of weak pixels links it to a strong
// one, however long the chain is.
func TestCanny_HysteresisIsTransitive(t *testing.T) {
	const w, h = 40, 9
	gray := make([]byte, w*h)
	// Horizontal step whose contrast decays along x: strong on the left,
	// weak on the right.
	for y := h / 2; y < h; y++ {
		for x := 0; x < w; x++ {
			gray[y*w+x] = byte(200 - 4*x)
		}
	}
	// L1 magnitude on the first bright row is 24 + 4*(200-4x): above 700
	// only for x < 8, above 100 everywhere.
	edges := Canny(gray, w, h, 100, 700)
	row := (h / 2) * w
	for x := 1; x < w-1; x++ {
		if edges[row+x] != 255 {
			t.Fatalf("weak edge at x=%d not linked to the strong edge", x)
		}
	}
	// With no strong pixel at all, nothing survives.
	for i, v := range Canny(gray, w, h, 100, 5000) {
		if v != 0 {
			t.Fatalf("edge at %d without any strong pixel", i)
		}
	}
}

func TestCanny_BadInput(t *testing.T) {
	if got := Canny(make([]byte, 5), 4, 4, 1, 2); len(got) != 16 {
		t.Errorf("len = %d, want 16", len(got))
	}
}

func TestDilate_SinglePixel(t *testing.T) {
	const w, h = 7, 7
	img := make([]byte, w*h)
	img[3*w+3] = 255
	out := Dilate(img, w, h, 3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			want := byte(0)
			if x >= 2 && x <= 4 && y >= 2 && y <= 4 {
				want = 255
			}
			if out[y*w+x] != want {
				t.Errorf("(%d,%d) = %d, want %d", x, y, out[y*w+x], want)
			}
		}
	}
}

func TestDilate_KernelOne(t *testing.T) {
	img := []byte{1, 2, 3, 4}
	out := Dilate(img, 2, 2, 1)
	for i := range img {
		if out[i] != img[i] {
			t.Fatalf("kernel 1 changed pixel %d", i)
		}
	}
}

func TestDetectEdges_Thresholds(t *testing.T) {
	// Median 3 → low = int(2/3*3) = 2, high = int(4/3*3) = 4. A uniform
	// plane has no gradient, so the result is empty whatever the thresholds.
	lum := []byte{3, 3, 3, 3, 3, 3, 3, 3, 3}
	for _, v := range DetectEdges(lum, 3, 3, 3) {
		if v != 0 {
			t.Fatal("edges in a uniform plane")
		}
	}
}
