// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/MediaMolder/MediaMolder/motion"
)

func x264(params string, opts map[string]string) map[string]string {
	m := map[string]string{"preset": "medium", "qp": "20", "x264-params": params}
	for k, v := range opts {
		m[k] = v
	}
	return m
}

// bPyramidClip is H.264 with two B-frames between anchors, one of them a
// reference, and three reference frames: a P-frame's reference is three
// output frames back, and a B-frame points both ways.
func bPyramidClip() clip {
	return clip{
		codec: "libx264", w: 320, h: 240, frames: 24,
		opts:  x264("b-pyramid=normal:scenecut=0", map[string]string{"bf": "2", "refs": "3", "b_strategy": "0"}),
		paint: pan(3),
	}
}

func hasOffset(f motion.Frame, off int) bool {
	for _, v := range f.Vectors {
		if v.RefKnown && v.RefOffset == off {
			return true
		}
	}
	return false
}

// TestMotionVectorsNameTheReference is the reason the export exists: the
// label on a vector is a frame the caller held, not a sign.
func TestMotionVectorsNameTheReference(t *testing.T) {
	requireMotionRef(t)
	path := bPyramidClip().write(t)
	for _, threads := range []int{1, ThreadsAuto} {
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
			for _, v := range d.mv.Vectors {
				if v.RefKnown || v.RefOffset != 0 {
					t.Fatalf("frame %d: MotionVectors set an offset: %+v", i, v)
				}
				if v.Kind != motion.BlockIntra && !pts[v.RefPTS] {
					t.Fatalf("frame %d: RefPTS %d is not a frame of this clip: %+v", i, v.RefPTS, v)
				}
			}
		}
		fs := cameraFrames(ds)
		motion.Camera(fs, motion.DefaultOptions())
		var back3, back1, forward bool
		for i, f := range fs {
			switch ds[i].pictType {
			case pictTypeP:
				back3 = back3 || hasOffset(f, -3)
			case pictTypeB:
				back1 = back1 || hasOffset(f, -1)
				forward = forward || hasOffset(f, 1) || hasOffset(f, 2)
			}
		}
		if !back3 {
			t.Errorf("threads %d: no P-frame vector with RefOffset -3", threads)
		}
		if !back1 {
			t.Errorf("threads %d: no B-frame vector with RefOffset -1", threads)
		}
		if !forward {
			t.Errorf("threads %d: no B-frame vector with a positive RefOffset", threads)
		}
	}
}

// twoReferences is a picture whose left half repeats every second frame and
// whose right half pans, so a P-frame predicts the halves from different
// frames.
func twoReferences(n int, luma []byte, stride, w, h int) {
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < w/2 {
				luma[y*stride+x] = texture(x, y, 20+n%2)
			} else {
				luma[y*stride+x] = texture(x-3*n+4096, y, 0)
			}
		}
	}
}

// TestMotionVectorsOffsetIsNotASign: stock AVMotionVector.source is -1 for
// every past reference. Two past references must come back as two offsets.
func TestMotionVectorsOffsetIsNotASign(t *testing.T) {
	requireMotionRef(t)
	path := clip{
		codec: "libx264", w: 160, h: 96, frames: 8,
		opts:  x264("scenecut=0", map[string]string{"bf": "0", "refs": "4"}),
		paint: twoReferences,
	}.write(t)
	ds := decodeClip(t, path, DecoderOptions{MotionVectors: true}, nil)
	fs := cameraFrames(ds)
	motion.Camera(fs, motion.DefaultOptions())
	for i, f := range fs {
		offsets := map[int]bool{}
		for _, v := range f.Vectors {
			if v.RefKnown && v.RefOffset < 0 {
				offsets[v.RefOffset] = true
			}
		}
		if ds[i].pictType == pictTypeP && len(offsets) >= 2 {
			return
		}
	}
	t.Fatal("no P-frame with two distinct negative RefOffset values")
}

// TestMotionVectorsAbsent runs on a stock libavcodec too: these frames
// carry no motion-vector side data whether or not the patch is applied.
func TestMotionVectorsAbsent(t *testing.T) {
	var nilFrame *Frame
	if _, err := nilFrame.MotionVectors(); err == nil {
		t.Error("nil frame: want an error")
	}
	path := clip{codec: "mpeg4", w: 64, h: 64, frames: 3, paint: pan(2)}.write(t)

	on := decodeClip(t, path, DecoderOptions{MotionVectors: true}, nil)
	if len(on) != 3 {
		t.Fatalf("decoded %d frames, want 3", len(on))
	}
	if on[0].pictType != pictTypeI || on[0].err != nil || !reflect.DeepEqual(on[0].mv, motion.Motion{}) {
		t.Errorf("I-frame: got %d records, err %v; want a zero Motion", len(on[0].mv.Vectors), on[0].err)
	}

	off := decodeClip(t, path, DecoderOptions{}, nil)
	for i, d := range off {
		if d.err != nil || !reflect.DeepEqual(d.mv, motion.Motion{}) {
			t.Errorf("flag off, frame %d: got %d records, err %v; want a zero Motion", i, len(d.mv.Vectors), d.err)
		}
	}
}

