// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"bytes"
	"testing"
)

// ToBGR24Into writes the picture ToBGR24 returns, whatever the buffer held
// and however much larger it is, and uses the buffer when it is big enough.
func TestToBGR24Into(t *testing.T) {
	// An odd width, so that the rows are not a multiple of any vector size.
	for _, spec := range []string{
		"testsrc2=size=322x182:rate=25,format=yuv420p",
		"testsrc2=size=127x65:rate=25,format=yuv444p",
		"testsrc2=size=64x48:rate=25,format=nv12",
	} {
		frames := lavfiFrames(t, spec, 2)
		want, err := frames[1].ToBGR24()
		if err != nil {
			t.Fatalf("%s: ToBGR24: %v", spec, err)
		}
		if n := frames[1].Width() * frames[1].Height() * 3; len(want) != n {
			t.Fatalf("%s: ToBGR24 gave %d bytes, want %d", spec, len(want), n)
		}

		dirty := bytes.Repeat([]byte{0xA5}, len(want)+64)
		got, err := frames[1].ToBGR24Into(dirty)
		if err != nil {
			t.Fatalf("%s: ToBGR24Into: %v", spec, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: a reused buffer holds a different picture", spec)
		}
		if &got[0] != &dirty[0] {
			t.Errorf("%s: a buffer with room for the picture was not used", spec)
		}
		if tail := dirty[len(want):]; !bytes.Equal(tail, bytes.Repeat([]byte{0xA5}, 64)) {
			t.Errorf("%s: bytes past the picture were written", spec)
		}

		// A buffer left over from another frame, sliced to nothing.
		got, err = frames[0].ToBGR24Into(dirty[:0])
		first, _ := frames[0].ToBGR24()
		if err != nil || !bytes.Equal(got, first) || &got[0] != &dirty[0] {
			t.Errorf("%s: a buffer of length 0 with the capacity: err %v, same picture %v", spec, err, bytes.Equal(got, first))
		}

		small := make([]byte, len(want)-1)
		got, err = frames[1].ToBGR24Into(small)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: a buffer too small: err %v, same picture %v", spec, err, bytes.Equal(got, want))
		}
		closeFrames(frames)
	}
	var none *Frame
	if _, err := none.ToBGR24Into(make([]byte, 16)); err == nil {
		t.Error("a nil frame gave no error")
	}
}
