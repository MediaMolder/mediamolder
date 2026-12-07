// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package job

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/MediaMolder/MediaMolder/av"
	"github.com/MediaMolder/MediaMolder/graph"
)

func configToGraphDef(cfg *Config) *graph.Def {
	def := &graph.Def{}
	for _, inp := range cfg.Inputs {
		def.Inputs = append(def.Inputs, graph.InputDef{ID: inp.ID})
	}
	for _, node := range cfg.Graph.Nodes {
		// metadata_reader / metadata_writer nodes (Wave 2 #11) do
		// not move media frames; they are resolved by the runtime
		// at WriteHeader time via r.cfg.Graph directly. Skip them
		// here so the DAG compiler does not require media edges
		// for them.
		if node.Type == "metadata_reader" || node.Type == "metadata_writer" {
			continue
		}
		params := node.Params
		var internal graph.Internal
		// Wave 7 #38: propagate per-node thread cap (or pipeline-wide
		// default) into the runtime's filter graph allocator via the
		// node's typed Internal field. Per-node `Threads` wins over the
		// pipeline-wide `Config.FilterComplexThreads`. Both are applied
		// only to filter nodes — encoders have their own `threads`
		// AVOption.
		if node.Type == "filter" {
			eff := node.Threads
			if eff == 0 {
				eff = cfg.FilterComplexThreads
			}
			if eff > 0 {
				internal.Filter = &graph.FilterInternal{Threads: eff}
			}
		}
		// Wave 7 #37: auto-fill OutputMediaType from the cross-media-type
		// registry when the user did not declare one, so the runtime can
		// route showwavespic / showspectrum / showvolume / ... through the
		// complex-filter-graph path without the user having to spell it out
		// in the JSON.
		omt := graph.PortType(node.OutputMediaType)
		if omt == "" && node.Type == "filter" {
			if pt, ok := crossMediaTypeFilters[node.Filter]; ok {
				omt = pt
			}
		}
		def.Nodes = append(def.Nodes, graph.NodeDef{
			ID:              node.ID,
			Type:            node.Type,
			Filter:          node.Filter,
			Processor:       node.Processor,
			Params:          params,
			OutputMediaType: omt,
			Device:          node.Device,
			AutoMapHW:       node.AutoMapHW,
			Internal:        internal,
		})
	}
	for _, out := range cfg.Outputs {
		def.Outputs = append(def.Outputs, graph.OutputDef{ID: out.ID})
	}
	// Index outputs by ID for the disable-by-media-type filter below.
	outByID := make(map[string]*Output, len(cfg.Outputs))
	for i := range cfg.Outputs {
		outByID[cfg.Outputs[i].ID] = &cfg.Outputs[i]
	}
	for _, e := range cfg.Graph.Edges {
		// Skip metadata-routing, events-routing, and file-routing edges —
		// they are runtime-only annotations and carry no AV frames.
		if e.Type == "metadata" || e.Type == "events" || e.Type == "file" {
			continue
		}
		// Drop edges feeding a sink whose Output has the corresponding
		// `-vn`/`-an`/`-sn`/`-dn` flag set. Filtering here, before
		// expandImplicitEncoders, prevents the implicit-encoder pass
		// from synthesising an encoder for the disabled type and
		// keeps the stream-copy path from registering a copy stream
		// at the sink. Mirrors fftools/ffmpeg_opt.c L1977/2078/2115/2187
		// (the OPT_OUTPUT half of the dual-purpose disable flags).
		if out := outByID[e.To]; out != nil {
			switch e.Type {
			case "video":
				if out.DisableVideo {
					continue
				}
			case "audio":
				if out.DisableAudio {
					continue
				}
			case "subtitle":
				if out.DisableSubtitle {
					continue
				}
			case "data":
				if out.DisableData {
					continue
				}
			}
		}
		def.Edges = append(def.Edges, graph.EdgeDef{
			From: e.From,
			To:   e.To,
			Type: e.Type,
		})
	}
	expandHWFilterMappings(cfg, def)
	expandImplicitEncoders(cfg, def)
	stampSmartCopyTiming(cfg, def)
	rewriteGoProcessorCopyEdges(def)
	spliceAudioMergeForMultiInputEncoders(def)
	spliceAudioTrimForOutputs(cfg, def)
	spliceAudioAdaptersForEncoders(def)
	spliceAudioSyncForOutputs(cfg, def)
	// Loudnorm two-pass shuttle: walk loudnorm filter nodes and stamp
	// pass / stats-file markers + (pass 1) print_format/stats_file
	// AVOptions. Pass-2 measurement read deferred to createFilter so
	// the file-not-found error flows through normal graph-init paths.
	// Errors here only fire on cross-output validation (e.g.
	// conflicting LoudnormPass values); those would have been caught
	// by Config.Validate already, so we panic on the impossible case
	// to keep the BuildDef signature stable.
	if err := applyLoudnormShuttle(cfg, def); err != nil {
		panic(err)
	}
	return def
}

