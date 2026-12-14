// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package face

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// EnvModelsDir is the environment variable a host application sets to the directory holding
// the bundled face models. A host application ships these and points this at them, so face
// analysis works with nothing user-installed.
const EnvModelsDir = "MEDIAMOLDER_FACE_MODELS"

// EnvIntraOpThreads caps the CPU threads ONNX Runtime spreads one face inference over: a whole
// number from 1 to 1024. Unset, empty or 0 leaves the runtime's default, about one thread per
// physical core, which suits a process that runs nothing else. A host that also runs other
// models at the same time sets it so that the sessions together fit the machine. It applies
// to every face session (detector, embedder, visibility, expression), on any execution
// provider, and is read once, when the pipeline loads. [SetIntraOpThreads] takes precedence.
const EnvIntraOpThreads = "MEDIAMOLDER_FACE_INTRA_OP_THREADS"

// maxIntraOpThreads is the most threads a face session may be asked to start.
const maxIntraOpThreads = 1024

var (
	cfgMu          sync.RWMutex
	modelsDir      string // overrides EnvModelsDir when set via SetModelsDir
	onnxLibPath    string // overrides ONNXRUNTIME_SHARED_LIBRARY_PATH + auto-discovery (SetONNXLib)
	intraOpThreads int    // overrides EnvIntraOpThreads when above 0 (SetIntraOpThreads)
)

// SetModelsDir overrides the bundled-models directory (takes precedence over EnvModelsDir).
// Call it once at startup; passing "" clears the override and falls back to the env var.
func SetModelsDir(dir string) {
	cfgMu.Lock()
	modelsDir = dir
	cfgMu.Unlock()
}

// SetONNXLib overrides the ONNX Runtime shared-library path (takes precedence over the
// ONNXRUNTIME_SHARED_LIBRARY_PATH env var and auto-discovery). Pass "" to clear. Use this when
// the runtime is installed somewhere non-standard; otherwise it is found automatically.
func SetONNXLib(path string) {
	cfgMu.Lock()
	onnxLibPath = path
	cfgMu.Unlock()
}

// SetIntraOpThreads caps the CPU threads of every face session at n (takes precedence over
// EnvIntraOpThreads). Pass 0, or less, to clear the override and fall back to the env var. The
// pipeline is one per process and reads the cap when it loads, so call this at startup, before
// the first [Available] or Analyze call: a later call does not change a loaded pipeline.
func SetIntraOpThreads(n int) {
	if n < 0 {
		n = 0
	}
	cfgMu.Lock()
	intraOpThreads = n
	cfgMu.Unlock()
}

// IntraOpThreads returns the SetIntraOpThreads override, or 0 when none is set.
func IntraOpThreads() int {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return intraOpThreads
}

// resolveIntraOpThreads returns the thread cap for the face sessions: the SetIntraOpThreads
// override if set, else EnvIntraOpThreads, else 0, which leaves the runtime's default. A value
// that is not a whole number from 0 to maxIntraOpThreads is an error, not a silent default: a
// host that asked for a cap and did not get one would oversubscribe its cores unnoticed.
func resolveIntraOpThreads() (int, error) {
	if n := IntraOpThreads(); n > 0 {
		if n > maxIntraOpThreads {
			return 0, fmt.Errorf("intra-op threads %d is above %d", n, maxIntraOpThreads)
		}
		return n, nil
	}
	v := strings.TrimSpace(os.Getenv(EnvIntraOpThreads))
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > maxIntraOpThreads {
		return 0, fmt.Errorf("%s=%q is not a whole number from 0 to %d", EnvIntraOpThreads, v, maxIntraOpThreads)
	}
	return n, nil
}

