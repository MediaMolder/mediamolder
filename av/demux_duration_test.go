// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import "testing"

// The expected values are what `ffprobe -show_format` prints as `duration`
// for each file, in microseconds; N/A is NoPTSValue.
func TestInputFormatContext_Duration(t *testing.T) {
	cases := []struct {
		path string
		want int64
	}{
		{"testdata/tiny.mp4", 2_000_000},
		{"../cbs/testdata/tiny_hevc.mp4", 560_000},
		{"../testdata/two_audio_tracks.mp4", 5_000_000},
		// The audio stream of this file reports no duration of its own.
		{"../testdata/test_av.avi", 2_000_000},
		// A raw elementary stream has no container to state a duration.
		{"../cbs/testdata/tiny.h264", NoPTSValue},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			input, err := OpenInput(tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			if got := input.Duration(); got != tc.want {
				t.Errorf("Duration() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestInputFormatContext_Duration_DiffersFromStream(t *testing.T) {
	input, err := OpenInput("../testdata/test_av.avi", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	unknown := false
	for i := 0; i < input.NumStreams(); i++ {
		si, err := input.StreamInfo(i)
		if err != nil {
			t.Fatal(err)
		}
		if si.Duration == NoPTSValue {
			unknown = true
		}
	}
	if !unknown {
		t.Skip("every stream of the fixture reports a duration")
	}
	if input.Duration() == NoPTSValue {
		t.Error("container duration unknown although the file has one")
	}
}
