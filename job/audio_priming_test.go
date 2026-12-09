// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package job

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/MediaMolder/MediaMolder/av"
)

func TestEncoderPrimingPTS(t *testing.T) {
	for _, c := range []struct {
		opts av.EncoderOptions
		want int64
	}{
		// AAC puts one 1024-sample frame in front, at any rate.
		{av.EncoderOptions{CodecName: "aac", SampleFmt: av.SampleFmtFLTP, SampleRate: 48000, Channels: 2}, -1024},
		{av.EncoderOptions{CodecName: "aac", SampleFmt: av.SampleFmtFLTP, SampleRate: 22050, Channels: 2}, -1024},
		{av.EncoderOptions{CodecName: "ac3", SampleFmt: av.SampleFmtFLTP, SampleRate: 48000, Channels: 2}, -256},
		// No delay, and not audio.
		{av.EncoderOptions{CodecName: "pcm_s16le", SampleFmt: av.SampleFormatFromName("s16"), SampleRate: 48000, Channels: 2}, 0},
		{av.EncoderOptions{CodecName: "mpeg2video", Width: 320, Height: 240, FrameRate: [2]int{25, 1}}, 0},
	} {
		if !av.FindEncoder(c.opts.CodecName) {
			t.Logf("%s encoder not available", c.opts.CodecName)
			continue
		}
		enc, err := av.OpenEncoder(c.opts)
		if err != nil {
			t.Fatalf("OpenEncoder(%s): %v", c.opts.CodecName, err)
		}
		if got := encoderPrimingPTS(enc); got != c.want {
			t.Errorf("%s at %d Hz: priming PTS %d, want %d", c.opts.CodecName, c.opts.SampleRate, got, c.want)
		}
		enc.Close()
	}
}

// The sink cuts packets from before zero, which is what is left of the
// audio ahead of an input-side seek. It took the packets an audio encoder
// stamps below zero for its own delay as such audio too.
func TestSinkWriter_KeepsEncoderPriming(t *testing.T) {
	tb48k := [2]int{1, 48000}
	run := func(primingPTS []int64, copyTS bool, pts int64) (wrote bool, written int64) {
		t.Helper()
		fm := &fakeMuxer{tb: tb1k}
		defer fm.closeAll()
		w := &sinkWriter{
			sink:    &sinkResources{muxer: fm, cfg: Output{}, primingPTS: primingPTS, copyTS: copyTS},
			node:    makeVideoNode("sink0", 1),
			startUS: int64(av.NoPTSValue),
			stopUS:  noLimitUS,
			pipe:    minimalPipeline(),
		}
		pkt := makePkt(t, pts)
		defer pkt.Close()
		// Encoder time base 1/48000, a muxer in milliseconds: the rescale
		// rounds -1024 samples (-21.3 ms) to -21.
		wrote, stopAll, err := w.processOne(0, pkt, tb1k, &sinkRescale{srcTB: tb48k, dstTB: tb1k}, &chanState{})
		if err != nil || stopAll {
			t.Fatalf("pts %d: stopAll=%v err=%v", pts, stopAll, err)
		}
		if wrote {
			written = fm.packets[len(fm.packets)-1].PTS()
		}
		return wrote, written
	}

	aac := []int64{-1024}
	for _, c := range []struct {
		name       string
		primingPTS []int64
		pts        int64
		wantWrote  bool
		wantPTS    int64
	}{
		{"the priming packet", aac, -1024, true, -21},
		{"a packet inside the delay", aac, -352, true, -7},
		{"audio from before zero", aac, -1025, false, 0},
		{"audio from well before zero", aac, -48000, false, 0},
		{"from zero on", aac, 0, true, 0},
		{"an encoder with no delay", []int64{0}, -100, false, 0},
		{"a copied stream", nil, -100, false, 0},
	} {
		wrote, pts := run(c.primingPTS, false, c.pts)
		if wrote != c.wantWrote || (wrote && pts != c.wantPTS) {
			t.Errorf("%s (pts %d): wrote=%v at %d, want wrote=%v at %d", c.name, c.pts, wrote, pts, c.wantWrote, c.wantPTS)
		}
	}
	// copy_ts never cut at zero.
	if wrote, _ := run(nil, true, -48000); !wrote {
		t.Error("copy_ts: a packet before zero was dropped")
	}
}

