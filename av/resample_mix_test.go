// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"math"
	"testing"
)

// mixFrom51 mixes a 5.1(side) frame that is silent except for one channel
// to stereo, and returns the first left and right sample.
func mixFrom51(t *testing.T, mix *MixLevels, hot int, value float32) (left, right float32) {
	t.Helper()
	in := hotFrame(t, 6, "5.1(side)", hot, value)
	defer in.Close()
	l, r, err := toStereo(t, stereoFrom(t, ResamplerOptions{InChannelLayout: "5.1(side)", MixLevels: mix}), in)
	if err != nil {
		t.Fatalf("ConvertFrame: %v", err)
	}
	return l, r
}

// Channel order of 5.1(side): FL FR FC LFE SL SR.
const (
	chCentre = 2
	chLFE    = 3
	chSideL  = 4
)

func TestResampler_MixLevels(t *testing.T) {
	const v = 0.5
	sqrt1_2 := math.Sqrt2 / 2
	sqrt3_2 := math.Sqrt(1.5) // SQRT3_2 in libswresample/rematrix.c

	for _, tc := range []struct {
		name        string
		mix         *MixLevels
		hot         int
		left, right float64 // gain from the hot channel
	}{
		// libswresample's own levels: 1/sqrt(2) for centre and surround,
		// and no LFE.
		{"default centre", nil, chCentre, sqrt1_2, sqrt1_2},
		{"default surround", nil, chSideL, sqrt1_2, 0},
		{"default LFE", nil, chLFE, 0, 0},

		{"centre", &MixLevels{Center: 0.5, Surround: 0.25, LFE: 0.3}, chCentre, 0.5, 0.5},
		{"surround", &MixLevels{Center: 0.5, Surround: 0.25, LFE: 0.3}, chSideL, 0.25, 0},
		{"LFE", &MixLevels{Center: 0.5, Surround: 0.25, LFE: 0.3}, chLFE, 0.3 * sqrt1_2, 0.3 * sqrt1_2},

		// Zero is a level, not "not given": the stream leaves the channel out.
		{"zero centre", &MixLevels{Surround: 0.25}, chCentre, 0, 0},
		{"zero surround", &MixLevels{Center: 0.5}, chSideL, 0, 0},

		// A matrix encoding puts the surround channel on both sides, out of
		// phase on the left.
		{"Dolby surround", &MixLevels{Center: 0.5, Surround: 0.5, MatrixEncoding: MatrixEncodingDolby},
			chSideL, -0.5 * sqrt1_2, 0.5 * sqrt1_2},
		{"Pro Logic II surround", &MixLevels{Center: 0.5, Surround: 0.5, MatrixEncoding: MatrixEncodingDPLII},
			chSideL, -0.5 * sqrt3_2, 0.5 * sqrt1_2},
		{"Dolby centre", &MixLevels{Center: 0.5, Surround: 0.5, MatrixEncoding: MatrixEncodingDolby},
			chCentre, 0.5, 0.5},
	} {
		l, r := mixFrom51(t, tc.mix, tc.hot, v)
		wantL, wantR := float32(tc.left*v), float32(tc.right*v)
		if !near(l, wantL) || !near(r, wantR) {
			t.Errorf("%s: left %v right %v, want %v and %v", tc.name, l, r, wantL, wantR)
		}
	}
}

func TestNewResampler_MixLevelErrors(t *testing.T) {
	for name, mix := range map[string]MixLevels{
		"centre is not a number":   {Center: math.NaN()},
		"surround is not a number": {Surround: math.NaN()},
		"LFE is not a number":      {LFE: math.NaN()},
		"centre too high":          {Center: 32.5},
		"surround too low":         {Surround: -33},
		"LFE infinite":             {LFE: math.Inf(1)},
		"unknown matrix encoding":  {Center: 0.5, Surround: 0.5, MatrixEncoding: 99},
		"negative matrix encoding": {Center: 0.5, Surround: 0.5, MatrixEncoding: -1},
	} {
		mix := mix
		r, err := NewResampler(ResamplerOptions{
			InSampleRate: layoutTestRate, InSampleFmt: SampleFmtFLTP, InChannelLayout: "5.1(side)",
			OutSampleRate: layoutTestRate, OutSampleFmt: SampleFmtFLTP, OutChannels: 2,
			MixLevels: &mix,
		})
		if err == nil {
			r.Close()
			t.Errorf("%s: NewResampler accepted %+v", name, mix)
		}
	}
}
