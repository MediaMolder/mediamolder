// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"
)

func TestFrameToRGBA_NilFrame(t *testing.T) {
	// FrameToRGBA should return an error for nil frame.
	_, err := FrameToRGBA(nil)
	if err == nil {
		t.Fatal("expected error for nil frame")
	}
}

func TestFrameToFloat32Tensor_NilFrame(t *testing.T) {
	_, err := FrameToFloat32Tensor(nil, 640)
	if err == nil {
		t.Fatal("expected error for nil frame")
	}
}

// --- Letterbox ---

func TestLetterbox_SquareToSquare(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 100, 100))
	fill(src, color.RGBA{R: 255, G: 0, B: 0, A: 255})

	dst := Letterbox(src, 64, 64)
	if dst.Bounds().Dx() != 64 || dst.Bounds().Dy() != 64 {
		t.Fatalf("expected 64×64, got %d×%d", dst.Bounds().Dx(), dst.Bounds().Dy())
	}
	// Centre pixel should be red (the image fills the entire 64×64 area).
	c := dst.RGBAAt(32, 32)
	if c.R == 0 {
		t.Fatalf("centre pixel should be red, got %v", c)
	}
}

func TestLetterbox_WideToSquare(t *testing.T) {
	// 200×100 source → 100×100 target → image should be 100×50, centred.
	src := image.NewRGBA(image.Rect(0, 0, 200, 100))
	fill(src, color.RGBA{R: 0, G: 255, B: 0, A: 255})

	dst := Letterbox(src, 100, 100)
	if dst.Bounds().Dx() != 100 || dst.Bounds().Dy() != 100 {
		t.Fatalf("expected 100×100, got %d×%d", dst.Bounds().Dx(), dst.Bounds().Dy())
	}
	// Top bar should be black (letterbox padding).
	top := dst.RGBAAt(50, 0)
	if top.R != 0 || top.G != 0 || top.B != 0 {
		t.Fatalf("top bar should be black, got %v", top)
	}
	// Centre should be green.
	mid := dst.RGBAAt(50, 50)
	if mid.G == 0 {
		t.Fatalf("centre pixel should be green, got %v", mid)
	}
}

func TestLetterbox_TallToSquare(t *testing.T) {
	// 100×200 source → 100×100 target → image should be 50×100, centred.
	src := image.NewRGBA(image.Rect(0, 0, 100, 200))
	fill(src, color.RGBA{R: 0, G: 0, B: 255, A: 255})

	dst := Letterbox(src, 100, 100)
	// Left bar should be black.
	left := dst.RGBAAt(0, 50)
	if left.R != 0 || left.G != 0 || left.B != 0 {
		t.Fatalf("left bar should be black, got %v", left)
	}
	// Centre should be blue.
	mid := dst.RGBAAt(50, 50)
	if mid.B == 0 {
		t.Fatalf("centre pixel should be blue, got %v", mid)
	}
}

func TestLetterbox_ZeroSize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 0, 0))
	dst := Letterbox(src, 64, 64)
	if dst.Bounds().Dx() != 64 || dst.Bounds().Dy() != 64 {
		t.Fatalf("expected 64×64 for zero-size input, got %d×%d", dst.Bounds().Dx(), dst.Bounds().Dy())
	}
}

// --- ImageToFloat32Tensor ---

func TestImageToFloat32Tensor_Dimensions(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 32, 32))
	fill(src, color.RGBA{R: 128, G: 64, B: 255, A: 255})

	tensor := ImageToFloat32Tensor(src, 16)
	expected := 3 * 16 * 16
	if len(tensor) != expected {
		t.Fatalf("tensor length = %d, want %d", len(tensor), expected)
	}
}

func TestImageToFloat32Tensor_Values(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	fill(src, color.RGBA{R: 255, G: 0, B: 128, A: 255})

	tensor := ImageToFloat32Tensor(src, 4)
	plane := 4 * 4

	// First plane is R — should be ~1.0.
	for i := 0; i < plane; i++ {
		if math.Abs(float64(tensor[i])-1.0) > 0.01 {
			t.Fatalf("R plane [%d] = %f, want ~1.0", i, tensor[i])
		}
	}
	// Second plane is G — should be ~0.0.
	for i := plane; i < 2*plane; i++ {
		if math.Abs(float64(tensor[i])) > 0.01 {
			t.Fatalf("G plane [%d] = %f, want ~0.0", i, tensor[i])
		}
	}
	// Third plane is B — should be ~128/255 ≈ 0.502.
	for i := 2 * plane; i < 3*plane; i++ {
		if math.Abs(float64(tensor[i])-128.0/255.0) > 0.01 {
			t.Fatalf("B plane [%d] = %f, want ~0.502", i, tensor[i])
		}
	}
}

