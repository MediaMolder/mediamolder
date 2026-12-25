// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"os"
	"reflect"
	"testing"

	"github.com/MediaMolder/MediaMolder/motion"
)

// hevcRevision is the first revision of the patch that exports from HEVC.
const hevcRevision = 3

// requireHEVCMotionRef skips the test when the linked libavcodec has no
// HEVC export, or fails it when CI demands the patch.
func requireHEVCMotionRef(t *testing.T) {
	t.Helper()
	requireMotionRef(t)
	if rev := MotionRefRevision(); rev < hevcRevision {
		if os.Getenv(requireMotionRefEnv) == "1" {
			t.Fatalf("%s=1 but libavcodec has revision %d of %s, and HEVC needs %d",
				requireMotionRefEnv, rev, motionRefPatch, hevcRevision)
		}
		t.Skipf("libavcodec has revision %d of %s, and HEVC needs %d", rev, motionRefPatch, hevcRevision)
	}
}

func x265(params string, opts map[string]string) map[string]string {
	out := map[string]string{"preset": "medium", "x265-params": "log-level=error:" + params}
	for k, v := range opts {
		out[k] = v
	}
	return out
}

// hevcSizes are the widths and heights a prediction unit or an intra coding
// unit can have: halves, quarters and three-quarters of a coding block of 8
// to 64.
var hevcSizes = map[int]bool{4: true, 8: true, 12: true, 16: true, 24: true, 32: true, 48: true, 64: true}

type rect struct{ x, y, w, h int }

// units returns the distinct blocks of a frame's records. A unit predicted
// from two pictures has two records and is one block.
func units(m motion.Motion) map[rect]bool {
	set := map[rect]bool{}
	for _, v := range m.Vectors {
		set[rect{v.X, v.Y, v.W, v.H}] = true
	}
	return set
}

// tiling paints the blocks of a frame's records into the coded picture and
// returns how many pixels they cover. It fails the test when a block is not
// a legal HEVC size, lies outside the coded picture, or overlaps another.
func tiling(t *testing.T, what string, m motion.Motion) (covered []bool, pixels int) {
	t.Helper()
	covered = make([]bool, m.CodedWidth*m.CodedHeight)
	for r := range units(m) {
		if !hevcSizes[r.w] || !hevcSizes[r.h] || r.w+r.h < 12 {
			t.Fatalf("%s: a %dx%d block at (%d,%d) is not an HEVC unit", what, r.w, r.h, r.x, r.y)
		}
		if r.x < 0 || r.y < 0 || r.x+r.w > m.CodedWidth || r.y+r.h > m.CodedHeight {
			t.Fatalf("%s: the %dx%d block at (%d,%d) is outside the %dx%d coded picture",
				what, r.w, r.h, r.x, r.y, m.CodedWidth, m.CodedHeight)
		}
		for y := r.y; y < r.y+r.h; y++ {
			for x := r.x; x < r.x+r.w; x++ {
				if covered[y*m.CodedWidth+x] {
					t.Fatalf("%s: two blocks cover (%d,%d); one is %dx%d at (%d,%d)", what, x, y, r.w, r.h, r.x, r.y)
				}
				covered[y*m.CodedWidth+x] = true
			}
		}
		pixels += r.w * r.h
	}
	return covered, pixels
}

