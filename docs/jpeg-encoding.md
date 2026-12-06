# JPEG encoding from Go

MediaMolder can encode a decoded picture as a JPEG in memory. Nothing is
written to disk, and no muxer or output is involved. Use it from a
[go_processor node](go-processor-nodes.md) or from any Go program that
imports MediaMolder, for example to send a still to a vision model.

## API

```go
import (
    "github.com/MediaMolder/MediaMolder/av"
    "github.com/MediaMolder/MediaMolder/jpegenc"
)

// A decoded frame, in any pixel format libswscale reads.
data, err := frame.EncodeJPEG(80)

// Pixels you already hold: 3 bytes each, rows packed with no padding.
data, err = jpegenc.EncodeRGB(rgb, width, height, 80)
data, err = jpegenc.EncodeBGR(bgr, width, height, 92)
```

| Function | Input |
| --- | --- |
| `(*av.Frame).EncodeJPEG(quality)` | A frame. It is converted with `ToBGR24`, then encoded. |
| `jpegenc.EncodeRGB(pix, width, height, quality)` | Packed 8-bit R, G, B. |
| `jpegenc.EncodeBGR(pix, width, height, quality)` | Packed 8-bit B, G, R: the order of `ToBGR24` and of OpenCV images. |
| `jpegenc.Engine()` | Returns the encoder the program was built with. |

- `quality` runs from 1 to 100 on libjpeg's scale. A value outside that
  range is an error.
- `len(pix)` must be `width × height × 3`. Width and height run from 1 to
  65,535, the limit of the format.
- The output is a baseline JPEG with 4:2:0 chroma subsampling and the
  standard Huffman tables. libjpeg-turbo also writes a JFIF header;
  `image/jpeg` does not.
- The functions are safe to call from several goroutines at once.

To encode a scaled picture, scale the frame first (a `scale` filter node, or
`av.Scaler`; see [Reading media from Go](go-media-api.md#scale-and-convert))
and then encode it. `jpegenc` imports neither FFmpeg nor the
`av` package, so a program can use it alone.

## Two engines

The engine is chosen when the program is built.

| Build | Engine | `jpegenc.Engine()` |
| --- | --- | --- |
| `-tags with_turbojpeg` | [libjpeg-turbo](https://libjpeg-turbo.org) | `libjpeg-turbo` |
| default | Go's `image/jpeg` | `image/jpeg` |

**libjpeg-turbo** is the reference implementation of JPEG and the encoder
most software uses, OpenCV's `cv2.imencode` included. MediaMolder calls it
with the settings OpenCV uses: 4:2:0, baseline tables, the accurate integer
DCT. The result is the bytes
`cv2.imencode(".jpg", image, [cv2.IMWRITE_JPEG_QUALITY, quality])` returns
for the same pixels. Use this engine when the JPEG must equal what a Python
program produced, and when speed matters: on an Apple M1 Pro it encodes a
640 × 360 picture in 0.6 ms, against 4.4 ms for `image/jpeg`.

**`image/jpeg`** needs no C library, so the default build gains no
dependency. It uses the same quality scale and the same subsampling. Its
colour conversion and chroma averaging round differently, so its output
decodes to slightly different pixels and is a different size.

A program that depends on one engine should check `jpegenc.Engine()` when it
starts.

## Building with libjpeg-turbo

Install the library's development files, then add the tag:

```bash
# Debian, Ubuntu
sudo apt-get install -y pkg-config libturbojpeg0-dev
# macOS
brew install jpeg-turbo

go build -tags with_turbojpeg ./...
```

cgo finds the library through `pkg-config` as `libturbojpeg`. The tag
combines with the others, for example `-tags ffstatic,with_turbojpeg`.

## How it is checked

`jpegenc/testdata/gen_reference.py` builds ten test images, encodes each
with `cv2.imencode` at seven qualities, and records a SHA-256 of every
result. `TestMatchesOpenCV`, which runs under `with_turbojpeg`, builds the
same images in Go and compares the bytes for both `EncodeBGR` and
`EncodeRGB`.

- The recorded results are the same from OpenCV 5.0.0 and 5.1.0, on x86-64
  and on AArch64 (four builds, each with its bundled libjpeg-turbo 3.1.2).
- MediaMolder matches all 70 with libjpeg-turbo 3.1.4 on AArch64.
- CI runs the test against the libjpeg-turbo that Ubuntu 24.04 packages.

To check another OpenCV build, run the script there and compare its output
with `jpegenc/testdata/cv2_reference.json`.

## Limits

- Only 8-bit, 3-channel input. No grey, CMYK or 12-bit JPEG.
- No progressive or arithmetic coding, no restart markers, and no EXIF or
  ICC data.
- 4:2:0 only. `cv2.imencode` uses another subsampling when
  `IMWRITE_JPEG_SAMPLING_FACTOR` is given or when luma and chroma qualities
  differ; those cases are not reproduced.
- `(*av.Frame).EncodeJPEG` converts YUV to BGR with libswscale's bilinear
  scaler and its default matrix, BT.601, whatever the frame's colour space.
  For a BT.709 source, or to control the conversion, convert the frame with
  `av.Scaler` to `rgb24` and call `jpegenc.EncodeRGB` on the result.

## Licence

libjpeg-turbo is under the IJG licence and the Modified (3-clause) BSD
licence, both permissive. A build with `with_turbojpeg` links it; see
[LICENSING.md](../LICENSING.md).
