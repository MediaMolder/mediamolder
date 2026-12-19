//go:build with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

// EnvModels names the directory the tests read the models from. Unset, it is
// testdata/text_models, where scripts/fetch-text-models.sh puts them.
const envModels = "MEDIAMOLDER_TEXT_MODELS"

// modelPath returns where m's file is, and skips the test when it is not there.
func modelPath(t testing.TB, m Model) string {
	t.Helper()
	dir := os.Getenv(envModels)
	if dir == "" {
		dir = filepath.Join("..", "testdata", "text_models")
	}
	path := filepath.Join(dir, m.File)
	if _, err := os.Stat(path); err != nil {
		t.Skipf("%s is not in %s: run scripts/fetch-text-models.sh, or set %s", m.File, dir, envModels)
	}
	return path
}

// opened returns a detector for m that the test closes. cfg's Model is filled in.
func opened(t testing.TB, m Model, cfg Config) *Detector {
	t.Helper()
	cfg.Model = modelPath(t, m)
	d, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open %s: %v", m.Name, err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close %s: %v", m.Name, err)
		}
	})
	return d
}

// eachModel runs f as a subtest for every model.
func eachModel(t *testing.T, f func(t *testing.T, m Model)) {
	for _, m := range Models() {
		t.Run(m.Name, func(t *testing.T) { f(t, m) })
	}
}

// drawn is a line of text a test drew: its corners, its letters' height and its slope.
type drawn struct {
	text        string
	quad        [4][2]float64
	height, deg float64
}

var (
	white = color.RGBA{R: 240, G: 240, B: 240, A: 255}
	black = color.RGBA{R: 12, G: 12, B: 12, A: 255}
)

// card returns a 1920 by 1080 picture of a graphic over video: level lines of four sizes,
// two sloping lines and an upright one.
func card() (*image.RGBA, []drawn) {
	img := backdrop(1920, 1080, 1)
	var lines []drawn
	for _, l := range []struct {
		text         string
		x, y, h, deg float64
		ink          color.RGBA
	}{
		{"BREAKING NEWS", 120, 80, 64, 0, white},
		{"LIVE SCORE", 120, 260, 40, 0, white},
		{"MARKETS UP TODAY", 120, 380, 24, 0, white},
		{"FINAL", 120, 470, 14, 0, white},
		{"WEATHER", 1100, 300, 56, 20, white},
		{"SCORE", 1150, 850, 56, -30, white},
		{"LIVE", 1750, 200, 56, 90, white},
	} {
		lines = append(lines, drawn{l.text, drawText(img, l.text, l.x, l.y, l.h, l.deg, l.ink), l.h, l.deg})
	}
	return img, lines
}

// along returns where p lies on l's baseline, from 0 at its start, and how far below it.
func (l drawn) along(p [2]float64) (u, v float64) {
	ux, uy := math.Cos(l.deg*math.Pi/180), math.Sin(l.deg*math.Pi/180)
	dx, dy := p[0]-l.quad[0][0], p[1]-l.quad[0][1]
	return dx*ux + dy*uy, dy*ux - dx*uy
}

func (l drawn) width() float64 { return textWidth(l.text, l.height) }

// found checks that lines holds l: one or more lines whose middle is on l, that together
// cover four fifths of its length, each with l's slope and none reaching past l by more
// than its letters' height. It returns how many lines made it up.
func (l drawn) found(lines []Line) (n int, err error) { return l.foundWithin(lines, l.height) }

// foundWithin is found with the reach a line is allowed past l given by the caller.
func (l drawn) foundWithin(lines []Line, reach float64) (n int, err error) {
	type span struct{ from, to float64 }
	var spans []span
	for _, got := range lines {
		mid := [2]float64{(got.Quad[0][0] + got.Quad[2][0]) / 2, (got.Quad[0][1] + got.Quad[2][1]) / 2}
		if u, v := l.along(mid); u < 0 || u > l.width() || v < 0 || v > l.height {
			continue
		}
		n++
		if d := math.Abs(got.Angle - l.deg); d > 4 && math.Abs(d-180) > 4 {
			return n, fmt.Errorf("slope %.2f, want %.0f", got.Angle, l.deg)
		}
		s := span{math.Inf(1), math.Inf(-1)}
		for _, c := range got.Quad {
			u, v := l.along(c)
			s.from, s.to = min(s.from, u), max(s.to, u)
			if u < -reach || u > l.width()+reach || v < -reach || v > l.height+reach {
				return n, fmt.Errorf("corner %.0f,%.0f is more than %.0f pixels outside the text", c[0], c[1], reach)
			}
		}
		spans = append(spans, s)
	}
	if n == 0 {
		return 0, errors.New("not found")
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].from < spans[j].from })
	covered, at := 0.0, 0.0
	for _, s := range spans {
		from, to := max(s.from, at), min(s.to, l.width())
		if to > from {
			covered += to - from
			at = to
		}
	}
	if covered < 0.8*l.width() {
		return n, fmt.Errorf("%.0f of its %.0f pixels are covered", covered, l.width())
	}
	return n, nil
}