// TestMotionVectorsHEVCNamesTheReference: an HEVC vector is labelled with a
// frame the caller held, across several reference pictures and B-frames, and
// it is the vector of the motion in the picture.
func TestMotionVectorsHEVCNamesTheReference(t *testing.T) {
	requireHEVCMotionRef(t)
	const step = 2
	path := clip{
		codec: "libx265", w: 320, h: 192, frames: 24,
		opts:  x265("bframes=3:b-adapt=0:b-pyramid=1:ref=3:scenecut=0", nil),
		paint: pan(step),
	}.write(t)
	for _, threads := range []int{1, 4} {
		ds := decodeClip(t, path, DecoderOptions{ThreadCount: threads, MotionVectors: true}, nil)
		if len(ds) != 24 {
			t.Fatalf("threads %d: decoded %d frames, want 24", threads, len(ds))
		}
		pts := map[int64]bool{}
		for _, d := range ds {
			pts[d.pts] = true
		}
		for i, d := range ds {
			if d.err != nil {
				t.Fatalf("threads %d: frame %d: %v", threads, i, d.err)
			}
			if !d.cloneSame {
				t.Errorf("threads %d: frame %d: a clone returned other records", threads, i)
			}
			for _, v := range d.mv.Vectors {
				if v.RefKnown || v.RefOffset != 0 {
					t.Fatalf("frame %d: MotionVectors set an offset: %+v", i, v)
				}
				if v.Kind == motion.BlockIntra {
					continue
				}
				if !pts[v.RefPTS] {
					t.Fatalf("frame %d: RefPTS %d is not a frame of this clip: %+v", i, v.RefPTS, v)
				}
				if v.Scale != 4 || v.RefField != motion.FieldFrame {
					t.Fatalf("frame %d: scale %d, field %d; want 4 and a frame: %+v", i, v.Scale, v.RefField, v)
				}
			}
		}
		fs := cameraFrames(ds)
		motion.Camera(fs, motion.DefaultOptions())
		var far, back, forward bool
		inter, moved := 0, 0
		for i, f := range fs {
			for _, v := range f.Vectors {
				if v.Kind == motion.BlockIntra {
					continue
				}
				if !v.RefKnown {
					t.Fatalf("frame %d: Camera did not find the reference of %+v", i, v)
				}
				inter++
				// The picture moves right by step pixels a frame, so the
				// match in a frame o frames away is step*o pixels along.
				if v.DX == step*v.RefOffset*v.Scale && v.DY == 0 {
					moved++
				}
			}
			switch ds[i].pictType {
			case pictTypeP:
				far = far || hasOffset(f, -2) || hasOffset(f, -3) || hasOffset(f, -4)
			case pictTypeB:
				back = back || hasOffset(f, -1)
				forward = forward || hasOffset(f, 1) || hasOffset(f, 2)
			}
		}
		if !far {
			t.Errorf("threads %d: no P-frame vector further back than the previous frame", threads)
		}
		if !back {
			t.Errorf("threads %d: no B-frame vector with RefOffset -1", threads)
		}
		if !forward {
			t.Errorf("threads %d: no B-frame vector with a positive RefOffset", threads)
		}
		if inter == 0 || moved*10 < inter*9 {
			t.Errorf("threads %d: %d of %d vectors are the pan's; want nine in ten", threads, moved, inter)
		}
	}
}

// TestMotionVectorsHEVCTwoReferences: a picture that predicts its halves
// from two earlier pictures names each one. The left half repeats every
// second frame and the right half pans, so a unit on the left points two
// frames back and one on the right points at the previous frame. Label
// every vector with the first picture of its list and the left half is
// wrong.
func TestMotionVectorsHEVCTwoReferences(t *testing.T) {
	requireHEVCMotionRef(t)
	c := clip{
		codec: "libx265", w: 320, h: 192, frames: 8,
		opts:  x265("bframes=0:ref=3:scenecut=0:me=full:merange=16", nil),
		paint: twoReferences,
	}
	ds := decodeClip(t, c.write(t), DecoderOptions{ThreadCount: 1, MotionVectors: true}, nil)
	if len(ds) != c.frames {
		t.Fatalf("decoded %d frames, want %d", len(ds), c.frames)
	}
	var left, leftRight, right, rightRight int
	for n := 2; n < len(ds); n++ {
		for _, v := range ds[n].mv.Vectors {
			if v.Kind == motion.BlockIntra {
				continue
			}
			switch {
			case v.X+v.W <= c.w/2-16:
				left++
				if v.RefPTS == ds[n-2].pts && v.DX == 0 && v.DY == 0 {
					leftRight++
				}
			case v.X >= c.w/2+16:
				right++
				if v.RefPTS == ds[n-1].pts && v.DX == -3*v.Scale && v.DY == 0 {
					rightRight++
				}
			}
		}
	}
	if left == 0 || leftRight*10 < left*9 {
		t.Errorf("%d of %d units on the left point two frames back with no motion; want nine in ten", leftRight, left)
	}
	if right == 0 || rightRight*10 < right*9 {
		t.Errorf("%d of %d units on the right point at the previous frame with the pan's vector; want nine in ten", rightRight, right)
	}
}

// hevcShapesClip is small squares moving over a still background, with one
// reference and no B-frames, so a predicted frame has units of every kind:
// skipped background, merged and coded units round the squares, and the
// rectangular units that follow a square off the 8-pixel grid. The picture
// is not a multiple of the 64-pixel coding tree block, so its right and
// bottom blocks are cut. The search is exhaustive, so a square's exact match
// is found.
func hevcShapesClip() clip {
	return clip{
		codec: "libx265", w: 160, h: 96, frames: 8,
		opts: x265("bframes=0:ref=1:scenecut=0:rect=1:amp=1:qp=18:wpp=1:me=full:merange=16",
			map[string]string{"preset": "slow"}),
		paint: squaresOverStill,
	}
}

