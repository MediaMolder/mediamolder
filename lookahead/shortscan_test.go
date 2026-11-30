// Copyright (C) 2025-2026 MediaMolder contributors.
// SPDX-License-Identifier: LGPL-2.1-or-later

package lookahead

import (
	"math"
	"testing"
)

// shortFixture builds a lag-1-only CostMatrix with luma thumbnails.
type shortFixture struct {
	m *CostMatrix
}

func newShortFixture(n int, floor float32) *shortFixture {
	m := &CostMatrix{N: n, L: 1, Lags: []int{1}, ThumbC: 1}
	for j := 0; j < n; j++ {
		m.Ratio = append(m.Ratio, []float32{floor})
		m.InterCost = append(m.InterCost, []float32{0})
		m.IntraCost = append(m.IntraCost, 1000)
		m.AvgLuma = append(m.AvgLuma, 100)
		m.Thumb = append(m.Thumb, make([]float32, ThumbW*ThumbH))
	}
	return &shortFixture{m}
}

// scene returns a deterministic pseudo-random thumbnail.
func scene(seed uint32) []float32 {
	t := make([]float32, ThumbW*ThumbH)
	s := seed*2654435761 + 12345
	for i := range t {
		s = s*1664525 + 1013904223
		t[i] = float32(s>>24) * 0.8
	}
	return t
}

// wide returns a pseudo-random field wider than a thumbnail, for panning.
func wide(seed uint32, w int) []float32 {
	t := make([]float32, w*ThumbH)
	s := seed*2654435761 + 999
	for i := range t {
		s = s*1664525 + 1013904223
		t[i] = float32(s>>24) * 0.8
	}
	return t
}

func window(field []float32, w, x0 int) []float32 {
	t := make([]float32, ThumbW*ThumbH)
	for y := 0; y < ThumbH; y++ {
		copy(t[y*ThumbW:(y+1)*ThumbW], field[y*w+x0:y*w+x0+ThumbW])
	}
	return t
}

func mix(a, b []float32, alpha float32) []float32 {
	t := make([]float32, len(a))
	for i := range t {
		t[i] = (1-alpha)*a[i] + alpha*b[i]
	}
	return t
}

func (f *shortFixture) fill(lo, hi int, t []float32) {
	for j := lo; j < hi; j++ {
		f.m.Thumb[j] = t
	}
}

func (f *shortFixture) set(j int, r float32) { f.m.Ratio[j][0] = r }

func (f *shortFixture) detect() []SceneTransition {
	cfg := (&LookaheadAnalyzer{}).withDefaults(f.m.L)
	return cfg.detectShortTransitions(f.m, 0)
}

func wantOne(t *testing.T, got []SceneTransition, typ TransitionType, start, end int) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("want 1 transition, got %d: %+v", len(got), got)
	}
	if got[0].Type != typ || got[0].StartFrame != start || got[0].EndFrame != end {
		t.Fatalf("want type %d [%d,%d], got %+v", typ, start, end, got[0])
	}
}

func TestShort_HardCut(t *testing.T) {
	f := newShortFixture(100, 0.25)
	f.fill(0, 50, scene(1))
	f.fill(50, 100, scene(2))
	f.set(50, 0.98)
	wantOne(t, f.detect(), TransitionHardCut, 50, 50)
}

// A hard cut on repeated-frame content (30 fps in a 60 fps stream): every
// other lag-1 ratio is near zero, and the cut is still a single isolated
// spike.
func TestShort_HardCut_RepeatedFrames(t *testing.T) {
	f := newShortFixture(100, 0.05)
	for j := 1; j < 100; j += 2 {
		f.set(j, 0.27)
	}
	f.fill(0, 51, scene(1))
	f.fill(51, 100, scene(2))
	f.set(51, 0.99)
	wantOne(t, f.detect(), TransitionHardCut, 51, 51)
}

// Periodic moderate spikes (e.g. keyframe quality pulses) are isolated but
// far from prediction failure, and are not cuts.
func TestShort_PeriodicPulsesNotCuts(t *testing.T) {
	f := newShortFixture(200, 0.30)
	f.fill(0, 200, scene(1))
	for j := 15; j < 200; j += 30 {
		f.set(j, 0.62)
	}
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions, got %+v", got)
	}
}

// Prediction fails on one frame while the picture does not change: a
// keyframe renewing the fine detail of a dark shot. The ratio spikes as at
// a cut, but the thumbnail does not move.
func TestShort_KeyframePulseNotACut(t *testing.T) {
	f := newShortFixture(200, 0.45)
	f.fill(0, 200, scene(1))
	for j := 48; j < 200; j += 48 {
		f.set(j, 0.83)
	}
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions, got %+v", got)
	}
}

// One mixed frame between two scenes: reported as a 3-frame span whose
// StartFrame is the last clean old-scene frame.
func TestShort_TwoFrameCut(t *testing.T) {
	f := newShortFixture(100, 0.2)
	a, b := scene(1), scene(2)
	f.fill(0, 50, a)
	f.m.Thumb[50] = mix(a, b, 0.5)
	f.fill(51, 100, b)
	f.set(50, 0.80)
	f.set(51, 0.97)
	wantOne(t, f.detect(), TransitionDissolve, 49, 51)
}

// A mixed frame that is mostly the old scene: its own ratio stays under the
// cut minimum and the frames after the pair are not calm. The thumbnail shows
// the mix, and each frame is measured against its own side.
func TestShort_TwoFrameCut_MostlyOldScene(t *testing.T) {
	f := newShortFixture(100, 0.2)
	a, b := scene(1), scene(2)
	f.fill(0, 50, a)
	f.m.Thumb[50] = mix(a, b, 0.2)
	f.fill(51, 100, b)
	f.set(50, 0.70)
	f.set(51, 0.95)
	for j := 52; j < 55; j++ {
		f.set(j, 0.45)
	}
	wantOne(t, f.detect(), TransitionDissolve, 49, 51)
}

