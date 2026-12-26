// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include <string.h>
// #include "libavcodec/avcodec.h"
// #include "libavutil/channel_layout.h"
// #include "libavutil/cpu.h"
// #include "libavutil/hwcontext.h"
// #include "libavutil/mem.h"
// #include "libavutil/opt.h"
// #include "libavutil/pixdesc.h"
// #include "mm_thread_count.h"
//
// // set_stats_in copies a Go-supplied stats buffer into an av_malloc'd
// // C string and assigns it to ctx->stats_in. The encoder takes ownership
// // and frees it via av_freep when the codec context is closed (mirrors
// // fftools/ffmpeg_enc.c::enc_free which does av_freep(&enc->stats_in)).
// static int set_stats_in(AVCodecContext *ctx, const char *data, size_t n) {
//     char *buf = av_malloc(n + 1);
//     if (!buf) return -1;
//     memcpy(buf, data, n);
//     buf[n] = 0;
//     av_freep(&ctx->stats_in);
//     ctx->stats_in = buf;
//     return 0;
// }
//
// // set_ch_layout gives the encoder the named layout, or the default layout
// // for the channel count when there is no name or the name is a bare count.
// // Returns AVERROR(EINVAL) when the name and a non-zero count disagree.
// static int set_ch_layout(AVCodecContext *ctx, const char *name, int channels) {
//     AVChannelLayout l = { 0 };
//     int ret;
//     if (!name || !*name) {
//         av_channel_layout_uninit(&ctx->ch_layout);
//         av_channel_layout_default(&ctx->ch_layout, channels);
//         return 0;
//     }
//     ret = av_channel_layout_from_string(&l, name);
//     if (ret < 0) return ret;
//     if (channels != 0 && l.nb_channels != channels) {
//         av_channel_layout_uninit(&l);
//         return AVERROR(EINVAL);
//     }
//     if (l.order == AV_CHANNEL_ORDER_UNSPEC) {
//         int n = l.nb_channels;
//         av_channel_layout_uninit(&l);
//         av_channel_layout_default(&l, n);
//     }
//     av_channel_layout_uninit(&ctx->ch_layout);
//     ctx->ch_layout = l;
//     return 0;
// }
//
// // fixed_frame_size returns the number of samples every frame but the last
// // must hold, or 0 when the encoder takes frames of any size.
// static int fixed_frame_size(const AVCodecContext *ctx) {
//     if (ctx->codec_type != AVMEDIA_TYPE_AUDIO || !ctx->codec) return 0;
//     if (ctx->codec->capabilities & AV_CODEC_CAP_VARIABLE_FRAME_SIZE) return 0;
//     return ctx->frame_size;
// }
//
// // select_supported_sample_fmt ensures ctx->sample_fmt is in the encoder's
// // supported list, read through avcodec_get_supported_config (FFmpeg 7.1+, as
// // codec.go does) — the AVCodec.sample_fmts field it replaces was deprecated in
// // 7.1 and removed in FFmpeg 9. An encoder that lists no formats accepts any;
// // when the chosen one is not listed, the first listed format is used.
// static void select_supported_sample_fmt(AVCodecContext *ctx, const AVCodec *codec) {
//     const void *configs = NULL;
//     int num = 0;
//     if (avcodec_get_supported_config(NULL, codec, AV_CODEC_CONFIG_SAMPLE_FORMAT, 0, &configs, &num) < 0)
//         return;
//     if (configs == NULL || num <= 0) return;
//     const enum AVSampleFormat *fmts = (const enum AVSampleFormat *)configs;
//     for (int i = 0; i < num; i++) {
//         if (fmts[i] == ctx->sample_fmt) return;
//     }
//     ctx->sample_fmt = fmts[0];
// }
//
// static int send_frame(AVCodecContext *ctx, const AVFrame *frame) {
//     if (frame && ctx->pix_fmt == AV_PIX_FMT_CUDA && ctx->hw_frames_ctx) {
//         const AVHWFramesContext *expected = (const AVHWFramesContext *)ctx->hw_frames_ctx->data;
//         const AVHWFramesContext *actual = frame->hw_frames_ctx
//             ? (const AVHWFramesContext *)frame->hw_frames_ctx->data : NULL;
//         if (frame->format != AV_PIX_FMT_CUDA || !actual ||
//             actual->device_ctx != expected->device_ctx || actual->sw_format != expected->sw_format ||
//             frame->width != ctx->width || frame->height != ctx->height) {
//             av_log(ctx, AV_LOG_ERROR, "Expected a CUDA frame on the encoder's device with matching pixel layout and dimensions\n");
//             return AVERROR(EINVAL);
//         }
//     }
//     return avcodec_send_frame(ctx, frame);
// }
import "C"

