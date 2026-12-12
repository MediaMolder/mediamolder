//go:build with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/MediaMolder/MediaMolder/av"
	"github.com/MediaMolder/MediaMolder/internal/onnxrt"
)

func TestYOLORegistration(t *testing.T) {
	yolo, err := Get("yolo")
	if err != nil {
		t.Fatal(err)
	}
	det := yolo.(*YOLODetector)
	if det.name != "yolo" || det.legacyV8 {
		t.Fatalf("yolo registration = name %q legacy %v", det.name, det.legacyV8)
	}
	alias, err := Get("yolo_v8")
	if err != nil {
		t.Fatal(err)
	}
	legacy := alias.(*YOLODetector)
	if legacy.name != "yolo_v8" || !legacy.legacyV8 {
		t.Fatalf("yolo_v8 registration = name %q legacy %v", legacy.name, legacy.legacyV8)
	}
}

func TestYOLOInitRejectsParamsBeforeRuntime(t *testing.T) {
	yolo, err := Get("yolo")
	if err != nil {
		t.Fatal(err)
	}
	err = yolo.Init(map[string]any{})
	if err == nil || !strings.Contains(err.Error(), `"model"`) || !strings.HasPrefix(err.Error(), "yolo:") {
		t.Fatalf("missing model: %v", err)
	}
	if strings.Contains(err.Error(), "onnxruntime") {
		t.Fatalf("missing model reached the runtime: %v", err)
	}

	alias, err := Get("yolo_v8")
	if err != nil {
		t.Fatal(err)
	}
	err = alias.Init(map[string]any{"model": filepath.Join(t.TempDir(), "missing.onnx")})
	if err == nil || !strings.HasPrefix(err.Error(), "yolo_v8:") || !strings.Contains(err.Error(), "model file") {
		t.Fatalf("missing file: %v", err)
	}

	model := filepath.Join(t.TempDir(), "m.onnx")
	if err := os.WriteFile(model, []byte("not a model"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{name: "pad high", params: map[string]any{"model": model, "pad_value": 256.0}, want: "pad_value"},
		{name: "pad fraction", params: map[string]any{"model": model, "pad_value": 1.5}, want: "pad_value"},
		{name: "pad negative", params: map[string]any{"model": model, "pad_value": -1.0}, want: "pad_value"},
		{name: "resize", params: map[string]any{"model": model, "resize": "bicubic"}, want: "resize"},
		{name: "layout", params: map[string]any{"model": model, "layout": "pose"}, want: "layout"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Get("yolo")
			if err != nil {
				t.Fatal(err)
			}
			err = p.Init(tt.params)
			if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "onnxruntime") {
				t.Fatalf("error = %v, want %q before the runtime", err, tt.want)
			}
		})
	}
}

func TestYOLOPrepareDefaults(t *testing.T) {
	model := filepath.Join(t.TempDir(), "m.onnx")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	yolo := &YOLODetector{name: "yolo"}
	if err := yolo.prepare(map[string]any{"model": model}); err != nil {
		t.Fatal(err)
	}
	if yolo.pad != 114 || !yolo.bilinear || yolo.agnosticNMS || yolo.confThresh != 0.5 || yolo.iouThresh != 0.45 || yolo.processEvery != 1 {
		t.Fatalf("yolo defaults = pad %d bilinear %v agnostic %v conf %v iou %v every %d",
			yolo.pad, yolo.bilinear, yolo.agnosticNMS, yolo.confThresh, yolo.iouThresh, yolo.processEvery)
	}

	alias := &YOLODetector{name: "yolo_v8", legacyV8: true}
	if err := alias.prepare(map[string]any{
		"model":        model,
		"pad_value":    999.0,
		"resize":       "bilinear",
		"agnostic_nms": false,
		"layout":       "raw",
		"conf":         0.2,
		"iou":          0.3,
		"input_size":   320.0,
		"num_classes":  5.0,
		"input_name":   "",
	}); err != nil {
		t.Fatal(err)
	}
	if alias.pad != 0 || alias.bilinear || alias.agnosticNMS || alias.layoutParam != "raw" {
		t.Fatalf("alias preprocess = pad %d bilinear %v agnostic %v layout %q",
			alias.pad, alias.bilinear, alias.agnosticNMS, alias.layoutParam)
	}
	if alias.confThresh != 0.2 || alias.iouThresh != 0.3 || !alias.iouSet || alias.reqInputSize != 320 || alias.reqNumClasses != 5 {
		t.Fatalf("alias params = conf %v iou %v set %v size %d classes %d",
			alias.confThresh, alias.iouThresh, alias.iouSet, alias.reqInputSize, alias.reqNumClasses)
	}
	if alias.inputName != "" {
		t.Fatalf("empty input_name was stored as %q", alias.inputName)
	}
}

func TestYOLOAcceptDynamic(t *testing.T) {
	wrapped := fmt.Errorf("yolo: %w", errYOLODynamic)
	yolo := &YOLODetector{name: "yolo"}
	if err := yolo.acceptDynamic(wrapped); !errors.Is(err, errYOLODynamic) {
		t.Fatalf("new yolo kept a dynamic model: %v", err)
	}

	alias := &YOLODetector{name: "yolo_v8", legacyV8: true, layoutParam: "e2e"}
	err := alias.acceptDynamic(wrapped)
	if err == nil || !strings.Contains(err.Error(), "cannot be confirmed") {
		t.Fatalf("explicit e2e on a dynamic alias: %v", err)
	}

	alias = &YOLODetector{name: "yolo_v8", legacyV8: true, layoutParam: "auto", reqInputSize: 320, reqNumClasses: 5}
	if err := alias.acceptDynamic(wrapped); err != nil {
		t.Fatal(err)
	}
	// 320 → 40² + 20² + 10² = 2100.
	if alias.layout != YOLOLayoutRaw || alias.inputSize != 320 || alias.numClasses != 5 || alias.numPreds != 2100 {
		t.Fatalf("fallback = layout %v size %d classes %d preds %d", alias.layout, alias.inputSize, alias.numClasses, alias.numPreds)
	}
	if alias.inputName != "images" || alias.outputName != "output0" {
		t.Fatalf("fallback names = %s %s", alias.inputName, alias.outputName)
	}

	other := errors.New("two outputs")
	alias = &YOLODetector{name: "yolo_v8", legacyV8: true}
	if got := alias.acceptDynamic(other); got != other {
		t.Fatalf("non-dynamic error = %v", got)
	}
}

