// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package motion

import (
	"math"
	"reflect"
	"testing"
)

// warp is the camera move a synthetic frame is built from, in the terms of
// GroupFit: dst = c + zoom * R(rot) * (src - c) - (panX, panY).
type warp struct {
	panX, panY, zoom, rot float64
}

// vec returns the record for one block under w, pointing at refPTS. scale is
// the record's Scale; the displacement is rounded to it.
func (w warp) vec(f *Frame, x, y, size, scale int, refPTS int64) MotionVector {
	cx, cy := visibleCentre(f)
	dx := float64(x) + float64(size)/2 - cx + w.panX
	dy := float64(y) + float64(size)/2 - cy + w.panY
	sin, cos := math.Sincos(-w.rot)
	sx := (cos*dx - sin*dy) / w.zoom
	sy := (sin*dx + cos*dy) / w.zoom
	dx -= w.panX
	dy -= w.panY
	return MotionVector{
		X: x, Y: y, W: size, H: size,
		DX:     int(math.Round((sx - dx) * float64(scale))),
		DY:     int(math.Round((sy - dy) * float64(scale))),
		Scale:  scale,
		RefPTS: refPTS,
	}
}

// grid fills f with one 16x16 record per block of the first cols x rows
// blocks, all under w.
func (w warp) grid(f *Frame, cols, rows, scale int, refPTS int64) {
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			f.Vectors = append(f.Vectors, w.vec(f, c*16, r*16, 16, scale, refPTS))
		}
	}
}

// seq returns n empty 320x240 frames with distinct timestamps.
func seq(n int) []Frame {
	fs := make([]Frame, n)
	for i := range fs {
		fs[i] = Frame{PTS: int64(1000 + 40*i), Width: 320, Height: 240}
	}
	return fs
}

func near(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %v, want %v within %v", name, got, want, tol)
	}
}

func oneGroup(t *testing.T, e Estimate) GroupFit {
	t.Helper()
	if len(e.Groups) != 1 {
		t.Fatalf("got %d groups, want 1: %+v", len(e.Groups), e)
	}
	return e.Groups[0]
}

func TestCameraEmptyInputs(t *testing.T) {
	if got := Camera(nil, DefaultOptions()); got != nil {
		t.Errorf("Camera(nil) = %v, want nil", got)
	}
	got := Camera([]Frame{}, DefaultOptions())
	if got == nil || len(got) != 0 {
		t.Errorf("Camera(empty) = %#v, want an empty non-nil slice", got)
	}
}

func TestCameraInlierGate(t *testing.T) {
	fs := seq(2)
	w := warp{panX: 4, zoom: 1}
	for i := 0; i < 23; i++ {
		fs[1].Vectors = append(fs[1].Vectors, w.vec(&fs[1], (i%20)*16, (i/20)*16, 16, 4, fs[0].PTS))
	}
	e := Camera(fs, DefaultOptions())[1]
	if e.OK || e.Reason != ReasonRejected {
		t.Fatalf("frame = %+v, want not OK, %q", e, ReasonRejected)
	}
	g := oneGroup(t, e)
	if g.OK || g.Reason != ReasonInliers || g.Inliers != 23 {
		t.Errorf("group = %+v, want reason %q with 23 inliers", g, ReasonInliers)
	}
}

func TestCameraCoverageGate(t *testing.T) {
	fs := seq(2)
	fs[1].Width, fs[1].Height = 1920, 1088
	warp{panX: 4, zoom: 1}.grid(&fs[1], 6, 4, 4, fs[0].PTS)
	opt := DefaultOptions()
	e := Camera(fs, opt)[1]
	if e.OK || e.Reason != ReasonRejected {
		t.Fatalf("frame = %+v, want not OK, %q", e, ReasonRejected)
	}
	g := oneGroup(t, e)
	if g.Reason != ReasonCoverage || g.Inliers < opt.MinInliers || g.Coverage >= opt.MinCoverage {
		t.Errorf("group = %+v, want reason %q", g, ReasonCoverage)
	}
}

