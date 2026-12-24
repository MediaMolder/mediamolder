// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package motion

import (
	"reflect"
	"testing"
)

// source builds n frames in output order the way a stream with two
// B-frames between anchors and two reference frames would: an intra frame
// every 30, anchors that point 3 and 6 frames back, and B-frames that point
// at the anchors on both sides. Some frames are made awkward on purpose:
// an anchor whose only reference is 6 back, one whose only reference is
// before the first frame, a B-frame that also points at the B-frame before
// it, and a reference with too few blocks to fit.
func source(n int) []Frame {
	fs := make([]Frame, n)
	for i := range fs {
		fs[i] = Frame{PTS: int64(1000 + 40*i), Width: 320, Height: 240}
	}
	pts := func(i int) int64 { return int64(1000 + 40*i) }
	ref := func(i, r, cols, rows int) {
		d := float64(r - i)
		w := warp{panX: 1.5*d + float64(i%5)*0.25, panY: -0.5 * d, zoom: 1 + 0.002*d*float64(i%3)}
		w.grid(&fs[i], cols, rows, 4, pts(r))
	}
	for i := range fs {
		switch {
		case i%30 == 0:
			// intra: no records
		case i%3 == 0:
			if i%21 != 0 && i != 3 {
				ref(i, i-3, 10, 7)
			}
			ref(i, i-6, 10, 7) // before the first frame for i = 3
		case i%3 == 1:
			ref(i, i-1, 10, 7)
			ref(i, i+2, 10, 7) // after the last frame near the end
		default:
			ref(i, i-2, 10, 7)
			if i%11 == 0 {
				ref(i, i+1, 5, 2)
			} else {
				ref(i, i+1, 10, 7)
			}
			if i%4 == 0 {
				ref(i, i-1, 10, 7)
			}
		}
	}
	return fs
}

func clone(fs []Frame) []Frame {
	out := make([]Frame, len(fs))
	for i, f := range fs {
		out[i] = f
		out[i].Vectors = append([]MotionVector(nil), f.Vectors...)
	}
	return out
}

// slots counts the slots of the ring that still hold a frame.
func (w *Window) slots() int {
	n := 0
	for _, f := range w.buf {
		if f.Vectors != nil || f.PTS != 0 {
			n++
		}
	}
	return n
}

