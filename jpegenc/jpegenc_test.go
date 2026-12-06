// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package jpegenc

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
	"sync"
	"testing"
)

// testImage builds the BGR images of testdata/gen_reference.py.
func testImage(name string, w, h int) []byte {
	pix := make([]byte, w*h*3)
	switch name {
	case "gradient":
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				p := pix[(y*w+x)*3:]
				p[2] = byte(x * 255 / max(w-1, 1))
				p[1] = byte(y * 255 / max(h-1, 1))
				p[0] = byte((x^y)*9 + 7*((x*y)&15))
			}
		}
	case "noise":
		state := uint32(w*131071 + h)
		for i := range pix {
			state = state*1664525 + 1013904223
			pix[i] = byte(state >> 24)
		}
	default:
		panic("unknown test image " + name)
	}
	return pix
}

func swapRB(pix []byte) []byte {
	out := make([]byte, len(pix))
	for i := 0; i < len(pix); i += 3 {
		out[i], out[i+1], out[i+2] = pix[i+2], pix[i+1], pix[i]
	}
	return out
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("output does not decode: %v", err)
	}
	return img
}

// frameMarker returns the start-of-frame marker of a JPEG: 0xC0 for
// baseline, 0xC2 for progressive.
func frameMarker(t *testing.T, data []byte) byte {
	t.Helper()
	for i := 2; i+3 < len(data); {
		if data[i] != 0xFF {
			t.Fatalf("no marker at byte %d", i)
		}
		m := data[i+1]
		if m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC {
			return m
		}
		i += 2 + int(data[i+2])<<8 + int(data[i+3])
	}
	t.Fatal("no start-of-frame marker")
	return 0
}

func TestEncode_DecodesToTheSameImage(t *testing.T) {
	sizes := [][2]int{{64, 48}, {67, 45}, {1, 1}, {17, 3}}
	for _, size := range sizes {
		w, h := size[0], size[1]
		bgr := testImage("gradient", w, h)
		data, err := EncodeBGR(bgr, w, h, 92)
		if err != nil {
			t.Fatalf("%d×%d: %v", w, h, err)
		}
		if m := frameMarker(t, data); m != 0xC0 {
			t.Errorf("%d×%d: frame marker %#x, want baseline 0xC0", w, h, m)
		}
		img := decode(t, data)
		if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
			t.Fatalf("decoded %d×%d, want %d×%d", b.Dx(), b.Dy(), w, h)
		}
		ycc, ok := img.(*image.YCbCr)
		if !ok {
			t.Fatalf("%d×%d: decoded to %T, want a colour image", w, h, img)
		}
		if ycc.SubsampleRatio != image.YCbCrSubsampleRatio420 {
			t.Errorf("%d×%d: chroma subsampling %v, want 4:2:0", w, h, ycc.SubsampleRatio)
		}
		// Red and green are ramps, which 4:2:0 at quality 92 keeps closely
		// unless the image is so small that a ramp is a few steep steps.
		// Blue is a texture and is not compared.
		if w < 16 || h < 16 {
			continue
		}
		var sum, n int
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				r, g, _, _ := img.At(x, y).RGBA()
				p := bgr[(y*w+x)*3:]
				sum += abs(int(r>>8)-int(p[2])) + abs(int(g>>8)-int(p[1]))
				n += 2
			}
		}
		if mean := float64(sum) / float64(n); mean > 12 {
			t.Errorf("%d×%d: mean error %.1f levels, want at most 12", w, h, mean)
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestEncode_ChannelOrder(t *testing.T) {
	const w, h = 16, 16
	red := bytes.Repeat([]byte{255, 0, 0}, w*h)
	blue := bytes.Repeat([]byte{0, 0, 255}, w*h)

	fromRGB, err := EncodeRGB(red, w, h, 90)
	if err != nil {
		t.Fatal(err)
	}
	fromBGR, err := EncodeBGR(blue, w, h, 90)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fromRGB, fromBGR) {
		t.Error("the same red image gave different bytes in RGB and BGR order")
	}
	r, g, b, _ := decode(t, fromRGB).At(8, 8).RGBA()
	if r>>8 < 240 || g>>8 > 15 || b>>8 > 15 {
		t.Errorf("decoded (%d, %d, %d), want red", r>>8, g>>8, b>>8)
	}
}

func TestEncode_QualityChangesSize(t *testing.T) {
	const w, h = 64, 48
	pix := testImage("noise", w, h)
	prev := 0
	for _, q := range []int{MinQuality, 20, 80, MaxQuality} {
		data, err := EncodeBGR(pix, w, h, q)
		if err != nil {
			t.Fatalf("quality %d: %v", q, err)
		}
		decode(t, data)
		if len(data) <= prev {
			t.Errorf("quality %d gave %d bytes, not more than the %d of a lower quality", q, len(data), prev)
		}
		prev = len(data)
	}
}

func TestEncode_RejectsBadArguments(t *testing.T) {
	ok := make([]byte, 4*2*3)
	cases := []struct {
		name          string
		pix           []byte
		width, height int
		quality       int
		want          string
	}{
		{"quality zero", ok, 4, 2, 0, "quality"},
		{"quality above 100", ok, 4, 2, 101, "quality"},
		{"negative quality", ok, 4, 2, -1, "quality"},
		{"zero width", ok, 0, 2, 80, "size"},
		{"negative height", ok, 4, -2, 80, "size"},
		{"width past the format's limit", ok, 65536, 1, 80, "size"},
		{"too few bytes", ok[:len(ok)-1], 4, 2, 80, "bytes"},
		{"too many bytes", append(ok, 0), 4, 2, 80, "bytes"},
		{"no bytes", nil, 4, 2, 80, "bytes"},
	}
	for _, tc := range cases {
		for name, fn := range map[string]func([]byte, int, int, int) ([]byte, error){
			"EncodeRGB": EncodeRGB, "EncodeBGR": EncodeBGR,
		} {
			data, err := fn(tc.pix, tc.width, tc.height, tc.quality)
			if err == nil {
				t.Errorf("%s, %s: no error", name, tc.name)
				continue
			}
			if data != nil {
				t.Errorf("%s, %s: returned bytes with an error", name, tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s, %s: error %q does not mention %q", name, tc.name, err, tc.want)
			}
		}
	}
}

func TestEncode_LeavesInputUnchanged(t *testing.T) {
	const w, h = 67, 45
	pix := testImage("noise", w, h)
	before := bytes.Clone(pix)
	if _, err := EncodeRGB(pix, w, h, 80); err != nil {
		t.Fatal(err)
	}
	if _, err := EncodeBGR(pix, w, h, 80); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pix, before) {
		t.Error("the encoder changed its input")
	}
}

func TestEncode_Concurrent(t *testing.T) {
	const w, h = 67, 45
	pix := testImage("gradient", w, h)
	want, err := EncodeBGR(pix, w, h, 80)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				got, err := EncodeBGR(pix, w, h, 80)
				if err != nil {
					t.Error(err)
					return
				}
				if !bytes.Equal(got, want) {
					t.Error("concurrent calls gave different bytes")
					return
				}
			}
		}()
	}
	wg.Wait()
}