// TestMotionVectorsStockPayload: AVMotionVector bytes are refused, not
// misread. A stock future-reference vector begins with the integer 1, which
// a reader keyed on a version word would accept.
func TestMotionVectorsStockPayload(t *testing.T) {
	f := NewTestFrame(t, 64, 64, 0)
	defer f.Close()
	if err := f.AddSideData(FrameSideDataMotionVectors, stockVector()); err != nil {
		t.Fatal(err)
	}
	mv, err := f.MotionVectors()
	if !errors.Is(err, ErrMotionRefUnavailable) || len(mv.Vectors) != 0 {
		t.Fatalf("stock bytes: got %d records, err %v; want ErrMotionRefUnavailable", len(mv.Vectors), err)
	}
}

func TestParseMotionPayload(t *testing.T) {
	want := motion.Motion{
		CodedWidth: 1920, CodedHeight: 1088, CropLeft: 2, CropRight: 4, CropTop: 6, CropBottom: 8,
		Vectors: []motion.MotionVector{
			{X: 16, Y: 32, W: 16, H: 8, DX: -37, DY: 12, Scale: 4, RefPTS: -90000, RefField: motion.FieldBottom, Kind: motion.BlockDirect},
			{X: 0, Y: 0, W: 8, H: 8, DX: 1 << 20, DY: -(1 << 20), Scale: 2, RefPTS: 1 << 40, Kind: motion.BlockSkipped},
			{X: 1904, Y: 1072, W: 16, H: 16, Scale: 1, RefPTS: motion.NoPTSValue, RefField: motion.FieldTop, Kind: motion.BlockIntra},
		},
	}
	good := payload(want)
	got, err := parseMotionPayload(good)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: err %v\n got %+v\nwant %+v", err, got, want)
	}
	// A reference at pts 0 is a timestamp, not a missing one.
	zero := payload(motion.Motion{CodedWidth: 16, CodedHeight: 16, Vectors: []motion.MotionVector{{W: 16, H: 16, Scale: 4}}})
	if got, err := parseMotionPayload(zero); err != nil || got.Vectors[0].RefPTS != 0 {
		t.Errorf("pts 0: got %+v, err %v", got.Vectors, err)
	}

	mutate := func(f func(b []byte) []byte) []byte { return f(append([]byte(nil), good...)) }
	for name, b := range map[string][]byte{
		"empty":       nil,
		"short":       good[:motionHeaderSize-1],
		"header only": good[:motionHeaderSize],
		"truncated":   good[:len(good)-1],
		"extra":       append(append([]byte(nil), good...), 0),
		"magic":       mutate(func(b []byte) []byte { b[0] ^= 1; return b }),
		"version":     mutate(func(b []byte) []byte { b[4] = 2; return b }),
		"count":       mutate(func(b []byte) []byte { b[8]++; return b }),
		"huge count":  mutate(func(b []byte) []byte { b[8], b[9], b[10], b[11] = 0xFF, 0xFF, 0xFF, 0xFF; return b }),
		"kind":        mutate(func(b []byte) []byte { b[motionHeaderSize+6] = 4; return b }),
		"field":       mutate(func(b []byte) []byte { b[motionHeaderSize+7] = 3; return b }),
		"stock":       stockVector(),
	} {
		if got, err := parseMotionPayload(b); !errors.Is(err, ErrMotionRefUnavailable) || len(got.Vectors) != 0 {
			t.Errorf("%s: got %d records, err %v; want ErrMotionRefUnavailable", name, len(got.Vectors), err)
		}
	}
}

// TestMotionVectorsCodedSizeAndCrop: block coordinates are in the coded
// picture, which is taller than the frame the decoder returns.
func TestMotionVectorsCodedSizeAndCrop(t *testing.T) {
	requireMotionRef(t)
	for _, c := range []clip{
		{codec: "libx264", opts: x264("scenecut=0", map[string]string{"preset": "ultrafast", "bf": "0"})},
		{codec: "mpeg2video", opts: map[string]string{"qscale": "4"}},
	} {
		c.w, c.h, c.frames, c.paint = 1920, 1080, 2, pan(4)
		t.Run(c.codec, func(t *testing.T) {
			ds := decodeClip(t, c.write(t), DecoderOptions{MotionVectors: true}, nil)
			if len(ds) != 2 || ds[1].err != nil || len(ds[1].mv.Vectors) == 0 {
				t.Fatalf("want a second frame with records, got %d frames", len(ds))
			}
			d := ds[1]
			if d.height != 1080 || d.width != 1920 {
				t.Errorf("frame is %dx%d, want 1920x1080", d.width, d.height)
			}
			want := motion.Motion{CodedWidth: 1920, CodedHeight: 1088, CropBottom: 8}
			d.mv.Vectors = nil
			if !reflect.DeepEqual(d.mv, want) {
				t.Errorf("geometry = %+v, want %+v", d.mv, want)
			}
		})
	}
}

