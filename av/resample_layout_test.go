// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"math"
	"testing"
)

const layoutTestRate = 48000

// hotFrame returns a planar float frame that is silent except for a
// constant in one channel. An empty layout keeps the default for the
// channel count.
func hotFrame(t *testing.T, channels int, layout string, hot int, value float32) *Frame {
	t.Helper()
	f, err := NewAudioFrame(SampleFmtFLTP, channels, 256, layoutTestRate)
	if err != nil {
		t.Fatalf("NewAudioFrame: %v", err)
	}
	for ch := 0; ch < channels; ch++ {
		p := f.SamplePlaneF32(ch)
		for i := range p {
			p[i] = 0
			if ch == hot {
				p[i] = value
			}
		}
	}
	if layout != "" {
		if err := f.SetChannelLayout(layout); err != nil {
			t.Fatalf("SetChannelLayout(%q): %v", layout, err)
		}
	}
	return f
}

// toStereo converts in with r and returns the first left and right sample.
func toStereo(t *testing.T, r *Resampler, in *Frame) (left, right float32, err error) {
	t.Helper()
	out, aerr := AllocFrame()
	if aerr != nil {
		t.Fatalf("AllocFrame: %v", aerr)
	}
	defer out.Close()
	out.SetAudioParams(SampleFmtFLTP, 2, layoutTestRate)
	if err := r.ConvertFrame(out, in); err != nil {
		return 0, 0, err
	}
	l, rt := out.SamplePlaneF32(0), out.SamplePlaneF32(1)
	if len(l) == 0 || len(rt) == 0 {
		t.Fatalf("no samples converted")
	}
	return l[0], rt[0], nil
}

func stereoFrom(t *testing.T, opts ResamplerOptions) *Resampler {
	t.Helper()
	opts.InSampleRate, opts.InSampleFmt = layoutTestRate, SampleFmtFLTP
	opts.OutSampleRate, opts.OutSampleFmt, opts.OutChannels = layoutTestRate, SampleFmtFLTP, 2
	r, err := NewResampler(opts)
	if err != nil {
		t.Fatalf("NewResampler(%+v): %v", opts, err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-5 }

// Three channels default to "2.1": the third is LFE, which libswresample
// leaves out of a stereo mix. In "3.0" the third is the centre, mixed into
// both sides at 1/sqrt(2). A resampler given only a channel count therefore
// drops the centre of a 3.0 stream; one given the layout keeps it.
func TestResampler_NamedLayoutChangesTheDownmix(t *testing.T) {
	const v = 0.5
	centre := float32(v * math.Sqrt2 / 2)

	in := hotFrame(t, 3, "3.0", 2, v)
	defer in.Close()
	l, r, err := toStereo(t, stereoFrom(t, ResamplerOptions{InChannelLayout: "3.0"}), in)
	if err != nil {
		t.Fatalf("3.0 frame into a 3.0 resampler: %v", err)
	}
	if !near(l, centre) || !near(r, centre) {
		t.Errorf("3.0: left %v right %v, want %v in both", l, r, centre)
	}

	def := hotFrame(t, 3, "", 2, v)
	defer def.Close()
	if got := def.ChannelLayout(); got != "2.1" {
		t.Fatalf("default layout for 3 channels is %q, want 2.1", got)
	}
	l, r, err = toStereo(t, stereoFrom(t, ResamplerOptions{InChannels: 3}), def)
	if err != nil {
		t.Fatalf("2.1 frame into a 3-channel resampler: %v", err)
	}
	if !near(l, 0) || !near(r, 0) {
		t.Errorf("2.1: left %v right %v, want silence: the third channel is LFE", l, r)
	}
}

// "5.1(side)" is not the default for 6 channels. Named, its frames are
// accepted as they are. The left surround channel reaches the left output at
// 1/sqrt(2), the level libswresample also uses for the back pair of "5.1".
func TestResampler_NamedLayoutAcceptsItsFrames(t *testing.T) {
	const v = 0.5
	in := hotFrame(t, 6, "5.1(side)", 4, v)
	defer in.Close()
	l, r, err := toStereo(t, stereoFrom(t, ResamplerOptions{InChannelLayout: "5.1(side)"}), in)
	if err != nil {
		t.Fatalf("5.1(side) frame into a 5.1(side) resampler: %v", err)
	}
	if want := float32(v * math.Sqrt2 / 2); !near(l, want) || !near(r, 0) {
		t.Errorf("left %v right %v, want %v and 0", l, r, want)
	}
}

// A frame in another layout than the resampler's is still refused, with or
// without a name: only a bare channel count is filled in.
func TestResampler_OtherLayoutIsRefused(t *testing.T) {
	side := hotFrame(t, 6, "5.1(side)", 4, 0.5)
	defer side.Close()
	if _, _, err := toStereo(t, stereoFrom(t, ResamplerOptions{InChannels: 6}), side); err == nil {
		t.Error("a 5.1(side) frame was accepted by a resampler set up for 6 channels (5.1)")
	}
	back := hotFrame(t, 6, "", 4, 0.5)
	defer back.Close()
	if _, _, err := toStereo(t, stereoFrom(t, ResamplerOptions{InChannelLayout: "5.1(side)"}), back); err == nil {
		t.Error("a 5.1 frame was accepted by a resampler set up for 5.1(side)")
	}
}

// A frame whose layout is a bare channel count is read in the resampler's
// input layout. It used to be refused as changed input.
func TestResampler_BareChannelCountTakesTheInputLayout(t *testing.T) {
	const v = 0.5
	centre := float32(v * math.Sqrt2 / 2)
	cases := []struct {
		name string
		opts ResamplerOptions
		want float32
	}{
		{"count only", ResamplerOptions{InChannels: 3}, 0},                            // read as 2.1
		{"named", ResamplerOptions{InChannelLayout: "3.0"}, centre},                   // read as 3.0
		{"named as a bare count", ResamplerOptions{InChannelLayout: "3 channels"}, 0}, // swr_init takes the default
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := hotFrame(t, 3, "3 channels", 2, v)
			defer in.Close()
			if in.ChannelLayoutSpecified() {
				t.Fatal("test frame has a named layout")
			}
			l, r, err := toStereo(t, stereoFrom(t, tc.opts), in)
			if err != nil {
				t.Fatalf("ConvertFrame: %v", err)
			}
			if !near(l, tc.want) || !near(r, tc.want) {
				t.Errorf("left %v right %v, want %v in both", l, r, tc.want)
			}
			if in.ChannelLayoutSpecified() || in.ChannelLayout() != "3 channels" {
				t.Errorf("ConvertFrame changed the source frame's layout to %q", in.ChannelLayout())
			}
		})
	}

	// The count must match: a 3-channel frame is not read as stereo.
	in := hotFrame(t, 3, "3 channels", 2, v)
	defer in.Close()
	if _, _, err := toStereo(t, stereoFrom(t, ResamplerOptions{InChannels: 2}), in); err == nil {
		t.Error("a 3-channel frame was accepted by a stereo resampler")
	}
}