// PipelineConfig says how [NewPipeline] loads one pipeline. The zero value loads what the
// package-level functions load.
type PipelineConfig struct {
	// ModelsDir is the directory the models are read from. Empty means the SetModelsDir
	// override, else EnvModelsDir.
	ModelsDir string

	// IntraOpThreads caps the CPU threads of each session of this pipeline: a whole number
	// from 1 to 1024. 0 means the SetIntraOpThreads override, else EnvIntraOpThreads, else
	// the runtime's default. Any other value stops the pipeline loading.
	IntraOpThreads int

	// DetectOnly leaves the embedder unloaded, with the memory it would take. The pipeline
	// then detects and aligns only: a call that asks for embeddings returns ErrNoEmbedder.
	DetectOnly bool
}

// threads returns the thread cap of a pipeline loaded from c: the config's own when it has
// one, else the one the package-level settings give, 0 being the runtime's default. A value
// that cannot be a cap is an error, found before the runtime or a model file is touched.
func (c PipelineConfig) threads() (int, error) {
	if c.IntraOpThreads < 0 || c.IntraOpThreads > maxIntraOpThreads {
		return 0, fmt.Errorf("face: PipelineConfig.IntraOpThreads %d is not a whole number from 0 to %d",
			c.IntraOpThreads, maxIntraOpThreads)
	}
	if c.IntraOpThreads > 0 {
		return c.IntraOpThreads, nil
	}
	n, err := resolveIntraOpThreads()
	if err != nil {
		return 0, fmt.Errorf("face: %w", err)
	}
	return n, nil
}

// ModelsDir returns the SetModelsDir override, or "" when none is set. A caller that sets the
// override for one attempt can read it first and put it back.
func ModelsDir() string {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return modelsDir
}

// ONNXLib returns the SetONNXLib override, or "" when none is set.
func ONNXLib() string {
	return onnxLibOverridePath()
}

// onnxLibOverridePath returns the SetONNXLib override (passed to onnxrt.Init in with_onnx builds).
func onnxLibOverridePath() string {
	cfgMu.RLock()
	p := onnxLibPath
	cfgMu.RUnlock()
	return p
}

// resolveModelsDir returns the configured models directory: the SetModelsDir override if
// set, else EnvModelsDir, else "" (which makes the models unavailable → Capable()==false).
func resolveModelsDir() string {
	cfgMu.RLock()
	d := modelsDir
	cfgMu.RUnlock()
	if d != "" {
		return d
	}
	return os.Getenv(EnvModelsDir)
}

// ModelSpec describes one bundled ONNX model: its filename within the models directory, the
// SHA-256 it must hash to (lower-case hex — exiftool-style pin/verify), the ONNX I/O tensor
// names, the square input dimension, and how to turn an image into the input tensor.
type ModelSpec struct {
	Filename   string
	SHA256     string // pinned; verified on load. "" disables verification (tests only).
	InputName  string
	OutputName string
	InputSize  int

	// MaxDet selects the detector output layout. >0 ⇒ an end-to-end-NMS export with output
	// [1, MaxDet, nmsDetAttrs] (parseYOLOv8FaceNMSOutput). 0 ⇒ the raw transposed
	// [1, 4+1+5*kptDim, numPreds] layout (parseYOLOv8FaceOutput + faceNMS).
	MaxDet int

	// Preprocessing (applied per pixel, per channel): out = (channel*255-scaled? see below).
	// SwapRB feeds B,G,R instead of R,G,B. Scale multiplies the 0–255 value; Mean is
	// subtracted after scaling. Detector default = RGB,1/255,0 (→[0,1], matches YOLOv8);
	// SFace default = RGB,1,0 (→[0,255]).
	SwapRB bool
	Scale  float64
	Mean   [3]float64
}

