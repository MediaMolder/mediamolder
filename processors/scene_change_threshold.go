// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

// Ported scene detection integration using PySceneDetect's ThresholdDetector.

import (
	"fmt"
	"math"

	"github.com/MediaMolder/MediaMolder/av"
	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
	"github.com/MediaMolder/MediaMolder/go_scene_detect/detectors"
)

// SceneChangeThreshold detects scene changes using PySceneDetect's ThresholdDetector.
// It tracks fade-in / fade-out transitions based on average frame brightness and
// emits Metadata when a fade-in follows a fade-out with sufficient elapsed frames.
//
// The processor is registered as "scene_change_threshold".
//
// Params:
//
//	"threshold":       float64 — brightness threshold in [0,255] (default 12.0)
//	"min_scene_len":   int/string — frames (15) or a duration ("0.6s"); default 15. A fractional number is seconds.
//	"method":          string  — "floor" (default, fade-to-black) or "ceiling" (fade-to-white)
//	"fade_bias":       float64 — [-1.0,1.0]; -1=cut at fade-out, 0=midpoint, +1=cut at fade-in (default 0.0)
//	"min_out_length":  int/string — minimum time faded out before a cut is added, in the same
//	                             forms as min_scene_len; shorter fades are ignored (default 0)
//	"add_final_scene": bool    — emit a cut if video ends on a fade-out (default false)
//	                             Note: this cut cannot be surfaced through the Processor interface.
//	"frame_rate":      float64 — stream frame rate; auto-detected from the input stream when omitted (default 25.0 if unknown)
type SceneChangeThreshold struct {
	hook      fileWriteHook
	detector  *detectors.ThresholdDetector
	frameRate float64
}

func (p *SceneChangeThreshold) Init(params map[string]any) error {
	threshold := 12.0
	var minSceneLen any = 15
	method := detectors.ThresholdMethodFloor
	fadeBias := 0.0
	addFinalScene := false
	var minOutLength any = 0
	p.frameRate = 25.0

	var err error
	params, err = p.hook.initFromParams("scene_change_threshold", params)
	if err != nil {
		return err
	}

	for k, v := range params {
		switch k {
		case "threshold":
			f, ok := numToFloat64(v)
			if !ok {
				return fmt.Errorf("scene_change_threshold: threshold must be a number, got %T", v)
			}
			threshold = f
		case "min_scene_len":
			l, err := sceneLengthParam(v)
			if err != nil {
				return fmt.Errorf("scene_change_threshold: min_scene_len: %w", err)
			}
			minSceneLen = l
		case "method":
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("scene_change_threshold: method must be string, got %T", v)
			}
			switch s {
			case "floor":
				method = detectors.ThresholdMethodFloor
			case "ceiling":
				method = detectors.ThresholdMethodCeiling
			default:
				return fmt.Errorf("scene_change_threshold: method must be \"floor\" or \"ceiling\", got %q", s)
			}
		case "fade_bias":
			f, ok := numToFloat64(v)
			if !ok {
				return fmt.Errorf("scene_change_threshold: fade_bias must be a number, got %T", v)
			}
			fadeBias = f
		case "min_out_length":
			l, err := sceneLengthParam(v)
			if err != nil {
				return fmt.Errorf("scene_change_threshold: min_out_length: %w", err)
			}
			minOutLength = l
		case "add_final_scene":
			b, ok := v.(bool)
			if !ok {
				return fmt.Errorf("scene_change_threshold: add_final_scene must be bool, got %T", v)
			}
			addFinalScene = b
		case "frame_rate":
			f, ok := numToFloat64(v)
			if !ok {
				return fmt.Errorf("scene_change_threshold: frame_rate must be a number, got %T", v)
			}
			p.frameRate = f
		default:
			return fmt.Errorf("scene_change_threshold: unknown param %q", k)
		}
	}

	d, err := detectors.NewThresholdDetector(threshold, minSceneLen, fadeBias, addFinalScene, method, minOutLength)
	if err != nil {
		return fmt.Errorf("scene_change_threshold: %w", err)
	}
	p.detector = d
	return nil
}

func (p *SceneChangeThreshold) Process(frame *av.Frame, ctx ProcessorContext) (*av.Frame, *Metadata, error) {
	bgr, err := frame.ToBGR24()
	if err != nil {
		return frame, nil, fmt.Errorf("scene_change_threshold: ToBGR24: %w", err)
	}

	fd := &psd.FrameData{
		Width:  frame.Width(),
		Height: frame.Height(),
		BGR:    bgr,
	}
	tc, err := psd.NewFrameTimecode(int64(ctx.FrameIndex), p.frameRate)
	if err != nil {
		return frame, nil, fmt.Errorf("scene_change_threshold: FrameTimecode: %w", err)
	}

	cuts, err := p.detector.ProcessFrame(tc, fd)
	if err != nil {
		return frame, nil, fmt.Errorf("scene_change_threshold: ProcessFrame: %w", err)
	}
	if len(cuts) == 0 {
		return frame, nil, nil
	}

	// average_rgb score is the content_val for this detector.
	score := math.Round(p.detector.LastAvgRGB()*1000) / 1000
	md := &Metadata{
		Custom: map[string]any{
			"scene_change": true,
			"detector":     "threshold",
			"frame_index":  cuts[0].FrameNum(),
			"timecode":     cuts[0].Timecode(),
			"pts":          ctx.PTS,
			"score":        score,
			"average_rgb":  score,
		},
		LogMessage: fmt.Sprintf("%s scene cut (score %.2f)", cuts[0].Timecode(), score),
	}
	p.hook.write(ctx, md)
	return frame, md, nil
}

func (p *SceneChangeThreshold) Close() error {
	return p.hook.close()
}

func init() {
	Register("scene_change_threshold", func() Processor { return &SceneChangeThreshold{} })
}