func TestResampler_NamedOutputLayout(t *testing.T) {
	in, err := NewAudioFrame(SampleFmtFLTP, 2, 64, layoutTestRate)
	if err != nil {
		t.Fatalf("NewAudioFrame: %v", err)
	}
	defer in.Close()
	for ch := 0; ch < 2; ch++ {
		p := in.SamplePlaneF32(ch)
		for i := range p {
			p[i] = 0.25
		}
	}
	r, err := NewResampler(ResamplerOptions{
		InSampleRate: layoutTestRate, InSampleFmt: SampleFmtFLTP, InChannels: 2,
		OutSampleRate: layoutTestRate, OutSampleFmt: SampleFmtFLTP, OutChannelLayout: "5.1(side)",
	})
	if err != nil {
		t.Fatalf("NewResampler: %v", err)
	}
	defer r.Close()

	out, _ := AllocFrame()
	defer out.Close()
	out.SetAudioParams(SampleFmtFLTP, 6, layoutTestRate)
	if err := r.ConvertFrame(out, in); err == nil {
		t.Fatal("an output frame labelled 5.1 was accepted by a 5.1(side) resampler")
	}
	if err := out.SetChannelLayout("5.1(side)"); err != nil {
		t.Fatalf("SetChannelLayout: %v", err)
	}
	if err := r.ConvertFrame(out, in); err != nil {
		t.Fatalf("ConvertFrame: %v", err)
	}
	if out.Channels() != 6 || out.ChannelLayout() != "5.1(side)" || out.NbSamples() != 64 {
		t.Errorf("out: %d channels, layout %q, %d samples; want 6, 5.1(side), 64", out.Channels(), out.ChannelLayout(), out.NbSamples())
	}
}

