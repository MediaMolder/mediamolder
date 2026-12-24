//go:build with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"errors"
	"fmt"
	"image"
	"os"
	"strings"

	"github.com/MediaMolder/MediaMolder/av"
	"github.com/MediaMolder/MediaMolder/internal/onnxrt"
	ort "github.com/yalue/onnxruntime_go"
)

// yoloMaxThreads is the most threads a session may be asked to start.
const yoloMaxThreads = 1024

// YOLODetector runs YOLO object detection via ONNX Runtime.
// It is only compiled when the "with_onnx" build tag is set.
//
// The yolo registration reads the model shape, uses per-class NMS on a
// raw head, and skips NMS on an end-to-end head. The yolo_v8 registration
// is the permanent alias: class-agnostic NMS, "unknown" labels unless
// labels_file is set, the original black nearest-neighbour letterbox,
// and nil metadata when a frame has no detections.
type YOLODetector struct {
	name     string
	legacyV8 bool

	session      *ort.AdvancedSession
	inputTensor  *ort.Tensor[float32]
	outputTensor *ort.Tensor[float32]

	labels       []string
	confThresh   float64
	iouThresh    float64
	inputSize    int
	inputW       int
	inputH       int
	numClasses   int
	numPreds     int
	maxDet       int
	layout       YOLOLayout
	agnosticNMS  bool
	pad          uint8
	bilinear     bool
	processEvery uint64
	// intraOpThreads caps the threads one inference is spread over.
	// 0 leaves ONNX Runtime's default.
	intraOpThreads int

	modelPath     string
	ortLib        string
	inputName     string
	outputName    string
	reqInputSize  int
	reqInputW     int
	reqInputH     int
	reqNumClasses int
	layoutParam   string
	iouSet        bool
}

func (p *YOLODetector) Init(params map[string]any) error {
	if p.name == "" {
		if p.legacyV8 {
			p.name = "yolo_v8"
		} else {
			p.name = "yolo"
		}
	}
	if err := p.prepare(params); err != nil {
		return err
	}
	if err := onnxrt.Init(p.ortLib); err != nil {
		return fmt.Errorf("%s: onnxruntime init: %w", p.name, err)
	}
	data, err := os.ReadFile(p.modelPath)
	if err != nil {
		return fmt.Errorf("%s: model file: %w", p.name, err)
	}
	if err := p.introspect(data); err != nil {
		if err = p.acceptDynamic(err); err != nil {
			return err
		}
	}
	if p.layout == YOLOLayoutE2E && p.iouSet {
		fmt.Fprintf(os.Stderr, "%s: iou is ignored for an end-to-end model\n", p.name)
	}
	return p.bindSession(data, params)
}

