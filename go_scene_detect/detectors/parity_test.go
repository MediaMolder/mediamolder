package detectors

// Regression tests for behaviours that differed from PySceneDetect. Each
// case states what PySceneDetect does and fails on the earlier port.

import (
	"math"
	"testing"

	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
)

const parityW, parityH = 16, 8

// solidBGR returns a frame filled with one colour.
func solidBGR(b, g, r byte) *psd.FrameData {
	bgr := make([]byte, parityW*parityH*3)
	for i := 0; i < len(bgr); i += 3 {
		bgr[i], bgr[i+1], bgr[i+2] = b, g, r
	}
	return &psd.FrameData{Width: parityW, Height: parityH, BGR: bgr}
}

func grey(v byte) *psd.FrameData { return solidBGR(v, v, v) }

// runCuts feeds frames[i] as frame i and returns the frame numbers of all
// cuts, including those from PostProcess.
func runCuts(t *testing.T, d psd.SceneDetector, frames []*psd.FrameData) []int64 {
	t.Helper()
	var cuts []int64
	for i, f := range frames {
		got, err := d.ProcessFrame(makeTC(int64(i)), f)
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		for _, c := range got {
			cuts = append(cuts, c.FrameNum())
		}
	}
	got, err := d.PostProcess(makeTC(int64(len(frames) - 1)))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range got {
		cuts = append(cuts, c.FrameNum())
	}
	return cuts
}

