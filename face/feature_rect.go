// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import "image"

// FeatureRect returns the part of the face that holds its features: the rectangle around the
// eyes, the nose and the corners of the mouth, widened on every side by a quarter of its longer
// side and kept inside the face box. It is in source pixels, as BBox is.
//
// It is the region to measure when asking whether a face is in focus (see package blur). The
// corners of a face box hold background, and a shallow depth of field blurs the background
// whatever it does to the face.
//
// When a landmark lies outside the box, or all five are at one point, as they are when none
// was set, the landmarks are not to be trusted and the result is the box with 15% taken off
// each side and 10% off the top and the bottom. A box with no width or no height gives an
// empty rectangle.
func (f Face) FeatureRect() image.Rectangle {
	if f.BBox[2] <= 0 || f.BBox[3] <= 0 {
		return image.Rectangle{}
	}
	box := image.Rect(f.BBox[0], f.BBox[1], f.BBox[0]+f.BBox[2], f.BBox[1]+f.BBox[3])
	inset := func() image.Rectangle {
		dx, dy := box.Dx()*15/100, box.Dy()/10
		return image.Rect(box.Min.X+dx, box.Min.Y+dy, box.Max.X-dx, box.Max.Y-dy)
	}
	first := image.Pt(f.Landmarks[0][0], f.Landmarks[0][1])
	around := image.Rectangle{Min: first, Max: first.Add(image.Pt(1, 1))}
	for _, l := range f.Landmarks {
		p := image.Pt(l[0], l[1])
		if !p.In(box) {
			return inset()
		}
		around = around.Union(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
	}
	if around.Dx() == 1 && around.Dy() == 1 {
		return inset()
	}
	return around.Inset(-max(around.Dx(), around.Dy()) / 4).Intersect(box)
}
