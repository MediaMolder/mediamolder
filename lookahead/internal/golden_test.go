// Copyright (C) 2025-2026 MediaMolder contributors.
// SPDX-License-Identifier: LGPL-2.1-or-later

package imgmath

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"testing"
)

// goldenLuma is a deterministic picture: gradients and edges at several
// angles, texture, and noise, moved by (dx, dy) pixels, with seed choosing
// the content.
func goldenLuma(w, h, stride, dx, dy int, seed uint32) []byte {
	luma := make([]byte, h*stride)
	for i := range luma {
		luma[i] = 0xAA // the bytes past each row's width must not be read
	}
	s := float64(seed)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := float64(x+dx), float64(y+dy)
			v := 128 + 50*math.Sin(fx/23+s) + 40*math.Cos(fy/17-s) + 30*math.Sin((fx+fy)/9+s) + 20*math.Sin((fx-2*fy)/5)
			if (int(fx)/32+int(fy)/24+int(seed))%3 == 0 {
				v += 60
			}
			n := uint32(x+dx)*2654435761 ^ uint32(y+dy)*40503 ^ seed*97
			n ^= n >> 13
			n *= 0x5bd1e995
			n ^= n >> 15
			v += float64(n%17) - 8
			luma[y*stride+x] = byte(math.Min(math.Max(v, 0), 255))
		}
	}
	return luma
}

func hashFrame(t *testing.T, f *LowresFrame, lag int, rev bool) string {
	t.Helper()
	h := fnv.New64a()
	put := func(v any) {
		if err := binary.Write(h, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	for p := range f.planeBuf {
		put(f.planeBuf[p])
	}
	put(f.IntraCost)
	if lag >= 0 {
		mv, cost := f.mvCacheDir(lag, rev)
		put(mv)
		put(cost)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// The detector's thresholds are set on the numbers the lowres planes, the
// intra search and the motion search produce, so a change to any of them
// has to be deliberate. These values are from the code as it was before the
// packed SATD and the faster downscale, and neither may move them.
func TestGoldenFrameCosts(t *testing.T) {
	type frame struct {
		w, h, stride, dx, dy int
		seed                 uint32
	}
	for _, c := range []struct {
		name     string
		cur, ref frame
		want     string
	}{
		{"moved", frame{322, 194, 322, 0, 0, 1}, frame{322, 194, 322, 5, -3, 1},
			"p=59290 i=349714 p2=59290 rp=47198 ri=357519 e=228019,290132 luma=151.468460,151.967468 cur=25ae79ef3bd23052 ref=3172d54e7968ee04"},
		{"moved far, odd size, wide stride", frame{331, 187, 400, 0, 0, 2}, frame{331, 187, 400, -21, 14, 2},
			"p=192830 i=317735 p2=192830 rp=293915 ri=334143 e=202848,267053 luma=153.637085,154.552826 cur=b2da50e3c07396bb ref=5f25e5baac75e73c"},
		{"another picture", frame{322, 194, 322, 0, 0, 1}, frame{322, 194, 322, 0, 0, 7},
			"p=144069 i=349714 p2=144069 rp=147771 ri=353109 e=228019,227281 luma=151.468460,150.426208 cur=bb62f7d76e7095f4 ref=f6fdc61bda07786d"},
		{"same picture", frame{160, 96, 160, 0, 0, 3}, frame{160, 96, 160, 0, 0, 3},
			"p=128 i=56013 p2=128 rp=128 ri=56013 e=35679,35679 luma=152.672394,152.672394 cur=56aa5dab5a28d10d ref=56aa5dab5a28d10d"},
		{"small", frame{34, 20, 34, 0, 0, 4}, frame{34, 20, 34, 1, 1, 4},
			"p=1894 i=6950 p2=1894 rp=602 ri=6655 e=4137,4110 luma=53.394119,54.676472 cur=d1375f476d8a5d5d ref=18da91f2186e96df"},
	} {
		build := func(f frame) *LowresFrame {
			lr, err := InitLowres(goldenLuma(f.w, f.h, f.stride, f.dx, f.dy, f.seed), f.w, f.h, f.stride)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			return lr
		}
		cur, ref := build(c.cur), build(c.ref)
		p, i := FrameCost(ref, cur, 0)
		p2, _ := FrameCost(ref, cur, 4)
		rp, ri := LowresFrameCostReverse(ref, cur, 0)
		got := fmt.Sprintf("p=%d i=%d p2=%d rp=%d ri=%d e=%d,%d luma=%.6f,%.6f cur=%s ref=%s",
			p, i, p2, rp, ri, LowresFrameACEnergy(cur), LowresFrameACEnergy(ref),
			cur.AvgLuma, ref.AvgLuma, hashFrame(t, cur, 0, false), hashFrame(t, ref, 0, true))
		if got != c.want {
			t.Errorf("%s:\n got  %s\n want %s", c.name, got, c.want)
		}
	}
}
