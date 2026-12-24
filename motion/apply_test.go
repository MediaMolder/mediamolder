// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package motion

import (
	"math"
	"sort"
	"testing"
)

// cropped returns two frames whose visible picture is offset from the coded
// one on the left and the top, the second filled with blocks under w and a
// block of outliers.
func cropped(w warp, scale int) []Frame {
	fs := seq(2)
	for i := range fs {
		fs[i].CropLeft, fs[i].CropTop, fs[i].CropBottom = 16, 24, 8
	}
	w.grid(&fs[1], 20, 15, scale, fs[0].PTS)
	for i := 0; i < 20; i++ {
		fs[1].Vectors[i].DX += 9 * scale
		fs[1].Vectors[i].DY -= 5 * scale
	}
	return fs
}

// formula applies the documented map of g to a point of the reference, in
// coded pixels, without using any code of the package but the fit's fields.
func formula(g GroupFit, f Frame, x, y float64) (float64, float64) {
	cx := float64(f.CropLeft) + float64(f.Width-f.CropLeft-f.CropRight)/2
	cy := float64(f.CropTop) + float64(f.Height-f.CropTop-f.CropBottom)/2
	sin, cos := math.Sincos(g.Rotation)
	ux, uy := x-cx, y-cy
	return cx + g.Zoom*(cos*ux-sin*uy) - g.PanX, cy + g.Zoom*(sin*ux+cos*uy) - g.PanY
}

// refPoint is the point of the reference a record's block came from.
func refPoint(v MotionVector) (float64, float64) {
	return float64(v.X) + float64(v.W)/2 + float64(v.DX)/float64(v.Scale),
		float64(v.Y) + float64(v.H)/2 + float64(v.DY)/float64(v.Scale)
}

func TestAtDistanceIsTheResidualTheFitWasJudgedOn(t *testing.T) {
	opt := DefaultOptions()
	fs := cropped(warp{panX: 5, panY: -3, zoom: 1.03, rot: 0.01}, 4)
	g := oneGroup(t, Camera(fs, opt)[1])
	if !g.OK {
		t.Fatalf("group = %+v, want OK", g)
	}
	f := fs[1]
	m, ok := g.sim()
	if !ok {
		t.Fatal("the group holds no fit")
	}
	cx, cy := visibleCentre(&f)
	var agree []float64
	for i, v := range f.Vectors {
		_, _, d, ok := g.At(f, v)
		if !ok {
			t.Fatalf("record %d: not ok", i)
		}
		// The residual the fit computes for this block, exactly.
		if in := m.residual(pairOf(v, cx, cy)); d != in {
			t.Fatalf("record %d: distance %v, internal residual %v", i, d, in)
		}
		// And the documented formula, worked out here.
		rx, ry := refPoint(v)
		px, py := formula(g, f, rx, ry)
		want := math.Hypot(float64(v.X)+float64(v.W)/2-px, float64(v.Y)+float64(v.H)/2-py)
		near(t, "distance", d, want, 1e-9)
		if d <= opt.MaxResidual {
			agree = append(agree, d)
		}
	}
	// It is the number the gates used: the same blocks agree.
	if len(agree) != g.Inliers || g.Inliers != 280 {
		t.Errorf("%d records within MaxResidual, the fit has %d inliers, want 280", len(agree), g.Inliers)
	}
	sort.Float64s(agree)
	near(t, "median distance", (agree[len(agree)/2-1]+agree[len(agree)/2])/2, g.Residual, 1e-12)
}

