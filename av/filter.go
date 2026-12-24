// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "libavfilter/avfilter.h"
// #include "libavfilter/buffersrc.h"
// #include "libavfilter/buffersink.h"
// #include "libavutil/channel_layout.h"
// #include "libavutil/downmix_info.h"
// #include "libavutil/frame.h"
// #include "libavutil/mem.h"
// #include "libavutil/opt.h"
// #include "libavutil/rational.h"
// #include "libavcodec/avcodec.h"
// #include <string.h>
// #include "mm_thread_count.h"
//
// // Helper: build the buffersrc args string for a video stream.
// static int make_video_src_args(char *buf, int buf_size,
//                                int width, int height,
//                                int pix_fmt,
//                                int tb_num, int tb_den,
//                                int sar_num, int sar_den,
//                                int fr_num, int fr_den) {
//     // frame_rate is only emitted when known (>0/>0). The buffer source
//     // accepts 0/1 but downstream filters that require constant frame
//     // rate (e.g. xfade, framerate, minterpolate) read this value via
//     // ff_filter_link(link)->frame_rate and refuse to configure when it
//     // is unset. Mirrors what fftools/ffmpeg_filter.c does for input pads.
//     if (fr_num > 0 && fr_den > 0) {
//         return snprintf(buf, buf_size,
//             "video_size=%dx%d:pix_fmt=%d:time_base=%d/%d:pixel_aspect=%d/%d:frame_rate=%d/%d",
//             width, height, pix_fmt, tb_num, tb_den, sar_num, sar_den,
//             fr_num, fr_den);
//     }
//     return snprintf(buf, buf_size,
//         "video_size=%dx%d:pix_fmt=%d:time_base=%d/%d:pixel_aspect=%d/%d",
//         width, height, pix_fmt, tb_num, tb_den, sar_num, sar_den);
// }
// // Helper: build the buffersrc args string for an audio stream.
// // Returns a negative AVERROR when the layout name is unknown, disagrees
// // with the channel count, or does not fit the buffer.
// static int make_audio_src_args(char *buf, int buf_size,
//                                int sample_fmt, int sample_rate,
//                                int nb_channels, const char *layout_name,
//                                int tb_num, int tb_den) {
//     // The abuffer source refuses a frame whose layout is not its own
//     // ("Changing audio frame properties on the fly is not supported."),
//     // so it takes the stream's layout when the stream names one: 5.1(side)
//     // is not the default for 6 channels. A stream with a bare channel
//     // count gets the default layout for that count, which is what the
//     // ffmpeg program guesses (guess_input_channel_layout in
//     // fftools/ffmpeg_demux.c) and which matches frames with a bare count
//     // and frames with the default layout alike.
//     AVChannelLayout layout = {0};
//     char layout_str[256];
//     int ret, n;
//     if (layout_name && *layout_name) {
//         ret = av_channel_layout_from_string(&layout, layout_name);
//         if (ret < 0) return ret;
//         if (nb_channels != 0 && layout.nb_channels != nb_channels) {
//             av_channel_layout_uninit(&layout);
//             return AVERROR(EINVAL);
//         }
//         nb_channels = layout.nb_channels;
//     }
//     if (layout.order == AV_CHANNEL_ORDER_UNSPEC) {
//         av_channel_layout_uninit(&layout);
//         av_channel_layout_default(&layout, nb_channels);
//     }
//     ret = av_channel_layout_describe(&layout, layout_str, sizeof(layout_str));
//     av_channel_layout_uninit(&layout);
//     if (ret < 0) return ret;
//     if (ret > (int)sizeof(layout_str)) return AVERROR(EINVAL);
//     // time_base must match the source frame's time_base. Otherwise the
//     // buffer source defaults to 1/sample_rate, which silently corrupts
//     // pts when the decoder uses a coarser tick (e.g. AVI MP3 audio
//     // delivers frames with pts incrementing by 1 per 1152-sample frame).
//     if (tb_num <= 0 || tb_den <= 0) {
//         tb_num = 1;
//         tb_den = sample_rate > 0 ? sample_rate : 1;
//     }
//     n = snprintf(buf, buf_size,
//         "sample_fmt=%d:sample_rate=%d:channels=%d:channel_layout=%s:time_base=%d/%d",
//         sample_fmt, sample_rate, nb_channels, layout_str, tb_num, tb_den);
//     if (n < 0 || n >= buf_size) return AVERROR(EINVAL);
//     return 0;
// }
// // Gives an abuffer source the downmix information of the frames it will be
// // fed. A filter reads it from its input link when the graph is configured,
// // not from the frames: aresample sets its mix levels from it
// // (config_output in libavfilter/af_aresample.c). The ffmpeg program passes
// // it the same way, as AVBufferSrcParameters.side_data
// // (configure_input_audio_filter in fftools/ffmpeg_filter.c).
// static int mm_buffersrc_set_downmix(AVFilterContext *src, int type,
//                                     double clev, double clev_ltrt,
//                                     double slev, double slev_ltrt, double lfe) {
//     AVBufferSrcParameters *par = av_buffersrc_parameters_alloc();
//     AVFrameSideData *sd;
//     AVDownmixInfo *di;
//     int ret;
//     if (!par) return AVERROR(ENOMEM);
//     sd = av_frame_side_data_new(&par->side_data, &par->nb_side_data,
//                                 AV_FRAME_DATA_DOWNMIX_INFO, sizeof(*di), 0);
//     if (!sd) {
//         av_free(par);
//         return AVERROR(ENOMEM);
//     }
//     di = (AVDownmixInfo *)sd->data;
//     di->preferred_downmix_type  = (enum AVDownmixType)type;
//     di->center_mix_level        = clev;
//     di->center_mix_level_ltrt   = clev_ltrt;
//     di->surround_mix_level      = slev;
//     di->surround_mix_level_ltrt = slev_ltrt;
//     di->lfe_mix_level           = lfe;
//     ret = av_buffersrc_parameters_set(src, par);
//     av_frame_side_data_free(&par->side_data, &par->nb_side_data);
//     av_free(par);
//     return ret;
// }
// // The downmix information on a sink's input link: what the graph says the
// // frames it gives carry. A filter passes its input link's on to its output
// // link unless it removes it (ff_filter_config_links in
// // libavfilter/avfilter.c), whether or not it copies it to its frames.
// static int mm_sink_downmix(const AVFilterContext *sink, AVDownmixInfo *out) {
//     int n = 0;
//     const AVFrameSideData *const *sd = av_buffersink_get_side_data(sink, &n);
//     const AVFrameSideData *e = av_frame_side_data_get_c(sd, n, AV_FRAME_DATA_DOWNMIX_INFO);
//     if (!e || !e->data || e->size < sizeof(*out)) return 0;
//     *out = *(const AVDownmixInfo *)e->data;
//     return 1;
// }
// static int mm_sink_layout_describe(AVFilterContext *sink, char *buf, int n) {
//     AVChannelLayout l = {0};
//     int ret = av_buffersink_get_ch_layout(sink, &l);
//     if (ret < 0) return ret;
//     ret = l.nb_channels > 0 ? av_channel_layout_describe(&l, buf, n) : AVERROR(EINVAL);
//     av_channel_layout_uninit(&l);
//     return ret;
// }
//
// // Push a frame into a buffer source, keeping the caller's reference.
// //
// // A frame decoded with DecoderOptions.MotionVectors carries the reference
// // payload in AV_FRAME_DATA_MOTION_VECTORS (see motion_vectors.go). A filter
// // reads that slot as an array of AVMotionVector, so the payload is taken
// // off a clone and the clone is pushed. The caller's frame keeps it. Stock
// // AVMotionVector bytes, and frames with no such side data, go in as they
// // are.
// static int mm_buffersrc_push(AVFilterContext *src, AVFrame *frame, int flags) {
//     // No frame is the end of the stream.
//     const AVFrameSideData *sd = !frame ? NULL :
//         av_frame_get_side_data(frame, AV_FRAME_DATA_MOTION_VECTORS);
//     AVFrame *clone;
//     int ret;
//     if (!sd || sd->size < 4 || memcmp(sd->data, "MVR1", 4))
//         return av_buffersrc_add_frame_flags(src, frame, flags);
//     clone = av_frame_clone(frame);
//     if (!clone)
//         return AVERROR(ENOMEM);
//     av_frame_remove_side_data(clone, AV_FRAME_DATA_MOTION_VECTORS);
//     ret = av_buffersrc_add_frame_flags(src, clone, flags);
//     av_frame_free(&clone);
//     return ret;
// }
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

