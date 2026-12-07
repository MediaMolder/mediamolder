// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"math"
	"sync"
	"testing"
)

const downmixSpec = "aformat=channel_layouts=stereo"

// centreFrame returns a 5.1(side) frame that is silent except for the
// centre channel, carrying the given downmix information (nil for none).
func centreFrame(t *testing.T, value float32, di *DownmixInfo) *Frame {
	t.Helper()
	f := hotFrame(t, 6, "5.1(side)", chCentre, value)
	f.SetPTS(0)
	if di != nil {
		if err := f.SetDownmixInfo(*di); err != nil {
			t.Fatalf("SetDownmixInfo: %v", err)
		}
	}
	return f
}

// pullStereo returns the first left and right sample of the next frame from
// sink idx.
func pullStereo(t *testing.T, fg *FilterGraph, idx int) (left, right float32) {
	t.Helper()
	out, err := AllocFrame()
	if err != nil {
		t.Fatalf("AllocFrame: %v", err)
	}
	defer out.Close()
	if err := fg.PullFrameAt(idx, out); err != nil {
		t.Fatalf("PullFrameAt(%d): %v", idx, err)
	}
	if got := out.ChannelLayout(); got != "stereo" {
		t.Fatalf("output layout %q, want stereo", got)
	}
	l, r := out.SamplePlaneF32(0), out.SamplePlaneF32(1)
	if len(l) == 0 || len(r) == 0 {
		t.Fatal("no samples")
	}
	return l[0], r[0]
}

func downmixGraph(t *testing.T, di *DownmixInfo, spec string) *FilterGraph {
	t.Helper()
	fg, err := NewAudioFilterGraph(AudioFilterGraphConfig{
		SampleFmt: SampleFmtFLTP, SampleRate: layoutTestRate,
		ChannelLayout: "5.1(side)", DownmixInfo: di, FilterSpec: spec,
	})
	if err != nil {
		t.Fatalf("NewAudioFilterGraph: %v", err)
	}
	t.Cleanup(func() { fg.Close() })
	return fg
}

// mixCentre pushes a centre-only frame and returns the gain it reached the
// left output with; the right must match.
func mixCentre(t *testing.T, fg *FilterGraph, in *Frame) float64 {
	t.Helper()
	const v = 0.5
	if err := fg.PushFrame(in); err != nil {
		t.Fatalf("PushFrame: %v", err)
	}
	l, r := pullStereo(t, fg, 0)
	if !near(l, r) {
		t.Fatalf("centre reached left at %v and right at %v", l, r)
	}
	return float64(l) / v
}