func TestYOLOPrefix(t *testing.T) {
	pose := fmt.Errorf("yolo: unsupported pose/OBB output shape [1 300 56]")
	yolo := &YOLODetector{name: "yolo"}
	if got := yolo.prefixYOLO(pose); got.Error() != pose.Error() {
		t.Fatalf("yolo prefix = %v", got)
	}
	alias := &YOLODetector{name: "yolo_v8"}
	got := alias.prefixYOLO(pose)
	if got.Error() != "yolo_v8: unsupported pose/OBB output shape [1 300 56]" {
		t.Fatalf("alias prefix = %v", got)
	}
	got = alias.prefixYOLO(errYOLODynamic)
	if !errors.Is(got, errYOLODynamic) || !strings.HasPrefix(got.Error(), "yolo_v8:") {
		t.Fatalf("dynamic prefix = %v", got)
	}
}

func TestYOLOInitModels(t *testing.T) {
	cases := []struct {
		node  string
		model string
	}{
		{node: "yolo_v8", model: "/models/yolov8n.onnx"},
		{node: "yolo", model: "/models/yolo11n.onnx"},
		{node: "yolo", model: "/models/yolo26n.onnx"},
	}
	for _, tt := range cases {
		t.Run(tt.model, func(t *testing.T) {
			if _, err := os.Stat(tt.model); err != nil {
				t.Skipf("model not found at %s", tt.model)
			}
			if err := onnxrt.Init(""); err != nil {
				t.Skipf("onnxruntime not available: %v", err)
			}
			p, err := Get(tt.node)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Init(map[string]any{"model": tt.model}); err != nil {
				t.Fatal(err)
			}
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestYOLODetectImageRejects(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))

	alias := &YOLODetector{name: "yolo_v8", legacyV8: true}
	if _, err := alias.DetectImage(img); err == nil || !strings.HasPrefix(err.Error(), "yolo_v8:") || !strings.Contains(err.Error(), "use yolo") {
		t.Fatalf("alias DetectImage: %v", err)
	}

	yolo := &YOLODetector{name: "yolo"}
	if _, err := yolo.DetectImage(img); err == nil || !strings.Contains(err.Error(), "before Init") {
		t.Fatalf("DetectImage before Init: %v", err)
	}
	if got := yolo.InputSize(); got != 0 {
		t.Fatalf("InputSize before Init = %d", got)
	}
}

// yoloTestModel returns a detect-task model for the yolo registration:
// MEDIAMOLDER_DETECT_YOLO_MODEL, else the first TestYOLOInitModels path
// that exists.
func yoloTestModel(t *testing.T) string {
	t.Helper()
	paths := []string{os.Getenv("MEDIAMOLDER_DETECT_YOLO_MODEL"), "/models/yolo26n.onnx", "/models/yolo11n.onnx"}
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skip("no yolo model found (set MEDIAMOLDER_DETECT_YOLO_MODEL)")
	return ""
}

// firstFrame decodes the first video frame of path. The caller closes it.
func firstFrame(t *testing.T, path string) *av.Frame {
	t.Helper()
	input, err := av.OpenInput(path, nil)
	if err != nil {
		t.Skipf("test image: %v", err)
	}
	defer input.Close()
	vid := -1
	for i := 0; i < input.NumStreams(); i++ {
		if si, err := input.StreamInfo(i); err == nil && si.Type == av.MediaTypeVideo {
			vid = i
			break
		}
	}
	if vid < 0 {
		t.Fatalf("no video stream in %s", path)
	}
	dec, err := av.OpenDecoder(input, vid)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	pkt, err := av.AllocPacket()
	if err != nil {
		t.Fatal(err)
	}
	defer pkt.Close()
	frame, err := av.AllocFrame()
	if err != nil {
		t.Fatal(err)
	}
	drained := false
	for dec.ReceiveFrame(frame) != nil {
		pkt.Unref()
		if err := input.ReadPacket(pkt); err != nil {
			if av.IsEOF(err) && !drained {
				_ = dec.Flush()
				drained = true
				continue
			}
			frame.Close()
			t.Fatalf("no frame decoded from %s: %v", path, err)
		}
		if pkt.StreamIndex() == vid {
			_ = dec.SendPacket(pkt)
		}
	}
	return frame
}

func TestYOLODetectImageMatchesProcess(t *testing.T) {
	model := yoloTestModel(t)
	imgPath := os.Getenv("MEDIAMOLDER_FACE_TEST_IMAGE")
	if imgPath == "" {
		t.Skip("set MEDIAMOLDER_FACE_TEST_IMAGE to a photo with a visible person")
	}
	if err := onnxrt.Init(""); err != nil {
		t.Skipf("onnxruntime not available: %v", err)
	}
	p, err := Get("yolo")
	if err != nil {
		t.Fatal(err)
	}
	yolo := p.(*YOLODetector)
	if err := yolo.Init(map[string]any{"model": model, "conf": 0.05}); err != nil {
		t.Fatal(err)
	}
	if yolo.InputSize() <= 0 {
		t.Fatalf("InputSize = %d", yolo.InputSize())
	}

	frame := firstFrame(t, imgPath)
	defer frame.Close()
	_, meta, err := yolo.Process(frame, ProcessorContext{MediaType: av.MediaTypeVideo})
	if err != nil {
		t.Fatal(err)
	}
	img, err := FrameToRGBA(frame)
	if err != nil {
		t.Fatal(err)
	}
	dets, err := yolo.DetectImage(img)
	if err != nil {
		t.Fatal(err)
	}
	if dets == nil {
		t.Fatal("DetectImage returned a nil slice")
	}
	if len(dets) == 0 {
		t.Fatal("no detections in the test image, so the comparison proves nothing")
	}
	if !reflect.DeepEqual(dets, meta.Detections) {
		t.Fatalf("DetectImage and Process differ:\n%+v\n%+v", dets, meta.Detections)
	}

	if err := yolo.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := yolo.DetectImage(img); err == nil || !strings.Contains(err.Error(), "after Close") {
		t.Fatalf("DetectImage after Close: %v", err)
	}
}

// whiteImage is a w×h picture with every channel at 255.
func whiteImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return img
}

// whiteFrame is whiteImage as a video frame. The caller closes it.
func whiteFrame(t *testing.T, w, h int) *av.Frame {
	t.Helper()
	frame, err := av.NewVideoFrame(w, h, av.PixFmtRGBA())
	if err != nil {
		t.Fatal(err)
	}
	plane := frame.Plane(0)
	for i := range plane {
		plane[i] = 255
	}
	return frame
}

// rectE2EModel is an end-to-end model with a 1280×736 input and three
// rows. Row 0 covers the 720 rows a 16:9 picture fills and scores the
// mean of the input. Row 1 is a fixed box at the centre. Row 2 scores
// below any threshold used here.
func rectE2EModel(t *testing.T) string {
	t.Helper()
	base := e2eRaw(
		[6]float32{0, 8, 1280, 728, 0, 0},
		[6]float32{576, 332, 704, 404, 0.5, 1},
		[6]float32{10, 10, 20, 20, 0.01, 0},
	)
	gain := make([]float32, len(base))
	gain[4] = 1
	return writeYOLOModel(t, []int64{1, 3, 736, 1280}, []int64{1, 3, 6}, base, gain,
		map[string]string{"task": "detect", "names": "{0: 'person', 1: 'ball'}"})
}

func assertBBox(t *testing.T, what string, got, want [4]float64) {
	t.Helper()
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-3 {
			t.Errorf("%s: bbox %v, want %v", what, got, want)
			return
		}
	}
}