import (
	"fmt"
	"strings"
	"unsafe"
)

// EncoderOptions configures an encoder context.
type EncoderOptions struct {
	// CodecName is the encoder name, e.g. "libx264", "aac", "libx265".
	CodecName string

	// --- Video ---
	Width     int
	Height    int
	PixFmt    int // AVPixelFormat; 0 = let encoder choose (yuv420p default for x264)
	BitRate   int64
	FrameRate [2]int // {num, den}
	GOPSize   int

	// HWFrames configures the encoder for hardware input surfaces and sets
	// its pixel format from the pool. OpenEncoder retains its own reference.
	HWFrames *HWFramesContext

	// Profile and Level, when non-zero, stamp AVCodecContext.profile and
	// AVCodecContext.level directly (FF_PROFILE_* / codec-specific level).
	// Used by smartcopy to make re-encoded boundary GOPs emit parameter
	// sets compatible with the copied interior's source extradata. A
	// negative value (e.g. FF_LEVEL_UNKNOWN == -99) is treated as unset.
	Profile int
	Level   int

	// TimeBase, if set with TimeBase[1] > 0, is used as the encoder's
	// time_base instead of the default 1/FrameRate. This is required when
	// the encoder is fed by a filter graph whose buffersink advertises a
	// finer time_base than 1/framerate (e.g. demuxer TB 1/12288 propagated
	// through scale): without it, frame PTS produced in the buffersink's
	// units would be reinterpreted in the encoder's coarser units, blowing
	// up the output container duration by orders of magnitude.
	TimeBase [2]int

	// SampleAspectRatio, if set with SampleAspectRatio[1] > 0, stamps the
	// encoder's `sample_aspect_ratio` (which the muxer propagates to
	// `AVStream.codecpar.sample_aspect_ratio`). Mirrors FFmpeg `-aspect` /
	// `setsar` / `setdar` for the output side. {0,0} leaves the SAR
	// unchanged from the encoder's default.
	SampleAspectRatio [2]int

	// FieldOrder stamps the encoder's `AVCodecContext.field_order`
	// (libavcodec/defs.h::AVFieldOrder). 0 (AV_FIELD_UNKNOWN) leaves
	// the encoder default. Mirrors FFmpeg `-field_order`.
	FieldOrder int

	// InterlacedEncode toggles AV_CODEC_FLAG_INTERLACED_DCT |
	// AV_CODEC_FLAG_INTERLACED_ME on the encoder context (avcodec.h
	// L310 / L331). Required for interlaced-DCT motion estimation
	// in libx264 / mpeg2video / libxavs2.
	InterlacedEncode bool

	// ColorRange, ColorSpace, ColorPrimaries, ColorTransfer and
	// ChromaLocation stamp the encoder's `color_range`, `colorspace`,
	// `color_primaries`, `color_trc` and `chroma_sample_location`
	// (AVCOL_RANGE_* / AVCOL_SPC_* / AVCOL_PRI_* / AVCOL_TRC_* /
	// AVCHROMA_LOC_*), which the encoder writes into its parameter sets
	// (H.264 / HEVC VUI). Mirrors fftools/ffmpeg_enc.c, which copies the
	// same five values from the first frame. 0 leaves the encoder default
	// (unspecified), so an RGB matrix (AVCOL_SPC_RGB == 0) cannot be
	// requested here.
	ColorRange     int
	ColorSpace     int
	ColorPrimaries int
	ColorTransfer  int
	ChromaLocation int

	// --- Audio ---
	SampleFmt  int // AVSampleFormat
	SampleRate int
	Channels   int
	// ChannelLayout names the channel layout the encoder is opened in, as
	// libavutil spells it ("stereo", "5.1(side)"). Empty, or a bare count
	// such as "6 channels", gives the default layout for Channels. A layout
	// whose channel count differs from a non-zero Channels is an error.
	ChannelLayout string

	// GlobalHeader instructs the encoder to place codec extradata in the global
	// header (required for MP4/MOV/MKV containers).
	GlobalHeader bool

	// ThreadCount sets the number of codec threads. 0 = FFmpeg auto-detect.
	ThreadCount int

	// ThreadType selects the threading model: "frame", "slice", "frame+slice",
	// or "" (let FFmpeg choose based on codec capabilities).
	ThreadType string

	// ExtraOpts are passed as AVDictionary options (e.g. {"preset": "medium", "crf": "23"}).
	ExtraOpts map[string]string

	// Pass is a bit-field that mirrors FFmpeg's `-pass N` flag. Bit 0 is
	// AV_CODEC_FLAG_PASS1 (analysis pass: encoder produces stats_out and,
	// for libx264/libx265/libvvenc, writes a stats file directly via the
	// codec's own AVOption); bit 1 is AV_CODEC_FLAG_PASS2 (final pass:
	// encoder consumes stats_in or reads its codec-private stats file).
	// Typical values: 0 (off), 1 (-pass 1), 2 (-pass 2), 3 (single-pass
	// rate control fed analysis stats — rare).
	Pass int

	// StatsIn is the pass-1 statistics buffer for codecs that consume it
	// via AVCodecContext.stats_in (mpeg2video, mpeg4, libxvid, etc.).
	// Ignored when nil. The bytes are copied into an av_malloc'd C
	// string at OpenEncoder time; the encoder takes ownership and frees
	// it on close. Not used by libx264/libx265/libvvenc — those expose
	// their stats path through the `stats` / `x265-stats` AVOptions in
	// ExtraOpts instead.
	StatsIn []byte
}