// soundSizes returns the detection sizes at which m is held to finding every line of a
// 1920-wide picture. The PP-OCRv6 models hold at all of them. PP-OCRv5_mobile_det holds at
// the default: at 640 it misses the upright line, and at 1920 it breaks large text into
// words and boxes a sloping line loosely, which docs/text-detection.md records.
func soundSizes(m Model) []int {
	if m.Name == "PP-OCRv5_mobile_det" {
		return []int{960}
	}
	return []int{640, 960, 1920}
}

// smallestSure is the letter height, in pixels as the model sees them, from which a line
// must be found. Smaller text is found or not; see TestLongEdgeFindsSmallerText.
const smallestSure = 8

// Every drawn line is found, at its place and slope, and nothing else is.
func TestDetectFindsDrawnLines(t *testing.T) {
	img, want := card()
	eachModel(t, func(t *testing.T, m Model) {
		for _, edge := range soundSizes(m) {
			lines, err := opened(t, m, Config{LongEdge: edge, IntraOpThreads: 2}).DetectImage(img)
			if err != nil {
				t.Fatal(err)
			}
			used := 0
			for _, l := range want {
				n, err := l.found(lines)
				if err != nil && l.height*float64(edge)/1920 >= smallestSure {
					t.Errorf("at %d, %q: %v", edge, l.text, err)
				}
				used += n
			}
			if used != len(lines) {
				t.Errorf("at %d: %d lines, of which %d are on drawn text", edge, len(lines), used)
			}
			for _, l := range lines {
				checkLine(t, l, img.Rect)
			}
		}
	})
}

// Text on a plate, as a lower third is, is found in both polarities. A model can box the
// plate in place of the text when the plate is much larger than its text, so the line is
// held to the plate here, not to the letters' height.
func TestTextOnAPlate(t *testing.T) {
	light, dark := color.RGBA{R: 235, G: 235, B: 225, A: 255}, color.RGBA{R: 20, G: 20, B: 60, A: 255}
	img := backdrop(1920, 1080, 5)
	var want []drawn
	var reach []float64
	for i, c := range []struct {
		plate   image.Rectangle
		fill    color.RGBA
		text    string
		x, y, h float64
		ink     color.RGBA
	}{
		{image.Rect(100, 100, 560, 170), dark, "BREAKING NEWS", 120, 116, 36, white},  // a snug plate
		{image.Rect(100, 300, 560, 370), light, "BREAKING NEWS", 120, 316, 36, black}, // the same, dark on light
		{image.Rect(90, 670, 420, 770), light, "TODAY", 140, 704, 32, black},          // a plate far larger than its text
		{image.Rect(1000, 670, 1330, 770), dark, "TODAY", 1050, 704, 32, white},
	} {
		draw.Draw(img, c.plate, image.NewUniform(c.fill), image.Point{}, draw.Src)
		want = append(want, drawn{c.text, drawText(img, c.text, c.x, c.y, c.h, 0, c.ink), c.h, 0})
		// From the text to the plate's farthest edge, and a little: a box of the plate passes.
		far := max(c.x-float64(c.plate.Min.X), float64(c.plate.Max.X)-c.x-want[i].width(), c.y-float64(c.plate.Min.Y), float64(c.plate.Max.Y)-c.y-c.h)
		reach = append(reach, far+8)
	}
	eachModel(t, func(t *testing.T, m Model) {
		for _, edge := range []int{640, 960, 1920} {
			lines, err := opened(t, m, Config{LongEdge: edge, IntraOpThreads: 2}).DetectImage(img)
			if err != nil {
				t.Fatal(err)
			}
			used := 0
			for i, l := range want {
				n, err := l.foundWithin(lines, reach[i])
				if err != nil {
					t.Errorf("at %d, plate %d %q: %v", edge, i, l.text, err)
				}
				used += n
			}
			if used != len(lines) {
				t.Errorf("at %d: %d lines, of which %d are on drawn text", edge, len(lines), used)
			}
		}
	})
}

