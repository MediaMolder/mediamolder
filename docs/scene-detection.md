# Scene Detection

> Scene detection algorithms in MediaMolder are ported directly from
> **[PySceneDetect](https://github.com/Breakthrough/PySceneDetect)** by Brandon Castellano,
> licensed under the BSD 3-Clause License.
> See <https://scenedetect.com> for the upstream project.

MediaMolder ships seven scene-change detectors. The original `scene_change` processor uses
the same algorithm as FFmpeg's built-in `scdet` filter (fast, luma-only). The five
PySceneDetect processors are full ports of PySceneDetect v0.7's algorithms and accept the
same parameters as their Python counterparts. The seventh, `scene_change_mc`, is a
motion-compensated detector that additionally finds **dissolves and fades with
frame-accurate boundaries** — the others detect hard cuts only.

All processors run as [`go_processor`](go-processor-nodes.md) nodes directly inside the
media graph — no subprocess, no Python runtime, no inter-process overhead.

---

## Contents

- [Detector comparison](#detector-comparison)
- [The `scene_change` processor (scdet)](#the-scene_change-processor-scdet)
- [go-scene-detect processors](#go-scene-detect-processors)
  - [`scene_change_content`](#scene_change_content)
  - [`scene_change_adaptive`](#scene_change_adaptive)
  - [`scene_change_threshold`](#scene_change_threshold)
  - [`scene_change_hash`](#scene_change_hash)
  - [`scene_change_histogram`](#scene_change_histogram)
- [The motion-compensated detector (`scene_change_mc`)](#the-motion-compensated-detector-scene_change_mc)
- [Common parameters](#common-parameters)
- [Persisting events](#persisting-events)
- [CLI: `mediamolder go-scene-detect`](#cli-mediamolder-go-scene-detect)
- [Output format](#output-format)
- [Using detectors in the GUI](#using-detectors-in-the-gui)
- [Choosing a detector](#choosing-a-detector)

---

## Detector comparison

| Processor | Algorithm | Speed | Accuracy | Best for |
|-----------|-----------|-------|----------|----------|
| `scene_change` | MAFD / scdet (luma only) | ★★★★★ | ★★★ | Fast hard-cut detection; matches FFmpeg `scdet` output exactly |
| `scene_change_content` | Weighted HSV delta + optional Canny edges | ★★★★ | ★★★★★ | General-purpose; best accuracy on colour content |
| `scene_change_adaptive` | Rolling-window ratio over content scores | ★★★★ | ★★★★★ | High-motion clips, action sequences, fast pans |
| `scene_change_threshold` | Mean brightness threshold (fade detection) | ★★★★★ | ★★★ | Fades to/from black or white |
| `scene_change_hash` | Perceptual DCT hash, Hamming distance | ★★★★ | ★★★★ | Near-duplicate detection; robust to minor colour grading changes |
| `scene_change_histogram` | Y-channel histogram correlation | ★★★★★ | ★★★ | Fast secondary check; low memory, one histogram per frame |
| `scene_change_mc` | Motion-compensated lookahead (x264-style lowres inter/intra cost) + thumbnail linearity | ★★★ | ★★★★★ | Hard cuts, **dissolves and fades** with start/end bounds; sports and other fast-motion content |

---

## The `scene_change` processor (scdet)

The original MediaMolder scene-change processor uses the same algorithm as FFmpeg's
[`scdet`](https://ffmpeg.org/ffmpeg-filters.html#scdet) filter:

- Computes the **Mean Absolute Frame Difference** on the luma (Y) plane.
- Score: `min(mafd, |mafd − prev_mafd|)` — suppresses gradual pans while catching hard cuts.
- Reads the Y plane directly from YUV frames (zero copy, zero conversion).

| Param | Type | Default | Description |
|-------|------|---------|-------------|
| `threshold` | float64 | 10 | 0–100; min scdet score to trigger |
| `pts_threshold` | int64 | 0 | Min PTS gap to flag (0 = disabled) |

From Go, both may be any integer or float type. A `threshold` outside 0–100 or not a number fails Init, and so does a `pts_threshold` that is negative, fractional or not a number.

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change",
  "params": { "threshold": 10 }
}
```

---

## go-scene-detect processors

All five processors below are Go ports of the algorithms in
[PySceneDetect](https://github.com/Breakthrough/PySceneDetect) by Brandon Castellano
(tracking upstream `main` after v0.7.3).
Copyright (C) 2014–2025 Brandon Castellano. Licensed under the BSD 3-Clause License.

The detectors reproduce PySceneDetect's arithmetic, including OpenCV's 8-bit
colour conversion and resize, so that the same frames and settings give the
same cuts. See [Matching PySceneDetect](../go_scene_detect/README.md#matching-pyscenedetect)
for what is and is not verified.

**`min_scene_len` and `min_out_length`.** A whole number is a frame count
(`15`). A string is frames if it is all digits (`"15"`), otherwise a time
(`"0.6s"`, `"00:00:00.600"`). A fractional number is seconds (`0.6`). A time is
compared as elapsed time and is not rounded to frames first: `"0.5s"` at
25 fps needs 13 frames, not 12.

**Resolution.** These processors analyse each frame at the size it arrives.
PySceneDetect's `SceneManager` first shrinks frames so the larger dimension is
256 pixels; `mediamolder go-scene-detect` and the Go `SceneManager` do the
same. Scores from a processor node on full-size frames therefore differ from
PySceneDetect's defaults.

### `scene_change_content`

**Algorithm** — `scenedetect/detectors/content_detector.py`

1. Convert each decoded frame from BGR to HSV.
2. Split into hue (H), saturation (S), luma/value (L) planes.
3. Optionally compute Canny edges on the luma plane and dilate with a kernel.
4. Compute a weighted mean pixel distance across the four components
   (`delta_hue`, `delta_sat`, `delta_lum`, `delta_edges`) divided by the sum of
   absolute weights → `content_val`.
5. If `content_val ≥ threshold` → candidate cut.
6. Pass through the flash filter (merge or suppress adjacent cuts).

Default weights: `(hue=1, sat=1, lum=1, edges=0)`. Luma-only mode sets `(0, 0, 1, 0)`.

| Param | Type | Default | Description |
|-------|------|---------|-------------|
| `threshold` | float64 | 27.0 | Weighted HSV delta threshold. Lower = more sensitive. |
| `min_scene_len` | int / string | 15 | Minimum scene length: frames (`15`), seconds (`"0.6s"`), or timecode (`"00:00:00.600"`). Counted from the first frame. |
| `luma_only` | bool | false | Use luma-only weights `(0, 0, 1, 0)` |
| `filter_mode` | string | `"merge"` | `"merge"` collapses adjacent cuts; `"suppress"` drops short scenes |
| `kernel_size` | int | 0 | Canny dilation kernel edge length, odd and ≥ 3; 0 = auto-compute from frame size |
| `frame_rate` | float64 | 25.0 | Stream frame rate (used when `min_scene_len` is in time units) |

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change_content",
  "params": {
    "threshold": 27.0,
    "min_scene_len": "0.6s",
    "luma_only": false,
    "filter_mode": "merge"
  }
}
```

Event record on each detected cut:

```json
{
  "scene_change": true,
  "detector": "content",
  "frame_index": 1234,
  "timecode": "00:00:41.133",
  "pts": 3703200,
  "score": 42.7,
  "content_val": 42.7
}
```

---

### `scene_change_adaptive`

**Algorithm** — `scenedetect/detectors/adaptive_detector.py`

Two-pass wrapper around `scene_change_content`:

1. Compute `content_val` for each frame (same as `scene_change_content`).
2. Buffer the last `2 × window_width + 1` frames.
3. For the centre frame of the buffer, compute
   `adaptive_ratio = content_val[centre] / mean(content_val[others])`.
4. If `adaptive_ratio ≥ adaptive_threshold` AND `content_val ≥ min_content_val` AND
   minimum scene length has elapsed → emit cut at the centre frame.

Because the ratio is normalised by the rolling mean, gradual pans (where every frame
shows a similar delta) do not trigger cuts. Genuine scene boundaries spike the ratio.

The detector confirms a cut `window_width` frames after the centre frame of the
rolling window. MediaMolder compensates for that lookahead in the graph runtime:
metadata timestamps, segment cut signals, and encoder IDR requests are applied
to the centre/cut frame, not the later confirmation frame.

| Param | Type | Default | Description |
|-------|------|---------|-------------|
| `threshold` | float64 | 3.0 | Adaptive ratio threshold. Lower = more sensitive. |
| `min_scene_len` | int / string | 15 | Minimum scene length |
| `window_width` | int | 2 | Half-width of the rolling window (full window = `2w+1` frames) |
| `min_content_val` | float64 | 15.0 | Minimum raw content score required for a cut |
| `luma_only` | bool | false | Use luma-only weights for the underlying content score |
| `frame_rate` | float64 | 25.0 | Stream frame rate |

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change_adaptive",
  "params": {
    "threshold": 3.0,
    "min_scene_len": "0.6s",
    "window_width": 2,
    "min_content_val": 15.0
  }
}
```

Event record on each detected cut:

```json
{
  "scene_change": true,
  "detector": "adaptive",
  "frame_index": 1234,
  "timecode": "00:00:41.133",
  "pts": 3703200,
  "score": 12.5,
  "adaptive_ratio": 12.5,
  "content_val": 42.7
}
```

---

### `scene_change_threshold`

**Algorithm** — `scenedetect/detectors/threshold_detector.py`

Detects fades to/from black (or white) by tracking the mean brightness of each frame:

1. Compute `frame_avg = mean(all pixels in frame)` (mean of B, G, R channels).
2. Track transitions between "above threshold" (fade-in) and "below threshold"
   (fade-out) states.
3. A cut is emitted when transitioning back from fade-out to fade-in.
4. `fade_bias` skews the cut timestamp toward the fade-out end (−1.0) or fade-in
   end (+1.0); 0.0 = midpoint.
5. `method: "ceiling"` inverts the logic for fades to/from white.
6. A fade-out shorter than `min_out_length` is ignored.

The cut position is `fade_out + round(duration × (1 + fade_bias) / 2)` in
frames, where a half rounds to the even number: a 5-frame fade with no bias is
cut 2 frames in.

| Param | Type | Default | Description |
|-------|------|---------|-------------|
| `threshold` | float64 | 12.0 | Average pixel brightness threshold (0–255). Default detects fades to black. Any fractional part is discarded. |
| `min_scene_len` | int / string | 15 | Minimum scene length |
| `method` | string | `"floor"` | `"floor"` = fade to black (`avg < threshold`); `"ceiling"` = fade to white (`avg ≥ threshold`) |
| `fade_bias` | float64 | 0.0 | Cut position: −1.0 = fade-out start, +1.0 = fade-in start, 0.0 = midpoint |
| `min_out_length` | int / string | 0 | Minimum time faded out before a cut is added, in the same forms as `min_scene_len`. 0 = any length. |
| `add_final_scene` | bool | false | Emit a cut at the last fade-out when the video ends faded out (not surfaced by the processor node; see the Go API) |
| `frame_rate` | float64 | 25.0 | Stream frame rate |

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change_threshold",
  "params": {
    "threshold": 12.0,
    "method": "floor",
    "fade_bias": 0.0
  }
}
```

Event record on each detected cut:

```json
{
  "scene_change": true,
  "detector": "threshold",
  "frame_index": 1234,
  "timecode": "00:00:41.133",
  "pts": 3703200,
  "score": 8.3,
  "frame_avg": 8.3,
  "fade_type": "fade_out"
}
```

---

### `scene_change_hash`

**Algorithm** — `scenedetect/detectors/hash_detector.py`

Perceptual hashing via DCT (similar to pHash):

1. Convert frame to grayscale.
2. Resize to `(size × lowpass) × (size × lowpass)` — default 16 × 16.
3. Normalise pixel values to [0, 1].
4. Compute 2-D DCT of the resized image.
5. Keep only the top-left `size × size` block of DCT coefficients (low frequencies).
6. Binarise using the median of the low-frequency block.
7. Compare to previous frame's hash using Hamming distance / `size²`.
8. If normalised Hamming distance ≥ `threshold` → cut.

| Param | Type | Default | Description |
|-------|------|---------|-------------|
| `threshold` | float64 | 0.35 | Normalised Hamming distance threshold (0–1). |
| `min_scene_len` | int / string | 15 | Minimum scene length |
| `size` | int | 8 | DCT low-frequency block edge length. Larger = more bits, slower. |
| `lowpass` | int | 2 | Resize multiplier. Input to DCT is `(size × lowpass)²` pixels. |
| `frame_rate` | float64 | 25.0 | Stream frame rate |

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change_hash",
  "params": {
    "threshold": 0.35,
    "size": 8,
    "lowpass": 2
  }
}
```

Event record on each detected cut:

```json
{
  "scene_change": true,
  "detector": "hash",
  "frame_index": 1234,
  "timecode": "00:00:41.133",
  "pts": 3703200,
  "score": 0.42,
  "hash_dist": 0.42
}
```

---

### `scene_change_histogram`

**Algorithm** — `scenedetect/detectors/histogram_detector.py`

Compares adjacent-frame luma histograms using the Pearson correlation coefficient:

1. Convert frame to YUV; extract Y (luma) channel.
2. Build a `bins`-bin histogram of Y, normalised to unit length.
3. Compare to the previous frame's histogram: `corr = Pearson(h1, h2)`.
   Two histograms with no variance compare as identical (`corr = 1`).
4. If `corr ≤ (1 − threshold)` → cut.

| Param | Type | Default | Description |
|-------|------|---------|-------------|
| `threshold` | float64 | 0.20 | Histogram divergence threshold (1 − Pearson correlation). |
| `min_scene_len` | int / string | 15 | Minimum scene length |
| `bins` | int | 128 | Number of histogram bins (must divide 256 evenly for best accuracy) |
| `frame_rate` | float64 | 25.0 | Stream frame rate |

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change_histogram",
  "params": {
    "threshold": 0.2,
    "bins": 128
  }
}
```

Event record on each detected cut:

```json
{
  "scene_change": true,
  "detector": "histogram",
  "frame_index": 1234,
  "timecode": "00:00:41.133",
  "pts": 3703200,
  "score": 0.08,
  "hist_diff": 0.95
}
```

---

## The motion-compensated detector (`scene_change_mc`)

Motion compensation is one element of inter-frame prediction, a technique
used by modern video encoders. Blocks of a current frame can be represented
(predicted) by a block of the same size in another frame, offset by some 
motion vector. This is the most efficient way to code video. A less efficient 
way is to use intra-frame prediction, which takes pixels from adjacent blocks 
above and to the left of the current block, copying them at some angle (down
and to the right) into the current block to form the prediction. The "cost"
of either method of prediction can be represented by the bits required to
encode the residual error (the block represented by subtracting the predicted
block from the block of source pixels we are trying to encode). When 2 frames
are similar, inter-prediction has a low cost. When 2 frames are not similar,
the inter / intra prediction cost goes up.

`scene_change_mc` is the only detector that finds **gradual transitions —
cross-dissolves and fades — with frame-accurate boundaries**, in addition to
hard cuts. The PySceneDetect detectors react to per-frame content deltas and
fire on cuts. Other types of scene transitions, such as a dissolve, are more
gradual, occurring over many frames with no single large delta, so they miss it.
`scene_change_mc` instead asks a motion-aware question:
*how well can frame *j* be predicted from an earlier frame?*

It runs an x264-style **lookahead** on a half-resolution copy of each frame:
it motion-compensates frame *j* from frame *j−1* and forms the
**inter/intra cost ratio** (how much better real prediction does than coding
the frame fresh). Camera and subject motion keep that ratio low; a scene
change makes prediction fail. Alongside it the detector keeps a tiny
**thumbnail** of every frame (a 32×18 grid of cell means). The two signals
together separate the things that make prediction fail: a **cut** (one
isolated failed frame), a **dissolve or fade** (the thumbnails travel in a
straight line from the old scene to the new one), a **wipe** (each part of
the picture changes once and stays changed), and **camera or subject motion**
(the thumbnails slide sideways or churn — not a transition).

The detector is batch-only: it accumulates the whole input and reports at the
end of the stream. With default settings it keeps no pictures, only the
thumbnail and a few numbers per frame — about 7 KB per frame at any input
resolution, so roughly 750 MB per hour of 30 fps video.

### What it detects

| Transition | How it is reported |
|------------|--------------------|
| Hard cut | `hard_cut` at the first frame of the new scene |
| Cut with one mixed frame (frame-rate-converted sources) | `dissolve` spanning the mixed frame |
| Dissolve / cross-fade, including "stepped" dissolves on repeated-frame content (30 fps material in a 60 fps stream) | `dissolve` from the last clean frame of the old scene to the first clean frame of the new one |
| Fade to / from black or white | `fade_out` / `fade_in` |
| Wipe | `dissolve` from the last clean frame of the old scene to the first clean frame of the new one |
| Graphic "stinger": wipe to a full-screen graphic, hold, wipe to the new scene | two `dissolve` spans, into the graphic and out of it: the held graphic is a scene. If it is held for less than `min_scene_len` the two merge into one span |
| Two hard cuts with a short shot between them | two `hard_cut` events, however short the shot |
| Hard cut a few frames after a dissolve, fade or wipe has ended | the gradual transition with its own end, then a `hard_cut` |
| Hard cut to a graphic or a dark frame, with a dissolve or fade starting a few frames later | one span that starts on the cut, typed as the gradual transition |
| Burst of flash frames between two scenes, where neither end stands as a cut by itself | one `dissolve` span from the first changed frame to the last |
| Long dissolves (seconds) with frame-accurate edges | `dissolve` — requires the [staged analysis](#staged-long-dissolve-analysis) |

Not detected: a cut or dissolve between two pictures so alike that the
previous frame still predicts the next one.

### Output

Every event states the scene change as two frame numbers (0-based):

- **`start_frame`** — the first frame of the new scene for a hard cut, or
  the first frame of the transition otherwise. A transition is a scene
  change that takes one or more frames to complete: a dissolve, fade or
  wipe.
- **`end_frame`** — the first clean frame of the new scene. For a hard cut
  it equals `start_frame`.

The transition itself is frames `start_frame` to `end_frame − 1`.

```json
{"scene_change": true, "detector": "mc", "transition_type": "dissolve",
 "start_frame": 60, "end_frame": 75,
 "frame_index": 59, "dissolve_frames": 17, "timecode": "00:00:02.360", "score": 0.93}
```

`frame_index`, `dissolve_frames` and `timecode` are the earlier form of the
same span and are kept for existing readers. For a hard cut `frame_index` is
`start_frame`. For a transition it is the last clean frame of the old scene,
one before `start_frame`, and `dissolve_frames` is the inclusive length from
there to `end_frame` (so a true *D*-frame blend reports `D + 2`). `timecode`
is the timecode of `frame_index`.

| `transition_type` | `start_frame` | `end_frame` | `frame_index` |
|---|---|---|---|
| `hard_cut` | first frame of the new scene | same frame | `start_frame` |
| `dissolve`, `fade_out`, `fade_in` | first frame of the transition | first clean frame of the new scene | `start_frame − 1` |

`score` is between 0 and 1. Every reported event has already passed the
detector's tests, so the score is not needed to accept one. For a hard cut
it is how far the frame stands out from the three frames on each side of
it: the rise of the lag-1 ratio above them. Between two shots that both
predict poorly the ratio does not rise, and the score is then the share of
the thumbnail step above the largest step among those frames, when that is
the larger of the two. For a dissolve found by the blend search it is one
minus the largest distance of a frame from the straight line, as a share of
the distance travelled; for a wipe it is the η defined under *Wipes and
stingers* below.

A fade-in is the ramp out of a black or white run, however the run was
entered: by a fade-out, by a cut to black, or by the start of the stream.
When no dissolve covers the ramp, the `fade_in` event bounds only its dark
part: `end_frame` is the first frame brighter than 32 (darker than 224 after
white). A stream that opens on a black run shorter than `min_scene_len`
starts inside the fade, and that run reports no fade-in. A run that was faded
into and is left without a ramp reports a `fade_in` with no measured end: it
carries `start_frame` (the first frame after the run) and no `end_frame`.

### Parameters

| Param | Type | Default | Description |
|-------|------|---------|-------------|
| `min_scene_len` | int / string | `15` | Minimum scene length: frames (`15`) or a duration (`"0.5s"`); a fractional number is seconds. A dissolve, fade or wipe closer than this to another transition merges with it into **one span**, from the last clean frame before the first one to the first clean frame after the last one — the material between them is treated as part of the transition, not as a scene. A hard cut is merged only with a gradual transition that follows it or contains it; the span then starts on the cut. Two hard cuts are both reported, however short the shot between them, and so is a hard cut that comes after a gradual transition has ended. |
| `dissolve_max_len` | int | `0` | Longest dissolve/fade searched, in frames. `0` = auto: 64 frames for the default analysis, half the longest prediction distance for the staged analysis. A value you set applies to both. |
| `fade_min_len` | int | `3` | Minimum ramp length for a fade to digital black/white. |
| `frame_rate` | float64 | `25.0` | Stream frame rate, for timecode generation. |
| `output_file` / `output_format` | string | — / `"jsonl"` | Write results (`jsonl`, `csv`, `timecodes`). |
| `cost_matrix_csv` | string | — | Debug: write the per-frame cost matrix (intra/luma/chroma/energy + per-distance inter/ratio, forward and reverse) to a CSV. |

The cut and dissolve rules have no tuning knobs: every test is relative to
the frames around it (a spike against its neighbours, a run against its
flanks), so there is no content-dependent threshold to set.

#### Staged long-dissolve analysis

Setting `coarse_prediction_distance` or `refined_prediction_distances` (or
`fullres_refine`) turns on the staged analysis, which measures long
dissolves' start and end to the frame by re-measuring candidate regions at
many prediction distances. It **retains every half-resolution frame until
the end of the stream** — about 4.5 MB per 1080p frame — so use it on short
clips or downscaled input. Its dissolves are merged with the default
analysis; hard cuts always come from the default analysis.

| Param | Type | Default | Description |
|-------|------|---------|-------------|
| `coarse_prediction_distance` | int \| []int | unset | Reference distance(s) measured for every frame in the staged first pass. A multi-scale set like `[30, 90]` localizes both short and long dissolves. Alias: `coarse_prediction_distances`. |
| `refined_prediction_distances` | []int | built-in menu | Menu of distances the refinement stage draws from near an estimated dissolve duration (e.g. `[5,15,30,45,60,75,90,105,120]`). |
| `threshold` | float64 | `0.50` | Score-surface peak threshold used to seed candidate regions. |
| `excess_threshold` | float64 | `0.15` | Minimum per-distance excess above baseline that counts as transition activity when seeding. |
| `agg_window` | int | `5` | Score-surface aggregation window (larger aids slow dissolves). |
| `dissolve_min_len` | int | `2` | Minimum measured blend length the staged analysis reports. |
| `prediction_failure_threshold` | float64 | `0.985` | Inter/intra ratio level (0–1, near 1.0) treated as full prediction failure — the plateau saturation level. Per-distance overrides via `prediction_failure_thresholds`. |
| `fullres_refine` | bool | `false` | Re-measure short/mid dissolve ends at full resolution via a windowed re-decode of `source_url` (sharper than the half-res lookahead on short blends). |
| `source_url` | string | — | Input path the detector re-opens when `fullres_refine` is on. |

`fade_threshold`, `fade_white_threshold` and `fade_max_len` are accepted for
compatibility and currently unused.

Default analysis:

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change_mc",
  "params": { "output_file": "/abs/path/scenes.jsonl" }
}
```

With the staged long-dissolve analysis:

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change_mc",
  "params": {
    "coarse_prediction_distance": [30, 90],
    "refined_prediction_distances": [1, 2, 3, 5, 15, 30, 45, 60, 75, 90, 105, 120],
    "dissolve_max_len": 150,
    "output_file": "/abs/path/scenes.jsonl"
  }
}
```

### How it works

The cost engine is a Go port of the x264 lowres lookahead (half-res SATD
motion estimation and intra cost); the `lookahead/` package is the engine and
`processors/scene_change_mc.go` the detector. Colour conversion, the
half-size picture and the frame costs are computed on all CPU cores, so each
core holds one full-size picture while it works: expect a graph that feeds it
1080p to peak at roughly 500–700 MB on ten cores.
As in x264, each block's motion search starts from the best of the median of
its neighbours' vectors, each neighbour's own vector and the zero vector, so
one wrong vector does not spread across the frame.

**Speed.** A frame goes through four stages, and each is held to the
numbers the one-pixel-at-a-time code gave, because every rule below is set
on those numbers:

| Stage, one 1080p frame | Default build | `with_x264asm` |
|---|---|---|
| Convert to BGR (libswscale) | 0.5 ms | 0.5 ms |
| Luma, thumbnail and chroma means | 0.5 ms | 0.5 ms |
| Half-size picture | 1.0 ms | 0.3 ms |
| Frame costs (intra and motion search) | 9 to 10 ms | 2.1 ms |
| Total | about 11 ms | about 3.4 ms |

CPU time on one core of an Apple M1 Pro, decoding aside; amd64 has not been
measured. The two middle stages were 4.2 ms before they were reworked, and
a run over 28 clips, decoding included, then took 16% less CPU time in the
default build and 32% less with the tag, with the same events and cost
matrix to the byte.

- **Luma and thumbnail.** `av.BGR24LumaGrid` reads the BGR picture once,
  sixteen pixels at a time (NEON on arm64, SSSE3 on x86-64 when the CPU has
  it, plain C otherwise), and gives the luma plane and the sums the
  thumbnail and chroma means are made from. It was 2.6 ms in Go.
- **Half-size picture.** In the default build it is filtered eight pixels
  to a 64-bit integer, in plain Go, so it runs alike on amd64 and arm64. It
  was 1.6 ms.
- **Frame costs.** Most of the time goes to the SATD, the transformed
  difference of two 8×8 blocks that every prediction and every
  motion-search position is scored with. The default build computes it four
  4×4 blocks at a time, one in each 16-bit quarter of a 64-bit integer, as
  x264's C reference does two at a time.

**x264's assembly (`with_x264asm`).** A build with the `with_x264asm` tag
runs the same search in C on x264's own kernels (the SATD, the DC, horizontal,
vertical and planar predictions, and the block copy), each in the assembly
x264 has for the CPU, and filters the half-size picture in C, sixteen pixels
at a time. The events and the cost matrix are the same as the default
build's, which the tests check block by block and plane by plane. The Go
engine stays the default.

The kernels are internal to x264, not part of its public interface, so the tag
needs a built x264 source tree beside the repository (`../x264`, holding
`libx264.a`), the one the static FFmpeg build links: the engine is compiled
against that tree's headers and linked with its static library. A system
`libx264` cannot stand in for it, and the tag is meant for the static FFmpeg
build, so that the binary holds one x264. See
[Build & packaging](build-and-packaging.md#example-run-scene_change_mc-on-x264s-assembly).
`lookahead.CostEngine` is `"x264"` in such a build and `"go"` otherwise,
which includes Windows and builds without cgo, where the tag has no effect.

Not everything comes from x264. The edge filter and the six angled
predictions of the intra search are the Go engine's own, in both builds: they
work in 8-bit arithmetic where x264 works in `int`, and the rules below are
set on the costs that gives.

**Why not a threshold on the ratio.** On sports footage the lag-1 ratio sits
anywhere from 0.05 to 0.6 in ordinary play and reaches 0.95 in a fast pan,
while a dissolve between two views of the same pitch may peak at 0.6. No
level separates transitions from motion, so every rule compares a frame with
its own neighbourhood.

**Hard cuts.** A cut is one frame the previous frame cannot predict, between
frames that predict each other: the ratio at the cut is at least 0.75 and at
least 0.30 above every frame within three frames on both sides. Repeated
frames (every other ratio near zero) do not disturb this. The thumbnail must
also move at that frame, at least 0.8 times as far as on any frame within
three: at a keyframe the encoder renews the fine detail of a dark shot, and
prediction fails although the picture has not changed. Variants cover a
cut with one mixed frame (the spike is two frames wide; a mixed frame that is
mostly the old scene may stay under 0.75 when its thumbnail lies between its
neighbours') and a cut into or out of a shot that is itself in fast motion.
There the ratio is isolated on the calm side only, which is also what motion
starting or stopping looks like. So the ratio must reach 0.90, the thumbnail
must jump at least 1.5 times as far as on any frame within three, and the
jump must not be a shift of the previous picture. A cut between two shots
that both predict poorly (dark, grainy or hand-held material holds the ratio
at 0.5 to 0.95) is isolated on neither side; it is reported when the ratio
reaches 0.95 and the thumbnail jumps twice as far as on any frame within
three. A jump of 1.3 times is enough when the picture's edges move with it:
the correlation between the thumbnail's luma gradients before and after the
frame must be 0.30 or less. Light flashing over a shot jumps as far as a
weak cut does, but it leaves the edges where they were (0.58 to 0.98 measured
on emergency lights, against 0.13 or less on cuts).

**Dissolves and fades.** Wherever the ratio rises above its local floor, the
detector searches for a pair of frames *A*, *B* between which the thumbnails
move in a straight line: every frame *M* in between satisfies
`thumb[M] ≈ (1−α)·thumb[A] + α·thumb[B]` with α rising from 0 to 1. A
pixel-wise blend does exactly this to any linear function of the picture;
motion fast enough to defeat motion estimation does not. A hypothesis must
also show that the endpoints differ, that the thumbnail moves faster and
prediction is worse inside than on the flanks, that the change covers the
frame (an overlay graphic fading in is a perfect blend of a small area), and
that the steps are not global translations (a pan test at whole-cell and
sub-cell shifts). The flanks are up to 12 frames on each side and stop at a
hard cut: the frames beyond a cut belong to another shot and are no measure
of this one. The first frame whose α is distinguishable from 0 and the
first indistinguishable from 1 give the reported bounds, where
"distinguishable" is half the blend's own per-frame step. When both shots
are moving only part of a blend is straight enough to pass; its ends are
then extended along the same line for as long as the thumbnail keeps
advancing and prediction keeps failing.

**Wipes and stingers.** A wipe replaces the picture area by area, so the
thumbnails do not move in a straight line — but every cell changes once,
when the wipe's edge crosses it, and then stays. Camera and subject motion do
the opposite: cells churn as content passes through and end up little changed
for all their movement. Where no blend is found the detector measures, for a
pair of frames *A*, *B*,
`η = Σ_cells |thumb[B] − thumb[A]| / Σ_cells Σ_frames |thumb[t] − thumb[t−1]|`
— the distance each cell ended up from where it started over the total
distance it moved. It is 1 for a clean wipe; broadcast wipes measure
0.7–0.95, pans and camera moves 0.1–0.3. A hypothesis at η ≥ 0.68 that also
passes the travel, flank, coverage and pan gates is a transition. The same
test catches a dissolve into a shot that is itself in fast motion, whose
movement bends the blend off the straight line. There the new shot's
thumbnail changes as fast as the transition does, so each flank is judged
on its own: the thumbnail must move faster inside than on the calm side,
and prediction must be worse inside than on the moving side — motion
estimation follows a moving shot, but not frames that mix two shots. A
wipe's bounds are then walked outward for as long as the picture is still
settling — each further step is confined to part of the picture and larger
than the movement of the frames beyond it — so a graphic that shrinks away
slowly is covered to its last frame, while camera movement next to the wipe
is not taken for part of it. A hypothesis at η of
0.50–0.68 — typical of an animated graphic's lead-in, but also of close-up
action — is kept only when it adjoins a transition that stands on its own,
and is merged into it. A stinger whose graphic is held is two transitions,
the wipe onto the graphic and the wipe off it, with the graphic as the scene
between them; one whose graphic never stops moving is a single transition.

**Changes inside one shot.** A door opening onto daylight, a torch sweeping
the lens or a figure crossing the frame can pass every gate above: the
thumbnail moves in a straight line, or cell by cell, faster than in the
frames around it. Such a change ends on the picture it started from, and a
transition does not. So the detector compares the clean frame before a
dissolve or wipe with the clean frame after it, by the same correlation of
luma gradients it uses for weak cuts, and drops the span at 0.50 or more.
The spans this removes measured 0.55 or more, real dissolves and wipes 0.44
or less. A change that also moves the edges, such as a camera move or a
flare across the lens, measures like a transition and is not caught. A
transition found in pieces is compared as one span, from the
first piece's start to the last one's end, because an early piece runs
between two frames that are both mostly the old scene. A fade is not
compared: black has no edges, so the test applies only when the frame with
less edge energy has at least a tenth of the other's. A dissolve between
two shots with the same framing, such as a locked-off time lapse, is
dropped by this test and not reported.

**Staged long-dissolve analysis.** When enabled: multi-scale coarse plateau
detection → region seeding → reference-distance ladder refinement →
ramp-foot cross-distance consensus → forward/reverse edge narrowing →
AC-energy and channel-mean witnesses.

---

## Common parameters

All five go-scene-detect processors share these parameters:

| Param | Type | Accepted forms | Description |
|-------|------|---------------|-------------|
| `min_scene_len` | int / float64 / string | `15`, `"0.6s"`, `"00:00:00.600"` | Minimum distance between cuts. Frames (int), seconds with `s` suffix, or `HH:MM:SS.mmm` timecode. |
| `frame_rate` | float64 | `25.0`, `29.97`, `23.976` | Stream frame rate used to interpret time-based `min_scene_len` values. The `mediamolder run` graph sets this automatically from the demuxed stream. |
| `output_file` | string | absolute path | Write cut events to this file. Format controlled by `output_format`. Leave unset to publish to the event bus only. |
| `output_format` | string | `"jsonl"` (default), `"csv"`, `"timecodes"` | Format written to `output_file`. `jsonl`: one JSON record per cut. `csv`: header row + one row per cut (Frame Index, Timecode, PTS, Score). `timecodes`: comma-separated cut timecodes, flushed at stream end. |

---

## Persisting events

Each detector emits an **event** on the event bus whenever it detects a cut.
Events carry the frame index, PTS, timecode, and a detector-specific score (see the
"Event record" blocks above). They are visible in the SSE stream at `/api/run/events`
and in the GUI **Observations** panel. Two mechanisms write events to disk:

### `output_file` param

Add `"output_file"` directly to the detector's `params`. Events are appended in
the format chosen by `"output_format"` (default `"jsonl"`).

| `output_format` | Writes |
|-----------------|--------|
| `"jsonl"` (default) | One JSON record per cut — same as the event bus record shown above |
| `"csv"` | Header row + one row per cut: `Frame Index,Timecode,PTS,Score` |
| `"timecodes"` | Comma-separated cut timecodes written in a single line at stream end |

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "scene_change_content",
  "params": {
    "output_file": "/tmp/cuts.jsonl",
    "threshold": 27.0
  }
}
```

CSV example:

```json
{
  "params": {
    "output_file": "/tmp/cuts.csv",
    "output_format": "csv",
    "threshold": 27.0
  }
}
```

Timecodes example (e.g. for FFmpeg chapter markers):

```json
{
  "params": {
    "output_file": "/tmp/cuts.txt",
    "output_format": "timecodes",
    "threshold": 27.0
  }
}
```

### `events` edge to `metadata_file_writer`

For graphs where you want to keep the detector node's params clean, or where you need
to fan out the same events to multiple sinks, add a `metadata_file_writer` node and
wire an **`events`** edge from the detector to it. The engine opens the file and routes
every cut event the detector emits into it without any video data passing through the
wire.

```json
{
  "nodes": [
    {
      "id": "detect",
      "type": "go_processor",
      "processor": "scene_change_content",
      "params": { "threshold": 27.0 }
    },
    {
      "id": "cut_log",
      "type": "go_processor",
      "processor": "metadata_file_writer",
      "params": { "output_file": "/tmp/cuts.jsonl" }
    }
  ],
  "edges": [
    { "from": "in0:v:0",       "to": "detect:default", "type": "video"  },
    { "from": "detect:default", "to": "out0:v",         "type": "video"  },
    { "from": "detect",         "to": "cut_log",        "type": "events" }
  ]
}
```

The `events` edge carries no video data and is independent of video routing.
`metadata_file_writer` here acts as a pure sink — it exposes no video handles and
requires only `output_file`. The `output_format` param is also accepted and applies
the same `jsonl` / `csv` / `timecodes` logic.

> **Note:** The CLI `--output` flag (see below) writes a _scene list_ — one record
> per complete scene with start/end frame and timecode — which is a different format
> from the per-cut event records written by `output_file` or `events` edges in a
> graph.

---

## CLI: `mediamolder go-scene-detect`

The `go-scene-detect` subcommand runs scene detection on a media file outside a full
graph, writing the detected scene list to stdout or a file.

```
mediamolder go-scene-detect [flags] <input>
```

**Scope — which detectors the CLI exposes.** The subcommand offers only the
**five PySceneDetect *streaming* detectors** (`content`, `adaptive`,
`threshold`, `hash`, `histogram`). These consume the video one frame at a time
and emit a flat **scene list** — contiguous scenes split at cut points — which
the [output formats](#output-format) below all encode. The two non-streaming
detectors are intentionally **not** CLI flags and run only inside the media
graph (or the GUI):

- **`scene_change` (scdet)** — a `go_processor`; wire it into a graph as
  shown in [The `scene_change` processor](#the-scene_change-processor-scdet).
- **`scene_change_mc`** — its result is **transition *intervals*** (dissolve
  start→end, fade-in/out bounds), which a flat cut-point scene list cannot
  represent, and it is **batch + multi-pass** (staged refinement, optional
  full-resolution re-decode of the source). Run it as a `go_processor` and
  collect results via its own `output_file` or an `events` edge — see
  [the motion-compensated detector](#the-motion-compensated-detector-scene_change_mc)
  and [Persisting events](#persisting-events).

| Flag | Default | Description |
|------|---------|-------------|
| `--detector` | `content` | `content`, `adaptive`, `threshold`, `hash`, `histogram` (PySceneDetect streaming detectors only — see Scope above) |
| `--threshold` | detector default | Override detector threshold (0 = use detector default) |
| `--luma-only` | false | `content` / `adaptive`: use luma channel only |
| `--min-scene-len` | `0.6s` | Minimum scene length (frames, seconds, or timecode) |
| `--output` | `-` (stdout) | Write scene list to file (`-` = stdout) |
| `--format` | `jsonl` | Output format: `jsonl`, `csv`, `timecodes` |
| `--stats` | _(none)_ | Write per-frame detector statistics to a CSV file |
| `--downscale` | `0` (auto) | Downscale factor: `0` = auto-compute from frame width, `1` = disabled, `N` = N× |
| `--opencv-build` | `generic` | Reproduce PySceneDetect on this OpenCV build: `generic` (x86-64), `arm64-5.0` or `arm64-5.1` (OpenCV 5.0 or 5.1 on AArch64). See [Matching PySceneDetect](../go_scene_detect/README.md#matching-pyscenedetect) |

### Examples

```sh
# Detect scenes with the default content detector.
mediamolder go-scene-detect input.mp4

# Use the adaptive detector with a custom threshold; write CSV.
mediamolder go-scene-detect --detector=adaptive --threshold=2.5 \
  --format=csv --output=scenes.csv input.mp4

# Fade/black detection; write only the cut timecodes.
mediamolder go-scene-detect --detector=threshold --threshold=15 \
  --format=timecodes input.mp4

# Write scene list to a JSONL file (default format is jsonl).
mediamolder go-scene-detect --output=scenes.jsonl input.mp4

# Write scene list as CSV.
mediamolder go-scene-detect --format=csv --output=scenes.csv input.mp4

# Perceptual hash detector; write JSONL scene list and per-frame stats.
mediamolder go-scene-detect --detector=hash --output=scenes.jsonl --stats=stats.csv input.mp4

# Disable auto-downscale (process at full resolution).
mediamolder go-scene-detect --downscale=1 input.mp4
```

---

## Output format

These three formats describe the **CLI scene list** (the streaming detectors'
cut-based output). The graph-only `scene_change_mc` writes its own `jsonl` /
`csv` / `timecodes` files that additionally carry the transition *type* and span
— see [its Output section](#output) — so a `scene_change_mc` JSONL record is not
the same shape as the records shown here.

### JSONL (default)

One JSON object per scene, one per line:

```json
{"scene":1,"start_frame":0,"start_timecode":"00:00:00.000","end_frame":149,"end_timecode":"00:00:05.960"}
{"scene":2,"start_frame":149,"start_timecode":"00:00:05.960","end_frame":312,"end_timecode":"00:00:12.480"}
```

### CSV

Matches [PySceneDetect's CSV output format](https://scenedetect.com/projects/PySceneDetect/en/latest/cli/output-formats/):

```
Scene Number,Start Frame,Start Timecode,End Frame,End Timecode
1,0,00:00:00.000,149,00:00:05.960
2,149,00:00:05.960,312,00:00:12.480
```

### Timecodes

Cut points only, comma-separated, for use with FFmpeg `-ss` flags or chapter markers:

```
00:00:05.960,00:00:12.480,00:00:24.160
```

---

## Using detectors in the GUI

All seven detectors are available as drag-and-drop nodes in the GUI palette under
**Processors**. `scene_change_content` and `scene_change_adaptive` appear in the
default *Common* view; the others require *All* mode or a text search (`hash`,
`histogram`, `threshold`, `scdet`, or — for `scene_change_mc` — `mc`, `dissolve`,
or `fade`).

For full GUI instructions — including how to set `output_file` from the Inspector,
how to wire an `events` edge to a `metadata_file_writer` sink node, and a quick-
reference detector table — see
[GUI guide → Scene detection processors](gui.md#scene-detection-processors).

---

## Choosing a detector

| Scenario | Recommended detector |
|----------|---------------------|
| Fast hard-cut detection; must match FFmpeg `scdet` | `scene_change` |
| General-purpose; highest accuracy | `scene_change_content` |
| Action/sports/high-motion clips; suppresses false positives from fast pans | `scene_change_adaptive` |
| Fade to black / fade to white transitions only | `scene_change_threshold` |
| Robust to minor colour grading or compression artefact changes | `scene_change_hash` |
| Fast secondary detector; low memory usage | `scene_change_histogram` |
| **Cross-dissolves / fades with frame-accurate start+end bounds** (plus hard cuts) | `scene_change_mc` |
| Need to match PySceneDetect Python output exactly | `scene_change_content` or `scene_change_adaptive` |

For most narrative video content, `scene_change_content` (threshold 27) or
`scene_change_adaptive` (threshold 3) will produce the best results. When processing
speed is the only constraint, `scene_change` (scdet) is the fastest option. When you
need **gradual transitions** — dissolves and fades — located with frame-accurate
boundaries (e.g. to set clean encoder cut points or chapter marks), reach for
`scene_change_mc`; it is the slowest and is graph/GUI-only (not a
`go-scene-detect` CLI flag — see [Scope](#cli-mediamolder-go-scene-detect)).

`scene_change_content` and `scene_change_adaptive` require a BGR→HSV conversion per
frame (via libswscale). `scene_change_threshold` and `scene_change_histogram` operate
directly on raw channel data and are noticeably faster. `scene_change_hash` adds a
DCT step but operates on a heavily downscaled image (default 32×32 pixels).
