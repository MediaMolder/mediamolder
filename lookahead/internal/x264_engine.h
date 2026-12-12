/* Copyright (C) 2003-2025 x264 project
 * SPDX-License-Identifier: GPL-2.0-or-later
 *
 * The frame-cost engine of the lookahead on x264's own kernels. See
 * x264_engine.c. */

#ifndef MM_X264_ENGINE_H
#define MM_X264_ENGINE_H

#include <stdint.h>

/* mm_x264_frame is one lowres frame: its four planes (integer and the three
 * half-pel ones), each stride bytes a row, the pixel at (x, y) at
 * (y + padv) * stride + x + padh. */
typedef struct {
    const uint8_t *plane[4];
    int stride, width, height;
    int mbw, mbh;
    int padh, padv;
} mm_x264_frame;

typedef struct {
    int32_t p, i;
} mm_x264_cost;

/* mm_x264_init picks x264's kernels for this CPU and takes the table of
 * motion-vector costs. It must be called once, before anything else. */
void mm_x264_init(const int32_t *mv_cost, int n_mv_cost);

/* mm_x264_frame_cost is lowresFrameCostDir: the intra cost of every block
 * of fenc into intra_cost when do_intra is set, then the sum over the
 * interior blocks of the intra cost and of the lower of the intra and inter
 * cost. With ref NULL there is no inter cost. mv and mv_cost are the
 * frame's caches for this distance and direction. */
mm_x264_cost mm_x264_frame_cost(const uint8_t *f0, const uint8_t *r0,
                                const uint8_t *r1, const uint8_t *r2,
                                const uint8_t *r3, int stride, int width,
                                int height, int mbw, int mbh, int padh,
                                int padv, int32_t *intra_cost, int do_intra,
                                int16_t *mv, int32_t *mv_cost);

/* mm_x264_lowres is fillLowres: the active rows of the four lowres planes
 * of a src_w by src_h luma plane, sixteen pixels at a time. Each d points
 * at its plane's pixel (0, 0), with rows dst_stride apart. It returns the
 * sum of the pixels of the first plane. This one is not x264's code: its
 * lowres assembly wants aligned, padded planes, which these are not. */
uint64_t mm_x264_lowres(const uint8_t *src, int src_stride, int src_w,
                        int src_h, uint8_t *d0, uint8_t *dh, uint8_t *dv,
                        uint8_t *dc, int dst_stride);

/* mm_x264_ac_energy is LowresFrameACEnergy. */
int64_t mm_x264_ac_energy(const uint8_t *f0, int stride, int mbw, int mbh,
                          int padh, int padv);

#endif
