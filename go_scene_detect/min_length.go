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

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MinLength is a duration given as a PySceneDetect TimecodeLike: either a
// number of frames or a time in seconds. Detectors use it for min_scene_len
// and min_out_length.
//
// PySceneDetect never converts one form into the other. A frame count is
// compared with the number of frames elapsed, and a time is compared with the
// seconds elapsed; rounding seconds to a frame count first would let a cut
// through up to half a frame early. MinLength keeps the same distinction.
//
// Ported from the TimecodeLike handling in scenedetect/detector.py
// (FlashFilter.__init__, FlashFilter._min_length_met) and the FrameTimecode
// comparison operators in scenedetect/common.py.
type MinLength struct {
	frames int64
	secs   float64
	isSecs bool
}

// ParseMinLength converts a TimecodeLike value:
//   - nil                — zero (disabled)
//   - int / int64        — frames
//   - float64            — seconds; NaN and infinity are an error
//   - string of digits   — frames ("15")
//   - any other string   — seconds ("0.6s", "0.6", "00:00:00.600")
//   - FrameTimecode      — its time in seconds
func ParseMinLength(v any) (MinLength, error) {
	switch n := v.(type) {
	case nil:
		return MinLength{}, nil
	case MinLength:
		return n, nil
	case int:
		return MinLength{frames: int64(n)}, nil
	case int64:
		return MinLength{frames: n}, nil
	case float64:
		return secondsLength(n)
	case string:
		s := strings.TrimSpace(n)
		if isDigitString(s) {
			frames, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return MinLength{}, fmt.Errorf("invalid frame count %q: %w", s, err)
			}
			return MinLength{frames: frames}, nil
		}
		// The frame rate only matters for digit-only strings, handled above
		// (Python passes a placeholder of 100 fps here too).
		secs, err := parseTimecodeToSecs(s, 100.0)
		if err != nil {
			return MinLength{}, fmt.Errorf("invalid length %q: %w", s, err)
		}
		return secondsLength(secs)
	case FrameTimecode:
		return secondsLength(n.Seconds())
	}
	return MinLength{}, fmt.Errorf("unsupported length type %T", v)
}

// secondsLength makes a length from a time. NaN and infinity are rejected:
// no elapsed time compares as at least NaN, so such a length would suppress
// every cut without an error.
func secondsLength(secs float64) (MinLength, error) {
	if math.IsNaN(secs) || math.IsInf(secs, 0) {
		return MinLength{}, fmt.Errorf("length must be finite, got %v", secs)
	}
	return MinLength{secs: secs, isSecs: true}, nil
}

// IsSeconds reports whether the length was given as a time rather than as a
// frame count.
func (m MinLength) IsSeconds() bool { return m.isSecs }

// Frames returns the frame count, or 0 when the length is a time.
func (m MinLength) Frames() int64 { return m.frames }

// Seconds returns the time in seconds, or 0 when the length is a frame count.
func (m MinLength) Seconds() float64 { return m.secs }

// IsZero reports whether the length is zero or negative.
func (m MinLength) IsZero() bool {
	if m.isSecs {
		return m.secs <= 0
	}
	return m.frames <= 0
}

// IsNegative reports whether the length is below zero.
func (m MinLength) IsNegative() bool {
	if m.isSecs {
		return m.secs < 0
	}
	return m.frames < 0
}

// Met reports whether to is at least this length after from.
// Equivalent to the Python expression (to - from) >= length.
func (m MinLength) Met(from, to FrameTimecode) bool {
	return m.MetFrames(to.ElapsedFrames(from), to.FrameRate())
}

// MetFrames reports whether elapsed frames at the given frame rate amount to
// at least this length.
func (m MinLength) MetFrames(elapsed int64, fps float64) bool {
	if !m.isSecs {
		return elapsed >= m.frames
	}
	return float64(elapsed)/fps >= m.secs
}

// isDigitString reports whether s consists entirely of ASCII digit characters.
func isDigitString(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
