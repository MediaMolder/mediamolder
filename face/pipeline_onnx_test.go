// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build with_onnx

package face

import (
	"errors"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// needFaceModels skips a test that loads the real models when there are none, and pins the
// CPU provider, which is the one whose results the tests compare.
func needFaceModels(t *testing.T) {
	t.Helper()
	if os.Getenv(EnvModelsDir) == "" {
		t.Skip("set MEDIAMOLDER_FACE_MODELS to run the face integration test")
	}
	t.Setenv(EnvFaceEP, "cpu")
}

func loadPipeline(t *testing.T, cfg PipelineConfig) *Pipeline {
	t.Helper()
	p, err := NewPipeline(cfg)
	if err != nil {
		t.Fatalf("NewPipeline(%+v): %v", cfg, err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return p
}

// A config that cannot be used is refused for what is wrong with it, and a thread cap in
// the config is taken before the variable is read.
func TestNewPipelineBadConfig(t *testing.T) {
	defer SetIntraOpThreads(0)
	SetIntraOpThreads(0)
	empty := t.TempDir()
	for _, n := range []int{-1, -1000, 1025, math.MaxInt} {
		p, err := NewPipeline(PipelineConfig{IntraOpThreads: n, ModelsDir: empty})
		if err == nil {
			_ = p.Close()
			t.Fatalf("IntraOpThreads %d: a pipeline loaded", n)
		}
		if !strings.Contains(err.Error(), "PipelineConfig.IntraOpThreads") {
			t.Errorf("IntraOpThreads %d: error %q does not name the field", n, err)
		}
	}

	t.Setenv(EnvIntraOpThreads, "two")
	if p, err := NewPipeline(PipelineConfig{ModelsDir: empty}); err == nil {
		_ = p.Close()
		t.Fatal("a pipeline loaded with the variable set to \"two\"")
	} else if !strings.Contains(err.Error(), EnvIntraOpThreads) {
		t.Errorf("error %q does not name %s", err, EnvIntraOpThreads)
	}
	// With a cap of its own the config never reads the variable: what fails now is the
	// empty models directory, or the runtime where there is none.
	if p, err := NewPipeline(PipelineConfig{IntraOpThreads: 1, ModelsDir: empty}); err == nil {
		_ = p.Close()
		t.Fatal("a pipeline loaded from an empty directory")
	} else if strings.Contains(err.Error(), EnvIntraOpThreads) {
		t.Errorf("a config with its own cap read the variable: %v", err)
	}
}

// A pipeline that holds no sessions (nil, never loaded, or closed) refuses to run with
// ErrPipelineClosed and closes without complaint.
func TestPipelineNotLoaded(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for name, p := range map[string]*Pipeline{"nil": nil, "zero value": {}} {
		for call, fn := range map[string]func() ([]Face, error){
			"AnalyzeImage":     func() ([]Face, error) { return p.AnalyzeImage(img) },
			"DetectImage":      func() ([]Face, error) { return p.DetectImage(img) },
			"AnalyzeImageOpts": func() ([]Face, error) { return p.AnalyzeImageOpts(img, Options{}) },
		} {
			if faces, err := fn(); !errors.Is(err, ErrPipelineClosed) || faces != nil {
				t.Errorf("%s pipeline, %s: %v, %v, want nil, ErrPipelineClosed", name, call, faces, err)
			}
		}
		if got := p.ModelsDir() + p.ActiveExecutionProvider(); got != "" || p.IntraOpThreads() != 0 {
			t.Errorf("%s pipeline: getters = %q, %d, want empty and 0", name, got, p.IntraOpThreads())
		}
		for i := 0; i < 2; i++ {
			if err := p.Close(); err != nil {
				t.Errorf("%s pipeline: Close = %v", name, err)
			}
		}
	}
}

// sameFacesNear reports whether two detect-only results hold the same faces: the same boxes
// and landmarks, and scores that agree to a few parts in a million, which is what a
// different thread cap can change.
func sameFacesNear(a, b []Face) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].BBox != b[i].BBox || a[i].Landmarks != b[i].Landmarks ||
			math.Abs(float64(a[i].Score-b[i].Score)) > 5e-6 {
			return false
		}
	}
	return true
}

