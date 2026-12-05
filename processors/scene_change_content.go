// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

// Ported scene detection integration using PySceneDetect's ContentDetector.

import (
	"fmt"
	"math"

	"github.com/MediaMolder/MediaMolder/av"
	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
	"github.com/MediaMolder/MediaMolder/go_scene_detect/detectors"
)

// SceneChangeContent detects scene changes using PySceneDetect's ContentDetector.
// It computes a weighted frame score across HSV colour channels (and optionally
// Canny edges), emitting Metadata when the score exceeds the threshold.
//
// The processor is registered as "scene_change_content".
//
// Params:
//
//	"threshold":     float64 — cut trigger score (default 27.0)
//	"min_scene_len": int/string — frames (15) or a duration ("0.6s"); default 15. A fractional number is seconds.
//	"luma_only":     bool    — use luma-only weights; default false
//	"filter_mode":   string  — "merge" (default) or "suppress"
//	"kernel_size":   int     — dilation kernel size, odd and >= 3; 0 = auto (default)
//	"frame_rate":    float64 — stream frame rate; auto-detected from the input stream when omitted (default 25.0 if unknown)
type SceneChangeContent struct {
	hook      fileWriteHook
	detector  *detectors.ContentDetector
	frameRate float64
}

func (p *SceneChangeContent) Init(params map[string]any) error {
	threshold := 27.0
	var minSceneLen any = 15
	weights := detectors.DefaultContentWeights
	kernelSize := 0
	filterMode := psd.FlashFilterModeMerge
	p.frameRate = 25.0

	var err error
	params, err = p.hook.initFromParams("scene_change_content", params)
	if err != nil {
		return err
	}

	for k, v := range params {
		switch k {
		case "threshold":
			f, ok := numToFloat64(v)
			if !ok {
				return fmt.Errorf("scene_change_content: threshold must be a number, got %T", v)
			}
			threshold = f
		case "min_scene_len":
			l, err := sceneLengthParam(v)
			if err != nil {
				return fmt.Errorf("scene_change_content: min_scene_len: %w", err)
			}
			minSceneLen = l
		case "luma_only":
			b, ok := v.(bool)
			if !ok {
				return fmt.Errorf("scene_change_content: luma_only must be bool, got %T", v)
			}
			if b {
				weights = detectors.LumaOnlyWeights
			}
		case "filter_mode":
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("scene_change_content: filter_mode must be string, got %T", v)
			}
			switch s {
			case "merge":
				filterMode = psd.FlashFilterModeMerge
			case "suppress":
				filterMode = psd.FlashFilterModeSuppress
			default:
				return fmt.Errorf("scene_change_content: filter_mode must be \"merge\" or \"suppress\", got %q", s)
			}
		case "kernel_size":
			n, ok := numToInt(v)
			if !ok {
				return fmt.Errorf("scene_change_content: kernel_size must be an integer, got %T", v)
			}
			kernelSize = n
		case "frame_rate":
			f, ok := numToFloat64(v)
			if !ok {
				return fmt.Errorf("scene_change_content: frame_rate must be a number, got %T", v)
			}
			p.frameRate = f
		default:
			return fmt.Errorf("scene_change_content: unknown param %q", k)
		}
	}

	d, err := detectors.NewContentDetector(threshold, minSceneLen, weights, kernelSize, filterMode)
	if err != nil {
		return fmt.Errorf("scene_change_content: %w", err)
	}
	p.detector = d
	return nil
}

func (p *SceneChangeContent) Process(frame *av.Frame, ctx ProcessorContext) (*av.Frame, *Metadata, error) {
	bgr, err := frame.ToBGR24()
	if err != nil {
		return frame, nil, fmt.Errorf("scene_change_content: ToBGR24: %w", err)
	}

	fd := &psd.FrameData{
		Width:  frame.Width(),
		Height: frame.Height(),
		BGR:    bgr,
	}
	tc, err := psd.NewFrameTimecode(int64(ctx.FrameIndex), p.frameRate)
	if err != nil {
		return frame, nil, fmt.Errorf("scene_change_content: FrameTimecode: %w", err)
	}

	cuts, err := p.detector.ProcessFrame(tc, fd)
	if err != nil {
		return frame, nil, fmt.Errorf("scene_change_content: ProcessFrame: %w", err)
	}
	if len(cuts) == 0 {
		return frame, nil, nil
	}

	score := math.Round(p.detector.Score()*1000) / 1000
	md := &Metadata{
		Custom: map[string]any{
			"scene_change": true,
			"detector":     "content",
			"frame_index":  cuts[0].FrameNum(),
			"timecode":     cuts[0].Timecode(),
			"pts":          ctx.PTS,
			"score":        score,
			"content_val":  score,
		},
		LogMessage: fmt.Sprintf("%s scene cut (score %.2f)", cuts[0].Timecode(), score),
	}
	p.hook.write(ctx, md)
	return frame, md, nil
}

func (p *SceneChangeContent) Close() error {
	return p.hook.close()
}

func init() {
	Register("scene_change_content", func() Processor { return &SceneChangeContent{} })
}

// sceneLengthParam normalises a min_scene_len / min_out_length param for the
// PySceneDetect detectors, which read an integer as frames and a float as
// seconds. JSON has one number type, so a param of 15 arrives as float64(15):
// whole numbers are therefore frames, and only a fractional number is
// seconds. Strings ("15", "0.6s", "00:00:00.600") pass through unchanged.
func sceneLengthParam(v any) (any, error) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, fmt.Errorf("must be finite, got %v", n)
		}
		if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
			return int64(n), nil
		}
		return n, nil
	case int, int64, string:
		return v, nil
	}
	return nil, fmt.Errorf("must be a number or string, got %T", v)
}

// numToFloat64 converts common numeric types to float64.
func numToFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// numToInt converts common numeric types to int.
func numToInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	case int64:
		return int(n), true
	}
	return 0, false
}