// audioEncoderFormatSpec returns the aformat filter that conforms audio to
// what an encoder node asks for and what its encoder accepts, or "" when
// there is nothing to conform to. It ports choose_sample_fmts,
// choose_sample_rates and choose_channel_layouts in fftools/ffmpeg_filter.c:
// for the sample format, the sample rate and the channel layout in turn, a
// value the node asks for (sample_fmt, ar, ac / channel_layout) is the only
// one offered; otherwise the encoder's own list of supported values is
// offered, when it has one, and libavfilter picks the closest to the input.
func audioEncoderFormatSpec(codec string, params map[string]any) string {
	var args []string
	if v := paramString(params, "sample_fmt"); v != "" {
		args = append(args, "sample_fmts="+v)
	} else if fmts := av.EncoderSampleFmts(codec); len(fmts) > 0 {
		names := make([]string, 0, len(fmts))
		for _, f := range fmts {
			names = append(names, av.SampleFmtName(f))
		}
		args = append(args, "sample_fmts="+strings.Join(names, "|"))
	}
	if v := paramInt(params, "ar"); v > 0 {
		args = append(args, "sample_rates="+strconv.Itoa(v))
	} else if rates := av.EncoderSampleRates(codec); len(rates) > 0 {
		names := make([]string, 0, len(rates))
		for _, r := range rates {
			names = append(names, strconv.Itoa(r))
		}
		args = append(args, "sample_rates="+strings.Join(names, "|"))
	}
	if v := audioEncoderChannelLayout(codec, params); v != "" {
		args = append(args, "channel_layouts="+v)
	} else if layouts := av.EncoderChannelLayouts(codec); len(layouts) > 0 {
		args = append(args, "channel_layouts="+strings.Join(layouts, "|"))
	}
	if len(args) == 0 {
		return ""
	}
	return "aformat=" + strings.Join(args, ":")
}

// audioEncoderChannelLayout returns the channel layout an encoder node asks
// for, or "" when it asks for none. A layout name (channel_layout, or
// ch_layout as libavcodec spells it) wins over a channel count (ac), as in
// fftools/ffmpeg_mux_init.c (new_stream_audio). A count, or a name that is
// only a count such as "6C", is resolved as set_channel_layout in
// fftools/ffmpeg_filter.c does: the first layout with that many channels in
// the encoder's supported list, else libavutil's default for the count.
func audioEncoderChannelLayout(codec string, params map[string]any) string {
	channels := paramInt(params, "ac")
	layout := paramString(params, "channel_layout")
	if layout == "" {
		layout = paramString(params, "ch_layout")
	}
	if layout != "" {
		n, positions, err := av.ChannelLayoutChannels(layout)
		if err != nil || positions {
			// A name libavutil does not know is left for aformat to refuse.
			return layout
		}
		channels = n
	}
	if channels <= 0 {
		return ""
	}
	for _, l := range av.EncoderChannelLayouts(codec) {
		if n, _, err := av.ChannelLayoutChannels(l); err == nil && n == channels {
			return l
		}
	}
	return av.DefaultChannelLayoutName(channels)
}

