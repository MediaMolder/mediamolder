// Copyright (C) 2025-2026 MediaMolder contributors.
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"bytes"
	"encoding/csv"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/MediaMolder/MediaMolder/av"
	"github.com/MediaMolder/MediaMolder/lookahead"
)

func TestTransitionMetadata_HardCut_NoDissolveFrames(t *testing.T) {
	p := &SceneChangeMC{frameRate: 25}
	tr := lookahead.SceneTransition{
		Type:       lookahead.TransitionHardCut,
		StartFrame: 10,
		EndFrame:   10,
		Score:      0.8,
	}
	m := p.transitionMetadata(tr)
	if _, ok := m.Custom["dissolve_frames"]; ok {
		t.Fatal("dissolve_frames must be absent for hard cuts")
	}
	if m.Custom["transition_type"] != "hard_cut" {
		t.Fatalf("unexpected transition_type: %v", m.Custom["transition_type"])
	}
}

func TestTransitionMetadata_Dissolve_HasDissolveFrames(t *testing.T) {
	p := &SceneChangeMC{frameRate: 25}
	// StartFrame=100: last unblended frame before dissolve
	// EndFrame=136: first unblended frame after dissolve (35 blended frames in between)
	// dissolve_frames = 136 - 100 + 1 = 37 (inclusive of both unblended endpoints)
	tr := lookahead.SceneTransition{
		Type:       lookahead.TransitionDissolve,
		StartFrame: 100,
		EndFrame:   136,
		Score:      0.61,
	}
	m := p.transitionMetadata(tr)
	v, ok := m.Custom["dissolve_frames"]
	if !ok {
		t.Fatal("dissolve_frames must be present for dissolves")
	}
	if v.(int) != 37 {
		t.Fatalf("dissolve_frames: want 37, got %v", v)
	}
	if m.Custom["frame_index"] != 100 {
		t.Fatalf("frame_index: want 100, got %v", m.Custom["frame_index"])
	}
}

func TestTransitionMetadata_Fade_HasDissolveFrames(t *testing.T) {
	p := &SceneChangeMC{frameRate: 25}
	// StartFrame=50: last unblended frame before fade
	// EndFrame=74: first unblended frame after fade (23 blended frames in between)
	// dissolve_frames = 74 - 50 + 1 = 25 (inclusive of both unblended endpoints)
	tr := lookahead.SceneTransition{
		Type:       lookahead.TransitionFadeOut,
		StartFrame: 50,
		EndFrame:   74,
		Score:      0.55,
	}
	m := p.transitionMetadata(tr)
	v, ok := m.Custom["dissolve_frames"]
	if !ok {
		t.Fatal("dissolve_frames must be present for fades")
	}
	if v.(int) != 25 {
		t.Fatalf("dissolve_frames: want 25, got %v", v)
	}
}

func TestSceneChangeMC_LookbackFrames(t *testing.T) {
	p := &SceneChangeMC{}
	if err := p.Init(nil); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	// After removal of streaming mode, scene_change_mc is batch-only.
	// LookbackFrames always returns 0 (no low-latency emission for IDR forcing).
	if got := p.LookbackFrames(); got != 0 {
		t.Fatalf("LookbackFrames: want 0, got %d", got)
	}

	p2 := &SceneChangeMC{}
	if err := p2.Init(map[string]any{"min_scene_len": 30, "coarse_prediction_distance": 8}); err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if got := p2.LookbackFrames(); got != 0 {
		t.Fatalf("LookbackFrames (with new params): want 0, got %d", got)
	}
}

func TestSceneChangeMC_ImplementsFrameLookahead(t *testing.T) {
	var _ interface{ LookbackFrames() int } = (*SceneChangeMC)(nil)
}

func TestWriteCostMatrixCSV_EnergyColumn(t *testing.T) {
	sc, err := lookahead.NewLookaheadScannerWithLags([]int{1})
	if err != nil {
		t.Fatal(err)
	}
	const w, h = 64, 48
	luma := make([]byte, w*h)
	for i := range luma {
		luma[i] = byte(i*37 + 11)
	}
	for i := 0; i < 3; i++ {
		if err := sc.AddFrame(luma, w, h, w); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	p := &SceneChangeMC{scanner: sc}
	p.costCSV = csv.NewWriter(&buf)
	p.writeCostMatrixCSV()
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("csv: %v rows=%d", err, len(rows))
	}
	col := map[string]int{}
	for c, name := range rows[0] {
		col[name] = c
	}
	for _, name := range []string{"intra_cost", "avg_luma", "avg_u", "avg_v", "energy"} {
		if _, ok := col[name]; !ok {
			t.Fatalf("header missing %q: %v", name, rows[0])
		}
	}
	if v, err := strconv.ParseFloat(rows[1][col["energy"]], 64); err != nil || v <= 0 {
		t.Errorf("energy value %q, want > 0", rows[1][col["energy"]])
	}
}

