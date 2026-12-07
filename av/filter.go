// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "libavfilter/avfilter.h"
// #include "libavfilter/buffersrc.h"
// #include "libavfilter/buffersink.h"
// #include "libavutil/channel_layout.h"
// #include "libavutil/opt.h"
// #include "libavutil/rational.h"
// #include "libavcodec/avcodec.h"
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
// static int mm_sink_layout_describe(AVFilterContext *sink, char *buf, int n) {
//     AVChannelLayout l = {0};
//     int ret = av_buffersink_get_ch_layout(sink, &l);
//     if (ret < 0) return ret;
//     ret = l.nb_channels > 0 ? av_channel_layout_describe(&l, buf, n) : AVERROR(EINVAL);
//     av_channel_layout_uninit(&l);
//     return ret;
// }
import "C"

import (
	"fmt"
	"unsafe"
)

// FilterGraph wraps an AVFilterGraph and the buffer source/sink contexts.
// Simple (1-in / 1-out) graphs are created with NewVideoFilterGraph or
// NewAudioFilterGraph. Complex (N-in / M-out) graphs use NewComplexFilterGraph.
type FilterGraph struct {
	graph     *C.AVFilterGraph
	bufSrcs   []*C.AVFilterContext // one per input pad
	bufSinks  []*C.AVFilterContext // one per output pad
	mediaType MediaType
	tctx      *C.mm_filter_tctx_t // nil when execute not available
}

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
	FilterSpec    string // e.g. "aresample=44100"
	Threads       int    // 0 = libavfilter default; otherwise written to graph->nb_threads (Wave 7 #38)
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
	ret := C.av_buffersrc_add_frame_flags(fg.bufSrcs[idx], f.raw(),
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
	cTarget := C.CString(target)
	defer C.free(unsafe.Pointer(cTarget))
	cCmd := C.CString(cmd)
	defer C.free(unsafe.Pointer(cCmd))
	cArg := C.CString(arg)
	defer C.free(unsafe.Pointer(cArg))

	var resBuf [1024]C.char
	ret := C.avfilter_graph_send_command(fg.graph, cTarget, cCmd, cArg,
		&resBuf[0], 1024, 0)
	if ret < 0 {
		return fmt.Errorf("send command %q to filter %q: %w", cmd, target, newErr(ret))
	}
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

	return &FilterGraph{
		graph:     graph,
		bufSrcs:   bufSrcs,
		bufSinks:  bufSinks,
		mediaType: cfg.Inputs[0].MediaType,
		tctx:      C.mm_install_filter_tracker(graph),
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

	return &FilterGraph{
		graph:     graph,
		bufSrcs:   bufSrcs,
		bufSinks:  nil,
		mediaType: cfg.Inputs[0].MediaType,
	}, nil
}

// ThreadCount returns the maximum number of threads for this filter graph
// (AVFilterGraph.nb_threads). 0 means auto / unset.
func (fg *FilterGraph) ThreadCount() int { return int(fg.graph.nb_threads) }

// the execute callback, or -1 if the graph does not use parallel execution.
func (fg *FilterGraph) ThreadsBusy() int { return int(C.mm_filter_threads_busy(fg.tctx)) }
