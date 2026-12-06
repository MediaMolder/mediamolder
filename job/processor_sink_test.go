// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package job

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/MediaMolder/MediaMolder/av"
	"github.com/MediaMolder/MediaMolder/processors"
)

// recordingProc is a go_processor that ends a graph: it notes each frame it
// receives and passes none on.
type recordingProc struct{ key string }

type recordedFrame struct{ width, height, pixFmt int }

var (
	recordedMu     sync.Mutex
	recordedFrames = map[string][]recordedFrame{}
)

func (p *recordingProc) Init(params map[string]any) error {
	p.key, _ = params["key"].(string)
	return nil
}

func (p *recordingProc) Process(f *av.Frame, _ processors.ProcessorContext) (*av.Frame, *processors.Metadata, error) {
	recordedMu.Lock()
	defer recordedMu.Unlock()
	recordedFrames[p.key] = append(recordedFrames[p.key],
		recordedFrame{f.Width(), f.Height(), f.PixFmt()})
	return nil, nil, nil
}

func (p *recordingProc) Close() error { return nil }

const recordingProcName = "test_recording_proc"

func init() {
	processors.Register(recordingProcName, func() processors.Processor { return &recordingProc{} })
}

// takeRecorded returns the frames recorded under key and forgets them.
func takeRecorded(key string) []recordedFrame {
	recordedMu.Lock()
	defer recordedMu.Unlock()
	frames := recordedFrames[key]
	delete(recordedFrames, key)
	return frames
}

// runJobWarnings runs a config and returns Run's error with the graph
// compilation warnings the engine posted.
func runJobWarnings(t *testing.T, cfgJSON string) ([]string, error) {
	t.Helper()
	cfg, err := ParseConfig([]byte(cfgJSON))
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	eng, err := NewPipeline(cfg)
	if err != nil {
		t.Fatalf("NewPipeline: %v", err)
	}
	var warnings []string
	note := func(e Event) {
		if ee, ok := e.(ErrorEvent); ok && strings.Contains(ee.Err.Error(), "graph compilation warning") {
			warnings = append(warnings, ee.Err.Error())
		}
	}
	// The engine closes the event channel when the run ends; stop covers
	// an engine that leaves it open.
	events := eng.Events()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case e, ok := <-events:
				if !ok {
					return
				}
				note(e)
			case <-stop:
				for {
					select {
					case e, ok := <-events:
						if !ok {
							return
						}
						note(e)
					default:
						return
					}
				}
			}
		}
	}()
	err = eng.Run(t.Context())
	close(stop)
	<-done
	return warnings, err
}

const tinyVideo = "../av/testdata/tiny.mp4" // 320×240 yuv420p, 20 frames

func tinyVideoInput() string {
	return fmt.Sprintf(`{"id": "in0", "url": %q, "streams": [{"input_index": 0, "type": "video", "track": 0}]}`,
		filepath.ToSlash(tinyVideo))
}

// A graph may end in a go_processor that is fed by filters, with no output:
// the processor consumes the filtered frames.
func TestRunFiltersIntoProcessorWithoutOutput(t *testing.T) {
	key := t.Name()
	warnings, err := runJobWarnings(t, fmt.Sprintf(`{
      "schema_version": "1.1",
      "inputs": [%s],
      "graph": {
        "nodes": [
          {"id": "scale", "type": "filter", "filter": "scale", "params": {"w": "64", "h": "48"}},
          {"id": "fmt", "type": "filter", "filter": "format", "params": {"pix_fmts": "rgb24"}},
          {"id": "sink", "type": "go_processor", "processor": %q, "params": {"key": %q}}
        ],
        "edges": [
          {"from": "in0:v:0", "to": "scale:default", "type": "video"},
          {"from": "scale:default", "to": "fmt:default", "type": "video"},
          {"from": "fmt:default", "to": "sink:default", "type": "video"}
        ]
      },
      "outputs": []
    }`, tinyVideoInput(), recordingProcName, key))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Nothing here is dead: every node feeds the processor.
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %q", warnings)
	}
	frames := takeRecorded(key)
	if len(frames) != 20 {
		t.Fatalf("the processor received %d frames, want 20", len(frames))
	}
	const rgb24 = 2 // AV_PIX_FMT_RGB24
	for i, f := range frames {
		if f.width != 64 || f.height != 48 || f.pixFmt != rgb24 {
			t.Fatalf("frame %d is %d×%d in pixel format %d, want 64×48 in %d",
				i, f.width, f.height, f.pixFmt, rgb24)
		}
	}
}

// One input may feed a processor directly and another through a filter.
func TestRunFilterAndDirectProcessorsWithoutOutput(t *testing.T) {
	direct, scaled := t.Name()+"/direct", t.Name()+"/scaled"
	warnings, err := runJobWarnings(t, fmt.Sprintf(`{
      "schema_version": "1.1",
      "inputs": [%s],
      "graph": {
        "nodes": [
          {"id": "full", "type": "go_processor", "processor": %q, "params": {"key": %q}},
          {"id": "scale", "type": "filter", "filter": "scale", "params": {"w": "64", "h": "48"}},
          {"id": "small", "type": "go_processor", "processor": %q, "params": {"key": %q}}
        ],
        "edges": [
          {"from": "in0:v:0", "to": "full:default", "type": "video"},
          {"from": "in0:v:0", "to": "scale:default", "type": "video"},
          {"from": "scale:default", "to": "small:default", "type": "video"}
        ]
      },
      "outputs": []
    }`, tinyVideoInput(), recordingProcName, direct, recordingProcName, scaled))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %q", warnings)
	}
	if got := takeRecorded(direct); len(got) != 20 || got[0].width != 320 || got[0].height != 240 {
		t.Errorf("direct processor: %d frames, first %+v; want 20 frames of 320×240", len(got), first(got))
	}
	if got := takeRecorded(scaled); len(got) != 20 || got[0].width != 64 || got[0].height != 48 {
		t.Errorf("scaled processor: %d frames, first %+v; want 20 frames of 64×48", len(got), first(got))
	}
}

