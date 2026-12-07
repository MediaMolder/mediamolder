// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"slices"
	"testing"
)

func TestEncoderChannelLayouts(t *testing.T) {
	if !FindEncoder("ac3") {
		t.Skip("ac3 encoder not available")
	}
	got := EncoderChannelLayouts("ac3")
	for _, want := range []string{"mono", "stereo", "5.1(side)", "5.1"} {
		if !slices.Contains(got, want) {
			t.Errorf("ac3 layouts %v lack %q", got, want)
		}
	}
	// The order is the encoder's own: the adapter in front of an encoder
	// takes the first layout with the channel count asked for.
	if side, back := slices.Index(got, "5.1(side)"), slices.Index(got, "5.1"); side < 0 || back < side {
		t.Errorf("ac3 layouts %v: want 5.1(side) before 5.1", got)
	}
	if got := EncoderChannelLayouts("pcm_s16le"); got != nil {
		t.Errorf("pcm_s16le takes any layout, got %v", got)
	}
	if got := EncoderChannelLayouts("no_such_encoder"); got != nil {
		t.Errorf("unknown encoder: got %v", got)
	}
}

func TestChannelLayoutChannels(t *testing.T) {
	for _, c := range []struct {
		name      string
		channels  int
		positions bool
	}{
		{"mono", 1, true},
		{"stereo", 2, true},
		{"5.1(side)", 6, true},
		{"FL+FR+LFE", 3, true},
		{"6c", 6, true}, // libavutil reads this as the default layout for 6
		{"6C", 6, false},
		{"6 channels", 6, false},
	} {
		n, positions, err := ChannelLayoutChannels(c.name)
		if err != nil || n != c.channels || positions != c.positions {
			t.Errorf("ChannelLayoutChannels(%q) = %d, %v, %v; want %d, %v", c.name, n, positions, err, c.channels, c.positions)
		}
	}
	for _, name := range []string{"", "no such layout"} {
		if _, _, err := ChannelLayoutChannels(name); err == nil {
			t.Errorf("ChannelLayoutChannels(%q): no error", name)
		}
	}
}

// An encoder was always opened in the default layout for its channel count,
// so 5.1(side) audio was written as 5.1.
func TestOpenEncoder_ChannelLayout(t *testing.T) {
	if !FindEncoder("ac3") {
		t.Skip("ac3 encoder not available")
	}
	open := func(layout string, channels int) (*EncoderContext, error) {
		return OpenEncoder(EncoderOptions{
			CodecName: "ac3", SampleFmt: SampleFmtFLTP, SampleRate: 48000,
			Channels: channels, ChannelLayout: layout,
		})
	}
	for _, c := range []struct {
		layout   string
		channels int
		want     string
	}{
		{"5.1(side)", 6, "5.1(side)"},
		{"5.1(side)", 0, "5.1(side)"},
		{"5.1", 6, "5.1"},
		{"", 6, "5.1"},
		{"6 channels", 6, "5.1"},
		{"6 channels", 0, "5.1"},
		{"", 2, "stereo"},
	} {
		enc, err := open(c.layout, c.channels)
		if err != nil {
			t.Errorf("layout %q, %d channels: %v", c.layout, c.channels, err)
			continue
		}
		if got := enc.ChannelLayout(); got != c.want {
			t.Errorf("layout %q, %d channels: opened in %q, want %q", c.layout, c.channels, got, c.want)
		}
		enc.Close()
	}
	for _, c := range []struct {
		layout   string
		channels int
	}{
		{"stereo", 6},
		{"5.1(side)", -1},
		{"no such layout", 6},
	} {
		if enc, err := open(c.layout, c.channels); err == nil {
			enc.Close()
			t.Errorf("layout %q, %d channels: no error", c.layout, c.channels)
		}
	}
}

// A video encoder has no channel layout; it read "0 channels".
func TestEncoderContext_ChannelLayoutNotAudio(t *testing.T) {
	if !FindEncoder("mpeg2video") {
		t.Skip("mpeg2video encoder not available")
	}
	enc, err := OpenEncoder(EncoderOptions{
		CodecName: "mpeg2video", Width: 320, Height: 240, FrameRate: [2]int{25, 1},
	})
	if err != nil {
		t.Fatalf("OpenEncoder(mpeg2video): %v", err)
	}
	defer enc.Close()
	if got := enc.ChannelLayout(); got != "" {
		t.Errorf("video encoder: channel layout %q, want none", got)
	}
	if got := enc.FrameSize(); got != 0 {
		t.Errorf("video encoder: frame size %d, want 0", got)
	}
}