func TestImageToFloat32Tensor_NCHW_Layout(t *testing.T) {
	// Verify channel-first (planar) layout: R pixels, then G pixels, then B.
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	src.SetRGBA(1, 0, color.RGBA{R: 0, G: 255, B: 0, A: 255})
	src.SetRGBA(0, 1, color.RGBA{R: 0, G: 0, B: 255, A: 255})
	src.SetRGBA(1, 1, color.RGBA{R: 128, G: 128, B: 128, A: 255})

	tensor := ImageToFloat32Tensor(src, 2)
	// plane size = 4 (2×2)
	// R plane: [1, 0, 0, 0.502] at offsets 0-3
	if tensor[0] < 0.99 { // pixel (0,0) R
		t.Errorf("R(0,0) = %f, want ~1.0", tensor[0])
	}
	if tensor[1] > 0.01 { // pixel (1,0) R
		t.Errorf("R(1,0) = %f, want ~0.0", tensor[1])
	}
	// G plane starts at offset 4
	if tensor[4] > 0.01 { // pixel (0,0) G
		t.Errorf("G(0,0) = %f, want ~0.0", tensor[4])
	}
	if tensor[5] < 0.99 { // pixel (1,0) G
		t.Errorf("G(1,0) = %f, want ~1.0", tensor[5])
	}
}

// --- DrawDetections ---

func TestDrawDetections_DrawsBoxes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	dets := []Detection{
		{Label: "cat", Confidence: 0.9, BBox: [4]float64{10, 10, 50, 50}},
	}
	DrawDetections(img, dets)

	// Top-left corner of the box should be red.
	c := img.RGBAAt(10, 10)
	if c.R != 255 {
		t.Fatalf("expected red at (10,10), got %v", c)
	}
	// Bottom-right corner of the box should be red.
	c2 := img.RGBAAt(50, 50)
	if c2.R != 255 {
		t.Fatalf("expected red at (50,50), got %v", c2)
	}
	// Point inside the box (but not on edge) should still be black.
	inner := img.RGBAAt(30, 30)
	if inner.R != 0 || inner.G != 0 || inner.B != 0 {
		t.Fatalf("inside box should be untouched, got %v", inner)
	}
}

func TestDrawDetections_ClampsToBounds(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 50, 50))
	dets := []Detection{
		{BBox: [4]float64{-10, -10, 100, 100}},
	}
	// Should not panic.
	DrawDetections(img, dets)
}

func TestDrawDetections_Empty(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	// No detections — should be a no-op.
	DrawDetections(img, nil)
	DrawDetections(img, []Detection{})
}

// --- test helpers ---

func fill(img *image.RGBA, c color.RGBA) {
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func TestLetterboxTensor_NearestPad0MatchesImageTensor(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 20, 10))
	fill(src, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	want := ImageToFloat32Tensor(src, 16)
	got := LetterboxTensor(src, 16, 0, ResizeNearest)
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tensor[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestLetterboxTensor_Pad114(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 20, 10))
	fill(src, color.RGBA{R: 0, G: 255, B: 0, A: 255})
	got := LetterboxTensor(src, 16, 114, ResizeNearest)
	// 20×10 into 16 is a wide frame: top bar is pad.
	if math.Abs(float64(got[0])-114.0/255.0) > 1e-6 {
		t.Fatalf("top-left R = %v, want 114/255", got[0])
	}
	plane := 16 * 16
	mid := 8*16 + 8
	if math.Abs(float64(got[plane+mid])-1) > 1e-6 {
		t.Fatalf("centre G = %v, want 1", got[plane+mid])
	}
}

