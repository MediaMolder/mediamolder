// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "libavcodec/avcodec.h"
// #include "libavformat/avformat.h"
// #include "mm_thread_count.h"
//
// static AVCodecParameters *get_codecpar(AVFormatContext *ctx, int stream_index) {
//     return ctx->streams[stream_index]->codecpar;
// }
// static AVRational get_stream_time_base(AVFormatContext *ctx, int stream_index) {
//     return ctx->streams[stream_index]->time_base;
// }
import "C"

import (
	"fmt"
	"unsafe"
)

// DecoderContext wraps an AVCodecContext configured for decoding.
// It must be closed via Close().
type DecoderContext struct {
	p           *C.AVCodecContext
	streamIndex int
	tctx        *C.mm_codec_tctx_t // nil when execute2 not available
}

// FrameDecoder is the common interface satisfied by both DecoderContext
// (software) and HWDecoderContext (hardware-accelerated). It allows the
// pipeline to store a uniform slice of decoders regardless of the
// acceleration path chosen at open-time. (Wave 10 #59)
type FrameDecoder interface {
	SendPacket(pkt *Packet) error
	ReceiveFrame(f *Frame) error
	Flush() error
	Close() error
	// ThreadCount returns the number of codec threads (0 = unknown).
	ThreadCount() int
	// ActiveThreadType returns the active threading method (AV_THREAD_TYPE_*).
	// Returns 0 for HW/VT decoders that do not use libavcodec threads.
	ActiveThreadType() int
	// ThreadsBusy returns the number of decode tasks currently in-flight;
	// -1 means not available (e.g. hardware or VideoToolbox decoders).
	ThreadsBusy() int
}

// ThreadsAuto, as a decoder ThreadCount, lets libavcodec choose the thread
// count from the CPU count (AVCodecContext.thread_count = 0, the ffmpeg
// CLI's "threads=auto").
const ThreadsAuto = -1

// DecoderOptions configures optional decoder parameters.
type DecoderOptions struct {
	// ThreadCount sets the number of codec threads. ThreadsAuto lets
	// libavcodec choose; 0 keeps libavcodec's default of one thread.
	ThreadCount int

	// ThreadType selects the threading model: "frame", "slice", "frame+slice",
	// or "" (let FFmpeg choose based on codec capabilities).
	ThreadType string

	// MotionVectors asks the decoder to attach motion vectors to each
	// frame, for (*Frame).MotionVectors. Off by default. A decode that
	// leaves it off attaches nothing and does no extra work.
	MotionVectors bool
}

// OpenDecoder creates a decoder for the given stream index in the input format context.
// Uses libavcodec's default threading (one thread).
func OpenDecoder(input *InputFormatContext, streamIndex int) (*DecoderContext, error) {
	return OpenDecoderWithOptions(input, streamIndex, DecoderOptions{})
}

// OpenDecoderWithOptions creates a decoder with explicit threading configuration.
func OpenDecoderWithOptions(input *InputFormatContext, streamIndex int, opts DecoderOptions) (*DecoderContext, error) {
	if streamIndex < 0 || streamIndex >= input.NumStreams() {
		return nil, fmt.Errorf("stream index %d out of range", streamIndex)
	}

	cp := C.get_codecpar(input.raw(), C.int(streamIndex))
	codec := C.avcodec_find_decoder(cp.codec_id)
	if codec == nil {
		return nil, fmt.Errorf("no decoder found for codec_id %d", cp.codec_id)
	}

	ctx := C.avcodec_alloc_context3(codec)
	if ctx == nil {
		return nil, &Err{Code: -12, Message: "avcodec_alloc_context3: out of memory"}
	}

	if ret := C.avcodec_parameters_to_context(ctx, cp); ret < 0 {
		C.avcodec_free_context(&ctx)
		return nil, fmt.Errorf("avcodec_parameters_to_context: %w", newErr(ret))
	}

	// Set pkt_timebase so PTS/DTS values are correct.
	ctx.pkt_timebase = C.get_stream_time_base(input.raw(), C.int(streamIndex))

	// Apply threading configuration.
	if opts.ThreadCount > 0 {
		ctx.thread_count = C.int(opts.ThreadCount)
	} else if opts.ThreadCount == ThreadsAuto {
		ctx.thread_count = 0
	}
	if opts.ThreadType != "" {
		ctx.thread_type = C.int(parseThreadType(opts.ThreadType))
	}
	if opts.MotionVectors {
		ctx.export_side_data |= C.AV_CODEC_EXPORT_DATA_MVS
	}

	if ret := C.avcodec_open2(ctx, codec, nil); ret < 0 {
		C.avcodec_free_context(&ctx)
		return nil, fmt.Errorf("avcodec_open2: %w", newErr(ret))
	}

	tctx := C.mm_install_codec_tracker(ctx)
	leakTrack(unsafe.Pointer(ctx), "AVCodecContext(decoder)")
	return &DecoderContext{p: ctx, streamIndex: streamIndex, tctx: tctx}, nil
}

