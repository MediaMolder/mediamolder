//go:build with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import (
	"image"
	"image/color"
	"math"
)

// glyphs is a 5 by 7 capital alphabet for drawing test pictures: no font is in the
// standard library.
var glyphs = map[rune][7]string{
	'A': {".###.", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'B': {"####.", "#...#", "#...#", "####.", "#...#", "#...#", "####."},
	'C': {".###.", "#...#", "#....", "#....", "#....", "#...#", ".###."},
	'D': {"####.", "#...#", "#...#", "#...#", "#...#", "#...#", "####."},
	'E': {"#####", "#....", "#....", "####.", "#....", "#....", "#####"},
	'F': {"#####", "#....", "#....", "####.", "#....", "#....", "#...."},
	'G': {".###.", "#...#", "#....", "#.###", "#...#", "#...#", ".###."},
	'H': {"#...#", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'I': {".###.", "..#..", "..#..", "..#..", "..#..", "..#..", ".###."},
	'K': {"#...#", "#..#.", "#.#..", "##...", "#.#..", "#..#.", "#...#"},
	'L': {"#....", "#....", "#....", "#....", "#....", "#....", "#####"},
	'M': {"#...#", "##.##", "#.#.#", "#.#.#", "#...#", "#...#", "#...#"},
	'N': {"#...#", "##..#", "#.#.#", "#..##", "#...#", "#...#", "#...#"},
	'O': {".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'P': {"####.", "#...#", "#...#", "####.", "#....", "#....", "#...."},
	'R': {"####.", "#...#", "#...#", "####.", "#.#..", "#..#.", "#...#"},
	'S': {".####", "#....", "#....", ".###.", "....#", "....#", "####."},
	'T': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "..#.."},
	'U': {"#...#", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'V': {"#...#", "#...#", "#...#", "#...#", "#...#", ".#.#.", "..#.."},
	'W': {"#...#", "#...#", "#...#", "#.#.#", "#.#.#", "##.##", "#...#"},
	'Y': {"#...#", "#...#", ".#.#.", "..#..", "..#..", "..#..", "..#.."},
}

// inked reports whether the point (u, v) of a line of text is ink, where the line is 7
// units high and each letter is 5 wide with 1 between: a space is a letter of no ink.
func inked(s string, u, v float64) bool {
	if u < 0 || v < 0 || v >= 7 {
		return false
	}
	cell, col := int(u)/6, int(u)%6
	if cell >= len(s) || col >= 5 {
		return false
	}
	g, ok := glyphs[rune(s[cell])]
	return ok && g[int(v)][col] == '#'
}

// textWidth is how wide s is drawn when its letters are height pixels high.
func textWidth(s string, height float64) float64 { return float64(len(s)*6-1) * height / 7 }

// drawText draws s into img with letters height pixels high, its top-left corner at (x, y),
// its baseline sloping by deg degrees (positive runs down to the right), and returns the
// drawn line's corners, clockwise from the top-left of the upright text. Edges are
// smoothed by taking 3 by 3 samples to a pixel.
func drawText(img *image.RGBA, s string, x, y, height, deg float64, ink color.RGBA) [4][2]float64 {
	unit := height / 7
	ux, uy := math.Cos(deg*math.Pi/180), math.Sin(deg*math.Pi/180)
	w := textWidth(s, height)
	corner := func(a, b float64) [2]float64 { return [2]float64{x + a*ux - b*uy, y + a*uy + b*ux} }
	q := [4][2]float64{corner(0, 0), corner(w, 0), corner(w, height), corner(0, height)}
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, c := range q {
		x0, x1, y0, y1 = min(x0, c[0]), max(x1, c[0]), min(y0, c[1]), max(y1, c[1])
	}
	b := img.Bounds()
	for py := max(int(y0)-1, b.Min.Y); py <= min(int(y1)+1, b.Max.Y-1); py++ {
		for px := max(int(x0)-1, b.Min.X); px <= min(int(x1)+1, b.Max.X-1); px++ {
			n := 0
			for sy := 0; sy < 3; sy++ {
				for sx := 0; sx < 3; sx++ {
					dx, dy := float64(px)+(float64(sx)+0.5)/3-x, float64(py)+(float64(sy)+0.5)/3-y
					if inked(s, (dx*ux+dy*uy)/unit, (dy*ux-dx*uy)/unit) {
						n++
					}
				}
			}
			if n == 0 {
				continue
			}
			o := img.PixOffset(px, py)
			for c, v := range [3]uint8{ink.R, ink.G, ink.B} {
				img.Pix[o+c] = uint8((int(img.Pix[o+c])*(9-n) + int(v)*n + 4) / 9)
			}
		}
	}
	return q
}

// backdrop returns a w by h picture of a soft gradient with a little noise: a plain stand-in
// for video behind a graphic.
func backdrop(w, h int, seed uint32) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	s := seed*2654435761 + 1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s = s*1664525 + 1013904223
			n := int(s>>28) - 8
			o := img.PixOffset(x, y)
			img.Pix[o] = uint8(40 + 60*x/w + n)
			img.Pix[o+1] = uint8(50 + 50*y/h + n)
			img.Pix[o+2] = uint8(90 + n)
			img.Pix[o+3] = 255
		}
	}
	return img
}
