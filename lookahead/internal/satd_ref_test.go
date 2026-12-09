// Copyright (C) 2003-2025 x264 project
// SPDX-License-Identifier: GPL-2.0-only
//
// Ported from x264/common/pixel.c: x264_pixel_satd_4x4.
//
// The plain 4×4 SATD, one pixel at a time. SATD8x8 is checked against it.

package imgmath

import (
	"math/rand"
	"testing"
)

// satd8x8Ref is the 8×8 SATD as the sum of its four 4×4 SATDs.
func satd8x8Ref(fenc []byte, fencStride int, ref []byte, refStride int) int32 {
	var sum int32
	for _, o := range [4][2]int{{0, 0}, {0, 4}, {4, 0}, {4, 4}} {
		sum += satd4x4(fenc[o[0]*fencStride+o[1]:], fencStride, ref[o[0]*refStride+o[1]:], refStride)
	}
	return sum
}

// satd4x4 computes the 4×4 Sum of Absolute Hadamard-Transformed Differences.
//
// Algorithm (mirrors x264_pixel_satd_4x4, common/pixel.c):
//  1. Build a 4×4 difference matrix D[i][j] = fenc[i*fencStride+j] −
//     ref[i*refStride+j].
//  2. Apply the 4-point Hadamard butterfly row-wise (HADAMARD4 macro).
//  3. Apply the 4-point Hadamard butterfly column-wise.
//  4. Return ½ · Σ |H[i][j]|  (½ normalisation matches x264_pixel_satd_4x4).
//
// HADAMARD4(d0,d1,d2,d3, s0,s1,s2,s3) expands to:
//
//	t0=s0+s1; t1=s0-s1; t2=s2+s3; t3=s2-s3
//	d0=t0+t2; d2=t0-t2; d1=t1+t3; d3=t1-t3
func satd4x4(fenc []byte, fencStride int, ref []byte, refStride int) int32 {
	var tmp [4][4]int32
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			tmp[i][j] = int32(fenc[i*fencStride+j]) - int32(ref[i*refStride+j])
		}
	}

	// Row-wise Hadamard butterfly.
	for i := 0; i < 4; i++ {
		s0, s1, s2, s3 := tmp[i][0], tmp[i][1], tmp[i][2], tmp[i][3]
		t0, t1, t2, t3 := s0+s1, s0-s1, s2+s3, s2-s3
		tmp[i][0] = t0 + t2
		tmp[i][1] = t1 + t3
		tmp[i][2] = t0 - t2
		tmp[i][3] = t1 - t3
	}

	// Column-wise Hadamard butterfly + absolute-value accumulation.
	var sum int32
	for j := 0; j < 4; j++ {
		s0, s1, s2, s3 := tmp[0][j], tmp[1][j], tmp[2][j], tmp[3][j]
		t0, t1, t2, t3 := s0+s1, s0-s1, s2+s3, s2-s3
		sum += iabs(t0+t2) + iabs(t1+t3) + iabs(t0-t2) + iabs(t1-t3)
	}

	return sum >> 1 // ½ normalisation (matches x264_pixel_satd_4x4 >> 1)
}

func iabs(x int32) int32 {
	if x < 0 {
		return -x
	}
	return x
}

// The packed SATD must return what the plain one does for every input: the
// detector's thresholds are set on these numbers.
func TestSATD8x8MatchesPlain(t *testing.T) {
	const stride = 19
	fenc := make([]byte, 8*stride)
	ref := make([]byte, 8*8)
	check := func(name string) {
		t.Helper()
		if got, want := SATD8x8(fenc, stride, ref, 8), satd8x8Ref(fenc, stride, ref, 8); got != want {
			t.Fatalf("%s: SATD8x8 = %d, want %d", name, got, want)
		}
		if got, want := SATD8x8(ref, 8, fenc, stride), satd8x8Ref(ref, 8, fenc, stride); got != want {
			t.Fatalf("%s, swapped: SATD8x8 = %d, want %d", name, got, want)
		}
	}
	fill := func(b []byte, f func(x, y int) byte, stride int) {
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				b[y*stride+x] = f(x, y)
			}
		}
	}
	// The largest differences, in the patterns that put all of a 4×4
	// block's energy into one transform coefficient, and a lone negative
	// value in each lane position.
	for name, f := range map[string]func(x, y int) byte{
		"flat":         func(x, y int) byte { return 255 },
		"columns":      func(x, y int) byte { return byte(255 * (x & 1)) },
		"rows":         func(x, y int) byte { return byte(255 * (y & 1)) },
		"checkerboard": func(x, y int) byte { return byte(255 * ((x ^ y) & 1)) },
		"pairs":        func(x, y int) byte { return byte(255 * ((x>>1 ^ y>>1) & 1)) },
		"left half":    func(x, y int) byte { return byte(255 * (x >> 2 & 1)) },
		"top half":     func(x, y int) byte { return byte(255 * (y >> 2 & 1)) },
		"one corner":   func(x, y int) byte { return byte(255 * (x >> 2 & y >> 2 & 1)) },
	} {
		fill(fenc, f, stride)
		fill(ref, func(x, y int) byte { return 0 }, 8)
		check(name + " against black")
		fill(ref, func(x, y int) byte { return 255 - f(x, y) }, 8)
		check(name + " against its negative")
	}
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 200000; n++ {
		// Mostly small differences, as in real pictures, with large ones mixed in.
		amp := []int{2, 8, 64, 256}[rng.Intn(4)]
		for i := range ref {
			ref[i] = byte(rng.Intn(256))
			d := int(ref[i]) + rng.Intn(2*amp) - amp
			fenc[i/8*stride+i%8] = byte(min(max(d, 0), 255))
		}
		check("random")
	}
}

func BenchmarkSATD8x8(b *testing.B) {
	rng := rand.New(rand.NewSource(1))
	fenc, ref := make([]byte, 64), make([]byte, 64)
	for i := range fenc {
		fenc[i], ref[i] = byte(rng.Intn(256)), byte(rng.Intn(256))
	}
	b.Run("packed", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			SATD8x8(fenc, 8, ref, 8)
		}
	})
	b.Run("plain", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			satd8x8Ref(fenc, 8, ref, 8)
		}
	})
}
