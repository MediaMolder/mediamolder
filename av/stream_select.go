// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "libavformat/avformat.h"
//
// static int mm_sel_is_audio(AVFormatContext *ctx, int i) {
//     return ctx->streams[i]->codecpar->codec_type == AVMEDIA_TYPE_AUDIO;
// }
// static int mm_sel_channels(AVFormatContext *ctx, int i) {
//     return ctx->streams[i]->codecpar->ch_layout.nb_channels;
// }
// static int mm_sel_default(AVFormatContext *ctx, int i) {
//     return (ctx->streams[i]->disposition & AV_DISPOSITION_DEFAULT) != 0;
// }
// static int mm_sel_new_packets(AVFormatContext *ctx, int i) {
//     return (ctx->streams[i]->event_flags & AVSTREAM_EVENT_FLAG_NEW_PACKETS) != 0;
// }
import "C"

// The flags of StreamInfo.Disposition, libavformat's AV_DISPOSITION_*.
// They say what a stream is for; a stream can carry several.
const (
	DispositionDefault         = int(C.AV_DISPOSITION_DEFAULT)
	DispositionDub             = int(C.AV_DISPOSITION_DUB)
	DispositionOriginal        = int(C.AV_DISPOSITION_ORIGINAL)
	DispositionComment         = int(C.AV_DISPOSITION_COMMENT)
	DispositionLyrics          = int(C.AV_DISPOSITION_LYRICS)
	DispositionKaraoke         = int(C.AV_DISPOSITION_KARAOKE)
	DispositionForced          = int(C.AV_DISPOSITION_FORCED)
	DispositionHearingImpaired = int(C.AV_DISPOSITION_HEARING_IMPAIRED)
	DispositionVisualImpaired  = int(C.AV_DISPOSITION_VISUAL_IMPAIRED)
	DispositionCleanEffects    = int(C.AV_DISPOSITION_CLEAN_EFFECTS)
	DispositionAttachedPic     = int(C.AV_DISPOSITION_ATTACHED_PIC)
	DispositionTimedThumbnails = int(C.AV_DISPOSITION_TIMED_THUMBNAILS)
	DispositionNonDiegetic     = int(C.AV_DISPOSITION_NON_DIEGETIC)
	DispositionCaptions        = int(C.AV_DISPOSITION_CAPTIONS)
	DispositionDescriptions    = int(C.AV_DISPOSITION_DESCRIPTIONS)
	DispositionMetadata        = int(C.AV_DISPOSITION_METADATA)
	DispositionDependent       = int(C.AV_DISPOSITION_DEPENDENT)
	DispositionStillImage      = int(C.AV_DISPOSITION_STILL_IMAGE)
)

// AutoAudioStream returns the index of the audio stream the ffmpeg program
// reads from this input when no -map option names one, and false when the
// input has no audio stream it would take.
//
// It is the per-file part of map_auto_audio (fftools/ffmpeg_mux_init.c). A
// stream scores its channel count, plus 5,000,000 with the default
// disposition, plus 100,000,000 when the demuxer has seen packets for it.
// The highest score wins and the first stream wins a tie. So the default
// stream is preferred to one with more channels, and among streams that
// agree on the flags the one with the most channels is taken.
//
// The index counts every stream of the input, as StreamInfo.Index does. Two
// parts of map_auto_audio have no counterpart here: the program skips a
// stream the user discarded, and with several inputs it compares the best
// stream of each.
func (f *InputFormatContext) AutoAudioStream() (int, bool) {
	n := f.NumStreams()
	cands := make([]autoAudioCandidate, 0, n)
	for i := 0; i < n; i++ {
		if C.mm_sel_is_audio(f.p, C.int(i)) == 0 {
			continue
		}
		cands = append(cands, autoAudioCandidate{
			index:      i,
			channels:   int(C.mm_sel_channels(f.p, C.int(i))),
			newPackets: C.mm_sel_new_packets(f.p, C.int(i)) != 0,
			isDefault:  C.mm_sel_default(f.p, C.int(i)) != 0,
		})
	}
	return pickAutoAudio(cands)
}

type autoAudioCandidate struct {
	index      int
	channels   int
	newPackets bool
	isDefault  bool
}

// pickAutoAudio is map_auto_audio's inner loop:
//
//	score = ist->st->codecpar->ch_layout.nb_channels
//	        + 100000000 * !!(ist->st->event_flags & AVSTREAM_EVENT_FLAG_NEW_PACKETS)
//	        + 5000000*!!(ist->st->disposition & AV_DISPOSITION_DEFAULT);
//	if (score > file_best_score) { ... }
//
// The best score starts at 0 and the comparison is strict, so a stream that
// scores 0 is never taken.
func pickAutoAudio(cands []autoAudioCandidate) (int, bool) {
	best, bestScore := -1, 0
	for _, c := range cands {
		score := c.channels
		if c.newPackets {
			score += 100000000
		}
		if c.isDefault {
			score += 5000000
		}
		if score > bestScore {
			best, bestScore = c.index, score
		}
	}
	return best, best >= 0
}
