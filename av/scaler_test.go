// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"bytes"
	"testing"
)

func fillLuma(f *Frame, fn func(x, y int) byte) {
	ls := f.Linesize(0)
	p := f.Plane(0)
	for y := 0; y < f.Height(); y++ {
		for x := 0; x < f.Width(); x++ {
			p[y*ls+x] = fn(x, y)
		}
	}
}

func planeBytes(f *Frame) []byte {
	var buf bytes.Buffer
	for i := 0; i < f.NumPlanes(); i++ {
		ls := f.Linesize(i)
		row := f.Plane(i)
		for y := 0; y < f.PlaneHeight(i); y++ {
			buf.Write(row[y*ls : y*ls+f.PlaneWidth(i)])
		}
	}
	return buf.Bytes()
}

func TestScaler_SizeFormatAndColor(t *testing.T) {
	src, err := NewVideoFrame(32, 24, PixFmtByName("yuv420p"))
	if err != nil {
		t.Fatalf("NewVideoFrame: %v", err)
	}
	defer src.Close()
	fillLuma(src, func(x, y int) byte { return byte(x + y) })
	src.SetPTS(99)
	src.SetColor(FrameColor{Range: 2, Primaries: 1, Transfer: 1, Space: 1, ChromaLocation: 1})
	s, err := NewScaler(ScalerOptions{Width: 16, Height: 8, PixFmt: PixFmtByName("yuv420p"), Flags: "neighbor"})
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer s.Close()
	out, err := s.Scale(src)
	if err != nil {
		t.Fatalf("Scale: %v", err)
	}
	defer out.Close()
	if out.Width() != 16 || out.Height() != 8 || out.PixFmt() != src.PixFmt() {
		t.Fatalf("out = %dx%d fmt %d", out.Width(), out.Height(), out.PixFmt())
	}
	if out.PTS() != 99 {
		t.Errorf("PTS = %d, want 99", out.PTS())
	}
	if c := out.Color(); c != (FrameColor{Range: 2, Primaries: 1, Transfer: 1, Space: 1, ChromaLocation: 1}) {
		t.Errorf("color = %+v, want 2 1 1 1 1", c)
	}
	if top, bottom, left, right := out.Crop(); top|bottom|left|right != 0 {
		t.Errorf("crop fields set on scaled frame")
	}
	if s.ReinitCount() != 1 {
		t.Errorf("reinits = %d, want 1", s.ReinitCount())
	}
	again, err := s.Scale(src)
	if err != nil {
		t.Fatalf("second Scale: %v", err)
	}
	again.Close()
	if s.ReinitCount() != 1 {
		t.Errorf("reinits after a repeat = %d, want 1", s.ReinitCount())
	}
}

func TestScaler_FullRangeStaysFullRange(t *testing.T) {
	src, err := NewVideoFrame(8, 8, PixFmtByName("yuv420p"))
	if err != nil {
		t.Fatalf("NewVideoFrame: %v", err)
	}
	defer src.Close()
	fillLuma(src, func(int, int) byte { return 255 })
	src.SetColor(FrameColor{Range: 2, Primaries: 1, Transfer: 1, Space: 6, ChromaLocation: 1}) // JPEG range, bt709-ish primaries/trc, bt709 matrix
	s, err := NewScaler(ScalerOptions{Width: 4, Height: 4, PixFmt: -1, Flags: "neighbor", BitExact: true})
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer s.Close()
	out, err := s.Scale(src)
	if err != nil {
		t.Fatalf("Scale: %v", err)
	}
	defer out.Close()
	if rng := out.Color().Range; rng != 2 {
		t.Errorf("color_range = %d, want 2 (full)", rng)
	}
	if got := out.Plane(0)[0]; got != 255 {
		t.Errorf("luma = %d, want 255 (full range was not converted to limited)", got)
	}
}

func TestScaler_SourceSizeChange(t *testing.T) {
	s, err := NewScaler(ScalerOptions{Width: 8, Height: 8, PixFmt: -1, Flags: "bilinear"})
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer s.Close()
	for _, wh := range [][2]int{{16, 16}, {32, 24}, {16, 16}} {
		src, err := NewVideoFrame(wh[0], wh[1], PixFmtByName("yuv420p"))
		if err != nil {
			t.Fatalf("NewVideoFrame: %v", err)
		}
		out, err := s.Scale(src)
		src.Close()
		if err != nil {
			t.Fatalf("Scale %v: %v", wh, err)
		}
		if out.Width() != 8 || out.Height() != 8 {
			t.Errorf("out = %dx%d", out.Width(), out.Height())
		}
		out.Close()
	}
	if s.ReinitCount() != 3 {
		t.Errorf("reinits = %d, want 3 (two sizes, then back)", s.ReinitCount())
	}
}