// EncoderContext wraps an AVCodecContext configured for encoding.
// It must be closed via Close().
type EncoderContext struct {
	p         *C.AVCodecContext
	tctx      *C.mm_codec_tctx_t // nil when execute2 not available
	codecName string             // remembered for capability reporting
}

// OpenEncoder creates and opens an encoder from the given options.
func OpenEncoder(opts EncoderOptions) (*EncoderContext, error) {
	cName := C.CString(opts.CodecName)
	defer C.free(unsafe.Pointer(cName))

	codec := C.avcodec_find_encoder_by_name(cName)
	if codec == nil {
		return nil, fmt.Errorf("encoder %q not found", opts.CodecName)
	}

	ctx := C.avcodec_alloc_context3(codec)
	if ctx == nil {
		return nil, &Err{Code: -12, Message: "avcodec_alloc_context3: out of memory"}
	}

	// Video fields.
	if opts.Width > 0 {
		ctx.width = C.int(opts.Width)
		ctx.height = C.int(opts.Height)
		if opts.PixFmt != 0 {
			ctx.pix_fmt = C.enum_AVPixelFormat(opts.PixFmt)
		} else {
			ctx.pix_fmt = C.AV_PIX_FMT_YUV420P
		}
		if opts.FrameRate[1] > 0 {
			ctx.time_base = C.AVRational{
				num: C.int(opts.FrameRate[1]),
				den: C.int(opts.FrameRate[0]),
			}
			ctx.framerate = C.AVRational{
				num: C.int(opts.FrameRate[0]),
				den: C.int(opts.FrameRate[1]),
			}
		}
		// An explicit TimeBase (typically the upstream buffersink's TB) takes
		// precedence over the framerate-derived default so frame PTS values
		// produced by the filter graph are interpreted correctly.
		if opts.TimeBase[1] > 0 {
			ctx.time_base = C.AVRational{
				num: C.int(opts.TimeBase[0]),
				den: C.int(opts.TimeBase[1]),
			}
		}
		if opts.GOPSize > 0 {
			ctx.gop_size = C.int(opts.GOPSize)
		}
		if opts.Profile > 0 {
			ctx.profile = C.int(opts.Profile)
		}
		if opts.Level > 0 {
			ctx.level = C.int(opts.Level)
		}
		if opts.SampleAspectRatio[1] > 0 {
			ctx.sample_aspect_ratio = C.AVRational{
				num: C.int(opts.SampleAspectRatio[0]),
				den: C.int(opts.SampleAspectRatio[1]),
			}
		}
		if opts.FieldOrder != 0 {
			ctx.field_order = C.enum_AVFieldOrder(opts.FieldOrder)
		}
		if opts.InterlacedEncode {
			ctx.flags |= C.AV_CODEC_FLAG_INTERLACED_DCT | C.AV_CODEC_FLAG_INTERLACED_ME
		}
		if opts.ColorRange > 0 {
			ctx.color_range = C.enum_AVColorRange(opts.ColorRange)
		}
		if opts.ColorSpace > 0 {
			ctx.colorspace = C.enum_AVColorSpace(opts.ColorSpace)
		}
		if opts.ColorPrimaries > 0 {
			ctx.color_primaries = C.enum_AVColorPrimaries(opts.ColorPrimaries)
		}
		if opts.ColorTransfer > 0 {
			ctx.color_trc = C.enum_AVColorTransferCharacteristic(opts.ColorTransfer)
		}
		if opts.ChromaLocation > 0 {
			ctx.chroma_sample_location = C.enum_AVChromaLocation(opts.ChromaLocation)
		}
	}

	// Audio fields.
	if opts.SampleRate > 0 {
		ctx.sample_rate = C.int(opts.SampleRate)
		ctx.sample_fmt = C.enum_AVSampleFormat(opts.SampleFmt)
		// Auto-correct sample format: if the encoder doesn't support the
		// requested format (e.g. libopus rejects fltp), fall back to the
		// first format in the codec's supported list.
		C.select_supported_sample_fmt(ctx, codec)
		ctx.time_base = C.AVRational{num: 1, den: C.int(opts.SampleRate)}
		if err := setEncoderChannelLayout(ctx, opts.ChannelLayout, opts.Channels); err != nil {
			C.avcodec_free_context(&ctx)
			return nil, err
		}
	}

	if opts.BitRate > 0 {
		ctx.bit_rate = C.int64_t(opts.BitRate)
	}

	if opts.GlobalHeader {
		ctx.flags |= C.AV_CODEC_FLAG_GLOBAL_HEADER
	}

	if opts.Pass&1 != 0 {
		ctx.flags |= C.AV_CODEC_FLAG_PASS1
	}
	if opts.Pass&2 != 0 {
		ctx.flags |= C.AV_CODEC_FLAG_PASS2
	}
	if len(opts.StatsIn) > 0 {
		cdata := (*C.char)(unsafe.Pointer(&opts.StatsIn[0]))
		if rc := C.set_stats_in(ctx, cdata, C.size_t(len(opts.StatsIn))); rc < 0 {
			C.avcodec_free_context(&ctx)
			return nil, &Err{Code: -12, Message: "set_stats_in: out of memory"}
		}
	}

	// Apply threading configuration.
	if opts.ThreadCount > 0 {
		ctx.thread_count = C.int(opts.ThreadCount)
	}
	if opts.ThreadType != "" {
		ctx.thread_type = C.int(parseThreadType(opts.ThreadType))
	}
	if opts.HWFrames != nil {
		ref := opts.HWFrames.raw()
		if ref == nil {
			C.avcodec_free_context(&ctx)
			return nil, fmt.Errorf("encoder %q: hardware frames context is closed", opts.CodecName)
		}
		ctx.hw_frames_ctx = C.av_buffer_ref(ref)
		if ctx.hw_frames_ctx == nil {
			C.avcodec_free_context(&ctx)
			return nil, &Err{Code: -12, Message: "av_buffer_ref: out of memory"}
		}
		ctx.pix_fmt = (*C.AVHWFramesContext)(unsafe.Pointer(ref.data)).format
	}

	// Build AVDictionary for extra options (e.g. preset, crf).
	var dict *C.AVDictionary
	for k, v := range opts.ExtraOpts {
		ck := C.CString(k)
		cv := C.CString(v)
		C.av_dict_set(&dict, ck, cv, 0)
		C.free(unsafe.Pointer(ck))
		C.free(unsafe.Pointer(cv))
	}

	// VideoToolbox encoders default to hardware-only (allow_sw=0): avcodec_open2 then
	// hard-fails with "Cannot create compression session" on any host without a usable
	// hardware encode session — a headless/virtualized macOS runner, a host whose HW
	// encoder is absent or busy. allow_sw=1 lets VideoToolbox fall back to its own
	// software encoder (it still prefers hardware when present), so encode degrades in
	// speed instead of failing outright. Only defaulted when the caller hasn't set it.
	if _, set := opts.ExtraOpts["allow_sw"]; !set && strings.HasSuffix(opts.CodecName, "_videotoolbox") {
		ck := C.CString("allow_sw")
		cv := C.CString("1")
		C.av_dict_set(&dict, ck, cv, 0)
		C.free(unsafe.Pointer(ck))
		C.free(unsafe.Pointer(cv))
	}

	ret := C.avcodec_open2(ctx, codec, &dict)
	if dict != nil {
		C.av_dict_free(&dict)
	}
	if ret < 0 {
		C.avcodec_free_context(&ctx)
		return nil, fmt.Errorf("avcodec_open2(%s): %w", opts.CodecName, newErr(ret))
	}

	tctx := C.mm_install_codec_tracker(ctx)
	leakTrack(unsafe.Pointer(ctx), "AVCodecContext(encoder:"+opts.CodecName+")")
	return &EncoderContext{p: ctx, tctx: tctx, codecName: opts.CodecName}, nil
}

