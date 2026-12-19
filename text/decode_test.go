// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import (
	"image"
	"math"
	"testing"
)

// probMap is a probability map for tests: everything is 0 until something is drawn.
type probMap struct {
	w, h int
	v    []float32
}

func newMap(w, h int) *probMap { return &probMap{w: w, h: h, v: make([]float32, w*h)} }

// fill sets the pixels x0..x1, y0..y1 inclusive.
func (m *probMap) fill(x0, y0, x1, y1 int, p float32) *probMap {
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			m.v[y*m.w+x] = p
		}
	}
	return m
}

// turned sets the pixels inside a rectangle of the given size, centred on (cx, cy), whose
// long side slopes by deg degrees: positive runs down to the right on screen.
func (m *probMap) turned(cx, cy, long, short, deg float64, p float32) *probMap {
	ux, uy := math.Cos(deg*math.Pi/180), math.Sin(deg*math.Pi/180)
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			if math.Abs(dx*ux+dy*uy) <= long/2 && math.Abs(dy*ux-dx*uy) <= short/2 {
				m.v[y*m.w+x] = p
			}
		}
	}
	return m
}

// published is the decoding the first DB models were published with.
var published = decoding{threshold: 0.3, unclip: 1.5, maxRegions: 1000}

func (m *probMap) lines(perMap float64, minScore float64) []Line {
	return decode(m.v, m.w, m.h, perMap, int(float64(m.w)*perMap), int(float64(m.h)*perMap), published, minScore)
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// A level block of the map comes back as a level rectangle, grown by the unclip distance,
// in the picture's pixels, with the block's value as its score.
func TestDecodeLevelRegion(t *testing.T) {
	// Pixels 20..119 by 40..59: corners at 20 and 119, so 99 by 19 between pixel middles.
	m := newMap(160, 96).fill(20, 40, 119, 59, 0.9)
	for _, perMap := range []float64{1, 2, 1.5} {
		got := m.lines(perMap, 0.6)
		if len(got) != 1 {
			t.Fatalf("scale %g: %d lines, want 1", perMap, len(got))
		}
		l := got[0]
		grow := 99.0 * 19 * published.unclip / (99 + 19) / 2 // on each side
		x0, x1 := (20+0.5-grow)*perMap, (119+0.5+grow)*perMap
		y0, y1 := (40+0.5-grow)*perMap, (59+0.5+grow)*perMap
		want := [4][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
		for i := range want {
			if !near(l.Quad[i][0], want[i][0], 1e-9) || !near(l.Quad[i][1], want[i][1], 1e-9) {
				t.Errorf("scale %g: corner %d is %v, want %v", perMap, i, l.Quad[i], want[i])
			}
		}
		wantBox := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1)))
		if l.Box != wantBox {
			t.Errorf("scale %g: box %v, want %v", perMap, l.Box, wantBox)
		}
		if l.Angle != 0 || math.Signbit(l.Angle) {
			t.Errorf("scale %g: angle %g, want 0", perMap, l.Angle)
		}
		if !near(l.Score, 0.9, 1e-6) {
			t.Errorf("scale %g: score %g, want 0.9", perMap, l.Score)
		}
	}
}

// clockwise reports whether q runs clockwise on a screen whose y runs down.
func clockwise(q [4][2]float64) bool {
	sum := 0.0
	for i := range q {
		j := (i + 1) % 4
		sum += q[i][0]*q[j][1] - q[j][0]*q[i][1]
	}
	return sum > 0
}

