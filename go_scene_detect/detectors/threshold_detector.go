//
//            PySceneDetect: Python-Based Video Scene Detector
//  -------------------------------------------------------------------
//     [  Site:   https://scenedetect.com                           ]
//     [  Docs:   https://scenedetect.com/docs/                     ]
//     [  Github: https://github.com/Breakthrough/PySceneDetect/    ]
//
// Copyright (C) 2018 Brandon Castellano <http://www.bcastell.com>.
// PySceneDetect is licensed under the BSD 3-Clause License; see the
// included LICENSE file, or visit one of the above pages for details.
// License: https://github.com/Breakthrough/PySceneDetect/blob/main/LICENSE

package detectors

// Ported from scenedetect/detectors/threshold_detector.py.

import (
	"fmt"
	"math"

	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
)

// thresholdValueKey is the per-frame stat written to StatsManager.
// Matches Python's ThresholdDetector.THRESHOLD_VALUE_KEY = "average_rgb".
const thresholdValueKey = "average_rgb"

// ThresholdMethod controls whether ThresholdDetector looks for fades to black
// (FLOOR, the default) or fades to white (CEILING).
type ThresholdMethod int

const (
	// ThresholdMethodFloor detects a fade-out when average brightness falls
	// below the threshold (fade-to-black). This is the default.
	ThresholdMethodFloor ThresholdMethod = 0

	// ThresholdMethodCeiling detects a fade-out when average brightness rises
	// above the threshold (fade-to-white / flash detection).
	ThresholdMethodCeiling ThresholdMethod = 1
)

// ThresholdDetector detects cuts based on average frame brightness crossing a
// threshold. It finds fade-in / fade-out transitions: a cut is emitted each time
// the brightness transitions from a "fade-out" state back to a "fade-in" state.
// The cut timecode is positioned between the two states using fade_bias.
//
// Ported from scenedetect/detectors/threshold_detector.py.
// Copyright (C) 2018 Brandon Castellano.
type ThresholdDetector struct {
	threshold     float64 // truncated to an integer, as Python stores int(threshold)
	method        ThresholdMethod
	fadeBias      float64
	addFinalScene bool
	minSceneLen   psd.MinLength
	minOutLength  psd.MinLength

	stats *psd.StatsManager

	// State machine fields — mirror Python's instance variables.
	processedFrame  bool
	lastSceneCut    psd.FrameTimecode
	hasLastSceneCut bool
	lastFadeType    string // "in" or "out"; empty = not yet set
	lastFadeFrame   psd.FrameTimecode

	// lastAvgRGB is the average_rgb value computed for the most recent frame.
	lastAvgRGB float64
}

// NewThresholdDetector creates a ThresholdDetector.
//
//   - threshold: average brightness threshold in [0, 255] (default 12). Any
//     fractional part is discarded.
//   - minSceneLen: minimum scene length as a TimecodeLike; pass 0 to disable.
//   - fadeBias: [-1.0, 1.0]; -1 places the cut at the fade-out frame,
//     0 at the midpoint, and +1 at the fade-in frame.
//   - addFinalScene: if true, PostProcess emits a cut when the video ends on
//     a fade-out (only effective when using the detector directly or via
//     SceneManager; the processors.Processor wrapper cannot return this cut).
//   - method: ThresholdMethodFloor (detect fade-to-black) or
//     ThresholdMethodCeiling (detect fade-to-white).
//   - minOutLength: minimum time in the faded-out state before a cut is
//     added, in the same forms as minSceneLen. Shorter fades are ignored.
//     Pass 0 to allow fades of any duration. Must not be negative.
func NewThresholdDetector(
	threshold float64,
	minSceneLen any,
	fadeBias float64,
	addFinalScene bool,
	method ThresholdMethod,
	minOutLength any,
) (*ThresholdDetector, error) {
	if fadeBias < -1.0 || fadeBias > 1.0 {
		return nil, fmt.Errorf("threshold_detector: fade_bias must be in [-1.0, 1.0], got %g", fadeBias)
	}
	if method != ThresholdMethodFloor && method != ThresholdMethodCeiling {
		return nil, fmt.Errorf("threshold_detector: unknown method %d", method)
	}
	minLen, err := psd.ParseMinLength(minSceneLen)
	if err != nil {
		return nil, fmt.Errorf("threshold_detector: min_scene_len: %w", err)
	}
	minOut, err := psd.ParseMinLength(minOutLength)
	if err != nil {
		return nil, fmt.Errorf("threshold_detector: min_out_length: %w", err)
	}
	if minOut.IsNegative() {
		return nil, fmt.Errorf("threshold_detector: min_out_length must be non-negative")
	}
	return &ThresholdDetector{
		threshold:     math.Trunc(threshold),
		method:        method,
		fadeBias:      fadeBias,
		addFinalScene: addFinalScene,
		minSceneLen:   minLen,
		minOutLength:  minOut,
	}, nil
}

// SetStats attaches a StatsManager and registers the "average_rgb" metric key.
func (d *ThresholdDetector) SetStats(s *psd.StatsManager) {
	d.stats = s
	if s != nil {
		s.RegisterMetrics([]string{thresholdValueKey})
	}
}

