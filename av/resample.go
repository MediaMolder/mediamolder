// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "libswresample/swresample.h"
// #include "libavutil/channel_layout.h"
// #include "libavutil/samplefmt.h"
// #include "libavutil/frame.h"
// #include "libavutil/opt.h"
//
// // mm_layout_new returns a layout parsed from a libavutil layout name, or
// // the default layout for a channel count when the name is empty. The
// // caller frees it with mm_layout_free.
// static int mm_layout_new(AVChannelLayout **out, const char *name, int channels) {
//     AVChannelLayout *l = av_mallocz(sizeof(*l));
//     int ret = 0;
//     if (!l) return AVERROR(ENOMEM);
//     if (name && *name)
//         ret = av_channel_layout_from_string(l, name);
//     else
//         av_channel_layout_default(l, channels);
//     if (ret < 0) {
//         av_free(l);
//         return ret;
//     }
//     *out = l;
//     return 0;
// }
// static void mm_layout_free(AVChannelLayout **l) {
//     if (*l) {
//         av_channel_layout_uninit(*l);
//         av_freep(l);
//     }
// }
// static int mm_layout_channels(const AVChannelLayout *l) { return l->nb_channels; }
//
// // swr_init replaces an unspecified input layout with the default for its
// // channel count. This does the same to our copy, so that it names the
// // layout the context ended with.
// static void mm_layout_default_if_unspec(AVChannelLayout *l) {
//     if (l->order == AV_CHANNEL_ORDER_UNSPEC) {
//         int n = l->nb_channels;
//         av_channel_layout_default(l, n);
//     }
// }
//
// // A frame whose layout is a bare channel count, when the context reads
// // that many channels in a named layout.
// static int mm_frame_takes_layout(const AVFrame *f, const AVChannelLayout *l) {
//     return f->ch_layout.order == AV_CHANNEL_ORDER_UNSPEC &&
//            l->order != AV_CHANNEL_ORDER_UNSPEC &&
//            f->ch_layout.nb_channels == l->nb_channels;
// }
// static int mm_frame_copy_layout(AVFrame *f, const AVChannelLayout *l) {
//     av_channel_layout_uninit(&f->ch_layout);
//     return av_channel_layout_copy(&f->ch_layout, l);
// }
//
// static int swr_setup(SwrContext *swr,
//                      int out_sample_rate, int out_sample_fmt, const AVChannelLayout *out_chl,
//                      int in_sample_rate, int in_sample_fmt, const AVChannelLayout *in_chl,
//                      double rematrix_maxval,
//                      int has_mix, double clev, double slev, double lfe, int matrix_encoding) {
//     int ret;
//     ret = av_opt_set_chlayout(swr, "in_chlayout", in_chl, 0);
//     if (ret < 0) return ret;
//     ret = av_opt_set_chlayout(swr, "out_chlayout", out_chl, 0);
//     if (ret < 0) return ret;
//     ret = av_opt_set_int(swr, "in_sample_rate", in_sample_rate, 0);
//     if (ret < 0) return ret;
//     ret = av_opt_set_int(swr, "out_sample_rate", out_sample_rate, 0);
//     if (ret < 0) return ret;
//     ret = av_opt_set_sample_fmt(swr, "in_sample_fmt", (enum AVSampleFormat)in_sample_fmt, 0);
//     if (ret < 0) return ret;
//     ret = av_opt_set_sample_fmt(swr, "out_sample_fmt", (enum AVSampleFormat)out_sample_fmt, 0);
//     if (ret < 0) return ret;
//     if (rematrix_maxval > 0) {
//         ret = av_opt_set_double(swr, "rematrix_maxval", rematrix_maxval, 0);
//         if (ret < 0) return ret;
//     }
//     // The options, and the order, of config_output in
//     // libavfilter/af_aresample.c. The levels are stored as float.
//     if (has_mix) {
//         ret = av_opt_set_double(swr, "clev", clev, 0);
//         if (ret < 0) return ret;
//         ret = av_opt_set_double(swr, "slev", slev, 0);
//         if (ret < 0) return ret;
//         ret = av_opt_set_double(swr, "lfe_mix_level", lfe, 0);
//         if (ret < 0) return ret;
//         ret = av_opt_set_int(swr, "matrix_encoding", matrix_encoding, 0);
//         if (ret < 0) return ret;
//     }
//     return swr_init(swr);
// }
import "C"

import (
	"fmt"
	"math"
	"unsafe"
)

