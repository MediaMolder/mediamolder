// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"testing"

	"github.com/MediaMolder/MediaMolder/motion"
)

// square is a small object that moves right by step pixels a frame.
type square struct{ x, y, size, step int }

func (s square) at(n int) (x0, y0, x1, y1 int) {
	return s.x + n*s.step, s.y, s.x + n*s.step + s.size, s.y + s.size
}

// The squares sit off the 8-pixel grid, so each one covers part of an 8x8
// block: a quarter of it, its left or right half, or its top or bottom half.
var smallSquares = []square{
	{x: 20, y: 20, size: 8, step: 8},
	{x: 20, y: 48, size: 8, step: 8},
	{x: 16, y: 76, size: 8, step: 8},
}

// squaresOverStill draws the squares over a background that does not move.
// Every pixel has its own value, so a 4x4 block has one exact match.
func squaresOverStill(n int, luma []byte, stride, w, h int) {
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			luma[y*stride+x] = texture(4*x, 4*y, 0)
		}
	}
	for i, s := range smallSquares {
		x0, y0, x1, y1 := s.at(n)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				luma[y*stride+x] = texture(4*(x-x0), 4*(y-y0), i+1)
			}
		}
	}
}

func subPartitionClip() clip {
	return clip{
		codec: "libx264", w: 160, h: 96, frames: 8,
		opts: x264("scenecut=0:partitions=all:me=esa:merange=16",
			map[string]string{"preset": "slower", "bf": "0", "refs": "1"}),
		paint: squaresOverStill,
	}
}

// predictedArea fails the test unless, in every 8x8 quarter of every
// macroblock, the records that point at one reference cover the quarter
// exactly once. The clips it is given put a picture on one list only.
func predictedArea(t *testing.T, ds []decoded) {
	t.Helper()
	type key struct {
		x, y   int
		refPTS int64
	}
	for i, d := range ds {
		area := map[key]int{}
		for _, v := range d.mv.Vectors {
			if v.Kind == motion.BlockIntra {
				continue
			}
			for y := v.Y &^ 7; y < v.Y+v.H; y += 8 {
				for x := v.X &^ 7; x < v.X+v.W; x += 8 {
					w := min(v.X+v.W, x+8) - max(v.X, x)
					h := min(v.Y+v.H, y+8) - max(v.Y, y)
					area[key{x, y, v.RefPTS}] += w * h
				}
			}
		}
		for k, a := range area {
			if a != 64 {
				t.Fatalf("frame %d: the records at (%d,%d) that point at pts %d cover %d pixels of the 8x8 block, want 64",
					i, k.x, k.y, k.refPTS, a)
			}
		}
	}
}

// TestMotionVectorsSubPartitions: an 8x8 block the stream splits into 8x4,
// 4x8 or 4x4 gives one record per part, each with its own vector. The stock
// walk stops at 8x8 and reads the vector of the block's top-left 4x4.
func TestMotionVectorsSubPartitions(t *testing.T) {
	requireMotionRef(t)
	path := subPartitionClip().write(t)
	ds := decodeClip(t, path, DecoderOptions{ThreadCount: 1, MotionVectors: true}, nil)
	if len(ds) != subPartitionClip().frames {
		t.Fatalf("decoded %d frames, want %d", len(ds), subPartitionClip().frames)
	}
	inside := func(v motion.MotionVector, x0, y0, x1, y1 int) bool {
		return v.X >= x0 && v.Y >= y0 && v.X+v.W <= x1 && v.Y+v.H <= y1
	}
	apart := func(v motion.MotionVector, x0, y0, x1, y1 int) bool {
		return v.X >= x1 || v.Y >= y1 || v.X+v.W <= x0 || v.Y+v.H <= y0
	}
	shapes := map[[2]int]bool{}
	var moved, split bool
	for n, d := range ds {
		if d.err != nil {
			t.Fatalf("frame %d: %v", n, d.err)
		}
		vectors := map[[2]int]map[[2]int]bool{} // 8x8 block -> the vectors in it
		for _, v := range d.mv.Vectors {
			if v.Kind == motion.BlockIntra || (v.W >= 8 && v.H >= 8) {
				continue
			}
			if v.W != 4 && v.W != 8 || v.H != 4 && v.H != 8 {
				t.Fatalf("frame %d: a record of %dx%d: %+v", n, v.W, v.H, v)
			}
			shapes[[2]int{v.W, v.H}] = true
			b := [2]int{v.X &^ 7, v.Y &^ 7}
			if vectors[b] == nil {
				vectors[b] = map[[2]int]bool{}
			}
			vectors[b][[2]int{v.DX, v.DY}] = true

			// A part that lies in a square moved with it. A part that
			// touches no square, now or a frame ago, did not move.
			still := true
			for _, s := range smallSquares {
				x0, y0, x1, y1 := s.at(n)
				if inside(v, x0, y0, x1, y1) {
					if v.DX != -s.step*v.Scale || v.DY != 0 {
						t.Errorf("frame %d: a part inside the square at (%d,%d) has vector (%d,%d)/%d, want (%d,0): %+v",
							n, x0, y0, v.DX, v.DY, v.Scale, -s.step*v.Scale, v)
					}
					moved = true
				}
				px0, py0, px1, py1 := s.at(n - 1)
				still = still && apart(v, x0, y0, x1, y1) && apart(v, px0, py0, px1, py1)
			}
			if still && (v.DX != 0 || v.DY != 0) {
				t.Errorf("frame %d: a part of the still background has vector (%d,%d): %+v", n, v.DX, v.DY, v)
			}
		}
		for _, vs := range vectors {
			split = split || len(vs) > 1
		}
	}
	for _, shape := range [][2]int{{8, 4}, {4, 8}, {4, 4}} {
		if !shapes[shape] {
			t.Errorf("no %dx%d record in any frame", shape[0], shape[1])
		}
	}
	if !moved {
		t.Error("no part smaller than 8x8 inside a moving square")
	}
	if !split {
		t.Error("no 8x8 block whose parts have different vectors")
	}
	predictedArea(t, ds)
	sameRecords(t, "1 thread against 4", ds,
		decodeClip(t, path, DecoderOptions{ThreadCount: 4, MotionVectors: true}, nil))

	// B-frames: a part is exported once for each list its block uses.
	predictedArea(t, decodeClip(t, bFrameClip(quarters).write(t), DecoderOptions{MotionVectors: true}, nil))
	predictedArea(t, decodeClip(t, bFrameClip(fourVectors).write(t), DecoderOptions{MotionVectors: true}, nil))
}
