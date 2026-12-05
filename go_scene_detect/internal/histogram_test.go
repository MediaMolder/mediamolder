package imgmath

import (
	"math"
	"testing"
)

func TestCalcHist_Bins(t *testing.T) {
	// 128 bins: values 2k and 2k+1 share bin k.
	h := CalcHist([]byte{0, 1, 2, 255}, 128)
	if len(h) != 128 {
		t.Fatalf("len = %d", len(h))
	}
	// Counts {2, 1, ..., 1}: L2 norm = sqrt(4+1+1).
	norm := float32(1 / math.Sqrt(6))
	if h[0] != 2*norm || h[1] != norm || h[127] != norm {
		t.Errorf("got h[0]=%v h[1]=%v h[127]=%v, want %v %v %v", h[0], h[1], h[127], 2*norm, norm, norm)
	}
}

func TestCalcHist_UnitL2Norm(t *testing.T) {
	gray := make([]byte, 1000)
	for i := range gray {
		gray[i] = byte(i * 7)
	}
	var sum float64
	for _, v := range CalcHist(gray, 256) {
		sum += float64(v) * float64(v)
	}
	if math.Abs(sum-1) > 1e-6 {
		t.Errorf("sum of squares = %v, want 1", sum)
	}
}

func TestCalcHist_Empty(t *testing.T) {
	for _, v := range CalcHist(nil, 16) {
		if v != 0 {
			t.Fatal("non-zero bin for empty input")
		}
	}
}

func TestCompareHistCorrel_Identical(t *testing.T) {
	h := CalcHist([]byte{1, 2, 2, 3, 3, 3, 200}, 64)
	if got := CompareHistCorrel(h, h); math.Abs(got-1) > 1e-12 {
		t.Errorf("identical = %v, want 1", got)
	}
}

func TestCompareHistCorrel_Disjoint(t *testing.T) {
	a := CalcHist([]byte{0, 0, 0}, 4)
	b := CalcHist([]byte{255, 255, 255}, 4)
	// One-hot vectors in different bins: correlation −1/(N−1).
	if got := CompareHistCorrel(a, b); math.Abs(got-(-1.0/3)) > 1e-12 {
		t.Errorf("disjoint = %v, want -1/3", got)
	}
}

// OpenCV returns 1 when either histogram has no variance; a detector must not
// read two flat histograms as a scene change.
func TestCompareHistCorrel_FlatIsOne(t *testing.T) {
	flat := []float32{0.5, 0.5, 0.5, 0.5}
	if got := CompareHistCorrel(flat, flat); got != 1 {
		t.Errorf("flat = %v, want 1", got)
	}
}

func TestCompareHistCorrel_BadInput(t *testing.T) {
	if got := CompareHistCorrel([]float32{1}, []float32{1, 2}); got != 0 {
		t.Errorf("length mismatch = %v, want 0", got)
	}
	if got := CompareHistCorrel(nil, nil); got != 0 {
		t.Errorf("empty = %v, want 0", got)
	}
}

// A bin count below one has no histogram; it must not reach make().
func TestCalcHist_NoBins(t *testing.T) {
	gray := []byte{0, 1, 2, 255}
	for _, bins := range []int{0, -1, math.MinInt} {
		if h := CalcHist(gray, bins); len(h) != 0 {
			t.Errorf("bins=%d: got %d bins, want none", bins, len(h))
		}
	}
}