func TestCameraPanWithOutliers(t *testing.T) {
	fs := seq(2)
	const p = 6.25
	warp{panX: p, zoom: 1}.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	for _, i := range []int{3, 57, 111, 200, 288} {
		fs[1].Vectors[i].DX = -400
		fs[1].Vectors[i].DY = 300 + i
	}
	if fs[1].Vectors[0].DX <= 0 {
		t.Fatalf("a pan to the right must have positive DX, got %d", fs[1].Vectors[0].DX)
	}
	e := Camera(fs, DefaultOptions())[1]
	if !e.OK || e.Reason != "" {
		t.Fatalf("frame = %+v, want OK", e)
	}
	g := oneGroup(t, e)
	if !g.OK || g.Reason != "" || g.RefOffset != -1 {
		t.Fatalf("group = %+v, want OK at offset -1", g)
	}
	near(t, "PanX", g.PanX, p, 1e-3)
	near(t, "PanY", g.PanY, 0, 1e-3)
	near(t, "Zoom", g.Zoom, 1, 1e-4)
	if g.Inliers != 295 {
		t.Errorf("Inliers = %d, want 295", g.Inliers)
	}
	if g.Residual > DefaultOptions().MaxResidual {
		t.Errorf("Residual = %v above MaxResidual", g.Residual)
	}
}

// zoomIn is a zoom whose quarter-pixel vectors are exact on a 16-pixel grid.
const zoomIn = 16.0 / 15.0

func TestCameraZoomAboutVisibleCentre(t *testing.T) {
	for _, crop := range []int{0, 8} {
		fs := seq(2)
		fs[1].Height += crop
		fs[1].CropBottom = crop
		warp{zoom: zoomIn}.grid(&fs[1], 20, 15, 4, fs[0].PTS)
		e := Camera(fs, DefaultOptions())[1]
		if !e.OK {
			t.Fatalf("crop %d: frame = %+v, want OK", crop, e)
		}
		g := oneGroup(t, e)
		near(t, "Zoom", g.Zoom, zoomIn, 1e-4)
		near(t, "PanX", g.PanX, 0, 1e-3)
		near(t, "PanY", g.PanY, 0, 1e-3)
	}
}

func TestCameraSpanIsNotDivided(t *testing.T) {
	fs := seq(4)
	const p = 16
	warp{panX: p, zoom: zoomIn}.grid(&fs[3], 20, 15, 4, fs[0].PTS)
	e := Camera(fs, DefaultOptions())[3]
	if !e.OK {
		t.Fatalf("frame = %+v, want OK", e)
	}
	g := oneGroup(t, e)
	if g.RefOffset != -3 {
		t.Errorf("RefOffset = %d, want -3", g.RefOffset)
	}
	near(t, "Zoom", g.Zoom, zoomIn, 1e-4)
	near(t, "PanX", g.PanX, p, 1e-3)
	near(t, "PanY", g.PanY, 0, 1e-3)
	for _, v := range fs[3].Vectors {
		if !v.RefKnown || v.RefOffset != -3 {
			t.Fatalf("record offset = %d known %v, want -3 true", v.RefOffset, v.RefKnown)
		}
	}
}

func TestCameraRollIsClockwisePositive(t *testing.T) {
	fs := seq(2)
	const roll = 0.01
	warp{zoom: 1, rot: roll}.grid(&fs[1], 20, 15, 1<<16, fs[0].PTS)
	// A point above the centre moves right under a positive roll, so the
	// block there came from the left: its reference is at smaller x.
	top := fs[1].Vectors[10]
	if top.DX >= 0 {
		t.Fatalf("block above the centre has DX %d, want negative", top.DX)
	}
	e := Camera(fs, DefaultOptions())[1]
	if !e.OK {
		t.Fatalf("frame = %+v, want OK", e)
	}
	g := oneGroup(t, e)
	near(t, "Rotation", g.Rotation, roll, 1e-4)
	near(t, "PanX", g.PanX, 0, 1e-3)
	near(t, "PanY", g.PanY, 0, 1e-3)
}

