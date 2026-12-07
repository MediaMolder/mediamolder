// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package job

import (
	"bytes"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/MediaMolder/MediaMolder/av"
)

// The E-AC-3 fixture is 5.1(side) and asks for an Lt/Rt downmix with its
// own levels, 0.5 for centre and surround; its decoder puts them on every
// frame. The stereo fixture's second audio stream is two-channel AAC.
const (
	downmixFixture       = "../av/testdata/eac3_51_ltrt.eac3"
	downmixFixtureFormat = "eac3"
	stereoFixture        = "../av/testdata/audio_mono_default_then_stereo.mp4"
)

// decodeAudio decodes the track-th audio stream of a file and calls fn with
// each frame.
func decodeAudio(t *testing.T, path, format string, track int, fn func(*av.Frame)) {
	t.Helper()
	input, err := av.OpenInputWithFormat(path, format, nil)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer input.Close()
	streams, err := input.AllStreams()
	if err != nil {
		t.Fatalf("AllStreams: %v", err)
	}
	stream := -1
	for _, s := range streams {
		if s.Type != av.MediaTypeAudio {
			continue
		}
		if track == 0 {
			stream = s.Index
			break
		}
		track--
	}
	if stream < 0 {
		t.Fatalf("%s: no such audio stream", path)
	}
	dec, err := av.OpenDecoder(input, stream)
	if err != nil {
		t.Fatalf("OpenDecoder: %v", err)
	}
	defer dec.Close()
	pkt, _ := av.AllocPacket()
	defer pkt.Close()
	frame, _ := av.AllocFrame()
	defer frame.Close()
	drain := func() {
		for {
			if err := dec.ReceiveFrame(frame); err != nil {
				if av.IsEAgain(err) || av.IsEOF(err) {
					return
				}
				t.Fatalf("ReceiveFrame: %v", err)
			}
			fn(frame)
			frame.Unref()
		}
	}
	for {
		pkt.Unref()
		if err := input.ReadPacket(pkt); err != nil {
			if av.IsEOF(err) {
				break
			}
			t.Fatalf("ReadPacket: %v", err)
		}
		if pkt.StreamIndex() != stream {
			continue
		}
		if err := dec.SendPacket(pkt); err != nil {
			t.Fatalf("SendPacket: %v", err)
		}
		drain()
	}
	dec.Flush()
	drain()
}

// wavSamples returns the interleaved 16-bit samples of a WAV file.
func wavSamples(t *testing.T, path string) []byte {
	t.Helper()
	var raw []byte
	decodeAudio(t, path, "", 0, func(f *av.Frame) {
		raw = append(raw, f.SamplePlane(0)...)
	})
	return raw
}

// resampledStereo decodes the 5.1 fixture and mixes it to 16-bit stereo
// with av.Resampler, with the mix levels its frames carry or with
// libswresample's own.
func resampledStereo(t *testing.T, frameLevels bool) []byte {
	t.Helper()
	s16 := av.SampleFormatFromName("s16")
	var rs *av.Resampler
	var raw []byte
	rate := 0
	take := func(in *av.Frame) bool {
		out, err := av.AllocFrame()
		if err != nil {
			t.Fatalf("AllocFrame: %v", err)
		}
		defer out.Close()
		out.SetAudioParams(s16, 2, rate)
		if in != nil {
			err = rs.ConvertFrame(out, in)
		} else {
			err = rs.Flush(out)
		}
		if err != nil || out.NbSamples() == 0 {
			if in != nil {
				t.Fatalf("ConvertFrame: %v", err)
			}
			return false
		}
		raw = append(raw, out.SamplePlane(0)...)
		return true
	}
	decodeAudio(t, downmixFixture, downmixFixtureFormat, 0, func(f *av.Frame) {
		if rs == nil {
			rate = f.SampleRate()
			opts := av.ResamplerOptions{
				InSampleRate: rate, InSampleFmt: f.SampleFmt(), InChannelLayout: f.ChannelLayout(),
				OutSampleRate: rate, OutSampleFmt: s16, OutChannels: 2,
			}
			di, ok := f.DownmixInfo()
			if !ok {
				t.Fatal("the fixture's frames carry no downmix information")
			}
			if frameLevels {
				opts.MixLevels = di.MixLevels()
			}
			var err error
			if rs, err = av.NewResampler(opts); err != nil {
				t.Fatalf("NewResampler: %v", err)
			}
		}
		take(f)
	})
	if rs == nil {
		t.Fatal("no frames decoded")
	}
	for take(nil) {
	}
	rs.Close()
	return raw
}

