// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build !with_onnx

package face

import (
	"errors"
	"image"
	"testing"
)

// TestStubContract pins the default-build behaviour: the frame-level seam mirrors Analyze and
// reports ErrUnsupported, so callers (CLI, processor, downstream consumers) get one stable
// sentinel and compile with no ML dependency.
func TestStubContract(t *testing.T) {
	if Capable() {
		t.Fatal("Capable() must be false in the default (!with_onnx) build")
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for name, fn := range map[string]func() ([]Face, error){
		"AnalyzeImage":     func() ([]Face, error) { return AnalyzeImage(img) },
		"DetectImage":      func() ([]Face, error) { return DetectImage(img) },
		"AnalyzeImageOpts": func() ([]Face, error) { return AnalyzeImageOpts(img, Options{Embed: true}) },
	} {
		faces, err := fn()
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: err = %v, want ErrUnsupported", name, err)
		}
		if faces != nil {
			t.Errorf("%s: faces = %v, want nil", name, faces)
		}
	}
}

// TestVisibilityStubContract pins the default-build visibility seam: the same
// ErrUnsupported sentinel, a zero fraction, and no panic — so downstream callers treat
// "unavailable" and "not yet assessed" identically.
func TestVisibilityStubContract(t *testing.T) {
	if err := VisibilityAvailable(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("VisibilityAvailable = %v, want ErrUnsupported", err)
	}
	occ, err := AssessFaceVisibility(image.NewRGBA(image.Rect(0, 0, 4, 4)), [4]int{1, 1, 2, 2})
	if !errors.Is(err, ErrUnsupported) || occ != 0 {
		t.Fatalf("AssessFaceVisibility = (%v, %v), want (0, ErrUnsupported)", occ, err)
	}
}

// TestPipelineStubContract pins the default-build Pipeline: loading one fails with the same
// ErrUnsupported sentinel whatever the config, and the methods are safe on the nil pipeline
// a caller is left holding.
func TestPipelineStubContract(t *testing.T) {
	for _, cfg := range []PipelineConfig{{}, {DetectOnly: true, IntraOpThreads: 1}, {IntraOpThreads: -1}} {
		if p, err := NewPipeline(cfg); !errors.Is(err, ErrUnsupported) || p != nil {
			t.Errorf("NewPipeline(%+v) = %v, %v, want nil, ErrUnsupported", cfg, p, err)
		}
	}
	var p *Pipeline
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for name, fn := range map[string]func() ([]Face, error){
		"AnalyzeImage":     func() ([]Face, error) { return p.AnalyzeImage(img) },
		"DetectImage":      func() ([]Face, error) { return p.DetectImage(img) },
		"AnalyzeImageOpts": func() ([]Face, error) { return p.AnalyzeImageOpts(img, Options{Embed: true}) },
	} {
		if faces, err := fn(); !errors.Is(err, ErrUnsupported) || faces != nil {
			t.Errorf("%s: %v, %v, want nil, ErrUnsupported", name, faces, err)
		}
	}
	if p.ModelsDir() != "" || p.ActiveExecutionProvider() != "" || p.IntraOpThreads() != 0 {
		t.Errorf("getters = %q, %q, %d", p.ModelsDir(), p.ActiveExecutionProvider(), p.IntraOpThreads())
	}
	if err := p.Close(); err != nil {
		t.Errorf("Close = %v", err)
	}
}
