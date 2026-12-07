// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package job

import (
	"context"
	"fmt"
	"testing"
)

// The input is E-AC-3 in 5.1(side), which is what the AC-3 decoders give
// for six channels and is not the default layout for that count, "5.1".
// Every audio filter's source was set up from the channel count alone, so
// it refused the first frame ("Changing audio frame properties on the fly
// is not supported") and the run failed with "Invalid argument".
func TestAudioFilter_SourceInANonDefaultLayout(t *testing.T) {
	const input = `"inputs": [{"id":"in0","url":"../av/testdata/eac3_51_ltrt.eac3","format":"eac3",
		"streams":[{"input_index":0,"type":"audio","track":0}]}]`

	for name, graph := range map[string]string{
		// A sink fed by the source.
		"sink": `"nodes": [
				{"id":"drain","type":"filter_sink","filter":"anullsink"}],
			"edges": [
				{"from":"in0:a:0","to":"drain","type":"audio"}]`,

		// A filter fed by the source, and a sink fed by that filter.
		"filter": `"nodes": [
				{"id":"vol","type":"filter","filter":"volume","params":{"volume":"0.5"}},
				{"id":"drain","type":"filter_sink","filter":"anullsink"}],
			"edges": [
				{"from":"in0:a:0","to":"vol:default","type":"audio"},
				{"from":"vol:default","to":"drain","type":"audio"}]`,

		// A filter that changes the layout: the next one is set up for the
		// layout that filter gives, not the source's.
		"layout changed upstream": `"nodes": [
				{"id":"fmt","type":"filter","filter":"aformat","params":{"channel_layouts":"stereo"}},
				{"id":"vol","type":"filter","filter":"volume","params":{"volume":"0.5"}},
				{"id":"drain","type":"filter_sink","filter":"anullsink"}],
			"edges": [
				{"from":"in0:a:0","to":"fmt:default","type":"audio"},
				{"from":"fmt:default","to":"vol:default","type":"audio"},
				{"from":"vol:default","to":"drain","type":"audio"}]`,

		// A filter that keeps the same channel count in another layout.
		"same count, other layout upstream": `"nodes": [
				{"id":"fmt","type":"filter","filter":"aformat","params":{"channel_layouts":"5.1"}},
				{"id":"vol","type":"filter","filter":"volume","params":{"volume":"0.5"}},
				{"id":"drain","type":"filter_sink","filter":"anullsink"}],
			"edges": [
				{"from":"in0:a:0","to":"fmt:default","type":"audio"},
				{"from":"fmt:default","to":"vol:default","type":"audio"},
				{"from":"vol:default","to":"drain","type":"audio"}]`,

		// A graph with two outputs, and one with two inputs.
		"split and mix": `"nodes": [
				{"id":"split","type":"filter","filter":"asplit"},
				{"id":"mix","type":"filter","filter":"amix","params":{"inputs":"2"}},
				{"id":"drain","type":"filter_sink","filter":"anullsink"}],
			"edges": [
				{"from":"in0:a:0","to":"split:default","type":"audio"},
				{"from":"split:0","to":"mix:0","type":"audio"},
				{"from":"split:1","to":"mix:1","type":"audio"},
				{"from":"mix:default","to":"drain","type":"audio"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"schema_version":"1.1", %s, "graph": {%s}, "outputs": []}`, input, graph)
			cfg, err := ParseConfig([]byte(raw))
			if err != nil {
				t.Fatalf("ParseConfig: %v", err)
			}
			eng, err := NewPipeline(cfg)
			if err != nil {
				t.Fatalf("NewPipeline: %v", err)
			}
			if err := eng.Run(context.Background()); err != nil {
				t.Fatalf("Run: %v", err)
			}
		})
	}
}