// A model exported with a 1280×736 input is fed a 1280×736 letterbox and
// its boxes are mapped back with that shape, from Process and DetectImage
// alike.
func TestYOLORectangularModel(t *testing.T) {
	needONNXRuntime(t)
	model := rectE2EModel(t)

	for name, params := range map[string]map[string]any{
		"shape from the file":  {},
		"width and height":     {"input_width": 1280.0, "input_height": 736.0},
		"width only":           {"input_width": 1280.0},
		"width and height int": {"input_width": 1280, "input_height": 736},
	} {
		t.Run(name, func(t *testing.T) {
			params["model"] = model
			params["conf"] = 0.25
			yolo := &YOLODetector{name: "yolo"}
			if err := yolo.Init(params); err != nil {
				t.Fatal(err)
			}
			defer yolo.Close()
			if yolo.InputWidth() != 1280 || yolo.InputHeight() != 736 || yolo.InputSize() != 1280 {
				t.Fatalf("input %d wide, %d high, size %d; want 1280, 736, 1280",
					yolo.InputWidth(), yolo.InputHeight(), yolo.InputSize())
			}

			dets, err := yolo.DetectImage(whiteImage(1920, 1080))
			if err != nil {
				t.Fatal(err)
			}
			if len(dets) != 2 {
				t.Fatalf("%d detections, want 2: %+v", len(dets), dets)
			}
			// 720 rows of white and 16 of the 114 bar. The runtime adds
			// 2.8 million float32 values, so its mean is good to about
			// 1e-4; one row or column out moves it by 4e-4 or more.
			const meanTol = 3e-4
			wantMean := (720 + 16*114.0/255) / 736
			if math.Abs(dets[0].Confidence-wantMean) > meanTol {
				t.Errorf("the model saw a mean of %v, want %v: the letterbox is not 1280×736 with 8-row bars", dets[0].Confidence, wantMean)
			}
			assertBBox(t, "full picture", dets[0].BBox, [4]float64{0, 0, 1920, 1080})
			assertBBox(t, "centre box", dets[1].BBox, [4]float64{864, 486, 1056, 594})
			if dets[0].Label != "person" || dets[1].Label != "ball" || dets[1].ClassID != 1 {
				t.Errorf("labels %q %q, class %d", dets[0].Label, dets[1].Label, dets[1].ClassID)
			}

			frame := whiteFrame(t, 1920, 1080)
			defer frame.Close()
			_, meta, err := yolo.Process(frame, ProcessorContext{MediaType: av.MediaTypeVideo})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(dets, meta.Detections) {
				t.Errorf("DetectImage and Process differ:\n%+v\n%+v", dets, meta.Detections)
			}

			// A 4:3 picture is pillarboxed: 981 columns of picture, so
			// the centre box is 128/(736/1080) wide in the frame.
			dets, err = yolo.DetectImage(whiteImage(1440, 1080))
			if err != nil {
				t.Fatal(err)
			}
			if len(dets) != 2 {
				t.Fatalf("4:3: %d detections, want 2", len(dets))
			}
			wantMean = (981 + 299*114.0/255) / 1280
			if math.Abs(dets[0].Confidence-wantMean) > meanTol {
				t.Errorf("4:3: the model saw a mean of %v, want %v", dets[0].Confidence, wantMean)
			}
			s := 1080.0 / 736
			assertBBox(t, "4:3 centre box", dets[1].BBox,
				[4]float64{(576 - 149.5) * s, 332 * s, (704 - 149.5) * s, 404 * s})
		})
	}
}

