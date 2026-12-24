//go:build !with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import (
	"errors"
	"image"
	"testing"
)

// A build without ONNX Runtime compiles the package and says it cannot detect.
func TestStubContract(t *testing.T) {
	if err := Available(); !errors.Is(err, ErrUnsupported) {
		t.Errorf("Available: %v, want ErrUnsupported", err)
	}
	d, err := Open(Config{Model: "model.onnx"})
	if d != nil || !errors.Is(err, ErrUnsupported) {
		t.Errorf("Open: %v, %v, want nil and ErrUnsupported", d, err)
	}
	// A nil detector is what Open gives, and its methods do not panic.
	if _, err := d.DetectRGB(make([]byte, 12), 2, 2); !errors.Is(err, ErrUnsupported) {
		t.Errorf("DetectRGB: %v, want ErrUnsupported", err)
	}
	if _, err := d.DetectImage(image.NewRGBA(image.Rect(0, 0, 2, 2))); !errors.Is(err, ErrUnsupported) {
		t.Errorf("DetectImage: %v, want ErrUnsupported", err)
	}
	if d.Model() != (Model{}) || d.LongEdge() != 0 || d.MinScore() != 0 || d.IntraOpThreads() != 0 {
		t.Error("a stub detector reports settings")
	}
	if err := d.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}
