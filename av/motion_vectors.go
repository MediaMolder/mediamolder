// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

// #include "libavutil/frame.h"
//
// static const uint8_t *mm_mv_side_data(const AVFrame *f, size_t *size) {
//     const AVFrameSideData *sd =
//         av_frame_get_side_data(f, AV_FRAME_DATA_MOTION_VECTORS);
//     *size = sd ? sd->size : 0;
//     return sd ? sd->data : NULL;
// }
import "C"

import (
	"encoding/binary"
	"errors"
	"math"
	"unsafe"

	"github.com/MediaMolder/MediaMolder/motion"
)

// ErrMotionRefUnavailable is returned by (*Frame).MotionVectors when the
// frame carries motion-vector side data that is not the reference payload.
// Stock AVMotionVector bytes are this case: the linked libavcodec was built
// without av/patches/ffmpeg-8.1-motion-ref.patch, so it cannot name the
// reference picture of a vector.
var ErrMotionRefUnavailable = errors.New(
	"av: motion vectors carry no reference timestamp " +
		"(libavcodec built without av/patches/ffmpeg-8.1-motion-ref.patch)")

// Layout of the reference payload, little-endian. It is written by the
// libavcodec patch and read only here. See docs/motion-vectors.md.
const (
	motionPayloadMagic   = 0x3152564D // the bytes "MVR1"
	motionPayloadVersion = 1
	motionHeaderSize     = 28
	motionRecordSize     = 40
)

// MotionVectors returns the motion vectors the decoder attached to this
// frame, one record per exported block, each labelled with the presentation
// timestamp of the picture it points at. The decoder must have been opened
// with DecoderOptions.MotionVectors.
//
// A frame with no motion-vector side data returns a zero Motion and a nil
// error: a picture with no inter block, a decode that did not ask for
// vectors, a codec with no export, and a hardware frame. Side data that is
// not the reference payload returns ErrMotionRefUnavailable.
//
// The result is a copy and stays valid after the frame is freed. RefOffset
// is 0 and RefKnown is false on every record: motion.Camera assigns them
// from the frames the caller kept.
func (f *Frame) MotionVectors() (motion.Motion, error) {
	if f == nil || f.p == nil {
		return motion.Motion{}, &Err{Code: -22, Message: "MotionVectors: nil frame"}
	}
	var size C.size_t
	data := C.mm_mv_side_data(f.p, &size)
	if data == nil {
		return motion.Motion{}, nil
	}
	if size < motionHeaderSize || size > math.MaxInt32 {
		return motion.Motion{}, ErrMotionRefUnavailable
	}
	return parseMotionPayload(C.GoBytes(unsafe.Pointer(data), C.int(size)))
}

func parseMotionPayload(b []byte) (motion.Motion, error) {
	le := binary.LittleEndian
	if len(b) < motionHeaderSize ||
		le.Uint32(b[0:]) != motionPayloadMagic ||
		le.Uint32(b[4:]) != motionPayloadVersion {
		return motion.Motion{}, ErrMotionRefUnavailable
	}
	count := uint64(le.Uint32(b[8:]))
	if uint64(len(b)) != motionHeaderSize+motionRecordSize*count || count == 0 {
		return motion.Motion{}, ErrMotionRefUnavailable
	}
	m := motion.Motion{
		Vectors:     make([]motion.MotionVector, count),
		CodedWidth:  int(le.Uint32(b[12:])),
		CodedHeight: int(le.Uint32(b[16:])),
		CropLeft:    int(le.Uint16(b[20:])),
		CropRight:   int(le.Uint16(b[22:])),
		CropTop:     int(le.Uint16(b[24:])),
		CropBottom:  int(le.Uint16(b[26:])),
	}
	for i := range m.Vectors {
		r := b[motionHeaderSize+motionRecordSize*i:]
		kind, field := motion.BlockKind(r[6]), motion.Field(r[7])
		if kind > motion.BlockIntra || field > motion.FieldBottom {
			return motion.Motion{}, ErrMotionRefUnavailable
		}
		v := motion.MotionVector{
			X:        int(int16(le.Uint16(r[0:]))),
			Y:        int(int16(le.Uint16(r[2:]))),
			W:        int(r[4]),
			H:        int(r[5]),
			Kind:     kind,
			RefField: field,
			DX:       int(int32(le.Uint32(r[8:]))),
			DY:       int(int32(le.Uint32(r[12:]))),
			Scale:    int(le.Uint16(r[16:])),
			RefPTS:   motion.NoPTSValue,
		}
		if r[18] != 0 {
			v.RefPTS = int64(le.Uint64(r[20:]))
		}
		m.Vectors[i] = v
	}
	return m, nil
}
