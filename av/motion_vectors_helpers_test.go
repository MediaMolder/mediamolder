// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/MediaMolder/MediaMolder/motion"
)

// requireMotionRefEnv, set to 1, makes a libavcodec without the
// motion-reference patch a test failure instead of a skip. CI sets it, so a
// missed patch step or a stale FFmpeg cache cannot leave the payload tests
// green. Set to 0 it says the opposite: the libavcodec must not carry the
// patch, which is how CI checks that an unpatched build is reported as one.
const requireMotionRefEnv = "MEDIAMOLDER_REQUIRE_MOTION_REF"

const motionRefPatch = "av/patches/ffmpeg-8.1-motion-ref.patch"

// texture is a fixed pseudo-random pattern in 4-pixel cells, so a shifted
// copy has one clear best match. seed picks an unrelated pattern.
func texture(x, y, seed int) byte {
	h := uint32(x>>2) + 374761393*uint32(y>>2) + 668265263*uint32(seed)
	h = (h ^ h>>15) * 2246822519
	h = (h ^ h>>13) * 3266489917
	h ^= h >> 16
	return byte(48 + h%160)
}

// painter fills the luma plane of frame n.
type painter func(n int, luma []byte, stride, w, h int)

// pan is the whole picture moving right by step pixels a frame: a camera
// pan to the left.
func pan(step int) painter {
	return func(n int, luma []byte, stride, w, h int) {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				luma[y*stride+x] = texture(x-n*step+4096, y, 0)
			}
		}
	}
}

type clip struct {
	codec  string
	w, h   int
	frames int
	gop    int
	opts   map[string]string
	paint  painter
}

// write encodes the clip into a Matroska file and returns its path. It skips
// the test when the encoder is not in this FFmpeg build.
func (c clip) write(t testing.TB) string {
	t.Helper()
	if c.gop == 0 {
		c.gop = 250
	}
	enc, err := OpenEncoder(EncoderOptions{
		CodecName:    c.codec,
		Width:        c.w,
		Height:       c.h,
		BitRate:      4_000_000,
		FrameRate:    [2]int{25, 1},
		GOPSize:      c.gop,
		GlobalHeader: true,
		ThreadCount:  1,
		ExtraOpts:    c.opts,
	})
	if err != nil {
		t.Skipf("encoder %s not available: %v", c.codec, err)
	}
	defer enc.Close()

	path := filepath.Join(t.TempDir(), c.codec+".mkv")
	out, err := OpenOutputWithFormat(path, "matroska")
	if err != nil {
		t.Fatalf("OpenOutputWithFormat: %v", err)
	}
	defer out.Close()
	idx, err := out.AddStream(enc)
	if err != nil {
		t.Fatalf("AddStream: %v", err)
	}
	if err := out.WriteHeader(); err != nil {
		t.Fatalf("WriteHeader: %v", err)
	}
	pkt, err := AllocPacket()
	if err != nil {
		t.Fatal(err)
	}
	defer pkt.Close()
	drain := func() {
		for enc.ReceivePacket(pkt) == nil {
			pkt.SetStreamIndex(idx)
			pkt.Rescale(enc.TimeBase(), out.StreamTimeBase(idx))
			if err := out.WritePacket(pkt); err != nil {
				t.Fatalf("WritePacket: %v", err)
			}
			pkt.Unref()
		}
	}
	fr := NewTestFrame(t, c.w, c.h, 0 /* AV_PIX_FMT_YUV420P */)
	defer fr.Close()
	for p := 1; p <= 2; p++ {
		chroma := fr.Plane(p)
		for i := range chroma {
			chroma[i] = 128
		}
	}
	for n := 0; n < c.frames; n++ {
		c.paint(n, fr.Plane(0), fr.Linesize(0), c.w, c.h)
		fr.SetPTS(int64(n))
		if err := enc.SendFrame(fr); err != nil {
			t.Fatalf("SendFrame(%d): %v", n, err)
		}
		drain()
	}
	if err := enc.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	drain()
	if err := out.WriteTrailer(); err != nil {
		t.Fatalf("WriteTrailer: %v", err)
	}
	return path
}