// A frame that predicts poorly just before a hard cut is not a mixed frame:
// its thumbnail is still the old scene's, and the cut stays a hard cut.
func TestShort_PoorFrameBeforeCutStaysHardCut(t *testing.T) {
	f := newShortFixture(100, 0.2)
	f.fill(0, 51, scene(1))
	f.fill(51, 100, scene(2))
	f.set(50, 0.65)
	f.set(51, 0.98)
	wantOne(t, f.detect(), TransitionHardCut, 51, 51)
}

// A cut into a shot in fast motion: the frames after the cut are not calm,
// so the spike is isolated on the old-scene side only; the isolated
// thumbnail jump confirms it.
func TestShort_CutIntoMotion(t *testing.T) {
	const w = 200
	f := newShortFixture(100, 0.3)
	f.fill(0, 50, scene(1))
	field := wide(2, w)
	for j := 50; j < 100; j++ {
		f.m.Thumb[j] = window(field, w, (j-50)/8) // slow drift
		f.set(j, 0.85)
	}
	f.set(50, 0.99)
	wantOne(t, f.detect(), TransitionHardCut, 50, 50)
}

// churn returns frame j of a shot in fast motion: half of it is the scene b
// and half changes completely every frame, so each thumbnail step is a
// little over half the size of a cut and no translation explains it.
func churn(b []float32, j int) []float32 { return mix(b, scene(uint32(900+j)), 0.5) }

// A cut into a shot that moves fast from its first frame. The thumbnail
// jump at the cut is under twice the steps that follow it.
func TestShort_CutIntoFastMotion(t *testing.T) {
	f := newShortFixture(120, 0.3)
	f.fill(0, 50, scene(1))
	b := scene(2)
	for j := 50; j < 120; j++ {
		f.m.Thumb[j] = churn(b, j)
		f.set(j, 0.90)
	}
	f.set(50, 0.99)
	wantOne(t, f.detect(), TransitionHardCut, 50, 50)
}

// A cut into a moving shot that happens to share part of its picture with a
// shifted copy of the old one, as two views of one room can. A shift removes
// about half of the jump, far less than it removes of a pan step.
func TestShort_CutIntoMotion_PartlyShiftedPicture(t *testing.T) {
	const w = 200
	f := newShortFixture(120, 0.3)
	field := wide(4, w)
	a := window(field, w, 10)
	b := mix(window(field, w, 13), scene(5), 0.45)
	if rho := thumbShiftRho(b, a, 1); rho <= cutMinRho || rho >= 0.60 {
		t.Fatalf("fixture: shift residual %.2f, want between %.2f and 0.60", rho, cutMinRho)
	}
	f.fill(0, 50, a)
	f.m.Thumb[50] = b
	for j := 51; j < 120; j++ {
		f.m.Thumb[j] = mix(b, scene(uint32(900+j)), 0.15)
		f.set(j, 0.90)
	}
	f.set(50, 0.99)
	wantOne(t, f.detect(), TransitionHardCut, 50, 50)
}

// A cut out of a shot in fast motion into a calm one: the spike is isolated
// on the new-scene side only.
func TestShort_CutOutOfFastMotion(t *testing.T) {
	f := newShortFixture(120, 0.3)
	a := scene(1)
	for j := 0; j < 70; j++ {
		f.m.Thumb[j] = churn(a, j)
		f.set(j, 0.90)
	}
	f.fill(70, 120, scene(2))
	f.set(70, 0.99)
	wantOne(t, f.detect(), TransitionHardCut, 70, 70)
}

// A cut between two shots that both predict poorly (dark, grainy or
// hand-held material): the spike is not isolated on either side, but it is
// saturated and the thumbnail jumps well over twice as far as around it.
func TestShort_CutBetweenBusyShots(t *testing.T) {
	f := newShortFixture(140, 0.75)
	a, b := scene(1), scene(2)
	for j := 0; j < 140; j++ {
		base := a
		if j >= 70 {
			base = b
		}
		f.m.Thumb[j] = mix(base, scene(uint32(900+j)), 0.3)
	}
	f.set(70, 0.99)
	wantOne(t, f.detect(), TransitionHardCut, 70, 70)
}

// A cut between two shots that predict as poorly as the cut itself. The
// ratio does not stand out at all, so the score comes from the thumbnail
// step: its share above the largest step around it.
func TestShort_BusyCutScoredByThumbnailStep(t *testing.T) {
	f := newShortFixture(140, 0.97)
	a, b := scene(1), scene(2)
	for j := 0; j < 140; j++ {
		base := a
		if j >= 70 {
			base = b
		}
		f.m.Thumb[j] = mix(base, scene(uint32(900+j)), 0.3)
	}
	f.set(70, 1.0)
	got := f.detect()
	wantOne(t, got, TransitionHardCut, 70, 70)
	want := 1 - 1/newShortScan(f.m).thumbStep(70)
	if want < 0.5 {
		t.Fatalf("fixture: thumbnail step gives a score of %.2f, want 0.5 or more", want)
	}
	if math.Abs(got[0].Score-want) > 1e-9 {
		t.Fatalf("want score %.3f, got %.3f", want, got[0].Score)
	}
}

// The same poor prediction with the picture changing half-way each frame:
// no frame's thumbnail step is twice its neighbours', saturated or not.
func TestShort_BusyShotWithoutAJumpNotACut(t *testing.T) {
	f := newShortFixture(140, 0.75)
	a := scene(1)
	for j := 0; j < 140; j++ {
		f.m.Thumb[j] = churn(a, j)
	}
	for j := 60; j < 80; j += 5 {
		f.set(j, 0.99)
	}
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions, got %+v", got)
	}
}