func TestCameraForwardReferenceIsNotInverted(t *testing.T) {
	const p = 6.25
	for _, n := range []int{1, 0} {
		fs := seq(3)
		warp{panX: p, zoom: 1}.grid(&fs[n], 20, 15, 4, fs[n+1].PTS)
		e := Camera(fs, DefaultOptions())[n]
		if !e.OK {
			t.Fatalf("element %d: frame = %+v, want OK", n, e)
		}
		g := oneGroup(t, e)
		if g.RefOffset != 1 {
			t.Errorf("element %d: RefOffset = %d, want +1", n, g.RefOffset)
		}
		near(t, "PanX", g.PanX, p, 1e-3)
		near(t, "PanY", g.PanY, 0, 1e-3)
	}
}

func TestCameraBothDirectionsAreSeparateGroups(t *testing.T) {
	fs := seq(3)
	warp{panX: 4, zoom: 1}.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	warp{panX: -4, zoom: 1}.grid(&fs[1], 20, 15, 4, fs[2].PTS)
	e := Camera(fs, DefaultOptions())[1]
	if !e.OK || len(e.Groups) != 2 {
		t.Fatalf("frame = %+v, want two groups", e)
	}
	if e.Groups[0].RefOffset != -1 || e.Groups[1].RefOffset != 1 {
		t.Fatalf("offsets = %d, %d, want -1, +1", e.Groups[0].RefOffset, e.Groups[1].RefOffset)
	}
	near(t, "back PanX", e.Groups[0].PanX, 4, 1e-3)
	near(t, "forward PanX", e.Groups[1].PanX, -4, 1e-3)
}

