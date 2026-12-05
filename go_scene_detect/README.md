# Go Port of PySceneDetect

This package is a direct Go port of **[PySceneDetect](https://github.com/Breakthrough/PySceneDetect)**
by **Brandon Castellano**, licensed under the BSD 3-Clause License.

> PySceneDetect: Python-Based Video Scene Detector  
> Site: https://scenedetect.com  
> Docs: https://scenedetect.com/docs/  
> GitHub: https://github.com/Breakthrough/PySceneDetect  
> Copyright (C) 2014 Brandon Castellano. All rights reserved.  
> License: https://github.com/Breakthrough/PySceneDetect/blob/main/LICENSE

---

## What this is

Every algorithm, data structure, and default parameter in this package is ported directly
from PySceneDetect. The Python source code is the authoritative reference; the Go port
aims to produce identical scene boundaries for the same input video and detector settings.
The author of PySceneDetect asked us to call our port "GoSceneDetect".

The port tracks PySceneDetect `main` at commit `d072c945` (59 commits after v0.7.3).

## Matching PySceneDetect

PySceneDetect's scores come out of OpenCV, so matching it means matching OpenCV's
8-bit arithmetic, not the textbook formulas. `internal/` ports the OpenCV 5.0 code
paths the detectors use:

| PySceneDetect call | Port | Notes |
|--------------------|------|-------|
| `cv2.cvtColor(BGR2HSV)` | `BGRToHSVPlanes` | integer division tables, 12-bit |
| `cv2.cvtColor(BGR2YUV)` Y | `BGRToLuma` | 14-bit fixed point |
| `cv2.cvtColor(BGR2GRAY)` | `BGRToGray` | 15-bit fixed point |
| `cv2.resize(INTER_LINEAR)` | `ResizeLinear` | 11-bit weights; an exact 2× reduction is a 2×2 box |
| `cv2.resize(INTER_AREA)` | `ResizeArea` | integer and fractional box filters |
| `cv2.Canny`, `cv2.dilate` | `Canny`, `Dilate` | L1 gradient, transitive hysteresis |
| `cv2.calcHist`, `normalize`, `compareHist` | `CalcHist`, `CompareHistCorrel` | |
| `cv2.dct` | `DCT2D` | same transform, computed in float64 |

**OpenCV differs between architectures.** AArch64 builds of OpenCV convert BGR to HSV
through the Carotene HAL, whose saturation is one level away from the x86-64 result for
6,582 of the 16,777,216 colours. PySceneDetect therefore gives slightly different
`delta_sat` on the two. The detectors match x86-64 by default; call
`SetHSVKernel(detectors.HSVCarotene)` on a `ContentDetector` or `AdaptiveDetector` to
match PySceneDetect running on AArch64.

**Minimum lengths.** `min_scene_len` and `min_out_length` take an `int` (frames), a
`float64` (seconds), or a string (`"15"`, `"0.6s"`, `"00:00:00.600"`). A length in
seconds is compared as elapsed time, as PySceneDetect does for video positions; it is
not rounded to a frame count.

**Downscaling.** `SceneManager` shrinks frames like PySceneDetect: the factor is
`max(width, height) / 256` as a float, each dimension is rounded, and the resize is
`INTER_LINEAR`. A 1920 × 1080 frame becomes 256 × 144.

### What is verified

- The colour conversions are checked over all 16,777,216 colours. The test reproduces
  the mismatch counts an audit measured between the old floating-point formulas and
  OpenCV 5.0.0, which ties the integer code to real OpenCV output.
- The detector state machines have a regression test for each behaviour that used to
  differ from PySceneDetect (`detectors/parity_test.go`).
- `detectors/reference_test.go` compares cut lists and per-frame metrics with the real
  PySceneDetect on identical frames. It needs a reference file made by
  `testdata/reference/gen_reference.py`, and is skipped until one exists.

### Known limits

- The resize, Canny and histogram ports follow the OpenCV source but have not yet been
  run against OpenCV; the reference test above is what will confirm them.
- `cv2.dct` works in float32 with its own FFT; `DCT2D` computes the same transform in
  float64. A hash bit can differ where a coefficient equals the median to within
  rounding, which mostly means frames of one flat colour.
- Fractional `INTER_AREA` accumulates in float32. The port never fuses a multiply and
  add; OpenCV builds that do (AArch64) can round a pixel differently.
- `SceneManager` has no interpolation setting; it always uses `INTER_LINEAR`,
  PySceneDetect's default.

## Package layout

```
go_scene_detect/
  LICENSE                 BSD 3-Clause (verbatim from upstream)
  README.md               This file
  doc.go                  Package godoc
  common.go               Scene, SceneList, CutList, CropRegion, Interpolation, FrameData
  frame_timecode.go       FrameTimecode — frame-accurate timestamp (from common.py)
  scene_detector.go       SceneDetector interface + FlashFilter (from detector.py)
  stats_manager.go        StatsManager — per-frame metric store (from stats_manager.py)
  detectors/              ContentDetector, AdaptiveDetector, ThresholdDetector,
                          HashDetector, HistogramDetector (Phases 3–6)
  min_length.go           MinLength — min_scene_len / min_out_length values
  internal/               OpenCV-compatible image math: colour conversion, resize,
                          Canny, histogram, DCT (pure Go)
  testdata/reference/     gen_reference.py — makes PySceneDetect reference results
  processors/             processors.Processor wrappers for use in MediaMolder graphs (Phase 7)
  cmd/                    `mediamolder go-scene-detect` CLI subcommand (Phase 7)
```

## Usage in MediaMolder

Scene detection via this package is exposed through:

1. **Graph processor nodes** — add a `scene_change_content` (or `scene_change_adaptive`,
   `scene_change_threshold`, etc.) node to a pipeline JSON config.
2. **CLI** — `mediamolder go-scene-detect --detector content input.mp4`

Both surfaces credit PySceneDetect in their help text and output metadata.

## Correspondence to Python source

| Go file                | Python source file                          | Copyright year |
|------------------------|---------------------------------------------|----------------|
| `frame_timecode.go`    | `scenedetect/common.py`                     | 2025           |
| `common.go`            | `scenedetect/common.py`                     | 2025           |
| `scene_detector.go`    | `scenedetect/detector.py`                   | 2025           |
| `stats_manager.go`     | `scenedetect/stats_manager.py`              | 2018           |
| `detectors/content_*`  | `scenedetect/detectors/content_detector.py` | 2018           |
| `detectors/adaptive_*` | `scenedetect/detectors/adaptive_detector.py`| 2021           |
| `detectors/threshold_*`| `scenedetect/detectors/threshold_detector.py`| 2018          |
| `detectors/hash_*`     | `scenedetect/detectors/hash_detector.py`    | 2022           |
| `detectors/histogram_*`| `scenedetect/detectors/histogram_detector.py`| 2024          |

## Building

This package is pure Go and has no dependencies outside the standard library.

```sh
go test ./go_scene_detect/...
```