func TestLetterboxTensor_BilinearDiffersFromNearest(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.SetRGBA(0, 0, color.RGBA{A: 255})
	src.SetRGBA(1, 0, color.RGBA{R: 255, A: 255})
	src.SetRGBA(0, 1, color.RGBA{R: 255, A: 255})
	src.SetRGBA(1, 1, color.RGBA{A: 255})
	nearest := LetterboxTensor(src, 4, 0, ResizeNearest)
	bilinear := LetterboxTensor(src, 4, 0, ResizeBilinear)
	// Pixel (1, 0) is a neighbour blend, not a copy of either source pixel.
	if math.Abs(float64(nearest[1])-1) > 1e-6 {
		t.Fatalf("nearest R(1,0) = %v, want 1", nearest[1])
	}
	want := float64(float32(64) / 255)
	if math.Abs(float64(bilinear[1])-want) > 1e-5 {
		t.Fatalf("bilinear R(1,0) = %v, want %v", bilinear[1], want)
	}
}

// planeAt reads channel ch of pixel (x, y) from a planar w×h tensor.
func planeAt(tensor []float32, w, h, ch, x, y int) float32 {
	return tensor[ch*w*h+y*w+x]
}

// A model input that is not square: the picture is fitted with one scale
// and the bars go on whichever axis has room left, the other having none.
func TestLetterboxTensorRect(t *testing.T) {
	const w, h = 1280, 736
	pic := color.RGBA{R: 255, G: 0, B: 51, A: 255}
	const bar = float32(114) / 255
	for _, c := range []struct {
		name       string
		srcW, srcH int
		// The picture's rectangle inside the 1280×736 input.
		x0, y0, x1, y1 int
	}{
		// 16:9 fills the width: 720 rows, 8 of bar above and below.
		{"16:9", 1920, 1080, 0, 8, 1280, 728},
		// 4:3 fills the height: 981 columns, 149 of bar left and 150 right.
		{"4:3", 1440, 1080, 149, 0, 1130, 736},
		// Vertical fills the height: 414 columns in the middle.
		{"9:16", 1080, 1920, 433, 0, 847, 736},
	} {
		src := image.NewRGBA(image.Rect(0, 0, c.srcW, c.srcH))
		fill(src, pic)
		for _, mode := range []ResizeMode{ResizeBilinear, ResizeNearest} {
			got := LetterboxTensorRect(src, w, h, 114, mode)
			if len(got) != 3*h*w {
				t.Fatalf("%s: %d values, want %d", c.name, len(got), 3*h*w)
			}
			bad := 0
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					want := [3]float32{bar, bar, bar}
					if x >= c.x0 && x < c.x1 && y >= c.y0 && y < c.y1 {
						want = [3]float32{1, 0, float32(51) / 255}
					}
					for ch := 0; ch < 3; ch++ {
						if planeAt(got, w, h, ch, x, y) != want[ch] {
							if bad == 0 {
								t.Errorf("%s, mode %d: pixel (%d, %d) channel %d = %v, want %v",
									c.name, mode, x, y, ch, planeAt(got, w, h, ch, x, y), want[ch])
							}
							bad++
						}
					}
				}
			}
			if bad > 0 {
				t.Errorf("%s, mode %d: %d values wrong", c.name, mode, bad)
			}
		}
	}
}

// Equal sides are the square letterbox, value for value.
func TestLetterboxTensorRect_SquareMatchesLetterboxTensor(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 20, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 20; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x * 12), G: uint8(y * 25), B: uint8(x + y), A: 255})
		}
	}
	for _, mode := range []ResizeMode{ResizeBilinear, ResizeNearest} {
		want := LetterboxTensor(src, 16, 114, mode)
		got := LetterboxTensorRect(src, 16, 16, 114, mode)
		if len(got) != len(want) {
			t.Fatalf("mode %d: %d values, want %d", mode, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("mode %d: tensor[%d] = %v, want %v", mode, i, got[i], want[i])
			}
		}
	}
}

// Rows and columns are not interchangeable: a picture with a different
// colour in each corner keeps them in place in an input taller than wide.
func TestLetterboxTensorRect_Orientation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 8))
	fill(src, color.RGBA{A: 255})
	src.SetRGBA(3, 0, color.RGBA{R: 255, A: 255}) // top right
	src.SetRGBA(0, 7, color.RGBA{G: 255, A: 255}) // bottom left
	const w, h = 6, 8
	got := LetterboxTensorRect(src, w, h, 114, ResizeNearest)
	// 4×8 into 6×8 is unscaled, one column of bar each side.
	if v := planeAt(got, w, h, 0, 4, 0); v != 1 {
		t.Errorf("top right R = %v, want 1", v)
	}
	if v := planeAt(got, w, h, 1, 1, 7); v != 1 {
		t.Errorf("bottom left G = %v, want 1", v)
	}
	if v := planeAt(got, w, h, 0, 0, 3); v != float32(114)/255 {
		t.Errorf("left bar = %v, want 114/255", v)
	}
}