// TestMotionVectorsHardwareFrame: a frame decoded on a device has no
// records and is not an error. Skips where no device opens, as in CI.
func TestMotionVectorsHardwareFrame(t *testing.T) {
	dev, _ := RequireAnyHWDevice(t)
	in, err := OpenInput("testdata/tiny.mp4", nil)
	if err != nil {
		t.Skip("testdata/tiny.mp4 not available:", err)
	}
	defer in.Close()
	dec, err := OpenHWDecoder(in, 0, dev, HWDecoderOptions{MotionVectors: true})
	if err != nil {
		t.Skipf("OpenHWDecoder: %v", err)
	}
	defer dec.Close()
	pkt, _ := AllocPacket()
	defer pkt.Close()
	fr, _ := AllocFrame()
	defer fr.Close()
	checked := 0
	for in.ReadPacket(pkt) == nil {
		if pkt.StreamIndex() == 0 {
			_ = dec.SendPacket(pkt)
		}
		pkt.Unref()
		for dec.ReceiveFrame(fr) == nil {
			if !IsHWFrame(fr) {
				// The open never took the device, or get_format sent this
				// picture to software. Neither is the case under test.
				t.Skip("the decoder returned a software frame")
			}
			if mv, err := fr.MotionVectors(); err != nil || !reflect.DeepEqual(mv, motion.Motion{}) {
				t.Fatalf("hardware frame: got %d records, err %v; want a zero Motion", len(mv.Vectors), err)
			}
			checked++
			fr.Unref()
		}
	}
	if checked == 0 {
		t.Skip("the hardware decoder returned no frame")
	}
}

// intraPatch pans, and from frame 1 on replaces a 48x48 square with content
// no earlier frame holds.
func intraPatch(n int, luma []byte, stride, w, h int) {
	pan(2)(n, luma, stride, w, h)
	if n == 0 {
		return
	}
	for y := 32; y < 80; y++ {
		for x := 48; x < 96; x++ {
			luma[y*stride+x] = texture(x, y, 900+n)
		}
	}
}

// TestMotionVectorsIntraBlock: a hole in a predicted frame is reported as a
// block the encoder did not predict, not left for the caller to infer.
func TestMotionVectorsIntraBlock(t *testing.T) {
	requireMotionRef(t)
	for _, c := range []clip{
		{codec: "libx264", opts: x264("scenecut=0", map[string]string{"bf": "0"})},
		{codec: "mpeg4", opts: map[string]string{"qscale": "3"}},
	} {
		c.w, c.h, c.frames, c.paint = 160, 96, 4, intraPatch
		t.Run(c.codec, func(t *testing.T) {
			ds := decodeClip(t, c.write(t), DecoderOptions{MotionVectors: true}, nil)
			if len(ds) != 4 {
				t.Fatalf("decoded %d frames, want 4", len(ds))
			}
			if len(ds[0].mv.Vectors) != 0 {
				t.Errorf("the I-frame returned %d records; an intra picture has no grid", len(ds[0].mv.Vectors))
			}
			found := false
			for i, d := range ds[1:] {
				for mb, vs := range macroblocks(d.mv) {
					intra := 0
					for _, v := range vs {
						if v.Kind == motion.BlockIntra {
							intra++
							want := motion.MotionVector{
								X: mb[0] * 16, Y: mb[1] * 16, W: 16, H: 16, Scale: 1,
								RefPTS: motion.NoPTSValue, Kind: motion.BlockIntra,
							}
							if v != want {
								t.Fatalf("frame %d: intra record %+v, want %+v", i+1, v, want)
							}
						}
					}
					if intra > 0 && len(vs) != 1 {
						t.Fatalf("frame %d: macroblock %v has an intra record and %d others", i+1, mb, len(vs)-1)
					}
					found = found || intra > 0
				}
			}
			if !found {
				t.Fatal("no intra block in any predicted frame")
			}
		})
	}
}