// spliceAudioMergeForMultiInputEncoders inserts a synthetic amerge filter
// in front of every encoder node that has more than one inbound audio edge.
// This lets users wire multiple audio source handles directly to an audio
// encoder node and have the merge happen transparently, without placing an
// explicit amerge node on the canvas.
//
// Synthetic nodes use the "__amerge__" prefix to avoid colliding with
// user-supplied node IDs. The pass runs after expandImplicitEncoders and
// before spliceAudioAdaptersForEncoders so the resulting single-input
// encoder edge still gets the aformat/asetnsamples adapter when needed.
// stampSmartCopyTiming stamps the trim window (smartcopy_start_us/end_us) onto
// every smartcopy node that lacks it, reading the window from the ss/t/to
// options of the output the node feeds. expandImplicitEncoders already stamps
// nodes it creates from a codec_video:"smartcopy" shorthand; this covers
// explicit smartcopy nodes (e.g. authored in the GUI) that it skips.
func stampSmartCopyTiming(cfg *Config, def *graph.Def) {
	outByID := make(map[string]*Output, len(cfg.Outputs))
	for i := range cfg.Outputs {
		outByID[cfg.Outputs[i].ID] = &cfg.Outputs[i]
	}
	head := func(ref string) string {
		if i := strings.IndexByte(ref, ':'); i >= 0 {
			return ref[:i]
		}
		return ref
	}
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if n.Type != "smartcopy" {
			continue
		}
		if n.Params != nil {
			if _, ok := n.Params["smartcopy_start_us"]; ok {
				continue // already stamped (shorthand path)
			}
		}
		var out *Output
		for _, e := range def.Edges {
			if head(e.From) == n.ID {
				if o := outByID[head(e.To)]; o != nil {
					out = o
					break
				}
			}
		}
		if out == nil {
			continue
		}
		ot, terr := resolveOutputTiming(out.Options, nil)
		if terr != nil {
			continue
		}
		if n.Params == nil {
			n.Params = map[string]any{}
		}
		start := int64(0)
		if ot.haveStart {
			start = ot.startUS
		}
		n.Params["smartcopy_start_us"] = start
		if ot.recordingUS != noLimitUS {
			n.Params["smartcopy_end_us"] = start + ot.recordingUS
		}
	}
}

func spliceAudioMergeForMultiInputEncoders(def *graph.Def) {
	head := func(ref string) string {
		if i := strings.IndexByte(ref, ':'); i >= 0 {
			return ref[:i]
		}
		return ref
	}

	// Collect all encoder node IDs.
	encoders := make(map[string]bool)
	for _, n := range def.Nodes {
		if n.Type == "encoder" {
			encoders[n.ID] = true
		}
	}

	// Group audio edge indices by target encoder ID.
	encEdges := make(map[string][]int)
	for i := range def.Edges {
		e := &def.Edges[i]
		if e.Type != "audio" {
			continue
		}
		toID := head(e.To)
		if encoders[toID] {
			encEdges[toID] = append(encEdges[toID], i)
		}
	}

	var addedNodes []graph.NodeDef
	var addedEdges []graph.EdgeDef
	for encID, idxs := range encEdges {
		if len(idxs) < 2 {
			continue // single input — no merge needed
		}
		mergeID := "__amerge__" + encID
		mergeNode := graph.NodeDef{
			ID:     mergeID,
			Type:   "filter",
			Filter: fmt.Sprintf("amerge=inputs=%d", len(idxs)),
			Internal: graph.Internal{
				Generated: &graph.GeneratedNode{
					By:     "spliceAudioMergeForMultiInputEncoders",
					From:   encID,
					Reason: fmt.Sprintf("auto-merge %d audio inputs for encoder %s", len(idxs), encID),
				},
			},
		}
		addedNodes = append(addedNodes, mergeNode)
		for slot, idx := range idxs {
			// Assign each inbound edge a distinct input pad name (in0, in1, …)
			// so that the topology validator does not flag multiple edges on the
			// same port.  The scheduler uses Inbound slice order for channel
			// assignment, not the port name, so renaming is safe.
			def.Edges[idx].To = fmt.Sprintf("%s:in%d", mergeID, slot)
		}
		addedEdges = append(addedEdges, graph.EdgeDef{From: mergeID, To: encID, Type: "audio"})
	}
	def.Nodes = append(def.Nodes, addedNodes...)
	def.Edges = append(def.Edges, addedEdges...)
}

