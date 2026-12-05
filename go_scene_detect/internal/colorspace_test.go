package imgmath

import (
	"math"
	"testing"
)

func hsv1(b, g, r byte, k HSVKernel) (h, s, v byte) {
	// Width 8 so the Carotene kernel takes its vector path.
	bgr := make([]byte, 8*3)
	for i := 0; i < 8; i++ {
		bgr[i*3], bgr[i*3+1], bgr[i*3+2] = b, g, r
	}
	H, S, V := BGRToHSVPlanesKernel(bgr, 8, 1, k)
	return H[0], S[0], V[0]
}

func TestBGRToHSVPlanes_KnownColours(t *testing.T) {
	cases := []struct {
		name    string
		b, g, r byte
		h, s, v byte
	}{
		{"black", 0, 0, 0, 0, 0, 0},
		{"white", 255, 255, 255, 0, 0, 255},
		{"red", 0, 0, 255, 0, 255, 255},
		{"green", 0, 255, 0, 60, 255, 255},
		{"blue", 255, 0, 0, 120, 255, 255},
		{"grey", 128, 128, 128, 0, 0, 128},
		// Hue just below the wrap point: OpenCV's integer division yields
		// 0 where the floating-point formula rounds 359.x°/2 up to 180.
		{"red, hint of blue", 1, 0, 255, 0, 255, 255},
	}
	for _, c := range cases {
		for _, k := range []HSVKernel{HSVGeneric, HSVCarotene} {
			h, s, v := hsv1(c.b, c.g, c.r, k)
			if h != c.h || s != c.s || v != c.v {
				t.Errorf("%s (kernel %d): HSV = (%d,%d,%d), want (%d,%d,%d)",
					c.name, k, h, s, v, c.h, c.s, c.v)
			}
		}
	}
}

func TestBGRToHSVPlanes_OutputLength(t *testing.T) {
	H, S, V := BGRToHSVPlanes(make([]byte, 5*3*3), 5, 3)
	if len(H) != 15 || len(S) != 15 || len(V) != 15 {
		t.Errorf("plane lengths = %d %d %d, want 15", len(H), len(S), len(V))
	}
}

func TestBGRToLumaAndGray_KnownColours(t *testing.T) {
	cases := []struct {
		b, g, r   byte
		yuv, gray byte
	}{
		{0, 0, 0, 0, 0},
		{255, 255, 255, 255, 255},
		{255, 0, 0, 29, 29},
		{0, 255, 0, 150, 150},
		{0, 0, 255, 76, 76},
	}
	for _, c := range cases {
		bgr := []byte{c.b, c.g, c.r}
		if got := BGRToLuma(bgr, 1, 1)[0]; got != c.yuv {
			t.Errorf("BGRToLuma(%d,%d,%d) = %d, want %d", c.b, c.g, c.r, got, c.yuv)
		}
		if got := BGRToGray(bgr, 1, 1)[0]; got != c.gray {
			t.Errorf("BGRToGray(%d,%d,%d) = %d, want %d", c.b, c.g, c.r, got, c.gray)
		}
	}
}

// The floating-point formulas the port used before it followed OpenCV's
// integer arithmetic. They are kept here only as a yardstick: an audit ran
// them against OpenCV 5.0.0 (an AArch64 build) over every 8-bit colour and
// recorded how many colours disagreed, so reproducing those counts ties the
// integer code below to real OpenCV output without needing OpenCV.
func floatHSV(b, g, r float64) (h, s byte) {
	vMax := math.Max(b, math.Max(g, r))
	delta := vMax - math.Min(b, math.Min(g, r))
	if vMax != 0 {
		s = byte(math.Round(delta / vMax * 255))
	}
	var deg float64
	if delta != 0 {
		switch vMax {
		case r:
			deg = 60 * math.Mod((g-b)/delta, 6)
		case g:
			deg = 60 * ((b-r)/delta + 2)
		default:
			deg = 60 * ((r-g)/delta + 4)
		}
		if deg < 0 {
			deg += 360
		}
	}
	return byte(math.Round(deg / 2)), s
}

func floatLuma(b, g, r float64) byte {
	// Explicit conversions keep the sum unfused, as the audit computed it.
	y := float64(0.114*b) + float64(0.587*g)
	return byte(math.Round(y + float64(0.299*r)))
}