// FilterGraph wraps an AVFilterGraph and the buffer source/sink contexts.
// Simple (1-in / 1-out) graphs are created with NewVideoFilterGraph or
// NewAudioFilterGraph. Complex (N-in / M-out) graphs use NewComplexFilterGraph.
type FilterGraph struct {
	// mu guards graph and tctx for the calls that may come from another
	// goroutine than the one filtering (ThreadCount, ThreadsBusy,
	// SendCommand), because SyncDownmixInfo replaces both.
	mu sync.RWMutex

	graph     *C.AVFilterGraph
	bufSrcs   []*C.AVFilterContext // one per input pad
	bufSinks  []*C.AVFilterContext // one per output pad
	mediaType MediaType
	tctx      *C.mm_filter_tctx_t // nil when execute not available

	// audioIn says which input pads are audio, and downmix holds the
	// downmix information each was set up with (nil for none).
	audioIn []bool
	downmix []*DownmixInfo
	// outDownmix holds, for each sink, the downmix information the graph
	// says its output carries (nil for none). Read when first asked for.
	outDownmix     []*DownmixInfo
	outDownmixRead bool
	// rebuild makes a new graph from the configuration this one was made
	// from, with the given downmix information for each input. nil for a
	// graph with no audio input.
	rebuild func(downmix []*DownmixInfo) (*FilterGraph, error)
	// frameSizes holds, for each sink, the frame size set with
	// SetOutputFrameSize (0 for none). Set again on a graph that replaces
	// this one.
	frameSizes []int
	// commands are the commands sent to the graph, the last argument for
	// each target and command, in the order first sent. They are sent again
	// to a graph that replaces this one.
	commands []filterCommand
}

type filterCommand struct{ target, cmd, arg string }

// VideoFilterGraphConfig carries the parameters needed to build a video filter graph.
type VideoFilterGraphConfig struct {
	Width      int
	Height     int
	PixFmt     int    // AVPixelFormat
	TBNum      int    // time_base numerator
	TBDen      int    // time_base denominator
	SARNum     int    // sample_aspect_ratio numerator
	SARDen     int    // sample_aspect_ratio denominator
	FRNum      int    // frame_rate numerator (0 = unknown, omitted from buffersrc args)
	FRDen      int    // frame_rate denominator
	FilterSpec string // e.g. "scale=1280:720"
	Threads    int    // 0 = libavfilter default; otherwise written to graph->nb_threads (Wave 7 #38)
}

// AudioFilterGraphConfig carries the parameters needed to build an audio filter graph.
type AudioFilterGraphConfig struct {
	SampleFmt  int // AVSampleFormat
	SampleRate int
	Channels   int
	// ChannelLayout names the layout of the frames the graph will be fed,
	// as libavutil spells it ("5.1(side)"); StreamInfo.ChannelLayout and
	// Frame.ChannelLayout return it. Empty, or a bare channel count, means
	// the default layout for Channels. The source refuses a frame in any
	// other layout. With a name, Channels may be 0; if both are given they
	// must agree.
	ChannelLayout string
	// DownmixInfo is the downmix information of the frames the graph will
	// be fed (Frame.DownmixInfo), or nil for none. A filter that mixes
	// channels down, aresample included when libavfilter inserts it, takes
	// its mix levels from this and not from the frames. It is rarely known
	// before the first frame: see FilterGraph.SyncDownmixInfo.
	DownmixInfo *DownmixInfo
	FilterSpec  string // e.g. "aresample=44100"
	Threads     int    // 0 = libavfilter default; otherwise written to graph->nb_threads (Wave 7 #38)
}

// NewVideoFilterGraph creates a video filter graph with a single filter chain.
// The FilterSpec is an ffmpeg filter string, e.g. "scale=1280:720,drawtext=...".
func NewVideoFilterGraph(cfg VideoFilterGraphConfig) (*FilterGraph, error) {
	graph := C.avfilter_graph_alloc()
	if graph == nil {
		return nil, &Err{Code: -12, Message: "avfilter_graph_alloc: out of memory"}
	}
	if cfg.Threads > 0 {
		graph.nb_threads = C.int(cfg.Threads)
	}

	cBufName := C.CString("buffer")
	defer C.free(unsafe.Pointer(cBufName))
	cSinkName := C.CString("buffersink")
	defer C.free(unsafe.Pointer(cSinkName))

	buffersrc := C.avfilter_get_by_name(cBufName)
	buffersink := C.avfilter_get_by_name(cSinkName)
	if buffersrc == nil || buffersink == nil {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("could not find buffer/buffersink filter")
	}

	// Build args string for the buffer source.
	var argsBuf [512]C.char
	C.make_video_src_args(&argsBuf[0], 512,
		C.int(cfg.Width), C.int(cfg.Height), C.int(cfg.PixFmt),
		C.int(cfg.TBNum), C.int(cfg.TBDen),
		C.int(cfg.SARNum), C.int(cfg.SARDen),
		C.int(cfg.FRNum), C.int(cfg.FRDen))

	cIn := C.CString("in")
	defer C.free(unsafe.Pointer(cIn))
	cOut := C.CString("out")
	defer C.free(unsafe.Pointer(cOut))

	var srcCtx *C.AVFilterContext
	ret := C.avfilter_graph_create_filter(&srcCtx, buffersrc,
		cIn, &argsBuf[0], nil, graph)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("create buffer source: %w", newErr(ret))
	}

	var sinkCtx *C.AVFilterContext
	ret = C.avfilter_graph_create_filter(&sinkCtx, buffersink,
		cOut, nil, nil, graph)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("create buffersink: %w", newErr(ret))
	}

	// Wire source -> filter chain -> sink using avfilter_graph_parse_ptr.
	outputs := C.avfilter_inout_alloc()
	inputs := C.avfilter_inout_alloc()
	if outputs == nil || inputs == nil {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_inout_alloc: out of memory")
	}

	outputs.name = C.av_strdup(cIn)
	outputs.filter_ctx = srcCtx
	outputs.pad_idx = 0
	outputs.next = nil

	inputs.name = C.av_strdup(cOut)
	inputs.filter_ctx = sinkCtx
	inputs.pad_idx = 0
	inputs.next = nil

	cSpec := C.CString(cfg.FilterSpec)
	defer C.free(unsafe.Pointer(cSpec))

	ret = C.avfilter_graph_parse_ptr(graph, cSpec, &inputs, &outputs, nil)
	C.avfilter_inout_free(&inputs)
	C.avfilter_inout_free(&outputs)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_parse_ptr(%q): %w", cfg.FilterSpec, newErr(ret))
	}

	ret = C.avfilter_graph_config(graph, nil)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_config: %w", newErr(ret))
	}

	return &FilterGraph{
		graph:     graph,
		bufSrcs:   []*C.AVFilterContext{srcCtx},
		bufSinks:  []*C.AVFilterContext{sinkCtx},
		mediaType: MediaTypeVideo,
		tctx:      C.mm_install_filter_tracker(graph),
	}, nil
}