// TestMotionVectorsSameAtEveryThreadCount: the walk runs when the caller
// receives the frame, so a frame thread that outputs a picture another
// thread is still decoding cannot change the records.
func TestMotionVectorsSameAtEveryThreadCount(t *testing.T) {
	requireMotionRef(t)
	on := func(threads int) DecoderOptions {
		return DecoderOptions{ThreadCount: threads, ThreadType: "frame", MotionVectors: true}
	}

	t.Run("reference B-frames", func(t *testing.T) {
		path := bPyramidClip().write(t)
		one := decodeClip(t, path, on(1), nil)
		sameRecords(t, "1 thread against auto", one, decodeClip(t, path, on(ThreadsAuto), nil))
		for i, d := range one {
			if !d.cloneSame {
				t.Errorf("frame %d: a Clone returned different records", i)
			}
		}
	})

	// One frame of reorder delay and an I-frame every third anchor. In
	// decode order an I-frame follows a P-frame and its two B-frames, and
	// the I-frame's thread outputs that P-frame without waiting on it.
	t.Run("output by a thread that does not wait", func(t *testing.T) {
		c := clip{
			codec: "libx264", w: 320, h: 240, frames: 80, gop: 9,
			opts: x264("b-pyramid=none:scenecut=0:keyint=9:min-keyint=9:open-gop=1",
				map[string]string{"bf": "2", "refs": "2", "b_strategy": "0"}),
			paint: pan(3),
		}
		path := c.write(t)
		one := decodeClip(t, path, on(1), nil)
		if len(one) != c.frames {
			t.Fatalf("decoded %d frames, want %d", len(one), c.frames)
		}
		keys := 0
		for _, d := range one {
			if d.pictType == pictTypeI {
				keys++
			}
		}
		if keys < 8 {
			t.Fatalf("clip has %d I-frames, want at least 8", keys)
		}
		for run := 0; run < 4; run++ {
			sameRecords(t, "1 thread against 4", one, decodeClip(t, path, on(4), nil))
		}
	})

	// The last frame of an MPEG-4 decode is a P-frame the drain returns
	// from next_pic, a path that never reached the stock exporter.
	t.Run("mpeg4", func(t *testing.T) {
		c := clip{
			codec: "mpeg4", w: 320, h: 240, frames: 25,
			opts:  map[string]string{"bf": "2", "b_strategy": "0", "qscale": "3"},
			paint: pan(3),
		}
		path := c.write(t)
		one := decodeClip(t, path, on(1), nil)
		if len(one) != c.frames {
			t.Fatalf("decoded %d frames, want %d", len(one), c.frames)
		}
		last := one[len(one)-1]
		if last.pictType != pictTypeP || last.err != nil || len(last.mv.Vectors) == 0 {
			t.Errorf("last frame: type %d, %d records, err %v; want a P-frame with records",
				last.pictType, len(last.mv.Vectors), last.err)
		}
		// A B-VOP's vectors are real, not the zeroes of an unwritten table.
		moving := 0
		for _, d := range one {
			if d.pictType != pictTypeB {
				continue
			}
			for _, v := range d.mv.Vectors {
				if v.DX != 0 {
					moving++
				}
			}
		}
		if moving == 0 {
			t.Error("no B-frame vector with a horizontal component in a panning clip")
		}
		sameRecords(t, "1 thread against 4", one, decodeClip(t, path, on(4), nil))
	})
}

// bands paints each B-frame from its two anchors in alternating 8-pixel
// bands, so every macroblock is best coded as two partitions that each use
// one reference list.
func bands(vertical bool) painter {
	return func(n int, luma []byte, stride, w, h int) {
		prev := n - n%3
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				seed := n
				if n%3 != 0 {
					k := y
					if vertical {
						k = x
					}
					seed = prev + 3*(k>>3&1)
				}
				luma[y*stride+x] = texture(x, y, seed+50)
			}
		}
	}
}

// quarters keeps the top-left 8x8 of every macroblock the same in every
// frame, and paints the other three from the previous or the next anchor.
func quarters(n int, luma []byte, stride, w, h int) {
	prev := n - n%3
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			q := x>>3&1 | (y>>3&1)<<1
			seed := n + 50
			switch {
			case q == 0:
				seed = 7
			case n%3 != 0 && q == 2:
				seed = prev + 3 + 50
			case n%3 != 0:
				seed = prev + 50
			}
			luma[y*stride+x] = texture(x, y, seed)
		}
	}
}

// fourVectors moves alternate 8x8 blocks in opposite directions.
func fourVectors(n int, luma []byte, stride, w, h int) {
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			d := 2 * n
			if (x>>3^y>>3)&1 == 1 {
				d = -d
			}
			luma[y*stride+x] = texture(x-d+4096, y, x>>3&1|(y>>3&1)<<1)
		}
	}
}

func bFrameClip(paint painter) clip {
	return clip{
		codec: "libx264", w: 160, h: 96, frames: 10,
		opts: x264("b-pyramid=none:scenecut=0:partitions=all:weightb=0:direct=spatial",
			map[string]string{"preset": "slower", "bf": "2", "refs": "1", "b_strategy": "0"}),
		paint: paint,
	}
}

