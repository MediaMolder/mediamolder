// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

// log_every on frame_counter and frame_info takes any Go number type. A
// value that is negative, fractional or not a number is refused by name;
// 0 or unset logs every frame.
func TestLogEveryParam(t *testing.T) {
	inits := map[string]func(map[string]any) (uint64, error){
		"frame_counter": func(p map[string]any) (uint64, error) {
			c := &FrameCounter{}
			err := c.Init(p)
			return c.logEvery, err
		},
		"frame_info": func(p map[string]any) (uint64, error) {
			c := &FrameInfo{}
			err := c.Init(p)
			return c.logEvery, err
		},
	}
	for name, init := range inits {
		for v, want := range map[any]uint64{
			3.0: 3, 3: 3, int64(3): 3, int32(3): 3, uint8(3): 3, uint64(3): 3, float32(3): 3,
			0: 1, 0.0: 1, 1e10: 10_000_000_000,
		} {
			got, err := init(map[string]any{"log_every": v})
			if err != nil || got != want {
				t.Errorf("%s log_every %T %v: %d, %v, want %d", name, v, v, got, err, want)
			}
		}
		if got, err := init(nil); err != nil || got != 1 {
			t.Errorf("%s with no log_every: %d, %v, want 1", name, got, err)
		}
		for _, v := range []any{-1, -1.0, 2.5, 0.5, math.NaN(), math.Inf(1), 1e19, "five", true, nil, []int{3}} {
			_, err := init(map[string]any{"log_every": v})
			if err == nil || !strings.HasPrefix(err.Error(), name+": log_every ") {
				t.Errorf("%s log_every %T %v: %v, want an error naming the param", name, v, v, err)
			}
		}
	}
}

// scene_change takes threshold and pts_threshold as any Go number type.
func TestSceneChangeNumberTypes(t *testing.T) {
	for v, want := range map[any]float64{
		10.0: 10, 10: 10, int64(10): 10, uint8(10): 10, float32(2.5): 2.5, 0: 0, 100: 100,
	} {
		p := &SceneChange{}
		if err := p.Init(map[string]any{"threshold": v}); err != nil || p.threshold != want {
			t.Errorf("threshold %T %v: %v, %v, want %v", v, v, p.threshold, err, want)
		}
	}
	for _, v := range []any{-1, 101, 100.5, math.NaN(), math.Inf(1), "10", true, nil} {
		p := &SceneChange{}
		err := p.Init(map[string]any{"threshold": v})
		if err == nil || !strings.HasPrefix(err.Error(), "scene_change: threshold ") {
			t.Errorf("threshold %T %v: %v, want an error naming the param", v, v, err)
		}
	}

	for v, want := range map[any]int64{
		90000.0: 90000, 90000: 90000, int64(90000): 90000, uint32(90000): 90000, 0: 0,
		int64(1) << 40: 1 << 40,
	} {
		p := &SceneChange{}
		if err := p.Init(map[string]any{"pts_threshold": v}); err != nil || p.ptsThreshold != want {
			t.Errorf("pts_threshold %T %v: %d, %v, want %d", v, v, p.ptsThreshold, err, want)
		}
	}
	for _, v := range []any{-1, 0.5, 90000.5, math.NaN(), math.Inf(1), 1e19, "90000", true, nil} {
		p := &SceneChange{}
		err := p.Init(map[string]any{"pts_threshold": v})
		if err == nil || !strings.HasPrefix(err.Error(), "scene_change: pts_threshold ") {
			t.Errorf("pts_threshold %T %v: %v, want an error naming the param", v, v, err)
		}
	}
}

// split_manifest_writer takes fps and count as any Go number type.
func TestSplitManifestWriterNumberTypes(t *testing.T) {
	out := filepath.Join(t.TempDir(), "manifest.json")
	base := func(extra map[string]any) map[string]any {
		p := map[string]any{"splitter": "byte_range", "output_file": out, "fps": 25.0, "count": 4.0}
		for k, v := range extra {
			p[k] = v
		}
		return p
	}
	for v, want := range map[any]float64{
		25.0: 25, 25: 25, int64(25): 25, uint8(25): 25, float32(29.5): 29.5, 23.976: 23.976,
	} {
		p := &SplitManifestWriter{}
		if err := p.Init(base(map[string]any{"fps": v})); err != nil || p.fps != want {
			t.Errorf("fps %T %v: %v, %v, want %v", v, v, p.fps, err, want)
		}
	}
	for _, v := range []any{-25, -25.0, 0, math.NaN(), math.Inf(1), "25", true, nil} {
		p := &SplitManifestWriter{}
		err := p.Init(base(map[string]any{"fps": v}))
		if err == nil || !strings.HasPrefix(err.Error(), "split_manifest_writer: fps ") {
			t.Errorf("fps %T %v: %v, want an error naming the param", v, v, err)
		}
	}
	for v, want := range map[any]int{4.0: 4, 4: 4, int64(4): 4, int32(4): 4, uint16(4): 4, 1: 1} {
		p := &SplitManifestWriter{}
		if err := p.Init(base(map[string]any{"count": v})); err != nil || p.count != want {
			t.Errorf("count %T %v: %d, %v, want %d", v, v, p.count, err, want)
		}
	}
	for _, v := range []any{0, -4, 2.7, 0.5, math.NaN(), 1e12, "4", true, nil} {
		p := &SplitManifestWriter{}
		err := p.Init(base(map[string]any{"count": v}))
		if err == nil || !strings.HasPrefix(err.Error(), "split_manifest_writer: count ") {
			t.Errorf("count %T %v: %v, want an error naming the param", v, v, err)
		}
	}

	// With scene_list the fps is optional, and it is ours: scene_change
	// never sees it. Its own number params pass through.
	for _, v := range []any{25, int64(25), 23.976} {
		p := &SplitManifestWriter{}
		err := p.Init(map[string]any{"splitter": "scene_list", "output_file": out, "fps": v, "threshold": 12, "pts_threshold": int64(90000)})
		if err != nil {
			t.Errorf("scene_list fps %T %v: %v", v, v, err)
			continue
		}
		if sc := p.inner.(*SceneChange); sc.threshold != 12 || sc.ptsThreshold != 90000 {
			t.Errorf("scene_list: inner threshold %v, pts_threshold %d", sc.threshold, sc.ptsThreshold)
		}
	}
	for _, v := range []any{-25, math.NaN(), "25"} {
		p := &SplitManifestWriter{}
		err := p.Init(map[string]any{"splitter": "scene_list", "output_file": out, "fps": v})
		if err == nil || !strings.HasPrefix(err.Error(), "split_manifest_writer: fps ") {
			t.Errorf("scene_list fps %T %v: %v, want an error naming the param", v, v, err)
		}
	}
}