// bgrMeanUV: grey has centred chroma; pure primaries land on the BT.601
// corners (blue: U max; red: V max). The mean over a half-blue/half-grey
// frame is the midpoint, because the transform is linear in the means.
func TestBGRMeanUV(t *testing.T) {
	grey := bytesRepeat([]byte{128, 128, 128}, 64)
	if u, v := bgrMeanUV(grey, 64); abs(int(u+0.5)-128) > 0 || abs(int(v+0.5)-128) > 0 {
		t.Errorf("grey: U=%.1f V=%.1f, want 128,128", u, v)
	}
	blue := bytesRepeat([]byte{255, 0, 0}, 64)
	if u, v := bgrMeanUV(blue, 64); u < 255 || abs(int(v+0.5)-107) > 1 {
		t.Errorf("blue: U=%.1f V=%.1f, want ~255.5,~107", u, v)
	}
	half := append(bytesRepeat([]byte{255, 0, 0}, 32), bytesRepeat([]byte{128, 128, 128}, 32)...)
	u, _ := bgrMeanUV(half, 64)
	if abs(int(u+0.5)-192) > 1 { // midpoint of 255.5 and 128
		t.Errorf("half blue/grey: U=%.1f, want ~191.8", u)
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func bytesRepeat(px []byte, n int) []byte {
	out := make([]byte, 0, len(px)*n)
	for i := 0; i < n; i++ {
		out = append(out, px...)
	}
	return out
}

func TestBgrThumbYUV_UniformAndMeans(t *testing.T) {
	const w, h = 64, 36
	bgr := make([]byte, w*h*3)
	for i := 0; i < w*h; i++ {
		bgr[i*3], bgr[i*3+1], bgr[i*3+2] = 30, 120, 200
	}
	th, u, v := bgrThumbYUV(bgr, w, h)
	if len(th) != lookahead.ThumbW*lookahead.ThumbH*3 {
		t.Fatalf("thumb len %d", len(th))
	}
	wantU, wantV := bgrMeanUV(bgr, w*h)
	if d := u - wantU; d > 1e-3 || d < -1e-3 {
		t.Fatalf("mean U %v, want %v", u, wantU)
	}
	if d := v - wantV; d > 1e-3 || d < -1e-3 {
		t.Fatalf("mean V %v, want %v", v, wantV)
	}
	wantY := float32(0.299*200 + 0.587*120 + 0.114*30)
	for c := 0; c < lookahead.ThumbW*lookahead.ThumbH; c++ {
		if d := th[c*3] - wantY; d > 1e-3 || d < -1e-3 {
			t.Fatalf("cell %d Y %v, want %v", c, th[c*3], wantY)
		}
		if d := th[c*3+1] - wantU; d > 1e-3 || d < -1e-3 {
			t.Fatalf("cell %d U %v, want %v", c, th[c*3+1], wantU)
		}
	}
}

// The staged long-dissolve analysis — and with it the retention of every
// lowres frame until Close — is opt-in.
func TestSceneChangeMC_StagedIsOptIn(t *testing.T) {
	p := &SceneChangeMC{}
	if err := p.Init(map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if p.staged {
		t.Fatal("default configuration must not enable staged analysis")
	}
	if got := p.scanner.Matrix().Lags; len(got) != 1 || got[0] != 1 {
		t.Fatalf("default scan lags = %v, want [1]", got)
	}
	q := &SceneChangeMC{}
	if err := q.Init(map[string]any{"coarse_prediction_distance": []any{30, 90}}); err != nil {
		t.Fatal(err)
	}
	if !q.staged {
		t.Fatal("coarse_prediction_distance must enable staged analysis")
	}
	if got := q.scanner.Matrix().Lags; len(got) != 3 {
		t.Fatalf("staged scan lags = %v, want [1 30 90]", got)
	}
}

// The default configuration retains no lowres frames, however many frames
// are scanned.
func TestSceneChangeMC_DefaultRetainsNoFrames(t *testing.T) {
	p := &SceneChangeMC{}
	if err := p.Init(map[string]any{}); err != nil {
		t.Fatal(err)
	}
	const w, h = 64, 64
	luma := make([]byte, w*h)
	for i := 0; i < 20; i++ {
		for j := range luma {
			luma[j] = byte((j*7 + i*13) % 251)
		}
		if err := p.scanner.AddFrame(luma, w, h, w); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.scanner.Matrix().N; got != 20 {
		t.Fatalf("scanned %d frames, want 20", got)
	}
	if got := len(p.scanner.AllLowres()); got != 0 {
		t.Fatalf("default path retained %d lowres frames", got)
	}
}

// Every event states the scene change as start_frame and end_frame: the
// first frame of the new scene or of the transition, and the first clean
// frame of the new scene. frame_index keeps its earlier meaning.
func TestSceneChangeMC_StartAndEndFrame(t *testing.T) {
	p := &SceneChangeMC{}
	cases := []struct {
		name       string
		tr         lookahead.SceneTransition
		frameIndex int
		start      int
		end        any // nil when the end is not measured
	}{
		{"hard cut", lookahead.SceneTransition{Type: lookahead.TransitionHardCut, StartFrame: 50, EndFrame: 50}, 50, 50, 50},
		{"dissolve", lookahead.SceneTransition{Type: lookahead.TransitionDissolve, StartFrame: 59, EndFrame: 75}, 59, 60, 75},
		{"one mixed frame", lookahead.SceneTransition{Type: lookahead.TransitionDissolve, StartFrame: 49, EndFrame: 51}, 49, 50, 51},
		{"fade out", lookahead.SceneTransition{Type: lookahead.TransitionFadeOut, StartFrame: 29, EndFrame: 40}, 29, 30, 40},
		{"fade in after a black run", lookahead.SceneTransition{Type: lookahead.TransitionFadeIn, StartFrame: 80, EndFrame: 80}, 80, 81, nil},
	}
	for _, c := range cases {
		m := p.transitionMetadata(c.tr).Custom
		if m["frame_index"] != c.frameIndex || m["start_frame"] != c.start {
			t.Errorf("%s: frame_index %v start_frame %v, want %d and %d", c.name, m["frame_index"], m["start_frame"], c.frameIndex, c.start)
		}
		if got, ok := m["end_frame"]; (c.end == nil) == ok || (ok && got != c.end) {
			t.Errorf("%s: end_frame %v (present %v), want %v", c.name, got, ok, c.end)
		}
	}
}

// Process hands each picture to the scanner's workers and returns, so the
// caller may release the frame at once. The costs and thumbnails must equal
// those of a scan that converts every frame before adding it, and the cut
// must be reported.
func TestSceneChangeMC_ProcessMeasuresReleasedFrames(t *testing.T) {
	const w, h, n, cut = 128, 96, 40, 20
	out := filepath.Join(t.TempDir(), "sc.jsonl")
	p := &SceneChangeMC{}
	if err := p.Init(map[string]any{"output_file": out, "frame_rate": 25.0}); err != nil {
		t.Fatal(err)
	}
	want, err := lookahead.NewLookaheadScannerWithLags([]int{1})
	if err != nil {
		t.Fatal(err)
	}
	want.DisableThumbs()
	var wantThumbs [][]float32
	for i := 0; i < n; i++ {
		f, err := av.NewVideoFrame(w, h, 0) // AV_PIX_FMT_YUV420P
		if err != nil {
			t.Fatal(err)
		}
		y, ls := f.Plane(0), f.Linesize(0)
		for r := 0; r < h; r++ {
			for c := 0; c < w; c++ {
				u := c - i // the picture pans one pixel per frame
				v := (u*u/7 + r*r/5 + u*r/3) & 0xFF
				if i >= cut {
					v = 255 - (u*3+r*11)&0xFF
				}
				y[r*ls+c] = byte(v)
			}
		}
		for pl := 1; pl <= 2; pl++ {
			chroma := f.Plane(pl)
			for k := range chroma {
				chroma[k] = byte(100 + 40*pl)
			}
		}
		bgr, err := f.ToBGR24()
		if err != nil {
			t.Fatal(err)
		}
		if err := want.AddFrame(lookahead.BGRToLuma(bgr, w, h), w, h, w); err != nil {
			t.Fatal(err)
		}
		th, _, _ := bgrThumbYUV(bgr, w, h)
		wantThumbs = append(wantThumbs, th)

		if _, _, err := p.Process(f, ProcessorContext{PTS: int64(i), FrameIndex: uint64(i)}); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		f.Close()
	}
	if err := p.scanner.Err(); err != nil {
		t.Fatal(err)
	}
	got, wm := p.scanner.Matrix(), want.Matrix()
	if !reflect.DeepEqual(got.Ratio, wm.Ratio) || !reflect.DeepEqual(got.IntraCost, wm.IntraCost) ||
		!reflect.DeepEqual(got.AvgLuma, wm.AvgLuma) || !reflect.DeepEqual(got.Energy, wm.Energy) {
		t.Fatal("costs differ from a scan that converts each frame before adding it")
	}
	for i, sig := range p.signals {
		if !reflect.DeepEqual(sig.thumb, wantThumbs[i]) {
			t.Fatalf("frame %d: thumbnail differs", i)
		}
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	events, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(events), `"start_frame":20`) || !strings.Contains(string(events), "hard_cut") {
		t.Fatalf("no hard cut at frame %d in the output:\n%s", cut, events)
	}
}

// bgrThumbYUV is the thumbnail and mean chroma as they were computed before
// the pass was shared with the luma conversion: the reference that
// bgrLumaThumbYUV is checked against.
func bgrThumbYUV(bgr []byte, w, h int) (thumb []float32, meanU, meanV float32) {
	const tw, th = lookahead.ThumbW, lookahead.ThumbH
	thumb = make([]float32, tw*th*3)
	if w <= 0 || h <= 0 || len(bgr) < w*h*3 {
		return thumb, 0, 0
	}
	var sum [tw * th][3]uint64
	var cnt [tw * th]uint64
	for y := 0; y < h; y++ {
		cy := y * th / h
		row := bgr[y*w*3 : (y+1)*w*3]
		for cx := 0; cx < tw; cx++ {
			x0, x1 := cx*w/tw, (cx+1)*w/tw
			var b, g, r uint64
			for x := x0; x < x1; x++ {
				b += uint64(row[x*3])
				g += uint64(row[x*3+1])
				r += uint64(row[x*3+2])
			}
			c := &sum[cy*tw+cx]
			c[0] += b
			c[1] += g
			c[2] += r
			cnt[cy*tw+cx] += uint64(x1 - x0)
		}
	}
	var tb, tg, tr, tn float64
	for i := range sum {
		n := float64(cnt[i])
		if n == 0 {
			continue
		}
		b, g, r := float64(sum[i][0])/n, float64(sum[i][1])/n, float64(sum[i][2])/n
		thumb[i*3] = float32(0.299*r + 0.587*g + 0.114*b)
		thumb[i*3+1] = float32(128 - 0.168736*r - 0.331264*g + 0.5*b)
		thumb[i*3+2] = float32(128 + 0.5*r - 0.418688*g - 0.081312*b)
		tb += float64(sum[i][0])
		tg += float64(sum[i][1])
		tr += float64(sum[i][2])
		tn += n
	}
	if tn > 0 {
		b, g, r := tb/tn, tg/tn, tr/tn
		meanU = float32(128 - 0.168736*r - 0.331264*g + 0.5*b)
		meanV = float32(128 + 0.5*r - 0.418688*g - 0.081312*b)
	}
	return thumb, meanU, meanV
}

// One pass gives the luma lookahead.BGRToLuma gives and the thumbnail and
// chroma means the separate pass gave, to the last bit: the detector's
// rules read all three.
func TestBGRLumaThumbYUVMatchesSeparatePasses(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	// Widths and heights below, at and above the thumbnail grid, and ones
	// it does not divide.
	for _, size := range [][2]int{{1, 1}, {7, 5}, {32, 18}, {33, 19}, {100, 37}, {322, 182}, {640, 360}, {1919, 1079}, {1920, 1080}} {
		w, h := size[0], size[1]
		bgr := make([]byte, w*h*3)
		rng.Read(bgr)
		luma, th, u, v := bgrLumaThumbYUV(bgr, w, h)
		wantTh, wantU, wantV := bgrThumbYUV(bgr, w, h)
		if !bytes.Equal(luma, lookahead.BGRToLuma(bgr, w, h)) {
			t.Errorf("%dx%d: luma differs from BGRToLuma", w, h)
		}
		if !slices.Equal(th, wantTh) || u != wantU || v != wantV {
			t.Errorf("%dx%d: thumbnail or chroma means differ", w, h)
		}
	}
	// A buffer too short for the picture gives no luma and an empty thumbnail.
	luma, th, u, v := bgrLumaThumbYUV(make([]byte, 10), 4, 4)
	if luma != nil || len(th) != lookahead.ThumbW*lookahead.ThumbH*3 || u != 0 || v != 0 {
		t.Errorf("short buffer: luma %d bytes, thumb %d, u %v, v %v", len(luma), len(th), u, v)
	}
}

func BenchmarkBGRLumaThumbYUV(b *testing.B) {
	const w, h = 1920, 1080
	bgr := make([]byte, w*h*3)
	rand.New(rand.NewSource(4)).Read(bgr)
	b.Run("one pass", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			bgrLumaThumbYUV(bgr, w, h)
		}
	})
	b.Run("two passes", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			bgrThumbYUV(bgr, w, h)
			lookahead.BGRToLuma(bgr, w, h)
		}
	})
}