func first(frames []recordedFrame) recordedFrame {
	if len(frames) == 0 {
		return recordedFrame{}
	}
	return frames[0]
}

// A graph with no output is still refused when a branch ends in a node that
// consumes nothing: its frames would have nowhere to go.
func TestRunRefusesFilterLeafWithoutOutput(t *testing.T) {
	cases := map[string]string{
		"a filter ends the only branch": `
          "nodes": [{"id": "scale", "type": "filter", "filter": "scale", "params": {"w": "64", "h": "48"}}],
          "edges": [{"from": "in0:v:0", "to": "scale:default", "type": "video"}]`,
		"a filter ends a second branch": fmt.Sprintf(`
          "nodes": [
            {"id": "sink", "type": "go_processor", "processor": %q, "params": {"key": "unused"}},
            {"id": "scale", "type": "filter", "filter": "scale", "params": {"w": "64", "h": "48"}}
          ],
          "edges": [
            {"from": "in0:v:0", "to": "sink:default", "type": "video"},
            {"from": "in0:v:0", "to": "scale:default", "type": "video"}
          ]`, recordingProcName),
		"an encoder wired to an output that does not exist": `
          "nodes": [{"id": "enc", "type": "encoder", "params": {"codec": "mpeg4"}}],
          "edges": [
            {"from": "in0:v:0", "to": "enc:default", "type": "video"},
            {"from": "enc:default", "to": "out0:v", "type": "video"}
          ]`,
		"no nodes": `"nodes": [], "edges": []`,
	}
	for name, graph := range cases {
		t.Run(name, func(t *testing.T) {
			cfgJSON := fmt.Sprintf(`{
              "schema_version": "1.1",
              "inputs": [%s],
              "graph": {%s},
              "outputs": []
            }`, tinyVideoInput(), graph)
			cfg, err := ParseConfig([]byte(cfgJSON))
			if err == nil {
				var eng *Pipeline
				if eng, err = NewPipeline(cfg); err == nil {
					err = eng.Run(t.Context())
				}
			}
			if err == nil {
				t.Fatal("the graph ran; want an error about the missing output")
			}
			if !strings.Contains(err.Error(), "output") {
				t.Errorf("error %q does not mention the missing output", err)
			}
		})
	}
}

func TestConfigEndsInSinks(t *testing.T) {
	node := func(id, typ string) NodeDef { return NodeDef{ID: id, Type: typ} }
	edge := func(from, to string) EdgeDef { return EdgeDef{From: from, To: to, Type: "video"} }
	cases := []struct {
		name  string
		nodes []NodeDef
		edges []EdgeDef
		want  bool
	}{
		{"no nodes", nil, nil, false},
		{"one processor", []NodeDef{node("p", "go_processor")},
			[]EdgeDef{edge("in0:v:0", "p:default")}, true},
		{"filter into processor", []NodeDef{node("f", "filter"), node("p", "go_processor")},
			[]EdgeDef{edge("in0:v:0", "f:default"), edge("f:default", "p:default")}, true},
		{"filter into filter_sink", []NodeDef{node("f", "filter"), node("s", "filter_sink")},
			[]EdgeDef{edge("in0:v:0", "f:default"), edge("f:default", "s:default")}, true},
		{"processor into processor", []NodeDef{node("a", "go_processor"), node("b", "go_processor")},
			[]EdgeDef{edge("in0:v:0", "a:default"), edge("a:default", "b:default")}, true},
		{"filter ends a branch", []NodeDef{node("f", "filter"), node("p", "go_processor")},
			[]EdgeDef{edge("in0:v:0", "f:default"), edge("in0:v:0", "p:default")}, false},
		{"processor into filter", []NodeDef{node("p", "go_processor"), node("f", "filter")},
			[]EdgeDef{edge("in0:v:0", "p:default"), edge("p:default", "f:default")}, false},
		{"encoder into a missing output", []NodeDef{node("e", "encoder")},
			[]EdgeDef{edge("in0:v:0", "e:default"), edge("e:default", "out0:v")}, false},
		{"processor into a missing output", []NodeDef{node("p", "go_processor")},
			[]EdgeDef{edge("in0:v:0", "p:default"), edge("p:default", "out0:v")}, true},
	}
	for _, tc := range cases {
		cfg := &Config{Graph: GraphDef{Nodes: tc.nodes, Edges: tc.edges}}
		if got := configEndsInSinks(cfg); got != tc.want {
			t.Errorf("%s: configEndsInSinks = %v, want %v", tc.name, got, tc.want)
		}
	}
}