// A turned block comes back with its slope, in (-90, 90], and its corners clockwise from
// the one with the smallest y.
func TestDecodeTurnedRegion(t *testing.T) {
	for _, deg := range []float64{0, 5, -5, 30, -30, 45, -45, 60, -60, 85, -85, 90} {
		m := newMap(256, 256).turned(128, 128, 120, 24, deg, 0.8)
		got := m.lines(1, 0.6)
		if len(got) != 1 {
			t.Fatalf("%g degrees: %d lines, want 1", deg, len(got))
		}
		l := got[0]
		if !(l.Angle > -90 && l.Angle <= 90) {
			t.Errorf("%g degrees: angle %g is outside (-90, 90]", deg, l.Angle)
		}
		// A drawn block's edges are staircases, so its smallest rectangle is a little off.
		if d := math.Abs(l.Angle - deg); d > 2.5 && math.Abs(d-180) > 2.5 {
			t.Errorf("%g degrees: angle %g", deg, l.Angle)
		}
		if !clockwise(l.Quad) {
			t.Errorf("%g degrees: corners %v are not clockwise on screen", deg, l.Quad)
		}
		for i := 1; i < 4; i++ {
			if l.Quad[i][1] < l.Quad[0][1] || (l.Quad[i][1] == l.Quad[0][1] && l.Quad[i][0] < l.Quad[0][0]) {
				t.Errorf("%g degrees: corner %d %v comes before the first %v", deg, i, l.Quad[i], l.Quad[0])
			}
		}
		// The corners are a rectangle: both diagonals have the centre as their middle, and
		// the sides are 120 by 24 grown by 120*24*1.5/(120+24), which is 30.
		side := func(a, b [2]float64) float64 { return math.Hypot(a[0]-b[0], a[1]-b[1]) }
		s0, s1 := side(l.Quad[0], l.Quad[1]), side(l.Quad[1], l.Quad[2])
		long, short := max(s0, s1), min(s0, s1)
		if !near(long, 150, 4) || !near(short, 54, 4) {
			t.Errorf("%g degrees: sides %g by %g, want about 150 by 54", deg, long, short)
		}
		mid := func(a, b [2]float64) [2]float64 { return [2]float64{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2} }
		if a, b := mid(l.Quad[0], l.Quad[2]), mid(l.Quad[1], l.Quad[3]); !near(a[0], b[0], 1e-9) || !near(a[1], b[1], 1e-9) || !near(a[0], 128.5, 1) || !near(a[1], 128.5, 1) {
			t.Errorf("%g degrees: the diagonals meet at %v and %v, want (128.5, 128.5)", deg, a, b)
		}
		for i := range l.Quad {
			for k := 0; k < 2; k++ {
				if l.Quad[i][k] < float64(l.Box.Min.X*(1-k)+l.Box.Min.Y*k) || l.Quad[i][k] > float64(l.Box.Max.X*(1-k)+l.Box.Max.Y*k) {
					t.Errorf("%g degrees: corner %v is outside the box %v", deg, l.Quad[i], l.Box)
				}
			}
		}
	}
}

func TestDecodeFilters(t *testing.T) {
	if got := newMap(64, 64).lines(1, 0.6); got != nil {
		t.Errorf("an empty map: %v, want nil", got)
	}
	if got := newMap(64, 64).fill(0, 0, 63, 63, 0.3).lines(1, 0); got != nil {
		t.Errorf("a map at the threshold, not above it: %v, want nil", got)
	}
	// 0.5 is a region, but under a floor of 0.6 and over one of 0.4.
	weak := newMap(96, 64).fill(10, 20, 70, 40, 0.5)
	if got := weak.lines(1, 0.6); got != nil {
		t.Errorf("a weak region under the floor: %v, want nil", got)
	}
	if got := weak.lines(1, 0.4); len(got) != 1 {
		t.Errorf("a weak region over the floor: %d lines, want 1", len(got))
	}
	// A rectangle under 3 map pixels on its short side is noise: 3 rows are 2 between
	// pixel middles, 4 rows are 3.
	if got := newMap(96, 64).fill(10, 20, 70, 22, 0.9).lines(1, 0.6); got != nil {
		t.Errorf("a region 3 rows high: %v, want nil", got)
	}
	if got := newMap(96, 64).fill(10, 20, 70, 23, 0.9).lines(1, 0.6); len(got) != 1 {
		t.Errorf("a region 4 rows high: %d lines, want 1", len(got))
	}
	for name, m := range map[string]*probMap{
		"one pixel":       newMap(64, 64).fill(5, 5, 5, 5, 0.9),
		"one row":         newMap(64, 64).fill(5, 5, 50, 5, 0.9),
		"one column":      newMap(64, 64).fill(5, 5, 5, 50, 0.9),
		"a diagonal line": newMap(64, 64).turned(32, 32, 40, 0.5, 45, 0.9),
	} {
		if got := m.lines(1, 0.1); got != nil {
			t.Errorf("%s: %v, want nil", name, got)
		}
	}
}

// Pixels that touch at a corner are one region; pixels a gap apart are two. Lines come
// ordered by the top of their box, then its left.
func TestDecodeRegionsAndOrder(t *testing.T) {
	touching := newMap(128, 64).fill(10, 10, 50, 20, 0.9).fill(51, 21, 100, 31, 0.9)
	if got := touching.lines(1, 0.1); len(got) != 1 {
		t.Errorf("blocks touching at a corner: %d lines, want 1", len(got))
	}
	apart := newMap(128, 64).fill(10, 10, 50, 20, 0.9).fill(52, 22, 100, 32, 0.9)
	if got := apart.lines(1, 0.1); len(got) != 2 {
		t.Errorf("blocks a pixel apart: %d lines, want 2", len(got))
	}
	// A U shape is one region though its arms start as two runs.
	u := newMap(128, 64).fill(10, 10, 20, 40, 0.9).fill(60, 10, 70, 40, 0.9).fill(10, 41, 70, 50, 0.9)
	if got := u.lines(1, 0.1); len(got) != 1 {
		t.Errorf("a U shape: %d lines, want 1", len(got))
	}
	m := newMap(256, 160).
		fill(150, 100, 220, 112, 0.9). // lower right
		fill(20, 100, 90, 112, 0.9).   // lower left, same top
		fill(100, 20, 170, 32, 0.9)    // top
	got := m.lines(1, 0.6)
	if len(got) != 3 {
		t.Fatalf("%d lines, want 3", len(got))
	}
	for i := 1; i < len(got); i++ {
		a, b := got[i-1].Box.Min, got[i].Box.Min
		if a.Y > b.Y || (a.Y == b.Y && a.X > b.X) {
			t.Errorf("line %d at %v comes before line %d at %v", i-1, a, i, b)
		}
	}
}

