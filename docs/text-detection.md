# Finding text lines from Go

The [`text`](../text) package finds the lines of text in one decoded picture: a title card, a lower third, a caption, a sign. For each line it returns a rotated rectangle, its slope and a score.

It does not read the text. There is no recognition step, no language label, no per-word boxes and no tracking from frame to frame.

It is a Go API only; there is no graph node or CLI command for it.

## Set up

The detector runs an ONNX model, so it needs a build with the `with_onnx` tag and an ONNX Runtime library, the same as the [face](face-detection-guide.md) and [YOLO](yolo-guide.md) detectors. Without the tag the package still compiles, and `text.Open` returns `text.ErrUnsupported`.

MediaMolder ships no model file. Fetch the models with:

```sh
scripts/fetch-text-models.sh [DEST_DIR] [MODEL...]
```

It downloads each model from its publisher at a pinned revision and checks its SHA-256. With no arguments it fetches all three into `testdata/text_models`.

## Detect

```go
d, err := text.Open(text.Config{
	Model:          "models/PP-OCRv6_tiny_det.onnx",
	LongEdge:       960, // the size the model sees the picture at; see "Detection size"
	IntraOpThreads: 1,   // CPU threads for one detection
})
if err != nil {
	return err // text.ErrUnsupported in a build without with_onnx
}
defer d.Close()

lines, err := d.DetectRGB(rgb, width, height) // packed 8-bit RGB, width*height*3 bytes
for _, l := range lines {
	fmt.Println(l.Box, l.Angle, l.Score, l.Quad)
}
```

`DetectImage(img)` takes any `image.Image`. An `*image.RGBA`, which is what `Frame.ToRGBA` returns, is read where it lies; any other type is copied first. Neither call keeps the picture.

A picture with no text returns `nil, nil`.

## What a line holds

Every value is in the submitted picture's pixels, measured from its top-left corner.

| Field | Meaning |
|---|---|
| `Quad` | The four corners of the smallest rotated rectangle around the line. |
| `Box` | The smallest upright rectangle, with whole-pixel sides, that holds `Quad`. |
| `Angle` | The slope of the rectangle's long side from the horizontal, in degrees, above -90 and up to 90. |
| `Score` | The mean of the model's text probability over the line, from 0 to 1. |

- **Corner order.** The corners run clockwise as seen on screen, starting from the corner with the smallest `y`, or of two such the one with the smallest `x`. For a level line that is top-left, top-right, bottom-right, bottom-left.
- **The first corner moves.** A line that slopes up to the right by a fraction of a degree starts at its top-right corner, because that corner is now the highest. Do not read `Quad[0]` as "top-left"; use `Box` or `Angle`.
- **Slope sign.** 0 is level. A positive slope runs down to the right on screen. An upright line is 90, and one a degree either side of upright can come back as 89 or as -89.
- **Reading direction.** Nothing says which way the text reads, or whether it is upside down.
- **At the picture's edge.** Each corner is kept inside the picture, so a rectangle that runs off an edge is no longer a rectangle there.
- **Order of the lines.** By the top of each `Box`, then its left.

## Config

| Field | Default | Meaning |
|---|---|---|
| `Model` | required | Path of the model file. It must be one of the three models below; `Open` checks its SHA-256. |
| `LongEdge` | 960 | The size, in pixels, at which the model sees the picture's longer side. Rounded to the nearest multiple of 32; at most 4096. |
| `MinScore` | the model's | Lines scoring under this are not returned. The default is the floor the model is published with (see the table of models). |
| `IntraOpThreads` | 0 | CPU threads one detection may use, 1 to 1024. 0 leaves the runtime's default, which is every core. |
| `ONNXRuntime` | discovery | Path of the ONNX Runtime shared library. Empty uses the same discovery as the face and YOLO detectors. |

`Detector.LongEdge()`, `MinScore()`, `IntraOpThreads()` and `Model()` report what is in use.

## Detection size

The picture is scaled so that its longer side is `LongEdge` pixels, up or down, keeping its shape. A 1920 × 1080 picture at 960 is seen as 960 × 540.