// A cut between two shots that both move a good deal. The thumbnail jump is
// about one and a half times the steps around it, not twice, but the cut
// puts new edges everywhere in the picture.
func TestShort_CutBetweenBusyShots_SmallJump(t *testing.T) {
	f := newShortFixture(140, 0.75)
	a, b := scene(1), scene(2)
	for j := 0; j < 140; j++ {
		base := a
		if j >= 70 {
			base = b
		}
		f.m.Thumb[j] = mix(base, scene(uint32(900+j)), 0.44)
	}
	f.set(70, 0.99)
	wantOne(t, f.detect(), TransitionHardCut, 70, 70)
}

// Light flashing over a busy shot, as an emergency light does: on in one
// frame, fading over the next three. Prediction fails on the way in and
// the thumbnail jumps about one and a half times as far as around it, but
// the edges stay where they were.
func TestShort_FlashOverBusyShotNotACut(t *testing.T) {
	f := newShortFixture(140, 0.75)
	a := scene(1)
	for j := 0; j < 140; j++ {
		f.m.Thumb[j] = mix(a, scene(uint32(900+j)), 0.3)
	}
	for k, lift := range []float32{40, 25, 10} {
		for i := range f.m.Thumb[70+k] {
			f.m.Thumb[70+k][i] += lift
		}
	}
	f.set(70, 0.99)
	if s := newShortScan(f.m); s.thumbStep(70) < cutEdgeThumb || s.thumbStep(70) >= cutBusyThumb {
		t.Fatalf("fixture: thumbnail step ratio %.2f is outside the range under test", s.thumbStep(70))
	}
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions for a flash, got %+v", got)
	}
}

// Fast motion that starts and stops within one shot. Prediction fails from
// one frame to the next at both ends, but neither thumbnail step is larger
// than the motion beside it.
func TestShort_MotionStartAndStopNotCuts(t *testing.T) {
	f := newShortFixture(140, 0.3)
	a := scene(1)
	f.fill(0, 140, a)
	for j := 50; j < 90; j++ {
		f.m.Thumb[j] = churn(a, j)
		f.set(j, 0.92)
	}
	f.set(50, 0.97)
	f.set(89, 0.97)
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions for motion within one shot, got %+v", got)
	}
}

// A pan that stops dead: the last step is a shift of the previous picture.
func TestShort_PanStopNotACut(t *testing.T) {
	const w = 200
	f := newShortFixture(140, 0.25)
	field := wide(3, w)
	for j := 0; j < 70; j++ {
		f.m.Thumb[j] = window(field, w, 2*j)
		f.set(j, 0.93)
	}
	f.fill(70, 140, window(field, w, 2*70))
	f.set(70, 0.97)
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions for a pan that stops, got %+v", got)
	}
}

// A fast pan: prediction fails for many consecutive frames, and nothing is
// reported.
func TestShort_PanNotATransition(t *testing.T) {
	const w = 200
	f := newShortFixture(120, 0.25)
	field := wide(3, w)
	f.fill(0, 50, window(field, w, 0))
	for j := 50; j < 62; j++ {
		f.m.Thumb[j] = window(field, w, 2*(j-49))
		f.set(j, 0.95)
	}
	f.fill(62, 120, window(field, w, 24))
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions for a pan, got %+v", got)
	}
}

// A stepped dissolve on repeated-frame content: each mix level is held for
// two frames. Bounds are the last clean old-scene frame and the first clean
// new-scene frame.
func TestShort_SteppedDissolve(t *testing.T) {
	f := newShortFixture(120, 0.25)
	a, b := scene(1), scene(2)
	f.fill(0, 40, a)
	for j := 40; j < 48; j++ {
		f.m.Thumb[j] = mix(a, b, float32((j-40)/2+1)/5)
	}
	f.fill(48, 120, b)
	for j := 40; j <= 48; j += 2 {
		f.set(j, 0.62)
	}
	wantOne(t, f.detect(), TransitionDissolve, 39, 48)
}

// A linear dissolve with one mix level per frame.
func TestShort_LinearDissolve(t *testing.T) {
	f := newShortFixture(160, 0.25)
	a, b := scene(4), scene(5)
	f.fill(0, 60, a)
	for j := 60; j < 72; j++ {
		f.m.Thumb[j] = mix(a, b, float32(j-59)/13)
		f.set(j, 0.55)
	}
	f.fill(72, 160, b)
	f.set(72, 0.55)
	wantOne(t, f.detect(), TransitionDissolve, 59, 72)
}

// A long dissolve: the mix advances by less than the short-blend margin per
// frame, and the bounds must still be the last clean old-scene frame and the
// first clean new-scene frame.
func TestShort_LongDissolveBounds(t *testing.T) {
	for _, d := range []int{25, 40, 60} {
		f := newShortFixture(300, 0.25)
		a, b := scene(6), scene(7)
		f.fill(0, 100, a)
		for j := 100; j < 100+d; j++ {
			f.m.Thumb[j] = mix(a, b, float32(j-99)/float32(d+1))
			f.set(j, 0.55)
		}
		f.fill(100+d, 300, b)
		f.set(100+d, 0.55)
		got := f.detect()
		if len(got) != 1 || got[0].Type != TransitionDissolve || got[0].StartFrame != 99 || got[0].EndFrame != 100+d {
			t.Fatalf("D=%d: want dissolve [99,%d], got %+v", d, 100+d, got)
		}
	}
}

