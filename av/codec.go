// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "libavcodec/avcodec.h"
// #include "libavutil/pixdesc.h"
// #include "libavutil/channel_layout.h"
// #include "libavutil/samplefmt.h"
//
// // Return the pixel format at index i from the encoder's supported list.
// // Uses avcodec_get_supported_config (FFmpeg 8+) to avoid accessing the
// // deprecated AVCodec.pix_fmts field directly.
// static enum AVPixelFormat encoder_pix_fmt_at(const AVCodec *codec, int i) {
//     const void *configs = NULL;
//     int num = 0;
//     if (avcodec_get_supported_config(NULL, codec, AV_CODEC_CONFIG_PIX_FORMAT, 0, &configs, &num) < 0)
//         return AV_PIX_FMT_NONE;
//     if (configs == NULL || i >= num) return AV_PIX_FMT_NONE;
//     return ((const enum AVPixelFormat*)configs)[i];
// }
// // Return the sample format at index i from the encoder's supported list.
// static enum AVSampleFormat encoder_sample_fmt_at(const AVCodec *codec, int i) {
//     const void *configs = NULL;
//     int num = 0;
//     if (avcodec_get_supported_config(NULL, codec, AV_CODEC_CONFIG_SAMPLE_FORMAT, 0, &configs, &num) < 0)
//         return AV_SAMPLE_FMT_NONE;
//     if (configs == NULL || i >= num) return AV_SAMPLE_FMT_NONE;
//     return ((const enum AVSampleFormat*)configs)[i];
// }
// // Return the supported sample rate count and fill *out with the pointer.
// static int encoder_sample_rate_count(const AVCodec *codec) {
//     const void *configs = NULL;
//     int num = 0;
//     if (avcodec_get_supported_config(NULL, codec, AV_CODEC_CONFIG_SAMPLE_RATE, 0, &configs, &num) < 0)
//         return 0;
//     return num;
// }
// static int encoder_sample_rate_at(const AVCodec *codec, int i) {
//     const void *configs = NULL;
//     int num = 0;
//     if (avcodec_get_supported_config(NULL, codec, AV_CODEC_CONFIG_SAMPLE_RATE, 0, &configs, &num) < 0)
//         return 0;
//     if (configs == NULL || i >= num) return 0;
//     return ((const int*)configs)[i];
// }
// // Describe the channel layout at index i of the encoder's supported list.
// // Returns the size the name needs (as av_channel_layout_describe does), 0
// // past the end of the list, or a negative error.
// static int encoder_ch_layout_describe_at(const AVCodec *codec, int i, char *buf, size_t buflen) {
//     const void *configs = NULL;
//     int num = 0;
//     if (avcodec_get_supported_config(NULL, codec, AV_CODEC_CONFIG_CHANNEL_LAYOUT, 0, &configs, &num) < 0)
//         return 0;
//     if (configs == NULL || i >= num) return 0;
//     return av_channel_layout_describe(&((const AVChannelLayout*)configs)[i], buf, buflen);
// }
// // Channel count of a layout name, with *positions set when the name gives
// // the channels' positions (not a bare count such as "6 channels").
// static int layout_name_channels(const char *name, int *positions) {
//     AVChannelLayout l = { 0 };
//     int ret = av_channel_layout_from_string(&l, name);
//     if (ret < 0) return ret;
//     ret = l.nb_channels;
//     *positions = l.order != AV_CHANNEL_ORDER_UNSPEC;
//     av_channel_layout_uninit(&l);
//     return ret;
// }
// static int encoder_variable_frame_size(const AVCodec *codec) {
//     return (codec->capabilities & AV_CODEC_CAP_VARIABLE_FRAME_SIZE) != 0;
// }
import "C"

import (
	"fmt"
	"unsafe"
)

// DefaultEncoderForCodecID returns the name of libavcodec's default encoder
// for the given AVCodecID (e.g. AV_CODEC_ID_H264 → "libx264"), or "" when no
// encoder for that codec is built in. Wraps avcodec_find_encoder so smartcopy
// can re-encode boundary GOPs with an encoder matching the source codec.
func DefaultEncoderForCodecID(id uint32) string {
	codec := C.avcodec_find_encoder(C.enum_AVCodecID(id))
	if codec == nil {
		return ""
	}
	return C.GoString(codec.name)
}

// FindEncoder reports whether the named encoder is available in this build.
func FindEncoder(name string) bool {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	return C.avcodec_find_encoder_by_name(cName) != nil
}

// EncoderPixFmts returns the AVPixelFormat values accepted by the named encoder.
// Returns nil if the encoder is not found or accepts any pixel format.
func EncoderPixFmts(name string) []int {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	codec := C.avcodec_find_encoder_by_name(cName)
	if codec == nil {
		return nil
	}
	var out []int
	for i := 0; ; i++ {
		pf := C.encoder_pix_fmt_at(codec, C.int(i))
		if pf == C.AV_PIX_FMT_NONE {
			break
		}
		out = append(out, int(pf))
	}
	return out
}

// EncoderSampleFmts returns the AVSampleFormat values accepted by the named encoder.
// Returns nil if the encoder is not found or accepts any sample format.
func EncoderSampleFmts(name string) []int {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	codec := C.avcodec_find_encoder_by_name(cName)
	if codec == nil {
		return nil
	}
	var out []int
	for i := 0; ; i++ {
		sf := C.encoder_sample_fmt_at(codec, C.int(i))
		if sf == C.AV_SAMPLE_FMT_NONE {
			break
		}
		out = append(out, int(sf))
	}
	return out
}

// EncoderSampleRates returns the supported sample rates for the named encoder.
// Returns nil if the encoder is not found or accepts any sample rate.
func EncoderSampleRates(name string) []int {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	codec := C.avcodec_find_encoder_by_name(cName)
	if codec == nil {
		return nil
	}
	n := int(C.encoder_sample_rate_count(codec))
	if n == 0 {
		return nil
	}
	out := make([]int, 0, n)
	for i := 0; i < n; i++ {
		r := int(C.encoder_sample_rate_at(codec, C.int(i)))
		if r == 0 {
			break
		}
		out = append(out, r)
	}
	return out
}

// EncoderChannelLayouts returns the names of the channel layouts the named
// encoder accepts, in the encoder's own order (e.g. "mono", "stereo", "5.1").
// Returns nil if the encoder is not found or accepts any layout.
func EncoderChannelLayouts(name string) []string {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	codec := C.avcodec_find_encoder_by_name(cName)
	if codec == nil {
		return nil
	}
	var out []string
	buf := make([]C.char, 64)
	for i := 0; ; i++ {
		n := int(C.encoder_ch_layout_describe_at(codec, C.int(i), &buf[0], C.size_t(len(buf))))
		if n > len(buf) {
			buf = make([]C.char, n)
			n = int(C.encoder_ch_layout_describe_at(codec, C.int(i), &buf[0], C.size_t(len(buf))))
		}
		if n <= 0 {
			break
		}
		out = append(out, C.GoString(&buf[0]))
	}
	return out
}

// ChannelLayoutChannels returns the number of channels in a libavutil channel
// layout name. positions reports whether the name says where the channels
// are: true for "stereo" or "FL+FR", false for a bare count such as
// "6 channels" or "6C".
func ChannelLayoutChannels(name string) (channels int, positions bool, err error) {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	var pos C.int
	n := C.layout_name_channels(cName, &pos)
	if n < 0 {
		return 0, false, fmt.Errorf("av: channel layout %q: %w", name, newErr(n))
	}
	return int(n), pos != 0, nil
}
