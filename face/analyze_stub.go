// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build !with_onnx

package face

import "image"

// This is the default build: no ONNX Runtime, no models. Capable reports false and the
// Analyze* entry points error cleanly, so callers (including a host application's face seam)
// compile and run with no ML dependency. Build with `-tags with_onnx` (and bundle the models)
// to enable real analysis.

// Capable reports whether this build can analyze faces. The default build cannot.
func Capable() bool { return false }

// Available returns the reason face analysis is unavailable; always ErrUnsupported here.
func Available() error { return ErrUnsupported }

// LoadedModelsDir returns "": this build never loads a pipeline.
func LoadedModelsDir() string { return "" }

// Analyze is unavailable without the `with_onnx` build tag.
func Analyze(path string) ([]Face, error) { return nil, ErrUnsupported }

// AnalyzeImage is unavailable without the `with_onnx` build tag.
func AnalyzeImage(img image.Image) ([]Face, error) { return nil, ErrUnsupported }

// DetectImage is unavailable without the `with_onnx` build tag.
func DetectImage(img image.Image) ([]Face, error) { return nil, ErrUnsupported }

// AnalyzeImageOpts is unavailable without the `with_onnx` build tag.
func AnalyzeImageOpts(img image.Image, o Options) ([]Face, error) { return nil, ErrUnsupported }

// ActiveExecutionProvider reports the ONNX execution provider in use; this build has none.
func ActiveExecutionProvider() string { return "" }

// Pipeline is the stub counterpart of the with_onnx multi-instance face pipeline.
type Pipeline struct{}

// NewPipeline is unavailable without the `with_onnx` build tag.
func NewPipeline(PipelineConfig) (*Pipeline, error) { return nil, ErrUnsupported }

// AnalyzeImage is unavailable without the `with_onnx` build tag.
func (*Pipeline) AnalyzeImage(image.Image) ([]Face, error) { return nil, ErrUnsupported }

// DetectImage is unavailable without the `with_onnx` build tag.
func (*Pipeline) DetectImage(image.Image) ([]Face, error) { return nil, ErrUnsupported }

// AnalyzeImageOpts is unavailable without the `with_onnx` build tag.
func (*Pipeline) AnalyzeImageOpts(image.Image, Options) ([]Face, error) { return nil, ErrUnsupported }

// ModelsDir returns "": this build never loads a pipeline.
func (*Pipeline) ModelsDir() string { return "" }

// ActiveExecutionProvider reports "": this build has no ONNX execution provider.
func (*Pipeline) ActiveExecutionProvider() string { return "" }

// IntraOpThreads returns 0: this build loads no sessions.
func (*Pipeline) IntraOpThreads() int { return 0 }

// Close is a no-op in the default build.
func (*Pipeline) Close() error { return nil }