// An explicit maximum blend length below the default is honoured.
func TestShort_MaxBlendHonoured(t *testing.T) {
	f := newShortFixture(160, 0.25)
	a, b := scene(4), scene(5)
	f.fill(0, 60, a)
	for j := 60; j < 72; j++ {
		f.m.Thumb[j] = mix(a, b, float32(j-59)/13)
		f.set(j, 0.55)
	}
	f.fill(72, 160, b)
	f.set(72, 0.55)
	cfg := (&LookaheadAnalyzer{}).withDefaults(f.m.L)
	if got := cfg.detectShortTransitions(f.m, 12); len(got) != 1 || got[0].EndFrame != 72 {
		t.Fatalf("max 12 must admit a 12-frame blend, got %+v", got)
	}
	for _, tr := range cfg.detectShortTransitions(f.m, 8) {
		if tr.EndFrame-tr.StartFrame-1 > 8 {
			t.Fatalf("max 8 reported a longer blend: %+v", tr)
		}
	}
}

// The cut rule applies to every frame with a full neighbourhood, including
// frame 3 and frame n−4.
func TestShort_HardCutNearClipEnds(t *testing.T) {
	f := newShortFixture(60, 0.25)
	f.fill(0, 3, scene(1))
	f.fill(3, 56, scene(2))
	f.fill(56, 60, scene(3))
	f.set(3, 0.98)
	f.set(56, 0.98)
	got := f.detect()
	if len(got) != 2 || got[0].StartFrame != 3 || got[1].StartFrame != 56 {
		t.Fatalf("want cuts at 3 and 56, got %+v", got)
	}
}

// Hard cuts do not depend on the staged analysis's score threshold.
func TestShort_HardCutIgnoresThreshold(t *testing.T) {
	f := newShortFixture(100, 0.25)
	f.fill(0, 50, scene(1))
	f.fill(50, 100, scene(2))
	f.set(50, 0.98)
	for _, th := range []float64{0.05, 0.5, 0.99} {
		cfg := (&LookaheadAnalyzer{HardCutThreshold: th}).withDefaults(f.m.L)
		wantOne(t, cfg.detectShortTransitions(f.m, 0), TransitionHardCut, 50, 50)
	}
}

// wipeMix returns a picture whose columns left of edge come from b and the
// rest from a (edge in cells, fractional cells are mixed).
func wipeMix(a, b []float32, edge float32) []float32 {
	t := make([]float32, len(a))
	for y := 0; y < ThumbH; y++ {
		for x := 0; x < ThumbW; x++ {
			c := edge - float32(x)
			if c < 0 {
				c = 0
			} else if c > 1 {
				c = 1
			}
			i := y*ThumbW + x
			t[i] = (1-c)*a[i] + c*b[i]
		}
	}
	return t
}

// A hard-edged wipe: cells switch one column band at a time, so the
// thumbnails do not travel in a straight line, but every cell changes once.
func TestShort_Wipe(t *testing.T) {
	f := newShortFixture(160, 0.25)
	a, b := scene(8), scene(9)
	f.fill(0, 60, a)
	for j := 60; j < 76; j++ {
		f.m.Thumb[j] = wipeMix(a, b, float32(j-59)*2)
		f.set(j, 0.6)
	}
	f.fill(76, 160, b)
	wantOne(t, f.detect(), TransitionDissolve, 59, 75)
}

// A stinger: wipe to a full-screen graphic, the graphic held, wipe to the new
// scene. The held graphic is a scene, so there are two transitions: into it
// and out of it.
func TestShort_StingerIsTwoTransitions(t *testing.T) {
	f := newShortFixture(240, 0.25)
	a, g, b := scene(8), scene(10), scene(9)
	f.fill(0, 60, a)
	for j := 60; j < 76; j++ {
		f.m.Thumb[j] = wipeMix(a, g, float32(j-59)*2)
		f.set(j, 0.6)
	}
	f.fill(76, 116, g) // 40-frame hold
	for j := 116; j < 132; j++ {
		f.m.Thumb[j] = wipeMix(g, b, float32(j-115)*2)
		f.set(j, 0.6)
	}
	f.fill(132, 240, b)
	got := f.detect()
	if len(got) != 2 {
		t.Fatalf("want 2 transitions, got %+v", got)
	}
	for i, want := range [][2]int{{59, 75}, {115, 131}} {
		if got[i].Type != TransitionDissolve || got[i].StartFrame != want[0] || got[i].EndFrame != want[1] {
			t.Errorf("transition %d: want [%d,%d], got %+v", i, want[0], want[1], got[i])
		}
	}
	// A graphic held for less than the minimum scene length is not a scene:
	// the two transitions merge into one.
	if m := enforceMinSceneLen(got, 60); len(m) != 1 || m[0].StartFrame != 59 || m[0].EndFrame != 131 {
		t.Errorf("min scene length 60: want one span [59,131], got %+v", m)
	}
}

// A full-screen graphic wiped off quickly at first and easing out at the
// end, over a new scene with some motion of its own. The pair of frames that
// captures the change most efficiently ends where the fast part does; the
// slowing part still uncovers picture and belongs to the wipe.
func TestShort_WipeTailSettles(t *testing.T) {
	f := newShortFixture(200, 0.25)
	g, b := scene(10), scene(9)
	f.fill(0, 60, g)
	for j := 60; j < 200; j++ {
		f.m.Thumb[j] = movingBy(b, j, 0.08)
	}
	// Columns uncovered by each frame: 4 a frame, then 2, 1, ½, ½.
	edges := []float32{4, 8, 12, 16, 20, 24, 28, 30, 31, 31.5, 32}
	for i, edge := range edges {
		j := 60 + i
		f.m.Thumb[j] = wipeMix(g, movingBy(b, j, 0.08), edge)
		f.set(j, 0.6)
	}
	wantOne(t, f.detect(), TransitionDissolve, 59, 70)
}