What decides whether a line is found is the height of its letters as the model sees them:

```
letter height seen = letter height in the picture × LongEdge / the picture's longer side
```

A 19-pixel line in a 1920 × 1080 picture is 9.5 pixels at 960 and 6.3 at 640.

**Measured.** Capital letters drawn over a soft backdrop and on light and dark plates, 96 lines at each height, `LongEdge` 960:

| Letter height seen | PP-OCRv6_tiny | PP-OCRv6_small | PP-OCRv5_mobile |
|---|---|---|---|
| 5 pixels and up | 96 of 96 | 96 of 96 | 96 of 96 |
| 4 pixels | 91 | 95 | 95 |
| 3 pixels | 15 | 32 | 63 |

- **Smallest height found reliably:** 5 pixels, on these drawn pictures.
- **Plan for more.** The drawn letters are clean capitals in a blocky face. Compressed footage, thin strokes and lower case will need more; the models have not been tried here on real footage. 8 pixels is a safer figure to plan with until they have.
- **Time grows with the pixels.** Doubling `LongEdge` takes four times as long.

## Models

All three are published by PaddlePaddle as ONNX files. `text.Models()` lists them, the one to start with first.

| Model | File size | Default `MinScore` | Publisher's score, all / artistic text |
|---|---|---|---|
| `PP-OCRv6_tiny_det` | 1.8 MB | 0.4 | 80.6 / 60.1 |
| `PP-OCRv6_small_det` | 9.9 MB | 0.45 | 84.1 / 65.3 |
| `PP-OCRv5_mobile_det` | 4.8 MB | 0.6 | 75.2 / 52.5 |

The scores are the publisher's own, from the PP-OCRv6 model card: detection Hmean on its in-house benchmark, averaged over all categories and on the "Artistic" category. They were not reproduced here.

`Detector.Model()` returns the loaded model's `Name` and `SHA256`, to record which model produced a result.

**Which to use.** Start with `PP-OCRv6_tiny_det`: it is the fastest and it passed every test here. `PP-OCRv6_small_det` scores higher with its publisher and takes over twice as long. `PP-OCRv5_mobile_det` is the generation before and is weaker away from the default size (see Limits). Stylised broadcast graphics are the case that matters and the one not measured here, so try the models on your own frames before settling.

## Time

One detection on one thread of an Apple M1 Pro, ONNX Runtime 1.27:

| Picture, `LongEdge` | PP-OCRv6_tiny | PP-OCRv6_small | PP-OCRv5_mobile |
|---|---|---|---|
| 960 × 540, 960 | 104 ms | 236 ms | 137 ms |
| 1920 × 1080, 960 | 102 ms | 225 ms | 134 ms |
| 1920 × 1080, 1920 | 416 ms | 914 ms | 535 ms |

Nearly all of it is the model. Scaling the picture takes about 3 ms and turning the model's output into lines about 0.5 ms, at 960.

## Repeatability

- **Same machine, same `Config`, same picture:** the same lines, to the bit. Tests hold this for a second call, a second detector, packed RGB against an `image.Image`, and a picture cut out of a larger one.
- **The thread cap is part of the configuration.** Another cap adds the same numbers in another order: in tests the boxes were the same and scores differed in the seventh decimal place. The default of 0 depends on the machine's cores, so set `IntraOpThreads` when results must repeat across machines.
- **The model runs on the CPU only.** No GPU provider is used.
- **Across CPU architectures** the picture the model is given is the same to the bit, since it is scaled with integer arithmetic. The model's output has not been compared across architectures: everything here ran on arm64.

## Several detectors

Two detectors share nothing that changes, so each can run on its own goroutine at the same time. Calls on one detector are also safe from several goroutines; they run one at a time. Each detector holds its own copy of the model in memory.

## How it works

The models are DB ("differentiable binarization") detectors: they output, for each pixel, the probability that it lies in the core of a text line.

