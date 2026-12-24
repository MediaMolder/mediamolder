//go:build !with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import "image"

// Available returns ErrUnsupported: this build cannot run the model.
func Available() error { return ErrUnsupported }

// Detector is the text detector. In this build none can be opened.
type Detector struct{}

// Open returns ErrUnsupported in this build.
func Open(Config) (*Detector, error) { return nil, ErrUnsupported }

// DetectRGB returns ErrUnsupported in this build.
func (d *Detector) DetectRGB(rgb []byte, width, height int) ([]Line, error) {
	return nil, ErrUnsupported
}

// DetectImage returns ErrUnsupported in this build.
func (d *Detector) DetectImage(img image.Image) ([]Line, error) { return nil, ErrUnsupported }

// Model returns the zero Model in this build.
func (d *Detector) Model() Model { return Model{} }

// MinScore returns 0 in this build.
func (d *Detector) MinScore() float64 { return 0 }

// LongEdge returns 0 in this build.
func (d *Detector) LongEdge() int { return 0 }

// IntraOpThreads returns 0 in this build.
func (d *Detector) IntraOpThreads() int { return 0 }

// Close does nothing in this build.
func (d *Detector) Close() error { return nil }
