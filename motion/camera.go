// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package motion

import (
	"math"
	"math/rand"
	"sort"
)

// Options are the gates of the camera fit. Start from DefaultOptions and
// change the fields you mean to change: Camera does not replace a zero
// field with its default.
type Options struct {
	MinInliers  int     // post-refit inlier records; a split block counts once per part
	MinCoverage float64 // post-refit inlier area / (Width * Height)
	MaxResidual float64 // pixels; the inlier threshold on the span
	MinZoom     float64 // the span's zoom
	MaxZoom     float64
	MaxRotation float64 // radians; the span's roll
	MaxOffset   int     // largest abs(RefOffset) that may enter a group
	// InferredWeight is the weight of a skipped or direct block relative
	// to a coded block of the same area. It picks the sample and weights
	// the refit. It is not used in coverage. Below 0 it is 0.
	InferredWeight float64

	// GridCols and GridRows divide the visible picture into cells. A
	// block that agrees with the fit occupies the cell that holds its
	// centre, and GroupFit reports how many cells and columns are
	// occupied. Blocks in one part of the picture can pass MinInliers and
	// MinCoverage, and the fit is then untested everywhere else: it is
	// extrapolated there. Below 1, there is no grid: the counts are 0.
	GridCols, GridRows int
	// MinCells and MinColumns reject a fit whose agreeing blocks occupy
	// fewer cells, or fewer columns, of the grid. 0 turns that test off.
	MinCells, MinColumns int
}

// DefaultOptions returns the starting gates. They are not tuned on any
// corpus. The grid is 4 by 3 and its two tests are off.
func DefaultOptions() Options {
	return Options{
		MinInliers:     24,
		MinCoverage:    0.15,
		MaxResidual:    1.5,
		MinZoom:        0.90,
		MaxZoom:        1.10,
		MaxRotation:    2 * math.Pi / 180,
		MaxOffset:      4,
		InferredWeight: 0.25,
		GridCols:       4,
		GridRows:       3,
	}
}

// Frame reasons, in the order they are tested.
const (
	ReasonNoVectors      = "no vectors"
	ReasonNoPicture      = "no picture"
	ReasonNoFrameVectors = "no frame vectors"
	ReasonNoReference    = "no reference"
	ReasonNoRefInRange   = "no reference in range"
	ReasonRejected       = "rejected"
)

// Group reasons. The first three mean no refit exists.
const (
	ReasonTooFewBlocks = "too few blocks"
	ReasonDegenerate   = "degenerate"
	ReasonRefitFailed  = "refit failed"
	ReasonInliers      = "inliers"
	ReasonCoverage     = "coverage"
	ReasonSpread       = "spread" // MinCells or MinColumns
	ReasonZoom         = "zoom"
	ReasonRotation     = "rotation"
)

// GroupFit maps the frame RefOffset slice elements away onto this frame:
//
//	p' = c + Zoom * R(Rotation) * (p - c) - (PanX, PanY)
//
// c is the centre of the visible picture in coded pixels. R rotates
// clockwise in Y-down pixels. Positive PanX is a pan to the right, Zoom
// above 1 is a zoom in. The numbers are that span, not a one-frame step
// derived from it, and a positive RefOffset is not inverted.
//
// A rejected group has OK false and a Reason. Inliers, Coverage, Residual,
// Cells and Columns describe the refit that was judged; they are zero, with
// the fit numbers, when no refit exists.
type GroupFit struct {
	RefOffset  int
	PanX, PanY float64
	Zoom       float64
	Rotation   float64
	Inliers    int
	Coverage   float64
	Residual   float64 // median residual of the post-refit inliers, pixels
	Cells      int     // grid cells the inliers occupy; see Options.GridCols
	Columns    int     // grid columns the inliers occupy
	OK         bool
	Reason     string
}

// Estimate is one frame's result. Groups holds every group that was
// attempted, accepted and rejected, ordered by RefOffset ascending. OK
// means at least one group passed.
type Estimate struct {
	Groups []GroupFit
	OK     bool
	Reason string
}