// TestMotionVectorsHEVCUnits: one record per prediction unit, with the
// unit's own size and vector, a kind that tells a coded vector from an
// inferred one, and no pixel of a predicted picture left out or counted
// twice.
func TestMotionVectorsHEVCUnits(t *testing.T) {
	requireHEVCMotionRef(t)
	c := hevcShapesClip()
	ds := decodeClip(t, c.write(t), DecoderOptions{ThreadCount: 1, MotionVectors: true}, nil)
	if len(ds) != c.frames {
		t.Fatalf("decoded %d frames, want %d", len(ds), c.frames)
	}
	if len(ds[0].mv.Vectors) != 0 {
		t.Errorf("the intra frame has %d records, want none", len(ds[0].mv.Vectors))
	}
	kinds := map[motion.BlockKind]int{}
	var oblong, small, inSquare, still int
	for n := 1; n < len(ds); n++ {
		d := ds[n]
		if d.err != nil || len(d.mv.Vectors) == 0 {
			t.Fatalf("frame %d: %d records, err %v", n, len(d.mv.Vectors), d.err)
		}
		if d.mv.CodedWidth != c.w || d.mv.CodedHeight != c.h {
			t.Fatalf("frame %d: coded picture %dx%d, want %dx%d", n, d.mv.CodedWidth, d.mv.CodedHeight, c.w, c.h)
		}
		if _, pixels := tiling(t, "frame", d.mv); pixels != c.w*c.h {
			t.Fatalf("frame %d: the records cover %d pixels of %d", n, pixels, c.w*c.h)
		}
		for _, v := range d.mv.Vectors {
			kinds[v.Kind]++
			if v.Kind == motion.BlockIntra {
				if v.W != v.H || v.DX != 0 || v.DY != 0 || v.RefPTS != motion.NoPTSValue {
					t.Fatalf("frame %d: intra record %+v", n, v)
				}
				continue
			}
			if v.RefPTS != ds[n-1].pts {
				t.Fatalf("frame %d: RefPTS %d, want the previous frame's %d", n, v.RefPTS, ds[n-1].pts)
			}
			if v.W != v.H {
				oblong++
			}
			if v.W == 4 || v.H == 4 {
				small++
			}
			inside := false
			for _, s := range smallSquares {
				x0, y0, x1, y1 := s.at(n)
				if v.X >= x0 && v.Y >= y0 && v.X+v.W <= x1 && v.Y+v.H <= y1 {
					inside = true
					if v.DX != -s.step*v.Scale || v.DY != 0 {
						t.Errorf("frame %d: the unit at (%d,%d) inside a square has vector (%d,%d), want (%d,0)",
							n, v.X, v.Y, v.DX, v.DY, -s.step*v.Scale)
					}
					inSquare++
				}
			}
			if !inside && v.Kind == motion.BlockSkipped && v.DX == 0 && v.DY == 0 {
				still++
			}
		}
	}
	for kind, name := range map[motion.BlockKind]string{
		motion.BlockCoded: "coded", motion.BlockSkipped: "skipped", motion.BlockDirect: "merged",
	} {
		if kinds[kind] == 0 {
			t.Errorf("no %s unit in the clip", name)
		}
	}
	if oblong == 0 {
		t.Error("no unit that is not square")
	}
	if small == 0 {
		t.Error("no 8x4 or 4x8 unit")
	}
	if inSquare == 0 {
		t.Error("no unit lies inside a moving square")
	}
	if still == 0 {
		t.Error("no skipped unit of the still background")
	}
}

// TestMotionVectorsHEVCIntraUnit: a hole in a predicted picture is one
// intra record per coding unit, and the units round it are still exported.
func TestMotionVectorsHEVCIntraUnit(t *testing.T) {
	requireHEVCMotionRef(t)
	path := clip{
		codec: "libx265", w: 320, h: 192, frames: 4,
		opts:  x265("bframes=0:ref=1:scenecut=0", nil),
		paint: intraPatch,
	}.write(t)
	ds := decodeClip(t, path, DecoderOptions{ThreadCount: 1, MotionVectors: true}, nil)
	if len(ds) != 4 {
		t.Fatalf("decoded %d frames, want 4", len(ds))
	}
	intra, inter := 0, 0
	for n := 1; n < len(ds); n++ {
		if _, pixels := tiling(t, "frame", ds[n].mv); pixels != 320*192 {
			t.Fatalf("frame %d: the records cover %d pixels of %d", n, pixels, 320*192)
		}
		for _, v := range ds[n].mv.Vectors {
			if v.Kind == motion.BlockIntra {
				intra++
			} else {
				inter++
			}
		}
	}
	if intra == 0 || inter == 0 {
		t.Errorf("%d intra and %d inter records; want both", intra, inter)
	}
}

