package detectors

// TestReference compares every detector with results produced by the real
// PySceneDetect on the same frames. See testdata/reference/gen_reference.py
// for how the reference files are made.

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	psd "github.com/MediaMolder/MediaMolder/go_scene_detect"
	imgmath "github.com/MediaMolder/MediaMolder/go_scene_detect/internal"
)

type refClip struct {
	Name   string  `json:"name"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	FPS    float64 `json:"fps"`
	Frames int     `json:"frames"`
	Runs   []struct {
		Name     string                `json:"name"`
		Detector string                `json:"detector"`
		Params   map[string]any        `json:"params"`
		Cuts     []int64               `json:"cuts"`
		Metrics  map[string][]*float64 `json:"metrics"`
	} `json:"runs,omitempty"`
}

// refResize is the checksum of one cv2.resize call on a noise image.
type refResize struct {
	SW     int    `json:"sw"`
	SH     int    `json:"sh"`
	DW     int    `json:"dw"`
	DH     int    `json:"dh"`
	CN     int    `json:"cn"`
	Interp string `json:"interp"`
	Seed   uint32 `json:"seed"`
	CRC32  uint32 `json:"crc32"`
}

type refFile struct {
	SceneDetect string      `json:"scenedetect"`
	OpenCV      string      `json:"opencv"`
	Machine     string      `json:"machine"`
	Resize      []refResize `json:"resize"`
	Clips       []refClip   `json:"clips"`
}

// refBuild picks the OpenCV build that made a reference file. ok is false
// for a build whose arithmetic has not been ported.
func refBuild(ref refFile) (build psd.OpenCVBuild, ok bool) {
	if m := strings.ToLower(ref.Machine); m != "arm64" && m != "aarch64" {
		return psd.OpenCVGeneric, true
	}
	// The downscale of an AArch64 build depends on the KleidiCV release it
	// was built against, so each OpenCV minor version is its own build.
	// Before 5.0 the downscale was OpenCV's own code, which no OpenCVBuild
	// pairs with the AArch64 colour conversion.
	v := strings.SplitN(ref.OpenCV, ".", 3)
	major, _ := strconv.Atoi(v[0])
	minor := -1
	if len(v) > 1 {
		minor, _ = strconv.Atoi(v[1])
	}
	switch {
	case major == 5 && minor == 0:
		return psd.OpenCV50ARM64, true
	case major == 5 && minor == 1:
		return psd.OpenCV51ARM64, true
	}
	return psd.OpenCVGeneric, false
}

// refResizeLinear and refResizeArea resize the way the build does.
func refResizeLinear(src []byte, sw, sh, cn, dw, dh int, build psd.OpenCVBuild) []byte {
	kernel := imgmath.ResizeGeneric
	switch build {
	case psd.OpenCV50ARM64:
		kernel = imgmath.ResizeKleidiCV2603
	case psd.OpenCV51ARM64:
		kernel = imgmath.ResizeKleidiCV2609
	}
	return imgmath.ResizeLinearKernel(src, sw, sh, cn, dw, dh, kernel)
}

func refResizeArea(src []byte, sw, sh, cn, dw, dh int, build psd.OpenCVBuild) []byte {
	if build.IsARM64() {
		return imgmath.ResizeAreaFused(src, sw, sh, cn, dw, dh)
	}
	return imgmath.ResizeArea(src, sw, sh, cn, dw, dh)
}

// refNoise makes n pseudo-random bytes, the same ones as noise() in
// gen_reference.py.
func refNoise(n int, seed uint32) []byte {
	out := make([]byte, n)
	for i := range out {
		h := uint32(i)*0x9E3779B1 + seed*0x85EBCA77
		h ^= h >> 15
		h *= 0x2C1B3C6D
		h ^= h >> 12
		h *= 0x297A2D39
		h ^= h >> 15
		out[i] = byte(h >> 24)
	}
	return out
}

// refHash is a small integer mixer; the clips must be reproducible bit for
// bit, so nothing here uses floating point or math/rand.
func refHash(x, y, seed uint32) uint32 {
	h := x*0x9E3779B1 ^ y*0x85EBCA77 ^ seed*0xC2B2AE3D
	h ^= h >> 15
	h *= 0x2C1B3C6D
	h ^= h >> 12
	h *= 0x297A2D39
	h ^= h >> 15
	return h
}

func clampByte(v int) byte { return byte(max(0, min(255, v))) }

// refScene draws frame t of a synthetic shot: colour gradients that pan one
// pixel per frame, fixed-pattern noise, and a box moving across the frame.
func refScene(seed uint32, w, h, t int) []byte {
	bgr := make([]byte, w*h*3)
	s := int(seed)
	boxX, boxY := (20+3*t+s*37)%w, (h/5+s*29)%(h-h/4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			gx := ((x + t) * 255 / w) & 255
			gy := y * 255 / h
			n := int(refHash(uint32(x+t), uint32(y), seed) % 24)
			var b, g, r int
			switch seed % 4 {
			case 0:
				b, g, r = gx, gy, 255-gy
			case 1:
				b, g, r = 255-gx/2, gx, gy/3
			case 2:
				b, g, r = gy/4, 64+gx/2, 200-gy/2
			default:
				b, g, r = (gx+gy)/2, 255-gx, gx/3+gy/2
			}
			if x >= boxX && x < boxX+w/8 && y >= boxY && y < boxY+h/4 {
				b, g, r = 240-s*40, 30+s*50, 220
			}
			i := (y*w + x) * 3
			bgr[i], bgr[i+1], bgr[i+2] = clampByte(b+n), clampByte(g+n), clampByte(r+n)
		}
	}
	return bgr
}

// refFade scales every channel by num/den.
func refFade(bgr []byte, num, den int) []byte {
	out := make([]byte, len(bgr))
	for i, v := range bgr {
		out[i] = byte(int(v) * num / den)
	}
	return out
}

func refSolid(w, h int, v byte) []byte {
	out := make([]byte, w*h*3)
	for i := range out {
		out[i] = v
	}
	return out
}

// refClipFrames returns the frames of a named clip.
func refClipFrames(c refClip) [][]byte {
	w, h := c.Width, c.Height
	var f [][]byte
	shot := func(seed uint32, from, n int) {
		for t := 0; t < n; t++ {
			f = append(f, refScene(seed, w, h, from+t))
		}
	}
	switch c.Name {
	case "cuts_fades": // hard cuts, a fade through black, a one-frame flash
		shot(1, 0, 25)
		shot(2, 0, 25) // cut at 25
		for k := 7; k >= 0; k-- {
			f = append(f, refFade(refScene(2, w, h, 25+7-k), k, 8))
		}
		for i := 0; i < 8; i++ {
			f = append(f, refSolid(w, h, 0))
		}
		for k := 1; k <= 8; k++ {
			f = append(f, refFade(refScene(3, w, h, k), k, 8))
		}
		shot(3, 9, 24)
		f = append(f, refSolid(w, h, 255)) // flash
		shot(3, 34, 19)
		shot(4, 0, 15) // cut
		shot(5, 0, 12) // cut 15 frames later
		shot(6, 0, 10) // cut 12 frames later: inside min_scene_len
	case "exact_half": // 2× reduction: OpenCV's box-filter special case
		shot(7, 0, 18)
		shot(8, 0, 18)
		for k := 5; k >= 0; k-- {
			f = append(f, refFade(refScene(8, w, h, 18), k, 6))
		}
	case "small_odd": // no downscale; width not a multiple of 8
		shot(9, 0, 16)
		shot(10, 0, 5) // cut, then another 5 frames later
		shot(11, 0, 20)
		for i := 0; i < 4; i++ {
			f = append(f, refSolid(w, h, 250))
		}
		shot(11, 20, 6)
	}
	return f
}

var refClips = []refClip{
	{Name: "cuts_fades", Width: 480, Height: 270, FPS: 25},
	{Name: "exact_half", Width: 512, Height: 288, FPS: 30},
	{Name: "small_odd", Width: 203, Height: 120, FPS: 24},
}

func refNum(p map[string]any, key string, def float64) float64 {
	if v, ok := p[key].(float64); ok {
		return v
	}
	return def
}

func refBool(p map[string]any, key string) bool {
	b, _ := p[key].(bool)
	return b
}

func refWeights(p map[string]any) ContentWeights {
	arr, ok := p["weights"].([]any)
	if !ok || len(arr) != 4 {
		return DefaultContentWeights
	}
	return ContentWeights{
		DeltaHue: arr[0].(float64), DeltaSat: arr[1].(float64),
		DeltaLum: arr[2].(float64), DeltaEdges: arr[3].(float64),
	}
}

// refDetector builds the detector a reference run describes, with
// PySceneDetect's defaults for everything the run does not set.
func refDetector(kind string, p map[string]any) (psd.SceneDetector, error) {
	minLen := int(refNum(p, "min_scene_len", 15))
	switch kind {
	case "content":
		weights := refWeights(p)
		if refBool(p, "luma_only") {
			weights = LumaOnlyWeights
		}
		mode := psd.FlashFilterModeMerge
		if p["filter_mode"] == "suppress" {
			mode = psd.FlashFilterModeSuppress
		}
		d, err := NewContentDetector(refNum(p, "threshold", 27), minLen, weights,
			int(refNum(p, "kernel_size", 0)), mode)
		return d, err
	case "adaptive":
		d, err := NewAdaptiveDetector(refNum(p, "adaptive_threshold", 3), minLen,
			int(refNum(p, "window_width", 2)), refNum(p, "min_content_val", 15),
			refWeights(p), refBool(p, "luma_only"), int(refNum(p, "kernel_size", 0)))
		return d, err
	case "threshold":
		method := ThresholdMethodFloor
		if p["method"] == "ceiling" {
			method = ThresholdMethodCeiling
		}
		return NewThresholdDetector(refNum(p, "threshold", 12), minLen, refNum(p, "fade_bias", 0),
			refBool(p, "add_final_scene"), method, int(refNum(p, "min_out_length", 0)))
	case "histogram":
		return NewHistogramDetector(refNum(p, "threshold", 0.20), int(refNum(p, "bins", 128)), minLen)
	case "hash":
		return NewHashDetector(refNum(p, "threshold", 0.35), minLen,
			int(refNum(p, "size", 8)), int(refNum(p, "lowpass", 2)))
	}
	return nil, fmt.Errorf("unknown detector %q", kind)
}

// refHashUnstable reports, per frame, whether the frame's hash depends on
// rounding noise in the DCT: some low-frequency coefficient is closer to the
// median than float32 arithmetic can resolve. A frame of one flat colour is
// the common case, since every coefficient but the first is then zero in
// exact arithmetic. cv2.dct is itself not the same code in every OpenCV
// build, so these bits differ between builds of PySceneDetect too.
func refHashUnstable(c refClip, frames [][]byte, size, lowpass int, build psd.OpenCVBuild) []bool {
	const margin = 1e-5
	imsize := size * lowpass
	out := make([]bool, len(frames))
	for i, bgr := range frames {
		w, h := c.Width, c.Height
		if factor := psd.ComputeDownscaleFactor(max(w, h)); factor > 1 {
			dw := max(1, int(math.RoundToEven(float64(w)/factor)))
			dh := max(1, int(math.RoundToEven(float64(h)/factor)))
			bgr = refResizeLinear(bgr, w, h, 3, dw, dh, build)
			w, h = dw, dh
		}
		small := refResizeArea(imgmath.BGRToGray(bgr, w, h), w, h, 1, imsize, imsize, build)
		peak := max(slices.Max(small), 1)
		norm := make([]float32, len(small))
		for j, v := range small {
			norm[j] = float32(v) / float32(peak)
		}
		dct := imgmath.DCT2D(norm, imsize, imsize)
		low := make([]float64, 0, size*size)
		for row := 0; row < size; row++ {
			for _, v := range dct[row*imsize : row*imsize+size] {
				low = append(low, float64(v))
			}
		}
		slices.Sort(low)
		n := len(low)
		med := low[n/2]
		if n%2 == 0 {
			// The two middle values straddle the median; the upper one's
			// bit is only safe when they are clearly apart.
			med = (low[n/2-1] + low[n/2]) / 2
			out[i] = low[n/2]-low[n/2-1] < margin
		}
		for j, v := range low {
			if j != n/2 && !(n%2 == 0 && j == n/2-1) && math.Abs(v-med) < margin {
				out[i] = true
			}
		}
	}
	return out
}

// refRun runs one detector over a clip through a SceneManager with
// auto-downscale, as PySceneDetect's detect_scenes does.
func refRun(t *testing.T, d psd.SceneDetector, c refClip, frames [][]byte, build psd.OpenCVBuild) ([]int64, *psd.StatsManager) {
	t.Helper()
	stats := psd.NewStatsManager(c.FPS)
	sm := psd.NewSceneManager(stats)
	sm.SetOpenCVBuild(build)
	sm.AddDetector(d)
	ch := make(chan psd.FrameImg, len(frames))
	for i, bgr := range frames {
		tc, err := psd.NewFrameTimecode(int64(i), c.FPS)
		if err != nil {
			t.Fatal(err)
		}
		ch <- psd.FrameImg{Timecode: tc, Data: &psd.FrameData{Width: c.Width, Height: c.Height, BGR: bgr}}
	}
	close(ch)
	if _, err := sm.DetectScenes(context.Background(), ch); err != nil {
		t.Fatal(err)
	}
	var cuts []int64
	for _, cut := range sm.GetCutList() {
		cuts = append(cuts, cut.FrameNum())
	}
	return cuts, stats
}

func TestReference(t *testing.T) {
	// GSD_REFERENCE_DUMP=<dir> writes the clips for gen_reference.py.
	if dir := os.Getenv("GSD_REFERENCE_DUMP"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := make([]refClip, len(refClips))
		for i, c := range refClips {
			frames := refClipFrames(c)
			c.Frames = len(frames)
			manifest[i] = c
			var raw []byte
			for _, f := range frames {
				raw = append(raw, f...)
			}
			if err := os.WriteFile(filepath.Join(dir, c.Name+".bgr"), raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		js, _ := json.Marshal(manifest)
		if err := os.WriteFile(filepath.Join(dir, "clips.json"), js, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d clips to %s", len(manifest), dir)
	}

	files, _ := filepath.Glob(filepath.Join("..", "testdata", "reference", "reference_*.json"))
	if len(files) == 0 {
		t.Skip("no PySceneDetect reference files; see testdata/reference/gen_reference.py")
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var ref refFile
		if err := json.Unmarshal(raw, &ref); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		build, ok := refBuild(ref)
		t.Logf("%s: PySceneDetect %s, OpenCV %s, %s", filepath.Base(path), ref.SceneDetect, ref.OpenCV, ref.Machine)
		if !ok {
			t.Errorf("%s: the arithmetic of OpenCV %s on %s is not ported", filepath.Base(path), ref.OpenCV, ref.Machine)
			continue
		}

		for _, r := range ref.Resize {
			name := fmt.Sprintf("%s/resize/%s-%dx%d-%dx%d", filepath.Base(path), r.Interp, r.SW, r.SH, r.DW, r.DH)
			t.Run(name, func(t *testing.T) {
				src := refNoise(r.SW*r.SH*r.CN, r.Seed)
				var got []byte
				switch r.Interp {
				case "linear":
					got = refResizeLinear(src, r.SW, r.SH, r.CN, r.DW, r.DH, build)
				case "area":
					got = refResizeArea(src, r.SW, r.SH, r.CN, r.DW, r.DH, build)
				default:
					t.Fatalf("unknown interpolation %q", r.Interp)
				}
				if sum := crc32.ChecksumIEEE(got); sum != r.CRC32 {
					t.Errorf("checksum %08x, cv2.resize gives %08x", sum, r.CRC32)
				}
			})
		}

		for _, clip := range ref.Clips {
			frames := refClipFrames(clip)
			if len(frames) != clip.Frames {
				t.Fatalf("%s: clip has %d frames, reference was made from %d; regenerate it",
					clip.Name, len(frames), clip.Frames)
			}
			for _, run := range clip.Runs {
				t.Run(filepath.Base(path)+"/"+clip.Name+"/"+run.Name, func(t *testing.T) {
					d, err := refDetector(run.Detector, run.Params)
					if err != nil {
						t.Fatal(err)
					}
					cuts, stats := refRun(t, d, clip, frames, build)
					if !sameCuts(cuts, run.Cuts) {
						t.Errorf("cuts = %v, PySceneDetect = %v", cuts, run.Cuts)
					}
					// A hash distance involves two frames; it is only
					// comparable when neither hash is rounding noise.
					var unstable []bool
					if run.Detector == "hash" {
						unstable = refHashUnstable(clip, frames,
							int(refNum(run.Params, "size", 8)), int(refNum(run.Params, "lowpass", 2)), build)
					}
					for key, want := range run.Metrics {
						bad, worst, skipped := 0, 0.0, 0
						for i, w := range want {
							if unstable != nil && i > 0 && (unstable[i] || unstable[i-1]) {
								skipped++
								continue
							}
							has := stats.MetricsExist(int64(i), []string{key})
							if has != (w != nil) {
								t.Errorf("%s frame %d: present = %v, PySceneDetect = %v", key, i, has, w != nil)
								continue
							}
							if w == nil {
								continue
							}
							got := stats.GetMetrics(int64(i), []string{key})[0]
							if diff := math.Abs(got - *w); diff > 1e-9 {
								bad++
								worst = math.Max(worst, diff)
							}
						}
						if bad > 0 {
							t.Errorf("%s: %d of %d frames differ, by up to %g", key, bad, len(want), worst)
						}
						if skipped > 0 {
							t.Logf("%s: %d of %d frames not compared: a hash decided by DCT rounding noise", key, skipped, len(want))
						}
					}
				})
			}
		}
	}
}

// The clips must not change by accident: the reference files are only valid
// for these exact pixels.
func TestReferenceClipsAreStable(t *testing.T) {
	want := map[string]struct {
		frames int
		sum    uint64
	}{
		"cuts_fades": {155, 1430642484385},
		"exact_half": {42, 335737657461},
		"small_odd":  {51, 78747389446},
	}
	for _, c := range refClips {
		frames := refClipFrames(c)
		var sum uint64
		for i, f := range frames {
			if len(f) != c.Width*c.Height*3 {
				t.Fatalf("%s frame %d: %d bytes", c.Name, i, len(f))
			}
			for j, v := range f {
				sum += uint64(v) * uint64(j%251+i+1)
			}
		}
		w := want[c.Name]
		if len(frames) != w.frames || sum != w.sum {
			t.Errorf("%s: %d frames, checksum %d; want %d frames, checksum %d",
				c.Name, len(frames), sum, w.frames, w.sum)
		}
	}
}
