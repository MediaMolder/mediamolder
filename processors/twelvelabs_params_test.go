// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"strings"
	"testing"
	"time"
)

// A Go caller may give a number param as any number type, where JSON gives
// a float64. Each TwelveLabs processor must read it the same either way,
// and refuse what is not a number in range.
func TestTwelveLabs_Init_NumberParams(t *testing.T) {
	base := func() map[string]any {
		return map[string]any{"api_key": "k", "index_id": "idx", "query": "q"}
	}
	type reader func(p Processor) any
	cases := []struct {
		node string
		key  string
		read reader
		def  any
		good map[any]any // param value → field value
		bad  []any
	}{
		{"twelvelabs_analyzer", "temperature", func(p Processor) any { return p.(*TwelveLabsAnalyzer).temperature }, float32(0.2),
			map[any]any{0.5: float32(0.5), 0: float32(0), 0.0: float32(0), 1: float32(1), int64(1): float32(1)},
			[]any{-0.5, -1, "0.5", true}},
		{"twelvelabs_analyzer", "request_timeout_s", func(p Processor) any { return p.(*TwelveLabsAnalyzer).timeout }, time.Duration(0),
			map[any]any{1.5: 1500 * time.Millisecond, 60: time.Minute, int64(60): time.Minute, 0: time.Duration(0)},
			[]any{-1.0, -1, 1e12, "60", true}},
		{"twelvelabs_analyzer", "poll_interval_s", func(p Processor) any { return p.(*TwelveLabsAnalyzer).pollOpts.InitialInterval }, 2 * time.Second,
			map[any]any{0.5: 500 * time.Millisecond, 5: 5 * time.Second, 0: 2 * time.Second},
			[]any{-1.0, -1, 1e12, "5", true}},
		{"twelvelabs_analyzer", "poll_max_interval_s", func(p Processor) any { return p.(*TwelveLabsAnalyzer).pollOpts.MaxInterval }, 30 * time.Second,
			map[any]any{7.5: 7500 * time.Millisecond, 60: time.Minute, 0: 30 * time.Second},
			[]any{-1.0, -1, 1e12, "60", true}},
		{"twelvelabs_analyzer", "max_concurrent", func(p Processor) any { return p.(*TwelveLabsAnalyzer).maxConc }, 2,
			map[any]any{4.0: 4, 4: 4, int64(4): 4, uint8(64): 64, 0: 2},
			[]any{-1.0, -1, 1.5, 65.0, 65, "4", true}},
		{"twelvelabs_embedder", "window_s", func(p Processor) any { return p.(*TwelveLabsEmbedder).windowS }, 6.0,
			map[any]any{2.5: 2.5, 10: 10.0, int64(10): 10.0, 0: 6.0},
			[]any{-1.0, -1, "10", true}},
		{"twelvelabs_embedder", "request_timeout_s", func(p Processor) any { return p.(*TwelveLabsEmbedder).timeout }, time.Duration(0),
			map[any]any{1.5: 1500 * time.Millisecond, 60: time.Minute},
			[]any{-1.0, -1, 1e12, "60", true}},
		{"twelvelabs_embedder", "poll_interval_s", func(p Processor) any { return p.(*TwelveLabsEmbedder).pollOpts.InitialInterval }, 2 * time.Second,
			map[any]any{5: 5 * time.Second}, []any{-1, "5"}},
		{"twelvelabs_embedder", "max_concurrent", func(p Processor) any { return p.(*TwelveLabsEmbedder).maxConc }, 2,
			map[any]any{4: 4, 4.0: 4}, []any{-1, 65, "4"}},
		{"twelvelabs_searcher", "page_limit", func(p Processor) any { return p.(*TwelveLabsSearcher).pageLimit }, 0,
			map[any]any{10.0: 10, 10: 10, int64(10): 10, 0: 0},
			[]any{-1.0, -1, 2.5, "10", true}},
		{"twelvelabs_searcher", "min_score", func(p Processor) any { return p.(*TwelveLabsSearcher).minScore }, 0.0,
			map[any]any{0.5: 0.5, 70: 70.0, int64(70): 70.0},
			[]any{-1.0, -1, "70", true}},
		{"twelvelabs_searcher", "interval_s", func(p Processor) any { return p.(*TwelveLabsSearcher).interval }, time.Duration(0),
			map[any]any{0.5: 500 * time.Millisecond, 30: 30 * time.Second, int64(30): 30 * time.Second},
			[]any{-1.0, -1, 1e12, 1e-10, "30", true}},
		{"twelvelabs_searcher", "request_timeout_s", func(p Processor) any { return p.(*TwelveLabsSearcher).timeout }, time.Duration(0),
			map[any]any{1.5: 1500 * time.Millisecond, 60: time.Minute},
			[]any{-1.0, -1, 1e12, "60", true}},
		{"twelvelabs_indexer", "poll_interval_s", func(p Processor) any { return p.(*TwelveLabsIndexer).pollInterval }, 2 * time.Second,
			map[any]any{0.5: 500 * time.Millisecond, 5: 5 * time.Second, 0: 2 * time.Second},
			[]any{-1.0, -1, 1e12, "5", true}},
		{"twelvelabs_indexer", "poll_max_interval_s", func(p Processor) any { return p.(*TwelveLabsIndexer).pollMaxInterval }, 30 * time.Second,
			map[any]any{7.5: 7500 * time.Millisecond, 60: time.Minute, 0: 30 * time.Second},
			[]any{-1.0, -1, 1e12, "60", true}},
		{"twelvelabs_indexer", "max_concurrent", func(p Processor) any { return p.(*TwelveLabsIndexer).maxConcurrent }, 2,
			map[any]any{4.0: 4, 4: 4, int64(4): 4, 0: 2},
			[]any{-1.0, -1, 1.5, 65.0, 65, "4", true}},
	}
	for _, c := range cases {
		init := func(v any, set bool) (Processor, error) {
			p, err := Get(c.node)
			if err != nil {
				t.Fatal(err)
			}
			params := base()
			if set {
				params[c.key] = v
			}
			err = p.Init(params)
			if err == nil {
				t.Cleanup(func() { p.Close() })
			}
			return p, err
		}
		if p, err := init(nil, false); err != nil || c.read(p) != c.def {
			t.Errorf("%s %s unset: got %v, err %v, want %v", c.node, c.key, c.read(p), err, c.def)
		}
		for v, want := range c.good {
			p, err := init(v, true)
			if err != nil {
				t.Errorf("%s %s %T %v: %v", c.node, c.key, v, v, err)
				continue
			}
			if got := c.read(p); got != want {
				t.Errorf("%s %s %T %v: got %v, want %v", c.node, c.key, v, v, got, want)
			}
		}
		for _, v := range c.bad {
			_, err := init(v, true)
			if err == nil || !strings.HasPrefix(err.Error(), c.node+": "+c.key+" ") {
				t.Errorf("%s %s %T %v: error = %v, want one naming %s", c.node, c.key, v, v, err, c.key)
			}
		}
	}
}