func TestCameraFrameReasons(t *testing.T) {
	pan := warp{panX: 4, zoom: 1}

	t.Run("out of range", func(t *testing.T) {
		fs := seq(6)
		pan.grid(&fs[5], 20, 15, 4, fs[0].PTS)
		e := Camera(fs, DefaultOptions())[5]
		if e.OK || e.Reason != ReasonNoRefInRange || len(e.Groups) != 0 {
			t.Errorf("frame = %+v, want %q", e, ReasonNoRefInRange)
		}
		if v := fs[5].Vectors[0]; !v.RefKnown || v.RefOffset != -5 {
			t.Errorf("record offset = %d known %v, want -5 true", v.RefOffset, v.RefKnown)
		}
		opt := DefaultOptions()
		opt.MaxOffset = 5
		if e := Camera(fs, opt)[5]; !e.OK {
			t.Errorf("MaxOffset 5: frame = %+v, want OK", e)
		}
	})

	t.Run("field vectors only", func(t *testing.T) {
		fs := seq(2)
		pan.grid(&fs[1], 20, 15, 4, fs[0].PTS)
		for i := range fs[1].Vectors {
			fs[1].Vectors[i].RefField = FieldTop
		}
		if e := Camera(fs, DefaultOptions())[1]; e.OK || e.Reason != ReasonNoFrameVectors {
			t.Errorf("frame = %+v, want %q", e, ReasonNoFrameVectors)
		}
	})

	t.Run("field vectors and an intra block", func(t *testing.T) {
		fs := seq(2)
		pan.grid(&fs[1], 20, 15, 4, fs[0].PTS)
		for i := range fs[1].Vectors {
			fs[1].Vectors[i].RefField = FieldTop
		}
		fs[1].Vectors = append(fs[1].Vectors, MotionVector{
			X: 0, Y: 0, W: 16, H: 16, Scale: 1, RefPTS: NoPTSValue, Kind: BlockIntra,
		})
		if e := Camera(fs, DefaultOptions())[1]; e.OK || e.Reason != ReasonNoFrameVectors {
			t.Errorf("frame = %+v, want %q", e, ReasonNoFrameVectors)
		}
	})

	t.Run("own timestamp", func(t *testing.T) {
		fs := seq(1)
		pan.grid(&fs[0], 20, 15, 4, fs[0].PTS)
		e := Camera(fs, DefaultOptions())[0]
		if e.OK || e.Reason != ReasonNoRefInRange {
			t.Errorf("frame = %+v, want %q", e, ReasonNoRefInRange)
		}
		if v := fs[0].Vectors[0]; !v.RefKnown || v.RefOffset != 0 {
			t.Errorf("record offset = %d known %v, want 0 true", v.RefOffset, v.RefKnown)
		}
	})

	t.Run("no vectors", func(t *testing.T) {
		fs := seq(2)
		pan.grid(&fs[0], 20, 15, 4, fs[1].PTS)
		fs[1].Width = 0
		if e := Camera(fs, DefaultOptions())[1]; e.OK || e.Reason != ReasonNoVectors {
			t.Errorf("frame = %+v, want %q", e, ReasonNoVectors)
		}
	})

	t.Run("no picture", func(t *testing.T) {
		fs := seq(2)
		pan.grid(&fs[1], 20, 15, 4, fs[0].PTS)
		fs[1].Width = 0
		if e := Camera(fs, DefaultOptions())[1]; e.OK || e.Reason != ReasonNoPicture {
			t.Errorf("frame = %+v, want %q", e, ReasonNoPicture)
		}
	})

	t.Run("reference not in the slice", func(t *testing.T) {
		fs := seq(2)
		pan.grid(&fs[1], 20, 15, 4, 77)
		if e := Camera(fs, DefaultOptions())[1]; e.OK || e.Reason != ReasonNoReference {
			t.Errorf("frame = %+v, want %q", e, ReasonNoReference)
		}
	})

	t.Run("duplicate timestamp", func(t *testing.T) {
		fs := seq(3)
		fs[1].PTS = fs[0].PTS
		pan.grid(&fs[2], 20, 15, 4, fs[0].PTS)
		if e := Camera(fs, DefaultOptions())[2]; e.OK || e.Reason != ReasonNoReference {
			t.Errorf("frame = %+v, want %q", e, ReasonNoReference)
		}
	})

	t.Run("no timestamp", func(t *testing.T) {
		fs := seq(2)
		pan.grid(&fs[1], 20, 15, 4, fs[0].PTS)
		fs[1].PTS = NoPTSValue
		if e := Camera(fs, DefaultOptions())[1]; e.OK || e.Reason != ReasonNoReference {
			t.Errorf("frame without PTS = %+v, want %q", e, ReasonNoReference)
		}
		fs = seq(2)
		pan.grid(&fs[1], 20, 15, 4, NoPTSValue)
		fs[0].PTS = NoPTSValue
		if e := Camera(fs, DefaultOptions())[1]; e.OK || e.Reason != ReasonNoReference {
			t.Errorf("reference without PTS = %+v, want %q", e, ReasonNoReference)
		}
	})
}

func TestCameraOverwritesOffsets(t *testing.T) {
	fs := seq(2)
	warp{panX: 4, zoom: 1}.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	fs[1].Vectors[0].RefOffset, fs[1].Vectors[0].RefKnown = 9, true
	fs[1].Vectors[1].RefPTS = 77
	fs[1].Vectors[1].RefOffset, fs[1].Vectors[1].RefKnown = -2, true
	first := Camera(fs, DefaultOptions())
	if v := fs[1].Vectors[0]; v.RefOffset != -1 || !v.RefKnown {
		t.Errorf("stale offset kept: %d known %v", v.RefOffset, v.RefKnown)
	}
	if v := fs[1].Vectors[1]; v.RefOffset != 0 || v.RefKnown {
		t.Errorf("unmatched record: offset %d known %v, want 0 false", v.RefOffset, v.RefKnown)
	}
	if second := Camera(fs, DefaultOptions()); !reflect.DeepEqual(first, second) {
		t.Errorf("second run differs:\n%+v\n%+v", first, second)
	}
}