func (p *YOLODetector) prepare(params map[string]any) error {
	modelPath, _ := params["model"].(string)
	if modelPath == "" {
		return fmt.Errorf("%s: \"model\" param is required (path to .onnx file)", p.name)
	}
	if _, err := os.Stat(modelPath); err != nil {
		return fmt.Errorf("%s: model file: %w", p.name, err)
	}
	p.modelPath = modelPath
	p.confThresh = 0.5
	p.iouThresh = 0.45
	p.processEvery = 1
	p.agnosticNMS = p.legacyV8
	p.pad = 114
	p.bilinear = true
	if p.legacyV8 {
		p.pad = 0
		p.bilinear = false
	}
	p.ortLib, _ = params["ort_lib"].(string)
	conf, err := floatParam(params, "conf")
	if err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if conf > 0 {
		p.confThresh = conf
	}
	if _, ok := params["iou"]; ok {
		p.iouSet = true
	}
	iou, err := floatParam(params, "iou")
	if err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if iou > 0 {
		p.iouThresh = iou
	}
	if p.reqInputSize, err = intParam(params, "input_size"); err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if p.reqInputW, err = intParam(params, "input_width"); err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if p.reqInputH, err = intParam(params, "input_height"); err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if p.reqInputW > 0 || p.reqInputH > 0 {
		if p.legacyV8 {
			return fmt.Errorf("%s: input_width and input_height are not available on the yolo_v8 alias, whose input is square; use yolo", p.name)
		}
		if p.reqInputSize > 0 {
			return fmt.Errorf("%s: input_size cannot be combined with input_width or input_height", p.name)
		}
	}
	if p.reqNumClasses, err = intParam(params, "num_classes"); err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if p.intraOpThreads, err = intParam(params, "intra_op_threads"); err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if p.intraOpThreads > yoloMaxThreads {
		return fmt.Errorf("%s: intra_op_threads %d is above %d", p.name, p.intraOpThreads, yoloMaxThreads)
	}
	every, err := intParam(params, "process_every")
	if err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if every > 0 {
		p.processEvery = uint64(every)
	}
	if v, ok := params["input_name"].(string); ok {
		p.inputName = v
	}
	if v, ok := params["output_name"].(string); ok {
		p.outputName = v
	}
	if v, ok := params["layout"].(string); ok {
		p.layoutParam = v
	}
	switch p.layoutParam {
	case "", "auto", "raw", "e2e":
	default:
		return fmt.Errorf("%s: layout %q is not auto, raw, or e2e", p.name, p.layoutParam)
	}
	if v, ok := params["agnostic_nms"].(bool); ok {
		p.agnosticNMS = v
	}
	if !p.legacyV8 {
		// 0 is a fill here, not unset, so the key says whether it was given.
		if _, ok := params["pad_value"]; ok {
			v, err := intParam(params, "pad_value")
			if err != nil {
				return fmt.Errorf("%s: %w", p.name, err)
			}
			if v > 255 {
				return fmt.Errorf("%s: pad_value %d is outside 0–255", p.name, v)
			}
			p.pad = uint8(v)
		}
		if v, ok := params["resize"].(string); ok && v != "" {
			switch v {
			case "nearest":
				p.bilinear = false
			case "bilinear":
				p.bilinear = true
			default:
				return fmt.Errorf("%s: resize %q is not bilinear or nearest", p.name, v)
			}
		}
	}
	if lf, ok := params["labels_file"].(string); ok && lf != "" {
		data, err := os.ReadFile(lf)
		if err != nil {
			return fmt.Errorf("%s: labels file: %w", p.name, err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if lbl := strings.TrimSpace(line); lbl != "" {
				p.labels = append(p.labels, lbl)
			}
		}
	}
	return nil
}

// acceptDynamic keeps a yolo_v8 graph working when the export has no
// concrete shape. An explicit end-to-end layout cannot be confirmed
// from a dynamic graph, so that request still fails. New yolo fails
// on every dynamic shape.
func (p *YOLODetector) acceptDynamic(err error) error {
	if !p.legacyV8 || !errors.Is(err, errYOLODynamic) {
		return err
	}
	if p.layoutParam == "e2e" {
		return fmt.Errorf("%s: layout %q cannot be confirmed for a dynamic model; re-export without dynamic=True", p.name, p.layoutParam)
	}
	p.applyLegacyFormula()
	return nil
}

func (p *YOLODetector) applyLegacyFormula() {
	p.layout = YOLOLayoutRaw
	p.inputSize = 640
	if p.reqInputSize > 0 {
		p.inputSize = p.reqInputSize
	}
	p.inputW, p.inputH = p.inputSize, p.inputSize
	p.numClasses = 80
	if p.reqNumClasses > 0 {
		p.numClasses = p.reqNumClasses
	}
	s := p.inputSize
	p.numPreds = (s/8)*(s/8) + (s/16)*(s/16) + (s/32)*(s/32)
	p.maxDet = 0
	if p.inputName == "" {
		p.inputName = "images"
	}
	if p.outputName == "" {
		p.outputName = "output0"
	}
}

func (p *YOLODetector) introspect(data []byte) error {
	inputs, outputs, err := ort.GetInputOutputInfoWithONNXData(data)
	if err != nil {
		if ext := yoloExternalDataError(p.name, p.modelPath, err); ext != nil {
			return ext
		}
		return fmt.Errorf("%s: %w: %v", p.name, errYOLODynamic, err)
	}
	meta, err := ort.GetModelMetadataWithONNXData(data)
	if err != nil {
		if ext := yoloExternalDataError(p.name, p.modelPath, err); ext != nil {
			return ext
		}
		return fmt.Errorf("%s: model metadata: %w", p.name, err)
	}
	defer func() { _ = meta.Destroy() }()

	task, taskSet, err := meta.LookupCustomMetadataMap("task")
	if err != nil {
		return fmt.Errorf("%s: model metadata: %w", p.name, err)
	}
	var names []string
	namesOK := false
	if !p.legacyV8 && len(outputs) == 1 {
		if layout, layoutErr := DetectYOLOLayout(outputs[0].Dimensions); layoutErr == nil {
			maxEntries := yoloE2EMaxClassID
			if layout == YOLOLayoutRaw && len(outputs[0].Dimensions) > 1 {
				maxEntries = int(outputs[0].Dimensions[1]) - 4
			}
			if maxEntries >= 1 {
				if s, ok, err := meta.LookupCustomMetadataMap("names"); err != nil {
					return fmt.Errorf("%s: model metadata: %w", p.name, err)
				} else if ok {
					parsed, err := parseYOLONames(s, maxEntries)
					if err == nil {
						names = parsed
						namesOK = true
					}
				}
			}
		}
	}
	spec, err := interpretYOLOIO(
		yoloIOs(inputs), yoloIOs(outputs),
		task, taskSet, names, namesOK,
		p.reqInputSize, p.reqInputW, p.reqInputH, p.reqNumClasses,
		p.inputName, p.outputName, p.layoutParam,
	)
	if err != nil {
		return p.prefixYOLO(err)
	}
	if err := p.applyModel(spec); err != nil {
		return err
	}
	if len(p.labels) == 0 && namesOK {
		p.labels = names
	}
	return nil
}

// applyModel takes the shape read from the model file. The yolo_v8 alias
// keeps its square preprocessing, so it refuses an input that is not
// square instead of feeding it a tensor of the wrong shape.
func (p *YOLODetector) applyModel(spec yoloModel) error {
	if p.legacyV8 && spec.InputWidth != spec.InputHeight {
		return fmt.Errorf("%s: model input is %d wide and %d high; the yolo_v8 alias takes a square input only, use yolo",
			p.name, spec.InputWidth, spec.InputHeight)
	}
	p.layout = spec.Layout
	p.inputSize = spec.InputSize
	p.inputW = spec.InputWidth
	p.inputH = spec.InputHeight
	p.numClasses = spec.NumClasses
	p.numPreds = spec.NumPreds
	p.maxDet = spec.MaxDet
	p.inputName = spec.InputName
	p.outputName = spec.OutputName
	return nil
}

func yoloIOs(infos []ort.InputOutputInfo) []yoloIO {
	out := make([]yoloIO, len(infos))
	for i, info := range infos {
		dt := info.DataType.String()
		if info.DataType == ort.TensorElementDataTypeFloat {
			dt = "float32"
		}
		dims := make([]int64, len(info.Dimensions))
		copy(dims, info.Dimensions)
		out[i] = yoloIO{Name: info.Name, Dims: dims, DataType: dt}
	}
	return out
}

// prefixYOLO attaches the registered node name once. DetectYOLOLayout
// already starts its messages with "yolo:", so the alias replaces that
// word instead of stacking a second prefix.
func (p *YOLODetector) prefixYOLO(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.HasPrefix(msg, p.name+":") {
		return err
	}
	const head = "yolo: "
	if strings.HasPrefix(msg, head) {
		return fmt.Errorf("%s: %s", p.name, msg[len(head):])
	}
	return fmt.Errorf("%s: %w", p.name, err)
}

func (p *YOLODetector) bindSession(data []byte, params map[string]any) error {
	inCount, err := yoloFloatCount(1, 3, int64(p.inputH), int64(p.inputW))
	if err != nil {
		return fmt.Errorf("%s: input %w", p.name, err)
	}
	var outDims []int64
	if p.layout == YOLOLayoutE2E {
		outDims = []int64{1, int64(p.maxDet), 6}
	} else {
		outDims = []int64{1, int64(p.numClasses) + 4, int64(p.numPreds)}
	}
	if _, err := yoloFloatCount(outDims...); err != nil {
		return fmt.Errorf("%s: output %w", p.name, err)
	}
	inputShape := ort.NewShape(1, 3, int64(p.inputH), int64(p.inputW))
	p.inputTensor, err = ort.NewTensor(inputShape, make([]float32, inCount))
	if err != nil {
		return fmt.Errorf("%s: input tensor: %w", p.name, err)
	}
	outputShape := ort.NewShape(outDims...)
	p.outputTensor, err = ort.NewEmptyTensor[float32](outputShape)
	if err != nil {
		p.cleanup()
		return fmt.Errorf("%s: output tensor: %w", p.name, err)
	}

	var opts *ort.SessionOptions
	device, _ := params["device"].(string)
	cuda := strings.HasPrefix(device, "cuda")
	if cuda || p.intraOpThreads > 0 {
		opts, err = ort.NewSessionOptions()
		if err != nil {
			p.cleanup()
			return fmt.Errorf("%s: session options: %w", p.name, err)
		}
		defer func() { _ = opts.Destroy() }()
	}
	if p.intraOpThreads > 0 {
		if err := opts.SetIntraOpNumThreads(p.intraOpThreads); err != nil {
			p.cleanup()
			return fmt.Errorf("%s: intra_op_threads %d: %w", p.name, p.intraOpThreads, err)
		}
	}
	if cuda {
		cudaOpts, err := ort.NewCUDAProviderOptions()
		if err != nil {
			p.cleanup()
			return fmt.Errorf("%s: CUDA provider: %w", p.name, err)
		}
		defer func() { _ = cudaOpts.Destroy() }()
		if err := opts.AppendExecutionProviderCUDA(cudaOpts); err != nil {
			p.cleanup()
			return fmt.Errorf("%s: CUDA append: %w", p.name, err)
		}
	}

	p.session, err = ort.NewAdvancedSessionWithONNXData(
		data,
		[]string{p.inputName}, []string{p.outputName},
		[]ort.Value{p.inputTensor}, []ort.Value{p.outputTensor},
		opts,
	)
	if err != nil {
		p.cleanup()
		if ext := yoloExternalDataError(p.name, p.modelPath, err); ext != nil {
			return ext
		}
		return fmt.Errorf("%s: session create: %w", p.name, err)
	}
	return nil
}

func (p *YOLODetector) Process(frame *av.Frame, ctx ProcessorContext) (*av.Frame, *Metadata, error) {
	if ctx.MediaType != av.MediaTypeVideo {
		return frame, nil, nil
	}
	if p.processEvery > 1 && ctx.FrameIndex%p.processEvery != 0 {
		return frame, nil, nil
	}

	var dets []Detection
	if p.legacyV8 {
		tensor, err := FrameToFloat32Tensor(frame, p.inputSize)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: preprocess: %w", p.name, err)
		}
		if dets, err = p.infer(tensor, frame.Width(), frame.Height()); err != nil {
			return nil, nil, err
		}
	} else {
		img, err := FrameToRGBA(frame)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: preprocess: %w", p.name, err)
		}
		src, _ := lbPixelsOf(img)
		if dets, err = p.detectPixels(src); err != nil {
			return nil, nil, err
		}
	}
	return frame, yoloResultMetadata(p.legacyV8, dets), nil
}

