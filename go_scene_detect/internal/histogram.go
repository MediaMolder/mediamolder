//
//            PySceneDetect: Python-Based Video Scene Detector
//  -------------------------------------------------------------------
//     [  Site:   https://scenedetect.com                           ]
//     [  Docs:   https://scenedetect.com/docs/                     ]
//     [  Github: https://github.com/Breakthrough/PySceneDetect/    ]
//
// Copyright (C) 2014-2024 Brandon Castellano <http://www.bcastell.com>.
// PySceneDetect is licensed under the BSD 3-Clause License; see the
// included LICENSE file, or visit one of the above pages for details.
// License: https://github.com/Breakthrough/PySceneDetect/blob/main/LICENSE

// Parts of this file reproduce arithmetic from OpenCV <https://opencv.org>,
// Copyright (C) 2000-2025 Intel Corporation, Willow Garage Inc., NVIDIA
// Corporation, Itseez Inc., OpenCV Foundation and others, licensed under the
// Apache License 2.0. They were rewritten in Go and changed for this package.
// See ../NOTICE and ../LICENSE-APACHE-2.0.

package imgmath

import "math"

// CalcHist builds a bins-bin histogram of a GRAY8 plane over the range
// [0, 256) and normalises it to unit L2 norm in float32.
//
// Equivalent to:
//
//	h = cv2.calcHist([channel], [0], None, [bins], [0, 256])
//	h = cv2.normalize(h, h).flatten()
func CalcHist(gray []byte, bins int) []float32 {
	if bins <= 0 {
		return nil
	}
	hist := make([]float32, bins)
	counts := make([]int, bins)
	for _, v := range gray {
		// cvFloor(v * bins/256.0): exact in integers.
		counts[int(v)*bins/256]++
	}
	var sumSq float64
	for _, c := range counts {
		sumSq += float64(c) * float64(c)
	}
	// cv::normalize(NORM_L2, alpha=1): scale = 1/norm, applied in float32.
	var scale float32
	if norm := math.Sqrt(sumSq); norm > 2.220446049250313e-16 {
		scale = float32(1 / norm)
	}
	for i, c := range counts {
		hist[i] = float32(c) * scale
	}
	return hist
}

// CompareHistCorrel returns the correlation between two histograms, as
// cv2.compareHist(h1, h2, cv2.HISTCMP_CORREL) computes it:
//
//	num    = Σ h1·h2 − (Σh1)(Σh2)/N
//	denom² = (Σ h1² − (Σh1)²/N) · (Σ h2² − (Σh2)²/N)
//	result = num / sqrt(denom²), or 1 when denom² is ~0
//
// Two flat histograms therefore compare as identical (1), not as unrelated.
func CompareHistCorrel(h1, h2 []float32) float64 {
	n := len(h1)
	if n == 0 || len(h2) != n {
		return 0
	}
	var s1, s2, s11, s12, s22 float64
	for i := 0; i < n; i++ {
		a, b := float64(h1[i]), float64(h2[i])
		s12 += float64(a * b)
		s1 += a
		s11 += float64(a * a)
		s2 += b
		s22 += float64(b * b)
	}
	scale := 1 / float64(n)
	num := s12 - float64(s1*s2*scale)
	denom2 := (s11 - float64(s1*s1*scale)) * (s22 - float64(s2*s2*scale))
	if math.Abs(denom2) > 2.220446049250313e-16 {
		return num / math.Sqrt(denom2)
	}
	return 1
}