// decoded is one frame a decode returned, in output order.
type decoded struct {
	pts      int64
	key      bool
	pictType int
	width    int
	height   int
	mv       motion.Motion
	err      error // from MotionVectors
	// cloneSame is whether a Clone of the frame returned the same result.
	cloneSame bool
}

const (
	pictTypeI = 1
	pictTypeP = 2
	pictTypeB = 3
)

// decodeClip decodes the first video stream of path. edit, when set, may
// replace the bytes of packet i before it is sent.
func decodeClip(t *testing.T, path string, opts DecoderOptions, edit func(i int, data []byte) []byte) []decoded {
	t.Helper()
	in, err := OpenInput(path, nil)
	if err != nil {
		t.Fatalf("OpenInput: %v", err)
	}
	defer in.Close()
	dec, err := OpenDecoderWithOptions(in, 0, opts)
	if err != nil {
		t.Fatalf("OpenDecoderWithOptions: %v", err)
	}
	defer dec.Close()
	pkt, err := AllocPacket()
	if err != nil {
		t.Fatal(err)
	}
	defer pkt.Close()
	fr, err := AllocFrame()
	if err != nil {
		t.Fatal(err)
	}
	defer fr.Close()

	var out []decoded
	receive := func() {
		for dec.ReceiveFrame(fr) == nil {
			d := decoded{
				pts:      fr.PTS(),
				key:      fr.IsKeyFrame(),
				pictType: fr.PictType(),
				width:    fr.Width(),
				height:   fr.Height(),
			}
			d.mv, d.err = fr.MotionVectors()
			if c, err := fr.Clone(); err == nil {
				mv, cerr := c.MotionVectors()
				d.cloneSame = reflect.DeepEqual(mv, d.mv) && errors.Is(cerr, d.err)
				c.Close()
			}
			out = append(out, d)
			fr.Unref()
		}
	}
	for i := 0; ; i++ {
		pkt.Unref()
		if err := in.ReadPacket(pkt); err != nil {
			break
		}
		if pkt.StreamIndex() != 0 {
			i--
			continue
		}
		send := pkt
		if edit != nil {
			if data := edit(i, append([]byte(nil), pkt.Data()...)); data != nil {
				p, err := NewPacketFromBytes(data)
				if err != nil {
					t.Fatal(err)
				}
				p.SetPTS(pkt.PTS())
				p.SetDTS(pkt.DTS())
				p.SetDuration(pkt.Duration())
				p.SetStreamIndex(0)
				send = p
			}
		}
		// A damaged packet may be refused; the frames still tell the story.
		_ = dec.SendPacket(send)
		if send != pkt {
			send.Close()
		}
		receive()
	}
	_ = dec.Flush()
	receive()
	return out
}

// requireMotionRef skips the test when the linked libavcodec does not carry
// the motion-reference patch, or fails it when CI demands the patch. It
// decodes one inter frame with the flag on. It does not look at
// testing.Short(): the CI test jobs all pass -short.
func requireMotionRef(t *testing.T) {
	t.Helper()
	if probeMotionRef(t) {
		return
	}
	if os.Getenv(requireMotionRefEnv) == "1" {
		t.Fatalf("%s=1 but libavcodec was built without %s", requireMotionRefEnv, motionRefPatch)
	}
	t.Skipf("libavcodec was built without %s", motionRefPatch)
}

// probeMotionRef decodes one inter frame with the flag on and reports
// whether it carries the patch's records. It is the slow, certain answer
// that MotionVectorsSupported is checked against.
func probeMotionRef(t *testing.T) bool {
	t.Helper()
	path := clip{codec: "mpeg4", w: 64, h: 64, frames: 3, paint: pan(2)}.write(t)
	frames := decodeClip(t, path, DecoderOptions{MotionVectors: true}, nil)
	if len(frames) < 2 {
		t.Fatalf("probe clip decoded %d frames, want 3", len(frames))
	}
	inter := frames[1]
	switch {
	case errors.Is(inter.err, ErrMotionRefUnavailable):
		return false
	case inter.err != nil:
		t.Fatalf("probe: MotionVectors: %v", inter.err)
	case len(inter.mv.Vectors) == 0:
		t.Fatal("probe: an inter frame returned no motion vectors: " +
			"DecoderOptions.MotionVectors did not reach export_side_data")
	}
	return true
}