func TestYOLORectangularModel_RawHead(t *testing.T) {
	needONNXRuntime(t)
	// [1, 4+1, 8]: one class, eight predictions, the first a 128×72 box
	// at the centre that scores the mean of the input.
	const preds = 8
	base := buildYOLOv8Raw(1, preds, [][4]float32{{640, 368, 128, 72}}, nil)
	gain := make([]float32, len(base))
	gain[4*preds] = 1
	model := writeYOLOModel(t, []int64{1, 3, 736, 1280}, []int64{1, 5, preds}, base, gain, nil)

	yolo := &YOLODetector{name: "yolo"}
	if err := yolo.Init(map[string]any{"model": model}); err != nil {
		t.Fatal(err)
	}
	defer yolo.Close()
	dets, err := yolo.DetectImage(whiteImage(1920, 1080))
	if err != nil {
		t.Fatal(err)
	}
	if len(dets) != 1 {
		t.Fatalf("%d detections, want 1: %+v", len(dets), dets)
	}
	assertBBox(t, "centre box", dets[0].BBox, [4]float64{864, 486, 1056, 594})
}

func TestYOLORectangularModel_Rejects(t *testing.T) {
	needONNXRuntime(t)
	model := rectE2EModel(t)
	for name, c := range map[string]struct {
		node   string
		params map[string]any
		want   string
	}{
		"input_size as the long side": {"yolo", map[string]any{"input_size": 1280.0},
			"input_size 1280 does not match model (1280 wide, 736 high)"},
		"wrong width":  {"yolo", map[string]any{"input_width": 1920.0, "input_height": 736.0}, "input_width 1920 does not match model (1280)"},
		"wrong height": {"yolo", map[string]any{"input_height": 720.0}, "input_height 720 does not match model (736)"},
		"swapped":      {"yolo", map[string]any{"input_width": 736.0, "input_height": 1280.0}, "input_width 736"},
		"the yolo_v8 alias": {"yolo_v8", map[string]any{},
			"yolo_v8: model input is 1280 wide and 736 high; the yolo_v8 alias takes a square input only"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Get(c.node)
			if err != nil {
				t.Fatal(err)
			}
			c.params["model"] = model
			err = p.Init(c.params)
			if err == nil {
				p.Close()
				t.Fatalf("Init accepted the model, want an error holding %q", c.want)
			}
			if !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), c.node+":") {
				t.Fatalf("error = %v, want %q", err, c.want)
			}
		})
	}
}

// A square model is unchanged: its side is taken under any of the three
// names, and the yolo_v8 alias still runs it.
func TestYOLOSquareModel(t *testing.T) {
	needONNXRuntime(t)
	const preds = 8
	base := buildYOLOv8Raw(1, preds, [][4]float32{{32, 32, 16, 16}}, [][]float32{{0.9}})
	model := writeYOLOModel(t, []int64{1, 3, 64, 64}, []int64{1, 5, preds}, base, make([]float32, len(base)), nil)

	for name, c := range map[string]struct {
		node   string
		params map[string]any
	}{
		"yolo":                       {"yolo", map[string]any{}},
		"yolo, input_size":           {"yolo", map[string]any{"input_size": 64.0}},
		"yolo, width and height":     {"yolo", map[string]any{"input_width": 64.0, "input_height": 64.0}},
		"yolo_v8":                    {"yolo_v8", map[string]any{}},
		"yolo_v8, input_size":        {"yolo_v8", map[string]any{"input_size": 64.0, "num_classes": 1.0}},
		"yolo_v8, zero width is off": {"yolo_v8", map[string]any{"input_width": 0.0}},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Get(c.node)
			if err != nil {
				t.Fatal(err)
			}
			yolo := p.(*YOLODetector)
			c.params["model"] = model
			if err := yolo.Init(c.params); err != nil {
				t.Fatal(err)
			}
			defer yolo.Close()
			if yolo.InputSize() != 64 || yolo.InputWidth() != 64 || yolo.InputHeight() != 64 {
				t.Fatalf("input %d wide, %d high, size %d; want 64 each", yolo.InputWidth(), yolo.InputHeight(), yolo.InputSize())
			}
			// 128×64 into 64: scale 1/2, 16 rows of bar above and below.
			frame := whiteFrame(t, 128, 64)
			defer frame.Close()
			_, meta, err := yolo.Process(frame, ProcessorContext{MediaType: av.MediaTypeVideo})
			if err != nil {
				t.Fatal(err)
			}
			if meta == nil || len(meta.Detections) != 1 {
				t.Fatalf("metadata %+v, want one detection", meta)
			}
			assertBBox(t, "box", meta.Detections[0].BBox, [4]float64{48, 16, 80, 48})
		})
	}

	if err := (&YOLODetector{name: "yolo"}).Init(map[string]any{"model": model, "input_size": 32.0}); err == nil ||
		!strings.Contains(err.Error(), "input_size 32 does not match model (64)") {
		t.Fatalf("wrong input_size on a square model: %v", err)
	}
}

