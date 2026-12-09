// Copyright (C) 2003-2025 x264 project
// SPDX-License-Identifier: GPL-2.0-only
//
// Ported from x264/common/mc.c: frame_init_lowres_core, one pixel at a time.
// InitLowres is checked against it.

package imgmath

import (
	"bytes"
	"math/rand"
	"testing"
)

// initLowresRef fills the four planes the way x264's C reference does, from
// a source padded with a copy of its last column and last row.
func initLowresRef(src []byte, srcW, srcH, srcStride int) (planes [4][]byte, lrW, lrH int) {
	lrW, lrH = srcW/2, srcH/2
	padStride := srcW + 1
	pad := make([]byte, (srcH+1)*padStride)
	for y := 0; y < srcH; y++ {
		copy(pad[y*padStride:], src[y*srcStride:y*srcStride+srcW])
		pad[y*padStride+srcW] = pad[y*padStride+srcW-1]
	}
	copy(pad[srcH*padStride:], pad[(srcH-1)*padStride:srcH*padStride])
	for p := range planes {
		planes[p] = make([]byte, lrW*lrH)
	}
	for y := 0; y < lrH; y++ {
		row0, row1, row2 := pad[2*y*padStride:], pad[(2*y+1)*padStride:], pad[(2*y+2)*padStride:]
		for x := 0; x < lrW; x++ {
			x2 := 2 * x
			planes[0][y*lrW+x] = lrFilter(row0[x2], row1[x2], row0[x2+1], row1[x2+1])
			planes[1][y*lrW+x] = lrFilter(row0[x2+1], row1[x2+1], row0[x2+2], row1[x2+2])
			planes[2][y*lrW+x] = lrFilter(row1[x2], row2[x2], row1[x2+1], row2[x2+1])
			planes[3][y*lrW+x] = lrFilter(row1[x2+1], row2[x2+1], row1[x2+2], row2[x2+2])
		}
	}
	return planes, lrW, lrH
}

// Every width from 2 to 40 covers each length of the eight-at-a-time loops
// and their tails, odd and even, and both parities of the height.
func TestInitLowresMatchesPlain(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for w := 2; w <= 40; w++ {
		for _, h := range []int{2, 3, 8, 9} {
			stride := w + rng.Intn(3)
			src := make([]byte, h*stride)
			for i := range src {
				// Extremes often, so that the rounding and the carries are exercised.
				switch rng.Intn(4) {
				case 0:
					src[i] = 0
				case 1:
					src[i] = 255
				default:
					src[i] = byte(rng.Intn(256))
				}
			}
			want, lrW, lrH := initLowresRef(src, w, h, stride)
			f, err := InitLowres(src, w, h, stride)
			if err != nil {
				t.Fatalf("%dx%d: %v", w, h, err)
			}
			for p := range want {
				for y := 0; y < lrH; y++ {
					off := f.planeOffset(0, y)
					if got := f.planeBuf[p][off : off+lrW]; !bytes.Equal(got, want[p][y*lrW:(y+1)*lrW]) {
						t.Fatalf("%dx%d stride %d, plane %d row %d: %v, want %v", w, h, stride, p, y, got, want[p][y*lrW:(y+1)*lrW])
					}
				}
			}
		}
	}
}

func BenchmarkInitLowres(b *testing.B) {
	const w, h = 1920, 1080
	src := goldenLuma(w, h, w, 0, 0, 1)
	b.SetBytes(w * h)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := InitLowres(src, w, h, w); err != nil {
			b.Fatal(err)
		}
	}
}
