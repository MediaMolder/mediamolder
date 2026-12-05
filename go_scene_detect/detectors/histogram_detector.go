//
//            PySceneDetect: Python-Based Video Scene Detector
//  -------------------------------------------------------------------
//     [  Site:   https://scenedetect.com                           ]
//     [  Docs:   https://scenedetect.com/docs/                     ]
//     [  Github: https://github.com/Breakthrough/PySceneDetect/    ]
//
// Copyright (C) 2021 Brandon Castellano <http://www.bcastell.com>.
// PySceneDetect is licensed under the BSD 3-Clause License; see the
// included LICENSE file, or visit one of the above pages for details.
// License: https://github.com/Breakthrough/PySceneDetect/blob/main/LICENSE

package detectors

// Ported from scenedetect/detectors/histogram_detector.py.

import (
	"fmt"
	"math"

	imgmath "github.com/MediaMolder/MediaMolder/go_scene_detect/internal"

	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
)

// HistogramDetector detects scene cuts by comparing per-frame luminance
// histograms using the correlation metric.  Mirrors HistogramDetector in
// histogram_detector.py.
//
// Algorithm:
//  1. Convert the frame to YUV and take the Y channel (cv2.COLOR_BGR2YUV).
//  2. Build a `bins`-bin histogram of Y, normalised to unit L2 norm.
//  3. Correlate consecutive histograms (cv2.HISTCMP_CORREL).
//  4. Fire a cut when correlation ≤ internalThreshold (= 1 − threshold_input)
//     and min_scene_len is satisfied.
//
// The user-facing `threshold` is the maximum tolerated *difference* between
// frames (default 0.20).  Internally it is stored inverted:
//
//	internalThreshold = max(0, min(1, 1 − threshold))
//
// so that threshold=0.20 means "cut when correlation ≤ 0.80".
type HistogramDetector struct {
	threshold   float64 // internal: max(0, min(1, 1−threshold_input))
	bins        int     // number of histogram bins (default 128)
	metricKey   string  // e.g. "hist_diff [bins=128]"
	minSceneLen psd.MinLength

	stats *psd.StatsManager

	// State
	lastHist     []float32 // histogram of the previous frame; nil = first frame
	lastCut      psd.FrameTimecode
	hasLastCut   bool
	lastHistDiff float64 // most recently computed correlation
}

// NewHistogramDetector constructs a HistogramDetector.
//
//   - threshold:   maximum tolerated frame-to-frame difference in [0,1]
//     (default 0.20).  Internally stored as 1−threshold.
//   - bins:        number of histogram bins (default 128).
//   - minSceneLen: minimum scene length as a TimecodeLike (default 15).
func NewHistogramDetector(threshold float64, bins int, minSceneLen any) (*HistogramDetector, error) {
	if bins < 1 {
		return nil, fmt.Errorf("histogram_detector: bins must be ≥ 1, got %d", bins)
	}
	minLen, err := psd.ParseMinLength(minSceneLen)
	if err != nil {
		return nil, fmt.Errorf("histogram_detector: min_scene_len: %w", err)
	}
	return &HistogramDetector{
		threshold:   math.Max(0.0, math.Min(1.0, 1.0-threshold)),
		bins:        bins,
		metricKey:   fmt.Sprintf("hist_diff [bins=%d]", bins),
		minSceneLen: minLen,
	}, nil
}

// SetStats attaches a StatsManager for per-frame metric recording.
func (d *HistogramDetector) SetStats(s *psd.StatsManager) { d.stats = s }

// GetMetrics returns the metric keys written by this detector.
func (d *HistogramDetector) GetMetrics() []string { return []string{d.metricKey} }

// EventBufferLength returns 0; HistogramDetector emits cuts immediately.
func (d *HistogramDetector) EventBufferLength() int64 { return 0 }

// LastHistDiff returns the correlation computed for the most recently
// processed frame pair.  Returns 0 before the second frame.
func (d *HistogramDetector) LastHistDiff() float64 { return d.lastHistDiff }

// ProcessFrame implements psd.SceneDetector.
func (d *HistogramDetector) ProcessFrame(t psd.FrameTimecode, frame *psd.FrameData) ([]psd.FrameTimecode, error) {
	if !d.hasLastCut {
		d.lastCut = t
		d.hasLastCut = true
	}

	hist := imgmath.CalcHist(imgmath.BGRToLuma(frame.BGR, frame.Width, frame.Height), d.bins)

	var cuts []psd.FrameTimecode

	if d.lastHist != nil {
		corr := imgmath.CompareHistCorrel(d.lastHist, hist)
		d.lastHistDiff = corr

		if corr <= d.threshold && d.minSceneLen.Met(d.lastCut, t) {
			cuts = append(cuts, t)
			d.lastCut = t
		}

		if d.stats != nil {
			d.stats.SetMetrics(t.FrameNum(), map[string]float64{d.metricKey: corr})
		}
	}

	d.lastHist = hist
	return cuts, nil
}

// PostProcess implements psd.SceneDetector.  HistogramDetector has no deferred cuts.
func (d *HistogramDetector) PostProcess(_ psd.FrameTimecode) ([]psd.FrameTimecode, error) {
	return nil, nil
}
