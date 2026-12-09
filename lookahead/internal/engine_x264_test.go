// Copyright (C) 2025-2026 MediaMolder contributors.
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build with_x264asm && cgo && !windows

package imgmath

import (
	"math/rand"
	"slices"
	"testing"
)

// randomLuma is a picture of one of several kinds, each of which the two
// engines could disagree on: noise at every level, including the bright
// levels where the Go predictions wrap at 256; smooth gradients, where
// several predictions tie; flat areas, which take the motion search's early
// exit; and a moved copy of another picture.
func randomLuma(rng *rand.Rand, w, h int, kind int, from []byte, dx, dy int) []byte {
	luma := make([]byte, w*h)
	base, span := 0, 256
	switch kind % 3 {
	case 1:
		base, span = 0, 60
	case 2:
		base, span = 190, 66
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var v int
			switch kind / 3 {
			case 0: // noise
				v = base + rng.Intn(span)
			case 1: // gradient with a little noise
				v = base + (x*3+y*5)%span + rng.Intn(3)
			case 2: // flat blocks
				v = base + ((x/24)*37+(y/16)*91)%span
			default: // a moved copy, with noise
				sx, sy := min(max(x+dx, 0), w-1), min(max(y+dy, 0), h-1)
				v = int(from[sy*w+sx]) + rng.Intn(5) - 2
			}
			luma[y*w+x] = byte(min(max(v, 0), 255))
		}
	}
	return luma
}

// The x264 engine must return what the Go engine returns: the frame costs,
// the intra cost and the vector and cost of every block, and the energy,
// forward and reverse and at more than one distance.
func TestX264EngineMatchesGo(t *testing.T) {
	if Engine != "x264" {
		t.Fatalf("Engine = %q under the with_x264asm tag", Engine)
	}
	rng := rand.New(rand.NewSource(5))
	// Lowres sizes from a single block to several rows and columns, with
	// widths and heights that are and are not multiples of eight.
	sizes := [][2]int{{4, 4}, {16, 16}, {18, 34}, {48, 32}, {50, 38}, {96, 64}, {130, 70}, {322, 194}}
	n := 0
	for _, size := range sizes {
		w, h := size[0], size[1]
		for kind := 0; kind < 12; kind++ {
			// Kinds 9 to 11 are noise with a moved copy as the reference.
			curLuma := randomLuma(rng, w, h, kind%9, nil, 0, 0)
			for _, move := range [][2]int{{0, 0}, {2, 0}, {-3, 5}, {14, -9}, {40, 40}} {
				var refLuma []byte
				if kind/3 == 3 {
					refLuma = randomLuma(rng, w, h, kind, curLuma, move[0], move[1])
				} else {
					refLuma = randomLuma(rng, w, h, (kind+move[0]+12)%9, nil, 0, 0)
				}
				build := func(luma []byte) *LowresFrame {
					f, err := InitLowres(luma, w, h, w)
					if err != nil {
						t.Fatal(err)
					}
					return f
				}
				ref := build(refLuma)
				goCur, cCur := build(curLuma), build(curLuma)
				for _, c := range []struct {
					lag int
					rev bool
				}{{-1, false}, {0, false}, {3, false}, {0, true}, {0, false}} {
					var r *LowresFrame
					if c.lag >= 0 {
						r = ref
					}
					gp, gi := lowresFrameCostDirGo(goCur, r, c.lag, c.rev)
					cp, ci := lowresFrameCostDir(cCur, r, c.lag, c.rev)
					if gp != cp || gi != ci {
						t.Fatalf("%dx%d kind %d move %v lag %d rev %v: x264 engine p=%d i=%d, Go p=%d i=%d",
							w, h, kind, move, c.lag, c.rev, cp, ci, gp, gi)
					}
					if !slices.Equal(goCur.IntraCost, cCur.IntraCost) {
						t.Fatalf("%dx%d kind %d: intra costs differ", w, h, kind)
					}
					if c.lag >= 0 {
						gmv, gcost := goCur.mvCacheDir(c.lag, c.rev)
						cmv, ccost := cCur.mvCacheDir(c.lag, c.rev)
						if !slices.Equal(gmv, cmv) || !slices.Equal(gcost, ccost) {
							t.Fatalf("%dx%d kind %d move %v lag %d rev %v: vectors or block costs differ",
								w, h, kind, move, c.lag, c.rev)
						}
					}
					n++
				}
				if g, c := lowresFrameACEnergyGo(goCur), LowresFrameACEnergy(cCur); g != c {
					t.Fatalf("%dx%d kind %d: energy %d, Go %d", w, h, kind, c, g)
				}
			}
		}
	}
	t.Logf("%d frame costs compared", n)
}

// A reference of another size goes to the Go engine and is not read past.
func TestX264EngineOtherSizeReference(t *testing.T) {
	rng := rand.New(rand.NewSource(6))
	cur, _ := InitLowres(randomLuma(rng, 64, 48, 0, nil, 0, 0), 64, 48, 64)
	cur2, _ := InitLowres(randomLuma(rand.New(rand.NewSource(6)), 64, 48, 0, nil, 0, 0), 64, 48, 64)
	ref, _ := InitLowres(randomLuma(rng, 96, 64, 0, nil, 0, 0), 96, 64, 96)
	gp, gi := lowresFrameCostDirGo(cur, ref, 0, false)
	cp, ci := lowresFrameCostDir(cur2, ref, 0, false)
	if gp != cp || gi != ci {
		t.Fatalf("p=%d i=%d, Go p=%d i=%d", cp, ci, gp, gi)
	}
}

func BenchmarkFrameCostEngines(b *testing.B) {
	const w, h = 1920, 1080
	curLuma := goldenLuma(w, h, w, 0, 0, 1)
	ref, _ := InitLowres(goldenLuma(w, h, w, 5, -3, 1), w, h, w)
	for name, cost := range map[string]func(fenc, ref *LowresFrame, lag int, rev bool) (int32, int32){
		"x264": lowresFrameCostDir, "go": lowresFrameCostDirGo,
	} {
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				cur, _ := InitLowres(curLuma, w, h, w)
				b.StartTimer()
				cost(cur, ref, 0, false)
			}
		})
	}
}