func nearGain(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

var (
	plainLevels = DownmixInfo{PreferredType: DownmixTypeLoRo,
		CenterMixLevel: 0.25, CenterMixLevelLtRt: 1, SurroundMixLevel: 0.5, SurroundMixLevelLtRt: 1}
	otherLevels = DownmixInfo{PreferredType: DownmixTypeLoRo,
		CenterMixLevel: 0.5, CenterMixLevelLtRt: 1, SurroundMixLevel: 0.5, SurroundMixLevelLtRt: 1}
)

// A graph given downmix information mixes with its levels; one given none
// mixes with libswresample's 1/sqrt(2), whatever the frames carry, because
// a filter reads the levels from its link and not from the frames.
func TestAudioFilterGraph_DownmixInfo(t *testing.T) {
	plain := centreFrame(t, 0.5, &plainLevels)
	defer plain.Close()

	without := downmixGraph(t, nil, downmixSpec)
	if _, ok := without.InputDownmixInfo(0); ok {
		t.Error("a graph given no downmix information reports some")
	}
	if got := mixCentre(t, without, plain); !nearGain(got, math.Sqrt2/2) {
		t.Errorf("no downmix information: centre gain %v, want 1/sqrt(2)", got)
	}

	with := downmixGraph(t, &plainLevels, downmixSpec)
	if got, ok := with.InputDownmixInfo(0); !ok || got != plainLevels {
		t.Errorf("InputDownmixInfo = %+v, %v; want %+v", got, ok, plainLevels)
	}
	again := centreFrame(t, 0.5, &plainLevels)
	defer again.Close()
	if got := mixCentre(t, with, again); !nearGain(got, 0.25) {
		t.Errorf("with downmix information: centre gain %v, want 0.25", got)
	}

	// The levels pass a filter that sits before the one that mixes.
	chained := downmixGraph(t, &plainLevels, "volume=1.0,"+downmixSpec)
	third := centreFrame(t, 0.5, &plainLevels)
	defer third.Close()
	if got := mixCentre(t, chained, third); !nearGain(got, 0.25) {
		t.Errorf("volume before the mix: centre gain %v, want 0.25", got)
	}
}

// A graph made before the first frame has no downmix information.
// SyncDownmixInfoAt sets it up again from the frame, and again when a later
// frame's differs or has none.
func TestFilterGraph_SyncDownmixInfoAt(t *testing.T) {
	fg := downmixGraph(t, nil, downmixSpec)

	for i, step := range []struct {
		name    string
		info    *DownmixInfo
		rebuilt bool
		gain    float64
	}{
		{"first frame with information", &plainLevels, true, 0.25},
		{"the same information", &plainLevels, false, 0.25},
		{"other information", &otherLevels, true, 0.5},
		{"no information", nil, true, math.Sqrt2 / 2},
		{"still none", nil, false, math.Sqrt2 / 2},
	} {
		in := centreFrame(t, 0.5, step.info)
		rebuilt, err := fg.SyncDownmixInfoAt(0, in)
		if err != nil {
			t.Fatalf("step %d (%s): %v", i, step.name, err)
		}
		if rebuilt != step.rebuilt {
			t.Errorf("step %d (%s): rebuilt = %v, want %v", i, step.name, rebuilt, step.rebuilt)
		}
		got, ok := fg.InputDownmixInfo(0)
		if ok != (step.info != nil) || (ok && got != *step.info) {
			t.Errorf("step %d (%s): input has %+v, %v", i, step.name, got, ok)
		}
		if gain := mixCentre(t, fg, in); !nearGain(gain, step.gain) {
			t.Errorf("step %d (%s): centre gain %v, want %v", i, step.name, gain, step.gain)
		}
		in.Close()
		if got := fg.OutputChannelLayout(0); got != "stereo" {
			t.Errorf("step %d (%s): output layout %q after the sync", i, step.name, got)
		}
	}

	// Nothing to do for an input that is not there, or no frame.
	if rebuilt, err := fg.SyncDownmixInfoAt(1, nil); rebuilt || err != nil {
		t.Errorf("SyncDownmixInfoAt(1, nil) = %v, %v", rebuilt, err)
	}
	if rebuilt, err := fg.SyncDownmixInfoAt(0, nil); rebuilt || err != nil {
		t.Errorf("SyncDownmixInfoAt(0, nil) = %v, %v", rebuilt, err)
	}
}

// Two inputs, each mixed down on its own. One call takes the first frame of
// each, so the graph is set up once with both.
func TestFilterGraph_SyncDownmixInfoSeveralInputs(t *testing.T) {
	pad := func(label string) FilterPadConfig {
		return FilterPadConfig{Label: label, MediaType: MediaTypeAudio,
			SampleFmt: SampleFmtFLTP, SampleRate: layoutTestRate, ChannelLayout: "5.1(side)",
			TBNum: 1, TBDen: layoutTestRate}
	}
	fg, err := NewComplexFilterGraph(ComplexFilterGraphConfig{
		Inputs: []FilterPadConfig{pad("in0"), pad("in1")},
		Outputs: []FilterOutputConfig{
			{Label: "out0", MediaType: MediaTypeAudio}, {Label: "out1", MediaType: MediaTypeAudio}},
		FilterSpec: "[in0]" + downmixSpec + "[out0];[in1]" + downmixSpec + "[out1]",
	})
	if err != nil {
		t.Fatalf("NewComplexFilterGraph: %v", err)
	}
	defer fg.Close()

	none := centreFrame(t, 0.5, nil)
	defer none.Close()
	some := centreFrame(t, 0.5, &plainLevels)
	defer some.Close()

	rebuilt, err := fg.SyncDownmixInfo([]*Frame{none, some})
	if err != nil || !rebuilt {
		t.Fatalf("SyncDownmixInfo = %v, %v; want true", rebuilt, err)
	}
	if _, ok := fg.InputDownmixInfo(0); ok {
		t.Error("input 0 was given downmix information its frame does not carry")
	}
	if got, ok := fg.InputDownmixInfo(1); !ok || got != plainLevels {
		t.Errorf("input 1 has %+v, %v; want %+v", got, ok, plainLevels)
	}
	if err := fg.PushFrameAt(0, none); err != nil {
		t.Fatalf("PushFrameAt(0): %v", err)
	}
	if err := fg.PushFrameAt(1, some); err != nil {
		t.Fatalf("PushFrameAt(1): %v", err)
	}
	if l, _ := pullStereo(t, fg, 0); !nearGain(float64(l)/0.5, math.Sqrt2/2) {
		t.Errorf("input 0: centre gain %v, want 1/sqrt(2)", float64(l)/0.5)
	}
	if l, _ := pullStereo(t, fg, 1); !nearGain(float64(l)/0.5, 0.25) {
		t.Errorf("input 1: centre gain %v, want 0.25", float64(l)/0.5)
	}

	// A second call with the same frames, and one with no frames, do nothing.
	for _, frames := range [][]*Frame{{none, some}, {nil, nil}, nil} {
		if rebuilt, err := fg.SyncDownmixInfo(frames); rebuilt || err != nil {
			t.Errorf("SyncDownmixInfo(%d frames) = %v, %v; want false", len(frames), rebuilt, err)
		}
	}
}

// A command sent to the graph still holds after the graph is set up again.
func TestFilterGraph_SyncDownmixInfoKeepsCommands(t *testing.T) {
	fg := downmixGraph(t, nil, "volume@v=1.0,"+downmixSpec)
	if err := fg.SendCommand("volume@v", "volume", "0.1"); err != nil {
		t.Fatalf("SendCommand: %v", err)
	}
	if err := fg.SendCommand("volume@v", "volume", "0.5"); err != nil {
		t.Fatalf("SendCommand: %v", err)
	}

	in := centreFrame(t, 0.5, &plainLevels)
	defer in.Close()
	if rebuilt, err := fg.SyncDownmixInfoAt(0, in); err != nil || !rebuilt {
		t.Fatalf("SyncDownmixInfoAt = %v, %v; want true", rebuilt, err)
	}
	// 0.5 from the last volume command, 0.25 from the centre mix level.
	if got := mixCentre(t, fg, in); !nearGain(got, 0.5*0.25) {
		t.Errorf("centre gain %v, want %v", got, 0.5*0.25)
	}
}

// A video graph and a graph with no inputs have no downmix information to
// sync.
func TestFilterGraph_SyncDownmixInfoNotAudio(t *testing.T) {
	fg, err := NewVideoFilterGraph(VideoFilterGraphConfig{
		Width: 16, Height: 16, PixFmt: PixFmtByName("yuv420p"),
		TBNum: 1, TBDen: 25, SARNum: 1, SARDen: 1, FilterSpec: "null",
	})
	if err != nil {
		t.Fatalf("NewVideoFilterGraph: %v", err)
	}
	defer fg.Close()
	in := centreFrame(t, 0.5, &plainLevels)
	defer in.Close()
	if rebuilt, err := fg.SyncDownmixInfoAt(0, in); rebuilt || err != nil {
		t.Errorf("SyncDownmixInfoAt on a video graph = %v, %v", rebuilt, err)
	}
	if rebuilt, err := fg.SyncDownmixInfo([]*Frame{in}); rebuilt || err != nil {
		t.Errorf("SyncDownmixInfo on a video graph = %v, %v", rebuilt, err)
	}
	if _, ok := fg.InputDownmixInfo(0); ok {
		t.Error("a video graph reports downmix information")
	}
}

// The thread counters and SendCommand are called from other goroutines
// than the one filtering. They must be safe while the graph is replaced.
func TestFilterGraph_SyncDownmixInfoWhileRead(t *testing.T) {
	fg := downmixGraph(t, nil, "volume@v=1.0,"+downmixSpec)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				fg.ThreadsBusy()
				fg.ThreadCount()
				if err := fg.SendCommand("volume@v", "volume", "1.0"); err != nil {
					t.Errorf("SendCommand: %v", err)
					return
				}
			}
		}
	}()

	infos := []*DownmixInfo{&plainLevels, &otherLevels, nil}
	for i := 0; i < 60; i++ {
		in := centreFrame(t, 0.5, infos[i%len(infos)])
		if rebuilt, err := fg.SyncDownmixInfoAt(0, in); err != nil || !rebuilt {
			t.Fatalf("round %d: SyncDownmixInfoAt = %v, %v; want true", i, rebuilt, err)
		}
		in.Close()
	}
	close(stop)
	wg.Wait()
}