// Close frees the encoder context.
func (e *EncoderContext) Close() error {
	if e.p != nil {
		leakUntrack(unsafe.Pointer(e.p))
		C.mm_codec_tctx_free(e.p, e.tctx)
		e.tctx = nil
		C.avcodec_free_context(&e.p)
		e.p = nil
	}
	return nil
}

// SendFrame submits a frame for encoding. Pass nil to flush.
func (e *EncoderContext) SendFrame(f *Frame) error {
	var raw *C.AVFrame
	if f != nil {
		raw = f.raw()
	}
	ret := C.send_frame(e.p, raw)
	return newErr(ret)
}

// ReceivePacket receives an encoded packet.
// Returns ErrEAgain if more frames are needed, ErrEOF when flushing is complete.
func (e *EncoderContext) ReceivePacket(pkt *Packet) error {
	ret := C.avcodec_receive_packet(e.p, pkt.raw())
	return newErr(ret)
}

// Flush signals end-of-input so buffered packets can be drained.
func (e *EncoderContext) Flush() error {
	return e.SendFrame(nil)
}

// ThreadCount returns the number of threads the encoder is configured to use.
// When AVCodecContext.thread_count is 0 the codec carries
// FF_CODEC_CAP_AUTO_THREADS and manages its own thread pool (e.g. libx264);
// in that case we return av_cpu_count() — the same value the codec's
// auto-detection uses — so callers always receive a meaningful non-zero count.
func (e *EncoderContext) ThreadCount() int {
	n := int(e.p.thread_count)
	if n == 0 {
		return int(C.av_cpu_count())
	}
	return n
}