// isFadeOut returns true when frameAvg represents a "fade out" for the
// configured method.
//
//   - FLOOR:   fade-out when avg < threshold  (dim frame → going to black)
//   - CEILING: fade-out when avg ≥ threshold  (bright frame → going to white)
func (d *ThresholdDetector) isFadeOut(avg float64) bool {
	if d.method == ThresholdMethodFloor {
		return avg < d.threshold
	}
	return avg >= d.threshold
}

// ProcessFrame implements SceneDetector.
//
// Computes the mean of all B, G, R pixel values, tracks fade-in/fade-out state
// transitions, and emits a cut timecode when a fade-in follows a fade-out and
// both the scene and the fade-out lasted long enough.
func (d *ThresholdDetector) ProcessFrame(t psd.FrameTimecode, frame *psd.FrameData) ([]psd.FrameTimecode, error) {
	// Initialize last scene cut point at the beginning of the frames of interest.
	if !d.hasLastSceneCut {
		d.lastSceneCut = t
		d.hasLastSceneCut = true
	}

	// Reuse a previously stored average (e.g. a second pass over the same
	// StatsManager) instead of recomputing it.
	var frameAvg float64
	keys := []string{thresholdValueKey}
	if d.stats != nil && d.stats.MetricsExist(t.FrameNum(), keys) {
		frameAvg = d.stats.GetMetrics(t.FrameNum(), keys)[0]
	} else {
		frameAvg = computeFrameAvg(frame)
		if d.stats != nil {
			d.stats.SetMetrics(t.FrameNum(), map[string]float64{thresholdValueKey: frameAvg})
		}
	}
	d.lastAvgRGB = frameAvg

	var cuts []psd.FrameTimecode

	if d.processedFrame {
		if d.lastFadeType == "in" && d.isFadeOut(frameAvg) {
			// Just faded out of a scene, wait for next fade in.
			d.lastFadeType = "out"
			d.lastFadeFrame = t

		} else if d.lastFadeType == "out" && !d.isFadeOut(frameAvg) {
			// Both the scene and the fade-out must meet their minimum durations.
			if d.minSceneLen.Met(d.lastSceneCut, t) && d.minOutLength.Met(d.lastFadeFrame, t) {
				// Just faded into a new scene: place the split between the
				// fade-out and fade-in using fade_bias, in frame numbers:
				//   split = f_out + round(duration * (1 + bias) / 2)
				// round is Python's, which sends a half to the even number.
				fOut := d.lastFadeFrame.FrameNum()
				duration := t.FrameNum() - fOut
				split := fOut + int64(math.RoundToEven(float64(duration)*(1.0+d.fadeBias)/2.0))
				splitTC, err := psd.NewFrameTimecode(split, t.FrameRate())
				if err != nil {
					return nil, fmt.Errorf("threshold_detector: split timecode: %w", err)
				}
				cuts = append(cuts, splitTC)
				d.lastSceneCut = t
			}
			d.lastFadeType = "in"
			d.lastFadeFrame = t
		}
	} else {
		// Initial state: faded out if the first frame is past the threshold for the method.
		d.lastFadeFrame = t
		if d.isFadeOut(frameAvg) {
			d.lastFadeType = "out"
		} else {
			d.lastFadeType = "in"
		}
	}
	d.processedFrame = true

	return cuts, nil
}

// PostProcess implements SceneDetector.
//
// If addFinalScene is true and the video ended on a fade-out, emits a cut at
// the fade-out frame, provided the scene met min_scene_len and the fade-out,
// counting the last processed frame t, met min_out_length. Mirrors Python's
// ThresholdDetector.post_process().
//
// Note: this cut cannot be surfaced through the processors.Processor wrapper
// (Close() returns only error). Use the detector directly or via SceneManager.
func (d *ThresholdDetector) PostProcess(t psd.FrameTimecode) ([]psd.FrameTimecode, error) {
	if !d.addFinalScene || d.lastFadeType != "out" {
		return nil, nil
	}

	// Python: "elapsed = timecode if self.last_scene_cut is None else timecode - self.last_scene_cut"
	elapsed := t.FrameNum()
	if d.hasLastSceneCut {
		elapsed = t.ElapsedFrames(d.lastSceneCut)
	}
	if !d.minSceneLen.MetFrames(elapsed, t.FrameRate()) {
		return nil, nil
	}
	// t is the last processed frame, so include it in the fade duration.
	if !d.minOutLength.Met(d.lastFadeFrame, t.AddFrames(1)) {
		return nil, nil
	}
	return []psd.FrameTimecode{d.lastFadeFrame}, nil
}

// LastAvgRGB returns the average_rgb value computed for the most recent frame.
// Returns 0 before any frame has been processed.
func (d *ThresholdDetector) LastAvgRGB() float64 {
	return d.lastAvgRGB
}

// GetMetrics implements SceneDetector.
func (d *ThresholdDetector) GetMetrics() []string {
	return []string{thresholdValueKey}
}

// EventBufferLength implements SceneDetector.
// ThresholdDetector always reports cuts at or before the current frame.
func (d *ThresholdDetector) EventBufferLength() int64 {
	return 0
}

// computeFrameAvg returns the mean of all B, G, R byte values in the frame.
// Equivalent to numpy.mean(frame_img) on a uint8 BGR ndarray.
func computeFrameAvg(frame *psd.FrameData) float64 {
	if len(frame.BGR) == 0 {
		return 0.0
	}
	var sum uint64
	for _, b := range frame.BGR {
		sum += uint64(b)
	}
	return float64(sum) / float64(len(frame.BGR))
}