// spliceAudioAdaptersForEncoders rewrites every edge that feeds an audio
// encoder, inserting a synthetic libavfilter node that conforms the stream
// to what the encoder node asks for (sample_fmt, ar, ac, channel_layout) and
// to what its encoder accepts. See audioEncoderFormatSpec.
//
// The ffmpeg program ends every audio filter graph the same way
// (configure_output_audio_filter in fftools/ffmpeg_filter.c), which is what
// makes `-ar` and `-ac` convert the audio and lets, say, a 5.1 source reach
// an encoder that only takes stereo. The adapter is inserted after a filter
// the user placed too: such a filter does not promise what the encoder
// needs. The size of the frames the encoder is given is set when the encoder
// is opened (createEncoder), not here.
//
// Synthetic filter nodes use the "__aspl__" prefix to avoid colliding
// with user-supplied node IDs.
func spliceAudioAdaptersForEncoders(def *graph.Def) {
	nodeByID := make(map[string]graph.NodeDef, len(def.Nodes))
	for _, n := range def.Nodes {
		nodeByID[n.ID] = n
	}
	head := func(ref string) string {
		if i := strings.IndexByte(ref, ':'); i >= 0 {
			return ref[:i]
		}
		return ref
	}

	var added []graph.EdgeDef
	for i := range def.Edges {
		e := &def.Edges[i]
		if e.Type != "audio" {
			continue
		}
		dstNode, ok := nodeByID[head(e.To)]
		if !ok || dstNode.Type != "encoder" {
			continue
		}
		codec, _ := dstNode.Params["codec"].(string)
		spec := audioEncoderFormatSpec(codec, dstNode.Params)
		if spec == "" {
			continue
		}
		// Skip only if the immediate upstream is a synthetic adapter
		// already inserted by this pass or by spliceAudioSyncForOutputs
		// (IDs start with "__aspl__" or "__async__").
		if srcNode, ok := nodeByID[head(e.From)]; ok {
			if srcNode.Type == "filter" &&
				(strings.HasPrefix(head(e.From), "__aspl__") ||
					strings.HasPrefix(head(e.From), "__async__")) {
				continue
			}
		}
		filtID := fmt.Sprintf("__aspl__%s_%d", dstNode.ID, i)
		filtNode := graph.NodeDef{
			ID:     filtID,
			Type:   "filter",
			Filter: spec,
			Internal: graph.Internal{
				Generated: &graph.GeneratedNode{
					By:     "spliceAudioAdaptersForEncoders",
					From:   dstNode.ID,
					Reason: "audio format adapter for encoder " + codec,
				},
			},
		}
		def.Nodes = append(def.Nodes, filtNode)
		nodeByID[filtID] = filtNode
		added = append(added, graph.EdgeDef{From: e.From, To: filtID, Type: "audio"})
		e.From = filtID
	}
	def.Edges = append(def.Edges, added...)
}

// spliceAudioTrimForOutputs makes output-side audio trimming SAMPLE-accurate
// when the audio is re-encoded. FFmpeg's `-ss`/`-t`/`-to` on a re-encoded
// audio stream is sample-accurate because an `atrim` filter is inserted into
// the filter graph (fftools/ffmpeg_filter.c::insert_trim); a plain copy stream
// is only packet-accurate. MediaMolder's sink applies the output window at
// packet granularity, so re-encoded audio is off by up to one packet (~21 ms)
// at each edge. This pass inserts `atrim=start=S:end=E,asetpts=PTS-STARTPTS`
// in front of every audio encoder whose output declares a trim window, so the
// exact boundary sample is selected and the stream is rebased to zero (the
// asetpts is left out under copy_ts, which keeps source timestamps). The sink
// then skips its own ss/to on that channel and shifts it only for segment
// re-anchors (see sinkWriter internalTrim) because the atrim already trimmed
// and rebased it, and every encoder packet, including a negative-PTS priming
// packet, reaches the muxer so it can write the codec's edit list exactly as
// FFmpeg does.
//
// Runs before the audio adapter / sync splices so `atrim` sits upstream-most
// (trim → resample → reframe → encode). Synthetic node IDs use "__atrim__".
func spliceAudioTrimForOutputs(cfg *Config, def *graph.Def) {
	// Resolve each output's audio trim window once.
	winByOutput := make(map[string]outputTiming, len(cfg.Outputs))
	for _, out := range cfg.Outputs {
		ot, err := resolveOutputTiming(out.Options, nil)
		if err != nil {
			continue
		}
		if !ot.haveStart && ot.recordingUS == noLimitUS {
			continue // no trim window
		}
		winByOutput[out.ID] = ot
	}
	if len(winByOutput) == 0 {
		return
	}
	nodeByID := make(map[string]graph.NodeDef, len(def.Nodes))
	for _, n := range def.Nodes {
		nodeByID[n.ID] = n
	}
	head := func(ref string) string {
		if i := strings.IndexByte(ref, ':'); i >= 0 {
			return ref[:i]
		}
		return ref
	}
	var added []graph.EdgeDef
	for i := range def.Edges {
		e := &def.Edges[i]
		if e.Type != "audio" {
			continue
		}
		enc, ok := nodeByID[head(e.To)]
		if !ok || enc.Type != "encoder" {
			continue // only re-encoded audio; copy/smartcopy handled elsewhere
		}
		// The encoder feeds an output with a trim window?
		var win outputTiming
		found := false
		for _, se := range def.Edges {
			if se.Type == "audio" && head(se.From) == enc.ID {
				if w, ok := winByOutput[head(se.To)]; ok {
					win, found = w, true
				}
				break
			}
		}
		if !found {
			continue
		}
		// Idempotency: skip if the immediate upstream is already our atrim.
		if src, ok := nodeByID[head(e.From)]; ok && strings.HasPrefix(src.ID, "__atrim__") {
			continue
		}
		spec := "atrim="
		if win.haveStart {
			spec += fmt.Sprintf("start=%.6f", float64(win.startUS)/1e6)
		}
		if win.recordingUS != noLimitUS {
			endUS := win.recordingUS
			if win.haveStart {
				endUS += win.startUS
			}
			if win.haveStart {
				spec += ":"
			}
			spec += fmt.Sprintf("end=%.6f", float64(endUS)/1e6)
		}
		// Rebase to zero here, as FFmpeg's insert_trim + its output
		// start_time offset do, unless copy_ts keeps source timestamps. The
		// sink skips its packet-level drop/stop on this channel and shifts
		// it only for segment re-anchors (see sinkWriter.internalTrim): that
		// drop would discard the encoder's priming packet (AAC starts at
		// -1024 samples) and, when the start is not sample-aligned, the
		// packet holding the window's first samples.
		if !cfg.CopyTS {
			spec += ",asetpts=PTS-STARTPTS"
		}

		filtID := fmt.Sprintf("__atrim__%s_%d", enc.ID, i)
		filtNode := graph.NodeDef{
			ID:     filtID,
			Type:   "filter",
			Filter: spec,
			Internal: graph.Internal{
				Generated: &graph.GeneratedNode{
					By:     "spliceAudioTrimForOutputs",
					From:   enc.ID,
					Reason: "sample-accurate audio output trim",
				},
			},
		}
		def.Nodes = append(def.Nodes, filtNode)
		nodeByID[filtID] = filtNode
		added = append(added, graph.EdgeDef{From: e.From, To: filtID, Type: "audio"})
		e.From = filtID
	}
	def.Edges = append(def.Edges, added...)
}

