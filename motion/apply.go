// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package motion

import "math"

// sim is g as the map the fit was judged with. ok is false when g holds no
// fit: a group with no refit has a zero Zoom.
func (g GroupFit) sim() (m sim, ok bool) {
	if !(g.Zoom > 0) || math.IsInf(g.Zoom, 0) {
		return sim{}, false
	}
	m = sim{s: g.Zoom, theta: g.Rotation, ox: -g.PanX, oy: -g.PanY}
	m.sin, m.cos = math.Sincos(m.theta)
	return m, true
}

// At evaluates g at one block of f, the frame g was fitted on.
//
// dx, dy is the vector g predicts for the block: what the record's DX, DY
// would be if the block moved exactly with the camera. It has the record's
// sign and units: it points from the block's centre to where the block came
// from in the reference, in 1/v.Scale pixels.
//
// distance is how far the record is from g, in pixels of f: the distance
// between the block's centre and the point g maps the record's reference
// point to. It is the number Camera compares with Options.MaxResidual, so a
// record agrees with g when distance is at most MaxResidual. The vector
// difference (v.DX-dx, v.DY-dy)/v.Scale, measured in the reference, is
// distance divided by g.Zoom.
//
// v should be a record whose reference is the one g was fitted against:
// one with v.RefOffset equal to g.RefOffset. distance means nothing for a
// BlockIntra record, which has no vector.
//
// ok is false, with zeros, when g holds no fit (a group with no refit) or
// v.Scale is not positive.
func (g GroupFit) At(f Frame, v MotionVector) (dx, dy, distance float64, ok bool) {
	m, ok := g.sim()
	if !ok || v.Scale <= 0 {
		return 0, 0, 0, false
	}
	cx, cy := visibleCentre(&f)
	p := pairOf(v, cx, cy)
	// The reference point g maps onto the block's centre.
	ux, uy := (p.dx-m.ox)/m.s, (p.dy-m.oy)/m.s
	sx := m.cos*ux + m.sin*uy
	sy := -m.sin*ux + m.cos*uy
	scale := float64(v.Scale)
	return (sx - p.dx) * scale, (sy - p.dy) * scale, m.residual(p), true
}

// Matrix returns g as a row-major 2x3 matrix that maps a point of the
// reference frame to where it is in f, the frame g was fitted on, in coded
// pixels: the space of MotionVector.X and Y.
//
//	x' = m[0]*x + m[1]*y + m[2]
//	y' = m[3]*x + m[4]*y + m[5]
//
// It is the zero matrix when g holds no fit.
func (g GroupFit) Matrix(f Frame) [6]float64 {
	cx, cy := visibleCentre(&f)
	return g.matrix(cx, cy)
}

// VisibleMatrix is Matrix in pixels of the visible picture, the frame a
// caller draws on: coded pixels less (f.CropLeft, f.CropTop).
func (g GroupFit) VisibleMatrix(f Frame) [6]float64 {
	cx, cy := visibleCentre(&f)
	return g.matrix(cx-float64(f.CropLeft), cy-float64(f.CropTop))
}

// matrix is p' = c + Zoom * R(Rotation) * (p - c) - (PanX, PanY) for the
// centre c in the caller's pixel space.
func (g GroupFit) matrix(cx, cy float64) [6]float64 {
	m, ok := g.sim()
	if !ok {
		return [6]float64{}
	}
	a, b := m.s*m.cos, m.s*m.sin
	return [6]float64{
		a, -b, cx - (a*cx - b*cy) + m.ox,
		b, a, cy - (b*cx + a*cy) + m.oy,
	}
}