// A filter that mixes a stream down used libswresample's default levels,
// because its graph is made before the first frame and the levels come
// with the frames. The ffmpeg program mixes with the stream's own. The
// reference is av.Resampler given the frame's levels, which is the same
// bytes as the program's.
func TestAudioFilter_DownmixUsesTheStreamsLevels(t *testing.T) {
	want := resampledStereo(t, true)
	defaults := resampledStereo(t, false)
	if len(want) == 0 || bytes.Equal(want, defaults) {
		t.Fatal("fixture: the stream's levels and the default levels give the same mix")
	}

	for name, nodes := range map[string]string{
		"one filter": `
			{"id":"mix","type":"filter","filter":"aformat",
			 "params":{"sample_fmts":"s16","channel_layouts":"stereo"}}],
			"edges": [
			{"from":"in0:a:0","to":"mix:default","type":"audio"},
			{"from":"mix:default","to":"out:a","type":"audio"}]`,

		// The frames keep the levels through a filter that passes them on.
		"a filter before the mix": `
			{"id":"vol","type":"filter","filter":"volume","params":{"volume":"1.0"}},
			{"id":"mix","type":"filter","filter":"aformat",
			 "params":{"sample_fmts":"s16","channel_layouts":"stereo"}}],
			"edges": [
			{"from":"in0:a:0","to":"vol:default","type":"audio"},
			{"from":"vol:default","to":"mix:default","type":"audio"},
			{"from":"mix:default","to":"out:a","type":"audio"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.ToSlash(filepath.Join(t.TempDir(), "out.wav"))
			mustRunJob(t, fmt.Sprintf(`{
				"schema_version": "1.1",
				"inputs": [{"id":"in0","url":%q,"format":%q,
					"streams":[{"input_index":0,"type":"audio","track":0}]}],
				"graph": {"nodes": [%s},
				"outputs": [{"id":"out","url":%q,"codec_audio":"pcm_s16le"}]
			}`, downmixFixture, downmixFixtureFormat, nodes, out))

			got := wavSamples(t, out)
			switch {
			case bytes.Equal(got, want):
			case bytes.Equal(got, defaults):
				t.Errorf("the mix used libswresample's default levels, not the stream's")
			default:
				t.Errorf("the mix is neither the stream's levels nor the defaults: %d bytes, want %d", len(got), len(want))
			}
		})
	}
}

type amixClip struct {
	path, format string
	track        int
	frames       []*av.Frame
}

// amixReference runs the clips through one filter graph whose inputs are
// given their streams' downmix information from the start, or none.
func amixReference(t *testing.T, clips []*amixClip, spec string, frameLevels bool) []byte {
	t.Helper()
	pads := make([]av.FilterPadConfig, len(clips))
	for i, c := range clips {
		decodeAudio(t, c.path, c.format, c.track, func(f *av.Frame) {
			ref, err := f.Clone()
			if err != nil {
				t.Fatalf("Clone: %v", err)
			}
			c.frames = append(c.frames, ref)
		})
		if len(c.frames) == 0 {
			t.Fatalf("%s: no frames", c.path)
		}
		first := c.frames[0]
		pads[i] = av.FilterPadConfig{
			Label: fmt.Sprintf("in%d", i), MediaType: av.MediaTypeAudio,
			SampleFmt: first.SampleFmt(), SampleRate: first.SampleRate(),
			ChannelLayout: first.ChannelLayout(), TBNum: 1, TBDen: first.SampleRate(),
		}
		if di, ok := first.DownmixInfo(); ok && frameLevels {
			pads[i].DownmixInfo = &di
		}
	}
	defer func() {
		for _, c := range clips {
			for _, f := range c.frames {
				f.Close()
			}
			c.frames = nil
		}
	}()

	fg, err := av.NewComplexFilterGraph(av.ComplexFilterGraphConfig{
		Inputs:     pads,
		Outputs:    []av.FilterOutputConfig{{Label: "out0", MediaType: av.MediaTypeAudio}},
		FilterSpec: spec,
	})
	if err != nil {
		t.Fatalf("NewComplexFilterGraph: %v", err)
	}
	defer fg.Close()

	var raw []byte
	pull := func() {
		out, _ := av.AllocFrame()
		defer out.Close()
		for {
			if err := fg.PullFrameAt(0, out); err != nil {
				if av.IsEAgain(err) || av.IsEOF(err) {
					return
				}
				t.Fatalf("PullFrameAt: %v", err)
			}
			raw = append(raw, out.SamplePlane(0)...)
			out.Unref()
		}
	}
	for i, c := range clips {
		for _, f := range c.frames {
			if err := fg.PushFrameAt(i, f); err != nil {
				t.Fatalf("PushFrameAt(%d): %v", i, err)
			}
			pull()
		}
	}
	for i := range clips {
		if err := fg.FlushAt(i); err != nil && !av.IsEOF(err) {
			t.Fatalf("FlushAt(%d): %v", i, err)
		}
		pull()
	}
	return raw
}

// A filter with several inputs: amix takes the layout of its first input,
// stereo here, and libavfilter mixes the 5.1 input down to it inside the
// same graph. The 5.1 stream's first frame arrives after frames of the
// stereo one. None of those may be lost when the graph is set up for the
// levels, and the mix must use them.
func TestAudioFilter_DownmixInAFilterWithSeveralInputs(t *testing.T) {
	clips := []*amixClip{
		{path: stereoFixture, track: 1},
		{path: downmixFixture, format: downmixFixtureFormat},
	}
	const spec = "[in0][in1]amix=inputs=2,aformat=sample_fmts=s16[out0]"
	want := amixReference(t, clips, spec, true)
	defaults := amixReference(t, clips, spec, false)
	if len(want) == 0 || bytes.Equal(want, defaults) {
		t.Fatal("fixture: the stream's levels and the default levels give the same mix")
	}

	out := filepath.ToSlash(filepath.Join(t.TempDir(), "out.wav"))
	mustRunJob(t, fmt.Sprintf(`{
		"schema_version": "1.1",
		"inputs": [
			{"id":"in0","url":%q,"streams":[{"input_index":0,"type":"audio","track":1}]},
			{"id":"in1","url":%q,"format":%q,"streams":[{"input_index":0,"type":"audio","track":0}]}],
		"graph": {"nodes": [
			{"id":"mix","type":"filter","filter":"amix","params":{"inputs":"2"}},
			{"id":"fmt","type":"filter","filter":"aformat","params":{"sample_fmts":"s16"}}],
			"edges": [
			{"from":"in0:a:1","to":"mix:0","type":"audio"},
			{"from":"in1:a:0","to":"mix:1","type":"audio"},
			{"from":"mix:default","to":"fmt:default","type":"audio"},
			{"from":"fmt:default","to":"out:a","type":"audio"}]},
		"outputs": [{"id":"out","url":%q,"codec_audio":"pcm_s16le"}]
	}`, stereoFixture, downmixFixture, downmixFixtureFormat, out))

	got := wavSamples(t, out)
	switch {
	case bytes.Equal(got, want):
	case bytes.Equal(got, defaults):
		t.Errorf("the mix used libswresample's default levels, not the stream's")
	default:
		t.Errorf("the mix is neither the stream's levels nor the defaults: %d bytes, want %d", len(got), len(want))
	}
}

// amix makes its output frames without its inputs' properties, so the
// frames of a 5.1 mix carry no downmix information, but the graph still
// says the stream has its first input's. A filter after it that mixes down
// must use those levels, as a later filter in one libavfilter graph does.
func TestAudioFilter_DownmixAfterAFilterThatDropsTheLevels(t *testing.T) {
	clips := []*amixClip{
		{path: downmixFixture, format: downmixFixtureFormat},
		{path: downmixFixture, format: downmixFixtureFormat},
	}
	const spec = "[in0][in1]amix=inputs=2,aformat=sample_fmts=s16:channel_layouts=stereo[out0]"
	want := amixReference(t, clips, spec, true)
	defaults := amixReference(t, clips, spec, false)
	if len(want) == 0 || bytes.Equal(want, defaults) {
		t.Fatal("fixture: the stream's levels and the default levels give the same mix")
	}

	out := filepath.ToSlash(filepath.Join(t.TempDir(), "out.wav"))
	mustRunJob(t, fmt.Sprintf(`{
		"schema_version": "1.1",
		"inputs": [
			{"id":"in0","url":%q,"format":%q,"streams":[{"input_index":0,"type":"audio","track":0}]},
			{"id":"in1","url":%q,"format":%q,"streams":[{"input_index":0,"type":"audio","track":0}]}],
		"graph": {"nodes": [
			{"id":"mix","type":"filter","filter":"amix","params":{"inputs":"2"}},
			{"id":"fmt","type":"filter","filter":"aformat",
			 "params":{"sample_fmts":"s16","channel_layouts":"stereo"}}],
			"edges": [
			{"from":"in0:a:0","to":"mix:0","type":"audio"},
			{"from":"in1:a:0","to":"mix:1","type":"audio"},
			{"from":"mix:default","to":"fmt:default","type":"audio"},
			{"from":"fmt:default","to":"out:a","type":"audio"}]},
		"outputs": [{"id":"out","url":%q,"codec_audio":"pcm_s16le"}]
	}`, downmixFixture, downmixFixtureFormat, downmixFixture, downmixFixtureFormat, out))

	got := wavSamples(t, out)
	switch {
	case bytes.Equal(got, want):
	case bytes.Equal(got, defaults):
		t.Errorf("the mix used libswresample's default levels, not the stream's")
	default:
		t.Errorf("the mix is neither the stream's levels nor the defaults: %d bytes, want %d", len(got), len(want))
	}
}
