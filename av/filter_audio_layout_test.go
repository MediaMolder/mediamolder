// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import "testing"

// layoutFrame returns a 6-channel planar float frame in the named layout.
// An empty name keeps the default for 6 channels, "5.1".
func layoutFrame(t *testing.T, layout string) *Frame {
	t.Helper()
	f := hotFrame(t, 6, layout, 0, 0.25)
	f.SetPTS(0)
	return f
}

// passAudio pushes one frame through the graph and returns the layout of
// the frame that comes out.
func passAudio(t *testing.T, fg *FilterGraph, in *Frame) (string, error) {
	t.Helper()
	if err := fg.PushFrame(in); err != nil {
		return "", err
	}
	out, err := AllocFrame()
	if err != nil {
		t.Fatalf("AllocFrame: %v", err)
	}
	defer out.Close()
	if err := fg.PullFrame(out); err != nil {
		t.Fatalf("PullFrame: %v", err)
	}
	return out.ChannelLayout(), nil
}

func audioGraph(t *testing.T, channels int, layout string) *FilterGraph {
	t.Helper()
	fg, err := NewAudioFilterGraph(AudioFilterGraphConfig{
		SampleFmt: SampleFmtFLTP, SampleRate: layoutTestRate,
		Channels: channels, ChannelLayout: layout, FilterSpec: "anull",
	})
	if err != nil {
		t.Fatalf("NewAudioFilterGraph(%d, %q): %v", channels, layout, err)
	}
	t.Cleanup(func() { fg.Close() })
	return fg
}

// "5.1(side)" is not the default layout for 6 channels, which is "5.1". A
// graph set up from the channel count alone refused such a frame with
// "Changing audio frame properties on the fly is not supported", so a
// 5.1(side) stream, which is what the AC-3 decoder gives, could not pass
// through any audio filter.
func TestAudioFilterGraph_NamedChannelLayout(t *testing.T) {
	side := layoutFrame(t, "5.1(side)")
	defer side.Close()

	for _, channels := range []int{6, 0} {
		fg := audioGraph(t, channels, "5.1(side)")
		if got := fg.OutputChannelLayout(0); got != "5.1(side)" {
			t.Errorf("channels %d: output layout %q, want 5.1(side)", channels, got)
		}
		if got := fg.OutputChannels(0); got != 6 {
			t.Errorf("channels %d: %d output channels, want 6", channels, got)
		}
		got, err := passAudio(t, fg, side)
		if err != nil {
			t.Fatalf("channels %d: a 5.1(side) frame into a 5.1(side) graph: %v", channels, err)
		}
		if got != "5.1(side)" {
			t.Errorf("channels %d: frame came out as %q, want 5.1(side)", channels, got)
		}
	}

	// The count alone still means the default layout, and a frame in
	// another layout is still refused: the graph was negotiated for "5.1".
	if _, err := passAudio(t, audioGraph(t, 6, ""), side); err == nil {
		t.Error("a 5.1(side) frame was accepted by a graph set up for 6 channels")
	}
}

// A stream with a bare channel count is given the default layout for the
// count, as the ffmpeg program guesses one. Frames with the bare count and
// frames with the default layout both pass.
func TestAudioFilterGraph_BareChannelCount(t *testing.T) {
	for _, layout := range []string{"", "6 channels"} {
		for _, frameLayout := range []string{"", "6 channels"} {
			fg := audioGraph(t, 6, layout)
			if got := fg.OutputChannelLayout(0); got != "5.1" {
				t.Errorf("graph layout %q: output layout %q, want 5.1", layout, got)
			}
			in := layoutFrame(t, frameLayout)
			if _, err := passAudio(t, fg, in); err != nil {
				t.Errorf("graph layout %q, frame layout %q: %v", layout, in.ChannelLayout(), err)
			}
			in.Close()
		}
	}
}

func TestAudioFilterGraph_ChannelLayoutErrors(t *testing.T) {
	for name, cfg := range map[string]AudioFilterGraphConfig{
		"unknown name":          {Channels: 6, ChannelLayout: "nonsense"},
		"name and count differ": {Channels: 2, ChannelLayout: "5.1(side)"},
		"negative count":        {Channels: -1, ChannelLayout: "5.1(side)"},
	} {
		cfg.SampleFmt, cfg.SampleRate, cfg.FilterSpec = SampleFmtFLTP, layoutTestRate, "anull"
		if fg, err := NewAudioFilterGraph(cfg); err == nil {
			fg.Close()
			t.Errorf("%s: NewAudioFilterGraph accepted %+v", name, cfg)
		}
	}
}

