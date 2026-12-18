// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import (
	"image"
	"image/color"
	"math"
)

// drawFace paints a schematic face centred at (cx, cy) with half-width r: hair, a shaded
// oval, eyes, brows, a nose and a mouth. It is no likeness of anybody, and it is enough for
// the detector to find a face with a score of 0.7 to 0.85, which gives the tests a picture
// with faces in it that needs no file.
func drawFace(img *image.RGBA, cx, cy, r float64) {
	in := func(x, y, ex, ey, rx, ry float64) float64 {
		dx, dy := (x-ex)/rx, (y-ey)/ry
		return dx*dx + dy*dy
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			fx, fy := float64(x), float64(y)
			var c color.RGBA
			set := false
			if in(fx, fy, cx, cy-0.25*r, 1.08*r, 1.3*r) < 1 { // hair
				c, set = color.RGBA{45, 30, 22, 255}, true
			}
			if math.Abs(fx-cx) < 0.45*r && fy > cy+0.9*r && fy < cy+1.9*r { // neck
				c, set = color.RGBA{196, 150, 124, 255}, true
			}
			if d := in(fx, fy, cx, cy, r, 1.3*r); d < 1 { // the face, darker to its edge
				sh := 1 - 0.25*d - 0.1*(fx-cx)/r
				c, set = color.RGBA{uint8(224 * sh), uint8(176 * sh), uint8(150 * sh), 255}, true
			}
			for _, s := range []float64{-1, 1} {
				ex, ey := cx+s*0.42*r, cy-0.2*r
				if in(fx, fy, ex, ey, 0.2*r, 0.1*r) < 1 { // eye
					c, set = color.RGBA{240, 240, 238, 255}, true
				}
				if in(fx, fy, ex, ey, 0.09*r, 0.09*r) < 1 { // iris
					c, set = color.RGBA{70, 45, 30, 255}, true
				}
				if in(fx, fy, ex, ey, 0.04*r, 0.04*r) < 1 { // pupil
					c, set = color.RGBA{10, 10, 10, 255}, true
				}
				if in(fx, fy, ex, ey-0.2*r, 0.24*r, 0.045*r) < 1 { // brow
					c, set = color.RGBA{50, 34, 26, 255}, true
				}
				if in(fx, fy, cx+s*0.09*r, cy+0.5*r, 0.04*r, 0.03*r) < 1 { // nostril
					c, set = color.RGBA{110, 70, 60, 255}, true
				}
			}
			if in(fx, fy, cx+0.04*r, cy+0.2*r, 0.1*r, 0.32*r) < 1 && in(fx, fy, cx, cy+0.5*r, 0.2*r, 0.06*r) >= 1 { // nose
				c, set = color.RGBA{190, 140, 118, 255}, true
			}
			if in(fx, fy, cx, cy+0.8*r, 0.36*r, 0.07*r) < 1 { // mouth
				c, set = color.RGBA{150, 60, 62, 255}, true
			}
			if set {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// facesPicture returns a w by h picture with three schematic faces on a plain ground.
func facesPicture(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 96, 110, 128, 255
	}
	u := float64(h) / 720
	drawFace(img, float64(w)*0.2, 300*u, 60*u)
	drawFace(img, float64(w)*0.5, 340*u, 80*u)
	drawFace(img, float64(w)*0.78, 380*u, 100*u)
	return img
}

// boxBlur averages each pixel of src with its neighbours up to radius away.
func boxBlur(src *image.RGBA, radius int) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	pass := func(in *image.RGBA, dx, dy int) *image.RGBA {
		out := image.NewRGBA(in.Rect)
		for y := range h {
			for x := range w {
				var sum [4]int
				for d := -radius; d <= radius; d++ {
					i := in.PixOffset(in.Rect.Min.X+min(max(x+d*dx, 0), w-1), in.Rect.Min.Y+min(max(y+d*dy, 0), h-1))
					for c := range sum {
						sum[c] += int(in.Pix[i+c])
					}
				}
				o := out.PixOffset(out.Rect.Min.X+x, out.Rect.Min.Y+y)
				for c, v := range sum {
					out.Pix[o+c] = uint8(v / (2*radius + 1))
				}
			}
		}
		return out
	}
	return pass(pass(src, 1, 0), 0, 1)
}
