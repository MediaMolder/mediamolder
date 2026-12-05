//
//            PySceneDetect: Python-Based Video Scene Detector
//  -------------------------------------------------------------------
//     [  Site:   https://scenedetect.com                           ]
//     [  Docs:   https://scenedetect.com/docs/                     ]
//     [  Github: https://github.com/Breakthrough/PySceneDetect/    ]
//
// Copyright (C) 2025 Brandon Castellano <http://www.bcastell.com>.
// PySceneDetect is licensed under the BSD 3-Clause License; see the
// included LICENSE file, or visit one of the above pages for details.
// License: https://github.com/Breakthrough/PySceneDetect/blob/main/LICENSE
//

package goscenedetect

// Ported from scenedetect/detector.py.

import (
	"fmt"
	"math"
)

// SceneDetector is the interface all scene detection algorithms must implement.
//
// Each call to ProcessFrame advances the detector's state machine by one frame.
// Cuts may be reported up to EventBufferLength frames before the current
// timecode; the caller must buffer frames accordingly.
//
// Ported from scenedetect/detector.py, class SceneDetector.
type SceneDetector interface {
	// ProcessFrame advances the detector by one frame.
	// Returns zero or more timecodes where scene cuts were detected.
	// Returned timecodes may be as early as EventBufferLength frames before t.
	ProcessFrame(t FrameTimecode, frame *FrameData) ([]FrameTimecode, error)

	// PostProcess is called once after the last frame has been processed.
	// Returns any remaining buffered cut timecodes.
	PostProcess(t FrameTimecode) ([]FrameTimecode, error)

	// GetMetrics returns the names of per-frame statistics this detector writes
	// to the StatsManager (if one is attached).
	GetMetrics() []string

	// EventBufferLength returns the maximum number of frames by which a
	// reported cut may lag behind the current ProcessFrame call.
	// For most detectors this is 0; AdaptiveDetector uses window_width.
	EventBufferLength() int64
}

// FlashFilterMode controls how FlashFilter enforces the minimum scene length.
// Ported from scenedetect/detector.py, FlashFilter.Mode.
type FlashFilterMode int

const (
	// FlashFilterModeMerge merges rapid-fire cuts so only the last frame of the
	// above-threshold region is emitted once the below-threshold region is long
	// enough. Preserves cuts when the scene length is genuinely met.
	FlashFilterModeMerge FlashFilterMode = iota

	// FlashFilterModeSuppress suppresses a cut entirely until min_scene_len
	// frames have elapsed since the previous cut.
	FlashFilterModeSuppress
)

// FlashFilter enforces a minimum scene length, filtering out cuts that occur
// too close together (e.g. camera flashes, stroboscopic effects).
//
// Ported from scenedetect/detector.py, class FlashFilter.
//
// The length parameter to NewFlashFilter accepts any TimecodeLike value; see
// ParseMinLength. A length in frames is compared as a frame count and a
// length in seconds is compared as elapsed time, as PySceneDetect does.
type FlashFilter struct {
	mode   FlashFilterMode
	length MinLength

	// State machine.
	lastAbove    FrameTimecode
	hasLastAbove bool

	mergeEnabled   bool
	mergeTriggered bool
	mergeStart     FrameTimecode // valid only when mergeTriggered == true
}

// NewFlashFilter creates a FlashFilter.
//
// mode selects MERGE or SUPPRESS behaviour.
// length is a TimecodeLike: int, int64, float64 (seconds), string, or FrameTimecode.
// Pass length = 0 (or 0.0) to disable the filter.
//
// Ported from scenedetect/detector.py, FlashFilter.__init__.
func NewFlashFilter(mode FlashFilterMode, length any) (FlashFilter, error) {
	l, err := ParseMinLength(length)
	if err != nil {
		return FlashFilter{}, fmt.Errorf("goscenedetect: FlashFilter: %w", err)
	}
	return FlashFilter{mode: mode, length: l}, nil
}

