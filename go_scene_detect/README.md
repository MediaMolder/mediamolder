# Go Port of PySceneDetect

This package is a direct Go port of **[PySceneDetect](https://github.com/Breakthrough/PySceneDetect)**
by **Brandon Castellano**, licensed under the BSD 3-Clause License.

> PySceneDetect: Python-Based Video Scene Detector  
> Site: https://scenedetect.com  
> Docs: https://scenedetect.com/docs/  
> GitHub: https://github.com/Breakthrough/PySceneDetect  
> Copyright (C) 2014 Brandon Castellano. All rights reserved.  
> License: https://github.com/Breakthrough/PySceneDetect/blob/main/LICENSE

To match PySceneDetect's output, `internal/` also reproduces arithmetic from
**OpenCV** and **KleidiCV** (both Apache License 2.0) and from OpenCV's **Carotene**
(3-clause BSD). [NOTICE](NOTICE) lists the derived files and their copyright notices;
[LICENSE-APACHE-2.0](LICENSE-APACHE-2.0) is the Apache licence text.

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
| `cv2.resize(INTER_LINEAR)` | `ResizeLinear`, `ResizeLinearKernel` | 11-bit weights; an exact 2× reduction is a 2×2 box |
| `cv2.resize(INTER_AREA)` | `ResizeArea`, `ResizeAreaFused` | integer and fractional box filters |
| `cv2.Canny`, `cv2.dilate` | `Canny`, `Dilate` | L1 gradient, transitive hysteresis |
| `cv2.calcHist`, `normalize`, `compareHist` | `CalcHist`, `CompareHistCorrel` | |
| `cv2.dct` | `DCT2D` | same transform, computed in float64 |

**OpenCV differs between builds.** Its AArch64 builds hand some work to Arm libraries
with their own rounding, so PySceneDetect gives slightly different scores on ARM and on
x86-64, and on ARM between OpenCV 5.0 and 5.1. The package matches x86-64 by default.
To match PySceneDetect on an AArch64 build, call `SetOpenCVBuild` on the `SceneManager`,
which passes it to its detectors, or on a detector used on its own:

| `OpenCVBuild` | CLI `--opencv-build` | Matches |
|---------------|----------------------|---------|
| `OpenCVGeneric` (default) | `generic` | x86-64 builds of OpenCV 5.0 and 5.1 |
| `OpenCV50ARM64` | `arm64-5.0` | AArch64 builds of OpenCV 5.0 |
| `OpenCV51ARM64` | `arm64-5.1` | AArch64 builds of OpenCV 5.1 |

The AArch64 builds differ from x86-64 in three operations:

| Operation | x86-64 | AArch64 |
|-----------|--------|---------|
| BGR → HSV saturation | OpenCV's tables | Carotene: one level away for 6,582 of 16,777,216 colours |
| Bilinear downscale of a frame whose width shrinks by up to 3× (257 to 767 pixels wide in landscape) | 11-bit weights, columns then rows | 5.0: KleidiCV 26.03, 8-bit weights, rows then columns. 5.1: KleidiCV 26.09, 15-bit weights, columns then rows; an exact 2× reduction is a 2×2 box again |
| Area resize in the hash detector | plain float32 sums | the last four columns use fused multiply-add |

A frame that shrinks by more than 3×, which includes 720p and 1080p, is downscaled
the same way on every build.

**Minimum lengths.** `min_scene_len` and `min_out_length` take an `int` (frames), a
`float64` (seconds), or a string (`"15"`, `"0.6s"`, `"00:00:00.600"`). A length in
seconds is compared as elapsed time, as PySceneDetect does for video positions; it is
not rounded to a frame count.

**Downscaling.** `SceneManager` shrinks frames like PySceneDetect: the factor is
`max(width, height) / 256` as a float, each dimension is rounded, and the resize is
`INTER_LINEAR`. A 1920 × 1080 frame becomes 256 × 144.

### What is verified

- `detectors/reference_test.go` compares the package with PySceneDetect 0.7.3 on three
  OpenCV builds, using results recorded by `testdata/reference/gen_reference.py`:
  5.0.0 on x86-64, 5.0.0 on AArch64 and 5.1.0 on AArch64. Three synthetic clips run
  through 17 detector configurations each: every cut list is identical and every
  per-frame metric agrees to 1e-9, apart from the hash case under Known limits. Each
  reference file also holds checksums of `cv2.resize` on 51 noise images, covering the
  downscale paths and the hash detector's area resize; all match. OpenCV 5.1.0 on
  x86-64 gave the same output as 5.0.0, byte for byte, so it has no file of its own.
- The colour conversions are checked over all 16,777,216 colours.
- The detector state machines have a regression test for each behaviour that used to
  differ from PySceneDetect (`detectors/parity_test.go`).

To check another OpenCV build, run `gen_reference.py` there (its header has the
commands) and drop the file it writes into `testdata/reference/`.

### Known limits

- **Hash of a flat frame.** A hash bit is a DCT coefficient compared with the median.
  On a frame of one colour every coefficient but the first is zero in exact arithmetic,
  so the bits are rounding noise, and `cv2.dct` is not the same code in every OpenCV
  build (x86-64 wheels use Intel IPP). `DCT2D` computes the transform in float64 and
  gives its own bits for such frames. In the reference clips this changes `hash_dist`
  on the frames next to a flat frame and no cut.
- **Enlarging on OpenCV 5.1 AArch64.** KleidiCV 26.09 also enlarges images. Only
  reductions are ported, which is all `SceneManager` does.
- **Other AArch64 builds are unchecked.** The AArch64 reference comes from the macOS
  wheels on a CPU with NEON only. KleidiCV runs different code on CPUs with SVE2 or
  SME, which may place a few columns differently when the downscaled width is not
  256 (portrait video). AArch64 builds of OpenCV 4 are not covered either. A build made with another compiler may fuse different
  float32 sums in the area resize.
- `SceneManager` has no interpolation setting; it always uses `INTER_LINEAR`,
  PySceneDetect's default.

## Package layout

```
go_scene_detect/
  LICENSE                 BSD 3-Clause (verbatim from upstream)
  LICENSE-APACHE-2.0      Apache License 2.0, for the code derived from OpenCV and KleidiCV
  NOTICE                  Third-party code in internal/ and its copyright notices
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
  opencv_build.go         OpenCVBuild — which OpenCV build's arithmetic to reproduce
  testdata/reference/     PySceneDetect reference results and gen_reference.py, which makes them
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
