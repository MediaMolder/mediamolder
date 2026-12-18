// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import (
	"image"
	"reflect"
	"testing"

	"github.com/MediaMolder/MediaMolder/blur"
)

// drawnFace is the Face a detector would return for drawFace(img, cx, cy, r): the box
// around the oval, and the landmarks where the eyes, the nose and the mouth corners are
// drawn.
func drawnFace(cx, cy, r float64) Face {
	at := func(dx, dy float64) [2]int { return [2]int{int(cx + dx*r), int(cy + dy*r)} }
	return Face{
		BBox:      [4]int{int(cx - r), int(cy - 1.3*r), int(2 * r), int(2.6 * r)},
		Landmarks: [5][2]int{at(-0.42, -0.2), at(0.42, -0.2), at(0, 0.4), at(-0.3, 0.8), at(0.3, 0.8)},
		Score:     0.8,
	}
}

// drawnFaces are the three faces of facesPicture(w, h).
func drawnFaces(w, h int) []Face {
	u := float64(h) / 720
	return []Face{
		drawnFace(float64(w)*0.2, 300*u, 60*u),
		drawnFace(float64(w)*0.5, 340*u, 80*u),
		drawnFace(float64(w)*0.78, 380*u, 100*u),
	}
}

// Each face gets the measure of its own feature region, a blurred picture measures
// blurrier, and nothing else about the face is touched.
func TestMeasureBlur(t *testing.T) {
	sharp := facesPicture(1920, 1080)
	soft := boxBlur(sharp, 4)
	inSharp, inSoft := drawnFaces(1920, 1080), drawnFaces(1920, 1080)
	measureBlur(sharp, inSharp)
	measureBlur(soft, inSoft)
	for i, before := range drawnFaces(1920, 1080) {
		a, b := inSharp[i], inSoft[i]
		want, err := blur.Region(sharp, before.FeatureRect())
		if err != nil {
			t.Fatalf("face %d: %v", i, err)
		}
		if !a.BlurMeasured || a.Blur != want {
			t.Errorf("face %d: %+v (measured %v), want %+v", i, a.Blur, a.BlurMeasured, want)
		}
		if !b.BlurMeasured || b.Blur.Blurriness < a.Blur.Blurriness+0.05 {
			t.Errorf("face %d: blurred measures %.3f (measured %v), not well over the sharp %.3f",
				i, b.Blur.Blurriness, b.BlurMeasured, a.Blur.Blurriness)
		}
		a.Blur, a.BlurMeasured = blur.Measure{}, false
		if !reflect.DeepEqual(a, before) {
			t.Errorf("face %d: measuring changed the face:\n got %+v\nwant %+v", i, a, before)
		}
	}
}

// A face that cannot be measured is marked so, and loses any measure it carried.
func TestMeasureBlurNoMeasure(t *testing.T) {
	sharp := facesPicture(1920, 1080)
	flat := image.NewRGBA(sharp.Rect)
	for i := range flat.Pix {
		flat.Pix[i] = 128
	}
	big := drawnFaces(1920, 1080)[2]
	outside := big
	outside.BBox[0] += 4000
	for l := range outside.Landmarks {
		outside.Landmarks[l][0] += 4000
	}
	for _, c := range []struct {
		name string
		img  image.Image
		face Face
	}{
		{"a face too small", facesPicture(480, 270), drawnFaces(480, 270)[2]},
		{"a flat picture", flat, big},
		{"a face outside the picture", sharp, outside},
		{"a face with no box", sharp, Face{}},
		{"no picture", nil, big},
	} {
		faces := []Face{c.face}
		faces[0].Blur, faces[0].BlurMeasured = blur.Measure{Blurriness: 0.5, Noise: 2}, true
		measureBlur(c.img, faces)
		if faces[0].BlurMeasured || faces[0].Blur != (blur.Measure{}) {
			t.Errorf("%s: %+v, measured %v", c.name, faces[0].Blur, faces[0].BlurMeasured)
		}
	}
	measureBlur(sharp, nil)
}

// Measuring allocates nothing on the picture type the detector reads directly.
func TestMeasureBlurNoAllocations(t *testing.T) {
	if raceDetector {
		t.Skip("the race detector makes sync.Pool drop what is put in it")
	}
	img := facesPicture(1920, 1080)
	faces := drawnFaces(1920, 1080)
	measureBlur(img, faces)
	if n := testing.AllocsPerRun(20, func() { measureBlur(img, faces) }); n != 0 {
		t.Errorf("%v allocations for three faces, want 0", n)
	}
}

func BenchmarkMeasureBlur(b *testing.B) {
	img := facesPicture(1920, 1080)
	faces := drawnFaces(1920, 1080)
	measureBlur(img, faces) // the first call makes the scratch the rest reuse
	b.ReportAllocs()
	for b.Loop() {
		measureBlur(img, faces)
	}
}
