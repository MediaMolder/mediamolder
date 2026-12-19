// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import (
	"image"
	"math"
	"slices"
)

// decoding is how one model's probability map becomes lines: the values the model is
// published with (PaddleOCR's DBPostProcess thresh, unclip_ratio and max_candidates), which
// it is tuned to.
type decoding struct {
	// threshold is the probability above which a map pixel belongs to a text region.
	threshold float32
	// unclip sets how far a region's rectangle is grown: the model is trained to mark a
	// shrunken core of each line, and the rectangle is pushed out by area*unclip/perimeter
	// on every side to get the line back.
	unclip float64
	// maxRegions is the most regions of one map that are looked at, in raster order of
	// their first pixel.
	maxRegions int
}

// minSide is the shortest side, in map pixels, of a region's rectangle that is kept
// (DBPostProcess min_size). After the rectangle is grown it must be at least minSide+2.
const minSide = 3

// run is one row's stretch of pixels above the threshold, x0 to x1 inclusive.
type run struct {
	y, x0, x1 int32
	parent    int32 // union-find, an index into the runs
}

type point struct{ x, y int32 }

// rect is a rotated rectangle: centre (cx, cy), a unit vector (ux, uy) along its long side
// of length long, and a short side of length short at right angles to it.
type rect struct {
	cx, cy, ux, uy float64
	long, short    float64
}

// decode turns the probability map prob, mapW by mapH, into the lines of a picture srcW by
// srcH. One map pixel is perMap source pixels across, in both directions, and the map's
// top-left corner is the picture's. Lines scoring below minScore are left out. The result
// is nil when there are none, and is ordered by the top, then the left, of each Box.
func decode(prob []float32, mapW, mapH int, perMap float64, srcW, srcH int, how decoding, minScore float64) []Line {
	var lines []Line
	var pts, hull []point
	for _, region := range regions(prob, mapW, mapH, how.threshold, how.maxRegions) {
		pts = pts[:0]
		for _, r := range region {
			pts = append(pts, point{r.x0, r.y})
			if r.x1 != r.x0 {
				pts = append(pts, point{r.x1, r.y})
			}
		}
		hull = convexHull(pts, hull[:0])
		rc := minAreaRect(hull)
		if rc.short < minSide {
			continue
		}
		score, ok := meanInside(prob, mapW, mapH, rc)
		if !ok || score < minScore {
			continue
		}
		grow := float64(rc.long*rc.short) * how.unclip / (rc.long + rc.short) // twice the distance
		rc.long += grow
		rc.short += grow
		if rc.short < minSide+2 {
			continue
		}
		if l, ok := line(rc, score, perMap, srcW, srcH); ok {
			lines = append(lines, l)
		}
	}
	slices.SortStableFunc(lines, func(a, b Line) int {
		if a.Box.Min.Y != b.Box.Min.Y {
			return a.Box.Min.Y - b.Box.Min.Y
		}
		return a.Box.Min.X - b.Box.Min.X
	})
	return lines
}

// regions returns the map's regions: sets of pixels above the threshold joined edge to edge
// or corner to corner, each as its rows' runs. They come in raster order of their first
// pixel, and no more than maxRegions of them.
func regions(prob []float32, w, h int, threshold float32, maxRegions int) [][]run {
	var runs []run
	prevFrom, prevTo := 0, 0 // the runs of the row above
	for y := 0; y < h; y++ {
		row := prob[y*w : (y+1)*w]
		from := len(runs)
		for x := 0; x < w; x++ {
			if !(row[x] > threshold) {
				continue
			}
			x0 := x
			for x+1 < w && row[x+1] > threshold {
				x++
			}
			i := int32(len(runs))
			runs = append(runs, run{y: int32(y), x0: int32(x0), x1: int32(x), parent: i})
			for j := prevFrom; j < prevTo; j++ {
				if runs[j].x1 >= int32(x0)-1 && runs[j].x0 <= int32(x)+1 {
					join(runs, i, int32(j))
				}
			}
		}
		prevFrom, prevTo = from, len(runs)
	}
	var out [][]run
	index := map[int32]int{}
	for i := range runs {
		root := find(runs, int32(i))
		n, seen := index[root]
		if !seen {
			if len(out) == maxRegions {
				continue
			}
			n = len(out)
			index[root] = n
			out = append(out, nil)
		}
		out[n] = append(out[n], runs[i])
	}
	return out
}

func find(runs []run, i int32) int32 {
	for runs[i].parent != i {
		runs[i].parent = runs[runs[i].parent].parent
		i = runs[i].parent
	}
	return i
}

// join puts a and b in one set, rooted at the earlier run so that a set's root is its first.
func join(runs []run, a, b int32) {
	a, b = find(runs, a), find(runs, b)
	if a == b {
		return
	}
	if a > b {
		a, b = b, a
	}
	runs[b].parent = a
}

