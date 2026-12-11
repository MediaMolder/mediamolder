// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MediaMolder/MediaMolder/av"
)

// mockVidiServer returns an httptest.Server that responds to POST /infer with
// the supplied response JSON. If body is empty the server returns 500.
func mockVidiServer(t *testing.T, statusCode int, body any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/infer" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		if body != nil {
			if err := json.NewEncoder(w).Encode(body); err != nil {
				t.Errorf("mock server encode: %v", err)
			}
		}
	}))
}

// newVidiAnalyzer is a helper that initialises a VidiAnalyzer with the given
// service URL and buffer_frames, using sensible defaults for everything else.
func newVidiAnalyzer(t *testing.T, serviceURL string, bufferFrames int) *VidiAnalyzer {
	t.Helper()
	p := &VidiAnalyzer{}
	params := map[string]any{
		"service_url":   serviceURL,
		"buffer_frames": float64(bufferFrames),
	}
	if err := p.Init(params); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return p
}

// --- Init ---

func TestVidiAnalyzer_Init_MissingServiceURL(t *testing.T) {
	p := &VidiAnalyzer{}
	err := p.Init(map[string]any{})
	if err == nil {
		t.Fatal("expected error for missing service_url, got nil")
	}
}

func TestVidiAnalyzer_Init_InvalidServiceURL(t *testing.T) {
	p := &VidiAnalyzer{}
	err := p.Init(map[string]any{"service_url": "not a url"})
	if err == nil {
		t.Fatal("expected error for invalid service_url, got nil")
	}
}