func TestYOLOApplyModel(t *testing.T) {
	rect := yoloModel{Layout: YOLOLayoutE2E, InputSize: 1280, InputWidth: 1280, InputHeight: 736, MaxDet: 300}
	yolo := &YOLODetector{name: "yolo"}
	if err := yolo.applyModel(rect); err != nil {
		t.Fatal(err)
	}
	if yolo.inputW != 1280 || yolo.inputH != 736 || yolo.inputSize != 1280 || yolo.maxDet != 300 || yolo.layout != YOLOLayoutE2E {
		t.Fatalf("applied %+v", yolo)
	}
	alias := &YOLODetector{name: "yolo_v8", legacyV8: true}
	if err := alias.applyModel(rect); err == nil || !strings.Contains(err.Error(), "square input only") {
		t.Fatalf("yolo_v8 with a rectangular model: %v", err)
	}
	if alias.inputW != 0 || alias.inputH != 0 {
		t.Fatalf("a refused model was applied: %d×%d", alias.inputW, alias.inputH)
	}
	square := yoloModel{Layout: YOLOLayoutRaw, InputSize: 640, InputWidth: 640, InputHeight: 640, NumClasses: 80, NumPreds: 8400}
	if err := alias.applyModel(square); err != nil || alias.inputW != 640 || alias.inputH != 640 {
		t.Fatalf("yolo_v8 with a square model: %v, %d×%d", err, alias.inputW, alias.inputH)
	}
}

func TestYOLOPrepareInputShape(t *testing.T) {
	model := filepath.Join(t.TempDir(), "m.onnx")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	yolo := &YOLODetector{name: "yolo"}
	if err := yolo.prepare(map[string]any{"model": model, "input_width": 1280.0, "input_height": 736.0}); err != nil {
		t.Fatal(err)
	}
	if yolo.reqInputW != 1280 || yolo.reqInputH != 736 || yolo.reqInputSize != 0 {
		t.Fatalf("asked %d×%d, size %d", yolo.reqInputW, yolo.reqInputH, yolo.reqInputSize)
	}
	// A Go caller may give a whole number as an int, where JSON gives a float64.
	for _, v := range []any{640.0, 640, int64(640)} {
		p := &YOLODetector{name: "yolo"}
		if err := p.prepare(map[string]any{"model": model, "input_size": v}); err != nil || p.reqInputSize != 640 {
			t.Errorf("input_size %T: asked %d, err %v, want 640", v, p.reqInputSize, err)
		}
	}
	for name, c := range map[string]struct {
		legacy bool
		params map[string]any
		want   string
	}{
		"size with width":   {false, map[string]any{"input_size": 1280.0, "input_width": 1280.0}, "input_size cannot be combined"},
		"size with height":  {false, map[string]any{"input_size": 736.0, "input_height": 736.0}, "input_size cannot be combined"},
		"int size, width":   {false, map[string]any{"input_size": 1280, "input_width": 1280}, "input_size cannot be combined"},
		"negative size":     {false, map[string]any{"input_size": -640.0}, "input_size -640"},
		"fractional size":   {false, map[string]any{"input_size": 640.5}, "input_size 640.5"},
		"size as text":      {false, map[string]any{"input_size": "640"}, "input_size 640 is not a number"},
		"text size, alias":  {true, map[string]any{"input_size": "640"}, "input_size 640 is not a number"},
		"negative width":    {false, map[string]any{"input_width": -1280.0}, "input_width -1280"},
		"fractional height": {false, map[string]any{"input_height": 736.5}, "input_height 736.5"},
		"width as text":     {false, map[string]any{"input_width": "1280"}, "input_width 1280 is not a number"},
		"width on yolo_v8":  {true, map[string]any{"input_width": 1280.0}, "not available on the yolo_v8 alias"},
		"height on yolo_v8": {true, map[string]any{"input_height": 736.0}, "not available on the yolo_v8 alias"},
	} {
		p := &YOLODetector{name: "yolo", legacyV8: c.legacy}
		if c.legacy {
			p.name = "yolo_v8"
		}
		c.params["model"] = model
		err := p.prepare(c.params)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), p.name+":") {
			t.Errorf("%s: error = %v, want %q", name, err, c.want)
		}
	}
}

func TestYOLOPrepareNumClasses(t *testing.T) {
	model := filepath.Join(t.TempDir(), "m.onnx")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		v    any
		want int
	}{
		{nil, 0}, {0.0, 0}, {0, 0}, {5.0, 5}, {5, 5}, {int64(5), 5},
	} {
		for _, legacy := range []bool{false, true} {
			p := &YOLODetector{name: "yolo", legacyV8: legacy}
			params := map[string]any{"model": model}
			if c.v != nil {
				params["num_classes"] = c.v
			}
			if err := p.prepare(params); err != nil {
				t.Fatalf("num_classes %T %v: %v", c.v, c.v, err)
			}
			if p.reqNumClasses != c.want {
				t.Errorf("num_classes %T %v: asked %d, want %d", c.v, c.v, p.reqNumClasses, c.want)
			}
		}
	}
	for _, v := range []any{-5.0, -5, 5.5, 1e12, "5", true} {
		for _, legacy := range []bool{false, true} {
			p := &YOLODetector{name: "yolo", legacyV8: legacy}
			if legacy {
				p.name = "yolo_v8"
			}
			err := p.prepare(map[string]any{"model": model, "num_classes": v})
			if err == nil || !strings.Contains(err.Error(), "num_classes") || !strings.HasPrefix(err.Error(), p.name+":") {
				t.Errorf("num_classes %T %v: error = %v, want one naming num_classes", v, v, err)
			}
		}
	}
}

