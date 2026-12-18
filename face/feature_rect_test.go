// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import (
	"image"
	"testing"
)

func TestFeatureRect(t *testing.T) {
	frontal := [5][2]int{{140, 180}, {220, 182}, {181, 225}, {150, 262}, {212, 263}}
	for _, c := range []struct {
		name string
		face Face
		want image.Rectangle
	}{
		{
			// The landmarks span x 140..220 and y 180..263: 81 by 84, widened by 84/4 = 21.
			name: "around the landmarks, widened",
			face: Face{BBox: [4]int{80, 90, 200, 240}, Landmarks: frontal},
			want: image.Rect(119, 159, 242, 285),
		},
		{
			name: "kept inside a tight box",
			face: Face{BBox: [4]int{130, 170, 100, 100}, Landmarks: frontal},
			want: image.Rect(130, 170, 230, 270),
		},
		{
			name: "a landmark outside the box: the box, inset",
			face: Face{BBox: [4]int{80, 90, 200, 240}, Landmarks: [5][2]int{{140, 180}, {300, 182}, {181, 225}, {150, 262}, {212, 263}}},
			want: image.Rect(110, 114, 250, 306),
		},
		{
			name: "no landmarks: the box, inset",
			face: Face{BBox: [4]int{80, 90, 200, 240}},
			want: image.Rect(110, 114, 250, 306),
		},
		{
			name: "a landmark on the box's last row and column is inside",
			face: Face{BBox: [4]int{100, 100, 121, 164}, Landmarks: [5][2]int{{140, 180}, {220, 182}, {181, 225}, {150, 263}, {212, 263}}},
			want: image.Rect(119, 159, 221, 264),
		},
		{
			// (0, 0) is inside this box, so unset landmarks are not outside it.
			name: "no landmarks, in a box at the picture's corner: the box, inset",
			face: Face{BBox: [4]int{0, 0, 200, 240}},
			want: image.Rect(30, 24, 170, 216),
		},
		{
			name: "every landmark at one point: the box, inset",
			face: Face{BBox: [4]int{80, 90, 200, 240}, Landmarks: [5][2]int{{150, 200}, {150, 200}, {150, 200}, {150, 200}, {150, 200}}},
			want: image.Rect(110, 114, 250, 306),
		},
		{
			name: "an empty box",
			face: Face{Landmarks: frontal},
			want: image.Rectangle{},
		},
		{
			name: "a box of negative size",
			face: Face{BBox: [4]int{300, 300, -200, -200}, Landmarks: frontal},
			want: image.Rectangle{},
		},
		{
			name: "a box of negative width, with no landmarks",
			face: Face{BBox: [4]int{300, 90, -200, 240}},
			want: image.Rectangle{},
		},
	} {
		got := c.face.FeatureRect()
		if got != c.want && !(got.Empty() && c.want.Empty()) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