func TestAtPredictsTheRecordsVector(t *testing.T) {
	const scale = 1 << 12 // fine enough that rounding the vectors is nothing
	w := warp{panX: 5, panY: -3, zoom: 1.03, rot: 0.01}
	fs := cropped(w, scale)
	f := fs[1]
	g := oneGroup(t, Camera(fs, DefaultOptions())[1])
	for i, v := range f.Vectors {
		dx, dy, d, ok := g.At(f, v)
		if !ok {
			t.Fatalf("record %d: not ok", i)
		}
		// How far the record's vector is from the prediction, in pixels
		// of the reference, is the distance divided by the zoom.
		off := math.Hypot(float64(v.DX)-dx, float64(v.DY)-dy) / scale
		near(t, "vector difference", off, d/g.Zoom, 1e-6)
		if i < 20 {
			near(t, "an outlier's distance", off, math.Hypot(9, 5), 1e-2)
			continue
		}
		// A block that moved with the camera: the prediction is its
		// own vector, in its own sign and units.
		near(t, "dx", dx, float64(v.DX), 0.01*scale)
		near(t, "dy", dy, float64(v.DY), 0.01*scale)
	}

	// A pan to the right: the block came from further right.
	fs = seq(2)
	warp{panX: 4, zoom: 1}.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	g = oneGroup(t, Camera(fs, DefaultOptions())[1])
	dx, dy, d, _ := g.At(fs[1], fs[1].Vectors[37])
	near(t, "dx of a pan right by 4", dx, 16, 1e-9)
	near(t, "dy", dy, 0, 1e-9)
	near(t, "distance", d, 0, 1e-9)
}

func TestMatrixIsTheFormula(t *testing.T) {
	fs := cropped(warp{panX: 5, panY: -3, zoom: 1.03, rot: 0.01}, 4)
	f := fs[1]
	g := oneGroup(t, Camera(fs, DefaultOptions())[1])
	coded, visible := g.Matrix(f), g.VisibleMatrix(f)
	apply := func(m [6]float64, x, y float64) (float64, float64) {
		return m[0]*x + m[1]*y + m[2], m[3]*x + m[4]*y + m[5]
	}
	left, top := float64(f.CropLeft), float64(f.CropTop)
	for i, v := range f.Vectors {
		rx, ry := refPoint(v)
		wx, wy := formula(g, f, rx, ry)
		x, y := apply(coded, rx, ry)
		near(t, "coded x", x, wx, 1e-9)
		near(t, "coded y", y, wy, 1e-9)
		x, y = apply(visible, rx-left, ry-top)
		near(t, "visible x", x, wx-left, 1e-9)
		near(t, "visible y", y, wy-top, 1e-9)
		// A block that agrees with the fit: its reference point lands
		// on its centre, to within the distance At reports.
		_, _, d, _ := g.At(f, v)
		x, y = apply(coded, rx, ry)
		near(t, "landing distance", math.Hypot(float64(v.X)+float64(v.W)/2-x, float64(v.Y)+float64(v.H)/2-y), d, 1e-9)
		if t.Failed() {
			t.Fatalf("record %d", i)
		}
	}
	// The two spaces differ when there is a crop on the left or the top.
	if coded[2] == visible[2] || coded[5] == visible[5] {
		t.Errorf("coded %v and visible %v have the same translation", coded, visible)
	}
	near(t, "zoom", math.Hypot(coded[0], coded[3]), g.Zoom, 1e-12)
}

func TestApplyWithoutAFit(t *testing.T) {
	fs := seq(2)
	warp{panX: 4, zoom: 1}.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	v := fs[1].Vectors[0]
	for _, g := range []GroupFit{{}, {Reason: ReasonTooFewBlocks}, {Zoom: math.Inf(1)}, {Zoom: math.NaN()}} {
		if dx, dy, d, ok := g.At(fs[1], v); ok || dx != 0 || dy != 0 || d != 0 {
			t.Errorf("%+v: At = %v, %v, %v, %t", g, dx, dy, d, ok)
		}
		if m := g.Matrix(fs[1]); m != [6]float64{} {
			t.Errorf("%+v: Matrix = %v", g, m)
		}
		if m := g.VisibleMatrix(fs[1]); m != [6]float64{} {
			t.Errorf("%+v: VisibleMatrix = %v", g, m)
		}
	}
	g := oneGroup(t, Camera(fs, DefaultOptions())[1])
	v.Scale = 0
	if _, _, _, ok := g.At(fs[1], v); ok {
		t.Error("a record with no scale: ok")
	}
}
