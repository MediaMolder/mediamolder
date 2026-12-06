// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build with_turbojpeg

package jpegenc

// Links libjpeg-turbo's TurboJPEG library, found through pkg-config.
// Build with: go build -tags with_turbojpeg ./...

// #cgo pkg-config: libturbojpeg
//
// #include <stdio.h>
// #include <turbojpeg.h>
//
// // Encodes width×height packed pixels. On success returns 0 and sets *out
// // to a buffer the caller frees with tjFree. On failure returns -1 and
// // writes the library's message to err.
// //
// // The settings are those of OpenCV's JpegEncoder::write: 4:2:0 chroma,
// // baseline quantization tables, and the accurate integer DCT. libjpeg-turbo
// // before 3.0 uses a faster, less accurate DCT below quality 96 unless
// // TJFLAG_ACCURATEDCT is given.
// static int mm_jpeg_encode(const unsigned char *pix, int width, int height,
//                           int bgr, int quality, unsigned char **out,
//                           unsigned long *outSize, char *err, size_t errLen) {
//     *out = NULL;
//     *outSize = 0;
//     tjhandle h = tjInitCompress();
//     if (!h) {
//         snprintf(err, errLen, "%s", tjGetErrorStr2(NULL));
//         return -1;
//     }
//     int ret = tjCompress2(h, pix, width, 0, height, bgr ? TJPF_BGR : TJPF_RGB,
//                           out, outSize, TJSAMP_420, quality, TJFLAG_ACCURATEDCT);
//     if (ret != 0) {
//         snprintf(err, errLen, "%s", tjGetErrorStr2(h));
//         if (*out) {
//             tjFree(*out);
//             *out = NULL;
//         }
//         ret = -1;
//     }
//     tjDestroy(h);
//     return ret;
// }
import "C"

import (
	"fmt"
	"unsafe"
)

const engineName = EngineLibjpegTurbo

func encode(pix []byte, width, height, quality int, bgr bool) ([]byte, error) {
	var (
		out  *C.uchar
		size C.ulong
		msg  [256]C.char
	)
	order := C.int(0)
	if bgr {
		order = 1
	}
	ret := C.mm_jpeg_encode((*C.uchar)(unsafe.Pointer(&pix[0])), C.int(width), C.int(height),
		order, C.int(quality), &out, &size, &msg[0], C.size_t(len(msg)))
	if ret != 0 {
		return nil, fmt.Errorf("jpegenc: libjpeg-turbo: %s", C.GoString(&msg[0]))
	}
	defer C.tjFree(out)
	return C.GoBytes(unsafe.Pointer(out), C.int(size)), nil
}
