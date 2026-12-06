// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include <libavutil/frame.h>
// #include <libavutil/pixdesc.h>
//
// static int mm_frame_color_range(const AVFrame *f)     { return f->color_range; }
// static int mm_frame_color_primaries(const AVFrame *f) { return f->color_primaries; }
// static int mm_frame_color_trc(const AVFrame *f)       { return f->color_trc; }
// static int mm_frame_colorspace(const AVFrame *f)      { return f->colorspace; }
// static int mm_frame_chroma_loc(const AVFrame *f)      { return f->chroma_location; }
//
// static void mm_frame_set_color(AVFrame *f, int range, int prim, int trc, int spc, int loc) {
//     f->color_range = range;
//     f->color_primaries = prim;
//     f->color_trc = trc;
//     f->colorspace = spc;
//     f->chroma_location = loc;
// }
import "C"

// FrameColor is the colour description a frame carries. Each field holds
// FFmpeg's enum value, the same numbers StreamInfo.ColorRange,
// ColorPrimaries, ColorTransfer, ColorSpace and ChromaLocation hold for a
// stream: AVColorRange, AVColorPrimaries, AVColorTransferCharacteristic,
// AVColorSpace and AVChromaLocation. Two values compare with ==.
type FrameColor struct {
	Range, Primaries, Transfer, Space, ChromaLocation int
}

// Color returns the frame's colour description. A frame can differ from its
// stream: the decoder writes these fields from the bitstream, frame by frame.
// A nil frame returns the zero value.
func (f *Frame) Color() FrameColor {
	if f == nil || f.p == nil {
		return FrameColor{}
	}
	return FrameColor{
		Range:          int(C.mm_frame_color_range(f.p)),
		Primaries:      int(C.mm_frame_color_primaries(f.p)),
		Transfer:       int(C.mm_frame_color_trc(f.p)),
		Space:          int(C.mm_frame_colorspace(f.p)),
		ChromaLocation: int(C.mm_frame_chroma_loc(f.p)),
	}
}

// SetColor writes the frame's colour description. It changes how the frame
// is interpreted, not its pixels.
func (f *Frame) SetColor(c FrameColor) {
	if f == nil || f.p == nil {
		return
	}
	C.mm_frame_set_color(f.p, C.int(c.Range), C.int(c.Primaries), C.int(c.Transfer), C.int(c.Space), C.int(c.ChromaLocation))
}

// ChromaLocationName returns the canonical name for an AVChromaLocation
// value (e.g. "left", "center", "topleft"). Returns "" for
// unspecified/unknown values.
func ChromaLocationName(v int) string {
	cstr := C.av_chroma_location_name(C.enum_AVChromaLocation(v))
	if cstr == nil {
		return ""
	}
	s := C.GoString(cstr)
	if s == "unspecified" || s == "unknown" {
		return ""
	}
	return s
}