// DefaultDetectSpec / DefaultEmbedSpec are the standard YOLOv8-face + SFace specifications.
// The integration test (//go:build with_onnx) is the source of truth: it loads the real
// models and fails loudly if the I/O here is wrong. See scripts/fetch-face-models.sh.
//
// The default detector is akanametov/yolo-face v1.0.0 yolov8n-face.onnx (AGPL-3.0): an
// Ultralytics 8.3.241 YOLOv8n-pose model trained on WIDERFace, exported with end-to-end NMS.
// Verified by ONNX metadata/graph inspection: task=pose, kpt_shape=[5,3], names={0:'face'},
// input images[1,3,640,640], output output0[1,300,21] → MaxDet=300, nmsDetAttrs=21. The
// detector is swappable behind this API for a raw-output export (MaxDet=0) or YuNet (MIT),
// with the same Face contract and no downstream change.
var (
	DefaultDetectSpec = ModelSpec{
		Filename:   "yolov8n-face.onnx",
		SHA256:     "06b941fd5792be624ad18f2df9ede0a021c4df165dd418204d978c20fd555928",
		InputName:  "images",
		OutputName: "output0",
		InputSize:  640,
		MaxDet:     300,         // end-to-end-NMS export
		Scale:      1.0 / 255.0, // YOLOv8 expects RGB in [0,1]
	}
	// SFace, OpenCV-Zoo face_recognition_sface_2021dec.onnx (Apache-2.0). Verified by ONNX
	// graph inspection: input "data" [1,3,112,112], output "fc1" [1,128].
	DefaultEmbedSpec = ModelSpec{
		Filename:   "sface.onnx",
		SHA256:     "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79",
		InputName:  "data",
		OutputName: "fc1",
		InputSize:  alignSize, // 112
		Scale:      1.0,       // SFace expects RGB in [0,255]
	}
)

// DefaultVisibilitySpec is the face-region visibility (portrait multiclass segmentation)
// model: MediaPipe Multiclass Segmentation (Google, Apache-2.0 per its model card),
// converted from the published TFLite to ONNX with an NCHW input (see
// scripts/convert-visibility-model.sh for the reproducible recipe + provenance). Verified
// by ONNX graph inspection: input input_29 [1,3,256,256], output Identity [1,256,256,6]
// (spatial-last LOGITS — argmax needs no activation), classes background/hair/body-skin/
// face-skin/clothes/other. Expects RGB in [0,1]. OPTIONAL: hosts that don't bundle it keep
// full detect/embed capability; only AssessFaceVisibility needs it.
var DefaultVisibilitySpec = ModelSpec{
	Filename:   "selfie_multiclass_256x256.onnx",
	SHA256:     "5b9a144822d3bf829eca6317084d383864e803bb0cc9dec914ba18bbfcaf4dba",
	InputName:  "input_29",
	OutputName: "Identity",
	InputSize:  256,
	Scale:      1.0 / 255.0,
}

// DefaultExpressionMeshSpec / DefaultExpressionBlendshapesSpec are the facial-expression
// cascade: MediaPipe Face Landmarker's dense-landmark model + blendshape model (Google,
// Apache-2.0 per the FaceMesh V2 and Blendshape V2 model cards), converted from the
// published TFLite (float16 — the only precision Google ships) to ONNX; see
// scripts/convert-expression-models.sh for the recipe, provenance, and the
// equivalence-not-bytes reproducibility note. Verified by ONNX graph inspection + numeric
// parity against the TFLite source:
//
//	face_landmarks_detector.onnx  input_12 [1,3,256,256] RGB in [0,1] →
//	    Identity [1,1,1,1434] (478×(x,y,z), crop-pixel space) ·
//	    Identity_1 [1,1,1,1] (face-presence LOGIT) · (a third, unused output is not bound)
//	face_blendshapes.onnx  serving_default_input_points:0 [1,146,2] (landmark points; the
//	    model normalises scale/rotation/translation internally) →
//	    StatefulPartitionedCall:0 [52] (coefficients in [0,1])
//
// OPTIONAL: hosts that don't bundle them keep full detect/embed(/visibility) capability;
// only AssessFaceExpression needs them.
var (
	DefaultExpressionMeshSpec = ModelSpec{
		Filename:   "face_landmarks_detector.onnx",
		SHA256:     "3e824fb93ac4cc39a0cf3b448008311988f6b8dc3e8ecd8665a1daa1303ff635",
		InputName:  "input_12",
		OutputName: "Identity",
		InputSize:  256,
		Scale:      1.0 / 255.0,
	}
	DefaultExpressionBlendshapesSpec = ModelSpec{
		Filename:   "face_blendshapes.onnx",
		SHA256:     "f6bd15b960a55057dbbf05bb2f32d757c67e651b15c9c13d4d5d744ca03dd3aa",
		InputName:  "serving_default_input_points:0",
		OutputName: "StatefulPartitionedCall:0",
		// Not an image model — its input is a [1,146,2] landmark tensor, so InputSize,
		// Scale and the other preprocessing fields do not apply.
	}
)