// TestMotionVectorsHEVCSameAtEveryThreadCount: the records, and their
// order, do not depend on how many threads decoded the picture or on
// whether they were frame threads or the rows of one picture.
func TestMotionVectorsHEVCSameAtEveryThreadCount(t *testing.T) {
	requireHEVCMotionRef(t)
	path := clip{
		codec: "libx265", w: 320, h: 256, frames: 24,
		opts:  x265("bframes=2:b-adapt=0:b-pyramid=0:ref=2:scenecut=0:wpp=1:ctu=32", nil),
		paint: twoReferences,
	}.write(t)
	one := decodeClip(t, path, DecoderOptions{ThreadCount: 1, MotionVectors: true}, nil)
	if len(one) != 24 {
		t.Fatalf("decoded %d frames, want 24", len(one))
	}
	records := 0
	for _, d := range one {
		records += len(d.mv.Vectors)
	}
	if records == 0 {
		t.Fatal("no records with one thread")
	}
	for name, opts := range map[string]DecoderOptions{
		"4 frame threads": {ThreadCount: 4, ThreadType: "frame", MotionVectors: true},
		"4 row threads":   {ThreadCount: 4, ThreadType: "slice", MotionVectors: true},
		"automatic":       {ThreadCount: ThreadsAuto, MotionVectors: true},
	} {
		got := decodeClip(t, path, opts, nil)
		sameRecords(t, name, one, got)
		for i := range one {
			if !reflect.DeepEqual(one[i].mv, got[i].mv) {
				t.Fatalf("%s: frame %d has the same records in another order", name, i)
			}
		}
	}
}

// hevcNALs splits a length-prefixed HEVC access unit into its NAL units and
// says, for each, whether it is a slice segment and whether it is the first
// of its picture.
func hevcNALs(t *testing.T, au []byte) (nals [][]byte, slice, first []bool) {
	t.Helper()
	for len(au) >= 4 {
		n := int(au[0])<<24 | int(au[1])<<16 | int(au[2])<<8 | int(au[3])
		if n < 3 || 4+n > len(au) {
			t.Fatalf("bad NAL length %d in a %d-byte access unit", n, len(au))
		}
		nal := au[:4+n]
		au = au[4+n:]
		typ := nal[4] >> 1 & 0x3F
		nals = append(nals, nal)
		slice = append(slice, typ < 32)
		// first_slice_segment_in_pic_flag is the first bit after the
		// two-byte NAL header.
		first = append(first, typ < 32 && nal[6]&0x80 != 0)
	}
	return
}

// hevcSliceClip is an intra frame and seven P-frames, each in two slices of
// whole rows of 16-pixel coding tree blocks. x265 writes slices only with
// one entry point a row.
func hevcSliceClip() clip {
	return clip{
		codec: "libx265", w: 320, h: 192, frames: 8,
		opts:  x265("bframes=0:ref=1:scenecut=0:slices=2:ctu=16:min-cu-size=8:wpp=1", nil),
		paint: pan(4),
	}
}

