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

// Pipeline is one loaded set of face models. This build cannot load one: [NewPipeline]
// always fails, and the methods are here so that callers compile.
type Pipeline struct{}

// NewPipeline is unavailable without the `with_onnx` build tag.
func NewPipeline(PipelineConfig) (*Pipeline, error) { return nil, ErrUnsupported }

// AnalyzeImage is unavailable without the `with_onnx` build tag.
func (p *Pipeline) AnalyzeImage(img image.Image) ([]Face, error) { return nil, ErrUnsupported }

// DetectImage is unavailable without the `with_onnx` build tag.
func (p *Pipeline) DetectImage(img image.Image) ([]Face, error) { return nil, ErrUnsupported }

// AnalyzeImageOpts is unavailable without the `with_onnx` build tag.
func (p *Pipeline) AnalyzeImageOpts(img image.Image, o Options) ([]Face, error) {
	return nil, ErrUnsupported
}

// ModelsDir returns "": this build never loads a pipeline.
func (p *Pipeline) ModelsDir() string { return "" }

// ActiveExecutionProvider returns "": this build has no execution provider.
func (p *Pipeline) ActiveExecutionProvider() string { return "" }

// IntraOpThreads returns 0: this build starts no sessions.
func (p *Pipeline) IntraOpThreads() int { return 0 }

// Close does nothing and returns nil.
func (p *Pipeline) Close() error { return nil }