// spliceAudioSyncForOutputs implements the legacy `-async N` flag (now
// removed from the FFmpeg 8.0 CLI) by injecting an `aresample`
// libavfilter node in front of every audio encoder that feeds an
// output with `Output.AudioSync != 0`. The aresample filter wraps
// libswresample's compensation engine
// (libswresample/swresample.c::swr_next_pts → swr_inject_silence /
// swr_drop_output for hard corrections, swr_set_compensation for soft),
// so the runtime gets the same sample-clock locking ffmpeg.c used to
// configure on the swresample handle directly.
//
// Spec emitted:
//
//	N == 1 → "aresample=async=1:first_pts=0"   (start-only correction;
//	                                            the FFmpeg `-async 1`
//	                                            historical semantics)
//	N >  1 → "aresample=async=N"                (continuous compensation
//	                                            up to N samples/sec)
//
// The pass runs after `spliceAudioAdaptersForEncoders` so the new
// aresample node sits *upstream* of any synthetic aformat /
// asetnsamples chain — the resampler's output is then re-conformed to
// the encoder's required sample format and frame size, matching the
// order ffmpeg uses internally (resampler first, packer second).
//
// Synthetic node IDs use the "__async__" prefix to avoid colliding
// with user-supplied node IDs.
func spliceAudioSyncForOutputs(cfg *Config, def *graph.Def) {
	syncByOutput := make(map[string]int, len(cfg.Outputs))
	for _, out := range cfg.Outputs {
		if out.AudioSync != 0 {
			syncByOutput[out.ID] = out.AudioSync
		}
	}
	if len(syncByOutput) == 0 {
		return
	}
	nodeByID := make(map[string]graph.NodeDef, len(def.Nodes))
	for _, n := range def.Nodes {
		nodeByID[n.ID] = n
	}
	head := func(ref string) string {
		if i := strings.IndexByte(ref, ':'); i >= 0 {
			return ref[:i]
		}
		return ref
	}
	// Map each encoder node → output ID by scanning encoder→sink
	// edges. (After expandImplicitEncoders every audio sink edge has
	// an encoder or copy node as its source.)
	encoderToOutput := make(map[string]string)
	for _, e := range def.Edges {
		if e.Type != "audio" {
			continue
		}
		fromID := head(e.From)
		toID := head(e.To)
		if _, isOutput := syncByOutput[toID]; !isOutput {
			continue
		}
		if src, ok := nodeByID[fromID]; ok && src.Type == "encoder" {
			encoderToOutput[fromID] = toID
		}
	}
	if len(encoderToOutput) == 0 {
		return
	}

	// We want the aresample filter to sit *upstream* of any
	// `__aspl__` aformat+asetnsamples chain (the resampler may add or
	// drop samples for compensation, which would invalidate any
	// downstream `asetnsamples` exact-frame-size guarantee). So treat
	// any single-hop `__aspl__` adapter as transparent: the splice
	// target is the edge feeding *that* node, not the edge feeding
	// the encoder.
	targetToOutput := make(map[string]string, len(encoderToOutput))
	for encID, outID := range encoderToOutput {
		spliceTarget := encID
		for _, e := range def.Edges {
			if e.Type != "audio" || head(e.To) != encID {
				continue
			}
			src, ok := nodeByID[head(e.From)]
			if ok && strings.HasPrefix(src.ID, "__aspl__") {
				spliceTarget = src.ID
			}
			break
		}
		targetToOutput[spliceTarget] = outID
	}

	var added []graph.EdgeDef
	for i := range def.Edges {
		e := &def.Edges[i]
		if e.Type != "audio" {
			continue
		}
		dstID := head(e.To)
		outID, ok := targetToOutput[dstID]
		if !ok {
			continue
		}
		// Skip if the source is already an __async__ filter (idempotent).
		if src, ok := nodeByID[head(e.From)]; ok && strings.HasPrefix(src.ID, "__async__") {
			continue
		}
		n := syncByOutput[outID]
		var spec string
		if n == 1 {
			spec = "aresample=async=1:first_pts=0"
		} else {
			spec = fmt.Sprintf("aresample=async=%d", n)
		}
		filtID := fmt.Sprintf("__async__%s_%d", dstID, i)
		filtNode := graph.NodeDef{
			ID:     filtID,
			Type:   "filter",
			Filter: spec,
			Internal: graph.Internal{
				Generated: &graph.GeneratedNode{
					By:     "spliceAudioSyncForOutputs",
					From:   outID,
					Reason: fmt.Sprintf("audio_sync=%d resampler", n),
				},
			},
		}
		def.Nodes = append(def.Nodes, filtNode)
		nodeByID[filtID] = filtNode
		added = append(added, graph.EdgeDef{From: e.From, To: filtID, Type: "audio"})
		e.From = filtID
	}
	def.Edges = append(def.Edges, added...)
}

