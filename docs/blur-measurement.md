# Measuring blur from Go

The [`blur`](../blur) package says how blurred a region of a picture is: a face, a person, any rectangle. The answer is a number from 0 (crisp) to 1 (blurred), and it means the same thing for a large region and a small one, a bright one and a dim one. Noise is estimated and taken out; that holds for sharp regions under heavy noise, and for blurred ones only while the noise is light or the region large (see [Noise](#noise)).

It is pure Go. It needs no model, no cgo and no build tag.

It is meant for comparing regions: which of the faces in this frame is the one in focus. It is a Go API only; there is no graph node or CLI command for it.

## Measure a region

```go
m, err := blur.Region(img, image.Rect(x0, y0, x1, y1))
switch err {
case nil:
	fmt.Println(m.Blurriness, m.Sharpness()) // Sharpness is 1 - Blurriness
case blur.ErrTooSmall, blur.ErrNoDetail:
	// The region has no measure. See "When a region has no measure".
default:
	// The call itself was wrong.
}
```

`img` is any `image.Image`. An `*image.RGBA`, which is what `Frame.ToRGBA` returns, is read straight from its pixel buffer and is the fastest by far.

For a picture held as packed 8-bit RGB, with no `image.Image` around it:

```go
m, err := blur.RegionRGB(rgb, width, height, rect)
```

`rgb` must hold exactly `width*height*3` bytes: rows top to bottom, no padding. Any other length is an error.

The rectangle is in the picture's own pixels and is clipped to the picture. Measure the picture as it was decoded, before any resize for a detector; a resize removes the fine detail the measure reads.

Both functions may be called from many goroutines at once.

## Faces

A face box includes background at its corners, and with a shallow depth of field the background is blurred whatever the face is. Measure the middle of the face instead. `Face.FeatureRect` returns it: the rectangle around the eyes, nose and mouth corners, widened by a quarter and kept inside the box.

```go
faces, _ := pipeline.AnalyzeImage(img)
for _, f := range faces {
	m, err := blur.Region(img, f.FeatureRect())
	// ...
}
```

The `face` package does this for you when asked. With `Options.MeasureBlur` set, each face is returned with its measure in `Blur`, and `BlurMeasured` says whether there is one:

```go
faces, _ := pipeline.AnalyzeImageOpts(img, face.Options{MeasureBlur: true})
for _, f := range faces {
	if f.BlurMeasured {
		fmt.Println(f.BBox, f.Blur.Blurriness)
	}
}
```

The measure is taken from `img` as you passed it, not from the smaller picture the detector works on, so pass the full-size frame. It adds about 0.26 ms for three faces in a 1920×1080 picture, and nothing when the option is off. `BlurMeasured` is false for a face too small to measure or with no detail in its middle; call `blur.Region` yourself, as above, to learn which.

On the faces the package is tested with, the feature region is about 70% of the face box's width. A face narrower than about 92 pixels then gives a region under the 64-pixel minimum, and has no measure.

For a box with no landmarks, such as a person, take the border off the box yourself before measuring it. What is left of a person box is mostly clothing, and how much detail clothing has differs from person to person; see [Limits](#limits).

## Reading the number

`Blurriness` is relative to the region. The same lens blur is a smaller part of a larger region and measures less; that is what makes a close-up and a face in the background comparable.

Measured on the package's two test pictures. The sharp and the sigma 1/42 rows cover eight region sizes from 64 to 354 pixels; the other rows are at 128 pixels:

| Region | Blurriness |
|---|---|
| Sharp | 0.05 to 0.08 |
| Gaussian blur, sigma 1/128 of the region's side | 0.07 to 0.09 |
| Sigma 1/64 of the side | 0.13 to 0.18 |
| Sigma 1/42 of the side | 0.24 to 0.31 |
| Sigma 1/32 of the side | 0.39 |
| Sigma 1/16 of the side | 0.66 to 0.88 |

The ranges hold across:

- **Size.** The same scene at 64, 70, 80, 100, 126, 127, 200 and 354 pixels stays inside the ranges above.
- **Brightness.** Without noise, half and a quarter of the brightness move the result by under 0.002. The one exception is the blurred low-detail picture at a quarter of the brightness, which falls under the detail floor at every size and is `ErrNoDetail`.

### Noise

Dimming a picture does not dim its noise, so what matters is the noise against the detail: a region at a quarter of the brightness with noise of 2 code values behaves as one at full brightness with noise of 8.

The table gives the furthest a result moved from its noise-free value over twenty draws of noise, at full brightness. Noise is a standard deviation in code values out of 255.

| Region | Noise 2 | Noise 4 | Noise 8 |
|---|---|---|---|
| Sharp, either picture, any size | 0.002 | 0.003 | 0.012 |
| Blurred (sigma 1/42), disc picture, 64 pixels | 0.005 | 0.020 | 0.12 |
| Blurred, disc picture, 70 to 100 pixels | 0.003 | 0.008 | 0.051 |
| Blurred, disc picture, 126 pixels and up | 0.001 | 0.003 | 0.013 |
| Blurred, low-detail picture, 64 to 70 pixels | 0.029 | 0.21 | 0.76 |
| Blurred, low-detail picture, 80 to 100 pixels | 0.010 | 0.035 | 0.21 |
| Blurred, low-detail picture, 126 to 200 pixels | 0.006 | 0.025 | 0.13 |
| Blurred, low-detail picture, 354 pixels | 0.002 | 0.004 | 0.012 |

A sharp region is steady under any of this. A blurred one has little fine detail left, so most of what is measured there is the noise that is then taken out, and the 5% or so by which the noise estimate is off decides the result. It scatters both ways: a blurred 64-pixel region of the low-detail picture, which reads about 0.24 clean, read anything from 0.10 to 1.00 at noise 8. Nothing in the result says when this has happened. `Measure.Noise` is the guide: at about 4, do not rely on a blurred reading from a region under about 80 pixels, and at about 8, from one under about 350.

The test pictures are synthetic: one of overlapping discs with edges at every scale, and one of a smooth gradient with a few features on it, as the middle of a face is. A drawn face, measured over the region the face detector's landmarks give, reads 0.11 to 0.12 sharp. **No threshold for "in focus" is given here**, because none has been set against real footage. Compare regions with each other, or set a threshold on your own material.

`Measure.Noise` is the noise the measure found and took out, as a standard deviation in 8-bit code values. On a region covered in fine detail it reports the detail; see [Limits](#limits).

## When a region has no measure

| Error | Meaning |
|---|---|
| `blur.ErrTooSmall` | The region, clipped to the picture, is under 64 pixels on its shorter side (`blur.MinSide`). A smaller region would have to be enlarged to be measured, and enlarging is itself a blur. |
| `blur.ErrNoDetail` | There is nothing in the region to be sharp or blurred: a flat area, a gentle ramp, or noise alone. |

Neither is a fault in the call. A region outside the picture, or an empty one, is `ErrTooSmall`.

A fault in the call is some other error: a nil picture, an `*image.RGBA` whose pixel buffer is too short for its rectangle, or an `rgb` buffer of the wrong length.

## How it works

The measure is the re-blur comparison of Crété-Roffet et al. (*The blur effect*, 2007), in energy form.

1. **Luma.** Full-range BT.601 from 8-bit R, G, B, kept at 256 times the code value so nothing is rounded away.
2. **A fixed grid.** The region is averaged down to a grid 64 cells on its shorter side, with the same cell size along the longer side. Each cell is the exact mean of the source area it covers. This is what takes size out of the measure.
3. **Two energies, per direction.** The mean squared difference between neighbouring cells, and between cells nine apart. A crisp edge puts its whole step into one neighbour difference; a blurred edge spreads it over several. Nine neighbour differences add up to one nine-apart difference, so the nine-apart energy is at most 81 times the neighbour energy, and reaches that only when the nine are alike.
4. **Noise.** Noise adds the same energy to both, which makes any region look sharp. Its variance is estimated from the quietest quarter of the grid's 8×8 blocks with Immerkær's Laplacian (1996), leaving out blocks that are crushed to black or blown out. What that variance adds to each energy follows exactly from the averaging in step 2, and is subtracted.
5. **The ratio.** Blurriness along a direction is the nine-apart energy over 81 times the neighbour energy. The result is the larger of the two directions. A direction with no detail of its own is left out; with none in either, the error is `ErrNoDetail`.

The published measure sums absolute differences and compares them pixel by pixel. That form cannot have noise taken out of it, and on a smooth region a little noise makes blurred read as sharp. In a prototype of it, noise of 2 code values was enough to make a blurred region of the feature picture score as its clean, sharp self.

The arithmetic is integer up to the final ratios, and the floating-point steps are written so that the compiler cannot fuse a multiply into an add. A result is the same to the bit on arm64 and amd64.

## Speed

Measured on an Apple M1 Pro, one thread, packed RGB input, no allocation per call:

| Region | Time |
|---|---|
| 64 × 64 | 0.03 ms |
| 126 × 126 | 0.06 ms |
| 200 × 200 | 0.10 ms |
| 354 × 354 | 0.22 ms |

The cost grows with the region's area. An `*image.RGBA` costs the same as packed RGB. `*image.NRGBA`, `*image.YCbCr` and `*image.Gray` are read a pixel at a time without allocating; in one timing a YCbCr picture took about 1.7 times as long as an RGBA one. Any other `image.Image` allocates once for every pixel of the region, 40,000 times for the 200 × 200 region, and took about four times as long.

## Limits

- **Not calibrated on real footage.** The figures above come from synthetic pictures with independent noise in every pixel. Compression artefacts and the noise of real cameras have not been measured.
- **Heavy noise scatters a blurred reading.** A small blurred region under heavy noise can read as nearly sharp or as fully blurred, and the result does not say so; see [Noise](#noise).
- **Mild blur on a large region is small.** A Gaussian blur with a sigma of 2 pixels moves a 64-pixel region from 0.05 to 0.39, and a 354-pixel region from 0.05 to 0.06 or 0.07.
- **Motion blur counts as blur.** The result is the blurrier of the two directions, so a sharp subject smeared by movement measures as blurred.
- **Fine detail everywhere is taken for noise.** Where every part of a region is busy, as with gravel or a knit, the noise estimate picks the detail up. `Noise` then reports it, and the region reads a little blurrier than it is. On the disc picture, which has edges in every block, sharp regions still read 0.05 to 0.08.
- **A ramp reads as blurred.** A smooth gradient steep enough to pass as detail cannot be told from a blurred edge. One of 200 code values across the region reads 0.99.
- **Different content is not strictly comparable.** The two test pictures agree within 0.07 up to a sigma of 1/32 of the side, and are 0.22 apart at 1/16.
- **8 bits.** A deeper picture is read at its top 8 bits.

## See also

- [Face Detection](face-detection-guide.md) — the `face` package, whose landmarks give `Face.FeatureRect`.
- [People, ball, and face detection from Go](detect-guide.md) — boxes for people and faces from one call.
- [Reading media from Go](go-media-api.md) — decoding a frame and getting its pixels.