// isDisabled reports whether the filter is effectively disabled (length <= 0).
func (f *FlashFilter) isDisabled() bool { return f.length.IsZero() }

// MaxBehind returns the maximum number of frames by which a reported cut may
// lag behind the currently processed frame.  Used as EventBufferLength. It
// is never negative: a zero or negative length disables the filter.
//
// Ported from scenedetect/detector.py, FlashFilter.max_behind.
func (f *FlashFilter) MaxBehind() int64 {
	if f.mode == FlashFilterModeSuppress || f.isDisabled() {
		return 0
	}
	if f.length.IsSeconds() {
		// The frame rate is not known here; assume at most 240 fps (same as Python).
		frames := math.Ceil(f.length.Seconds() * 240.0)
		if frames >= math.MaxInt64 {
			return math.MaxInt64
		}
		return int64(frames)
	}
	return f.length.Frames()
}

// Filter processes one frame and returns any cut timecodes produced.
// aboveThreshold should be true when the detector's score exceeds its threshold.
//
// Ported from scenedetect/detector.py, FlashFilter.filter.
func (f *FlashFilter) Filter(t FrameTimecode, aboveThreshold bool) []FrameTimecode {
	if f.isDisabled() {
		if aboveThreshold {
			return []FrameTimecode{t}
		}
		return nil
	}

	// Initialise lastAbove on the very first frame.
	if !f.hasLastAbove {
		f.lastAbove = t
		f.hasLastAbove = true
	}

	switch f.mode {
	case FlashFilterModeMerge:
		return f.filterMerge(t, aboveThreshold)
	case FlashFilterModeSuppress:
		return f.filterSuppress(t, aboveThreshold)
	default:
		panic(fmt.Sprintf("goscenedetect: FlashFilter: unhandled mode %d", f.mode))
	}
}

// filterSuppress implements SUPPRESS mode.
// A cut is emitted only when the frame is above threshold AND at least
// minFrames have elapsed since the previous emitted cut.
//
// Ported from scenedetect/detector.py, FlashFilter._filter_suppress.
func (f *FlashFilter) filterSuppress(t FrameTimecode, aboveThreshold bool) []FrameTimecode {
	minLengthMet := f.length.Met(f.lastAbove, t)

	if !(aboveThreshold && minLengthMet) {
		return nil
	}
	f.lastAbove = t
	return []FrameTimecode{t}
}

// filterMerge implements MERGE mode.
//
// When a cut is found too close to the previous one, the filter enters a
// "merge triggered" state and defers emitting until a below-threshold region
// of sufficient length confirms the scene actually ended.
//
// Ported from scenedetect/detector.py, FlashFilter._filter_merge.
func (f *FlashFilter) filterMerge(t FrameTimecode, aboveThreshold bool) []FrameTimecode {
	// Evaluate BEFORE updating lastAbove.
	minLengthMet := f.length.Met(f.lastAbove, t)

	// Always advance lastAbove to the most recent above-threshold frame.
	if aboveThreshold {
		f.lastAbove = t
	}

	if f.mergeTriggered {
		// We're in the merge-buffering state.  Wait until:
		//  (a) the current frame is below threshold — confirmed scene end, AND
		//  (b) enough frames have passed since lastAbove (min_length_met), AND
		//  (c) the merge region itself is long enough.
		if minLengthMet && !aboveThreshold && f.length.Met(f.mergeStart, f.lastAbove) {
			f.mergeTriggered = false
			return []FrameTimecode{f.lastAbove}
		}
		return nil
	}

	if !aboveThreshold {
		return nil
	}

	// Frame is above threshold.
	if minLengthMet {
		// Scene is long enough: emit cut and allow future merging.
		f.mergeEnabled = true
		return []FrameTimecode{t}
	}

	// Not enough frames since the last cut: begin merging if a previous cut
	// exists (mergeEnabled is set after the first emitted cut).
	if f.mergeEnabled {
		f.mergeTriggered = true
		f.mergeStart = t
	}
	return nil
}