// sineAAC writes seconds of a 48 kHz tone as AAC in MP4 and returns the path.
func sineAAC(t *testing.T, dir, name string, seconds float64) string {
	t.Helper()
	path := filepath.ToSlash(filepath.Join(dir, name))
	mustRunJob(t, fmt.Sprintf(`{
		"schema_version": "1.1",
		"inputs": [],
		"graph": {"nodes": [
			{"id":"tone","type":"filter_source","filter":"sine",
			 "params":{"frequency":"440","sample_rate":"48000","duration":"%g"}}],
			"edges": [{"from":"tone","to":"out:a","type":"audio"}]},
		"outputs": [{"id":"out","url":%q,"format":"mp4","codec_audio":"aac"}]
	}`, seconds, path))
	return path
}

// An AAC encode with no trim lost its first packet, the one at -1024 that
// the muxer reads the encoder's delay from: the file had one packet fewer
// than the ffmpeg program's.
func TestAudioEncoderKeepsPrimingPacket(t *testing.T) {
	if !av.FindEncoder("aac") {
		t.Skip("aac encoder not available")
	}
	dir := t.TempDir()
	// slack is how far the duration may be from samples: a decoded AAC
	// source does not end on the sample its container says it does.
	check := func(name, path string, samples, slack int64) {
		t.Helper()
		pts, tb, start, duration := probeAudioPackets(t, path)
		if tb != [2]int{1, 48000} {
			t.Fatalf("%s: audio time_base %v, want 1/48000", name, tb)
		}
		if len(pts) < 2 || pts[0] != -1024 || pts[1] != 0 {
			t.Errorf("%s: first packets %v, want [-1024 0 ...]", name, pts[:min(len(pts), 3)])
		}
		if start != 0 {
			t.Errorf("%s: audio start_time %d ticks, want 0", name, start)
		}
		if d := duration - samples; d > slack || d < -slack {
			t.Errorf("%s: audio duration %d samples, want %d", name, duration, samples)
		}
		// One packet for the delay and one for each frame of 1024.
		if want := int(1 + (duration+1023)/1024); len(pts) != want {
			t.Errorf("%s: %d packets for %d samples, want %d", name, len(pts), duration, want)
		}
	}

	// From a source filter.
	src := sineAAC(t, dir, "src.m4a", 2)
	check("from a filter", src, 96000, 48) // within 1 ms

	// From a decoded file.
	out := filepath.ToSlash(filepath.Join(dir, "out.m4a"))
	mustRunJob(t, fmt.Sprintf(`{
		"schema_version": "1.1",
		"inputs": [{"id":"in0","url":%q,"streams":[{"input_index":0,"type":"audio","track":0}]}],
		"graph": {"nodes": [], "edges": [{"from":"in0:a:0","to":"out:a","type":"audio"}]},
		"outputs": [{"id":"out","url":%q,"format":"mp4","codec_audio":"aac"}]
	}`, src, out))
	check("from a file", out, 96000, 1024)
}

// After an input-side seek into AAC, decoding starts a packet or more before
// the seek point, so the encoder is given audio from before zero. That is
// still cut; what is kept is the one packet within the encoder's delay of
// zero, so the output starts at zero and not up to a frame late.
func TestAudioEncoderCutsBeforeAnInputSeek(t *testing.T) {
	if !av.FindEncoder("aac") {
		t.Skip("aac encoder not available")
	}
	dir := t.TempDir()
	src := sineAAC(t, dir, "src.m4a", 2)
	out := filepath.ToSlash(filepath.Join(dir, "out.m4a"))
	const ss = 1.01 // not on a packet boundary
	mustRunJob(t, fmt.Sprintf(`{
		"schema_version": "1.1",
		"inputs": [{"id":"in0","url":%q,"options":{"ss":"%g"},
			"streams":[{"input_index":0,"type":"audio","track":0}]}],
		"graph": {"nodes": [], "edges": [{"from":"in0:a:0","to":"out:a","type":"audio"}]},
		"outputs": [{"id":"out","url":%q,"format":"mp4","codec_audio":"aac"}]
	}`, src, ss, out))

	pts, _, start, duration := probeAudioPackets(t, out)
	if len(pts) < 2 {
		t.Fatalf("%d packets", len(pts))
	}
	if pts[0] < -1024 || pts[0] >= 0 || pts[1] < 0 {
		t.Errorf("first packets %v, want one in [-1024, 0) and the next at or after 0", pts[:min(len(pts), 3)])
	}
	if start != 0 {
		t.Errorf("audio start_time %d ticks, want 0", start)
	}
	want := int64((2 - ss) * 48000)
	if d := duration - want; d > 1024 || d < -1024 { // within a frame
		t.Errorf("audio duration %d samples, want about %d", duration, want)
	}
}