// Close frees the filter graph.
func (fg *FilterGraph) Close() error {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	if fg.graph != nil {
		C.mm_filter_tctx_free(fg.graph, fg.tctx)
		fg.tctx = nil
		C.avfilter_graph_free(&fg.graph)
		fg.graph = nil
	}
	fg.bufSrcs = nil
	fg.bufSinks = nil
	return nil
}

// NumInputs returns the number of input pads.
func (fg *FilterGraph) NumInputs() int { return len(fg.bufSrcs) }

// NumOutputs returns the number of output pads.
func (fg *FilterGraph) NumOutputs() int { return len(fg.bufSinks) }

// PushFrame sends a frame into the first (index 0) buffer source.
func (fg *FilterGraph) PushFrame(f *Frame) error {
	return fg.PushFrameAt(0, f)
}

// PushFrameAt sends a frame into the buffer source at the given index.
func (fg *FilterGraph) PushFrameAt(idx int, f *Frame) error {
	if idx < 0 || idx >= len(fg.bufSrcs) {
		return fmt.Errorf("filter input index %d out of range [0, %d)", idx, len(fg.bufSrcs))
	}
	ret := C.mm_buffersrc_push(fg.bufSrcs[idx], f.raw(),
		C.AV_BUFFERSRC_FLAG_KEEP_REF|fg.pushFlag())
	return newErr(ret)
}

// pushFlag returns AV_BUFFERSRC_FLAG_PUSH for a graph with no buffer sinks.
//
// Without the flag av_buffersrc_add_frame_flags only queues the frame on the
// source's output link; the graph runs when a buffer sink is pulled
// (av_buffersink_get_frame). A sink-only graph has nothing to pull, so every
// frame of the stream would stay queued until the graph is freed and its
// sink filters would do no work until then. With the flag the call runs the
// graph until it has nothing left to do (push_frame in
// libavfilter/buffersrc.c), which is how fftools feeds every graph
// (ffmpeg_filter.c: send_frame and send_eof).
func (fg *FilterGraph) pushFlag() C.int {
	if len(fg.bufSinks) == 0 {
		return C.AV_BUFFERSRC_FLAG_PUSH
	}
	return 0
}

// PullFrame receives a filtered frame from the first (index 0) buffer sink.
// Returns ErrEAgain if no frame is ready yet, ErrEOF when flushing is complete.
func (fg *FilterGraph) PullFrame(f *Frame) error {
	return fg.PullFrameAt(0, f)
}

// PullFrameAt receives a filtered frame from the buffer sink at the given index.
func (fg *FilterGraph) PullFrameAt(idx int, f *Frame) error {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return fmt.Errorf("filter output index %d out of range [0, %d)", idx, len(fg.bufSinks))
	}
	ret := C.av_buffersink_get_frame(fg.bufSinks[idx], f.raw())
	return newErr(ret)
}

// Flush signals end-of-stream to the first (index 0) buffer source.
func (fg *FilterGraph) Flush() error {
	return fg.FlushAt(0)
}

// FlushAt signals end-of-stream to the buffer source at the given index.
func (fg *FilterGraph) FlushAt(idx int) error {
	if idx < 0 || idx >= len(fg.bufSrcs) {
		return fmt.Errorf("filter input index %d out of range [0, %d)", idx, len(fg.bufSrcs))
	}
	ret := C.av_buffersrc_add_frame_flags(fg.bufSrcs[idx], nil, fg.pushFlag())
	return newErr(ret)
}

// OutputWidth returns the output video width of the sink at the given index.
func (fg *FilterGraph) OutputWidth(idx int) int {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return 0
	}
	return int(C.av_buffersink_get_w(fg.bufSinks[idx]))
}

// OutputHeight returns the output video height of the sink at the given index.
func (fg *FilterGraph) OutputHeight(idx int) int {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return 0
	}
	return int(C.av_buffersink_get_h(fg.bufSinks[idx]))
}

// OutputPixFmt returns the output pixel format of the sink at the given index.
func (fg *FilterGraph) OutputPixFmt(idx int) int {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return -1
	}
	return int(C.av_buffersink_get_format(fg.bufSinks[idx]))
}

// OutputSampleRate returns the output sample rate of the audio sink at the given index.
func (fg *FilterGraph) OutputSampleRate(idx int) int {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return 0
	}
	return int(C.av_buffersink_get_sample_rate(fg.bufSinks[idx]))
}

// OutputSampleFmt returns the output AVSampleFormat of the audio sink at the given index.
// Returns -1 if the index is out of range.
func (fg *FilterGraph) OutputSampleFmt(idx int) int {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return -1
	}
	return int(C.av_buffersink_get_format(fg.bufSinks[idx]))
}

// OutputChannels returns the number of audio channels of the sink at the given index.
func (fg *FilterGraph) OutputChannels(idx int) int {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return 0
	}
	return int(C.av_buffersink_get_channels(fg.bufSinks[idx]))
}

// OutputChannelLayout returns the name of the channel layout of the sink at
// the given index, as libavutil spells it ("stereo", "5.1(side)"). Returns
// "" when the index is out of range or the sink is not audio.
func (fg *FilterGraph) OutputChannelLayout(idx int) string {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return ""
	}
	if C.av_buffersink_get_type(fg.bufSinks[idx]) != C.AVMEDIA_TYPE_AUDIO {
		return ""
	}
	buf := make([]C.char, 256)
	need := int(C.mm_sink_layout_describe(fg.bufSinks[idx], &buf[0], C.int(len(buf))))
	if need > len(buf) {
		buf = make([]C.char, need)
		need = int(C.mm_sink_layout_describe(fg.bufSinks[idx], &buf[0], C.int(len(buf))))
	}
	if need < 0 || need > len(buf) {
		return ""
	}
	return C.GoString(&buf[0])
}