// The same two wipes around a scene that is a moving picture are two
// transitions as well.
func TestShort_WipesAroundLiveSceneStaySeparate(t *testing.T) {
	const w = 200
	f := newShortFixture(240, 0.25)
	a, b := scene(8), scene(9)
	field := wide(11, w)
	g := window(field, w, 0)
	f.fill(0, 60, a)
	for j := 60; j < 76; j++ {
		f.m.Thumb[j] = wipeMix(a, g, float32(j-59)*2)
		f.set(j, 0.6)
	}
	for j := 76; j < 116; j++ { // live: drifts one cell every 4 frames
		f.m.Thumb[j] = window(field, w, (j-76)/4)
	}
	g2 := f.m.Thumb[115]
	for j := 116; j < 132; j++ {
		f.m.Thumb[j] = wipeMix(g2, b, float32(j-115)*2)
		f.set(j, 0.6)
	}
	f.fill(132, 240, b)
	if got := f.detect(); len(got) != 2 {
		t.Fatalf("want 2 transitions around a live scene, got %+v", got)
	}
}

// moving returns frame j of a shot in fast motion built on picture b: two
// fifths of its content wanders through unrelated textures, a third of the
// way to the next one per frame, so the thumbnail never settles.
func moving(b []float32, j int) []float32 { return movingBy(b, j, 0.4) }

// movingBy is moving with the wandering share of the content given.
func movingBy(b []float32, j int, share float32) []float32 {
	k := uint32(700 + j/3)
	return mix(b, mix(scene(k), scene(k+1), float32(j%3)/3), share)
}

// A dissolve from a calm shot into one in fast motion, between two views of
// similar content: the same levels, with different detail. The new shot's
// own movement bends the blend off the straight line, and its thumbnail
// moves as fast as the transition does, so the pooled flank speed shows no
// gain. The transition still stands out from the calm shot in speed and
// from the moving shot in prediction.
func TestShort_DissolveIntoMovingShot(t *testing.T) {
	f := newShortFixture(160, 0.30)
	level := scene(7)
	for i := range level {
		level[i] = 100
	}
	a := mix(level, scene(8), 0.45)
	b := mix(level, scene(9), 0.45)
	f.fill(0, 60, a)
	for j := 60; j < 160; j++ {
		f.m.Thumb[j] = moving(b, j)
		f.set(j, 0.37)
	}
	for j := 60; j < 64; j++ {
		f.m.Thumb[j] = mix(a, moving(b, j), float32(j-59)/5)
		f.set(j, 0.62)
	}
	wantOne(t, f.detect(), TransitionDissolve, 59, 64)
}

// Motion starting within one shot: the thumbnail speeds up against the calm
// side, but prediction stays as bad afterwards as it became, so nothing
// separates the onset from the motion that follows.
func TestShort_MotionOnsetNotATransition(t *testing.T) {
	f := newShortFixture(160, 0.30)
	a := scene(8)
	f.fill(0, 60, a)
	for j := 60; j < 160; j++ {
		f.m.Thumb[j] = moving(a, j)
		f.set(j, 0.62)
	}
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions for a motion onset, got %+v", got)
	}
}

// uncover returns a frame of a graphic that animates without pause: one
// picture after another is uncovered from the left. edge is the number of
// columns uncovered since the graphic started.
func uncover(edge float32) []float32 {
	n := int(edge) / ThumbW
	return wipeMix(scene(uint32(40+n)), scene(uint32(41+n)), edge-float32(n*ThumbW))
}

// A hard cut from a still card to an animated graphic. The graphic predicts
// poorly throughout; a few frames in it starts to move, fast at first, as a
// logo does when it flies in. Against the still card that stretch looks like
// a wipe: the thumbnail speeds up and prediction is worse. Against the rest
// of its own shot it does not stand out, and the card is on the other side
// of a cut.
func TestShort_AnimationAfterCutNotATransition(t *testing.T) {
	f := newShortFixture(200, 0.03)
	f.fill(0, 60, scene(1))
	level := [...]float32{0.78, 0.86, 0.94}
	var edge float32
	for j := 60; j < 200; j++ {
		switch {
		case j < 65:
		case j < 71:
			edge += 4
		default:
			edge++
		}
		f.m.Thumb[j] = uncover(edge)
		f.set(j, level[j%3])
	}
	f.set(60, 1.0)
	wantOne(t, f.detect(), TransitionHardCut, 60, 60)
}

// A short shot between two hard cuts whose picture changes until the shot
// ends, and predicts as poorly before it starts to change as after. The
// still shots on either side are no measure of it, and nothing in the shot
// itself says the change is a transition.
func TestShort_MovingShotBetweenCutsNotATransition(t *testing.T) {
	f := newShortFixture(160, 0.30)
	f.fill(0, 60, scene(1))
	for j := 60; j < 84; j++ {
		f.m.Thumb[j] = uncover(float32(max(j-62, 0)) * 1.5)
		f.set(j, 0.80)
	}
	f.fill(84, 160, scene(4))
	f.set(60, 0.99)
	f.set(84, 0.99)
	got := f.detect()
	if len(got) != 2 || got[0].Type != TransitionHardCut || got[1].Type != TransitionHardCut ||
		got[0].StartFrame != 60 || got[1].StartFrame != 84 {
		t.Fatalf("want hard cuts at 60 and 84, got %+v", got)
	}
}