1. **Scale.** The picture is scaled so its longer side is `LongEdge`, by bilinear interpolation in integer arithmetic. Each side is then extended to a multiple of 32 by repeating the last row and column.
2. **Model.** The model returns a probability for each pixel of that input.
3. **Regions.** Pixels above the model's threshold that touch, edge to edge or corner to corner, form a region.
4. **Rectangle.** Each region gets the smallest rotated rectangle around it. One under 3 pixels on its short side is dropped.
5. **Score.** The score is the mean probability inside that rectangle. A line under `MinScore` is dropped.
6. **Grow.** The model marks a shrunken core of each line, so the rectangle is pushed out on every side by its area × the model's ratio ÷ its perimeter.
7. **Map back.** The rectangle is scaled back to the picture's pixels.

The thresholds, ratio and region limit are the ones each model is published with (PaddleOCR's `DBPostProcess`). Four things differ from the publisher's own post-processing:

- **Shape is kept.** The publisher's code stretches the picture to a multiple of 32 on each side, by up to a few percent. Here the picture keeps its shape and is padded, so a rectangle in the model's input is a rectangle in the picture.
- **Pixel centres.** A probability belongs to the middle of its pixel, so positions are mapped back from there; the publisher's code maps from the pixel's corner, half a pixel up and left.
- **Holes.** A hole inside a region is not looked at as a region of its own.
- **Corners are not rounded** to whole pixels.

## Limits

- **Not tried on real footage.** Every measurement here is on drawn pictures: capital letters in a blocky face, over a soft backdrop or on a plate. How the models do on stylised broadcast graphics, outlined or shadowed type and small legal text is not known from this.
- **Boxes are approximate.** In the tests a box reached past the letters by up to 22 pixels, which was up to about half the letters' height. On the smallest text a box stopped up to 6 pixels short of the line's end, and `PP-OCRv5_mobile_det` stopped 18 pixels short on an upright line.
- **A plate can be boxed in place of its text.** `PP-OCRv6_small_det` at 960 returned the whole of a 330 × 100 plate for a 133 × 32 line on it. At 640 and 1920, and with the other two models, the same line was boxed correctly.
- **`PP-OCRv5_mobile_det` away from 960.** At 1920 it broke 64-pixel text into words and boxed a line sloping at -30 degrees as -23. At 640 it missed an upright line.
- **Large text can come back as words.** A model sees a wide gap between large words as the end of a line.
- **No GPU.**

## Where the models come from

| Model | Source | Revision | SHA-256 |
|---|---|---|---|
| `PP-OCRv6_tiny_det` | `huggingface.co/PaddlePaddle/PP-OCRv6_tiny_det_onnx` | `2ba1506c0380b8f0b03dd142459aac66d4421f6c` | `193bab7a04fca699a6c82e6abb5b81bdb28177f0abd4062552b04908dafb19f8` |
| `PP-OCRv6_small_det` | `huggingface.co/PaddlePaddle/PP-OCRv6_small_det_onnx` | `28fe5895c24fd108c19eb3e8479f4ab385fbfc62` | `d73e0058b7a8086bbd57f3d10b8bcd4ff95363f67e06e2762b5e814fe9c9410e` |
| `PP-OCRv5_mobile_det` | `huggingface.co/PaddlePaddle/PP-OCRv5_mobile_det_onnx` | `e6f4fa85f00e168c862bc462aebca69eef9b3d3d` | `a431985659dc921974177a95adcfbb90fd9e51989a5e04d70d0b75f597b6e61d` |

Checked on 2026-12-19:

- **Licence of the weights.** Each repository's model card declares `license: apache-2.0`, and the repository holds the model file and its settings and nothing else. None has a LICENSE file of its own.
- **Training data.** The model cards name no training data and state no terms for it. We have found no statement from the publisher of what the PP-OCRv5 and PP-OCRv6 detection models were trained on.
- **What that leaves open.** The Apache licence covers the published weights. Whether the unnamed training data carries terms of its own cannot be told from what is published. If that matters for your use, it is a question for the publisher.
- **Nothing is bundled.** MediaMolder contains no model file. The script fetches each from its publisher, and the package runs only a file with one of these SHA-256 values.
