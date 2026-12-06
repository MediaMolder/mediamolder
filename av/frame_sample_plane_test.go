// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestSamplePlane_Layout(t *testing.T) {
	const channels, n, rate = 3, 100, 48000
	cases := []struct {
		fmt    string
		bytes  int
		planar bool
	}{
		{"u8", 1, false}, {"s16", 2, false}, {"s32", 4, false}, {"flt", 4, false}, {"dbl", 8, false}, {"s64", 8, false},
		{"u8p", 1, true}, {"s16p", 2, true}, {"s32p", 4, true}, {"fltp", 4, true}, {"dblp", 8, true}, {"s64p", 8, true},
	}
	for _, tc := range cases {
		t.Run(tc.fmt, func(t *testing.T) {
			f, err := NewAudioFrame(SampleFormatFromName(tc.fmt), channels, n, rate)
			if err != nil {
				t.Fatalf("NewAudioFrame: %v", err)
			}
			defer f.Close()
			planes, size := 1, n*channels*tc.bytes
			if tc.planar {
				planes, size = channels, n*tc.bytes
			}
			for i := 0; i < planes; i++ {
				p := f.SamplePlane(i)
				if len(p) != size {
					t.Fatalf("SamplePlane(%d): %d bytes, want %d", i, len(p), size)
				}
				// Every byte must be writable and belong to this plane only.
				for j := range p {
					p[j] = byte(i + 1)
				}
			}
			for i := 0; i < planes; i++ {
				for j, b := range f.SamplePlane(i) {
					if b != byte(i+1) {
						t.Fatalf("plane %d byte %d = %d after writing every plane, want %d", i, j, b, i+1)
					}
				}
			}
			if p := f.SamplePlane(planes); p != nil {
				t.Errorf("SamplePlane(%d) returned %d bytes for a plane the frame does not have", planes, len(p))
			}
			if p := f.SamplePlane(-1); p != nil {
				t.Errorf("SamplePlane(-1) returned %d bytes", len(p))
			}
		})
	}
}

// The byte view and the float view of a planar float frame are the same
// memory.
func TestSamplePlane_AliasesSamplePlaneF32(t *testing.T) {
	f, err := NewAudioFrame(SampleFmtFLTP, 2, 8, 16000)
	if err != nil {
		t.Fatalf("NewAudioFrame: %v", err)
	}
	defer f.Close()
	for ch := 0; ch < 2; ch++ {
		floats := f.SamplePlaneF32(ch)
		for i := range floats {
			floats[i] = float32(ch) + float32(i)/16
		}
		raw := f.SamplePlane(ch)
		for i, want := range floats {
			if got := math.Float32frombits(binary.NativeEndian.Uint32(raw[i*4:])); got != want {
				t.Fatalf("channel %d sample %d: bytes hold %v, floats hold %v", ch, i, got, want)
			}
		}
	}
}

// libswresample's 16-bit output, the samples `ffmpeg -f s16le` writes, can
// be read. With equal rates the resampler only converts the format, so each
// output sample is the input scaled by 32768 and clipped.
func TestSamplePlane_ReadsResampledS16(t *testing.T) {
	const rate = 16000
	in := []float32{0, 0.5, -0.5, 0.25, 1, -1, 0.75, -0.125}
	want := []int16{0, 16384, -16384, 8192, 32767, -32768, 24576, -4096}
	s16 := SampleFormatFromName("s16")

	src, err := NewAudioFrame(SampleFmtFLTP, 1, len(in), rate)
	if err != nil {
		t.Fatalf("NewAudioFrame: %v", err)
	}
	defer src.Close()
	copy(src.SamplePlaneF32(0), in)

	r, err := NewResampler(ResamplerOptions{
		InSampleRate: rate, InSampleFmt: SampleFmtFLTP, InChannels: 1,
		OutSampleRate: rate, OutSampleFmt: s16, OutChannels: 1,
	})
	if err != nil {
		t.Fatalf("NewResampler: %v", err)
	}
	defer r.Close()
	out, err := AllocFrame()
	if err != nil {
		t.Fatalf("AllocFrame: %v", err)
	}
	defer out.Close()
	out.SetAudioParams(s16, 1, rate)
	if err := r.ConvertFrame(out, src); err != nil {
		t.Fatalf("ConvertFrame: %v", err)
	}

	if out.SamplePlaneF32(0) != nil {
		t.Error("SamplePlaneF32 returned samples for a 16-bit frame")
	}
	raw := out.SamplePlane(0)
	if len(raw) != len(want)*2 {
		t.Fatalf("SamplePlane(0): %d bytes, want %d", len(raw), len(want)*2)
	}
	for i, w := range want {
		if got := int16(binary.NativeEndian.Uint16(raw[i*2:])); got != w {
			t.Errorf("sample %d = %d, want %d", i, got, w)
		}
	}
}