// ResamplerOptions configures an audio resampler.
type ResamplerOptions struct {
	InSampleRate  int
	InSampleFmt   int // AVSampleFormat
	InChannels    int
	OutSampleRate int
	OutSampleFmt  int // AVSampleFormat
	OutChannels   int

	// InChannelLayout and OutChannelLayout name the channel layouts, as
	// libavutil spells them: "stereo", "3.0", "5.1(side)", "FL+FR+LFE".
	// Frame.ChannelLayout returns a frame's. Empty (the zero value) means
	// the default layout for InChannels or OutChannels, which is not always
	// the stream's, and that matters in two ways:
	//
	//   - A frame in one layout is refused by a resampler set up for
	//     another of the same channel count: a "5.1(side)" frame by one set
	//     up for 6 channels, which is "5.1".
	//   - The mix follows the layout. 3 channels default to "2.1", whose
	//     third channel is LFE and is left out of a stereo mix; in "3.0" it
	//     is the centre and is mixed into both sides.
	//
	// When a name is given the channel count may be left 0; if both are
	// given they must agree.
	InChannelLayout  string
	OutChannelLayout string

	// MixLevels sets the levels at which centre, surround and LFE channels
	// are mixed into the others when the output has no such channel. nil
	// (the zero value) keeps libswresample's: 1/√2 for centre and surround,
	// and LFE left out.
	//
	// An AC-3 or E-AC-3 stream carries its own levels, and the ffmpeg
	// program, from FFmpeg 8.0, mixes with those. To do the same, take them
	// from the first frame:
	//
	//	if di, ok := frame.DownmixInfo(); ok {
	//		opts.MixLevels = di.MixLevels()
	//	}
	//
	// The levels are fixed when the resampler is made. If a later frame's
	// DownmixInfo differs, make a new resampler, as the program sets its
	// filters up again.
	MixLevels *MixLevels

	// RematrixMaxval caps the downmix matrix so a channel-count reduction cannot exceed
	// full scale. 0 (the zero value) leaves libswresample's default, which is NOT the same
	// for every output format: 1.0 for integer output, but UNBOUNDED for float. A stereo →
	// mono downmix to float therefore uses the energy-preserving coefficients (1/√2 per
	// channel) instead of the amplitude-preserving ones (1/2), and the result is louder
	// than the source by √2 — about +3 dB — with peaks past ±1.0.
	//
	// That is a defensible default for a processing chain that normalizes later, and a
	// silent trap for one that feeds a consumer expecting normalized audio. Set 1.0 to get
	// the same amplitude-preserving downmix the ffmpeg CLI performs.
	RematrixMaxval float64
}

// MixLevels are the levels a Resampler mixes centre, surround and LFE
// channels at when the output has no such channel (libswresample's
// center_mix_level, surround_mix_level, lfe_mix_level and matrix_encoding).
type MixLevels struct {
	Center   float64
	Surround float64
	LFE      float64

	// MatrixEncoding other than MatrixEncodingNone mixes the surround
	// channels into stereo out of phase, for a matrix decoder to recover.
	MatrixEncoding MatrixEncoding
}

// MatrixEncoding is the matrixed stereo encoding libswresample mixes the
// surround channels with (the three values of enum AVMatrixEncoding it
// acts on).
type MatrixEncoding int

const (
	MatrixEncodingNone  MatrixEncoding = C.AV_MATRIX_ENCODING_NONE
	MatrixEncodingDolby MatrixEncoding = C.AV_MATRIX_ENCODING_DOLBY
	MatrixEncodingDPLII MatrixEncoding = C.AV_MATRIX_ENCODING_DPLII
)

// Resampler wraps a libswresample SwrContext for audio format conversion.
// It must be closed via Close().
type Resampler struct {
	p    *C.SwrContext
	opts ResamplerOptions
	// inLayout is the input layout the context was initialised with.
	inLayout *C.AVChannelLayout
}

