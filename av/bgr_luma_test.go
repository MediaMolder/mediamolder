// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// bgr24LumaGridRef is BGR24LumaGrid one pixel at a time.
func bgr24LumaGridRef(bgr []byte, w, h, gw, gh int) (luma []byte, sums []uint64) {
	luma = make([]byte, w*h)
	sums = make([]uint64, gw*gh*3)
	cellOf := make([]int, w)
	for cx := 0; cx < gw; cx++ {
		for x := cx * w / gw; x < (cx+1)*w/gw; x++ {
			cellOf[x] = cx
		}
	}
	for y := 0; y < h; y++ {
		cy := y * gh / h
		for x := 0; x < w; x++ {
			p := bgr[(y*w+x)*3:]
			b, g, r := uint64(p[0]), uint64(p[1]), uint64(p[2])
			luma[y*w+x] = byte((77*r + 150*g + 29*b + 128) >> 8)
			s := sums[(cy*gw+cellOf[x])*3:]
			s[0] += b
			s[1] += g
			s[2] += r
		}
	}
	return luma, sums
}

// The fast paths take sixteen pixels at a time and finish a run one at a
// time, so the sizes cover runs shorter than sixteen, runs that end
// between, grids finer than the picture, and the extremes of a channel.
func TestBGR24LumaGrid(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	fills := map[string]func([]byte){
		"random": func(p []byte) { rng.Read(p) },
		"white": func(p []byte) {
			for i := range p {
				p[i] = 255
			}
		},
		"black": func(p []byte) { clear(p) },
		"primaries": func(p []byte) {
			for i := 0; i+2 < len(p); i += 3 {
				p[i], p[i+1], p[i+2] = 0, 0, 0
				p[i+(i/3)%3] = 255
			}
		},
	}
	for _, s := range [][4]int{
		{1920, 1080, 32, 18}, {1280, 720, 32, 18}, {1919, 1079, 32, 18}, {640, 359, 32, 18},
		{33, 19, 32, 18}, {31, 17, 32, 18}, {7, 5, 32, 18}, {1, 1, 32, 18}, {1, 1, 1, 1},
		{16, 1, 1, 1}, {17, 3, 1, 1}, {15, 2, 2, 2}, {48, 48, 3, 5}, {100, 7, 7, 3}, {257, 13, 1, 13},
	} {
		w, h, gw, gh := s[0], s[1], s[2], s[3]
		for name, fill := range fills {
			bgr := make([]byte, w*h*3)
			fill(bgr)
			wantLuma, wantSums := bgr24LumaGridRef(bgr, w, h, gw, gh)
			// Room past the end, to see that nothing is written there, and
			// stale values, to see that everything is.
			luma := bytes.Repeat([]byte{0xA5}, w*h+16)
			sums := make([]uint64, gw*gh*3+4)
			for i := range sums {
				sums[i] = 1 << 40
			}
			before := append([]byte(nil), bgr...)
			if err := BGR24LumaGrid(luma, bgr, w, h, gw, gh, sums); err != nil {
				t.Fatalf("%dx%d grid %dx%d %s: %v", w, h, gw, gh, name, err)
			}
			what := fmt.Sprintf("%dx%d grid %dx%d %s", w, h, gw, gh, name)
			if !bytes.Equal(luma[:w*h], wantLuma) {
				t.Errorf("%s: luma differs", what)
			}
			if !bytes.Equal(luma[w*h:], bytes.Repeat([]byte{0xA5}, 16)) {
				t.Errorf("%s: wrote past the luma", what)
			}
			for i, want := range wantSums {
				if sums[i] != want {
					t.Errorf("%s: sum %d is %d, want %d", what, i, sums[i], want)
					break
				}
			}
			for _, v := range sums[gw*gh*3:] {
				if v != 1<<40 {
					t.Errorf("%s: wrote past the sums", what)
				}
			}
			if !bytes.Equal(bgr, before) {
				t.Errorf("%s: changed the picture", what)
			}
		}
	}
}

func TestBGR24LumaGridRejects(t *testing.T) {
	bgr := make([]byte, 8*4*3)
	luma := make([]byte, 8*4)
	sums := make([]uint64, 2*2*3)
	for name, c := range map[string]struct {
		luma, bgr    []byte
		w, h, gw, gh int
		sums         []uint64
		want         string
	}{
		"no width":        {luma, bgr, 0, 4, 2, 2, sums, "invalid picture dimensions 0×4"},
		"negative height": {luma, bgr, 8, -4, 2, 2, sums, "invalid picture dimensions"},
		"a side too long": {luma, bgr, 1 << 20, 4, 2, 2, sums, "invalid picture dimensions"},
		"no grid":         {luma, bgr, 8, 4, 0, 2, sums, "invalid grid 0×2"},
		"grid too fine":   {luma, bgr, 8, 4, 2, 1 << 12, sums, "invalid grid"},
		"short picture":   {luma, bgr[:95], 8, 4, 2, 2, sums, "95 bytes of BGR for 8×4, want 96"},
		"short luma":      {luma[:31], bgr, 8, 4, 2, 2, sums, "room for 31 luma bytes, want 32"},
		"short sums":      {luma, bgr, 8, 4, 2, 2, sums[:11], "room for 11 sums, want 12"},
		"nil picture":     {luma, nil, 8, 4, 2, 2, sums, "0 bytes of BGR"},
	} {
		err := BGR24LumaGrid(c.luma, c.bgr, c.w, c.h, c.gw, c.gh, c.sums)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error holding %q", name, err, c.want)
		}
	}
}

func BenchmarkBGR24LumaGrid(b *testing.B) {
	const w, h = 1920, 1080
	bgr := make([]byte, w*h*3)
	rand.New(rand.NewSource(1)).Read(bgr)
	luma := make([]byte, w*h)
	sums := make([]uint64, 32*18*3)
	b.SetBytes(w * h * 3)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if err := BGR24LumaGrid(luma, bgr, w, h, 32, 18, sums); err != nil {
			b.Fatal(err)
		}
	}
}
