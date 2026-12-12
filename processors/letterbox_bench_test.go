// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"testing"
)

// The letterbox a 1280×736 model needs for each picture it is handed.
// Ref is the code letterboxTensorInto replaced.
var lbBenchSizes = []struct {
	name string
	w, h int
}{
	{"1280x720_unscaled", 1280, 720},
	{"960x540_enlarged", 960, 540},
	{"1920x1080_reduced", 1920, 1080},
}

func BenchmarkLetterboxTensorInto(b *testing.B) {
	dst := make([]float32, 3*1280*736)
	for _, c := range lbBenchSizes {
		for _, kind := range []string{"rgb", "rgba"} {
			img := lbSources(c.w, c.h, 1)[kind]
			b.Run(c.name+"/"+kind, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					letterboxTensorInto(dst, img, 1280, 736, 114, ResizeBilinear)
				}
			})
		}
	}
}

func BenchmarkLetterboxTensorRef(b *testing.B) {
	for _, c := range lbBenchSizes {
		img := lbSources(c.w, c.h, 1)["rgb"]
		b.Run(c.name+"/rgb", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				letterboxTensorRef(img, 1280, 736, 114, ResizeBilinear)
			}
		})
	}
}
