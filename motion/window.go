// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package motion

// ReasonOutsideWindow is the frame reason when no fit could be attempted
// and a reference lies after the frames a Window holds, where it may have
// been within Options.MaxOffset. A larger window would resolve it.
const ReasonOutsideWindow = "reference outside the window"

// Result is one frame a Window has fitted.
type Result struct {
	// Index is the frame's position in the order pushed, from 0.
	Index int

	// Frame is the frame as pushed. RefOffset and RefKnown are set on its
	// records for every reference the window held. The Window keeps no
	// reference to the records once the frame is returned.
	Frame Frame

	Estimate Estimate

	// Outside counts the frame-predicted records whose reference the
	// window did not hold but the source has, or may have: a frame the
	// window has passed, or one that had not arrived when this frame was
	// fitted. A reference the source never had is not counted; its record
	// has RefKnown false and nothing else.
	Outside int
}

// Window fits a source one frame at a time, in output order, and holds the
// records of a bounded number of frames. Camera needs every frame's records
// at once, which a long source does not allow.
//
// A frame is fitted when the window is full: when frames-1 later frames
// have arrived, so a reference to a later frame resolves, or at Flush. The
// window remembers the timestamps, not the records, of the last
// Options.MaxOffset frames it fitted, so a reference to an earlier frame
// within MaxOffset always resolves.
//
// For a frame whose references within MaxOffset the window holds, the
// Estimate is the one Camera returns for that frame over the whole source.
// That is every frame when frames-1 is at least MaxOffset. It relies on
// what a decoder's output gives: each frame pushed, with timestamps that
// are distinct and increase.
//
// A Window is not safe for concurrent use.
type Window struct {
	opt    Options
	buf    []Frame // ring of the frames pushed and not yet fitted
	head   int     // buf index of the oldest
	n      int     // frames in buf
	pushed int     // frames pushed; the newest has index pushed-1

	past []int64 // timestamps of the frames fitted last, oldest first

	// The range of the timestamps that have left past. A reference in it
	// is taken to be a frame the window has passed.
	gone             bool
	goneMin, goneMax int64

	// The newest timestamp pushed. A reference after it may yet arrive.
	seen   bool
	newest int64

	index map[int64]int
}

// NewWindow returns a Window that holds the records of at most frames
// frames. frames below 1 is 1: each frame is fitted as it is pushed, and a
// reference to a later frame never resolves.
func NewWindow(opt Options, frames int) *Window {
	frames = max(frames, 1)
	return &Window{
		opt:   opt,
		buf:   make([]Frame, frames),
		past:  make([]int64, 0, max(opt.MaxOffset, 0)),
		index: make(map[int64]int, frames+max(opt.MaxOffset, 0)),
	}
}

// Held is the number of frames whose records the Window holds now.
func (w *Window) Held() int { return w.n }

// Push adds the next frame in output order. When that fills the window it
// fits the oldest frame held and returns it with ok true.
//
// The Window holds f.Vectors, and writes RefOffset and RefKnown on them,
// until the frame comes back in a Result. Do not change them before then.
func (w *Window) Push(f Frame) (r Result, ok bool) {
	w.buf[(w.head+w.n)%len(w.buf)] = f
	w.n++
	w.pushed++
	if f.PTS != NoPTSValue && (!w.seen || f.PTS > w.newest) {
		w.seen, w.newest = true, f.PTS
	}
	if w.n < len(w.buf) {
		return Result{}, false
	}
	return w.fit(false), true
}

// Flush fits the frames still held, oldest first, as the end of the source:
// a reference to a frame after the last one pushed is one the source never
// had. The Window is then empty and ready for another source.
func (w *Window) Flush() []Result {
	out := make([]Result, 0, w.n)
	for w.n > 0 {
		out = append(out, w.fit(true))
	}
	w.pushed = 0
	w.past = w.past[:0]
	w.gone, w.seen = false, false
	return out
}

// fit fits the oldest frame held and releases it. last says no later frame
// will be pushed.
func (w *Window) fit(last bool) Result {
	i := w.pushed - w.n // the oldest frame's index
	clear(w.index)
	add := func(pts int64, at int) {
		if pts == NoPTSValue {
			return
		}
		if _, dup := w.index[pts]; dup {
			at = -1
		}
		w.index[pts] = at
	}
	for k, pts := range w.past {
		add(pts, i-len(w.past)+k)
	}
	for k := 0; k < w.n; k++ {
		add(w.buf[(w.head+k)%len(w.buf)].PTS, i+k)
	}

	f := w.buf[w.head]
	own := f.PTS != NoPTSValue
	var before, after int
	for k := range f.Vectors {
		v := &f.Vectors[k]
		v.RefOffset, v.RefKnown = 0, false
		if !own || v.RefPTS == NoPTSValue {
			continue
		}
		if at, held := w.index[v.RefPTS]; held {
			if at >= 0 {
				v.RefOffset, v.RefKnown = at-i, true
			}
			continue
		}
		if v.Kind == BlockIntra || v.RefField != FieldFrame {
			continue
		}
		switch {
		case w.gone && v.RefPTS >= w.goneMin && v.RefPTS <= w.goneMax:
			before++
		case !last && w.seen && v.RefPTS > w.newest:
			after++
		}
	}

	e := estimate(&f, w.opt)
	if e.Reason == ReasonNoReference && before+after > 0 {
		// Camera would know these references. One the window has passed
		// is further back than MaxOffset. One that has not arrived is
		// further ahead than the window reaches, which is out of range
		// only when the window reaches MaxOffset.
		e.Reason = ReasonNoRefInRange
		if after > 0 && len(w.buf)-1 < w.opt.MaxOffset {
			e.Reason = ReasonOutsideWindow
		}
	}

	// Remember this frame's timestamp, and note the one that leaves.
	left := f.PTS
	if cap(w.past) > 0 {
		if len(w.past) == cap(w.past) {
			left = w.past[0]
			w.past = append(w.past[:0], w.past[1:]...)
		} else {
			left = NoPTSValue
		}
		w.past = append(w.past, f.PTS)
	}
	if left != NoPTSValue {
		if !w.gone {
			w.gone, w.goneMin, w.goneMax = true, left, left
		}
		w.goneMin, w.goneMax = min(w.goneMin, left), max(w.goneMax, left)
	}

	w.buf[w.head] = Frame{}
	w.head = (w.head + 1) % len(w.buf)
	w.n--
	return Result{Index: i, Frame: f, Estimate: e, Outside: before + after}
}
