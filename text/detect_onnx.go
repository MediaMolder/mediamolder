//go:build with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package text

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"sync"

	ort "github.com/yalue/onnxruntime_go"

	"github.com/MediaMolder/MediaMolder/internal/onnxrt"
)

// Available returns nil: this build can run the model. Whether a given model file loads is
// reported by Open.
func Available() error { return nil }

// Detector finds text lines with one loaded model. Two detectors share nothing that
// changes, so each can be used from its own goroutine. Calls on one detector are safe from
// several goroutines, and run one at a time.
//
// The model runs on the CPU: the same picture and Config give the same lines, to the bit,
// on every call on one machine.
type Detector struct {
	mu      sync.Mutex
	session *ort.DynamicAdvancedSession
	in      *ort.Tensor[float32] // the model's input, kept while the input size stays the same
	out     *ort.Tensor[float32] // its output: one probability for each input pixel
	inW     int
	inH     int
	scaler  scaler
	table   *[3][256]float32
	rgba    *image.RGBA // a copy of a picture that is not an *image.RGBA, kept between calls
	model   Model
	cfg     Config // resolved
	closed  bool
}

// Open loads the model cfg names. The file must be one of the [Models], by its SHA-256.
func Open(cfg Config) (*Detector, error) {
	cfg, err := cfg.resolved()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(cfg.Model)
	if err != nil {
		return nil, fmt.Errorf("text: read model: %w", err)
	}
	model, err := identify(data)
	if err != nil {
		return nil, fmt.Errorf("text: model %s: %w", cfg.Model, err)
	}
	if cfg.MinScore == 0 {
		cfg.MinScore = model.MinScore
	}
	if err := onnxrt.Init(cfg.ONNXRuntime); err != nil {
		return nil, fmt.Errorf("text: onnxruntime init: %w", err)
	}
	ins, outs, err := ort.GetInputOutputInfoWithONNXData(data)
	if err != nil {
		return nil, fmt.Errorf("text: model %s: %w", cfg.Model, err)
	}
	if len(ins) != 1 || len(outs) < 1 {
		return nil, fmt.Errorf("text: model %s has %d inputs and %d outputs, want 1 and 1", cfg.Model, len(ins), len(outs))
	}
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("text: session options: %w", err)
	}
	defer func() { _ = opts.Destroy() }() // the session keeps its own copy
	if cfg.IntraOpThreads > 0 {
		if err := opts.SetIntraOpNumThreads(cfg.IntraOpThreads); err != nil {
			return nil, fmt.Errorf("text: intra-op threads %d: %w", cfg.IntraOpThreads, err)
		}
	}
	session, err := ort.NewDynamicAdvancedSessionWithONNXData(data, []string{ins[0].Name}, []string{outs[0].Name}, opts)
	if err != nil {
		return nil, fmt.Errorf("text: model %s: session: %w", cfg.Model, err)
	}
	return &Detector{session: session, table: planeTable(model.mean, model.std), model: model, cfg: cfg}, nil
}

// DetectRGB finds the text lines in a picture of packed 8-bit RGB, width*height*3 bytes
// with no padding between rows. It reads rgb where it lies and keeps nothing of it. A
// picture with no text gives nil and no error.
func (d *Detector) DetectRGB(rgb []byte, width, height int) ([]Line, error) {
	p, err := packedRGB(rgb, width, height)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.detect(p)
}

// DetectImage finds the text lines in img. An *image.RGBA, which is what a decoded frame
// is, is read where it lies; any other picture is copied first. A picture with no text
// gives nil and no error. The lines are in pixels from img's top-left corner, whatever its
// Bounds().Min.
func (d *Detector) DetectImage(img image.Image) ([]Line, error) {
	if img == nil {
		return nil, errors.New("text: nil image")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	m, ok := img.(*image.RGBA)
	if ok && m == nil {
		return nil, errors.New("text: nil image")
	}
	if !ok {
		b := img.Bounds()
		if b.Empty() || b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > maxSide || b.Dy() > maxSide {
			return nil, fmt.Errorf("text: invalid image dimensions %d×%d", b.Dx(), b.Dy())
		}
		if d.rgba == nil || d.rgba.Rect.Dx() != b.Dx() || d.rgba.Rect.Dy() != b.Dy() {
			d.rgba = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		}
		draw.Draw(d.rgba, d.rgba.Rect, img, b.Min, draw.Src)
		m = d.rgba
	}
	p, err := rgbaPixels(m)
	if err != nil {
		return nil, err
	}
	return d.detect(p)
}

// detect runs the model on p. The caller holds d.mu.
func (d *Detector) detect(p pixels) ([]Line, error) {
	if d.closed {
		return nil, ErrClosed
	}
	inW, inH := d.scaler.set(p.width, p.height, d.cfg.LongEdge)
	if d.in == nil || inW != d.inW || inH != d.inH {
		if err := d.resize(inW, inH); err != nil {
			return nil, err
		}
	}
	d.scaler.fill(d.in.GetData(), p, d.table, d.model.order)
	if err := d.session.Run([]ort.Value{d.in}, []ort.Value{d.out}); err != nil {
		return nil, fmt.Errorf("text: detect: %w", err)
	}
	perMap := float64(max(p.width, p.height)) / float64(d.cfg.LongEdge)
	return decode(d.out.GetData(), inW, inH, perMap, p.width, p.height, d.model.how, d.cfg.MinScore), nil
}

// resize replaces the input and output with ones for an input of inW by inH. The output is
// [1, 1, inH, inW]: a model that gives another shape fails its Run. The caller holds d.mu.
func (d *Detector) resize(inW, inH int) error {
	_ = d.freeTensors() // what they were is of no use; the new size's failure is the one to report
	in, err := ort.NewEmptyTensor[float32](ort.NewShape(1, 3, int64(inH), int64(inW)))
	if err != nil {
		return fmt.Errorf("text: input %d×%d: %w", inW, inH, err)
	}
	out, err := ort.NewEmptyTensor[float32](ort.NewShape(1, 1, int64(inH), int64(inW)))
	if err != nil {
		_ = in.Destroy()
		return fmt.Errorf("text: output %d×%d: %w", inW, inH, err)
	}
	d.in, d.out, d.inW, d.inH = in, out, inW, inH
	return nil
}

// freeTensors frees the input and output, and returns what freeing them failed with.
func (d *Detector) freeTensors() error {
	var errs []error
	if d.in != nil {
		errs = append(errs, d.in.Destroy())
	}
	if d.out != nil {
		errs = append(errs, d.out.Destroy())
	}
	d.in, d.out = nil, nil
	return errors.Join(errs...)
}

// Model returns which model the detector loaded.
func (d *Detector) Model() Model { return d.model }

// MinScore returns the score floor in use: Config.MinScore, or the model's own.
func (d *Detector) MinScore() float64 { return d.cfg.MinScore }

// LongEdge returns the detection size in use: Config.LongEdge, or the default, rounded to
// the model's multiple.
func (d *Detector) LongEdge() int { return d.cfg.LongEdge }

// IntraOpThreads returns the thread cap the detector was opened with, 0 being the
// runtime's default.
func (d *Detector) IntraOpThreads() int { return d.cfg.IntraOpThreads }

// Close frees the model. It waits for a call that is running, and calls after it return
// ErrClosed. Closing twice is not an error.
func (d *Detector) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	err := errors.Join(d.freeTensors(), d.session.Destroy())
	d.session, d.rgba = nil, nil
	return err
}
