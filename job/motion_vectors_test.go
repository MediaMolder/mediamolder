// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package job

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/MediaMolder/MediaMolder/av"
	"github.com/MediaMolder/MediaMolder/processors"
)

// motionProc is a go_processor that ends a graph and notes what
// MotionVectors returned for each frame.
type motionProc struct{ key string }

type motionResult struct {
	records int
	err     error
}

var (
	motionMu      sync.Mutex
	motionResults = map[string][]motionResult{}
)

func (p *motionProc) Init(params map[string]any) error {
	p.key, _ = params["key"].(string)
	return nil
}

func (p *motionProc) Process(f *av.Frame, _ processors.ProcessorContext) (*av.Frame, *processors.Metadata, error) {
	mv, err := f.MotionVectors()
	motionMu.Lock()
	defer motionMu.Unlock()
	motionResults[p.key] = append(motionResults[p.key], motionResult{len(mv.Vectors), err})
	return nil, nil, nil
}

func (p *motionProc) Close() error { return nil }

const motionProcName = "test_motion_proc"

func init() {
	processors.Register(motionProcName, func() processors.Processor { return &motionProc{} })
}

func runMotionGraph(t *testing.T, inputField string) []motionResult {
	t.Helper()
	key := t.Name()
	_, err := runJobWarnings(t, fmt.Sprintf(`{
      "schema_version": "1.1",
      "inputs": [{"id": "in0", "url": %q, %s "streams": [{"input_index": 0, "type": "video", "track": 0}]}],
      "graph": {
        "nodes": [
          {"id": "mv", "type": "go_processor", "processor": %q, "params": {"key": %q}}
        ],
        "edges": [
          {"from": "in0:v:0", "to": "mv:default", "type": "video"}
        ]
      },
      "outputs": []
    }`, filepath.ToSlash(tinyVideo), inputField, motionProcName, key))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	motionMu.Lock()
	defer motionMu.Unlock()
	got := motionResults[key]
	delete(motionResults, key)
	return got
}

// An input's motion_vectors switch reaches the decoder. On a libavcodec
// with the motion-reference patch the predicted frames carry records; on a
// stock one they carry AVMotionVector bytes, which MotionVectors refuses.
// Either way the frames of the same input with the switch off carry nothing.
func TestInputMotionVectorsReachesTheDecoder(t *testing.T) {
	on := runMotionGraph(t, `"motion_vectors": true,`)
	if len(on) == 0 {
		t.Fatal("the processor received no frame")
	}
	exported := 0
	for i, r := range on {
		switch {
		case r.err == nil && r.records > 0, errors.Is(r.err, av.ErrMotionRefUnavailable):
			exported++
		case r.err != nil:
			t.Fatalf("frame %d: %v", i, r.err)
		}
	}
	if exported == 0 {
		t.Errorf("motion_vectors: true, and none of %d frames carries motion-vector side data", len(on))
	}

	for i, r := range runMotionGraph(t, "") {
		if r.err != nil || r.records != 0 {
			t.Errorf("switch off, frame %d: %d records, err %v; want none", i, r.records, r.err)
		}
	}
}