// checkLine checks what every returned line must be: corners clockwise on screen from the
// one with the smallest y, inside the picture and inside the box; a slope in (-90, 90];
// a score in (0, 1].
func checkLine(t *testing.T, l Line, picture image.Rectangle) {
	t.Helper()
	if !clockwise(l.Quad) {
		t.Errorf("corners %v are not clockwise on screen", l.Quad)
	}
	for i, c := range l.Quad {
		if i > 0 && (c[1] < l.Quad[0][1] || (c[1] == l.Quad[0][1] && c[0] < l.Quad[0][0])) {
			t.Errorf("corner %d %v comes before the first %v", i, c, l.Quad[0])
		}
		if c[0] < float64(l.Box.Min.X) || c[0] > float64(l.Box.Max.X) || c[1] < float64(l.Box.Min.Y) || c[1] > float64(l.Box.Max.Y) {
			t.Errorf("corner %v is outside the box %v", c, l.Box)
		}
	}
	if !l.Box.In(image.Rect(0, 0, picture.Dx(), picture.Dy())) || l.Box.Empty() {
		t.Errorf("box %v is not inside the %d×%d picture", l.Box, picture.Dx(), picture.Dy())
	}
	if !(l.Angle > -90 && l.Angle <= 90) {
		t.Errorf("slope %g is outside (-90, 90]", l.Angle)
	}
	if !(l.Score > 0 && l.Score <= 1) {
		t.Errorf("score %g is outside (0, 1]", l.Score)
	}
}

// packed returns img as packed RGB.
func packed(img *image.RGBA) (rgb []byte, w, h int) {
	w, h = img.Rect.Dx(), img.Rect.Dy()
	rgb = make([]byte, 0, w*h*3)
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			rgb = append(rgb, row[4*x], row[4*x+1], row[4*x+2])
		}
	}
	return rgb, w, h
}

// The same picture gives the same lines, to the bit: on a second call, from another
// detector, as packed RGB, as a picture of another type, and as part of a larger picture.
func TestSamePictureSameLines(t *testing.T) {
	img, _ := card()
	eachModel(t, func(t *testing.T, m Model) {
		d := opened(t, m, Config{IntraOpThreads: 2})
		want, err := d.DetectImage(img)
		if err != nil || len(want) == 0 {
			t.Fatalf("%d lines, %v", len(want), err)
		}
		same := func(name string, got []Line, err error) {
			t.Helper()
			if err != nil {
				t.Errorf("%s: %v", name, err)
			} else if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %d lines that are not the first call's %d", name, len(got), len(want))
			}
		}
		got, err := d.DetectImage(img)
		same("a second call", got, err)
		got, err = opened(t, m, Config{IntraOpThreads: 2}).DetectImage(img)
		same("another detector", got, err)

		rgb, w, h := packed(img)
		got, err = d.DetectRGB(rgb, w, h)
		same("packed RGB", got, err)

		nrgba := image.NewNRGBA(img.Rect)
		draw.Draw(nrgba, nrgba.Rect, img, image.Point{}, draw.Src)
		got, err = d.DetectImage(nrgba)
		same("an NRGBA picture", got, err)

		// The picture set into a larger one, 37 across and 21 down: lines are measured from
		// the picture's own corner, not the larger one's.
		larger := image.NewRGBA(image.Rect(0, 0, 2000, 1200))
		at := image.Rect(37, 21, 37+1920, 21+1080)
		draw.Draw(larger, at, img, image.Point{}, draw.Src)
		got, err = d.DetectImage(larger.SubImage(at))
		same("part of a larger picture", got, err)
	})
}