// Packed RGB read in place gives the tensor its copy in an image.RGBA
// gives, in both sampling modes.
func TestRGBImage_LetterboxMatchesRGBA(t *testing.T) {
	const w, h = 37, 21
	rgb := make([]byte, w*h*3)
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{R: uint8(x * 7), G: uint8(y * 11), B: uint8(x*y + 3), A: 255}
			i := (y*w + x) * 3
			rgb[i], rgb[i+1], rgb[i+2] = c.R, c.G, c.B
			rgba.SetRGBA(x, y, c)
		}
	}
	src := rgbImage{pix: rgb, w: w, h: h}
	if src.Bounds() != rgba.Bounds() {
		t.Fatalf("bounds %v, want %v", src.Bounds(), rgba.Bounds())
	}
	for _, mode := range []ResizeMode{ResizeBilinear, ResizeNearest} {
		// Scaled up and down, into inputs wider and taller than the picture.
		for _, size := range [][2]int{{64, 48}, {16, 32}, {37, 21}} {
			want := LetterboxTensorRect(rgba, size[0], size[1], 114, mode)
			got := LetterboxTensorRect(src, size[0], size[1], 114, mode)
			if len(got) != len(want) {
				t.Fatalf("mode %d, %v: %d values, want %d", mode, size, len(got), len(want))
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("mode %d, %v: tensor[%d] = %v, want %v", mode, size, i, got[i], want[i])
				}
			}
		}
	}
	if c := src.At(-1, 0); c != (color.RGBA{}) {
		t.Errorf("a pixel outside the picture = %v, want transparent black", c)
	}
	if c := src.At(w, h-1); c != (color.RGBA{}) {
		t.Errorf("a pixel outside the picture = %v, want transparent black", c)
	}
}

func TestIntParam(t *testing.T) {
	for _, c := range []struct {
		v    any
		want int
	}{
		{1280.0, 1280}, {736, 736}, {int64(4), 4}, {0.0, 0}, {0, 0},
		{uint8(114), 114}, {int8(5), 5}, {int32(5), 5}, {uint(7), 7}, {uint64(9), 9}, {float32(640), 640},
	} {
		got, err := intParam(map[string]any{"k": c.v}, "k")
		if err != nil || got != c.want {
			t.Errorf("%v (%T): %d, %v, want %d", c.v, c.v, got, err, c.want)
		}
	}
	if got, err := intParam(map[string]any{}, "k"); err != nil || got != 0 {
		t.Errorf("missing key: %d, %v, want 0", got, err)
	}
	for _, v := range []any{-1.0, -1, 1.5, math.NaN(), math.Inf(1), 1e12, "1280", true, nil,
		int8(-1), float32(1.5), uint64(math.MaxUint64), int64(math.MinInt64), []int{1}} {
		if got, err := intParam(map[string]any{"k": v}, "k"); err == nil || !strings.HasPrefix(err.Error(), "k ") {
			t.Errorf("%v (%T): %d, %v, want an error naming the param", v, v, got, err)
		}
	}
}

func TestFloatParam(t *testing.T) {
	for _, c := range []struct {
		v    any
		want float64
	}{
		{30.0, 30}, {0.5, 0.5}, {60, 60}, {int64(4), 4}, {uint8(7), 7}, {float32(2.5), 2.5}, {0.0, 0}, {0, 0}, {1e12, 1e12},
	} {
		got, err := floatParam(map[string]any{"k": c.v}, "k")
		if err != nil || got != c.want {
			t.Errorf("%v (%T): %v, %v, want %v", c.v, c.v, got, err, c.want)
		}
	}
	if got, err := floatParam(map[string]any{}, "k"); err != nil || got != 0 {
		t.Errorf("missing key: %v, %v, want 0", got, err)
	}
	for _, v := range []any{-0.5, -1, int8(-1), math.NaN(), math.Inf(1), math.Inf(-1), "30", true, nil, []float64{1}} {
		if got, err := floatParam(map[string]any{"k": v}, "k"); err == nil || !strings.HasPrefix(err.Error(), "k ") {
			t.Errorf("%v (%T): %v, %v, want an error naming the param", v, v, got, err)
		}
	}
}