// ActiveThreadType returns the threading method actually in use
// (AVCodecContext.active_thread_type). 0 = none, 1 = FF_THREAD_FRAME,
// 2 = FF_THREAD_SLICE. Populated after avcodec_open2.
func (e *EncoderContext) ActiveThreadType() int { return int(e.p.active_thread_type) }

// TimeBase returns the encoder context's time_base as {num, den}. Encoded
// packet PTS / DTS values are expressed in this time base; muxers that
// override the output stream's time_base during WriteHeader (notably MP4)
// require packets to be rescaled from this to the post-header stream
// time_base before WritePacket, otherwise PTS values are interpreted in
// the wrong units and the decoded video plays back at the wrong rate.
func (e *EncoderContext) TimeBase() [2]int {
	return [2]int{int(e.p.time_base.num), int(e.p.time_base.den)}
}

// InitialPadding returns the number of samples an audio encoder puts in
// front of the audio it is given (AVCodecContext.initial_padding): its
// first packets carry PTS down to minus this many samples. 0 for an
// encoder with no such delay, and for one that is not audio.
func (e *EncoderContext) InitialPadding() int {
	if e.p.codec_type != C.AVMEDIA_TYPE_AUDIO || e.p.initial_padding < 0 {
		return 0
	}
	return int(e.p.initial_padding)
}