func TestWindowMatchesCamera(t *testing.T) {
	const n = 2000
	opt := DefaultOptions()
	whole := source(n)
	want := Camera(whole, opt)

	reasons := map[string]int{}
	groups := map[int]int{}
	for _, e := range want {
		reasons[e.Reason]++
		for _, g := range e.Groups {
			groups[g.RefOffset]++
		}
	}
	// The source has to exercise what the comparison is for.
	for _, r := range []string{"", ReasonNoVectors, ReasonNoRefInRange, ReasonNoReference} {
		if reasons[r] == 0 {
			t.Fatalf("no frame of the source has reason %q: %v", r, reasons)
		}
	}
	for _, off := range []int{-3, -2, -1, 1, 2} {
		if groups[off] == 0 {
			t.Fatalf("no frame of the source has a group at offset %d: %v", off, groups)
		}
	}

	const frames = 5 // reaches MaxOffset frames ahead
	if frames-1 < opt.MaxOffset {
		t.Fatal("the window must reach MaxOffset for every frame to match")
	}
	w := NewWindow(opt, frames)
	next := 0
	check := func(r Result) {
		t.Helper()
		if r.Index != next {
			t.Fatalf("got frame %d, want %d", r.Index, next)
		}
		next++
		if !reflect.DeepEqual(r.Estimate, want[r.Index]) {
			t.Fatalf("frame %d: window estimate\n%+v\nCamera estimate\n%+v", r.Index, r.Estimate, want[r.Index])
		}
		// Every reference Camera placed within MaxOffset, the window
		// placed at the same offset.
		for k, v := range whole[r.Index].Vectors {
			if !v.RefKnown || abs(v.RefOffset) > opt.MaxOffset {
				continue
			}
			if g := r.Frame.Vectors[k]; !g.RefKnown || g.RefOffset != v.RefOffset {
				t.Fatalf("frame %d record %d: window offset %d known %t, Camera offset %d",
					r.Index, k, g.RefOffset, g.RefKnown, v.RefOffset)
			}
		}
	}
	most := 0
	for _, f := range clone(source(n)) {
		r, ok := w.Push(f)
		if ok {
			check(r)
		}
		// Between calls the window holds fewer frames than its size, in
		// the ring and in everything else it keeps.
		most = max(most, w.Held())
		if w.Held() >= frames || w.slots() != w.Held() {
			t.Fatalf("after frame %d: holds %d frames in %d slots, window %d", w.pushed-1, w.Held(), w.slots(), frames)
		}
		if len(w.buf) != frames || cap(w.past) != opt.MaxOffset || len(w.index) > frames+opt.MaxOffset {
			t.Fatalf("after frame %d: ring %d, timestamps %d, index %d", w.pushed-1, len(w.buf), cap(w.past), len(w.index))
		}
	}
	if most != frames-1 {
		t.Errorf("held at most %d frames, want %d", most, frames-1)
	}
	rest := w.Flush()
	if len(rest) != frames-1 {
		t.Fatalf("Flush returned %d frames, want %d", len(rest), frames-1)
	}
	for _, r := range rest {
		check(r)
	}
	if next != n {
		t.Fatalf("fitted %d frames, want %d", next, n)
	}
	if w.Held() != 0 || w.slots() != 0 {
		t.Errorf("after Flush: holds %d frames in %d slots", w.Held(), w.slots())
	}
}

// run pushes fs through a window of the given size and returns the results
// in order.
func run(fs []Frame, opt Options, frames int) []Result {
	w := NewWindow(opt, frames)
	var out []Result
	for _, f := range fs {
		if r, ok := w.Push(f); ok {
			out = append(out, r)
		}
	}
	return append(out, w.Flush()...)
}

func TestWindowTellsOutsideFromNeverHad(t *testing.T) {
	opt := DefaultOptions()
	pan := warp{panX: 4, zoom: 1}
	build := func() []Frame {
		fs := seq(12)
		pan.grid(&fs[2], 20, 15, 4, fs[5].PTS)   // three ahead
		pan.grid(&fs[3], 20, 15, 4, fs[1].PTS+7) // a frame the source never had
		pan.grid(&fs[9], 20, 15, 4, fs[2].PTS)   // seven back
		pan.grid(&fs[10], 20, 15, 4, 999999999)  // after the end
		return fs
	}

	t.Run("a window that reaches MaxOffset", func(t *testing.T) {
		rs := run(build(), opt, opt.MaxOffset+1)
		if e := rs[2].Estimate; !e.OK || len(e.Groups) != 1 || e.Groups[0].RefOffset != 3 || rs[2].Outside != 0 {
			t.Errorf("three ahead: %+v, outside %d", e, rs[2].Outside)
		}
		if rs[3].Estimate.Reason != ReasonNoReference || rs[3].Outside != 0 {
			t.Errorf("never had: reason %q, outside %d", rs[3].Estimate.Reason, rs[3].Outside)
		}
		if rs[9].Estimate.Reason != ReasonNoRefInRange || rs[9].Outside != 300 {
			t.Errorf("seven back: reason %q, outside %d", rs[9].Estimate.Reason, rs[9].Outside)
		}
		if rs[10].Estimate.Reason != ReasonNoReference || rs[10].Outside != 0 {
			t.Errorf("after the end: reason %q, outside %d", rs[10].Estimate.Reason, rs[10].Outside)
		}
		want := Camera(build(), opt)
		for i, r := range rs {
			if !reflect.DeepEqual(r.Estimate, want[i]) {
				t.Errorf("frame %d: %+v, Camera %+v", i, r.Estimate, want[i])
			}
		}
	})

	t.Run("a window that does not", func(t *testing.T) {
		rs := run(build(), opt, 2) // one frame ahead
		if rs[2].Estimate.Reason != ReasonOutsideWindow || rs[2].Outside != 300 {
			t.Errorf("three ahead: reason %q, outside %d", rs[2].Estimate.Reason, rs[2].Outside)
		}
		if rs[2].Frame.Vectors[0].RefKnown {
			t.Error("three ahead: the record is marked known")
		}
		if rs[3].Estimate.Reason != ReasonNoReference || rs[3].Outside != 0 {
			t.Errorf("never had: reason %q, outside %d", rs[3].Estimate.Reason, rs[3].Outside)
		}
		if rs[9].Estimate.Reason != ReasonNoRefInRange || rs[9].Outside != 300 {
			t.Errorf("seven back: reason %q, outside %d", rs[9].Estimate.Reason, rs[9].Outside)
		}
		// Until the source ends, a timestamp after the newest frame may
		// still arrive.
		if rs[10].Estimate.Reason != ReasonOutsideWindow || rs[10].Outside != 300 {
			t.Errorf("after the newest frame: reason %q, outside %d", rs[10].Estimate.Reason, rs[10].Outside)
		}
	})
}