// CheckExpressionModels reports whether the OPTIONAL expression models are both present in
// dir and match their pins. Deliberately separate from CheckModels (the CheckVisibilityModel
// stance): a bundle without them is still a fully capable detect/embed installation.
func CheckExpressionModels(dir string) error {
	for _, spec := range []ModelSpec{DefaultExpressionMeshSpec, DefaultExpressionBlendshapesSpec} {
		if _, err := loadVerified(dir, spec); err != nil {
			return err
		}
	}
	return nil
}

// CheckVisibilityModel reports whether the OPTIONAL visibility model is present in dir and
// matches its pin. Deliberately separate from CheckModels: a bundle without it is still a
// fully capable detect/embed installation.
func CheckVisibilityModel(dir string) error {
	_, err := loadVerified(dir, DefaultVisibilitySpec)
	return err
}

// CheckModels reports whether both bundled face models are present in dir and match their
// pinned SHA-256. It is pure file IO (no ONNX runtime), so `mediamolder face-setup` can
// validate the models even in a binary built without the with_onnx tag. nil ⇒ both are ready;
// otherwise the error names the missing or mismatched model.
func CheckModels(dir string) error {
	for _, spec := range []ModelSpec{DefaultDetectSpec, DefaultEmbedSpec} {
		if _, err := loadVerified(dir, spec); err != nil {
			return err
		}
	}
	return nil
}

// loadVerified reads spec.Filename from dir and returns its bytes only if the content hashes
// to spec.SHA256 (when pinned). A mismatch is a hard error — a tampered or wrong model never
// loads. With an empty dir or SHA256, it behaves predictably (missing dir → not-found error;
// empty SHA256 → skip verification, used only by unit tests).
func loadVerified(dir string, spec ModelSpec) ([]byte, error) {
	if dir == "" {
		return nil, fmt.Errorf("face: no models directory configured (set %s or call SetModelsDir)", EnvModelsDir)
	}
	path := filepath.Join(dir, spec.Filename)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("face: read model: %w", err)
	}
	if spec.SHA256 != "" {
		sum := sha256.Sum256(data)
		got := hex.EncodeToString(sum[:])
		if !strings.EqualFold(got, spec.SHA256) {
			return nil, fmt.Errorf("face: model %s SHA-256 mismatch: got %s, want %s", spec.Filename, got, spec.SHA256)
		}
	}
	return data, nil
}

// inputTensor converts an image to a [1,3,H,W] NCHW float32 tensor per the spec's
// preprocessing (channel order, scale, mean). The image must already be spec.InputSize²
// (the detector letterboxes upstream; the embedder is fed an aligned 112×112 crop), so this
// does no resizing — it samples pixel-for-pixel and is fully deterministic.
func inputTensor(img *image.RGBA, spec ModelSpec) []float32 {
	n := spec.InputSize
	plane := n * n
	out := make([]float32, 3*plane)
	scale := spec.Scale
	if scale == 0 {
		scale = 1
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			c := img.RGBAAt(x, y)
			ch0, ch1, ch2 := float64(c.R), float64(c.G), float64(c.B)
			if spec.SwapRB {
				ch0, ch2 = ch2, ch0
			}
			off := y*n + x
			out[off] = float32(ch0*scale - spec.Mean[0])
			out[plane+off] = float32(ch1*scale - spec.Mean[1])
			out[2*plane+off] = float32(ch2*scale - spec.Mean[2])
		}
	}
	return out
}