// SetOutputFrameSize makes the audio sink at the given index give frames of
// exactly n samples, except the last, which may be shorter. The ffmpeg
// program does the same for an encoder with a fixed frame size. n <= 0, an
// index out of range and a sink that is not audio are ignored.
func (fg *FilterGraph) SetOutputFrameSize(idx, n int) {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	if fg.graph == nil || n <= 0 || idx < 0 || idx >= len(fg.bufSinks) {
		return
	}
	if C.av_buffersink_get_type(fg.bufSinks[idx]) != C.AVMEDIA_TYPE_AUDIO {
		return
	}
	C.av_buffersink_set_frame_size(fg.bufSinks[idx], C.uint(n))
	if fg.frameSizes == nil {
		fg.frameSizes = make([]int, len(fg.bufSinks))
	}
	fg.frameSizes[idx] = n
}

// OutputFrameRate returns the output frame rate of the video sink at the
// given index, as (num, den). Returns (0, 0) when the sink does not advertise
// a frame rate (e.g. audio sinks, or video graphs whose final filter has
// not propagated frame_rate metadata).
func (fg *FilterGraph) OutputFrameRate(idx int) (int, int) {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return 0, 0
	}
	r := C.av_buffersink_get_frame_rate(fg.bufSinks[idx])
	return int(r.num), int(r.den)
}

// OutputTimeBase returns the output time base of the sink at the given
// index, as (num, den). Returns (0, 0) when the index is out of range.
func (fg *FilterGraph) OutputTimeBase(idx int) (int, int) {
	if idx < 0 || idx >= len(fg.bufSinks) {
		return 0, 0
	}
	r := C.av_buffersink_get_time_base(fg.bufSinks[idx])
	return int(r.num), int(r.den)
}

// SendCommand sends a command to a named filter in the graph.
// This is used for live parameter reconfiguration (e.g. changing drawtext,
// volume, etc.) without rebuilding the graph.
// target is the filter instance name, cmd is the command, and arg is its argument.
func (fg *FilterGraph) SendCommand(target, cmd, arg string) error {
	// The write lock: the command is recorded, and a replacement graph must
	// not be swapped in between sending and recording.
	fg.mu.Lock()
	defer fg.mu.Unlock()
	if fg.graph == nil {
		return fmt.Errorf("send command %q to filter %q: the filter graph is closed", cmd, target)
	}
	if err := sendFilterCommand(fg.graph, target, cmd, arg); err != nil {
		return err
	}
	for i := range fg.commands {
		if fg.commands[i].target == target && fg.commands[i].cmd == cmd {
			fg.commands[i].arg = arg
			return nil
		}
	}
	fg.commands = append(fg.commands, filterCommand{target, cmd, arg})
	return nil
}

func sendFilterCommand(graph *C.AVFilterGraph, target, cmd, arg string) error {
	cTarget := C.CString(target)
	defer C.free(unsafe.Pointer(cTarget))
	cCmd := C.CString(cmd)
	defer C.free(unsafe.Pointer(cCmd))
	cArg := C.CString(arg)
	defer C.free(unsafe.Pointer(cArg))

	var resBuf [1024]C.char
	ret := C.avfilter_graph_send_command(graph, cTarget, cCmd, cArg,
		&resBuf[0], 1024, 0)
	if ret < 0 {
		return fmt.Errorf("send command %q to filter %q: %w", cmd, target, newErr(ret))
	}
	return nil
}

// setSrcDownmix gives an abuffer source downmix information; nil is none.
func setSrcDownmix(src *C.AVFilterContext, d *DownmixInfo) error {
	if d == nil {
		return nil
	}
	ret := C.mm_buffersrc_set_downmix(src, C.int(d.PreferredType),
		C.double(d.CenterMixLevel), C.double(d.CenterMixLevelLtRt),
		C.double(d.SurroundMixLevel), C.double(d.SurroundMixLevelLtRt),
		C.double(d.LFEMixLevel))
	if ret < 0 {
		return fmt.Errorf("audio source: downmix information: %w", newErr(ret))
	}
	return nil
}

func copyDownmix(d *DownmixInfo) *DownmixInfo {
	if d == nil {
		return nil
	}
	c := *d
	return &c
}