// packageLevelRunsLike reports whether the package-level pipeline runs on p's provider
// with p's thread cap. It is loaded once per process, so a test before this one may have
// loaded it on a provider this test did not choose, and then the two do not give the same
// numbers.
func packageLevelRunsLike(p *Pipeline) bool {
	initMu.Lock()
	defer initMu.Unlock()
	return pipe != nil && pipe.provider == p.provider && pipe.threads == p.threads
}

// Detect-only pipelines used from many goroutines at once, some sharing a pipeline, all
// give the same faces to the bit, the faces the package-level functions give, and the
// package-level pipeline is none the worse for it.
func TestPipelinePool(t *testing.T) {
	needFaceModels(t)
	img := facesPicture(1280, 720)
	global, err := DetectImage(img)
	if err != nil {
		t.Skipf("face pipeline not capable (models/onnxruntime missing): %v", err)
	}
	if len(global) != 3 {
		t.Fatalf("the package-level pipeline found %d faces in a picture of 3", len(global))
	}

	const pipelines, workers, calls = 3, 8, 4
	pool := make([]*Pipeline, pipelines)
	for i := range pool {
		p := loadPipeline(t, PipelineConfig{DetectOnly: true, IntraOpThreads: 1})
		if p.embed != nil || p.embedIn != nil || p.embedOut != nil {
			t.Fatal("a detect-only pipeline loaded the embedder")
		}
		if p.IntraOpThreads() != 1 || p.ActiveExecutionProvider() != "cpu" || p.ModelsDir() != os.Getenv(EnvModelsDir) {
			t.Fatalf("getters = %d, %q, %q", p.IntraOpThreads(), p.ActiveExecutionProvider(), p.ModelsDir())
		}
		pool[i] = p
	}
	// The package-level pipeline has the runtime's thread count and these have one thread,
	// so the scores may differ in their last bits; the boxes and landmarks may not. On
	// another provider it is not held to these at all.
	want, err := pool[0].DetectImage(img)
	if err != nil {
		t.Fatal(err)
	}
	if ep := ActiveExecutionProvider(); ep != pool[0].ActiveExecutionProvider() {
		t.Logf("the package-level pipeline runs on %q: not compared", ep)
	} else if !sameFacesNear(want, global) {
		t.Fatalf("a pipeline of its own:\n got %+v\nand the package-level one\n     %+v", want, global)
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < calls; i++ {
				got, err := pool[(w+i)%pipelines].DetectImage(img)
				if err != nil {
					t.Errorf("worker %d: %v", w, err)
					return
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("worker %d call %d:\n got %+v\nwant %+v", w, i, got, want)
					return
				}
			}
		}()
	}
	wg.Wait()

	for _, fn := range []func() ([]Face, error){
		func() ([]Face, error) { return pool[0].AnalyzeImage(img) },
		func() ([]Face, error) { return pool[0].AnalyzeImageOpts(img, Options{Embed: true}) },
	} {
		if faces, err := fn(); !errors.Is(err, ErrNoEmbedder) || faces != nil {
			t.Errorf("embeddings on a detect-only pipeline: %v, %v, want nil, ErrNoEmbedder", faces, err)
		}
	}
	// To the bit on the CPU provider; another provider is not known to repeat itself so.
	again, err := DetectImage(img)
	if same := reflect.DeepEqual(again, global) || (ActiveExecutionProvider() != "cpu" && sameFacesNear(again, global)); err != nil || !same {
		t.Errorf("the package-level pipeline afterwards: %+v, %v", again, err)
	}
}

