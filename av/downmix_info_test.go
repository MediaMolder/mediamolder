// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"math"
	"testing"
)

// The choice of levels is the switch in config_output of
// libavfilter/af_aresample.c: the Lt/Rt pair and a matrix encoding for a
// stream that asks for an Lt/Rt or Pro Logic II downmix, the plain pair
// and no encoding for any other.
func TestDownmixInfo_MixLevels(t *testing.T) {
	base := DownmixInfo{
		CenterMixLevel: 0.841, CenterMixLevelLtRt: 0.5,
		SurroundMixLevel: 0.707, SurroundMixLevelLtRt: 0.25,
		LFEMixLevel: 0.3,
	}
	plain := MixLevels{Center: 0.841, Surround: 0.707, LFE: 0.3, MatrixEncoding: MatrixEncodingNone}
	for _, tc := range []struct {
		typ  DownmixType
		want MixLevels
	}{
		{DownmixTypeUnknown, plain},
		{DownmixTypeLoRo, plain},
		{DownmixTypeLtRt, MixLevels{Center: 0.5, Surround: 0.25, LFE: 0.3, MatrixEncoding: MatrixEncodingDolby}},
		{DownmixTypeDPLII, MixLevels{Center: 0.5, Surround: 0.25, LFE: 0.3, MatrixEncoding: MatrixEncodingDPLII}},
		{DownmixType(99), plain},
	} {
		d := base
		d.PreferredType = tc.typ
		got := d.MixLevels()
		if got == nil || *got != tc.want {
			t.Errorf("type %d: %+v, want %+v", tc.typ, got, tc.want)
		}
	}
}

func TestFrame_DownmixInfo(t *testing.T) {
	f, err := NewAudioFrame(SampleFmtFLTP, 6, 16, layoutTestRate)
	if err != nil {
		t.Fatalf("NewAudioFrame: %v", err)
	}
	defer f.Close()
	if di, ok := f.DownmixInfo(); ok || di != (DownmixInfo{}) {
		t.Fatalf("a new frame has downmix information: %+v", di)
	}

	want := DownmixInfo{
		PreferredType:  DownmixTypeDPLII,
		CenterMixLevel: 0.841, CenterMixLevelLtRt: 0.5,
		SurroundMixLevel: 0.707, SurroundMixLevelLtRt: 0,
		LFEMixLevel: 0.3,
	}
	if err := f.SetDownmixInfo(want); err != nil {
		t.Fatalf("SetDownmixInfo: %v", err)
	}
	if got, ok := f.DownmixInfo(); !ok || got != want {
		t.Errorf("after SetDownmixInfo: %+v, %v; want %+v", got, ok, want)
	}

	// A second call replaces the first: the frame keeps one entry.
	want.PreferredType, want.CenterMixLevel = DownmixTypeLoRo, 1
	if err := f.SetDownmixInfo(want); err != nil {
		t.Fatalf("SetDownmixInfo: %v", err)
	}
	if got, _ := f.DownmixInfo(); got != want {
		t.Errorf("after a second SetDownmixInfo: %+v, want %+v", got, want)
	}
	if n := len(f.SideData(FrameSideDataDownmixInfo)); n != 1 {
		t.Errorf("%d downmix side data entries, want 1", n)
	}

	// A reference to the frame carries it too.
	ref, err := f.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	defer ref.Close()
	if got, ok := ref.DownmixInfo(); !ok || got != want {
		t.Errorf("clone: %+v, %v; want %+v", got, ok, want)
	}

	f.RemoveSideData(FrameSideDataDownmixInfo)
	if _, ok := f.DownmixInfo(); ok {
		t.Error("downmix information is still there after its side data was removed")
	}

	// Side data too short to be an AVDownmixInfo is not read.
	if err := f.AddSideData(FrameSideDataDownmixInfo, []byte{1, 2, 3}); err != nil {
		t.Fatalf("AddSideData: %v", err)
	}
	if di, ok := f.DownmixInfo(); ok {
		t.Errorf("3 bytes of side data read as downmix information: %+v", di)
	}

	var none *Frame
	if _, ok := none.DownmixInfo(); ok {
		t.Error("nil frame has downmix information")
	}
	if none.SetDownmixInfo(want) == nil {
		t.Error("SetDownmixInfo on a nil frame returned no error")
	}
}