// The thread cap is part of the configuration: another cap sums in another order, so a
// score can differ in its last places. The lines are the same ones, in the same places.
func TestThreadCapKeepsTheLines(t *testing.T) {
	img, _ := card()
	eachModel(t, func(t *testing.T, m Model) {
		want, err := opened(t, m, Config{IntraOpThreads: 1}).DetectImage(img)
		if err != nil || len(want) == 0 {
			t.Fatalf("%d lines, %v", len(want), err)
		}
		for _, threads := range []int{2, 4, 0} {
			got, err := opened(t, m, Config{IntraOpThreads: threads}).DetectImage(img)
			if err != nil || len(got) != len(want) {
				t.Fatalf("%d threads: %d lines, %v, want %d", threads, len(got), err, len(want))
			}
			for i := range got {
				for k := range got[i].Quad {
					if !near(got[i].Quad[k][0], want[i].Quad[k][0], 2) || !near(got[i].Quad[k][1], want[i].Quad[k][1], 2) {
						t.Errorf("%d threads, line %d: corner %v, want %v", threads, i, got[i].Quad[k], want[i].Quad[k])
					}
				}
				if !near(got[i].Score, want[i].Score, 1e-3) {
					t.Errorf("%d threads, line %d: score %g, want %g", threads, i, got[i].Score, want[i].Score)
				}
			}
		}
	})
}

// A detector takes pictures of one size after another, and each gets the lines it would
// get from a detector that had seen nothing else.
func TestPictureSizesChange(t *testing.T) {
	img, _ := card()
	half := image.NewRGBA(image.Rect(0, 0, 960, 540))
	drawText(backdropInto(half, 2), "LIVE SCORE", 60, 200, 48, 0, white)
	tall := image.NewRGBA(image.Rect(0, 0, 1080, 1920))
	drawText(backdropInto(tall, 3), "WEATHER", 200, 900, 80, 0, white)
	eachModel(t, func(t *testing.T, m Model) {
		d := opened(t, m, Config{IntraOpThreads: 2})
		for i, p := range []*image.RGBA{img, half, tall, img, half} {
			got, err := d.DetectImage(p)
			if err != nil {
				t.Fatalf("picture %d: %v", i, err)
			}
			want, err := opened(t, m, Config{IntraOpThreads: 2}).DetectImage(p)
			if err != nil || len(want) == 0 {
				t.Fatalf("picture %d on a new detector: %d lines, %v", i, len(want), err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("picture %d (%v): %d lines that are not a new detector's %d", i, p.Rect.Size(), len(got), len(want))
			}
			for _, l := range got {
				checkLine(t, l, p.Rect)
			}
		}
	})
}

// backdropInto fills img with a backdrop and returns it.
func backdropInto(img *image.RGBA, seed uint32) *image.RGBA {
	draw.Draw(img, img.Rect, backdrop(img.Rect.Dx(), img.Rect.Dy(), seed), image.Point{}, draw.Src)
	return img
}

// A picture with no text gives nil and no error.
func TestNoText(t *testing.T) {
	eachModel(t, func(t *testing.T, m Model) {
		d := opened(t, m, Config{IntraOpThreads: 2})
		for name, img := range map[string]*image.RGBA{
			"video":      backdrop(1920, 1080, 7),
			"black":      image.NewRGBA(image.Rect(0, 0, 640, 360)),
			"one pixel":  image.NewRGBA(image.Rect(0, 0, 1, 1)),
			"one column": image.NewRGBA(image.Rect(0, 0, 1, 500)),
		} {
			lines, err := d.DetectImage(img)
			if err != nil || lines != nil {
				t.Errorf("%s: %v, %v, want nil and no error", name, lines, err)
			}
		}
	})
}

// smallPrint returns a 1920 by 1080 picture of level lines whose letters are the given
// heights, a column of three for each height.
func smallPrint(heights []float64) (*image.RGBA, [][]drawn) {
	img := backdrop(1920, 1080, 4)
	byHeight := make([][]drawn, len(heights))
	y := 60.0
	for i, h := range heights {
		for j, s := range []string{"MARKETS UP", "LIVE SCORE", "FINAL"} {
			x := 100 + 600*float64(j)
			byHeight[i] = append(byHeight[i], drawn{s, drawText(img, s, x, y, h, 0, white), h, 0})
		}
		y += 3*h + 40
	}
	return img, byHeight
}

// A larger detection size finds every line a smaller one finds, and finds smaller text.
func TestLongEdgeFindsSmallerText(t *testing.T) {
	heights := []float64{48, 32, 24, 16, 12, 9, 6}
	img, byHeight := smallPrint(heights)
	eachModel(t, func(t *testing.T, m Model) {
		// smallest[e] is the index of the smallest height all of whose lines are found.
		var prev map[string]bool
		prevSmallest := -1
		for _, edge := range []int{480, 960, 1920} {
			lines, err := opened(t, m, Config{LongEdge: edge, IntraOpThreads: 2}).DetectImage(img)
			if err != nil {
				t.Fatal(err)
			}
			found, smallest := map[string]bool{}, -1
			for i, group := range byHeight {
				all := true
				for _, l := range group {
					if _, err := l.found(lines); err == nil {
						found[fmt.Sprint(l.height, l.text)] = true
					} else {
						all = false
					}
				}
				if all && smallest == i-1 {
					smallest = i
				}
			}
			for k := range prev {
				if !found[k] {
					t.Errorf("at %d: %s was found at a smaller size and is not now", edge, k)
				}
			}
			if smallest < 0 {
				t.Fatalf("at %d: the largest text is not found", edge)
			}
			t.Logf("at %d: all lines found down to %g pixels, %.1f as the model sees them", edge, heights[smallest], heights[smallest]*float64(edge)/1920)
			if smallest < prevSmallest {
				t.Errorf("at %d: found down to %g pixels, and down to %g at a smaller size", edge, heights[smallest], heights[prevSmallest])
			}
			prev, prevSmallest = found, smallest
		}
		if prevSmallest != len(heights)-1 {
			t.Errorf("at 1920: found down to %g pixels, want all of them", heights[prevSmallest])
		}
	})
}

// A score floor leaves out the lines under it and changes nothing else.
func TestMinScore(t *testing.T) {
	img, _ := card()
	eachModel(t, func(t *testing.T, m Model) {
		all, err := opened(t, m, Config{IntraOpThreads: 2, MinScore: float64(m.how.threshold)}).DetectImage(img)
		if err != nil || len(all) == 0 {
			t.Fatalf("%d lines, %v", len(all), err)
		}
		scores := make([]float64, len(all))
		for i, l := range all {
			scores[i] = l.Score
		}
		sort.Float64s(scores)
		floor := scores[len(scores)/2] // the median: at least one line is under it
		var want []Line
		for _, l := range all {
			if l.Score >= floor {
				want = append(want, l)
			}
		}
		got, err := opened(t, m, Config{IntraOpThreads: 2, MinScore: floor}).DetectImage(img)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("with a floor of %g: %d lines, %v, want the %d of %d that score it", floor, len(got), err, len(want), len(all))
		}
		if got, err := opened(t, m, Config{IntraOpThreads: 2, MinScore: 1}).DetectImage(img); err != nil || got != nil {
			t.Errorf("with a floor of 1: %v, %v, want nil", got, err)
		}
	})
}