// TestMotionVectorsHEVCLostSlice: the coding tree blocks of a lost slice
// export nothing. HEVC does not conceal, so nothing fills them in, and the
// only thing between the lost rows and the records another picture left in
// the same table is the reset when a picture starts. Every P-frame from the
// third on loses its second slice, and the tables they are handed were
// last used by pictures that decoded all of theirs.
func TestMotionVectorsHEVCLostSlice(t *testing.T) {
	requireHEVCMotionRef(t)
	c := hevcSliceClip()
	path := c.write(t)
	const firstLost = 3
	whole := decodeClip(t, path, DecoderOptions{ThreadCount: 1, MotionVectors: true}, nil)
	for name, opts := range map[string]DecoderOptions{
		"1 thread":        {ThreadCount: 1, MotionVectors: true},
		"4 frame threads": {ThreadCount: 4, ThreadType: "frame", MotionVectors: true},
	} {
		t.Run(name, func(t *testing.T) {
			slices := 0
			drop := func(i int, data []byte) []byte {
				nals, slice, first := hevcNALs(t, data)
				var out []byte
				for k, nal := range nals {
					if slice[k] && !first[k] {
						slices++
						if i >= firstLost {
							continue
						}
					}
					out = append(out, nal...)
				}
				return out
			}
			ds := decodeClip(t, path, opts, drop)
			if len(ds) != c.frames || len(whole) != c.frames {
				t.Fatalf("decoded %d frames, and %d undamaged; want %d", len(ds), len(whole), c.frames)
			}
			if slices != c.frames {
				t.Fatalf("the encoder wrote %d second slices in %d frames", slices, c.frames)
			}
			for n := 1; n < firstLost; n++ {
				if !reflect.DeepEqual(ds[n].mv, whole[n].mv) {
					t.Fatalf("frame %d is undamaged and differs from the undamaged decode", n)
				}
			}
			for n := firstLost; n < c.frames; n++ {
				d := ds[n]
				if d.err != nil || len(d.mv.Vectors) == 0 {
					t.Fatalf("frame %d: %d records, err %v", n, len(d.mv.Vectors), d.err)
				}
				covered, pixels := tiling(t, "damaged frame", d.mv)
				// The first slice is whole rows from the top.
				edge := pixels / c.w
				if pixels%c.w != 0 || edge%16 != 0 || edge == 0 || edge >= c.h {
					t.Fatalf("frame %d: the records cover %d pixels, which is not some of the %d-pixel rows of blocks", n, pixels, c.w*16)
				}
				for y := 0; y < c.h; y++ {
					for x := 0; x < c.w; x++ {
						if covered[y*c.w+x] != (y < edge) {
							t.Fatalf("frame %d: (%d,%d) covered %t, and the first slice ends at row %d",
								n, x, y, covered[y*c.w+x], edge)
						}
					}
				}
				// What was decoded is what the undamaged decode has there.
				want := map[block]int{}
				for _, v := range whole[n].mv.Vectors {
					if v.Y < edge {
						want[block{v.X, v.Y, v.W, v.H, v.DX, v.DY, v.RefPTS, v.Kind}]++
					}
				}
				if got := blockSet(d.mv); !reflect.DeepEqual(got, want) {
					t.Fatalf("frame %d: %d distinct records above the cut, the undamaged decode has %d", n, len(got), len(want))
				}
			}
		})
	}
}

// TestMotionVectorsHEVCRepeatedSlice: a slice that arrives twice is decoded
// twice, and its coding tree blocks still export each unit once.
func TestMotionVectorsHEVCRepeatedSlice(t *testing.T) {
	requireHEVCMotionRef(t)
	c := hevcSliceClip()
	path := c.write(t)
	opts := DecoderOptions{ThreadCount: 1, MotionVectors: true}
	whole := decodeClip(t, path, opts, nil)
	repeated := 0
	repeat := func(i int, data []byte) []byte {
		nals, slice, first := hevcNALs(t, data)
		var out []byte
		for k, nal := range nals {
			out = append(out, nal...)
			if i > 0 && slice[k] && !first[k] {
				out = append(out, nal...)
				repeated++
			}
		}
		return out
	}
	ds := decodeClip(t, path, opts, repeat)
	if len(ds) != c.frames || len(whole) != c.frames {
		t.Fatalf("decoded %d frames, and %d unrepeated; want %d", len(ds), len(whole), c.frames)
	}
	if repeated != c.frames-1 {
		t.Fatalf("repeated %d slices, want %d", repeated, c.frames-1)
	}
	for n := 1; n < c.frames; n++ {
		if len(ds[n].mv.Vectors) != len(whole[n].mv.Vectors) {
			t.Fatalf("frame %d: %d records with a slice repeated, %d without", n, len(ds[n].mv.Vectors), len(whole[n].mv.Vectors))
		}
		if !reflect.DeepEqual(ds[n].mv, whole[n].mv) {
			t.Fatalf("frame %d: the records differ when a slice is repeated", n)
		}
	}
}