// DetectImage runs the model on one decoded image and returns detections
// in that image's pixels, measured from its top-left corner. The result
// is an empty, non-nil slice when nothing is found. It is the same
// inference path Process uses for the yolo registration. The yolo_v8
// alias has no image path and returns an error. It is not safe for
// concurrent use.
func (p *YOLODetector) DetectImage(img image.Image) ([]Detection, error) {
	name := p.name
	if name == "" {
		name = "yolo"
	}
	if err := p.imageReady(name); err != nil {
		return nil, err
	}
	if img == nil {
		return nil, fmt.Errorf("%s: nil image", name)
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil, fmt.Errorf("%s: invalid image dimensions %d×%d", name, b.Dx(), b.Dy())
	}
	var dets []Detection
	var err error
	if src, ok := lbPixelsOf(img); ok {
		dets, err = p.detectPixels(src)
	} else if in, e := p.input(); e != nil {
		err = e
	} else {
		letterboxTensorInto(in, img, p.inputW, p.inputH, p.pad, p.resizeMode())
		dets, err = p.run(b.Dx(), b.Dy())
	}
	if err != nil {
		return nil, err
	}
	if dets == nil {
		dets = []Detection{}
	}
	return dets, nil
}

// imageReady reports why the image entry points cannot run, in
// DetectImage's words for DetectRGB too, which has always answered with
// them.
func (p *YOLODetector) imageReady(name string) error {
	if p.legacyV8 {
		return fmt.Errorf("%s: DetectImage is not available on the yolo_v8 alias; use yolo", name)
	}
	if p.session == nil {
		return fmt.Errorf("%s: DetectImage called before Init or after Close", name)
	}
	return nil
}