// Subject motion: an object crosses the picture and leaves. Cells change
// and change back, so the movement is large and the net change small.
func TestShort_ObjectCrossingNotATransition(t *testing.T) {
	f := newShortFixture(160, 0.25)
	a, obj := scene(8), scene(12)
	f.fill(0, 160, a)
	for j := 60; j < 80; j++ {
		t2 := append([]float32(nil), a...)
		x0 := (j - 60) * 2
		for y := 0; y < ThumbH; y++ {
			for x := x0; x < x0+12 && x < ThumbW; x++ {
				t2[y*ThumbW+x] = obj[y*ThumbW+x-x0] // texture moves with the object
			}
		}
		f.m.Thumb[j] = t2
		f.set(j, 0.7)
	}
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions for a crossing object, got %+v", got)
	}
}

// relit returns picture a under different light: dimmer overall, with light
// falling across it from the right. Every edge stays where it was.
func relit(a []float32) []float32 {
	t := make([]float32, len(a))
	for i := range t {
		t[i] = 0.5*a[i] + 3*float32(i%ThumbW)
	}
	return t
}

// The light changes inside one shot, as when a door opens onto daylight.
// The thumbnail travels in a straight line over the whole picture, exactly
// as it does in a dissolve, but it ends on the picture it started from.
func TestShort_LightChangeInOneShotNotATransition(t *testing.T) {
	f := newShortFixture(160, 0.25)
	a := scene(4)
	b := relit(a)
	f.fill(0, 60, a)
	for j := 60; j < 72; j++ {
		f.m.Thumb[j] = mix(a, b, float32(j-59)/13)
		f.set(j, 0.55)
	}
	f.fill(72, 160, b)
	f.set(72, 0.55)
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions for a change of light, got %+v", got)
	}
}

// dropSameShot judges pieces that share a clean frame as one span, and does
// not judge a span with a black end.
func TestDropSameShot(t *testing.T) {
	f := newShortFixture(120, 0.25)
	a, b := scene(4), scene(5)
	black := make([]float32, ThumbW*ThumbH)
	f.fill(0, 20, a)
	f.fill(20, 40, mix(a, b, 0.15)) // still mostly the old scene
	f.fill(40, 60, b)
	f.fill(60, 80, relit(b))
	f.fill(80, 120, black)
	s := newShortScan(f.m)
	span := func(start, end int) SceneTransition {
		return SceneTransition{Type: TransitionDissolve, StartFrame: start, EndFrame: end}
	}
	for _, tc := range []struct {
		name string
		in   []SceneTransition
		want int
	}{
		{"same picture at both ends", []SceneTransition{span(10, 30)}, 0},
		{"first piece of a transition", []SceneTransition{span(10, 30), span(30, 50)}, 2},
		{"pieces that do not touch", []SceneTransition{span(10, 30), span(31, 50)}, 1},
		{"two pieces of one shot", []SceneTransition{span(50, 62), span(62, 70)}, 0},
		{"fade to black", []SceneTransition{span(70, 90)}, 1},
		{"weak wipe passes through", []SceneTransition{{Type: TransitionDissolve, StartFrame: 10, EndFrame: 30, weak: true}}, 1},
	} {
		if got := s.dropSameShot(tc.in); len(got) != tc.want {
			t.Errorf("%s: want %d spans, got %+v", tc.name, tc.want, got)
		}
	}
}

// An overlay graphic fading in is a perfect blend of a small area — not a
// scene change.
func TestShort_OverlayFadeNotATransition(t *testing.T) {
	f := newShortFixture(120, 0.25)
	a := scene(1)
	b := append([]float32(nil), a...)
	for y := 12; y < 16; y++ {
		for x := 2; x < 10; x++ {
			b[y*ThumbW+x] = 255
		}
	}
	f.fill(0, 40, a)
	for j := 40; j < 46; j++ {
		f.m.Thumb[j] = mix(a, b, float32(j-39)/7)
		f.set(j, 0.5)
	}
	f.fill(46, 120, b)
	if got := f.detect(); len(got) != 0 {
		t.Fatalf("want no transitions for an overlay fade, got %+v", got)
	}
}

// A weak wipe is kept only where it adjoins a gradual transition that
// stands alone, and is merged into it.
// The extension probes up to three frames at a time so that repeated frames
// do not stop it. A probe can then reach a frame of the neighbouring shot's
// own motion — barely along the line, but badly predicted — by way of a real
// blend step that was not: the bound must land on the blend step, not on
// the motion frame. Thumbnails here are two numbers, the position along the
// blend and the shot's own movement off it.
func TestExtendAlongLine_LandsOnAdvancingFrame(t *testing.T) {
	type fr struct{ x, y, r1 float32 }
	frames := []fr{
		{-3.1, 0, .25}, {-3.1, 0, .25}, {-3.1, 0, .25}, {-3.1, 0, .25},
		{-3, 4, .60},  // 4: old shot moves
		{-3, 4, .05},  // 5: repeated frame
		{-2, 4, .20},  // 6: first blended frame, faint
		{-1, 4, .60},  // 7
		{0, 4, .60},   // 8
		{0, 4, .05},   // 9: repeated frame; a
		{1, 4, .60},   // 10
		{2, 4, .60},   // 11
		{3, 4, .60},   // 12: b
		{4, 4, .60},   // 13
		{5, 4, .20},   // 14: last blend step, faint: first clean new frame
		{5, 4, .05},   // 15: repeated frame
		{5.1, 9, .60}, // 16: new shot moves
		{5.1, 9, .25}, {5.1, 9, .25}, {5.1, 9, .25},
	}
	s := &shortScan{n: len(frames), tc: 1}
	for _, f := range frames {
		s.th = append(s.th, []float32{f.x, f.y})
		s.r1 = append(s.r1, float64(f.r1))
	}
	const a, b = 9, 12
	d := []float64{3, 0}
	start, end := s.extendAlongLine(a, b, 10, 12, d, 9, []float64{1. / 3, 2. / 3}, 0.25, nil)
	if start != 6 || end != 14 {
		t.Fatalf("want blend 6–14, got %d–%d", start, end)
	}
}