func TestColourConversions_ReproduceOpenCVAuditCounts(t *testing.T) {
	if testing.Short() {
		t.Skip("exhaustive over 2^24 colours")
	}
	const side = 4096 // multiple of 8: Carotene vectorises every pixel
	const n = side * side
	bgr := make([]byte, n*3)
	for i := 0; i < n; i++ {
		bgr[i*3], bgr[i*3+1], bgr[i*3+2] = byte(i), byte(i>>8), byte(i>>16)
	}
	gH, gS, gV := BGRToHSVPlanesKernel(bgr, side, side, HSVGeneric)
	cH, cS, cV := BGRToHSVPlanesKernel(bgr, side, side, HSVCarotene)
	yuv := BGRToLuma(bgr, side, side)
	gray := BGRToGray(bgr, side, side)

	var hueDiff, hue180, hueMax, satDiffARM, satDiffGeneric, satMax int
	var valDiff, kernelHue, kernelSat, kernelSatMax, yuvDiff, grayDiff int
	for i := 0; i < n; i++ {
		b, g, r := float64(bgr[i*3]), float64(bgr[i*3+1]), float64(bgr[i*3+2])
		fh, fs := floatHSV(b, g, r)
		fy := floatLuma(b, g, r)

		if fh != cH[i] {
			hueDiff++
			hueMax = max(hueMax, absInt(int(fh)-int(cH[i])))
		}
		if fh == 180 {
			hue180++
			if cH[i] != 0 && cH[i] != 179 {
				t.Fatalf("colour %#06x: float hue 180 but OpenCV hue %d", i, cH[i])
			}
		}
		if fs != cS[i] {
			satDiffARM++
			satMax = max(satMax, absInt(int(fs)-int(cS[i])))
		}
		if fs != gS[i] {
			satDiffGeneric++
		}
		if byte(math.Max(b, math.Max(g, r))) != cV[i] || cV[i] != gV[i] {
			valDiff++
		}
		if gH[i] != cH[i] {
			kernelHue++
		}
		if gS[i] != cS[i] {
			kernelSat++
			kernelSatMax = max(kernelSatMax, absInt(int(gS[i])-int(cS[i])))
		}
		if gH[i] > 179 {
			t.Fatalf("colour %#06x: hue %d out of range", i, gH[i])
		}
		if fy != yuv[i] {
			yuvDiff++
		}
		if fy != gray[i] {
			grayDiff++
		}
	}

	check := func(name string, got, want int) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}
	// Counts recorded by the audit against OpenCV 5.0.0.
	check("hue: colours differing from the float formula", hueDiff, 314045)
	check("hue: largest difference", hueMax, 180)
	check("hue: colours the float formula puts at 180", hue180, 31684)
	check("saturation (AArch64 kernel): colours differing", satDiffARM, 122820)
	check("saturation: largest difference", satMax, 1)
	check("value: colours differing", valDiff, 0)
	check("BGR2YUV luma: colours differing", yuvDiff, 30571)
	check("BGR2GRAY: colours differing", grayDiff, 21147)
	// How the two OpenCV kernels relate to each other.
	check("saturation (generic kernel): colours differing", satDiffGeneric, 123450)
	check("kernels: hue differences", kernelHue, 0)
	check("kernels: saturation differences", kernelSat, 6582)
	check("kernels: largest saturation difference", kernelSatMax, 1)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Carotene finishes each row with a scalar loop; those pixels must still be
// valid HSV and agree with the vector path on plain colours.
func TestBGRToHSVPlanes_CaroteneRowTail(t *testing.T) {
	const w, h = 13, 2 // 8 vector pixels + 5 scalar per row
	bgr := make([]byte, w*h*3)
	for i := 0; i < w*h; i++ {
		bgr[i*3], bgr[i*3+1], bgr[i*3+2] = 40, 200, 90
	}
	H, S, V := BGRToHSVPlanesKernel(bgr, w, h, HSVCarotene)
	for i := 1; i < w*h; i++ {
		if H[i] != H[0] || S[i] != S[0] || V[i] != V[0] {
			t.Fatalf("pixel %d: (%d,%d,%d) != pixel 0 (%d,%d,%d)", i, H[i], S[i], V[i], H[0], S[0], V[0])
		}
	}
	gH, gS, _ := BGRToHSVPlanes(bgr, w, h)
	if H[0] != gH[0] || absInt(int(S[0])-int(gS[0])) > 1 {
		t.Errorf("Carotene (%d,%d) far from generic (%d,%d)", H[0], S[0], gH[0], gS[0])
	}
}
