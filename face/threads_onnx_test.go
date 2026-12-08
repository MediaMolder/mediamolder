// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build with_onnx && unix

package face

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// envThreadsChild marks the re-executed test binary of TestIntraOpThreadCap.
const envThreadsChild = "MEDIAMOLDER_FACE_THREADS_CHILD"

func cpuSeconds(t *testing.T) float64 {
	t.Helper()
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		t.Fatal(err)
	}
	return float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6 +
		float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6
}

// The cap reaches the detector session: capped at n threads, a detection uses n cores where
// the runtime's default is about one per physical core. The pipeline is one per process and
// reads the cap when it loads, so each cap is measured in a process of its own.
func TestIntraOpThreadCap(t *testing.T) {
	if os.Getenv(EnvModelsDir) == "" {
		t.Skip("set MEDIAMOLDER_FACE_MODELS to run the face integration test")
	}
	const name = "TestIntraOpThreadCap"
	if os.Getenv(envThreadsChild) != "" {
		if err := Available(); err != nil {
			t.Fatalf("face pipeline: %v", err)
		}
		// Only the detector runs: the picture has no face in it.
		img := image.NewRGBA(image.Rect(0, 0, 640, 640))
		for i := range img.Pix {
			img.Pix[i] = uint8(i * 31)
		}
		if _, err := DetectImage(img); err != nil { // the first run warms up
			t.Fatal(err)
		}
		cpu, start := cpuSeconds(t), time.Now()
		for i := 0; i < 20; i++ {
			if _, err := DetectImage(img); err != nil {
				t.Fatal(err)
			}
		}
		fmt.Printf("face-cores=%.3f\n", (cpuSeconds(t)-cpu)/time.Since(start).Seconds())
		return
	}

	if runtime.NumCPU() < 4 {
		t.Skipf("%d CPUs: a cap cannot be told from the default", runtime.NumCPU())
	}
	coresRE := regexp.MustCompile(`face-cores=([0-9.]+)`)
	// cores runs the detector in a fresh process with the cap set by the
	// variable, or with none for "".
	cores := func(threads string) float64 {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.v", "-test.count=1")
		cmd.Env = append(os.Environ(), envThreadsChild+"=1", EnvFaceEP+"=cpu", EnvIntraOpThreads+"="+threads)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("fresh process with a cap of %q failed: %v\n%s", threads, err, out)
		}
		m := coresRE.FindSubmatch(out)
		if m == nil {
			t.Fatalf("fresh process with a cap of %q reported no measurement:\n%s", threads, out)
		}
		v, err := strconv.ParseFloat(string(m[1]), 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	uncapped := cores("")
	if uncapped < 2.5 {
		t.Skipf("the runtime used %.2f cores uncapped, too few to tell a cap from", uncapped)
	}
	for _, threads := range []int{1, 2} {
		got := cores(strconv.Itoa(threads))
		t.Logf("%s=%d: %.2f cores (uncapped %.2f)", EnvIntraOpThreads, threads, got, uncapped)
		if got > float64(threads)+0.4 {
			t.Errorf("%s=%d: a detection used %.2f cores", EnvIntraOpThreads, threads, got)
		}
	}
}
