#!/usr/bin/env python3
"""Generate PySceneDetect reference results for the go_scene_detect parity test.

The Go test builds a few synthetic clips, and this script runs the real
PySceneDetect detectors on exactly those frames, so both sides see identical
pixels. Usage, from the repository root:

    python3 -m venv /tmp/gsd-venv
    /tmp/gsd-venv/bin/pip install scenedetect opencv-python-headless numpy
    GSD_REFERENCE_DUMP=/tmp/gsd-frames go test ./go_scene_detect/detectors -run TestReference
    /tmp/gsd-venv/bin/python go_scene_detect/testdata/reference/gen_reference.py \
        /tmp/gsd-frames go_scene_detect/testdata/reference
    go test ./go_scene_detect/detectors -run TestReference -v

Results depend on the OpenCV build: AArch64 builds compute HSV saturation
with different arithmetic from x86-64 builds, and from OpenCV 5.0 they also
resize small frames differently. The output file is named after the machine
type and the OpenCV version, and the Go test compares against every file it
finds using the matching arithmetic (goscenedetect.OpenCVBuild). Pin the
OpenCV version to reproduce a file, e.g. opencv-python-headless==5.0.0.93.

The file also records checksums of cv2.resize on noise images, so a resize
mismatch is reported as such and not only as a wrong detector score.
"""

import json
import platform
import sys
import zlib
from pathlib import Path

import cv2
import numpy as np
import scenedetect
from scenedetect.common import FrameTimecode
from scenedetect.detector import FlashFilter
from scenedetect.detectors import (
    AdaptiveDetector,
    ContentDetector,
    HashDetector,
    HistogramDetector,
    ThresholdDetector,
)
from scenedetect.scene_manager import compute_downscale_factor
from scenedetect.stats_manager import StatsManager

# Each run names a detector and the constructor arguments that differ from
# PySceneDetect's defaults. The Go test rebuilds the same detector from this.
RUNS = [
    {"name": "content", "detector": "content", "params": {}},
    {"name": "content-suppress", "detector": "content", "params": {"filter_mode": "suppress"}},
    {"name": "content-luma", "detector": "content", "params": {"luma_only": True, "threshold": 20.0}},
    {
        "name": "content-edges",
        "detector": "content",
        "params": {"weights": [1.0, 1.0, 1.0, 1.0], "threshold": 30.0, "min_scene_len": 5},
    },
    {"name": "content-kernel", "detector": "content", "params": {"weights": [0.0, 0.0, 0.0, 1.0], "kernel_size": 7}},
    {"name": "adaptive", "detector": "adaptive", "params": {}},
    {"name": "adaptive-luma", "detector": "adaptive", "params": {"luma_only": True, "window_width": 3}},
    {"name": "adaptive-loose", "detector": "adaptive", "params": {"adaptive_threshold": 2.0, "min_content_val": 8.0, "min_scene_len": 0}},
    {"name": "threshold", "detector": "threshold", "params": {}},
    {"name": "threshold-bias", "detector": "threshold", "params": {"fade_bias": 0.5, "add_final_scene": True, "min_scene_len": 0}},
    {"name": "threshold-out", "detector": "threshold", "params": {"min_out_length": 12, "threshold": 30.0}},
    {"name": "threshold-ceiling", "detector": "threshold", "params": {"method": "ceiling", "threshold": 200.0, "min_scene_len": 0}},
    {"name": "histogram", "detector": "histogram", "params": {}},
    {"name": "histogram-256", "detector": "histogram", "params": {"bins": 256, "threshold": 0.05, "min_scene_len": 0}},
    {"name": "hash", "detector": "hash", "params": {}},
    {"name": "hash-16", "detector": "hash", "params": {"size": 16, "threshold": 0.395, "min_scene_len": 0}},
    {"name": "hash-odd", "detector": "hash", "params": {"size": 6, "lowpass": 3}},
]


def make_detector(kind, params):
    p = dict(params)
    if kind in ("content", "adaptive") and "weights" in p:
        p["weights"] = ContentDetector.Components(*p["weights"])
    if kind == "content":
        if "filter_mode" in p:
            p["filter_mode"] = FlashFilter.Mode[p["filter_mode"].upper()]
        return ContentDetector(**p)
    if kind == "adaptive":
        return AdaptiveDetector(**p)
    if kind == "threshold":
        if "method" in p:
            p["method"] = ThresholdDetector.Method[p["method"].upper()]
        return ThresholdDetector(**p)
    if kind == "histogram":
        return HistogramDetector(**p)
    if kind == "hash":
        return HashDetector(**p)
    raise ValueError(kind)