// settleBounds walks a wipe's bounds outward onto steps that are confined to
// part of the picture. A step that moves the whole picture a little is the
// camera, however much it stands out; a faint last step of the wipe counts
// when it stands above every step that follows, even below the share of the
// wipe's movement that otherwise applies. Thumbnails here have 16 cells.
func TestSettleBounds_ConfinedSteps(t *testing.T) {
	const cells = 16
	pic := make([]float32, cells)
	var th [][]float32
	add := func(change func(p []float32)) {
		if change != nil {
			change(pic)
		}
		th = append(th, append([]float32(nil), pic...))
	}
	for j := 0; j < 20; j++ {
		add(nil) // 0–19: old scene, still
	}
	add(func(p []float32) { // 20: the camera moves, every cell a little
		for c := range p {
			p[c] += 10
		}
	})
	for w := 0; w < 3; w++ { // 21–23: the wipe, 4 cells a frame
		add(func(p []float32) {
			for c := 4 * w; c < 4*w+4; c++ {
				p[c] = 200
			}
		})
	}
	add(func(p []float32) { p[12], p[13], p[14] = 200, 200, 200 }) // 24
	add(func(p []float32) { p[15] += 12 })                         // 25: last sliver, faint
	for j := 26; j < 46; j++ {
		add(nil) // new scene, still
	}
	s := &shortScan{n: len(th), th: th, tc: 1, sp: make([]float64, len(th))}
	for j := 1; j < s.n; j++ {
		s.sp[j] = math.Sqrt(sqDist(th[j], th[j-1]) / cells)
	}
	if v := s.sp[25]; v >= wipeEdge*(s.sp[21]+s.sp[22]+s.sp[23]+s.sp[24]) {
		t.Fatalf("fixture: the last step (%.2f) must be below the movement share", v)
	}
	start, end := s.settleBounds(21, 24, 64, nil)
	if start != 21 {
		t.Errorf("start walked onto a whole-picture step: %d", start)
	}
	if end != 25 {
		t.Errorf("end = %d, want 25 (the faint last step)", end)
	}
}

func TestAttachWeakWipes(t *testing.T) {
	in := []SceneTransition{
		{Type: TransitionDissolve, StartFrame: 100, EndFrame: 110, weak: true}, // alone: dropped
		{Type: TransitionHardCut, StartFrame: 200, EndFrame: 200},
		{Type: TransitionDissolve, StartFrame: 202, EndFrame: 212, weak: true}, // next to a cut only: dropped
		{Type: TransitionDissolve, StartFrame: 300, EndFrame: 320, weak: true}, // lead-in of the stinger
		{Type: TransitionDissolve, StartFrame: 322, EndFrame: 330, weak: true}, // chained
		{Type: TransitionDissolve, StartFrame: 334, EndFrame: 350},
	}
	got := attachWeakWipes(in)
	if len(got) != 2 {
		t.Fatalf("want 2 transitions, got %+v", got)
	}
	if got[0].Type != TransitionHardCut || got[0].StartFrame != 200 {
		t.Fatalf("got[0] = %+v", got[0])
	}
	if got[1].StartFrame != 300 || got[1].EndFrame != 350 || got[1].weak {
		t.Fatalf("got[1] = %+v", got[1])
	}
}

// Weak wipes whose bounds overlap each other still reach the transition
// they lead into, but not across a hard cut.
func TestAttachWeakWipes_OverlappingPieces(t *testing.T) {
	in := []SceneTransition{
		{Type: TransitionDissolve, StartFrame: 100, EndFrame: 115, weak: true},
		{Type: TransitionDissolve, StartFrame: 100, EndFrame: 106, weak: true}, // 18 frames from the wipe, inside the piece above
		{Type: TransitionDissolve, StartFrame: 124, EndFrame: 140},
		{Type: TransitionDissolve, StartFrame: 300, EndFrame: 310, weak: true},
		{Type: TransitionDissolve, StartFrame: 302, EndFrame: 306, weak: true},
		{Type: TransitionHardCut, StartFrame: 312, EndFrame: 312},
		{Type: TransitionDissolve, StartFrame: 316, EndFrame: 330},
	}
	got := attachWeakWipes(in)
	if len(got) != 3 {
		t.Fatalf("want 3 transitions, got %+v", got)
	}
	if got[0].StartFrame != 100 || got[0].EndFrame != 140 {
		t.Fatalf("got[0] = %+v", got[0])
	}
	if got[1].Type != TransitionHardCut || got[2].StartFrame != 316 || got[2].EndFrame != 330 {
		t.Fatalf("weak wipes attached across a hard cut: %+v", got)
	}
}

// Two hard cuts closer than MinSceneLen are both kept: each is a complete
// change on one frame, however short the shot between them.
func TestEnforceMinSceneLen_KeepsCloseCuts(t *testing.T) {
	in := []SceneTransition{
		{Type: TransitionHardCut, StartFrame: 100, EndFrame: 100, Score: 0.6},
		{Type: TransitionHardCut, StartFrame: 108, EndFrame: 108, Score: 0.7},
		{Type: TransitionHardCut, StartFrame: 300, EndFrame: 300, Score: 0.5},
	}
	got := enforceMinSceneLen(in, 15)
	if len(got) != 3 {
		t.Fatalf("want 3 transitions, got %+v", got)
	}
	for i, g := range got {
		if g != in[i] {
			t.Errorf("transition %d changed: got %+v, want %+v", i, g, in[i])
		}
	}
}