// TestMotionVectorsUnusedPartitions: the stock walk tests list use once per
// macroblock, so a B macroblock whose partitions use different lists also
// exports each partition's unused list, as a zero vector with a reference
// index of -1. Here a partition has a record only for the list it uses.
func TestMotionVectorsUnusedPartitions(t *testing.T) {
	requireMotionRef(t)

	// past and future count a partition's records by the side of the
	// frame their reference is on.
	sides := func(d decoded, vs []motion.MotionVector, x, y int) (past, future int) {
		for _, v := range vs {
			if v.X == x && v.Y == y {
				if v.RefPTS < d.pts {
					past++
				} else {
					future++
				}
			}
		}
		return
	}

	for _, tc := range []struct {
		name   string
		paint  painter
		w, h   int
		second [2]int // offset of the second partition in the macroblock
	}{
		{"16x8", bands(false), 16, 8, [2]int{0, 8}},
		{"8x16", bands(true), 8, 16, [2]int{8, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ds := decodeClip(t, bFrameClip(tc.paint).write(t), DecoderOptions{MotionVectors: true}, nil)
			split := 0
			for i, d := range ds {
				if d.pictType != pictTypeB {
					continue
				}
				for mb, vs := range macroblocks(d.mv) {
					if vs[0].W != tc.w || vs[0].H != tc.h {
						continue
					}
					x, y := mb[0]*16, mb[1]*16
					p0, f0 := sides(d, vs, x, y)
					p1, f1 := sides(d, vs, x+tc.second[0], y+tc.second[1])
					if p0+f0 == 1 && p1+f1 == 1 && p0 != p1 {
						split++
						if len(vs) != 2 {
							t.Fatalf("frame %d macroblock %v: %d records, want one per partition", i, mb, len(vs))
						}
					}
				}
			}
			if split == 0 {
				t.Fatalf("no %s macroblock whose partitions use different lists", tc.name)
			}
		})
	}

	t.Run("8x8 and a direct quarter", func(t *testing.T) {
		ds := decodeClip(t, bFrameClip(quarters).write(t), DecoderOptions{MotionVectors: true}, nil)
		var mixedLists, mixedKinds bool
		for _, d := range ds {
			if d.pictType != pictTypeB {
				continue
			}
			for mb, vs := range macroblocks(d.mv) {
				if vs[0].W != 8 || vs[0].H != 8 {
					continue
				}
				var onlyPast, onlyFuture, direct, coded bool
				for q := 0; q < 4; q++ {
					p, f := sides(d, vs, mb[0]*16+8*(q&1), mb[1]*16+8*(q>>1))
					onlyPast = onlyPast || (p == 1 && f == 0)
					onlyFuture = onlyFuture || (p == 0 && f == 1)
				}
				for _, v := range vs {
					direct = direct || v.Kind == motion.BlockDirect
					coded = coded || v.Kind == motion.BlockCoded
				}
				mixedLists = mixedLists || (onlyPast && onlyFuture && len(vs) < 8)
				mixedKinds = mixedKinds || (direct && coded)
			}
		}
		if !mixedLists {
			t.Error("no 8x8 macroblock whose quarters use different lists")
		}
		// A direct quarter of a B_8x8 macroblock has MB_TYPE_DIRECT2 on its
		// sub-macroblock type only; the macroblock type would say coded.
		if !mixedKinds {
			t.Error("no 8x8 macroblock with a direct quarter beside a coded one")
		}
	})

	// MPEG-4 puts the direct flag on the macroblock type: every quarter of
	// a direct 8x8 is direct, in both directions.
	t.Run("mpeg4 direct 8x8", func(t *testing.T) {
		c := clip{
			codec: "mpeg4", w: 160, h: 96, frames: 10,
			opts:  map[string]string{"bf": "2", "flags": "+mv4", "qscale": "3", "b_strategy": "0"},
			paint: fourVectors,
		}
		ds := decodeClip(t, c.write(t), DecoderOptions{MotionVectors: true}, nil)
		found := false
		for i, d := range ds {
			if d.pictType != pictTypeB {
				continue
			}
			for mb, vs := range macroblocks(d.mv) {
				if vs[0].W != 8 || vs[0].Kind != motion.BlockDirect {
					continue
				}
				found = true
				for _, v := range vs {
					if v.Kind != motion.BlockDirect {
						t.Fatalf("frame %d macroblock %v: a %v quarter in a direct macroblock", i, mb, v.Kind)
					}
				}
				if len(vs) != 8 {
					t.Fatalf("frame %d macroblock %v: %d records, want 4 quarters in 2 directions", i, mb, len(vs))
				}
			}
		}
		if !found {
			t.Fatal("no direct 8x8 macroblock in any B-frame")
		}
	})
}

