// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package ffcli

import (
	"testing"
)

func TestParse_RawVideoInputTypedFields(t *testing.T) {
	cfg, err := Parse(`ffmpeg -f rawvideo -pix_fmt yuv420p -s 320x240 -framerate 30 -i in.yuv out.mp4`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(cfg.Inputs) != 1 {
		t.Fatalf("want 1 input, got %d", len(cfg.Inputs))
	}
	in := cfg.Inputs[0]
	if in.Kind != "raw" {
		t.Errorf("kind = %q, want \"raw\"", in.Kind)
	}
	if in.Format != "rawvideo" {
		t.Errorf("format = %q, want \"rawvideo\"", in.Format)
	}
	if in.PixelFormat != "yuv420p" {
		t.Errorf("pixel_format = %q", in.PixelFormat)
	}
	if in.VideoSize != "320x240" {
		t.Errorf("video_size = %q", in.VideoSize)
	}
	if in.FrameRate != 30 {
		t.Errorf("framerate = %g", in.FrameRate)
	}
	if len(in.Options) != 0 {
		t.Errorf("Options should be drained: %#v", in.Options)
	}
}

func TestParse_RawAudioInputTypedFields(t *testing.T) {
	cfg, err := Parse(`ffmpeg -f s16le -ar 48000 -ac 2 -i in.pcm out.wav`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	in := cfg.Inputs[0]
	if in.Kind != "raw" || in.Format != "s16le" {
		t.Errorf("kind/format = %q/%q", in.Kind, in.Format)
	}
	if in.SampleRate != 48000 {
		t.Errorf("sample_rate = %d", in.SampleRate)
	}
	if in.Channels != 2 {
		t.Errorf("channels = %d", in.Channels)
	}
}

func TestParse_ForceFormatInput(t *testing.T) {
	cfg, err := Parse(`ffmpeg -f mpegts -i udp://239.0.0.1:1234 out.mp4`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	in := cfg.Inputs[0]
	if in.Format != "mpegts" {
		t.Errorf("format = %q", in.Format)
	}
	if in.Kind != "" {
		t.Errorf("kind should remain empty for non-raw force-format, got %q", in.Kind)
	}
}

func TestParse_ProtocolWhitelistAndQueue(t *testing.T) {
	cfg, err := Parse(`ffmpeg -protocol_whitelist file,http,https -thread_queue_size 1024 -i playlist.m3u8 out.mp4`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	in := cfg.Inputs[0]
	if got := in.ProtocolWhitelist; len(got) != 3 || got[0] != "file" || got[1] != "http" || got[2] != "https" {
		t.Errorf("protocol_whitelist = %#v", got)
	}
	if in.ThreadQueueSize != 1024 {
		t.Errorf("thread_queue_size = %d", in.ThreadQueueSize)
	}
}

func TestParse_AccurateSeekAndSeekTimestamp(t *testing.T) {
	cfg, err := Parse(`ffmpeg -noaccurate_seek -seek_timestamp -ss 5 -i in.ts out.mp4`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	in := cfg.Inputs[0]
	if in.AccurateSeek == nil || *in.AccurateSeek {
		t.Errorf("accurate_seek = %v, want false", in.AccurateSeek)
	}
	if !in.SeekTimestamp {
		t.Errorf("seek_timestamp not set")
	}
	if _, ok := in.Options["ss"]; !ok {
		t.Errorf("ss should remain in options for runtime: %#v", in.Options)
	}
}

func TestParse_PatternType(t *testing.T) {
	cfg, err := Parse(`ffmpeg -pattern_type glob -framerate 25 -i frames/*.png out.mp4`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	in := cfg.Inputs[0]
	if in.PatternType != "glob" {
		t.Errorf("pattern_type = %q", in.PatternType)
	}
	if in.FrameRate != 25 {
		t.Errorf("framerate = %g", in.FrameRate)
	}
}

func TestParse_OutputFlagsStillRouted(t *testing.T) {
	// -pix_fmt / -ar / -ac / -r between -i and the output URL must
	// still land on the encoder opts (output-side meaning), not on
	// the input.
	cfg, err := Parse(`ffmpeg -i in.mp4 -pix_fmt yuv420p -ar 44100 -ac 2 -r 30 out.mp4`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Inputs[0].PixelFormat != "" {
		t.Errorf("input pix should not be set: %q", cfg.Inputs[0].PixelFormat)
	}
	if cfg.Inputs[0].SampleRate != 0 {
		t.Errorf("input sample_rate should not be set: %d", cfg.Inputs[0].SampleRate)
	}
	out := cfg.Outputs[0]
	if v, ok := out.EncoderParamsVideo["pix_fmt"]; !ok || v != "yuv420p" {
		t.Errorf("pix_fmt missing on encoder: %#v", out.EncoderParamsVideo)
	}
	if v, ok := out.EncoderParamsAudio["ar"]; !ok || v != "44100" {
		t.Errorf("ar missing on encoder: %#v", out.EncoderParamsAudio)
	}
}

// `-channel_layout` (alias `-ch_layout`) and `-sample_fmt` on an output
// used to be lost: the first was taken for an unknown global option and the
// second dropped as an input-only flag. They are the audio encoder's.
func TestParse_OutputChannelLayoutAndSampleFmt(t *testing.T) {
	for _, flag := range []string{"-channel_layout", "-ch_layout"} {
		cfg, err := Parse(`ffmpeg -i in.wav ` + flag + ` stereo -sample_fmt s32 -c:a flac out.flac`)
		if err != nil {
			t.Fatalf("%s: Parse: %v", flag, err)
		}
		enc := cfg.Outputs[0].EncoderParamsAudio
		if v := enc["channel_layout"]; v != "stereo" {
			t.Errorf("%s: channel_layout on encoder = %#v, want stereo (%#v)", flag, v, enc)
		}
		if v := enc["sample_fmt"]; v != "s32" {
			t.Errorf("%s: sample_fmt on encoder = %#v, want s32 (%#v)", flag, v, enc)
		}
	}

	// Before `-i` they describe the input: the format has a field, the
	// layout has none, and neither reaches the encoder.
	cfg, err := Parse(`ffmpeg -f s16le -ar 48000 -ac 6 -channel_layout 5.1 -sample_fmt s16 -i in.pcm out.wav`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := cfg.Inputs[0].SampleFormat; got != "s16" {
		t.Errorf("input sample format = %q, want s16", got)
	}
	if _, ok := cfg.Inputs[0].Options["channel_layout"]; ok {
		t.Errorf("channel_layout left in the input options: %#v", cfg.Inputs[0].Options)
	}
	if enc := cfg.Outputs[0].EncoderParamsAudio; len(enc) != 0 {
		t.Errorf("input flags reached the encoder: %#v", enc)
	}

	// `-channel_layout:a:0` is one stream's.
	cfg, err = Parse(`ffmpeg -i in.wav -channel_layout:a:0 mono -c:a flac out.flac`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(cfg.Outputs[0].Streams) != 1 || cfg.Outputs[0].Streams[0].Encoder == nil ||
		cfg.Outputs[0].Streams[0].Encoder.Options["channel_layout"] != "mono" {
		t.Errorf("per-stream channel_layout not on the stream's encoder: %#v", cfg.Outputs[0].Streams)
	}
}