// The pads of a complex graph and of a sink graph take the layout too.
func TestComplexAndSinkFilterGraph_NamedChannelLayout(t *testing.T) {
	pad := FilterPadConfig{
		Label: "in0", MediaType: MediaTypeAudio,
		SampleFmt: SampleFmtFLTP, SampleRate: layoutTestRate, Channels: 6, ChannelLayout: "5.1(side)",
		TBNum: 1, TBDen: layoutTestRate,
	}
	side := layoutFrame(t, "5.1(side)")
	defer side.Close()

	complexGraph, err := NewComplexFilterGraph(ComplexFilterGraphConfig{
		Inputs:     []FilterPadConfig{pad},
		Outputs:    []FilterOutputConfig{{Label: "out0", MediaType: MediaTypeAudio}},
		FilterSpec: "[in0]anull[out0]",
	})
	if err != nil {
		t.Fatalf("NewComplexFilterGraph: %v", err)
	}
	defer complexGraph.Close()
	if got := complexGraph.OutputChannelLayout(0); got != "5.1(side)" {
		t.Errorf("complex graph: output layout %q, want 5.1(side)", got)
	}
	if err := complexGraph.PushFrameAt(0, side); err != nil {
		t.Errorf("complex graph: a 5.1(side) frame: %v", err)
	}

	sink, err := NewSinkFilterGraph(SinkFilterGraphConfig{
		Inputs:     []FilterPadConfig{pad},
		FilterSpec: "[in0]anullsink",
	})
	if err != nil {
		t.Fatalf("NewSinkFilterGraph: %v", err)
	}
	defer sink.Close()
	again := layoutFrame(t, "5.1(side)")
	defer again.Close()
	if err := sink.PushFrameAt(0, again); err != nil {
		t.Errorf("sink graph: a 5.1(side) frame: %v", err)
	}

	bad := pad
	bad.ChannelLayout = "stereo"
	if fg, err := NewComplexFilterGraph(ComplexFilterGraphConfig{
		Inputs:     []FilterPadConfig{bad},
		Outputs:    []FilterOutputConfig{{Label: "out0", MediaType: MediaTypeAudio}},
		FilterSpec: "[in0]anull[out0]",
	}); err == nil {
		fg.Close()
		t.Error("a pad whose layout disagrees with its channel count was accepted")
	}
}

// A video sink has no channel layout, and neither has a sink that is not
// there.
func TestFilterGraph_OutputChannelLayoutNotAudio(t *testing.T) {
	fg, err := NewVideoFilterGraph(VideoFilterGraphConfig{
		Width: 16, Height: 16, PixFmt: PixFmtByName("yuv420p"),
		TBNum: 1, TBDen: 25, SARNum: 1, SARDen: 1, FilterSpec: "null",
	})
	if err != nil {
		t.Fatalf("NewVideoFilterGraph: %v", err)
	}
	defer fg.Close()
	for _, idx := range []int{0, 1, -1} {
		if got := fg.OutputChannelLayout(idx); got != "" {
			t.Errorf("OutputChannelLayout(%d) of a video graph = %q", idx, got)
		}
	}
}

func TestStreamInfo_ChannelLayout(t *testing.T) {
	// E-AC-3 in 5.1(side): not the default for 6 channels.
	input, err := OpenInputWithFormat("testdata/eac3_51_ltrt.eac3", "eac3", nil)
	if err != nil {
		t.Fatalf("OpenInputWithFormat: %v", err)
	}
	defer input.Close()
	si, err := input.StreamInfo(0)
	if err != nil {
		t.Fatalf("StreamInfo: %v", err)
	}
	if si.Channels != 6 || si.ChannelLayout != "5.1(side)" {
		t.Errorf("E-AC-3 stream: %d channels, layout %q; want 6 and 5.1(side)", si.Channels, si.ChannelLayout)
	}

	two, err := OpenInput("testdata/audio_mono_default_then_stereo.mp4", nil)
	if err != nil {
		t.Fatalf("OpenInput: %v", err)
	}
	defer two.Close()
	streams, err := two.AllStreams()
	if err != nil {
		t.Fatalf("AllStreams: %v", err)
	}
	if len(streams) != 2 || streams[0].ChannelLayout != "mono" || streams[1].ChannelLayout != "stereo" {
		t.Errorf("layouts %+v, want mono then stereo", streams)
	}

	video, err := OpenInput("testdata/tiny.mp4", nil)
	if err != nil {
		t.Fatalf("OpenInput: %v", err)
	}
	defer video.Close()
	vs, err := video.AllStreams()
	if err != nil {
		t.Fatalf("AllStreams: %v", err)
	}
	for _, s := range vs {
		if s.Type == MediaTypeVideo && s.ChannelLayout != "" {
			t.Errorf("video stream %d has channel layout %q", s.Index, s.ChannelLayout)
		}
	}
}
