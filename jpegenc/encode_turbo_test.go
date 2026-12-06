// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build with_turbojpeg

package jpegenc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func TestEngine(t *testing.T) {
	if got := Engine(); got != EngineLibjpegTurbo {
		t.Errorf("Engine() = %q, want %q", got, EngineLibjpegTurbo)
	}
}

func swapRB(pix []byte) []byte {
	out := make([]byte, len(pix))
	for i := 0; i < len(pix); i += 3 {
		out[i], out[i+1], out[i+2] = pix[i+2], pix[i+1], pix[i]
	}
	return out
}

// TestMatchesOpenCV compares the encoder with what cv2.imencode returned for
// the same pixels, as recorded by testdata/gen_reference.py.
func TestMatchesOpenCV(t *testing.T) {
	raw, err := os.ReadFile("testdata/cv2_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		OpenCV string `json:"opencv"`
		Cases  []struct {
			Image   string `json:"image"`
			Width   int    `json:"width"`
			Height  int    `json:"height"`
			Quality int    `json:"quality"`
			Bytes   int    `json:"bytes"`
			SHA256  string `json:"sha256"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	if len(ref.Cases) == 0 {
		t.Fatal("the reference file has no cases")
	}
	for _, c := range ref.Cases {
		name := fmt.Sprintf("%s_%dx%d_q%d", c.Image, c.Width, c.Height, c.Quality)
		t.Run(name, func(t *testing.T) {
			bgr := testImage(c.Image, c.Width, c.Height)
			for order, encode := range map[string]func() ([]byte, error){
				"BGR": func() ([]byte, error) { return EncodeBGR(bgr, c.Width, c.Height, c.Quality) },
				"RGB": func() ([]byte, error) { return EncodeRGB(swapRB(bgr), c.Width, c.Height, c.Quality) },
			} {
				data, err := encode()
				if err != nil {
					t.Fatalf("%s: %v", order, err)
				}
				sum := sha256.Sum256(data)
				if got := hex.EncodeToString(sum[:]); got != c.SHA256 {
					t.Errorf("%s: %d bytes with SHA-256 %s; OpenCV %s gave %d bytes with %s",
						order, len(data), got, ref.OpenCV, c.Bytes, c.SHA256)
				}
			}
		})
	}
}