func TestCameraIntraAndDuplicateBlocks(t *testing.T) {
	fs := seq(2)
	w := warp{panX: 4, zoom: 1}
	w.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	// The same picture on both reference lists: every block twice.
	fs[1].Vectors = append(fs[1].Vectors, fs[1].Vectors...)
	// An intra block has no reference and is not evidence.
	fs[1].Vectors = append(fs[1].Vectors, MotionVector{
		X: 0, Y: 0, W: 16, H: 16, Scale: 1, RefPTS: NoPTSValue, Kind: BlockIntra,
	})
	g := oneGroup(t, Camera(fs, DefaultOptions())[1])
	if g.Inliers != 300 {
		t.Errorf("Inliers = %d, want 300", g.Inliers)
	}
	near(t, "Coverage", g.Coverage, 1, 1e-9)
}

func TestCameraIgnoresBlocksWithNoArea(t *testing.T) {
	fs := seq(2)
	w := warp{panX: 4, zoom: 1}
	w.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	for _, size := range [][2]int{{-16, 16}, {16, -16}, {0, 16}, {16, 0}} {
		v := w.vec(&fs[1], 0, 0, 16, 4, fs[0].PTS)
		v.W, v.H = size[0], size[1]
		fs[1].Vectors = append(fs[1].Vectors, v)
	}
	g := oneGroup(t, Camera(fs, DefaultOptions())[1])
	if !g.OK || g.Inliers != 300 {
		t.Errorf("group = %+v, want OK with 300 inliers", g)
	}
	near(t, "Coverage", g.Coverage, 1, 1e-9)
}

func TestCameraNegativeInferredWeightIsZero(t *testing.T) {
	fit := func(weight float64) GroupFit {
		fs := seq(2)
		warp{panX: 4, zoom: 1}.grid(&fs[1], 20, 15, 4, fs[0].PTS)
		for i := range fs[1].Vectors {
			if i%4 != 0 {
				fs[1].Vectors[i].Kind = BlockSkipped
			}
		}
		opt := DefaultOptions()
		opt.InferredWeight = weight
		return oneGroup(t, Camera(fs, opt)[1])
	}
	zero, neg := fit(0), fit(-1)
	if !zero.OK {
		t.Fatalf("weight 0: group = %+v, want OK", zero)
	}
	if neg != zero {
		t.Errorf("weight -1: group = %+v, want the weight 0 group %+v", neg, zero)
	}
}

// A block the stream split into parts counts once per part and weighs what
// the whole block would.
func TestCameraSplitBlocksWeighAsOne(t *testing.T) {
	w := warp{panX: 4, zoom: 1}
	whole, parts := seq(2), seq(2)
	w.grid(&whole[1], 20, 15, 4, whole[0].PTS)
	for r := 0; r < 15; r++ {
		for c := 0; c < 20; c++ {
			if (r+c)%2 == 0 {
				parts[1].Vectors = append(parts[1].Vectors, w.vec(&parts[1], c*16, r*16, 16, 4, parts[0].PTS))
				continue
			}
			for q := 0; q < 16; q++ {
				parts[1].Vectors = append(parts[1].Vectors,
					w.vec(&parts[1], c*16+4*(q&3), r*16+4*(q>>2), 4, 4, parts[0].PTS))
			}
		}
	}
	a := oneGroup(t, Camera(whole, DefaultOptions())[1])
	b := oneGroup(t, Camera(parts, DefaultOptions())[1])
	if !a.OK || !b.OK {
		t.Fatalf("groups = %+v and %+v, want both OK", a, b)
	}
	if a.Inliers != 300 || b.Inliers != 150+150*16 {
		t.Errorf("Inliers = %d and %d, want 300 and %d", a.Inliers, b.Inliers, 150+150*16)
	}
	near(t, "PanX", b.PanX, a.PanX, 1e-9)
	near(t, "PanY", b.PanY, a.PanY, 1e-9)
	near(t, "Zoom", b.Zoom, a.Zoom, 1e-9)
	near(t, "Coverage", b.Coverage, a.Coverage, 1e-9)
}