func TestPushFrameWithNoFrameEndsTheStream(t *testing.T) {
	fg, err := NewVideoFilterGraph(VideoFilterGraphConfig{
		Width: 64, Height: 64, TBNum: 1, TBDen: 25, SARNum: 1, SARDen: 1, FilterSpec: "null",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer fg.Close()
	if err := fg.PushFrame(&Frame{}); err != nil {
		t.Fatalf("PushFrame: %v", err)
	}
	out, err := AllocFrame()
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := fg.PullFrame(out); !IsEOF(err) {
		t.Fatalf("PullFrame: %v, want the end of the stream", err)
	}
}

// TestPushFrameKeepsMotionPayload runs on a stock libavcodec too: the
// payload is attached by the test. A filter reads the motion-vector slot as
// AVMotionVector, so the payload must not reach it, and must not be lost to
// the caller either.
func TestPushFrameKeepsMotionPayload(t *testing.T) {
	want := motion.Motion{
		CodedWidth: 64, CodedHeight: 64,
		Vectors: []motion.MotionVector{{X: 16, Y: 16, W: 16, H: 16, DX: 8, Scale: 4, RefPTS: 40}},
	}
	for _, tc := range []struct {
		name     string
		sideData []byte
		reaches  bool // the filter graph still sees the side data
	}{
		{"payload", payload(want), false},
		{"stock vectors", stockVector(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fg, err := NewVideoFilterGraph(VideoFilterGraphConfig{
				Width: 64, Height: 64, TBNum: 1, TBDen: 25, SARNum: 1, SARDen: 1, FilterSpec: "null",
			})
			if err != nil {
				t.Fatal(err)
			}
			defer fg.Close()
			in := NewTestFrame(t, 64, 64, 0)
			defer in.Close()
			if err := in.AddSideData(FrameSideDataMotionVectors, tc.sideData); err != nil {
				t.Fatal(err)
			}
			if err := fg.PushFrame(in); err != nil {
				t.Fatalf("PushFrame: %v", err)
			}
			if got := in.SideData(FrameSideDataMotionVectors); len(got) != 1 || !reflect.DeepEqual(got[0], tc.sideData) {
				t.Fatal("the push changed the caller's frame")
			}
			if !tc.reaches {
				if got, err := in.MotionVectors(); err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("after the push: got %+v, err %v", got, err)
				}
			}
			out, err := AllocFrame()
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			if err := fg.PullFrame(out); err != nil {
				t.Fatalf("PullFrame: %v", err)
			}
			if got := len(out.SideData(FrameSideDataMotionVectors)) == 1; got != tc.reaches {
				t.Errorf("side data reached the filter: %v, want %v", got, tc.reaches)
			}
		})
	}
}

// h264Slices splits a length-prefixed H.264 access unit into its NAL units
// and returns, for each, the first macroblock of the slice it holds, or -1.
func h264Slices(t *testing.T, au []byte) (nals [][]byte, firstMB []int) {
	t.Helper()
	for len(au) >= 4 {
		n := int(au[0])<<24 | int(au[1])<<16 | int(au[2])<<8 | int(au[3])
		if n <= 0 || 4+n > len(au) {
			t.Fatalf("bad NAL length %d in a %d-byte access unit", n, len(au))
		}
		nal := au[:4+n]
		au = au[4+n:]
		first := -1
		if typ := nal[4] & 0x1F; typ == 1 || typ == 5 {
			// first_mb_in_slice is the first ue(v) of the slice header.
			bit := func(i int) int { return int(nal[5+i/8]>>(7-i%8)) & 1 }
			zeros := 0
			for bit(zeros) == 0 {
				zeros++
			}
			v := 0
			for i := 0; i <= zeros; i++ {
				v = v<<1 | bit(zeros+i)
			}
			first = v - 1
		}
		nals = append(nals, nal)
		firstMB = append(firstMB, first)
	}
	return
}

// TestMotionVectorsLostSlice: a lost slice exports nothing, and a table the
// pool hands out again does not carry the previous picture's rows into the
// gap.
//
// The stream is an IDR and three P-frames with one reference and no
// B-frames, so the third P-frame is handed the table the first one used.
// The first P-frame loses its second slice and the third its first: the
// rows the third P-frame lost are the rows the first one decoded.
//
// Two things keep those rows empty, and each decode exercises one. With one
// thread the decoder conceals the lost rows, and the export forgets every
// macroblock concealment replaced. With slice threads H.264 does not
// conceal, and only the reset of a reused table stands between the first
// P-frame's rows and the third's payload. Remove that reset from the patch
// and the slice-thread case fails.
func TestMotionVectorsLostSlice(t *testing.T) {
	requireMotionRef(t)
	for name, opts := range map[string]DecoderOptions{
		"concealed":     {ThreadCount: 1, MotionVectors: true},
		"not concealed": {ThreadCount: 2, ThreadType: "slice", MotionVectors: true},
	} {
		t.Run(name, func(t *testing.T) { lostSlice(t, opts) })
	}
}

// sliceShift is how far each frame of twoSliceClip has moved in all. Each
// frame moves by a different amount, so a row's vector says which picture
// wrote it.
var sliceShift = []int{0, 4, 8, 20}

const sliceClipMBWidth = 20

// twoSliceClip is an IDR and three P-frames, each in two slices, with one
// reference frame and no B-frames.
func twoSliceClip() clip {
	return clip{
		codec: "libx264", w: sliceClipMBWidth * 16, h: 240, frames: len(sliceShift),
		opts: x264("slices=2:scenecut=0", map[string]string{"bf": "0", "refs": "1"}),
		paint: func(n int, luma []byte, stride, w, h int) {
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					luma[y*stride+x] = texture(x-sliceShift[n]+4096, y, 0)
				}
			}
		},
	}
}