func TestWindowOfOneFitsEachFrameAsItArrives(t *testing.T) {
	fs := seq(3)
	pan := warp{panX: 4, zoom: 1}
	pan.grid(&fs[1], 20, 15, 4, fs[0].PTS)
	pan.grid(&fs[2], 20, 15, 4, fs[1].PTS)
	w := NewWindow(DefaultOptions(), 0)
	for i, f := range fs {
		r, ok := w.Push(f)
		if !ok || r.Index != i || w.Held() != 0 {
			t.Fatalf("frame %d: ok %t, index %d, held %d", i, ok, r.Index, w.Held())
		}
		if i > 0 {
			near(t, "PanX", oneGroup(t, r.Estimate).PanX, 4, 1e-9)
		}
	}
	if rest := w.Flush(); len(rest) != 0 {
		t.Errorf("Flush returned %d frames", len(rest))
	}
}

func TestWindowStartsAgainAfterFlush(t *testing.T) {
	pan := warp{panX: 4, zoom: 1}
	w := NewWindow(DefaultOptions(), 3)
	for round := 0; round < 2; round++ {
		fs := seq(8)
		pan.grid(&fs[7], 20, 15, 4, fs[6].PTS)
		// A reference to a frame of the round before must not resolve,
		// and is not a frame this source has passed.
		pan.grid(&fs[1], 20, 15, 4, fs[7].PTS+4000)
		var rs []Result
		for _, f := range fs {
			if r, ok := w.Push(f); ok {
				rs = append(rs, r)
			}
		}
		rs = append(rs, w.Flush()...)
		if len(rs) != 8 || rs[0].Index != 0 || rs[7].Index != 7 {
			t.Fatalf("round %d: %d results", round, len(rs))
		}
		if !rs[7].Estimate.OK {
			t.Errorf("round %d: last frame %+v", round, rs[7].Estimate)
		}
	}
}

func TestWindowFrameWithoutTimestamp(t *testing.T) {
	fs := seq(4)
	pan := warp{panX: 4, zoom: 1}
	pan.grid(&fs[2], 20, 15, 4, fs[1].PTS)
	fs[2].PTS = NoPTSValue
	rs := run(fs, DefaultOptions(), 3)
	want := Camera(func() []Frame {
		fs := seq(4)
		pan.grid(&fs[2], 20, 15, 4, fs[1].PTS)
		fs[2].PTS = NoPTSValue
		return fs
	}(), DefaultOptions())
	for i, r := range rs {
		if !reflect.DeepEqual(r.Estimate, want[i]) {
			t.Errorf("frame %d: %+v, Camera %+v", i, r.Estimate, want[i])
		}
	}
}