func TestCameraInferredWeightIsNotCoverage(t *testing.T) {
	fs := seq(2)
	warp{panX: 4, zoom: 1}.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	for i := range fs[1].Vectors {
		fs[1].Vectors[i].Kind = BlockSkipped
	}
	g := oneGroup(t, Camera(fs, DefaultOptions())[1])
	if !g.OK {
		t.Fatalf("group = %+v, want OK", g)
	}
	near(t, "Coverage", g.Coverage, 1, 1e-9)
}

func TestCameraSpanGates(t *testing.T) {
	t.Run("zoom", func(t *testing.T) {
		fs := seq(2)
		warp{zoom: 1.25}.grid(&fs[1], 20, 15, 1<<16, fs[0].PTS)
		e := Camera(fs, DefaultOptions())[1]
		g := oneGroup(t, e)
		if e.OK || g.Reason != ReasonZoom {
			t.Fatalf("group = %+v, want %q", g, ReasonZoom)
		}
		near(t, "Zoom", g.Zoom, 1.25, 1e-4)
		if g.Inliers != 300 {
			t.Errorf("a rejected group keeps its inlier count, got %d", g.Inliers)
		}
	})
	t.Run("rotation", func(t *testing.T) {
		fs := seq(2)
		warp{zoom: 1, rot: 0.1}.grid(&fs[1], 20, 15, 1<<16, fs[0].PTS)
		g := oneGroup(t, Camera(fs, DefaultOptions())[1])
		if g.OK || g.Reason != ReasonRotation {
			t.Fatalf("group = %+v, want %q", g, ReasonRotation)
		}
		near(t, "Rotation", g.Rotation, 0.1, 1e-4)
	})
}

func TestCameraGroupsWithoutRefit(t *testing.T) {
	t.Run("too few blocks", func(t *testing.T) {
		fs := seq(2)
		warp{panX: 4, zoom: 1}.grid(&fs[1], 1, 1, 4, fs[0].PTS)
		e := Camera(fs, DefaultOptions())[1]
		g := oneGroup(t, e)
		if e.Reason != ReasonRejected || g.Reason != ReasonTooFewBlocks {
			t.Errorf("frame = %+v, want group reason %q", e, ReasonTooFewBlocks)
		}
		if g.Inliers != 0 || g.Zoom != 0 || g.Coverage != 0 {
			t.Errorf("a group with no refit carries numbers: %+v", g)
		}
	})
	t.Run("degenerate", func(t *testing.T) {
		fs := seq(2)
		fs[1].Vectors = []MotionVector{
			{X: 0, Y: 0, W: 16, H: 16, DX: 16, Scale: 4, RefPTS: fs[0].PTS},
			{X: 4, Y: 4, W: 8, H: 8, DX: 16, Scale: 4, RefPTS: fs[0].PTS},
		}
		g := oneGroup(t, Camera(fs, DefaultOptions())[1])
		if g.OK || g.Reason != ReasonDegenerate {
			t.Errorf("group = %+v, want %q", g, ReasonDegenerate)
		}
	})
}

func TestCentre(t *testing.T) {
	if x, y := (MotionVector{X: 32, Y: 48, W: 16, H: 8}).Centre(); x != 40 || y != 52 {
		t.Errorf("Centre = %d, %d, want 40, 52", x, y)
	}
}
