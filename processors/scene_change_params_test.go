// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"encoding/json"
	"testing"

	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
)

// A JSON number has no int/float distinction, so min_scene_len: 15 must mean
// 15 frames, not 15 seconds.
func TestSceneLengthParam_JSONNumbersAreFrames(t *testing.T) {
	var params map[string]any
	if err := json.Unmarshal([]byte(`{"whole": 15, "frac": 0.6, "str": "0.6s", "digits": "15"}`), &params); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		key    string
		frames int64
		secs   float64
		isSecs bool
	}{
		{"whole", 15, 0, false},
		{"frac", 0, 0.6, true},
		{"str", 0, 0.6, true},
		{"digits", 15, 0, false},
	}
	for _, c := range cases {
		v, err := sceneLengthParam(params[c.key])
		if err != nil {
			t.Fatalf("%s: %v", c.key, err)
		}
		l, err := psd.ParseMinLength(v)
		if err != nil {
			t.Fatalf("%s: %v", c.key, err)
		}
		if l.Frames() != c.frames || l.Seconds() != c.secs || l.IsSeconds() != c.isSecs {
			t.Errorf("%s: got %+v", c.key, l)
		}
	}
	for _, bad := range []any{true, []any{1.0}, nil} {
		if _, err := sceneLengthParam(bad); err == nil {
			t.Errorf("%v: expected an error", bad)
		}
	}
}

func TestSceneChangeProcessors_InitParams(t *testing.T) {
	cases := []struct {
		name   string
		proc   Processor
		params string
		ok     bool
	}{
		{"content defaults", &SceneChangeContent{}, `{}`, true},
		{"content frames", &SceneChangeContent{}, `{"min_scene_len": 15, "kernel_size": 5}`, true},
		{"content even kernel", &SceneChangeContent{}, `{"kernel_size": 4}`, false},
		{"adaptive luma", &SceneChangeAdaptive{}, `{"luma_only": true, "min_scene_len": "0.6s"}`, true},
		{"adaptive window", &SceneChangeAdaptive{}, `{"window_width": 0}`, false},
		{"threshold min_out", &SceneChangeThreshold{}, `{"min_out_length": 5, "method": "ceiling"}`, true},
		{"threshold min_out time", &SceneChangeThreshold{}, `{"min_out_length": "0.2s"}`, true},
		{"threshold negative min_out", &SceneChangeThreshold{}, `{"min_out_length": -1}`, false},
		{"threshold bad min_out", &SceneChangeThreshold{}, `{"min_out_length": true}`, false},
		{"hash defaults", &SceneChangeHash{}, `{}`, true},
		{"histogram defaults", &SceneChangeHistogram{}, `{"min_scene_len": 15}`, true},
		{"histogram bad length", &SceneChangeHistogram{}, `{"min_scene_len": "soon"}`, false},
	}
	for _, c := range cases {
		var params map[string]any
		if err := json.Unmarshal([]byte(c.params), &params); err != nil {
			t.Fatal(err)
		}
		err := c.proc.Init(params)
		if (err == nil) != c.ok {
			t.Errorf("%s: Init error = %v, want ok=%v", c.name, err, c.ok)
		}
		if err == nil {
			_ = c.proc.Close()
		}
	}
}

// scene_change_mc takes min_scene_len in the same forms as the other scene
// detectors: a whole JSON number is frames, not seconds.
func TestSceneChangeMC_MinSceneLenJSONNumberIsFrames(t *testing.T) {
	cases := []struct {
		params string
		want   int
	}{
		{`{"min_scene_len": 15}`, 15},
		{`{"min_scene_len": "15"}`, 15},
		{`{"min_scene_len": "0.6s"}`, 15}, // 25 fps by default
		{`{"min_scene_len": 0.6}`, 15},
		{`{"min_scene_len": "0.6s", "frame_rate": 50}`, 30},
		{`{"min_scene_len": 0}`, 0},
	}
	for _, c := range cases {
		var params map[string]any
		if err := json.Unmarshal([]byte(c.params), &params); err != nil {
			t.Fatal(err)
		}
		p := &SceneChangeMC{}
		if err := p.Init(params); err != nil {
			t.Fatalf("%s: %v", c.params, err)
		}
		if got := p.analyzer.MinSceneLen; got != c.want {
			t.Errorf("%s: MinSceneLen = %d frames, want %d", c.params, got, c.want)
		}
		_ = p.Close()
	}
	for _, bad := range []string{`{"min_scene_len": true}`, `{"min_scene_len": -3}`, `{"min_scene_len": "soon"}`} {
		var params map[string]any
		if err := json.Unmarshal([]byte(bad), &params); err != nil {
			t.Fatal(err)
		}
		p := &SceneChangeMC{}
		if err := p.Init(params); err == nil {
			t.Errorf("%s: expected an error", bad)
			_ = p.Close()
		}
	}
}