// testPicture returns a yuv420p frame with a luma ramp and flat chroma.
func testPicture(t *testing.T, w, h int, luma func(x, y int) byte) *Frame {
	t.Helper()
	f, err := NewVideoFrame(w, h, PixFmtByName("yuv420p"))
	if err != nil {
		t.Fatalf("NewVideoFrame: %v", err)
	}
	fillLuma(f, luma)
	for i := 1; i < f.NumPlanes(); i++ {
		p := f.Plane(i)
		for j := range p {
			p[j] = 128
		}
	}
	return f
}

// An interlaced frame used to be an error. The scale filter's default,
// interl=0, scales it as one picture and leaves the frame's flags on the
// result.
func TestScaler_InterlacedScalesAsOnePictureByDefault(t *testing.T) {
	ramp := func(x, y int) byte { return byte(x*3 + y*5) }
	progressive := testPicture(t, 32, 32, ramp)
	defer progressive.Close()
	interlaced := testPicture(t, 32, 32, ramp)
	defer interlaced.Close()
	interlaced.SetFieldFlags(true, true)

	s, err := NewScaler(ScalerOptions{Width: 16, Height: 16, PixFmt: -1, Flags: "bicubic"})
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer s.Close()
	want, err := s.Scale(progressive)
	if err != nil {
		t.Fatalf("Scale progressive: %v", err)
	}
	defer want.Close()
	got, err := s.Scale(interlaced)
	if err != nil {
		t.Fatalf("Scale interlaced: %v", err)
	}
	defer got.Close()

	if !bytes.Equal(planeBytes(got), planeBytes(want)) {
		t.Error("an interlaced frame was not scaled as the same progressive picture is")
	}
	if !got.Interlaced() || !got.TopFieldFirst() {
		t.Errorf("result flags: interlaced=%v tff=%v, want the source's (true, true)", got.Interlaced(), got.TopFieldFirst())
	}
	if want.Interlaced() {
		t.Error("result of a progressive frame is flagged interlaced")
	}
	if !interlaced.Interlaced() || !interlaced.TopFieldFirst() {
		t.Error("Scale changed the source's field flags")
	}
	if s.ReinitCount() != 1 {
		t.Errorf("reinits = %d, want 1: the flag must not rebuild the graph when it is ignored", s.ReinitCount())
	}
}

// With fields scaled apart, a frame whose top field is dark and whose bottom
// field is bright keeps them apart. Scaled as one picture, the rows blend.
func TestScaler_InterlaceModes(t *testing.T) {
	const top, bottom = 40, 200
	fields := func(x, y int) byte {
		if y%2 == 0 {
			return top
		}
		return bottom
	}
	cases := []struct {
		name    string
		mode    Interlace
		flagged bool
		byField bool
	}{
		{"off, flagged", InterlaceOff, true, false},
		{"off, not flagged", InterlaceOff, false, false},
		{"auto, flagged", InterlaceAuto, true, true},
		{"auto, not flagged", InterlaceAuto, false, false},
		{"on, flagged", InterlaceOn, true, true},
		{"on, not flagged", InterlaceOn, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := testPicture(t, 16, 32, fields)
			defer src.Close()
			src.SetFieldFlags(tc.flagged, false)
			s, err := NewScaler(ScalerOptions{Width: 16, Height: 16, PixFmt: -1, Flags: "bicubic", Interlace: tc.mode})
			if err != nil {
				t.Fatalf("NewScaler: %v", err)
			}
			defer s.Close()
			out, err := s.Scale(src)
			if err != nil {
				t.Fatalf("Scale: %v", err)
			}
			defer out.Close()

			if out.Width() != 16 || out.Height() != 16 {
				t.Fatalf("out = %dx%d, want 16x16", out.Width(), out.Height())
			}
			if out.Interlaced() != tc.flagged || src.Interlaced() != tc.flagged {
				t.Errorf("interlaced flag: result %v, source %v, want both %v", out.Interlaced(), src.Interlaced(), tc.flagged)
			}
			ls, luma := out.Linesize(0), out.Plane(0)
			for y := 0; y < out.Height(); y++ {
				for x := 0; x < out.Width(); x++ {
					v := luma[y*ls+x]
					if tc.byField {
						want := byte(top)
						if y%2 == 1 {
							want = bottom
						}
						if v != want {
							t.Fatalf("luma(%d,%d) = %d, want %d: the fields were mixed", x, y, v, want)
						}
					} else if v <= top+20 || v >= bottom-20 {
						t.Fatalf("luma(%d,%d) = %d, want a blend of %d and %d: the fields were scaled apart", x, y, v, top, bottom)
					}
				}
			}
		})
	}
}

