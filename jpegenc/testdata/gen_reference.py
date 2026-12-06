#!/usr/bin/env python3
"""Record what OpenCV's JPEG encoder returns for the test images.

TestMatchesOpenCV (build tag with_turbojpeg) rebuilds the same images in Go
and compares the bytes jpegenc returns with the hashes recorded here.

    pip install numpy opencv-python-headless
    python3 gen_reference.py > cv2_reference.json
"""

import hashlib
import json
import platform
import re
import sys

import cv2
import numpy as np

SIZES = [(64, 48), (67, 45), (1, 1), (17, 3), (640, 360)]
QUALITIES = [1, 50, 80, 92, 95, 96, 100]


def gradient(w, h):
    """BGR image of two ramps and a texture; see testImage in the Go test."""
    img = np.zeros((h, w, 3), np.uint8)
    for y in range(h):
        for x in range(w):
            img[y, x, 2] = x * 255 // max(w - 1, 1)
            img[y, x, 1] = y * 255 // max(h - 1, 1)
            img[y, x, 0] = ((x ^ y) * 9 + 7 * ((x * y) & 15)) & 255
    return img


def noise(w, h):
    """BGR image of bytes from a 32-bit linear congruential generator."""
    state = (w * 131071 + h) & 0xFFFFFFFF
    out = bytearray(w * h * 3)
    for i in range(len(out)):
        state = (state * 1664525 + 1013904223) & 0xFFFFFFFF
        out[i] = state >> 24
    return np.frombuffer(bytes(out), np.uint8).reshape(h, w, 3)


def main():
    build = cv2.getBuildInformation()
    jpeg = re.search(r"JPEG:\s+(.*)", build)
    cases = []
    for name, make in (("gradient", gradient), ("noise", noise)):
        for w, h in SIZES:
            img = make(w, h)
            for q in QUALITIES:
                ok, buf = cv2.imencode(".jpg", img, [cv2.IMWRITE_JPEG_QUALITY, q])
                if not ok:
                    sys.exit(f"imencode failed for {name} {w}x{h} q{q}")
                data = buf.tobytes()
                cases.append({
                    "image": name, "width": w, "height": h, "quality": q,
                    "bytes": len(data),
                    "sha256": hashlib.sha256(data).hexdigest(),
                })
    json.dump({
        "opencv": cv2.__version__,
        "jpeg_library": jpeg.group(1).strip() if jpeg else "",
        "machine": platform.machine(),
        "cases": cases,
    }, sys.stdout, indent=1)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
