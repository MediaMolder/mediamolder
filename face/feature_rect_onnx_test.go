// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build with_onnx

package face

import (
	"image"
	"testing"

	"github.com/MediaMolder/MediaMolder/blur"
)

// boxBlur averages each pixel of src with its neighbours up to radius away.
func boxBlur(src *image.RGBA, radius int) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	pass := func(in *image.RGBA, dx, dy int) *image.RGBA {
		out := image.NewRGBA(in.Rect)
		for y := range h {
			for x := range w {
				var sum [4]int
				for d := -radius; d <= radius; d++ {
					i := in.PixOffset(min(max(x+d*dx, 0), w-1), min(max(y+d*dy, 0), h-1))
					for c := range sum {
						sum[c] += int(in.Pix[i+c])
					}
				}
				o := out.PixOffset(x, y)
				for c, v := range sum {
					out.Pix[o+c] = uint8(v / (2*radius + 1))
				}
			}
		}
		return out
	}
	return pass(pass(src, 1, 0), 0, 1)
}

// The region FeatureRect gives for a detected face can be measured, and measures blurrier when
// the picture is blurred. This is the two packages used together, on the landmarks the
// detector really returns.
func TestFeatureRectMeasuresFocus(t *testing.T) {
	p := loadPipeline(t, PipelineConfig{})
	sharp := facesPicture(1920, 1080)
	faces, err := p.AnalyzeImageOpts(sharp, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(faces) != 3 {
		t.Fatalf("%d faces detected, want 3", len(faces))
	}
	blurred := boxBlur(sharp, 4)
	measured := 0
	for _, f := range faces {
		r := f.FeatureRect()
		box := image.Rect(f.BBox[0], f.BBox[1], f.BBox[0]+f.BBox[2], f.BBox[1]+f.BBox[3])
		if !r.In(box) || r.Dx() < box.Dx()/3 || r.Dy() < box.Dy()/3 {
			t.Errorf("face %v: feature region %v is not a fair part of the box", f.BBox, r)
		}
		a, errA := blur.Region(sharp, r)
		b, errB := blur.Region(blurred, r)
		t.Logf("face %v: region %v, sharp %.3f (%v), blurred %.3f (%v)", f.BBox, r, a.Blurriness, errA, b.Blurriness, errB)
		if errA == blur.ErrTooSmall && errB == blur.ErrTooSmall && min(r.Dx(), r.Dy()) < blur.MinSide {
			continue
		}
		if errA != nil || errB != nil {
			t.Errorf("face %v: %v, %v", f.BBox, errA, errB)
			continue
		}
		measured++
		if b.Blurriness < a.Blurriness+0.05 {
			t.Errorf("face %v: blurred measures %.3f, not well over the sharp %.3f", f.BBox, b.Blurriness, a.Blurriness)
		}
	}
	if measured < 2 {
		t.Errorf("%d faces were large enough to measure, want at least 2", measured)
	}
}
