// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"image"
	"math"
)

// unitLUT maps an 8-bit channel to its value in [0, 1].
var unitLUT = func() (t [256]float32) {
	for i := range t {
		t[i] = float32(i) / 255.0
	}
	return t
}()

// lbPixels is a picture whose 8-bit RGB can be read straight from memory:
// row y starts at pix[y*stride], and a pixel is bpp bytes with R, G and B
// first.
type lbPixels struct {
	pix         []byte
	stride, bpp int
	w, h        int
}

// lbPixelsOf gives direct access to img's pixels when its type allows it.
func lbPixelsOf(img image.Image) (lbPixels, bool) {
	switch m := img.(type) {
	case rgbImage:
		return lbPixels{pix: m.pix, stride: m.w * 3, bpp: 3, w: m.w, h: m.h}, true
	case *image.RGBA:
		// Pix starts at the top-left pixel of Rect, for a sub-image too.
		return lbPixels{pix: m.Pix, stride: m.Stride, bpp: 4, w: m.Rect.Dx(), h: m.Rect.Dy()}, true
	}
	return lbPixels{}, false
}

// letterboxTensorInto is LetterboxTensorRect into the caller's tensor.
// dst holds at least 3*targetW*targetH values and all of those are
// written, so it can be reused from one picture to the next. The values
// are those of the letterbox-a-canvas-then-convert code this replaced, to
// the bit; the tests hold it to that code.
func letterboxTensorInto(dst []float32, img image.Image, targetW, targetH int, pad uint8, mode ResizeMode) {
	if src, ok := lbPixelsOf(img); ok {
		letterboxPixelsInto(dst, src, targetW, targetH, pad, mode)
		return
	}
	dst = dst[:3*targetW*targetH]
	g, c, ok := lbPrepare(dst, img.Bounds(), targetW, targetH, pad)
	if !ok {
		return
	}
	if mode == ResizeBilinear {
		lbBilinearGeneric(dst, img, g, c, targetW)
	} else {
		lbNearestGeneric(dst, img, g, c, targetW)
	}
}

// letterboxPixelsInto is letterboxTensorInto for a picture read straight
// from memory, with no interface call for a pixel.
func letterboxPixelsInto(dst []float32, src lbPixels, targetW, targetH int, pad uint8, mode ResizeMode) {
	dst = dst[:3*targetW*targetH]
	g, c, ok := lbPrepare(dst, image.Rect(0, 0, src.w, src.h), targetW, targetH, pad)
	if !ok {
		return
	}
	switch {
	case g.newW == g.origW && g.newH == g.origH:
		// The fitted picture is the source itself. Both samplers then
		// return every pixel unchanged, so nothing is resampled.
		lbCopyPixels(dst, src, g, c, targetW)
	case mode == ResizeBilinear:
		lbBilinearPixels(dst, src, g, c, targetW)
	default:
		lbNearestPixels(dst, src, g, c, targetW)
	}
}

// lbClip is the part of the fitted picture that lands inside the tensor:
// its columns [dx0, dx1) and rows [dy0, dy1). That is all of it unless
// rounding made the fitted picture larger than the target.
type lbClip struct {
	dx0, dx1, dy0, dy1 int
}

func lbFill(s []float32, v float32) {
	for i := range s {
		s[i] = v
	}
}

// lbPrepare works out where the picture goes and writes the pad value to
// every tensor value the picture will not cover. ok is false when there
// is no picture to draw, and the whole tensor is then pad.
func lbPrepare(dst []float32, srcB image.Rectangle, targetW, targetH int, pad uint8) (letterboxGeom, lbClip, bool) {
	padF := unitLUT[pad]
	g, ok := letterboxGeomFor(srcB, targetW, targetH)
	if !ok {
		lbFill(dst, padF)
		return g, lbClip{}, false
	}
	c := lbClip{dx1: g.newW, dy1: g.newH}
	if g.offsetX < 0 {
		c.dx0 = -g.offsetX
	}
	if g.offsetX+c.dx1 > targetW {
		c.dx1 = targetW - g.offsetX
	}
	if g.offsetY < 0 {
		c.dy0 = -g.offsetY
	}
	if g.offsetY+c.dy1 > targetH {
		c.dy1 = targetH - g.offsetY
	}
	if c.dx1 <= c.dx0 || c.dy1 <= c.dy0 {
		lbFill(dst, padF)
		return g, c, false
	}
	x0, x1 := g.offsetX+c.dx0, g.offsetX+c.dx1
	y0, y1 := g.offsetY+c.dy0, g.offsetY+c.dy1
	plane := targetW * targetH
	for p := 0; p < 3; p++ {
		pl := dst[p*plane : (p+1)*plane]
		lbFill(pl[:y0*targetW], padF)
		lbFill(pl[y1*targetW:], padF)
		if x0 == 0 && x1 == targetW {
			continue
		}
		for y := y0; y < y1; y++ {
			row := pl[y*targetW : (y+1)*targetW]
			lbFill(row[:x0], padF)
			lbFill(row[x1:], padF)
		}
	}
	return g, c, true
}

