// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "bgr_luma.h"
import "C"

import (
	"fmt"
	"unsafe"
)

// BGR24LumaGrid reads a packed BGR24 picture once and gives two things.
//
// luma receives the picture's 8-bit luma, one byte a pixel with no row
// padding: (77 R + 150 G + 29 B + 128) >> 8, the full-range BT.601 weights
// in eighths of a bit.
//
// sums receives, for each cell of a grid of gridW by gridH cells laid over
// the picture, the sums of the B, the G and the R of the cell's pixels, in
// that order, cells in rows from the top. Cell (cx, cy) covers columns
// cx*width/gridW up to (cx+1)*width/gridW and the rows y for which
// y*gridH/height is cy, so the cells tile the picture and one with no
// pixels has zero sums.
//
// bgr holds at least width*height*3 bytes, luma at least width*height and
// sums at least gridW*gridH*3 values; what luma and sums held is
// overwritten.
func BGR24LumaGrid(luma, bgr []byte, width, height, gridW, gridH int, sums []uint64) error {
	// The side limits keep every size below inside an int32 times three.
	const maxSide, maxGrid = 1 << 15, 1 << 10
	if width <= 0 || height <= 0 || width > maxSide || height > maxSide {
		return fmt.Errorf("av: BGR24LumaGrid: invalid picture dimensions %d×%d", width, height)
	}
	if gridW <= 0 || gridH <= 0 || gridW > maxGrid || gridH > maxGrid {
		return fmt.Errorf("av: BGR24LumaGrid: invalid grid %d×%d", gridW, gridH)
	}
	n := width * height
	if len(bgr) < n*3 {
		return fmt.Errorf("av: BGR24LumaGrid: %d bytes of BGR for %d×%d, want %d", len(bgr), width, height, n*3)
	}
	if len(luma) < n {
		return fmt.Errorf("av: BGR24LumaGrid: room for %d luma bytes, want %d", len(luma), n)
	}
	cells := gridW * gridH * 3
	if len(sums) < cells {
		return fmt.Errorf("av: BGR24LumaGrid: room for %d sums, want %d", len(sums), cells)
	}
	sums = sums[:cells]
	clear(sums)
	C.bgr24_luma_grid((*C.uint8_t)(unsafe.Pointer(&bgr[0])), C.int(width), C.int(height),
		(*C.uint8_t)(unsafe.Pointer(&luma[0])), C.int(gridW), C.int(gridH),
		(*C.uint64_t)(unsafe.Pointer(&sums[0])))
	return nil
}
