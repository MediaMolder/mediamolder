// Copyright (C) 2025-2026 MediaMolder contributors.
// SPDX-License-Identifier: LGPL-2.1-or-later

package lookahead

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	imgmath "github.com/MediaMolder/MediaMolder/lookahead/internal"
)

// makeGrayFrame returns a packed luma plane of width×height filled with v.
func makeGrayFrame(width, height int, v byte) []byte {
	b := make([]byte, width*height)
	if v != 0 {
		bytes.Repeat([]byte{v}, 1) // force import used
		for i := range b {
			b[i] = v
		}
	}
	return b
}

// makeNoiseFrame returns a frame with a simple deterministic pattern.
func makeNoiseFrame(width, height int) []byte {
	b := make([]byte, width*height)
	for i := range b {
		b[i] = byte(i*7+13) & 0xFF
	}
	return b
}

func TestNewLookaheadScanner_Valid(t *testing.T) {
	s, err := NewLookaheadScanner(40)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.Matrix().L != 40 {
		t.Fatalf("L = %d, want 40", s.Matrix().L)
	}
}

func TestNewLookaheadScanner_InvalidL(t *testing.T) {
	for _, l := range []int{0, -1, imgmath.MaxLag + 1} {
		if _, err := NewLookaheadScanner(l); err == nil {
			t.Errorf("L=%d: expected error, got nil", l)
		}
	}
}

func TestLookaheadScanner_SingleFrame(t *testing.T) {
	s, _ := NewLookaheadScanner(5)
	luma := makeGrayFrame(64, 64, 128)
	if err := s.AddFrame(luma, 64, 64, 64); err != nil {
		t.Fatalf("AddFrame: %v", err)
	}
	m := s.Matrix()
	if m.N != 1 {
		t.Fatalf("N = %d, want 1", m.N)
	}
	// First frame has no references: all ratios must be zero.
	for k, r := range m.Ratio[0] {
		if r != 0 {
			t.Errorf("Ratio[0][%d] = %g, want 0", k, r)
		}
	}
}

func TestLookaheadScanner_MatrixDimensions(t *testing.T) {
	const N, L = 8, 4
	s, _ := NewLookaheadScanner(L)
	luma := makeNoiseFrame(64, 64)
	for i := 0; i < N; i++ {
		if err := s.AddFrame(luma, 64, 64, 64); err != nil {
			t.Fatalf("AddFrame %d: %v", i, err)
		}
	}
	m := s.Matrix()
	if m.N != N {
		t.Fatalf("N = %d, want %d", m.N, N)
	}
	if len(m.IntraCost) != N {
		t.Fatalf("len(IntraCost) = %d, want %d", len(m.IntraCost), N)
	}
	if len(m.InterCost) != N {
		t.Fatalf("len(InterCost) = %d, want %d", len(m.InterCost), N)
	}
	if len(m.Ratio) != N {
		t.Fatalf("len(Ratio) = %d, want %d", len(m.Ratio), N)
	}
	for j := 0; j < N; j++ {
		if len(m.InterCost[j]) != L {
			t.Errorf("len(InterCost[%d]) = %d, want %d", j, len(m.InterCost[j]), L)
		}
		if len(m.Ratio[j]) != L {
			t.Errorf("len(Ratio[%d]) = %d, want %d", j, len(m.Ratio[j]), L)
		}
	}
}

func TestLookaheadScanner_IdenticalFrames_LowRatio(t *testing.T) {
	// Adjacent identical frames should have Ratio[1][0] ≪ 1 (highly predictable).
	s, _ := NewLookaheadScanner(5)
	luma := makeGrayFrame(64, 64, 128)
	for i := 0; i < 3; i++ {
		if err := s.AddFrame(luma, 64, 64, 64); err != nil {
			t.Fatalf("AddFrame %d: %v", i, err)
		}
	}
	m := s.Matrix()
	// Frame 1 vs frame 0: ratio should be small (zero residual).
	// With accurate x264 lam=1, lowres_pen=4, intra_pen=5: floor = 4/(5+4)≈0.444
	// ≤ 0.5 is safe upper bound for identical.
	if r := m.Ratio[1][0]; r > 0.5 {
		t.Errorf("Ratio[1][0] = %g, want ≤ 0.5 (identical frames)", r)
	}
}

func TestLookaheadScanner_DifferentFrames_HighRatio(t *testing.T) {
	// Two uncorrelated frames: Ratio[1][0] should be near 1 or exceed it.
	s, _ := NewLookaheadScanner(5)
	f0 := makeGrayFrame(64, 64, 0)   // all black
	f1 := makeGrayFrame(64, 64, 255) // all white
	for _, f := range [][]byte{f0, f1} {
		if err := s.AddFrame(f, 64, 64, 64); err != nil {
			t.Fatalf("AddFrame: %v", err)
		}
	}
	m := s.Matrix()
	if r := m.Ratio[1][0]; r < 0.5 {
		t.Errorf("Ratio[1][0] = %g, want ≥ 0.5 (very different frames)", r)
	}
}