// DetectRGB is DetectImage for a picture held as packed 8-bit RGB: three
// bytes a pixel, rows from the top, no padding between rows, so rgb holds
// exactly width*height*3 bytes. It gives the detections DetectImage gives
// for the same pixels. rgb is read during the call and not kept: the
// pixels are resized straight into the model's input, with no picture or
// tensor made on the way.
func (p *YOLODetector) DetectRGB(rgb []byte, width, height int) ([]Detection, error) {
	name := p.name
	if name == "" {
		name = "yolo"
	}
	// The side limit keeps width*height*3 inside an int64.
	const maxSide = 1 << 24
	if width <= 0 || height <= 0 || width > maxSide || height > maxSide {
		return nil, fmt.Errorf("%s: invalid image dimensions %d×%d", name, width, height)
	}
	if want := int64(width) * int64(height) * 3; int64(len(rgb)) != want {
		return nil, fmt.Errorf("%s: %d bytes of RGB for %d×%d, want %d", name, len(rgb), width, height, want)
	}
	if err := p.imageReady(name); err != nil {
		return nil, err
	}
	dets, err := p.detectPixels(lbPixels{pix: rgb, stride: width * 3, bpp: 3, w: width, h: height})
	if err != nil {
		return nil, err
	}
	if dets == nil {
		dets = []Detection{}
	}
	return dets, nil
}

