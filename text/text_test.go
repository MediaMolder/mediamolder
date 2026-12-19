// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
)

func TestConfigResolved(t *testing.T) {
	for _, c := range []struct {
		name     string
		in       Config
		longEdge int
	}{
		{"defaults", Config{Model: "m"}, 960},
		{"a multiple is kept", Config{Model: "m", LongEdge: 1920}, 1920},
		{"rounded down", Config{Model: "m", LongEdge: 975}, 960},
		{"rounded up from the half", Config{Model: "m", LongEdge: 976}, 992},
		{"never to nothing", Config{Model: "m", LongEdge: 1}, 32},
		{"the largest", Config{Model: "m", LongEdge: 4096}, 4096},
		{"a floor and a cap", Config{Model: "m", MinScore: 0.3, IntraOpThreads: 4}, 960},
		{"the widest floor and cap", Config{Model: "m", MinScore: 1, IntraOpThreads: 1024}, 960},
	} {
		got, err := c.in.resolved()
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got.LongEdge != c.longEdge || got.LongEdge%LongEdgeMultiple != 0 {
			t.Errorf("%s: long edge %d, want %d", c.name, got.LongEdge, c.longEdge)
		}
		if got.MinScore != c.in.MinScore || got.IntraOpThreads != c.in.IntraOpThreads || got.Model != c.in.Model {
			t.Errorf("%s: %+v changed more than the long edge of %+v", c.name, got, c.in)
		}
	}
	for field, c := range map[string]Config{
		"Model":           {},
		"MinScore":        {Model: "m", MinScore: -0.1},
		"MinScore ":       {Model: "m", MinScore: 1.01},
		"MinScore  ":      {Model: "m", MinScore: math.NaN()},
		"LongEdge":        {Model: "m", LongEdge: -1},
		"LongEdge ":       {Model: "m", LongEdge: 4097},
		"IntraOpThreads":  {Model: "m", IntraOpThreads: -1},
		"IntraOpThreads ": {Model: "m", IntraOpThreads: 1025},
	} {
		field = strings.TrimSpace(field)
		if _, err := c.resolved(); err == nil || !strings.Contains(err.Error(), "Config."+field) {
			t.Errorf("%+v: error %v, want one naming Config.%s", c, err, field)
		}
	}
}

func TestModels(t *testing.T) {
	list := Models()
	if len(list) == 0 {
		t.Fatal("no models")
	}
	seen := map[string]bool{}
	for _, m := range list {
		if m.Name == "" || m.File != m.Name+".onnx" || len(m.SHA256) != 64 || m.SHA256 != strings.ToLower(m.SHA256) {
			t.Errorf("%+v: a model needs a name, a file named for it and a lower-case SHA-256", m)
		}
		if !(m.MinScore > 0 && m.MinScore < 1) || !(m.how.threshold > 0 && m.how.threshold < 1) || !(m.how.unclip > 0) || m.how.maxRegions <= 0 {
			t.Errorf("%s: floor %g and decoding %+v", m.Name, m.MinScore, m.how)
		}
		if float64(m.how.threshold) > m.MinScore {
			t.Errorf("%s: a region's pixels are over %g, so its mean cannot be under the floor %g", m.Name, m.how.threshold, m.MinScore)
		}
		// The publisher's inference.yml: img_mode BGR, scale 1/255, these means and stds.
		if m.order != [3]int{2, 1, 0} || m.mean != [3]float64{0.485, 0.456, 0.406} || m.std != [3]float64{0.229, 0.224, 0.225} {
			t.Errorf("%s: planes %v, means %v, stds %v", m.Name, m.order, m.mean, m.std)
		}
		if seen[m.Name] || seen[m.SHA256] {
			t.Errorf("%s is listed twice", m.Name)
		}
		seen[m.Name], seen[m.SHA256] = true, true
	}
	// The list is a copy: a caller cannot change what Open goes by.
	list[0].SHA256 = "changed"
	if Models()[0].SHA256 == "changed" {
		t.Error("Models returns the package's own list")
	}
	if _, err := identify([]byte("not a model")); err == nil || !strings.Contains(err.Error(), list[1].File) {
		t.Errorf("an unknown file: error %v, want one naming the known files", err)
	}
}

func TestPackedRGB(t *testing.T) {
	p, err := packedRGB(make([]byte, 4*3*3), 4, 3)
	if err != nil || p.width != 4 || p.height != 3 || p.stride != 12 || p.bpp != 3 {
		t.Errorf("4×3: %+v, %v", p, err)
	}
	for name, c := range map[string]struct {
		n, w, h int
	}{
		"too few bytes":  {35, 4, 3},
		"too many bytes": {37, 4, 3},
		"no width":       {0, 0, 3},
		"no height":      {0, 4, 0},
		"negative width": {36, -4, -3},
		"too wide":       {36, 1<<24 + 1, 1},
		"too tall":       {36, 1, 1<<24 + 1},
	} {
		if _, err := packedRGB(make([]byte, c.n), c.w, c.h); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestRGBAPixels(t *testing.T) {
	whole := image.NewRGBA(image.Rect(0, 0, 8, 6))
	if p, err := rgbaPixels(whole); err != nil || p.width != 8 || p.height != 6 || p.bpp != 4 || p.stride != 32 {
		t.Errorf("a whole picture: %+v, %v", p, err)
	}
	// Part of a picture is read from where its rows start.
	whole.SetRGBA(2, 1, color.RGBA{R: 9, G: 8, B: 7, A: 255})
	part := whole.SubImage(image.Rect(2, 1, 7, 6)).(*image.RGBA)
	if p, err := rgbaPixels(part); err != nil || p.width != 5 || p.height != 5 || p.pix[0] != 9 || p.pix[2] != 7 {
		t.Errorf("part of a picture: %+v, %v", p, err)
	}
	short := *whole
	short.Pix = make([]uint8, 100)
	narrow := *whole
	narrow.Stride = 4
	hugeStride := *whole
	hugeStride.Stride = math.MaxInt/2 + 1
	wrapStride := *whole
	wrapStride.Rect, wrapStride.Stride = image.Rect(0, 0, 8, 5), math.MaxInt/4+1
	for name, m := range map[string]*image.RGBA{
		"no pixels":                    {},
		"a rectangle with no points":   {Pix: whole.Pix, Stride: 32, Rect: image.Rectangle{Min: image.Pt(math.MaxInt, 0), Max: image.Pt(math.MinInt, 1)}},
		"a rectangle wider than int":   {Pix: whole.Pix, Stride: 32, Rect: image.Rectangle{Min: image.Pt(math.MinInt, 0), Max: image.Pt(math.MaxInt, 1)}},
		"too wide":                     {Pix: whole.Pix, Stride: 32, Rect: image.Rect(0, 0, 1<<24+1, 1)},
		"no buffer":                    {Stride: 32, Rect: image.Rect(0, 0, 8, 6)},
		"short buffer":                 &short,
		"narrow stride":                &narrow,
		"stride that overflows":        &hugeStride,
		"stride that wraps to nothing": &wrapStride,
	} {
		if _, err := rgbaPixels(m); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