// What a thread cap changes in the detector's output is its last bits: the runtime splits
// some sums differently at different thread counts. The boxes and landmarks, which are
// whole pixels, are the same in these pictures, and nothing differs by more than a few
// parts in a million. The pictures are 16:9, upright and small.
func TestPipelineThreadCapChangesLastBitsOnly(t *testing.T) {
	needFaceModels(t)
	for _, size := range [][2]int{{1920, 1080}, {720, 1280}, {640, 360}} {
		img := facesPicture(size[0], size[1])
		var first []float32
		var firstFaces []Face
		for _, threads := range []int{1, 2, 4} {
			p, err := NewPipeline(PipelineConfig{DetectOnly: true, IntraOpThreads: threads})
			if err != nil {
				t.Skipf("face pipeline not capable (models/onnxruntime missing): %v", err)
			}
			t.Cleanup(func() { _ = p.Close() }) // for a test that stops before the Close below
			faces, err := p.DetectImage(img)
			if err != nil || len(faces) != 3 {
				t.Fatalf("%dx%d, %d threads: %d faces, %v", size[0], size[1], threads, len(faces), err)
			}
			out := append([]float32(nil), p.detectOut.GetData()...)
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}
			if first == nil {
				first, firstFaces = out, faces
				continue
			}
			if !sameFacesNear(faces, firstFaces) {
				t.Errorf("%dx%d, %d threads:\n got %+v\nand with 1 thread\n     %+v", size[0], size[1], threads, faces, firstFaces)
			}
			for i := range out {
				if d := math.Abs(float64(out[i] - first[i])); d > 5e-6*math.Max(1, math.Abs(float64(first[i]))) {
					t.Fatalf("%dx%d, %d threads: output value %d is %g, and %g with 1 thread",
						size[0], size[1], threads, i, out[i], first[i])
				}
			}
		}
	}
}

// A pipeline with the embedder gives the faces and embeddings the package-level functions
// give, on the same provider at the same thread cap.
func TestPipelineWithEmbedder(t *testing.T) {
	needFaceModels(t)
	img := facesPicture(1280, 720)
	want, err := AnalyzeImage(img)
	if err != nil {
		t.Skipf("face pipeline not capable (models/onnxruntime missing): %v", err)
	}
	p := loadPipeline(t, PipelineConfig{})
	if !packageLevelRunsLike(p) {
		// A second pipeline, loaded as p was, stands in for the package-level one.
		t.Logf("the package-level pipeline runs on %q: compared with a second pipeline", ActiveExecutionProvider())
		if want, err = loadPipeline(t, PipelineConfig{}).AnalyzeImage(img); err != nil {
			t.Fatal(err)
		}
	}
	if len(want) != 3 || len(want[0].Embedding) != embedDim {
		t.Fatalf("the reference pipeline: %d faces, embedding of %d", len(want), len(want[0].Embedding))
	}
	got, err := p.AnalyzeImage(img)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AnalyzeImage:\n got %+v\nwant %+v", got, want)
	}
	if det, err := p.DetectImage(img); err != nil || len(det) != 3 || det[0].Embedding != nil || det[0].BBox != want[0].BBox {
		t.Errorf("DetectImage: %+v, %v", det, err)
	}
}

// Close frees the sessions once, waits for a call that is running, and leaves a pipeline
// that refuses to run.
func TestPipelineClose(t *testing.T) {
	needFaceModels(t)
	img := facesPicture(640, 360)
	p, err := NewPipeline(PipelineConfig{DetectOnly: true, IntraOpThreads: 1})
	if err != nil {
		t.Skipf("face pipeline not capable (models/onnxruntime missing): %v", err)
	}
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 6; i++ {
				faces, err := p.DetectImage(img)
				if errors.Is(err, ErrPipelineClosed) {
					return
				}
				if err != nil || len(faces) != 3 {
					t.Errorf("a call beside Close: %d faces, %v", len(faces), err)
					return
				}
				if w == 0 && i == 1 {
					if err := p.Close(); err != nil {
						t.Errorf("Close: %v", err)
					}
				}
			}
		}()
	}
	wg.Wait()
	if p.detect != nil || p.detectIn != nil || p.detectOut != nil {
		t.Error("Close left a session or a tensor")
	}
	if err := p.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if faces, err := p.DetectImage(img); !errors.Is(err, ErrPipelineClosed) || faces != nil {
		t.Errorf("after Close: %v, %v, want nil, ErrPipelineClosed", faces, err)
	}
}