func TestVidiAnalyzer_Init_ValidParams(t *testing.T) {
	p := &VidiAnalyzer{}
	err := p.Init(map[string]any{
		"service_url":   "http://localhost:8000",
		"query":         "find objects",
		"task":          "grounding",
		"buffer_frames": float64(4),
		"process_every": float64(2),
		"jpeg_quality":  float64(80),
		"timeout_s":     float64(60),
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if p.bufferFrames != 4 {
		t.Errorf("bufferFrames = %d, want 4", p.bufferFrames)
	}
	if p.processEvery != 2 {
		t.Errorf("processEvery = %d, want 2", p.processEvery)
	}
	if p.jpegQuality != 80 {
		t.Errorf("jpegQuality = %d, want 80", p.jpegQuality)
	}
	if p.task != "grounding" {
		t.Errorf("task = %q, want grounding", p.task)
	}
}

// A Go caller may give process_every as an int, where JSON gives a float64.
func TestVidiAnalyzer_Init_ProcessEvery(t *testing.T) {
	for _, c := range []struct {
		v    any
		want uint64
	}{
		{nil, 1}, {0.0, 1}, {0, 1}, {1.0, 1}, {3.0, 3}, {3, 3}, {int64(3), 3}, {uint8(3), 3},
	} {
		p := &VidiAnalyzer{}
		params := map[string]any{"service_url": "http://localhost:8000"}
		if c.v != nil {
			params["process_every"] = c.v
		}
		if err := p.Init(params); err != nil {
			t.Fatalf("process_every %T %v: %v", c.v, c.v, err)
		}
		if p.processEvery != c.want {
			t.Errorf("process_every %T %v: every %d, want %d", c.v, c.v, p.processEvery, c.want)
		}
	}
	for _, v := range []any{-3.0, -3, 2.5, 0.5, 1e12, "3", true} {
		p := &VidiAnalyzer{}
		err := p.Init(map[string]any{"service_url": "http://localhost:8000", "process_every": v})
		if err == nil || !strings.HasPrefix(err.Error(), "vidi_analyzer: process_every ") {
			t.Errorf("process_every %T %v: error = %v, want one naming process_every", v, v, err)
		}
	}
}

// The other whole-number params take a Go int as well, and refuse what
// is not a whole number in range.
func TestVidiAnalyzer_Init_IntParams(t *testing.T) {
	get := map[string]func(*VidiAnalyzer) int64{
		"buffer_frames": func(p *VidiAnalyzer) int64 { return int64(p.bufferFrames) },
		"jpeg_quality":  func(p *VidiAnalyzer) int64 { return int64(p.jpegQuality) },
		"time_base_num": func(p *VidiAnalyzer) int64 { return p.timeBaseNum },
		"time_base_den": func(p *VidiAnalyzer) int64 { return p.timeBaseDen },
	}
	def := map[string]int64{"buffer_frames": 8, "jpeg_quality": 75, "time_base_num": 1, "time_base_den": 1_000_000}
	for key, field := range get {
		for _, c := range []struct {
			v    any
			want int64
		}{
			{nil, def[key]}, {0.0, def[key]}, {0, def[key]},
			{1.0, 1}, {1, 1}, {90.0, 90}, {90, 90}, {int64(90), 90}, {uint8(90), 90}, {100, 100},
		} {
			p := &VidiAnalyzer{}
			params := map[string]any{"service_url": "http://localhost:8000"}
			if c.v != nil {
				params[key] = c.v
			}
			if err := p.Init(params); err != nil {
				t.Fatalf("%s %T %v: %v", key, c.v, c.v, err)
			}
			if got := field(p); got != c.want {
				t.Errorf("%s %T %v: got %d, want %d", key, c.v, c.v, got, c.want)
			}
		}
		for _, v := range []any{-4.0, -4, 2.5, 1e12, "4", true} {
			p := &VidiAnalyzer{}
			err := p.Init(map[string]any{"service_url": "http://localhost:8000", key: v})
			if err == nil || !strings.HasPrefix(err.Error(), "vidi_analyzer: "+key+" ") {
				t.Errorf("%s %T %v: error = %v, want one naming %s", key, v, v, err, key)
			}
		}
	}
	// A time base as large as FFmpeg's int allows.
	p := &VidiAnalyzer{}
	if err := p.Init(map[string]any{"service_url": "http://localhost:8000", "time_base_den": 1_000_000_000}); err != nil || p.timeBaseDen != 1_000_000_000 {
		t.Errorf("time_base_den 1e9: got %d, err %v", p.timeBaseDen, err)
	}
	for _, v := range []any{101.0, 101, 1000} {
		p := &VidiAnalyzer{}
		err := p.Init(map[string]any{"service_url": "http://localhost:8000", "jpeg_quality": v})
		if err == nil || !strings.HasPrefix(err.Error(), "vidi_analyzer: jpeg_quality ") {
			t.Errorf("jpeg_quality %T %v: error = %v, want one naming jpeg_quality", v, v, err)
		}
	}
}

// timeout_s is a number of seconds that need not be whole, and a Go
// caller may give it as an int.
func TestVidiAnalyzer_Init_Timeout(t *testing.T) {
	for _, c := range []struct {
		v    any
		want time.Duration
	}{
		{nil, 30 * time.Second}, {0.0, 30 * time.Second}, {0, 30 * time.Second},
		{60.0, time.Minute}, {60, time.Minute}, {int64(60), time.Minute}, {uint8(60), time.Minute},
		{0.5, 500 * time.Millisecond}, {float32(2.5), 2500 * time.Millisecond},
	} {
		p := &VidiAnalyzer{}
		params := map[string]any{"service_url": "http://localhost:8000"}
		if c.v != nil {
			params["timeout_s"] = c.v
		}
		if err := p.Init(params); err != nil {
			t.Fatalf("timeout_s %T %v: %v", c.v, c.v, err)
		}
		if p.timeout != c.want || p.client.Timeout != c.want {
			t.Errorf("timeout_s %T %v: timeout %v, client %v, want %v", c.v, c.v, p.timeout, p.client.Timeout, c.want)
		}
	}
	for _, v := range []any{-1.0, -1, math.NaN(), math.Inf(1), 1e12, "60", true} {
		p := &VidiAnalyzer{}
		err := p.Init(map[string]any{"service_url": "http://localhost:8000", "timeout_s": v})
		if err == nil || !strings.HasPrefix(err.Error(), "vidi_analyzer: timeout_s ") {
			t.Errorf("timeout_s %T %v: error = %v, want one naming timeout_s", v, v, err)
		}
	}
}

// --- Process: non-video passthrough ---

func TestVidiAnalyzer_Process_AudioPassthrough(t *testing.T) {
	p := newVidiAnalyzer(t, "http://localhost:8000", 2)
	defer p.Close()

	frame := av.NewTestFrame(t, 64, 48, 0)
	defer frame.Close()

	ctx := ProcessorContext{
		MediaType: av.MediaTypeAudio,
		Context:   context.Background(),
	}
	out, md, err := p.Process(frame, ctx)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if out != frame {
		t.Error("expected frame passthrough for audio")
	}
	if md != nil {
		t.Errorf("expected nil metadata for audio frame, got %+v", md)
	}
}

// --- Process: frame buffering ---

func TestVidiAnalyzer_Process_BufferingNoMetadataUntilFull(t *testing.T) {
	srv := mockVidiServer(t, http.StatusOK, vidiResponse{Caption: "a test caption"})
	defer srv.Close()

	const bufN = 3
	p := newVidiAnalyzer(t, srv.URL, bufN)
	defer p.Close()

	ctx := ProcessorContext{
		MediaType: av.MediaTypeVideo,
		Context:   context.Background(),
	}

	// The first bufN-1 frames should produce no metadata.
	for i := range bufN - 1 {
		frame := av.NewTestFrame(t, 64, 48, 0)
		_, md, err := p.Process(frame, ctx)
		frame.Close()
		if err != nil {
			t.Fatalf("frame %d Process: %v", i, err)
		}
		if md != nil {
			t.Errorf("frame %d: expected nil metadata during accumulation, got %+v", i, md)
		}
	}
	if len(p.buf) != bufN-1 {
		t.Errorf("buf len = %d, want %d", len(p.buf), bufN-1)
	}
}

// --- Process: successful inference ---

func TestVidiAnalyzer_Process_InferenceRoundTrip(t *testing.T) {
	want := vidiResponse{
		Caption: "a bird in flight",
		Boxes: []vidiBox{
			{FrameIndex: 0, Label: "bird", Confidence: 0.92, Box2D: [4]float64{10, 20, 30, 40}},
		},
	}
	srv := mockVidiServer(t, http.StatusOK, want)
	defer srv.Close()

	p := newVidiAnalyzer(t, srv.URL, 1) // buffer_frames=1 fires on every frame
	defer p.Close()

	frame := av.NewTestFrame(t, 64, 48, 0)
	defer frame.Close()

	ctx := ProcessorContext{
		MediaType: av.MediaTypeVideo,
		Context:   context.Background(),
	}
	out, md, err := p.Process(frame, ctx)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if out != frame {
		t.Error("expected frame passthrough")
	}
	if md == nil {
		t.Fatal("expected non-nil metadata")
	}
	if len(md.Detections) != 1 {
		t.Errorf("Detections len = %d, want 1", len(md.Detections))
	} else {
		det := md.Detections[0]
		if det.Label != "bird" {
			t.Errorf("detection label = %q, want bird", det.Label)
		}
		if det.ClassID != -1 {
			t.Errorf("class_id = %d, want -1", det.ClassID)
		}
		if det.Confidence != 0.92 {
			t.Errorf("detection confidence = %v, want 0.92", det.Confidence)
		}
	}
	caption, _ := md.Custom["caption"].(string)
	if caption != "a bird in flight" {
		t.Errorf("caption = %q, want %q", caption, "a bird in flight")
	}
}

// --- Process: service error is non-fatal ---

func TestVidiAnalyzer_Process_ServiceErrorNonFatal(t *testing.T) {
	srv := mockVidiServer(t, http.StatusInternalServerError, nil)
	defer srv.Close()

	p := newVidiAnalyzer(t, srv.URL, 1)
	defer p.Close()

	frame := av.NewTestFrame(t, 64, 48, 0)
	defer frame.Close()

	ctx := ProcessorContext{
		MediaType: av.MediaTypeVideo,
		Context:   context.Background(),
	}
	out, md, err := p.Process(frame, ctx)
	// The pipeline must NOT receive an error — errors are surfaced as metadata.
	if err != nil {
		t.Fatalf("expected nil error for service failure, got: %v", err)
	}
	if out != frame {
		t.Error("expected frame passthrough on service error")
	}
	if md == nil {
		t.Fatal("expected metadata with vidi_error key")
	}
	if _, ok := md.Custom["vidi_error"]; !ok {
		t.Errorf("expected vidi_error in Custom, got %+v", md.Custom)
	}
}

// --- Process: process_every skipping ---

func TestVidiAnalyzer_Process_ProcessEverySkipping(t *testing.T) {
	callCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(vidiResponse{Caption: "ok"})
	}))
	defer srv.Close()

	p := &VidiAnalyzer{}
	if err := p.Init(map[string]any{
		"service_url":   srv.URL,
		"buffer_frames": float64(1),
		"process_every": float64(3), // only process every 3rd frame
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer p.Close()

	ctx := ProcessorContext{
		MediaType: av.MediaTypeVideo,
		Context:   context.Background(),
	}

	// Send 6 frames: only frames 3 and 6 (frameCount % 3 == 0) should trigger.
	for range 6 {
		frame := av.NewTestFrame(t, 32, 32, 0)
		_, _, _ = p.Process(frame, ctx)
		frame.Close()
	}

	if callCount != 2 {
		t.Errorf("inference calls = %d, want 2 (every 3rd of 6 frames)", callCount)
	}
}

// --- Registration ---

func TestVidiAnalyzer_Registered(t *testing.T) {
	proc, err := Get("vidi_analyzer")
	if err != nil {
		t.Fatalf("vidi_analyzer not found in processor registry: %v", err)
	}
	if _, ok := proc.(*VidiAnalyzer); !ok {
		t.Fatalf("Get returned %T, want *VidiAnalyzer", proc)
	}
}
