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

// Every width from 2 to 72 covers each length of the eight-at-a-time loop
// and its tail, odd and even, and both parities of the height.
func TestInitLowresMatchesPlain(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for w := 2; w <= 72; w++ {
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

// sumBytes folds its 16-bit sums every 128 words: lengths either side of
// that, all-255 bytes that fill a sum fastest, and the tail of under eight.
func TestSumBytes(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	for _, n := range []int{0, 1, 7, 8, 9, 15, 16, 1023, 1024, 1025, 1031, 2048, 5000, 518400} {
		for _, fill := range []string{"random", "max"} {
			p := make([]byte, n)
			var want uint64
			for i := range p {
				p[i] = 255
				if fill == "random" {
					p[i] = byte(rng.Intn(256))
				}
				want += uint64(p[i])
			}
			if got := sumBytes(p); got != want {
				t.Errorf("%d bytes, %s: %d, want %d", n, fill, got, want)
			}
		}
	}
}

// The mean luma of the frame is that of its integer-pel lowres plane.
func TestInitLowresAvgLuma(t *testing.T) {
	rng := rand.New(rand.NewSource(6))
	for _, size := range [][2]int{{2, 2}, {17, 9}, {64, 36}, {1920, 1080}, {1919, 1079}} {
		w, h := size[0], size[1]
		src := make([]byte, w*h)
		rng.Read(src)
		f, err := InitLowres(src, w, h, w)
		if err != nil {
			t.Fatal(err)
		}
		planes, lrW, lrH := initLowresRef(src, w, h, w)
		var sum uint64
		for _, v := range planes[0] {
			sum += uint64(v)
		}
		if want := float32(sum) / float32(lrW*lrH); f.AvgLuma != want {
			t.Errorf("%dx%d: AvgLuma %v, want %v", w, h, f.AvgLuma, want)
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