// InputSize is the longer side of the model's input, read from the file
// at Init: the side of a square input, 1280 for one 1280 wide and 736
// high. It is 0 before Init.
func (p *YOLODetector) InputSize() int {
	return p.inputSize
}

// InputWidth is the width of the model's input in pixels, read from the
// file at Init. It is 0 before Init.
func (p *YOLODetector) InputWidth() int {
	return p.inputW
}

// InputHeight is the height of the model's input in pixels, read from the
// file at Init. It is 0 before Init.
func (p *YOLODetector) InputHeight() int {
	return p.inputH
}

func (p *YOLODetector) resizeMode() ResizeMode {
	if p.bilinear {
		return ResizeBilinear
	}
	return ResizeNearest
}

// input is the session's bound input tensor, which the image paths fill
// in place.
func (p *YOLODetector) input() ([]float32, error) {
	in := p.inputTensor.GetData()
	if want := 3 * p.inputW * p.inputH; len(in) != want {
		return nil, fmt.Errorf("%s: input tensor holds %d values, want %d", p.name, len(in), want)
	}
	return in, nil
}

// detectPixels letterboxes src into the input tensor and runs the model.
func (p *YOLODetector) detectPixels(src lbPixels) ([]Detection, error) {
	in, err := p.input()
	if err != nil {
		return nil, err
	}
	letterboxPixelsInto(in, src, p.inputW, p.inputH, p.pad, p.resizeMode())
	return p.run(src.w, src.h)
}

// infer copies a tensor made elsewhere into the input tensor and runs the
// model. Only the yolo_v8 alias, whose preprocessing is kept as it was,
// comes this way.
func (p *YOLODetector) infer(tensor []float32, origW, origH int) ([]Detection, error) {
	inSlice := p.inputTensor.GetData()
	if len(tensor) != len(inSlice) {
		return nil, fmt.Errorf("%s: preprocess produced %d values, want %d", p.name, len(tensor), len(inSlice))
	}
	copy(inSlice, tensor)
	return p.run(origW, origH)
}

// run reuses the session's bound input and output tensors, so it is not
// safe to call concurrently on one detector.
func (p *YOLODetector) run(origW, origH int) ([]Detection, error) {
	if err := p.session.Run(); err != nil {
		return nil, fmt.Errorf("%s: inference: %w", p.name, err)
	}
	return decodeYOLO(p.layout, p.outputTensor.GetData(), p.numClasses, p.numPreds, p.maxDet, p.inputW, p.inputH,
		p.confThresh, p.iouThresh, p.labels, origW, origH, p.legacyV8, p.agnosticNMS), nil
}

func (p *YOLODetector) Close() error {
	return p.release()
}

// cleanup frees what Init has built when it fails. The failure is the error Init reports,
// so one from the release is dropped.
func (p *YOLODetector) cleanup() {
	_ = p.release()
}

// release frees the session and its tensors, and reports what the runtime could not free.
func (p *YOLODetector) release() error {
	var errs []error
	if p.session != nil {
		errs = append(errs, p.session.Destroy())
		p.session = nil
	}
	if p.outputTensor != nil {
		errs = append(errs, p.outputTensor.Destroy())
		p.outputTensor = nil
	}
	if p.inputTensor != nil {
		errs = append(errs, p.inputTensor.Destroy())
		p.inputTensor = nil
	}
	return errors.Join(errs...)
}

func init() {
	Register("yolo", func() Processor {
		return &YOLODetector{name: "yolo"}
	})
	Register("yolo_v8", func() Processor {
		return &YOLODetector{name: "yolo_v8", legacyV8: true}
	})
}