// convexHull returns the convex hull of pts in hull, anticlockwise in ordinary axes, from
// the leftmost (then lowest y) point, with no three points in a line. pts is reordered.
func convexHull(pts, hull []point) []point {
	slices.SortFunc(pts, func(a, b point) int {
		if a.x != b.x {
			return int(a.x - b.x)
		}
		return int(a.y - b.y)
	})
	pts = slices.Compact(pts)
	if len(pts) < 3 {
		return append(hull, pts...)
	}
	cross := func(o, a, b point) int64 {
		return int64(a.x-o.x)*int64(b.y-o.y) - int64(a.y-o.y)*int64(b.x-o.x)
	}
	for _, p := range pts {
		for len(hull) >= 2 && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	lower := len(hull) + 1
	for i := len(pts) - 2; i >= 0; i-- {
		p := pts[i]
		for len(hull) >= lower && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	return hull[:len(hull)-1]
}

// minAreaRect returns the smallest rectangle that holds the hull's points, which has a side
// along one of the hull's edges. The first edge that gives the smallest area is taken. One
// point or none gives a rectangle of no size, and points in a line one of no width.
func minAreaRect(hull []point) rect {
	switch len(hull) {
	case 0:
		return rect{ux: 1}
	case 1:
		return rect{cx: float64(hull[0].x), cy: float64(hull[0].y), ux: 1}
	}
	best, bestArea := rect{}, math.Inf(1)
	for i, a := range hull {
		b := hull[(i+1)%len(hull)]
		ex, ey := float64(b.x-a.x), float64(b.y-a.y)
		n := math.Hypot(ex, ey)
		ux, uy := ex/n, ey/n
		sMin, sMax, tMin, tMax := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, p := range hull {
			px, py := float64(p.x), float64(p.y)
			s := float64(px*ux) + float64(py*uy)
			t := float64(py*ux) - float64(px*uy)
			sMin, sMax = min(sMin, s), max(sMax, s)
			tMin, tMax = min(tMin, t), max(tMax, t)
		}
		along, across := sMax-sMin, tMax-tMin
		if area := float64(along * across); area < bestArea {
			s, t := (sMin+sMax)/2, (tMin+tMax)/2
			bestArea = area
			best = rect{
				cx: float64(s*ux) - float64(t*uy), cy: float64(s*uy) + float64(t*ux),
				ux: ux, uy: uy, long: along, short: across,
			}
		}
		if len(hull) == 2 {
			break
		}
	}
	return best.longFirst()
}

// longFirst returns r with its vector along the longer side, pointing right, or straight
// down when the side is upright: the direction whose slope is in (-90, 90] degrees. A
// square takes the side nearer the horizontal.
func (r rect) longFirst() rect {
	turn := r.short > r.long
	if r.short == r.long {
		turn = math.Abs(r.uy) > math.Abs(r.ux)
	}
	if turn {
		r.ux, r.uy = -r.uy, r.ux
		r.long, r.short = r.short, r.long
	}
	if r.ux < 0 || (r.ux == 0 && r.uy < 0) {
		r.ux, r.uy = -r.ux, -r.uy
	}
	return r
}

// corners returns the rectangle's corners, clockwise on a screen whose y runs down, from
// the corner at the start of the long side on the side the vector's left hand points to:
// the top-left corner of a level rectangle.
func (r rect) corners() [4][2]float64 {
	ax, ay := float64(r.ux*r.long)/2, float64(r.uy*r.long)/2
	bx, by := float64(-r.uy*r.short)/2, float64(r.ux*r.short)/2
	return [4][2]float64{
		{r.cx - ax - bx, r.cy - ay - by},
		{r.cx + ax - bx, r.cy + ay - by},
		{r.cx + ax + bx, r.cy + ay + by},
		{r.cx - ax + bx, r.cy - ay + by},
	}
}

// meanInside returns the mean of the map over the pixels inside r or on its edge, and false
// when there are none.
func meanInside(prob []float32, w, h int, r rect) (float64, bool) {
	c := r.corners()
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, p := range c {
		x0, x1 = min(x0, p[0]), max(x1, p[0])
		y0, y1 = min(y0, p[1]), max(y1, p[1])
	}
	xa, xb := max(int(math.Floor(x0)), 0), min(int(math.Ceil(x1)), w-1)
	ya, yb := max(int(math.Floor(y0)), 0), min(int(math.Ceil(y1)), h-1)
	const slack = 1e-9
	halfLong, halfShort := r.long/2+slack, r.short/2+slack
	sum, n := 0.0, 0
	for y := ya; y <= yb; y++ {
		dy := float64(y) - r.cy
		for x := xa; x <= xb; x++ {
			dx := float64(x) - r.cx
			if math.Abs(float64(dx*r.ux)+float64(dy*r.uy)) <= halfLong &&
				math.Abs(float64(dy*r.ux)-float64(dx*r.uy)) <= halfShort {
				sum += float64(prob[y*w+x])
				n++
			}
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// line maps a rectangle in map pixels to a Line in the picture's. A map pixel's value
// belongs to the pixel's middle, so map position x is the picture's (x+0.5)*perMap. The
// corners and the box are kept inside the picture; a rectangle wholly outside it is dropped.
func line(r rect, score, perMap float64, srcW, srcH int) (Line, bool) {
	r.cx, r.cy = float64((r.cx+0.5)*perMap), float64((r.cy+0.5)*perMap)
	r.long, r.short = float64(r.long*perMap), float64(r.short*perMap)
	q := r.corners()
	first := 0
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for i := range q {
		q[i][0] = min(max(q[i][0], 0), float64(srcW))
		q[i][1] = min(max(q[i][1], 0), float64(srcH))
		x0, x1 = min(x0, q[i][0]), max(x1, q[i][0])
		y0, y1 = min(y0, q[i][1]), max(y1, q[i][1])
		if q[i][1] < q[first][1] || (q[i][1] == q[first][1] && q[i][0] < q[first][0]) {
			first = i
		}
	}
	box := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1)))
	if box.Empty() {
		return Line{}, false
	}
	l := Line{Box: box, Angle: math.Atan2(r.uy, r.ux)*(180/math.Pi) + 0, Score: score}
	for i := range q {
		l.Quad[i] = q[(first+i)%4]
	}
	return l, true
}
