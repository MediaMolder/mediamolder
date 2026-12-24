// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

// Package text finds the lines of text in one decoded picture: a title card, a caption, a
// sign. It returns where each line is, as a rotated rectangle with its slope and a score.
// It does not read the text.
//
// The detector is a DB ("differentiable binarization") network: it marks the pixels that
// belong to text, and the marked regions become rectangles here. See docs/text-detection.md.
//
// The model runs only in a build with the with_onnx tag. Without it, [Open] returns
// [ErrUnsupported]; the package compiles either way.
package text

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
)

// ErrUnsupported means this build has no ONNX Runtime (no with_onnx tag).
var ErrUnsupported = errors.New("text: not available in this build")

// ErrClosed is returned by a call on a Detector after its Close.
var ErrClosed = errors.New("text: the detector is closed")

// Line is one detected line of text, in the submitted picture's pixels, measured from the
// picture's top-left corner.
type Line struct {
	// Quad is the corners of the smallest rotated rectangle around the line. They run
	// clockwise as seen on screen, starting from the corner with the smallest y, or of two
	// such the one with the smallest x: top-left, top-right, bottom-right, bottom-left for
	// a level line. The order says nothing of which way the text reads. Each corner is kept
	// inside the picture, so a rectangle that runs off an edge loses its shape there.
	Quad [4][2]float64

	// Box is the smallest upright rectangle with whole-pixel sides that holds Quad.
	Box image.Rectangle

	// Angle is the slope of the rectangle's long side from the horizontal, in degrees,
	// above -90 and up to 90. A level line is 0. A positive slope runs down to the right
	// on screen, and an upright line is 90.
	Angle float64

	// Score is the mean of the model's text probability over the line, from 0 to 1.
	Score float64
}

// Model is one of the model files this package runs. Each is an ONNX file PaddlePaddle
// publishes with an Apache-2.0 licence tag; docs/text-detection.md says where each comes
// from and what is known of how it was trained.
type Model struct {
	// Name is the publisher's name for the model, and what to record as the model that
	// produced a result.
	Name string

	// File is the name scripts/fetch-text-models.sh saves the model under.
	File string

	// SHA256 is the file's SHA-256, in lower-case hex. Open checks it.
	SHA256 string

	// MinScore is the score floor the model is published with, used when Config.MinScore
	// is 0.
	MinScore float64

	how       decoding
	order     [3]int     // the picture channel each input plane takes
	mean, std [3]float64 // by input plane
}

// The models take blue, green and red planes, each (sample/255 - mean)/std.
var (
	bgr      = [3]int{2, 1, 0}
	bgrMeans = [3]float64{0.485, 0.456, 0.406}
	bgrStds  = [3]float64{0.229, 0.224, 0.225}
)

var models = []Model{
	{
		Name: "PP-OCRv6_tiny_det", File: "PP-OCRv6_tiny_det.onnx",
		SHA256:   "193bab7a04fca699a6c82e6abb5b81bdb28177f0abd4062552b04908dafb19f8",
		MinScore: 0.4, how: decoding{threshold: 0.2, unclip: 1.4, maxRegions: 3000},
		order: bgr, mean: bgrMeans, std: bgrStds,
	},
	{
		Name: "PP-OCRv6_small_det", File: "PP-OCRv6_small_det.onnx",
		SHA256:   "d73e0058b7a8086bbd57f3d10b8bcd4ff95363f67e06e2762b5e814fe9c9410e",
		MinScore: 0.45, how: decoding{threshold: 0.2, unclip: 1.4, maxRegions: 3000},
		order: bgr, mean: bgrMeans, std: bgrStds,
	},
	{
		Name: "PP-OCRv5_mobile_det", File: "PP-OCRv5_mobile_det.onnx",
		SHA256:   "a431985659dc921974177a95adcfbb90fd9e51989a5e04d70d0b75f597b6e61d",
		MinScore: 0.6, how: decoding{threshold: 0.3, unclip: 1.5, maxRegions: 1000},
		order: bgr, mean: bgrMeans, std: bgrStds,
	},
}

// Models returns the models this package runs, the recommended one first.
func Models() []Model { return slices.Clone(models) }

// identify returns the Model whose file data is, by its SHA-256.
func identify(data []byte) (Model, error) {
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	names := make([]string, len(models))
	for i, m := range models {
		if m.SHA256 == got {
			return m, nil
		}
		names[i] = m.File
	}
	return Model{}, fmt.Errorf("SHA-256 %s is not that of a known model (%s)", got, strings.Join(names, ", "))
}