// Close frees the decoder context.
func (d *DecoderContext) Close() error {
	if d.p != nil {
		leakUntrack(unsafe.Pointer(d.p))
		C.mm_codec_tctx_free(d.p, d.tctx)
		d.tctx = nil
		C.avcodec_free_context(&d.p)
		d.p = nil
	}
	return nil
}

// StreamIndex returns the input stream index this decoder was opened for.
func (d *DecoderContext) StreamIndex() int { return d.streamIndex }

// CodedWidth returns the actual output width set by avcodec_open2.
// For anamorphic content this is the coded (buffer) width, which may
// differ from the display width stored in AVCodecParameters.
func (d *DecoderContext) CodedWidth() int { return int(d.p.width) }

// CodedHeight returns the actual output height set by avcodec_open2.
func (d *DecoderContext) CodedHeight() int { return int(d.p.height) }

// CodedPixFmt returns the output pixel format (AVPixelFormat) set by avcodec_open2.
func (d *DecoderContext) CodedPixFmt() int { return int(d.p.pix_fmt) }

// SendPacket submits a packet for decoding. Pass nil to flush the decoder.
func (d *DecoderContext) SendPacket(pkt *Packet) error {
	var raw *C.AVPacket
	if pkt != nil {
		raw = pkt.raw()
	}
	ret := C.avcodec_send_packet(d.p, raw)
	return newErr(ret)
}

// ReceiveFrame receives a decoded frame. Returns ErrEAgain if more input is needed,
// ErrEOF when flushing is complete.
func (d *DecoderContext) ReceiveFrame(f *Frame) error {
	ret := C.avcodec_receive_frame(d.p, f.raw())
	return newErr(ret)
}

// Flush sends a nil packet to drain buffered frames. After Flush, call
// ReceiveFrame until it returns ErrEOF.
func (d *DecoderContext) Flush() error {
	return d.SendPacket(nil)
}

// FlushBuffers resets the decoder's internal state (avcodec_flush_buffers),
// discarding all buffered frames and reference pictures. This is the call
// to make after seeking an OPEN decoder: unlike Flush (which sends a NULL
// packet and puts the decoder into drain/EOF mode, after which it refuses
// further packets), FlushBuffers leaves the decoder ready to accept packets
// from the new position.
func (d *DecoderContext) FlushBuffers() {
	C.avcodec_flush_buffers(d.p)
}

// ThreadCount returns the number of threads the decoder is using.
func (d *DecoderContext) ThreadCount() int {
	return int(d.p.thread_count)
}

// ActiveThreadType returns the threading method actually in use
// (AVCodecContext.active_thread_type). 0 = none, 1 = FF_THREAD_FRAME,
// 2 = FF_THREAD_SLICE. Populated after avcodec_open2.
func (d *DecoderContext) ActiveThreadType() int { return int(d.p.active_thread_type) }

// parseThreadType converts a thread type string to FFmpeg's integer constants.
// "frame" → FF_THREAD_FRAME (1), "slice" → FF_THREAD_SLICE (2),
// "frame+slice" → both (3). Returns 0 for unknown/empty (auto).
func parseThreadType(s string) int {
	switch s {
	case "frame":
		return 1 // FF_THREAD_FRAME
	case "slice":
		return 2 // FF_THREAD_SLICE
	case "frame+slice":
		return 3 // FF_THREAD_FRAME | FF_THREAD_SLICE
	default:
		return 0
	}
}

// ThreadsBusy returns the number of decode slice tasks currently executing
// inside execute2, or -1 if slice-threading is not in use for this decoder.
func (d *DecoderContext) ThreadsBusy() int { return int(C.mm_codec_threads_busy(d.tctx)) }