// SampleRate returns the sample rate an audio encoder was opened with.
func (e *EncoderContext) SampleRate() int { return int(e.p.sample_rate) }

// FrameRate returns the encoder context's configured framerate as
// {num, den}. Returns {0,0} when unset (typical for audio encoders).
func (e *EncoderContext) FrameRate() [2]int {
	return [2]int{int(e.p.framerate.num), int(e.p.framerate.den)}
}

// StatsOut returns the encoder's pass-1 statistics line(s) accumulated
// since the last call. Mirrors AVCodecContext.stats_out, which codecs
// like mpeg2video/mpeg4/libxvid populate after each encoded frame when
// AV_CODEC_FLAG_PASS1 is set. libx264/libx265/libvvenc bypass this and
// write their stats file directly via the codec's `stats` AVOption,
// so this returns the empty string for those encoders. The caller is
// expected to append the result to its log file and call again after
// each ReceivePacket — fftools/ffmpeg_enc.c does the equivalent
// fprintf(ost->logfile, "%s", enc->stats_out).
func (e *EncoderContext) StatsOut() string {
	if e == nil || e.p == nil || e.p.stats_out == nil {
		return ""
	}
	return C.GoString(e.p.stats_out)
}

// MediaType returns AVMEDIA_TYPE_VIDEO / AVMEDIA_TYPE_AUDIO / etc.
// for the encoder's codec. Used by pipeline-level frame-rate
// enforcement (`Output.FPSMode`) to gate CFR logic to video streams.
func (e *EncoderContext) MediaType() MediaType {
	return MediaType(e.p.codec_type)
}

// FrameSize returns the number of samples every audio frame but the last
// must hold, or 0 when the encoder takes frames of any size (and for an
// encoder that is not audio). Mirrors the frame size fftools/ffmpeg_enc.c
// (enc_open) hands to the scheduler.
func (e *EncoderContext) FrameSize() int { return int(C.fixed_frame_size(e.p)) }

// ChannelLayout returns the name of the layout the encoder was opened in,
// or "" for an encoder that is not audio.
func (e *EncoderContext) ChannelLayout() string {
	if e.p.codec_type != C.AVMEDIA_TYPE_AUDIO || e.p.ch_layout.nb_channels <= 0 {
		return ""
	}
	buf := make([]C.char, 256)
	need := int(C.av_channel_layout_describe(&e.p.ch_layout, &buf[0], C.size_t(len(buf))))
	if need > len(buf) {
		buf = make([]C.char, need)
		need = int(C.av_channel_layout_describe(&e.p.ch_layout, &buf[0], C.size_t(len(buf))))
	}
	if need <= 0 {
		return ""
	}
	return C.GoString(&buf[0])
}

// setEncoderChannelLayout resolves EncoderOptions.ChannelLayout and Channels.
func setEncoderChannelLayout(ctx *C.AVCodecContext, layout string, channels int) error {
	var cName *C.char
	if layout != "" {
		cName = C.CString(layout)
		defer C.free(unsafe.Pointer(cName))
	}
	if ret := C.set_ch_layout(ctx, cName, C.int(channels)); ret < 0 {
		return fmt.Errorf("encoder channel layout %q for %d channels: %w", layout, channels, newErr(ret))
	}
	return nil
}

// Width returns the coded width the encoder was opened with.
func (e *EncoderContext) Width() int { return int(e.p.width) }

// Height returns the coded height the encoder was opened with.
func (e *EncoderContext) Height() int { return int(e.p.height) }

// ThreadsBusy returns the number of encode slice tasks currently executing
// inside execute2, or -1 if slice-threading is not in use for this encoder.
func (e *EncoderContext) ThreadsBusy() int { return int(C.mm_codec_threads_busy(e.tctx)) }

// raw returns the underlying C pointer. For use within the av package only.
func (e *EncoderContext) raw() *C.AVCodecContext { return e.p }