func sameDownmix(a, b *DownmixInfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// padDownmix returns, for each pad, whether it is audio and the downmix
// information it was given.
func padDownmix(pads []FilterPadConfig) ([]bool, []*DownmixInfo) {
	audio := make([]bool, len(pads))
	downmix := make([]*DownmixInfo, len(pads))
	for i, p := range pads {
		audio[i] = p.MediaType == MediaTypeAudio
		if audio[i] {
			downmix[i] = copyDownmix(p.DownmixInfo)
		}
	}
	return audio, downmix
}

func padsWithDownmix(pads []FilterPadConfig, downmix []*DownmixInfo) []FilterPadConfig {
	out := append([]FilterPadConfig(nil), pads...)
	for i := range out {
		out[i].DownmixInfo = downmix[i]
	}
	return out
}

// OutputDownmixInfo returns the downmix information the graph says the
// frames from sink idx carry: an input's, passed along by the filters
// between. The second result is false when there is none, which is the
// usual case, and after a filter that mixes the channels down.
func (fg *FilterGraph) OutputDownmixInfo(idx int) (DownmixInfo, bool) {
	if !fg.outDownmixRead {
		fg.outDownmix = make([]*DownmixInfo, len(fg.bufSinks))
		// A graph whose inputs have none has none to pass along.
		some := false
		for _, d := range fg.downmix {
			some = some || d != nil
		}
		for i, sink := range fg.bufSinks {
			var di C.AVDownmixInfo
			if some && C.mm_sink_downmix(sink, &di) != 0 {
				fg.outDownmix[i] = &DownmixInfo{
					PreferredType:        DownmixType(di.preferred_downmix_type),
					CenterMixLevel:       float64(di.center_mix_level),
					CenterMixLevelLtRt:   float64(di.center_mix_level_ltrt),
					SurroundMixLevel:     float64(di.surround_mix_level),
					SurroundMixLevelLtRt: float64(di.surround_mix_level_ltrt),
					LFEMixLevel:          float64(di.lfe_mix_level),
				}
			}
		}
		fg.outDownmixRead = true
	}
	if idx < 0 || idx >= len(fg.outDownmix) || fg.outDownmix[idx] == nil {
		return DownmixInfo{}, false
	}
	return *fg.outDownmix[idx], true
}

// StampDownmixInfo puts the downmix information of sink idx on a frame
// pulled from it, if the frame carries none. Some filters make their output
// frames without their input's properties (amix, loudnorm), so the
// information stops at them although the graph still says the stream has
// it. A graph fed these frames then finds it with SyncDownmixInfo, as a
// later filter in one libavfilter graph finds it on its link.
func (fg *FilterGraph) StampDownmixInfo(idx int, f *Frame) error {
	di, ok := fg.OutputDownmixInfo(idx)
	if !ok || f == nil {
		return nil
	}
	if _, has := f.DownmixInfo(); has {
		return nil
	}
	return f.SetDownmixInfo(di)
}

// IsAudioInput reports whether input idx is an audio pad.
func (fg *FilterGraph) IsAudioInput(idx int) bool {
	return idx >= 0 && idx < len(fg.audioIn) && fg.audioIn[idx]
}

// InputDownmixInfo returns the downmix information input idx was set up
// with. The second result is false when it has none.
func (fg *FilterGraph) InputDownmixInfo(idx int) (DownmixInfo, bool) {
	if idx < 0 || idx >= len(fg.downmix) || fg.downmix[idx] == nil {
		return DownmixInfo{}, false
	}
	return *fg.downmix[idx], true
}

// SyncDownmixInfoAt is SyncDownmixInfo for one input: f is the frame about
// to be pushed to input idx.
func (fg *FilterGraph) SyncDownmixInfoAt(idx int, f *Frame) (bool, error) {
	if idx < 0 || idx >= len(fg.audioIn) || !fg.audioIn[idx] || f == nil {
		return false, nil
	}
	var want *DownmixInfo
	if di, ok := f.DownmixInfo(); ok {
		want = &di
	}
	if sameDownmix(fg.downmix[idx], want) {
		return false, nil
	}
	downmix := append([]*DownmixInfo(nil), fg.downmix...)
	downmix[idx] = want
	if err := fg.replace(downmix); err != nil {
		return false, err
	}
	return true, nil
}

// SyncDownmixInfo sets the graph up again when a frame carries downmix
// information other than what its input was set up with, and reports
// whether it did. frames[i] is the frame about to be pushed to input i; nil
// leaves that input as it is. Call it before pushing.
//
// The mix levels of a stream reach a filter through the graph's
// configuration, and a decoder only gives them with its frames, so a graph
// made before the first frame cannot have them. The ffmpeg program sets its
// filters up from the first frame and again when the information changes
// ("downmix medatata changed" in fftools/ffmpeg_filter.c); this does the
// same. It costs nothing for a frame whose information is what the input
// already has, which is every frame of most streams.
//
// The new graph is made from the configuration the old one was made from,
// so its outputs have the same formats. Frames the old graph still held are
// dropped with it, and its filters start from their initial state, as in
// the program: pull what is ready, and for a graph with several inputs call
// this before the first push to any of them. Commands sent with SendCommand
// are sent again. If the new graph cannot be made, the old one is kept and
// the result is false with the error. A closed graph stays closed.
func (fg *FilterGraph) SyncDownmixInfo(frames []*Frame) (bool, error) {
	var downmix []*DownmixInfo
	for i, f := range frames {
		if i >= len(fg.audioIn) || !fg.audioIn[i] || f == nil {
			continue
		}
		var want *DownmixInfo
		if di, ok := f.DownmixInfo(); ok {
			want = &di
		}
		if sameDownmix(fg.downmix[i], want) {
			continue
		}
		if downmix == nil {
			downmix = append([]*DownmixInfo(nil), fg.downmix...)
		}
		downmix[i] = want
	}
	if downmix == nil {
		return false, nil
	}
	if err := fg.replace(downmix); err != nil {
		return false, err
	}
	return true, nil
}

var errFilterGraphClosed = errors.New("set up the filter graph again for new downmix information: the filter graph is closed")

// replace swaps in a graph made with the given downmix information.
func (fg *FilterGraph) replace(downmix []*DownmixInfo) error {
	if fg.rebuild == nil {
		return fmt.Errorf("filter graph cannot be set up again")
	}
	fg.mu.RLock()
	closed := fg.graph == nil
	fg.mu.RUnlock()
	if closed {
		return errFilterGraphClosed
	}
	next, err := fg.rebuild(downmix)
	if err != nil {
		return fmt.Errorf("set up the filter graph again for new downmix information: %w", err)
	}

	fg.mu.Lock()
	defer fg.mu.Unlock()
	// Closed while the new graph was being made: it must stay closed.
	if fg.graph == nil {
		next.Close()
		return errFilterGraphClosed
	}
	for _, c := range fg.commands {
		if err := sendFilterCommand(next.graph, c.target, c.cmd, c.arg); err != nil {
			next.Close()
			return fmt.Errorf("set up the filter graph again for new downmix information: %w", err)
		}
	}
	C.mm_filter_tctx_free(fg.graph, fg.tctx)
	C.avfilter_graph_free(&fg.graph)
	fg.graph, fg.tctx = next.graph, next.tctx
	fg.bufSrcs, fg.bufSinks = next.bufSrcs, next.bufSinks
	fg.downmix = next.downmix
	fg.outDownmix, fg.outDownmixRead = nil, false
	for i, n := range fg.frameSizes {
		if n > 0 && i < len(fg.bufSinks) {
			C.av_buffersink_set_frame_size(fg.bufSinks[i], C.uint(n))
		}
	}
	// next is now an empty shell: its graph belongs to fg.
	next.graph, next.tctx, next.bufSrcs, next.bufSinks = nil, nil, nil, nil
	return nil
}

// audioSrcArgs writes the abuffer source arguments for an audio input.
func audioSrcArgs(buf *[512]C.char, sampleFmt, sampleRate, channels int, layout string, tbNum, tbDen int) error {
	var cLayout *C.char
	if layout != "" {
		cLayout = C.CString(layout)
		defer C.free(unsafe.Pointer(cLayout))
	}
	ret := C.make_audio_src_args(&buf[0], C.int(len(buf)),
		C.int(sampleFmt), C.int(sampleRate), C.int(channels), cLayout,
		C.int(tbNum), C.int(tbDen))
	if ret < 0 {
		return fmt.Errorf("audio source: channel layout %q for %d channels: %w", layout, channels, newErr(ret))
	}
	return nil
}

// NewAudioFilterGraph creates an audio filter graph with a single filter chain.
// The FilterSpec is an ffmpeg audio filter string, e.g. "aresample=44100" or "anull".
func NewAudioFilterGraph(cfg AudioFilterGraphConfig) (*FilterGraph, error) {
	graph := C.avfilter_graph_alloc()
	if graph == nil {
		return nil, &Err{Code: -12, Message: "avfilter_graph_alloc: out of memory"}
	}
	if cfg.Threads > 0 {
		graph.nb_threads = C.int(cfg.Threads)
	}

	cBufName := C.CString("abuffer")
	defer C.free(unsafe.Pointer(cBufName))
	cSinkName := C.CString("abuffersink")
	defer C.free(unsafe.Pointer(cSinkName))

	abuffersrc := C.avfilter_get_by_name(cBufName)
	abuffersink := C.avfilter_get_by_name(cSinkName)
	if abuffersrc == nil || abuffersink == nil {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("could not find abuffer/abuffersink filter")
	}

	var argsBuf [512]C.char
	if err := audioSrcArgs(&argsBuf, cfg.SampleFmt, cfg.SampleRate, cfg.Channels,
		cfg.ChannelLayout, 1, cfg.SampleRate); err != nil {
		C.avfilter_graph_free(&graph)
		return nil, err
	}

	cIn := C.CString("in")
	defer C.free(unsafe.Pointer(cIn))
	cOut := C.CString("out")
	defer C.free(unsafe.Pointer(cOut))

	var srcCtx *C.AVFilterContext
	ret := C.avfilter_graph_create_filter(&srcCtx, abuffersrc,
		cIn, &argsBuf[0], nil, graph)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("create abuffer source: %w", newErr(ret))
	}
	if err := setSrcDownmix(srcCtx, cfg.DownmixInfo); err != nil {
		C.avfilter_graph_free(&graph)
		return nil, err
	}

	var sinkCtx *C.AVFilterContext
	ret = C.avfilter_graph_create_filter(&sinkCtx, abuffersink,
		cOut, nil, nil, graph)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("create abuffersink: %w", newErr(ret))
	}

	outputs := C.avfilter_inout_alloc()
	inputs := C.avfilter_inout_alloc()
	if outputs == nil || inputs == nil {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_inout_alloc: out of memory")
	}

	outputs.name = C.av_strdup(cIn)
	outputs.filter_ctx = srcCtx
	outputs.pad_idx = 0
	outputs.next = nil

	inputs.name = C.av_strdup(cOut)
	inputs.filter_ctx = sinkCtx
	inputs.pad_idx = 0
	inputs.next = nil

	cSpec := C.CString(cfg.FilterSpec)
	defer C.free(unsafe.Pointer(cSpec))

	ret = C.avfilter_graph_parse_ptr(graph, cSpec, &inputs, &outputs, nil)
	C.avfilter_inout_free(&inputs)
	C.avfilter_inout_free(&outputs)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_parse_ptr(%q): %w", cfg.FilterSpec, newErr(ret))
	}

	ret = C.avfilter_graph_config(graph, nil)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_config: %w", newErr(ret))
	}

	return &FilterGraph{
		graph:     graph,
		bufSrcs:   []*C.AVFilterContext{srcCtx},
		bufSinks:  []*C.AVFilterContext{sinkCtx},
		mediaType: MediaTypeAudio,
		tctx:      C.mm_install_filter_tracker(graph),
		audioIn:   []bool{true},
		downmix:   []*DownmixInfo{copyDownmix(cfg.DownmixInfo)},
		rebuild: func(downmix []*DownmixInfo) (*FilterGraph, error) {
			c := cfg
			c.DownmixInfo = downmix[0]
			return NewAudioFilterGraph(c)
		},
	}, nil
}

