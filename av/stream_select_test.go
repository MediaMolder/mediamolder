// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import "testing"

func TestStreamInfo_Disposition(t *testing.T) {
	// One video stream and two mono AAC streams; ffprobe reports the
	// default disposition on the video and the first audio stream only.
	input, err := OpenInput("../testdata/two_audio_tracks.mp4", nil)
	if err != nil {
		t.Skip("testdata/two_audio_tracks.mp4 not available:", err)
	}
	defer input.Close()
	streams, err := input.AllStreams()
	if err != nil {
		t.Fatalf("AllStreams: %v", err)
	}
	want := []bool{true, true, false}
	if len(streams) != len(want) {
		t.Fatalf("%d streams, want %d", len(streams), len(want))
	}
	for i, si := range streams {
		if got := si.Disposition&DispositionDefault != 0; got != want[i] {
			t.Errorf("stream %d (%s): default = %v, want %v (disposition %#x)", i, si.Type, got, want[i], si.Disposition)
		}
		if si.Disposition&DispositionAttachedPic != 0 {
			t.Errorf("stream %d: flagged as an attached picture", i)
		}
	}
}

// The fixture has a mono stream with the default disposition, then a stereo
// stream without it. The ffmpeg program maps the first; a rule that only
// counts channels takes the second. Made with:
//
//	ffmpeg -f lavfi -i sine=frequency=440:duration=0.3:sample_rate=16000 \
//	       -f lavfi -i sine=frequency=880:duration=0.3:sample_rate=16000 \
//	       -map 0:a -map 1:a -c:a aac -b:a 24k -ac:a:0 1 -ac:a:1 2 \
//	       -disposition:a:0 default -disposition:a:1 0 <file>
func TestAutoAudioStream_PrefersDefaultToMoreChannels(t *testing.T) {
	input, err := OpenInput("testdata/audio_mono_default_then_stereo.mp4", nil)
	if err != nil {
		t.Fatalf("OpenInput: %v", err)
	}
	defer input.Close()
	streams, err := input.AllStreams()
	if err != nil {
		t.Fatalf("AllStreams: %v", err)
	}
	if len(streams) != 2 || streams[0].Channels != 1 || streams[1].Channels != 2 {
		t.Fatalf("fixture changed: %+v", streams)
	}
	if streams[0].Disposition&DispositionDefault == 0 || streams[1].Disposition&DispositionDefault != 0 {
		t.Fatalf("fixture dispositions: %#x, %#x; want default on the first only", streams[0].Disposition, streams[1].Disposition)
	}
	if got, ok := input.AutoAudioStream(); !ok || got != 0 {
		t.Errorf("AutoAudioStream() = %d, %v; want 0, true", got, ok)
	}
}

func TestAutoAudioStream_SkipsVideo(t *testing.T) {
	input, err := OpenInput("../testdata/two_audio_tracks.mp4", nil)
	if err != nil {
		t.Skip("testdata/two_audio_tracks.mp4 not available:", err)
	}
	defer input.Close()
	// Stream 0 is video with the default disposition; stream 1 is the
	// default audio stream.
	if got, ok := input.AutoAudioStream(); !ok || got != 1 {
		t.Errorf("AutoAudioStream() = %d, %v; want 1, true", got, ok)
	}
}

func TestAutoAudioStream_NoAudio(t *testing.T) {
	input, err := OpenInput("testdata/tiny.mp4", nil)
	if err != nil {
		t.Skip("testdata/tiny.mp4 not available:", err)
	}
	defer input.Close()
	if got, ok := input.AutoAudioStream(); ok {
		t.Errorf("AutoAudioStream() = %d, true on a file with no audio", got)
	}
}

func TestPickAutoAudio(t *testing.T) {
	type c = autoAudioCandidate
	cases := []struct {
		name  string
		cands []c
		want  int
		ok    bool
	}{
		{"none", nil, -1, false},
		{"one", []c{{index: 3, channels: 2}}, 3, true},
		{"most channels", []c{{index: 1, channels: 2}, {index: 2, channels: 6}, {index: 3, channels: 1}}, 2, true},
		{"first wins a tie", []c{{index: 1, channels: 2}, {index: 2, channels: 2}}, 1, true},
		{"default beats more channels", []c{{index: 1, channels: 6}, {index: 2, channels: 1, isDefault: true}}, 2, true},
		{"most channels among defaults", []c{{index: 1, channels: 2, isDefault: true}, {index: 2, channels: 6, isDefault: true}}, 2, true},
		{"packets seen beats default", []c{{index: 1, channels: 6, isDefault: true}, {index: 2, channels: 1, newPackets: true}}, 2, true},
		{"default among streams with packets", []c{{index: 1, channels: 6, newPackets: true}, {index: 2, channels: 2, newPackets: true, isDefault: true}}, 2, true},
		{"no channels, no flags", []c{{index: 1}}, -1, false},
		{"no channels but default", []c{{index: 1, isDefault: true}}, 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := pickAutoAudio(tc.cands)
			if got != tc.want || ok != tc.ok {
				t.Errorf("pickAutoAudio = %d, %v; want %d, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
