// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include <libavutil/pixdesc.h>
//
// typedef struct mm_pix_fmt_info {
//     const char *name;
//     int components;
//     int planes;
//     int depth[4];
//     int log2_chroma_w;
//     int log2_chroma_h;
//     uint64_t flags;
// } mm_pix_fmt_info;
//
// static int mm_pix_fmt_describe(int pix_fmt, mm_pix_fmt_info *o) {
//     const AVPixFmtDescriptor *d = av_pix_fmt_desc_get((enum AVPixelFormat)pix_fmt);
//     int planes;
//     if (!d) return 0;
//     planes = av_pix_fmt_count_planes((enum AVPixelFormat)pix_fmt);
//     o->name = d->name;
//     o->components = d->nb_components;
//     o->planes = planes < 0 ? 0 : planes;
//     for (int i = 0; i < 4; i++)
//         o->depth[i] = i < d->nb_components ? d->comp[i].depth : 0;
//     o->log2_chroma_w = d->log2_chroma_w;
//     o->log2_chroma_h = d->log2_chroma_h;
//     o->flags = d->flags;
//     return 1;
// }
import "C"

// PixFmtInfo describes a pixel format. It is libavutil's
// AVPixFmtDescriptor, the record av_pix_fmt_desc_get returns.
type PixFmtInfo struct {
	Name string
	// Components is nb_components: 1 for grey, 2 for grey with alpha, 3 for
	// YUV or RGB, 4 for either with alpha. It is 0 for a hardware format.
	Components int
	// Planes is av_pix_fmt_count_planes: 3 for yuv420p, 2 for nv12, 1 for
	// rgb24. A format with as many planes as components is fully planar.
	Planes int
	// Depth is the bit depth of the first component, the number
	// StreamInfo.BitDepth holds. ComponentDepth has every component's, in
	// the descriptor's order, and 0 past the last: 5, 6, 5 for rgb565.
	Depth          int
	ComponentDepth [4]int
	// Log2ChromaW and Log2ChromaH are the chroma subsampling shifts: 1 and
	// 1 for 4:2:0, 1 and 0 for 4:2:2, 0 and 0 for 4:4:4.
	Log2ChromaW, Log2ChromaH int

	// The AV_PIX_FMT_FLAG_* bits. libavutil has no flag for YUV: a format
	// that is none of RGB, XYZ, Bayer, Palette and HWAccel, with at least
	// three components, is one.
	Planar    bool // at least one component has a plane to itself
	RGB       bool
	Alpha     bool
	BigEndian bool
	Palette   bool
	Bitstream bool // components are packed bit by bit, not byte by byte
	HWAccel   bool
	Bayer     bool
	Float     bool
	XYZ       bool
}

// DescribePixFmt returns the description of an AVPixelFormat value, and
// false for a value libavutil does not know.
func DescribePixFmt(pixFmt int) (PixFmtInfo, bool) {
	var c C.mm_pix_fmt_info
	if C.mm_pix_fmt_describe(C.int(pixFmt), &c) == 0 {
		return PixFmtInfo{}, false
	}
	flags := uint64(c.flags)
	has := func(bit uint64) bool { return flags&bit != 0 }
	info := PixFmtInfo{
		Name:        C.GoString(c.name),
		Components:  int(c.components),
		Planes:      int(c.planes),
		Depth:       int(c.depth[0]),
		Log2ChromaW: int(c.log2_chroma_w),
		Log2ChromaH: int(c.log2_chroma_h),
		Planar:      has(C.AV_PIX_FMT_FLAG_PLANAR),
		RGB:         has(C.AV_PIX_FMT_FLAG_RGB),
		Alpha:       has(C.AV_PIX_FMT_FLAG_ALPHA),
		BigEndian:   has(C.AV_PIX_FMT_FLAG_BE),
		Palette:     has(C.AV_PIX_FMT_FLAG_PAL),
		Bitstream:   has(C.AV_PIX_FMT_FLAG_BITSTREAM),
		HWAccel:     has(C.AV_PIX_FMT_FLAG_HWACCEL),
		Bayer:       has(C.AV_PIX_FMT_FLAG_BAYER),
		Float:       has(C.AV_PIX_FMT_FLAG_FLOAT),
		XYZ:         has(C.AV_PIX_FMT_FLAG_XYZ),
	}
	for i := range info.ComponentDepth {
		info.ComponentDepth[i] = int(c.depth[i])
	}
	return info, true
}