// Camera matches each record's RefPTS to the slice, writes RefOffset and
// RefKnown on the records (in place, on every frame), and returns one
// Estimate per frame with one similarity fit per reference span.
//
// It does not compose a path across frames and does not divide a span of k
// frames into k steps.
func Camera(frames []Frame, opt Options) []Estimate {
	if frames == nil {
		return nil
	}
	assignOffsets(frames)
	out := make([]Estimate, len(frames))
	for i := range frames {
		out[i] = estimate(&frames[i], opt)
	}
	return out
}

func assignOffsets(frames []Frame) {
	// index is the slice element with that PTS, or -1 when more than one
	// element has it.
	index := make(map[int64]int, len(frames))
	for i := range frames {
		pts := frames[i].PTS
		if pts == NoPTSValue {
			continue
		}
		if _, dup := index[pts]; dup {
			index[pts] = -1
		} else {
			index[pts] = i
		}
	}
	for n := range frames {
		own := frames[n].PTS != NoPTSValue
		vs := frames[n].Vectors
		for k := range vs {
			vs[k].RefOffset, vs[k].RefKnown = 0, false
			if !own || vs[k].RefPTS == NoPTSValue {
				continue
			}
			if r, ok := index[vs[k].RefPTS]; ok && r >= 0 {
				vs[k].RefOffset, vs[k].RefKnown = r-n, true
			}
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func estimate(f *Frame, opt Options) Estimate {
	if len(f.Vectors) == 0 {
		return Estimate{Reason: ReasonNoVectors}
	}
	if f.Width <= 0 || f.Height <= 0 {
		return Estimate{Reason: ReasonNoPicture}
	}
	var anyFrame, anyKnown bool
	groups := map[int][]pair{}
	type blockKey struct{ x, y, w, h, off int }
	seen := map[blockKey]bool{}
	cx, cy := visibleCentre(f)
	for _, v := range f.Vectors {
		// An intra block has no reference to know, so it must not make a
		// frame of field vectors read as one whose references are missing.
		if v.Kind == BlockIntra || v.RefField != FieldFrame {
			continue
		}
		anyFrame = true
		if !v.RefKnown {
			continue
		}
		anyKnown = true
		if abs(v.RefOffset) < 1 || abs(v.RefOffset) > opt.MaxOffset || v.Scale <= 0 || v.W <= 0 || v.H <= 0 {
			continue
		}
		// Records that share a rectangle and a reference are one block:
		// the same picture can sit on both reference lists.
		key := blockKey{v.X, v.Y, v.W, v.H, v.RefOffset}
		if seen[key] {
			continue
		}
		seen[key] = true
		p := pairOf(v, cx, cy)
		if v.Kind == BlockSkipped || v.Kind == BlockDirect {
			p.w *= max(opt.InferredWeight, 0)
		}
		groups[v.RefOffset] = append(groups[v.RefOffset], p)
	}
	switch {
	case !anyFrame:
		return Estimate{Reason: ReasonNoFrameVectors}
	case !anyKnown:
		return Estimate{Reason: ReasonNoReference}
	case len(groups) == 0:
		return Estimate{Reason: ReasonNoRefInRange}
	}
	offs := make([]int, 0, len(groups))
	for off := range groups {
		offs = append(offs, off)
	}
	sort.Ints(offs)
	est := Estimate{Groups: make([]GroupFit, 0, len(offs))}
	v := view{
		picture: float64(f.Width) * float64(f.Height),
		w:       float64(f.Width - f.CropLeft - f.CropRight),
		h:       float64(f.Height - f.CropTop - f.CropBottom),
	}
	for _, off := range offs {
		g := fitGroup(groups[off], v, opt)
		g.RefOffset = off
		est.OK = est.OK || g.OK
		est.Groups = append(est.Groups, g)
	}
	if !est.OK {
		est.Reason = ReasonRejected
	}
	return est
}

// visibleCentre is the centre of the visible picture in coded pixels.
func visibleCentre(f *Frame) (x, y float64) {
	visW := float64(f.Width - f.CropLeft - f.CropRight)
	visH := float64(f.Height - f.CropTop - f.CropBottom)
	return float64(f.CropLeft) + visW/2, float64(f.CropTop) + visH/2
}

// pair is one block: its centre in this frame (d) and the matching point in
// the reference (s), both relative to the visible centre.
type pair struct {
	sx, sy, dx, dy float64
	area, w        float64
}

// pairOf is the pair of a record whose Scale is positive, weighted by its
// area. cx, cy is the visible centre of its frame.
func pairOf(v MotionVector, cx, cy float64) pair {
	dx := float64(v.X) + float64(v.W)/2 - cx
	dy := float64(v.Y) + float64(v.H)/2 - cy
	area := float64(v.W * v.H)
	return pair{
		sx:   dx + float64(v.DX)/float64(v.Scale),
		sy:   dy + float64(v.DY)/float64(v.Scale),
		dx:   dx,
		dy:   dy,
		area: area,
		w:    area,
	}
}

// sim is dst = s * R(theta) * src + (ox, oy) in centred coordinates. The
// camera pan is (-ox, -oy).
type sim struct {
	s, cos, sin, theta, ox, oy float64
}

func (m sim) residual(p pair) float64 {
	px := m.s*(m.cos*p.sx-m.sin*p.sy) + m.ox
	py := m.s*(m.sin*p.sx+m.cos*p.sy) + m.oy
	return math.Hypot(p.dx-px, p.dy-py)
}

const (
	keepSamples = 200
	maxDraws    = 1000
)

type sample struct {
	m      sim
	weight float64
	median float64
	order  int
}

// view is what the gates need of the frame: the coded picture's area, and
// the visible picture's size.
type view struct {
	picture, w, h float64
}

func fitGroup(ps []pair, v view, opt Options) GroupFit {
	if len(ps) < 2 {
		return GroupFit{Reason: ReasonTooFewBlocks}
	}
	rng := rand.New(rand.NewSource(1))
	samples := make([]sample, 0, keepSamples)
	res := make([]float64, 0, len(ps))
	for draw := 0; draw < maxDraws && len(samples) < keepSamples; draw++ {
		i := rng.Intn(len(ps))
		j := rng.Intn(len(ps) - 1)
		if j >= i {
			j++
		}
		m, ok := fromTwo(ps[i], ps[j])
		if !ok {
			continue
		}
		s := sample{m: m, order: len(samples)}
		res = res[:0]
		for _, p := range ps {
			if r := m.residual(p); r <= opt.MaxResidual {
				s.weight += p.w
				res = append(res, r)
			}
		}
		s.median = median(res)
		samples = append(samples, s)
	}
	if len(samples) == 0 {
		return GroupFit{Reason: ReasonDegenerate}
	}
	sort.SliceStable(samples, func(a, b int) bool {
		if samples[a].weight != samples[b].weight {
			return samples[a].weight > samples[b].weight
		}
		if samples[a].median != samples[b].median {
			return samples[a].median < samples[b].median
		}
		return samples[a].order < samples[b].order
	})
	inl := make([]pair, 0, len(ps))
	for _, s := range samples {
		inl = inl[:0]
		for _, p := range ps {
			if s.m.residual(p) <= opt.MaxResidual {
				inl = append(inl, p)
			}
		}
		m, ok := refit(inl)
		if !ok {
			continue
		}
		return judge(m, ps, v, opt)
	}
	return GroupFit{Reason: ReasonRefitFailed}
}

// fromTwo solves the four numbers from two pairs. It fails when the two
// reference points, or the two current points, are less than one coded
// pixel apart.
func fromTwo(a, b pair) (sim, bool) {
	ux, uy := b.sx-a.sx, b.sy-a.sy
	vx, vy := b.dx-a.dx, b.dy-a.dy
	lu, lv := math.Hypot(ux, uy), math.Hypot(vx, vy)
	if lu < 1 || lv < 1 {
		return sim{}, false
	}
	m := sim{s: lv / lu, theta: wrap(math.Atan2(vy, vx) - math.Atan2(uy, ux))}
	m.sin, m.cos = math.Sincos(m.theta)
	m.ox = a.dx - m.s*(m.cos*a.sx-m.sin*a.sy)
	m.oy = a.dy - m.s*(m.sin*a.sx+m.cos*a.sy)
	return m, true
}

// wrap brings an angle into (-pi, pi].
func wrap(t float64) float64 {
	for t > math.Pi {
		t -= 2 * math.Pi
	}
	for t <= -math.Pi {
		t += 2 * math.Pi
	}
	return t
}

// refit is Umeyama's weighted similarity with the rotation's determinant
// held at +1. In two dimensions that has a closed form: with the centred
// sums a = sum w (x . y) and b = sum w (x cross y), the rotation is
// atan2(b, a) and the scale is hypot(a, b) / sum w |x|^2.
func refit(ps []pair) (sim, bool) {
	var sw, mxs, mys, mxd, myd float64
	for _, p := range ps {
		sw += p.w
		mxs += p.w * p.sx
		mys += p.w * p.sy
		mxd += p.w * p.dx
		myd += p.w * p.dy
	}
	if sw <= 0 {
		return sim{}, false
	}
	mxs, mys, mxd, myd = mxs/sw, mys/sw, mxd/sw, myd/sw
	var a, b, spread float64
	for _, p := range ps {
		xs, ys := p.sx-mxs, p.sy-mys
		xd, yd := p.dx-mxd, p.dy-myd
		a += p.w * (xs*xd + ys*yd)
		b += p.w * (xs*yd - ys*xd)
		spread += p.w * (xs*xs + ys*ys)
	}
	if spread/sw < 1e-9 {
		return sim{}, false
	}
	m := sim{s: math.Hypot(a, b) / spread, theta: math.Atan2(b, a)}
	if !(m.s > 0) || math.IsInf(m.s, 0) {
		return sim{}, false
	}
	m.sin, m.cos = math.Sincos(m.theta)
	m.ox = mxd - m.s*(m.cos*mxs-m.sin*mys)
	m.oy = myd - m.s*(m.sin*mxs+m.cos*mys)
	return m, true
}

// judge applies the gates to a refit, after residuals are computed again.
func judge(m sim, ps []pair, v view, opt Options) GroupFit {
	g := GroupFit{PanX: -m.ox, PanY: -m.oy, Zoom: m.s, Rotation: m.theta}
	res := make([]float64, 0, len(ps))
	var area float64
	grid := newGrid(v, opt)
	for _, p := range ps {
		if r := m.residual(p); r <= opt.MaxResidual {
			res = append(res, r)
			area += p.area
			grid.add(p)
		}
	}
	g.Inliers = len(res)
	g.Coverage = area / v.picture
	g.Residual = median(res)
	g.Cells, g.Columns = grid.count()
	switch {
	case g.Inliers < opt.MinInliers:
		g.Reason = ReasonInliers
	case g.Coverage < opt.MinCoverage:
		g.Reason = ReasonCoverage
	case g.Cells < opt.MinCells || g.Columns < opt.MinColumns:
		g.Reason = ReasonSpread
	case g.Zoom < opt.MinZoom || g.Zoom > opt.MaxZoom:
		g.Reason = ReasonZoom
	case math.Abs(g.Rotation) > opt.MaxRotation:
		g.Reason = ReasonRotation
	default:
		g.OK = true
	}
	return g
}

// grid marks the cells of the visible picture that hold a block's centre.
// It is empty, and counts nothing, when the options or the picture give no
// grid.
type grid struct {
	cols, rows int
	w, h       float64
	cell       []bool
}

func newGrid(v view, opt Options) grid {
	if opt.GridCols < 1 || opt.GridRows < 1 || v.w <= 0 || v.h <= 0 {
		return grid{}
	}
	return grid{
		cols: opt.GridCols, rows: opt.GridRows, w: v.w, h: v.h,
		cell: make([]bool, opt.GridCols*opt.GridRows),
	}
}

// add marks the cell of p's centre. A pair's centre is relative to the
// centre of the visible picture; one in the cropped margin takes the
// nearest cell.
func (g grid) add(p pair) {
	if g.cell == nil {
		return
	}
	col := int(math.Floor((p.dx/g.w + 0.5) * float64(g.cols)))
	row := int(math.Floor((p.dy/g.h + 0.5) * float64(g.rows)))
	col = min(max(col, 0), g.cols-1)
	row = min(max(row, 0), g.rows-1)
	g.cell[row*g.cols+col] = true
}

func (g grid) count() (cells, columns int) {
	for col := 0; col < g.cols; col++ {
		any := false
		for row := 0; row < g.rows; row++ {
			if g.cell[row*g.cols+col] {
				cells++
				any = true
			}
		}
		if any {
			columns++
		}
	}
	return cells, columns
}

// median sorts v in place. It is 0 for an empty slice.
func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}
