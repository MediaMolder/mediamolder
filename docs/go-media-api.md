# Reading media from Go

The `av` package is MediaMolder's Go binding to FFmpeg's libraries. A Go
program can use it directly to open a file, decode it, and read pictures and
audio samples, without building a graph. The same calls work on the frame a
[go_processor node](go-processor-nodes.md) receives.

This guide covers the reading side: streams, frames, pixel formats, scaling
and audio samples. It says where a call gives a different result from the
`ffmpeg` program, so that you can match the program when you need to.

```go
import "github.com/MediaMolder/MediaMolder/av"
```

## Contents

- [Graph or direct calls](#graph-or-direct-calls)
- [Open a file and read its streams](#open-a-file-and-read-its-streams)
- [Choose the audio stream the ffmpeg program chooses](#choose-the-audio-stream-the-ffmpeg-program-chooses)
- [Decode](#decode)
- [A frame's properties](#a-frames-properties)
- [Pixel formats](#pixel-formats)
- [Read a picture's bytes](#read-a-pictures-bytes)
- [Scale and convert](#scale-and-convert)
- [Audio samples](#audio-samples)
- [Differences from the ffmpeg program](#differences-from-the-ffmpeg-program)
- [Resources](#resources)

## Graph or direct calls

| You want | Use |
| --- | --- |
| Filters, encoders, outputs, several inputs, seeking with `ss` and `t`, metrics | A graph: `job.NewPipeline` and `Run`, with your code in a `go_processor` node. See [Go Processor Nodes](go-processor-nodes.md). |
| One file, read front to back, with full control of the loop | The `av` calls below. |

The frame accessors in this guide (`Color`, `Plane`, `SamplePlane`,
`Interlaced` and the rest) are the same in both.

## Open a file and read its streams

```go
input, err := av.OpenInput("clip.mp4", nil)
if err != nil {
    return err
}
defer input.Close()

if d := input.Duration(); d != av.NoPTSValue {
    fmt.Printf("duration %.6f s\n", float64(d)/1e6)
}

streams, err := input.AllStreams()
if err != nil {
    return err
}
for _, s := range streams {
    isDefault := s.Disposition&av.DispositionDefault != 0
    fmt.Printf("stream %d: %s, default=%v\n", s.Index, s.Type, isDefault)
}
```

- **`Duration`** is the container's duration in microseconds
  (`AV_TIME_BASE` units), the value `ffprobe -show_format` prints. It is
  `av.NoPTSValue` when the container gives none. It can differ from a
  stream's own `StreamInfo.Duration`, which is in that stream's time base.
- **`StartTime`** is the container's start time in the same units.
- **`StreamInfo`** describes one stream: its type, codec, size, pixel or
  sample format, frame rate, time base, colour fields, bit depth and
  rotation.
- **`StreamInfo.ChannelLayout`** is the name of an audio stream's channel
  layout, as libavutil spells it (`stereo`, `5.1(side)`), or `6 channels`
  when the stream gives only a count. It comes from the stream's
  parameters; a decoded frame's own is `frame.ChannelLayout()`. See
  [Channel layouts](#channel-layouts).
- **`StreamInfo.Disposition`** holds the stream's `AV_DISPOSITION_*` flags.
  Test a flag with `&`:

| Constant | The stream is |
| --- | --- |
| `av.DispositionDefault` | The one a player picks when nothing else says |
| `av.DispositionDub`, `av.DispositionOriginal` | A dubbed track, or the original-language one |
| `av.DispositionComment`, `av.DispositionDescriptions` | A commentary, or a description for accessibility |
| `av.DispositionHearingImpaired`, `av.DispositionVisualImpaired` | For hearing-impaired or visually impaired viewers |
| `av.DispositionForced` | Subtitles that should always be shown |
| `av.DispositionAttachedPic` | Cover art carried as a video stream, not video |
| `av.DispositionStillImage` | A still image |

The other flags (`Lyrics`, `Karaoke`, `CleanEffects`, `TimedThumbnails`,
`NonDiegetic`, `Captions`, `Metadata`, `Dependent`) follow the same naming.

When you pick "the" video stream yourself, skip a stream with
`DispositionAttachedPic`: it holds one picture.

## Choose the audio stream the ffmpeg program chooses

A file can hold several audio streams. With no `-map` option, the `ffmpeg`
program picks one by a score, and `AutoAudioStream` returns the same stream:

```go
audio, ok := input.AutoAudioStream()
if !ok {
    // The file has no audio stream to read.
}
```

The score is a port of `map_auto_audio` in FFmpeg's
`fftools/ffmpeg_mux_init.c`. Each audio stream scores:

- its channel count,
- plus 5,000,000 if it has the default disposition,
- plus 100,000,000 if the demuxer has seen packets for it.

The highest score wins, and the first stream wins a tie. So the default
stream is taken before a stream with more channels: for a mono default
stream followed by a stereo stream, the answer is the mono one.

- The result is an index among all the file's streams, the number in
  `StreamInfo.Index`. An edge in a graph names an audio stream by its number
  among the audio streams (`in0:a:1`), so count the audio streams before it
  to convert.
- Not ported: the program skips a stream the user discarded, and with
  several input files it compares the best stream of each.

## Decode

One packet can give no frame, one frame, or several, so read frames until
the decoder asks for more input.

```go
dec, err := av.OpenDecoder(input, video) // video is a stream index
if err != nil {
    return err
}
defer dec.Close()

pkt, _ := av.AllocPacket()
defer pkt.Close()
frame, _ := av.AllocFrame()
defer frame.Close()

drain := func() error {
    for {
        if err := dec.ReceiveFrame(frame); err != nil {
            if av.IsEAgain(err) || av.IsEOF(err) {
                return nil // the decoder wants another packet, or is empty
            }
            return err
        }
        err := use(frame)
        frame.Unref()
        if err != nil {
            return err
        }
    }
}

for {
    pkt.Unref()
    if err := input.ReadPacket(pkt); err != nil {
        if av.IsEOF(err) {
            break
        }
        return err
    }
    if pkt.StreamIndex() != video {
        continue
    }
    if err := dec.SendPacket(pkt); err != nil {
        return err
    }
    if err := drain(); err != nil {
        return err
    }
}

// End of file: tell the decoder, then take the frames it still holds.
dec.Flush()
if err := drain(); err != nil {
    return err
}
```

A frame's time is `frame.BestEffortTimestamp()`, in the stream's time base
(`StreamInfo.TimeBase`, a numerator and a denominator). Multiply to get
seconds.

## A frame's properties

| Call | Returns |
| --- | --- |
| `Width()`, `Height()`, `PixFmt()` | Size and `AVPixelFormat` value |
| `BestEffortTimestamp()`, `PTS()`, `Duration()` | Times, in the stream's time base |
| `IsKeyFrame()`, `PictType()` | Key frame flag and picture type |
| `Interlaced()`, `TopFieldFirst()` | The field flags the decoder set |
| `Color()` | The frame's colour description, a `FrameColor` |

`FrameColor` has five fields, each FFmpeg's enum value: `Range`,
`Primaries`, `Transfer`, `Space` and `ChromaLocation`. They are the same
numbers `StreamInfo.ColorRange`, `ColorPrimaries`, `ColorTransfer`,
`ColorSpace` and `ChromaLocation` hold for the stream.

- **A frame can differ from its stream.** The decoder writes these fields
  from the bitstream for each frame.
- **Two values compare with `==`.** Use that to check that a source does not
  change colour partway:

```go
first := frame.Color()
// ... on each later frame:
if frame.Color() != first {
    return fmt.Errorf("colour description changed")
}
```

- **`SetColor` changes how a frame is read, not its pixels.** Use it on a
  frame you built with `av.NewVideoFrame`, so that a scaler converts it with
  the right matrix and range.
- **Names for logs.** `av.ColorRangeName`, `av.ColorPrimariesName`,
  `av.ColorTransferName`, `av.ColorSpaceName` and `av.ChromaLocationName`
  return FFmpeg's names (`"tv"`, `"bt709"`, `"left"`), and `""` for an
  unspecified value.

## Pixel formats

`PixFmt()` returns a number. `av.PixFmtName` and `av.PixFmtByName` convert
between the number and FFmpeg's name. `av.DescribePixFmt` says what the
format is:

```go
info, ok := av.DescribePixFmt(frame.PixFmt())
if !ok {
    // Not a pixel format this FFmpeg build knows.
}
```

| Field | Meaning | `yuv420p` | `nv12` | `rgb24` |
| --- | --- | --- | --- | --- |
| `Name` | FFmpeg's name | `yuv420p` | `nv12` | `rgb24` |
| `Components` | Colour components, alpha included | 3 | 3 | 3 |
| `Planes` | Separate buffers | 3 | 2 | 1 |
| `Depth` | Bits of the first component | 8 | 8 | 8 |
| `ComponentDepth` | Bits of each component | 8, 8, 8 | 8, 8, 8 | 8, 8, 8 |
| `Log2ChromaW`, `Log2ChromaH` | Chroma subsampling shifts | 1, 1 | 1, 1 | 0, 0 |
| `Planar` | A component has a plane to itself | true | true | false |
| `RGB` | The components are R, G, B | false | false | true |

The other flags are `Alpha`, `BigEndian`, `Palette`, `Bitstream`, `HWAccel`,
`Bayer`, `Float` and `XYZ`.

- **Chroma shifts.** 1 and 1 is 4:2:0, 1 and 0 is 4:2:2, 0 and 0 is 4:4:4.
- **There is no YUV flag,** because libavutil has none. Build the test you
  need from the fields. Fully planar YUV, for example:

```go
planarYUV := !info.RGB && !info.XYZ && !info.Bayer && !info.Palette &&
    !info.HWAccel && info.Components >= 3 && info.Planes == info.Components
```

- **Semi-planar formats** such as `nv12` have the `Planar` flag with fewer
  planes than components.
- **`pal8`** is described by its index: one component and one plane, with
  `Palette` set.
- **A hardware format** such as `vaapi` has `HWAccel` set and no components.

## Read a picture's bytes

```go
for i := 0; i < frame.NumPlanes(); i++ {
    data := frame.Plane(i)     // the plane's bytes, in the frame's memory
    stride := frame.Linesize(i) // bytes from one row to the next
    for y := 0; y < frame.PlaneHeight(i); y++ {
        row := data[y*stride : y*stride+frame.PlaneWidth(i)]
        _ = row
    }
}
```

- `Linesize` can be larger than the row's pixels: rows are padded. Always
  step by `Linesize`.
- `PlaneWidth` counts samples. Multiply by the bytes per sample for a format
  deeper than 8 bits or with several components in one plane (`rgb24` has 3
  bytes a pixel).
- The slice aliases the frame. It is invalid after the frame is closed or
  unreferenced, so copy what you keep.

### Luma and grid sums of a BGR picture

`av.BGR24LumaGrid` reads a packed BGR24 picture, such as `ToBGR24Into`
returns, once, and gives its 8-bit luma plane and the sums of B, G and R
over each cell of a grid laid over it. A mean colour per cell, a thumbnail,
or the picture's mean chroma all follow from the sums.

```go
bgr, err := frame.ToBGR24Into(buf)
if err != nil {
    return err
}
w, h := frame.Width(), frame.Height()
luma := make([]byte, w*h)
sums := make([]uint64, 32*18*3) // B, G, R for each of 32×18 cells
if err := av.BGR24LumaGrid(luma, bgr, w, h, 32, 18, sums); err != nil {
    return err
}
```

- Luma is `(77 R + 150 G + 29 B + 128) >> 8`, the full-range BT.601
  weights, one byte a pixel with no row padding.
- Cell `(cx, cy)` covers columns `cx*w/32` up to `(cx+1)*w/32` and the rows
  `y` with `y*18/h == cy`; its three sums are at `sums[(cy*32+cx)*3:]`.
- It takes sixteen pixels at a time (NEON on arm64, SSSE3 on x86-64 when
  the CPU has it) and gives the same whole numbers on every CPU: about
  0.45 ms for a 1080p picture on an Apple M1 Pro.

## Scale and convert

`av.Scaler` resizes a frame, converts its pixel format, or both, with
libswscale.

```go
scaler, err := av.NewScaler(av.ScalerOptions{
    Width:  640,
    Height: 360,
    PixFmt: av.PixFmtByName("rgb24"),
    Flags:  "bicubic",
})
if err != nil {
    return err
}
defer scaler.Close()

out, err := scaler.Scale(frame)
if err != nil {
    return err
}
defer out.Close()
rgb := out.Plane(0) // out.Linesize(0) bytes a row
```

| Option | Meaning |
| --- | --- |
| `Width`, `Height` | Destination size. Zero for either keeps the source's size. |
| `PixFmt` | Destination format. A negative value keeps the source's. |
| `Flags` | `bilinear`, `bicubic` (the default), `lanczos`, `spline`, `area` or `neighbor` |
| `BitExact` | Adds libswscale's bit-exact and accurate-rounding flags |
| `Interlace` | How a frame flagged interlaced is scaled; see below |

- **Colour.** The scaler converts with the frame's own colour range, matrix,
  primaries, transfer and chroma location, and the result carries them.
- **Other properties.** The result has the source's timestamps, field flags
  and side data, and no crop.
- **One scaler for a run.** A scaler rebuilds its internal state when the
  source's size, format or colour changes, so it can be reused across
  frames. `ReinitCount` reports how often that happened.

### Interlaced frames

`ScalerOptions.Interlace` is the `interl` option of FFmpeg's `scale` filter.

| Value | Filter option | A frame is scaled |
| --- | --- | --- |
| `av.InterlaceOff` (the zero value) | `interl=0`, the filter's default | As one picture, whatever its flag says |
| `av.InterlaceAuto` | `interl=-1` | Field by field if it is flagged interlaced |
| `av.InterlaceOn` | `interl=1` | Field by field, always |

- The default matches the `ffmpeg` program: an interlaced frame is scaled as
  one picture, and the result is still flagged interlaced.
- Scaling as one picture blends the two fields when the height changes. To
  keep the fields apart, use `InterlaceAuto`.
- `Scale` does not change the source frame.
- To treat interlaced video differently, test `frame.Interlaced()` yourself;
  `Scale` does not report it.

## Audio samples

Decode an audio stream with the loop in [Decode](#decode). To get the
samples in the rate, format and channel count you want, use `av.Resampler`.
This example makes 16 kHz mono 16-bit samples, the ones
`ffmpeg -ac 1 -ar 16000 -f s16le` writes:

```go
s16 := av.SampleFormatFromName("s16")

// Create the resampler from the first decoded frame.
opts := av.ResamplerOptions{
    InSampleRate:    frame.SampleRate(),
    InSampleFmt:     frame.SampleFmt(),
    InChannelLayout: frame.ChannelLayout(), // the stream's own layout
    OutSampleRate:   16000,
    OutSampleFmt:    s16,
    OutChannels:     1,
}
if di, ok := frame.DownmixInfo(); ok {
    opts.MixLevels = di.MixLevels() // the stream's own mix levels
}
resampler, err := av.NewResampler(opts)
if err != nil {
    return err
}
defer resampler.Close()

// For each decoded frame:
out, err := av.AllocFrame()
if err != nil {
    return err
}
defer out.Close()
out.SetAudioParams(s16, 1, 16000) // required before ConvertFrame
if err := resampler.ConvertFrame(out, frame); err != nil {
    return err
}
raw := out.SamplePlane(0)
for i := 0; i+1 < len(raw); i += 2 {
    samples = append(samples, int16(binary.NativeEndian.Uint16(raw[i:])))
}
```

At the end of the stream the resampler still holds samples. Call
`resampler.Flush(out)` on a frame prepared the same way, and repeat while it
returns no error and `out.NbSamples()` is above zero.

### `SamplePlane`

`frame.SamplePlane(i)` returns the bytes of one plane of an audio frame, in
any sample format.

| Format | Planes | `SamplePlane(i)` holds |
| --- | --- | --- |
| Planar (`fltp`, `s16p`, ...) | One for each channel | Channel `i`: `NbSamples()` samples |
| Packed (`s16`, `flt`, ...) | One | Plane 0: every channel interleaved, `NbSamples() × Channels()` samples |

- `av.BytesPerSample(frame.SampleFmt())` is the size of one sample, and
  `av.SampleFmtIsPlanar` says which row of the table applies.
- Samples are in the machine's byte order.
- It returns nil for a plane the frame does not have, and for a frame with
  no samples.
- The slice aliases the frame, as `Plane` does.
- `SamplePlaneF32(ch)` is a shortcut for planar float frames only: it
  returns the channel as `[]float32`.

### Channel layouts

A channel count does not say which channels a stream has. Three channels
can be `2.1` (left, right, LFE) or `3.0` (left, right, centre), and six can
be `5.1` or `5.1(side)`. libswresample mixes by layout, so name it:

| Option | Meaning |
| --- | --- |
| `InChannelLayout`, `OutChannelLayout` | A layout name as libavutil spells it: `stereo`, `3.0`, `5.1(side)`, `FL+FR+LFE`. |
| `InChannels`, `OutChannels` | A channel count. Used alone, it means FFmpeg's default layout for that count. |

- **Give the input layout from the frame:** `frame.ChannelLayout()` returns
  the name. This is what the `ffmpeg` program mixes from.
- **A count alone can mix the wrong channels.** The default for 3 channels
  is `2.1`, whose third channel is LFE and is left out of a stereo mix. A
  `3.0` stream read that way loses its centre channel.
- **A frame in another layout is an error.** A `5.1(side)` frame is refused
  by a resampler set up for 6 channels, which is `5.1`.
- **A frame with a bare channel count is accepted.** PCM decoders often
  give frames with no named layout; `ChannelLayout()` then reads
  `"3 channels"`. Such a frame is read in the resampler's input layout when
  the count matches. With `InChannelLayout: frame.ChannelLayout()` that is
  the default for the count, which is also what the `ffmpeg` program
  guesses.
- **If you give a name and a count, they must agree.** With a name, the
  count can be left 0.
- **Output frames.** `out.SetAudioParams` labels the frame with the default
  layout for its count. For any other output layout, also call
  `out.SetChannelLayout(name)` before `ConvertFrame`.

Checked against an `ffmpeg` 8.1 program on 16-bit PCM in `3.0`, in
`5.1(side)` and with no layout: with the frame's layout name, 16 kHz stereo
and mono output is byte-identical to `-ac 2` and `-ac 1`.

**Encoders.** `av.EncoderOptions.ChannelLayout` opens an encoder in a named
layout; without it the layout is the default for `Channels`.
`av.EncoderChannelLayouts(name)` lists the layouts an encoder accepts, in
its own order (nil when it takes any), and `av.ChannelLayoutChannels(name)`
gives a layout name's channel count. An encoder with a fixed frame size
reports it as `EncoderContext.FrameSize()`; `FilterGraph.SetOutputFrameSize`
makes a filter graph give frames of that size.

### Mix levels from the stream

When the output has fewer channels, libswresample mixes the centre and
surround channels into left and right at 1/√2 and leaves LFE out. An AC-3
or E-AC-3 stream carries its own levels, and its decoder puts them on every
frame with more than two channels as downmix information. The `ffmpeg`
program has mixed with those since FFmpeg 8.0, so default levels give other
samples than `ffmpeg -ac 2` or `-ac 1` for such a stream.

| Call | Gives |
| --- | --- |
| `frame.DownmixInfo()` | The frame's `DownmixInfo` and whether it has one: the preferred downmix type, centre and surround levels for a plain and for an Lt/Rt downmix, and the LFE level. |
| `DownmixInfo.MixLevels()` | The `MixLevels` FFmpeg's `aresample` filter uses for it, for `ResamplerOptions.MixLevels`. |
| `frame.SetDownmixInfo(d)` | Puts downmix information on a frame. |

- **`ResamplerOptions.MixLevels` is a pointer.** nil keeps libswresample's
  levels. Zero is a real level: a stream can ask for its surround channels
  to be left out.
- **Lt/Rt and Pro Logic II.** A stream that asks for one of these gets its
  Lt/Rt levels and a matrix encoding, which mixes the surround channels
  into both sides, out of phase on the left. Any other stream gets its
  plain levels.
- **The levels are fixed when the resampler is made.** `DownmixInfo`
  compares with `==`. If a later frame's differs, flush the resampler and
  make a new one; the program sets its filters up again.
- **Most frames carry none.** AAC, MP3, PCM and two-channel AC-3 frames
  have no downmix information, and `MixLevels` stays nil.

Checked against an `ffmpeg` 8.1 program on AC-3 and E-AC-3 in `5.1(side)`
with default levels, with other levels, and asking for Lo/Ro, Lt/Rt and
Pro Logic II downmixes: with the frame's levels, 16 kHz stereo and mono
output is byte-identical to `-ac 2` and `-ac 1`. With default levels it
differs on every one of those clips.

**In a filter graph.** A graph run by MediaMolder does this itself: a
filter that mixes a stream down uses the stream's levels. An
`av.FilterGraph` you make yourself takes them at setup, because a filter
reads them from its input link and not from the frames:

| Call | Does |
| --- | --- |
| `AudioFilterGraphConfig.DownmixInfo`, `FilterPadConfig.DownmixInfo` | Give an audio input the downmix information of the frames it will be fed. nil is none. |
| `fg.SyncDownmixInfoAt(i, frame)` | Before pushing `frame` to input `i`: sets the graph up again if the frame's information is not what the input has, and reports whether it did. |
| `fg.SyncDownmixInfo(frames)` | The same for the first frame of several inputs in one step. |
| `fg.OutputDownmixInfo(i)`, `fg.StampDownmixInfo(i, frame)` | The information the graph says an output carries, and a call that puts it on a pulled frame that has none. |

- **Call the sync before every push of an audio frame.** It does nothing
  when the frame's information is what the input already has.
- **Setting the graph up again starts its filters afresh.** Frames it still
  held are dropped, so pull what is ready first, and for a graph with
  several inputs sync all first frames before pushing any. Commands sent
  with `SendCommand` are sent again. The `ffmpeg` program sets its filters
  up again in the same way.
- **Some filters make frames without their input's properties.** `amix` is
  one. `StampDownmixInfo` keeps the information on the stream for the next
  graph.

### Downmix to float

For float output, set `RematrixMaxval: 1.0` to get the downmix levels the
`ffmpeg` program uses; see the comment on `ResamplerOptions`.

## Differences from the ffmpeg program

| Call | Difference | To match the program |
| --- | --- | --- |
| `av.Scaler` on 4:2:0 video | It uses the frame's chroma location. The program's `scale` filter replaces it with its `in_chroma_loc` option, which is unspecified by default. | Clear the chroma location on a reference to the frame before scaling; see below. |
| `Frame.ToRGBA`, `Frame.ToBGR24`, `Frame.ToBGR24Into`, `Frame.EncodeJPEG` | They convert with libswscale's default matrix, BT.601, whatever the frame's colour space. | Convert with `av.Scaler`, which uses the frame's colour fields. |
| `av.Resampler` | It uses libswresample's default mix levels unless given others. The program, from FFmpeg 8.0, mixes an AC-3 or E-AC-3 stream with the levels the stream carries. | Set `MixLevels` from the frame; see [Mix levels from the stream](#mix-levels-from-the-stream). |
| `AutoAudioStream` | It looks at one file. | Compare the files yourself when there are several. |

The scaler's own result is byte-identical to the program's
`scale=W:H:in_chroma_loc=left` for a frame sited left, which is what H.264
normally carries. To get the bytes of the program's plain `scale=W:H`
instead:

```go
ref, err := frame.Clone() // shares the pixels; only the properties are separate
if err != nil {
    return err
}
defer ref.Close()
c := ref.Color()
c.ChromaLocation = 0 // unspecified, as the scale filter sets it
ref.SetColor(c)
out, err := scaler.Scale(ref)
```

Both statements were checked against an `ffmpeg` 8.1 program on H.264
4:2:0 video scaled to `rgb24` with `bicubic`.

## Resources

Every object made by an `Open`, `New` or `Alloc` call holds C memory. Close
each one: `input.Close()`, `dec.Close()`, `scaler.Close()`,
`resampler.Close()`, `frame.Close()`, `pkt.Close()`. A frame returned by
`Scale` is yours to close. `frame.Unref()` and `pkt.Unref()` release the
data and keep the object for the next loop turn.

## See also

- [Go Processor Nodes](go-processor-nodes.md): run your code inside a graph.
- [JPEG encoding from Go](jpeg-encoding.md): encode a picture in memory.
- [People, ball, and face detection from Go](detect-guide.md).
