// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import (
	"image"

	"github.com/MediaMolder/MediaMolder/blur"
)

// measureBlur sets Blur and BlurMeasured on each of faces from img, the picture they were
// found in: the measure of each face's [Face.FeatureRect], or none when that region cannot
// be measured.
func measureBlur(img image.Image, faces []Face) {
	for i := range faces {
		m, err := blur.Region(img, faces[i].FeatureRect())
		faces[i].Blur, faces[i].BlurMeasured = m, err == nil
	}
}