// A num_classes that disagrees with the model fails Init however the
// number is typed.
func TestYOLONumClassesCheckedAgainstModel(t *testing.T) {
	needONNXRuntime(t)
	const preds = 8
	base := buildYOLOv8Raw(1, preds, [][4]float32{{32, 32, 8, 8}}, nil)
	model := writeYOLOModel(t, []int64{1, 3, 64, 64}, []int64{1, 5, preds}, base, make([]float32, len(base)), nil)
	for _, v := range []any{2.0, 2, int64(2)} {
		p := &YOLODetector{name: "yolo"}
		err := p.Init(map[string]any{"model": model, "num_classes": v})
		if err == nil {
			p.Close()
			t.Errorf("num_classes %T 2: Init accepted a one-class model", v)
			continue
		}
		if !strings.Contains(err.Error(), "num_classes 2 does not match model (1)") {
			t.Errorf("num_classes %T 2: error = %v", v, err)
		}
	}
	for _, v := range []any{1.0, 1, int64(1)} {
		p := &YOLODetector{name: "yolo"}
		if err := p.Init(map[string]any{"model": model, "num_classes": v}); err != nil {
			t.Errorf("num_classes %T 1: %v", v, err)
			continue
		}
		p.Close()
	}
}

func TestYOLOPrepareProcessEvery(t *testing.T) {
	model := filepath.Join(t.TempDir(), "m.onnx")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		v    any
		want uint64
	}{
		{nil, 1}, {0.0, 1}, {0, 1}, {1.0, 1}, {3.0, 3}, {3, 3}, {int64(3), 3},
	} {
		for _, legacy := range []bool{false, true} {
			p := &YOLODetector{name: "yolo", legacyV8: legacy}
			params := map[string]any{"model": model}
			if c.v != nil {
				params["process_every"] = c.v
			}
			if err := p.prepare(params); err != nil {
				t.Fatalf("process_every %T %v: %v", c.v, c.v, err)
			}
			if p.processEvery != c.want {
				t.Errorf("process_every %T %v: every %d, want %d", c.v, c.v, p.processEvery, c.want)
			}
		}
	}
	for _, v := range []any{-3.0, -3, 2.5, 0.5, 1e12, "3", true} {
		for _, legacy := range []bool{false, true} {
			p := &YOLODetector{name: "yolo", legacyV8: legacy}
			if legacy {
				p.name = "yolo_v8"
			}
			err := p.prepare(map[string]any{"model": model, "process_every": v})
			if err == nil || !strings.Contains(err.Error(), "process_every") || !strings.HasPrefix(err.Error(), p.name+":") {
				t.Errorf("process_every %T %v: error = %v, want one naming process_every", v, v, err)
			}
		}
	}
}

func TestYOLOPreparePadValue(t *testing.T) {
	model := filepath.Join(t.TempDir(), "m.onnx")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		v    any
		want uint8
	}{
		{nil, 114}, {0.0, 0}, {0, 0}, {int64(0), 0}, {64.0, 64}, {64, 64}, {int64(64), 64}, {255, 255},
		{uint8(0), 0}, {uint8(64), 64},
	} {
		p := &YOLODetector{name: "yolo"}
		params := map[string]any{"model": model}
		if c.v != nil {
			params["pad_value"] = c.v
		}
		if err := p.prepare(params); err != nil {
			t.Fatalf("pad_value %T %v: %v", c.v, c.v, err)
		}
		if p.pad != c.want {
			t.Errorf("pad_value %T %v: pad %d, want %d", c.v, c.v, p.pad, c.want)
		}
	}
	for _, v := range []any{-1.0, -1, 256.0, 256, int64(256), 1.5, "64", true} {
		p := &YOLODetector{name: "yolo"}
		err := p.prepare(map[string]any{"model": model, "pad_value": v})
		if err == nil || !strings.Contains(err.Error(), "pad_value") || !strings.HasPrefix(err.Error(), "yolo:") {
			t.Errorf("pad_value %T %v: error = %v, want one naming pad_value", v, v, err)
		}
	}
	// The alias ignores the param whatever it holds.
	for _, v := range []any{64, 999.0, "64"} {
		p := &YOLODetector{name: "yolo_v8", legacyV8: true}
		if err := p.prepare(map[string]any{"model": model, "pad_value": v}); err != nil || p.pad != 0 {
			t.Errorf("alias pad_value %T %v: pad %d, err %v, want 0 and no error", v, v, p.pad, err)
		}
	}
}

// conf and iou are fractions, and a Go caller may give 1 as an int.
func TestYOLOPrepareThresholds(t *testing.T) {
	model := filepath.Join(t.TempDir(), "m.onnx")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	get := map[string]func(*YOLODetector) float64{
		"conf": func(p *YOLODetector) float64 { return p.confThresh },
		"iou":  func(p *YOLODetector) float64 { return p.iouThresh },
	}
	def := map[string]float64{"conf": 0.5, "iou": 0.45}
	for key, field := range get {
		for _, legacy := range []bool{false, true} {
			for _, c := range []struct {
				v    any
				want float64
			}{
				{nil, def[key]}, {0.0, def[key]}, {0, def[key]},
				{0.2, 0.2}, {float32(0.25), 0.25}, {1.0, 1}, {1, 1}, {int64(1), 1}, {uint8(1), 1},
			} {
				p := &YOLODetector{name: "yolo", legacyV8: legacy}
				params := map[string]any{"model": model}
				if c.v != nil {
					params[key] = c.v
				}
				if err := p.prepare(params); err != nil {
					t.Fatalf("%s %T %v: %v", key, c.v, c.v, err)
				}
				if got := field(p); got != c.want {
					t.Errorf("%s %T %v: got %v, want %v", key, c.v, c.v, got, c.want)
				}
				if key == "iou" && p.iouSet != (c.v != nil) {
					t.Errorf("iou %T %v: iouSet %v", c.v, c.v, p.iouSet)
				}
			}
			for _, v := range []any{-0.1, -1, math.NaN(), math.Inf(1), "0.5", true} {
				p := &YOLODetector{name: "yolo", legacyV8: legacy}
				if legacy {
					p.name = "yolo_v8"
				}
				err := p.prepare(map[string]any{"model": model, key: v})
				if err == nil || !strings.HasPrefix(err.Error(), p.name+": "+key+" ") {
					t.Errorf("%s %T %v: error = %v, want one naming %s", key, v, v, err, key)
				}
			}
		}
	}
}