func TestSamplePlane_FollowsNbSamples(t *testing.T) {
	f, err := NewAudioFrame(SampleFormatFromName("s16"), 2, 64, 48000)
	if err != nil {
		t.Fatalf("NewAudioFrame: %v", err)
	}
	defer f.Close()
	f.SetNbSamples(10)
	if got := len(f.SamplePlane(0)); got != 10*2*2 {
		t.Errorf("after SetNbSamples(10): %d bytes, want 40", got)
	}
	f.SetNbSamples(0)
	if p := f.SamplePlane(0); p != nil {
		t.Errorf("a frame with no samples returned %d bytes", len(p))
	}
}

func TestSamplePlane_NotAudio(t *testing.T) {
	var none *Frame
	if p := none.SamplePlane(0); p != nil {
		t.Error("nil frame returned samples")
	}
	empty, err := AllocFrame()
	if err != nil {
		t.Fatalf("AllocFrame: %v", err)
	}
	defer empty.Close()
	if p := empty.SamplePlane(0); p != nil {
		t.Error("an unallocated frame returned samples")
	}
	video, err := NewVideoFrame(16, 16, PixFmtByName("yuv420p"))
	if err != nil {
		t.Fatalf("NewVideoFrame: %v", err)
	}
	defer video.Close()
	if p := video.SamplePlane(0); p != nil {
		t.Errorf("a video frame returned %d sample bytes", len(p))
	}
}

// A frame that has audio parameters but no buffers still points
// extended_data at its eight built-in data pointers. A plane past the eighth
// must not be read from the memory that follows them.
func TestSamplePlane_UnallocatedFrameWithManyChannels(t *testing.T) {
	const channels = 16
	for _, name := range []string{"fltp", "s16p"} {
		f, err := AllocFrame()
		if err != nil {
			t.Fatalf("AllocFrame: %v", err)
		}
		f.SetAudioParams(SampleFormatFromName(name), channels, 48000)
		f.SetNbSamples(64)
		for i := 0; i < channels; i++ {
			if p := f.SamplePlane(i); p != nil {
				t.Errorf("%s: SamplePlane(%d) returned %d bytes from a frame with no buffers", name, i, len(p))
			}
			if p := f.SamplePlaneF32(i); p != nil {
				t.Errorf("%s: SamplePlaneF32(%d) returned %d samples from a frame with no buffers", name, i, len(p))
			}
		}
		f.Close()
	}
}

// With more than eight channels libavutil allocates extended_data apart from
// the built-in pointers, and every plane is readable.
func TestSamplePlane_MoreThanEightChannels(t *testing.T) {
	const channels, n = 16, 32
	f, err := NewAudioFrame(SampleFmtFLTP, channels, n, 48000)
	if err != nil {
		t.Fatalf("NewAudioFrame: %v", err)
	}
	defer f.Close()
	for i := 0; i < channels; i++ {
		p := f.SamplePlane(i)
		if len(p) != n*4 {
			t.Fatalf("SamplePlane(%d): %d bytes, want %d", i, len(p), n*4)
		}
		for j := range p {
			p[j] = byte(i)
		}
	}
	for i := 0; i < channels; i++ {
		if got := f.SamplePlane(i)[0]; got != byte(i) {
			t.Errorf("plane %d reads %d after writing every plane, want %d", i, got, i)
		}
	}
}