func sameCuts(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// levels builds a clip from (grey level, frame count) runs.
func levels(runs ...int) []*psd.FrameData {
	var frames []*psd.FrameData
	for i := 0; i+1 < len(runs); i += 2 {
		for n := 0; n < runs[i+1]; n++ {
			frames = append(frames, grey(byte(runs[i])))
		}
	}
	return frames
}

// The first frame goes through the flash filter, so min_scene_len counts from
// frame 0 and a cut exactly min_scene_len frames in is kept.
func TestContentDetector_CutExactlyMinSceneLenIn(t *testing.T) {
	for _, mode := range []psd.FlashFilterMode{psd.FlashFilterModeMerge, psd.FlashFilterModeSuppress} {
		d, err := NewContentDetector(27, 15, DefaultContentWeights, 0, mode)
		if err != nil {
			t.Fatal(err)
		}
		if got := runCuts(t, d, levels(0, 15, 255, 10)); !sameCuts(got, []int64{15}) {
			t.Errorf("mode %d: cuts = %v, want [15]", mode, got)
		}
		d, _ = NewContentDetector(27, 15, DefaultContentWeights, 0, mode)
		if got := runCuts(t, d, levels(0, 14, 255, 10)); len(got) != 0 {
			t.Errorf("mode %d: cut 14 frames in should be dropped, got %v", mode, got)
		}
	}
}

func TestContentDetector_FirstFrameScoresZero(t *testing.T) {
	// A threshold of 0 is met by the first frame's score of 0.0.
	d, _ := NewContentDetector(0, 0, DefaultContentWeights, 0, psd.FlashFilterModeMerge)
	if got := runCuts(t, d, levels(10, 2)); !sameCuts(got, []int64{0, 1}) {
		t.Errorf("cuts = %v, want [0 1]", got)
	}
}

func TestContentDetector_RejectsBadKernelSize(t *testing.T) {
	for _, k := range []int{-1, 1, 2, 4, 6} {
		if _, err := NewContentDetector(27, 15, DefaultContentWeights, k, psd.FlashFilterModeMerge); err == nil {
			t.Errorf("kernel_size %d: expected an error", k)
		}
	}
	for _, k := range []int{0, 3, 5, 7} {
		if _, err := NewContentDetector(27, 15, DefaultContentWeights, k, psd.FlashFilterModeMerge); err != nil {
			t.Errorf("kernel_size %d: %v", k, err)
		}
	}
}

func TestContentDetector_RejectsBadWeights(t *testing.T) {
	bad := []ContentWeights{
		{},             // all zero: the score would be 0/0
		{DeltaLum: -1}, // negative
		{DeltaHue: math.NaN(), DeltaLum: 1},
		{DeltaSat: math.Inf(1)},
	}
	for _, w := range bad {
		if _, err := NewContentDetector(27, 15, w, 0, psd.FlashFilterModeMerge); err == nil {
			t.Errorf("weights %+v: expected an error", w)
		}
		if _, err := NewAdaptiveDetector(3, 15, 2, 15, w, false, 0); err == nil {
			t.Errorf("adaptive, weights %+v: expected an error", w)
		}
	}
	// luma_only overrides the weights, so it also overrides bad ones.
	if _, err := NewAdaptiveDetector(3, 15, 2, 15, ContentWeights{}, true, 0); err != nil {
		t.Errorf("luma_only with zero weights: %v", err)
	}
}

// With a StatsManager attached, edges are computed and delta_edges recorded
// even though its weight is zero; the score itself is unaffected.
func TestContentDetector_StatsRecordEdgesAtZeroWeight(t *testing.T) {
	half := grey(0)
	for y := 0; y < parityH; y++ {
		for x := parityW / 2; x < parityW; x++ {
			i := (y*parityW + x) * 3
			half.BGR[i], half.BGR[i+1], half.BGR[i+2] = 255, 255, 255
		}
	}
	stats := psd.NewStatsManager(25)
	d, _ := NewContentDetector(27, 0, DefaultContentWeights, 3, psd.FlashFilterModeMerge)
	d.SetStats(stats)
	plain, _ := NewContentDetector(27, 0, DefaultContentWeights, 3, psd.FlashFilterModeMerge)
	for i, f := range []*psd.FrameData{grey(0), half} {
		if _, err := d.ProcessFrame(makeTC(int64(i)), f); err != nil {
			t.Fatal(err)
		}
		if _, err := plain.ProcessFrame(makeTC(int64(i)), f); err != nil {
			t.Fatal(err)
		}
	}
	if stats.MetricsExist(0, []string{"content_val"}) {
		t.Error("the first frame has no metrics in PySceneDetect")
	}
	m := stats.GetMetrics(1, []string{"delta_edges", "content_val"})
	if m[0] <= 0 {
		t.Errorf("delta_edges = %v, want > 0", m[0])
	}
	if m[1] != plain.Score() {
		t.Errorf("content_val with stats %v != without %v", m[1], plain.Score())
	}
}

// min_scene_len is measured from the previous cut to the target frame, which
// is window_width frames behind the newest frame.
func TestAdaptiveDetector_MinSceneLenMeasuredToTarget(t *testing.T) {
	newDet := func() *AdaptiveDetector {
		d, err := NewAdaptiveDetector(3, 15, 2, 15, DefaultContentWeights, false, 0)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	// Cuts at 20 and 33: 13 frames apart, so the second is dropped.
	if got := runCuts(t, newDet(), levels(0, 20, 200, 13, 0, 10)); !sameCuts(got, []int64{20}) {
		t.Errorf("13 apart: cuts = %v, want [20]", got)
	}
	// 15 apart is allowed.
	if got := runCuts(t, newDet(), levels(0, 20, 200, 15, 0, 10)); !sameCuts(got, []int64{20, 35}) {
		t.Errorf("15 apart: cuts = %v, want [20 35]", got)
	}
}

// Frame 0 is buffered with a score of 0.0 and sets the reference for
// min_scene_len, so frame 1 can be a target and a cut 15 frames in is kept.
func TestAdaptiveDetector_FirstFrameIsBuffered(t *testing.T) {
	d, _ := NewAdaptiveDetector(3, 0, 1, 15, DefaultContentWeights, false, 0)
	if got := runCuts(t, d, levels(0, 1, 200, 5)); !sameCuts(got, []int64{1}) {
		t.Errorf("cuts = %v, want [1]", got)
	}
	d, _ = NewAdaptiveDetector(3, 15, 2, 15, DefaultContentWeights, false, 0)
	if got := runCuts(t, d, levels(0, 15, 200, 5)); !sameCuts(got, []int64{15}) {
		t.Errorf("cuts = %v, want [15]", got)
	}
	d, _ = NewAdaptiveDetector(3, 15, 2, 15, DefaultContentWeights, false, 0)
	if got := runCuts(t, d, levels(0, 14, 200, 5)); len(got) != 0 {
		t.Errorf("cut 14 frames in should be dropped, got %v", got)
	}
}

// luma_only replaces the weights: a change of colour at constant brightness
// is invisible to it.
func TestAdaptiveDetector_LumaOnlyReplacesWeights(t *testing.T) {
	var frames []*psd.FrameData
	for i := 0; i < 20; i++ {
		if i < 10 {
			frames = append(frames, solidBGR(0, 0, 200)) // red, V=200
		} else {
			frames = append(frames, solidBGR(0, 200, 0)) // green, V=200
		}
	}
	colour, _ := NewAdaptiveDetector(3, 0, 2, 15, DefaultContentWeights, false, 0)
	if got := runCuts(t, colour, frames); !sameCuts(got, []int64{10}) {
		t.Fatalf("default weights: cuts = %v, want [10]", got)
	}
	luma, _ := NewAdaptiveDetector(3, 0, 2, 15, DefaultContentWeights, true, 0)
	if got := runCuts(t, luma, frames); len(got) != 0 {
		t.Errorf("luma_only: cuts = %v, want none", got)
	}
}

func thresholdDet(t *testing.T, threshold float64, minSceneLen any, bias float64,
	final bool, method ThresholdMethod, minOut any) *ThresholdDetector {
	t.Helper()
	d, err := NewThresholdDetector(threshold, minSceneLen, bias, final, method, minOut)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The split position uses Python's round, which sends a half to the even
// number: a 5-frame fade with no bias is cut 2 frames in, not 3.
func TestThresholdDetector_SplitRoundsHalfToEven(t *testing.T) {
	cases := []struct {
		dark int
		want int64
	}{
		{5, 12}, // 10 + round(2.5) = 12
		{3, 12}, // 10 + round(1.5) = 12
		{7, 14}, // 10 + round(3.5) = 14
		{4, 12}, // 10 + 2
	}
	for _, c := range cases {
		d := thresholdDet(t, 12, 0, 0, false, ThresholdMethodFloor, 0)
		if got := runCuts(t, d, levels(100, 10, 0, c.dark, 100, 5)); !sameCuts(got, []int64{c.want}) {
			t.Errorf("%d dark frames: cuts = %v, want [%d]", c.dark, got, c.want)
		}
	}
}

// A fade-out shorter than min_out_length is ignored.
func TestThresholdDetector_MinOutLength(t *testing.T) {
	clip := levels(100, 10, 0, 4, 100, 10, 0, 8, 100, 5)
	// Fade-outs of 4 frames (10–14) and 8 frames (24–32).
	cases := []struct {
		minOut any
		want   []int64
	}{
		{0, []int64{12, 28}},
		{4, []int64{12, 28}},
		{5, []int64{28}},
		{"8", []int64{28}},
		{9, nil},
		{0.2, []int64{28}},      // 5 frames at 25 fps
		{0.16, []int64{12, 28}}, // exactly 4 frames
	}
	for _, c := range cases {
		d := thresholdDet(t, 12, 0, 0, false, ThresholdMethodFloor, c.minOut)
		if got := runCuts(t, d, clip); !sameCuts(got, c.want) {
			t.Errorf("min_out_length %v: cuts = %v, want %v", c.minOut, got, c.want)
		}
	}
}

func TestThresholdDetector_RejectsNegativeMinOutLength(t *testing.T) {
	for _, v := range []any{-1, -0.5} {
		if _, err := NewThresholdDetector(12, 0, 0, false, ThresholdMethodFloor, v); err == nil {
			t.Errorf("min_out_length %v: expected an error", v)
		}
	}
}

// The final scene needs the fade-out, counting the last frame, to meet
// min_out_length.
func TestThresholdDetector_FinalSceneMinOutLength(t *testing.T) {
	clip := levels(100, 10, 0, 4) // fade-out at 10, last frame 13
	for _, c := range []struct {
		minOut int
		want   []int64
	}{{4, []int64{10}}, {5, nil}} {
		d := thresholdDet(t, 12, 0, 0, true, ThresholdMethodFloor, c.minOut)
		if got := runCuts(t, d, clip); !sameCuts(got, c.want) {
			t.Errorf("min_out_length %d: cuts = %v, want %v", c.minOut, got, c.want)
		}
	}
}

// With the ceiling method the first frame is faded out when it is at or above
// the threshold.
func TestThresholdDetector_CeilingFirstFrame(t *testing.T) {
	// Starts bright (faded out for ceiling), then goes dark: a fade-in at 5.
	d := thresholdDet(t, 200, 0, 1, false, ThresholdMethodCeiling, 0)
	if got := runCuts(t, d, levels(250, 5, 50, 5)); !sameCuts(got, []int64{5}) {
		t.Errorf("cuts = %v, want [5]", got)
	}
	// Starts dark (faded in): going bright is a fade-out, no cut yet.
	d = thresholdDet(t, 200, 0, 1, false, ThresholdMethodCeiling, 0)
	if got := runCuts(t, d, levels(50, 5, 250, 5)); len(got) != 0 {
		t.Errorf("cuts = %v, want none", got)
	}
}

// The threshold is stored as an integer: 12.9 behaves as 12.
func TestThresholdDetector_ThresholdTruncated(t *testing.T) {
	// Grey level 12 is not below int(12.9) = 12, so nothing fades out.
	d := thresholdDet(t, 12.9, 0, 0, false, ThresholdMethodFloor, 0)
	if got := runCuts(t, d, levels(100, 5, 12, 5, 100, 5)); len(got) != 0 {
		t.Errorf("cuts = %v, want none", got)
	}
	d = thresholdDet(t, 12.9, 0, 0, false, ThresholdMethodFloor, 0)
	if got := runCuts(t, d, levels(100, 5, 11, 4, 100, 5)); !sameCuts(got, []int64{7}) {
		t.Errorf("cuts = %v, want [7]", got)
	}
}

// OpenCV's correlation is 1 when a histogram has no variance, so frames that
// cannot be told apart by their histograms are not a cut.
func TestHistogramDetector_ZeroVarianceIsNotACut(t *testing.T) {
	d, err := NewHistogramDetector(0.2, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := runCuts(t, d, levels(0, 3, 255, 3)); len(got) != 0 {
		t.Errorf("cuts = %v, want none", got)
	}
	if d.LastHistDiff() != 1 {
		t.Errorf("hist_diff = %v, want 1", d.LastHistDiff())
	}
}

func TestHistogramDetector_CutAndMinSceneLen(t *testing.T) {
	d, _ := NewHistogramDetector(0.2, 128, 15)
	if got := runCuts(t, d, levels(10, 15, 200, 14, 10, 15)); !sameCuts(got, []int64{15}) {
		t.Errorf("cuts = %v, want [15]", got)
	}
}

// A length in seconds is compared as time: 0.5 s at 25 fps needs 13 frames.
func TestDetectors_MinSceneLenInSeconds(t *testing.T) {
	for _, c := range []struct {
		first int
		want  []int64
	}{{12, nil}, {13, []int64{13}}} {
		clip := levels(10, c.first, 200, 5)
		hist, _ := NewHistogramDetector(0.2, 128, 0.5)
		if got := runCuts(t, hist, clip); !sameCuts(got, c.want) {
			t.Errorf("histogram, cut at %d: got %v, want %v", c.first, got, c.want)
		}
		hash, _ := NewHashDetector(0.35, "0.5s", 8, 2)
		// The hash of a flat frame is all zero bits, so use a pattern.
		pattern := levels(10, c.first)
		for i := 0; i < 5; i++ {
			f := grey(10)
			for p := 0; p < parityW*parityH; p += 3 {
				f.BGR[p*3], f.BGR[p*3+1], f.BGR[p*3+2] = 255, 255, 255
			}
			pattern = append(pattern, f)
		}
		if got := runCuts(t, hash, pattern); !sameCuts(got, c.want) {
			t.Errorf("hash, cut at %d: got %v, want %v", c.first, got, c.want)
		}
		content, _ := NewContentDetector(27, 0.5, DefaultContentWeights, 0, psd.FlashFilterModeSuppress)
		if got := runCuts(t, content, clip); !sameCuts(got, c.want) {
			t.Errorf("content, cut at %d: got %v, want %v", c.first, got, c.want)
		}
	}
}

func TestResolveMinSceneLen(t *testing.T) {
	for _, c := range []struct {
		in   any
		want int64
	}{{15, 15}, {"15", 15}, {0.6, 15}, {"0.6s", 15}, {nil, 0}} {
		got, err := ResolveMinSceneLen(c.in, 25)
		if err != nil || got != c.want {
			t.Errorf("ResolveMinSceneLen(%v) = %d, %v; want %d", c.in, got, err, c.want)
		}
	}
}
