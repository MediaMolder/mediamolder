// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package job

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/MediaMolder/MediaMolder/av"
)

// writeLateStartVideo re-encodes the 50-frame, 25 fps test clip as MPEG-4
// with every frame a keyframe, into a Matroska file whose timestamps start
// at 1.4 s, and returns its path.
func writeLateStartVideo(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "late_start.mkv")
	_, err := runJob(t, fmt.Sprintf(`{
      "schema_version": "1.1",
      "inputs": [{"id": "in0", "url": "../testdata/test_av.avi", "itsoffset": 1.4,
                  "streams": [{"input_index": 0, "type": "video", "track": 0}]}],
      "graph": {"nodes": [], "edges": [{"from": "in0:v:0", "to": "out0:v", "type": "video"}]},
      "outputs": [{"id": "out0", "url": %q, "format": "matroska", "codec_video": "mpeg4",
                   "encoder_params_video": {"g": "1"}}]
    }`, filepath.ToSlash(dst)))
	if err != nil {
		t.Fatalf("writing the test clip: %v", err)
	}
	in, err := av.OpenInput(dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if got := in.StartTime(); got != 1_400_000 {
		t.Fatalf("the test clip starts at %d us, want 1400000", got)
	}
	return dst
}

// seekRun reads the clip through a processor with the given input fields and
// returns how many frames arrived.
func seekRun(t *testing.T, clip, inputFields string) int {
	t.Helper()
	key := t.Name()
	_, err := runJob(t, fmt.Sprintf(`{
      "schema_version": "1.1",
      "inputs": [{"id": "in0", "url": %q, %s
                  "streams": [{"input_index": 0, "type": "video", "track": 0}]}],
      "graph": {
        "nodes": [{"id": "sink", "type": "go_processor", "processor": %q, "params": {"key": %q}}],
        "edges": [{"from": "in0:v:0", "to": "sink:default", "type": "video"}]
      },
      "outputs": []
    }`, filepath.ToSlash(clip), inputFields, recordingProcName, key))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return len(takeRecorded(key))
}

// The clip's frames are at 1.40 s, 1.44 s, … 3.36 s. FFmpeg adds the
// container's start time to -ss unless -seek_timestamp is set, in which case
// -ss is the timestamp itself (fftools/ffmpeg_demux.c).
func TestSeekTimestampMakesSSAbsolute(t *testing.T) {
	clip := writeLateStartVideo(t)

	// 0.42 s after the start is 1.82 s: frames from 1.80 s on, 40 of them.
	if got := seekRun(t, clip, `"options": {"ss": "0.42"},`); got != 40 {
		t.Errorf("ss 0.42: %d frames, want 40", got)
	}
	// The timestamp 1.82 s is the same place. Adding the start time to it
	// would seek to 3.22 s and leave 5 frames.
	if got := seekRun(t, clip, `"options": {"ss": "1.82"}, "seek_timestamp": true,`); got != 40 {
		t.Errorf("ss 1.82 with seek_timestamp: %d frames, want 40", got)
	}
}

// The recording time counts from the seek target, so it too must not include
// the start time when -ss is a timestamp.
func TestSeekTimestampStopTime(t *testing.T) {
	clip := writeLateStartVideo(t)

	// From 1.82 s for 0.4 s: frames at 1.80 s to 2.20 s, 11 of them.
	if got := seekRun(t, clip, `"options": {"ss": "0.42", "t": "0.4"},`); got != 11 {
		t.Errorf("ss 0.42, t 0.4: %d frames, want 11", got)
	}
	if got := seekRun(t, clip, `"options": {"ss": "1.82", "t": "0.4"}, "seek_timestamp": true,`); got != 11 {
		t.Errorf("ss 1.82, t 0.4 with seek_timestamp: %d frames, want 11", got)
	}
}
