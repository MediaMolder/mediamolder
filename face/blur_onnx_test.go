// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build with_onnx

package face

import (
	"reflect"
	"sync"
	"testing"

	"github.com/MediaMolder/MediaMolder/blur"
)

// unmeasured returns faces with the blur measure taken off each.
func unmeasured(faces []Face) []Face {
	out := append([]Face(nil), faces...)
	for i := range out {
		out[i].Blur, out[i].BlurMeasured = blur.Measure{}, false
	}
	return out
}

// MeasureBlur adds to each detected face the measure of its feature region in the picture
// given, changes nothing else about the result, and off it leaves the two fields zero. The
// picture is 1920 wide, so the measure is of pixels the detector's 640 input never held.
func TestPipelineMeasureBlur(t *testing.T) {
	p := loadPipeline(t, PipelineConfig{})
	sharp := facesPicture(1920, 1080)
	soft := boxBlur(sharp, 4)
	for _, embed := range []bool{false, true} {
		plain, err := p.AnalyzeImageOpts(sharp, Options{Embed: embed})
		if err != nil {
			t.Fatal(err)
		}
		if len(plain) != 3 {
			t.Fatalf("embed %v: %d faces detected, want 3", embed, len(plain))
		}
		for _, f := range plain {
			if f.BlurMeasured || f.Blur != (blur.Measure{}) {
				t.Errorf("embed %v: face %v has a measure nobody asked for: %+v", embed, f.BBox, f.Blur)
			}
		}
		got, err := p.AnalyzeImageOpts(sharp, Options{Embed: embed, MeasureBlur: true})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(unmeasured(got), plain) {
			t.Errorf("embed %v: measuring changed the faces:\n got %+v\nwant %+v", embed, unmeasured(got), plain)
		}
		blurred, err := p.AnalyzeImageOpts(soft, Options{Embed: embed, MeasureBlur: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(blurred) != len(got) {
			t.Fatalf("embed %v: %d faces in the blurred picture, want %d", embed, len(blurred), len(got))
		}
		for i, f := range got {
			want, err := blur.Region(sharp, f.FeatureRect())
			if err != nil {
				t.Errorf("embed %v: face %v: %v", embed, f.BBox, err)
				continue
			}
			if !f.BlurMeasured || f.Blur != want {
				t.Errorf("embed %v: face %v: %+v (measured %v), want %+v", embed, f.BBox, f.Blur, f.BlurMeasured, want)
			}
			b := blurred[i]
			t.Logf("embed %v: face %v: sharp %.3f, blurred %.3f", embed, f.BBox, f.Blur.Blurriness, b.Blur.Blurriness)
			if !b.BlurMeasured || b.Blur.Blurriness < f.Blur.Blurriness+0.05 {
				t.Errorf("embed %v: face %v: blurred measures %.3f (measured %v), not well over the sharp %.3f",
					embed, f.BBox, b.Blur.Blurriness, b.BlurMeasured, f.Blur.Blurriness)
			}
		}
	}

	// Faces too small to measure are still returned, marked as having no measure.
	small, err := p.AnalyzeImageOpts(facesPicture(640, 360), Options{MeasureBlur: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(small) == 0 {
		t.Fatal("no faces detected in the small picture")
	}
	for _, f := range small {
		r := f.FeatureRect()
		if short := min(r.Dx(), r.Dy()); f.BlurMeasured != (short >= blur.MinSide) {
			t.Errorf("face %v: measured %v with a feature region %d on its shorter side", f.BBox, f.BlurMeasured, short)
		}
	}
}

// The package-level calls measure as a pipeline does.
func TestPackageLevelMeasureBlur(t *testing.T) {
	needFaceModels(t)
	img := facesPicture(1920, 1080)
	faces, err := AnalyzeImageOpts(img, Options{MeasureBlur: true})
	if err != nil {
		t.Skipf("face pipeline not capable (models/onnxruntime missing): %v", err)
	}
	if len(faces) != 3 {
		t.Fatalf("%d faces detected, want 3", len(faces))
	}
	for _, f := range faces {
		want, err := blur.Region(img, f.FeatureRect())
		if err != nil || !f.BlurMeasured || f.Blur != want {
			t.Errorf("face %v: %+v (measured %v), want %+v (%v)", f.BBox, f.Blur, f.BlurMeasured, want, err)
		}
	}
	if plain, err := DetectImage(img); err != nil || !reflect.DeepEqual(plain, unmeasured(faces)) {
		t.Errorf("DetectImage: %+v, %v", plain, err)
	}
}

// One pipeline measuring for many goroutines at once gives each the same result. The
// measuring is done outside the pipeline's lock, so this is where two of them overlap.
func TestPipelineMeasureBlurConcurrent(t *testing.T) {
	p := loadPipeline(t, PipelineConfig{DetectOnly: true})
	img := facesPicture(1920, 1080)
	want, err := p.AnalyzeImageOpts(img, Options{MeasureBlur: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 3 || !want[2].BlurMeasured {
		t.Fatalf("the reference call: %+v", want)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 4 {
				got, err := p.AnalyzeImageOpts(img, Options{MeasureBlur: true})
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("got %+v, %v\nwant %+v", got, err, want)
					return
				}
			}
		}()
	}
	wg.Wait()
}
