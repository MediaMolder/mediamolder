//go:build with_onnx

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/MediaMolder/MediaMolder/internal/onnxrt"
)

// pbuf writes the few protobuf fields an ONNX model needs, so a test can
// build a model of any shape without a model file or a protobuf package.
type pbuf []byte

func (b *pbuf) varint(v uint64) {
	for v >= 0x80 {
		*b = append(*b, byte(v)|0x80)
		v >>= 7
	}
	*b = append(*b, byte(v))
}

func (b *pbuf) num(field int, v int64) {
	b.varint(uint64(field) << 3)
	b.varint(uint64(v))
}

func (b *pbuf) bytes(field int, v []byte) {
	b.varint(uint64(field)<<3 | 2)
	b.varint(uint64(len(v)))
	*b = append(*b, v...)
}

func (b *pbuf) str(field int, s string) { b.bytes(field, []byte(s)) }

// onnxValueInfo is a ValueInfoProto for a float32 tensor of fixed shape.
func onnxValueInfo(name string, dims []int64) []byte {
	var shape pbuf
	for _, d := range dims {
		var dim pbuf
		dim.num(1, d) // dim_value
		shape.bytes(1, dim)
	}
	var tensor pbuf
	tensor.num(1, 1) // elem_type FLOAT
	tensor.bytes(2, shape)
	var typ pbuf
	typ.bytes(1, tensor) // tensor_type
	var vi pbuf
	vi.str(1, name)
	vi.bytes(2, typ)
	return vi
}

// onnxFloats is a TensorProto holding float32 data.
func onnxFloats(name string, dims []int64, data []float32) []byte {
	var t pbuf
	for _, d := range dims {
		t.num(1, d)
	}
	t.num(2, 1) // data_type FLOAT
	t.str(8, name)
	raw := make([]byte, 4*len(data))
	for i, v := range data {
		binary.LittleEndian.PutUint32(raw[4*i:], math.Float32bits(v))
	}
	t.bytes(9, raw)
	return t
}

// onnxNode is a NodeProto. keepdims < 0 leaves that attribute off.
func onnxNode(op string, inputs []string, output string, keepdims int64) []byte {
	var n pbuf
	for _, in := range inputs {
		n.str(1, in)
	}
	n.str(2, output)
	n.str(3, op+"_"+output)
	n.str(4, op)
	if keepdims >= 0 {
		var a pbuf
		a.str(1, "keepdims")
		a.num(3, keepdims)
		a.num(20, 2) // type INT
		n.bytes(5, a)
	}
	return n
}

// writeONNX writes a model with one input "images" of inDims and one
// output "output0" of outDims, and returns its path.
func writeONNX(t *testing.T, inDims, outDims []int64, nodes, initializers [][]byte, meta map[string]string) string {
	t.Helper()
	var g pbuf
	for _, n := range nodes {
		g.bytes(1, n)
	}
	g.str(2, "yolo_test")
	for _, init := range initializers {
		g.bytes(5, init)
	}
	g.bytes(11, onnxValueInfo("images", inDims))
	g.bytes(12, onnxValueInfo("output0", outDims))

	var m pbuf
	m.num(1, 7) // ir_version
	m.str(2, "mediamolder-test")
	m.bytes(7, g)
	var opset pbuf
	opset.str(1, "")
	opset.num(2, 13)
	m.bytes(8, opset)
	for _, k := range []string{"task", "names"} {
		if v, ok := meta[k]; ok {
			var kv pbuf
			kv.str(1, k)
			kv.str(2, v)
			m.bytes(14, kv)
		}
	}
	path := filepath.Join(t.TempDir(), "model.onnx")
	if err := os.WriteFile(path, m, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeYOLOModel writes a detection model whose output is
// base + mean(images) * gain, so a value under a non-zero gain says what
// picture the model was fed.
func writeYOLOModel(t *testing.T, inDims, outDims []int64, base, gain []float32, meta map[string]string) string {
	t.Helper()
	return writeONNX(t, inDims, outDims,
		[][]byte{
			onnxNode("ReduceMean", []string{"images"}, "mean", 0),
			onnxNode("Mul", []string{"mean", "gain"}, "scaled", -1),
			onnxNode("Add", []string{"scaled", "base"}, "output0", -1),
		},
		[][]byte{onnxFloats("gain", outDims, gain), onnxFloats("base", outDims, base)},
		meta)
}

// writeSlowYOLOModel is writeYOLOModel with two 3×3 convolutions in front
// of the mean: enough arithmetic for the runtime to spread over threads.
func writeSlowYOLOModel(t *testing.T, inDims, outDims []int64, base, gain []float32) string {
	t.Helper()
	const ch = 32
	w1 := make([]float32, ch*3*3*3)
	for i := range w1 {
		w1[i] = float32(i%7) / 100
	}
	w2 := make([]float32, ch*ch*3*3)
	for i := range w2 {
		w2[i] = float32(i%5) / 1000
	}
	return writeONNX(t, inDims, outDims,
		[][]byte{
			onnxNode("Conv", []string{"images", "w1"}, "c1", -1),
			onnxNode("Conv", []string{"c1", "w2"}, "c2", -1),
			onnxNode("ReduceMean", []string{"c2"}, "mean", 0),
			onnxNode("Mul", []string{"mean", "gain"}, "scaled", -1),
			onnxNode("Add", []string{"scaled", "base"}, "output0", -1),
		},
		[][]byte{
			onnxFloats("w1", []int64{ch, 3, 3, 3}, w1),
			onnxFloats("w2", []int64{ch, ch, 3, 3}, w2),
			onnxFloats("gain", outDims, gain),
			onnxFloats("base", outDims, base),
		},
		nil)
}

// needONNXRuntime skips the test when the shared library cannot be loaded.
func needONNXRuntime(t *testing.T) {
	t.Helper()
	if err := onnxrt.Init(""); err != nil {
		t.Skipf("onnxruntime not available: %v", err)
	}
}