func TestSettings(t *testing.T) {
	eachModel(t, func(t *testing.T, m Model) {
		d := opened(t, m, Config{})
		if d.Model().Name != m.Name || d.Model().SHA256 != m.SHA256 {
			t.Errorf("model %+v, want %s", d.Model(), m.Name)
		}
		if d.LongEdge() != DefaultLongEdge || d.MinScore() != m.MinScore || d.IntraOpThreads() != 0 {
			t.Errorf("defaults: long edge %d, floor %g, threads %d", d.LongEdge(), d.MinScore(), d.IntraOpThreads())
		}
		d = opened(t, m, Config{LongEdge: 1000, MinScore: 0.7, IntraOpThreads: 3})
		if d.LongEdge() != 992 || d.MinScore() != 0.7 || d.IntraOpThreads() != 3 {
			t.Errorf("set: long edge %d, floor %g, threads %d", d.LongEdge(), d.MinScore(), d.IntraOpThreads())
		}
	})
	if err := Available(); err != nil {
		t.Errorf("Available: %v", err)
	}
}

func TestOpenErrors(t *testing.T) {
	m := Models()[0]
	path := modelPath(t, m)
	if _, err := Open(Config{Model: filepath.Join(t.TempDir(), "absent.onnx")}); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	// A file that is not one of the models is refused by its SHA-256, before the runtime
	// is asked to load it: here the model with a byte added.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), m.File)
	if err := os.WriteFile(other, append(data, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(Config{Model: other}); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("a changed file: %v", err)
	}
	// A setting that cannot be used is refused before the file is read.
	for field, cfg := range map[string]Config{
		"LongEdge":       {Model: "absent.onnx", LongEdge: 5000},
		"MinScore":       {Model: "absent.onnx", MinScore: 2},
		"IntraOpThreads": {Model: "absent.onnx", IntraOpThreads: -1},
		"Model":          {},
	} {
		if _, err := Open(cfg); err == nil || !strings.Contains(err.Error(), "Config."+field) {
			t.Errorf("%+v: %v, want an error naming Config.%s", cfg, err, field)
		}
	}
}

func TestBadPictures(t *testing.T) {
	d := opened(t, Models()[0], Config{IntraOpThreads: 1})
	if _, err := d.DetectRGB(make([]byte, 100), 10, 10); err == nil {
		t.Error("100 bytes for 10×10: no error")
	}
	if _, err := d.DetectRGB(nil, 0, 0); err == nil {
		t.Error("no picture: no error")
	}
	var none *image.RGBA
	short := image.NewRGBA(image.Rect(0, 0, 64, 64))
	short.Pix = short.Pix[:100:100]
	for name, img := range map[string]image.Image{
		"nil":                nil,
		"a nil RGBA":         none,
		"an RGBA of nothing": &image.RGBA{},
		"a short buffer":     short,
		"a gray of nothing":  &image.Gray{},
	} {
		if lines, err := d.DetectImage(img); err == nil || lines != nil {
			t.Errorf("%s: %v, %v, want an error", name, lines, err)
		}
	}
	// The detector still works after them.
	img, _ := card()
	if lines, err := d.DetectImage(img); err != nil || len(lines) == 0 {
		t.Errorf("after bad pictures: %d lines, %v", len(lines), err)
	}
}

func TestClose(t *testing.T) {
	m := Models()[0]
	d, err := Open(Config{Model: modelPath(t, m), IntraOpThreads: 1})
	if err != nil {
		t.Fatal(err)
	}
	img, _ := card()
	if _, err := d.DetectImage(img); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Errorf("a second Close: %v", err)
	}
	rgb, w, h := packed(img)
	if _, err := d.DetectImage(img); !errors.Is(err, ErrClosed) {
		t.Errorf("DetectImage after Close: %v, want ErrClosed", err)
	}
	if _, err := d.DetectRGB(rgb, w, h); !errors.Is(err, ErrClosed) {
		t.Errorf("DetectRGB after Close: %v, want ErrClosed", err)
	}
	// A detector closed before its first picture.
	d, err = Open(Config{Model: modelPath(t, m)})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Errorf("Close before any picture: %v", err)
	}
}