// In auto mode the flag selects the graph, so a change of flag rebuilds it.
func TestScaler_InterlaceAutoReinitsOnFlagChange(t *testing.T) {
	src := testPicture(t, 16, 32, func(x, y int) byte { return byte(x + y) })
	defer src.Close()
	s, err := NewScaler(ScalerOptions{Width: 16, Height: 16, PixFmt: -1, Flags: "bicubic", Interlace: InterlaceAuto})
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer s.Close()
	for _, flagged := range []bool{false, false, true, true, false} {
		src.SetFieldFlags(flagged, flagged)
		out, err := s.Scale(src)
		if err != nil {
			t.Fatalf("Scale (interlaced=%v): %v", flagged, err)
		}
		out.Close()
	}
	if s.ReinitCount() != 3 {
		t.Errorf("reinits = %d, want 3 (progressive, interlaced, progressive)", s.ReinitCount())
	}
}

func TestScaler_UnknownInterlaceMode(t *testing.T) {
	for _, mode := range []Interlace{-1, 3} {
		if s, err := NewScaler(ScalerOptions{Interlace: mode}); err == nil {
			s.Close()
			t.Errorf("NewScaler accepted interlace mode %d", mode)
		}
	}
}

func TestScaler_BitExactIdentical(t *testing.T) {
	src, err := NewVideoFrame(32, 32, PixFmtByName("yuv420p"))
	if err != nil {
		t.Fatalf("NewVideoFrame: %v", err)
	}
	defer src.Close()
	fillLuma(src, func(x, y int) byte { return byte((x*3 + y*5) & 255) })
	opt := ScalerOptions{Width: 18, Height: 14, PixFmt: -1, Flags: "bicubic", BitExact: true}
	a, err := NewScaler(opt)
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer a.Close()
	b, err := NewScaler(opt)
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer b.Close()
	oa, err := a.Scale(src)
	if err != nil {
		t.Fatalf("Scale a: %v", err)
	}
	defer oa.Close()
	ob, err := b.Scale(src)
	if err != nil {
		t.Fatalf("Scale b: %v", err)
	}
	defer ob.Close()
	if !bytes.Equal(planeBytes(oa), planeBytes(ob)) {
		t.Fatal("two bitexact scalers disagreed")
	}
}

func TestScaler_CropWindowMatchesCropRect(t *testing.T) {
	src, err := NewVideoFrame(64, 48, PixFmtByName("yuv420p"))
	if err != nil {
		t.Fatalf("NewVideoFrame: %v", err)
	}
	defer src.Close()
	fillLuma(src, func(x, y int) byte { return byte((x*3 + y*5) & 255) })
	src.SetColor(FrameColor{Range: 2, Primaries: 1, Transfer: 1, Space: 1, ChromaLocation: 1})
	win, err := src.CropWindow(8, 4, 32, 24)
	if err != nil {
		t.Fatalf("CropWindow: %v", err)
	}
	defer win.Close()
	rect, err := src.CropRect(8, 4, 32, 24)
	if err != nil {
		t.Fatalf("CropRect: %v", err)
	}
	defer rect.Close()
	opt := ScalerOptions{Width: 16, Height: 12, PixFmt: -1, Flags: "bicubic", BitExact: true}
	sw, err := NewScaler(opt)
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer sw.Close()
	sr, err := NewScaler(opt)
	if err != nil {
		t.Fatalf("NewScaler: %v", err)
	}
	defer sr.Close()
	ow, err := sw.Scale(win)
	if err != nil {
		t.Fatalf("scale window: %v", err)
	}
	defer ow.Close()
	or, err := sr.Scale(rect)
	if err != nil {
		t.Fatalf("scale rect: %v", err)
	}
	defer or.Close()
	if !bytes.Equal(planeBytes(ow), planeBytes(or)) {
		t.Fatal("scaling a CropWindow disagreed with scaling the CropRect copy")
	}
	if rng := ow.Color().Range; rng != 2 {
		t.Errorf("window scale color_range = %d, want 2", rng)
	}
}

func TestScaler_UnknownFlags(t *testing.T) {
	if _, err := NewScaler(ScalerOptions{Flags: "sinc"}); err == nil {
		t.Fatal("unknown flags succeeded")
	}
}
