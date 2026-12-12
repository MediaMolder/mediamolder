// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"image"
	"image/color"
	"math"
)

// letterboxTensorRef is LetterboxTensorRect as it was before the tensor
// was written directly: letterbox onto an RGBA canvas, then convert the
// canvas. The direct code must give these values to the bit.
func letterboxTensorRef(img image.Image, targetW, targetH int, pad uint8, mode ResizeMode) []float32 {
	var lb *image.RGBA
	if mode == ResizeBilinear {
		lb = letterboxBilinear(img, targetW, targetH, pad)
	} else {
		lb = letterboxNearest(img, targetW, targetH, pad)
	}
	return rgbaToPlanar(lb)
}

func letterboxBilinear(src image.Image, targetW, targetH int, pad uint8) *image.RGBA {
	g, ok := letterboxGeomOf(src, targetW, targetH)
	if !ok {
		return newLetterboxCanvas(targetW, targetH, pad)
	}
	dst := newLetterboxCanvas(targetW, targetH, pad)
	scaleX := float64(g.origW) / float64(g.newW)
	scaleY := float64(g.origH) / float64(g.newH)
	maxX := float64(g.origW - 1)
	maxY := float64(g.origH - 1)
	for dy := 0; dy < g.newH; dy++ {
		fy := (float64(dy)+0.5)*scaleY - 0.5
		if fy < 0 {
			fy = 0
		} else if fy > maxY {
			fy = maxY
		}
		y0 := int(math.Floor(fy))
		y1 := y0 + 1
		if y1 > g.origH-1 {
			y1 = g.origH - 1
		}
		ty := fy - float64(y0)
		for dx := 0; dx < g.newW; dx++ {
			fx := (float64(dx)+0.5)*scaleX - 0.5
			if fx < 0 {
				fx = 0
			} else if fx > maxX {
				fx = maxX
			}
			x0 := int(math.Floor(fx))
			x1 := x0 + 1
			if x1 > g.origW-1 {
				x1 = g.origW - 1
			}
			tx := fx - float64(x0)
			c00 := colorRGBA16(src.At(g.srcB.Min.X+x0, g.srcB.Min.Y+y0))
			c10 := colorRGBA16(src.At(g.srcB.Min.X+x1, g.srcB.Min.Y+y0))
			c01 := colorRGBA16(src.At(g.srcB.Min.X+x0, g.srcB.Min.Y+y1))
			c11 := colorRGBA16(src.At(g.srcB.Min.X+x1, g.srcB.Min.Y+y1))
			dst.SetRGBA(g.offsetX+dx, g.offsetY+dy, color.RGBA{
				R: bilinearChannel(c00, c10, c01, c11, 0, tx, ty),
				G: bilinearChannel(c00, c10, c01, c11, 1, tx, ty),
				B: bilinearChannel(c00, c10, c01, c11, 2, tx, ty),
				A: bilinearChannel(c00, c10, c01, c11, 3, tx, ty),
			})
		}
	}
	return dst
}

// bilinearChannel is the mixing step of the earlier code, as it was.
func bilinearChannel(c00, c10, c01, c11 [4]uint32, ch int, tx, ty float64) uint8 {
	v := (1-tx)*(1-ty)*float64(c00[ch]) + tx*(1-ty)*float64(c10[ch]) +
		(1-tx)*ty*float64(c01[ch]) + tx*ty*float64(c11[ch])
	rounded := int(math.Round(v))
	if rounded < 0 {
		rounded = 0
	} else if rounded > 65535 {
		rounded = 65535
	}
	return uint8(rounded >> 8)
}
