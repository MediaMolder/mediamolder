//go:build with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"math"
	"strings"
	"testing"

	"github.com/MediaMolder/MediaMolder/face"
)

// TestFaceDetectRegistered confirms the processor is wired into the registry under with_onnx.
func TestFaceDetectRegistered(t *testing.T) {
	p, err := Get("face_detect")
	if err != nil {
		t.Fatalf("Get(face_detect): %v", err)
	}
	if p == nil {
		t.Fatal("Get(face_detect) returned nil processor")
	}
}

// TestFaceDetectInitCapabilityGated asserts Init mirrors face.Capable(): it succeeds when the
// models are present and fails with an actionable error when they are not — so a misconfigured
// graph fails at construction, not silently mid-run.
func TestFaceDetectInitCapabilityGated(t *testing.T) {
	err := (&FaceDetect{}).Init(map[string]any{})
	if face.Capable() {
		if err != nil {
			t.Fatalf("Init with models available: unexpected error %v", err)
		}
	} else if err == nil {
		t.Fatal("Init must error when face models are unavailable")
	}
}

// TestFaceDetectInitParams checks the param parsing (every / conf / embeddings) is applied.
func TestFaceDetectInitParams(t *testing.T) {
	if !face.Capable() {
		t.Skip("face models unavailable; param parsing is exercised after the capability gate")
	}
	p := &FaceDetect{}
	if err := p.Init(map[string]any{"every": 5.0, "conf": 0.7, "embeddings": true}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if p.every != 5 || p.conf != 0.7 || !p.embed {
		t.Errorf("params not applied: every=%d conf=%v embed=%v", p.every, p.conf, p.embed)
	}
}

// A Go caller may give every and conf as any number type, where JSON gives
// a float64. The params are read before the capability gate, so this runs
// with or without the models.
func TestFaceDetectInitNumberTypes(t *testing.T) {
	for _, c := range []struct {
		every     any
		wantEvery uint64
		conf      any
		wantConf  float64
	}{
		{nil, 1, nil, 0}, {0.0, 1, 0.0, 0}, {0, 1, 0, 0},
		{5.0, 5, 0.7, 0.7}, {5, 5, 1, 1}, {int64(5), 5, float32(0.25), 0.25}, {uint8(5), 5, int64(1), 1},
	} {
		params := map[string]any{}
		if c.every != nil {
			params["every"] = c.every
		}
		if c.conf != nil {
			params["conf"] = c.conf
		}
		p := &FaceDetect{}
		if err := p.Init(params); err != nil && face.Capable() {
			t.Fatalf("every %T %v, conf %T %v: %v", c.every, c.every, c.conf, c.conf, err)
		}
		if p.every != c.wantEvery || p.conf != c.wantConf {
			t.Errorf("every %T %v, conf %T %v: got every %d conf %v, want %d and %v",
				c.every, c.every, c.conf, c.conf, p.every, p.conf, c.wantEvery, c.wantConf)
		}
	}
	for key, bad := range map[string][]any{
		"every": {-5.0, -5, 2.5, 1e12, "5", true},
		"conf":  {-0.5, -1, math.NaN(), "0.5", true},
	} {
		for _, v := range bad {
			err := (&FaceDetect{}).Init(map[string]any{key: v})
			if err == nil || !strings.HasPrefix(err.Error(), "face_detect: "+key+" ") {
				t.Errorf("%s %T %v: error = %v, want one naming %s", key, v, v, err, key)
			}
		}
	}
}