// TestMotionVectorsHEVCFailedBlock: decoded in order, a coding tree block
// whose decode fails exports none of its units, the ones decoded before the
// failure included, and so does the rest of its slice.
//
// The decoder reports a failure only when the damaged bytes decode to
// something the syntax forbids, and most damage does not: the slice then
// ends early, or runs on, with every block whole. So the test damages one
// slice from many places and looks at the pictures that came out partly
// decoded. Export a failed block and about half of them have a block that
// is partly covered. Whether any picture is partly decoded depends on the
// encoder's bytes: with none, the test skips.
func TestMotionVectorsHEVCFailedBlock(t *testing.T) {
	requireHEVCMotionRef(t)
	const ctb = 64
	c := clip{
		codec: "libx265", w: 320, h: 192, frames: 3,
		opts:  x265(hevcFragileParams+":wpp=0", nil),
		paint: twoReferences,
	}
	path := c.write(t)
	partial := 0
	for from := 1; from < damageSteps; from++ {
		damage := damageSlices(t, c.frames-1, from, func(k int, first bool) bool { return true })
		ds := decodeClip(t, path, DecoderOptions{ThreadCount: 1, MotionVectors: true}, damage)
		if len(ds) != c.frames {
			continue // the decoder dropped the picture
		}
		d := ds[c.frames-1]
		if d.err != nil {
			t.Fatalf("damage from %d/%d: %v", from, damageSteps, d.err)
		}
		if len(d.mv.Vectors) == 0 {
			continue
		}
		covered, pixels := tiling(t, "damaged frame", d.mv)
		if pixels == c.w*c.h {
			continue // the decoder did not notice
		}
		partial++
		for by := 0; by < c.h; by += ctb {
			for bx := 0; bx < c.w; bx += ctb {
				n := 0
				for y := by; y < by+ctb; y++ {
					for x := bx; x < bx+ctb; x++ {
						if covered[y*c.w+x] {
							n++
						}
					}
				}
				if n != 0 && n != ctb*ctb {
					t.Fatalf("damage from %d/%d: the block at (%d,%d) has %d of %d pixels covered", from, damageSteps, bx, by, n, ctb*ctb)
				}
			}
		}
	}
	if partial == 0 {
		t.Skip("no damage made the decoder report a failed block with this encoder's stream")
	}
	t.Logf("%d damaged pictures were partly decoded", partial)
}

// A quantiser step coded for every 8x8 gives damaged bytes many values the
// decoder checks the range of, in 64-pixel coding tree blocks large enough
// to hold several units before one of them fails.
const (
	hevcFragileParams = "bframes=0:ref=1:scenecut=0:crf=8:aq-mode=3:aq-strength=3:ctu=64:qg-size=8"
	damageSteps       = 128
)

// damageSlices returns a packet edit that scrambles, in packet number
// frame, the slices which picks, from from/damageSteps of the way through
// each to its end.
func damageSlices(t *testing.T, frame, from int, which func(k int, first bool) bool) func(int, []byte) []byte {
	return func(i int, data []byte) []byte {
		if i != frame {
			return nil
		}
		nals, slice, first := hevcNALs(t, append([]byte(nil), data...))
		var out []byte
		for k, nal := range nals {
			if slice[k] && which(k, first[k]) {
				h := uint32(12345)
				for b := 4 + (len(nal)-4)*from/damageSteps; b < len(nal); b++ {
					h = h*1664525 + 1013904223
					nal[b] ^= byte(h>>24) | 1
				}
			}
			out = append(out, nal...)
		}
		return out
	}
}

