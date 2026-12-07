// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "libavutil/downmix_info.h"
// #include "libavutil/error.h"
// #include "libavutil/frame.h"
//
// static const AVDownmixInfo *mm_frame_downmix_info(const AVFrame *f) {
//     const AVFrameSideData *sd = av_frame_get_side_data(f, AV_FRAME_DATA_DOWNMIX_INFO);
//     if (!sd || !sd->data || sd->size < sizeof(AVDownmixInfo)) return NULL;
//     return (const AVDownmixInfo *)sd->data;
// }
// static int mm_frame_set_downmix_info(AVFrame *f, int type, double clev, double clev_ltrt,
//                                      double slev, double slev_ltrt, double lfe) {
//     AVDownmixInfo *di = av_downmix_info_update_side_data(f);
//     if (!di) return AVERROR(ENOMEM);
//     di->preferred_downmix_type  = (enum AVDownmixType)type;
//     di->center_mix_level        = clev;
//     di->center_mix_level_ltrt   = clev_ltrt;
//     di->surround_mix_level      = slev;
//     di->surround_mix_level_ltrt = slev_ltrt;
//     di->lfe_mix_level           = lfe;
//     return 0;
// }
import "C"

// DownmixType is the kind of two-channel downmix a stream asks for
// (enum AVDownmixType).
type DownmixType int

const (
	DownmixTypeUnknown DownmixType = C.AV_DOWNMIX_TYPE_UNKNOWN // not indicated
	DownmixTypeLoRo    DownmixType = C.AV_DOWNMIX_TYPE_LORO    // Lo/Ro: plain stereo
	DownmixTypeLtRt    DownmixType = C.AV_DOWNMIX_TYPE_LTRT    // Lt/Rt: Dolby Surround compatible
	DownmixTypeDPLII   DownmixType = C.AV_DOWNMIX_TYPE_DPLII   // Lt/Rt: Dolby Pro Logic II compatible
)

// DownmixInfo is the downmix information a decoder puts on an audio frame
// (AVDownmixInfo, the frame's AV_FRAME_DATA_DOWNMIX_INFO side data): the
// levels the stream asks its centre, surround and LFE channels to be mixed
// at. The AC-3 and E-AC-3 decoders write it on frames with more than two
// channels. Each level is a linear gain: 1 is unchanged, 0 leaves the
// channel out. Values compare with ==.
type DownmixInfo struct {
	PreferredType DownmixType

	CenterMixLevel       float64 // centre, for a plain downmix
	CenterMixLevelLtRt   float64 // centre, for an Lt/Rt downmix
	SurroundMixLevel     float64 // surround, for a plain downmix
	SurroundMixLevelLtRt float64 // surround, for an Lt/Rt downmix
	LFEMixLevel          float64 // LFE into left and right
}

// DownmixInfo returns the frame's downmix information. The second result is
// false for a frame that carries none, which is every frame but those of a
// few decoders.
func (f *Frame) DownmixInfo() (DownmixInfo, bool) {
	if f == nil || f.p == nil {
		return DownmixInfo{}, false
	}
	di := C.mm_frame_downmix_info(f.p)
	if di == nil {
		return DownmixInfo{}, false
	}
	return DownmixInfo{
		PreferredType:        DownmixType(di.preferred_downmix_type),
		CenterMixLevel:       float64(di.center_mix_level),
		CenterMixLevelLtRt:   float64(di.center_mix_level_ltrt),
		SurroundMixLevel:     float64(di.surround_mix_level),
		SurroundMixLevelLtRt: float64(di.surround_mix_level_ltrt),
		LFEMixLevel:          float64(di.lfe_mix_level),
	}, true
}

// SetDownmixInfo puts downmix information on the frame, replacing any it
// has.
func (f *Frame) SetDownmixInfo(d DownmixInfo) error {
	if f == nil || f.p == nil {
		return &Err{Code: -22, Message: "av: SetDownmixInfo called on nil frame"}
	}
	ret := C.mm_frame_set_downmix_info(f.p, C.int(d.PreferredType),
		C.double(d.CenterMixLevel), C.double(d.CenterMixLevelLtRt),
		C.double(d.SurroundMixLevel), C.double(d.SurroundMixLevelLtRt),
		C.double(d.LFEMixLevel))
	return newErr(ret)
}

// MixLevels returns the levels FFmpeg's aresample filter gives libswresample
// for this downmix information (config_output in libavfilter/af_aresample.c),
// ready for ResamplerOptions.MixLevels. A stream that asks for an Lt/Rt or
// Pro Logic II downmix gets its Lt/Rt levels and that matrix encoding; any
// other gets its plain levels and none.
func (d DownmixInfo) MixLevels() *MixLevels {
	m := &MixLevels{
		Center:         d.CenterMixLevel,
		Surround:       d.SurroundMixLevel,
		LFE:            d.LFEMixLevel,
		MatrixEncoding: MatrixEncodingNone,
	}
	switch d.PreferredType {
	case DownmixTypeLtRt:
		m.MatrixEncoding = MatrixEncodingDolby
		m.Center, m.Surround = d.CenterMixLevelLtRt, d.SurroundMixLevelLtRt
	case DownmixTypeDPLII:
		m.MatrixEncoding = MatrixEncodingDPLII
		m.Center, m.Surround = d.CenterMixLevelLtRt, d.SurroundMixLevelLtRt
	}
	return m
}