# Source sizes resized the way SceneManager's auto-downscale does (longest
# side to 256), covering both branches of OpenCV's AArch64 builds: widths
# that shrink by up to 3x, and by more.
AUTO_SIZES = [
    (1920, 1080), (1280, 720), (1080, 1920), (720, 1280), (854, 480), (770, 432),
    (768, 432), (720, 576), (720, 480), (640, 480), (640, 360), (512, 288),
    (480, 270), (576, 720), (480, 640), (360, 640), (404, 720), (333, 500),
    (527, 715), (362, 367), (622, 725), (300, 200), (258, 146), (101, 300),
    (30, 700), (10, 300), (767, 767), (514, 290), (700, 30), (13, 265), (5, 265),
    (40, 259), (146, 258), (447, 653), (395, 765),
]
# (source, destination) pairs for fixed downscale factors of 2, 3 and 4.
FIXED_SIZES = [
    ((640, 360), (320, 180)), ((641, 361), (320, 180)), ((1920, 1080), (640, 360)),
    ((1280, 720), (320, 180)), ((427, 241), (214, 120)), ((22, 8), (11, 4)),
    ((300, 100), (150, 100)), ((90, 60), (31, 20)),
]
# Greyscale INTER_AREA reductions, as the hash detector does.
AREA_SIZES = [
    ((256, 144), (16, 16)), ((256, 144), (32, 32)), ((203, 120), (16, 16)),
    ((203, 120), (18, 18)), ((144, 256), (16, 16)), ((64, 64), (16, 16)),
    ((48, 30), (16, 16)), ((10, 12), (16, 16)),
]


def noise(n, seed):
    """n pseudo-random bytes; the Go test's refNoise makes the same ones."""
    mask = np.uint64(0xFFFFFFFF)
    h = (np.arange(n, dtype=np.uint64) * np.uint64(0x9E3779B1) + np.uint64(seed * 0x85EBCA77)) & mask
    h ^= h >> np.uint64(15)
    h = (h * np.uint64(0x2C1B3C6D)) & mask
    h ^= h >> np.uint64(12)
    h = (h * np.uint64(0x297A2D39)) & mask
    h ^= h >> np.uint64(15)
    return (h >> np.uint64(24)).astype(np.uint8)


def resize_checks():
    checks = []

    def add(src, dst, cn, interp, flag):
        seed = len(checks) + 1
        shape = (src[1], src[0], cn) if cn > 1 else (src[1], src[0])
        img = noise(src[0] * src[1] * cn, seed).reshape(shape)
        out = cv2.resize(img, dst, interpolation=flag)
        checks.append({
            "sw": src[0], "sh": src[1], "dw": dst[0], "dh": dst[1], "cn": cn,
            "interp": interp, "seed": seed, "crc32": zlib.crc32(out.tobytes()),
        })

    for w, h in AUTO_SIZES:
        factor = compute_downscale_factor(max(w, h))
        add((w, h), (max(1, round(w / factor)), max(1, round(h / factor))), 3, "linear", cv2.INTER_LINEAR)
    for src, dst in FIXED_SIZES:
        add(src, dst, 3, "linear", cv2.INTER_LINEAR)
    for src, dst in AREA_SIZES:
        add(src, dst, 1, "area", cv2.INTER_AREA)
    return checks


def downscale(frame):
    """The resize SceneManager._decode_thread applies with auto_downscale."""
    factor = compute_downscale_factor(max(frame.shape[1], frame.shape[0]))
    if factor > 1.0:
        frame = cv2.resize(
            frame,
            (
                max(1, round(frame.shape[1] / factor)),
                max(1, round(frame.shape[0] / factor)),
            ),
            interpolation=cv2.INTER_LINEAR,
        )
    return frame


def run(clip, frames, spec):
    detector = make_detector(spec["detector"], spec["params"])
    stats = StatsManager()
    detector.stats_manager = stats
    keys = detector.get_metrics()
    stats.register_metrics(keys)
    fps = float(clip["fps"])
    cuts = []
    timecodes = []
    for i, frame in enumerate(frames):
        tc = FrameTimecode(i, fps=fps)
        timecodes.append(tc)
        cuts += detector.process_frame(tc, downscale(frame))
    cuts += detector.post_process(timecodes[-1])
    metrics = {}
    for key in keys:
        metrics[key] = [
            float(stats.get_metrics(tc, [key])[0]) if stats.metrics_exist(tc, [key]) else None
            for tc in timecodes
        ]
    return {
        "name": spec["name"],
        "detector": spec["detector"],
        "params": spec["params"],
        "cuts": sorted({c.frame_num for c in cuts}),
        "metrics": metrics,
    }


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    dump, out_dir = Path(sys.argv[1]), Path(sys.argv[2])
    clips = json.loads((dump / "clips.json").read_text())
    result = {
        "scenedetect": scenedetect.__version__,
        "opencv": cv2.__version__,
        "numpy": np.__version__,
        "machine": platform.machine(),
        "system": platform.system(),
        "resize": resize_checks(),
        "clips": [],
    }
    for clip in clips:
        w, h, n = clip["width"], clip["height"], clip["frames"]
        raw = np.fromfile(dump / f"{clip['name']}.bgr", dtype=np.uint8)
        assert raw.size == w * h * 3 * n, f"{clip['name']}: unexpected dump size"
        frames = raw.reshape(n, h, w, 3)
        entry = dict(clip)
        entry["runs"] = [run(clip, frames, spec) for spec in RUNS]
        result["clips"].append(entry)
        print(f"{clip['name']}: {len(entry['runs'])} runs", file=sys.stderr)
    out = out_dir / f"reference_{platform.machine().lower()}_opencv{cv2.__version__}.json"
    out.write_text(json.dumps(result, separators=(",", ":")) + "\n")
    print(f"wrote {out}", file=sys.stderr)


if __name__ == "__main__":
    main()