// TestMotionVectorsHEVCFailedRow: with row threads, a slice in which a row
// fails exports nothing, and the same records come out of every decode.
//
// When a row fails the decoder stops the slice's other rows at their next
// block, so how much of each was decoded by then depends on timing. The
// picture is two slices of two rows of blocks, and only the second is
// damaged: the first is always whole, and the second is either absent or
// short of blocks in its last row alone, where the decoder takes an early
// end of the slice for its real one.
func TestMotionVectorsHEVCFailedRow(t *testing.T) {
	requireHEVCMotionRef(t)
	const ctb, runs = 64, 4
	c := clip{
		codec: "libx265", w: 320, h: 256, frames: 3,
		opts:  x265(hevcFragileParams+":wpp=1:slices=2", nil),
		paint: twoReferences,
	}
	path := c.write(t)
	opts := DecoderOptions{ThreadCount: 4, ThreadType: "slice", MotionVectors: true}
	second := func(k int, first bool) bool { return !first }

	// Where the second slice starts: decode with it removed.
	ds := decodeClip(t, path, opts, func(i int, data []byte) []byte {
		if i != c.frames-1 {
			return nil
		}
		nals, slice, first := hevcNALs(t, data)
		var out []byte
		for k, nal := range nals {
			if !slice[k] || first[k] {
				out = append(out, nal...)
			}
		}
		return out
	})
	if len(ds) != c.frames {
		t.Fatalf("decoded %d frames without the second slice, want %d", len(ds), c.frames)
	}
	_, pixels := tiling(t, "first slice", ds[c.frames-1].mv)
	edge := pixels / c.w
	if pixels%c.w != 0 || edge%ctb != 0 || edge == 0 || c.h-edge < 2*ctb {
		t.Fatalf("the first slice covers %d pixels; want whole rows of blocks and two or more rows after them", pixels)
	}

	absent, short := 0, 0
	for from := 1; from < damageSteps; from++ {
		damage := damageSlices(t, c.frames-1, from, second)
		var d decoded
		for r := 0; r < runs; r++ {
			ds := decodeClip(t, path, opts, damage)
			if len(ds) != c.frames {
				t.Fatalf("damage from %d/%d: decoded %d frames, want %d", from, damageSteps, len(ds), c.frames)
			}
			got := ds[c.frames-1]
			if got.err != nil {
				t.Fatalf("damage from %d/%d: %v", from, damageSteps, got.err)
			}
			if r > 0 && !reflect.DeepEqual(got.mv, d.mv) {
				t.Fatalf("damage from %d/%d: decode %d returned %d records and the first %d",
					from, damageSteps, r+1, len(got.mv.Vectors), len(d.mv.Vectors))
			}
			d = got
		}
		covered, pixels := tiling(t, "damaged frame", d.mv)
		row := func(y int) (n int) {
			for i := y * c.w; i < (y+ctb)*c.w; i++ {
				if covered[i] {
					n++
				}
			}
			return
		}
		for y := 0; y < edge; y += ctb {
			if row(y) != ctb*c.w {
				t.Fatalf("damage from %d/%d: the row of blocks at %d, in the undamaged slice, has %d pixels covered", from, damageSteps, y, row(y))
			}
		}
		switch rest := pixels - edge*c.w; {
		case rest == (c.h-edge)*c.w:
			// The decoder did not notice.
		case rest == 0:
			absent++
		default:
			short++
			for y := edge; y < c.h-ctb; y += ctb {
				if row(y) != ctb*c.w {
					t.Fatalf("damage from %d/%d: the row of blocks at %d has %d of %d pixels covered, and the slice was not dropped",
						from, damageSteps, y, row(y), ctb*c.w)
				}
			}
			if row(c.h-ctb)%(ctb*ctb) != 0 {
				t.Fatalf("damage from %d/%d: the last row has %d pixels covered, which is not whole blocks", from, damageSteps, row(c.h-ctb))
			}
		}
	}
	if absent == 0 {
		t.Skip("no damage made a row fail with this encoder's stream")
	}
	t.Logf("the damaged slice was dropped in %d pictures and ended early in its last row in %d", absent, short)
}

// TestMotionVectorsHEVCCodedSizeAndCrop: the coded picture is a multiple of
// the smallest coding block, not of 16, and the crop says what the decoder
// returns of it.
func TestMotionVectorsHEVCCodedSizeAndCrop(t *testing.T) {
	requireHEVCMotionRef(t)
	path := clip{
		codec: "libx265", w: 164, h: 90, frames: 2,
		opts:  x265("bframes=0:scenecut=0:min-cu-size=8", nil),
		paint: pan(4),
	}.write(t)
	ds := decodeClip(t, path, DecoderOptions{MotionVectors: true}, nil)
	if len(ds) != 2 || ds[1].err != nil || len(ds[1].mv.Vectors) == 0 {
		t.Fatalf("want a second frame with records, got %d frames", len(ds))
	}
	d := ds[1]
	if d.width != 164 || d.height != 90 {
		t.Errorf("frame is %dx%d, want 164x90", d.width, d.height)
	}
	if _, pixels := tiling(t, "frame", d.mv); pixels != d.mv.CodedWidth*d.mv.CodedHeight {
		t.Errorf("the records cover %d pixels of the %dx%d coded picture", pixels, d.mv.CodedWidth, d.mv.CodedHeight)
	}
	want := motion.Motion{CodedWidth: 168, CodedHeight: 96, CropRight: 4, CropBottom: 6}
	d.mv.Vectors = nil
	if !reflect.DeepEqual(d.mv, want) {
		t.Errorf("geometry = %+v, want %+v", d.mv, want)
	}
}

