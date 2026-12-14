// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import (
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadVerified(t *testing.T) {
	dir := t.TempDir()
	content := []byte("not-a-real-onnx-model-but-bytes-are-bytes")
	if err := os.WriteFile(filepath.Join(dir, "m.onnx"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	good := hex.EncodeToString(sum[:])

	t.Run("matching hash loads", func(t *testing.T) {
		data, err := loadVerified(dir, ModelSpec{Filename: "m.onnx", SHA256: good})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(data) != string(content) {
			t.Errorf("content mismatch")
		}
	})
	t.Run("wrong hash is rejected", func(t *testing.T) {
		_, err := loadVerified(dir, ModelSpec{Filename: "m.onnx", SHA256: "00" + good[2:]})
		if err == nil {
			t.Fatal("expected SHA-256 mismatch error, got nil")
		}
	})
	t.Run("empty hash skips verification", func(t *testing.T) {
		if _, err := loadVerified(dir, ModelSpec{Filename: "m.onnx"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("missing dir errors", func(t *testing.T) {
		if _, err := loadVerified("", ModelSpec{Filename: "m.onnx"}); err == nil {
			t.Fatal("expected error for empty dir")
		}
	})
	t.Run("missing file errors", func(t *testing.T) {
		if _, err := loadVerified(dir, ModelSpec{Filename: "nope.onnx"}); err == nil {
			t.Fatal("expected error for missing file")
		}
	})
}

func TestSetModelsDirPrecedence(t *testing.T) {
	t.Setenv(EnvModelsDir, "/from/env")
	SetModelsDir("/override")
	defer SetModelsDir("")
	if got := resolveModelsDir(); got != "/override" {
		t.Errorf("override should win: got %q", got)
	}
	SetModelsDir("")
	if got := resolveModelsDir(); got != "/from/env" {
		t.Errorf("env fallback: got %q", got)
	}
}

func TestSetONNXLib(t *testing.T) {
	defer SetONNXLib("")
	SetONNXLib("/opt/x/libonnxruntime.dylib")
	if got := onnxLibOverridePath(); got != "/opt/x/libonnxruntime.dylib" {
		t.Errorf("override should be returned: got %q", got)
	}
	SetONNXLib("")
	if got := onnxLibOverridePath(); got != "" {
		t.Errorf("cleared override should be empty: got %q", got)
	}
}

func TestInputTensorLayoutAndScale(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255}) // top-left red
	img.SetRGBA(1, 1, color.RGBA{R: 0, G: 0, B: 255, A: 255}) // bottom-right blue

	// RGB, scale 1/255 ⇒ [0,1]. NCHW: R-plane, G-plane, B-plane each 2*2.
	tr := inputTensor(img, ModelSpec{InputSize: 2, Scale: 1.0 / 255.0})
	const plane = 4
	if tr[0] != 1.0 { // R plane, (0,0)
		t.Errorf("R[0,0] = %v, want 1.0", tr[0])
	}
	if tr[2*plane+3] != 1.0 { // B plane, (1,1)
		t.Errorf("B[1,1] = %v, want 1.0", tr[2*plane+3])
	}
	if tr[plane+0] != 0.0 { // G plane, (0,0)
		t.Errorf("G[0,0] = %v, want 0.0", tr[plane+0])
	}

	// SwapRB feeds B,G,R: the red pixel's value should now land in the *third* plane.
	sw := inputTensor(img, ModelSpec{InputSize: 2, Scale: 1.0 / 255.0, SwapRB: true})
	if sw[2*plane+0] != 1.0 {
		t.Errorf("swapRB: third plane (0,0) = %v, want 1.0 (the red channel)", sw[2*plane+0])
	}
	if sw[0] != 0.0 {
		t.Errorf("swapRB: first plane (0,0) = %v, want 0.0", sw[0])
	}
}

func TestOverrideGetters(t *testing.T) {
	prevDir, prevLib := ModelsDir(), ONNXLib()
	t.Cleanup(func() {
		SetModelsDir(prevDir)
		SetONNXLib(prevLib)
	})
	SetModelsDir("/models/face")
	SetONNXLib("/lib/libonnxruntime.so")
	if got := ModelsDir(); got != "/models/face" {
		t.Fatalf("ModelsDir = %q", got)
	}
	if got := ONNXLib(); got != "/lib/libonnxruntime.so" {
		t.Fatalf("ONNXLib = %q", got)
	}
	SetModelsDir("")
	SetONNXLib("")
	if ModelsDir() != "" || ONNXLib() != "" {
		t.Fatalf("cleared overrides = %q, %q", ModelsDir(), ONNXLib())
	}
}

func TestResolveIntraOpThreads(t *testing.T) {
	defer SetIntraOpThreads(0)
	for _, c := range []struct {
		env  string
		want int
	}{
		{"", 0}, {"0", 0}, {"1", 1}, {" 4 ", 4}, {"1024", 1024},
	} {
		t.Setenv(EnvIntraOpThreads, c.env)
		if got, err := resolveIntraOpThreads(); err != nil || got != c.want {
			t.Errorf("env %q: %d, %v, want %d", c.env, got, err, c.want)
		}
	}
	// A value that cannot be a cap is an error that names the variable.
	for _, env := range []string{"two", "-1", "1.5", "1025", "4 threads"} {
		t.Setenv(EnvIntraOpThreads, env)
		if got, err := resolveIntraOpThreads(); err == nil || !strings.Contains(err.Error(), EnvIntraOpThreads) {
			t.Errorf("env %q: %d, %v, want an error naming %s", env, got, err, EnvIntraOpThreads)
		}
	}

	// The setter wins over the variable, a bad one included.
	t.Setenv(EnvIntraOpThreads, "8")
	SetIntraOpThreads(2)
	if got := IntraOpThreads(); got != 2 {
		t.Errorf("IntraOpThreads = %d, want 2", got)
	}
	if got, err := resolveIntraOpThreads(); err != nil || got != 2 {
		t.Errorf("override: %d, %v, want 2", got, err)
	}
	t.Setenv(EnvIntraOpThreads, "two")
	if got, err := resolveIntraOpThreads(); err != nil || got != 2 {
		t.Errorf("override over a bad variable: %d, %v, want 2", got, err)
	}
	SetIntraOpThreads(maxIntraOpThreads + 1)
	if got, err := resolveIntraOpThreads(); err == nil {
		t.Errorf("override above the limit: %d, want an error", got)
	}

	// Clearing it, with 0 or less, falls back to the variable.
	t.Setenv(EnvIntraOpThreads, "8")
	for _, clear := range []int{0, -3} {
		SetIntraOpThreads(2)
		SetIntraOpThreads(clear)
		if got := IntraOpThreads(); got != 0 {
			t.Errorf("SetIntraOpThreads(%d): IntraOpThreads = %d, want 0", clear, got)
		}
		if got, err := resolveIntraOpThreads(); err != nil || got != 8 {
			t.Errorf("SetIntraOpThreads(%d): %d, %v, want the variable's 8", clear, got, err)
		}
	}
}

// A config's thread cap is its own when it has one, else what the package-level settings
// give; a value that cannot be a cap is an error that names the field.
func TestPipelineConfigThreads(t *testing.T) {
	defer SetIntraOpThreads(0)
	SetIntraOpThreads(0)
	t.Setenv(EnvIntraOpThreads, "")
	for _, c := range []struct{ cfg, want int }{{0, 0}, {1, 1}, {4, 4}, {1024, 1024}} {
		if got, err := (PipelineConfig{IntraOpThreads: c.cfg}).threads(); err != nil || got != c.want {
			t.Errorf("IntraOpThreads %d: %d, %v, want %d", c.cfg, got, err, c.want)
		}
	}
	for _, n := range []int{-1, -1024, 1025, 1 << 40} {
		got, err := (PipelineConfig{IntraOpThreads: n}).threads()
		if err == nil || !strings.Contains(err.Error(), "PipelineConfig.IntraOpThreads") {
			t.Errorf("IntraOpThreads %d: %d, %v, want an error naming the field", n, got, err)
		}
	}

	// 0 falls back to the variable, then to the setter over it.
	t.Setenv(EnvIntraOpThreads, "6")
	if got, err := (PipelineConfig{}).threads(); err != nil || got != 6 {
		t.Errorf("variable: %d, %v, want 6", got, err)
	}
	SetIntraOpThreads(3)
	if got, err := (PipelineConfig{}).threads(); err != nil || got != 3 {
		t.Errorf("setter: %d, %v, want 3", got, err)
	}
	if got, err := (PipelineConfig{IntraOpThreads: 2}).threads(); err != nil || got != 2 {
		t.Errorf("config over setter: %d, %v, want 2", got, err)
	}

	// A bad variable stops a config that falls back to it, and not one with its own cap.
	SetIntraOpThreads(0)
	t.Setenv(EnvIntraOpThreads, "two")
	if got, err := (PipelineConfig{}).threads(); err == nil || !strings.Contains(err.Error(), EnvIntraOpThreads) {
		t.Errorf("bad variable: %d, %v, want an error naming %s", got, err, EnvIntraOpThreads)
	}
	if got, err := (PipelineConfig{IntraOpThreads: 2}).threads(); err != nil || got != 2 {
		t.Errorf("config over a bad variable: %d, %v, want 2", got, err)
	}
}
