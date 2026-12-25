# Motion vectors and camera motion

A video decoder already knows how every block of a predicted frame moved:
the encoder searched for it and wrote the answer into the stream. MediaMolder
can hand those vectors to your code, each labelled with the frame it points
at, and fit the camera's pan, zoom and roll from them. Nothing is searched
again. On the stream measured [below](#what-the-export-costs), a 1080p
decode on one thread took 6% longer with the export on, and 13% longer
with the records read as well.

Two calls:

- `(*av.Frame).MotionVectors` returns one record per block of a decoded
  frame.
- `motion.Camera` takes the records of the frames you kept and returns the
  camera move across each span of frames those records cover.

This page covers both, and the FFmpeg patch the first one needs.

## It needs a patched FFmpeg

FFmpeg's own motion-vector export says only whether a vector points to the
past or the future (`AVMotionVector.source` is `-1` or `+1`). It cannot say
which frame. With several reference frames, or B-frames, that is not enough
to use the vector.

MediaMolder ships a patch to libavcodec that records the reference frame
while each block is decoded:
[`av/patches/ffmpeg-8.1-motion-ref.patch`](../av/patches/ffmpeg-8.1-motion-ref.patch).

| FFmpeg release | Patch file | Built and tested in CI |
|---|---|---|
| 8.1 | `ffmpeg-8.1-motion-ref.patch` | Yes: every job. |
| 8.1.2 | `ffmpeg-8.1-motion-ref.patch` | Yes: the `av`, `motion` and `job` tests. |
| 8.1.1, and anything else | none | No. |

The file is named for the release it was written against and serves the
later point releases in the table. **Do not apply it to a release that is
not in the table.** It changes the H.264, HEVC and MPEG decoders for every
decode, with the export on or off, and `patch` reporting no rejected hunk
does not show that the result decodes correctly.
`scripts/ci/motion-ref-patch.sh <version>` prints the file for a supported
release and fails for any other.

```sh
tar xf ffmpeg-8.1.2.tar.xz
cd ffmpeg-8.1.2
patch -p1 < /path/to/mediamolder/av/patches/ffmpeg-8.1-motion-ref.patch
./configure ...   # your usual options
make && make install
```

Then build MediaMolder against that FFmpeg as usual (see
[Build & Packaging](build-and-packaging.md)).

| The FFmpeg MediaMolder is linked with | `av.MotionVectorsSupported()` | `MotionVectors` on a predicted frame |
|---|---|---|
| 8.1 or 8.1.2 with the current patch | `true` | the records |
| 8.1 or 8.1.2 with an earlier copy of the patch | `false` | the records that copy exported: none for HEVC |
| any FFmpeg without it (Homebrew, a distro package) | `false` | `av.ErrMotionRefUnavailable` |

**Check when your program starts.** A build against an unpatched FFmpeg
links and runs, and without a check the absence shows only on the first
predicted frame of the first job that asks for vectors.
`av.MotionVectorsSupported()` asks the linked libavcodec and decodes
nothing:

```go
if !av.MotionVectorsSupported() {
    log.Fatal("this FFmpeg was built without the motion-vector patch")
}
```

`av.MotionRefRevision()` returns the revision of the export the library
carries, or 0. The patch registers it as a named constant on the H.264
decoder, and MediaMolder looks it up by name, so nothing fails to link
when it is not there. A libavcodec built without the H.264 decoder reports
0 even with the patch.

MediaMolder does not apply the patch for you: `make build`, `make
build-static` and `go test` link whatever FFmpeg they find. CI applies it to
the FFmpeg it builds. A release outside the table above needs the patch
rebased and tested on it, and then ships as its own file if it differs.

When the patch file changes, rebuild FFmpeg with it. A library built from an
earlier copy still works, but it reports what that copy exported: before
parts smaller than 8×8 were added, a split 8×8 block came out as one 8×8
record with the vector of its top-left 4×4, and nothing in the record says
so. A copy from before HEVC was added returns nothing for an HEVC frame, and
no error. `av.MotionVectorsSupported()` is false for such a library, and
`av.MotionRefRevision()` says which it is: 3 exports HEVC, 2 does not.

The patched library attaches these records **in place of** FFmpeg's
`AVMotionVector` array, for every codec. A filter that reads motion vectors
(`codecview`, for one) therefore draws none while the export is on, and
MediaMolder removes the records from a frame before it enters a filter
graph. Your code still sees them on the frame it holds.

## Turning the export on

It is off by default, and a decode that leaves it off does no extra work.

In Go:

```go
dec, err := av.OpenDecoderWithOptions(input, streamIndex, av.DecoderOptions{
    ThreadCount:   av.ThreadsAuto,
    MotionVectors: true,
})
```

In a graph, per input:

```json
"inputs": [
  { "id": "in0", "url": "match.mp4", "motion_vectors": true,
    "streams": [{ "input_index": 0, "type": "video", "track": 0 }] }
]
```

A `go_processor` fed straight from that input then calls
`frame.MotionVectors()`. A processor placed after a filter does not see the
records: filters produce new frames.

## The records

```go
mv, err := frame.MotionVectors()
for _, v := range mv.Vectors {
    // v.X, v.Y, v.W, v.H   the block, in the coded picture
    // v.DX, v.DY, v.Scale  where it came from: centre + (DX, DY) / Scale
    // v.RefPTS             the PTS of the frame it came from
    // v.Kind               coded, skipped, direct, or intra
    // v.RefField           whole frame, top field, or bottom field
}
```

| Field | Meaning |
|---|---|
| `X`, `Y`, `W`, `H` | The block. `X`, `Y` is its top-left corner. Blocks are 16×16, 16×8, 8×16 or 8×8, and in H.264 also 8×4, 4×8 and 4×4. An HEVC block is a prediction unit: see [HEVC](#hevc). |
| `DX`, `DY`, `Scale` | The displacement from this block's centre to the matching block's centre in the reference, in units of 1/`Scale` pixel. `Scale` is 4 for H.264 and HEVC. |
| `RefPTS` | The presentation timestamp of the reference frame, in the same time base as `frame.PTS()`. |
| `Kind` | `BlockCoded`: the stream carried this vector. `BlockSkipped`, `BlockDirect`: the decoder inferred it. `BlockIntra`: the block was not predicted, and has no vector. |
| `RefField` | `FieldFrame` for progressive prediction. `FieldTop` / `FieldBottom` for interlaced prediction. |
| `RefOffset`, `RefKnown` | Filled in by `motion.Camera`, below. |

A block predicted from two frames gives two records, one per reference.

An H.264 8×8 block that the stream splits into 8×4, 4×8 or 4×4 parts gives
one record per part, each with its own vector. The parts of one 8×8 block
share its reference: H.264 chooses the reference per 8×8. This includes a
direct 8×8 block of a B-frame in a stream that does not infer direct
vectors per 8×8, which holds four 4×4 vectors.

**Field-predicted blocks.** The `DY` of a record whose `RefField` is not
`FieldFrame` is not on one scale. For H.264 and MPEG-2 the export keeps the
rule of FFmpeg's own export: in an interlaced macroblock, the vertical component of a 16×8 and
of an 8×16 block is doubled, and that of a 16×16 and of an 8×8 block is
left in field lines. The 8×4, 4×8 and 4×4 parts of an 8×8 block follow the
8×8 rule: field lines, not doubled. HEVC codes an interlaced source as one
picture a field, and a vector into such a picture is in that field's lines.
Use `RefField` to set these records aside, as `Camera` does.

### HEVC

HEVC has no macroblocks. A picture is cut into coding tree blocks of up to
64×64, each split into coding units of 8×8 to 64×64, and a predicted coding
unit is one, two or four **prediction units**. A record is one prediction
unit:

- **Size.** `W` and `H` are each 4, 8, 12, 16, 24, 32, 48 or 64, and never
  both 4. The smallest units are 8×4 and 4×8. A unit can be a quarter or
  three quarters of its coding unit, so 16×4, 16×12, 8×32 and 24×32 all
  occur.
- **Position.** `X` and `Y` are multiples of 4. There is no 16-pixel grid
  to index by: use the rectangle.
- **`Kind`.** `BlockCoded` is a unit whose vector the stream carried as a
  difference from a predicted vector. `BlockDirect` is a merged unit: it
  took its vector and its reference from a neighbour, and the stream
  carried only which one. `BlockSkipped` is the one merged unit of a
  skipped coding unit, which has no residual either. `Camera` weighs both
  as inferred vectors (`InferredWeight`).
- **Intra.** An intra coding unit inside a predicted picture is one
  `BlockIntra` record of the coding unit's size, 8×8 to 64×64.
- **Coverage.** In a predicted picture that decoded completely, the
  records' rectangles cover the coded picture exactly once.
- **Order.** Coding tree blocks in raster order, and inside one, units in
  the order the stream codes them. A unit predicted from two pictures gives
  its two records next to each other.

`MotionVectors` returns a zero `Motion` and no error when there is nothing
to report: an intra-coded picture, a decode with the export off, a codec
without the export, and a frame decoded on a hardware device.

### Which blocks are missing on purpose

- **Blocks the decoder did not really decode.** A lost slice, and any block
  error concealment filled in, export nothing. Concealment invents vectors;
  they are not the encoder's. The HEVC decoder does not conceal: the coding
  tree blocks of a lost slice, a coding tree block whose decode failed, and
  the rest of that slice export nothing. With row threads (`thread_type`
  `slice` on a stream coded for them), a slice in which any row fails
  exports nothing at all: the decoder stops the slice's other rows where
  they are, so which of its blocks were decoded depends on timing. See
  [Limits](#limits) for the damage it does not notice.
- **An HEVC unit whose reference picture the decoder does not have.** The
  decoder predicts nothing for it, and it exports nothing.
- **The unused half of a split B-block.** When the two halves of a block
  are predicted from different frames, each half gets one record. (FFmpeg's
  export also emits a zero vector for the frame each half does *not* use.)

### Coordinates

Block positions are in the **coded** picture, which is the macroblock grid:
`mv.CodedWidth` × `mv.CodedHeight`. That is often larger than the frame you
get. A 1080-line H.264 stream is coded as 1088 lines, with `CropBottom` 8,
while `frame.Height()` is 1080. To draw on the visible frame, subtract
`CropLeft` and `CropTop` from `X` and `Y`.

An HEVC picture is coded as a multiple of its smallest coding unit, which
is 8 pixels for most encoders and can be 16 or more. A 1080-line HEVC
stream with 8-pixel units has no crop; with 16-pixel units it is coded as
1088 lines like H.264.

The sign of a vector is FFmpeg's: it points from the block to where the
block **came from**. If the camera pans right, the background moves left, so
the block that is here now was further right in the previous frame, and `DX`
is positive.

## Camera motion

`MotionVectors` labels a vector with a timestamp because that is all the
decoder knows. Which frame that is depends on what you kept. `motion.Camera`
does the matching:

```go
frames := make([]motion.Frame, 0, n)
// for each decoded frame, in presentation order:
mv, err := frame.MotionVectors()
frames = append(frames, motion.FrameOf(frame.PTS(), mv))

estimates := motion.Camera(frames, motion.DefaultOptions())
```

`Camera` first writes `RefOffset` and `RefKnown` on every record:
`RefOffset` is how many slice elements away the reference is. `-1` is the
previous frame, `-3` is three frames back, `+2` is two frames ahead.
`RefKnown` is false when the reference is not in the slice (you dropped it)
or its timestamp is not unique.

Then, for each frame, it fits one **similarity** (pan, zoom, roll) per
reference:

```go
for _, g := range estimates[i].Groups {
    // g.RefOffset           which frame this fit is against
    // g.PanX, g.PanY        pixels; positive PanX is a pan to the right
    // g.Zoom                above 1 is a zoom in
    // g.Rotation            radians; positive is clockwise
    // g.OK, g.Reason        whether the fit passed, and why not
    // g.Inliers, g.Coverage, g.Residual   how good it was
    // g.Cells, g.Columns    where in the picture its agreeing blocks are
}
```

A fit maps a point `p` of the reference frame to where it is in this frame:

```
p' = c + Zoom · R(Rotation) · (p − c) − (PanX, PanY)
```

`c` is the centre of the visible picture.

### Using a fit: at a block, and as a matrix

You do not need to work that formula out. Two things are easy to get subtly
wrong with it (where `c` is once the picture is cropped, which way the pan
and the vector point), so `GroupFit` does both for you. Each takes the
`motion.Frame` the fit was made on, for its size and crops.

**At a block.** How far is one block's vector from the camera's?

```go
for _, v := range frames[i].Vectors {
    if !v.RefKnown || v.RefOffset != g.RefOffset || v.Kind == motion.BlockIntra {
        continue
    }
    dx, dy, distance, ok := g.At(frames[i], v)
    // dx, dy    the vector the camera alone would give this block
    // distance  how far the block's own vector is from that, in pixels
}
```

- `dx`, `dy` has the record's sign and units: compare it with `v.DX`,
  `v.DY` directly. It is in 1/`v.Scale` pixels and points from the block to
  where it came from.
- `distance` is the number `Camera` compared with `MaxResidual` when it
  judged the fit, so a block agrees with the camera when `distance` is at
  most `MaxResidual`, and a block that moves on its own has a larger one.
  It is measured in this frame. The difference between the two vectors,
  `(v.DX-dx, v.DY-dy) / v.Scale`, is measured in the reference frame and is
  `distance` divided by `g.Zoom`.
- `ok` is false when the group holds no fit (its `Reason` is `too few
  blocks`, `degenerate` or `refit failed`) or `v.Scale` is not positive.
- Use records of the same reference as the fit, as the loop above does.

**As a matrix.** To compose fits, or to warp a picture:

```go
m := g.VisibleMatrix(frames[i]) // or g.Matrix(frames[i])
// x' = m[0]*x + m[1]*y + m[2]
// y' = m[3]*x + m[4]*y + m[5]
```

Both are row-major 2 × 3 and map a point of the **reference** frame to
where it is in this frame. They differ in the pixels they use:

| | Pixels | Use it with |
|---|---|---|
| `g.VisibleMatrix(f)` | The visible picture: the frame you get and draw on. | Decoded frames, and anything you draw. |
| `g.Matrix(f)` | The coded picture: the space of `X` and `Y` in the records. | The records themselves. |

They are the same unless the stream crops on the left or the top. A group
that holds no fit gives the zero matrix.

Three things `Camera` deliberately does not do:

- **It does not turn a span into steps.** A fit against the frame three
  back is the move across those three frames. It is not divided by three.
- **It does not invert a forward reference.** A B-frame's fit against a
  later frame (`RefOffset` positive) is returned as it is.
- **It does not chain fits into a path.** Each `GroupFit` is one edge
  between two frames. Composing them is yours to do, and you choose which
  edges to trust.

Field-predicted blocks are returned by `MotionVectors` and ignored by
`Camera`: their `DY` is not in frame lines, and not on one scale (see
"Field-predicted blocks" above).

### A long source: `motion.Window`

`Camera` takes every frame's records in one slice. A record is 96 bytes on a
64-bit build, and a 1920×1080 predicted frame has at least 8,160 of them, so
that slice grows by at least 0.78 MB a frame: about 2.8 GB for a minute at
59.94 frames a second. (That is arithmetic from the record's size, not a
measurement.)

`motion.Window` fits the same source one frame at a time and holds the
records of a number of frames that you set:

```go
w := motion.NewWindow(motion.DefaultOptions(), 5)
// for each decoded frame, in presentation order:
mv, err := frame.MotionVectors()
if r, ok := w.Push(motion.FrameOf(frame.PTS(), mv)); ok {
    use(r) // r.Index, r.Frame, r.Estimate, r.Outside
}
// at the end of the source:
for _, r := range w.Flush() {
    use(r)
}
```

- **What it holds.** With a window of 5, the records of at most 5 frames,
  and of 4 between calls. `Push` returns a frame once 4 later frames have
  arrived, so a B-frame's reference to a later frame resolves; `Flush`
  returns the rest. Besides the records, it remembers the timestamps of
  the last `MaxOffset` frames it returned, so a reference to an earlier
  frame within `MaxOffset` always resolves.
- **Each frame is fitted once**, and comes back in the order pushed.
- **The same estimates.** For a frame whose references within `MaxOffset`
  the window holds, `r.Estimate` is what `Camera` returns for that frame
  over the whole source. With a window of `MaxOffset + 1` or more, that is
  every frame.
- **Your records.** The window holds the slice you pushed, and writes
  `RefOffset` and `RefKnown` on it, until the frame comes back. After that
  it keeps no reference to it, so you can reuse the buffer.

A reference the window did not hold is told apart from one the source never
had:

| The reference is | `RefKnown` | Counted in `r.Outside` | Frame `Reason`, when nothing could be fitted |
|---|---|---|---|
| A frame the window has passed | false | yes | `no reference in range` |
| A frame that had not arrived, and the window reaches `MaxOffset` ahead | false | yes | `no reference in range` |
| A frame that had not arrived, and the window is smaller than that | false | yes | `reference outside the window` |
| Not a frame of the source | false | no | `no reference` |

The window decides this from timestamps alone, which is what keeps its
memory bounded. It relies on what a decoder's output gives: every frame
pushed, with timestamps that are distinct and increase. If you drop a frame
before pushing, a reference to it is counted as a frame the window has
passed once the window is beyond its timestamp, and as a frame that has not
arrived until then. `Camera` over the whole slice would call it not known.

Check that a source meets this before you rely on its fits. The labels are
the frames' `pts`, as `frame.PTS()` returns it; nothing falls back to a
best-effort timestamp. A frame with no `pts` gets no known reference, and a
record that points at a `pts` two held frames share has `RefKnown` false.
That holds for `Camera` too. What is particular to `Window` is the reason:
with timestamps that repeat or go backwards, `no reference` and
`no reference in range` can be told apart wrongly.

`Window` leaves `RefKnown` false on a record whose reference it did not
hold, where `Camera` over the whole source would give its offset.

### When there is no estimate

`Estimate.OK` is true when at least one group passed. Otherwise `Reason`
says why:

| `Reason` | Meaning |
|---|---|
| `no vectors` | The frame has no records (an intra frame, for example). |
| `no picture` | `Width` or `Height` is not positive. |
| `no frame vectors` | Every predicted block is field-predicted. |
| `no reference` | No record's reference is in the slice. |
| `no reference in range` | The references are further away than `MaxOffset`. |
| `reference outside the window` | `motion.Window` only: a reference had not arrived when the frame was fitted, and may be within `MaxOffset`. Use a larger window. |
| `rejected` | Fits were attempted and none passed; each group has its own reason. |

A rejected group is still returned, with its numbers, so you can see how
close it was. Group reasons: `too few blocks`, `degenerate`, `refit failed`
(no fit could be made), then `inliers`, `coverage`, `spread`, `zoom`,
`rotation` (the gate that failed, tested in that order).

A frame in which most blocks belong to a moving subject, not the
background, is rejected. `Camera` does not know what the blocks show.

### The gates

`motion.DefaultOptions()` returns these. They are starting values and have
not been tuned on real footage; pass your own.

| Option | Default | Meaning |
|---|---|---|
| `MinInliers` | 24 | Records that agree with the fit. |
| `MinCoverage` | 0.15 | Area of those blocks, as a share of the picture. |
| `MaxResidual` | 1.5 | Pixels. How far a block may be from the fit and still agree. |
| `MinZoom`, `MaxZoom` | 0.90, 1.10 | Allowed zoom across the span. |
| `MaxRotation` | 2° (in radians) | Allowed roll across the span. |
| `MaxOffset` | 4 | Furthest reference, in frames, that is fitted. |
| `InferredWeight` | 0.25 | Weight of a skipped or direct block relative to a coded one. |
| `GridCols`, `GridRows` | 4, 3 | A grid over the visible picture, used to say where the agreeing blocks are. |
| `MinCells` | 0 (off) | Grid cells the agreeing blocks must occupy. |
| `MinColumns` | 0 (off) | Grid columns the agreeing blocks must occupy. |

**Where the agreeing blocks are.** Blocks in one part of the picture, the
top fifth for example, can pass `MinInliers` and `MinCoverage`. A band
across the full width does fix the pan, the zoom and the roll. What it does
not give is any test of the fit outside the band: the fit is extrapolated
to the rest of the picture, where nothing checked it. Each `GroupFit`
therefore reports `Cells` and `Columns`: how many cells, and how many columns, of the grid hold the centre
of at least one agreeing block. They are filled whether or not you test
them.

- With the default 4 × 3 grid, blocks across the whole picture give 12
  cells and 4 columns, and a band across the top gives 4 and 4.
- Set `MinCells` or `MinColumns` to reject a fit that occupies fewer; its
  `Reason` is `spread`. A band across the width fills every column, so only
  `MinCells` rejects it; `MinColumns` rejects a band down one side. Both are
  0 by default, so the defaults give the fits they gave before the grid
  existed.
- A block centred in the cropped margin counts in the nearest cell.
- With `GridCols` or `GridRows` below 1 there is no grid, the counts are 0,
  and a minimum above 0 rejects every fit.

Each record counts once toward `MinInliers`, so an 8×8 block split into four
4×4 parts counts four times. The refit and `Coverage` weigh a record by its
area, so those four parts weigh what the one 8×8 block would. A stream with
no split block gets the same fits as it did before split blocks were
exported.

That makes `MinInliers` a weak test on its own where blocks are split: two
macroblocks split into 4×4 parts are 32 records, more than the default 24.
`MinCoverage` is by area and a split does not raise it, so keep it above 0.

With `MaxOffset` 4, a stream with four or more B-frames between anchors
gets no fit on its P-frames; raise it for such streams.

The fit is a two-point RANSAC search followed by a weighted least-squares
refit. It is deterministic: the same records give the same result.

## What the export costs

Measured with `BenchmarkMotionVectorExport` in `av`, which decodes one
stream three ways and reports each per decoded frame:

```sh
go test -run '^$' -bench MotionVectorExport -benchtime 20x -count 10 ./av
```

| Decode | 1 thread | 4 threads |
|---|---|---|
| FFmpeg without the patch, export off | 3.447 ms | 1.814 ms |
| With the patch, export off | 3.440 ms | 1.816 ms |
| With the patch, export on | 3.645 ms (+6.0%) | 1.877 ms (+3.4%) |
| With the patch, export on, `MotionVectors` on every frame | 3.873 ms (+12.6%) | 1.935 ms (+6.6%) |

Each figure is the median of 10 runs of 20 decodes; the percentages are
against the patched decode with the export off. No run was more than 2.5%
above its row's median, or more than 0.8% below it.

- **A decode that does not ask for vectors pays nothing measurable.** The
  patched and unpatched decodes with the export off differ by 0.2% on one
  thread and 0.1% on four, in opposite directions, which is inside the
  spread between runs.
- **Turning the export on** costs 0.21 ms a frame on one thread: the
  capture while each macroblock is decoded, and writing the records when
  the frame is output.
- **Reading the records** costs another 0.23 ms a frame. `MotionVectors`
  makes 3 Go allocations and 1.69 MB a frame here: the 12,395 records at
  96 bytes each, and a copy of the payload they are parsed from.
- **FFmpeg's own export**, for comparison, costs the unpatched decode
  0.04 ms a frame on one thread (3.485 ms against 3.447 ms).

What was measured:

- **Stream:** 48 frames of 1920×1080 H.264 written by libx264 (`veryfast`,
  `qp=20`, two B-frames between anchors, one IDR). The picture is a
  generated texture that pans 3 pixels a frame, with a 12-pixel square
  every 96 pixels moving the other way. It gives 12,395 records a frame on
  average, counting the IDR's none. A real stream has fewer records where
  macroblocks are skipped or intra, and the costs above follow the record
  count.
- **Machine:** Apple M1 Pro, 10 cores, macOS 26.7.3.
- **Software:** FFmpeg 8.1.2 built from the release archive with Apple
  clang 21 and `--enable-shared --enable-gpl --enable-libx264`, with and
  without the patch; Go 1.25.0.
- **Threads:** `DecoderOptions.ThreadCount` 1 and 4.
- **Not counted:** the decoder's own allocations, which are in C. With the
  export on it makes one small allocation and one side-data buffer per
  output frame; the per-picture table comes from a pool.

### HEVC

`BenchmarkMotionVectorExportHEVC` decodes the same scene as 1920×1080 HEVC:

```sh
go test -run '^$' -bench MotionVectorExportHEVC -benchtime 20x ./av
```

| Decode | 1 thread | 4 threads |
|---|---|---|
| FFmpeg without the patch | 3.555 ms | 1.749 ms |
| With the patch, export off | 3.540 ms | 1.742 ms |
| With the patch, export on | 3.572 ms (+0.9%) | 1.771 ms (+1.7%) |
| With the patch, export on, `MotionVectors` on every frame | 3.765 ms (+6.4%) | 1.789 ms (+2.7%) |

Each figure is the median of 12 runs of 20 decodes, with the unpatched and
the patched runs taken in turn; the percentages are against the patched
decode with the export off.

- **These figures are rougher than the H.264 ones.** The machine was less
  steady: one-thread runs lay from 6% below to 9% above their row's median,
  and four-thread runs within 4%, but for one unpatched run 11% above. A
  difference under about 3% on one thread is not resolved, which includes
  the 0.9% for turning the export on. The fastest run of each row puts
  that at 2.4% on one thread and 1.0% on four.
- **A decode that does not ask for vectors pays nothing measurable**: the
  patched decode with the export off is 0.4% faster than the unpatched one
  on both rows, inside the spread. FFmpeg has no HEVC export of its own to
  compare with.
- **Reading the records** costs about 0.2 ms a frame on one thread.
  `MotionVectors` makes 3 Go allocations and 0.74 MB a frame here, for
  5,379 records.
- **Stream:** 48 frames written by libx265 4.2 (`veryfast`, two B-frames
  between anchors, one intra frame), of the scene above. HEVC codes it in
  fewer, larger blocks than H.264 does, which is why there are fewer
  records.
- **Software:** FFmpeg 8.1.2 as above with `--enable-libx265`.

Other machines, streams and FFmpeg builds will give other figures. The
x86-64 cost has not been measured.

## Codecs

| Codec | Records |
|---|---|
| H.264 | Yes, including multiple reference frames, reference B-frames and long-term references. |
| HEVC | Yes, one record per prediction unit, with merged and skipped units told apart from coded ones. FFmpeg has no HEVC motion-vector export of its own. |
| MPEG-2, MPEG-4 part 2, H.263 | Yes. |
| AV1, VP9 and the rest | No. `MotionVectors` returns a zero `Motion`. |
| Any codec, decoded on a hardware device | No. Use a software decode. |

The records of a frame are the same at any decoder thread count, and the
same on every decode. One case differs between thread types: a damaged HEVC
slice decoded with row threads. FFmpeg decodes such a slice differently
with row threads, each row from its own start, and the export drops the
whole slice when a row fails, where a decode in order keeps the blocks
before the failure.

## Limits

- Interlaced streams: field-predicted blocks are reported but not used for
  the camera fit. That includes the parts of a split 8×8 block of a field
  macroblock, which are reported the way its 8×8 blocks are, with `DY` in
  field lines.
- HEVC: damage the decoder does not notice is exported as decoded. When a
  slice is cut short or its bytes are damaged, FFmpeg's HEVC decoder
  usually decodes on from bytes that are not the encoder's, until a value
  breaks a rule of the syntax or the slice ends. Until then it has no way
  to tell, and neither has the export. An H.264 slice cut short is caught
  by that decoder and concealed.
- HEVC: a unit predicted from a picture the decoder generated in place of
  a missing reference is reported with no `RefPTS`, so `Camera` leaves it
  out. No test stream has one.
- HEVC with more than one layer (MV-HEVC) is not tested. A unit predicted
  from the other view would carry that view's timestamp, which is the
  frame's own.
- An H.263 B-picture's direct-mode block is reported with a zero vector.
  The decoder does not keep that block's vector. MPEG-4 direct blocks carry
  their real vector.
- The camera gates are untuned defaults.
- The cost of the export is measured on one machine and one generated
  stream; see [What the export costs](#what-the-export-costs).