// expandImplicitEncoders rewrites edges feeding a sink whose source is
// not already an encoder, splicing in a synthetic encoder node that
// uses the sink's codec_video / codec_audio (defaulting to libx264 /
// aac / mov_text when the field is empty). This lets compact
// JobConfigs run end-to-end without the user having to declare an
// encoder node by hand, including the common case of a filter chain
// (e.g. scale -> fps -> out0:v) sitting between the input and the
// output.
//
// rewriteGoProcessorCopyEdges detects AV edges where a copy node is directly
// downstream of a go_processor (or a chain of them) and rewires the copy node
// to receive raw packets directly from the original source input. This allows
// the topology  in0 → scene → copy → sink  to work correctly: scene receives
// decoded frames for side-channel analysis while copy receives raw demuxer
// packets from in0. Without this rewrite the copy node would receive *av.Frame
// values from the go_processor channel and panic on the type assertion.
//
// The go_processor is left with its inbound AV edge intact but gains no
// outbound AV edge; it becomes a terminal frame processor (frame sink). The
// engine's dead_node warning filter suppresses the spurious dead-branch warning
// for such go_processor nodes.
func rewriteGoProcessorCopyEdges(def *graph.Def) {
	head := func(ref string) string {
		if i := strings.IndexByte(ref, ':'); i >= 0 {
			return ref[:i]
		}
		return ref
	}

	// Index node types from def.Nodes.
	nodeTypeByID := make(map[string]string, len(def.Nodes))
	for _, n := range def.Nodes {
		nodeTypeByID[n.ID] = n.Type
	}
	// Build source-input set from def.Inputs.
	inputIDs := make(map[string]bool, len(def.Inputs))
	for _, inp := range def.Inputs {
		inputIDs[inp.ID] = true
	}

	// avEdgesTo maps nodeID → slice of (from-ref, edge-type) pairs for all
	// AV edges targeting that node. Used to trace upstream chains.
	type inEdge struct{ from, typ string }
	avEdgesTo := make(map[string][]inEdge, len(def.Edges))
	for _, e := range def.Edges {
		avEdgesTo[head(e.To)] = append(avEdgesTo[head(e.To)], inEdge{e.From, e.Type})
	}

	// findSource traces backward through go_processor nodes to find the
	// source input that ultimately feeds a given (nodeID, edgeType) pair.
	// Returns the full From reference (e.g. "in0:v:0") or "" if not found.
	var findSource func(nodeID, edgeType string, depth int) string
	findSource = func(nodeID, edgeType string, depth int) string {
		if depth > 16 {
			return "" // guard against cycles
		}
		var match inEdge
		found := false
		for _, e := range avEdgesTo[nodeID] {
			if e.typ == edgeType {
				if found {
					return "" // fan-in: ambiguous source
				}
				match = e
				found = true
			}
		}
		if !found {
			return ""
		}
		srcID := head(match.from)
		if inputIDs[srcID] {
			return match.from // reached a source input
		}
		if nodeTypeByID[srcID] == "go_processor" {
			return findSource(srcID, edgeType, depth+1)
		}
		return "" // upstream is neither a source nor a go_processor
	}

	for i := range def.Edges {
		e := &def.Edges[i]
		fromID := head(e.From)
		toID := head(e.To)
		if nodeTypeByID[fromID] != "go_processor" || nodeTypeByID[toID] != "copy" {
			continue
		}
		// This is a go_processor → copy edge. Trace back to the source.
		if src := findSource(toID, e.Type, 0); src != "" {
			e.From = src
		}
	}
}