func TestLookaheadScanner_EarlyFramesZeroUnusedLags(t *testing.T) {
	// Frame j < L should have zeros for lags k ≥ j (no reference available).
	const L = 5
	s, _ := NewLookaheadScanner(L)
	luma := makeNoiseFrame(64, 64)
	// Add 3 frames (indices 0,1,2).
	for i := 0; i < 3; i++ {
		_ = s.AddFrame(luma, 64, 64, 64)
	}
	m := s.Matrix()
	// Frame 2 has refs at k=0 (frame 1) and k=1 (frame 0); k≥2 must be zero.
	for k := 2; k < L; k++ {
		if r := m.Ratio[2][k]; r != 0 {
			t.Errorf("Ratio[2][%d] = %g, want 0 (no reference at that lag)", k, r)
		}
	}
}

func TestLookaheadScanner_RingBufferWraps(t *testing.T) {
	// Add L+2 frames; the scanner must still compute valid ratios.
	const L = 3
	s, _ := NewLookaheadScanner(L)
	luma := makeGrayFrame(64, 64, 100)
	for i := 0; i < L+2; i++ {
		if err := s.AddFrame(luma, 64, 64, 64); err != nil {
			t.Fatalf("AddFrame %d: %v", i, err)
		}
	}
	m := s.Matrix()
	if m.N != L+2 {
		t.Fatalf("N = %d, want %d", m.N, L+2)
	}
	// All adjacent-frame ratios should still be near 0 (identical frames).
	for j := 1; j < m.N; j++ {
		if r := m.Ratio[j][0]; r > 0.5 {
			t.Errorf("Ratio[%d][0] = %g after ring wrap, want ≤ 0.5", j, r)
		}
	}
}

// shiftedFrame returns a textured frame moved i pixels to the right, so
// consecutive frames have real motion to search.
func shiftedFrame(width, height, i int) []byte {
	b := make([]byte, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			u := x - i
			b[y*width+x] = byte((u*u/7 + y*y/5 + u*y/3) & 0xFF)
		}
	}
	return b
}

func TestLookaheadScanner_AddFrameFuncMatchesAddFrame(t *testing.T) {
	const w, h, n = 96, 64, 24
	lags := []int{1, 3, 5}
	scan := func(deferred bool) *CostMatrix {
		s, err := NewLookaheadScannerWithLags(lags)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < n; i++ {
			luma := shiftedFrame(w, h, i)
			if !deferred {
				err = s.AddFrame(luma, w, h, w)
			} else {
				// Odd frames build late, so their followers have to wait.
				late := i%2 == 1
				err = s.AddFrameFunc(func() ([]byte, int, int, int, error) {
					if late {
						time.Sleep(2 * time.Millisecond)
					}
					return luma, w, h, w, nil
				})
			}
			if err != nil {
				t.Fatalf("frame %d: %v", i, err)
			}
		}
		if err := s.Err(); err != nil {
			t.Fatal(err)
		}
		return s.Matrix()
	}
	want, got := scan(false), scan(true)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("deferred scan differs from AddFrame scan\n got %+v\nwant %+v", got, want)
	}
	if got.Ratio[n-1][0] == 0 || len(got.Thumb[n-1]) == 0 || got.AvgLuma[n-1] == 0 {
		t.Fatalf("last row not measured: ratio %v avgLuma %v thumb len %d",
			got.Ratio[n-1], got.AvgLuma[n-1], len(got.Thumb[n-1]))
	}
}

func TestLookaheadScanner_AddFrameFuncReportsPrepError(t *testing.T) {
	const w, h, bad = 96, 64, 3
	s, err := NewLookaheadScannerWithLags([]int{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	s.RetainAllLowres()
	boom := errors.New("no picture")
	for i := 0; i < 8; i++ {
		luma := shiftedFrame(w, h, i)
		fail := i == bad
		if err := s.AddFrameFunc(func() ([]byte, int, int, int, error) {
			if fail {
				return nil, 0, 0, 0, boom
			}
			return luma, w, h, w, nil
		}); err != nil && !errors.Is(err, boom) {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	if err := s.Err(); !errors.Is(err, boom) || !strings.Contains(err.Error(), "frame 3") {
		t.Fatalf("Err() = %v, want the frame 3 failure", err)
	}
	called := false
	err = s.AddFrameFunc(func() ([]byte, int, int, int, error) {
		called = true
		return nil, 0, 0, 0, nil
	})
	if !errors.Is(err, boom) || called {
		t.Fatalf("after a failure: err %v, prep called %v; want the failure and no call", err, called)
	}
}