func TestNewResampler_LayoutErrors(t *testing.T) {
	base := ResamplerOptions{
		InSampleRate: layoutTestRate, InSampleFmt: SampleFmtFLTP, InChannels: 2,
		OutSampleRate: layoutTestRate, OutSampleFmt: SampleFmtFLTP, OutChannels: 2,
	}
	bad := map[string]func(*ResamplerOptions){
		"unknown input name":     func(o *ResamplerOptions) { o.InChannelLayout = "nonsense" },
		"unknown output name":    func(o *ResamplerOptions) { o.OutChannelLayout = "nonsense" },
		"input count disagrees":  func(o *ResamplerOptions) { o.InChannelLayout = "5.1(side)" },
		"output count disagrees": func(o *ResamplerOptions) { o.OutChannelLayout = "mono" },
		"no input layout at all": func(o *ResamplerOptions) { o.InChannels = 0 },
		"negative input count": func(o *ResamplerOptions) {
			o.InChannelLayout, o.InChannels = "stereo", -1
		},
		"negative output count": func(o *ResamplerOptions) {
			o.OutChannelLayout, o.OutChannels = "stereo", -1
		},
		"no output layout at all": func(o *ResamplerOptions) { o.OutChannels = 0 },
	}
	for name, change := range bad {
		opts := base
		change(&opts)
		if r, err := NewResampler(opts); err == nil {
			r.Close()
			t.Errorf("%s: NewResampler accepted %+v", name, opts)
		}
	}

	// A name and a count that agree, and a name alone, are both accepted.
	for _, opts := range []ResamplerOptions{
		{InSampleRate: layoutTestRate, InSampleFmt: SampleFmtFLTP, InChannels: 6, InChannelLayout: "5.1(side)",
			OutSampleRate: layoutTestRate, OutSampleFmt: SampleFmtFLTP, OutChannels: 2, OutChannelLayout: "stereo"},
		{InSampleRate: layoutTestRate, InSampleFmt: SampleFmtFLTP, InChannelLayout: "5.1(side)",
			OutSampleRate: layoutTestRate, OutSampleFmt: SampleFmtFLTP, OutChannelLayout: "mono"},
	} {
		r, err := NewResampler(opts)
		if err != nil {
			t.Errorf("NewResampler(%+v): %v", opts, err)
			continue
		}
		r.Close()
	}
}

func TestFrame_ChannelLayout(t *testing.T) {
	f, err := NewAudioFrame(SampleFmtFLTP, 6, 16, layoutTestRate)
	if err != nil {
		t.Fatalf("NewAudioFrame: %v", err)
	}
	defer f.Close()
	if got := f.ChannelLayout(); got != "5.1" {
		t.Errorf("a new 6-channel frame: layout %q, want 5.1", got)
	}
	for _, name := range []string{"5.1(side)", "hexagonal", "6 channels"} {
		if err := f.SetChannelLayout(name); err != nil {
			t.Fatalf("SetChannelLayout(%q): %v", name, err)
		}
		if got := f.ChannelLayout(); got != name {
			t.Errorf("after SetChannelLayout(%q): %q", name, got)
		}
		if f.Channels() != 6 {
			t.Errorf("%s: %d channels, want 6", name, f.Channels())
		}
	}
	if f.ChannelLayoutSpecified() {
		t.Error(`"6 channels" counts as a named layout`)
	}
	if err := f.SetChannelLayout("nonsense"); err == nil {
		t.Error("SetChannelLayout accepted an unknown name")
	}
	if got := f.ChannelLayout(); got != "6 channels" {
		t.Errorf("a failed SetChannelLayout changed the layout to %q", got)
	}

	stereo, _ := NewAudioFrame(SampleFmtFLTP, 2, 16, layoutTestRate)
	defer stereo.Close()
	if got := stereo.ChannelLayout(); got != "stereo" {
		t.Errorf("a new 2-channel frame: layout %q, want stereo", got)
	}

	var none *Frame
	if none.ChannelLayout() != "" || none.SetChannelLayout("stereo") == nil {
		t.Error("nil frame: want an empty layout and an error from SetChannelLayout")
	}
	video, _ := NewVideoFrame(16, 16, PixFmtByName("yuv420p"))
	defer video.Close()
	if got := video.ChannelLayout(); got != "" {
		t.Errorf("a video frame has layout %q", got)
	}
}

// A layout with no standard name is described by listing its channels, which
// runs past any short fixed buffer. The name must come back whole, because a
// cut one names a different layout or none.
func TestFrame_ChannelLayoutLongName(t *testing.T) {
	const list = "FL+FR+FC+LFE+BL+BR+FLC+FRC+BC+SL+SR+TC+TFL+TFC+TFR+TBL+TBC+TBR+" +
		"DL+DR+WL+WR+SDL+SDR+LFE2+TSL+TSR+BFC+BFL+BFR+SSL+SSR+TTL+TTR"
	const want = "34 channels (" + list + ")"

	f, err := AllocFrame()
	if err != nil {
		t.Fatalf("AllocFrame: %v", err)
	}
	defer f.Close()
	if err := f.SetChannelLayout(list); err != nil {
		t.Fatalf("SetChannelLayout: %v", err)
	}
	got := f.ChannelLayout()
	if got != want {
		t.Fatalf("layout name is %d bytes:\n got %q\nwant %q", len(got), got, want)
	}

	// The name is one the resampler and SetChannelLayout take.
	other, err := AllocFrame()
	if err != nil {
		t.Fatalf("AllocFrame: %v", err)
	}
	defer other.Close()
	if err := other.SetChannelLayout(got); err != nil {
		t.Fatalf("SetChannelLayout(%q): %v", got, err)
	}
	if other.Channels() != 34 || other.ChannelLayout() != want {
		t.Errorf("round trip: %d channels, layout %q", other.Channels(), other.ChannelLayout())
	}
}