// A region at the picture's edge gives corners and a box inside the picture.
func TestDecodeStaysInsideThePicture(t *testing.T) {
	m := newMap(96, 64).fill(0, 0, 95, 12, 0.9).fill(80, 40, 95, 63, 0.9)
	for _, l := range m.lines(2, 0.6) {
		if !l.Box.In(image.Rect(0, 0, 192, 128)) {
			t.Errorf("box %v is outside the picture", l.Box)
		}
		for _, c := range l.Quad {
			if c[0] < 0 || c[0] > 192 || c[1] < 0 || c[1] > 128 {
				t.Errorf("corner %v is outside the picture", c)
			}
		}
	}
	// The map can be larger than the picture it was made from: the picture is padded up to
	// the model's multiple. A region wholly in the padding is not in the picture.
	pad := newMap(96, 64).fill(10, 50, 60, 60, 0.9)
	if got := decode(pad.v, 96, 64, 1, 96, 40, published, 0.6); got != nil {
		t.Errorf("a region in the padding: %v, want nil", got)
	}
}

func TestDecodeRegionLimit(t *testing.T) {
	// 40 columns by 30 rows of small blocks is 1200 regions; the first 1000 are looked at.
	m := newMap(40*8, 30*8)
	for by := 0; by < 30; by++ {
		for bx := 0; bx < 40; bx++ {
			m.fill(bx*8, by*8, bx*8+5, by*8+5, 0.9)
		}
	}
	if got := m.lines(1, 0.6); len(got) != published.maxRegions {
		t.Errorf("%d lines, want %d", len(got), published.maxRegions)
	}
	// A model's own threshold and growth are used: a lower threshold takes in a weaker
	// region, and a smaller growth gives a smaller rectangle.
	weak := newMap(96, 64).fill(10, 20, 70, 40, 0.25)
	if got := weak.lines(1, 0.1); got != nil {
		t.Errorf("a region under the threshold: %v, want nil", got)
	}
	lower := decoding{threshold: 0.2, unclip: 1.4, maxRegions: 3000}
	got := decode(weak.v, 96, 64, 1, 96, 64, lower, 0.1)
	if len(got) != 1 {
		t.Fatalf("a region over a lower threshold: %d lines, want 1", len(got))
	}
	grow := 60.0 * 20 * 1.4 / (60 + 20) / 2
	if want := 60 + 2*grow; !near(got[0].Quad[1][0]-got[0].Quad[0][0], want, 1e-9) {
		t.Errorf("width %g, want %g", got[0].Quad[1][0]-got[0].Quad[0][0], want)
	}
}

func TestMinAreaRect(t *testing.T) {
	hullOf := func(pts ...point) []point { return convexHull(pts, nil) }
	if r := minAreaRect(nil); r.long != 0 || r.short != 0 {
		t.Errorf("no points: %+v", r)
	}
	if r := minAreaRect(hullOf(point{3, 4})); r.long != 0 || r.short != 0 || r.cx != 3 || r.cy != 4 {
		t.Errorf("one point: %+v", r)
	}
	if r := minAreaRect(hullOf(point{0, 0}, point{3, 4}, point{6, 8})); !near(r.long, 10, 1e-12) || !near(r.short, 0, 1e-12) {
		t.Errorf("points in a line: %+v", r)
	}
	// A diamond: its smallest rectangle is the diamond, at 45 degrees, not the level square
	// around it of twice the area.
	r := minAreaRect(hullOf(point{10, 0}, point{20, 10}, point{10, 20}, point{0, 10}))
	if !near(r.long, 10*math.Sqrt2, 1e-9) || !near(r.short, 10*math.Sqrt2, 1e-9) || !near(r.cx, 10, 1e-9) || !near(r.cy, 10, 1e-9) {
		t.Errorf("a diamond: %+v", r)
	}
	// An upright block: the long side is the upright one and its slope is 90, not -90.
	r = minAreaRect(hullOf(point{0, 0}, point{4, 0}, point{4, 30}, point{0, 30}))
	if r.long != 30 || r.short != 4 || r.ux != 0 || r.uy != 1 {
		t.Errorf("an upright block: %+v", r)
	}
}