// Defaults and limits of a [Config].
const (
	// DefaultLongEdge is the detection size when Config.LongEdge is 0.
	DefaultLongEdge = 960

	// MaxLongEdge is the largest detection size.
	MaxLongEdge = 4096

	// LongEdgeMultiple is what the detection size is rounded to: the model needs each side
	// of its input to be a multiple of it.
	LongEdgeMultiple = sizeMultiple

	maxIntraOpThreads = 1024
)

// Config says how [Open] loads a detector.
type Config struct {
	// Model is the path of the model file. It must be one of the [Models].
	Model string

	// ONNXRuntime is the path of the ONNX Runtime shared library. Empty uses MediaMolder's
	// discovery, as the face and object detectors do.
	ONNXRuntime string

	// MinScore is the score below which a line is not returned, from 0 to 1. 0 means the
	// model's own floor, Model.MinScore.
	MinScore float64

	// LongEdge is the size, in pixels, at which the model sees the picture's longer side.
	// The picture is scaled to it, up or down, keeping its shape. It is rounded to the
	// nearest multiple of LongEdgeMultiple, and what is used is reported by
	// Detector.LongEdge. 0 means DefaultLongEdge. Text only a few pixels high at this size
	// is missed, so a larger value finds smaller text; it costs more time, in proportion
	// to the pixels. docs/text-detection.md has the measurements.
	LongEdge int

	// IntraOpThreads caps the CPU threads one detection uses: a whole number from 1 to
	// 1024. 0 leaves the runtime's default, which is every core.
	IntraOpThreads int
}

// resolved returns c with its detection size defaulted and rounded, or an error naming the
// field that cannot be used. MinScore's default is the model's, so it is left for Open.
func (c Config) resolved() (Config, error) {
	if c.Model == "" {
		return c, errors.New("text: Config.Model is empty")
	}
	if math.IsNaN(c.MinScore) || c.MinScore < 0 || c.MinScore > 1 {
		return c, fmt.Errorf("text: Config.MinScore %g is not from 0 to 1", c.MinScore)
	}
	if c.LongEdge < 0 || c.LongEdge > MaxLongEdge {
		return c, fmt.Errorf("text: Config.LongEdge %d is not from 0 to %d", c.LongEdge, MaxLongEdge)
	}
	if c.LongEdge == 0 {
		c.LongEdge = DefaultLongEdge
	}
	c.LongEdge = max((c.LongEdge+sizeMultiple/2)/sizeMultiple, 1) * sizeMultiple
	if c.IntraOpThreads < 0 || c.IntraOpThreads > maxIntraOpThreads {
		return c, fmt.Errorf("text: Config.IntraOpThreads %d is not a whole number from 0 to %d", c.IntraOpThreads, maxIntraOpThreads)
	}
	return c, nil
}

// maxSide is the longest side of a picture that is taken: it keeps width*height*4 inside
// an int64.
const maxSide = 1 << 24

// packedRGB returns rgb as a picture, or an error when it is not width*height*3 bytes.
func packedRGB(rgb []byte, width, height int) (pixels, error) {
	if width <= 0 || height <= 0 || width > maxSide || height > maxSide {
		return pixels{}, fmt.Errorf("text: invalid image dimensions %d×%d", width, height)
	}
	if want := int64(width) * int64(height) * 3; int64(len(rgb)) != want {
		return pixels{}, fmt.Errorf("text: %d bytes of RGB for %d×%d, want %d", len(rgb), width, height, want)
	}
	return pixels{pix: rgb, stride: width * 3, bpp: 3, width: width, height: height}, nil
}

// rgbaPixels returns m as a picture read where it lies, or an error when its buffer does
// not hold its rectangle. Nothing is multiplied until it is known to fit, since a stride or
// a rectangle can be any int.
func rgbaPixels(m *image.RGBA) (pixels, error) {
	w, h, n := m.Rect.Dx(), m.Rect.Dy(), len(m.Pix)
	if m.Rect.Empty() || w <= 0 || h <= 0 || w > maxSide || h > maxSide {
		return pixels{}, fmt.Errorf("text: invalid image dimensions %d×%d", w, h)
	}
	if w > n/4 || m.Stride < 4*w || (n-4*w)/m.Stride < h-1 {
		return pixels{}, errors.New("text: the image's pixel buffer does not hold its rectangle")
	}
	return pixels{pix: m.Pix, stride: m.Stride, bpp: 4, width: w, height: h}, nil
}