// cameraFrames copies decoded frames into the slice motion.Camera reads.
func cameraFrames(ds []decoded) []motion.Frame {
	fs := make([]motion.Frame, len(ds))
	for i, d := range ds {
		fs[i] = motion.FrameOf(d.pts, d.mv)
	}
	return fs
}

// payload encodes m as the libavcodec patch writes it.
func payload(m motion.Motion) []byte {
	le := binary.LittleEndian
	b := make([]byte, motionHeaderSize+motionRecordSize*len(m.Vectors))
	le.PutUint32(b[0:], motionPayloadMagic)
	le.PutUint32(b[4:], motionPayloadVersion)
	le.PutUint32(b[8:], uint32(len(m.Vectors)))
	le.PutUint32(b[12:], uint32(m.CodedWidth))
	le.PutUint32(b[16:], uint32(m.CodedHeight))
	le.PutUint16(b[20:], uint16(m.CropLeft))
	le.PutUint16(b[22:], uint16(m.CropRight))
	le.PutUint16(b[24:], uint16(m.CropTop))
	le.PutUint16(b[26:], uint16(m.CropBottom))
	for i, v := range m.Vectors {
		r := b[motionHeaderSize+motionRecordSize*i:]
		le.PutUint16(r[0:], uint16(int16(v.X)))
		le.PutUint16(r[2:], uint16(int16(v.Y)))
		r[4], r[5], r[6], r[7] = byte(v.W), byte(v.H), byte(v.Kind), byte(v.RefField)
		le.PutUint32(r[8:], uint32(int32(v.DX)))
		le.PutUint32(r[12:], uint32(int32(v.DY)))
		le.PutUint16(r[16:], uint16(v.Scale))
		if v.RefPTS != motion.NoPTSValue {
			r[18] = 1
		}
		le.PutUint64(r[20:], uint64(v.RefPTS))
	}
	return b
}

// stockVector is one AVMotionVector as stock libavcodec attaches it: 40
// bytes that begin with source = +1.
func stockVector() []byte {
	b := make([]byte, 40)
	binary.LittleEndian.PutUint32(b, 1)
	b[4], b[5] = 16, 16
	return b
}

// block is the identity of a record across decodes.
type block struct {
	x, y, w, h, dx, dy int
	refPTS             int64
	kind               motion.BlockKind
}

func blockSet(m motion.Motion) map[block]int {
	set := make(map[block]int, len(m.Vectors))
	for _, v := range m.Vectors {
		set[block{v.X, v.Y, v.W, v.H, v.DX, v.DY, v.RefPTS, v.Kind}]++
	}
	return set
}

// sameRecords fails the test unless two decodes of one clip returned the
// same records on every frame.
func sameRecords(t *testing.T, what string, a, b []decoded) {
	t.Helper()
	if len(a) != len(b) {
		t.Fatalf("%s: %d frames against %d", what, len(a), len(b))
	}
	for i := range a {
		if a[i].pts != b[i].pts || !errors.Is(b[i].err, a[i].err) ||
			!reflect.DeepEqual(blockSet(a[i].mv), blockSet(b[i].mv)) {
			t.Fatalf("%s: frame %d differs: %d records at pts %d against %d at pts %d",
				what, i, len(a[i].mv.Vectors), a[i].pts, len(b[i].mv.Vectors), b[i].pts)
		}
	}
}

// macroblock groups a frame's records by the 16x16 macroblock they lie in.
func macroblocks(m motion.Motion) map[[2]int][]motion.MotionVector {
	mbs := map[[2]int][]motion.MotionVector{}
	for _, v := range m.Vectors {
		key := [2]int{v.X / 16, v.Y / 16}
		mbs[key] = append(mbs[key], v)
	}
	return mbs
}
