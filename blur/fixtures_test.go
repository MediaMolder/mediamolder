// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package blur

import (
	"image"
	"math"
	"math/rand"
	"sync"
)

// The test pictures are drawn at 1440 pixels and photographed down to the size a test wants,
// so the same scene can be had at any size, then blurred, dimmed and given noise as a lens,
// an exposure and a sensor would.

type plane struct {
	n int
	p []float64
}

func newPlane(n int) *plane { return &plane{n, make([]float64, n*n)} }

const masterSide = 1440

// leaves is a dead-leaves picture: overlapping discs with radii on a power law, which has
// edges and flat areas at every scale.
var leaves = sync.OnceValue(func() *plane {
	rng := rand.New(rand.NewSource(1))
	m := newPlane(masterSide)
	for i := range m.p {
		m.p[i] = 128
	}
	for range 4000 {
		u := rng.Float64()
		rad := 6 / math.Sqrt(1-u*(1-math.Pow(6.0/300, 2)))
		cx, cy, g := rng.Float64()*masterSide, rng.Float64()*masterSide, 30+rng.Float64()*200
		for y := max(int(cy-rad), 0); y < min(int(cy+rad)+1, masterSide); y++ {
			for x := max(int(cx-rad), 0); x < min(int(cx+rad)+1, masterSide); x++ {
				if dx, dy := float64(x)-cx, float64(y)-cy; dx*dx+dy*dy <= rad*rad {
					m.p[y*masterSide+x] = g
				}
			}
		}
	}
	return m
})

// features is a smooth gradient with a few small features on it, the way the middle of a face
// is mostly skin: two eyes with brows, a nose and a mouth.
var features = sync.OnceValue(func() *plane {
	m := newPlane(masterSide)
	in := func(x, y, cx, cy, rx, ry float64) bool {
		dx, dy := (x-cx)/rx, (y-cy)/ry
		return dx*dx+dy*dy <= 1
	}
	for y := range masterSide {
		for x := range masterSide {
			u, v := float64(x)/masterSide, float64(y)/masterSide
			g := 170 - 80*math.Hypot(u-0.5, v-0.45) + 15*(u-0.5)
			switch {
			case in(u, v, 0.30, 0.35, 0.033, 0.033), in(u, v, 0.70, 0.35, 0.033, 0.033):
				g = 40
			case in(u, v, 0.30, 0.35, 0.085, 0.035), in(u, v, 0.70, 0.35, 0.085, 0.035):
				g = 225
			case math.Abs(v-0.26) < 0.012 && (math.Abs(u-0.30) < 0.11 || math.Abs(u-0.70) < 0.11):
				g = 70
			case in(u, v, 0.5, 0.60, 0.05, 0.02):
				g = 110
			case in(u, v, 0.5, 0.78, 0.15, 0.03):
				g = 120
			}
			m.p[y*masterSide+x] = g
		}
	}
	return m
})

func flat(n int, level float64) *plane {
	m := newPlane(n)
	for i := range m.p {
		m.p[i] = level
	}
	return m
}

// shrink averages src down to n pixels a side.
func (src *plane) shrink(n int) *plane {
	out := newPlane(n)
	scale := float64(src.n) / float64(n)
	for y := range n {
		y0, y1 := float64(y)*scale, float64(y+1)*scale
		for x := range n {
			x0, x1 := float64(x)*scale, float64(x+1)*scale
			var sum, weight float64
			for yy := int(y0); yy < int(math.Ceil(y1)); yy++ {
				wy := math.Min(y1, float64(yy+1)) - math.Max(y0, float64(yy))
				for xx := int(x0); xx < int(math.Ceil(x1)); xx++ {
					wx := math.Min(x1, float64(xx+1)) - math.Max(x0, float64(xx))
					sum += wx * wy * src.p[yy*src.n+xx]
					weight += wx * wy
				}
			}
			out.p[y*n+x] = sum / weight
		}
	}
	return out
}

// gauss blurs with a Gaussian of the given sigma, in pixels, along x and along y.
func (src *plane) gauss(sigmaX, sigmaY float64) *plane {
	pass := func(in *plane, sigma float64, horizontal bool) *plane {
		if sigma <= 0 {
			return in
		}
		r := int(math.Ceil(3 * sigma))
		k := make([]float64, 2*r+1)
		var total float64
		for i := range k {
			d := float64(i - r)
			k[i] = math.Exp(-d * d / (2 * sigma * sigma))
			total += k[i]
		}
		out := newPlane(in.n)
		for y := range in.n {
			for x := range in.n {
				var sum float64
				for i, kv := range k {
					xx, yy := x, y
					if horizontal {
						xx = min(max(x+i-r, 0), in.n-1)
					} else {
						yy = min(max(y+i-r, 0), in.n-1)
					}
					sum += kv * in.p[yy*in.n+xx]
				}
				out.p[y*in.n+x] = sum / total
			}
		}
		return out
	}
	return pass(pass(src, sigmaX, true), sigmaY, false)
}

// rgb scales the picture by gain, adds noise of the given standard deviation and returns it as
// packed 8-bit gray RGB.
func (src *plane) rgb(gain, noise float64, seed int64) []byte {
	rng := rand.New(rand.NewSource(seed))
	out := make([]byte, 3*len(src.p))
	for i, v := range src.p {
		v = math.Round(math.Min(255, math.Max(0, v*gain+rng.NormFloat64()*noise)))
		out[3*i], out[3*i+1], out[3*i+2] = byte(v), byte(v), byte(v)
	}
	return out
}

// shot is one photograph of a scene: n pixels a side, blurred by sigma, at the given gain and
// noise.
type shot struct {
	scene  func() *plane
	n      int
	sigma  float64
	gain   float64
	noise  float64
	sigmaY float64 // when set, the blur along y differs from sigma along x
}

// shrunk keeps each scene at each size it has been asked for; shrinking is most of the work.
var shrunk sync.Map

func (s shot) rgb() []byte {
	gain := s.gain
	if gain == 0 {
		gain = 1
	}
	sy := s.sigma
	if s.sigmaY != 0 {
		sy = s.sigmaY
	}
	master := s.scene()
	key := struct {
		master *plane
		n      int
	}{master, s.n}
	small, ok := shrunk.Load(key)
	if !ok {
		small, _ = shrunk.LoadOrStore(key, master.shrink(s.n))
	}
	return small.(*plane).gauss(s.sigma, sy).rgb(gain, s.noise, int64(s.n)*7+int64(s.sigma*10))
}

func (s shot) measure() (Measure, error) {
	return RegionRGB(s.rgb(), s.n, s.n, image.Rect(0, 0, s.n, s.n))
}
