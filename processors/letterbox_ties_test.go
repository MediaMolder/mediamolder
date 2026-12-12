// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"math"
	"math/rand"
	"runtime"
	"testing"
)

// A bilinear sample is a weighted sum of four channel values, rounded to
// a byte. In exact arithmetic the sum can sit precisely on the boundary
// between bytes 127 and 128 (no other boundary can be hit, short of a
// fitted side that is a multiple of 257). In floating point such a sum
// comes out on the boundary or a hair below it, depending on the order
// of the additions and on which products are fused into an add. Random
// pictures almost never hold such a sample; the pictures made here hold
// one in every other source cell.

// lbTieSizes are the fits the tie pictures are made for.
var lbTieSizes = [][4]int{
	{2, 4, 15, 29}, {4, 4, 9, 9}, {6, 4, 13, 9}, {8, 6, 20, 15},
	{16, 9, 40, 23}, {12, 8, 18, 12}, {30, 20, 45, 30}, {20, 30, 15, 29},
	{31, 17, 64, 64}, {64, 36, 80, 45}, {96, 54, 128, 72}, {128, 72, 96, 54},
	{48, 27, 128, 74}, {10, 10, 35, 35},
}

func lbGCD(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// lbFrac gives the bilinear position of fitted index d on an axis of
// srcN samples fitted to newN, as the lower sample and the weight of the
// upper one, a/b in lowest terms. ok is false at a clamped edge.
func lbFrac(d, srcN, newN int) (i0, a, b int, ok bool) {
	num, den := (2*d+1)*srcN-newN, 2*newN
	if num < 0 || num > (srcN-1)*den {
		return 0, 0, 0, false
	}
	i0 = num / den
	a, b = num-i0*den, den
	if g := lbGCD(a, b); g > 1 {
		a, b = a/g, b/g
	}
	return i0, a, b, i0+1 <= srcN-1
}

// lbTiePicture is a w×h picture, packed RGB, in which a sample of the
// bilinear fit to tw×th lies exactly between bytes 127 and 128 in every
// source cell it could be arranged for. ties counts them.
func lbTiePicture(rng *rand.Rand, w, h, tw, th int) (pix []byte, ties int) {
	pix = make([]byte, w*h*3)
	rng.Read(pix)
	g, ok := letterboxGeomOf(rgbImage{pix: pix, w: w, h: h}, tw, th)
	if !ok {
		return pix, 0
	}
	// One fitted pixel for each source cell with even corners, so no two
	// cells share a sample.
	type pos struct{ x0, y0, a, b, p, q int }
	cells := map[[2]int][]pos{}
	for dy := 0; dy < g.newH; dy++ {
		y0, p, q, ok := lbFrac(dy, h, g.newH)
		if !ok || y0%2 != 0 {
			continue
		}
		for dx := 0; dx < g.newW; dx++ {
			x0, a, b, ok := lbFrac(dx, w, g.newW)
			if !ok || x0%2 != 0 {
				continue
			}
			k := [2]int{x0, y0}
			cells[k] = append(cells[k], pos{x0, y0, a, b, p, q})
		}
	}
	odd := func() int { return 2*rng.Intn(256) - 255 } // an odd number in [-255, 255]
	for y0 := 0; y0 < h; y0 += 2 {
		for x0 := 0; x0 < w; x0 += 2 {
			list := cells[[2]int{x0, y0}]
			if len(list) == 0 {
				continue
			}
			c := list[rng.Intn(len(list))]
			// With each sample written 127.5 + e/2, e odd, the sum is 127.5
			// when A*e00 + B*e10 + C*e01 + D*e11 = 0.
			A, B := (c.b-c.a)*(c.q-c.p), c.a*(c.q-c.p)
			C, D := (c.b-c.a)*c.p, c.a*c.p
			for ch := 0; ch < 3; ch++ {
				for try := 0; try < 20000; try++ {
					e00, e10, e01 := odd(), odd(), odd()
					r := -(A*e00 + B*e10 + C*e01)
					var e11 int
					if D == 0 {
						if r != 0 {
							continue
						}
						e11 = odd()
					} else if r%D != 0 {
						continue
					} else {
						e11 = r / D
					}
					if e11 < -255 || e11 > 255 || e11%2 == 0 {
						continue
					}
					at := func(x, y, e int) { pix[(y*w+x)*3+ch] = uint8((255 + e) / 2) }
					at(x0, y0, e00)
					at(x0+1, y0, e10)
					at(x0, y0+1, e01)
					at(x0+1, y0+1, e11)
					ties++
					break
				}
			}
		}
	}
	return pix, ties
}

// lbTieImages gives a tie picture as each kind of source the letterbox
// reads differently: packed RGB, *image.RGBA, and a type it can only read
// through At.
func lbTieImages(pix []byte, w, h int) map[string]image.Image {
	rgba := image.NewRGBA(image.Rect(3, 5, 3+w, 5+h))
	nrgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		copy(rgba.Pix[i*4:i*4+3], pix[i*3:i*3+3])
		rgba.Pix[i*4+3] = 255
		copy(nrgba.Pix[i*4:i*4+3], pix[i*3:i*3+3])
		nrgba.Pix[i*4+3] = 255
	}
	return map[string]image.Image{
		"rgb":   rgbImage{pix: pix, w: w, h: h},
		"rgba":  rgba,
		"nrgba": nrgba,
	}
}