// The config's directory is the one read, whatever the package-level setting, and a
// detect-only pipeline needs the detector's file alone.
func TestPipelineModelsDir(t *testing.T) {
	needFaceModels(t)
	src := os.Getenv(EnvModelsDir)
	if err := CheckModels(src); err != nil {
		t.Skipf("models not bundled: %v", err)
	}
	dir := t.TempDir()
	in, err := os.Open(filepath.Join(src, DefaultDetectSpec.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(filepath.Join(dir, DefaultDetectSpec.Filename))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}

	defer SetModelsDir(ModelsDir())
	SetModelsDir(t.TempDir()) // an empty directory: the package-level setting is not the one read
	p, err := NewPipeline(PipelineConfig{ModelsDir: dir, DetectOnly: true})
	if err != nil {
		t.Skipf("face pipeline not capable (onnxruntime missing): %v", err)
	}
	if p.ModelsDir() != dir {
		t.Errorf("ModelsDir = %q, want %q", p.ModelsDir(), dir)
	}
	if faces, err := p.DetectImage(facesPicture(640, 360)); err != nil || len(faces) != 3 {
		t.Errorf("DetectImage: %d faces, %v", len(faces), err)
	}
	if err := p.Close(); err != nil {
		t.Error(err)
	}

	if p, err := NewPipeline(PipelineConfig{ModelsDir: dir}); err == nil {
		_ = p.Close()
		t.Error("a pipeline with an embedder loaded from a directory without one")
	} else if !strings.Contains(err.Error(), DefaultEmbedSpec.Filename) {
		t.Errorf("error %q does not name %s", err, DefaultEmbedSpec.Filename)
	}
}

// anyImage hides a picture's type, so that it is read through image.Image.
type anyImage struct{ image.Image }

// An *image.RGBA is letterboxed straight into the detector's input. The input it leaves
// there, and the faces and embeddings that come of it, are those of the same picture read
// through image.Image, and the call no longer allocates for every pixel.
func TestPipelineRGBADirect(t *testing.T) {
	needFaceModels(t)
	p, err := NewPipeline(PipelineConfig{IntraOpThreads: 1})
	if err != nil {
		t.Skipf("face pipeline not capable (models/onnxruntime missing): %v", err)
	}
	defer func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, size := range [][2]int{{1280, 720}, {720, 1280}, {1919, 1079}} {
		rgba := facesPicture(size[0], size[1])
		want, err := p.AnalyzeImage(anyImage{rgba})
		if err != nil || len(want) != 3 {
			t.Fatalf("%dx%d through image.Image: %d faces, %v", size[0], size[1], len(want), err)
		}
		wantIn := append([]float32(nil), p.detectIn.GetData()...)
		got, err := p.AnalyzeImage(rgba)
		if err != nil {
			t.Fatal(err)
		}
		gotIn := p.detectIn.GetData()
		for i := range wantIn {
			if math.Float32bits(gotIn[i]) != math.Float32bits(wantIn[i]) {
				t.Fatalf("%dx%d: input value %d is %g, want %g", size[0], size[1], i, gotIn[i], wantIn[i])
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%dx%d:\n got %+v\nwant %+v", size[0], size[1], got, want)
		}
	}

	rgba := facesPicture(1280, 720)
	if allocs := testing.AllocsPerRun(5, func() { _, _ = p.DetectImage(rgba) }); allocs > 100 {
		t.Errorf("DetectImage on an *image.RGBA makes %.0f allocations", allocs)
	}
}
