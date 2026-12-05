//
//            PySceneDetect: Python-Based Video Scene Detector
//  -------------------------------------------------------------------
//     [  Site:   https://scenedetect.com                           ]
//     [  Docs:   https://scenedetect.com/docs/                     ]
//     [  Github: https://github.com/Breakthrough/PySceneDetect/    ]
//
// Copyright (C) 2018-2024 Brandon Castellano <http://www.bcastell.com>.
// PySceneDetect is licensed under the BSD 3-Clause License; see the
// included LICENSE file, or visit one of the above pages for details.
// License: https://github.com/Breakthrough/PySceneDetect/blob/main/LICENSE

// Package detectors provides scene detection algorithms ported from PySceneDetect.
package detectors

// Ported from scenedetect/detectors/content_detector.py.

import (
	"fmt"
	"math"

	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
	imgmath "github.com/MediaMolder/MediaMolder/go_scene_detect/internal"
)

// ContentWeights holds the per-channel weights used when computing the frame
// score. Mirrors ContentDetector.Components (a NamedTuple) in content_detector.py.
type ContentWeights struct {
	DeltaHue   float64 // weight for the HSV hue channel        (default 1.0)
	DeltaSat   float64 // weight for the HSV saturation channel (default 1.0)
	DeltaLum   float64 // weight for the HSV value/luma channel (default 1.0)
	DeltaEdges float64 // weight for the Canny edge-map channel (default 0.0)
}

var (
	// DefaultContentWeights weights all HSV channels equally with no edge
	// component. Equivalent to Python's DEFAULT_COMPONENT_WEIGHTS.
	DefaultContentWeights = ContentWeights{DeltaHue: 1, DeltaSat: 1, DeltaLum: 1}

	// LumaOnlyWeights weights only the luma (HSV value) channel.
	// Equivalent to Python's LUMA_ONLY_WEIGHTS.
	LumaOnlyWeights = ContentWeights{DeltaLum: 1}
)

// validate applies the checks ContentDetector.__init__ makes on weights.
func (w ContentWeights) validate() error {
	nonZero := false
	for _, v := range [...]float64{w.DeltaHue, w.DeltaSat, w.DeltaLum, w.DeltaEdges} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return fmt.Errorf("weights must be finite and non-negative")
		}
		nonZero = nonZero || v != 0
	}
	if !nonZero {
		return fmt.Errorf("at least one weight must be non-zero")
	}
	return nil
}

// HSVKernel selects which OpenCV build's BGR→HSV arithmetic a detector
// reproduces. OpenCV's 8-bit saturation is not identical on every
// architecture, and PySceneDetect inherits whichever its OpenCV provides.
type HSVKernel = imgmath.HSVKernel

const (
	// HSVGeneric matches OpenCV's portable code, used on x86-64. Default.
	HSVGeneric = imgmath.HSVGeneric
	// HSVCarotene matches OpenCV's AArch64 builds (Carotene HAL). Saturation
	// differs from HSVGeneric by one level for 0.04% of colours.
	HSVCarotene = imgmath.HSVCarotene
)

// ContentDetector detects fast cuts by computing a weighted frame score across
// HSV colour channels and an optional Canny-edge map.
//
// Ported from scenedetect/detectors/content_detector.py.
// Copyright (C) 2018-2024 Brandon Castellano.
type ContentDetector struct {
	threshold   float64
	weights     ContentWeights
	flashFilter psd.FlashFilter
	hsvKernel   HSVKernel

	// kernelSize is 0 until the first edge detection when no size was given;
	// thereafter it holds the fixed dilation kernel size (matches Python's
	// lazy "if self._kernel is None" initialisation).
	kernelSize int

	// Per-frame state — valid after the first ProcessFrame call.
	lastH     []byte
	lastS     []byte
	lastLum   []byte
	lastEdges []byte // nil when edges were not calculated
	hasLast   bool
	lastScore float64

	// Optional per-frame statistics recording.
	stats *psd.StatsManager
}

// NewContentDetector creates a ContentDetector with the given configuration.
//
//   - threshold: frame score that triggers a cut (Python default 27.0).
//   - minSceneLen: minimum scene length as a TimecodeLike (int frames,
//     float64 seconds, string like "0.6s", or FrameTimecode). Pass 0 to disable.
//   - weights: per-channel score weights; use DefaultContentWeights for typical
//     use and LumaOnlyWeights for Python's luma_only=True. Each weight must be
//     finite and non-negative, and at least one must be non-zero.
//   - kernelSize: dilation kernel size, an odd integer >= 3; 0 = choose from
//     the frame resolution (Python's None).
//   - filterMode: FlashFilterModeMerge or FlashFilterModeSuppress.
func NewContentDetector(
	threshold float64,
	minSceneLen any,
	weights ContentWeights,
	kernelSize int,
	filterMode psd.FlashFilterMode,
) (*ContentDetector, error) {
	if err := weights.validate(); err != nil {
		return nil, fmt.Errorf("content_detector: %w", err)
	}
	if kernelSize != 0 && (kernelSize < 3 || kernelSize%2 == 0) {
		return nil, fmt.Errorf("content_detector: kernel_size must be odd integer >= 3, got %d", kernelSize)
	}
	ff, err := psd.NewFlashFilter(filterMode, minSceneLen)
	if err != nil {
		return nil, err
	}
	return &ContentDetector{
		threshold:   threshold,
		weights:     weights,
		kernelSize:  kernelSize,
		flashFilter: ff,
	}, nil
}