// NewResampler creates and initializes an audio resampler.
func NewResampler(opts ResamplerOptions) (*Resampler, error) {
	inLayout, err := newChannelLayout("input", opts.InChannelLayout, opts.InChannels)
	if err != nil {
		return nil, err
	}
	outLayout, err := newChannelLayout("output", opts.OutChannelLayout, opts.OutChannels)
	if err != nil {
		C.mm_layout_free(&inLayout)
		return nil, err
	}
	defer C.mm_layout_free(&outLayout)

	var hasMix C.int
	var mix MixLevels
	if opts.MixLevels != nil {
		hasMix, mix = 1, *opts.MixLevels
		for _, l := range []struct {
			name  string
			value float64
		}{{"center", mix.Center}, {"surround", mix.Surround}, {"LFE", mix.LFE}} {
			// libswresample takes -32 to 32, and lets a NaN through.
			if math.IsNaN(l.value) || l.value < -32 || l.value > 32 {
				C.mm_layout_free(&inLayout)
				return nil, fmt.Errorf("av: resampler: %s mix level %v is outside -32 to 32", l.name, l.value)
			}
		}
		switch mix.MatrixEncoding {
		case MatrixEncodingNone, MatrixEncodingDolby, MatrixEncodingDPLII:
		default:
			C.mm_layout_free(&inLayout)
			return nil, fmt.Errorf("av: resampler: unknown matrix encoding %d", mix.MatrixEncoding)
		}
	}

	swr := C.swr_alloc()
	if swr == nil {
		C.mm_layout_free(&inLayout)
		return nil, &Err{Code: -12, Message: "swr_alloc: out of memory"}
	}

	ret := C.swr_setup(swr,
		C.int(opts.OutSampleRate), C.int(opts.OutSampleFmt), outLayout,
		C.int(opts.InSampleRate), C.int(opts.InSampleFmt), inLayout,
		C.double(opts.RematrixMaxval),
		hasMix, C.double(mix.Center), C.double(mix.Surround), C.double(mix.LFE), C.int(mix.MatrixEncoding))
	if ret < 0 {
		C.swr_free(&swr)
		C.mm_layout_free(&inLayout)
		return nil, fmt.Errorf("swr_init: %w", newErr(ret))
	}
	C.mm_layout_default_if_unspec(inLayout)

	leakTrack(unsafe.Pointer(swr), "SwrContext")
	return &Resampler{p: swr, opts: opts, inLayout: inLayout}, nil
}

// newChannelLayout resolves one side's layout: the named one, or the default
// for the channel count when no name is given.
func newChannelLayout(side, name string, channels int) (*C.AVChannelLayout, error) {
	var cName *C.char
	if name != "" {
		cName = C.CString(name)
		defer C.free(unsafe.Pointer(cName))
	}
	var l *C.AVChannelLayout
	if ret := C.mm_layout_new(&l, cName, C.int(channels)); ret < 0 {
		return nil, fmt.Errorf("av: resampler: %s channel layout %q: %w", side, name, newErr(ret))
	}
	if n := int(C.mm_layout_channels(l)); name != "" && channels != 0 && n != channels {
		C.mm_layout_free(&l)
		return nil, fmt.Errorf("av: resampler: %s channel layout %q has %d channels, but the channel count given is %d", side, name, n, channels)
	}
	return l, nil
}

// ConvertFrame resamples the input frame and writes the result into out.
// The caller sets out's sample format, channel layout and rate first, with
// SetAudioParams (and SetChannelLayout for a layout that is not the default
// for its channel count); the resampler allocates the sample buffer.
//
// An input frame whose layout is a bare channel count, as PCM decoders often
// give, is read in the resampler's input layout when the count matches. The
// ffmpeg program does the same when it guesses a layout for such a stream
// (guess_input_channel_layout in fftools/ffmpeg_demux.c). The frame itself
// is not changed. A frame in any other layout than the resampler's is an
// error.
func (r *Resampler) ConvertFrame(out, in *Frame) error {
	src := in
	if r.inLayout != nil && in != nil && in.p != nil && C.mm_frame_takes_layout(in.p, r.inLayout) != 0 {
		ref, err := in.Clone()
		if err != nil {
			return err
		}
		defer ref.Close()
		if ret := C.mm_frame_copy_layout(ref.p, r.inLayout); ret < 0 {
			return newErr(ret)
		}
		src = ref
	}
	ret := C.swr_convert_frame(r.p, out.raw(), src.raw())
	return newErr(ret)
}

// Flush drains any buffered samples. Call with out frame to receive remaining samples.
// Returns ErrEOF when no more samples are available.
func (r *Resampler) Flush(out *Frame) error {
	ret := C.swr_convert_frame(r.p, out.raw(), nil)
	return newErr(ret)
}

// Close frees the resampler.
func (r *Resampler) Close() error {
	if r.p != nil {
		leakUntrack(unsafe.Pointer(r.p))
		C.swr_free(&r.p)
		r.p = nil
	}
	C.mm_layout_free(&r.inLayout)
	return nil
}
