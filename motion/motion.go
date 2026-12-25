// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

// Package motion holds the motion-vector records a decoder exports and a
// camera fit over them. It is pure Go: it imports nothing from this module
// and does not call cgo. Package av fills the records
// ((*av.Frame).MotionVectors); Camera reads them.
//
// See docs/motion-vectors.md.
package motion

import "math"

// NoPTSValue is FFmpeg's AV_NOPTS_VALUE, the same integer as av.NoPTSValue.
const NoPTSValue int64 = math.MinInt64

// BlockKind says where a block's vector came from.
type BlockKind int

const (
	BlockCoded   BlockKind = iota // the stream carried this vector
	BlockSkipped                  // no coded vector, and not direct; an HEVC skipped unit
	BlockDirect                   // direct prediction; an HEVC merged unit that is not skipped
	BlockIntra                    // intra block inside a predicted frame; no vector
)

func (k BlockKind) String() string {
	switch k {
	case BlockCoded:
		return "coded"
	case BlockSkipped:
		return "skipped"
	case BlockDirect:
		return "direct"
	case BlockIntra:
		return "intra"
	}
	return "unknown"
}

// Field says which field of the reference a vector uses.
type Field int

const (
	FieldFrame Field = iota
	FieldTop
	FieldBottom
)

// MotionVector is one block of a predicted frame.
type MotionVector struct {
	// X, Y, W, H is the block in the coded picture. X, Y is the
	// top-left corner. Centre returns the point FFmpeg stores. A block
	// is 16x16, 16x8, 8x16 or 8x8, and in H.264 also 8x4, 4x8 or 4x4:
	// the parts of an 8x8 block the stream split further. In HEVC it
	// is a prediction unit, 8x4 or 4x8 up to 64x64 at a multiple of 4,
	// or an intra coding unit of 8x8 to 64x64.
	X, Y, W, H int

	// DX, DY is the displacement from this block's centre to the
	// matching block's centre in the reference, in 1/Scale pixels.
	// Scale is FFmpeg's motion_scale (4 for H.264 and HEVC
	// quarter-pixels).
	// The matching centre is Centre() plus (DX, DY) / Scale.
	DX, DY int
	Scale  int

	// RefPTS is the reference picture's presentation timestamp, in the
	// same time base as the frame's own PTS. NoPTSValue when the
	// reference has no timestamp. Camera does not change it.
	RefPTS int64

	// RefOffset is r - n in the slice passed to Camera, after Camera has
	// matched RefPTS: -1 is the previous element, -3 is three elements
	// back, a positive value is a later element. Zero until Camera runs.
	// A RefPTS that equals this frame's own PTS, and no other element's,
	// is offset 0 with RefKnown true: the other field of this picture.
	RefOffset int

	// RefKnown is true when Camera matched RefPTS to exactly one slice
	// element. False until Camera runs, and false when the timestamp
	// matched nothing in the slice or more than one element.
	RefKnown bool

	// RefField is the field of the reference the vector uses.
	// FieldFrame means the whole frame.
	RefField Field

	Kind BlockKind
}

// Centre returns the block centre, (X + W/2, Y + H/2).
func (v MotionVector) Centre() (x, y int) {
	return v.X + v.W/2, v.Y + v.H/2
}

// Motion is what one decoded frame exports.
//
// CodedWidth and CodedHeight are the macroblock grid, or in HEVC the grid
// of the smallest coding unit, not the visible frame. The four crops are
// what the decoder removes from that grid to get the visible picture. All
// are zero when there are no records.
type Motion struct {
	Vectors                                  []MotionVector
	CodedWidth, CodedHeight                  int
	CropLeft, CropRight, CropTop, CropBottom int
}

// Frame is one element of the slice Camera reads: a frame's records, its
// timestamp, and its coded geometry.
type Frame struct {
	PTS                                      int64
	Vectors                                  []MotionVector
	Width, Height                            int // coded picture
	CropLeft, CropRight, CropTop, CropBottom int
}

// FrameOf builds the Frame for a decoded frame's Motion and PTS.
func FrameOf(pts int64, m Motion) Frame {
	return Frame{
		PTS:        pts,
		Vectors:    m.Vectors,
		Width:      m.CodedWidth,
		Height:     m.CodedHeight,
		CropLeft:   m.CropLeft,
		CropRight:  m.CropRight,
		CropTop:    m.CropTop,
		CropBottom: m.CropBottom,
	}
}
