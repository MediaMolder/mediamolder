// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package av

import (
	"errors"
	"fmt"
	"runtime"
	"testing"
)

// exportBenchScene is a textured picture that pans 3 pixels a frame, with a
// 12-pixel square every 96 pixels that moves the other way. The pan gives
// whole predicted macroblocks; the squares give split ones.
func exportBenchScene(n int, luma []byte, stride, w, h int) {
	pan(3)(n, luma, stride, w, h)
	for y0 := 40; y0+12 <= h; y0 += 96 {
		for x0 := 40 + 2*n; x0+12 <= w; x0 += 96 {
			for y := y0; y < y0+12; y++ {
				for x := x0; x < x0+12; x++ {
					luma[y*stride+x] = texture(4*(x-x0), 4*(y-y0), 7)
				}
			}
		}
	}
}

// exportBenchClip is the stream BenchmarkMotionVectorExport decodes: 48
// frames of 1920x1080 H.264, one IDR, two B-frames between anchors.
func exportBenchClip() clip {
	return clip{
		codec: "libx264", w: 1920, h: 1080, frames: 48,
		opts:  x264("scenecut=0", map[string]string{"preset": "veryfast", "bf": "2"}),
		paint: exportBenchScene,
	}
}

// exportBenchHEVCClip is the same scene as 48 frames of 1920x1080 HEVC, one
// intra frame, two B-frames between anchors.
func exportBenchHEVCClip() clip {
	return clip{
		codec: "libx265", w: 1920, h: 1080, frames: 48,
		opts:  x265("scenecut=0:bframes=2:b-adapt=0", map[string]string{"preset": "veryfast"}),
		paint: exportBenchScene,
	}
}

// decodeForBench decodes path and returns the frames and records it saw.
// read calls MotionVectors on every frame, as a caller of the export does.
func decodeForBench(b *testing.B, path string, opts DecoderOptions, read bool) (frames, records int) {
	in, err := OpenInput(path, nil)
	if err != nil {
		b.Fatalf("OpenInput: %v", err)
	}
	defer in.Close()
	dec, err := OpenDecoderWithOptions(in, 0, opts)
	if err != nil {
		b.Fatalf("OpenDecoderWithOptions: %v", err)
	}
	defer dec.Close()
	pkt, err := AllocPacket()
	if err != nil {
		b.Fatal(err)
	}
	defer pkt.Close()
	fr, err := AllocFrame()
	if err != nil {
		b.Fatal(err)
	}
	defer fr.Close()

	receive := func() {
		for dec.ReceiveFrame(fr) == nil {
			frames++
			if read {
				mv, err := fr.MotionVectors()
				if err != nil {
					b.Fatalf("MotionVectors: %v", err)
				}
				records += len(mv.Vectors)
			}
			fr.Unref()
		}
	}
	for {
		pkt.Unref()
		if err := in.ReadPacket(pkt); err != nil {
			break
		}
		if pkt.StreamIndex() != 0 {
			continue
		}
		if err := dec.SendPacket(pkt); err != nil {
			b.Fatalf("SendPacket: %v", err)
		}
		receive()
	}
	_ = dec.Flush()
	receive()
	return frames, records
}

// BenchmarkMotionVectorExport measures what the motion-vector export costs
// a software decode of 1920x1080 H.264: with the export off, with it on,
// and with it on and MotionVectors called on every frame. Each is reported
// per decoded frame. allocs/frame and B/frame count Go allocations; the
// decoder's own are in C and are not seen.
//
// export=off on a libavcodec with the patch, against the same on one
// without it, is what the patch costs a decode that does not use it.
// export=on without the patch is FFmpeg's own AVMotionVector export, and
// export=on+read is skipped there.
//
//	go test -run '^$' -bench MotionVectorExport -benchtime 20x -count 10 ./av
func BenchmarkMotionVectorExport(b *testing.B) {
	benchExport(b, exportBenchClip())
}

// BenchmarkMotionVectorExportHEVC is BenchmarkMotionVectorExport for
// 1920x1080 HEVC. FFmpeg has no export of its own for HEVC, so without the
// patch export=on is the same decode as export=off.
func BenchmarkMotionVectorExportHEVC(b *testing.B) {
	benchExport(b, exportBenchHEVCClip())
}

func benchExport(b *testing.B, c clip) {
	path := c.write(b)
	for _, threads := range []int{1, 4} {
		for _, mode := range []struct {
			name     string
			on, read bool
		}{
			{"off", false, false},
			{"on", true, false},
			{"on+read", true, true},
		} {
			b.Run(fmt.Sprintf("threads=%d/export=%s", threads, mode.name), func(b *testing.B) {
				opts := DecoderOptions{ThreadCount: threads, MotionVectors: mode.on}
				if mode.read {
					if !motionRefAvailable(b, path) {
						b.Skip("libavcodec was built without " + motionRefPatch)
					}
				}
				var frames, records int
				var before, after runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&before)
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					f, r := decodeForBench(b, path, opts, mode.read)
					frames += f
					records += r
				}
				b.StopTimer()
				runtime.ReadMemStats(&after)
				if frames != b.N*c.frames {
					b.Fatalf("decoded %d frames, want %d", frames, b.N*c.frames)
				}
				n := float64(frames)
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/n, "ns/frame")
				b.ReportMetric(float64(after.Mallocs-before.Mallocs)/n, "allocs/frame")
				b.ReportMetric(float64(after.TotalAlloc-before.TotalAlloc)/n, "B/frame")
				if mode.read {
					b.ReportMetric(float64(records)/n, "records/frame")
				}
			})
		}
	}
}

// motionRefAvailable reports whether the linked libavcodec attaches the
// patch's payload: whether a predicted frame of path returns records.
func motionRefAvailable(b *testing.B, path string) bool {
	in, err := OpenInput(path, nil)
	if err != nil {
		b.Fatalf("OpenInput: %v", err)
	}
	defer in.Close()
	dec, err := OpenDecoderWithOptions(in, 0, DecoderOptions{ThreadCount: 1, MotionVectors: true})
	if err != nil {
		b.Fatalf("OpenDecoderWithOptions: %v", err)
	}
	defer dec.Close()
	pkt, err := AllocPacket()
	if err != nil {
		b.Fatal(err)
	}
	defer pkt.Close()
	fr, err := AllocFrame()
	if err != nil {
		b.Fatal(err)
	}
	defer fr.Close()
	for {
		pkt.Unref()
		if err := in.ReadPacket(pkt); err != nil {
			return false
		}
		if pkt.StreamIndex() != 0 || dec.SendPacket(pkt) != nil {
			continue
		}
		for dec.ReceiveFrame(fr) == nil {
			mv, err := fr.MotionVectors()
			fr.Unref()
			if errors.Is(err, ErrMotionRefUnavailable) {
				return false
			}
			if err == nil && len(mv.Vectors) > 0 {
				return true
			}
		}
	}
}