// lbTieDigest letterboxes every tie picture with fit and digests the
// tensors. It also gives the number of ties in the pictures.
func lbTieDigest(kind string, fit func(img image.Image, tw, th int) []float32) (digest string, ties int) {
	rng := rand.New(rand.NewSource(20261211))
	sum := sha256.New()
	var word [4]byte
	for _, s := range lbTieSizes {
		for rep := 0; rep < 6; rep++ {
			pix, n := lbTiePicture(rng, s[0], s[1], s[2], s[3])
			ties += n
			for _, v := range fit(lbTieImages(pix, s[0], s[1])[kind], s[2], s[3]) {
				binary.LittleEndian.PutUint32(word[:], math.Float32bits(v))
				sum.Write(word[:])
			}
		}
	}
	return hex.EncodeToString(sum.Sum(nil)), ties
}

// The digests of the tie pictures' tensors from the code the direct
// letterbox replaced, built at the commit before it: on arm64, where the
// compiler fused some multiply-adds, and on amd64, where every product is
// rounded.
const (
	lbTieDigestFused  = "2df9aef135b2c62a308a002c31427298c5d2451021e24883c2e5f4c09a27620c"
	lbTieDigestStrict = "d30ec4455d6ad7d8d81e8f8fa57237939f114d0143be8120620b3062f318b089"
)

// Every way into the bilinear letterbox rounds a sample that lies exactly
// between two bytes as the earlier code did on this CPU. The comparison
// is with tensors that code produced, not with the copy of it kept in
// these tests, whose own result at a tie depends on the compiler.
func TestLetterboxTies(t *testing.T) {
	want := lbTieDigestStrict
	if runtime.GOARCH == "arm64" {
		want = lbTieDigestFused
	}
	for _, kind := range []string{"rgb", "rgba", "nrgba"} {
		got, ties := lbTieDigest(kind, func(img image.Image, tw, th int) []float32 {
			out := make([]float32, 3*tw*th)
			letterboxTensorInto(out, img, tw, th, 114, ResizeBilinear)
			return out
		})
		if ties < 50000 {
			t.Fatalf("%s: only %d ties in the pictures", kind, ties)
		}
		if got != want {
			t.Errorf("%s: tensors of the tie pictures digest to %s, want %s", kind, got, want)
		}
	}
}

// One such sample, small enough to work by hand: a 2×4 picture fitted to
// 15×29. At fitted pixel (7, 12) the weights are 1/2 across and 13/58
// down, and (195+86)/2*45/58 + (72+93)/2*13/58 is 127.5 exactly. It has
// always come out as 128, on arm64 and amd64 alike; with the products
// fused the other way round it comes out as 127.
func TestLetterboxTieSample(t *testing.T) {
	const w, h, tw, th = 2, 4, 15, 29
	pix := make([]byte, w*h*3)
	for ch := 0; ch < 3; ch++ {
		pix[(1*w+0)*3+ch], pix[(1*w+1)*3+ch] = 195, 86
		pix[(2*w+0)*3+ch], pix[(2*w+1)*3+ch] = 72, 93
	}
	for kind, img := range lbTieImages(pix, w, h) {
		out := make([]float32, 3*tw*th)
		letterboxTensorInto(out, img, tw, th, 114, ResizeBilinear)
		for ch := 0; ch < 3; ch++ {
			if got := out[ch*tw*th+12*tw+7]; got != unitLUT[128] {
				t.Errorf("%s channel %d: %v, want %v (byte 128)", kind, ch, got, unitLUT[128])
			}
		}
	}
}