func lostSlice(t *testing.T, opts DecoderOptions) {
	const mbw = sliceClipMBWidth
	shift := sliceShift
	path := twoSliceClip().write(t)

	boundary := -1 // first macroblock row of the second slice
	drop := func(i int, data []byte) []byte {
		nals, first := h264Slices(t, data)
		var out []byte
		for k, nal := range nals {
			if first[k] > 0 {
				boundary = first[k] / mbw
			}
			lost := (i == 1 && first[k] > 0) || (i == 3 && first[k] == 0)
			if !lost {
				out = append(out, nal...)
			}
		}
		return out
	}
	ds := decodeClip(t, path, opts, drop)
	if len(ds) != len(shift) {
		t.Fatalf("decoded %d frames, want %d", len(ds), len(shift))
	}
	if boundary <= 0 {
		t.Fatal("the encoder did not write two slices")
	}
	edge := boundary * 16

	rows := func(d decoded) (above, below int) {
		for _, v := range d.mv.Vectors {
			if v.Y < edge {
				above++
			} else {
				below++
			}
		}
		return
	}
	for i := 1; i <= 3; i++ {
		if ds[i].err != nil {
			t.Fatalf("frame %d: %v", i, ds[i].err)
		}
	}
	if above, below := rows(ds[1]); above == 0 || below != 0 {
		t.Errorf("first P-frame, second slice lost: %d records above the cut, %d below; want some and none", above, below)
	}
	if above, below := rows(ds[2]); above == 0 || below == 0 {
		t.Errorf("second P-frame, intact: %d records above the cut, %d below; want both", above, below)
	}
	above, below := rows(ds[3])
	if above != 0 || below == 0 {
		t.Errorf("third P-frame, first slice lost: %d records above the cut, %d below; want none and some", above, below)
	}
	// What the third P-frame did decode carries its own motion.
	own := 0
	want := (shift[3] - shift[2]) * -4
	for _, v := range ds[3].mv.Vectors {
		if v.Kind != motion.BlockIntra && v.DX == want {
			own++
		}
	}
	if own*2 < below {
		t.Errorf("third P-frame: %d of %d records have DX %d", own, below, want)
	}
}

// TestMotionVectorsConcealedMacroblocks: when a slice breaks off part-way,
// error concealment also replaces the macroblocks decoded just before the
// break, and writes its own guess into their vectors. Those macroblocks
// were decoded, so only the clear at the end of concealment keeps the guess
// out of the payload.
//
// The same damaged stream is decoded with concealment (one thread) and
// without it (slice threads). Up to the break both decode the same
// macroblocks; the concealed decode must export fewer of them.
func TestMotionVectorsConcealedMacroblocks(t *testing.T) {
	requireMotionRef(t)
	path := twoSliceClip().write(t)
	boundary := -1
	cut := func(i int, data []byte) []byte {
		nals, first := h264Slices(t, data)
		var out []byte
		for k, nal := range nals {
			if first[k] > 0 {
				boundary = first[k] / sliceClipMBWidth
				if i == 1 {
					// Keep the first half of the slice and fix its length.
					nal = append([]byte(nil), nal[:4+(len(nal)-4)/2]...)
					n := len(nal) - 4
					nal[0], nal[1], nal[2], nal[3] = byte(n>>24), byte(n>>16), byte(n>>8), byte(n)
				}
			}
			out = append(out, nal...)
		}
		return out
	}
	below := func(opts DecoderOptions) int {
		ds := decodeClip(t, path, opts, cut)
		if len(ds) < 2 || ds[1].err != nil {
			t.Fatalf("decoded %d frames", len(ds))
		}
		n := 0
		for _, v := range ds[1].mv.Vectors {
			if v.Y >= boundary*16 {
				n++
			}
		}
		return n
	}
	concealed := below(DecoderOptions{ThreadCount: 1, MotionVectors: true})
	plain := below(DecoderOptions{ThreadCount: 2, ThreadType: "slice", MotionVectors: true})
	if plain == 0 {
		t.Fatal("the damaged slice decoded no macroblock; the cut is too early to test")
	}
	if concealed >= plain {
		t.Errorf("concealed decode exports %d records of the damaged slice, unconcealed %d; want fewer", concealed, plain)
	}
}