// SetStats attaches an optional StatsManager for per-frame metric recording.
// Must be called before the first ProcessFrame call. As in PySceneDetect,
// attaching one also turns on edge detection so delta_edges is recorded even
// when its weight is zero.
func (d *ContentDetector) SetStats(s *psd.StatsManager) {
	d.stats = s
	if s != nil {
		s.RegisterMetrics(d.GetMetrics())
	}
}

// SetHSVKernel chooses the OpenCV build whose BGR→HSV conversion is
// reproduced. Call it before the first ProcessFrame. The default, HSVGeneric,
// matches PySceneDetect on x86-64; use HSVCarotene to match it on AArch64.
func (d *ContentDetector) SetHSVKernel(k HSVKernel) { d.hsvKernel = k }

// Score returns the frame score computed during the most recent ProcessFrame
// call. It is 0 for the first frame.
func (d *ContentDetector) Score() float64 { return d.lastScore }

// calculateFrameScore ports ContentDetector._calculate_frame_score: the
// weighted mean HSV (and edge) difference from the previous frame, 0.0 for
// the first frame.
func (d *ContentDetector) calculateFrameScore(t psd.FrameTimecode, frame *psd.FrameData) float64 {
	H, S, lum := imgmath.BGRToHSVPlanesKernel(frame.BGR, frame.Width, frame.Height, d.hsvKernel)

	// Performance: only calculate edges if we have to.
	var edges []byte
	if d.weights.DeltaEdges > 0 || d.stats != nil {
		if d.kernelSize == 0 {
			d.kernelSize = imgmath.EstimatedKernelSize(frame.Width, frame.Height)
		}
		edges = imgmath.DetectEdges(lum, frame.Width, frame.Height, d.kernelSize)
	}

	if !d.hasLast {
		// Need another frame to compare with for score calculation.
		d.lastH, d.lastS, d.lastLum, d.lastEdges = H, S, lum, edges
		d.hasLast = true
		return 0.0
	}

	dHue := imgmath.MeanPixelDistance(H, d.lastH)
	dSat := imgmath.MeanPixelDistance(S, d.lastS)
	dLum := imgmath.MeanPixelDistance(lum, d.lastLum)
	var dEdges float64
	if edges != nil && d.lastEdges != nil {
		dEdges = imgmath.MeanPixelDistance(edges, d.lastEdges)
	}

	// sum(component * weight) / sum(|weight|). Each product is converted
	// explicitly so it cannot be fused into the following addition; the
	// score then rounds exactly as Python's does on every architecture.
	w := d.weights
	score := float64(dHue * w.DeltaHue)
	score += float64(dSat * w.DeltaSat)
	score += float64(dLum * w.DeltaLum)
	score += float64(dEdges * w.DeltaEdges)
	score /= math.Abs(w.DeltaHue) + math.Abs(w.DeltaSat) + math.Abs(w.DeltaLum) + math.Abs(w.DeltaEdges)

	if d.stats != nil {
		d.stats.SetMetrics(t.FrameNum(), map[string]float64{
			"content_val": score,
			"delta_hue":   dHue,
			"delta_sat":   dSat,
			"delta_lum":   dLum,
			"delta_edges": dEdges,
		})
	}

	d.lastH, d.lastS, d.lastLum, d.lastEdges = H, S, lum, edges
	return score
}

// ProcessFrame implements SceneDetector.
//
// The first frame scores 0.0. Every frame, including the first, goes through
// the FlashFilter, so the minimum scene length is measured from frame 0.
func (d *ContentDetector) ProcessFrame(t psd.FrameTimecode, frame *psd.FrameData) ([]psd.FrameTimecode, error) {
	d.lastScore = d.calculateFrameScore(t, frame)
	return d.flashFilter.Filter(t, d.lastScore >= d.threshold), nil
}

// PostProcess implements SceneDetector.
func (d *ContentDetector) PostProcess(_ psd.FrameTimecode) ([]psd.FrameTimecode, error) {
	return nil, nil
}

// GetMetrics implements SceneDetector.
// Returns the names of per-frame statistics written to the StatsManager.
func (d *ContentDetector) GetMetrics() []string {
	return []string{"content_val", "delta_hue", "delta_sat", "delta_lum", "delta_edges"}
}

// EventBufferLength implements SceneDetector.
func (d *ContentDetector) EventBufferLength() int64 {
	return d.flashFilter.MaxBehind()
}