// lbRows returns the three plane rows that fitted row dy is written to,
// each c.dx1-c.dx0 values long.
func lbRows(dst []float32, g letterboxGeom, c lbClip, targetW, dy int) (r, gr, b []float32) {
	plane := len(dst) / 3
	n := c.dx1 - c.dx0
	o := (g.offsetY+dy)*targetW + g.offsetX + c.dx0
	return dst[o : o+n : o+n], dst[plane+o : plane+o+n : plane+o+n], dst[2*plane+o : 2*plane+o+n : 2*plane+o+n]
}

// lbCopyPixels writes the source picture unscaled.
func lbCopyPixels(dst []float32, src lbPixels, g letterboxGeom, c lbClip, targetW int) {
	bpp := src.bpp
	for dy := c.dy0; dy < c.dy1; dy++ {
		dr, dg, db := lbRows(dst, g, c, targetW, dy)
		row := src.pix[dy*src.stride+c.dx0*bpp:]
		for i := range dr {
			p := row[i*bpp : i*bpp+3 : i*bpp+3]
			dr[i] = unitLUT[p[0]]
			dg[i] = unitLUT[p[1]]
			db[i] = unitLUT[p[2]]
		}
	}
}

// lbStackCols is the widest fitted picture whose column table is kept on
// the stack. A wider one costs one allocation a call.
const lbStackCols = 2048

// lbNearestPixels samples the nearest source pixel, as letterboxNearest
// does.
func lbNearestPixels(dst []float32, src lbPixels, g letterboxGeom, c lbClip, targetW int) {
	var stack [lbStackCols]int32
	n := c.dx1 - c.dx0
	var cols []int32
	if n <= len(stack) {
		cols = stack[:n]
	} else {
		cols = make([]int32, n)
	}
	for i := range cols {
		srcX := int(float64(c.dx0+i)/g.scale + 0.5)
		if srcX >= g.origW {
			srcX = g.origW - 1
		}
		cols[i] = int32(srcX * src.bpp)
	}
	for dy := c.dy0; dy < c.dy1; dy++ {
		srcY := int(float64(dy)/g.scale + 0.5)
		if srcY >= g.origH {
			srcY = g.origH - 1
		}
		row := src.pix[srcY*src.stride:]
		dr, dg, db := lbRows(dst, g, c, targetW, dy)
		for i, o := range cols {
			p := row[o : o+3 : o+3]
			dr[i] = unitLUT[p[0]]
			dg[i] = unitLUT[p[1]]
			db[i] = unitLUT[p[2]]
		}
	}
}

// lbCol is what one column of a bilinear resize needs, worked out once a
// call: the byte offsets of the two source pixels in a row, and the
// weight of the right one and of the left one.
type lbCol struct {
	o0, o1   int32
	tx, omtx float64
}

// lbBilinearPixels interpolates between four source pixels, as
// letterboxBilinear did. The arithmetic is that function's, operation
// for operation, because a float result depends on the order; lbPos and
// lbSum hold the two steps where it also depends on the CPU.
func lbBilinearPixels(dst []float32, src lbPixels, g letterboxGeom, c lbClip, targetW int) {
	var stack [lbStackCols]lbCol
	n := c.dx1 - c.dx0
	var cols []lbCol
	if n <= len(stack) {
		cols = stack[:n]
	} else {
		cols = make([]lbCol, n)
	}
	scaleX := float64(g.origW) / float64(g.newW)
	scaleY := float64(g.origH) / float64(g.newH)
	maxX := float64(g.origW - 1)
	maxY := float64(g.origH - 1)
	for i := range cols {
		dx := c.dx0 + i
		fx := lbPos(dx, scaleX)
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
		cols[i] = lbCol{o0: int32(x0 * src.bpp), o1: int32(x1 * src.bpp), tx: tx, omtx: 1 - tx}
	}
	for dy := c.dy0; dy < c.dy1; dy++ {
		fy := lbPos(dy, scaleY)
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
		omty := 1 - ty
		row0 := src.pix[y0*src.stride:]
		row1 := src.pix[y1*src.stride:]
		dr, dg, db := lbRows(dst, g, c, targetW, dy)
		for i := range cols {
			e := &cols[i]
			w00 := e.omtx * omty
			w10 := e.tx * omty
			w01 := e.omtx * ty
			w11 := e.tx * ty
			p00 := row0[e.o0 : e.o0+3 : e.o0+3]
			p10 := row0[e.o1 : e.o1+3 : e.o1+3]
			p01 := row1[e.o0 : e.o0+3 : e.o0+3]
			p11 := row1[e.o1 : e.o1+3 : e.o1+3]
			dr[i] = unitLUT[lbMix(w00, w10, w01, w11, p00[0], p10[0], p01[0], p11[0])]
			dg[i] = unitLUT[lbMix(w00, w10, w01, w11, p00[1], p10[1], p01[1], p11[1])]
			db[i] = unitLUT[lbMix(w00, w10, w01, w11, p00[2], p10[2], p01[2], p11[2])]
		}
	}
}