// A hard cut that comes after a gradual transition has ended starts a scene
// on its own frame, however soon it comes. Merging it into the transition
// would report the scene as starting where the transition started.
func TestEnforceMinSceneLen_KeepsCutAfterGradualTransition(t *testing.T) {
	for _, typ := range []TransitionType{TransitionDissolve, TransitionFadeIn} {
		in := []SceneTransition{
			{Type: typ, StartFrame: 80, EndFrame: 95, Score: 0.9},
			{Type: TransitionHardCut, StartFrame: 101, EndFrame: 101, Score: 0.6},
			{Type: TransitionHardCut, StartFrame: 300, EndFrame: 300, Score: 0.5},
		}
		got := enforceMinSceneLen(in, 15)
		if len(got) != 3 {
			t.Fatalf("type %d: want 3 transitions, got %+v", typ, got)
		}
		for i, g := range got {
			if g != in[i] {
				t.Errorf("type %d: transition %d changed: got %+v, want %+v", typ, i, g, in[i])
			}
		}
	}
}

// A gradual transition closer than MinSceneLen to the hard cut before it,
// or to another gradual transition, still merges with it into one span: the
// material between them is transition, not a scene. So does a hard cut
// that falls inside a gradual transition.
func TestEnforceMinSceneLen_MergesAroundGradualTransitions(t *testing.T) {
	cases := []struct {
		name       string
		in         []SceneTransition
		start, end int
	}{
		{"cut then dissolve", []SceneTransition{
			{Type: TransitionHardCut, StartFrame: 100, EndFrame: 100, Score: 0.6},
			{Type: TransitionDissolve, StartFrame: 107, EndFrame: 120, Score: 0.9},
		}, 99, 120},
		{"cut inside a dissolve", []SceneTransition{
			{Type: TransitionDissolve, StartFrame: 80, EndFrame: 95, Score: 0.9},
			{Type: TransitionHardCut, StartFrame: 95, EndFrame: 95, Score: 0.6},
		}, 80, 95},
		{"two dissolves", []SceneTransition{
			{Type: TransitionDissolve, StartFrame: 80, EndFrame: 95, Score: 0.9},
			{Type: TransitionDissolve, StartFrame: 100, EndFrame: 112, Score: 0.8},
		}, 80, 112},
	}
	for _, c := range cases {
		got := enforceMinSceneLen(c.in, 15)
		if len(got) != 1 || got[0].Type != TransitionDissolve || got[0].StartFrame != c.start || got[0].EndFrame != c.end {
			t.Errorf("%s: got %+v, want one dissolve %d–%d", c.name, got, c.start, c.end)
		}
	}
}

// The short detector owns hard cuts; a legacy fade overlapping a short
// gradual detection passes on its type, and non-overlapping legacy
// dissolves are kept.
func TestMergeShortAndLegacy(t *testing.T) {
	short := []SceneTransition{
		{Type: TransitionHardCut, StartFrame: 50, EndFrame: 50},
		{Type: TransitionDissolve, StartFrame: 200, EndFrame: 230},
	}
	legacy := []SceneTransition{
		{Type: TransitionHardCut, StartFrame: 80, EndFrame: 80},
		{Type: TransitionFadeOut, StartFrame: 120, EndFrame: 231},
		{Type: TransitionDissolve, StartFrame: 400, EndFrame: 460},
	}
	got := mergeShortAndLegacy(short, legacy)
	if len(got) != 3 {
		t.Fatalf("want 3 transitions, got %+v", got)
	}
	if got[0].Type != TransitionHardCut || got[0].StartFrame != 50 {
		t.Fatalf("got[0] = %+v", got[0])
	}
	if got[1].Type != TransitionFadeOut || got[1].StartFrame != 200 || got[1].EndFrame != 230 {
		t.Fatalf("got[1] = %+v", got[1])
	}
	if got[2].Type != TransitionDissolve || got[2].StartFrame != 400 {
		t.Fatalf("got[2] = %+v", got[2])
	}
}

// A fade-in measured on the luma ramp passes its type to the blend that
// covers it; a one-frame marker does not.
func TestMergeShortAndLegacy_FadeInType(t *testing.T) {
	short := []SceneTransition{
		{Type: TransitionDissolve, StartFrame: 34, EndFrame: 57},
		{Type: TransitionDissolve, StartFrame: 200, EndFrame: 220},
	}
	legacy := []SceneTransition{
		{Type: TransitionFadeIn, StartFrame: 35, EndFrame: 46},
		{Type: TransitionFadeIn, StartFrame: 201, EndFrame: 201},
	}
	got := mergeShortAndLegacy(short, legacy)
	if len(got) != 2 {
		t.Fatalf("want 2 transitions, got %+v", got)
	}
	if got[0].Type != TransitionFadeIn || got[0].StartFrame != 34 || got[0].EndFrame != 57 {
		t.Errorf("got[0] = %+v, want a fade-in 34–57", got[0])
	}
	if got[1].Type != TransitionDissolve {
		t.Errorf("got[1] = %+v, want the dissolve unchanged", got[1])
	}
}

func TestLumaThumb_CellMeans(t *testing.T) {
	const w, h = 64, 36
	luma := make([]byte, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			luma[y*w+x] = byte(x / 2 * 4)
		}
	}
	th := lumaThumb(luma, w, h, w)
	if len(th) != ThumbW*ThumbH {
		t.Fatalf("thumb len %d", len(th))
	}
	for cx := 0; cx < ThumbW; cx++ {
		if got, want := th[5*ThumbW+cx], float32(cx*4); got != want {
			t.Fatalf("cell %d: got %v want %v", cx, got, want)
		}
	}
}
