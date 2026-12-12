# YOLO object detection

The `yolo` processor runs YOLOv8, YOLO11, and YOLO26 object detection on video frames through [ONNX Runtime](https://onnxruntime.ai/). Detections go out on the event bus. The frame itself passes through unchanged.

`yolo_v8` is a permanent alias of the same processor. Existing graphs that name `yolo_v8` keep the previous letterbox, class-agnostic NMS, and `"unknown"` labels when no labels file is set.

MediaMolder does not ship detection weights. Ultralytics weights are AGPL-3.0 or Enterprise licensed, which conflicts with MediaMolder's LGPL-2.1-or-later licence. Export your own `.onnx` file and pass its path in `model`.

The processor is compiled only with the `with_onnx` build tag. See [Building with ONNX support](#building-with-onnx-support).

## Contents

- [Exporting a model](#exporting-a-model)
- [Output layouts](#output-layouts)
- [Graph configuration](#graph-configuration)
- [Parameters](#parameters)
- [Labels, class id, and NMS](#labels-class-id-and-nms)
- [Letterbox](#letterbox)
- [Empty frames and skipped frames](#empty-frames-and-skipped-frames)
- [Small objects](#small-objects)
- [The yolo_v8 alias](#the-yolo_v8-alias)
- [Reading detections](#reading-detections)
- [Calling the detector from Go](#calling-the-detector-from-go)
- [CPU threads](#cpu-threads)
- [CUDA](#cuda)
- [Troubleshooting](#troubleshooting)

## Prerequisites

### ONNX Runtime

`yolo` and `face_detect` share one ONNX Runtime discovery path and one process-wide init.

| Platform | Install |
|----------|---------|
| macOS (arm64) | `brew install onnxruntime` → `/opt/homebrew/lib/libonnxruntime.dylib` |
| macOS (x86_64) | `brew install onnxruntime` → `/usr/local/lib/libonnxruntime.dylib` |
| Ubuntu / Debian | Place `libonnxruntime.so` on the library path, or install a distro package |
| Windows | Extract `onnxruntime.dll` beside the binary |

Lookup order:

1. The `ort_lib` param (absolute path to the shared library).
2. `ONNXRUNTIME_SHARED_LIBRARY_PATH`.
3. Auto-discovery of the usual install locations.

A normal Homebrew or distro install needs no extra configuration.

## Exporting a model

Export with [Ultralytics](https://docs.ultralytics.com/modes/export/). The node reads the tensor shape, so the same processor accepts every layout below. Keep the export **static** (`dynamic=True` is rejected by `yolo`), **float32**, and a **single file**. The input can be square or, on `yolo`, [rectangular](#rectangular-input).

### YOLOv8 and YOLO11

Both families use the raw detection head: `[1, 84, 8400]` for COCO at 640.

```bash
yolo export model=yolov8n.pt format=onnx imgsz=640
yolo export model=yolo11n.pt format=onnx imgsz=640
```

### YOLO26

YOLO26 can export either head. The shape selects the decoder.

End-to-end, NMS already applied in the one-to-one head (`nms=False`):

```bash
yolo export model=yolo26n.pt format=onnx imgsz=640 nms=False
```

End-to-end, NMS inside the graph (`nms=True`). Same row layout. `max_det` defaults to 300 and is an export setting, not a processor param.

```bash
yolo export model=yolo26n.pt format=onnx imgsz=640 nms=True
```

Raw one-to-many head, same layout as YOLOv8 (`nms` left unset):

```bash
yolo export model=yolo26n.pt format=onnx imgsz=640
```

Older Ultralytics releases exported YOLO26 as end-to-end by default. Either file loads. Set `layout` only when you want Init to reject a file whose shape is the other head.

### Rectangular input

`yolo` runs a model whose input is wider than it is high, or the reverse. Ultralytics takes `imgsz` as height, then width:

```bash
yolo export model=yolo26s.pt format=onnx imgsz=736,1280 nms=False
```

That file has a `[1, 3, 736, 1280]` input. A 1920×1080 frame is scaled by two thirds to 1280×720 and centred, with 8 rows of padding above and below. In a 1280 square the same frame, at the same scale, sits between two bars of 280 rows, which the model still has to compute: the rectangle is about 42% less work for the same picture. Each side is a multiple of the model's largest stride, 32 for these families, which is why the height is 736 and not 720.

The frame is always fitted whole, with one scale for both axes, and centred. A frame of another shape still runs, at a smaller scale: a vertical 1080×1920 frame fills 414×736 of that input, where it would fill 720×1280 of a 1280 square. Export the shape your footage has.

The shape comes from the file, so no param is needed. `input_width` and `input_height` are optional checks: Init fails when one is set and differs from the file. `input_size` names both sides at once, so it matches a square model only, and it cannot be combined with the other two.

The `yolo_v8` alias takes a square model only. A rectangular file fails its Init, as do `input_width` and `input_height`.

### Single-file ONNX

Init reads the file once and builds the session from those bytes. A model that references a sibling `.onnx.data` fails. The error names `your-model.onnx.data` and asks for a single-file export. Do not split the weights out.

### Dynamic shapes

`yolo` requires a concrete shape. `dynamic=True` fails Init with a message to re-export without it. The `yolo_v8` alias still loads those files: it falls back to `input_size` (default 640), `num_classes` (default 80), and the prediction count `(S/8)² + (S/16)² + (S/32)²`.

### What Init rejects

| Condition | What you see |
|-----------|----------------|
| `task` metadata present and not `detect` | `task "segment"` (or pose, obb, classify) |
| Two outputs (segmentation proto) | input/output count |
| float16 or int8 (`half=True`) | data type is not float32 |
| Any dimension is -1, on `yolo` | re-export without `dynamic=True` |
| Input is not `[1, 3, H, W]` | the wrong rank, a channel count other than 3, or a batch other than 1 |
| Input is not square, on `yolo_v8` | the width and height, and to use `yolo` |
| End-to-end pose / OBB such as `[1, 300, 56]` | `pose/OBB` |
| `input_size`, `input_width`, `input_height` or `num_classes` set and different from the file | the two numbers |
| `input_size` set for a rectangular model | the model's width and height, and to use `input_width` and `input_height` |
| `input_size` together with `input_width` or `input_height` | that they cannot be combined |
| `input_width` or `input_height` on `yolo_v8` | that the alias's input is square |
| `input_size`, `input_width`, `input_height`, `num_classes`, `process_every` or `intra_op_threads` negative, fractional or not a number | the param and the value given |
| `pad_value` outside 0–255, fractional or not a number, on `yolo` | the param and the value given |
| `conf` or `iou` negative or not a number | the param and the value given |
| Raw head whose parsed names list is shorter than the class count | names versus class count |
| External data | the `.onnx.data` path |

Pose, OBB, segmentation, and classification heads are unsupported. A names list longer than the class count fails to parse and is not an Init error; labels become the decimal class id. A pose export whose `task` and `names` metadata were stripped, and whose single output still has a raw detect shape such as `[1, 56, 8400]`, can still load. Leave Ultralytics metadata in the file.

## Output layouts

| Layout | Shape | Box | NMS |
|--------|--------|-----|-----|
| raw | `[1, 4+nc, N]` | centre, size (`cx, cy, w, h`) in model-input pixels | yes (`yolo` is per-class, the alias is class-agnostic) |
| e2e | `[1, max_det, 6]` | corners | already applied; the node does not run NMS |

`[1, 84, 8400]` is raw COCO at 640. `[1, 9, 2100]` is a 5-class raw head. `[1, 300, 6]`, `[1, 100, 6]`, and `[1, 5, 6]` are end-to-end.

End-to-end rows follow Ultralytics column order only:

`[x1, y1, x2, y2, confidence, class]`

A file from another toolchain that stores those six numbers in a different order will produce wrong boxes, and Init will still accept the shape. `layout` is `auto`, `raw`, or `e2e`. An explicit value must match the shape or Init fails.

## Building with ONNX support

```bash
go build -tags with_onnx ./cmd/mediamolder
go build -tags "ffstatic with_onnx" ./cmd/mediamolder
```

Without the tag, `yolo` and `yolo_v8` are not registered. The pure-Go decoders in `processors/yolov8.go` and `processors/yolo.go` compile in every build.

## Graph configuration

Class names come from the model's `names` metadata when you omit `labels_file`.

```json
{
  "schema_version": "1.1",
  "inputs": [
    {
      "id": "src",
      "url": "input.mp4",
      "streams": [{ "input_index": 0, "type": "video", "track": 0 }]
    }
  ],
  "graph": {
    "nodes": [
      {
        "id": "detect",
        "type": "go_processor",
        "processor": "yolo",
        "params": {
          "model": "/models/yolo11n.onnx"
        }
      }
    ],
    "edges": [
      { "from": "src:v:0", "to": "detect:default", "type": "video" },
      { "from": "detect:default", "to": "out:v", "type": "video" }
    ]
  },
  "outputs": [
    { "id": "out", "url": "output.mp4", "codec_video": "libx264" }
  ]
}
```

Examples: [69_yolo11_basic.json](../testdata/examples/69_yolo11_basic.json), [70_yolo26_basic.json](../testdata/examples/70_yolo26_basic.json). The older [29](../testdata/examples/29_yolov8_basic.json)–[32](../testdata/examples/32_yolov8_metadata_to_file.json) graphs use the `yolo_v8` alias.

## Parameters

| Param | `yolo` default | `yolo_v8` default | Description |
|-------|----------------|-------------------|-------------|
| `model` | required | required | Path to the `.onnx` file |
| `layout` | `auto` | `auto` | `auto`, `raw`, or `e2e`. Must match the tensor |
| `agnostic_nms` | `false` | `true` | Class-agnostic NMS on a raw head. Ignored on an end-to-end head |
| `conf` | `0.5` | `0.5` | Drop scores below this. A score equal to the threshold is kept. `0` or unset is `0.5` |
| `iou` | `0.45` | `0.45` | NMS overlap on a raw head. On an end-to-end head the value is ignored, and Init warns on stderr when you set the key. `0` or unset is `0.45` |
| `input_size` | from the model | from the model, or 640 on a dynamic alias fallback | When set to a positive whole number, must equal the side of a square model. A rectangular model never matches |
| `input_width`, `input_height` | from the model | not available | When set to a positive whole number, must equal the model's input width or height. Either can be set alone. Not with `input_size` |
| `num_classes` | from the model | from the model, or 80 on a dynamic alias fallback | When set to a positive whole number, must equal the raw head's class count. On an end-to-end head it is checked only after `names` parses |
| `input_name`, `output_name` | from the model | from the model, or `images` / `output0` on a dynamic alias fallback | Rename the bound tensors. Extra tensors still fail Init |
| `labels_file` | model `names`, then the decimal class id | file, or `"unknown"` | One class name per line. Wins over model metadata |
| `pad_value` | `114` | ignored (pad stays 0) | Letterbox fill, whole number 0–255, on `yolo` only |
| `resize` | `bilinear` | ignored (nearest) | `bilinear` or `nearest`, on `yolo` only |
| `device` | `cpu` | `cpu` | `cpu` or `cuda`. `cuda:N` is accepted; the index is not read |
| `ort_lib` | discovery | discovery | Shared library path |
| `intra_op_threads` | the runtime's choice | the runtime's choice | Most CPU threads one inference is spread over, a whole number from 1 to 1024. `0` or unset leaves ONNX Runtime's default, about one per physical core. See [CPU threads](#cpu-threads) |
| `process_every` | `1` | `1` | Run inference every Nth video frame. A whole number; `0` or unset is `1` |

## Labels, class id, and NMS

Every detection JSON object includes `class_id`. `0` is a real class (COCO person). The field is never omitted. Producers that have no class index, `face_detect` and `vidi_analyzer`, write `-1`.

| Labels | `yolo` | `yolo_v8` |
|--------|--------|-----------|
| `labels_file` set | that file; a miss becomes the decimal class id | that file; a miss stays `"unknown"` |
| no file, `names` in the model | the parsed names; a miss becomes the decimal class id | metadata is not read; the label is `"unknown"` |
| no file, names missing or unparseable | the decimal class id | `"unknown"` |

A names-parse failure is not an Init error. The alias never reads `names`, so a graph that omitted `labels_file` keeps the labels it had before.

`yolo` runs per-class NMS on a raw head. Suppression uses `class_id`, so two boxes with the same display name and different ids are kept apart, and a class named `"0"` does not merge with the decimal label `"0"` of a different id. The alias runs class-agnostic NMS, which is what existing graphs produced. Set `agnostic_nms` to pick either behaviour on a raw head.

An end-to-end head is already de-duplicated. Both nodes skip NMS for that layout.

This processor leaves `track_id` at 0.

## Letterbox

`yolo` letterboxes to the model's input, `W×H`, with fill `pad_value` (default 114, the Ultralytics fill) and `resize` (default bilinear), then planar RGB in `[0, 1]`. The frame is scaled by the smaller of `W/width` and `H/height` and centred, so the bars are on one axis only.

The alias uses black bars and nearest-neighbour sampling, the same path as before. `pad_value: 0` on `yolo` still bilinear-samples. To match the alias tensor, set both `pad_value: 0` and `resize: nearest`.

The picture is resized straight into the model's input tensor: no intermediate picture or tensor is made, and the letterbox itself allocates nothing unless the fitted picture is more than 2048 pixels wide, when it allocates one table of column positions. Packed RGB (`DetectRGB`) and `*image.RGBA` (`Process`, `DetectImage`) are read directly from their pixel memory; any other `image.Image` goes through its `At` method and is slower. A picture that needs no scaling, such as 1280×720 into 1280×736, is copied without resampling.

| Letterbox to 1280×736, bilinear, packed RGB | Time | Allocations |
|---|---|---|
| 1280×720 (not resized) | about 1.0 ms | 0 |
| 960×540 or 1920×1080 | about 5.6 ms | 0 |
| Any of these before this change | about 58 ms | 3.7 million, 30 MB |

Measured on an Apple M1 Pro, one core, with `go test -bench=BenchmarkLetterbox -benchmem ./processors`. amd64 was only run under emulation.

The tensor is bit-for-bit what the earlier canvas-then-convert code produced on arm64 and on amd64, so detections do not move. One detail of that: a bilinear sample can land exactly half way between byte values 127 and 128, and the last bit of the arithmetic then decides. The earlier code left that to the compiler, which on arm64 fused some multiplies into the adds after them and on amd64 fused none, so the two have always differed at such a sample. The letterbox now states the arm64 choice explicitly (`math.FMA`) and rounds every product elsewhere, and the tests hold it to tensors taken from the earlier code on pictures built to contain tens of thousands of these samples. On a build where the earlier code was fused some other way (`GOAMD64=v3`, or another CPU family with fused multiply-add) such a sample can now differ by one byte step.

Boxes are mapped back to the original frame with the float letterbox offset. That offset and the integer pad used to place the image can differ by half a pixel on an odd bar. The reverse mapping stays on the float offset so existing boxes do not move.

## Empty frames and skipped frames

| Case | `yolo` | `yolo_v8` |
|------|--------|-----------|
| Non-video frame, or `process_every` skipped it | no metadata | no metadata |
| Inference ran, no boxes | metadata with an empty detection list | no metadata |
| Inference ran, one or more boxes | metadata, each box has `class_id` ≥ 0 | metadata, each box has `class_id` ≥ 0 |

The empty-versus-skip distinction is in-process. `detections` is `omitempty`, so an empty list and a nil list both serialise without a `detections` key. On the wire, **a record present means inference ran**. A missing `detections` key does not mean the frame was skipped.

`yolo` posts one event per processed frame, including empty scenes. `--metadata-out` writes that event as JSONL, and each line includes `node_id`:

```json
{"node_id":"detect","frame_index":0,"pts":0,"metadata":{"detections":[{"label":"person","class_id":0,"confidence":0.92,"bbox":[120,45,380,510]}]}}
{"node_id":"detect","frame_index":1,"pts":1001,"metadata":{}}
```

The second line is a frame that was processed and had no detections. `metadata_file_writer` writes the same records without `node_id`. The alias writes no line for that frame.

CSV output (`output_format: csv`) prints a row for every non-nil metadata value. An empty `yolo` scene still produces a row: frame index, an empty timecode, PTS, and score `0.000`. The `timecodes` format writes a line only when metadata carries a timecode, which detection metadata does not, so that format stays empty. Use JSONL when you need the empty scenes.

## Small objects

For a sports or other small-object model, export a **1-class** detector at an `imgsz` of 1280 or 1440, with `nms=False`:

```bash
yolo export model=best.pt format=onnx imgsz=1280 nms=False
```

The size is baked into the file. `input_size` checks that size; it does not resize the network. `nms=False` exports the end-to-end head, so the node does not run NMS. Run it on `yolo` (pad 114), with `conf` around 0.15–0.25 and `process_every` 1.

For 16:9 footage, a [rectangular export](#rectangular-input) such as `imgsz=736,1280` keeps the objects the same size in the model's input as a 1280 square does, and leaves out the padding rows. This processor does not assign track ids and does not run ByteTrack or any other tracker.

## The yolo_v8 alias

`yolo_v8` stays registered. There is no deprecation log.

When the file has a concrete shape, the alias uses that shape and those tensor names. `input_size` and `num_classes`, if you set them, must agree with the file. When the shape is dynamic, or ONNX Runtime cannot report a concrete shape, the alias uses the fixed formula above and the tensor names `images` and `output0` unless you override them. An explicit `layout` of `e2e` cannot be confirmed on that fallback, so Init fails; `auto` and `raw` proceed as raw.

The alias's preprocessing is square, so a model with a [rectangular input](#rectangular-input) fails Init on it. Use `yolo` for those.

`pad_value` and `resize` on the alias are ignored. Labels stay `"unknown"` unless `labels_file` is set. A frame with no detections returns no metadata, matching previous event-bus traffic.

```json
{
  "processor": "yolo_v8",
  "params": {
    "model": "/models/yolov8n.onnx",
    "labels_file": "/models/coco.names"
  }
}
```

## Reading detections

```bash
mediamolder run --metadata-out detections.jsonl job.json
```

Or wrap the node with `metadata_file_writer`:

```json
{
  "id": "detect_and_log",
  "type": "go_processor",
  "processor": "metadata_file_writer",
  "params": {
    "output_file": "detections.jsonl",
    "inner_processor": "yolo",
    "model": "/models/yolo11n.onnx"
  }
}
```

Each detection has:

| Field | JSON | Meaning |
|-------|------|---------|
| `Label` | `label` | Display name |
| `ClassID` | `class_id` | Class index, ≥ 0 for YOLO. `0` is included |
| `Confidence` | `confidence` | Score in `[0, 1]` |
| `BBox` | `bbox` | `[x1, y1, x2, y2]` in original-frame pixels |
| `TrackID` | `track_id` | Omitted. This node leaves it 0 |

## Calling the detector from Go

A Go program that already holds a decoded picture can run the model without a graph or an `*av.Frame`. `YOLODetector` has these methods for it:

```go
p, err := processors.Get("yolo")
if err != nil {
	return err
}
yolo := p.(*processors.YOLODetector)
if err := yolo.Init(map[string]any{"model": "/models/yolo26n.onnx", "conf": 0.25}); err != nil {
	return err
}
defer yolo.Close()

size := yolo.InputSize()          // the longer side of the model's input, e.g. 640
dets, err := yolo.DetectImage(img) // img is any image.Image

// The same for packed 8-bit RGB: 3 bytes a pixel, rows from the top, no row padding.
dets, err = yolo.DetectRGB(rgb, width, height) // len(rgb) == width*height*3
```

- `DetectImage` runs the same letterbox, inference, and decode as `Process`, so an image and the frame it was converted from give the same detections.
- Boxes are in the image's own pixels, measured from its top-left corner.
- The result is an empty, non-nil slice when nothing is found.
- `DetectRGB` reads the caller's buffer in place and resizes it straight into the model's input, with no picture or tensor made on the way, and gives the detections `DetectImage` gives for the same pixels. A call allocates only the detections it returns. The buffer must hold exactly `width*height*3` bytes. It is not kept after the call.
- Both return an error before `Init`, after `Close`, and on the `yolo_v8` alias, which has no image path.
- Neither is safe for concurrent use. Serialize calls on one detector.
- `InputSize`, `InputWidth` and `InputHeight` are read from the model file at `Init` and are `0` before that. `InputSize` is the longer of the two sides: 1280 for a model 1280 wide and 736 high.

The [`detect`](detect-guide.md) package builds on these to return people, sports balls, and faces from one picture.

## CPU threads

On the CPU, ONNX Runtime spreads one inference over a pool of threads, by default about one per physical core. That is the right setting for one detector on a machine of its own. Several detectors at once, each with a pool that size, ask for more cores than there are, and they slow each other down.

`intra_op_threads` caps the pool of one detector:

```json
{
  "id": "detect",
  "type": "go_processor",
  "processor": "yolo",
  "params": {
    "model": "/models/yolo26s.onnx",
    "intra_op_threads": 2
  }
}
```

Choose it so that detectors × threads comes to the cores you mean to use. On 4 cores, that is one detector with 4 threads, two with 2, or four with 1; which is fastest depends on the model and is worth measuring. Each detector is its own session, so the cap is per node, and per `YOLODetector` in a Go program.

The cap is a speed setting. The runtime splits some sums differently at different thread counts, so a model's output can differ in the last bits of a float; boxes and scores are otherwise the same.

There is no param for ONNX Runtime's other pool, the inter-op threads. That pool is used only in the runtime's parallel execution mode, and these sessions run in the default sequential mode, where it has no effect.

The face models have a cap of their own; see [Face detection](face-detection-guide.md#cpu-threads).

## CUDA

Install the CUDA toolkit and the GPU build of ONNX Runtime, then set `device` to `cuda` and point `ort_lib` at that build. Any value that starts with `cuda`, including `cuda:N`, selects that provider. The index is not read, so the session uses the provider's default device.

```json
{
  "processor": "yolo",
  "params": {
    "model": "/models/yolo11n.onnx",
    "device": "cuda",
    "ort_lib": "/usr/local/lib/libonnxruntime.so"
  }
}
```

## Troubleshooting

Error text is prefixed with the registered name, `yolo:` or `yolo_v8:`.

### model file

The `model` path is resolved from the process working directory. Use an absolute path when the working directory is not the one you expect.

### onnxruntime init

The shared library was not found or failed to load. Set `ort_lib` or `ONNXRUNTIME_SHARED_LIBRARY_PATH` to a library built for this CPU.

### CUDA provider

`nvidia-smi` works, the library is the GPU build, and the CUDA version matches that build.

### dynamic=True / external data

Re-export without `dynamic=True`, as one `.onnx` file. A sibling `.onnx.data` is named in the error.

### not square / pose/OBB / task

The file is not a float32 detection model, or it has a rectangular input and the node is `yolo_v8`. Segmentation, pose, and OBB exports fail here; re-export `task=detect`. Run a rectangular model on `yolo`.

### No boxes

Lower `conf`. Confirm the export is detection and that `num_classes`, when set, matches the file. On the alias, a missing `labels_file` yields the label `"unknown"` with a real `class_id`, which is still a detection.

### Build without the tag

```bash
go build -tags with_onnx ./cmd/mediamolder
```

## See also

- [People, ball, and face detection from Go](detect-guide.md)
- [Go Processor Nodes](go-processor-nodes.md)
- [JSON Config Reference](json-config-reference.md)
- [Ultralytics export](https://docs.ultralytics.com/modes/export/)
- [Ultralytics end-to-end detection](https://docs.ultralytics.com/guides/end2end-detection/)
- [ONNX Runtime](https://onnxruntime.ai/)