// wideLUT maps an 8-bit channel to the 16-bit value color.RGBA gives it,
// b*0x101, as the float64 the weighted sum is taken in.
var wideLUT = func() (t [256]float64) {
	for i := range t {
		t[i] = float64(uint32(i) * 0x101)
	}
	return t
}()

// lbMix is the byte a bilinear sample of four 8-bit channels rounds to.
//
// The code this replaced rounded with math.Round, clamped to 16 bits and
// kept the high byte. Here the weights are never negative and add up to
// 1 give or take a few parts in 1e16, so v is in [0, 65535.5) and the
// clamp never acts. For such a v, int(v+0.5) and math.Round(v) have the
// same high byte: v+0.5 is exact, or is rounded only on crossing a power
// of two, where it lands on or beside that power and truncates to it
// either way; and below 0.5, where the two can differ, both give 0.
func lbMix(w00, w10, w01, w11 float64, c00, c10, c01, c11 uint8) uint8 {
	v := lbSum(w00, w10, w01, w11, wideLUT[c00], wideLUT[c10], wideLUT[c01], wideLUT[c11])
	return uint8(int(v+0.5) >> 8)
}

// lbMix16 is lbMix for 16-bit channels from any color model, which are
// not held to a range, so it rounds and clamps as the earlier code did.
func lbMix16(w00, w10, w01, w11 float64, c00, c10, c01, c11 uint32) uint8 {
	v := lbSum(w00, w10, w01, w11, float64(c00), float64(c10), float64(c01), float64(c11))
	rounded := int(math.Round(v))
	if rounded < 0 {
		rounded = 0
	} else if rounded > 65535 {
		rounded = 65535
	}
	return uint8(rounded >> 8)
}

// lbNearestGeneric is lbNearestPixels through the image.Image interface.
func lbNearestGeneric(dst []float32, src image.Image, g letterboxGeom, c lbClip, targetW int) {
	for dy := c.dy0; dy < c.dy1; dy++ {
		srcY := g.srcB.Min.Y + int(float64(dy)/g.scale+0.5)
		if srcY >= g.srcB.Max.Y {
			srcY = g.srcB.Max.Y - 1
		}
		dr, dg, db := lbRows(dst, g, c, targetW, dy)
		for i := range dr {
			srcX := g.srcB.Min.X + int(float64(c.dx0+i)/g.scale+0.5)
			if srcX >= g.srcB.Max.X {
				srcX = g.srcB.Max.X - 1
			}
			r, gch, b, _ := src.At(srcX, srcY).RGBA()
			dr[i] = unitLUT[uint8(r>>8)]
			dg[i] = unitLUT[uint8(gch>>8)]
			db[i] = unitLUT[uint8(b>>8)]
		}
	}
}

// lbBilinearGeneric is lbBilinearPixels through the image.Image interface.
func lbBilinearGeneric(dst []float32, src image.Image, g letterboxGeom, c lbClip, targetW int) {
	scaleX := float64(g.origW) / float64(g.newW)
	scaleY := float64(g.origH) / float64(g.newH)
	maxX := float64(g.origW - 1)
	maxY := float64(g.origH - 1)
	for dy := c.dy0; dy < c.dy1; dy++ {
		fy := lbPos(dy, scaleY)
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
		dr, dg, db := lbRows(dst, g, c, targetW, dy)
		for i := range dr {
			fx := lbPos(c.dx0+i, scaleX)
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
			w00, w10 := (1-tx)*(1-ty), tx*(1-ty)
			w01, w11 := (1-tx)*ty, tx*ty
			dr[i] = unitLUT[lbMix16(w00, w10, w01, w11, c00[0], c10[0], c01[0], c11[0])]
			dg[i] = unitLUT[lbMix16(w00, w10, w01, w11, c00[1], c10[1], c01[1], c11[1])]
			db[i] = unitLUT[lbMix16(w00, w10, w01, w11, c00[2], c10[2], c01[2], c11[2])]
		}
	}
}