func TestYOLOPrepareIntraOpThreads(t *testing.T) {
	model := filepath.Join(t.TempDir(), "m.onnx")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		v    any
		want int
	}{
		{nil, 0}, {0.0, 0}, {1.0, 1}, {4.0, 4}, {2, 2}, {1024.0, 1024},
	} {
		for _, legacy := range []bool{false, true} {
			p := &YOLODetector{name: "yolo", legacyV8: legacy}
			params := map[string]any{"model": model}
			if c.v != nil {
				params["intra_op_threads"] = c.v
			}
			if err := p.prepare(params); err != nil {
				t.Fatalf("intra_op_threads %v: %v", c.v, err)
			}
			if p.intraOpThreads != c.want {
				t.Errorf("intra_op_threads %v: %d threads, want %d", c.v, p.intraOpThreads, c.want)
			}
		}
	}
	for _, v := range []any{-1.0, 1.5, 1025.0, 1e12, "4", true} {
		p := &YOLODetector{name: "yolo"}
		err := p.prepare(map[string]any{"model": model, "intra_op_threads": v})
		if err == nil || !strings.HasPrefix(err.Error(), "yolo: intra_op_threads") {
			t.Errorf("intra_op_threads %v: error = %v", v, err)
		}
	}
}

// DetectRGB reads packed RGB in place and gives what DetectImage gives for
// the same pixels.
func TestYOLODetectRGB(t *testing.T) {
	needONNXRuntime(t)
	yolo := &YOLODetector{name: "yolo"}
	if err := yolo.Init(map[string]any{"model": rectE2EModel(t), "conf": 0.25}); err != nil {
		t.Fatal(err)
	}
	defer yolo.Close()

	// A picture that is not uniform, so the score, the mean of what the
	// model was fed, depends on every pixel landing in its place.
	const w, h = 320, 180
	rgb := make([]byte, w*h*3)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			rgb[i], rgb[i+1], rgb[i+2] = uint8(x), uint8(y*3), uint8(x+y)
			o := img.PixOffset(x, y)
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = rgb[i], rgb[i+1], rgb[i+2], 255
		}
	}
	want, err := yolo.DetectImage(img)
	if err != nil {
		t.Fatal(err)
	}
	before := append([]byte(nil), rgb...)
	got, err := yolo.DetectRGB(rgb, w, h)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectRGB and DetectImage differ:\n%+v\n%+v", got, want)
	}
	if !reflect.DeepEqual(rgb, before) {
		t.Error("DetectRGB changed the caller's pixels")
	}

	for name, c := range map[string]struct {
		rgb  []byte
		w, h int
		want string
	}{
		"a byte short":    {rgb[:len(rgb)-1], w, h, "want 172800"},
		"a row too many":  {append(append([]byte(nil), rgb...), rgb[:w*3]...), w, h, "want 172800"},
		"RGBA by mistake": {img.Pix, w, h, "230400 bytes of RGB for 320×180"},
		"no pixels":       {nil, 0, 0, "invalid image dimensions 0×0"},
		"negative width":  {rgb, -w, h, "invalid image dimensions"},
		"a side too long": {rgb, 1 << 30, 1 << 30, "invalid image dimensions"},
	} {
		if dets, err := yolo.DetectRGB(c.rgb, c.w, c.h); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, %v, want an error holding %q", name, dets, err, c.want)
		}
	}
}

// gradientRGB is a w×h picture that is not uniform, as packed RGB and as
// the same pixels in an *image.RGBA. seed moves its brightness.
func gradientRGB(w, h, seed int) ([]byte, *image.RGBA) {
	rgb := make([]byte, w*h*3)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			rgb[i], rgb[i+1], rgb[i+2] = uint8(x+seed), uint8(y*3+seed), uint8(x+y)
			o := img.PixOffset(x, y)
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = rgb[i], rgb[i+1], rgb[i+2], 255
		}
	}
	return rgb, img
}