// The GUI mirrors this pass in `materializeImplicitEncoders` so the
// implicit encoder appears as a real editable node in the canvas; this
// runtime fallback is what makes the JSON also work when fed directly
// to `mediamolder run` without going through the GUI.
//
// Synthetic encoder nodes use the "__enc__" prefix to avoid colliding
// with user-supplied node IDs.
func expandImplicitEncoders(cfg *Config, def *graph.Def) {
	outputs := make(map[string]Output, len(cfg.Outputs))
	for _, out := range cfg.Outputs {
		outputs[out.ID] = out
	}
	// Index existing graph nodes so we can tell encoder sources from
	// filter / processor / input sources.
	nodeByID := make(map[string]graph.NodeDef, len(def.Nodes))
	for _, n := range def.Nodes {
		nodeByID[n.ID] = n
	}

	head := func(ref string) string {
		if i := strings.IndexByte(ref, ':'); i >= 0 {
			return ref[:i]
		}
		return ref
	}

	var added []graph.EdgeDef
	// Per-output, per-media-type counter so we can resolve
	// per-stream encoder overrides (Wave 6 #30) by their muxer-add
	// index (which mirrors edge declaration order on the sink).
	typeIdx := make(map[string]int) // key = output-id + ":" + edge-type
	for i := range def.Edges {
		e := &def.Edges[i]
		fromID := head(e.From)
		toID := head(e.To)
		out, ok := outputs[toID]
		if !ok {
			continue
		}
		// Already encoded: source is a graph encoder node, an existing
		// stream-copy node (forwards demuxer packets directly to the muxer),
		// or an explicit smartcopy node (GUI-authored). Inputs and filter
		// nodes fall through to the splice below.
		if n, ok := nodeByID[fromID]; ok && (n.Type == "encoder" || n.Type == "copy" || n.Type == "smartcopy") {
			continue
		}
		var codec string
		var extraParams map[string]any
		switch e.Type {
		case "video":
			codec = out.CodecVideo
			if codec == "" {
				codec = "libx264"
			}
			extraParams = out.EncoderParamsVideo
		case "audio":
			codec = out.CodecAudio
			if codec == "" {
				codec = "aac"
			}
			extraParams = out.EncoderParamsAudio
		case "subtitle":
			codec = out.CodecSubtitle
			if codec == "" {
				codec = "mov_text"
			}
			extraParams = out.EncoderParamsSubtitle
		}
		// Per-stream encoder override (Wave 6 #30). Counts edges of
		// this media type in declaration order, matching how the
		// muxer adds streams in openSink. The override's Codec (if
		// non-empty) replaces the output-level codec, and Options
		// overlay extraParams for this synthetic encoder only.
		var streamOverride *EncoderOverride
		switch e.Type {
		case "video", "audio", "subtitle":
			letter := map[string]string{"video": "v", "audio": "a", "subtitle": "s"}[e.Type]
			key := toID + ":" + e.Type
			idx := typeIdx[key]
			typeIdx[key] = idx + 1
			for si := range out.Streams {
				ss := &out.Streams[si]
				if ss.Type == letter && ss.Index == idx && ss.Encoder != nil {
					streamOverride = ss.Encoder
					if ss.Encoder.Codec != "" {
						codec = ss.Encoder.Codec
					}
					break
				}
			}
		}
		if codec == "" {
			continue
		}
		encID := fmt.Sprintf("__enc__%s_%s_%d", toID, e.Type, i)
		nodeType := "encoder"
		nodeParams := map[string]any{"codec": codec}
		for k, v := range extraParams {
			if k == "codec" {
				continue
			}
			nodeParams[k] = v
		}
		// Overlay per-stream encoder Options on top of extraParams
		// so a per-stream `-b:v:1 2.5M` wins over the output-level
		// `-b:v 5M`. Wave 6 #30.
		if streamOverride != nil {
			for k, v := range streamOverride.Options {
				if k == "codec" {
					continue
				}
				nodeParams[k] = v
			}
		}
		// Build the typed lowering bag (Milestone B). Encoder-only
		// shorthand fields (FPSMode, ForceKeyFrames, SAR, DAR,
		// EncoderTimeBase, FieldOrder, Interlaced, Pass, PassLogFile)
		// flow into Internal.Encoder; createEncoder reads them from
		// there. Audio / subtitle edges keep an empty Internal.Encoder
		// since none of these fields apply to non-video streams.
		var encInt *graph.EncoderInternal
		if e.Type == "video" {
			encInt = &graph.EncoderInternal{
				FPSMode:         out.FPSMode,
				ForceKeyFrames:  out.ForceKeyFrames,
				SAR:             out.SAR,
				DAR:             out.DAR,
				EncoderTimeBase: out.EncoderTimeBase,
				FieldOrder:      out.FieldOrder,
				Interlaced:      out.InterlacedEncode,
				Pass:            out.Pass,
			}
			if out.Pass != 0 && out.PassLogFile != "" {
				encInt.PassLogFile = out.PassLogFile
			}
		}
		if codec == "copy" {
			nodeType = "copy"
			nodeParams = nil
			encInt = nil
		}
		if codec == "smartcopy" && (e.Type == "video" || e.Type == "audio") {
			// Smart-cut node: copies the interior verbatim and re-encodes only
			// the boundary the trim window's edges land in (GOPs for video;
			// per-packet samples for audio). The trim window (from the output's
			// ss/t/to) is stamped in microseconds; encoder-quality params
			// carried in EncoderParams* flow through nodeParams.
			nodeType = "smartcopy"
			encInt = nil
			if nodeParams == nil {
				nodeParams = map[string]any{}
			}
			delete(nodeParams, "codec")
			if ot, terr := resolveOutputTiming(out.Options, nil); terr == nil {
				start := int64(0)
				if ot.haveStart {
					start = ot.startUS
				}
				nodeParams["smartcopy_start_us"] = start
				if ot.recordingUS != noLimitUS {
					nodeParams["smartcopy_end_us"] = start + ot.recordingUS
				}
			}
		}
		encNode := graph.NodeDef{
			ID:     encID,
			Type:   nodeType,
			Params: nodeParams,
			Internal: graph.Internal{
				Encoder: encInt,
				Generated: &graph.GeneratedNode{
					By:     "expandImplicitEncoders",
					From:   toID,
					Reason: "implicit " + nodeType + " for output " + e.Type + " stream",
				},
			},
		}
		def.Nodes = append(def.Nodes, encNode)
		nodeByID[encID] = encNode
		added = append(added, graph.EdgeDef{From: encID, To: e.To, Type: e.Type})
		e.To = encID
	}
	def.Edges = append(def.Edges, added...)

	// Assign sequential PassIndex to each video encoder that
	// requested two-pass mode, in node-declaration order. The index
	// drives the `<prefix>-<idx>.log` naming so multiple two-pass
	// video streams in one run (e.g. ABR ladder) get unique stats
	// files — mirrors FFmpeg's `ost_idx` computation in
	// fftools/ffmpeg_mux_init.c.
	passIdx := 0
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if n.Type != "encoder" || n.Internal.Encoder == nil {
			continue
		}
		if n.Internal.Encoder.Pass == 0 {
			continue
		}
		n.Internal.Encoder.PassIndex = passIdx
		passIdx++
	}
}