// TestMotionVectorsHEVCHasNone runs on a stock libavcodec too: the HEVC
// decoder has no export.
func TestMotionVectorsHEVCHasNone(t *testing.T) {
	path := clip{
		codec: "libx265", w: 160, h: 96, frames: 4,
		opts:  map[string]string{"preset": "ultrafast", "x265-params": "log-level=error"},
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

// combed is a pan in which the two fields of a frame are half a step
// apart, as an interlaced camera records it, so an encoder is better off
// predicting the fields separately.
func combed(step int) painter {
	return func(n int, luma []byte, stride, w, h int) {
		for y := 0; y < h; y++ {
			off := 2 * n * step
			if y&1 == 1 {
				off += step
			}
			for x := 0; x < w; x++ {
				luma[y*stride+x] = texture(x-off+4096, y/2, 0)
			}
		}
	}
}

// TestMotionVectorsInterlaced: a field-predicted block says which field of
// the reference it uses, and is never passed off as a frame vector: its
// vertical units are field lines, and the camera fit leaves it out.
func TestMotionVectorsInterlaced(t *testing.T) {
	requireMotionRef(t)
	for _, c := range []clip{
		{codec: "libx264", opts: x264("interlaced=1:scenecut=0", map[string]string{"bf": "2", "refs": "2", "flags": "+ildct+ilme"})},
		{codec: "mpeg2video", opts: map[string]string{"bf": "2", "qscale": "3", "flags": "+ildct+ilme"}},
	} {
		c.w, c.h, c.frames, c.paint = 320, 240, 13, combed(3)
		t.Run(c.codec, func(t *testing.T) {
			path := c.write(t)
			ds := decodeClip(t, path, DecoderOptions{ThreadCount: 1, MotionVectors: true}, nil)
			if len(ds) != c.frames {
				t.Fatalf("decoded %d frames, want %d", len(ds), c.frames)
			}
			pts := map[int64]bool{}
			for _, d := range ds {
				pts[d.pts] = true
			}
			fields := 0
			for i, d := range ds {
				if d.err != nil {
					t.Fatalf("frame %d: %v", i, d.err)
				}
				for _, v := range d.mv.Vectors {
					if v.Kind != motion.BlockIntra && !pts[v.RefPTS] {
						t.Fatalf("frame %d: RefPTS %d is not a frame of this clip: %+v", i, v.RefPTS, v)
					}
					if v.RefField != motion.FieldFrame {
						fields++
					}
				}
			}
			if fields == 0 {
				t.Fatal("no field-predicted record in an interlaced clip")
			}
			sameRecords(t, "1 thread against 4", ds,
				decodeClip(t, path, DecoderOptions{ThreadCount: 4, MotionVectors: true}, nil))

			fs := cameraFrames(ds)
			for i, e := range motion.Camera(fs, motion.DefaultOptions()) {
				frame := 0
				for _, v := range fs[i].Vectors {
					if v.RefField == motion.FieldFrame && v.Kind != motion.BlockIntra {
						frame++
					}
				}
				if frame == 0 && len(fs[i].Vectors) > 0 && e.Reason != motion.ReasonNoFrameVectors {
					t.Errorf("frame %d has no frame vector: reason %q, want %q", i, e.Reason, motion.ReasonNoFrameVectors)
				}
			}
		})
	}
}

// TestMotionVectorsSupported: the answer a service gets when it starts is
// the one a decode would give it later. CI requires it to be true in the
// jobs that build FFmpeg with the patch, and false in the one that does not.
func TestMotionVectorsSupported(t *testing.T) {
	rev, supported := MotionRefRevision(), MotionVectorsSupported()
	switch os.Getenv(requireMotionRefEnv) {
	case "1":
		if !supported {
			t.Fatalf("%s=1 but MotionVectorsSupported is false (revision %d, want %d): "+
				"libavcodec was built without the current %s",
				requireMotionRefEnv, rev, motionRefRevision, motionRefPatch)
		}
	case "0":
		if supported || rev != 0 {
			t.Fatalf("%s=0 but libavcodec reports revision %d of the motion-reference export",
				requireMotionRefEnv, rev)
		}
	}
	if supported != (rev >= motionRefRevision) {
		t.Errorf("MotionVectorsSupported %t with revision %d", supported, rev)
	}
	if decodes := probeMotionRef(t); supported != decodes {
		t.Errorf("MotionVectorsSupported is %t (revision %d), but a decode with the export on returns records: %t",
			supported, rev, decodes)
	}
}
