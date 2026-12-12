//go:build with_onnx && unix

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// cpuSeconds is the processor time this process has used, on all threads.
func cpuSeconds(t *testing.T) float64 {
	t.Helper()
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		t.Fatal(err)
	}
	return float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6 +
		float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6
}

// intra_op_threads reaches the session: an inference capped at n threads
// uses n cores, where the runtime's own default is one per physical core.
// Several capped sessions side by side then add up to the machine and no
// more.
func TestYOLOIntraOpThreads(t *testing.T) {
	needONNXRuntime(t)
	if runtime.NumCPU() < 4 {
		t.Skipf("%d CPUs: a cap cannot be told from the default", runtime.NumCPU())
	}
	base := e2eRaw([6]float32{0, 8, 1280, 728, 0.5, 0})
	model := writeSlowYOLOModel(t, []int64{1, 3, 736, 1280}, []int64{1, 1, 6}, base, make([]float32, 6))
	img := whiteImage(1920, 1080)

	// run gives the detections and the cores in use during inference.
	run := func(threads int) ([]Detection, float64) {
		t.Helper()
		params := map[string]any{"model": model, "conf": 0.25}
		if threads > 0 {
			params["intra_op_threads"] = float64(threads)
		}
		yolo := &YOLODetector{name: "yolo"}
		if err := yolo.Init(params); err != nil {
			t.Fatalf("intra_op_threads %d: %v", threads, err)
		}
		defer yolo.Close()
		// The picture is put in the input tensor once, so only inference
		// is timed.
		in, err := yolo.input()
		if err != nil {
			t.Fatal(err)
		}
		letterboxTensorInto(in, img, yolo.inputW, yolo.inputH, yolo.pad, yolo.resizeMode())
		dets, err := yolo.run(1920, 1080) // the first run warms up
		if err != nil {
			t.Fatal(err)
		}
		cpu, start := cpuSeconds(t), time.Now()
		for i := 0; i < 4; i++ {
			if _, err := yolo.run(1920, 1080); err != nil {
				t.Fatal(err)
			}
		}
		return dets, (cpuSeconds(t) - cpu) / time.Since(start).Seconds()
	}

	want, uncapped := run(0)
	if len(want) != 1 {
		t.Fatalf("%d detections, want 1", len(want))
	}
	if uncapped < 2.5 {
		t.Skipf("the runtime used %.2f cores uncapped, too few to tell a cap from", uncapped)
	}
	for _, threads := range []int{1, 2} {
		dets, cores := run(threads)
		t.Logf("intra_op_threads %d: %.2f cores (uncapped %.2f)", threads, cores, uncapped)
		if cores > float64(threads)+0.4 {
			t.Errorf("intra_op_threads %d: inference used %.2f cores", threads, cores)
		}
		if !reflect.DeepEqual(dets, want) {
			t.Errorf("intra_op_threads %d: detections %+v, want %+v", threads, dets, want)
		}
	}
}