// MediaType returns the media type of the filter graph (video or audio).
func (fg *FilterGraph) MediaType() MediaType {
	return fg.mediaType
}

// ---------- Complex (multi-input / multi-output) filter graphs ----------

// FilterPadConfig describes one input pad of a complex filter graph.
type FilterPadConfig struct {
	Label     string    // pad label in the filter spec, e.g. "in0"
	MediaType MediaType // MediaTypeVideo or MediaTypeAudio

	// Video parameters (only when MediaType == MediaTypeVideo).
	Width, Height, PixFmt int
	TBNum, TBDen          int
	SARNum, SARDen        int
	FRNum, FRDen          int // frame_rate (0/0 = unknown, omitted from buffersrc args)

	// Audio parameters (only when MediaType == MediaTypeAudio).
	SampleFmt, SampleRate, Channels int
	// ChannelLayout is as in AudioFilterGraphConfig: the name of the
	// layout of the frames this pad will be fed; empty means the default
	// for Channels.
	ChannelLayout string
	// DownmixInfo is as in AudioFilterGraphConfig: the downmix information
	// of the frames this pad will be fed, or nil for none.
	DownmixInfo *DownmixInfo
}

// FilterOutputConfig describes one output pad of a complex filter graph.
type FilterOutputConfig struct {
	Label     string    // pad label in the filter spec, e.g. "out0"
	MediaType MediaType // MediaTypeVideo or MediaTypeAudio
}

// ComplexFilterGraphConfig configures a multi-input / multi-output filter graph.
// The FilterSpec must reference all input/output labels, e.g.
// "[in0][in1]overlay[out0]" or "[in0]split[out0][out1]".
type ComplexFilterGraphConfig struct {
	Inputs     []FilterPadConfig
	Outputs    []FilterOutputConfig
	FilterSpec string
	Threads    int // 0 = libavfilter default; otherwise written to graph->nb_threads (Wave 7 #38)
}

// NewComplexFilterGraph creates a filter graph with an arbitrary number of
// buffer sources and buffer sinks, connected by the given FilterSpec.
func NewComplexFilterGraph(cfg ComplexFilterGraphConfig) (*FilterGraph, error) {
	if len(cfg.Inputs) == 0 {
		return nil, fmt.Errorf("complex filter graph requires at least one input")
	}
	if len(cfg.Outputs) == 0 {
		return nil, fmt.Errorf("complex filter graph requires at least one output")
	}

	graph := C.avfilter_graph_alloc()
	if graph == nil {
		return nil, &Err{Code: -12, Message: "avfilter_graph_alloc: out of memory"}
	}
	if cfg.Threads > 0 {
		graph.nb_threads = C.int(cfg.Threads)
	}

	// --- Create buffer sources for each input pad ---
	bufSrcs := make([]*C.AVFilterContext, len(cfg.Inputs))
	for i, inp := range cfg.Inputs {
		var srcFilter *C.AVFilter
		var argsBuf [512]C.char

		switch inp.MediaType {
		case MediaTypeVideo:
			cName := C.CString("buffer")
			srcFilter = C.avfilter_get_by_name(cName)
			C.free(unsafe.Pointer(cName))
			if srcFilter == nil {
				C.avfilter_graph_free(&graph)
				return nil, fmt.Errorf("buffer filter not found")
			}
			C.make_video_src_args(&argsBuf[0], 512,
				C.int(inp.Width), C.int(inp.Height), C.int(inp.PixFmt),
				C.int(inp.TBNum), C.int(inp.TBDen),
				C.int(inp.SARNum), C.int(inp.SARDen),
				C.int(inp.FRNum), C.int(inp.FRDen))

		case MediaTypeAudio:
			cName := C.CString("abuffer")
			srcFilter = C.avfilter_get_by_name(cName)
			C.free(unsafe.Pointer(cName))
			if srcFilter == nil {
				C.avfilter_graph_free(&graph)
				return nil, fmt.Errorf("abuffer filter not found")
			}
			if err := audioSrcArgs(&argsBuf, inp.SampleFmt, inp.SampleRate, inp.Channels,
				inp.ChannelLayout, inp.TBNum, inp.TBDen); err != nil {
				C.avfilter_graph_free(&graph)
				return nil, fmt.Errorf("pad %q: %w", inp.Label, err)
			}

		default:
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("unsupported input media type for pad %q", inp.Label)
		}

		cLabel := C.CString(inp.Label)
		ret := C.avfilter_graph_create_filter(&bufSrcs[i], srcFilter,
			cLabel, &argsBuf[0], nil, graph)
		C.free(unsafe.Pointer(cLabel))
		if ret < 0 {
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("create buffer source %q: %w", inp.Label, newErr(ret))
		}
		if inp.MediaType == MediaTypeAudio {
			if err := setSrcDownmix(bufSrcs[i], inp.DownmixInfo); err != nil {
				C.avfilter_graph_free(&graph)
				return nil, fmt.Errorf("pad %q: %w", inp.Label, err)
			}
		}
	}

	// --- Create buffer sinks for each output pad ---
	bufSinks := make([]*C.AVFilterContext, len(cfg.Outputs))
	for i, out := range cfg.Outputs {
		var sinkFilter *C.AVFilter

		switch out.MediaType {
		case MediaTypeVideo:
			cName := C.CString("buffersink")
			sinkFilter = C.avfilter_get_by_name(cName)
			C.free(unsafe.Pointer(cName))
		case MediaTypeAudio:
			cName := C.CString("abuffersink")
			sinkFilter = C.avfilter_get_by_name(cName)
			C.free(unsafe.Pointer(cName))
		default:
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("unsupported output media type for pad %q", out.Label)
		}

		if sinkFilter == nil {
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("buffersink filter not found for %q", out.Label)
		}

		cLabel := C.CString(out.Label)
		ret := C.avfilter_graph_create_filter(&bufSinks[i], sinkFilter,
			cLabel, nil, nil, graph)
		C.free(unsafe.Pointer(cLabel))
		if ret < 0 {
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("create buffer sink %q: %w", out.Label, newErr(ret))
		}
	}

	// --- Build AVFilterInOut linked lists ---
	// "outputs" = graph open output pads = buffer sources.
	// "inputs"  = graph open input pads  = buffer sinks.
	// Linked lists are built in reverse order so index 0 is the head.
	var outputs *C.AVFilterInOut
	for i := len(cfg.Inputs) - 1; i >= 0; i-- {
		io := C.avfilter_inout_alloc()
		if io == nil {
			C.avfilter_inout_free(&outputs)
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("avfilter_inout_alloc: out of memory")
		}
		cLabel := C.CString(cfg.Inputs[i].Label)
		io.name = C.av_strdup(cLabel)
		C.free(unsafe.Pointer(cLabel))
		io.filter_ctx = bufSrcs[i]
		io.pad_idx = 0
		io.next = outputs
		outputs = io
	}

	var inputs *C.AVFilterInOut
	for i := len(cfg.Outputs) - 1; i >= 0; i-- {
		io := C.avfilter_inout_alloc()
		if io == nil {
			C.avfilter_inout_free(&inputs)
			C.avfilter_inout_free(&outputs)
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("avfilter_inout_alloc: out of memory")
		}
		cLabel := C.CString(cfg.Outputs[i].Label)
		io.name = C.av_strdup(cLabel)
		C.free(unsafe.Pointer(cLabel))
		io.filter_ctx = bufSinks[i]
		io.pad_idx = 0
		io.next = inputs
		inputs = io
	}

	// --- Parse, link, and configure ---
	cSpec := C.CString(cfg.FilterSpec)
	defer C.free(unsafe.Pointer(cSpec))

	ret := C.avfilter_graph_parse_ptr(graph, cSpec, &inputs, &outputs, nil)
	C.avfilter_inout_free(&inputs)
	C.avfilter_inout_free(&outputs)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_parse_ptr(%q): %w", cfg.FilterSpec, newErr(ret))
	}

	ret = C.avfilter_graph_config(graph, nil)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_config: %w", newErr(ret))
	}

	audioIn, downmix := padDownmix(cfg.Inputs)
	// Copies: the caller keeps its slices.
	pads := append([]FilterPadConfig(nil), cfg.Inputs...)
	outs := append([]FilterOutputConfig(nil), cfg.Outputs...)
	return &FilterGraph{
		graph:     graph,
		bufSrcs:   bufSrcs,
		bufSinks:  bufSinks,
		mediaType: cfg.Inputs[0].MediaType,
		tctx:      C.mm_install_filter_tracker(graph),
		audioIn:   audioIn,
		downmix:   downmix,
		rebuild: func(downmix []*DownmixInfo) (*FilterGraph, error) {
			c := cfg
			c.Inputs = padsWithDownmix(pads, downmix)
			c.Outputs = outs
			return NewComplexFilterGraph(c)
		},
	}, nil
}