// Every image entry point leaves in the session's input tensor exactly
// the letterbox the canvas-then-convert code made, whatever picture was
// there before.
func TestYOLOInputTensorIsTheLetterbox(t *testing.T) {
	needONNXRuntime(t)
	for _, resize := range []string{"bilinear", "nearest"} {
		t.Run(resize, func(t *testing.T) {
			yolo := &YOLODetector{name: "yolo"}
			if err := yolo.Init(map[string]any{"model": rectE2EModel(t), "conf": 0.25, "resize": resize}); err != nil {
				t.Fatal(err)
			}
			defer yolo.Close()
			check := func(what string, img image.Image) {
				t.Helper()
				want := letterboxTensorRef(img, yolo.inputW, yolo.inputH, yolo.pad, yolo.resizeMode())
				got := yolo.inputTensor.GetData()
				if len(got) != len(want) {
					t.Fatalf("%s: %d values in the input tensor, want %d", what, len(got), len(want))
				}
				for i := range want {
					if math.Float32bits(got[i]) != math.Float32bits(want[i]) {
						t.Fatalf("%s: input tensor value %d is %v, want %v", what, i, got[i], want[i])
					}
				}
			}
			// The sizes change the bars from one call to the next: none
			// left and right, then wide ones, then none above and below.
			for _, size := range [][2]int{{1280, 720}, {300, 400}, {960, 540}, {1280, 736}, {1921, 1079}} {
				w, h := size[0], size[1]
				what := fmt.Sprintf("%dx%d", w, h)
				rgb, img := gradientRGB(w, h, w)

				if _, err := yolo.DetectRGB(rgb, w, h); err != nil {
					t.Fatal(err)
				}
				check("DetectRGB "+what, img)

				if _, err := yolo.DetectImage(whiteImage(64, 48)); err != nil {
					t.Fatal(err)
				}
				if _, err := yolo.DetectImage(img); err != nil {
					t.Fatal(err)
				}
				check("DetectImage "+what, img)

				// A type with no direct pixel access takes the general path.
				nrgba := image.NewNRGBA(img.Rect)
				for i := 0; i < len(nrgba.Pix); i += 4 {
					copy(nrgba.Pix[i:i+3], img.Pix[i:i+3])
					nrgba.Pix[i+3] = uint8(i)
				}
				if _, err := yolo.DetectImage(nrgba); err != nil {
					t.Fatal(err)
				}
				check("DetectImage NRGBA "+what, nrgba)

				frame, err := av.NewVideoFrame(w, h, av.PixFmtRGBA())
				if err != nil {
					t.Fatal(err)
				}
				plane := frame.Plane(0)
				for i := range plane {
					plane[i] = uint8(i * 7)
				}
				fimg, err := FrameToRGBA(frame)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := yolo.Process(frame, ProcessorContext{MediaType: av.MediaTypeVideo}); err != nil {
					t.Fatal(err)
				}
				check("Process "+what, fimg)
				frame.Close()
			}
		})
	}
}

// Eight detectors, each on its own goroutine with its own picture, give
// what each gives alone: nothing is shared between them. Run it under
// -race.
func TestYOLODetectRGBConcurrent(t *testing.T) {
	needONNXRuntime(t)
	const detectors, rounds = 8, 12
	model := rectE2EModel(t)
	type job struct {
		yolo *YOLODetector
		rgb  []byte
		w, h int
		want []Detection
	}
	jobs := make([]job, detectors)
	scores := map[float64]bool{}
	for i := range jobs {
		yolo := &YOLODetector{name: "yolo"}
		if err := yolo.Init(map[string]any{"model": model, "conf": 0.05, "intra_op_threads": 1}); err != nil {
			t.Fatal(err)
		}
		defer yolo.Close()
		w, h := 320+40*i, 180+30*(i%3)
		rgb, _ := gradientRGB(w, h, 23*i)
		want, err := yolo.DetectRGB(rgb, w, h)
		if err != nil {
			t.Fatal(err)
		}
		if len(want) != 2 {
			t.Fatalf("detector %d: %d detections, want 2", i, len(want))
		}
		for _, d := range want {
			if d.ClassID == 0 {
				scores[d.Confidence] = true
			}
		}
		jobs[i] = job{yolo, rgb, w, h, want}
	}
	if len(scores) != detectors {
		t.Fatalf("%d distinct scores from %d pictures: the pictures cannot be told apart", len(scores), detectors)
	}

	var wg sync.WaitGroup
	errs := make(chan error, detectors)
	for i := range jobs {
		wg.Add(1)
		go func(i int, j job) {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				got, err := j.yolo.DetectRGB(j.rgb, j.w, j.h)
				if err != nil {
					errs <- fmt.Errorf("detector %d: %w", i, err)
					return
				}
				if !reflect.DeepEqual(got, j.want) {
					errs <- fmt.Errorf("detector %d round %d: %+v, want %+v", i, r, got, j.want)
					return
				}
			}
		}(i, jobs[i])
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// DetectRGB makes no picture and no tensor on the way to the model: what
// a call allocates is the detections it returns and little else. Before,
// a call made over three million small allocations.
func TestYOLODetectRGBAllocs(t *testing.T) {
	needONNXRuntime(t)
	yolo := &YOLODetector{name: "yolo"}
	if err := yolo.Init(map[string]any{"model": rectE2EModel(t), "conf": 0.25}); err != nil {
		t.Fatal(err)
	}
	defer yolo.Close()
	for _, size := range [][2]int{{1280, 720}, {960, 540}} {
		w, h := size[0], size[1]
		rgb, _ := gradientRGB(w, h, 3)
		allocs := testing.AllocsPerRun(5, func() {
			if _, err := yolo.DetectRGB(rgb, w, h); err != nil {
				t.Fatal(err)
			}
		})
		if allocs > 32 {
			t.Errorf("%dx%d: %.0f allocations a call, want a handful", w, h, allocs)
		}
	}
}

func TestYOLODetectRGBRejects(t *testing.T) {
	rgb := make([]byte, 8*8*3)
	alias := &YOLODetector{name: "yolo_v8", legacyV8: true}
	if _, err := alias.DetectRGB(rgb, 8, 8); err == nil || !strings.Contains(err.Error(), "use yolo") {
		t.Fatalf("alias DetectRGB: %v", err)
	}
	yolo := &YOLODetector{name: "yolo"}
	if _, err := yolo.DetectRGB(rgb, 8, 8); err == nil || !strings.Contains(err.Error(), "before Init") {
		t.Fatalf("DetectRGB before Init: %v", err)
	}
	if _, err := yolo.DetectRGB(rgb, 8, 7); err == nil || !strings.HasPrefix(err.Error(), "yolo: 192 bytes of RGB for 8×7, want 168") {
		t.Fatalf("DetectRGB with the wrong size: %v", err)
	}
}
