# Changelog

All notable changes to MediaMolder are documented in this file.
Format follows [Keep a Changelog](https://keepachangelog.com/).

## [Unreleased]

### Added

- **Motion vectors from HEVC.** `(*av.Frame).MotionVectors` returned
  nothing for an HEVC frame: FFmpeg's HEVC decoder has no motion-vector
  export of its own. The patch now records each prediction unit while it
  is decoded, and an HEVC frame returns one record per unit with the
  unit's own rectangle (8×4 and 4×8 up to 64×64, at any multiple of 4),
  its vector in quarter pixels, and the timestamp of the picture it points
  at. `Kind` tells a coded vector (`BlockCoded`) from a merged one
  (`BlockDirect`) and a skipped one (`BlockSkipped`), and an intra coding
  unit inside a predicted picture is one `BlockIntra` record. The records
  are the same at any thread count, with frame threads or row threads. A
  lost slice, and a coding tree block whose decode fails, export nothing;
  with row threads, so does the whole of a slice in which a row fails.
  Damage the decoder does not notice is exported as decoded.
  `av/patches/ffmpeg-8.1-motion-ref.patch` changed: **rebuild FFmpeg with
  it**. `av.MotionRefRevision()` is now 3, and
  `av.MotionVectorsSupported()` is false for a library built from an
  earlier copy, which still returns H.264 and MPEG records and none for
  HEVC. `BenchmarkMotionVectorExportHEVC` measures the cost. See
  [docs/motion-vectors.md](docs/motion-vectors.md).

- **`av.MotionVectorsSupported`: whether the linked FFmpeg has the
  patch.** A build against an unpatched FFmpeg links and runs, and the
  absence showed only as `av.ErrMotionRefUnavailable` on the first
  predicted frame, so a service could start, report healthy and fail every
  job that asked for vectors. `av.MotionVectorsSupported()` answers when
  the program starts, without a source file and without decoding;
  `av.MotionRefRevision()` returns the revision of the export the library
  carries, or 0. The patch registers the revision as a named constant on
  the H.264 decoder and MediaMolder looks it up by name, so an unpatched
  build still links. `av/patches/ffmpeg-8.1-motion-ref.patch` changed:
  **rebuild FFmpeg with it**; a library built from an earlier copy
  reports `false`. CI now also builds FFmpeg 8.1 without the patch and
  checks that the packages that use the export pass there and that the
  answer is `false` (`MEDIAMOLDER_REQUIRE_MOTION_REF=0`). See
  [docs/motion-vectors.md](docs/motion-vectors.md).

- **Camera fit: evaluate a fit at a block, and as a matrix.** A caller
  that wanted either had to repeat the fit's conventions: the centre of
  the visible picture, the crop offsets, the sign of the pan and the
  direction of the vector. `GroupFit.At(frame, record)` returns the vector
  the fit predicts for a block, in the record's own sign and units, and
  the distance in pixels between the record and the fit, which is the
  number `Camera` compares with `MaxResidual`. `GroupFit.Matrix(frame)`
  and `GroupFit.VisibleMatrix(frame)` return the fit as a row-major 2 × 3
  matrix from the reference frame to this one, in coded pixels and in
  pixels of the visible picture. See
  [docs/motion-vectors.md](docs/motion-vectors.md).

- **Camera fit: where a fit's agreeing blocks are.** Blocks in one part of
  the picture can pass `MinInliers` and `MinCoverage`. The fit is then
  untested in the rest of the picture, and a caller could not tell.
  `motion.Options` gains a grid over the visible picture (`GridCols`,
  `GridRows`, 4 × 3 by default), and each `motion.GroupFit` reports
  `Cells` and `Columns`: the grid cells and columns that hold the centre
  of an agreeing block. `MinCells` and `MinColumns` reject a fit that
  occupies fewer, with the new reason `spread`, tested after `coverage`
  and before `zoom`. Both are 0 in `DefaultOptions()`, so its fits are
  unchanged. `Options` built without `DefaultOptions()` has no grid and
  reports 0 for both counts. See
  [docs/motion-vectors.md](docs/motion-vectors.md).

- **Motion vectors: the cost of the export is measured.**
  `BenchmarkMotionVectorExport` in `av` decodes one 1920×1080 H.264 stream
  with the export off, with it on, and with it on and `MotionVectors`
  called on every frame, and reports time and Go allocations per frame.
  On an Apple M1 Pro with FFmpeg 8.1.2, one decoder thread: 3.44 ms a
  frame with the export off, 3.65 ms with it on (+6.0%), 3.87 ms with the
  records read (+12.6%); on four threads +3.4% and +6.6%. An unpatched
  FFmpeg 8.1.2 decodes the same stream in 3.45 ms a frame, so a decode
  that does not ask for vectors pays nothing measurable for the patch.
  [docs/motion-vectors.md](docs/motion-vectors.md) has the table, the
  stream and the machine.

- **`motion.Window`: the camera fit in bounded memory.** `motion.Camera`
  needs every frame's records in one slice, which is at least 0.78 MB a
  frame at 1920×1080 by the record's size. `motion.NewWindow(opt, frames)`
  fits the same source one frame at a time: `Push` each frame in output
  order and it returns a frame's fit once `frames-1` later frames have
  arrived, `Flush` returns the rest. It holds the records of at most
  `frames` frames and the timestamps of the last `MaxOffset` it returned.
  For a frame whose references within `MaxOffset` the window holds, the
  estimate equals `Camera`'s over the whole source; with a window of
  `MaxOffset + 1` that is every frame. `Result.Outside` counts the records
  whose reference the window did not hold, apart from a reference the
  source never had, and a new frame reason, `reference outside the
  window`, says a larger window would resolve one. `Camera` is unchanged.
  See [docs/motion-vectors.md](docs/motion-vectors.md).

- **Motion vectors that name their reference frame, and a camera fit.**
  `(*av.Frame).MotionVectors` returns the vectors the decoder already
  computed, one record per block: the block, the displacement, whether
  the vector was coded, inferred or the block was intra, and the
  presentation timestamp of the frame it points at. FFmpeg's own export
  gives only a past-or-future sign. Turn it on with
  `av.DecoderOptions.MotionVectors`, or `"motion_vectors": true` on a
  graph input. The new pure-Go `motion` package matches those timestamps
  to the frames a caller kept and fits pan, zoom and roll per reference
  span (`motion.Camera`), returning rejected fits with their quality
  numbers; it does not chain spans into a path. H.264, MPEG-2, MPEG-4
  and H.263, software decode only. **It needs FFmpeg 8.1 built with
  `av/patches/ffmpeg-8.1-motion-ref.patch`**; on any other FFmpeg
  `MotionVectors` returns `av.ErrMotionRefUnavailable`. With the patch,
  libavcodec no longer attaches the stock `AVMotionVector` array, so a
  `codecview` filter draws no vectors while the export is on. The camera
  gates are untuned defaults. See
  [docs/motion-vectors.md](docs/motion-vectors.md).
- **`text` package: where the lines of text in a picture are.**
  `text.Open` loads a detector, and `DetectRGB` (packed 8-bit RGB) and
  `DetectImage` (`image.Image`) return a `Line` for each line of text:
  the corners of its rotated rectangle, the upright box around them, the
  slope of its long side in degrees, and a score, all in the submitted
  picture's pixels. It does not read the text. `Config.LongEdge` sets
  the size at which the model sees the picture's longer side, rounded
  to a multiple of 32, so a caller trades time for smaller text;
  `Config.IntraOpThreads` caps the threads of one detection; several
  detectors run side by side. It runs one of three DB detection models
  PaddlePaddle publishes as ONNX files under an Apache-2.0 tag
  (`PP-OCRv6_tiny_det`, `PP-OCRv6_small_det`, `PP-OCRv5_mobile_det`),
  each checked by its SHA-256 on load and reported by `Detector.Model`;
  `scripts/fetch-text-models.sh` fetches them at pinned revisions, and
  no model file is in the repository. The models run in a build with
  the `with_onnx` tag, on the CPU; without the tag the package compiles
  and `Open` returns `text.ErrUnsupported`. On drawn test pictures every
  line was found down to letters 5 pixels high as the model sees them,
  and one detection of a 1920 × 1080 picture at 960 takes 102 ms on one
  thread of an Apple M1 Pro with the smallest model. It has not been
  tried on real footage, and what the models were trained on is not
  published. See [docs/text-detection.md](docs/text-detection.md).
- **`blur` package: how blurred a region of a picture is.**
  `blur.Region` takes an `image.Image` and a rectangle, `blur.RegionRGB`
  packed 8-bit RGB, and each returns a `Blurriness` from 0 (crisp) to 1
  that holds steady across the region's size and its brightness, so a
  close-up and a face in the background can be compared. Noise is
  estimated and taken out, and each measure carries the range it can
  lie in given how well that could be done, `Low` to `High`: narrow for
  a sharp or a clean region, wide for a small blurred one under heavy
  noise, where the single number is not to be trusted. One region is
  the sharper of two when its `High` is under the other's `Low`. The measure
  is the re-blur comparison of Crété-Roffet et al. in energy form, on a
  grid 64 cells on the region's shorter side, with the estimated noise
  taken out; `Measure.Noise` reports it. A region under 64 pixels on a
  side is `blur.ErrTooSmall` and one with nothing to measure is
  `blur.ErrNoDetail`. Pure Go, no model and no build tag; no allocation
  per call, 0.03 ms for a 64-pixel region to 0.22 ms for a 354-pixel one
  on an Apple M1 Pro; the same result to the bit on arm64 and amd64. It
  has been measured on synthetic pictures only, and no in-focus threshold
  is given. See [docs/blur-measurement.md](docs/blur-measurement.md).
- **`face.Face.FeatureRect`: the middle of a face.** The rectangle around
  the eyes, nose and mouth corners, widened by a quarter and kept inside
  the face box; the box with its border taken off when a landmark lies
  outside it or the landmarks were never set. It is the region to give
  `blur.Region` to ask whether a face is in focus, since the corners of
  a face box hold background.

- **`face.Options.MeasureBlur`: each detected face comes back with how
  blurred it is.** The measure is `blur.Region` over the face's
  `FeatureRect`, taken from the picture as it was passed in, not from the
  detector's smaller input. It is in the new `Face.Blur`, and
  `Face.BlurMeasured` says whether there is one: a face whose middle is
  under 64 pixels on a side, or has no detail, has none. It works with
  and without embedding, on a pipeline and on the package-level calls,
  and is done after the models have run, so it does not hold a shared
  pipeline. About 0.26 ms for three faces in a 1920×1080 picture on an
  Apple M1 Pro, with no allocation for an `*image.RGBA`; off, the
  default, nothing changes.
  `Face.Sharpness` and `Face.Exposure` are as they were.
- **`face.Pipeline`: several sets of face models in one process.**
  `face.NewPipeline` loads a pipeline of its own, with its own ONNX
  sessions, so that calls on different pipelines run side by side where the
  package-level functions run one call at a time. `PipelineConfig` gives
  the models directory, the thread cap of its sessions and `DetectOnly`,
  which leaves the embedder unloaded. The pipeline has `AnalyzeImage`,
  `DetectImage`, `AnalyzeImageOpts` and `Close`; a closed or nil pipeline
  returns `face.ErrPipelineClosed`, and embeddings asked of a detect-only
  one return `face.ErrNoEmbedder`. A pipeline gives the faces the
  package-level functions give at the same thread cap, to the bit. The
  package-level functions are unchanged. Without the `with_onnx` tag
  `NewPipeline` returns `face.ErrUnsupported`. See
  [docs/face-detection-guide.md](docs/face-detection-guide.md#several-pipelines-in-one-process).

- **`av.BGR24LumaGrid`.** One pass over a packed BGR24 picture gives its
  luma plane and the sums of B, G and R over each cell of a grid, sixteen
  pixels at a time: NEON on arm64, SSSE3 on x86-64 when the CPU has it,
  plain C otherwise, with the same whole numbers on each. See
  [docs/go-media-api.md](docs/go-media-api.md#luma-and-grid-sums-of-a-bgr-picture).
- **`scene_change_mc` on x264's assembly: the `with_x264asm` build tag.**
  With the tag the detector's frame costs are computed in C on x264's own
  kernels, in the assembly x264 has for the CPU. A 1080p frame costs about
  6.5 ms of CPU where the Go engine takes 12 to 14 ms (Apple M1 Pro; amd64
  not measured). The events and the cost matrix are unchanged, to the byte,
  on 28 clips, and the tests hold the engine to the Go one block by block.
  The kernels are internal to x264, so the tag needs a built x264 source
  tree at `../x264` and links its static library; it is meant for the
  static FFmpeg build, which links the same one. The Go engine stays the
  default, and is what runs on Windows or without cgo whatever the tag.
  `lookahead.CostEngine` names the engine in use. See
  [docs/build-and-packaging.md](docs/build-and-packaging.md#example-run-scene_change_mc-on-x264s-assembly).
- **`Frame.ToBGR24Into`.** `ToBGR24` for a caller that converts frame
  after frame: the picture is written into the caller's buffer when it is
  large enough. `ToBGR24` itself now converts straight into the slice it
  returns, without a second buffer and a copy.
- **`yolo`: rectangular model inputs.** The `yolo` processor runs a model
  whose input is not square, such as a `[1, 3, 736, 1280]` export for 16:9
  footage, which leaves out the padding rows a 1280 square spends about
  42% of its work on. The shape is read from the file; the new
  `input_width` and `input_height` params check it, and `input_size` still
  checks the side of a square model. `YOLODetector.InputWidth` and
  `InputHeight` report the shape, and `InputSize` is now the longer side.
  `LetterboxTensorRect`, `ParseYOLOv8OutputRect` and
  `ParseYOLOE2EOutputRect` are the same steps for callers that run a model
  themselves. The `yolo_v8` alias still takes a square model only. See
  [docs/yolo-guide.md](docs/yolo-guide.md#rectangular-input).
- **`yolo`: `intra_op_threads`.** Caps the CPU threads ONNX Runtime
  spreads one inference over, on `yolo` and `yolo_v8`. Unset, each
  detector takes about one thread per physical core, so several running
  at once ask for more cores than the machine has. See
  [docs/yolo-guide.md](docs/yolo-guide.md#cpu-threads).
- **`face`: a cap on CPU threads.** `MEDIAMOLDER_FACE_INTRA_OP_THREADS`,
  or `face.SetIntraOpThreads` from Go, caps the threads ONNX Runtime
  spreads one face inference over, for every face session. It is for a
  process that runs other models alongside, where the default of about
  one thread per physical core for each session asks for more cores than
  there are. A value that is not a whole number from 0 to 1024 stops the
  models loading. See
  [docs/face-detection-guide.md](docs/face-detection-guide.md#cpu-threads).
- **`YOLODetector.DetectRGB`.** Runs the `yolo` model on a picture held
  as packed 8-bit RGB, read in place, for a Go program that would
  otherwise copy its pixels into an image first. It gives the detections
  `DetectImage` gives for the same pixels. See
  [docs/yolo-guide.md](docs/yolo-guide.md#calling-the-detector-from-go).
- **`av`: an encoder's channel layouts and frame size.**
  `EncoderOptions.ChannelLayout` opens an audio encoder in a named layout,
  in place of the default for the channel count. `EncoderChannelLayouts`
  lists the layouts an encoder accepts, `ChannelLayoutChannels` gives a
  layout name's channel count, `EncoderContext.ChannelLayout` and
  `FrameSize` report what an encoder was opened with, `InitialPadding`
  and `SampleRate` give its delay in samples and its rate, and
  `FilterGraph.SetOutputFrameSize` makes a graph give audio frames of a
  fixed size.
- **`av.FilterGraph`: downmix information.** `DownmixInfo` on
  `AudioFilterGraphConfig` and `FilterPadConfig` gives an audio input the
  downmix information of its frames, which is where a filter reads its mix
  levels from. `SyncDownmixInfo` and `SyncDownmixInfoAt` set a graph up
  again, in place, for the information a frame carries.
  `InputDownmixInfo`, `OutputDownmixInfo`, `StampDownmixInfo` and
  `IsAudioInput` report and pass it on. See
  [docs/go-media-api.md](docs/go-media-api.md#mix-levels-from-the-stream).
- **`av`: channel layout of a stream and of a filter graph.**
  `StreamInfo.ChannelLayout` is the name of an audio stream's layout.
  `AudioFilterGraphConfig.ChannelLayout` and `FilterPadConfig.ChannelLayout`
  set the layout of the frames a filter graph is fed, in place of the
  default for the channel count, and `FilterGraph.OutputChannelLayout`
  returns the layout a graph gives.
- **`av.Resampler`: mix levels, and the ones a stream carries.**
  `ResamplerOptions.MixLevels` sets the levels at which centre, surround
  and LFE channels are mixed into the others, and a matrix encoding; nil
  keeps libswresample's. `Frame.DownmixInfo` reads the downmix information
  the AC-3 and E-AC-3 decoders put on a frame, and `DownmixInfo.MixLevels`
  turns it into those levels the way FFmpeg's `aresample` filter does.
  Without them a 5.1 AC-3 stream mixed to stereo or mono gave other
  samples than the `ffmpeg` program, which has used the stream's levels
  since FFmpeg 8.0. `Frame.SetDownmixInfo` writes the information. See
  [docs/go-media-api.md](docs/go-media-api.md#mix-levels-from-the-stream).
- **`av.Resampler`: channel layouts by name.**
  `ResamplerOptions.InChannelLayout` and `OutChannelLayout` take a
  libavutil layout name (`3.0`, `5.1(side)`) in place of a channel count,
  which meant the default layout for that count. A stream in another
  layout was refused, or had to be relabelled and was then mixed as the
  wrong channels: 3 channels default to `2.1`, so a `3.0` stream lost its
  centre in a stereo mix. `Frame.ChannelLayout` returns a frame's layout
  name and `Frame.SetChannelLayout` sets one. See
  [docs/go-media-api.md](docs/go-media-api.md#channel-layouts).
- **Guide: reading media from Go.**
  [docs/go-media-api.md](docs/go-media-api.md) covers the `av` package as
  a library: streams, frame properties, pixel formats, `av.Scaler`,
  `av.Resampler` and audio samples, and where each differs from the
  `ffmpeg` program.
- **`av`: `Frame.SamplePlane`.** Returns the bytes of one plane of an
  audio frame in any sample format: one channel of a planar format, or
  every channel interleaved for plane 0 of a packed format.
  `Frame.SamplePlaneF32` reads planar float only, so 16-bit samples from
  `av.Resampler` could not be read without converting them again.
- **`av`: stream disposition and the default audio stream.**
  `StreamInfo.Disposition` holds a stream's `AV_DISPOSITION_*` flags, with
  `DispositionDefault`, `DispositionAttachedPic` and the other flags as
  constants. `InputFormatContext.AutoAudioStream` returns the audio stream
  the `ffmpeg` program reads when no `-map` names one: it ports the
  scoring of `map_auto_audio`, which prefers the default stream to one
  with more channels.
- **`av`: `DescribePixFmt`.** Returns a `PixFmtInfo` for an
  `AVPixelFormat` value, from libavutil's pixel format descriptor: name,
  number of components and planes, each component's bit depth, the chroma
  subsampling shifts, and the planar, RGB, alpha, big-endian, palette,
  bitstream, hardware, Bayer, float and XYZ flags. It reports false for a
  value libavutil does not know.
- **`av`: a frame's colour description.** `Frame.Color` returns a
  `FrameColor`: the frame's colour range, primaries, transfer
  characteristic, colour space and chroma location, as FFmpeg's enum
  values. `Frame.SetColor` writes them. Two `FrameColor` values compare
  with `==`. `ChromaLocationName` names a chroma location, beside the
  existing `ColorRangeName` and its neighbours.
- **A graph with no outputs may put filters in front of a processor.** A
  graph with no `outputs` ran only if every node was a `go_processor` (or
  one was a `filter_sink`). It now runs when every branch ends in a
  `go_processor` or `filter_sink`, so `scale` and `format` filter nodes
  can feed an analysis node. Nodes that feed such a processor are no
  longer reported as dead. See
  [docs/go-processor-nodes.md](docs/go-processor-nodes.md#a-graph-that-ends-in-a-processor).
- **`av`: `InputFormatContext.Duration`.** Returns the container's
  duration (`AVFormatContext.duration`) in `AV_TIME_BASE` units, or
  `NoPTSValue` when the container gives none. It is the value
  `ffprobe -show_format` prints as `duration`, and can differ from each
  stream's own duration.
- **`jpegenc`: JPEG encoding in memory.** `jpegenc.EncodeRGB` and
  `jpegenc.EncodeBGR` encode packed 8-bit pixels as a baseline 4:2:0 JPEG
  at a quality from 1 to 100, and `Frame.EncodeJPEG` does the same for a
  decoded frame. Built with the new tag `with_turbojpeg`, the package
  uses libjpeg-turbo and returns the bytes of OpenCV's `cv2.imencode`;
  without it, Go's `image/jpeg`. `jpegenc.Engine` reports which. See
  [docs/jpeg-encoding.md](docs/jpeg-encoding.md).
- **`go_scene_detect`: `min_out_length` for the threshold detector.**
  `NewThresholdDetector` takes a sixth argument and the
  `scene_change_threshold` processor a `min_out_length` param: a fade-out
  shorter than this is ignored. It accepts the same forms as
  `min_scene_len`.
- **`go_scene_detect`: `MinLength`, `ParseMinLength` and
  `StatsManager.ToMap`.** `MinLength` holds a `min_scene_len` as frames or
  seconds.
- **`go_scene_detect`: `OpenCVBuild`.** OpenCV's AArch64 builds do not
  compute the same bytes as its x86-64 builds, so PySceneDetect's scores
  differ slightly between the two, and on AArch64 between OpenCV 5.0 and
  5.1. `SceneManager.SetOpenCVBuild` takes `OpenCV50ARM64` or
  `OpenCV51ARM64` (CLI: `--opencv-build arm64-5.0` or `arm64-5.1`) to
  reproduce that build's HSV saturation, its bilinear downscale of frames
  257 to 767 pixels wide, and its area resize in the hash detector. The
  default matches x86-64.
- **`go_scene_detect`: `NOTICE` and `LICENSE-APACHE-2.0`.** The package
  reproduces arithmetic from OpenCV, Carotene and KleidiCV. The derived
  files now say so, `NOTICE` lists them with the upstream copyright
  notices, and the Apache License 2.0 text is included.
- **`go_scene_detect`: PySceneDetect reference test.**
  `go_scene_detect/testdata/reference/gen_reference.py` runs the real
  PySceneDetect on the test's own frames; `TestReference` then compares
  cut lists, per-frame metrics and `cv2.resize` checksums. Reference
  files for PySceneDetect 0.7.3 are included for OpenCV 5.0.0 on x86-64
  and AArch64 and OpenCV 5.1.0 on AArch64; all five detectors give
  identical cuts on each.
- **`detect` package.** A Go API that takes one decoded picture and
  returns the people, sports balls, and faces in it. It runs a YOLO
  detect-task model for COCO classes 0 and 32 and the `face` detector,
  and reports each box in the picture's pixels with the face's mouth
  midpoint. Score floors default to 0.05 for objects and 0.6 for faces.
  Requires the `with_onnx` build tag; without it `Open` returns
  `detect.ErrUnsupported`. See [docs/detect-guide.md](docs/detect-guide.md).
- **`face.ModelsDir`, `face.ONNXLib`, and `face.LoadedModelsDir`.** Read
  the two overrides and the directory the loaded face detector came from,
  so a caller can set an override for one attempt and put it back.
- **`YOLODetector.DetectImage` and `InputSize`.** The `yolo` processor
  runs on an `image.Image` through the same inference path as `Process`,
  and reports the model's input size. The `yolo_v8` alias has no image
  path. See [docs/yolo-guide.md](docs/yolo-guide.md#calling-the-detector-from-go).
- **`yolo` processor.** Object detection for YOLOv8, YOLO11, and YOLO26.
  The node reads the ONNX shapes, decodes a raw head with per-class NMS
  or an end-to-end head with no NMS, and takes class names from the model
  when no labels file is set. Letterbox padding defaults to 114 with
  bilinear resize. A processed frame with no detections returns empty
  metadata. `yolo_v8` remains an alias: black nearest-neighbour letterbox,
  class-agnostic NMS, and nil metadata when a frame has no detections.
  A dynamic-shape export fails on `yolo` and still loads on the alias.
  When the file has a concrete shape, both nodes allocate tensors from
  that shape. Requires the `with_onnx` build tag.
  See [docs/yolo-guide.md](docs/yolo-guide.md). The previous
  [docs/yolov8-guide.md](docs/yolov8-guide.md) path now points there.
- **Detection `class_id`.** Detection JSON always includes `class_id`.
  YOLO decoders set the class index (`0` is a real class). `face_detect`
  and `vidi_analyzer` set `-1`, because they have no class index.
- **`moving_crop_scale` processor.** Crops each video frame to a keyframed
  window and scales it to a fixed output size. Keyframes bracket PTS, or
  seconds via `t`, and interpolate with hold, linear, or Catmull-Rom. A
  `zoom` list moves in log size, from 1/16 to 64. The window may extend
  past the picture, and the gap is digital black, so a 16:9 source can
  become a 9:16 frame with bars. Position is sampled at sub-pixel
  accuracy. `aspect: output` derives the height from the output aspect,
  and a height taller than the picture hangs off the frame. `match: sample`
  uses each keyframe at most once, within half the gap to the next
  keyframe, and `Close` fails when a keyframe matched no frame. The
  encoder opens at `output` width and height through `FrameTransformInfo`.
  `ProcessorContext.TimeBase` carries the input time base. The node
  resamples the window itself, so `SwsReinits` stays 0. New
  `av.Frame.CropRect`, `av.Frame.CropWindow`, `av.Frame.VisibleWidth`,
  `av.Frame.VisibleHeight`, `av.Frame.Log2ChromaW`, `av.Frame.FillBlack`,
  `av.ResampleWindow`, `av.Scaler`, and `av.SecondsToTicks`. Also new:
  `av.Frame.CropColumns`, `av.Frame.Crop`,
  `av.Frame.SetCrop`, and `av.PixFmtByName`.
  See [docs/moving-crop-scale.md](docs/moving-crop-scale.md).
- **Frame-index walks.** `frameindex.Estimate`, `WalkPackets`, and `WalkDecode`
  build a presentation-order PTS table for one video stream. The packet walk
  does not decode. The decode walk records one row per decoded frame, and both
  walks sort into presentation order. `Estimate` uses the average frame rate,
  and the tick rate only when the average is missing. An interlaced stream is
  deinterlaced with `bwdif=mode=send_frame` first, so a field is not a row, and
  the row's PTS stays in the stream timebase. Both walks honour context
  cancellation and stop past `MaxIndexFrames` (1,000,000).
  See [docs/architecture/frame-index.md](docs/architecture/frame-index.md).
- **Bitstream trace validation: violations list, structure checks, `--validate`.**
  Reports now carry a top-level `violations` list: every unit parse failure the
  syntax templates detect (out-of-range elements, truncation, missing
  parameter-set references) as `kind: "syntax"` entries with packet/unit
  location and the parse diagnostic ("PPS id 3 not available."). Opt-in
  stream-structure checks (`--checks default|strict|<ids>`, node param
  `checks`) add `kind: "structure"` findings over the decode-order walk:
  `vcl_before_ps` and `frame_num_gap` (errors, the `default` set), `no_aud`
  and `sei_after_vcl` (warnings, `strict`). `--validate` exits non-zero on
  error-severity findings; the node's `validate: true` fails the job. Range
  and unit filters never hide violations. Header-level only by design —
  decoder-side conformance (DPB, levels, HRD) is out of scope.
- **Caption carriage dump (CEA-608/708).** T.35 SEI (payload type 4) and AV1
  ITU-T T.35 metadata summaries now include `raw_hex` of the payload and,
  when the ATSC A/53 / SCTE-128 wrapper matches (0xB5 / 0x0031 / GA94 /
  cc_data), the parsed `cc_count`, `cc` triplets and a `contains` list of
  `cea608`/`cea708` — a dump, not a caption decoder. Unregistered user data
  gets the same `raw_hex`. New `--units caption` alias selects the carrier
  units. `dts_time` joins `time` on packets for decode-order binning, and the
  CSV picture columns now mirror the JSON record 1:1 (`segment_address`,
  `first_slice`, `dependent`, `idr_pic_id`, `field`); AV1 frame-header and
  tile-list OBUs count as `vcl` in rate splits.
  See [docs/bitstream-trace.md](docs/bitstream-trace.md).

### Changed

- **Motion vectors: FFmpeg 8.1.2 is supported.**
  `av/patches/ffmpeg-8.1-motion-ref.patch` is now built and tested on
  FFmpeg 8.1.2 as well as 8.1: a new CI job builds 8.1.2 with the patch
  and runs the `av`, `motion` and `job` tests with the export required.
  One file serves both releases; it is named for the release it was
  written against. `scripts/ci/motion-ref-patch.sh <version>` prints the
  patch file for a supported release and fails for any other, and CI takes
  the file name from it. 8.1.1 is not tested and not supported. See
  [docs/motion-vectors.md](docs/motion-vectors.md).

- **Motion vectors: H.264 blocks smaller than 8×8 are exported.** An 8×8
  block that the stream splits into 8×4, 4×8 or 4×4 parts now gives one
  record per part, each with its own vector and the 8×8 block's reference.
  Before, it gave one 8×8 record carrying the vector of its top-left 4×4,
  so the vector of a small object that moves against its background was
  dropped. A direct 8×8 block that holds four vectors is exported the same
  way. `av/patches/ffmpeg-8.1-motion-ref.patch` changed: **rebuild FFmpeg
  with it**; a library built from the earlier copy still merges those
  blocks and nothing in its records says so. The payload version is
  unchanged, because a record of the new sizes reads correctly with the
  existing layout. `motion.Camera` is unchanged: each record counts once
  toward `MinInliers` and is weighed by its area, and a stream with no
  split block gets the same fits. See
  [docs/motion-vectors.md](docs/motion-vectors.md).

- **`face`: a decoded frame is letterboxed straight into the detector.**
  A picture held as an `*image.RGBA`, which is what `Frame.ToRGBA` and the
  `face_detect` node hand over, is now read where it lies and written into
  the detector's input in one pass. Before, it was drawn through
  `image.Image` one pixel at a time onto a 640×640 copy, which was then
  converted to a new tensor and copied again: 5.5 ms, 7.5 MB and 230,000
  allocations a call, now 0.6 ms and none (1280×720 or 1920×1080, Apple
  M1 Pro). A whole detection goes from 132 ms to 127 ms on one thread and
  from 47 ms to 42 ms on four. The input is the same to the bit, so faces
  and embeddings are unchanged. Other picture types take the old path.

- **`scene_change_mc`: faster luma, thumbnail and half-size picture.**
  The two stages ahead of the frame costs took 4.2 ms of a 1080p frame and
  now take 1.5 ms, or 0.8 ms in a `with_x264asm` build (Apple M1 Pro, one
  core; amd64 not measured). The luma plane, thumbnail and chroma means
  come from `av.BGR24LumaGrid` (2.6 ms to 0.5 ms). The half-size picture
  keeps its row of vertical averages in a register instead of a buffer
  (1.6 ms to 1.0 ms), and with the `with_x264asm` tag it is filtered in C
  sixteen pixels at a time (0.3 ms). A whole frame, decoding aside, is now
  about 11 ms in the default build and 3.4 ms with the tag, where it was
  14 ms and 6.7 ms. Events and the cost matrix are unchanged, to the byte,
  on 28 clips in both builds; over those clips the CPU time, decoding
  included, fell 16% in the default build and 32% with the tag. See
  [docs/scene-detection.md](docs/scene-detection.md#how-it-works).
- **`yolo`: the letterbox writes straight into the model's input.**
  `Process`, `DetectImage` and `DetectRGB` resize the picture into the
  session's input tensor in one pass. Before, each call drew the picture
  on an RGBA canvas one pixel at a time, converted the canvas to a new
  tensor, and copied that into the session's. For a 1280×736 model and
  packed RGB, the letterbox of a 1280×720 picture, which is not resized,
  takes about 1.0 ms where it took 58 ms, and that of a 960×540 or
  1920×1080 picture about 5.6 ms; it allocates nothing, where it made 3.7
  million allocations and 30 MB a call (Apple M1 Pro; amd64 was only run
  under emulation). The tensor is the same to the bit, in both `resize`
  modes, on arm64 and amd64, so detections do not move: the tests hold
  the new code to the old, and to tensors taken from the old on pictures
  full of samples that lie exactly between two bytes. `LetterboxTensor` and `LetterboxTensorRect` use
  the same code and still return a new tensor. The `yolo_v8` alias keeps
  its own path. See [docs/yolo-guide.md](docs/yolo-guide.md#letterbox).
- **`scene_change_mc` takes less than half the CPU time.** A 1080p frame
  costs 12 to 14 ms of CPU, decoding aside, where it cost 31 to 33 ms
  (Apple M1 Pro; amd64 not measured). The block comparison behind every
  cost is computed four 4×4 blocks at a time in 64-bit integers, the
  half-size picture is filtered eight pixels at a time, the intra search
  no longer allocates for every prediction, and the BGR picture is read
  once, into a buffer that is reused. It is all plain Go. The events and
  the cost matrix are unchanged, to the byte, on 28 clips (40,658 frames).
- **`av.Resampler` accepts frames with a bare channel count.**
  `ConvertFrame` returned "Input changed" for a frame whose channel layout
  is only a count, as PCM decoders often give, unless the caller relabelled
  it first. Such a frame is now read in the resampler's input layout when
  the count matches, as the `ffmpeg` program does when it guesses a layout.
  The frame is not modified.
- **`av.Scaler` scales interlaced frames.** `Scale` returned an error for
  a frame flagged interlaced. It now does what FFmpeg's `scale` filter
  does, chosen by the new `ScalerOptions.Interlace`: `InterlaceOff`, the
  zero value and the filter's default (`interl=0`), scales the frame as
  one picture; `InterlaceAuto` (`interl=-1`) scales a flagged frame field
  by field; `InterlaceOn` (`interl=1`) scales every frame field by field.
  The source frame is not changed and the result keeps its field flags.
  A caller that relied on the error to detect interlaced video must test
  `Frame.Interlaced` itself.
- **`go_scene_detect` tracks PySceneDetect `main` (after v0.7.3).**
  Defaults follow upstream: the hash detector is now threshold 0.35,
  size 8 (was 0.395, 16) and the histogram detector threshold 0.20,
  128 bins (was 0.05, 256). This applies to the `scene_change_hash` and
  `scene_change_histogram` processors, `mediamolder go-scene-detect`, and
  the GUI. Detector weights must be finite and non-negative with at least
  one non-zero, and `kernel_size` must be odd and at least 3 (0 = auto).
- **`go_scene_detect` is pure Go.** The libswscale resize
  (`internal.ResizeBGR24`, `ResizeGRAY8`) is replaced by ports of
  OpenCV's `INTER_LINEAR` and `INTER_AREA`; the package no longer uses
  cgo. `internal.Canny`, `Calc` and `Correlation` are replaced by
  `Canny(gray, w, h, low, high)`, `CalcHist` and `CompareHistCorrel`.
- **`scene_change_mc` reports two hard cuts closer than `min_scene_len` as
  two hard cuts.** They were merged into one `dissolve` span from the
  first cut to the second, which hid that both are cuts and where the
  second scene starts. A dissolve, fade or wipe closer than
  `min_scene_len` to another transition still merges with it.
- **`scene_change_mc` scores a hard cut between busy shots by its
  thumbnail step.** A hard cut's score was the rise of the lag-1 ratio
  above the frames around it. Between two shots that both predict poorly
  the ratio does not rise, so real cuts scored as low as 0.03, and a
  reader that filters on score would drop them. Such a cut now scores
  the share of its thumbnail step above the largest step within three
  frames, when that is the larger of the two. On a 42-minute drama episode
  15 hard cuts change score, the lowest hard-cut score rises from 0.03 to
  0.30, and no event is added or removed.
- **`scene_change_mc` keeps a hard cut that follows a gradual transition.**
  A hard cut fewer than `min_scene_len` frames after the end of a
  dissolve, fade or wipe was merged into it, so the span ran on to the cut
  and the scene the cut starts was not reported. The cut is now its own
  event and the gradual transition keeps its own end. A gradual transition
  that follows a hard cut still merges with it, into a span that starts on
  the cut. On a 42-minute drama episode four hard cuts become scene starts
  again; a 28-clip labelled set is unchanged.
- **`scene_change_mc` detects cuts and dissolves with a new default
  analysis.** Hard cuts are isolated spikes of the lag-1 inter/intra cost
  ratio, and dissolves and fades are runs in which a 32×18 thumbnail of
  the frame travels in a straight line from the old scene to the new one;
  fast pans are recognised and ignored. Wipes are runs in which each
  thumbnail cell changes once and stays changed. A cut with one mixed
  frame, a "stepped" dissolve on repeated-frame content, and a cut into a
  burst of flash frames are each reported as one span. A graphic stinger
  (wipe on, hold, wipe off) is two transitions, into the held graphic and
  out of it. A dissolve from a calm shot into one in
  fast motion is found by comparing the transition with each flank
  separately. A wipe's bounds extend to where the picture settles,
  so a graphic that shrinks away slowly is covered to its last frame. There is no score threshold to tune for cuts. On 28 sports
  and drama clips with 132 hand-verified scene markers, at default
  settings, the detector went from 52 markers found with 9 other
  detections to 126 found with 4 other detections. A marker
  counts as found when a transition starts within 2 frames of it or
  spans it.
  See [docs/scene-detection.md](docs/scene-detection.md#the-motion-compensated-detector-scene_change_mc).
- **`scene_change_mc` events carry `start_frame` and `end_frame`.**
  `start_frame` is the first frame of the new scene for a hard cut, or the
  first frame of the transition otherwise; `end_frame` is the first clean
  frame of the new scene. `frame_index` and `dissolve_frames` are unchanged:
  for a transition `frame_index` is still the last clean frame of the old
  scene, one before `start_frame`.
- **`scene_change_mc` staged long-dissolve analysis is opt-in.** It runs
  when `coarse_prediction_distance`, `refined_prediction_distances` or
  `fullres_refine` is set. Without them the detector scans lag 1 only and
  keeps no pictures, about 7 KB per frame at any resolution: a
  5,355-frame 1080p clip went from about 21 GB to 190 MB of memory.
  `threshold`, `excess_threshold` and `agg_window` now only seed the
  staged analysis; hard cuts always come from the default analysis.
- **`scene_change_mc` `min_scene_len` merges close transitions into one
  span**, from the last clean frame before the first one to the first
  clean frame after the last one. Events closer than the minimum were
  previously emitted, and raising the value could drop well-separated
  cuts.
- **`scene_change_mc` computes frame costs on all CPU cores.** The same
  1080p clip takes 68 s instead of 327 s; costs are identical to the
  sequential scan.
- **`scene_change_mc` prepares frames on all CPU cores.** Colour
  conversion, the thumbnail and the half-size picture were made one frame
  at a time on the graph's goroutine, which kept the cost workers waiting.
  They now run on the same workers. A graph that decodes a 5,355-frame
  1080p clip into the detector takes 29 s instead of 48 s on a 10-core
  machine, with identical output. Its peak memory rises from about 250 MB
  to about 500 MB, because each worker holds one full-size picture. A
  frame that cannot be converted is reported by a later `Process` call or
  by `Close`, not by the call that passed it.
- **Exported type `YOLOv8Detector` is now `YOLODetector`.** The ONNX
  detector lives in `processors/yolo_onnx.go`. `yolo` and `yolo_v8`
  both register it.

### Fixed

- **`YOLODetector.Close` reports a failed release.** `Close` always
  returned nil, whatever onnxruntime said when the session and its
  tensors were freed. It now returns those errors, joined. A failed
  `Init` still reports its own error only.

- **Number params refused for their Go type.** `scene_change`
  `threshold` given as a Go `int`, `log_every` on `frame_counter` and
  `frame_info` given as an `int64`, `pts_threshold` on `scene_change`
  given as an `int64`, and `fps` and `count` on `split_manifest_writer`
  given as an `int64` all failed Init with "must be a number, got int64"
  or the like. Each now takes any Go integer or float type. Along with
  that, values that used to be dropped or cut without a word are refused
  by name: a `log_every`, `pts_threshold` or `count` that is negative or
  fractional (a negative `log_every` meant 1, `2.7` meant 2), a negative
  `fps`, and a `threshold` or `fps` that is NaN or infinite, which passed
  the range check and then never matched anything. `0` or unset still
  means the default. A whole number too big for the param now says "is
  too large" where it said "is not a whole number".
- **`vidi_analyzer`: number params given as a Go `int`.**
  `process_every`, `buffer_frames`, `jpeg_quality`, `time_base_num`,
  `time_base_den` and `timeout_s` were read only as the `float64` JSON
  gives, so a Go caller's `"process_every": 3` or `"timeout_s": 60` was
  dropped without a word and the default was used. They now take any Go
  integer or float type. A value that is negative or not a number, a
  fractional value for any but `timeout_s`, or a `jpeg_quality` above
  100, was ignored or truncated before, and is now an Init error naming
  the param. `0` or unset still means the default.
- **`sequence_editor`: numbers given as a Go `int`.** Every number in
  the params was read only as the `float64` JSON gives. A Go caller's
  `"width": 1280` failed Init for want of a width, and an `int` clip
  time, transition duration, `sample_rate` or top-level `duration` was
  read as unset without a word. Every number now takes any Go integer or
  float type. A field holding something that is not a number, or a
  `width`, `height`, `sample_rate`, `channels` or `time_base` entry that
  is negative or fractional, was ignored or truncated before, and is now
  an Init error naming the field. A `null` is still unset. `time_base`
  given as a Go `[]int` was ignored for the default, and is now read. A
  `time_base` entry of 0 is refused: frames were stamped in 1/90000 while
  the output stream was declared with the time base as given.
- **`bitstream_trace`: number params given as a Go `int`.** `max_packets`
  and the numeric entries of `unit_types` were read only as the `float64`
  JSON gives, so a Go caller's `"max_packets": 25` traced every packet
  and a numeric unit type was left out of the filter, without a word; a
  `packet_range` of Go ints was refused as invalid. All three now take
  any Go integer or float type. A `max_packets` or unit type that is
  negative, fractional or not a number was ignored or truncated before,
  and is now an Init error naming the param. `unit_types` and
  `packet_range` given as a Go slice other than `[]any`, such as
  `[]string` or `[]int`, were ignored, and are now read.
- **TwelveLabs processors: number params given as a Go `int`.**
  `poll_interval_s`, `poll_max_interval_s`, `max_concurrent`,
  `request_timeout_s`, `temperature`, `window_s`, `page_limit`,
  `min_score` and `interval_s` were read only as the `float64` JSON
  gives, so a Go caller's `"max_concurrent": 4` or
  `"request_timeout_s": 60` was dropped without a word and the default
  was used. They now take any Go integer or float type. A value that is
  negative or not a number, a fractional `max_concurrent` or
  `page_limit`, or a `max_concurrent` above 64, was ignored or truncated
  before, and is now an Init error naming the param.
- **`face_detect`: `every` and `conf` given as a Go `int`.** Both were
  read only as the `float64` JSON gives, so a Go caller's `"every": 5`
  analysed every frame and `"conf": 1` left the default threshold,
  without a word. Both now take any Go integer or float type. A value
  that is negative or not a number, or a fractional `every`, was ignored
  or truncated before, and is now an Init error naming the param.
- **`yolo`: `conf` and `iou` given as a Go `int`.** Both were read only
  as the `float64` JSON gives, so a Go caller's `"conf": 1` or `"iou": 1`
  was dropped without a word and the default was used. Both now take any
  Go integer or float type. A value that is negative or not a number was
  ignored before, and is now an Init error naming the param. `0` or
  unset still means the default.
- **`yolo`: `process_every` and `pad_value` given as a Go `int`.** Both
  were read only as the `float64` JSON gives, so a Go caller's
  `"process_every": 3` ran inference on every frame and `"pad_value": 0`
  left the fill at 114, without a word. Both now take any Go integer or
  float type. A `process_every` that is negative, fractional or not a
  number was ignored or truncated before, and a `pad_value` that is not a
  number was ignored; each is now an Init error naming the param. The
  `yolo_v8` alias still ignores `pad_value` whatever it holds.
- **`yolo`: `num_classes` given as a Go `int`.** The param was read only
  as the `float64` JSON gives, so a Go caller's `"num_classes": 5` was
  dropped without a word: the count was not checked against the model,
  and the `yolo_v8` alias fell back to 80 classes on a model with a
  dynamic shape. `num_classes` now takes any Go integer or float type.
  A value that is negative, fractional or not a number was ignored or
  truncated before, and is now an Init error naming the param.
- **`yolo`: `input_size` given as a Go `int`.** The param was read only
  as the `float64` JSON gives, so a Go caller's `"input_size": 1280` was
  dropped without a word: the size was not checked against the model, and
  setting it with `input_width` or `input_height` was not refused.
  `input_size` now takes any Go integer or float type, like the other
  size params. A value that is negative, fractional or not a number was
  ignored or truncated before, and is now an Init error naming the param.
- **`sequence_editor`: a `time_base` entry that is not a number.** A
  graph whose `format.time_base` held anything but two numbers, such as
  `[1, "90000"]`, crashed the process with a panic at Init. It is now an
  Init error naming the param.
- **An audio encoder's first packets are written.** An encoder with a
  delay stamps its first packets below zero: AAC gives one at -1024
  samples, AC-3 at -256, MP3 one or two. The sink cuts packets from
  before zero, which is how audio ahead of an input-side `-ss` is
  removed, and it cut these too. Every AAC, AC-3, E-AC-3, MP2, MP3 and
  Opus stream that was encoded without an output `-ss`/`-t` lost its
  first packet (27 ms of audio for AC-3) and, in MP4, the packet the
  muxer takes the encoder delay from. The cut now starts below the
  encoder's own delay (`EncoderContext.InitialPadding`). After an input
  seek the output starts at zero where it started up to a frame late.
- **`ar`, `ac`, `channel_layout` and `sample_fmt` on an audio encoder now
  convert the audio.** They only relabelled it: `-ac 2` on a 5.1 source
  wrote the six channels out under a header of its own choosing, and
  `-ar 16000` wrote every 48 kHz sample into a file marked 16 kHz, so it
  played at a third of the speed. The `aformat` node the runtime puts in
  front of an audio encoder now carries what the encoder node asks for,
  as the `ffmpeg` program's does, with or without a filter of yours
  before it. A channel count is resolved to a layout the encoder lists
  before FFmpeg's default for the count, and a mix-down uses the stream's
  own mix levels.
- **Audio is conformed to what its encoder accepts.** Where the encoder
  node asks for nothing, the same node offers the encoder's own lists of
  sample formats, rates and layouts, and libavfilter picks the closest.
  A 5.1 source to an encoder that only takes stereo (MP2, MP3), or a rate
  the encoder does not take (44.1 kHz to Opus), failed when the encoder
  was opened. This replaces a table of one sample format for each of
  thirteen encoders; any other encoder got no conversion at all. An
  encoder that takes more than one format is now given the one closest to
  the source, so FLAC from a 24-bit source stays 24-bit.
- **An audio encoder is opened in the layout of the audio it is given.**
  It was opened in the default layout for the channel count, so a
  `5.1(side)` source was written as `5.1`.
- **An audio encoder's frame size comes from the encoder.** The size was
  a per-codec constant, wrong where it depends on the rate: MP3 below
  32 kHz takes 576 samples, not 1152, and Opus takes 20 ms at its rate.
  The opened encoder's size is now set on the filter graph in front of
  it, and the `asetnsamples` filter that node ended with is gone.
- **Validation no longer reports a source sample rate the encoder does
  not take as an error**, nor warns of a missing downmix when the encoder
  node asks for the channels itself: the runtime converts both.
- **`convert-cmd` keeps `-channel_layout` and `-sample_fmt` on an
  output.** `-channel_layout` (and `-ch_layout`) was taken for an unknown
  global option and `-sample_fmt` was dropped. Both now reach the audio
  encoder, as `-ar` and `-ac` do, and `-channel_layout:a:N` is one
  stream's.
- **A filter that mixes an AC-3 or E-AC-3 stream down now uses the
  stream's mix levels.** `aformat`, `aresample`, `amix` with inputs in
  different layouts, and any filter libavfilter adds a downmix to, mixed
  5.1 audio with libswresample's default levels, 1/√2 for centre and
  surround. The stream carries its own, and the `ffmpeg` program has used
  them since FFmpeg 8.0, so the output differed from the program's. Each
  filter node's graph is made before the first frame and the levels come
  with the frames; the graph is now set up again when a frame's downmix
  information is not what it has, including when it changes partway. A
  filter with several inputs waits for the first frame of each audio input
  before it starts. Output is byte-identical to an `ffmpeg` 8.1 program's
  on AC-3 and E-AC-3 5.1 with each downmix type.

- **Audio filters on a stream in a layout that is not the default for its
  channel count.** A graph with any audio filter failed on such an input
  with "Changing audio frame properties on the fly is not supported" and
  `Invalid argument`. Each filter's source was set up from the channel
  count, which means the default layout: `5.1` for six channels. AC-3,
  E-AC-3 and DTS decode to `5.1(side)`, so 5.1 audio in those codecs could
  not pass through a filter, and neither could FLAC, WAV or MOV audio
  stored in such a layout. The source now takes the stream's own layout,
  and a filter fed by another filter takes the layout that filter gives.
  A stream with only a channel count still gets the default, as the
  `ffmpeg` program guesses one.

- **`av`: `SamplePlaneF32` on a frame with no buffers.** For a frame that
  named more than eight channels but had no sample buffers, a plane past
  the eighth was read from the memory after the frame's built-in data
  pointers, and could come back as a slice over it. It now returns nil,
  as the new `SamplePlane` does.
- **`seek_timestamp` now makes an input's `ss` an absolute timestamp.**
  The container's start time was added to `ss` whether or not
  `seek_timestamp` was set, so on a file that starts at 1.4 s, `ss` 1.8
  with `seek_timestamp` sought to 3.2 s. It now seeks to 1.8 s, as
  `ffmpeg -seek_timestamp 1 -ss 1.8` does, and `t` counts from there. A
  graph that sets `seek_timestamp` on a file with a non-zero start time
  reads from a different place than before. With `copy_ts` the stop time
  is unchanged, as in FFmpeg.
- **Software decoders in a graph use all CPU cores by default.** A source
  with no `threads` setting decoded on one thread, although the
  documentation said 0 means automatic. It now gets libavcodec's automatic
  count, as the ffmpeg CLI does. Decoding a 5,355-frame 1080p H.264 clip
  takes 5 s instead of 23 s on a 10-core machine; a graph whose other
  nodes already use every core gains little. Frame threads hold more
  pictures, 80–200 MB more at 1080p in the graphs measured. Set `threads`
  to 1 on the source or in `global_options` for the earlier behaviour.
  `SecurityConfig.MaxThreads` still caps the count. Hardware decoders and
  `av.OpenDecoder` are unchanged; `av.DecoderOptions.ThreadCount` takes
  the new `av.ThreadsAuto`.
- **`go_scene_detect` matches PySceneDetect's arithmetic.** An audit
  against PySceneDetect 0.7.2 and OpenCV 5.0.0 found the port diverged in
  these places, all now fixed:
  - Auto-downscale used a truncated integer factor and a box filter
    (1920 × 1080 → 274 × 154). It now uses the float factor, rounded
    dimensions, and OpenCV's `INTER_LINEAR` (→ 256 × 144).
  - Hue, saturation, luma and grey used floating-point formulas. They now
    use OpenCV's integer code; 31,684 colours near the red wrap point no
    longer get hue 180 where OpenCV gives 0 or 179.
  - The content and adaptive detectors skipped the first frame, so a cut
    exactly `min_scene_len` frames into the file was dropped.
  - The adaptive detector measured `min_scene_len` to the newest frame
    instead of the target frame, and `luma_only` did not change the
    weights.
  - The threshold detector rounded the cut position half away from zero
    (Python rounds half to even), ignored `method` on the first frame,
    and did not truncate the threshold to an integer.
  - Edge detection used sigma 0.33, float thresholds, an L2 gradient and
    one-pass hysteresis. It now follows `cv2.Canny`. With a
    `StatsManager` attached, `delta_edges` is recorded even at weight 0.
  - The histogram detector reported correlation 0 for two histograms
    with no variance; OpenCV reports 1, which is not a cut.
  - A `min_scene_len` in seconds was rounded to a frame count. It is now
    compared as elapsed time: `"0.5s"` at 25 fps needs 13 frames.
  - The hash detector resized with libswscale; it now uses OpenCV's
    `INTER_AREA` on `BGR2GRAY`.
- **Scene detector processors read `"min_scene_len": 15` as 15 frames.**
  A JSON number arrived as a float and was taken as 15 seconds. Whole
  numbers are now frames; a fractional number or a string like `"0.6s"`
  is a time.
- **`scene_change_mc` reads `"min_scene_len": 15` as 15 frames.** It
  was missed when the other scene detectors were fixed, and still took a
  whole JSON number as seconds: 15 became 375 frames at 25 fps. A
  fractional number or a string like `"0.6s"` is still a time.
- **`go_scene_detect` rejects a `min_scene_len` that is not finite.**
  `ParseMinLength` accepted NaN and infinity. No elapsed time compares
  as at least NaN, so such a length suppressed every cut without an
  error. `FlashFilter.MaxBehind` no longer returns a negative buffer
  length for a negative minimum.
- **GUI: the threshold detector's minimum fade-out length takes a
  duration.** The Inspector offered a number field, so a graph with
  `"min_out_length": "0.2s"` showed as empty and could only be edited as
  frames. It is now a text field that takes frames, `0.2s` or a
  timecode, like minimum scene length. The ceiling method's label said
  `avg > threshold`; the detector tests `avg ≥ threshold`.
- **`mediamolder go-scene-detect --luma-only` takes effect.** The flag
  was ignored by the content detector and only renamed a metric for the
  adaptive detector.
- **`SceneManager` rejects a crop that starts outside the frame**
  instead of silently analysing the whole frame.
- **`scene_change_mc` motion search no longer inherits a wrong vector.**
  Each block's search started only from the median of its neighbours'
  vectors. One wrong vector then spread across the frame, because every
  later block started from it and counted vector bits from it. The search
  now also tries each neighbour's own vector and the zero vector, as
  x264's does. In one still aerial shot 4,853 of 7,788 blocks took vectors
  over 4 pixels on a single frame, and the frame was reported as a hard
  cut; it no longer is. Lag-1 ratios fall wherever the search had gone
  wrong (by more than 0.05 on 18 % of the frames of a 27-clip set, and
  never rising by more than 0.012), so the values in `cost_matrix_csv`
  and the scores of hard cuts change. Two
  thresholds that compare the ratio inside a transition with the ratio
  around it follow the new values: 0.10 instead of 0.14 for a wipe, and
  0.04 instead of 0.07 when a dissolve's ends are extended. A cut with one
  mixed frame is still found when that frame is mostly the old scene and
  its own ratio is under 0.75, provided its thumbnail lies between its
  neighbours'. On that labelled set the detections are unchanged apart
  from one dissolve whose end is two frames later.
- **`scene_change_mc` no longer measures a shot against the shot before a
  cut.** A dissolve or wipe has to stand out from the frames on either side
  of it: the thumbnail moves faster and prediction is worse inside. Those
  frames were taken 12 on each side, across a hard cut when one fell among
  them. A still shot before a cut then made animation in the new shot look
  like a wipe, and the cut and the wipe merged into one dissolve span. The
  flanks now stop at a cut, and a hypothesis that fills a shot from cut to
  cut is rejected. On a 42-minute drama episode a cut to an animated logo
  is a hard cut again, and a 24-frame shot between two cuts is two hard
  cuts where it was one dissolve. One cut there is followed two frames
  later by a fade up from a dark frame; the fade is now found, so the event
  is a dissolve from the same start frame. A 28-clip labelled set is
  unchanged.
- **`scene_change_mc` no longer reports a change inside one shot as a
  dissolve.** A door opening onto daylight or a figure crossing the lens
  moves the thumbnail the way a dissolve or wipe does, and passed every
  gate. It ends on the picture it started from, so a dissolve or wipe is
  now dropped when the picture's edges before it and after it line up: a
  correlation of 0.50 or more between the luma gradients of the two clean
  frames. Pieces of one transition are compared as one span, and a fade is
  not compared, since black has no edges. On a 42-minute drama episode
  three dissolves reported inside one shot are gone, two hard cuts that
  were followed by such a change are hard cuts where they were dissolve
  spans, and a dissolve that ran from a white flash through the next 25
  frames of the shot ends with the flash. A 28-clip labelled set is
  unchanged. A dissolve between two shots with the same framing, such as a
  locked-off time lapse, is no longer reported.
- **`scene_change_mc` no longer reports a hard cut on a keyframe.** At a
  keyframe the encoder renews the fine detail of a dark or soft shot, and
  the previous frame predicts the new one as badly as at a cut although
  the picture has not changed. A hard cut now also needs the thumbnail to
  move at least 0.8 times as far as on any frame within three of it. On a
  42-minute drama episode this removes two false cuts, both on a multiple
  of the 48-frame keyframe interval, and no real one: the weakest of the
  other 889 reported cuts measures 1.28.
- **`scene_change_mc` finds hard cuts between two shots that both predict
  poorly.** Dark, grainy and hand-held shots hold the lag-1 ratio at 0.5
  to 0.95 throughout, so a cut between two of them is not 0.30 above the
  frames on either side and was missed. Such a cut is now reported when
  the ratio reaches 0.95 and the thumbnail jumps twice as far as on any
  frame within three of it. On a 42-minute drama episode this finds nine
  more cuts, all real, and nothing in a 28-clip sports and studio set.
- **`scene_change_mc` finds weaker hard cuts between busy shots.** A cut
  between two shots that both move a good deal jumps the thumbnail less
  than twice as far as the frames around it. Light flashing over one shot
  jumps as far, so such a cut was not reported. The two differ in the
  picture's edges: a flash leaves them in place and a cut moves them all.
  A hard cut is now also reported at a ratio of 0.95 with a jump of 1.3
  times the neighbouring steps, when the correlation between the
  thumbnail's luma gradients before and after is 0.30 or less. On a
  42-minute drama episode this finds eleven more cuts, all real, with a
  correlation of 0.13 or less; flashing emergency lights in the same
  episode measure 0.58 to 0.98. Ten are reported as hard cuts and one as
  the start of the dissolve that follows it. A 28-clip labelled set is
  unchanged.
- **`scene_change_mc` finds hard cuts next to a shot in fast motion.** A
  cut out of a fast-moving shot was never reported, because the frames
  before it predict as badly as the cut does. A cut into one was reported
  only when the thumbnail jumped 2.5 times as far as on any frame within
  three of it, which a hand-held or panning shot does not allow. Both are
  now reported when the lag-1 ratio is at least 0.90 and 0.30 above the
  calm side, the thumbnail jumps 1.5 times as far as on any frame within
  three, and no shift of the previous picture removes more than 55 % of
  the jump. A pan or other motion that starts or stops within a shot fails
  the thumbnail tests.
- **`scene_change_mc` reports a fade-in after any black or white run.** A
  fade-in was typed only when the run before it had been faded into, and
  then only as a one-frame marker, so a fade-in after a cut to black or at
  the start of the stream was reported as a `dissolve`. The ramp out of
  every run is now measured the way the ramp into it is, and passes
  `fade_in` to the transition that covers it. Where no transition covers
  it, the event runs from the last black frame to the first frame brighter
  than 32 (darker than 224 after white). A stream that opens on a black
  run shorter than `min_scene_len` starts inside the fade and reports no
  fade-in from that run.
- **A graph ending in a `filter_sink` no longer holds every frame in
  memory.** Frames sent to a sink-only filter graph (`nullsink`,
  `anullsink`) were queued and never processed, about 3 MB per 1080p
  frame for the whole run. A 522-frame 1080p clip through `nullsink`
  peaked at 1.3 GB; it now peaks at 61 MB. For the same reason an
  `av.NewSinkFilterGraph` chain ending in a sink, such as
  `metadata=mode=print:file=…,nullsink`, processed no frames at all; it
  now processes each frame as it is pushed.
- **`scene_change_mc` reports an analysis failure.** `Close` wrote no
  events and returned no error when the analysis failed, so a failed run
  looked like a clip with no transitions.
- **`scene_change_mc` no longer reports a fade-in at the last frame** when
  a black or white run lasts to the end of the stream.
- **`scene_change_mc` accepts fades to white with a curved ramp.** The
  ramp's straightness check squared R² twice, so the bound was about 0.775
  rather than 0.60 and an accelerating fade to white was not reported.
- **`smartcopy` keeps the source's colour description on the frames it
  re-encodes.** The boundary encoder opened with colour unspecified, so
  its parameter sets carried no colour range, primaries, transfer, or
  matrix while the copied frames kept the source's. A trimmed file could
  change colour signalling partway through, and report none at stream
  level when the cut started off a keyframe. The boundary encoder now
  takes all four values and the chroma sample location from the source,
  and the matching encoder options are no longer overridable. New
  `av.EncoderOptions.ColorRange`, `ColorSpace`, `ColorPrimaries`,
  `ColorTransfer`, and `ChromaLocation`, and `av.StreamInfo.ChromaLocation`.
- **`go_processor` nodes that return a new frame without metadata now
  forward that frame.** The runtime only swapped in the processor's output
  when the processor also returned metadata. Otherwise it sent the original
  frame downstream and leaked the new one. A cropping processor's output
  never reached the encoder: a following `scale` squashed the full frame
  instead. Dropping a frame while returning metadata no longer panics.
  Frames held in a lookahead delay buffer are released when the handler
  returns early, instead of leaking.
- **smartcopy: constant-rate sources give constant-rate cuts.** Re-encoded
  packets took their first DTS values from the priming GOP (a jump of
  several frames at the head), and a copied keyframe whose leading pictures
  were re-encoded kept a DTS two frames early, which the monotonic clamp
  turned into 1-tick and 2001-tick steps. Every DTS step is now one frame
  for H.264 (closed and open GOP) and HEVC cuts, so `stts` has one entry and
  completed-file probes no longer call the cut variable frame rate.
- **smartcopy: HEVC cuts keep `hvc1` and decode in AVFoundation.** The
  boundary VPS/SPS/PPS are renumbered to free ids and appended to the output
  hvcC, with the re-encoded slice headers renumbered to match, instead of
  travelling in-band under `hev1`, which AVFoundation does not decode.
- **Re-encoded audio trims keep the head of the window.** The auto-inserted
  `atrim` is now followed by `asetpts=PTS-STARTPTS` (unless `copy_ts`) and
  the sink no longer applies its packet-level ss/to drop or start shift to
  that stream (segment re-anchors still apply), so the encoder's priming packet (AAC: -1024 samples) and, for a
  start that is not sample-aligned, the packet holding the window's first
  samples reach the muxer. AAC output now starts at 0, lasts exactly the
  window and decodes identically to `ffmpeg -af atrim,asetpts -c:a aac`;
  it used to begin one AAC frame late behind a 21 ms empty edit.
- **smartcopy: re-encoded boundary GOPs now decode, and open-GOP cuts keep
  every in-window frame.** Boundary packets were forwarded as Annex B with
  parameter sets the output never carried, so every re-encoded frame was
  dropped or garbled next to the copied interior (H.264 and HEVC, MP4 and
  MOV). Re-encoded packets are now re-framed to the source's NAL framing;
  with libx264 the boundary SPS/PPS take a free id and join the output avcC;
  for HEVC they are renumbered into the output hvcC (see the `hvc1` entry
  above); with other H.264 encoders they travel in-band with the source's
  parameter sets re-inserted on copied keyframes and an `avc3` sample entry. GOPs are classified by presentation span, so leading
  pictures of open GOPs are neither dropped nor copied against missing
  references; splices use BLA (HEVC) or in-place POC / frame_num
  renumbering (H.264). Re-encoded packets carry durations and display-order
  DTS so the MP4 edit list and timeline stay intact. Covered by decode-based
  tests on generated H.264/HEVC, open/closed-GOP, MP4/MOV fixtures.
  `smartcopy_global_header` is ignored (placement is derived from the
  source) and the GUI toggle is gone.
- **Source node tolerates decoder errors the way ffmpeg does.** A packet a
  decoder rejects mid-stream (a damaged AC-3 frame in a camcorder transport
  stream, a slice with a bad header) used to end the whole run with a bare
  `averror(-16976906): Error number -16976906 occurred` — a 40-minute tape with
  two bad audio frames produced nothing. The graph source now skips such
  packets and counts them in the node's `Errors` metric (one summary log line
  per damaged stream), like ffmpeg's decode loop; a stream that stops
  decoding altogether (1000 consecutive failures) still fails the run, and the
  new `global_options.exit_on_error` restores abort-on-first-error (`-xerror`).
  A demuxer-flagged corrupt packet is logged and still handed to the decoder,
  as in ffmpeg without `-fflags +discardcorrupt`.
- **AAC/AC-3 parser error codes are named.** libavcodec's private
  `AAC_AC3_PARSE_ERROR_*` codes (which `av_strerror` cannot render) now read
  e.g. `AC-3/AAC parser: frame sync error (AAC_AC3_PARSE_ERROR_SYNC)`, with
  `av.IsCodecParseError` and `av.ErrCodeAACAC3Parse*` for callers.
- **An aborted run no longer leaks the frames left on its edges.** When a
  node fails, the scheduler cancels the others; a consumer returning on
  cancellation left its inbound buffer as it was, and the libav frames and
  packets in it were never released. The scheduler now drains every edge
  after the last node returns and releases what is left (LeakSanitizer found
  decoded audio frames stranded on a source→encoder edge).
- **go_processor `Close()` errors reach `Run`.** A processor that does its
  real work at close time (a transcriber flushing its buffer, a file-writing
  hook) could fail silently; the joined close errors are now the run's error
  when nothing earlier failed. An earlier run error still wins.
- **Bitstream trace POC correctness.** HEVC dependent slice segments (which
  carry no `slice_pic_order_cnt_lsb`) no longer poison the prevTid0 state —
  they reuse the picture's POC and inherit the independent segment's record
  fields; and H.264 pictures carrying `mmco5` now report the post-reset
  PicOrderCnt (0) per Rec. H.264 §8.2.1 instead of the pre-reset value.

- **Bitstream trace: unit classes and packet time for rate analysis.** Every
  reported unit now carries a `class` — `vcl` (coded picture data), `ps`
  (parameter sets), `sei` (SEI / AV1 metadata), `other` — and every packet a
  `time` in seconds (pts through the stream time base), in JSON and as CSV
  columns. Plotting bit rate over time, or separating picture payload from
  SEI overhead, becomes a one-line aggregation over the CSV; the guide shows
  a pandas recipe. See [docs/bitstream-trace.md](docs/bitstream-trace.md).

### Changed

- **Bitstream trace: coded pictures are typed records (schema
  `mediamolder.bitstream_trace/2`).** H.264/H.265 slice units now report a
  fixed-schema `picture` object (slice type, derived `poc`, `frame_num` /
  `segment_address`, `lsb`, `pps`, `qp_delta`, ref counts, `idr_pic_id`,
  `field`) instead of a free-form `summary` map, and the CSV format fills
  dedicated picture columns (`pic_type` … `ref_l1`) instead of a quoted JSON
  blob — substantially smaller output on long streams and directly queryable
  columns. Other unit types (parameter sets, SEI, AV1 OBUs) keep their
  content summaries. See [docs/bitstream-trace.md](docs/bitstream-trace.md).

### Added

- **Derived Picture Order Count in bitstream trace slice summaries.** H.264 and
  H.265 slice summaries now carry `poc`, derived exactly as a decoder would
  (Rec. H.264 §8.2.1 — all three `pic_order_cnt_type` modes, lsb wrap and mmco5
  resets; Rec. H.265 §8.3.1 — prevTid0 tracking, IDR/BLA resets, continuity
  across mid-stream CRAs), from a per-stream tracker in the report layer that
  observes parameter sets and slices in decode order — including packets and
  units excluded by range or type filters, so the state never skews. This makes
  GOP/reference-structure timelines derivable from summaries alone.
  See [docs/bitstream-trace.md](docs/bitstream-trace.md).

- **CSV output for bitstream trace.** `bitstream_trace` and
  `mediamolder trace-headers` accept `output_format` / `--format` `csv`: one
  row per NAL unit / OBU with its packet context (index, timestamps, position,
  key frame), unit identity (offset, sizes, type, name, decomposed/skip/error),
  and the derived per-unit summary as a compact-JSON column — for spreadsheet
  and SQL workflows over long streams. Element-level detail stays json/jsonl-only,
  and the `unit_types` filter drops non-matching rows entirely.
  See [docs/bitstream-trace.md](docs/bitstream-trace.md).

- **`make build-gui-all` / `make test-all`.** One-stop build of the full-featured
  single binary: static FFmpeg plus every opt-in node family — `whisper_stt`,
  the ONNX nodes (`yolo_v8`, `face_detect`), and `raw_decode` — with the embedded
  GUI (`-tags=ffstatic,with_whisper,with_onnx,with_libraw`). The bundled LibRaw
  is built automatically when missing; libwhisper and the static FFmpeg tree are
  required as for the individual targets, and ONNX Runtime remains a
  runtime-only dependency. `make test-all` runs the suite with all three node
  tags. Previously the same binary required composing targets by hand
  (`make build-gui-whisper EXTRA_TAGS=with_onnx,with_libraw`).
  See [docs/build-and-packaging.md](docs/build-and-packaging.md).

- **Bitstream trace (`bitstream_trace` node + `trace-headers` CLI).** Packet-level
  NAL unit / OBU analysis for H.264, H.265 and AV1 — parameter sets, slice/frame
  headers, SEI messages, and optionally every syntax element with bit positions —
  written to a JSON, JSON Lines, or text report, with **no decoding**. An improved,
  machine-readable version of FFmpeg's `trace_headers` bitstream filter, built on
  the new cgo-free `cbs` package: a read-only Go port of libavcodec's Coded
  Bitstream framework whose element trace is validated byte-for-byte against
  `ffmpeg -bsf:v trace_headers` goldens (checked-in fixtures + reference-build
  captures) and fuzzed against hostile input. Unlike `trace_headers`, a malformed
  unit is recorded and parsing continues; units FFmpeg silently drops are listed
  with a skip reason; per-unit summaries (dimensions, profile, slice type, SEI
  inventory) make the report scriptable for ingest QC without walking the element
  trace. `--format text` reproduces FFmpeg's output for direct diffing.
  See [docs/bitstream-trace.md](docs/bitstream-trace.md).

- **Face-region visibility (occlusion) assessment.** `face.AssessFaceVisibility(img,
  bbox)` returns how much of a detected face is covered by something in front of it
  (a hand, a glass, another person) as a fraction in [0,1] — measured, not inferred: a
  portrait multiclass-segmentation model (MediaPipe Multiclass Segmentation, Apache-2.0,
  converted to ONNX — `scripts/convert-visibility-model.sh` is the reproducible recipe)
  labels a head-context crop, and anything inside the face box that is not face-skin or
  hair is coverage. The model is an OPTIONAL third session: bundles without it keep full
  detect/embed capability (`face.VisibilityAvailable` / `face.CheckVisibilityModel`
  report its own state), it loads lazily on first use, and it runs on the deterministic
  CPU provider — same input, same fraction, on every machine. Fetched + pin-verified by
  `scripts/fetch-face-models.sh` (hosted as the `face-visibility-model-v1` release
  asset). Default builds return `ErrUnsupported` as usual.

- **Smart-cut trimming (`codec_video: "smartcopy"`).** Frame-accurate clip
  trimming that re-encodes only the GOP(s) the cut points land in and
  stream-copies every whole GOP in between byte-for-byte — the interior is
  never re-degraded. The target keeps the source's codec, resolution, frame
  rate, pixel format, SAR, profile/level and bit rate. The trim window is
  given via the output's `options.ss`/`t`/`to`; optional boundary-encoder
  quality knobs (crf/preset/…) via `encoder_params_video`. New graph node
  kind `smartcopy` (`graph.KindSmartCopy`). Full GUI support: a **Smart copy
  (video)** palette entry and a properties panel exposing the boundary encoder
  (rate control, preset, tune, profile/level, raw params), an encoder override,
  and a global-header toggle. See [docs/smartcopy.md](docs/smartcopy.md).
- **Smart copy for PCM audio (`codec_audio: "smartcopy"`).** Sample-accurate,
  lossless audio trimming: interior packets are copied verbatim and only the
  boundary packets are byte-sliced at the exact sample. PCM only; compressed
  audio is rejected with guidance to use a `codec_audio` encoder (sample-accurate
  re-encode) or `copy` (packet-accurate). Full GUI support: a `Smart copy (audio,
  PCM)` palette entry and a dedicated properties panel (no tunable parameters —
  PCM boundary slicing has no encoder — pointing to the output's Timing section
  for the window).

### Changed

- **Re-encoded audio output trimming is now sample-accurate.** When an output
  has a trim window (`options.ss`/`t`/`to`) and its audio is re-encoded, an
  `atrim` filter is auto-inserted in front of the audio encoder (mirroring
  FFmpeg's filter-graph trim), so the cut lands on the exact sample instead of
  the nearest packet (previously off by up to ~21 ms per edge). Stream-copy
  audio stays packet-accurate. Also fixes `handleSimpleFilter` to treat a
  buffersrc EOF (a filter deciding it is done, e.g. `atrim` reaching its `end`)
  as graceful rather than a fatal error.

- **FFmpeg export is honest about capabilities FFmpeg lacks.** When a graph uses
  a node with no FFmpeg equivalent (any `go_processor` — face_detect, whisper_stt,
  yolo_v8, scene_change_mc, vidi/twelvelabs, …), `ffcli.Export` / `mediamolder
  export` / the GUI's "Export to FFmpeg" no longer emit a misleading command.
  The command value is a single-line `# No equivalent FFmpeg command — <node> has
  no FFmpeg equivalent.` notice (naming all such nodes) rather than a best-effort
  transcode that silently drops the unsupported work; the per-node detail remains
  in the `Unsupported` warnings. Every shipped example that uses a `go_processor`
  now stores this notice as its `ffmpeg_cmd` (replacing the old misleading
  commands and the ad-hoc "not possible in ffmpeg" strings).

### Added

- **GPU-accelerated face inference (CUDA / DirectML).** The `face` package's ONNX
  detector and embedder sessions now run on a GPU execution provider, selected by
  `MEDIAMOLDER_FACE_EP`: `cuda` (NVIDIA), `directml` (any Direct3D 12 GPU on
  Windows — NVIDIA/AMD/Intel), `cpu`, or the default `auto` (try CUDA, then
  DirectML, then CPU). Every path falls back cleanly to the CPU provider when the
  GPU one isn't available (a CPU-only onnxruntime build, no compatible GPU), so
  face analysis always works, and `face.ActiveExecutionProvider()` reports which
  provider is live so a host can surface "GPU" vs "CPU" to the user. Real
  acceleration requires an onnxruntime built with the chosen provider at
  `ONNXRUNTIME_SHARED_LIBRARY_PATH` — the CUDA (`…-gpu`) build for CUDA (plus the
  CUDA/cuDNN runtime), a DirectML build for DirectML; a single build carries at
  most one GPU provider, and with the plain CPU build inference stays on CPU.

- **Camera-RAW develop via LibRaw.** A new `raw` package decodes camera RAW
  (NEF/CR2/CR3/ARW/RAF/ORF/RW2/PEF/SRW/DNG) to a full, demosaicked 8-bit sRGB
  `*image.RGBA` through [LibRaw](https://www.libraw.org/) — real develop, not the
  embedded JPEG preview, and not libav's black RAW render. The decoder is gated
  behind the `with_libraw` build tag (`raw/decode_libraw.go`) with a pure-Go stub
  (`raw/decode_stub.go`) so the default build is unaffected; it runs a fixed,
  deterministic parameter set (camera white balance, sRGB, AHD demosaic, no
  auto-brightness, un-oriented) so a given file + pinned LibRaw version always
  yields the same raster. Surfaced as the `raw_decode` FrameSource graph node
  (`processors/raw_decode.go`), the `mediamolder raw-decode` / `raw-setup`
  commands, and a GUI palette entry + Inspector form (`GET /api/raw-capabilities`).
  LibRaw is bundled from pinned, SHA-256-verified source and linked statically by
  `scripts/bundle-libraw.sh` (we ship no binary); `make build-gui-libraw`. The
  test fixture `raw/testdata/sample.dng` is a self-authored CC0 RGGB-Bayer DNG
  (generator committed alongside it). See
  [docs/raw-decode-guide.md](docs/raw-decode-guide.md) and
  [docs/architecture/raw-decode.md](docs/architecture/raw-decode.md).
- **Face detection setup made bulletproof.** A new shared `internal/onnxrt`
  package **auto-discovers** the ONNX Runtime shared library in the platform's
  standard install locations (Homebrew prefixes, `/usr/local/lib`,
  `/usr/lib/*-linux-gnu`, …) using the correctly-named library
  (`libonnxruntime.dylib` / `.so`), so a plain `brew install onnxruntime` (or
  distro package) works with **no env var**. Both `face_detect` **and** `yolo_v8`
  use it, sharing a single process-global runtime init (which also fixes a latent
  double-`InitializeEnvironment` error when a graph used both ONNX nodes).
  A non-standard runtime can be pointed at via `face.SetONNXLib`, the new
  `ort_lib` param on `face_detect`, the `--ort-lib` CLI flag, or the GUI's "ONNX
  runtime library" browse field. `face.Available() error` now reports the
  specific reason analysis is unavailable (no models dir / model SHA mismatch /
  ONNX Runtime missing) instead of a generic message, and both the ONNX-runtime
  and pipeline initialisation are **retried on failure** rather than latching for
  the process lifetime — so correcting the models dir or runtime path in the
  long-running GUI takes effect without a restart. The GUI's models-directory
  field is now a folder browser (new `directory` mode in the file browser). New
  `mediamolder face-setup` command diagnoses readiness (build support, ONNX
  Runtime, models — SHA-verified) and prints the exact command to fix each gap,
  with `--fetch` to download the models; it exits 0 only when ready.

- **Face detection integration.** The native `face` package (YOLOv8-face detect
  → 5-point align → SFace embed) is now reachable end-to-end. A frame-level seam
  — `face.AnalyzeImage` / `face.DetectImage` / `face.AnalyzeImageOpts` with an
  `Options` struct, plus the shared `face.Record` serialisation type — lets
  callers analyse already-decoded frames (the existing path-based `face.Analyze`
  is refactored to use it; both — and any downstream consumer — are unchanged). New
  `mediamolder face-detect <image|video>` CLI command emits one record per face
  to JSONL / CSV / JSON, with `--every`, `--max-frames`, `--embeddings`,
  `--conf`, and `--models-dir`; it is in every build and degrades gracefully when
  the models are absent. New `face_detect` `go_processor` runs the pipeline over
  video frames (params `every` / `conf` / `embeddings` / `models_dir`), passing
  frames through and emitting per-face `Detection`s plus the rich `face.Record`
  slice under `custom.faces`. It also embeds the shared `fileWriteHook`, so an
  `output_file` / `output_format` param makes it **self-write** its detections —
  a still-image or video face-detection job is then just an input wired into one
  `face_detect` node with no media output (an analysis-only graph; a still image
  decodes as a single-frame video stream, so the same node handles both). The web
  GUI curates it in the palette ("Face detection") with a typed Inspector panel
  (including the output-file picker), and `FaceRecord` mirrors `face.Record`
  in the frontend types. Both the processor and the real `face` pipeline are
  gated behind `with_onnx`; `make build-gui-onnx` produces a GUI single-binary
  with the node. To break an import cycle, `face` now owns its `letterbox`
  helper (a verbatim, behaviour-preserving copy) instead of importing
  `processors`, making it a leaf package. Models are loaded as data, SHA-256
  pinned (`scripts/fetch-face-models.sh`), never linked. See
  `docs/face-detection-guide.md` and `docs/architecture/face-detection.md`.

- **`whisper_stt` speech-to-text node.** A new `go_processor` that transcribes
  an audio stream to timestamped text locally with
  [whisper.cpp](https://github.com/ggml-org/whisper.cpp) — offline, no network.
  It auto-resamples the input to 16 kHz mono, buffers it during processing, and
  runs a single transcription pass at end-of-stream while the audio passes
  through unchanged; each segment is emitted as `Metadata` on the event bus and
  an optional sidecar transcript is written in SRT / VTT / JSON / TXT. New thin
  CGO wrapper `av.WhisperModel` over `whisper.h` (with progress/abort callbacks
  bridged via `runtime/cgo.Handle`) and `processors/whisper_stt.go`, gated
  behind the `with_whisper` build tag; the SRT/VTT/JSON/TXT formatters in
  `processors/whisper_format.go` are untagged and unit-tested without
  libwhisper. Build with `make build-whisper`. MediaMolder ships neither the
  library nor any model — you supply both. See `docs/whisper-stt-guide.md`.
  The web GUI curates `whisper_stt` in the node palette ("Whisper
  speech-to-text") and gives it a typed Inspector panel (model file picker,
  language, transcribe/translate, beam size, word timestamps, threads, initial
  prompt, and output file/format). `make build-gui-whisper` produces a GUI
  single-binary with the node (static FFmpeg + dynamic libwhisper); the
  `whisperstatic` build tag (independent of `ffstatic`) links libwhisper
  statically instead.

- **`scene_change_mc` motion-compensated scene detector.** A new
  `go_processor` that detects hard cuts and — uniquely among the detectors —
  **cross-dissolves and fades with frame-accurate start/end bounds**. It runs
  an x264-style half-resolution lookahead (SATD motion estimation + intra
  cost) and reads dissolves as saturated plateaus in the inter/intra cost
  ratio across multiple reference distances, then refines candidate regions
  with a distance ladder, ramp-foot cross-distance consensus, forward/reverse
  edge narrowing, and complementary AC-energy and Y/U/V channel-mean signals;
  optional `fullres_refine` sharpens short-blend ends via a windowed
  re-decode. New package `lookahead/` (the ported x264 lowres engine) and
  `processors/scene_change_mc.go`; `av.DecoderContext.FlushBuffers`
  (avcodec_flush_buffers) added for post-seek re-decode. See
  `docs/scene-detection.md`. The web GUI curates `scene_change_mc` in the
  node palette and gives it a typed Inspector panel (threshold, coarse /
  refined prediction distances, dissolve and fade bounds, aggregation window,
  prediction-failure threshold, full-resolution edge refine, and an optional
  cost-matrix CSV debug log).

- **sequence_editor audio + crossfades.** The `sequence_editor` now mixes an
  audio stream alongside the composited video, derived from the same clips as the
  picture. Audio is opt-in: set the `format`'s `sample_rate` (and optionally
  `channels`, default 2). Each clip's `transition` auto-crossfades the audio
  across the same window (coupled by default), overridable per clip via
  `transition.audio` (`curve` / `duration` / `off`). Adds a native Go audio
  crossfade engine ([`acrossfade/`](acrossfade), curves ported from FFmpeg's
  `af_afade.c`), audio frame primitives in `av` (`NewAudioFrame`, fltp accessors),
  and the `processors.MultiStreamSource` interface so a FrameSource can emit both
  a video and an audio stream that route to separate encoders. The GUI's timeline
  editor gains an audio-output toggle and a per-clip crossfade-curve picker (fed
  by a new `GET /api/audio-transitions`). Documented in
  [`docs/architecture/transitions.md`](docs/architecture/transitions.md#audio-crossfades).

- **FrameSource render progress.** The `sequence_editor` FrameSource now records
  node metrics and emits periodic `rendered X / N frames` progress events while
  producing frames. Previously these source nodes
  were invisible during a run (no inbound loop ticked their metrics), so a slow
  render looked like a hang. The progress denominator is now the sequence's own
  duration rather than the (much longer) source files'. Adds the optional
  `processors.FrameSourceProgress` interface (`OutputFrameCount`). The GUI shows
  the per-node frame count/fps and an in-place progress line in the log panel.

- **GUI: sequence_editor timeline table editor.** The `sequence_editor` node's
  Inspector now edits the output format inline and opens its multi-track timeline
  in a wide, spreadsheet-style **Edit Timeline…** dialog (rows = clips; columns =
  `media_id`/`source_in`/`source_out`/`timeline_in`/`transition`), with buffered
  Apply/Cancel, live validation, a "Chain timeline" helper, and a transition
  picker fed by a new `GET /api/transitions` endpoint
  (`processors.SupportedTransitions`). Documented in
  [`docs/gui.md`](docs/gui.md#sequence-editor--timeline-table-editor).

- **Native Go transition engine** (`transition/` package, documented in
  [`docs/architecture/transitions.md`](docs/architecture/transitions.md)): the
  `sequence_editor` now composites non-dissolve transitions (wipes, slides,
  fades, circles, …) in pure Go — ported from FFmpeg's `vf_xfade.c` — instead of
  feeding the libavfilter `xfade` filter. Custom transitions can be added in Go
  via the `transition.Register` registry. Adds `av.Frame` plane access
  (`Plane`/`Linesize`/`PlaneWidth`/`PlaneHeight`), `av.NewVideoFrame`, and
  `Frame.CopyPropsFrom` to support pixel-level work in Go.

- **Video Editing Guide** (`docs/video-editing-guide.md`): task-oriented guide
  to assembling clips into a finished video with the `sequence_editor`
  FrameSource processor — the source-vs-timeline timing model, multi-track
  layering, the full transition set, mixed-resolution handling, and the GUI/CLI
  workflow. Linked from the README.

- **`sequence_editor` go_processor (FrameSource).** NLE-style timeline /
  sequence generator: declares a fixed output format and one or more tracks,
  places clips at explicit sequence times (`timeline_in` / `source_in` /
  `source_out`), and renders the highest-priority track covering each output
  time (upper track wins; gaps render black). Supports cuts, inserts,
  multi-cam selects, layering, and between-clip transitions: `dissolve` (a
  linear cross-fade) and the **full `xfade` transition set** (wipes, slides,
  fades, circles, …), composited per transition window. Unsupported transition
  names are rejected at load time. Introduces the `FrameSource` optional
  interface (`processors.FrameSource`): a `go_processor` with no inbound AV edge
  calls `Run(ctx, send)` instead of the per-frame `Process()` loop, opening its
  sources directly. Examples `testdata/examples/61_sequence_editor_dissolves.json`
  and `62_sequence_editor_wipe.json`; reference in
  `docs/go-processor-nodes.md`.

- **Remote backend user guide** (`docs/remote-backend-guide.md`): step-by-step
  guide for Tier 1 (single-machine `--mode=server`) and Tier 2 (distributed
  cluster) deployments; covers TLS, static token and OIDC auth, mTLS, S3
  presigning, capability routing, AWS-native stack, OTEL tracing, security
  checklist, and troubleshooting. Linked from README and `docs/gui.md`.
- **Distributed execution engine (Phase E).** Capability-aware routing:
  `WorkerRequirements.Region`, `WorkerCapabilities.Region`, `queue.TaskSatisfiedBy`,
  `ReceiveFilter.Region`; workers only dequeue tasks whose `requires.*` they
  satisfy. OIDC/mTLS auth: `internal/auth/oidc.go` — `OIDCVerifier` (JWKS-backed
  RS256, pure stdlib), `Middleware`, `NewMTLSTLSConfig`; wired into
  `apiserver.Options` via `--oidc-issuer`, `--oidc-client-id`, `--mtls-ca`.
  OTEL trace propagation: `Task.TraceContext map[string]string` injected by
  orchestrator and extracted by worker via `otel.GetTextMapPropagator()`.
  DynamoDB state adapter: `internal/distributed/state/dynamodb.go` — single-table
  design, pure-Go SigV4 (no AWS SDK), URI `dynamodb://host/table`, adds
  `dynamodb://` to `openState()`. Signed-URL output writers:
  `internal/storage/httpsink.go` — `HTTPSinkFS` buffers bodies and HTTP PUTs
  to presigned HTTPS URLs; `RouterFS` dispatches by scheme (`file://`, `https://`,
  `s3://`). New CLI flags: `--capabilities`, `--region`, `--oidc-issuer`,
  `--oidc-client-id`, `--mtls-ca`. Tests:
  `internal/auth/oidc_test.go` (JWT validation, middleware, mTLS config),
  `internal/distributed/queue/capability_test.go` (routing logic),
  `internal/distributed/state/dynamodb_test.go` (mock-server lifecycle tests).
- **Distributed execution engine (Phase D).** `fanout_dynamic` orchestration
  strategy: reads a `SplitManifest` JSON file (produced by a producer stage)
  from `params.manifest_uri` and materialises one child encode task per segment,
  rewiring each task's first input to a concat-demuxer entry with the correct
  `InPoint`/`OutPoint`. `gather` strategy: collects `Config.Outputs[0].URL` from
  all succeeded tasks in the source stage (sorted by `Task.Index`) and
  materialises a single stitch task with a concat-demuxer input listing all
  segments. `split_manifest_writer` go_processor (`processors/`) wraps the
  `scene_change` detector (`splitter: "scene_list"`) or divides a media file into
  equal-duration segments (`splitter: "byte_range"`); writes the manifest JSON to
  `params.output_file` on `Close()`. Segment output URIs are auto-assigned as
  `{storage.uri}/segs/{stageID}/{index:04d}.mkv`. End-to-end demo job at
  `testdata/demo-split-encode-stitch.json`. Three new orchestrator tests cover
  the fanout_dynamic wait-for-producer, manifest-driven spawn, and gather
  concat-assembly behaviours.
- **Distributed execution engine (Phase C).** Postgres state adapter
  (`internal/distributed/state/postgres.go`) with embedded SQL migrations
  (`internal/distributed/state/migrations/001_initial.sql`) and advisory-lock
  based leaderless reconciliation; NATS JetStream queue adapter
  (`internal/distributed/queue/nats.go`); SQS queue adapter
  (`internal/distributed/queue/sqs.go`, pure-Go SigV4 — no AWS SDK);
  `internal/distributed/reconciler` package that re-enqueues expired-lease tasks
  or moves them to the dead-letter queue; `GET /v1/jobs/{id}/dlq` endpoint;
  `--reconcile-interval` flag; `--queue` now accepts `nats://` and `sqs://`
  URIs; `--state` now accepts `postgres://` URIs. CI statelessness harness at
  `scripts/ci/statelessness/` proves two API instances sharing Postgres + NATS
  are fully stateless. SQLite compatibility fix: `ALTER TABLE … ADD COLUMN`
  duplicate-column error silently ignored on SQLite < 3.37.
- **Distributed execution engine (Phase B).** `pipeline.Job` document model
  (`schema/v1.4.json`); `internal/distributed/queue` (Queue interface +
  in-memory adapter); `internal/distributed/state` (Store interface + SQLite
  adapter via mattn/go-sqlite3); `internal/distributed/orchestrator`
  (AcceptJob, stage chaining, `single` and `fanout_static` strategies, retry
  logic); `internal/distributed/worker` (concurrent pipeline execution with
  lease heartbeating); `internal/distributed/apiserver` (Tier 2 HTTP server
  with `GET /v1/jobs/{id}/tasks` and SSE event-log replay). `mediamolder serve`
  gains `--mode=api`, `--mode=worker`, `--queue`, `--state`, and `--workers`
  flags. Tier 1 (`--mode=server`) is unchanged.
- **Tier 1 remote server (Phase A).** `mediamolder serve` starts a TLS-capable
  HTTP server that accepts pipeline job submissions via a REST API (`POST /v1/jobs`)
  and streams events to clients via Server-Sent Events. Supports bearer-token
  authentication, concurrent job management (with optional `--max-jobs` limit),
  transparent S3 presigning (pure-Go SigV4 — no AWS SDK), and opt-in file upload
  (`--enable-uploads`). Adds `mediamolder job submit|status|cancel|artifacts`
  CLI for headless submission. The GUI gains a **Backend** toolbar button to
  point the browser at a remote server. New packages: `internal/storage` (FS
  interface, file:// and S3 adapters, PresignResolver, UploadStore) and
  `internal/server`. Docs: `docs/remote-server.md`, `docs/openapi-server.yaml`.

### Fixed
- **`sequence_editor` video positions clips with a demuxer seek, not a
  decode of the whole prefix.** The video clip reader reached `source_in` by
  decoding from the start of the file and counting frames at the nominal
  rate, so a clip minutes into a large capture cost minutes of decode before
  its first frame (a window one hour into a 2 h DV-in-AVI capture took
  ~2m24s to produce its first frame; it now takes well under a second). The
  reader now mirrors the audio reader's positioning: a fresh reader or a far
  forward jump seeks to just before the target, the first decoded frame's
  `best_effort_timestamp` re-anchors the absolute frame position (bounded —
  a source that never stamps one falls back to decode-from-start once and is
  not retried), and only the remainder is decoded and discarded. Landing
  past the target (coarse index, long GOP) widens the seek slack and
  retries. Near hops and continuations keep the warm-decoder
  decode-and-discard path unchanged. New `av.Frame.BestEffortTimestamp()`
  exposes libavcodec's `best_effort_timestamp` — containers that store only
  decode timestamps (AVI tape captures) decode every frame with `pts ==
  NOPTS`, and anchoring must still work there. Tests:
  [processors/sequence_editor_seek_test.go](processors/sequence_editor_seek_test.go).
- **`Frame.ToRGBA` / `ToBGR24` were non-deterministic for some frame widths.**
  `frame_to_rgba` / `frame_to_bgr24` allocated the swscale destination with
  `av_malloc` (uninitialized), and `sws_scale` does not write every byte of that
  destination when the right edge is not block-aligned (e.g. a 737-pixel-wide
  frame), so the untouched bytes were leftover heap memory — the **same** frame
  could convert to **different** pixels run to run, breaking byte-stable
  consumers such as content/pixel hashing and dedup. Switched to `av_mallocz`
  so any bytes `sws_scale` leaves untouched are deterministically zero.
  Regression test
  [av/frame_rgba_determinism_test.go](av/frame_rgba_determinism_test.go) decodes
  a generated 737×252 JPEG repeatedly and requires byte-identical RGBA output
  (fails before the fix).
- **Mapping a non-zero input track now routes frames when lower tracks are
  unconsumed.** When an edge referenced e.g. `in0:a:2` but tracks `a:0`/`a:1`
  were declared yet read by no edge, `dropUnconsumedSelections` pruned the
  demux selection down to the single consumed stream — after which the source
  handler numbered the survivor by its position in the pruned set (`0`), so the
  `a:2` edge matched nothing and routed zero frames (a `whisper_stt`/encoder/
  copy consumer silently received no audio). Edge track numbers are now
  resolved against each stream's stable file-rank (`sourceResources.trackOf` /
  `streamForTrack`), independent of pruning, in the frame-routing, stream-copy,
  and stream-info paths. The last (`resolveEdgeStreamInfo`) previously returned
  the first stream of the matching media type from the map-ordered selection,
  ignoring the edge's track — so a direct source→filter/encoder edge on a
  non-zero track could be configured with another track's params (sample rate /
  channels / dimensions), non-deterministically, when two same-type streams
  survived pruning.
- **GUI file dialog no longer hangs on a slow/stale volume.** The
  `GET /api/files` directory lister ran `os.ReadDir` / `os.Stat` /
  `DirEntry.Info` — and re-walked `/Volumes` via `defaultRoots()` — on every
  request with no timeout, so a sleeping external drive or a disconnected
  network share could block the file picker indefinitely and stall the
  server's graceful shutdown (an uninterruptible syscall wait). The listing now
  runs under a 5s bound (returns `504` instead of hanging, keeping the server
  responsive), and the volume/shortcut enumeration is cached (10s TTL) so it is
  not re-walked on every keystroke.
- **Multi-stream output: a single stream's muxer error no longer deadlocks the
  whole pipeline.** The muxing sink runs one consumer goroutine per output
  stream, but built its consumer group with `errgroup.WithContext(ctx)` while
  discarding the cancellable context and looping with a bare `for v := range
  in`. When one stream's `WritePacket` failed (e.g. the muxer rejecting a
  non-monotonic DTS — reproducible with a two-input `xfade`+`acrossfade` graph
  over a seeked source), the failing consumer exited but its siblings stayed
  blocked forever on never-closed input channels; `eg.Wait()` hung and every
  upstream node feeding the abandoned stream back-pressured into a full
  deadlock (jobs hung until timeout). The consumers now honour the derived
  context, so any stream's failure fails the output **promptly** with that
  error instead of hanging. Regression test:
  `TestHandleSink_OneStreamErrorDoesNotHangSiblings`.
- **`scene_change_mc`: bound `min_scene_len` before narrowing to `int`.**
  A caller-controlled `min_scene_len` (e.g. a large `"frames"` string) was
  converted from `int64` to `int` without an upper-bound check, which could
  wrap to a bogus negative frame count on 32-bit targets (flagged by CodeQL).
  Out-of-range values are now rejected with a clear error.
- **A declared input stream that no edge consumes no longer fails the job.**
  A job that declared, say, an `audio` stream on an input but wired only the
  video to the graph was rejected — at validation with
  `STREAM_INDEX_OUT_OF_RANGE` and at run with `no input stream matches
  type=audio` — whenever the file lacked that stream (e.g. a video-only file,
  or a stale stream declaration the GUI left behind). Such a stream is demuxed
  by nobody (the source handler already routes only edge-referenced streams),
  so selection and validation now drop mandatory selectors that no edge
  consumes, mirroring FFmpeg, where an unmapped stream's absence is never an
  error. The same graph now runs identically whether or not the input carries
  the stream. Streams that *are* wired to a downstream edge but missing from
  the file still error, and `optional`/negate selectors and inputs opened
  directly by a FrameSource processor are untouched.
- **Progress/ETA used a source clip's length instead of the rendered output.**
  An input opened directly by a FrameSource (e.g. a `sequence_editor`'s
  `media_id`/`input_id` clips) is never demuxed in the graph, but the source
  handler still published its (much longer) file duration, which then dominated
  the aggregate progress denominator — the GUI showed e.g. `00:30 / 35:14` and a
  wildly long ETA for a 2:10 sequence. The duration is now published only for
  inputs that actually have AV consumers, so progress/ETA track the rendered
  sequence's length.
- **sequence_editor: chroma corruption (green cast on the incoming clip) during
  wipe/slide/fade transitions.** Pushing pre-converted frames into a libavfilter
  `xfade` graph shifted the second input's chroma; these transitions are now
  composited by the native Go transition engine and render cleanly. Also fixes a
  per-frame `blend` `SendCommand` ENOSYS error on the dissolve/overlap path
  (the filter has no `process_command`), a frame leak in the trivial-opacity
  blend short-circuit, and per-source frame converters so two clips converted in
  one timestep can no longer corrupt each other.
- Re-encoding now clears decoded source `pict_type` at the encoder boundary,
  matching FFmpeg's `frame_encode` behavior. Custom graph requests still force
  IDR frames through `force_key_frames` or processor metadata, so scene-change
  segmentation no longer inherits all-intra or source GOP structure from input
  files.

### Added
- **Typed Inspector forms for the four `twelvelabs_*` go_processor
  nodes.** `frontend/src/components/Inspector.tsx` now renders a
  dedicated property panel per processor with labelled inputs,
  defaults, inline help text, conditional visibility (e.g. *Index name
  / Models* only when *Auto-create* is on; *Video-window length* only
  when scopes include `video`; *Output format* only when *Output
  directory* is set), a required-field marker on `index_id`, and a
  free-text/dropdown **Index picker** with a Refresh button that calls
  `/api/twelvelabs/indexes`. A collapsible *Authentication & polling*
  block surfaces the shared `api_key` / `api_key_env` / `base_url` /
  `poll_interval_s` / `poll_max_interval_s` / `request_timeout_s` /
  `max_concurrent` params (api_key rendered as a password field); any
  params not covered by the typed schema still fall through to the
  generic key/value editor so authors can set advanced or future
  params without a new build.
- **TwelveLabs integration phase 9 — GUI palette curation for the
  `twelvelabs_*` processors.** `internal/gui/curation.go` now lists
  friendly names (e.g. “TwelveLabs analyze (Pegasus)”) and aliases for
  the four nodes; `internal/gui/api.go` returns one-sentence
  descriptions and an `["events"]` stream-kind so they connect cleanly
  to upstream `segment_sink` outputs in the visual editor. No frontend
  code changes are required — the palette is server-driven and the
  generic `ParamsEditor` already handles the string / number / bool
  parameter set.

- **TwelveLabs integration phase 10 — user-facing documentation.** A
  new [docs/twelvelabs.md](docs/twelvelabs.md) guide covers API-key
  setup, the `mediamolder twelvelabs` CLI, the
  `/api/twelvelabs/*` HTTP routes, three graph recipes (whole-file,
  shot-aware chunking, per-shot embeddings to disk), and a parameter
  reference for all four processors. Cross-references added in
  `README.md` and `docs/go-processor-nodes.md` (Contents +
  per-processor blurbs + a dedicated section pointing to the guide).
  The integration plan checklist in
  [docs/architecture/twelvelabs_integration.md](docs/architecture/twelvelabs_integration.md)
  is updated to mark phases 9–10 complete.

- **TwelveLabs integration phase 5 — `twelvelabs_indexer` processor.**
  A new event-driven `go_processor` (`processors.TwelveLabsIndexer`) that
  uploads completed segment files to a TwelveLabs index and emits an
  `indexed` (or `error`) record via `Metadata.Custom["twelvelabs"]`. The
  processor is wired via an `events` edge from an upstream `segment_sink`
  output (integration plan Flows B/C). Params: `api_key` /
  `api_key_env`, `index_id`, `auto_create_index` + `index_name` + `models`,
  `wait_for_ready`, `poll_interval_s` / `poll_max_interval_s`,
  `max_concurrent`, and `base_url` (test override). Uploads are bounded by
  a configurable semaphore and processed asynchronously without blocking
  the segment writer.

  Supporting pipeline changes: the engine's `events`-edge wiring loop in
  `pipeline/engine.go` now also routes `SegmentCompleted` deliveries to
  any `go_processor` that implements the new
  `processors.SegmentEventConsumer` interface, and installs a
  `MetadataEmitter` callback on processors that implement
  `processors.AsyncMetadataProcessor` so they can post Metadata events
  outside the per-frame `Process` call. `pipeline/handlers_sink.go`
  dispatches each `SegmentCompleted` to registered consumers via a
  non-blocking helper (`dispatchSegmentCompleted`), so a slow downstream
  upload never stalls segment rotation. See
  [docs/architecture/twelvelabs_integration.md](docs/architecture/twelvelabs_integration.md).

- **TwelveLabs integration phase 6 — analyzer, searcher, and embedder
  processors.** Three new event-driven `go_processor` nodes that wrap the
  Marengo and Pegasus APIs:
  - `twelvelabs_analyzer` uploads each completed segment to a staging
    index, waits for it to be ready, then runs Pegasus `Analyze` with the
    configured prompt and emits `Metadata.Custom["twelvelabs"]={event:"analyzed",
    video_id, text, chapters, …}`. Optional `segments: true` requests
    structured timestamped chapters.
  - `twelvelabs_searcher` runs Marengo `Search` either on a fixed timer
    (`interval_s > 0`) or per completed segment, with a `min_score` filter
    and emits `{event:"search", matches:[{video_id,start_s,end_s,score,confidence}], …}`.
  - `twelvelabs_embedder` submits each segment to `/embed/tasks`, waits
    for the result, and emits `{event:"embedded", dim, count, embeddings|out_file, …}`.
    When `out_dir` is set, vectors are written to
    `<out_dir>/<basename>.embeddings.{json,jsonl}` and omitted from the
    inline payload.

  All three share a small `tlClientFromParams` / `tlPollOpts` /
  `tlMaxConcurrent` helper set (`processors/twelvelabs_common.go`),
  implement `SegmentEventConsumer` + `AsyncMetadataProcessor` (so the
  existing phase-5 engine wiring picks them up automatically), and bound
  concurrent work with a configurable semaphore. Each processor has its
  own `httptest`-backed unit suite covering init validation, happy path,
  error path, and registry lookup.

- **TwelveLabs integration phase 7 — `mediamolder twelvelabs` CLI
  subcommand.** A new top-level subcommand wraps `internal/twelvelabs`
  for ad-hoc operations against an existing file or video:
  - `mediamolder twelvelabs index --index <id> <file>` (uploads + waits
    for indexing).
  - `mediamolder twelvelabs analyze --video-id <id> --prompt "…"`
    (`--segments`, `--temperature`, `--video-url` for one-shot URLs).
  - `mediamolder twelvelabs search --index <id> --query "…"`
    (`--options`, `--threshold`, `--page-limit`).
  - `mediamolder twelvelabs embed --video <file> [--out PATH]`
    (`--model`, `--scopes`, `--window`, `--format-out=json|jsonl`).
  - `mediamolder twelvelabs indexes list|create|delete …`.

  Authentication precedence (matching the integration plan): `--api-key`
  flag → `TWELVELABS_API_KEY` env → `~/.config/mediamolder/twelvelabs.json`
  (`{"api_key": "…"}`). A `--base-url` override is provided for tests.
  Output is JSON by default. New tests cover help/dispatch, every verb's
  happy path against an `httptest` mock, required-flag validation, the
  three-level auth precedence, and `splitCSV`.

- **TwelveLabs integration phase 8 — `/api/twelvelabs/*` HTTP routes.**
  The GUI HTTP server now exposes:
  - `GET    /api/twelvelabs/ping` (calls `ListIndexes` to verify auth).
  - `GET    /api/twelvelabs/indexes`.
  - `POST   /api/twelvelabs/indexes` (create; defaults to `marengo3.0`).
  - `DELETE /api/twelvelabs/indexes/{id}`.
  - `POST   /api/twelvelabs/search` (proxy for GUI free-text search).

  API-key resolution moved to a shared `internal/twelvelabs/auth.go`
  (`ResolveAPIKey` + `DefaultConfigPath`) so the CLI and HTTP routes use
  the same precedence chain. Handlers live in `internal/gui/twelvelabs.go`
  and are covered by `httptest`-backed unit tests including happy paths,
  missing-field validation, and the auth-error path.

- **Phase 8 — real-time controller observability (backend).**
  A new `RTControllerSnapshot` struct (plus `ControllerNodeSnapshot` and
  `SinkNodeSnapshot`) captures the full per-tick state of the adaptive
  controller: status, FPS target/actual, per-encoder observation inputs
  (FPS deficit, active/stalled/idle fractions, input- and output-buffer fill),
  applied outputs (current preset, cooldown remaining, overshoot windows), and
  recent decisions. `NodePerfSnapshot` gains `InputQueueFillFrac` (EWMA of
  encoder frame-input queue fill, sampled by `perfReceive`). The snapshot is
  built inside `storeSnapshot()` at the end of every `observe()` tick and
  stored atomically via `atomic.Pointer[T]` so HTTP handlers read it without
  holding any lock. Two new HTTP endpoints are registered by
  `RegisterRealtimeHandlers`: `GET /realtime/snapshot` (one-shot JSON; `404`
  when realtime is off) and `GET /realtime/snapshot/stream` (SSE stream at
  ~500 ms cadence). A new top-level CLI subcommand `mediamolder watch
  [--url URL]` connects to the SSE stream and renders a live ANSI table with
  PERFORMANCE / APPLIED column groups, four-block fill bars for encoder input
  and output buffers, a SINKS section, and a rolling last-5-decisions feed.
  Six new unit tests cover snapshot correctness, status derivation,
  `CooldownRemaining` clamping, `observeCount` monotonicity, goroutine-shutdown,
  and the block-bar rendering helper. GUI inspector and canvas node are deferred
  to Phase 8b. See
  [docs/architecture/node_perf_monitoring_design.md](docs/architecture/node_perf_monitoring_design.md)
  (Phase 8 section).

- **Phase 7 — real-time output buffering & readiness signal.**
  Each output sink now fronts the muxer with a PTS-based pre-roll buffer
  (default 4 s for video outputs, 1 s when audio-only; configurable per
  job via `global_options.prebuffer_duration_seconds` /
  `prebuffer_max_seconds` and per output via
  `outputs[].realtime.{prebuffer_duration_seconds,prebuffer_max_seconds}`).
  Each output advances through `FILLING → READY → STREAMING` (or
  `READY_PARTIAL` on early EOS / `DRAINING` on close). A graph-level
  aggregator AND-combines per-output readiness, drives the new
  `Pipeline.Ready()` / `Pipeline.ReadyState()` API, fires a
  `RealTimeReady` event, surfaces a `mediamolder_pipeline_ready` gauge
  plus per-output `mediamolder_output_buffer_{duration,target}_seconds`,
  `mediamolder_output_buffer_state`, and
  `mediamolder_output_buffer_evictions_total` metrics, exposes
  `GET /realtime/ready` (HTTP 425 until ready) and
  `GET /realtime/ready/stream` (SSE state changes), and prints `ready\n`
  to stdout (plus optional `--ready-fd=<n>` byte write) for systemd-style
  process supervisors. New CLI flags: `--prebuffer=4s`,
  `--prebuffer-max=8s`, `--ready-fd=<n>`. Combined with Phase 6's
  encoder-input buffer this absorbs ~8 s of downstream jitter or an
  encoder preset close+reopen without a muxer underrun. Phase 7
  internals live in [pipeline/output_buffer.go](pipeline/output_buffer.go);
  see [docs/realtime-controller.md](docs/realtime-controller.md) for the design
  and tuning guidance.
- **Phase 6 — adaptive encoder preset stepping (backend foundation).**
  When real-time mode is on and the thread-budget heuristic has nothing left
  to allocate (or an encoder is consistently behind/ahead of its FPS target),
  the realtime controller now steps encoder presets along a per-codec
  ladder. Per-codec ladders are defined for `libx264` and `libx265`
  (`placebo`..`ultrafast`) and `libsvtav1` (`0`..`13`). Two encoder
  mechanisms are wired through `av.EncoderContext`:
  `PresetCapRestartIDR` (close+reopen on the next IDR, used by libx264 /
  libx265) and `PresetCapHotReconfig` (`av_opt_set("preset", …, CHILDREN)`
  used by libsvtav1). The controller honours an optional `highest_quality_preset`
  clamp (the slowest/highest-quality preset the controller may use; it may step
  freely to any faster preset to maintain real time), a per-node cool-down window, group-step quorum
  across video encoders, and an overshoot back-off so heavily over-budget
  jobs roll their presets back toward higher quality. A bounded
  `RealtimeDecisionLog` and graph-level `RealtimeStatus` snapshot
  (`FPSTarget` / `FPSActual` / `Satisfied`) ride on every
  `MetricsSnapshot`. New `pipeline.Pipeline` methods
  (`SetPresetOverride`, `ClearPresetOverride`, `RealtimeDecisions`,
  `RealtimeStatus`) expose the surface for CLI / HTTP / GUI consumers.
  Five new Prometheus metrics are registered:
  `mediamolder_node_preset_current`,
  `mediamolder_node_preset_switches_total`,
  `mediamolder_pipeline_fps_target`,
  `mediamolder_pipeline_fps_actual`, and
  `mediamolder_realtime_decisions_total`. Two new pipeline events
  (`PresetSwitchPlanned` / `PresetSwitchCompleted`) surface state
  transitions to the event bus. Five new `global_options` fields are
  added to schema v1.0 and v1.1 (`highest_quality_preset`,
  `preset_group_step`, `target_fps`, `encoder_input_buffer_frames`).
  An `observability.MetricsServer.RegisterRealtimeHandlers` helper
  exposes loopback-gated `/realtime/preset`,
  `/realtime/preset/clear`, `/realtime/decisions`, and
  `/realtime/status` endpoints. CLI surface (`mediamolder preset
  get/set/clear`, `mediamolder perf --decisions`,
  `--highest-quality-preset` / `--target-fps`) and GUI
  controls remain TODO and will be added in a follow-up commit.

- **Design: adaptive encoder preset stepping & real-time output buffering
  (Phases 6 and 7).** `docs/architecture/node_perf_monitoring_design.md` gains
  two new design phases. Phase 6 specifies GOP-boundary preset stepping for
  `libx264`, `libx265`, and `libsvtav1` (close+reopen at next IDR for x264/x265,
  hot `svt_av1_enc_set_parameter` for SVT-AV1), an extended real-time control
  decision tree with overshoot detection, group-step coordination across ABR
  renditions, a bounded `RealtimeDecisionLog` exposed via API/CLI/GUI/
  Prometheus, graph-level FPS gauges, configurable encoder-input buffer
  sizing, and CLI/Core API/GUI control surfaces (`--highest-quality-preset`,
  `mediamolder preset get/set/clear`, Inspector preset
  override). Phase 7 specifies per-output pre-roll buffering (default 4 s,
  PTS-based duration accounting, oldest-drop on overflow), a graph-level
  `Pipeline.Ready()` signal, and readiness surfaces on stdout/`--ready-fd`,
  HTTP `/realtime/ready[/stream]`, Prometheus, event bus, and GUI toolbar
  pill. No code changes yet — design only.

- **Advisory `ffmpeg_cmd` field in pipeline.Config.**
  A new top-level `ffmpeg_cmd` string field (omitempty) stores the equivalent
  FFmpeg command line for a job. Three rules govern its use:
  1. Advisory only — the runtime ignores it entirely.
  2. Auto-populated — `convert-cmd` and the GUI Import dialog set it to the
     original source command; the GUI save action refreshes it via the
     `POST /api/export-cmd` endpoint on every save.
  3. User responsibility — manual JSON edits must also update or remove the
     field; all built-in examples now carry an explicit warning in their
     `description`.
  Schema files (v1.0 and v1.1), `JobConfig` TypeScript type, and all 83
  testdata example/community-script files updated accordingly.

- **`output_format` param for scene-change `output_file`.**
  All scene-change detector nodes and `metadata_file_writer` now accept an
  `output_format` param alongside `output_file`: `"jsonl"` (default, unchanged),
  `"csv"` (header + one row per cut: Frame Index, Timecode, PTS, Score), or
  `"timecodes"` (comma-separated cut timecodes flushed at stream end, `.txt`).
  The GUI Inspector's **Save detections to file** panel gains a Format selector
  that updates the file-browser filter and suggested filename automatically.

- **go-scene-detect: scene detection port (Phases 1–9).**
  Five scene-change detection algorithms ported from
  [PySceneDetect](https://github.com/Breakthrough/PySceneDetect) by Brandon Castellano
  (BSD-3-Clause). New `go_processor` nodes:
  - `scene_change_content` — weighted HSV delta with optional Canny edges
  - `scene_change_adaptive` — rolling-window ratio over content scores; robust to
    sustained high-motion clips
  - `scene_change_threshold` — mean-brightness fade-to-black / fade-to-white detection
  - `scene_change_hash` — perceptual DCT hash (Hamming distance)
  - `scene_change_histogram` — luma histogram Pearson correlation

  New `SceneManager` and `StatsManager` types in `go_scene_detect/` handle detector
  orchestration, per-frame statistics export, and the `go-scene-detect` CLI subcommand.
  The `mediamolder go-scene-detect` command runs offline scene detection on any media
  file and outputs JSONL, CSV, or timecode lists. Full documentation in
  [docs/scene-detection.md](docs/scene-detection.md).

- **Per-node performance monitoring (NodePerfTracker).**
  A lightweight, lock-free state machine (`pipeline/node_perf.go`) tracks
  every pipeline node through three states — *processing*, *idle*, and
  *stalled* — on each channel send and receive.  Exported snapshot fields:
  windowed FPS, FPS target, FPS deficit, active/idle/stalled fractions, stall
  count, max/mean stall duration, per-frame processing latency, queue fill
  fraction at send time, and libavcodec thread visibility
  (`ThreadsConfigured`, `ThreadsBusy`, `EstimatedCPUCores`).

  The `av.FrameDecoder` interface now exposes `ThreadCount()`,
  `ActiveThreadType()`, and `ThreadsBusy()` so the source handler can
  forward the codec's internal thread pool fill to `NodePerfTracker`.
  Hardware and VideoToolbox decoders that do not use libavcodec thread pools
  return stubs (`ThreadsBusy() = -1`).

  Channel helpers `perfReceive` and `perfSend` wrap every handler's hot-path
  channel operations with idle/stall accounting at zero allocation cost.

- **New Prometheus per-node performance metrics.**
  Twelve new metrics with a `node_id` label are registered on the Prometheus
  collector and updated from `NodePerfSnapshot` on every `MetricsEmitter` tick:

  | Metric | Type | Description |
  |--------|------|-------------|
  | `mediamolder_node_active_fraction`       | Gauge     | Fraction of elapsed time the node spent actively processing frames |
  | `mediamolder_node_idle_fraction`         | Gauge     | Fraction of elapsed time the node was idle waiting for input |
  | `mediamolder_node_stalled_fraction`      | Gauge     | Fraction of elapsed time the node was blocked sending to a full output channel |
  | `mediamolder_node_stall_duration_seconds`| Histogram | Distribution of individual stall event durations |
  | `mediamolder_node_stall_count_total`     | Counter   | Cumulative stall events per node |
  | `mediamolder_node_fps`                   | Gauge     | Windowed output rate (frames or packets per second) |
  | `mediamolder_node_fps_target`            | Gauge     | Expected output rate (0 if no target is known) |
  | `mediamolder_node_fps_deficit`           | Gauge     | `fps_target − fps`; positive means the node is falling behind |
  | `mediamolder_node_queue_fill`            | Gauge     | EWMA of the output channel fill ratio \[0, 1\] at each send |
  | `mediamolder_node_threads_configured`    | Gauge     | Number of libavcodec decode threads configured (label `mode`: `frame`/`slice`/`auto`) |
  | `mediamolder_node_threads_busy`          | Gauge     | Live threads currently in-flight (−1 for HW decoders) |
  | `mediamolder_node_cpu_cores_estimated`   | Gauge     | Estimated CPU cores consumed (`threads_busy × active_fraction`) |
  | `mediamolder_node_frame_latency_seconds` | Histogram | Per-frame processing latency (receive→send) |

- **`mediamolder perf` CLI subcommand.**
  Renders a live terminal table of per-node performance data by polling the
  pipeline's `/perf` JSON endpoint.  Columns: NODE, FPS, TARGET, DEFICIT,
  ACTIVE%, IDLE%, STALL%, THREADS, BUSY, LATENCY.  Rows are colour-coded
  green/amber/red against the FPS target.

  ```sh
  # Poll the default local endpoint (localhost:9090) every second.
  mediamolder perf

  # Connect to a remote pipeline or a non-default port.
  mediamolder perf --url http://host:9090/perf --interval 500ms
  ```

- **`/perf` and `/perf/stream` HTTP endpoints on `MetricsServer`.**
  `GET /perf` returns the latest `MetricsSnapshot.Perf` slice as JSON on
  demand.  `GET /perf/stream` pushes `[]NodePerfSnapshot` as Server-Sent
  Events at 2 Hz, letting dashboards and the `mediamolder perf` command
  receive live data without polling overhead.  Both endpoints are gated on
  `MetricsEmitter.RegisterPerfHandler` /
  `RegisterPerfStreamHandler` being called with a snapshot callback by the
  pipeline engine.

- **Run panel — Unblocked Performance column.**
  The per-node metrics table in the Run panel now has a sixth column —
  **Unblocked Performance** — showing `1 / AvgLatency` (the rate the node
  achieves while actively processing, excluding idle and stall time).  For
  video nodes the unit is `fps`; for audio/other nodes it is `pkt/s`.  The
  value is `—` until at least one frame has been timed.

- **`pipeline/snap` shared snapshot package.**
  `NodePerfSnapshot`, `NodeMetricsSnapshot`, and `MetricsSnapshot` now live
  in `pipeline/snap` to break the import cycle that would otherwise arise
  between the `pipeline` and `observability` packages.  The `pipeline`
  package re-exports them as type aliases so all existing call sites compile
  unchanged.

- **Per-track audio handles on input nodes and multi-input filter nodes (GUI).**
  Once an input node is probed with **Get Properties**, it grows one audio
  source handle per track, labelled `a:0`, `a:1`, … `a:N-1`.  Opening a
  graph that already contains multi-track audio wiring reconstructs the
  correct number of handles from the existing edges, so re-probing is not
  required on load.

  `amerge`, `amix`, `join`, and `concat` nodes now render numbered audio
  *input* handles (`0`, `1`, …) matching their `inputs` / `nb_inputs`
  parameter (default 2).  Changing the parameter in the Inspector
  immediately re-renders the pads.

  Each audio edge carries a per-track handle id (`"audio:2"`) which
  `deriveEndpoint` maps directly to `in0:a:2` — no auto-increment guessing
  for probed nodes.  Unprobed single-handle input nodes fall back to the
  previous auto-increment behaviour.  `edgesReconnectable={false}` is set
  on the ReactFlow canvas to prevent the reconnect gesture from
  intercepting a second drag from the same handle.

- **HW decode scope hint in the Input Inspector.**
  The **Acceleration** panel of the Input form now shows a one-line summary
  of where decoding will actually happen for each stream type once `hwaccel`
  is set.  Example: *HW decode: video (prores_ap4x) · SW fallback: audio*.
  The hint is synthesised from the probed stream list and the selected
  `hwaccel` backend, letting the user confirm at a glance which streams go
  to the GPU and which fall back to software before running.

### Fixed
- **Pipeline: skip decoder open for `data` and unknown stream types.**
  When a source file contained streams with `AVMEDIA_TYPE_DATA` or
  `AVMEDIA_TYPE_UNKNOWN` codec IDs the pipeline attempted to call
  `avcodec_open2` on a null codec context and crashed.  The source handler
  now logs these streams and skips the decode-open step, matching FFmpeg's
  behaviour (`TestSourceHandler_DataStreamNoDecoder` regression test added).

- **Pipeline: `hwaccel_output_format` unset no longer causes a stride=0
  crash with VideoToolbox + software encoder.**
  `av.OpenHWDecoder` previously left `AutoTransfer` as `false` when
  `HWAccelOutputFormat` was empty, so VideoToolbox frames stayed on the
  GPU surface.  Any downstream software encoder (libx264, prores, …) then
  received a zero-stride hardware frame and either crashed or produced
  corrupt output.  The pipeline now defaults `AutoTransfer = true` whenever
  `hwaccel_output_format` is unset, matching FFmpeg's `-hwaccel_output_format`
  implicit behaviour.

- **GUI: auto-increment audio track index for multi-track input nodes.**
  Dragging a second (or third, …) audio edge from a single-handle input
  node now correctly increments the `in0:a:N` index so each edge targets a
  distinct audio stream instead of all targeting `in0:a:0`.

### Added
- **Hardware dialog (Phase 3).**
  A **Hardware** button in the node palette opens a modal listing all hardware
  acceleration backends probed at startup.  Each available backend shows a
  device card with:
  - GPU marketing name (e.g. `NVIDIA GeForce RTX 4090`, `Apple M3 Pro`) and
    backend/architecture badge.
  - Encode / decode codec chips with ⚠ icons for limitation notes.
  - Hardware-accelerated filter chips using friendly display names
    (via new `friendlyFilterName()` helper in `lib/friendlyNames.ts`).
  - **Advanced** section (collapsed by default) with: max resolution, SW pixel
    formats, static caps (max NVDEC sessions, VT max encode resolution), and
    per-codec capability tables for NVENC (max resolution, MB/s ceiling, engine
    count, level range, B-frames, feature flags, max bitrate), NVDEC (max
    resolution, chroma, bit depth, output format mask), and AMF (max resolution,
    max concurrent streams).
  - Unavailable backends collapsed in a secondary accordion with their error
    messages.
  The dialog re-uses `availableHWAccels` fetched at startup — no additional
  network request on open.  Files: `components/HardwareDialog.tsx`,
  `components/Palette.tsx` (Hardware button), `app.tsx` (dialog mount),
  `lib/friendlyNames.ts` (`friendlyFilterName`), `styles.css`
  (`hw-caps-table` rules).

- **Hardware acceleration: full codec capability details in `/api/hwaccel` (Phase 2).**
  The `HWAccelProbe` JSON response now includes per-device capability records:
  - `nvenc_caps`: per-codec NVENC encoder caps (max resolution, max macroblock
    throughput, B-frame support, 10-bit, lossless, lookahead, temporal AQ, etc.)
    queried at runtime from `libnvidia-encode` via `nvEncGetEncodeCaps`.
  - `nvdec_caps`: per-codec NVDEC decoder caps (chroma format, bit-depth, session
    count, output format mask, resolution limits) via `cuvidGetDecoderCaps`.
  - `amf_caps`: per-codec AMD AMF encoder caps (max concurrent streams, resolution
    range) queried via a standalone `dlopen("libamfrt64.so.1")` probe using raw
    vtable dispatch against the public AMF SDK 1.4.36 ABI.  Works even when FFmpeg
    was compiled without `--enable-amf` (`CONFIG_AMF=0`).
  - `static_caps`: vendor-published and empirically-verified look-up table data:
    NVDEC maximum simultaneous sessions per GPU generation; NVENC maximum bitrate
    per codec/generation; VideoToolbox maximum encode resolution per Apple chip family.

- **Hardware acceleration: per-backend GPU marketing names in `/api/hwaccel`.**
  `QueryCapabilities()` now resolves a human-readable device name for every
  hardware backend:
  - **CUDA**: `cuDeviceGetName` via `libcuda.so` dlopen (e.g. `"NVIDIA GeForce RTX 4090"`).
  - **VideoToolbox**: IORegistry `AGXAccelerator` model property via IOKit
    (`av/vt_displayname_darwin.go`, e.g. `"Apple M3 Pro"`).
  - **VA-API**: sysfs PCI-ID lookup (`/sys/class/drm/renderD128/device/`) with a
    ~50-entry embedded table covering Intel Arc / Gen12–13, AMD RDNA 1–3, AMD iGPU,
    and virtio-gpu (`av/vaapi_displayname_linux.go`).
  - **QSV**: falls back to the VA-API name for the default DRI node on Linux;
    `"Intel GPU (QSV)"` on other platforms.
  `HWDeviceContext` now stores the `device` path string so the VA-API lookup has a
  concrete DRI node to query.  Platform stubs (`_other.go`) ensure the package
  compiles on all three platforms.

- **VT-native ProRes RAW decoder (this commit).**
  `av.VTDecoderContext` implements `FrameDecoder` using `VTDecompressionSession`
  directly, bypassing LibAV's codec registry.  The pipeline source handler now
  falls back to this path when `OpenDecoderWithOptions` fails and the stream's
  four-CC tag is `'aprn'` (ProRes RAW) or `'aprh'` (ProRes RAW HQ) — both
  confirmed as hardware-decodable on Apple Silicon via `VTIsHardwareDecodeSupported`.
  Output frames are P010 (10-bit biplanar NV12) matching the hardware's native
  decode depth.  `IsVTCodec(codecTag)` is the public predicate; the function
  is a no-op on non-Darwin platforms.

### Added
- **Hardware acceleration: routing filters in palette (commit `3be0306`).**
  Nine multi-stream routing filters — `split`, `asplit`, `overlay`, `hstack`,
  `vstack`, `xstack`, `amerge`, `amix`, `concat` — are now listed in a
  **Filters › Routing** palette subcategory with friendly display labels.

- **Hardware acceleration: device picker hidden for software filters (commit `3be0306`).**
  The **Hardware device** dropdown in the Inspector is now shown only for
  hardware-accelerated filters (identified by `AVFILTER_FLAG_HWDEVICE`) and
  hardware encoders — not for ordinary software filters.

- **Hardware acceleration: GPU display name + HW filter list in `/api/hwaccel`
  (commit `8702664`).**
  `DeviceCapabilities.DisplayName` carries the human-readable device label
  (e.g. `"NVIDIA GeForce RTX 4090"` for CUDA, the device type string for
  VideoToolbox).  `DeviceCapabilities.Filters` lists the libavfilter filters
  that carry `AVFILTER_FLAG_HWDEVICE` and target the same backend.  Both fields
  are forwarded through `hwAccelEntry` to the REST response and `HWAccelProbe`
  TypeScript type.

- **Hardware acceleration: Hardware dialog in GUI palette (commit `256e325`).**
  A new **Hardware** button at the top of the left palette opens a modal dialog
  showing one card per detected backend.  Each card displays the device name,
  backend label, and chip groups for video-encode, video-decode, audio-encode,
  and audio-decode codecs.  An **Available hardware** count badge appears on the
  button when at least one backend is usable; "Software only" is shown when
  none are.  An **Unavailable** accordion lists backends the probe attempted but
  could not open.

- **Hardware acceleration: VideoToolbox encoder visibility fix (commit `56af22c`).**
  `h264_videotoolbox`, `hevc_videotoolbox`, `prores_videotoolbox`, and similar
  encoders declare hardware support via `AV_CODEC_HW_CONFIG_METHOD_HW_FRAMES_CTX`
  rather than `HW_DEVICE_CTX`.  The C helper `mm_codec_supports_hw` now OR-tests
  both flags, making these codecs visible in the hardware probe for the first
  time.

- **Hardware acceleration: `media_type` field on HW codecs (commit `56af22c`).**
  `HWCodecInfo` and the JSON API now carry a `media_type` field (`"video"` or
  `"audio"`).  The Hardware dialog uses this to route codecs into separate
  video-encode / video-decode / audio-encode / audio-decode chip rows.

- **Hardware acceleration: suppress INT\_MAX max-resolution sentinel (commit `56af22c`).**
  `AVHWFramesConstraints.max_width/max_height` is set to `INT_MAX` by backends
  (including VideoToolbox) to mean "no limit".  The C helper now returns −1 for
  uncapped dimensions instead of a nonsensical ~2 billion pixel value, so the
  Hardware dialog omits the max-resolution row rather than showing garbage.

- **Wave 11 #67: RTP/RTSP/RTMP/SRT/RIST URL-scheme validation + GUI affordance.**
  `pipeline/network_url.go` adds `urlScheme`, `isNetworkInput`, and
  `networkInputWarnings` helpers. `NormalizeConfig` (in `pipeline/normalize.go`)
  now emits `NormalizeWarning`s for two advisory conditions: `rtsp://` or
  `rtsps://` inputs that have no `rtsp_transport` set
  (`Code: "input.rtsp.no_transport"`) and SRT listener-mode inputs without a
  `listen_timeout` (`Code: "input.srt.listener_no_timeout"`). Warnings (not hard
  errors) because libavformat will still attempt to open. `compat/ffcli`: the
  parser now routes six per-input network flags (`-rtsp_transport`, `-stimeout`,
  `-listen_timeout`, `-timeout`, `-rw_timeout`, `-mode`) from the default
  `globalOpts` fallthrough to `pendingFileOpts → Input.Options`; `export.go`
  emits the same keys as ordered `-<key> <value>` flags before `-i`; the
  `drainTypedInputDemuxer` drop-list was extended to prevent these keys from
  leaking into output encoder opts. GUI (`Inspector.tsx`): `InputForm` now shows
  a coloured **RTSP / SRT / RTMP** scheme badge when the URL is a network stream
  and renders scheme-specific option fields: `rtsp_transport` select + `stimeout`
  input for RTSP/RTSPS; `mode` select + `listen_timeout` input for SRT; `timeout`
  input for RTMP variants. All controls write to `Input.Options` (AVDict
  passthrough — no schema changes required).

- **Wave 11 #64: Cover art / thumbnail embedding (`Output.CoverArt`).** New `Output.CoverArt string` field (JSON: `cover_art`) selects an image file (JPEG / PNG / any libavformat-decodable format) for embedding into the output container as an `AVMEDIA_TYPE_VIDEO` stream with `AV_DISPOSITION_ATTACHED_PIC`, matching the `ffmpeg -i cover.jpg -map 1:v -c:v:1 copy -disposition:v:1 attached_pic` pattern. The CGO helper `av.(*OutputFormatContext).AddCoverArt(path)` in `av/cover_art.go` opens the image via `avformat_open_input`, creates the new video stream, copies `AVCodecParameters`, and reads the first video frame; it returns the stream index and an `*av.Packet` that must be written after `avformat_write_header`. `pipeline/handlers_sink.go` calls `AddCoverArt` before `WriteHeaderWithOptions` and writes the returned packet immediately after. `validateCoverArt` in `pipeline/cover_art.go` rejects unsupported containers with an actionable error (allowed: `mp4`, `m4a`, `mov`, `ipod`, `mp3`, `mkv`, `matroska`). `compat/ffcli` imports `-attach FILE -metadata:s:v:0 comment=Cover` and exports `Output.CoverArt` back to the same flags. GUI: `Inspector.tsx` shows a **Cover art** file-picker in `OutputForm` when the format is in the allow-list. Schemas (`v1.0.json`, `v1.1.json`) and TypeScript types (`frontend/src/lib/jobTypes.ts`) updated.

- **Wave 11 #63: Device picker + Inspector form.** Frontend support for capture-device inputs. `spawnNodeFrom` in `frontend/src/lib/spawn.ts` now handles `entry.type === 'device_input'` — creates an `Input` with `format` set to the demuxer name (`dshow`, `v4l2`, etc.) and pre-populates `streams[]` from the palette entry. `MMNode.describeKind` gains a `device_input` arm (`"Capture device / Demux"`). `Inspector.tsx` adds `isDeviceInput(def)` (checks `def.format` against `{"dshow", "avfoundation", "v4l2", "gdigrab", "decklink"}`) and routes matching inputs to the new `DeviceInputForm` instead of `InputForm`. `DeviceInputForm` provides: a **Device type** dropdown (`video` / `audio` for dshow/avfoundation; `screen` for gdigrab); an async **Device name combobox** that calls `GET /api/devices?format=<fmt>` on mount and builds the platform-appropriate URL on selection (`video="<name>"` for dshow, device index for avfoundation, raw path for v4l2, `desktop` for gdigrab); a **Device URL** field for manual override; a **Test connection** button (POSTs to `/api/probe` with `format` field — Wave 11 #62); and **Capture options** fields (`framerate`, `video_size`, `pixel_format`, `sample_rate`) written to `Input.options` as AVDict entries. Graphs loaded from JSON with a device-format `Input.format` are automatically routed to `DeviceInputForm`.

- **Wave 11 #62: Device probe + seek guard.** `POST /api/probe` now accepts an optional `"format"` field in the JSON body; calls `av.OpenInputWithFormat(url, format, opts)` under a 2-second goroutine+`context.WithTimeout` (returns HTTP 504 on expiry — same pattern as `GET /api/devices`). New `isDeviceFormat(name string) bool` helper in `pipeline/handlers_source.go` covers `{"dshow", "avfoundation", "v4l2", "gdigrab", "x11grab", "decklink"}`; the `openSource` seek step (which honours `-ss`) is now also skipped for device formats in addition to `lavfi`, preventing `avformat_seek_file` from blocking or erroring on live capture inputs. `handleListNodes` emits per-platform `device_input` catalog entries via `runtime.GOOS`: Windows → `dshow` (camera/mic) + `gdigrab` (screen); macOS → `avfoundation`; Linux → `v4l2`.

- **Wave 11 #61: `av.ListDevices` + `GET /api/devices` endpoint.** CGO wrapper around `avdevice_list_input_sources()` in `av/list.go` (alongside `ListFilters`/`ListCodecs`). Returns `[]DeviceInfo{Name, Description}` per enumerated device. New REST endpoint `GET /api/devices?format=<fmt>` in `internal/gui/devices.go` dispatches per format: `dshow` on Windows, `avfoundation` on macOS, `v4l2` on Linux (platform default when `format` is omitted). Enumeration runs under a 2-second context timeout with the CGO call in a goroutine — Windows dshow COM enumeration can block indefinitely on in-use devices; the timeout returns HTTP 504 instead of hanging. `avdevice_register_all()` is called once via `sync.Once`. Route registered as `GET /api/devices` in `internal/gui/server.go`.

- **Wave 10 #60: Hardware-filter mapping indicator + multi-device picker (GUI).** Surfaces hardware acceleration state directly in the graph editor. Every **filter** and **encoder** node in the Inspector now shows a **Hardware device** dropdown listing all `hardware_devices` entries from the job config; selecting one sets `NodeDef.device` on the node. Filter nodes also get an **Auto-map to hardware filter** checkbox (`auto_map_hw`) that is enabled only when a device is selected. On the canvas, a purple **⊞ `<device>`** badge appears on each HW-assigned node and an amber **⚠ sw/hw** badge appears on any software filter adjacent to a hardware node (indicating an implicit `hwdownload`/`hwupload` round-trip). Implemented via two new `FlowNodeData` fields (`hwDevice`, `hwRoundTrip`) computed in `app.tsx`'s `decoratedNodes` memo using the live edges graph. No backend changes.

- **Wave 10 #59: Per-input hardware-accelerated decoding (`Input.HWAccel` / `Input.HWAccelDevice` / `Input.HWAccelOutputFormat`).** Promotes the global `hw_accel` knob to per-input granularity. Three new `Input` fields — `hwaccel`, `hwaccel_device`, `hwaccel_output_format` — mirror FFmpeg's per-input `-hwaccel`, `-hwaccel_device`, and `-hwaccel_output_format` flags. When `hwaccel` is non-empty the pipeline opens the video decoder for that input via `av.OpenHWDecoder` instead of the software path; `hwaccel_device` may name a pre-declared `hardware_devices` entry (reusing its `AVHWDeviceContext`) or be omitted (transient context opened at input-open time); `hwaccel_output_format` controls whether frames are transferred automatically to system RAM (e.g. `"nv12"`, `"yuv420p"`) or kept on the GPU (`"cuda"`, `"vaapi"`, `"qsv"`, …) for zero-copy filter chains. The new `av.FrameDecoder` interface unifies `*av.DecoderContext` (software) and `*av.HWDecoderContext` (hardware) so the source handler dispatches uniformly regardless of path. `compat/ffcli` now correctly latches `-hwaccel` / `-hwaccel_device` / `-hwaccel_output_format` per-input at the `-i` processing site (matching FFmpeg's actual CLI semantics); `-hwaccel_output_format` was previously silently discarded — now exported correctly. Schema (`v1.0.json`, `v1.1.json`) and TypeScript types (`frontend/src/lib/jobTypes.ts`) updated. 12 new tests.

- **Wave 10 #58: Hardware filter auto-mapping (`auto_map_hw`).** Per-node
  opt-in flag on `pipeline.NodeDef` (JSON: `auto_map_hw`). When `true`,
  `expandHWFilterMappings` (called just before `expandImplicitEncoders`)
  promotes the software filter name to its hardware equivalent based on
  the node's `device` type (e.g. `"scale"` → `"scale_cuda"` on CUDA),
  and inserts synthetic `hwupload` / `hwdownload` nodes at device
  boundaries. 21 sw→hw filter mappings across CUDA, VAAPI, QSV,
  VideoToolbox, Vulkan, and OpenCL. Validation rejects unsupported
  pairings with an actionable error. `pipeline.HWFilterAlts()` exports
  the full table for tooling. 16 new tests in
  [pipeline/hw_filter_map_test.go](pipeline/hw_filter_map_test.go).
  Schemas and frontend types updated.

- **`av` package: frame side data API.** `av/frame_sidedata.go` exposes
  helpers to attach, read, and remove `AVFrameSideData` entries on any
  `av.Frame`:
  - Generic: `AddSideData`, `SideData`, `AllSideData`, `RemoveSideData`.
  - Typed helpers: `AddSEIUnregisteredSideData` / `SEIUnregisteredSideData`
    (H.264/HEVC user-data-unregistered SEI), `AddA53ClosedCaptions` /
    `A53ClosedCaptions` (CEA-608/708 A53 CC), `AddS12MTimecodes` /
    `S12MTimecodes` (SMPTE ST 12-1 timecode SEI).
  - `FrameSideDataType` enum mirroring `libavutil`'s
    `AVFrameSideDataType`, with all constants from FFmpeg 7.0.
  - Tests in `av/frame_sidedata_test.go` cover round-trips, nil-receiver
    safety, validation, and the S12M wire layout.
- **`sei_hello` built-in processor.** `processors/sei_hello.go` — minimal
  example demonstrating `AddSEIUnregisteredSideData` on video frames.
  Attaches a configurable 16-byte-UUID + text payload to every video frame;
  non-video frames are passed through untouched.  Useful as a reference for
  custom SEI injection.  Config parameter: `"text"` (string, default
  `"hello"`).

- **F1 — Reverse-lowering export (graph → FFmpeg CLI), in progress.**
  - **F1.1 — `outputView` abstraction.** `compat/ffcli/encoder_view.go`
    introduces `outputView` (per-stream Codec / Params / FPSMode /
    ForceKeyFrames / SAR / DAR / EncTimeBase / FieldOrder / Pass /
    PassLogFile / AudioSync) plus
    `resolveOutputViewFromConfig(cfg, out)`. The exporter's codec /
    encoder-params / fps_mode / audio_sync / two-pass blocks read
    only from this view, decoupling the formatter from
    `pipeline.Output` shorthand fields ahead of `ExportGraph`.
  - **F1.6 — documentation.** New
    [docs/architecture/export.md](docs/architecture/export.md) describes the two reverse
    exporters (`Export(cfg)` vs `ExportGraph(cfg, def, warnings)`),
    when to use each, the per-class round-trip behaviour, the CLI
    entry, and the test gates that lock in the identity. Added a
    "Reverse-lowering" section to
    [docs/architecture/field-ownership.md](docs/architecture/field-ownership.md) cross-walking
    each ownership class to its source-of-truth in `def` /
    `cfg.Graph` and its emission path. Linked from the README.

  - **F1.5 — `mediamolder export` CLI subcommand.** Renders a JSON
    pipeline.Config back into an FFmpeg command line — the inverse
    of `convert-cmd`. Default mode is the existing
    `compat/ffcli.Export(cfg)` shorthand path; `--from-graph`
    routes through `pipeline.NormalizeConfig` and
    `compat/ffcli.ExportGraph(cfg, def, warnings)` so the rendered
    CLI is sourced from the lowered graph (the F2 schema-deprecation
    pre-flight). Normaliser warnings and `Unsupported` notes go to
    stderr; the FFmpeg command goes to stdout. New
    `TestCmdExport_FromGraph` proves the two modes produce the
    same command for round-trippable configs.

  - **F1.4 — explicit-filter chain coverage in graph-sourced
    export.** Verified that user-authored filter nodes round-trip
    through `ExportGraph` identically to `Export(cfg)`. Both paths
    walk `cfg.Graph` for the `-filter_complex` topology via the
    shared `graphToFilterComplex`, so synthesised `__async__*` /
    `__aspl__*` / loudnorm-shuttle nodes that only exist in
    `def.Nodes` cannot leak into the rendered command. New
    `TestExportGraph_RoundTrip` cases `explicit_filter_chain_video`
    (chained `scale` → `fps` → explicit libx264 encoder) and
    `explicit_audio_filter_implicit_encoder` (`atempo` feeding an
    implicit `aac` shorthand encoder) lock in the parity.

  - **F1.3 — explicit-encoder coverage in graph-sourced export.**
    `resolveOutputViewFromGraph` now treats user-authored encoder
    nodes (no `Internal.Generated` provenance) as codec-only entries
    in the per-output view; their AVOptions are emitted by the
    existing `(*exporter).buildEncoderNodes` pass exactly as
    `Export(cfg)` already does. Synthesised `__enc__*` nodes
    (`Internal.Generated.By == "expandImplicitEncoders"`) continue
    to flow through the view (Codec + Params + typed
    `Internal.Encoder` shorthand). The `if !e.fromGraph` guard
    around `buildEncoderNodes` is removed: synthesised encoders only
    live in `def.Nodes`, never in `cfg.Graph.Nodes`, so the
    surface-once invariant is preserved without a mode flag. New
    test `TestExportGraph_ExplicitEncoderCoverage` exercises four
    user-authored encoder topologies (libx264 with crf+preset, aac
    with profile+bitrate, libx265 with crf+preset, mixed
    explicit-video + implicit-audio) asserting both round-trip
    parity with `Export(cfg)` and the presence of the expected
    per-output `-c:<type>` and AVOption flags.

  - **F1.2 — `ExportGraph(cfg, def, warnings)` entry + round-trip
    proof.** New public exporter that sources the encoder views from
    a normalized `*graph.Def` instead of `Output.*` shorthand. The
    new `resolveOutputViewFromGraph` walks edges back from the
    output's sink, reading codec from each upstream encoder/copy
    node's `Params["codec"]`, encoder AVOptions from
    `node.Params` (covering both user-authored encoder nodes and
    `__enc__*` synthetic nodes from `expandImplicitEncoders`), and
    encoder shorthand (`FPSMode`, `ForceKeyFrames`, `SAR`/`DAR`,
    `EncoderTimeBase`, `FieldOrder`, `Interlaced`, `Pass`,
    `PassLogFile`) from the typed `Internal.Encoder`. Audio sync is
    recovered by detecting any upstream `__async__*` filter node
    and parsing its `aresample=async=N[:first_pts=0]` spec back to
    `N`. Slots the graph does not fill inherit shorthand, which
    keeps round-trip parity for configs that have not been fully
    lowered. In graph mode `buildEncoderNodes` is skipped so encoder
    AVOptions are not double-emitted. The new
    `TestExportGraph_RoundTrip` runs ten representative configs
    (codec shorthand, `*-params` payloads, FPS mode, audio sync,
    two-pass, force-key-frames, explicit encoder, copy node,
    implicit-encoder synthesis with shorthand) and asserts
    `ExportGraph(cfg, NormalizeConfig(cfg))` produces the same
    command as `Export(cfg)` byte-for-byte.

  - **F1.2 (prep) — codec-aware `*-params` emission.** Encoders
    that expose a "-<codec>-params" channel (libx264, libx264rgb,
    libx265, libsvtav1, librav1e, libxavs2) now have their
    non-reserved AVOptions packed into a single
    `-<codec>-params:<stream> k1=v1:k2=v2:…` argument instead of
    individual `-<key>:<stream> <val>` flags. Reserved keys
    (`codec`, `width`, `height`, `bitrate`, `threads`,
    `thread_type`, and any `__`-prefixed Milestone-B sentinel) are
    skipped — those are still emitted by their dedicated FFmpeg
    flags. A pre-supplied `EncoderParamsVideo["x264-params"]`
    payload is merged verbatim with the other keys. The new
    helper `(*exporter).emitEncoderParams` is used by all three
    emission paths: output-shorthand, per-stream override, and
    explicit-encoder-node. Non-allowlist codecs keep the legacy
    per-key emission. New tests:
    `TestExport_EncoderParams_X264_PrivateOptions`,
    `_X264_RawParamsMerged`, `_X265`, `_NonAllowlistCodec`.

### Added (Milestone C)
- **Milestone C — strip runtime reads of authoring shorthand.**
  Three slices land the architectural promise that runtime code
  never reads `Output.CodecVideo / CodecAudio / CodecSubtitle /
  EncoderParams* / FPSMode / AudioSync / Pass / PassLogFile /
  ForceKeyFrames / SAR / DAR / EncoderTimeBase / FieldOrder /
  InterlacedEncode` after `NormalizeConfig` has run.
  - **C.1 — Ambiguity warnings.** `NormalizeConfig` now emits
    `compat.output_encoder_shorthand_ignored` warnings (routed
    through the existing `EventBus` `ErrorEvent` path in
    [pipeline/engine.go](pipeline/engine.go)) whenever an `Output`
    carries authoring shorthand alongside an explicit encoder or
    `copy` node that already feeds the same edge. The explicit
    node wins; the warning makes the silently-dropped shorthand
    visible. Synthetic encoders inserted by
    `expandImplicitEncoders` are skipped via
    `Internal.Generated.By` provenance — they ARE the lowered
    shorthand. Five regression tests in
    [pipeline/normalize_warnings_test.go](pipeline/normalize_warnings_test.go).
  - **C.2 — Invariant test + linear-mode exemption.**
    [pipeline/normalize_invariant_test.go](pipeline/normalize_invariant_test.go)
    asserts that a representative shorthand-heavy `Config`
    produces a `*graph.Def` whose encoders / filters / synthetic
    nodes carry typed `Internal.Encoder` / `Internal.Filter` /
    `Internal.Generated` — i.e. shorthand has been *fully* lowered
    onto node-local state. Clearing all shorthand on a clone
    produces zero ambiguity warnings. The legacy `runLinear` path
    is documented as the single intentional exemption (it bypasses
    `NormalizeConfig`; retire-or-keep tracked as F7 in the
    followups roadmap).
  - **C.3 — Drop runtime fallback.** `graphRunner.createEncoder`
    no longer falls back to scanning sinks for `Output.CodecVideo
    / CodecAudio` when `node.Params["codec"]` is empty; it fails
    fast. After Milestone B every synthesised encoder node has
    `codec` in `Params`, so the fallback was dead code that also
    violated the C invariant. Audit grep for `out.CodecVideo /
    out.FPSMode / ...` across `pipeline/`, `runtime/`, `graph/`
    now shows only the two documented `runLinear` exemptions.
- **Migrated `__*` sentinel `Params` keys to typed
  `graph.NodeDef.Internal` (Milestone B.4–B.6).** The lowering
  helpers in [pipeline/handlers_graph_build.go](pipeline/handlers_graph_build.go)
  and [pipeline/loudnorm.go](pipeline/loudnorm.go) now write
  `Internal.Encoder` (FPSMode, ForceKeyFrames, SAR, DAR,
  EncoderTimeBase, FieldOrder, Interlaced, Pass, PassLogFile,
  PassIndex), `Internal.Filter` (Threads, LoudnormPass,
  LoudnormStatsFile), and `Internal.Generated` (provenance for
  synthesised nodes — implicit encoders, audio sample-fmt /
  audio_sync resamplers, two-pass loudnorm shuttle). The encoder
  and filter consumers
  ([pipeline/handlers_encoder.go](pipeline/handlers_encoder.go),
  [pipeline/handlers_filter.go](pipeline/handlers_filter.go)) read
  from those typed fields. `encoderReservedParams` is trimmed to
  the runtime-special-cased non-AVOption keys
  (`codec, width, height, bitrate, threads, thread_type`); all
  `__*` entries are gone. `buildFilterSpec` keeps its `__` prefix
  strip as a defensive guard against hand-edited authoring
  configs.
- **Typed `graph.NodeDef.Internal` lowering bag.** Adds an
  `Internal` field to `graph.NodeDef` and `graph.Node` carrying
  per-kind sub-structs (`EncoderInternal`, `FilterInternal`) plus a
  `Generated {By, From, Reason}` provenance record for synthesised
  nodes. The struct is the typed replacement for the historical
  `__*` sentinel keys in `Params`; this commit lands the types and
  plumbs them through `graph.Build` but does not yet write or read
  them — that follows in Milestone B.4/B.5/B.6. See
  [graph/internal_fields.go](graph/internal_fields.go) and
  [docs/architecture/field-ownership.md](docs/architecture/field-ownership.md).
- **`pipeline.NormalizeConfig` boundary.** New
  `pipeline.NormalizeConfig(cfg) (*graph.Def, []NormalizeWarning, error)`
  is the single, deterministic entry point for lowering an authoring
  `pipeline.Config` into the executable `graph.Def` the runtime
  consumes. `runGraph` now goes through it and surfaces any returned
  warnings as `ErrorEvent`s on the existing pipeline events channel.
  Today the function is a thin wrapper around `configToGraphDef`;
  subsequent commits move the `__*` sentinel-key lowering behind it
  and replace the sentinels with a typed `NodeDef.Internal` sub-struct
  (Milestone B of `private_local/normalization_plan_revised.md`).
  Three regression tests in
  [pipeline/normalize_test.go](pipeline/normalize_test.go) gate the
  no-mutation, determinism, and shorthand-coverage contracts.
- **Field ownership classification.** New
  [docs/architecture/field-ownership.md](docs/architecture/field-ownership.md) classifies every
  `Config` / `GlobalOptions` / `Output` / `Input` field as node-local,
  authoring shorthand, muxer-owned, true global, or deferred.
  Authoritative reference for the normalization-boundary work tracked
  in `private_local/normalization_plan_revised.md` (Milestone A).
  No code changes; documentation only.

- **Wave 8 #54: Unsupported-flag import report.** `compat/ffcli.ParseFull`
  and `ParseArgsFull` return an `ImportResult{Config, Unsupported}` that
  surfaces actionable notes for:
  - Wave 5–7 schema-promoted flags: `-bsf:v`/`:a`/`:s`, `-muxdelay`,
    `-muxpreload`, `-itsoffset`, `-re`/`-readrate`, color/HDR/DoVi metadata
    flags, `-attach`, `-async`, `-force_key_frames`, `-enc_time_base`,
    `-field_order`, `-flags +ildct+ilme`, `-filter_complex_threads`,
    `-sub_charenc`.
  - Deprecated / out-of-scope flags: `-deinterlace`, `-target`,
    `-fpre`/`-vpre`/`-spre`, `-xerror`, `-stats`/`-nostats`/`-stats_period`,
    `-dump`/`-hex`/`-debug_ts`.
  `Parse`/`ParseArgs` remain unchanged for backward compatibility.
  `POST /api/convert-cmd` now includes an `unsupported` array in its JSON
  response.  `mediamolder convert-cmd` prints notes to stderr.
  26 regression tests in `compat/ffcli/import_report_test.go`.

- **Wave 8 #53: Live FFmpeg-CLI export.** `compat/ffcli.Export` converts a
  `pipeline.Config` back to a full `ffmpeg …` command line — the inverse of
  the existing importer. Coverage includes: all input flags (`-ss`, `-to`,
  `-t`, `-stream_loop`, `-r`, `-readrate`, `-f`, `-itsoffset`, `-charenc`,
  `-copyts`), encoder options (codec, rate control, `-crf`, `-preset`,
  `-tune`, `-profile:v`, `-level`, `-pix_fmt`, `-g`, `-bf`, `-maxrate`,
  `-bufsize`, `-x264/5-params`), per-stream BSF chains, dispositions and
  metadata, container metadata, output limits (`-t`, `-frames:v`,
  `-shortest`), `-an`/`-vn`/`-sn`, two-pass (`-pass`/`-passlogfile`),
  `-fps_mode`, `-map_chapters`, HLS/DASH output options, tee output
  (`-f tee "[f=…]url|…"`), and `-filter_complex` graphs.  MediaMolder-only
  features (`Assets`, `go_processor` nodes, `LoudnormPass`, multi-output
  stream mapping) are reported as named unsupported items rather than
  silently dropped.  New HTTP endpoint `POST /api/export-cmd` wraps the
  function.  New **Show CLI** toolbar button in the GUI opens a modal panel
  that displays the generated command with a **Copy** button and an amber
  warning list for any unsupported features.  30 new unit tests in
  `compat/ffcli/export_test.go`.

- **Wave 8 #52: Subtitle GUI affordances.** Three Inspector-level
  controls surface the subtitle backend that has been complete since
  Wave 6 #34:
  - **Forced / Hearing-impaired flag toggles**: `StreamSpecForm` detects
    `spec.type === 's'` and renders dedicated **Forced** and **Hearing
    impaired (HI)** checkboxes backed by new `hasDispFlag` /
    `toggleDispFlag` helpers.  An **Other disposition flags** text field
    handles any remaining `AV_DISPOSITION_*` tokens.  For non-subtitle
    streams the existing free-text Disposition field is shown unchanged.
  - **`-sub_charenc` picker**: `InputForm` gains a datalist-enhanced
    text input (14 common encodings: UTF-8, UTF-16, ISO-8859-1/2/5/15,
    Windows-1250/1251/1252/1254, Shift_JIS, GB18030, GBK, Big5,
    KOI8-R/U, EUC-JP/KR) mapping directly to `Input.SubtitleCharenc`.
  - **Subtitle rendering mode selector + codec-container compatibility
    warning**: `OutputForm` shows a **Subtitle rendering** dropdown
    (`soft-mux` / `burn-in`).  In burn-in mode the subtitle codec/tag/BSF
    fields are hidden and a guidance banner directs users to add a
    `subtitles=` or `ass=` filter node to the graph.  In soft-mux mode
    an amber inline warning fires when the subtitle codec is known to be
    incompatible with the output container format (covered codecs:
    `mov_text`, `webvtt`, `ass`/`ssa`, `srt`/`subrip`, `dvd_subtitle`,
    `hdmv_pgs_subtitle`).  New CSS classes: `.subtitle-burnin-hint`,
    `.subtitle-compat-warn`.
- **Wave 8 #51: Asset / model-file manager.** Symbolic asset references keep pipeline JSON machine-agnostic — fonts, RNNoise models, LUT cubes, and other file references are stored in a named registry (`Config.Assets map[string]AssetRef`) and embedded in filter params as `"$asset:<name>"`. The runtime resolves each reference to an absolute filesystem path before constructing the libavfilter graph: absolute paths are checked directly; relative paths are searched left-to-right against the working directory then against each directory in the `MEDIAMOLDER_ASSET_PATH` environment variable (colon-separated on POSIX, semicolon-separated on Windows). New backend files:
  - [pipeline/assets.go](pipeline/assets.go) — `resolveAssetPath`, `resolveParamAssets`, `resolveConfigAssets`.
  - [pipeline/assets_test.go](pipeline/assets_test.go) — 12 regression tests covering no-op paths, absolute path resolution, `MEDIAMOLDER_ASSET_PATH` search, unknown-asset errors, missing-file errors, shallow-copy guarantee, and `validate()` rejection of bad kind/empty path.
  - `AssetRef` struct added to [pipeline/config.go](pipeline/config.go) (`path` required, `kind` ∈ `{font,model,lut,other}`, optional `desc`); `Config.Assets` field added; `validate()` extended.
  - [schema/v1.0.json](schema/v1.0.json) and [schema/v1.1.json](schema/v1.1.json) updated with `assets` top-level property and `$defs/asset_ref`.
  - `TestSchemaSyncWithGoStructs` extended with `AssetRef` ↔ `asset_ref` check.
  GUI changes:
  - New [frontend/src/components/AssetManager.tsx](frontend/src/components/AssetManager.tsx) — modal registry editor with add/edit/remove, `FileBrowser` integration for path picking, and inline form validation.
  - [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts) — `AssetRef` interface + `JobConfig.assets` field.
  - [frontend/src/lib/jsonAdapter.ts](frontend/src/lib/jsonAdapter.ts) — `flowToConfig` passes `assets` through.
  - [frontend/src/app.tsx](frontend/src/app.tsx) — **Assets** toolbar button (with count badge) + `AssetManager` render; both `serialiseJob` and `buildJobRef.current` pass `job.assets`.
  - Toolbar badge CSS in [frontend/src/styles.css](frontend/src/styles.css).
  Documentation: [docs/gui.md](docs/gui.md) "Asset registry" section; [docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md) §3.5.10 and §6.8 #51 marked ✅. Roadmap §6.8 #51 ✅.

 Closes the usability gap reported against the per-filter Inspector (the three top fields `ID` / `Type` / `Filter` were always-editable text inputs that almost never wanted to be changed, every option row showed `int · default 0 · ≤ 1` then `set mode` as separate dim lines, and booleans were rendered as a `(default) / true / false` `<select>` even when the underlying AVOption was an `int` with `min=0 max=1`). Design captured in [docs/architecture/proposals/filter-properties-redesign.md](docs/architecture/proposals/filter-properties-redesign.md). Implemented:
  - **Header refactor** — for `filter`, `filter_source`, and `filter_sink` graph nodes the three structural identifiers (`id`, `type`, `filter`) collapse into a single `▸ Advanced` disclosure in [frontend/src/components/Inspector.tsx](frontend/src/components/Inspector.tsx) (`FilterAdvanced`). Inside the disclosure the type is read-only (it is determined when the node is created from the Palette) and the filter swap goes through a `Replace…` confirmation that warns the user it discards every option on the node. The Inspector heading + `describeKind` subtitle ("Audio filter" / "Video filter") already conveyed the kind, so the body of the panel now leads with the filter's own description and option list.
  - **Option-row layout** — the new `.filter-option-row` block in [frontend/src/styles.css](frontend/src/styles.css) reorders each AVOption to: `NAME` (uppercase label) → help text in body colour as the row's primary descriptive line → control on the left of a flex row → quiet `0.015625–64.0` range badge tucked against the right edge. The `default <n>` token is gone (the input's placeholder shows it instead) and so is the `<type>` token (the range formatting itself conveys the type — see below). The badge is suppressed entirely for enums, booleans, strings, and options whose min/max are both libavutil sentinels.
  - **Type-aware range formatting** — `rangeHint` in [frontend/src/components/FilterForm.tsx](frontend/src/components/FilterForm.tsx) renders `float` / `double` / `rational` endpoints with at least one decimal place (`0–1` becomes `0.0–1.0`, `0.015625–64` becomes `0.015625–64.0`) and integer-typed endpoints as plain integers (no spurious `.0`). This makes the range visually disambiguate the type without needing a separate token.
  - **Booleans never render as numbers.** `BoolToggle` in [frontend/src/components/controls/OptionControl.tsx](frontend/src/components/controls/OptionControl.tsx) replaces the old `(default) / true / false` `<select>` with a segmented `true` / `false` toggle plus a trailing `✕ clear` that drops the override. The toggle is also used for "implicit booleans" — `int`-typed AVOptions with `min=0 max=1` and named consts like `on=1` / `off=0`, `yes=1` / `no=0`, `enabled=1` / `disabled=0` (e.g. `acompressor`'s `mode` field). The committed string is the word `true` / `false` (libavutil's `av_opt_set` accepts both words and digits, so it round-trips cleanly).
  - **Integer rounding on commit.** `NumericInput` in `OptionControl.tsx` now uses commit-on-blur semantics. Integer-typed options round fractional input to the nearest valid integer (`Math.round` then clamp to `[min, max]`); float / double options accept integers verbatim and leave fractional input untouched. A pasted `2.6` into an `int` field commits as `3`, not as a libavutil parse error downstream. Non-finite input reverts to the previously saved value.
  - **Modified-options indicator** — a small accent-coloured `●` floats to the left of the option name when `def.params` carries a non-empty value for that key. Surfaces "what did I override?" at a glance.
  - **Out of scope (deferred)** — `unit`-grouped option sections, "Reset to defaults" / generated-CLI footer, container-specific metadata key autocomplete; these remain open in the proposal doc.

- **Wave 8 GUI completeness #50: filter expression authoring polish.** Closes the §3.5.8 residual after Wave 5 #20 shipped the core `ExpressionInput` control. Three independent improvements: **(1) Variable autocomplete dropdown.** While typing an identifier in any expression textarea, a floating completion list appears beneath the field showing matching filter variable names (teal) and libavutil built-in function names (purple), matching the existing syntax-highlight colour scheme. `↑`/`↓` navigate; `Tab`/`Enter` accept (replaces the partial word at cursor); `Esc` or continuing to type dismisses. `onMouseDown` with `preventDefault` prevents textarea blur before the click completes, eliminating the race condition inherent in blur-then-click. **(2) Context-aware eval preview.** `Inspector` now calls `resolveUpstreamPad(nodes, edges, nodeId)` which walks the graph edge list back from the filter node to the first input node whose file has been probed and extracts `{w, h, iw, ih, in_w, in_h, main_w, main_h, W, H, r, FR, sar, sr, nb_channels}` from its probed stream metadata. These are forwarded as extra URL query params on the `eval-expression` fetch, so the eval preview shows `= 880 (from context)` for `(main_w-tw)/2` on a 1920-wide source instead of `= 0 (vars=0)`. The status line switches between the two legends dynamically. `FilterForm` accepts a new `padHints?: Record<string, number>` prop, threaded through `OptionRow` → `OptionControl` → `ExpressionInput`; `ExpressionInput` includes `padHints` in the `URLSearchParams` and in the `useEffect` dependency array. **(3) Expanded cookbook.** COOKBOOK grows from 5 → 19 patterns spanning timeline gates (`between`, `gt`, `not(between)`), PTS speed controls, `drawtext` centering / bottom / top-right / scrolling-marquee, overlay centering, crop/pad centering, volume fade-in and in-then-out, `select` keyframes and every-5th-frame, `zoompan` Ken Burns slow zoom. Existing `\,` escape forms removed — unescaped commas are correct for JSON-stored option values. **Backend filter registry** expanded from 10 → 16 filters: `select` and `aselect` (frame-selection variables including `PICT_TYPE_I/P/B` constants and `concatdec_select`), `hue` (`n`, `pts`, `t`, `r`, `tb`), `geq` (pixel-equation variables `X`, `Y`, `W`, `H`, `N`, `T`, `BYTES`, `lum`, `cb`, `cr`, …), `trim` and `atrim` (`t`, `n`, `pos`, `s`, `sr`). Roadmap §6.8 #50 ✅.

- **Wave 8 GUI completeness #49: audio channel-routing matrix.** Closes the §2.8 / §3.5.9 GUI gap for `pan`, `channelmap`, `channelsplit`, `join`, `amerge`, and `amix`. Previously these filters were authorable only via the free-form `params` JSON dict — making non-trivial routing (e.g. a stereo downmix matrix or a multi-input join) impractical. New `AudioChannelForm` in [frontend/src/components/AudioChannelForm.tsx](frontend/src/components/AudioChannelForm.tsx) replaces the generic AVOption form for all six filters via the `AUDIO_ROUTING_FILTERS` set. `FilterForm` skips the AVOptions API fetch entirely for these filters and renders the routing sub-form instead. **`PanForm`** renders a 2-D gain matrix — rows are output channels, columns are input channels — backed by `params._pos0` (the bare positional argument passed to libavfilter's `pan`). Input and output layouts are chosen from a standard preset catalogue (14 layouts, `mono` → `7.1`) with autocomplete; the channel list appears as a monospace hint. Non-zero cells are tinted with an accent colour. Positional channel names (`c0`, `c1`, …) in existing specs are translated to named form on load. **`ChannelMapForm`** exposes per-output-channel source dropdowns backed by `params.map` (`IN_CH-OUT_CH|…`) and `params.channel_layout`. **`ChannelSplitForm`** shows a single layout selector and a notice listing the N output pads. **`JoinForm`** provides stream-index + channel pickers for each output channel, backed by `params.map` (`STREAM.IN_CH-OUT_CH|…`), `params.channel_layout`, and `params.inputs`. **`AMergeForm`** exposes an input-count spinner with a layout-union hint. **`AMixForm`** adds per-input weight fields (space-separated `params.weights`) plus `duration`, `normalize`, and `dropout_transition` selects. Every sub-form includes a live monospace spec-preview row. CSS grid layout uses `color-mix()` for active-cell tinting. Roadmap §6.8 #49 ✅.

- **Wave 8 GUI completeness #48: HLS / DASH / Tee output wizard forms.** Closes the §2.8 / §3.5.5 GUI gap for the typed `Output.HLS *HLSOptions`, `Output.DASH *DASHOptions`, and `Output.Targets []TeeTarget` blocks landed in Waves 1 #5 and 3 #12. Previously, the Inspector showed only a free-text `format` field on Output nodes — the structured HLS / DASH / Tee fields were authorable only by editing the raw JSON. Three new wizard components and a kind selector in [frontend/src/components/Inspector.tsx](frontend/src/components/Inspector.tsx) close the gap. **Kind selector** — a `Kind` `<select>` (`'' | 'file' | 'tee'`) at the top of every Output form switches between a plain file output (all standard fields visible) and a tee fan-out output (URL/format/codec/BSF fields hidden, `TeeForm` shown). **`HLSForm`** ([frontend/src/components/HLSForm.tsx](frontend/src/components/HLSForm.tsx)) renders when `output.format === 'hls'`: numeric inputs for `hls_time`, `hls_init_time`, `hls_list_size`, `hls_start_number`; a `playlist_type` select (`'' | 'event' | 'vod'`); a `segment_type` select (`'' | 'mpegts' | 'fmp4'`) that conditionally shows `fmp4_init_filename` only for fMP4 segments; text inputs for `segment_filename` and `master_pl_name`; a `VarStreamMapEditor` that presents one structured row per ABR rendition (stream types `v:`/`a:`/`s:` with per-group indices, serialised to the space-separated `a:0,v:0 a:1,v:1` token format consumed by `hlsenc`); and a `FlagsPicker` multi-checkbox for all 13 `hls_flags` values (`delete_segments`, `append_list`, `round_durations`, `discont_start`, `split_by_time`, `program_date_time`, `second_level_segment_index`, `second_level_segment_duration`, `second_level_segment_size`, `temp_file`, `independent_segments`, `iframes_only`, `single_file`). **`DASHForm`** ([frontend/src/components/DASHForm.tsx](frontend/src/components/DASHForm.tsx)) renders when `output.format === 'dash'`: numeric inputs for `seg_duration`, `frag_duration`, `window_size`, `extra_window_size`; text inputs for `init_seg_name`, `media_seg_name`, `adaptation_sets`; tri-state toggles (unset / true / false via `<select>`) for `use_template` and `use_timeline` so LL-DASH semantics can be forced off without implicitly setting a default; single-bit bool toggles for `streaming`, `ldash`, `hls_playlist` (CMAF dual-manifest mode), `single_file`; and a `FlagsPicker` for 6 `dash_flags` values (`default_base_url_override`, `round_durations`, `single_file_name`, `global_sidx`, `write_prft`, `allow_media_loss`). **`TeeForm`** ([frontend/src/components/TeeForm.tsx](frontend/src/components/TeeForm.tsx)) renders when `output.kind === 'tee'`: one collapsible `TeeTargetEditor` row per `TeeTarget` (first row open by default, subsequent rows closed with a `▸ Target N — <url>` header); per-target fields include `url` (required, red asterisk and error outline when empty, wired to `FileBrowser`), `format`, `select`, `bsfs`, `onfail` (`'' | 'abort' | 'ignore'` select), `use_fifo` (tri-state select), `fifo_options` (text input shown only when `use_fifo === 'true'`), and a `ParamsEditor` for additional target-level AVOptions; `+ add target` appends a blank row, `×` removes. All three components read from and write to the existing `Output` shape in [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts) without any schema or backend changes — the typed fields were already round-trip-complete. Roadmap §6.8 #48 ✅. Backend references: `Output.HLS`/`Output.DASH` exercised by `testdata/examples/41_hls_vod.json` + `42_dash_basic.json` (Wave 3 #12); `Output.Targets` exercised by Wave 1 #5 tee fixtures. **Out of scope (deferred):** ABR variant-stream autocomplete from upstream encoder graph nodes (the `VarStreamMapEditor` rows are currently free-numeric — wiring the stream-group indices to the actual encoder nodes in the graph requires cross-component graph introspection); per-target BSF chain structured editor (the `bsfs` field uses the same free-text input as pre-Wave-8 #46 output BSF — the full chain editor is only on the output-level BSF sections added in Wave 8 #46).

- **Wave 8 GUI completeness #47: chapter / metadata editor.** Closes the §2.8 / §3.5.4 GUI gap for the container-metadata + chapter-table fields landed in Wave 1 #2 / #3. Per-output `Output.metadata` (`-metadata key=value` container tags like `title`, `artist`, `comment`, `genre`, `date`) was unauthorable from the GUI even though the schema field shipped earlier; per-output `Output.chapters` (matroska / mp4 / ogg / ffmetadata) was likewise stuck at JSON-edit-only. New `MetadataEditor` in [frontend/src/components/Inspector.tsx](frontend/src/components/Inspector.tsx) is a thin key/value wrapper around the existing `ParamsEditor` that strips empty keys on save and clamps an empty map to `undefined` (keeps the JSON clean). New `ChaptersEditor` / `ChapterRow` / `NumericField` render a sortable `(start, end, title)` table — each row carries `↑` / `↓` reorder buttons (disabled at endpoints), `×` remove, and a `▸ Metadata (N)` collapse that reveals a per-chapter key/value editor for chapter-scoped tags. `+ add` auto-fills the new row's `start` from the previous row's `end` (the common authoring pattern of contiguous chapters); times are free-text seconds with `inputMode="decimal"` so mobile keyboards bring up the numeric pad, parsed via `parseFloat` on blur and reverted to the prior value when input is non-finite or negative. The per-stream `metadata` field is unchanged (already authorable via the Wave 8 #45 `StreamSpecForm`). Roadmap §6.8 #47 ✅. Backend reference: container metadata via [`av.OutputFormatContext.SetMetadata`](av/encode.go) and chapter writeback via libavformat's `AVFormatContext.chapters` (set before `WriteHeader`); the runtime sink in [pipeline/handlers.go](pipeline/handlers.go) already wires both surfaces into the muxer. **Out of scope (deferred):** typed key autocomplete from container-specific tag spec (matroska's `TITLE` / `ARTIST` vs MP4's `©nam` / `©ART` — the libavformat per-container metadata-conv tables (libavformat/matroskaenc.c, libavformat/movenc.c) handle the rewrite at mux time, so the user sees the canonical short keys regardless); `HH:MM:SS[.ms]` time-input parsing on chapter rows (currently float seconds — matches how `Output.Chapters[].Start/End` are typed); per-stream chapter scoping (FFmpeg containers are chapter-per-file, not chapter-per-stream).
- **Wave 8 GUI completeness #46: BSF chain editor.** Closes the §2.8 / §3.5.3 GUI gap for the bitstream-filter chain fields landed in Wave 3 #13. The single free-text input on `Output.bsf_video` / `bsf_audio` / `bsf_subtitle` previously forced authors to know libavcodec's `f1=k=v:k=v,f2` chain syntax (parsed by `av_bsf_list_parse_str` in [libavcodec/bsf.c](../ffmpeg/libavcodec/bsf.c)) — easy to mis-quote and impossible to introspect / reorder once entered. New [frontend/src/lib/bsf.ts](frontend/src/lib/bsf.ts) `parseBSFChain(spec)` / `serializeBSFChain(entries)` round-trip the canonical chain spec into a `BSFEntry[] = {name, params}[]` shape; the parser splits on bare `,` then `:` then `=` (no quoted-value support — the underlying av_bsf parser doesn't have that either). New `BSFEditor` in [frontend/src/components/Inspector.tsx](frontend/src/components/Inspector.tsx) renders three sections in the Output form (one per media type), each showing one card per chain entry with a datalist-backed filter-name input (per-kind presets: video → `h264_mp4toannexb`, `hevc_mp4toannexb`, `h264_metadata`, `hevc_metadata`, `av1_metadata`, `h264_redundant_pps`, `dump_extra`, `extract_extradata`, `filter_units`, `noise`, `null`, `setts`, `trace_headers`; audio → `aac_adtstoasc`, `mp3decomp`, `opus_metadata`, `noise`, `null`, `setts`; subtitle → `mov2textsub`, `text2movsub`, `null`), `↑` / `↓` reorder buttons (disabled at endpoints), `×` remove, `+ add`, and a per-entry `ParamsEditor` for the `k=v` AVOptions. A live monospace preview of the serialised chain (`h264_mp4toannexb,h264_metadata=video_full_range_flag=1`) sits next to the `+ add` button so power users can confirm the exact spec before save. Empty chains serialise to `undefined` (cleans up the JSON). Roadmap §6.8 #46 ✅. Backend reference: chain runtime exercised by the Wave 3 #13 fixtures and ffcli round-trips in [compat/ffcli/bsf_test.go](compat/ffcli/bsf_test.go). **Out of scope (deferred):** AVOption-typed params (the `params` editor is currently free-text key/value — promoting it to typed AVOption controls would mean mining `AVBitStreamFilter.priv_class` the same way Wave 4 #19 mines codec/filter AVOptions; tracked separately); per-stream BSF targeting beyond the three media-type buckets (would require schema change to `[]{specifier, chain}`); BSF availability probe (`av.ListBSFs()` would let the datalist auto-prune to filters built into the running libavcodec).

- **Wave 8 GUI completeness #45: multi-output inspector with per-stream encoder tabs.** Closes the §2.8 / §3.5.2 GUI gap that left `Output.streams[]` data-model complete on the backend (Wave 1 #3 disposition + per-stream metadata, Wave 6 #30 per-stream encoder overrides) but unauthorable from the GUI. New `OutputTabs` strip in [frontend/src/components/Inspector.tsx](frontend/src/components/Inspector.tsx) lists every non-implicit `Output` flow node in the current graph (rendered only when ≥ 2 outputs exist; single-output graphs are visually unchanged) and clicking a tab calls a new `Inspector.onSelectNode?: (id: string) => void` prop, wired in [frontend/src/app.tsx](frontend/src/app.tsx) to `setSelectedId` so the canvas-selection halo follows the inspector. New `StreamsEditor` renders a sibling tab strip beneath the Timing fields with one tab per `Output.streams[]` entry plus an inline `+ add` button (creates `StreamSpec{type:"v", index:N}`); the per-stream `StreamSpecForm` edits `type` (v/a/s/d `<select>`), `index` (positive integer), `disposition` (`+`-separated `AV_DISPOSITION_*` flags), `metadata` (key/value rows via the existing `ParamsEditor`), and a nested `EncoderOverrideForm` covering `encoder.codec` (free-text codec name like `libx264`) and `encoder.options` (key/value via `ParamsEditor`). Empty encoder override (no codec, no options) is automatically pruned to `undefined` so the JSON stays clean; same for empty metadata maps. New `.inspector-tabs` / `.inspector-tab` / `.inspector-tab.active` CSS in [frontend/src/styles.css](frontend/src/styles.css) — wraps when there are too many tabs to fit, mirrors the segmented-control colour scheme. Roadmap §6.8 #45 ✅. Backend reference: per-stream encoder overrides exercised by [pipeline/per_stream_encoder_test.go](pipeline/per_stream_encoder_test.go) (overlay onto synthetic encoder when `expandImplicitEncoders` runs). **Out of scope (deferred to follow-up Wave 8 items):** subtitle disposition flag-checkbox UI (#52 — current free-text `disposition` field accepts the same flags), chapter / metadata table editor (#47 ✅ — landed in this Wave 8 batch), BSF chain sortable editor (#46), encoder codec autocomplete from `/api/nodes` (the codec field is currently free-text — same as the existing `Codec (video)` row when no upstream encoder is wired). Pre-existing test failures in `TestExamplesAllSinksHaveEncoder/{13_text_overlay, 23_burn_in_srt, 24_burn_in_ass}.json` and `TestExamplesRun/{07_audio_only, 12_vp9_opus}.json` remain environment-dependent and unrelated to this change.

### Changed
- **GUI toolbar — graph identity + Open / Save / Save As… (replaces Import / Export).** Renames `Import` → `Open…` and `Export` → `Save` + `Save As…` so the verbs match desktop conventions, and threads a typed `GraphIdentity` through the toolbar so the user can always tell which graph they are editing. New union type in [frontend/src/app.tsx](frontend/src/app.tsx): `{kind:'empty'} | {kind:'example', url, name} | {kind:'file', name, handle?} | {kind:'unsaved'}` plus a `dirty` boolean. The previous `Example:` dropdown is now labelled `Graph:`; when the identity is not an example it shows a disabled current-state option above the example list (`(empty)` / `<filename>` / `<filename> •` when dirty / `<not saved>` after the user edits an example or a fresh New graph). Edits flip a loaded example's identity to `unsaved` and mark file-backed identities dirty (via `markDirty` wired into `onNodesChange` / `onEdgesChange` (skipping pure `select` / `dimensions` events) / `onConnect` / `onNodeUpdate` / `onNodeDelete` / drop-from-palette); switching examples confirms a discard when dirty. Open and Save use the [File System Access API](https://developer.mozilla.org/docs/Web/API/Window/showOpenFilePicker) (`showOpenFilePicker` / `showSaveFilePicker` + `FileSystemFileHandle.createWritable`) when available so a chosen file is *remembered* — subsequent `Save` clicks overwrite the same path silently and reset dirty=false; `Save As…` always prompts. Browsers without the API (Firefox, Safari) fall back transparently to a hidden `<input type=file>` for Open and an anchor-download for Save / Save As… (identity remains `unsaved` since we can't learn where the download landed — calling that "saved" would lie). Save is disabled when there's nothing to write (no nodes, or a clean file-backed graph); the button title shows the destination path on hover. `Import FFmpeg command` shortened to `Import FFmpeg…` (still an import: source is a different format, not a MediaMolder file). [HelpDialog](frontend/src/components/HelpDialog.tsx) updated to the new vocabulary.

### Added
- **GUI usability — friendly node palette (slices 1–3 of `docs/roadmap/ui_improvements.md`).** Three coordinated changes that make the palette approachable for non-technical users without removing anything power users rely on. **(Slice 1 — backend curation table.)** New [internal/gui/curation.go](internal/gui/curation.go) declares a curated registry (`curatedNodes`) keyed by canonical libavcodec / libavfilter name, each carrying a `Friendly` display label (e.g. `libx264` → `"x264"`, `scale` → `"Resize"`, `loudnorm` → `"Loudness normalise (EBU R128)"`) and search `Aliases` (`libx264` → `["h264","avc","mp4"]`, `loudnorm` → `["normalize","loudness","lufs"]`). Coverage spans the encoder set called out in `ui_improvements.md` (software + hardware H.264/H.265/AV1 variants for VideoToolbox / NVENC / QSV / AMF / VAAPI; ProRes / DNxHD / FFV1; AAC / Opus / MP3 / FLAC / ALAC / AC-3 / E-AC-3 / PCM; subtitle muxers), the most-used 28 filters (`scale`, `crop`, `pad`, `rotate`, `transpose`, `hflip`, `vflip`, `fps`, `setpts`, `trim`, `atrim`, `fade`, `afade`, `yadif`, `bwdif`, `eq`, `curves`, `colorbalance`, `hue`, `lut3d`, `tonemap`, `drawtext`, `drawbox`, `subtitles`, `hqdn3d`, `nlmeans`, `unsharp`, `volume`, `loudnorm`, `dynaudnorm`, `acompressor`, `highpass`, `lowpass`, `aresample`, `pan`, `format`, `aformat`), the Wave 8 #44 virtual sources (`color`, `testsrc2`, `smptebars`, `sine`, `anullsrc`), and the three built-in Go processors. New JSON fields `common bool`, `friendly_name string`, `aliases []string` extend `internal/gui/api.go::NodeCatalogEntry`; `handleListNodes` now calls `applyCuration(*e)` on every emitted entry plus auto-flags the synthetic built-ins (input / output / copy_* / filter_source / filter_sink / lavfi_input) as `Common=true` so they always appear in the default view. Drift guard: [internal/gui/curation_test.go](internal/gui/curation_test.go)::`TestCuratedNodesResolveToRealEntries` walks every `curatedNodes` key and asserts it matches an entry in `av.ListCodecs()` (encoders), `av.ListFilters()`, or `processors.Names()`. A small `optional` set tolerates configure-flag-gated codecs (`libx264`, `libx265`, `libfdk_aac`, `libopus`, `libsvtav1`, `libvpx-vp9`, all hardware encoders, `subtitles`/`ass`/`drawtext`/`tonemap`, the in-tree processors) so the test only fails on definitively-misspelled keys. **(Slice 2 — Palette Common/All + Friendly/Library toggles.)** [frontend/src/components/Palette.tsx](frontend/src/components/Palette.tsx) gains two segmented controls above the existing search box: `[Common · All]` (default `Common`) and `[Friendly · Library]` (default `Friendly`). Both persist to `localStorage` (`mm.palette.scope`, `mm.palette.naming`) so the user's choice survives reloads. The grouping pipeline filters entries via `scope === 'all' || e.common || forcedAllSubs.has(subKey)` — Common view hides every non-curated entry by default, but a free-text search bypasses the filter so power users can always reach `eq2` / `xstack` / etc. without flipping the toggle, and a per-subcategory `Show all in this section…` button locally promotes one subcategory to the full list (kept across re-renders via a `Set<string>`) without affecting the others. Free-text search now also matches against `friendly_name` and `aliases` (`"h264"` finds `libx264`; `"loudness"` finds `loudnorm`). Sticky footer hint at the bottom of the palette nudges Common-view users toward `All` when they need something exotic. New `.palette-toggles` / `.segmented*` / `.palette-footer-hint` styles in [frontend/src/styles.css](frontend/src/styles.css). **(Slice 3 — `displayName` helper across Palette / MMNode / Inspector.)** New [frontend/src/lib/friendlyNames.ts](frontend/src/lib/friendlyNames.ts) provides the cross-component naming-mode contract: `displayName(entry, mode)` (returns the friendly label in friendly mode, falls back to label/name in library mode), `useNamingMode()` hook (subscribes to changes via a custom `mm.palette.naming.changed` event so flipping the toggle re-renders every node and inspector header in place — no React context plumbing required), `registerFriendlyNames(entries)` / `lookupFriendlyName(name)` module-level lookup table populated from `/api/nodes` so graphs loaded from JSON (which only carry the canonical libav name) still pick up curated headings. New `friendly_name?` field threaded through `PaletteEntry` (spawn.ts) → `FlowNodeData.friendlyName` (jsonAdapter.ts) so dropped nodes carry their friendly label without a runtime lookup; loaded nodes resolve via `lookupFriendlyName(data.label)` instead. [frontend/src/components/MMNode.tsx](frontend/src/components/MMNode.tsx) heading uses `displayName({name: data.label, friendly_name: friendly}, naming)`. [frontend/src/components/Inspector.tsx](frontend/src/components/Inspector.tsx) heading does the same and additionally renders the canonical name underneath in monospace (`<div class="inspector-canonical"><code>{data.label}</code></div>`) when friendly mode is active and the friendly name differs — power users always see the libav name without losing the friendlier UI. Roadmap §A–C of `docs/roadmap/ui_improvements.md` ✅. Pre-existing test failures in `TestExamplesAllSinksHaveEncoder/{13_text_overlay, 23_burn_in_srt, 24_burn_in_ass}.json` and `TestExamplesRun/{07_audio_only, 12_vp9_opus}.json` are environment-dependent (this FFmpeg build lacks `--enable-libass` / `--enable-libopus` / `--enable-libvpx`) and unrelated to this change.

- **Wave 8 GUI completeness #44: virtual-source palette (drag-and-drop source / sink filter nodes + lavfi shorthand).** Closes the §2.8 / §3.5.1 first GUI item now that Waves 7 #36a–e have landed the typing + runtime + asset-reference perimeter. Backend palette emission in [internal/gui/api.go](internal/gui/api.go)::`handleListNodes` now walks `av.ListFilters()` a second time after the 1→1 filter loop and emits curated `NodeCatalogEntry` records for every member of `pipeline.knownFilterSources` (`color`, `testsrc`, `testsrc2`, `smptebars`, `smptehdbars`, `mandelbrot`, `life`, `yuvtestsrc`, `rgbtestsrc`, `sine`, `anullsrc`, `aevalsrc`, `movie`, `amovie`) under `Category="Sources" / Subcategory="Virtual sources" / Type="filter_source"`, plus `pipeline.knownFilterSinks` (`nullsink`, `anullsink`) under `Category="Sinks" / Subcategory="Virtual sinks" / Type="filter_sink"` — entries are filtered against `av.ListFilters()` so filters absent from the running libavfilter (e.g. `mandelbrot` on a stripped build) are silently hidden, matching the existing `Filters` category behaviour. The allow-lists are mirrored locally in `internal/gui/api.go::virtualSourceFilters` / `virtualSinkFilters` to avoid a `pipeline → internal/gui` cgo import cycle (kept in sync manually). Per-entry curated `Label` / `Description` (e.g. `"Color (solid colour video)"`, `"Testsrc2 (test pattern v2)"`, `"Sine (audio test tone)"`) plus a `duration=N` / `nb_frames=N` hint that documents Wave 7 #36c's bounded-source requirement. New `Type="lavfi_input"` palette entry materialises as a top-level `Input{kind:"lavfi", url:"anullsrc=r=48000:cl=stereo"}` so the existing input-inspector form edits the libavfilter graph spec in the URL field. Frontend wiring extends [`spawnNodeFrom`](frontend/src/lib/spawn.ts) with a `lavfi_input` arm (creates the lavfi-flavoured `Input` with a sane sample spec and `INPUT_PREFIX` flow-id) and broadens the existing NodeDef-spawning branch to recognise `filter_source` / `filter_sink` (both set `def.filter = entry.name`; `filter_source` additionally seeds `def.params = {duration: "5"}` so the node satisfies the Wave 7 #36c "must be bounded" validator out of the box, except for `anullsrc` / `aevalsrc` which are always lazy and have no duration cap). [`MMNode`](frontend/src/components/MMNode.tsx) treats `data.kind === "filter_source"` as input-shaped (no target handle rendered) and `"filter_sink"` as output-shaped (no source handle rendered) so the React-Flow node looks visually identical to a regular `Input` / `Output` node — guarantees the user cannot draw an inbound edge into a source-only filter or an outbound edge from a sink-only filter, mirroring `graph.Build`'s validator. New `describeKind` arms render `"Video virtual source"` / `"Audio virtual source"` / `"Video virtual sink"` / `"Audio virtual sink"` headings (per-stream-type via the existing `single` derivation). [`Inspector`](frontend/src/components/Inspector.tsx) routes `filter_source` / `filter_sink` through the existing `FilterForm` so the AVOption-typed parameter editor (Wave 4 #19) works for free — `color`, `testsrc2`, `sine`, `mandelbrot`, `movie`, `nullsink` etc. all render their typed AVOptions immediately on drag-and-drop with no per-filter form code. Roadmap §6.8 #44 ✅. **Out of scope for this PR:** asset picker for `movie` / `amovie` `filename` (deferred to Wave 8 #51 asset-manager); per-filter pre-populated geometry / colour / sample-rate defaults beyond the bounded-duration seed (the FilterForm's AVOption defaults already cover sane choices); lavfi-shorthand syntax helper / autocomplete (the URL field is free-text — same as Wave 5 #25's raw-stream URL field). Pre-existing test failures in `TestExamplesAllSinksHaveEncoder/13_text_overlay.json`, `23_burn_in_srt.json`, `24_burn_in_ass.json` and `TestExamplesRun/07_audio_only.json`, `12_vp9_opus.json` are environment-dependent (this FFmpeg build lacks `--enable-libass` / `--enable-libopus` / `--enable-libvpx`) and unrelated to this change.

- **Wave 7 filtergraph completion #40: mixed labelled / unlabelled `-filter_complex` outputs.** Closes the §2.3 pad-binding-quirk gap. New `compat/ffcli.NormalizeFilterComplex(spec string) string` ([compat/ffcli/filter_complex.go](compat/ffcli/filter_complex.go)) rewrites a `-filter_complex` spec into the canonical labelled form expected by `avfilter_graph_parse_ptr` (libavfilter/graphparser.c::`parse_outputs`). Chains whose last filter has no trailing pad label are tagged with synthetic `[mm_fc_out_N]` labels; a missing leading label on the first chain becomes `[mm_fc_in_0]`. Internal labels (produced and consumed within the spec) are left untouched. The exporter half (Wave 8 #53) emits the same canonical labelled form, which makes the round-trip idempotent: `Normalize(Normalize(s)) == Normalize(s)`. Roadmap §6.7 #40 ✅. Regression coverage: [compat/ffcli/filter_complex_test.go](compat/ffcli/filter_complex_test.go) — `TestNormalizeFilterComplex_RoadmapExample` (the literal roadmap input `[0:v]split=2[a][b]; [a]scale=720:-1; [b]scale=480:-1` → canonical `[0:v]split=2[a][b];[a]scale=720:-1[mm_fc_out_0];[b]scale=480:-1[mm_fc_out_1]` plus the idempotency assertion), `TestNormalizeFilterComplex_AlreadyLabelled` (no-op on canonical input), `TestNormalizeFilterComplex_DanglingLeadingInput` (synthesises `[mm_fc_in_0]` when the first chain has no source label), `TestNormalizeFilterComplex_MultiFilterChain` (only the last filter of a `,`-joined chain gets the trailing label), `TestNormalizeFilterComplex_Empty` (empty spec / separator-only spec → empty string). **Out of scope:** wiring `-filter_complex` into the main `ffcli.Parse` so spec strings actually build filter nodes with edges — that's a separate, larger effort that depends on edge wiring through pad labels in `pipeline.NodeDef`. The normalisation primitive is the prerequisite that lets the parser, when added, treat every chain identically (every pad has an explicit label) instead of carrying special cases for dangling outputs.
- **Wave 7 filtergraph completion #39: per-frame `AVFrame->metadata` propagation.** Closes the §2.3 sidedata gap. Investigation showed libavfilter already propagates `AVFrame->metadata` across `buffersrc → filter → buffersink` natively, and the `metadata` (vf_metadata.c) / `ametadata` (af_metadata.c) filters work as regular `KindFilter` nodes — no new node kind, schema field, or runtime dispatcher arm was required (the roadmap's speculative `KindMetadataFilter` proved unnecessary because per-frame metadata is intrinsic to `AVFrame` and rides on `av_frame_ref` / `av_frame_clone`, unlike the container/stream metadata + chapters surface from Wave 2 #11 which lives on `AVFormatContext` / `AVStream`). The remaining gap was Go-side access for processors that want to read or write per-frame keys: added [av/metadata.go](av/metadata.go) `Frame.Metadata()` (returns the full `AVDictionary` as a `map[string]string`), `Frame.GetMetadata(key string) string` (single-key lookup via `av_dict_get`), and `Frame.SetMetadata(key, value string) error` (insert-or-replace via `av_dict_set` on `AVFrame->metadata`). All three reuse the existing `dictToMap` / `dict_set` cgo helpers from the container-metadata code path. Values published via `Frame.SetMetadata` survive `av_frame_clone` / `av_frame_ref` (the same paths libavfilter uses to hand frames between nodes) and are therefore visible to any downstream `metadata=mode=print` (or `drawtext=text='%{metadata\:key}'`) filter, as well as to subsequent Go processors via `Frame.GetMetadata`. Roadmap §6.7 #39 ✅, §2.3 sidedata row flipped from ⚠️ to ✅. Regression coverage: [av/frame_metadata_test.go](av/frame_metadata_test.go) `TestFrameMetadataRoundTrip` (set/get/list, missing-key empty-string contract, empty-key no-op, nil-receiver tolerance) and [testdata/examples/51_metadata_filter.json](testdata/examples/51_metadata_filter.json) (BBB_10sec.mp4 video → `metadata=mode=add:key=mm.test:value=hello` → `metadata=mode=print:file=frame_metadata.txt` → libx264 → mp4 end-to-end via TestExamplesRun, with the metadata-print output file redirected to the test temp dir alongside the existing `frame_info.jsonl` / `scene_changes.jsonl` / `detections.jsonl` redirections in [pipeline/examples_run_test.go](pipeline/examples_run_test.go)). **Out of scope:** the dynamic ZMQ-driven per-frame metadata source (separate §2.3 row, deferred); a Frame⇄ProcessorMetadata bridge that would auto-mirror processor `Custom` keys onto `AVFrame->metadata` (worth its own item — processors that want this today can call `Frame.SetMetadata` directly inside `Process`).
- **Wave 7 filtergraph completion #37: cross-media-type filter contract (`output_media_type` field + curated registry).** Closes the audio→video routing gap that blocked `showwavespic`, `showspectrumpic`, `showvolume`, and the rest of libavfilter's `avf_*` family from being expressed as MediaMolder graph nodes. New `OutputMediaType` field on [pipeline/NodeDef](pipeline/config.go) (mirrored on [graph.NodeDef](graph/graph.go) + [graph.Node](graph/graph.go) and [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts), enum on both [schema/v1.0.json](schema/v1.0.json) and [schema/v1.1.json](schema/v1.1.json) with values `video` / `audio` / `subtitle` / `data`) declares the media type produced on a filter node's outbound pads — required for any filter whose output type cannot be inferred from the inbound edge type. New [pipeline/cross_media_filters.go](pipeline/cross_media_filters.go) carries the `crossMediaTypeFilters` registry covering every `avf_*` filter declared in `libavfilter/allfilters.c` (`a3dscope`, `abitscope`, `adrawgraph`, `agraphmonitor`, `ahistogram`, `aphasemeter`, `avectorscope`, `showcqt`, `showcwt`, `showfreqs`, `showspatial`, `showspectrum`, `showspectrumpic`, `showvolume`, `showwaves`, `showwavespic` — all audio→video). Three integration points: (1) `pipeline.validate()` calls the new `validateCrossMediaTypeFilters(cfg)` after `validateMovieFilterParams`, which rejects a filter node naming a registry filter when its outbound edge `type` (or any conflicting explicit `output_media_type`) doesn't match the registry's produced type — catches mis-wired waveform/spectrogram graphs at config-load time rather than as an opaque libavfilter pad-type mismatch hundreds of milliseconds into job startup. Bogus `output_media_type` values (`"banana"`) are also rejected. (2) `Config → graph.Def` conversion in [pipeline/handlers.go](pipeline/handlers.go) auto-fills `OutputMediaType` from the registry when the user did not declare one, so the runtime can route without the user spelling it out in JSON. (3) `graph.Build` propagates `OutputMediaType` to `graph.Node` and validates that every outbound edge's `Type` matches the declared `OutputMediaType` — a second defensive layer in case a programmatic caller bypasses the pipeline config validator. (4) `graphRunner.createFilter` in [pipeline/handlers.go](pipeline/handlers.go) detects cross-media nodes via `node.OutputMediaType != node.Inbound[0].Type` and forces them through `NewComplexFilterGraph` instead of the simple-1→1 fast path — `NewVideoFilterGraph` / `NewAudioFilterGraph` hard-wire the buffersink media type to match the buffersrc, so a single 1→1 cross-media filter (e.g. `[in0]showwavespic[out0]`) needs the complex graph constructor where input/output pad media types are configured independently. Roadmap §6.7 #37 ✅, §1 `waveform` row flipped to ✅. Regression coverage: [graph/output_media_type_test.go](graph/output_media_type_test.go) (4 tests covering Build propagation, edge-type mismatch rejection, non-filter rejection, invalid value rejection), [pipeline/cross_media_filters_test.go](pipeline/cross_media_filters_test.go) (6 tests covering accept-on-match, reject-on-edge-mismatch, reject-on-conflicting-declaration, accept-on-explicit-match, ignore-non-cross-media, reject-on-bogus-value, plus `edgeFromsNode` helper), and [testdata/examples/50_audio_waveform.json](testdata/examples/50_audio_waveform.json) (BBB_10sec.mp4 audio track → `showwavespic=s=640x120` → `format=pix_fmts=yuv420p` → libx264 → mp4 end-to-end via TestExamplesRun, exercises the full validator + auto-fill + complex-path runtime behaviour). **Out of scope (deferred):** `concat=v=1:a=1` mixed-type multi-pad routing (requires per-output-pad `output_media_type` lists, not just a scalar — tracked separately under #41 channel manipulation infrastructure).
- **Wave 7 filtergraph completion #36e: `movie` / `amovie` second-asset support (security validator + per-node `protocol_whitelist`).** Closes the security perimeter on the only members of the `knownFilterSources` allow-list that touch the filesystem (or, with a permissive whitelist, the network) — every other source filter (`color`, `testsrc`, `sine`, `anullsrc`, …) is purely synthetic. New [pipeline/movie_filter_security.go](pipeline/movie_filter_security.go) adds `validateMovieFilterParams(cfg)` (called from `pipeline.validate()` after `validateFilterAvailability`) which, for every `filter_source` node whose filter is `movie` or `amovie`, requires a non-empty `filename` parameter (accepts both `params.filename` and the positional `params._pos0` form used by `ffcli`'s `movie=logo.png` shorthand) and rejects NUL / CR / LF bytes in it (those would otherwise truncate the libavfilter args parser early or break out of the args string entirely and inject a synthetic filter chain). Also rejects an explicit empty `protocol_whitelist` parameter or empty entry within it, surfacing the misconfiguration at parse time rather than as an opaque libavformat error at runtime. New `movieFilterParamsForSpec(filter, params)` helper rewrites the per-node `protocol_whitelist` shortcut as a libavformat `format_opts` entry (`format_opts=protocol_whitelist=file,crypto`) so the underlying demuxer actually honours the policy when invoked from inside the `movie` / `amovie` filter — the existing `buildFilterSpec` quote() machinery wraps any value containing `,` or `;` in single quotes so the libavfilter args tokenizer keeps the whole thing as one value. The injection is bypassed (user opted into the raw libavformat dictionary) when params already carry a `format_opts`. `graphRunner.createFilterSource` in [pipeline/handlers.go](pipeline/handlers.go) calls the helper before `buildFilterSpec`. Asset-manager hook (Wave 8 #51) is the documented integration point: when a managed asset registry lands, this is where filename resolution / caching / dedupe will plug in. Roadmap §6.7 #36e ✅. Regression coverage: [pipeline/movie_filter_security_test.go](pipeline/movie_filter_security_test.go) (11 unit tests covering filename presence + sanitisation + positional form + protocol_whitelist well-formedness + format_opts injection + pass-through for non-movie filters) and [testdata/examples/49_movie_logo_overlay.json](testdata/examples/49_movie_logo_overlay.json) (BBB_10sec.mp4 → `movie=filename=../testdata/sample.jpg:loop=1` → `scale=200:-1` → `overlay=W-w-10:10` → libx264 → mp4 end-to-end via TestExamplesRun, exercises the full validator + format_opts + runtime-handler path through a multi-input `overlay`). **Out of scope (deferred):** ffcli `-filter_complex` importer detection of `movie=` / `amovie=` (waits on Wave 7 #40's `-filter_complex` parser) and the asset-manager hook implementation itself (Wave 8 #51).
- **Wave 7 filtergraph completion #36d: `KindFilterSink` runtime handler.** Symmetric counterpart to #36c. Adds `graphRunner.createFilterSink` in [pipeline/handlers.go](pipeline/handlers.go) which builds an `av.SinkFilterGraphConfig` from `node.Inbound` (one `FilterPadConfig` per inbound edge with width/height/pix_fmt/time_base/frame_rate or sample_fmt/sample_rate/channels resolved via `resolveEdgeStreamInfo`) and stores the resulting `*av.FilterGraph` in the existing `r.filters` map. New `buildSinkFilterSpec(base, numIn)` prepends `[in0][in1]…` to the user spec so a `KindFilterSink` node with `filter:"nullsink"` becomes the parsed graph `[in0]nullsink`. New `graphRunner.handleFilterSink` is the runtime worker — single-input fast path drains the channel directly into `PushFrame`/`Flush`; multi-input path mirrors `handleFilter`'s serialised-goroutine pattern (per-input feeder goroutines forwarding `(padIdx, *Frame|nil)` messages through a single buffered channel, with each `nil` triggering `FlushAt(padIdx)`). EAGAIN/EOF from `PushFrameAt` is tolerated (mirrors `handleFilter`'s xfade/trim handling). The dispatcher in `graphRunner.handle` flips from the previous `"not yet implemented (Wave 7 #36d pending)"` placeholder to `r.handleFilterSink(ctx, node, ins)`. `engine.go` init switch gains a `case graph.KindFilterSink:` arm calling `runner.createFilterSink(dag, node)` (errors wrapped as `"create filter_sink %q: %w"`). `engine.go::stepForward(StateReady)` and `pipeline.validate()` outputs check both relaxed: zero `Outputs` is now legal when at least one `filter_sink` graph node is present (so a pure analyser pipeline `testsrc → ebur128 → anullsink` parses, validates and runs without a muxer output), via the new `configHasFilterSink` helper. Roadmap §6.7 #36d ✅. Regression coverage: [pipeline/filter_sink_runtime_test.go](pipeline/filter_sink_runtime_test.go) — `TestFilterSinkRuntime_TestsrcNullsink` (`testsrc2 → nullsink` end-to-end with empty `outputs`), `TestFilterSinkRuntime_SineAnullsink` (audio-buffersrc path through `sine → anullsink`), `TestFilterSinkRuntime_AlongsideEncoder` (`testsrc2 → split → {nullsink, libx264 → mp4}` confirming filter_sink coexists with a real muxed output). **Pending:** `movie`/`amovie` second-asset support (#36e) and the cross-media-type filter contract (#37).
- **Wave 7 filtergraph completion #36c: `KindFilterSource` runtime handler.** Wires the av-layer source-only filter graph constructor from #36b through `pipeline/engine.go` + `pipeline/handlers.go` so a graph with zero `Inputs` and at least one `filter_source` node parses, validates, and runs end-to-end. New `graphRunner.createFilterSource` builds an `av.SourceFilterGraphConfig` from `node.Filter` + `node.Params` (one buffer sink per outbound edge, media type per edge `PortType`), wraps the spec via `buildSourceFilterSpec` to add `[out0][out1]…` pad labels, and stores the resulting `*av.FilterGraph` in the existing `r.filters` map. New `graphRunner.handleFilterSource` is the runtime worker — round-robin drains every buffer sink into the matching outbound channel until each reports EOF (bounded sources like `testsrc2=duration=N` / `color=d=N` / `sine=duration=N` terminate naturally; unbounded sources stop when the runtime cancels the context after the downstream encoder/sink finishes). `EAGAIN` from a source filter (which never legitimately occurs — source filters generate frames synchronously) is coerced to EOF as a defensive guard. `resolveEdgeStreamInfo` extended with a `KindFilterSource` arm that pulls the buffersink's actual width / height / pix_fmt / sample_rate / channels / sample_fmt / time_base / frame_rate so the downstream encoder can size its `AVCodecContext` correctly without an upstream `KindSource` to walk back to. `engine.go::stepForward(StateReady)` validation relaxed to accept zero `Inputs` when `configHasFilterSource(cfg)` returns true; the prior single combined error is split into "config has no outputs" and "config has no inputs or filter_source nodes" for actionable failure messages. Roadmap §6.7 #36c ✅. Regression coverage: [pipeline/filter_source_runtime_test.go](pipeline/filter_source_runtime_test.go) — `TestFilterSourceRuntime_Testsrc2` (testsrc2 → libx264 → mp4 end-to-end, asserts non-empty output), `TestFilterSourceRuntime_Color` (`color=c=red:s=320x240:r=24:d=0.5` → libx264 → mp4), `TestFilterSourceRuntime_SineAudio` (sine → aac → mp4, exercises the audio-edge path through createFilterSource → buffersink → encoder StreamInfo resolution). **Pending:** the runtime handler for `KindFilterSink` (#36d) and `movie`/`amovie` second-asset support (#36e). Until then, `filter_sink` nodes still surface "not yet implemented (Wave 7 #36d pending)" at runner-construction time.
- **Wave 7 filtergraph completion #36b: av-layer source-only / sink-only filter graph constructors.** Adds two new cgo entry points in [av/filter.go](av/filter.go): `NewSourceFilterGraph(SourceFilterGraphConfig)` builds a graph with zero buffer sources and N buffer sinks, fed by libavfilter source filters declared inside the spec (`color=...[out0]`, `testsrc2=...[out0]`, `sine=...[out0]`, `anullsrc=...[out0]`, `movie=...[out0]`); `NewSinkFilterGraph(SinkFilterGraphConfig)` builds a graph with N buffer sources and zero buffer sinks, terminating each input pad in a libavfilter sink filter (`[in0]nullsink`, `[in0]ametadata=...,anullsink`). Both pass `nil` for the empty side of `avfilter_graph_parse_ptr`'s `inputs`/`outputs` linked-list pair (mirrors fftools' `configure_filtergraph` for the source-only and sink-only branches). The returned `*FilterGraph` reuses the existing `PullFrameAt` / `PushFrameAt` / `FlushAt` surface — `NumInputs()` is zero on a source graph, `NumOutputs()` is zero on a sink graph, and the corresponding methods are bounds-checked. Honours the Wave 7 #38 `Threads int` knob via `graph->nb_threads`. Pure av-layer change with no runtime / pipeline / schema touch — the upcoming #36c (source-filter handler) and #36d (sink-filter handler) will wire these into `pipeline/handlers.go::createFilter` and the new `KindFilterSource` / `KindFilterSink` runtime workers. Roadmap §6.7 #36b ✅. Regression coverage: [av/filter_source_sink_test.go](av/filter_source_sink_test.go) — `TestNewSourceFilterGraph_VideoTestsrc` (drains a finite `testsrc2` to EOF, asserts 64×48 geometry on every emitted frame), `TestNewSourceFilterGraph_AudioSine` (drains a finite `sine` to EOF), `TestNewSourceFilterGraph_RejectsEmpty` (zero outputs / empty spec error paths), `TestNewSinkFilterGraph_VideoNullsink` (pumps frames from a tiny source graph through `nullsink` end-to-end including `FlushAt`), `TestNewSinkFilterGraph_RejectsEmpty` (zero inputs / empty spec), `TestNewSinkFilterGraph_RejectsBadFilterSpec` (`avfilter_graph_config` rejects a sink graph with a dangling open output pad).
- **Wave 7 filtergraph completion #36a: `KindFilterSource` / `KindFilterSink` enum + schema + validator (types only).** First slice of the source/sink filter node-kind work (the larger #36 has been split into 36a–e — see [docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md) §6.7 #36). Adds new `graph.NodeKind` values `KindFilterSource` (zero inbound edges, libavfilter source filters like `color`, `testsrc`, `sine`, `anullsrc`, `movie`) and `KindFilterSink` (zero outbound edges, libavfilter sink filters like `nullsink`, `anullsink`) to [graph/graph.go](graph/graph.go), with matching `parseNodeKind` / `String()` arms and `Build`-time edge-direction enforcement (an inbound edge into a `filter_source` or an outbound edge from a `filter_sink` is rejected up front). New `node.type` enum entries `filter_source` / `filter_sink` added to both `schema/v1.0.json` and `schema/v1.1.json`, mirrored in [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts). New curated allow-lists `pipeline.knownFilterSources` (color, testsrc, testsrc2, smptebars, smptehdbars, mandelbrot, life, yuvtestsrc, rgbtestsrc, sine, anullsrc, aevalsrc, movie, amovie) and `pipeline.knownFilterSinks` (nullsink, anullsink) in [pipeline/filter_availability.go](pipeline/filter_availability.go) reject unknown filter names at config-load time alongside Wave 7 #42's `validateFilterAvailability`. Top-level "must have at least one input" validator relaxed: a config with zero `Inputs` is now accepted iff it carries at least one `filter_source` graph node (so a pure `testsrc → encoder → file` job is legal). The runtime/av-layer/corpus paths for actually executing these node kinds (#36b av-layer constructors, #36c source-filter handler, #36d sink-filter handler, #36e `movie`/`amovie` second-asset support) land in follow-up commits — for now the dispatcher in [pipeline/handlers.go](pipeline/handlers.go)::`graphRunner.handle` returns an explicit `not yet implemented (Wave 7 #36b/c/d pending)` error, so jobs that include the new kinds parse and validate but fail loudly at runner-construction time rather than producing garbled output. Unblocks Wave 8 #44 (virtual-source palette typing). Roadmap §6.7 #36a ✅, §6.8 #44 cross-reference updated. Regression coverage: [graph/filter_source_sink_test.go](graph/filter_source_sink_test.go) (`TestParseNodeKindFilterSourceSink`, `TestBuildClassifiesFilterSourceAsSource`, `TestBuildClassifiesFilterSinkAsSink`, `TestBuildRejectsInboundEdgeIntoFilterSource`, `TestBuildRejectsOutboundEdgeFromFilterSink`) and [pipeline/filter_source_sink_test.go](pipeline/filter_source_sink_test.go) (allow-list accept + reject for both kinds).
- **Wave 7 filtergraph completion #41: audio channel manipulation fixtures.** Verifies that the typed-edges runtime already routes through libavfilter's audio channel filters end-to-end. Three new corpus jobs cover the most-used patterns: [testdata/examples/46_audio_pan.json](testdata/examples/46_audio_pan.json) (`pan=stereo|c0=0.5*c0+0.5*c1|c1=0.5*c0+0.5*c1` — symmetric downmix matrix), [testdata/examples/47_audio_channelmap.json](testdata/examples/47_audio_channelmap.json) (`channelmap=map=FR-FL|FL-FR:channel_layout=stereo` — L/R label swap), and [testdata/examples/48_audio_amix_weights.json](testdata/examples/48_audio_amix_weights.json) (`asplit=2 → amix=inputs=2:weights="0.7 0.3"` — split fan-out then weighted mix). All three transcode the BBB_10sec.mp4 corpus through the corresponding filter with `aac` audio + `copy` video and pass `TestExamplesRun`. Roadmap §6.7 #41 ✅, §2.3 audio-channel-manipulation row flipped from ⚠️ to ✅. **Out of scope:** `amerge` (libavfilter rejects two-stereo merge with the "Input channel layouts overlap" error — needs distinct upstream layouts which the corpus input doesn't provide), `channelsplit` → `join` (channelsplit emits N output pads but the typed-edges graph compiler binds every outbound edge to the `default` port, so two edges from `channelsplit` to `join` collide on pad 0). Both deferred until the multi-output pad routing surface lands (tracked under #36 source/sink filter node kinds). The GUI matrix view for these filters is a separate roadmap item (§3 #9 — Wave 8).
- **Wave 7 filtergraph completion #38: per-graph thread caps.** Adds typed `Config.FilterComplexThreads int` (pipeline-wide) and `NodeDef.Threads int` (per-filter override). Both are threaded into [av/filter.go](av/filter.go)::`NewVideoFilterGraph` / `NewAudioFilterGraph` / `NewComplexFilterGraph` via three new `*Config.Threads` fields; values > 0 are written to `AVFilterGraph.nb_threads` immediately after `avfilter_graph_alloc` (mirrors FFmpeg's `-filter_complex_threads` / per-filter `-filter_threads`). The Pipeline → graph-runtime hop in [pipeline/handlers.go](pipeline/handlers.go)::`configToGraphDef` evaluates the effective per-node cap (`NodeDef.Threads` wins over `Config.FilterComplexThreads`; 0 leaves libavfilter's default in place) and surfaces it as the `__filter_threads` Params sentinel — the existing `__`-prefix strip in `buildFilterSpec` keeps it out of the libavfilter args string. Filter-only: encoder/source/sink/processor nodes are not annotated. `compat/ffcli` parses `-filter_complex_threads N` (global int; rejects negative). Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (top-level `filter_complex_threads`; per-node `threads`); mirrored in [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts). Roadmap §6.7 #38 ✅, §2.3 `-filter_complex_threads` row flipped to ✅. Regression coverage: [pipeline/filter_threads_test.go](pipeline/filter_threads_test.go) (per-node override beats pipeline-wide; absent when neither set; encoder nodes not annotated) and [compat/ffcli/filter_threads_test.go](compat/ffcli/filter_threads_test.go) (round-trip + missing-arg + negative-value error paths).
- **Wave 7 filtergraph completion #42: `zscale` / `tonemap` filter availability probe.** Adds [pipeline/filter_availability.go](pipeline/filter_availability.go) which validates every `KindFilter` node at config-load time. Unknown filters are rejected with `"filter %q is not built into this libavfilter (no such filter)"`; filters listed in the curated `optionalFilterLibs` registry get an actionable rebuild hint instead (`zscale` → `--enable-libzimg`; `libplacebo` → `--enable-libplacebo`; `tonemap_opencl` → `--enable-opencl`; `tonemap_vaapi` → `--enable-vaapi`; `tonemap_videotoolbox` → `--enable-videotoolbox`; `subtitles` / `ass` → `--enable-libass`; `arnndn` → `--enable-librnnoise`; `sofalizer` → `--enable-libmysofa`; `libvmaf` → `--enable-libvmaf`; `frei0r` → `--enable-frei0r`; `ladspa` → `--enable-ladspa`; plus CUDA / VAAPI / Vulkan filter variants). The GUI palette (`/api/nodes` → `handleListNodes`) already lists only filters reported by `av.ListFilters()`, so unbuilt entries are absent from the drag-and-drop palette automatically — this change covers the JSON-edit / API path that bypasses the palette. Roadmap §6.7 #42 ✅, §2.3 `zscale + tonemap (HDR)` row flipped to ✅. Regression coverage: [pipeline/filter_availability_test.go](pipeline/filter_availability_test.go) (rejects unknown filter; emits `--enable-libzimg` hint when zscale is absent; allows known filters like `scale`). Property-test corpus updated to draw filter names from a known-built set instead of `^[a-z_]{2,10}$`. **Out of scope:** dynamic configure-flag detection at runtime (the registry is curated against FFmpeg 8.1 `libavfilter/Makefile` + `configure`); contributors should add a row when introducing a filter gated on a new optional dep.
- **Wave 7 filtergraph completion #43: `minterpolate` motion-estimation parameter surface.** Verifies that the AVOption miner shipped in Wave 4 #19 already exposes `minterpolate.mi_mode` / `mc_mode` / `me_mode` / `me` (and `vsbmc`) as typed `int` AVOptions carrying their named constants (`dup`/`blend`/`mci` for `mi_mode`; `obmc`/`aobmc` for `mc_mode`; `bidir`/`bilat` for `me_mode`; `esa`/`tss`/`tdls`/`ntss`/`fss`/`ds`/`hexbs`/`epzs`/`umh` for `me`) — so the GUI Inspector renders them as enum dropdowns rather than free-text. Locked in by [av/minterpolate_options_test.go](av/minterpolate_options_test.go). Frame-rate / time-base plumbing was already done in Wave 5 #1. Roadmap §6.7 #43 ✅, §2.3 `minterpolate` row flipped to ✅.
- **Wave 6 muxer/encoder fidelity #31: file attachments (`-attach`).** Closes the §2.5 attachments gap. New `pipeline.Attachment { Path string; Filename string; MimeType string }` exposed as `Output.Attachments []Attachment`. The runtime sink in [pipeline/handlers.go](pipeline/handlers.go) reads each `Path` from disk and calls a new av-layer helper `OutputFormatContext.AddAttachment(data []byte, filename, mimetype string) (int, error)` ([av/attachments.go](av/attachments.go)) before `WriteHeader`; the cgo helper `add_attachment` creates an `AVMEDIA_TYPE_ATTACHMENT` stream, copies the file payload into `codecpar->extradata` (with `AV_INPUT_BUFFER_PADDING_SIZE` zeroed tail), guesses `codec_id` via `av_guess_codec(oformat, NULL, filename, NULL, AVMEDIA_TYPE_ATTACHMENT)` (so `.ttf` → `AV_CODEC_ID_TTF`, `.otf` → `AV_CODEC_ID_OTF`, `.png` → `AV_CODEC_ID_PNG`, etc.), and stamps `filename` / `mimetype` AVDictionary entries on the stream — exactly the shape `fftools/ffmpeg_mux_init.c::of_add_attachments` produces. Validator ([pipeline/attachments.go](pipeline/attachments.go)) restricts containers to {matroska, mkv, webm} and requires a non-empty `Path`. `compat/ffcli` parses `-attach FILE` (latched onto the next output URL). Schema entries added to both `schema/v1.0.json` and `schema/v1.1.json` (new `$defs/attachment` with `additionalProperties:false` and `required:["path"]`; output-level `attachments` array); mirrored in [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts) (new `Attachment` interface). Regression coverage: [pipeline/attachments_test.go](pipeline/attachments_test.go) (valid + bad-container + path-required) and [compat/ffcli/attach_test.go](compat/ffcli/attach_test.go) (round-trip of two `-attach` flags + missing-arg error path). **Out of scope:** cover-art `AV_DISPOSITION_ATTACHED_PIC` for MP4/M4A (separate roadmap row — uses a video stream with a single keyframe rather than `AVMEDIA_TYPE_ATTACHMENT`).
- **Wave 6 muxer/encoder fidelity #35: Dolby Vision RPU passthrough.** Closes the §2.4 DV gap. New `pipeline.DoViMetadata { Profile uint8; Level uint8; RPUPresent *bool; ELPresent bool; BLPresent *bool; BLCompatibilityID uint8 }` exposed as `Output.HDR.DoVi`. The runtime sink in [pipeline/handlers.go](pipeline/handlers.go) calls a new av-layer helper `OutputFormatContext.SetStreamDoViConfig(idx, av.DoViConfig)` ([av/dovi.go](av/dovi.go)) between `AddStream` and `WriteHeader`; the cgo helper `attach_dovi` allocates an `AVDOVIDecoderConfigurationRecord` via `av_dovi_alloc` and attaches it to `codecpar->coded_side_data` under `AV_PKT_DATA_DOVI_CONF` — exactly the side-data shape FFmpeg copies through under `-c:v copy` for DV streams (libavformat/movenc.c::mov_write_dvcc_tag). Validator ([pipeline/color_hdr.go](pipeline/color_hdr.go)) restricts to profiles 4/5/7/8/9/10, level 0-13, BL compatibility ∈ {0,1,2,4}, codec ∈ {hevc, libx265, av1, libsvtav1, h264, libx264, copy}, container ∈ {mp4, mov, matroska, mkv}. `compat/ffcli` parses extension flags `-dovi_profile`, `-dovi_level`, `-dovi_bl_compatibility_id`, `-dovi_rpu_present`, `-dovi_el_present`, `-dovi_bl_present` (FFmpeg has no canonical CLI for stream-level DV conf records — these mirror the field names in `dovi_meta.h`). Schema entries added to both `schema/v1.0.json` and `schema/v1.1.json` (new `dovi` object on `hdr_metadata` with `additionalProperties:false` and `required: ["profile"]`); mirrored in [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts) (new `DoViMetadata` interface). Regression coverage: [pipeline/dovi_test.go](pipeline/dovi_test.go) (valid + bad profile/level/compat-id + unsupported codec/container) and round-trip in [compat/ffcli/color_hdr_test.go](compat/ffcli/color_hdr_test.go) (`TestParseDoViFlags`). **Out of scope:** per-frame RPU NAL injection (NAL type 62 SEI for HEVC, OBU type 6 for AV1) — only the stream-level configuration record is muxed; the RPU NAL units must already be present in the encoded bitstream (delivered via `-c:v copy` or by the encoder itself).
- **Wave 6 muxer/encoder fidelity #30: per-stream encoder option overrides.** Closes the §2.4 ABR-ladder gap. New `pipeline.EncoderOverride { Codec string; Options map[string]any }` plus a `StreamSpec.Encoder *EncoderOverride` field let one `Output` carry distinct codec / bitrate / preset / CRF per stream without authoring explicit encoder graph nodes. `expandImplicitEncoders` ([pipeline/handlers.go](pipeline/handlers.go)) now counts edges per (output, media-type) in declaration order — matching the muxer-add order `openSink` uses for `Output.Streams[]` resolution — and looks up the matching `Streams[i]` (where `Type` ∈ {`v`,`a`,`s`} and `Index` matches the running counter) before populating the synthetic encoder node. The override's `Codec` (when non-empty) replaces `out.Codec*`; `Options` is overlaid on top of `out.EncoderParams*` so a per-stream `-b:v:1 2.5M` wins over the output-level `-b:v 5M`. `compat/ffcli` parses `-<key>:<type>:<idx> VALUE` for the canonical encoder option key set (`b`, `minrate`/`maxrate`/`bufsize`, `crf`, `qp`, `qmin`/`qmax`/`qscale`, `preset`, `tune`, `profile`, `level`, `g`, `bf`, `refs`, `keyint_min`, `sc_threshold`, `x264-params`/`x264opts`/`x265-params`/`svtav1-params`, `aq-mode`, `threads`, `aspect`, `ar`, `ac`, `sample_fmt`) plus `-c:<type>:<idx> CODEC` for the per-stream codec selector — both land on `Output.Streams[].Encoder` via the existing `streamSpecFor(typ, idx)` helper, so `-metadata:s:v:1`/`-disposition:s:v:1` continue to accumulate onto the same `StreamSpec`. The recognised-key set is opt-in (a single map in [compat/ffcli/stream_spec.go](compat/ffcli/stream_spec.go)) so `-disposition:s:0` / `-metadata:s:v:0` keep flowing to their typed handlers. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (new `$defs/encoder_override` with `additionalProperties: false`; `stream_spec.encoder` ref); mirrored in [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts) (new `EncoderOverride` interface). Roadmap §6.6 #30 ✅, §2.4 row flipped from ⚠️ to ✅, capabilities.yaml row flipped from missing to covered. Regression coverage: [pipeline/per_stream_encoder_test.go](pipeline/per_stream_encoder_test.go) (`TestExpandImplicitEncodersPerStreamOverride` proves the second video edge gets `libx265 + b=2500k + crf=24` while the first inherits the output-level `libx264 + b=5M`; `TestExpandImplicitEncodersOverrideOptionsOnly` proves an empty-Codec override preserves the output-level codec) and [compat/ffcli/per_stream_encoder_test.go](compat/ffcli/per_stream_encoder_test.go) (`TestParsePerStreamEncoderFlag` 12 cases covering recognised-key matching + key-collision avoidance with `-disposition:s:0` / `-metadata:s:0` + bad index forms; `TestParseABRLadder` round-trips `-b:v:0 5M -crf:v:0 22 -preset:v:0 fast -b:v:1 2500k -crf:v:1 24 -c:v:1 libx265` end-to-end). Out of scope for this PR: stream-specifier broadcast forms (`-b:v 5M` without an index — already handled by the existing `videoEncOpts` flow at the output level), per-program / chapter / channel specifiers (`-b:p:0`, `-b:c:0` — deferred until a corpus job needs them), and validator coverage of override option-name typos (the av-layer rejects bad AVOptions at encoder-open with a clear error already).

- **Wave 6 muxer/encoder fidelity #33: per-output encoder timing / field order / interlaced encode.** Three new `Output` fields close the broadcast-grade encoder edge cases from §6.6 of [docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md). **`Output.EncoderTimeBase string`** mirrors FFmpeg per-stream `-enc_time_base` (`fftools/ffmpeg_mux_init.c` L1391-1417): accepts the sentinel strings `"demux"` (use the demuxer-side AVStream.time_base verbatim) and `"filter"` (use the upstream filtergraph's buffersink TB), or an explicit `"N/D"` rational (`"1/30000"` for NTSC drop-frame, `"1/25"` for PAL). **`Output.FieldOrder string`** ∈ {`""`, `"progressive"`, `"tt"`, `"bb"`, `"tb"`, `"bt"`} stamps `AVCodecContext.field_order` (libavcodec/defs.h::AVFieldOrder enum). **`Output.InterlacedEncode bool`** ORs `AV_CODEC_FLAG_INTERLACED_DCT | AV_CODEC_FLAG_INTERLACED_ME` (avcodec.h L310/L331) onto the encoder context — required for 1080i broadcast (XDCAM HD422, AVC-Intra, ProRes 422 HQ). New [pipeline/encoder_timing.go](pipeline/encoder_timing.go) hosts `parseEncoderTimeBase` (rejects bare integers / negative numerators / zero denominators) + `validateEncoderTiming` (rejects `EncoderTimeBase` on subtitle-only outputs / without an encoder; rejects unknown `FieldOrder` enum; rejects `FieldOrder`/`InterlacedEncode` without a video encoder; rejects the contradiction `InterlacedEncode=true` + `FieldOrder="progressive"`). Wired through `expandImplicitEncoders` ([pipeline/handlers.go](pipeline/handlers.go)) which propagates the three fields onto the synthetic encoder node as `__enc_time_base` / `__field_order` / `__interlaced` sentinels (only on video edges); `createEncoder` reads them back into `av.EncoderOptions{FieldOrder, InterlacedEncode, TimeBase}`. New `av.EncoderOptions.FieldOrder int` + `av.EncoderOptions.InterlacedEncode bool` are forwarded to the AVCodecContext in [av/encode.go](av/encode.go)::`OpenEncoder`. `compat/ffcli` parses `-enc_time_base SPEC`, `-field_order ORDER`, and decomposes `-flags +ildct+ilme` (the canonical FFmpeg way to enable interlaced encode) into `Output.InterlacedEncode = true` while still propagating the raw `-flags` value into the encoder AVOptions for completeness. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `encoder_time_base: string`, `field_order` enum, `interlaced_encode: boolean`); mirrored in [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts). Roadmap §6.6 #33 ✅, §2.4 matrix `-enc_time_base` and field-order rows flipped to ✅, capabilities.yaml `-enc_time_base` + `-field_order` flipped to covered. Regression coverage: [pipeline/encoder_timing_test.go](pipeline/encoder_timing_test.go) (`TestParseEncoderTimeBase` 9 cases including sentinels / rational / rejects bare int + zero den; `TestValidateEncoderTiming` 10 cases including subtitle-only rejection + interlaced+progressive contradiction; `TestFieldOrderEnumValue`) and [compat/ffcli/encoder_timing_test.go](compat/ffcli/encoder_timing_test.go) (`TestParseEncoderTiming` round-trips all three flags in one command line; `TestParseEncoderTimingErrors` covers missing-arg paths). Out of scope for this PR: the `"demux"`/`"filter"` sentinels are accepted at parse + validate time but the runtime currently lets the existing buffersink TB precedence handle the propagation (the explicit `N/D` form does land on `AVCodecContext.time_base` via `EncoderOptions.TimeBase`); per-stream-spec timing overrides (`-enc_time_base:v:1`) — deferred until #30 lands the StreamSpec.Encoder override shape.

- **Wave 6 muxer/encoder fidelity #34: `Input.SubtitleCharenc` (`-sub_charenc`).** Promotes FFmpeg's per-input `-sub_charenc CODE` to a typed schema field. Routed through new `av.OpenSubtitleDecoderWithOptions(input, idx, av.SubtitleDecoderOptions{Charenc})` which sets `AVCodecContext.sub_charenc` (via `av_strdup`) before `avcodec_open2` so libavcodec/decode.c L860's iconv routes incoming SRT/ASS/WebVTT bytes through `Charenc → UTF-8` before the text-subtitle decoder sees them. Mirrors the FFmpeg-side `FF_SUB_CHARENC_MODE_PRE_DECODER` branch in libavcodec/decode.c L2014-2023. Setting the field on a bitmap-subtitle stream (PGS, DVB, DVD, …) is rejected at decoder-open with a clear error referencing the codec_id — the av-layer probes `AVCodecDescriptor.props & AV_CODEC_PROP_TEXT_SUB` via the new `av.SubtitleStreamProps` / `av.IsTextSubtitleProps` / `av.IsBitmapSubtitleProps` / `av.SubtitleEncoderProps` helpers so the same predicate is reusable from any future codec-pair validator. Forced / hearing-impaired subtitle flags continue to ride on the per-stream `Disposition` field shipped in Wave 1 #3 (no schema change needed). `compat/ffcli` parses `-sub_charenc CODE` and latches it onto the next `-i` only — mirrors FFmpeg's `OPT_INPUT` semantics so `-sub_charenc WINDOWS-1251 -i ru.srt -i en.srt` applies CODE to `ru.srt` only. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (input-level `subtitle_charenc: string`); mirrored in `frontend/src/lib/jobTypes.ts`. Roadmap §6.6 #34 ✅, §2.6 row flipped to ✅, capabilities.yaml `-sub_charenc` flipped to covered. Regression coverage: [compat/ffcli/input_demuxer_flags_test.go](compat/ffcli/input_demuxer_flags_test.go) `TestParseSubCharenc` proves the per-input latching semantics (CODE applies to first `-i` only, second `-i` gets a fresh latch). Out of scope for this PR: codec-pair validation (`mov_text` ↔ bitmap subtitle pair) is best done at runtime once the input codec is known; the av-layer helpers (`SubtitleStreamProps` + `SubtitleEncoderProps`) are the building blocks but no caller drives them yet — deferred until a corpus job needs the early failure.

- **Wave 6 muxer/encoder fidelity #32: per-output `-vn` / `-an` / `-sn` / `-dn`.** Promotes FFmpeg's per-output disable flags from "implied by which graph edges connect" to four typed `Output` booleans: `DisableVideo`, `DisableAudio`, `DisableSubtitle`, `DisableData`. Mirrors `fftools/ffmpeg_opt.c` L1977/2078/2115/2187 — the `OPT_OUTPUT` half of the dual-purpose disable bools (the same flag with `OPT_INPUT` drops streams at the demuxer instead). Wired into [pipeline/handlers.go](pipeline/handlers.go)::`configToGraphDef`: edges feeding a sink whose `Output` has the corresponding flag set are skipped before `expandImplicitEncoders` runs, so no implicit encoder is synthesised for the disabled media type and the stream-copy path never registers a copy stream at the sink. Validator rejects an output with all four flags set (would yield a zero-stream muxer that `avformat_write_header` refuses). Lets users build "audio-only re-encode" outputs without rewiring graph edges, and gives the `compat/ffcli` importer a typed home for the legacy flags. `compat/ffcli` parses `-vn`/`-an`/`-sn`/`-dn` (latched onto the next output URL) and additionally clears the legacy `codecV`/`codecA`/`codecS = "none"` selection so existing call sites keep working. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `vn`/`an`/`sn`/`dn` booleans); mirrored in `frontend/src/lib/jobTypes.ts`. Regression coverage: [pipeline/muxer_options_test.go](pipeline/muxer_options_test.go) (`TestValidateDisableAllStreamsRejected` covers the all-four-set guard; `TestConfigToGraphDefDropsDisabledEdges` proves audio edges are filtered while video edges survive) and [compat/ffcli/ffcli_test.go](compat/ffcli/ffcli_test.go) (`TestParseDisableStreams` round-trips all four flags on the first output and verifies a second output gets a fresh latch).

- **Wave 6 muxer/encoder fidelity #29: per-output `muxdelay` / `muxpreload` / `avoid_negative_ts` + global `start_at_zero`.** Closes the timestamp-policy cluster started by `Config.CopyTS` in Wave 1 #2 (§6.6 of [docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Three new optional fields on `Output` and one on `Config`. **`Output.MuxDelay float64`** (seconds) caps how far the muxer is allowed to buffer ahead of the latest demux/decode timestamp before flushing — mirrors FFmpeg `-muxdelay` (per-output `OPT_FLOAT`; [`fftools/ffmpeg_mux_init.c` L3447](../ffmpeg/fftools/ffmpeg_mux_init.c) — written as `oc->max_delay = muxdelay * AV_TIME_BASE`). **`Output.MuxPreload float64`** (seconds) pre-rolls the initial demux/decode delay window — mirrors FFmpeg `-muxpreload` ([`fftools/ffmpeg_mux_init.c` L3444](../ffmpeg/fftools/ffmpeg_mux_init.c) — emitted into the muxer AVDict as `preload = muxpreload * AV_TIME_BASE`); the historic consumer is `libavformat/mpegenc.c`. **`Output.AvoidNegativeTS string`** ∈ {`""`, `auto`, `disabled`, `make_non_negative`, `make_zero`} controls libavformat's automatic timestamp-shift policy at the muxer boundary — mirrors `-avoid_negative_ts` (AVFormatContext AVOption, [`libavformat/options_table.h` L95-99](../ffmpeg/libavformat/options_table.h); enum values `AVFMT_AVOID_NEG_TS_*`); required for clean MP4/MOV writes when input PTS are negative (typical with `-ss` + `-copyts`). All three render into the AVDict that [pipeline/muxer_options.go](pipeline/muxer_options.go)::`buildMuxerOptions` hands to `avformat_write_header` — `MuxDelay`/`MuxPreload` are seconds-to-microsecond-converted to the `max_delay`/`preload` AVDict integer keys, `AvoidNegativeTS` passes through as the canonical enum string libavformat parses. **`Config.StartAtZero bool`** modulates `Config.CopyTS`: under `-copyts` the runtime normally suppresses the demuxer-side ts_offset shift that rebases the first input PTS to 0 (preserving wall-clock timestamps for broadcast / HLS use); `StartAtZero=true` re-enables that shift even under `CopyTS` so the first kept packet still anchors at PTS 0 while later packet timing is left untouched. Mirrors FFmpeg's global `-start_at_zero` flag (the `start_at_zero ? 0 : f->start_time_effective` branch at [`fftools/ffmpeg_demux.c` L486](../ffmpeg/fftools/ffmpeg_demux.c)). Wired into [pipeline/handlers.go](pipeline/handlers.go) by adjusting the `tsOffsetUS` gate from `!CopyTS` to `(!CopyTS || StartAtZero)`. Validation: `MuxDelay`/`MuxPreload >= 0`; `AvoidNegativeTS` rejected against the enum at validate time so typos surface at config-load rather than only when libavformat rejects the AVDict; `StartAtZero` requires `CopyTS` (otherwise it would silently no-op — bug magnet). `compat/ffcli` parses `-muxdelay SECONDS` / `-muxpreload SECONDS` / `-avoid_negative_ts MODE` (latched onto the next output) and `-start_at_zero` (global, latched onto the Config). Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `muxdelay` / `muxpreload` / `avoid_negative_ts` with the enum + non-negative numeric constraints; top-level `start_at_zero` boolean); mirrored in `frontend/src/lib/jobTypes.ts`. Regression coverage: [pipeline/muxer_options_test.go](pipeline/muxer_options_test.go) (`TestBuildMuxerOptionsTimestampPolicy` proves the seconds → microseconds conversion lands on the right AVDict keys; `TestValidateStartAtZeroRequiresCopyTS` and `TestValidateAvoidNegativeTSEnum` cover the new validators) and [compat/ffcli/ffcli_test.go](compat/ffcli/ffcli_test.go) (`TestParseTimestampPolicy` round-trips all four flags in one command line; `TestParseTimestampPolicyErrors` covers negative `muxdelay`/`muxpreload` + bogus `avoid_negative_ts`). Out of scope for this PR: the per-output `-output_ts_offset` AVOption (continues to work via `Options`), the negotiation between `-copyts` + `-start_at_zero` + per-input `-itsoffset` (already composes additively today via [pipeline/handlers.go](pipeline/handlers.go) — Wave 5 #28 covered `Input.ITSOffset`), and the deprecated `-vsync drop` alias for `avoid_negative_ts=disabled` (use the explicit field).

- **Wave 5 input fidelity (#23–#28): typed input demuxer fields, raw/concat input kinds, force-demuxer, accurate_seek/seek_timestamp, thread_queue_size/protocol_whitelist/pattern_type.** Six items from §6.5 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)) — every common input-side `AVDict` passthrough is now a typed schema field so the importer/exporter round-trip and the GUI both have a name for it. **#23 — typed input source parameters:** `Input.FrameRate float64` (replaces `-framerate`/`-r` on the input), `Input.PixelFormat` / `Input.VideoSize` (`-pix_fmt`/`-pixel_format`/`-s`/`-video_size`; `WxH` or libavutil named preset, validated by [pipeline/input_demuxer.go](pipeline/input_demuxer.go)::`validateVideoSize`), `Input.SampleRate` / `Input.Channels` / `Input.SampleFormat` (audio twins). All forwarded to the demuxer `AVDict` at `openSource` time in [pipeline/handlers.go](pipeline/handlers.go). **#24 — force-demuxer for arbitrary formats:** `Input.Format` is now first-class; any libavformat demuxer name (`mpegts`, `mxf`, `rawvideo`, `s16le`, …) is accepted and routed through `av.OpenInputWithFormat`. `compat/ffcli` auto-promotes `-f rawvideo`/`-f s16le` etc. to `Input.Kind = "raw"`, `-f lavfi` → `lavfi`, `-f concat` → `concat`. **#25 — first-class raw-stream input:** `Input.Kind = "raw"` is the documented composite shape and the validator requires `Format` plus the matching geometry/format fields (`PixelFormat`+`VideoSize` for video, `SampleRate`+`Channels`+`SampleFormat` for audio). End-to-end smoke in [testdata/community-scripts/27_raw_yuv.json](testdata/community-scripts/27_raw_yuv.json) (skipped when `testdata/sample.yuv` is absent; the harness prints the `ffmpeg` one-liner to generate it). **#26 — concat demuxer as input kind:** `Input.Kind = "concat"` + `Input.ConcatList []ConcatEntry` (`{file, duration?, inpoint?, outpoint?, metadata?}`); new [pipeline/concat_listfile.go](pipeline/concat_listfile.go)::`materialiseConcatList` writes an `ffconcat 1.0` listfile to a temp path before `openSource`, opens it with `format="concat"`, and registers a cleanup func on `sourceResources` so the temp file is removed at input close. Apostrophes / newlines in filenames are rejected up front. Distinct from the concat **filter** (already supported) because the demuxer preserves stream copy. **#27 — accurate_seek / noaccurate_seek / seek_timestamp:** `Input.AccurateSeek *bool` (FFmpeg's default of true is preserved by emitting `accurate_seek=0` to the AVDict only when the field is explicitly `false`) and `Input.SeekTimestamp bool`. **#28 — thread_queue_size / protocol_whitelist / image2 pattern_type:** `Input.ThreadQueueSize int` (validated `>= 0`), `Input.ProtocolWhitelist []string` (comma-joined into the demuxer AVDict at open time), `Input.PatternType ∈ {"", none, sequence, glob, glob_sequence}` (validated against the libavformat enum). `compat/ffcli` ([compat/ffcli/ffcli.go](compat/ffcli/ffcli.go) + new [compat/ffcli/input_demuxer.go](compat/ffcli/input_demuxer.go)) latches every new flag into `pendingFileOpts` with sentinel keys `__format`/`__r` for the ambiguous input/output meanings of `-f`/`-r`, and drains them onto the next `-i`'s typed Input fields via `drainTypedInputDemuxer` (input-side) or routes them to the encoder opts via `drainTypedOutputDemuxer` (output-side, when seen between `-i` and the output URL). New flag handlers: `-framerate`, `-video_size`/`-s`, `-pixel_format`, `-sample_fmt`, `-thread_queue_size`, `-protocol_whitelist`, `-pattern_type`, `-accurate_seek`, `-noaccurate_seek`, `-seek_timestamp`. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (`kind` enum extended to `["file","lavfi","raw","concat"]`; 13 new property entries under the input def; new `$defs/concat_entry` with `file`/`duration`/`inpoint`/`outpoint`/`metadata` and `additionalProperties: false`); mirrored in [frontend/src/lib/jobTypes.ts](frontend/src/lib/jobTypes.ts). Capability registry / roadmap §2.1 matrix bumped (8 cells flipped from ⚠️/❌ to ✅: `-framerate`/`-r`, `-pix_fmt`/`-video_size`/`-pixel_format`, `-f`, `-thread_queue_size`, `-accurate_seek`/`-noaccurate_seek`/`-seek_timestamp`, `-protocol_whitelist`, `image2` glob, concat demuxer); §2.7 raw-stream input flipped to ✅; §6.5 #23–#28 marked landed. Regression coverage: [pipeline/input_demuxer_test.go](pipeline/input_demuxer_test.go) (12 validator tests covering Kind enum, raw-requires-format-and-geometry, concat-requires-list, apostrophe/newline rejection, range checks, named-preset video sizes, malformed `WxH` like `1920x` or `x1080`; `TestMaterialiseConcatList_Roundtrip` writes + reads back the temp listfile and asserts file/duration/inpoint/outpoint lines), [compat/ffcli/input_demuxer_test.go](compat/ffcli/input_demuxer_test.go) (7 round-trip tests: raw video / raw audio / force-format mpegts / protocol_whitelist+thread_queue_size / accurate_seek+seek_timestamp / pattern_type / output-side encoder routing preservation — `TestParse_OutputFlagsStillRouted` explicitly proves the new latching doesn't break the legacy "flags after `-i` go to the encoder" behaviour). End-to-end smoke run: `27_raw_yuv.json` transcodes a 1 s 320×240 yuv420p raw stream to MP4 in ~10 ms once the fixture is generated. Out of scope for this PR: per-stream demuxer overrides (`-pix_fmt:v:1`), the `concat`-demuxer `safe=0`/`auto_convert` per-listfile knobs (continue to work via the `Options` AVDict bag), and the `image2` `start_number_range` numeric advisor (continues to work via `Options`).

- **Syntax-highlighted GUI expression input + AVOption flag mining** (`av.EncoderOption.Flags` + decoded `Is*Param` bits + curated `Expression`/`Variables` annotation; new `frontend/src/components/controls/ExpressionInput.tsx` with cookbook).** Wave 5 #19 + #20 of §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Two halves: (1) **flag mining** — [av/options.go](av/options.go)'s `optionToEncoderOption` now reads `AVOption.flags` and exposes both the raw `Flags uint32` bitmask and twelve decoded booleans (`IsEncodingParam` / `IsDecodingParam` / `IsAudioParam` / `IsVideoParam` / `IsSubtitleParam` / `IsExport` / `IsReadOnly` / `IsBSFParam` / `IsRuntimeParam` / `IsFilteringParam` / `IsDeprecated` / `IsChildConsts`) on every `EncoderOption` returned by `EncoderOptionsByName` and `FilterOptionsByName`. Frontend `EncoderOption` type in [frontend/src/lib/encoderSchema.ts](frontend/src/lib/encoderSchema.ts) mirrors the new fields one-for-one. FFmpeg has no `AV_OPT_FLAG_EXPRESSION` bit (verified against libavutil/opt.h in FFmpeg 8.1), so the "expression input" flag is implemented as a curated `(filter, option) → bool` registry in [internal/gui/filter_eval.go](internal/gui/filter_eval.go) (`filterExprOptions`), paired with the existing `filterExprVars` table the eval-expression endpoint already uses — single source of truth feeds both the GUI Inspector renderer and the variable-name validator. The `GET /api/filters/{name}/options` handler ([internal/gui/filters.go](internal/gui/filters.go)::`annotateExpressionOptions`) post-processes the av-layer response, stamping `Expression: true` + `Variables: [...]` on every option present in the registry. Ten filters registered today (drawtext: x/y/text_x/text_y/box_w/box_h/fontsize/alpha/enable; overlay: x/y/enable; crop: x/y/w/h/out_w/out_h/enable; scale: w/h/width/height; pad: w/h/x/y/enable; rotate: angle/a/out_w/ow/out_h/oh/enable; zoompan: zoom/z/x/y/d/fps/enable; setpts.expr; asetpts.expr; volume.volume/enable). (2) **GUI input** — new [frontend/src/components/controls/ExpressionInput.tsx](frontend/src/components/controls/ExpressionInput.tsx) renders a transparent `<textarea>` over a styled `<pre>` overlay (no Monaco / CodeMirror dependency added — the project already keeps a tight dep budget per the contributor guidelines) that syntax-colours functions vs. variables vs. numbers vs. operators by tokenising input against a static set of libavutil expression functions (`abs`, `between`, `if`, `mod`, `lt`, `gte`, `clip`, …) and the per-filter variable list shipped on the option schema. Unknown identifiers get a wavy red underline so the user gets immediate feedback before any round-trip. A 250 ms-debounced background `fetch` hits `GET /api/filters/{name}/eval-expression?expr=...` (the endpoint shipped in §5#7) under default-zero variable bindings; the response's `ok` / `value` / `error` is surfaced inline (green `= <value>` on parse-success, red message on libavutil rejection — `av_strerror`-quality). A cookbook `<select>` exposes the five canonical patterns the roadmap calls out (between / scroll / frame-stamp / fade-gate / conditional), inserted at the cursor position with proper backslash-escaped commas so they paste cleanly into a libavfilter args string. Wired into [frontend/src/components/controls/OptionControl.tsx](frontend/src/components/controls/OptionControl.tsx) on a per-`(filter, option)` basis: when the schema marks the option as `expression: true` and the form supplies the new `filter` prop (currently `FilterForm` does so; encoders don't currently expose expression-typed AVOptions), the `ExpressionInput` is rendered in place of the plain text input — every other AVOption rendering path (enums / bools / numerics / strings) is unchanged. Roadmap §6.5 #19 + #20 marked landed. Regression coverage: [internal/gui/expression_options_test.go](internal/gui/expression_options_test.go) (positive + negative + unknown-filter cases for `IsExpressionOption`; fallback variable-list for unknown filters; live HTTP round-trip against `GET /api/filters/overlay/options` confirming `overlay.x.expression == true` + `overlay.x.variables` includes `main_w` / `W` while `overlay.format.expression == false`); existing [internal/gui/filter_eval_test.go](internal/gui/filter_eval_test.go) coverage for the eval-expression endpoint is untouched. Frontend builds clean (`tsc -b --noEmit` + `vite build`); embedded GUI re-bundled via `make build-gui-static`. Bonus: fixed a pre-existing duplicated `package gui` header in [internal/gui/filter_eval_test.go](internal/gui/filter_eval_test.go) that was preventing the gui-package test suite from compiling at all. Out of scope for this PR: a Monaco-grade expression editor (current overlay handles the universal patterns without a 500 KB dependency hit), expression options on encoder AVOptions (no encoder we ship currently exposes one — the registry pattern composes cleanly when one shows up), and per-variable autocomplete (cookbook covers the top patterns; live identifier highlighting covers the long tail).
- **`setsar` / `setdar` shorthand on `Output` (`Output.SAR` + `Output.DAR` / FFmpeg `-aspect A:B` + `setsar=A:B` / `setdar=A:B`).** Wave 3 #15 of §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Two optional string fields land the universally-requested per-output sample / display aspect-ratio overrides that the legacy SD corpus depends on (DV-PAL 720×576 @ 4:3 → SAR 16:15; NTSC 720×480 @ 4:3 → SAR 8:9; HD square pixels 1920×1080 @ 16:9 → SAR 1:1) without forcing the user to insert a `setsar`/`setdar` filter node by hand. Both fields accept the canonical FFmpeg grammar (`A:B`, `A/B`, or decimal float, parsed by [pipeline/aspect.go](pipeline/aspect.go)::`parseAspectRatio` mirroring `av_parse_ratio`); `SAR` is written verbatim onto the encoder's `AVCodecContext.sample_aspect_ratio` (which `avcodec_parameters_from_context` then propagates to `AVStream.codecpar.sample_aspect_ratio`); `DAR` is resolved at encoder-open time against the encoder's just-decided width/height (`resolveSAR`: SAR_num/den = (DAR_num × H) / (DAR_den × W), reduced via Euclidean gcd) — so the same `dar: "4:3"` line yields the right SAR regardless of whether the upstream filter chain produced 720×576, 720×480, or 1920×1080 frames. `SAR` and `DAR` are mutually exclusive at validate time (rejected with a clear "sar and dar are mutually exclusive" error). New av-layer surface: `av.EncoderOptions.SampleAspectRatio [2]int` is forwarded to `AVCodecContext.sample_aspect_ratio` in [av/encode.go](av/encode.go)::`OpenEncoder` between the framerate / pix_fmt / GOP block and `avcodec_open2`, so the muxer sees the configured SAR before `WriteHeader`. Wired through `expandImplicitEncoders` ([pipeline/handlers.go](pipeline/handlers.go)) which propagates `Output.SAR` / `Output.DAR` onto the synthetic encoder node as `__sar` / `__dar` (only on video edges); `createEncoder` resolves the pair after `Width`/`Height` are decided so DAR can convert against the actual encoder dimensions. `compat/ffcli` parses `-aspect VALUE` (the legacy form, rewritten to `Output.DAR` per §6.8 of the roadmap), plus `-setsar` / `-setdar` as explicit aliases for the matching field. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `sar: string` + `dar: string`); mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped (`setsar / setdar`: partial → covered with schema pointer at `pipeline.Output.SAR / pipeline.Output.DAR`; `-aspect`: missing → covered at `pipeline.Output.DAR` with the importer-rewrites note). Roadmap §6.3 #15 marked landed. Regression coverage: [pipeline/aspect_test.go](pipeline/aspect_test.go) covers `parseAspectRatio` (6 valid forms — `A:B` / `A/B` / decimal / whitespace-tolerant), the 8 invalid-input cases (`""`, `"abc"`, `"16:"`, `":9"`, `"16:0"`, `"0:9"`, `"-1:1"`, `"16:9:1"`), the validator (SAR-only / DAR-only / mutually-exclusive / bad-SAR / bad-DAR paths), and the SAR resolver (canonical SAR passthrough plus DAR → SAR for DV-PAL 720×576 / NTSC 720×480 / HD 1920×1080 plus the empty-input no-op + zero-dimensions error). [pipeline/aspect_e2e_test.go](pipeline/aspect_e2e_test.go) ffprobe-asserts the muxed-in SAR matches 16:15 for DV-PAL DAR resolution (`TestApplyDARShorthand`) and 8:9 for explicit NTSC SAR (`TestApplySARShorthand`). [compat/ffcli/aspect_test.go](compat/ffcli/aspect_test.go) covers the `-aspect 16:9` → `Output.DAR` legacy rewrite, the `-setsar` / `-setdar` aliases, and the missing-arg error path. End-to-end smoke at [testdata/examples/45_setdar_shorthand.json](testdata/examples/45_setdar_shorthand.json) (transcodes BBB to 720×576 / DAR 4:3 → SAR 16:15, runs to completion via `TestExamplesRun/45_setdar_shorthand.json` in ~3.3 s, libx264 logs `using SAR=16/15`). Out of scope for this PR: `setsar`/`setdar` as filter nodes (use the existing filter graph node `{type:"filter", filter:"setsar", ...}` for inline SAR rewrites mid-graph), `-aspect <num>` decimal-with-no-separator (already accepted by `parseAspectRatio` via the float branch), and the `mod` keyword some scripts use to compute SAR from a DAR + raster mod — manual workaround is to compute and pass SAR directly.
- **Color metadata + HDR10 mastering display / CLL on output (`Output.Color *ColorMetadata` + `Output.HDR *HDRMetadata` / FFmpeg `-color_range`/`-color_primaries`/`-color_trc`/`-colorspace`/`-chroma_sample_location` + `-mastering_display_metadata` + `-content_light_level`).** Wave 3 #14 of §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). New `pipeline.ColorMetadata` carries the canonical libavutil `av_color_*_name` strings (range / primaries / transfer / space / chroma_location); empty fields are left unchanged on the output stream. New `pipeline.HDRMetadata` carries SMPTE ST 2086 mastering-display chromaticity coords (1/50000 units) + min/max luminance (1/10000 cd/m^2 units) and CTA-861.3 MaxCLL/MaxFALL (cd/m^2). New av-layer surface in [av/color_hdr.go](av/color_hdr.go): `OutputFormatContext.SetStreamColor(idx, ColorParams)` writes the color enum names onto the AVStream's codecpar via `av_opt_set` (one cgo helper per AVOption name); `SetStreamMasteringDisplay(idx, MasteringDisplay)` allocates an `AVMasteringDisplayMetadata` via `av_mastering_display_metadata_alloc_size`, fills the AVRational chromaticity / luminance fields, and attaches via `av_packet_side_data_add(&codecpar->coded_side_data, &codecpar->nb_coded_side_data, AV_PKT_DATA_MASTERING_DISPLAY_METADATA, …)`; `SetStreamContentLightLevel(idx, ContentLightLevel)` does the same for `AVContentLightMetadata` + `AV_PKT_DATA_CONTENT_LIGHT_LEVEL`. All three setters are called only on video edges, between `AddStream` and `WriteHeader`, so the muxer (mp4/mov: `mdcv`/`clli` boxes; matroska/webm: MasteringMetadata + MaxCLL/MaxFALL; mpegts: SEI passthrough) writes the corresponding container payload. Schema-time validation in [pipeline/color_hdr.go](pipeline/color_hdr.go) rejects HDR + audio-only outputs (`codec_video` unset), HDR + non-HDR-capable codecs (only `hevc`/`libx265`/`av1`/`libsvtav1`/`libaom-av1`/`vp9`/`libvpx-vp9` or `copy`), HDR + non-HDR-capable containers (only `mp4`/`mov`/`matroska`/`mkv`/`webm`/`mpegts` — AVI/FLV/WAV/MP3/MPEG-PS strip the side data), and `color.transfer ∉ {smpte2084, arib-std-b67}` when paired with HDR; also rejects partial mastering-display primaries (all six R/G/B coords + WP must be set together) and `min_luminance >= max_luminance` and `MaxFALL > MaxCLL`. Color enum values are checked against the closed sets that mirror libavutil/pixdesc.c so a typo never silently writes `AVCOL_*_UNSPECIFIED`. `compat/ffcli` parses `-color_range` / `-color_primaries` / `-color_trc` / `-colorspace` / `-chroma_sample_location` (each draining onto `Output.Color`), and `-mastering_display_metadata` / `-master_display` (canonical x265 `G(x,y)B(x,y)R(x,y)WP(x,y)L(max,min)` grammar; new `parseMasteringDisplay` in [compat/ffcli/color_hdr.go](compat/ffcli/color_hdr.go)) plus `-content_light_level` / `-max_cll` (`"MaxCLL,MaxFALL"`, also `|` and whitespace separators) draining onto `Output.HDR`. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (new `$defs/color_metadata` + `$defs/hdr_metadata` with `additionalProperties: false`; output-level `color` + `hdr` references); mirrored in `frontend/src/lib/jobTypes.ts` (new `ColorMetadata` / `HDRMetadata` / `MasteringDisplayMetadata` / `ContentLightLevelMetadata` interfaces). Capability registry bumped (`color metadata`: partial → covered with schema pointer at `pipeline.Output.Color`; `HDR10 mastering display + CLL metadata`: missing → covered at `pipeline.Output.HDR`). Roadmap §2.4 matrix flipped (2 cells to ✅), §6 Wave 3 #14 marked landed. Regression coverage: [pipeline/color_hdr_test.go](pipeline/color_hdr_test.go) (9 validator tests: valid HDR10 accepted; unknown color enum rejected; HDR + audio-only rejected; HDR + non-HDR codec rejected; HDR + non-HDR container rejected; HDR + non-PQ/HLG transfer rejected; bad luminance ordering rejected; MaxFALL>MaxCLL rejected; partial mastering primaries rejected), [compat/ffcli/color_hdr_test.go](compat/ffcli/color_hdr_test.go) (4 tests: round-trip of all five color flags; canonical Rec.2020 mastering display string parses to the right field values; mastering display parser rejects empty/partial/unknown-tag/bad-arity/non-int/duplicate inputs; content_light_level parser handles both separators and rejects malformed input; end-to-end `-color_trc smpte2084 -mastering_display_metadata … -content_light_level …` lands on `Output.Color` + `Output.HDR`). End-to-end smoke in [testdata/examples/44_hdr10.json](testdata/examples/44_hdr10.json) (transcodes `BBB_10sec.mp4` to HEVC MP4 with full Rec.2020 + PQ tagging plus the 1000-nit HDR10 mastering display + MaxCLL=1000/MaxFALL=400; runs to completion via `TestExamplesRun/44_hdr10.json` in ~7 s). Out of scope for this PR: Dolby Vision RPU passthrough (separate roadmap row), HDR10+ dynamic metadata (`AV_PKT_DATA_DYNAMIC_HDR10_PLUS`), per-frame HDR side data (the CLI flags are stream-level only), and ICC profile attachment.
- **BSF chains on output runtime (`Output.BSFVideo` / `BSFAudio` / new `BSFSubtitle` / FFmpeg `-bsf:v`/`-bsf:a`/`-bsf:s`).** Wave 3 #13 of §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). The three string fields previously parsed and round-tripped but were never consumed by the muxer; they now drive a real bitstream-filter chain on every emitted packet. New av-layer surface in [av/bitstream_chain.go](av/bitstream_chain.go): `OutputFormatContext.AttachStreamBSF(idx int, spec string) (*BitstreamFilter, error)` parses the FFmpeg chain spec `f1[=k=v[:k=v]][,f2]` via libavcodec's `av_bsf_list_parse_str`, then ports `fftools/ffmpeg_mux.c::bsf_init` exactly: `avcodec_parameters_copy(par_in ← stream.codecpar)` → `time_base_in = stream.time_base` → `av_bsf_init` → `avcodec_parameters_copy(stream.codecpar ← par_out)` → `stream.time_base = bsf.time_base_out`, so the muxer's `WriteHeader` sees the post-BSF codec configuration. The new `BitstreamFilter.OutputTimeBase()` accessor exposes `time_base_out` for callers that need the post-BSF timing. Pipeline runtime wiring lives in [pipeline/handlers.go](pipeline/handlers.go): `sinkResources` gains a `streamBSF []*av.BitstreamFilter` slice parallel to `streamRescale`; `openSink` selects the chain spec by edge type (`PortVideo` → `BSFVideo`, `PortAudio` → `BSFAudio`, `PortSubtitle` → `BSFSubtitle`) and calls `AttachStreamBSF` between `AddStream` and `WriteHeader`; the post-header `streamRescale[i].dstTB` refresh skips BSF-attached streams so packets reach the BSF in the same TB the chain was initialised against (the muxer's `av_interleaved_write_frame` rescales the BSF output to the post-header TB). `processOne` drives every packet through `BitstreamFilter.FilterPacket` (`av_bsf_send_packet` + drain `av_bsf_receive_packet`), calling `WritePacket` for each output packet under the same per-output mutex; on channel close, `flushBSF` sends a null packet to drain residuals before `WriteTrailer`. `graphRunner.close()` closes every BSF chain. New `Output.BSFSubtitle` field for parity with `-bsf:s`. `compat/ffcli` parses `-bsf:s SPEC` end-to-end alongside the existing `-bsf:v` / `-bsf:a` parsers and drains into `Output.BSFSubtitle`. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `bsf_subtitle: string`); mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped (`-bsf:v / -bsf:a / -bsf:s (single)`: covered → covered with `BSFSubtitle` added to schema pointer; `BSF chains`: partial → covered with note pointing at `av_bsf_list_parse_str` chain syntax `f1[=k=v[:k=v]][,f2]`). Roadmap §2.5 matrix row flipped to ✅, §6 Wave 3 #13 marked landed. Required for `h264_mp4toannexb,h264_redundant_pps` in any "convert MP4 to MPEG-TS" pipeline. Out of scope for this PR: per-stream BSF targeting beyond the three media-type buckets (`-bsf:v:1` for the second video stream specifically — would require extending the field shape to a list of `{specifier, chain}` pairs, deferred until a corpus job needs it).
- **Typed HLS / DASH / CMAF muxer fields (`Output.HLS *HLSOptions`, `Output.DASH *DASHOptions`).** Promotes the per-flag `Output.Options` AVDict bag into structured fields for the two segmenter muxers that drive every modern OTT delivery pipeline. `HLSOptions` mirrors the [`libavformat/hlsenc.c`](../ffmpeg/libavformat/hlsenc.c) AVOption table — `Time`, `InitTime`, `ListSize`, `StartNumber`, `PlaylistType` (`""` / `"event"` / `"vod"`), `SegmentType` (`""` / `"mpegts"` / `"fmp4"` — the latter is CMAF), `SegmentFilename`, `FMP4InitFilename`, `MasterPlName`, `VarStreamMap` (the ABR rendition mapping), and `Flags []string` (joined with `+` for `hls_flags`). `DASHOptions` mirrors [`libavformat/dashenc.c`](../ffmpeg/libavformat/dashenc.c) — `SegDuration`, `FragDuration`, `WindowSize`, `ExtraWindowSize`, `InitSegName`, `MediaSegName`, `AdaptationSets`, `SingleFile`, `Streaming`, `HLSPlaylist` (CMAF dual-pack: same fmp4 segments delivered via both an `.mpd` and a sidecar HLS `.m3u8`), `LDash` (low-latency DASH), `UseTemplate` / `UseTimeline` (tri-state `*bool` so the FFmpeg defaults remain visible), and `Flags []string` (joined with `+` for `dash_flags`). New [pipeline/muxer_options.go](pipeline/muxer_options.go) `buildMuxerOptions` emits these typed fields under their canonical FFmpeg AVOption names (`hls_time`, `hls_playlist_type`, `seg_duration`, `adaptation_sets`, …), merges the result with the legacy `Output.Options` bag (typed fields win on key collision so `Options` remains an escape hatch), and strips the input/output timing keys (`ss`, `t`, `to`) that `resolveOutputTiming` consumes but doesn't delete from the raw map. New `av.OutputFormatContext.WriteHeaderWithOptions(map[string]string) error` builds an `AVDictionary` via the existing `setDictFromMap` helper and forwards it to `avformat_write_header`, freeing the dict on both success and error paths. Validation (`Config.validate`): `HLS` requires `Format == "" || "hls"`, `DASH` requires `Format == "" || "dash"`; negative numeric values and unknown enum values are rejected up-front; `var_stream_map` requires `master_pl_name` (FFmpeg silently writes nothing without the master playlist name — we fail fast). `compat/ffcli` parses the full HLS flag family (`-hls_time`, `-hls_init_time`, `-hls_list_size`, `-hls_playlist_type`, `-hls_segment_type`, `-hls_segment_filename`, `-hls_fmp4_init_filename`, `-hls_flags`, `-master_pl_name`, `-var_stream_map`, `-start_number`) and the DASH flag family (`-seg_duration`, `-frag_duration`, `-window_size`, `-extra_window_size`, `-init_seg_name`, `-media_seg_name`, `-single_file`, `-use_template`, `-use_timeline`, `-streaming`, `-adaptation_sets`, `-hls_playlist`, `-ldash`, `-dash_flags`) end-to-end, accumulating onto draft `*HLSOptions` / `*DASHOptions` structs that are drained onto the next output alongside `force_key_frames`. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (new `$defs/hls_options` and `$defs/dash_options` with `additionalProperties: false`); mirrored in `frontend/src/lib/jobTypes.ts` (new `HLSOptions` / `DASHOptions` interfaces). Capability registry bumped (3 partial → covered: HLS muxer → `pipeline.Output.HLS`, DASH muxer → `pipeline.Output.DASH`, segment muxer / fragmented MP4 / CMAF → `pipeline.Output.HLS / pipeline.Output.DASH` with the `SegmentType=fmp4` and `DASH.HLSPlaylist=true` notes for CMAF). Roadmap §6.3 #12 marked landed. Wave 3 #12 from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Regression coverage: [pipeline/hls_dash_test.go](pipeline/hls_dash_test.go) (9 tests: `TestValidateHLS_RejectsWrongFormat`, `TestValidateHLS_RejectsBadEnums` 4 sub-cases for the `playlist_type` / `segment_type` enum + `var_stream_map`-without-`master_pl_name` validators, `TestValidateHLS_Accepts`, `TestValidateDASH_RejectsWrongFormat`, `TestValidateDASH_Accepts`, `TestBuildMuxerOptions_HLS`, `TestBuildMuxerOptions_DASH`, `TestBuildMuxerOptions_TypedFieldOverridesOptionsBag`, `TestBuildMuxerOptions_StripsTimingKeys`, `TestBuildMuxerOptions_NilReturnsNil`), [compat/ffcli/hls_dash_test.go](compat/ffcli/hls_dash_test.go) (`TestParseHLSFlags`, `TestParseDASHFlags`, `TestParseHLSDASHRejectInvalid` 4 sub-cases for the integer / float / enum / boolean parser error paths). End-to-end smokes: [testdata/examples/41_hls_vod.json](testdata/examples/41_hls_vod.json) (single-rendition fmp4/CMAF HLS VOD with `EXT-X-ENDLIST` on close, 1 s segments, `hls_flags=+independent_segments`, runs to completion via `TestExamplesRun/41_hls_vod.json` in ~4.4 s) and [testdata/examples/42_dash_basic.json](testdata/examples/42_dash_basic.json) (single-rendition DASH with explicit `adaptation_sets`, 2 s segments, CMAF dual-pack `hls_playlist=true` so the muxer also writes an HLS sidecar manifest, runs to completion via `TestExamplesRun/42_dash_basic.json` in ~4.4 s). Out of scope for this PR: per-variant subtitle group attachment (`SUBTITLES=` in the master playlist — requires variant-level `SUBTITLES` AVOption that hlsenc doesn't expose), `-hls_key_info_file` and the AES-128 / SAMPLE-AES encryption family (the `Options` bag still passes them through), and DRM (PlayReady / Widevine / FairPlay) signalling.

### Fixed
- **GUI progress bar no longer jumps to 100% while a slow video encoder is still running.** Previously every output packet — regardless of stream — bumped a single per-node monotonic-max `outputPTSNs` atomic in [pipeline/metrics.go](pipeline/metrics.go), so when a multi-stream sink combined a fast encoder (e.g. AAC at ~300 fps) with a slow one (e.g. libx265 `slow` / `crf=16` at ~3 fps), the audio stream's packets reached the muxer's end-of-file in seconds and pinned the metric at 100% even though video encoding was minutes from finishing — the GUI status line would read `media: 09:56 / 09:56 (100.0%) · 6.38× realtime · ETA 00:00` while libx265 was at packet 305 with most of the file ahead. New `NodeMetrics.AdvanceOutputPTSStream(streamIdx, d)` keeps a per-stream monotonic-max in `streamOutputPTS map[int]int64` (guarded by `streamOutputMu sync.RWMutex`); `NodeMetrics.Snapshot()` reports `OutputPTS` as the *minimum* across streams that have written ≥ 1 packet (the slowest stream is the one that determines when the run actually finishes), falling back to the legacy aggregate when no per-stream entry exists yet. The existing cross-sink min aggregation in `MetricsRegistry.Snapshot()` composes correctly on top: a multi-output graph reports min-of-min. [pipeline/handlers_sink.go](pipeline/handlers_sink.go)::`writeOne` now calls `AdvanceOutputPTSStream(i, ptsNs)` with the stream index already in scope. Regression coverage: [pipeline/metrics_test.go](pipeline/metrics_test.go) `TestNodeMetrics_OutputPTSPerStreamMin` (writes PTS 1 s on stream 0 and 10 min on stream 1, asserts Snapshot returns 1 s; advances video to 5 s, asserts 5 s; out-of-order rewind on a stream is ignored) and `TestNodeMetrics_OutputPTSLegacyFallback` (legacy `AdvanceOutputPTS` path still monotonic-max).
- **`AVFMT_NOFILE` muxers (`hls`, `dash`, `segment`, `tee`) no longer race the wrapper's atomic `.tmp → final` rename.** `av.OpenOutputWithFormat` previously stamped `tmpPath = path + ".tmp"` and `outPath = path` on every returned `OutputFormatContext`, so `Close()` always tried `os.Rename(path+".tmp", path)`. For file-based muxers that worked because we had `avio_open`'d the `.tmp` file ourselves; for `AVFMT_NOFILE` muxers (which manage their own files via `AVFormatContext.url`, and which — for hlsenc/dashenc — implement their *own* atomic `.tmp` rename internally controlled by their `temp_file` AVOption) it produced a guaranteed `rename …: no such file or directory` failure on close because the muxer had already moved its own `.tmp` to the final name. `OpenOutputWithFormat` now returns an `OutputFormatContext` with empty `tmpPath`/`outPath` for the `AVFMT_NOFILE` branch so `Close()` skips the wrapper rename entirely. Surfaced by the new `41_hls_vod.json` and `42_dash_basic.json` end-to-end smokes.
- **Positional FFmpeg-style filter args (`scale=320:240`) reach libavfilter intact.** `compat/ffcli/ffcli.go.parseFilterExpr` records each `:`-separated token without an embedded `=` as `_pos0`, `_pos1`, ... so the original order can be recovered, but `pipeline/engine.go.buildFilterSpec` previously emitted those keys verbatim, producing `scale=_pos0=320:_pos1=240` which `avfilter_graph_parse_ptr` rejected with `Could not set non-existent option '_pos0'`. The builder now partitions params into positional (`_posN`) and named, sorts positional by index, and emits them as bare in-order values before any named args. Surfaced by the `vf_scale_positional_x264_audio_copy` round-trip case.
- **libx264 (and any encoder) fed by a filter graph no longer blows up the container duration.** When the upstream filter graph's buffersink advertised a finer `time_base` than `1/framerate` (e.g. demuxer TB `1/12288` propagated through `scale`), the encoder was opened with `time_base = 1/framerate` only, so frame PTS produced in the buffersink's units were reinterpreted in the encoder's coarser units — a 24 fps clip ran out at ~512× the real duration (219 frames → ~4650 s instead of ~9.1 s). `av.EncoderOptions` gained a `TimeBase [2]int` field that, when set, overrides the framerate-derived default; `pipeline/handlers.go.createEncoder` now populates it from `fg.OutputTimeBase(0)` whenever the encoder's upstream is a `FilterGraph`. Surfaced by the `vf_scale_named_x264_no_audio` round-trip case.

### Added
- **Metadata-routing graph nodes (`metadata_reader` / `metadata_writer` + `metadata` edge type / FFmpeg `-map_metadata IDX` + `-map_chapters IDX`).** Third Wave 2 item (#11) of §6, completing the `KindMetadataReader` / `KindMetadataWriter` half of §5#5 deferred since Wave 1 #3. New `pipeline.NodeDef.Type` values `"metadata_reader"` and `"metadata_writer"` are connected by a new `EdgeDef.Type "metadata"` (also added to `graph.PortType` / `graph.NodeKind` as `PortMetadata` / `KindMetadataReader` / `KindMetadataWriter`) and route container metadata or chapters from any input into any output. Reader requires `params.source = <input id>`; writer requires `params.target = <output id>`; both accept `params.section` ∈ {`global` (default), `chapters`}. Pipeline runtime resolves the pair in `applyOutputMetadata` / `applyOutputChapters` ahead of the existing `Input.MapMetadata` / `Input.MapChapters` shorthand fallback (which still works for single-input jobs); `Output.Metadata` / `Output.Chapters` literals continue to win outright (mirrors `fftools/ffmpeg_mux_init.c::of_add_metadata`'s "explicit `-metadata` is applied last and wins" precedence). The `configToGraphDef` lowering skips metadata nodes/edges so the DAG compiler does not require media edges for them — they are runtime-only routing markers consulted from `r.cfg.Graph` directly. `compat/ffcli` parses `-map_metadata IDX` and `-map_chapters IDX` end-to-end (strict non-negative integer; `-1` and the per-section `IDX:g` / `IDX:s:N` / `IDX:c:N` / `IDX:p:N` selector grammar deferred until a corpus job needs them) and emits the `metadata_reader` + `metadata_writer` node pair connected by a metadata edge so multi-input jobs can route per-output independently. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (`$defs/node` enum extended with `metadata_reader` / `metadata_writer`; `$defs/edge` enum extended with `metadata`); mirrored in `frontend/src/lib/jobTypes.ts` (`StreamType` union extended; `NodeDef.type` comment updated). Capability registry bumped (2 missing → covered: `-map_metadata / -map_chapters` and "chapter writing" both pointing at the new node-pair schema). Roadmap §2.5 matrix flipped (2 cells to ✅), §6 Wave 2 #11 marked landed, §5#5 deferred half closed. Validation gates: reader requires `params.source` matching a declared input id; writer requires `params.target` matching a declared output id; `params.section` must be one of `global` / `chapters`. Regression coverage: [pipeline/metadata_route_test.go](pipeline/metadata_route_test.go) (`TestMetadataRouteGraphNodes` end-to-end remux that uses the node form to copy container metadata from `BBB_10sec.mp4` and ffprobe-asserts at least one source tag landed on the output; `TestMetadataRouteValidation` 5 cases for the validator: reader-missing-source, reader-unknown-source, reader-bad-section, writer-missing-target, writer-unknown-target), [compat/ffcli/map_metadata_test.go](compat/ffcli/map_metadata_test.go) (`TestParseMapMetadataChapters` proves a two-input job with `-map_metadata 1 -map_chapters 0` emits both reader/writer pairs with the right source/target/section bindings and exactly two `metadata`-typed edges; `TestParseMapMetadataErrors` 5 cases for negative-index, non-numeric, out-of-range, missing-arg, and chapters-out-of-range). End-to-end smoke in [testdata/examples/40_metadata_routing.json](testdata/examples/40_metadata_routing.json) (single-input variant of the canonical pattern; runs to completion via `TestExamplesRun/40_metadata_routing.json` in ~50 ms as a stream-copy). Out of scope for this PR: the per-section selector grammar (`-map_metadata 0:s:1` / `-map_metadata 0:c:0` for per-stream / per-chapter routing), `-map_metadata -1` (clear all metadata), and per-program metadata routing (`p:N`) — none appear in the §6 corpus.
- **Universal `-map` selector grammar (`StreamSelect.{All,Optional,Negate,Program}` / FFmpeg `-map [-]N[:p:M][:T[:I]][?]`).** First two items of Wave 2 from §6 of the parity plan (ninth + tenth overall) — the single largest unaddressed schema gap per [docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md) §2.2. `pipeline.StreamSelect` gains four new fields: `All bool` ("`-map 0:v`" — every stream of `Type`, no track index), `Optional bool` ("`-map 0:s?`" — silently skip when no input stream matches), `Negate bool` ("`-map -0:s`" — remove matching streams from the running selection), and `Program int` ("`-map 0:p:N[:type[:idx]]`" — restrict to streams that belong to a specific MPEG-TS program; matches `AVProgram.id`, **NOT** the array index, faithful to `cmdutils.c::check_stream_specifier`'s `p:N` semantics). Implementation is split between two new layers: `av.InputFormatContext.Programs() []ProgramInfo` ([av/demux.go](av/demux.go)) walks `AVFormatContext.programs` and surfaces each `AVProgram.id` + its `stream_index` array via the standard `(*[1<<20]*C.AVProgram)(unsafe.Pointer(...))` cgo slicing pattern; the runtime selector resolver lives in a new [pipeline/stream_selection.go](pipeline/stream_selection.go) `resolveStreamSelection(selectors, allStreams, programs) → []int` that walks selectors in declaration order — exactly the order `fftools/ffmpeg_opt.c::map_manual` produces — appending matches for non-negate selectors and removing matches for negate selectors, returning the final ordered set of stream indices to demux. Optional+missing produces a silent skip; non-optional+missing produces a hard error mentioning the failing `(type, track, program)` triple and the `optional=true` workaround (the previous silent-skip behaviour produced confusing downstream graph errors). `Negate && Optional` is rejected at validation time — mirrors FFmpeg's `-map -0:s?` parse error. `pipeline/handlers.go::handleSource` now drives decoder/sub-decoder opening from the resolved index list rather than the legacy "for each Streams entry, scan allStreams, fire on Track-th match, break" loop; the per-type `copyOnly[type]` gate that avoids opening decoders for stream-copy paths continues to work after the rewrite. `compat/ffcli` grew an entire `-map` parser (the flag was missing today): a new [compat/ffcli/map.go](compat/ffcli/map.go) `parseMapArg(arg) (parsedMap, error)` decomposes `[-]N[:p:M][:T[:I]][?]` end-to-end — strips the leading `-` for `Negate`, the trailing `?` for `Optional`, parses the input id, optionally consumes `p:M` for `Program`, then the `v|a|s|d` type letter, then the optional zero-based track index. Bare `0` (all streams of input 0) is rejected with a clear message pointing at the explicit `-map 0:v -map 0:a` form. Once all flags have been consumed, `applyMapSelectors` is called before `buildGraph` to suppress each input's implicit "best-of-each-type" defaults whenever any `-map` targets that input — exactly FFmpeg's behaviour. To preserve the existing round-trip corpus (where a video-only input is given default `[video:0, audio:0, subtitle:0]` selectors), the `compat/ffcli` `-i` parser now stamps `Optional: true` on the auto-added defaults so missing audio/subtitle tracks are silently skipped under the new strict resolver. JSON-authored configs continue to default `Optional: false` so explicit selectors still fail fast on missing tracks. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (`$defs/stream_select` gains `all`/`optional`/`negate`: boolean defaulting to `false` and `program`: integer ≥ 0 defaulting to `0`); mirrored in `frontend/src/lib/jobTypes.ts` (`StreamSelect` interface gains the four optional fields). Capability registry bumped (`-map 0:v:0 / -map 1:a:0`: partial → covered with schema pointer at `pipeline.Input.Streams[].{InputIndex,Type,Track}`; `-map -0:s / -map 0:s?`: missing → covered at `Streams[].{Negate,Optional}`; `-map p:N`: missing → covered at `Streams[].Program`). Roadmap §2.2 matrix flipped (4 cells: track-form, negate/optional, program selection, plus a new clarifying note that `m:KEY[:VALUE]` and `M:i:N` remain out of scope for negligible real-world usage). Roadmap §6 Wave 2 items #9 + #10 marked landed in a single combined entry (they share the same struct, the same parser file, and the same runtime selector resolver — splitting them across two commits would cost more than it documents). Regression coverage: [pipeline/stream_selection_test.go](pipeline/stream_selection_test.go) — `TestResolveStreamSelection_DefaultsToFirstTrack` (back-compat: today's `[video:0, audio:1]` resolves identically), `_AllSelectsEveryStreamOfType` (`-map 0:a` picks both audio streams), `_NegateRemoves` (`-map 0:v -map 0:s -map -0:s:0` keeps video + second subtitle only), `_OptionalSilencesMissing` (subtitle selector against a video-only input is silently skipped), `_MissingRequiredErrors` (same selector without `optional` produces the expected error message mentioning `subtitle`), `_ProgramFilters` (4-stream input partitioned into 2 programs, `Program: 200` selects only program 200's streams), `_TrackWithinProgram` (program-relative track counting matches FFmpeg), `TestStreamSelectValidation_NegateWithOptionalRejected` and `_BadType` (config validator). `compat/ffcli` coverage in [compat/ffcli/map_test.go](compat/ffcli/map_test.go) — `TestParseMapArg` 7 cases (`0:v` all-video, `0:a:1` track-form, `0:s?` optional, `-0:s` negate, `0:p:101:v` program+type, `1:p:202:a:0` program+type+idx, `0:d` data type), `TestParseMapArg_Errors` 8 cases (empty, `-0:s?` mutual exclusion, bare `0`, missing program id, zero program id, program-only without stream-type, invalid stream type, negative stream index), `TestApplyMapSelectors_ReplacesDefaults` (defaults are stripped when any `-map` targets the input), `_Noop` (defaults preserved when no `-map` is present), `_OutOfRangeInput` (validator catches `-map 5:v` against a single-input job). End-to-end smoke in [testdata/examples/39_optional_subtitle.json](testdata/examples/39_optional_subtitle.json) (the canonical "include subtitle if present" pattern: `Streams[2] = {Type: "subtitle", All: true, Optional: true}` against a video-only input runs to completion without per-job branching via `TestExamplesRun/39_optional_subtitle.json` in ~4.5 s). Out of scope for this PR: the `m:KEY[:VALUE]` metadata-based stream filter (negligible real-world usage in the §6 corpus), the `M:i:N` id-based stream specifier, and the per-output `-map`-routing semantics (today's mediamolder model attaches selectors to inputs and lets the graph wire stream→output; FFmpeg attaches `-map` to outputs — the on-the-wire result is identical for the §6 corpus, but the JSON shapes differ). Wave 2 #11 (`KindMetadataReader` / `KindMetadataWriter` graph nodes) lands as a separate entry.
- **Forced keyframes (`Output.ForceKeyFrames` / FFmpeg `-force_key_frames SPEC`).** New optional string field on `Output` lands the canonical `-force_key_frames "expr:gte(t,n_forced*2)"` GOP-control idiom that every HLS / DASH segmenter recipe documents and that, missing, silently produces broken playlists (segment boundaries that don't fall on IDR frames). Three FFmpeg-faithful grammars accepted by `pipeline/force_key_frames.go::parseForceKeyFrames` (validated at config-load so a malformed spec is rejected up-front, never at first frame): `expr:EXPR` (libavutil expression evaluated per video frame; vars `n` / `n_forced` / `prev_forced_n` / `prev_forced_t` / `t` mirror [ffmpeg.h:557-561](../ffmpeg/fftools/ffmpeg.h)), `source` (copy keyframes from input — fires when the upstream decoded frame's `pict_type` is I), or comma-separated float-second time list (`3.0,7.5,10.25`; sorted ascending; HH:MM:SS form deferred). Per-encoder runtime state lives in `forceKeyFramesMatcher`, built once in `pipeline/handlers.go::handleEncoder` from the encoder's actual time-base so `t = pts * num / den` matches the encoder's view of time; the expression is compiled once via the new `av.ParseExpression` wrapper around `av_expr_parse` so the per-frame hot loop only does an `av_expr_eval` (cgo cost: ~50ns/frame). The matcher is consulted in `sendOne` exactly once per frame in PTS order — including each duplicated emission from the CFR fps_mode forward-gap fill, mirroring FFmpeg's per-frame `forced_kf_apply` invocation in [`fftools/ffmpeg_enc.c`](../ffmpeg/fftools/ffmpeg_enc.c) line 738. On a match the matcher stamps `frame.pict_type = AV_PICTURE_TYPE_I` via the new `av.Frame.SetPictType` setter (libavcodec honours that as an IDR request regardless of the encoder's GOP cadence — faithful port of `forced_kf_apply` lines 738-776). Counters (`n` / `n_forced` / `prev_forced_n` / `prev_forced_t`) advance on every call so the expression sees the post-rewrite PTS stream the encoder actually receives. New av-layer surface: [`av/frame.go`](av/frame.go) gains `Frame.PictType()` + `Frame.SetPictType(int)` accessors and the `PictureTypeNone` / `I` / `P` / `B` / `S` / `SI` / `SP` / `BI` constants (0..7) mirroring the `AVPictureType` enum; [`av/expr.go`](av/expr.go) gains `ParsedExpression` (`ParseExpression(expr, names) → *ParsedExpression`, `Eval([]float64) → float64`, `Close()`) wrapping `av_expr_parse` + `av_expr_eval` + `av_expr_free` for the repeated-evaluation case the per-frame matcher needs (the existing `EvalExpression` one-shot helper used by the GUI's filter validator stays untouched). Wired through `expandImplicitEncoders` ([pipeline/handlers.go](pipeline/handlers.go)) which propagates `Output.ForceKeyFrames` onto the synthetic encoder node as `__force_key_frames` (only on video edges; audio/subtitle encoders see no marker and skip the matcher entirely). `compat/ffcli` parses `-force_key_frames SPEC` end-to-end and latches the value onto the next output. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `force_key_frames: string`); mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped (`-force_key_frames`: missing → covered with schema pointer at `pipeline.Output.ForceKeyFrames`); roadmap §2.4 row flipped to ✅ and §6 Wave 1 #8 marked landed. Eighth (and final) Wave 1 item from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Regression coverage: [pipeline/force_key_frames_test.go](pipeline/force_key_frames_test.go) (`TestParseForceKeyFrames_Empty` / `_TimeListSorted` / `_TimeListRejectsBadInputs` (4 cases: empty entry, non-numeric, negative, mixed) / `_ExprValid` / `_ExprRejectsEmpty` / `_ExprRejectsUnknownVar` (parse-time validation against the fixed var list) / `_Source`; matcher tests `TestForceKeyFramesMatcher_TimeList` (millisecond-precision firing at exactly t=1.0 and t=2.0 with no spurious fires before/between/after) / `_Expr_GTE` (canonical `expr:gte(t,n_forced*2)` walked across 60 frames at 100 ms steps; asserts forces at exactly t=0.0, 2.0, 4.0, 6.0) / `_Source` (P / I / B inputs; only I forces) / `_NilSafe`; validator tests `TestValidateForceKeyFrames_RejectsBadSpec` and `_AcceptsValid`), [compat/ffcli/force_key_frames_test.go](compat/ffcli/force_key_frames_test.go) (`TestParseForceKeyFramesExpr` / `_Source` / `_TimeList` / `_RequiresArg` covering all three grammars + missing-arg), and [testdata/examples/38_force_key_frames.json](testdata/examples/38_force_key_frames.json) (end-to-end smoke: stream-encodes a 10 s clip with `force_key_frames: "expr:gte(t,n_forced*2)"`, runs to completion via `TestExamplesRun/38_force_key_frames.json` in ~4.4 s). Out of scope for this PR: the HH:MM:SS time-form `av_parse_time` accepts (deferred until a corpus job needs it), `chapters[+offset]` (requires chapter-table access from the muxer side), and the deprecated `source_no_drop` libavformat alias.
- **Two-pass EBU R128 `loudnorm` shuttle (`Output.LoudnormPass` + `Output.LoudnormStatsFile`).** New optional `loudnorm_pass` (sequential `0` / `1` / `2` — not a bit-field, since libavfilter exposes no AV_CODEC_FLAG-equivalent for filter passes) and `loudnorm_statsfile` (per-loudnorm-node JSON file prefix) fields on `Output` land the canonical "decoupled measurement → linear-scale apply" pattern that every documented two-pass loudnorm recipe wires by hand via `print_format=json` + stderr-scraping. Implementation lives in a new [pipeline/loudnorm.go](pipeline/loudnorm.go) `applyLoudnormShuttle` step that walks `def.Nodes` for every `filter == "loudnorm"` node and threads the shuttle state on. Pass 1 (analysis): the runtime sets `print_format=json` and `stats_file=<prefix>-<idx>.json` directly on the node so [`libavfilter/af_loudnorm.c::uninit`](../ffmpeg/libavfilter/af_loudnorm.c) (lines 830-935) writes the EBU R128 measurements (input_i / input_tp / input_lra / input_thresh / target_offset) to the JSON file via `avpriv_fopen_utf8` — exactly the same code path FFmpeg's `print_format=json:stats_file=…` invocation uses, so the shuttle is filesystem-clean and never depends on log-callback capture. Pass 2 (apply): `pipeline/handlers.go.createFilter` resolves the `__loudnorm_pass=2` marker, reads + parses the JSON with the new `loudnormStatsJSON` struct (every value is a `"%.2f"` decimal string in the source, so we use `strconv.ParseFloat` rather than letting `encoding/json` coerce numerics), and merges `measured_I` / `measured_TP` / `measured_LRA` / `measured_thresh` / `offset` (note: JSON `target_offset` → AVOption `offset`) into a clone of the node's params before instantiating the libavfilter graph. `pipeline/engine.go.buildFilterSpec` now strips any `__`-prefixed reserved key defensively so the runtime markers never leak into the libavfilter parser. The job is run twice by the caller against the same `loudnorm_statsfile` prefix — same caller-orchestration contract as #6's video two-pass; the engine honours the grammar, the caller drives the loop. Multiple loudnorm filter nodes in a single graph (e.g. one per output in an ABR ladder where each track gets its own normalization) get unique stats files via the per-run loudnorm-node ordinal; empty prefix defaults to `mm-loudnorm`. Validation rejects `loudnorm_pass < 0`, `loudnorm_pass > 2`, `loudnorm_statsfile` set without a non-zero `loudnorm_pass`, and conflicting non-zero `loudnorm_pass` values across outputs in the same run (a single job invocation maps to one shuttle pass — mirrors the hand-rolled FFmpeg recipe). Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `loudnorm_pass: 0..2` integer + `loudnorm_statsfile: string`); mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped (`two-pass loudnorm shuttle`: missing → covered with schema pointer at `pipeline.Output.LoudnormPass / pipeline.Output.LoudnormStatsFile`); roadmap §3.1 matrix flipped to ✅, §2.4 row flipped to ✅, and §6 Wave 1 #7 marked landed. Seventh Wave 1 item from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Regression coverage: [pipeline/loudnorm_test.go](pipeline/loudnorm_test.go) (`TestValidateLoudnormPassRange` 5 cases for the 0/1/2 boundary; `TestValidateLoudnormStatsRequiresPass`; `TestValidateLoudnormConflictingPasses` for cross-output validation; `TestApplyLoudnormShuttlePass1Injects` for the print_format/stats_file injection; `TestApplyLoudnormShuttleDefaultPrefix` for sequential per-node ordinal naming and the `mm-loudnorm` default; `TestApplyLoudnormShuttleNoOpWhenZero` for the off path; `TestLoadLoudnormMeasurements` for the JSON parser hitting all five measured_* mappings with the `"%.2f"` string layout the source actually emits; `TestLoadLoudnormMeasurementsErrors` for missing-file / malformed-JSON / non-numeric paths; `TestBuildFilterSpecStripsReservedKeys` to pin the `__`-prefix scrubbing) and [testdata/examples/37_two_pass_loudnorm.json](testdata/examples/37_two_pass_loudnorm.json) (end-to-end pass-1 example: aac-encoded mp4 output writing `mm-loudnorm-0.json` to `tmpDir`, runs to completion via `TestExamplesRun/37_two_pass_loudnorm.json` in ~0.8 s). **Caveat (caller orchestration):** as in FFmpeg itself, two-pass loudnorm is a *grammar* the engine honours, not an orchestration loop — the caller is responsible for running the same job twice (`loudnorm_pass: 1` then `loudnorm_pass: 2`) against the same `loudnorm_statsfile` prefix, and for keeping the loudnorm node's `I` / `TP` / `LRA` parameters identical between passes (as FFmpeg requires for the linear-scaling math to match). Out of scope for this PR: automatic pass-1→pass-2 orchestration (deferred — same scaffold could land for both #6 and #7 as a separate "shuttle runner" wrapper); per-loudnorm-node `loudnorm_pass` overrides for graphs that want to mix analysis + apply nodes in one run (no real-world recipe needs this — every documented two-pass loudnorm flow is "one pass per ffmpeg invocation").
- **Two-pass video encoding (`Output.Pass` + `Output.PassLogFile` / FFmpeg `-pass 1/2 -passlogfile`).** New optional `pass` (bit-field: `1` = analysis pass / `AV_CODEC_FLAG_PASS1`, `2` = final pass / `AV_CODEC_FLAG_PASS2`, `3` = both bits) and `passlogfile` (statistics-file prefix) fields on `Output` land the canonical "VBV-controlled bitrate-target encode for ABR mezzanine / Blu-ray / broadcast" pattern. The runtime branches on the encoder name in `pipeline/handlers.go::createEncoder`, faithfully porting the three-way switch in `fftools/ffmpeg_mux_init.c::do_pass` (FFmpeg 8.0): libx264 / libvvenc set the `stats` AVOption and let the codec read/write the file itself; libx265 sets `x265-stats` (libx265 owns its own stats grammar); every other generic codec (mpeg2video, mpeg4, libxvid, …) uses `AVCodecContext.stats_in` (pass 2 — `os.ReadFile`d into `av.EncoderOptions.StatsIn` then `av_malloc`'d into a C buffer the encoder owns and frees on close, matching the `av_freep(&enc->stats_in)` in `fftools/ffmpeg_enc.c:79`) and `stats_out` (pass 1 — appended to a Go-owned `*os.File` after each `enc.ReceivePacket` succeeds, mirroring the per-packet `fprintf(ost->logfile, "%s", enc->stats_out)` in `fftools/ffmpeg_enc.c:670`). Final logfile name is rendered as `<prefix>-<idx>.log` where `<idx>` is the per-run video-encoder ordinal assigned by a deterministic walk of `def.Nodes` at the end of `expandImplicitEncoders` — exactly the `<prefix>-<ost_idx>.log` shape FFmpeg uses, so multiple two-pass video outputs in one job get unique stats files. Empty prefix defaults to `ffmpeg2pass`. Pass-1 file handles are tracked on a new `graphRunner.passLogFiles map[string]*os.File` and closed in `graphRunner.close()`. New av-layer surface: [`av/encode.go`](av/encode.go) gains `EncoderOptions.Pass` and `EncoderOptions.StatsIn`, plus `EncoderContext.StatsOut()` which reads `AVCodecContext.stats_out` via `C.GoString`. A small C helper `set_stats_in` does the `av_malloc`+`memcpy`+`av_freep`-old dance so the buffer satisfies libavcodec's ownership contract. Validation rejects `pass < 0`, `pass > 3`, and `passlogfile` set without a non-zero `pass`. `compat/ffcli` parses `-pass N` (strict `1|2|3`; rejects `0`/`-1`/`4`/non-numeric) and `-passlogfile P` end-to-end. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `pass: 0..3` integer + `passlogfile: string`); mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped (`-pass 1/2 -passlogfile (two-pass video)`: missing → covered with schema pointer at `pipeline.Output.Pass / pipeline.Output.PassLogFile`); roadmap §2.4 matrix flipped to ✅ and §6 Wave 1 #6 marked landed. Sixth Wave 1 item from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). **Caveat (caller orchestration):** as in FFmpeg itself, two-pass mode is a *grammar* the engine honours, not an orchestration loop — the caller is responsible for running the same job twice (`pass: 1` then `pass: 2`) against the same `passlogfile` prefix. Out of scope for this PR: automatic pass-1→pass-2 orchestration (deferred — same scaffold will land for #7's two-pass `loudnorm` shuttle), and the obscure `-passlogfile` HH:MM:SS formatting some legacy scripts use as a sentinel (n/a — `passlogfile` is just a filesystem prefix here).
- **Tee muxer fan-out (`Output.Kind = "tee"` + `Output.Targets []TeeTarget` / FFmpeg `-f tee "[opts]url1|[opts]url2"`).** Encode once, mux to N container slaves in a single process — the canonical "ABR delivery" / "MP4 + HLS + DASH at the same time" / "RTMP egress + local archive" pattern. Routes the encoded packet stream through libavformat's built-in `tee` muxer ([`libavformat/tee.c`](../ffmpeg/libavformat/tee.c)) so neither the filter graph nor the encoder runs more than once per stream. Each `TeeTarget` carries a required `URL` plus the four typed slave-AVOption fields documented in `tee_options[]` — `Format` (`f`, the slave muxer name), `Select` (a stream specifier filter applied per-slave), `BSFs` (a comma-separated bitstream-filter chain, e.g. `h264_mp4toannexb` for the HLS leg), `OnFail` (`abort` | `ignore`, default `abort`), `UseFifo` (wrap the slave in libavformat's `fifo` muxer for non-blocking writes), and `FifoOptions` (the inner fifo's option string) — plus a free-form `Options` map for any obscure tee-slave knob the typed fields don't promote. New `pipeline.buildTeeSlavesURL` renders the `[k=v:k=v]url|[k=v]url` slave-list grammar deterministically (typed fields first in canonical order, then `Options` alphabetised) with `:`/`]`/`|`/`\` correctly backslash-escaped per `av_get_token`. New `av.OpenTeeOutput` calls `avformat_alloc_output_context2(&ctx, nil, "tee", slavesURL)` and skips the `.tmp`-suffix-plus-atomic-rename dance the file path uses (tee is `AVFMT_NOFILE` — slaves manage their own files). Wiring lives in `pipeline/handlers.go::openSink`: a new `switch out.Kind` selects between the existing `OpenOutputWithFormat` path (`""` / `"file"`) and the new `OpenTeeOutput` path (`"tee"`); everything downstream — `AddStream`/`AddStreamFromInput`, codec_tag, per-stream metadata + disposition (Wave 1 #3), container metadata + chapters, `WriteHeader`, post-header `time_base` refresh — flows through unchanged. `compat/ffcli` parses `-f tee "[f=mp4]a.mp4|[f=hls:hls_time=4]b.m3u8"` end-to-end into the typed structure (new `compat/ffcli/tee.go::parseTeeSlaves` honours libavformat's `\X` and `'…'` escape grammar; promoted fields land in their typed slot, unknown keys spill into `Options`). Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `kind` enum + `targets` array, new `$defs/tee_target`); mirrored in `frontend/src/lib/jobTypes.ts` (new `TeeTarget` interface + `Output.kind`/`targets`). Capability registry bumped (`tee muxer`: missing → covered with schema pointer at `pipeline.Output.Kind/Targets`); roadmap §2.1 matrix flipped to ✅ and §6 Wave 1 #5 marked landed. Fifth (and final field-promotion) Wave 1 item from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Regression coverage: [pipeline/tee_test.go](pipeline/tee_test.go) (8 cases for `buildTeeSlavesURL` covering deterministic ordering, escaping of `:`/`]`/`|`/`\`, alphabetised free-form options, and missing-URL / empty-targets validation; 6 cases for `Config.validate` covering kind=tee-requires-targets, target-missing-url, invalid-onfail, kind=file-rejects-targets, invalid-kind, and the happy path), [pipeline/tee_e2e_test.go](pipeline/tee_e2e_test.go) (`TestTeeMuxer_FanOutToMP4AndMKV` stream-copies a 10 s clip through `kind=tee` to MP4 + Matroska slaves and ffprobe-asserts both files at ~10 s), [compat/ffcli/tee_test.go](compat/ffcli/tee_test.go) (`TestParseTeeSlaves` 5 cases for the slave-list parser, `TestParseFTeePromotesOutput` for end-to-end `-f tee` promotion, `TestParseTeeSlaveErrors` 4 cases for the malformed-input paths). **Caveat (FFmpeg parity):** libavformat's tee muxer clones the parent context's metadata onto every slave (`av_dict_copy(&avf2->metadata, avf->metadata, 0)` in `tee.c`) and offers no AVOption for per-slave metadata or disposition — so combining tee with the Wave 1 #3 per-stream metadata/disposition feature applies the same metadata to every slave. Per-slave overrides would require patching libavformat upstream and are out of scope.
- **Per-input demuxer pacing, looping, and timestamp offset (`Input.StreamLoop` / `Input.ITSOffset` / `Input.ReadRate` / FFmpeg `-stream_loop` + `-itsoffset` + `-re`/`-readrate`).** Three demuxer-side typed fields land the most-requested per-input controls. `Input.StreamLoop` (0=off, N>0=play N+1 times, -1=infinite) mirrors FFmpeg's `-stream_loop` — `pipeline/handlers.go::handleSource` tracks per-iteration `(min_pts, max_pts)` of demuxed packets in AV_TIME_BASE microseconds, and on EOF, if loops remain, calls `SeekFile(input.StartTime())`, accumulates `(max - min)` into a new `loopOffsetUS` field, decrements the counter (unless it is -1, the infinite sentinel), and shifts every subsequent packet's PTS/DTS by the accumulated cycle duration so timestamps remain monotone across iterations. Faithful port of `fftools/ffmpeg_demux.c::seek_to_start` + the `pkt->pts += duration` arithmetic in `ts_fixup`. Canonical use case: a 5 s logo PNG looped indefinitely against a finite main video with `-shortest` ending the output. `Input.ITSOffset` (seconds, may be negative) mirrors `-itsoffset`; `openSource` composes it additively into the existing `tsOffsetUS` field — exactly as FFmpeg composes `f->ts_offset = o->input_ts_offset - timestamp` in `fftools/ffmpeg_demux.c` — so it stacks cleanly with the implicit `-ss` ts_offset and reaches every demuxed packet via the same `Packet.ShiftTS` path. Sub-millisecond resolution preserved end-to-end (microseconds). Unblocks A/V slip correction on dubbed sources (`-itsoffset -0.030 -i dub.wav`). `Input.ReadRate` (1.0 = realtime; 0 = unpaced default) plus `ReadRateInitialBurst` (default 0.5 s when ReadRate is non-zero) and `ReadRateCatchup` (default ReadRate × 1.05) mirror `-re` / `-readrate` / `-readrate_initial_burst` / `-readrate_catchup`. Implementation lives in a new [`pipeline/read_rate.go`](pipeline/read_rate.go) `readRatePacer` — a faithful port of `fftools/ffmpeg_demux.c::readrate_sleep` including the same 0.3 s lag-detection threshold and the catch-up-multiplier recovery state machine. The pacer is invoked per packet from `handleSource` after the PTS shifts (so it compares wallclock-elapsed against post-offset PTS, matching FFmpeg's `ds->dts` use). Sleeps via a context-aware `time.Timer` so pipeline cancellation aborts pacing immediately. Required for live-restream / RTMP / SRT egress and any HLS/DASH push that relies on segment walltime equalling media time. New av-layer surface: [`av/packet.go`](av/packet.go) gains `Packet.Duration()` (used by the loop's per-iteration max-PTS tracker to advance to the *end* of the last packet rather than its start). `compat/ffcli` parses `-stream_loop N` (rejects values < -1, the FFmpeg-undefined region — only -1 is the infinite sentinel), `-itsoffset T` (bare seconds form; the HH:MM:SS form `av_parse_time` accepts is deferred until a corpus job needs it), `-re`, `-readrate FACTOR`, `-readrate_initial_burst SECS`, and `-readrate_catchup FACTOR`. All five flags latch onto the *next* `-i` (matches FFmpeg's `OPT_INPUT | OPT_OFFSET` storage on `InputFile`), so `-stream_loop -1 -i logo.png -i main.mp4` correctly loops `logo.png` only — covered by `TestParseDemuxerFlagsLatchToNextInput`. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json`; mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped (3 missing → covered: `-itsoffset` → `pipeline.Input.ITSOffset`, `-stream_loop` → `pipeline.Input.StreamLoop`, `-readrate / -re` → `pipeline.Input.ReadRate / ReadRateInitialBurst / ReadRateCatchup`); roadmap §2.1 matrix flipped (3 cells to ✅), §6 Wave 1 renumbered (`-stream_loop`/`-itsoffset`/`-re` promoted from #5 to #4 to keep the small-field-promotion cadence; `tee` muxer renumbered to #5 ahead of its larger PR). Fourth Wave 1 item from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Regression coverage: [pipeline/read_rate_test.go](pipeline/read_rate_test.go) (`TestReadRatePacer_BurstThenPaces` walks burst → paced transition; `TestReadRatePacer_ContextCancelAborts` pins the cancel-during-sleep guarantee; `TestReadRatePacer_NilNoOp` covers the disabled path), [pipeline/input_demuxer_flags_test.go](pipeline/input_demuxer_flags_test.go) (`TestStreamLoop_PlaysTwice` stream-copies a 10 s clip with `stream_loop=1` and ffprobe-asserts ~20 s output; `TestITSOffset_ShiftsStartPTS` stream-copies with `itsoffset=5` and ffprobe-asserts the first packet's `pts_time` ≈ 5; `TestValidateInputDemuxerFlags` covers all four validator paths), and [compat/ffcli/input_demuxer_flags_test.go](compat/ffcli/input_demuxer_flags_test.go) (8 cases covering finite/infinite stream_loop, positive/negative itsoffset, the `-re` shorthand, the full `-readrate*` triple, the latch-to-next-input semantics, and the four invalid-value rejection paths). Out of scope for this PR: the HH:MM:SS time form for `-itsoffset` (deferred until a corpus job needs it), per-stream pacing (FFmpeg's `readrate_sleep` is per-stream; ours is per-input — promote to a per-stream map when a job needs independent pacing), and the `-itsoffset`-after-`-i` legacy form some scripts use (FFmpeg accepts both; we only do the canonical pre-`-i` form).
- **Per-stream metadata + disposition (`Output.Streams []StreamSpec` / FFmpeg `-metadata:s:<type>:<idx>` + `-disposition:s:<type>:<idx>`).** New optional `Streams` slice on `Output` lets a job tag individual output streams with key/value metadata (canonical use cases: `language=eng` / `language=fra` on dual-language audio, `title=Director Commentary` on a secondary audio track, `language=eng` + `disposition=default+forced` on a forced-narrative subtitle) and toggle the AV_DISPOSITION_* bitfield (default, forced, hearing_impaired, visual_impaired, captions, lyrics, comment, dub, original, attached_pic, ...). Each `StreamSpec` carries `Type` (`v`/`a`/`s`/`d`), 0-based `Index` within that media type, an optional `Metadata` map, and an optional `Disposition` string. Resolution counts streams of the requested media type in the order they were added to the muxer — the same convention FFmpeg's `cmdutils.c::check_stream_specifier` uses for `s:<type>:<idx>` — so `{Type:"a", Index:1}` resolves to the second audio AVStream regardless of how video / audio edges were declared on the sink. New av-layer surface: [`av/metadata.go`](av/metadata.go) gains `OutputFormatContext.SetStreamDisposition(idx, "default+forced")` which forwards to `av_opt_set` on the `AVStream`'s `AVClass` — exactly the code path `fftools/ffmpeg_mux_init.c::set_dispositions` uses to parse the `+`-separated AV_DISPOSITION_* flag list, so all FFmpeg-recognised flag names (and only those) are accepted. Per-stream metadata reuses the existing `SetStreamMetadata`. Wiring lives in `pipeline/handlers.go::handleSink`: a per-media-type counter is built up inside the AddStream loop, then a second pass walks `out.Streams` and applies `SetStreamMetadata` / `SetStreamDisposition` against the resolved stream index before `WriteHeader` (mirrors `of_add_metadata` running after stream creation in `fftools/ffmpeg_mux_init.c`). Out-of-range or unknown-type entries fail validation up-front in `Config.validate` and at apply time with a clear "no stream matches a:1 (have 1 audio stream(s))" error so a typo never silently no-ops. `compat/ffcli` parses bare `-metadata key=value` (now wired into `Output.Metadata` end-to-end), `-metadata:s:<type>:<idx> key=value`, and `-disposition:s:<type>:<idx> flags`, accumulating multiple flags onto the same draft StreamSpec and emitting `Output.Streams` deterministically (sorted by `<type>:<idx>`) so repeated parses produce byte-identical configs. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (new `$defs/stream_spec`, output-level `streams` array); mirrored in `frontend/src/lib/jobTypes.ts` (new `StreamSpec` interface + `Output.streams`). Capability registry bumped (container `-metadata`: missing → covered; per-stream `-metadata:s:...`: missing → covered with schema pointer at `Output.Streams[*].Metadata`; new `-disposition:s:...` row: covered with schema pointer at `Output.Streams[*].Disposition`); roadmap §2.5 matrix flipped to ✅ (3 cells), §6 Wave 1 #3 marked partially landed (metadata + disposition half) with an explicit note that per-stream codec/bitrate is intentionally deferred and continues to be modelled via explicit encoder graph nodes (see [testdata/examples/35_abr_ladder.json](testdata/examples/35_abr_ladder.json)) — the ABR ladder shape that already works. Third Wave 1 item from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Out of scope for this PR: `-metadata:c:<idx>` (per-chapter), `-metadata:p:<idx>` (per-program), `-metadata:s:<type>` no-index broadcast, the bare `-disposition` clear-everything form, and per-stream codec/bitrate overrides (which are already covered by explicit encoder graph nodes).
- **Per-output `-shortest` / `-fs` and output-side `-ss`/`-t`/`-to` with `-copyts` (`Output.Shortest` / `Output.MaxFileSize` / `Config.CopyTS`).** Three new fields land the canonical "stop at the shortest stream", "cap output at N bytes", and "trim at the muxer with optional absolute-PTS preservation" pattern that shows up in essentially every overlay / music-video / silent-video-plus-audio job, every capture-with-quota pipeline, and every broadcast-PTS workflow. Implementation mirrors the FFmpeg 8.0 reference end-to-end: `Output.Shortest` is enforced per-output (mirrors the per-`OutputFile` sync queue set up in `fftools/ffmpeg_mux_init.c`) by recording the PTS at which the first feeder channel of an output closes and then draining-and-dropping further packets on the remaining channels of the same output; `Output.MaxFileSize` mirrors `mux->limit_filesize` from `fftools/ffmpeg_mux.c::mux_packet_filter` by querying `avio_tell` on the muxer's IO context before every `WritePacket` and stopping with a clean trailer once the limit is reached (new `av.OutputFormatContext.BytesWritten` wraps the C call); output-side `-ss`/`-t`/`-to` from `Output.Options` resolve through the new `pipeline.resolveOutputTiming` (parallel to the input-side helper) and are enforced in `pipeline/handlers.go::handleSink` by dropping packets below `start_time` and stopping muxing at `start_time + recording_time`, mirroring `fftools/ffmpeg_mux.c::of_streamcopy` and `fftools/ffmpeg_enc.c::check_recording_time`. `Config.CopyTS` is a global flag mirroring `-copyts`: when true the demuxer-side `ts_offset` shift normally applied after `-ss` (see `fftools/ffmpeg_demux.c`) is suppressed so the original timestamps are preserved end-to-end, and the meaning of any output-side `-ss`/`-to` flips from "offset from input start" to "absolute timeline values" (`stopTimestampUS(true)` anchors at `startUS + recordingUS` rather than at `recordingUS`). To avoid duplicating the six new policy checks across the single-channel and multi-channel paths, `handleSink` was refactored around a shared `processOne` helper that runs the checks in FFmpeg-faithful order (max-frames → output `-ss` drop → output `-t`/`-to` stop → shortest cap → shift back by `startUS` when `!copyTS` → file-size cap → write); a `sync.Mutex`-guarded `shortestPTSus` and an `atomic.Bool` `stopAll` propagate the per-output stop signal across the goroutines that drive the channels of a multi-stream output. `compat/ffcli` parses `-shortest`, `-fs N` (strict non-negative integer; rejects `-fs -1`, `-fs banana`), and the global `-copyts`. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (output-level `shortest` + `max_file_size`, top-level `copy_ts`); mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped (`-shortest`: missing → covered; `-fs`: missing → covered; output-side `-ss`/`-t`/`-to`: partial → covered; `-copyts` split out from the muxdelay-cluster entry into its own `covered` row pointing at `pipeline.Config.CopyTS`); roadmap §2.5 matrix flipped (3 cells to ✅, the muxdelay-cluster row to ⚠️ noting the remaining `-muxdelay`/`-muxpreload`/`-start_at_zero`/`-avoid_negative_ts` gap). Third Wave 1 item from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). Regression coverage: [pipeline/output_trim_test.go](pipeline/output_trim_test.go) (`TestResolveOutputTiming_FFmpegSemantics`, `TestOutputTiming_StopAndStartSemantics` covering the copyTS-on/-off stop-PTS arithmetic, `TestValidateMaxFileSizeRejectsNegative`) and [compat/ffcli/ffcli_test.go](compat/ffcli/ffcli_test.go) (`TestParseShortest`, `TestParseFS`, `TestParseFSRejectsInvalid`, `TestParseCopyTS`). Out of scope for this PR: `shortest_buf_duration` tuning, `-fs` SI suffix parsing (`1M`, `500K`), and the rest of the muxdelay cluster (`-muxdelay`, `-muxpreload`, `-start_at_zero`, `-avoid_negative_ts`).
- **Per-output audio resync compensation (`Output.AudioSync` / FFmpeg `-async N`).** New optional integer field on `Output` mirrors the legacy FFmpeg `-async N` flag — removed from the FFmpeg 8.0 CLI in favour of `-af aresample=async=N`, but still in widespread use across community scripts and integration playbooks where audio drifts against video on VFR or capture sources. `0` (default) is off; `1` corrects only the start of the stream so the first sample lands at PTS 0 (rendered as `aresample=async=1:first_pts=0`); `N>1` enables continuous soft compensation up to `N` samples/sec (rendered as `aresample=async=N`). Underlying engine is libswresample's `swr_next_pts` → `swr_inject_silence` / `swr_drop_output` (hard) and `swr_set_compensation` (soft) — see [libswresample/swresample.c](../ffmpeg/libswresample/swresample.c). Plumbing lives in a new splice pass `pipeline.spliceAudioSyncForOutputs` ([pipeline/handlers.go](pipeline/handlers.go)) that runs after `spliceAudioAdaptersForEncoders` and injects an `__async__*` aresample filter node directly upstream of any existing `__aspl__` aformat+asetnsamples adapter (and otherwise immediately upstream of the audio encoder). Placement matters: aresample's sample injection/drop invalidates asetnsamples' exact-frame-size guarantee, so resync must happen before the adapter, not after. `compat/ffcli` accepts the legacy `-async N` flag with strict integer validation (rejects `-async -3`, `-async banana`); covered in `TestParseAsyncFlag` / `TestParseAsyncRejectsInvalid`. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json`; mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped from `missing` to `covered`; roadmap §2.4 matrix flipped to ✅. Second Wave 1 item from §6 of the parity plan ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)). New regression coverage in [pipeline/audio_sync_test.go](pipeline/audio_sync_test.go) (5 tests: off-by-default; `N==1` renders `first_pts=0`; `N>1` renders continuous; video-only outputs untouched; validator rejects negatives).
- **Per-output frame-rate enforcement (`Output.FPSMode` / FFmpeg `-fps_mode` + legacy `-vsync`).** New optional `fps_mode` field on `Output` accepts `passthrough` (default), `vfr`, `cfr`, or `drop`, mirroring the FFmpeg flag that is the single biggest cause of HLS/DASH player A/V drift complaints. Per-frame renumber/drop/duplicate logic lives in [pipeline/fps_mode.go](pipeline/fps_mode.go) (`fpsRewriter`) and is consumed by `handleEncoder` for video streams only — audio/subtitle encoders see an empty mode and skip the rewriter entirely. `cfr` renumbers PTS to constant 1/framerate intervals, duplicating frames into forward gaps and dropping frames that arrive within half a frame duration of the next slot; `vfr` drops only non-monotonic frames; `drop` additionally drops near-duplicates within half a frame duration of the previous emission. Frame duration in the encoder time-base is derived from the new `EncoderContext.FrameRate()` / `EncoderContext.MediaType()` accessors in [av/encode.go](av/encode.go); when either is unavailable the rewriter degrades safely to passthrough. `compat/ffcli` parses `-fps_mode` directly and rewrites the legacy `-vsync` aliases (`0`/`auto`/`-1` → passthrough, `1` → cfr, `2` → vfr, `drop` → drop, named values pass through) so existing scripts round-trip without edits. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json`; mirrored in `frontend/src/lib/jobTypes.ts`. Capability registry bumped from `missing` to `covered`; roadmap §2.4 matrix flipped to ✅. First Wave 1 item from §6 of the parity plan. (Audio resync via `-async N` remains a separate Wave 1 follow-up.)
- **Quoting / escaping fuzzers** for `pipeline.buildFilterSpec` and the `compat/ffcli` shell-style tokenizer + filter-expression parser (Phase F.5 / roadmap §5#8). [pipeline/fuzz_filter_spec_test.go](pipeline/fuzz_filter_spec_test.go) (`FuzzBuildFilterSpec`) drives the filter-spec renderer with arbitrary `(filter, posVal, namedKey, namedVal)` tuples encoded as NUL-separated bytes and asserts: no panic; rendered spec begins with the filter name; no unquoted `,` or `;` ever leaks past the quoter (the exact bug class commit 04f1a0c7 fixed); single-quote runs always balance under libavfilter's `'…'` + outside-`\X` escape grammar. [compat/ffcli/fuzz_quoting_test.go](compat/ffcli/fuzz_quoting_test.go) (`FuzzTokenize`, `FuzzParseFilterExpr`) drives the `tokenize` state machine and `parseFilterExpr` with arbitrary inputs and asserts: no panic; total token byte budget never exceeds input bytes; tokens only contain unquoted spaces when the source string actually contained quote bytes; every emitted param key is non-empty. ~900k execs each at 15 s `-fuzztime` with no findings beyond seeded ones. Run with `go test -run=^$ -fuzz=FuzzBuildFilterSpec -fuzztime=60s ./pipeline/` (and analogous in `compat/ffcli/`) to extend coverage in CI cron jobs.
- **Filter-expression validator HTTP endpoint** — `GET /api/filters/{name}/eval-expression?expr=...&t=0&w=1920&...`. Wraps libavutil's `av_expr_parse_and_eval` ([av/expr.go](av/expr.go) `EvalExpression`) and exposes it via [internal/gui/filter_eval.go](internal/gui/filter_eval.go) (`handleFilterEvalExpression`). The handler ships a curated variable table per common filter (drawtext, overlay, crop, scale, pad, rotate, zoompan, setpts/asetpts, volume) defaulting every constant to 0; any extra `?name=value` query pair overrides a binding. Response is `{filter, expr, variables, ok, value, error}` — HTTP 200 in both success and parse-failure cases (the `ok` flag is the truth). Lets the GUI live-validate `enable=between(t,1,8)`, scrolling `x=w-mod(40*t,w+tw)`, `crop` rects etc. without instantiating a real graph. Roadmap §3.1 #6 (filter-expression engine surface) item (c) and §5 #7.
- **Production-pattern conformance corpus stub** ([testdata/production-patterns/](testdata/production-patterns/) + [compat/ffcli/production_patterns_test.go](compat/ffcli/production_patterns_test.go)). Six manifest JSON files seed the highest-leverage commands from `docs/roadmap/ffmpeg-coverage-roadmap.md` §1.1 — animated `drawtext`, multi-resolution ABR (4-output split-and-mux), full-GPU `scale_npp`+`h264_nvenc`, HDR `zscale`+`tonemap`, two-pass `loudnorm`, and a raw YUV input. Each manifest carries the canonical FFmpeg command line, a free-form `description`, a structured `blockers` list naming the missing capability keys, and `roadmap_refs` pointing back into §1.1 / §2 / §3. The new `TestProductionPatternsCorpus` walks the directory and for each manifest emits one `t.Logf("roadmap-ref: …")` line per ref before either skipping with a single greppable `t.Skipf("blocked-by: <key1>; <key2>; …")` or — once the blockers list is empty — actually driving the command through `ffcli.Parse` + `pipeline.Run`. The whole suite is expected to skip 6/6 today; the success criterion for landing each upstream capability is "this pattern flips from skip to pass". Roadmap signal mining: `go test -v -run TestProductionPatternsCorpus ./compat/ffcli/ 2>&1 | grep '^.*blocked-by:'` prints the live capability gap inventory.
- **Container metadata + chapters end-to-end (`-metadata`, `-map_metadata`, `-map_chapters`).** Outputs gained `Metadata map[string]string` (container-level KV pairs, mirrors `ffmpeg -metadata key=value`) and `Chapters []Chapter` (explicit chapter table with seconds-based `Start`/`End` and a free-form `Metadata` map per entry). Inputs gained the matching `MapMetadata bool` / `MapChapters bool` switches that copy the input's container metadata / chapter table onto every output that does not set its own. Resolution rules match FFmpeg: an output-side `metadata` or `chapters` value fully replaces any mapped data (FFmpeg applies `-metadata` after `-map_metadata`); when more than one input opts in, metadata merges in declaration order (last writer wins per key) while chapters honour the first-input-wins single-source semantics of `-map_chapters`. New av-layer surface: [`av/metadata.go`](av/metadata.go) adds `OutputFormatContext.SetMetadata` / `SetStreamMetadata` / `AddChapter` writers built on `av_dict_set` + a tiny `chapter_alloc` C helper that grows `AVFormatContext.chapters` directly (FFmpeg has no public helper), plus `InputFormatContext.Metadata` / `StreamMetadata` / `Chapters` readers and a new `av.ChapterInfo` value type that surfaces `Start`/`End` already converted from the chapter's native `time_base` to seconds. Wiring lives in `pipeline/handlers.go.openSink`, applied between stream creation and `WriteHeader` so muxers (matroska, mp4, ogg, ffmetadata, …) actually honour the values. Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json` (new `$defs/chapter`); mirrored in `frontend/src/lib/jobTypes.ts` (new `Chapter` interface). Round-trip coverage in [pipeline/metadata_test.go](pipeline/metadata_test.go) drives a stream-copy job into matroska with `metadata: {title, artist}` + two chapters and `ffprobe`s the result. Note: the heavier `KindMetadataReader` / `KindMetadataWriter` graph node kinds called out in the roadmap remain deferred — the shorthand fields cover the documented common case, and the graph-kind work is reserved for a future per-stream / multi-source metadata-routing scenario.
- **FFmpeg capability registry (`compat/capabilities.yaml`).** Machine-readable inventory of every FFmpeg CLI flag tracked by the coverage roadmap (105 entries seeded from §2.1–§2.7), each tagged `covered` / `partial` / `missing` / `out-of-scope` and pointed at the schema field or code location that handles it. Loaded by [compat/registry.go](compat/registry.go) (`compat.LoadRegistry`) via `embed`; `compat/registry_test.go` enforces well-formed YAML, valid statuses, all required sections present, and that every `covered` flag has a non-`n/a` schema pointer. Initial census: 30 covered, 35 partial, 37 missing, 3 out-of-scope. Designed to be the source of truth that the GUI's "unsupported flag" import report and the new `compat/ffcli` round-trip test selector both consume; freezes §2 of the roadmap so it can't drift unnoticed.
- **First batch of `compat/ffcli` round-trip tests** ([compat/ffcli/roundtrip_test.go](compat/ffcli/roundtrip_test.go)). For each FFmpeg command-line template, the harness runs the `ffmpeg(1)` binary on `testdata/BBB_10sec.mp4`, parses the same command through `ffcli.Parse` + executes the resulting `pipeline.Config`, then probes both outputs with `ffprobe(1)` and asserts identical container stream count, per-stream codec/resolution, and format duration within 0.5s. Initial cases: stream-copy MP4→MKV remux, `-c:v copy -c:a aac` transcode, input-side `-ss 1 -t 2 -c copy`, and `-c copy -f matroska` forced-format remux. The whole suite is skipped (not failed) when `ffmpeg`/`ffprobe` are missing from `PATH` or the fixture is absent, keeping `go test ./...` usable on machines without the FFmpeg CLI installed alongside the libraries.
- **`Input.Kind = "lavfi"` virtual-source demuxer.** Inputs gained an optional `kind` field (`"file"` default, or `"lavfi"`) that selects the libavformat input format. With `kind: "lavfi"` the input `url` is interpreted as a filtergraph spec passed straight to libavfilter via the `lavfi` virtual demuxer (FFmpeg's `-f lavfi`), unlocking generators like `anullsrc`, `sine`, `color`, `testsrc`, `mandelbrot`, `smptebars`, etc. without needing an on-disk file. Plumbed through a new `av.OpenInputWithFormat(url, format, options)` helper that calls `av_find_input_format` before `avformat_open_input`; `pipeline.openSource` switches on `Input.Kind` and skips the input-side `SeekFile` for lavfi (virtual sources don't support seek — `-ss` / `-t` still apply via the existing per-packet `recording_time` stop check). libavdevice is now linked into the static build (`-lavdevice` in `av/cgo_flags_static.go` + `-framework CoreAudio` for darwin's audiotoolbox device, plus matching pkg-config / windows-msys2 entries) and registered at startup via `avdevice_register_all()` in [av/avdevice_init.go](av/avdevice_init.go). Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json`; mirrored in `frontend/src/lib/jobTypes.ts`. New community-script fixture [`testdata/community-scripts/26_audio_silence.json`](testdata/community-scripts/26_audio_silence.json) generates 2 s of silent stereo PCM via `anullsrc=channel_layout=stereo:sample_rate=44100` → `aformat` → `pcm_s16le` WAV end-to-end.
- **`Output.MaxFramesVideo` / `Output.MaxFramesAudio` (FFmpeg `-frames:v` / `-frames:a`).** New optional integer fields on the `Output` config let a job cap the number of muxed video / audio packets per output, mirroring FFmpeg's `-frames:v N` / `-vframes N` and `-frames:a N` / `-aframes N` flags. Enforcement lives in `pipeline/handlers.go.handleSink`: a per-channel `written` counter is incremented as packets are written; once the limit is reached the sink calls `pkt.Close()` and continues draining the channel without writing (so upstream encoders never block on a full channel and the trailer is still written cleanly when the input closes naturally). Counts post-encoder packets — matches ffmpeg's semantics for filter graphs that drop frames (`select=gt(scene,...)`, `select=not(mod(n,N))`, `tile=…`). Schema fields added to both `schema/v1.0.json` and `schema/v1.1.json`; mirrored in `frontend/src/lib/jobTypes.ts`. Five new community-script fixtures exercise the plumbing: [`testdata/community-scripts/21_extract_frame.json`](testdata/community-scripts/21_extract_frame.json) (single JPEG via `mjpeg` muxer + `MaxFramesVideo: 1`), [`22_tile_thumbnails.json`](testdata/community-scripts/22_tile_thumbnails.json) (`select`+`scale`+`tile` contact sheet), [`23_scene_images.json`](testdata/community-scripts/23_scene_images.json) (first scene-change frame), [`24_scene_cut.json`](testdata/community-scripts/24_scene_cut.json) (re-encode with `-ss`/`-t` + `MaxFramesVideo` cap), and [`25_scene_cut_to.json`](testdata/community-scripts/25_scene_cut_to.json) (`-ss`/`-to` + `MaxFramesAudio` cap).
- **`xfade` / `acrossfade` / multi-clip transitions now run end-to-end.** `av.FilterPadConfig` (complex-filtergraph inputs) and `av.VideoFilterGraphConfig` (simple-filter chains) gained `FRNum, FRDen` fields, and the C `make_video_src_args` helper now appends `:frame_rate=N/D` to the buffersrc args string when the rate is known. `pipeline/handlers.go.createFilter` populates these from `av.StreamInfo.FrameRate`, and `resolveEdgeStreamInfo` re-queries `av_buffersink_get_frame_rate` / `av_buffersink_get_time_base` after each upstream filter so a `fps=24` node correctly propagates 24/1 (and the new time base) to the next stage. New `av.FilterGraph.OutputFrameRate` / `OutputTimeBase` accessors expose the buffersink-side values. Same plumbing also unblocks `framerate` and `minterpolate` in any complex graph. `handleFilter` now treats `EAGAIN` / `EOF` from `PushFrameAt` as "this input pad is drained" instead of failing the run, mirroring `fftools/ffmpeg_filter.c` — required because xfade closes its second input as soon as the transition window completes. The community-scripts skip guard around `13_xfade.json` and `14_crossfade_clips.json` is removed; both fixtures now pass. (Naming note: chose `FRNum`/`FRDen` to match the existing `TBNum`/`TBDen` / `SARNum`/`SARDen` shorthand on the same struct, in preference to the verbose `FrameRateNum`/`Den` mentioned in the roadmap.)
- **FFmpeg Coverage Roadmap** ([docs/roadmap/ffmpeg-coverage-roadmap.md](docs/roadmap/ffmpeg-coverage-roadmap.md)) — capability-based gap analysis between MediaMolder and the full FFmpeg command-line surface, structured as a six-phase plan (community-scripts gaps → universal mapper → output-side fidelity → broadcast/live → GUI completeness → conformance suite). Anchored on the new `testdata/community-scripts/` corpus (16/20 jobs running, 4 skipped, 15/35 not yet expressible) plus a second corpus of production-pattern command lines (animated `drawtext` expressions, two-pass `loudnorm`, multi-resolution split-and-mux ABR, multi-device hardware graphs, HDR `zscale`/`tonemap`, `minterpolate`, RNNoise speech denoise, lossless intermediates, raw-stream inputs). Each FFmpeg flag/feature is traced to a schema field or code location and marked covered/partial/missing. Linked from the README docs index.
- **Inspector: Timing controls on inputs and outputs.** Both the Input and Output forms now expose `-ss` (Start), `-t` (Duration) and `-to` (End) fields backed by the existing `Input.Options` / `Output.Options` JSON maps. Mirrors FFmpeg's positional semantics — placed on the input these flags restrict the demuxer (e.g. trim source to 30s before any further processing); placed on the output they restrict the muxer (trim the encoded result). Accepts seconds (`30`) or `HH:MM:SS[.ms]`. Round-trips through `compat/ffcli` so commands like `ffmpeg -ss 5 -t 30 -i in.mp4 -c copy out.mp4` populate the Inspector correctly.
- **Runtime: input-side `-ss` / `-t` / `-to` honoured by the demuxer** as a faithful Go port of `fftools/ffmpeg_demux.c`. `-ss` triggers an `avformat_seek_file(ctx, -1, INT64_MIN, target, target, 0)` (with the container's reported `start_time` added when known); `-t` / `-to` resolve through the same conflict rules ffmpeg.c uses (mutually exclusive — `-t` wins with a warning; `-to` alone converts to `recording_time = to - max(ss, 0)`; `-to <= -ss` is rejected); the demux loop then enforces `recording_time` per packet, mirroring the `dts >= recording_time + start_time` check in `input_packet_process()`. Every emitted packet's PTS/DTS is also shifted by `ts_offset = -timestamp` to mirror `ts_fixup()` in non-`copy_ts` mode, so a `-ss 450 -t 10` stream-copy produces a 10-second file (PTS [0, 10s]) instead of a 460-second container with a 10-second hole at the front. Time strings are parsed by binding `av_parse_time(..., 1)` exactly as the FFmpeg CLI does, so any value the FFmpeg command line accepts (`30`, `5.5`, `00:01:23.250`, `90s`) Just Works. Implemented in [pipeline/timing.go](pipeline/timing.go), with the seek + per-packet stop check + ts_offset shift wired into [pipeline/handlers.go](pipeline/handlers.go); new `av.ParseTime` / `av.InputFormatContext.StartTime` / `av.NoPTSValue` / `av.Packet.ShiftTS` / `av.Packet.SetPTS` / `av.Packet.SetDTS` exposed in [av/demux.go](av/demux.go) and [av/packet.go](av/packet.go). Regression coverage in [pipeline/timing_test.go](pipeline/timing_test.go).
- **Stream-copy nodes (`type: "copy"`).** A new node category lets a graph forward demuxer `AVPacket`s straight to the muxer with no decode/encode — the standard "swap container, keep streams" pattern. One copy node per media type (`copy_video`, `copy_audio`, `copy_subtitle`, `copy_data`) is exposed under the new **Copy** palette section between Encoders and Processors. The implicit-encoder splice treats copy nodes as already-encoded, so a manual `in:a:0 → copy_audio → out:a` edge no longer gets an AAC encoder spliced in. The runtime adds the output stream via `avcodec_parameters_copy` (no encoder context required), rescales packet timestamps from the demuxer's `time_base` to the muxer's post-header `time_base`, and clones packets when one demuxed stream feeds multiple copy nodes. Implemented across `graph/graph.go` (new `KindCopy`), `av/packet.go` (`Packet.Rescale`, `ClonePacket`), `av/mux.go` (`AddStreamFromInput`, `StreamTimeBase`), `pipeline/handlers.go` (new `handleCopy` + per-stream-type packet routing in `handleSource` + per-channel rescale in `handleSink`), `internal/gui/api.go` (palette entries + new `"Copy"` category in `categoryOrder`), and `frontend/src/lib/spawn.ts` / `MMNode.tsx` / `jsonAdapter.ts`. Documented in [docs/json-config-reference.md](docs/json-config-reference.md) and [docs/gui.md](docs/gui.md).
- **ABR ladder example** (`testdata/examples/35_abr_ladder.json`) — single input fans out to four `scale` filters (1920×1080, 1280×720, 960×540, 640×360), each feeds a dedicated `libx264` encoder at 7000/4000/2000/1000 kbps, with a single AAC audio encoder fanned out to all four MP4 muxers. Exercises explicit fan-out, multi-output mux, and per-encoder bitrate independence end-to-end.

### Changed
- **Schema v1.2 is now accepted by the runtime validator.** `pipeline.Config.validate` previously hard-rejected `"1.2"` even though the GUI emits it for every newly-saved job. v1.2 currently adds nothing to the schema beyond `graph.ui.positions` (already accepted) and is forward-compatible with v1.0/v1.1.
- **Encoder parameters are forwarded verbatim to libavcodec.** Every key in a node's `params` that is not a runtime-reserved field (`codec`, `width`, `height`, `bitrate`, `threads`, `thread_type`) is now passed through `EncoderOptions.ExtraOpts → av_dict_set → avcodec_open2`, so codec-specific options written by the GUI (`preset`, `crf`, `maxrate`, `bufsize`, `x264-params`, …) actually reach the encoder. `b` is recognised as an alias for `bitrate`, and `g` maps to `EncoderOptions.GOPSize`. Covered by `TestCollectEncoderExtraOpts` in `pipeline/handlers_test.go`.
- **GUI: ABR audio encoded once and fanned out.** `35_abr_ladder.json` now defines a single explicit `enc_audio` (codec `aac`, 128 kbps) with edges to all four output muxers, instead of four redundant implicit AAC encoders.
- **GUI: `libx264` / `libx265` `preset` rendered as a dropdown** with the canonical 10 entries (`ultrafast` … `placebo`, default `medium`). The structure is generic — add to `ENCODER_OPTION_CHOICES` in `frontend/src/lib/encoderSchema.ts` to surface other codec presets the same way (e.g. libvpx_vp9 `deadline`).

### Fixed
- **GUI: Imported stream-copy nodes now match user-spawned ones.** Materialised copy nodes (synthesised by `materializeImplicitEncoders` from a `codec: "copy"` output) used `auto_enc_<output>_<type>` ids and rendered with all four media-type pins, so a `ffmpeg -c copy` import looked nothing like the `Copy (video)` / `Copy (audio)` cards from the palette. The materialiser now emits canonical `copy_<type>_<output>` ids, `nodeDisplayLabel` recognises them and renders the friendly `copy_<type>` heading, and `configToFlow` infers the supported media type from the node's incident edges so MMNode's `describeKind` shows "Video stream copy" / "Audio stream copy" with a single video- or audio-only pin per side. Visual parity with palette-spawned copy nodes restored.
- **GUI Import FFmpeg dialog: stream-copy commands no longer crash.** `POST /api/convert-cmd` produced a config whose `graph.nodes` was the JSON literal `null` (Go's nil-slice marshalling) for any command without filters or explicit encoders — e.g. `ffmpeg -i in -c copy -t 30 out`. The frontend then crashed in `materializeImplicitEncoders` calling `.map()` on null. The `compat/ffcli` parser now always emits non-nil empty `Nodes` / `Edges` slices, and `materializeImplicitEncoders` defensively coerces null array fields. Regression tests added in [compat/ffcli/ffcli_test.go](compat/ffcli/ffcli_test.go).
- **`compat/ffcli`: `-t`, `-ss`, `-to` are now preserved.** Previously these timing flags were consumed by the catch-all `-flag value` branch and dumped into an unused `globalOpts` bucket, silently dropping them. They are now attached as `Options` entries on the next file specifier on the command line (input or output), matching FFmpeg's positional semantics — so `ffmpeg -i in -c copy -t 30 out` round-trips with `outputs[0].options.t = "30"` and the demuxer/muxer pass-through honours it.
- **GUI: CRF / QP defaults no longer show as `-1`.** libavcodec encodes "unset, pick the codec's built-in default" as the sentinel `(default=-1, min=-1, max=FLT_MAX)` for CRF/QP-style options on libx264/libx265/libsvtav1/libvpx_vp9/libaom_av1. The Inspector now substitutes a per-codec override table (`ENCODER_PRIMARY_OVERRIDES`) so the placeholder reads `(default — 23)` and the slider/number bounds are realistic (e.g. libx265 CRF 0–51 with default 28).
- **GUI: edges serialise using the node id, not the display label.** `deriveEndpoint` was returning `node.data.label` for graph nodes, which is the codec/filter display name (e.g. `aac`, `libx264`); a hand-wired `enc_audio` was being saved as `to: "aac"` and the runtime then failed with `unknown destination node aac`. The graph-node branch now emits the React Flow id (which equals the job-side id).
- **Build: `make build-debug` / `make build-gui-debug` — verbose build log for bug reports.** New Makefile targets capture a complete diagnostic log (`mediamolder-build.log`) that includes `go env`, gcc version, `pkg-config` cflags/libs for all six FFmpeg libraries, relevant environment variables (`PKG_CONFIG_PATH`, `CGO_CFLAGS`, `CGO_LDFLAGS`, `FFMPEG_SRC`), and the full `-v -x` Go build output (every compiler and linker invocation). `build-gui-debug` also captures the `npm run build` output. The log path is overridable via `LOG=` and build tags via `BUILD_TAGS=`. `mediamolder-build.log` added to `.gitignore`.
- **Build: `make check-deps` — clear prerequisite error before CGO cascade.** New target (wired into `make build` and `make build-gui`) checks for `gcc` and `pkg-config`-visible FFmpeg headers ≥ 8.1 (libavcodec ≥ 61) before starting any Go build. Replaces a confusing `undefined: cmdGUI` cascade error with an actionable install command.
- **Build: fix `-liconv` on Linux (`make build-gui-static`).** `av/cgo_flags_static.go` listed `-liconv` in generic `CGO LDFLAGS`, which fails on Linux where `libiconv` is built into glibc. Moved to `// #cgo darwin LDFLAGS:` where it is actually needed.

### Added (earlier in this cycle)
- **Encoder Inspector — Advanced view, search, and Raw options.** The Inspector's encoder form now exposes every remaining AVOption under a collapsible **Advanced** section, bucketed by a lightweight heuristic (`Threading`, `Quality`, `Color`, `Motion`, `Profile / Level`, `GOP & frames`, `Other`). A search box filters across all groups by option name and help text. A separate **Raw options** section surfaces codec-native parameter strings (`x264-params`, `x264-opts`, `x265-params`, `svtav1-params`, `aom-params`, `vpx-params`) as multi-line text inputs that are passed through verbatim. Completes PR3 of 3 for the structured encoder configuration UI. Implemented entirely in `frontend/src/components/EncoderForm.tsx` (no new backend dependencies).
- **Encoder Inspector form (primary controls).** Selecting an encoder node now loads the codec's option schema from `/api/encoders/{name}/options` and renders typed controls for the four most common roles — Preset, Rate control, Quality (CRF/CQ/Q) **or** Bit rate (whichever applies), and Keyframe interval — using the codec's own ranges, defaults, and named values (`AV_OPT_TYPE_CONST` enums become dropdowns). Extra options can still be set under the existing key/value Params editor; the upcoming PR3 will add the full Advanced view, search, and raw-options escape hatches. Implemented in `frontend/src/lib/encoderSchema.ts` (typed fetcher + per-encoder UI-role table for libx264/libx265/libsvtav1/libvpx_vp9/libaom_av1/h264_nvenc/hevc_nvenc/videotoolbox/aac/libfdk_aac/libopus/libmp3lame), `frontend/src/components/controls/OptionControl.tsx`, and `frontend/src/components/EncoderForm.tsx`. Also fixed `frontend/src/lib/spawn.ts` so dragging an encoder onto the canvas now stores its codec name in the canonical `params.codec` slot (was previously placed in the unused `filter` field).
- **Encoder option enumeration API (`GET /api/encoders/{name}/options`)** — backend endpoint that walks both the generic `AVCodecContext` class and the codec's `priv_class` via `av_opt_next`, returning every AVOption with type, range, default, and named constants (`AV_OPT_TYPE_CONST` children grouped by `unit`). Foundation for the upcoming structured Inspector form for encoder nodes (PR1 of 3). Implemented in `av/options.go` (cgo helpers + `EncoderInfo`/`EncoderOption`/`EncoderOptionEnum` types) and `internal/gui/encoders.go` (handler with in-memory caching).
- **GUI: edges can now be selected, deleted, and re-routed.** Clicking a connection selects it (drawn thicker with a glow), and `Backspace`/`Delete` removes the selected edge(s). The hover popover gained a **Delete** button. The endpoint of any existing connection can be grabbed and dragged to a different handle to re-route. Documented in `docs/gui.md` and the in-app Help dialog. Implemented in `frontend/src/app.tsx` (selectedEdgeIds + Backspace handler), `frontend/src/components/MMEdge.tsx` (Delete button via `useReactFlow().deleteElements`), and `frontend/src/styles.css` (.react-flow__edge.selected highlight).
- **GUI: edge attribute popover with full technical metadata** — edges no longer carry an inline text label (which cluttered dense graphs). Hover (or click to pin) any connection to open a popover at the midpoint listing every known attribute for the stream and which node established each value. The probe + inference pipeline now surfaces a much richer set of properties: codec profile/level, bit_rate, bit_depth, color_space, color_range, color_primaries, color_transfer, sample aspect ratio, field order, r_frame_rate, codec FourCC tag, and start time, in addition to the existing width/height/pix_fmt/frame_rate/sample_rate/sample_fmt/channels/channel_layout/duration. Image files are reported as a single video stream with the image's geometry and pixel format. Implemented in `frontend/src/components/MMEdge.tsx`, `frontend/src/lib/streamAttrs.ts`, `av/demux.go`, `av/probe_names.go` (new helpers `ColorSpaceName`, `ColorRangeName`, `ColorPrimariesName`, `ColorTransferName`, `ProfileName`, `FieldOrderName`, `CodecTagString`), and `internal/gui/probe.go`.
- **GUI: `Get properties` button on Input nodes** — clicking it in the Inspector calls a new `POST /api/probe` backend endpoint that opens the source URL with `avformat_open_input` + `avformat_find_stream_info` and returns per-stream technical metadata (codec, width/height, pix_fmt, frame rate, sample rate, sample format, channels, channel layout, duration). The probed values are stored on the Input node (editor-only — never serialised) and seed the edge attribute inference, so every downstream connection in the graph gets accurate technical attributes automatically. Implemented in `internal/gui/probe.go`, `av/probe_names.go` (helpers `PixFmtName`, `SampleFmtName`, `CodecName`, `DefaultChannelLayoutName`), and `frontend/src/components/Inspector.tsx`.
- **Visual editor (`mediamolder gui` subcommand)** — browser-based pipeline editor served from the same single binary as the CLI. Drag-and-drop palette populated from `/api/nodes` (every libavfilter, codec, demuxer/muxer, and registered Go processor in the binary), stream-typed handles and edges, dagre auto-layout, JSON import/export, and a typed inspector for every node kind.
- **Live run + progress streaming** — Run/Stop buttons execute the current graph via `POST /api/run`; per-job state, metrics, errors, and logs stream back over Server-Sent Events (`GET /api/events/{jobId}`). Live frame counts, FPS, and error highlights overlay each node on the canvas.
- **GUI HTTP API**: `/api/health`, `/api/nodes`, `/api/examples`, `/api/validate`, `/api/run`, `/api/cancel/{jobId}`, `/api/events/{jobId}`.
- **Schema v1.2** adds optional `graph.ui.positions` for editor-side node-position persistence. Runtime ignores the block; older v1.0 / v1.1 jobs load unchanged.
- `internal/gui` package: embedded production frontend via `//go:embed`, job manager with bounded history replay (64 events) and finished-job retention (16 runs).
- `frontend/` workspace: Vite 6 + React 19 + TypeScript strict + @xyflow/react v12 + dagre + Zustand.
- Makefile targets `frontend-install`, `frontend-dev`, `frontend-build`, `gui`, `gui-dev`, `build-gui`.
- `docs/gui.md` — full GUI user + developer guide.
- CI: `gui` job builds the frontend and the embedded GUI binary on every push.
- **`go_processor` node type** — custom Go per-frame processing in the MediaMolder graph (AI inference, analytics, tracking, metadata emission). Requires `schema_version: "1.1"`.
- `processors` package with `Processor` interface (`Init`/`Process`/`Close`), thread-safe registry, `ProcessorContext`, and `Metadata`/`Detection` types.
- Built-in processors: `null` (passthrough), `frame_counter` (counting with periodic metadata), `frame_info` (frame dimensions/format/PTS diagnostics), `scene_change` (scene detection using the same MAFD + diff-of-MAFD algorithm as FFmpeg's `scdet` filter — zero-copy Y plane access for YUV formats, swscale GRAY8 fallback for RGB).
- `av.Frame.Clone()` — reference-counted frame clone via `av_frame_clone()`.
- `av.FrameSceneScore(a, b)` — computes luma MAFD between two frames (0–100 scale). For YUV planar formats, reads the Y plane directly with zero allocation; falls back to swscale GRAY8 conversion for RGB/packed formats.
- Helper functions in `processors/helpers.go`: `Letterbox`, `ImageToFloat32Tensor`, `DrawDetections`, `FrameToRGBA`, and `FrameToFloat32Tensor`.
- `av.Frame.ToRGBA()` — converts any video frame to `*image.RGBA` via libswscale (supports YUV420P, NV12, RGB24, and all other FFmpeg pixel formats). Also adds `Frame.PixFmt()` accessor.
- `av.Frame.PixFmt()` — returns the frame's pixel format as an `int` (`AVPixelFormat`).
- **Optional `yolo_v8` built-in processor** (behind `-tags with_onnx`): YOLOv8 object detection via ONNX Runtime with CUDA support, greedy NMS, and letterbox-aware coordinate mapping. Pure-Go post-processing (`ParseYOLOv8Output`, `NMS`, `IoU`) in `processors/yolov8.go` compiles without ONNX.
- `docs/yolov8-guide.md` — end-to-end guide for setting up and using the YOLOv8 processor.
- **`metadata_file_writer` built-in processor** — decorator that wraps any processor and writes emitted metadata to a JSON Lines file. Configurable entirely in JSON with `output_file` and `inner_processor` params.
- **`--metadata-out` CLI flag** on `mediamolder run` — writes all `ProcessorMetadata` events as JSON Lines to a file (or stdout with `-`).
- JSON tags on `pipeline.ProcessorMetadata` for clean serialisation (`node_id`, `frame_index`, `pts`, `metadata`).
- Schema v1.1 (`schema/v1.1.json`) adding `go_processor` to node type enum with conditional `processor` field requirement.
- `mediamolder list-processors` CLI command.
- Comprehensive documentation: `docs/go-processor-nodes.md`, updated `docs/json-config-reference.md` and `README.md`.

### Changed
- **GUI: stream-type legend moved to the bottom centre** and laid out horizontally so it no longer overlays the bottom-right minimap.
- **GUI: toolbar Help button is now labelled `Help`** instead of `?` (the `?` keyboard shortcut still opens the dialog).
- Graph builder and runtime support `go_processor` nodes with identical edge/pad semantics as filters.
- Backward-compatible: all existing `schema_version: "1.0"` pipelines work unchanged.