// ---------- Source-only / sink-only filter graphs (Wave 7 #36b) ----------

// SourceFilterGraphConfig configures a source-only filter graph: zero
// buffer sources, N buffer sinks. The FilterSpec must contain a libavfilter
// source filter (e.g. "color=c=black:s=320x240:r=24:d=1[out0]" or
// "testsrc2=d=5[out0]") that emits frames into the named output pads.
type SourceFilterGraphConfig struct {
	Outputs    []FilterOutputConfig
	FilterSpec string
	Threads    int // 0 = libavfilter default
}

// NewSourceFilterGraph creates a filter graph with zero inputs and N
// buffer sinks, fed by source filters declared inside FilterSpec.
//
// Wave 7 #36b — backs KindFilterSource runtime nodes (color, testsrc,
// sine, anullsrc, movie, …). Mirrors the source-filter half of
// avfilter_graph_parse_ptr's contract: when the parsed graph has no
// open input pads, the inputs linked list (= currently-open outputs
// to attach to those open input pads) is nil.
func NewSourceFilterGraph(cfg SourceFilterGraphConfig) (*FilterGraph, error) {
	if len(cfg.Outputs) == 0 {
		return nil, fmt.Errorf("source filter graph requires at least one output")
	}
	if cfg.FilterSpec == "" {
		return nil, fmt.Errorf("source filter graph requires a non-empty FilterSpec")
	}

	graph := C.avfilter_graph_alloc()
	if graph == nil {
		return nil, &Err{Code: -12, Message: "avfilter_graph_alloc: out of memory"}
	}
	if cfg.Threads > 0 {
		graph.nb_threads = C.int(cfg.Threads)
	}

	// --- Create buffer sinks for each output pad ---
	bufSinks := make([]*C.AVFilterContext, len(cfg.Outputs))
	for i, out := range cfg.Outputs {
		var sinkFilter *C.AVFilter
		switch out.MediaType {
		case MediaTypeVideo:
			cName := C.CString("buffersink")
			sinkFilter = C.avfilter_get_by_name(cName)
			C.free(unsafe.Pointer(cName))
		case MediaTypeAudio:
			cName := C.CString("abuffersink")
			sinkFilter = C.avfilter_get_by_name(cName)
			C.free(unsafe.Pointer(cName))
		default:
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("unsupported output media type for pad %q", out.Label)
		}
		if sinkFilter == nil {
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("buffersink filter not found for %q", out.Label)
		}

		cLabel := C.CString(out.Label)
		ret := C.avfilter_graph_create_filter(&bufSinks[i], sinkFilter,
			cLabel, nil, nil, graph)
		C.free(unsafe.Pointer(cLabel))
		if ret < 0 {
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("create buffer sink %q: %w", out.Label, newErr(ret))
		}
	}

	// --- Build AVFilterInOut linked list for the parsed graph's open
	// outputs (each output pad in FilterSpec gets attached to the
	// corresponding buffersink). The parsed graph has no open inputs,
	// so the outputs side of avfilter_graph_parse_ptr is nil.
	var inputs *C.AVFilterInOut
	for i := len(cfg.Outputs) - 1; i >= 0; i-- {
		io := C.avfilter_inout_alloc()
		if io == nil {
			C.avfilter_inout_free(&inputs)
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("avfilter_inout_alloc: out of memory")
		}
		cLabel := C.CString(cfg.Outputs[i].Label)
		io.name = C.av_strdup(cLabel)
		C.free(unsafe.Pointer(cLabel))
		io.filter_ctx = bufSinks[i]
		io.pad_idx = 0
		io.next = inputs
		inputs = io
	}

	cSpec := C.CString(cfg.FilterSpec)
	defer C.free(unsafe.Pointer(cSpec))

	var outputs *C.AVFilterInOut
	ret := C.avfilter_graph_parse_ptr(graph, cSpec, &inputs, &outputs, nil)
	C.avfilter_inout_free(&inputs)
	C.avfilter_inout_free(&outputs)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_parse_ptr(%q): %w", cfg.FilterSpec, newErr(ret))
	}

	ret = C.avfilter_graph_config(graph, nil)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_config: %w", newErr(ret))
	}

	return &FilterGraph{
		graph:     graph,
		bufSrcs:   nil,
		bufSinks:  bufSinks,
		mediaType: cfg.Outputs[0].MediaType,
	}, nil
}

