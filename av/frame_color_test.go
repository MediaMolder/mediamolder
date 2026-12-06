// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import "testing"

func TestFrameColor_SetAndGet(t *testing.T) {
	f, err := NewVideoFrame(16, 16, PixFmtByName("yuv420p"))
	if err != nil {
		t.Fatalf("NewVideoFrame: %v", err)
	}
	defer f.Close()

	// A new frame is unspecified in all five: libavutil's
	// AVCOL_RANGE_UNSPECIFIED and AVCHROMA_LOC_UNSPECIFIED are 0, and the
	// primaries, transfer and matrix enums use 2.
	if got, want := f.Color(), (FrameColor{Range: 0, Primaries: 2, Transfer: 2, Space: 2, ChromaLocation: 0}); got != want {
		t.Errorf("new frame: Color() = %+v, want %+v", got, want)
	}

	// Five different numbers, so a getter that reads the wrong field shows.
	want := FrameColor{Range: 2, Primaries: 9, Transfer: 16, Space: 1, ChromaLocation: 3}
	f.SetColor(want)
	if got := f.Color(); got != want {
		t.Errorf("Color() = %+v, want %+v", got, want)
	}

	other, err := NewVideoFrame(16, 16, PixFmtByName("yuv420p"))
	if err != nil {
		t.Fatalf("NewVideoFrame: %v", err)
	}
	defer other.Close()
	if other.Color() == f.Color() {
		t.Error("two frames with different colour compare equal")
	}
	if err := other.CopyPropsFrom(f); err != nil {
		t.Fatalf("CopyPropsFrom: %v", err)
	}
	if other.Color() != f.Color() {
		t.Errorf("after CopyPropsFrom: %+v, want %+v", other.Color(), f.Color())
	}
}

func TestFrameColor_NilFrame(t *testing.T) {
	var f *Frame
	if got := f.Color(); got != (FrameColor{}) {
		t.Errorf("nil frame: Color() = %+v, want the zero value", got)
	}
	f.SetColor(FrameColor{Range: 2}) // must not panic
}

// A decoded H.264 frame carries the chroma location the bitstream implies.
// ffprobe reports chroma_location=left for this file.
func TestFrameColor_DecodedFrame(t *testing.T) {
	input, err := OpenInput("testdata/tiny.mp4", nil)
	if err != nil {
		t.Skip("testdata/tiny.mp4 not available:", err)
	}
	defer input.Close()
	dec, err := OpenDecoder(input, 0)
	if err != nil {
		t.Fatalf("OpenDecoder: %v", err)
	}
	defer dec.Close()
	pkt, _ := AllocPacket()
	defer pkt.Close()
	f, _ := AllocFrame()
	defer f.Close()
	for {
		if err := dec.ReceiveFrame(f); err == nil {
			break
		}
		pkt.Unref()
		if err := input.ReadPacket(pkt); err != nil {
			t.Fatalf("no frame decoded: %v", err)
		}
		if pkt.StreamIndex() != 0 {
			continue
		}
		if err := dec.SendPacket(pkt); err != nil {
			t.Fatalf("SendPacket: %v", err)
		}
	}
	si, err := input.StreamInfo(0)
	if err != nil {
		t.Fatalf("StreamInfo: %v", err)
	}
	c := f.Color()
	if name := ChromaLocationName(c.ChromaLocation); name != "left" {
		t.Errorf("chroma location = %d (%q), want left", c.ChromaLocation, name)
	}
	if c.ChromaLocation != si.ChromaLocation {
		t.Errorf("frame chroma location %d, stream %d: the enums must be the same numbers", c.ChromaLocation, si.ChromaLocation)
	}
}

func TestChromaLocationName(t *testing.T) {
	cases := map[int]string{0: "", 1: "left", 2: "center", 3: "topleft", 4: "top", 5: "bottomleft", 6: "bottom", 99: "", -1: ""}
	for v, want := range cases {
		if got := ChromaLocationName(v); got != want {
			t.Errorf("ChromaLocationName(%d) = %q, want %q", v, got, want)
		}
	}
}
