// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"bytes"
	"image/jpeg"
	"testing"

	"github.com/MediaMolder/MediaMolder/jpegenc"
)

func TestFrameEncodeJPEG_RGB24(t *testing.T) {
	// AV_PIX_FMT_RGB24 = 2
	f := NewTestFrame(t, 67, 45, 2)
	defer f.Close()
	FillTestFrameRGB24(f, 200, 100, 50)

	data, err := f.EncodeJPEG(92)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("output does not decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 67 || b.Dy() != 45 {
		t.Fatalf("decoded %d×%d, want 67×45", b.Dx(), b.Dy())
	}
	r, g, b, _ := img.At(33, 22).RGBA()
	if d := max(absInt(int(r>>8)-200), absInt(int(g>>8)-100), absInt(int(b>>8)-50)); d > 4 {
		t.Errorf("decoded (%d, %d, %d), want about (200, 100, 50)", r>>8, g>>8, b>>8)
	}

	// The frame method is ToBGR24 followed by the packed-pixel encoder.
	bgr, err := f.ToBGR24()
	if err != nil {
		t.Fatal(err)
	}
	want, err := jpegenc.EncodeBGR(bgr, 67, 45, 92)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, want) {
		t.Error("EncodeJPEG differs from jpegenc.EncodeBGR of ToBGR24")
	}
}

func TestFrameEncodeJPEG_YUV420P(t *testing.T) {
	// AV_PIX_FMT_YUV420P = 0
	f := NewTestFrame(t, 64, 48, 0)
	defer f.Close()
	FillTestFrameYChecker(f)

	data, err := f.EncodeJPEG(80)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("output does not decode: %v", err)
	}
	if cfg.Width != 64 || cfg.Height != 48 {
		t.Fatalf("decoded %d×%d, want 64×48", cfg.Width, cfg.Height)
	}
}

func TestFrameEncodeJPEG_Errors(t *testing.T) {
	var nilFrame *Frame
	if _, err := nilFrame.EncodeJPEG(80); err == nil {
		t.Error("nil frame: no error")
	}

	empty, err := AllocFrame()
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	if _, err := empty.EncodeJPEG(80); err == nil {
		t.Error("frame without pixels: no error")
	}

	f := NewTestFrame(t, 16, 16, 2)
	defer f.Close()
	for _, q := range []int{0, 101, -5} {
		if _, err := f.EncodeJPEG(q); err == nil {
			t.Errorf("quality %d: no error", q)
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