// TestMotionVectorsHEVCFields: HEVC codes an interlaced source as one
// picture a field. A vector that points into a field says which field, so
// a caller does not read field lines as frame lines, and the camera fit
// leaves it out.
func TestMotionVectorsHEVCFields(t *testing.T) {
	requireHEVCMotionRef(t)
	c := clip{
		codec: "libx265", w: 320, h: 96, frames: 8,
		opts:  x265("bframes=0:ref=2:scenecut=0:interlace=tff", nil),
		paint: pan(2),
	}
	path := c.write(t)
	// With frame threads a reference is a copy another thread made of the
	// picture, and the copy has to carry its field.
	for name, opts := range map[string]DecoderOptions{
		"1 thread":        {ThreadCount: 1, MotionVectors: true},
		"4 frame threads": {ThreadCount: 4, ThreadType: "frame", MotionVectors: true},
	} {
		t.Run(name, func(t *testing.T) { hevcFields(t, c, decodeClip(t, path, opts, nil)) })
	}
}

func hevcFields(t *testing.T, c clip, ds []decoded) {
	if len(ds) != c.frames {
		t.Fatalf("decoded %d fields, want %d", len(ds), c.frames)
	}
	index := map[int64]int{}
	for i, d := range ds {
		index[d.pts] = i
	}
	fields := map[motion.Field]int{}
	for n, d := range ds {
		for _, v := range d.mv.Vectors {
			if v.Kind == motion.BlockIntra {
				continue
			}
			r, ok := index[v.RefPTS]
			if !ok {
				t.Fatalf("field %d: RefPTS %d is not a field of this clip", n, v.RefPTS)
			}
			// The first field is a top field, and they alternate.
			want := motion.FieldTop
			if r%2 == 1 {
				want = motion.FieldBottom
			}
			if v.RefField != want {
				t.Fatalf("field %d: a vector into field %d has RefField %d, want %d", n, r, v.RefField, want)
			}
			fields[v.RefField]++
		}
	}
	if fields[motion.FieldTop] == 0 || fields[motion.FieldBottom] == 0 {
		t.Fatalf("%d vectors into top fields and %d into bottom fields; want both", fields[motion.FieldTop], fields[motion.FieldBottom])
	}
	for n, e := range motion.Camera(cameraFrames(ds), motion.DefaultOptions()) {
		if len(ds[n].mv.Vectors) != 0 && (e.OK || e.Reason != motion.ReasonNoFrameVectors) {
			t.Errorf("field %d: camera estimate %+v, want reason %q", n, e, motion.ReasonNoFrameVectors)
		}
	}
}

// TestMotionVectorsHEVCOff: a decode that does not ask for vectors gets
// none.
func TestMotionVectorsHEVCOff(t *testing.T) {
	path := clip{
		codec: "libx265", w: 160, h: 96, frames: 4,
		opts:  x265("", map[string]string{"preset": "ultrafast"}),
		paint: pan(2),
	}.write(t)
	ds := decodeClip(t, path, DecoderOptions{}, nil)
	if len(ds) != 4 {
		t.Fatalf("decoded %d frames, want 4", len(ds))
	}
	for i, d := range ds {
		if d.err != nil || !reflect.DeepEqual(d.mv, motion.Motion{}) {
			t.Errorf("frame %d: got %d records, err %v; want a zero Motion", i, len(d.mv.Vectors), d.err)
		}
	}
}

// TestMotionVectorsHEVCWithoutTheExport runs on a libavcodec that has no
// HEVC export, a stock one included: an HEVC frame has no records, and that
// is not an error.
func TestMotionVectorsHEVCWithoutTheExport(t *testing.T) {
	if rev := MotionRefRevision(); rev >= hevcRevision {
		t.Skipf("libavcodec has revision %d of the export, which covers HEVC", rev)
	}
	path := clip{
		codec: "libx265", w: 160, h: 96, frames: 4,
		opts:  x265("", map[string]string{"preset": "ultrafast"}),
		paint: pan(2),
	}.write(t)
	ds := decodeClip(t, path, DecoderOptions{MotionVectors: true}, nil)
	if len(ds) != 4 {
		t.Fatalf("decoded %d frames, want 4", len(ds))
	}
	for i, d := range ds {
		if d.err != nil || !reflect.DeepEqual(d.mv, motion.Motion{}) {
			t.Errorf("frame %d: got %d records, err %v; want a zero Motion", i, len(d.mv.Vectors), d.err)
		}
	}
}
