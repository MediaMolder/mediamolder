// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import "testing"

func TestDescribePixFmt(t *testing.T) {
	cases := []struct {
		name string
		want PixFmtInfo
	}{
		{"yuv420p", PixFmtInfo{Components: 3, Planes: 3, Depth: 8, ComponentDepth: [4]int{8, 8, 8}, Log2ChromaW: 1, Log2ChromaH: 1, Planar: true}},
		{"yuvj422p", PixFmtInfo{Components: 3, Planes: 3, Depth: 8, ComponentDepth: [4]int{8, 8, 8}, Log2ChromaW: 1, Planar: true}},
		{"yuv444p", PixFmtInfo{Components: 3, Planes: 3, Depth: 8, ComponentDepth: [4]int{8, 8, 8}, Planar: true}},
		{"yuv420p10le", PixFmtInfo{Components: 3, Planes: 3, Depth: 10, ComponentDepth: [4]int{10, 10, 10}, Log2ChromaW: 1, Log2ChromaH: 1, Planar: true}},
		{"yuv420p10be", PixFmtInfo{Components: 3, Planes: 3, Depth: 10, ComponentDepth: [4]int{10, 10, 10}, Log2ChromaW: 1, Log2ChromaH: 1, Planar: true, BigEndian: true}},
		{"yuva444p12le", PixFmtInfo{Components: 4, Planes: 4, Depth: 12, ComponentDepth: [4]int{12, 12, 12, 12}, Planar: true, Alpha: true}},
		{"nv12", PixFmtInfo{Components: 3, Planes: 2, Depth: 8, ComponentDepth: [4]int{8, 8, 8}, Log2ChromaW: 1, Log2ChromaH: 1, Planar: true}},
		{"yuyv422", PixFmtInfo{Components: 3, Planes: 1, Depth: 8, ComponentDepth: [4]int{8, 8, 8}, Log2ChromaW: 1}},
		{"gbrp10le", PixFmtInfo{Components: 3, Planes: 3, Depth: 10, ComponentDepth: [4]int{10, 10, 10}, Planar: true, RGB: true}},
		{"rgb24", PixFmtInfo{Components: 3, Planes: 1, Depth: 8, ComponentDepth: [4]int{8, 8, 8}, RGB: true}},
		{"rgba", PixFmtInfo{Components: 4, Planes: 1, Depth: 8, ComponentDepth: [4]int{8, 8, 8, 8}, RGB: true, Alpha: true}},
		{"rgb565le", PixFmtInfo{Components: 3, Planes: 1, Depth: 5, ComponentDepth: [4]int{5, 6, 5}, RGB: true}},
		{"gray", PixFmtInfo{Components: 1, Planes: 1, Depth: 8, ComponentDepth: [4]int{8}}},
		{"ya8", PixFmtInfo{Components: 2, Planes: 1, Depth: 8, ComponentDepth: [4]int{8, 8}, Alpha: true}},
		{"grayf32le", PixFmtInfo{Components: 1, Planes: 1, Depth: 32, ComponentDepth: [4]int{32}, Float: true}},
		// libavutil describes pal8 by its index: one component, and the
		// palette in data[1] is not counted as a plane.
		{"pal8", PixFmtInfo{Components: 1, Planes: 1, Depth: 8, ComponentDepth: [4]int{8}, Alpha: true, Palette: true}},
		{"monow", PixFmtInfo{Components: 1, Planes: 1, Depth: 1, ComponentDepth: [4]int{1}, Bitstream: true}},
		{"bayer_bggr8", PixFmtInfo{Components: 3, Planes: 1, Depth: 2, ComponentDepth: [4]int{2, 4, 2}, RGB: true, Bayer: true}},
		{"xyz12le", PixFmtInfo{Components: 3, Planes: 1, Depth: 12, ComponentDepth: [4]int{12, 12, 12}, XYZ: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := PixFmtByName(tc.name)
			if id < 0 {
				t.Skipf("this FFmpeg build has no %s", tc.name)
			}
			got, ok := DescribePixFmt(id)
			if !ok {
				t.Fatalf("DescribePixFmt(%s) reported unknown", tc.name)
			}
			tc.want.Name = tc.name
			if got != tc.want {
				t.Errorf("DescribePixFmt(%s)\n got %+v\nwant %+v", tc.name, got, tc.want)
			}
		})
	}
}

func TestDescribePixFmt_HardwareFormat(t *testing.T) {
	id := PixFmtByName("vaapi")
	if id < 0 {
		t.Skip("this FFmpeg build has no vaapi pixel format")
	}
	got, ok := DescribePixFmt(id)
	if !ok {
		t.Fatal("DescribePixFmt(vaapi) reported unknown")
	}
	if !got.HWAccel || got.Components != 0 || got.Planes != 0 || got.Depth != 0 {
		t.Errorf("vaapi = %+v, want a hardware format with no components or planes", got)
	}
}

func TestDescribePixFmt_Unknown(t *testing.T) {
	for _, id := range []int{-1, -100, 1 << 20} {
		if got, ok := DescribePixFmt(id); ok || got != (PixFmtInfo{}) {
			t.Errorf("DescribePixFmt(%d) = %+v, %v; want the zero value and false", id, got, ok)
		}
	}
}

// Depth is documented as the number StreamInfo.BitDepth holds.
func TestDescribePixFmt_DepthMatchesStreamInfo(t *testing.T) {
	input, err := OpenInput("testdata/tiny.mp4", nil)
	if err != nil {
		t.Skip("testdata/tiny.mp4 not available:", err)
	}
	defer input.Close()
	si, err := input.StreamInfo(0)
	if err != nil {
		t.Fatalf("StreamInfo: %v", err)
	}
	got, ok := DescribePixFmt(si.PixFmt)
	if !ok {
		t.Fatalf("DescribePixFmt(%d) reported unknown", si.PixFmt)
	}
	if got.Depth != si.BitDepth || got.Name != PixFmtName(si.PixFmt) {
		t.Errorf("got %s depth %d, stream says %s depth %d", got.Name, got.Depth, PixFmtName(si.PixFmt), si.BitDepth)
	}
}
