// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package detectors

import (
	"math"

	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
)

// ResolveMinSceneLen converts a TimecodeLike value to a frame count at the
// given frame rate, rounding a time in seconds to the nearest frame.
//
// The PySceneDetect detectors in this package do not use it: they compare a
// time as a time (see goscenedetect.MinLength). It is for callers that need
// one frame count up front.
func ResolveMinSceneLen(v any, fps float64) (int64, error) {
	l, err := psd.ParseMinLength(v)
	if err != nil {
		return 0, err
	}
	if l.IsSeconds() {
		return int64(math.Round(l.Seconds() * fps)), nil
	}
	return l.Frames(), nil
}