// Several detectors run at once, each from its own goroutine, and one detector is called
// from several: every call gives the lines a lone call gives.
func TestDetectorsSideBySide(t *testing.T) {
	m := Models()[0] // one model: the test is of the plumbing
	img, _ := card()
	rgb, w, h := packed(img)
	want, err := opened(t, m, Config{IntraOpThreads: 1}).DetectImage(img)
	if err != nil || len(want) == 0 {
		t.Fatalf("%d lines, %v", len(want), err)
	}
	shared := opened(t, m, Config{IntraOpThreads: 1})
	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		d := shared
		if g < 3 {
			d = opened(t, m, Config{IntraOpThreads: 1})
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 3; i++ {
				var got []Line
				var err error
				if (g+i)%2 == 0 {
					got, err = d.DetectImage(img)
				} else {
					got, err = d.DetectRGB(rgb, w, h)
				}
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("goroutine %d call %d: %d lines, %v, want the lone call's %d", g, i, len(got), err, len(want))
				}
			}
		}()
	}
	wg.Wait()
}

// BenchmarkDetect times one detection on one thread: a 960 by 540 picture, and a 1920 by
// 1080 one seen at 960 and at its own size.
func BenchmarkDetect(b *testing.B) {
	full, _ := card()
	half := image.NewRGBA(image.Rect(0, 0, 960, 540))
	drawText(backdropInto(half, 2), "LIVE SCORE", 60, 200, 48, 0, white)
	for _, m := range Models() {
		for _, c := range []struct {
			name string
			img  *image.RGBA
			edge int
		}{{"960x540", half, 960}, {"1920x1080_at_960", full, 960}, {"1920x1080_at_1920", full, 1920}} {
			b.Run(m.Name+"/"+c.name, func(b *testing.B) {
				d := opened(b, m, Config{LongEdge: c.edge, IntraOpThreads: 1})
				rgb, w, h := packed(c.img)
				if _, err := d.DetectRGB(rgb, w, h); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := d.DetectRGB(rgb, w, h); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
