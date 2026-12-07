// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package job

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MediaMolder/MediaMolder/av"
)

func TestAudioEncoderFormatSpec(t *testing.T) {
	for _, c := range []struct {
		name   string
		codec  string
		params map[string]any
		want   string
	}{
		// PCM lists its one sample format and takes any rate and layout.
		{"nothing asked", "pcm_s16le", nil, "aformat=sample_fmts=s16"},
		{"channels", "pcm_s16le", map[string]any{"ac": "2"},
			"aformat=sample_fmts=s16:channel_layouts=stereo"},
		{"channels as a JSON number", "pcm_s16le", map[string]any{"ac": float64(1)},
			"aformat=sample_fmts=s16:channel_layouts=mono"},
		{"rate", "pcm_s16le", map[string]any{"ar": "16000"},
			"aformat=sample_fmts=s16:sample_rates=16000"},
		{"rate and channels", "pcm_s16le", map[string]any{"ar": float64(44100), "ac": 6},
			"aformat=sample_fmts=s16:sample_rates=44100:channel_layouts=5.1"},
		{"layout", "pcm_s16le", map[string]any{"channel_layout": "5.1(side)"},
			"aformat=sample_fmts=s16:channel_layouts=5.1(side)"},
		{"layout as libavcodec spells the option", "pcm_s16le", map[string]any{"ch_layout": "quad"},
			"aformat=sample_fmts=s16:channel_layouts=quad"},
		{"a layout wins over a count", "pcm_s16le", map[string]any{"ac": "2", "channel_layout": "5.1"},
			"aformat=sample_fmts=s16:channel_layouts=5.1"},
		{"a layout that is only a count", "pcm_s16le", map[string]any{"channel_layout": "3C"},
			"aformat=sample_fmts=s16:channel_layouts=2.1"},
		{"a layout libavutil does not know is left for aformat to refuse", "pcm_s16le",
			map[string]any{"channel_layout": "nonsense"},
			"aformat=sample_fmts=s16:channel_layouts=nonsense"},
		{"sample format", "pcm_s16le", map[string]any{"sample_fmt": "s32"},
			"aformat=sample_fmts=s32"},
		{"values that ask for nothing", "pcm_s16le", map[string]any{"ac": "0", "ar": "", "sample_fmt": ""},
			"aformat=sample_fmts=s16"},
		{"an encoder this build does not have", "no_such_encoder", nil, ""},
		{"an encoder this build does not have, channels asked", "no_such_encoder", map[string]any{"ac": 2},
			"aformat=channel_layouts=stereo"},
	} {
		if got := audioEncoderFormatSpec(c.codec, c.params); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// An encoder that lists what it takes has its lists offered, and a channel
// count is resolved against its layouts before libavutil's default.
func TestAudioEncoderFormatSpec_EncoderLists(t *testing.T) {
	if !av.FindEncoder("ac3") {
		t.Skip("ac3 encoder not available")
	}
	spec := audioEncoderFormatSpec("ac3", nil)
	for _, want := range []string{"sample_fmts=fltp", "sample_rates=48000|44100|32000", "channel_layouts=mono|stereo|"} {
		if !strings.Contains(spec, want) {
			t.Errorf("ac3: %q lacks %q", spec, want)
		}
	}
	// ac3 lists 5.1(side) before 5.1; libavutil's default for six is 5.1.
	spec = audioEncoderFormatSpec("ac3", map[string]any{"ac": 6, "ar": 44100})
	for _, want := range []string{"sample_rates=44100:", "channel_layouts=5.1(side)"} {
		if !strings.Contains(spec, want) {
			t.Errorf("ac3, six channels at 44100: %q lacks %q", spec, want)
		}
	}
	if strings.Contains(spec, "|") && !strings.Contains(spec, "sample_fmts=") {
		t.Errorf("ac3, six channels at 44100: %q offers a list for something asked for", spec)
	}
	// A count the encoder has no layout for falls back to the default.
	if spec = audioEncoderFormatSpec("ac3", map[string]any{"ac": 8}); !strings.HasSuffix(spec, "channel_layouts=7.1") {
		t.Errorf("ac3, eight channels: %q, want the default layout 7.1", spec)
	}
}

// audioFileInfo returns the first audio stream of a file and the number of
// samples it decodes to.
func audioFileInfo(t *testing.T, path string) (av.StreamInfo, int) {
	t.Helper()
	input, err := av.OpenInput(path, nil)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	streams, err := input.AllStreams()
	input.Close()
	if err != nil {
		t.Fatalf("AllStreams: %v", err)
	}
	var info av.StreamInfo
	found := false
	for _, s := range streams {
		if s.Type == av.MediaTypeAudio {
			info, found = s, true
			break
		}
	}
	if !found {
		t.Fatalf("%s: no audio stream", path)
	}
	samples := 0
	decodeAudio(t, path, "", 0, func(f *av.Frame) { samples += f.NbSamples() })
	return info, samples
}

const fixtureAudioInput = `"inputs": [{"id":"in0","url":"../av/testdata/eac3_51_ltrt.eac3","format":"eac3",
	"streams":[{"input_index":0,"type":"audio","track":0}]}]`

// A channel count or layout asked of an encoder only relabelled the stream:
// the six channels were written out under a two-channel header. The ffmpeg
// program converts, and mixes down with the stream's own levels; the
// reference is av.Resampler given those levels, the same bytes as the
// program's.
func TestAudioEncoder_ChannelsAskedFor(t *testing.T) {
	want := resampledStereo(t, true)
	if len(want) == 0 {
		t.Fatal("no reference samples")
	}
	const direct = `"graph": {"nodes": [], "edges": [{"from":"in0:a:0","to":"out:a","type":"audio"}]}`

	for name, c := range map[string]struct{ graph, output string }{
		"ac": {direct, `"codec_audio":"pcm_s16le","encoder_params_audio":{"ac":"2"}`},

		"channel_layout": {direct, `"codec_audio":"pcm_s16le","encoder_params_audio":{"channel_layout":"stereo"}`},

		"ac on one stream": {direct, `"codec_audio":"pcm_s16le",
			"streams":[{"type":"a","index":0,"encoder":{"options":{"ac":"2"}}}]`},

		"ac after a filter": {`"graph": {"nodes": [
				{"id":"vol","type":"filter","filter":"volume","params":{"volume":"1.0"}}],
			"edges": [
				{"from":"in0:a:0","to":"vol:default","type":"audio"},
				{"from":"vol:default","to":"out:a","type":"audio"}]}`,
			`"codec_audio":"pcm_s16le","encoder_params_audio":{"ac":2}`},

		"ac on an encoder node": {`"graph": {"nodes": [
				{"id":"enc","type":"encoder","params":{"codec":"pcm_s16le","ac":2}}],
			"edges": [
				{"from":"in0:a:0","to":"enc:default","type":"audio"},
				{"from":"enc:default","to":"out:a","type":"audio"}]}`, ``},
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.ToSlash(filepath.Join(t.TempDir(), "out.wav"))
			output := fmt.Sprintf(`"id":"out","url":%q`, out)
			if c.output != "" {
				output += "," + c.output
			}
			mustRunJob(t, fmt.Sprintf(`{"schema_version":"1.1", %s, %s, "outputs": [{%s}]}`,
				fixtureAudioInput, c.graph, output))

			info, _ := audioFileInfo(t, out)
			if info.Channels != 2 {
				t.Fatalf("output has %d channels, want 2", info.Channels)
			}
			if got := wavSamples(t, out); !bytes.Equal(got, want) {
				t.Errorf("the output is not the stream mixed down with its own levels: %d bytes, want %d", len(got), len(want))
			}
		})
	}
}

