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

// Ported from scenedetect/detectors/adaptive_detector.py.

import (
	"fmt"
	"math"

	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
)

// bufferEntry holds a (timecode, content_val) pair for the AdaptiveDetector window.
type bufferEntry struct {
	timecode psd.FrameTimecode
	score    float64
}

// AdaptiveDetector detects cuts using a rolling-window ratio of adjacent frame
// content scores. Unlike ContentDetector's fixed threshold, the effective
// threshold adapts to the local motion level: a cut fires when the centre
// frame's score is significantly higher than its neighbours.
//
// Ported from scenedetect/detectors/adaptive_detector.py.
// Copyright (C) 2021 Brandon Castellano.
type AdaptiveDetector struct {
	// ContentDetector handles HSV conversion and scoring.
	// Initialised with threshold=255 and min_scene_len=0; its own cuts are
	// discarded and AdaptiveDetector decides from the adaptive ratio.
	ContentDetector

	adaptiveThreshold float64 // default 3.0
	minContentVal     float64 // default 15.0
	windowWidth       int     // default 2; must be >= 1
	adaptiveRatioKey  string  // e.g. "adaptive_ratio (w=2)" or "adaptive_ratio_lum (w=2)"
	minSceneLen       psd.MinLength

	// Rolling window buffer — capped at 1 + 2*windowWidth entries.
	buffer []bufferEntry

	// Min-scene-length tracking — mirrors Python's self._last_cut.
	lastCut    psd.FrameTimecode
	hasLastCut bool
}

// NewAdaptiveDetector creates an AdaptiveDetector.
//
//   - adaptiveThreshold: ratio that must be exceeded to trigger a cut (default 3.0).
//   - minSceneLen: minimum scene length as a TimecodeLike (int frames, float64
//     seconds, string like "0.6s", or FrameTimecode). Pass 0 to disable.
//   - windowWidth: number of frames before and after the target to average (default 2; min 1).
//   - minContentVal: minimum content_val the centre frame must meet (default 15.0).
//   - weights: per-channel weights forwarded to ContentDetector.
//   - lumaOnly: if true, only luma changes are scored: weights is replaced by
//     LumaOnlyWeights and the stats key gains a "_lum" suffix.
//   - kernelSize: dilation kernel size, an odd integer >= 3; 0 = auto.
func NewAdaptiveDetector(
	adaptiveThreshold float64,
	minSceneLen any,
	windowWidth int,
	minContentVal float64,
	weights ContentWeights,
	lumaOnly bool,
	kernelSize int,
) (*AdaptiveDetector, error) {
	if windowWidth < 1 {
		return nil, fmt.Errorf("adaptive_detector: window_width must be >= 1, got %d", windowWidth)
	}
	minLen, err := psd.ParseMinLength(minSceneLen)
	if err != nil {
		return nil, fmt.Errorf("adaptive_detector: min_scene_len: %w", err)
	}

	// luma_only overrides weights if both are set.
	lumaOnlySuffix := ""
	if lumaOnly {
		weights = LumaOnlyWeights
		lumaOnlySuffix = "_lum"
	}

	parent, err := NewContentDetector(255.0, 0, weights, kernelSize, psd.FlashFilterModeMerge)
	if err != nil {
		return nil, err
	}

	return &AdaptiveDetector{
		ContentDetector:   *parent,
		adaptiveThreshold: adaptiveThreshold,
		minContentVal:     minContentVal,
		windowWidth:       windowWidth,
		// Matches Python's ADAPTIVE_RATIO_KEY_TEMPLATE.
		adaptiveRatioKey: fmt.Sprintf("adaptive_ratio%s (w=%d)", lumaOnlySuffix, windowWidth),
		minSceneLen:      minLen,
	}, nil
}

// SetStats attaches a StatsManager and registers all metrics, including the
// adaptive_ratio key that is specific to this detector.
func (d *AdaptiveDetector) SetStats(s *psd.StatsManager) {
	d.ContentDetector.SetStats(s)
	if s != nil {
		s.RegisterMetrics([]string{d.adaptiveRatioKey})
	}
}

// ProcessFrame implements SceneDetector.
//
// Every frame's content score, including the first frame's 0.0, enters a
// rolling window. Once the window is full, the centre frame is a cut when
// its ratio to the mean of its neighbours and its own score both reach their
// thresholds, and it is at least min_scene_len after the previous cut.
func (d *AdaptiveDetector) ProcessFrame(t psd.FrameTimecode, frame *psd.FrameData) ([]psd.FrameTimecode, error) {
	if _, err := d.ContentDetector.ProcessFrame(t, frame); err != nil {
		return nil, err
	}
	score := d.ContentDetector.Score()

	// Initialize last scene cut point at the beginning of the frames of interest.
	if !d.hasLastCut {
		d.lastCut = t
		d.hasLastCut = true
	}

	required := 1 + 2*d.windowWidth
	d.buffer = append(d.buffer, bufferEntry{timecode: t, score: score})
	if len(d.buffer) < required {
		return nil, nil
	}
	d.buffer = d.buffer[len(d.buffer)-required:]

	target := d.buffer[d.windowWidth]
	var sum float64
	for i, e := range d.buffer {
		if i != d.windowWidth {
			sum += e.score
		}
	}
	avgWindowScore := sum / (2.0 * float64(d.windowWidth))

	// A zero average would divide by zero: the ratio is then the maximum
	// (255) when the centre frame is significant, else 0.
	var adaptiveRatio float64
	if math.Abs(avgWindowScore) < 0.00001 {
		if target.score >= d.minContentVal {
			adaptiveRatio = 255.0
		}
	} else {
		adaptiveRatio = math.Min(target.score/avgWindowScore, 255.0)
	}

	if d.ContentDetector.stats != nil {
		d.ContentDetector.stats.SetMetrics(target.timecode.FrameNum(), map[string]float64{
			d.adaptiveRatioKey: adaptiveRatio,
		})
	}

	thresholdMet := adaptiveRatio >= d.adaptiveThreshold && target.score >= d.minContentVal
	// Cuts are emitted at the target timecode (windowWidth behind t), and
	// the minimum length is measured to it, not to t.
	minLengthMet := d.minSceneLen.Met(d.lastCut, target.timecode)
	if thresholdMet && minLengthMet {
		d.lastCut = target.timecode
		return []psd.FrameTimecode{target.timecode}, nil
	}
	return nil, nil
}

// PostProcess implements SceneDetector.
func (d *AdaptiveDetector) PostProcess(_ psd.FrameTimecode) ([]psd.FrameTimecode, error) {
	return nil, nil
}

// GetMetrics implements SceneDetector.
// Returns ContentDetector's five metrics plus the adaptive_ratio key.
func (d *AdaptiveDetector) GetMetrics() []string {
	return append(d.ContentDetector.GetMetrics(), d.adaptiveRatioKey)
}

// EventBufferLength implements SceneDetector.
// AdaptiveDetector may report a cut up to windowWidth frames behind the current frame.
func (d *AdaptiveDetector) EventBufferLength() int64 {
	return int64(d.windowWidth)
}