// SinkFilterGraphConfig configures a sink-only filter graph: N buffer
// sources, zero buffer sinks. The FilterSpec must terminate every input
// pad in a libavfilter sink filter (e.g. "[in0]nullsink" or
// "[in0]ametadata=mode=print:file=/tmp/x.log,anullsink").
type SinkFilterGraphConfig struct {
	Inputs     []FilterPadConfig
	FilterSpec string
	Threads    int // 0 = libavfilter default
}

// NewSinkFilterGraph creates a filter graph with N buffer sources and
// zero buffer sinks. Inbound frames pushed via PushFrameAt are consumed
// by the sink filters in FilterSpec and discarded (or routed to a side
// effect, e.g. ametadata=mode=print:file=...).
//
// Wave 7 #36b — backs KindFilterSink runtime nodes (nullsink,
// anullsink). The parsed graph has no open output pads, so the inputs
// side of avfilter_graph_parse_ptr is nil.
func NewSinkFilterGraph(cfg SinkFilterGraphConfig) (*FilterGraph, error) {
	if len(cfg.Inputs) == 0 {
		return nil, fmt.Errorf("sink filter graph requires at least one input")
	}
	if cfg.FilterSpec == "" {
		return nil, fmt.Errorf("sink filter graph requires a non-empty FilterSpec")
	}

	graph := C.avfilter_graph_alloc()
	if graph == nil {
		return nil, &Err{Code: -12, Message: "avfilter_graph_alloc: out of memory"}
	}
	if cfg.Threads > 0 {
		graph.nb_threads = C.int(cfg.Threads)
	}

	// --- Create buffer sources for each input pad (mirrors the
	// per-input branch in NewComplexFilterGraph above). ---
	bufSrcs := make([]*C.AVFilterContext, len(cfg.Inputs))
	for i, inp := range cfg.Inputs {
		var srcFilter *C.AVFilter
		var argsBuf [512]C.char

		switch inp.MediaType {
		case MediaTypeVideo:
			cName := C.CString("buffer")
			srcFilter = C.avfilter_get_by_name(cName)
			C.free(unsafe.Pointer(cName))
			if srcFilter == nil {
				C.avfilter_graph_free(&graph)
				return nil, fmt.Errorf("buffer filter not found")
			}
			C.make_video_src_args(&argsBuf[0], 512,
				C.int(inp.Width), C.int(inp.Height), C.int(inp.PixFmt),
				C.int(inp.TBNum), C.int(inp.TBDen),
				C.int(inp.SARNum), C.int(inp.SARDen),
				C.int(inp.FRNum), C.int(inp.FRDen))

		case MediaTypeAudio:
			cName := C.CString("abuffer")
			srcFilter = C.avfilter_get_by_name(cName)
			C.free(unsafe.Pointer(cName))
			if srcFilter == nil {
				C.avfilter_graph_free(&graph)
				return nil, fmt.Errorf("abuffer filter not found")
			}
			if err := audioSrcArgs(&argsBuf, inp.SampleFmt, inp.SampleRate, inp.Channels,
				inp.ChannelLayout, inp.TBNum, inp.TBDen); err != nil {
				C.avfilter_graph_free(&graph)
				return nil, fmt.Errorf("pad %q: %w", inp.Label, err)
			}

		default:
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("unsupported input media type for pad %q", inp.Label)
		}

		cLabel := C.CString(inp.Label)
		ret := C.avfilter_graph_create_filter(&bufSrcs[i], srcFilter,
			cLabel, &argsBuf[0], nil, graph)
		C.free(unsafe.Pointer(cLabel))
		if ret < 0 {
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("create buffer source %q: %w", inp.Label, newErr(ret))
		}
		if inp.MediaType == MediaTypeAudio {
			if err := setSrcDownmix(bufSrcs[i], inp.DownmixInfo); err != nil {
				C.avfilter_graph_free(&graph)
				return nil, fmt.Errorf("pad %q: %w", inp.Label, err)
			}
		}
	}

	// --- Build AVFilterInOut linked list for buffersrcs (= currently
	// open outputs to attach to the parsed graph's open input pads). ---
	var outputs *C.AVFilterInOut
	for i := len(cfg.Inputs) - 1; i >= 0; i-- {
		io := C.avfilter_inout_alloc()
		if io == nil {
			C.avfilter_inout_free(&outputs)
			C.avfilter_graph_free(&graph)
			return nil, fmt.Errorf("avfilter_inout_alloc: out of memory")
		}
		cLabel := C.CString(cfg.Inputs[i].Label)
		io.name = C.av_strdup(cLabel)
		C.free(unsafe.Pointer(cLabel))
		io.filter_ctx = bufSrcs[i]
		io.pad_idx = 0
		io.next = outputs
		outputs = io
	}

	cSpec := C.CString(cfg.FilterSpec)
	defer C.free(unsafe.Pointer(cSpec))

	var inputs *C.AVFilterInOut
	ret := C.avfilter_graph_parse_ptr(graph, cSpec, &inputs, &outputs, nil)
	C.avfilter_inout_free(&inputs)
	C.avfilter_inout_free(&outputs)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_parse_ptr(%q): %w", cfg.FilterSpec, newErr(ret))
	}

	ret = C.avfilter_graph_config(graph, nil)
	if ret < 0 {
		C.avfilter_graph_free(&graph)
		return nil, fmt.Errorf("avfilter_graph_config: %w", newErr(ret))
	}

	audioIn, downmix := padDownmix(cfg.Inputs)
	pads := append([]FilterPadConfig(nil), cfg.Inputs...) // the caller keeps its slice
	return &FilterGraph{
		graph:     graph,
		bufSrcs:   bufSrcs,
		bufSinks:  nil,
		mediaType: cfg.Inputs[0].MediaType,
		audioIn:   audioIn,
		downmix:   downmix,
		rebuild: func(downmix []*DownmixInfo) (*FilterGraph, error) {
			c := cfg
			c.Inputs = padsWithDownmix(pads, downmix)
			return NewSinkFilterGraph(c)
		},
	}, nil
}

// ThreadCount returns the maximum number of threads for this filter graph
// (AVFilterGraph.nb_threads). 0 means auto / unset.
func (fg *FilterGraph) ThreadCount() int {
	fg.mu.RLock()
	defer fg.mu.RUnlock()
	if fg.graph == nil {
		return 0
	}
	return int(fg.graph.nb_threads)
}

// the execute callback, or -1 if the graph does not use parallel execution.
func (fg *FilterGraph) ThreadsBusy() int {
	fg.mu.RLock()
	defer fg.mu.RUnlock()
	return int(C.mm_filter_threads_busy(fg.tctx))
}