func TestSecondsParam(t *testing.T) {
	for _, c := range []struct {
		v    any
		want time.Duration
	}{
		{30.0, 30 * time.Second}, {0.5, 500 * time.Millisecond}, {60, time.Minute}, {uint8(2), 2 * time.Second}, {0, 0},
	} {
		got, err := secondsParam(map[string]any{"k": c.v}, "k")
		if err != nil || got != c.want {
			t.Errorf("%v (%T): %v, %v, want %v", c.v, c.v, got, err, c.want)
		}
	}
	if got, err := secondsParam(map[string]any{}, "k"); err != nil || got != 0 {
		t.Errorf("missing key: %v, %v, want 0", got, err)
	}
	// The longest duration is just under 2^63 ns; the float64 nearest that
	// many seconds rounds up to 2^63 ns, which does not fit.
	limit := math.MaxInt64 / float64(time.Second)
	if got, err := secondsParam(map[string]any{"k": math.Nextafter(limit, 0)}, "k"); err != nil || got <= 0 {
		t.Errorf("just under the limit: %v, %v, want a positive duration", got, err)
	}
	// 1e-10 s is a positive time that rounds to no time at all.
	for _, v := range []any{-1.0, -1, 1e12, limit, 1e-10, math.NaN(), math.Inf(1), "30", true} {
		if got, err := secondsParam(map[string]any{"k": v}, "k"); err == nil || !strings.HasPrefix(err.Error(), "k ") {
			t.Errorf("%v (%T): %v, %v, want an error naming the param", v, v, got, err)
		}
	}
}

func TestListValue(t *testing.T) {
	for _, c := range []struct {
		v    any
		want []any
	}{
		{[]any{1.0, "a"}, []any{1.0, "a"}}, {[]int{1, 2}, []any{1, 2}}, {[2]float64{1, 2}, []any{1.0, 2.0}},
		{[]string{"a"}, []any{"a"}}, {[]any{}, []any{}}, {[]int(nil), []any{}},
	} {
		got, ok := listValue(c.v)
		if !ok || len(got) != len(c.want) {
			t.Errorf("%T %v: got %v, %v, want %v", c.v, c.v, got, ok, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%T %v: entry %d is %v (%T), want %v (%T)", c.v, c.v, i, got[i], got[i], c.want[i], c.want[i])
			}
		}
	}
	for _, v := range []any{nil, 1, "ab", map[string]any{}, true} {
		if got, ok := listValue(v); ok {
			t.Errorf("%T %v: read as the list %v", v, v, got)
		}
	}
}

// int64Value reads a Go integer exactly, where a pass through float64
// would round one above 2^53, and refuses what an int64 cannot hold.
func TestInt64Value(t *testing.T) {
	const big = int64(1)<<60 + 1
	for v, want := range map[any]int64{
		0: 0, 7: 7, 7.0: 7, uint8(7): 7, float32(7): 7, big: big, uint64(big): big,
		int64(math.MaxInt64): math.MaxInt64, uint64(math.MaxInt64): math.MaxInt64,
		float64(1 << 62): 1 << 62,
	} {
		if got, err := int64Value(v, "n"); err != nil || got != want {
			t.Errorf("%T %v: %d, %v, want %d", v, v, got, err, want)
		}
	}
	for v, want := range map[any]string{
		-1:                        "n -1 is not a whole number of 0 or more",
		int64(math.MinInt64):      "is not a whole number of 0 or more",
		-0.5:                      "is not a whole number of 0 or more",
		1.5:                       "is not a whole number of 0 or more",
		uint64(math.MaxInt64) + 1: "is too large",
		float64(math.MaxInt64):    "is too large",
		1e300:                     "is too large",
		math.NaN():                "is not a finite number",
		math.Inf(-1):              "is not a finite number",
		"7":                       "n 7 is not a number",
		true:                      "is not a number",
	} {
		if got, err := int64Value(v, "n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%T %v: %d, %v, want an error holding %q", v, v, got, err, want)
		}
	}
	if _, err := int64Value(nil, "n"); err == nil {
		t.Error("nil: no error")
	}
	// intValue stops at an int32 and says why.
	if _, err := intValue(int64(math.MaxInt32)+1, "n"); err == nil || !strings.Contains(err.Error(), "is too large") {
		t.Errorf("intValue above int32: %v", err)
	}
	if got, err := intValue(math.MaxInt32, "n"); err != nil || got != math.MaxInt32 {
		t.Errorf("intValue at int32 max: %d, %v", got, err)
	}
}