// A sample rate asked of an encoder only relabelled the stream too: the
// output said 16 kHz and held every 48 kHz sample.
func TestAudioEncoder_SampleRateAskedFor(t *testing.T) {
	_, inSamples := audioFileInfo(t, downmixFixture)
	if inSamples == 0 {
		t.Fatal("no samples in the fixture")
	}
	out := filepath.ToSlash(filepath.Join(t.TempDir(), "out.wav"))
	mustRunJob(t, fmt.Sprintf(`{"schema_version":"1.1", %s,
		"graph": {"nodes": [], "edges": [{"from":"in0:a:0","to":"out:a","type":"audio"}]},
		"outputs": [{"id":"out","url":%q,"codec_audio":"pcm_s16le","encoder_params_audio":{"ar":"16000"}}]}`,
		fixtureAudioInput, out))

	info, samples := audioFileInfo(t, out)
	if info.SampleRate != 16000 {
		t.Errorf("output rate %d, want 16000", info.SampleRate)
	}
	if info.Channels != 6 || info.ChannelLayout != "5.1(side)" {
		t.Errorf("output has %d channels in %q, want the source's 6 in 5.1(side)", info.Channels, info.ChannelLayout)
	}
	// A third of the samples, give or take the resampler's edges.
	if want := inSamples / 3; samples < want-64 || samples > want+64 {
		t.Errorf("output has %d samples for %d at 48 kHz, want about %d", samples, inSamples, want)
	}
}

// With nothing asked for, the audio is still conformed to what the encoder
// takes, as the ffmpeg program does: MP2 takes one or two channels, so the
// 5.1 source is mixed down where the encoder used to refuse to open. Its
// frames hold 1152 samples and the decoder's 1536, so this also covers the
// frame size, which now comes from the encoder.
func TestAudioEncoder_ConformsToWhatTheEncoderTakes(t *testing.T) {
	if !av.FindEncoder("mp2") {
		t.Skip("mp2 encoder not available")
	}
	_, inSamples := audioFileInfo(t, downmixFixture)
	for name, params := range map[string]string{
		"nothing asked": ``,
		"rate asked":    `,"encoder_params_audio":{"ar":"32000"}`,
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.ToSlash(filepath.Join(t.TempDir(), "out.mp2"))
			mustRunJob(t, fmt.Sprintf(`{"schema_version":"1.1", %s,
				"graph": {"nodes": [], "edges": [{"from":"in0:a:0","to":"out:a","type":"audio"}]},
				"outputs": [{"id":"out","url":%q,"codec_audio":"mp2"%s}]}`,
				fixtureAudioInput, out, params))

			rate := 48000
			if params != "" {
				rate = 32000
			}
			info, samples := audioFileInfo(t, out)
			if info.Channels != 2 || info.SampleRate != rate {
				t.Errorf("output is %d channels at %d Hz, want 2 at %d", info.Channels, info.SampleRate, rate)
			}
			// Whole frames of 1152, within two frames of the input's length.
			want := inSamples * rate / 48000
			if samples%1152 != 0 || samples < want-2*1152 || samples > want+2*1152 {
				t.Errorf("output has %d samples, want whole 1152-sample frames near %d", samples, want)
			}
		})
	}
}