// The fixture is 0.1 s of E-AC-3 in 5.1(side) that asks for an Lt/Rt
// downmix with its own levels. Made with:
//
//	ffmpeg -f lavfi -i sine=frequency=440:duration=0.1:sample_rate=48000 \
//	       -af "pan=5.1(side)|c0=c0|c1=c0|c2=c0|c3=c0|c4=c0|c5=c0" \
//	       -c:a eac3 -b:a 192k -dmix_mode ltrt \
//	       -ltrt_cmixlev 0.5 -ltrt_surmixlev 0.5 \
//	       -loro_cmixlev 0.841 -loro_surmixlev 0.707 <file>
func TestFrame_DownmixInfoFromDecoder(t *testing.T) {
	input, err := OpenInputWithFormat("testdata/eac3_51_ltrt.eac3", "eac3", nil)
	if err != nil {
		t.Fatalf("OpenInputWithFormat: %v", err)
	}
	defer input.Close()
	dec, err := OpenDecoder(input, 0)
	if err != nil {
		t.Fatalf("OpenDecoder: %v", err)
	}
	defer dec.Close()
	pkt, _ := AllocPacket()
	defer pkt.Close()
	frame, _ := AllocFrame()
	defer frame.Close()

	frames := 0
	for {
		pkt.Unref()
		if err := input.ReadPacket(pkt); err != nil {
			if IsEOF(err) {
				break
			}
			t.Fatalf("ReadPacket: %v", err)
		}
		if err := dec.SendPacket(pkt); err != nil {
			t.Fatalf("SendPacket: %v", err)
		}
		for {
			if err := dec.ReceiveFrame(frame); err != nil {
				if IsEAgain(err) || IsEOF(err) {
					break
				}
				t.Fatalf("ReceiveFrame: %v", err)
			}
			frames++
			if got := frame.ChannelLayout(); got != "5.1(side)" {
				t.Fatalf("frame %d: layout %q, want 5.1(side)", frames, got)
			}
			di, ok := frame.DownmixInfo()
			if !ok {
				t.Fatalf("frame %d carries no downmix information", frames)
			}
			if di.PreferredType != DownmixTypeLtRt {
				t.Errorf("frame %d: preferred type %d, want Lt/Rt", frames, di.PreferredType)
			}
			for _, l := range []struct {
				name      string
				got, want float64
			}{
				{"centre", di.CenterMixLevel, 0.841},
				{"centre Lt/Rt", di.CenterMixLevelLtRt, 0.5},
				{"surround", di.SurroundMixLevel, 0.707},
				{"surround Lt/Rt", di.SurroundMixLevelLtRt, 0.5},
				{"LFE", di.LFEMixLevel, 0},
			} {
				if math.Abs(l.got-l.want) > 1e-3 {
					t.Errorf("frame %d: %s mix level %v, want %v", frames, l.name, l.got, l.want)
				}
			}
			m := di.MixLevels()
			if m.Center != di.CenterMixLevelLtRt || m.Surround != di.SurroundMixLevelLtRt ||
				m.MatrixEncoding != MatrixEncodingDolby {
				t.Errorf("frame %d: mix levels %+v do not follow the Lt/Rt request", frames, *m)
			}
			frame.Unref()
		}
	}
	if frames == 0 {
		t.Fatal("no frames decoded")
	}
}

// The levels a frame carries reach the mix through DownmixInfo.MixLevels.
func TestResampler_MixLevelsFromAFrame(t *testing.T) {
	const v = 0.5
	in := hotFrame(t, 6, "5.1(side)", chCentre, v)
	defer in.Close()
	if err := in.SetDownmixInfo(DownmixInfo{
		PreferredType:  DownmixTypeLoRo,
		CenterMixLevel: 0.25, CenterMixLevelLtRt: 1,
		SurroundMixLevel: 0.5, SurroundMixLevelLtRt: 1,
	}); err != nil {
		t.Fatalf("SetDownmixInfo: %v", err)
	}
	di, ok := in.DownmixInfo()
	if !ok {
		t.Fatal("the frame lost its downmix information")
	}

	// A resampler not given the levels ignores the frame's.
	l, r, err := toStereo(t, stereoFrom(t, ResamplerOptions{InChannelLayout: "5.1(side)"}), in)
	if err != nil {
		t.Fatalf("ConvertFrame: %v", err)
	}
	if def := float32(v * math.Sqrt2 / 2); !near(l, def) || !near(r, def) {
		t.Errorf("without MixLevels: left %v right %v, want %v in both", l, r, def)
	}

	l, r, err = toStereo(t, stereoFrom(t, ResamplerOptions{InChannelLayout: "5.1(side)", MixLevels: di.MixLevels()}), in)
	if err != nil {
		t.Fatalf("ConvertFrame: %v", err)
	}
	if want := float32(v * 0.25); !near(l, want) || !near(r, want) {
		t.Errorf("with the frame's levels: left %v right %v, want %v in both", l, r, want)
	}
}