// The graph says what downmix information its output carries: an input's,
// unless a filter between removed it, as the one that mixes down does.
// StampDownmixInfo puts it on a frame that came out without any.
func TestFilterGraph_OutputDownmixInfo(t *testing.T) {
	passing := downmixGraph(t, &plainLevels, "anull")
	if got, ok := passing.OutputDownmixInfo(0); !ok || got != plainLevels {
		t.Errorf("anull: output has %+v, %v; want %+v", got, ok, plainLevels)
	}
	if _, ok := passing.OutputDownmixInfo(1); ok {
		t.Error("a sink that is not there has downmix information")
	}

	bare := centreFrame(t, 0.5, nil)
	defer bare.Close()
	if err := passing.StampDownmixInfo(0, bare); err != nil {
		t.Fatalf("StampDownmixInfo: %v", err)
	}
	if got, ok := bare.DownmixInfo(); !ok || got != plainLevels {
		t.Errorf("a frame with none was stamped %+v, %v; want %+v", got, ok, plainLevels)
	}
	own := centreFrame(t, 0.5, &otherLevels)
	defer own.Close()
	if err := passing.StampDownmixInfo(0, own); err != nil {
		t.Fatalf("StampDownmixInfo: %v", err)
	}
	if got, _ := own.DownmixInfo(); got != otherLevels {
		t.Errorf("a frame with its own information was changed to %+v", got)
	}

	// After the sync the output follows the input's new information.
	if _, err := passing.SyncDownmixInfoAt(0, own); err != nil {
		t.Fatalf("SyncDownmixInfoAt: %v", err)
	}
	if got, ok := passing.OutputDownmixInfo(0); !ok || got != otherLevels {
		t.Errorf("after a sync: output has %+v, %v; want %+v", got, ok, otherLevels)
	}

	// Mixed down, the stream has no such channels left, and no information.
	mixed := downmixGraph(t, &plainLevels, downmixSpec)
	if got, ok := mixed.OutputDownmixInfo(0); ok {
		t.Errorf("after the mix: output still has %+v", got)
	}
	// A graph given none has none to pass along.
	none := downmixGraph(t, nil, "anull")
	if _, ok := none.OutputDownmixInfo(0); ok {
		t.Error("a graph given no downmix information reports some on its output")
	}
	untouched := centreFrame(t, 0.5, nil)
	defer untouched.Close()
	if err := none.StampDownmixInfo(0, untouched); err != nil {
		t.Fatalf("StampDownmixInfo: %v", err)
	}
	if _, ok := untouched.DownmixInfo(); ok {
		t.Error("a frame was stamped by a graph that has no downmix information")
	}
}

// A closed graph stays closed: a sync does not make a new one in its place.
// It reports that nothing was set up, with the error.
func TestFilterGraph_SyncDownmixInfoAfterClose(t *testing.T) {
	in := centreFrame(t, 0.5, &plainLevels)
	defer in.Close()

	one := downmixGraph(t, nil, downmixSpec)
	one.Close()
	if rebuilt, err := one.SyncDownmixInfoAt(0, in); rebuilt || err == nil {
		t.Errorf("SyncDownmixInfoAt on a closed graph = %v, %v; want false and an error", rebuilt, err)
	}
	if n := one.NumInputs(); n != 0 {
		t.Errorf("the closed graph has %d inputs again", n)
	}
	if _, ok := one.InputDownmixInfo(0); ok {
		t.Error("the closed graph took the frame's downmix information")
	}

	several := downmixGraph(t, nil, downmixSpec)
	several.Close()
	if rebuilt, err := several.SyncDownmixInfo([]*Frame{in}); rebuilt || err == nil {
		t.Errorf("SyncDownmixInfo on a closed graph = %v, %v; want false and an error", rebuilt, err)
	}
	if n := several.NumInputs(); n != 0 {
		t.Errorf("the closed graph has %d inputs again", n)
	}
}
