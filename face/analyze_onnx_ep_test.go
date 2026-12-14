// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build with_onnx

package face

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// TestProvidersFor pins the EnvFaceEP → provider-order routing without touching the ONNX runtime.
// The load-bearing case: CoreML is opt-in, so it is returned only when explicitly requested and is
// NEVER in the auto (unset) order — which keeps an unset Apple-silicon host on the deterministic
// CPU path.
func TestProvidersFor(t *testing.T) {
	cases := map[string][]string{
		"cpu":      nil,
		"CPU":      nil,
		" cpu ":    nil,
		"cuda":     {"cuda"},
		"directml": {"directml"},
		"coreml":   {"coreml"},
		"CoreML":   {"coreml"},
		"":         {"cuda", "directml"},
		"auto":     {"cuda", "directml"},
		"nonsense": {"cuda", "directml"},
	}
	for env, want := range cases {
		if got := providersFor(env); !slices.Equal(got, want) {
			t.Errorf("providersFor(%q) = %v, want %v", env, got, want)
		}
	}
	if slices.Contains(providersFor(""), "coreml") {
		t.Error("coreml must not be in the auto (unset) order — it is opt-in")
	}
}

// TestFaceSessionOptionsForceCPU covers the EnvFaceEP opt-out: "cpu" (any case, trimmed) must
// short-circuit to nil options and the "cpu" provider WITHOUT touching the ONNX runtime — the
// deterministic path a host uses when it ships the CPU-only onnxruntime build. The CUDA/DirectML
// branches are exercised end-to-end by the integration test's provider selection.
func TestFaceSessionOptionsForceCPU(t *testing.T) {
	for _, v := range []string{"cpu", "CPU", " cpu "} {
		t.Setenv(EnvFaceEP, v)
		opts, provider, err := faceSessionOptions(0)
		if err != nil {
			t.Errorf("%q: %v", v, err)
		}
		if opts != nil {
			t.Errorf("%q: opts = non-nil, want nil (CPU uses default options)", v)
			_ = opts.Destroy()
		}
		if provider != "cpu" {
			t.Errorf("%q: provider = %q, want cpu", v, provider)
		}
	}
}

// TestAppendProviderUnknown pins the guard for an unrecognised provider name (defensive; the
// switch in faceSessionOptions never passes one, but tryProviders must not silently succeed).
func TestAppendProviderUnknown(t *testing.T) {
	if err := appendProvider(nil, "nope"); err == nil {
		t.Fatal("appendProvider(unknown) = nil, want an error")
	}
}

// With no cap the options are left as they were, nil included, without touching the ONNX
// runtime: a session with nothing asked of it keeps the runtime's defaults.
func TestCapThreadsNone(t *testing.T) {
	for _, threads := range []int{0, -1} {
		opts, err := capThreads(nil, threads)
		if opts != nil || err != nil {
			t.Errorf("capThreads(nil, %d) = %v, %v, want nil, nil", threads, opts, err)
		}
	}
}

// A cap makes options for the CPU provider too, where there were none.
func TestFaceSessionOptionsThreadCap(t *testing.T) {
	if err := initONNX(); err != nil {
		t.Skipf("onnxruntime not available: %v", err)
	}
	t.Setenv(EnvFaceEP, "cpu")
	opts, provider, err := faceSessionOptions(2)
	if err != nil {
		t.Fatal(err)
	}
	if opts == nil {
		t.Fatal("opts = nil with a cap of 2: the CPU sessions would not be capped")
	}
	if err := opts.Destroy(); err != nil {
		t.Error(err)
	}
	if provider != "cpu" {
		t.Errorf("provider = %q, want cpu", provider)
	}
}

// A cap that cannot be read stops the pipeline loading, before the runtime or a model is
// touched, and the error names the variable.
func TestNewPipelineBadThreadCap(t *testing.T) {
	defer SetIntraOpThreads(0)
	SetIntraOpThreads(0)
	t.Setenv(EnvIntraOpThreads, "two")
	p, err := newPipeline(PipelineConfig{}, false)
	if err == nil {
		_ = p.destroy()
		t.Fatal("newPipeline loaded with MEDIAMOLDER_FACE_INTRA_OP_THREADS=two")
	}
	if want := "face: " + EnvIntraOpThreads; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error = %v, want it to start %q", err, want)
	}
}

// Every session takes the cap, the ones built on first use included: their options were nil
// before there was a cap, so this is the path that gives them any.
func TestPipelineThreadCapAllSessions(t *testing.T) {
	if os.Getenv(EnvModelsDir) == "" {
		t.Skip("set MEDIAMOLDER_FACE_MODELS to run the face integration test")
	}
	defer SetIntraOpThreads(0)
	SetIntraOpThreads(2)
	t.Setenv(EnvFaceEP, "cpu")
	p, err := newPipeline(PipelineConfig{}, false)
	if err != nil {
		t.Skipf("face pipeline not capable (models/onnxruntime missing): %v", err)
	}
	defer func() {
		if err := p.destroy(); err != nil {
			t.Errorf("destroy: %v", err)
		}
	}()
	if p.threads != 2 {
		t.Fatalf("pipeline cap = %d, want 2", p.threads)
	}
	if err := CheckVisibilityModel(resolveModelsDir()); err != nil {
		t.Logf("visibility model not bundled: %v", err)
	} else if err := p.ensureVis(); err != nil {
		t.Errorf("visibility session with a cap: %v", err)
	}
	if err := CheckExpressionModels(resolveModelsDir()); err != nil {
		t.Logf("expression models not bundled: %v", err)
	} else if err := p.ensureExpr(); err != nil {
		t.Errorf("expression sessions with a cap: %v", err)
	}
}