func TestEncoderContext_FrameSize(t *testing.T) {
	for _, c := range []struct {
		codec string
		fmt   int
		want  int
	}{
		{"ac3", SampleFmtFLTP, 1536},
		{"pcm_s16le", SampleFormatFromName("s16"), 0},
	} {
		if !FindEncoder(c.codec) {
			t.Logf("%s encoder not available", c.codec)
			continue
		}
		enc, err := OpenEncoder(EncoderOptions{CodecName: c.codec, SampleFmt: c.fmt, SampleRate: 48000, Channels: 2})
		if err != nil {
			t.Fatalf("OpenEncoder(%s): %v", c.codec, err)
		}
		if got := enc.FrameSize(); got != c.want {
			t.Errorf("%s: frame size %d, want %d", c.codec, got, c.want)
		}
		enc.Close()
	}
}

// pullSizes pushes one 256-sample frame and returns the sizes of the frames
// the graph then gives.
func pullSizes(t *testing.T, fg *FilterGraph, di *DownmixInfo) []int {
	t.Helper()
	in := centreFrame(t, 0.5, di)
	defer in.Close()
	if err := fg.PushFrame(in); err != nil {
		t.Fatalf("PushFrame: %v", err)
	}
	var sizes []int
	for {
		out, err := AllocFrame()
		if err != nil {
			t.Fatalf("AllocFrame: %v", err)
		}
		err = fg.PullFrame(out)
		n := out.NbSamples()
		out.Close()
		if err != nil {
			if IsEAgain(err) || IsEOF(err) {
				return sizes
			}
			t.Fatalf("PullFrame: %v", err)
		}
		sizes = append(sizes, n)
	}
}

func TestFilterGraph_SetOutputFrameSize(t *testing.T) {
	fg := downmixGraph(t, &plainLevels, downmixSpec)
	if got := pullSizes(t, fg, &plainLevels); !slices.Equal(got, []int{256}) {
		t.Fatalf("before: frames of %v samples, want [256]", got)
	}
	fg.SetOutputFrameSize(0, 100)
	if got := pullSizes(t, fg, &plainLevels); !slices.Equal(got, []int{100, 100}) {
		t.Errorf("frames of %v samples, want [100 100]", got)
	}

	// A graph set up again for new downmix information keeps the size.
	in := centreFrame(t, 0.5, &otherLevels)
	defer in.Close()
	if replaced, err := fg.SyncDownmixInfoAt(0, in); err != nil || !replaced {
		t.Fatalf("SyncDownmixInfoAt = %v, %v; want the graph replaced", replaced, err)
	}
	if got := pullSizes(t, fg, &otherLevels); !slices.Equal(got, []int{100, 100}) {
		t.Errorf("after a new graph: frames of %v samples, want [100 100]", got)
	}

	// Ignored: nothing to set, no such sink, a closed graph.
	fg.SetOutputFrameSize(0, 0)
	fg.SetOutputFrameSize(1, 100)
	fg.SetOutputFrameSize(-1, 100)
	if got := pullSizes(t, fg, &otherLevels); !slices.Equal(got, []int{100, 100, 100}) {
		t.Errorf("frames of %v samples, want [100 100 100]", got)
	}
	fg.Close()
	fg.SetOutputFrameSize(0, 100)
}

func TestEncoderContext_InitialPadding(t *testing.T) {
	for _, c := range []struct {
		opts EncoderOptions
		want int
	}{
		{EncoderOptions{CodecName: "ac3", SampleFmt: SampleFmtFLTP, SampleRate: 48000, Channels: 2}, 256},
		{EncoderOptions{CodecName: "pcm_s16le", SampleFmt: SampleFormatFromName("s16"), SampleRate: 44100, Channels: 2}, 0},
		{EncoderOptions{CodecName: "mpeg2video", Width: 320, Height: 240, FrameRate: [2]int{25, 1}}, 0},
	} {
		if !FindEncoder(c.opts.CodecName) {
			t.Logf("%s encoder not available", c.opts.CodecName)
			continue
		}
		enc, err := OpenEncoder(c.opts)
		if err != nil {
			t.Fatalf("OpenEncoder(%s): %v", c.opts.CodecName, err)
		}
		if got := enc.InitialPadding(); got != c.want {
			t.Errorf("%s: initial padding %d, want %d", c.opts.CodecName, got, c.want)
		}
		if got := enc.SampleRate(); got != c.opts.SampleRate {
			t.Errorf("%s: sample rate %d, want %d", c.opts.CodecName, got, c.opts.SampleRate)
		}
		enc.Close()
	}
}
