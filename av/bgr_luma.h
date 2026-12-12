// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

// Luma and grid sums of a packed BGR24 picture, with NEON on arm64 and
// SSSE3 on x86-64 where the CPU has it. The results are whole numbers and
// the same on every path.

#ifndef MEDIAMOLDER_BGR_LUMA_H
#define MEDIAMOLDER_BGR_LUMA_H

#include <stddef.h>
#include <stdint.h>
#if defined(__aarch64__)
#include <arm_neon.h>
#define MM_BGR_NEON 1
#define MM_BGR_SSSE3 0
#elif defined(__x86_64__) && (defined(__GNUC__) || defined(__clang__))
// The SSSE3 functions are built for that instruction set by a target
// attribute, whatever the compiler's flags, and only called when the CPU
// reports it.
#include <tmmintrin.h>
#define MM_BGR_NEON 0
#define MM_BGR_SSSE3 1
#else
#define MM_BGR_NEON 0
#define MM_BGR_SSSE3 0
#endif

// bgr24_luma_c writes the luma of n packed BGR pixels:
// (77 R + 150 G + 29 B + 128) >> 8.
static void bgr24_luma_c(const uint8_t *px, uint8_t *out, int n)
{
    for (int i = 0; i < n; i++) {
        uint32_t b = px[3 * i], g = px[3 * i + 1], r = px[3 * i + 2];
        out[i] = (uint8_t)((77 * r + 150 * g + 29 * b + 128) >> 8);
    }
}

// bgr24_sum_c adds the B, G and R of n packed BGR pixels to sum.
static void bgr24_sum_c(const uint8_t *px, int n, uint64_t *sum)
{
    uint32_t sb = 0, sg = 0, sr = 0;
    for (int i = 0; i < n; i++) {
        sb += px[3 * i];
        sg += px[3 * i + 1];
        sr += px[3 * i + 2];
    }
    sum[0] += sb;
    sum[1] += sg;
    sum[2] += sr;
}

#if MM_BGR_NEON
static void bgr24_luma_simd(const uint8_t *px, uint8_t *out, int n)
{
    const uint8x16_t kb = vdupq_n_u8(29), kg = vdupq_n_u8(150), kr = vdupq_n_u8(77);
    int i = 0;
    for (; i + 16 <= n; i += 16) {
        uint8x16x3_t p = vld3q_u8(px + 3 * i);
        uint16x8_t lo = vmull_u8(vget_low_u8(p.val[0]), vget_low_u8(kb));
        uint16x8_t hi = vmull_high_u8(p.val[0], kb);
        lo = vmlal_u8(lo, vget_low_u8(p.val[1]), vget_low_u8(kg));
        hi = vmlal_high_u8(hi, p.val[1], kg);
        lo = vmlal_u8(lo, vget_low_u8(p.val[2]), vget_low_u8(kr));
        hi = vmlal_high_u8(hi, p.val[2], kr);
        // The weights add up to 256, so a sum is at most 255*256 and the
        // rounding shift cannot overflow 16 bits.
        vst1q_u8(out + i, vcombine_u8(vrshrn_n_u16(lo, 8), vrshrn_n_u16(hi, 8)));
    }
    bgr24_luma_c(px + 3 * i, out + i, n - i);
}

static void bgr24_sum_simd(const uint8_t *px, int n, uint64_t *sum)
{
    uint32_t sb = 0, sg = 0, sr = 0;
    int i = 0;
    for (; i + 16 <= n; i += 16) {
        uint8x16x3_t p = vld3q_u8(px + 3 * i);
        sb += vaddlvq_u8(p.val[0]);
        sg += vaddlvq_u8(p.val[1]);
        sr += vaddlvq_u8(p.val[2]);
    }
    sum[0] += sb;
    sum[1] += sg;
    sum[2] += sr;
    bgr24_sum_c(px + 3 * i, n - i, sum);
}
#elif MM_BGR_SSSE3
// bgr24_split_ssse3 loads 16 packed BGR pixels and separates the channels.
__attribute__((target("ssse3"))) static inline void
bgr24_split_ssse3(const uint8_t *px, __m128i *b, __m128i *g, __m128i *r)
{
    const __m128i in0 = _mm_loadu_si128((const __m128i *)px);
    const __m128i in1 = _mm_loadu_si128((const __m128i *)(px + 16));
    const __m128i in2 = _mm_loadu_si128((const __m128i *)(px + 32));
    const char z = (char)0x80;
    *b = _mm_or_si128(_mm_or_si128(
        _mm_shuffle_epi8(in0, _mm_setr_epi8(0, 3, 6, 9, 12, 15, z, z, z, z, z, z, z, z, z, z)),
        _mm_shuffle_epi8(in1, _mm_setr_epi8(z, z, z, z, z, z, 2, 5, 8, 11, 14, z, z, z, z, z))),
        _mm_shuffle_epi8(in2, _mm_setr_epi8(z, z, z, z, z, z, z, z, z, z, z, 1, 4, 7, 10, 13)));
    *g = _mm_or_si128(_mm_or_si128(
        _mm_shuffle_epi8(in0, _mm_setr_epi8(1, 4, 7, 10, 13, z, z, z, z, z, z, z, z, z, z, z)),
        _mm_shuffle_epi8(in1, _mm_setr_epi8(z, z, z, z, z, 0, 3, 6, 9, 12, 15, z, z, z, z, z))),
        _mm_shuffle_epi8(in2, _mm_setr_epi8(z, z, z, z, z, z, z, z, z, z, z, 2, 5, 8, 11, 14)));
    *r = _mm_or_si128(_mm_or_si128(
        _mm_shuffle_epi8(in0, _mm_setr_epi8(2, 5, 8, 11, 14, z, z, z, z, z, z, z, z, z, z, z)),
        _mm_shuffle_epi8(in1, _mm_setr_epi8(z, z, z, z, z, 1, 4, 7, 10, 13, z, z, z, z, z, z))),
        _mm_shuffle_epi8(in2, _mm_setr_epi8(z, z, z, z, z, z, z, z, z, z, 0, 3, 6, 9, 12, 15)));
}

__attribute__((target("ssse3"))) static void
bgr24_luma_simd(const uint8_t *px, uint8_t *out, int n)
{
    const __m128i zero = _mm_setzero_si128();
    const __m128i kb = _mm_set1_epi16(29), kg = _mm_set1_epi16(150), kr = _mm_set1_epi16(77);
    const __m128i half = _mm_set1_epi16(128);
    int i = 0;
    for (; i + 16 <= n; i += 16) {
        __m128i b, g, r;
        bgr24_split_ssse3(px + 3 * i, &b, &g, &r);
        // 16-bit lanes hold the sum exactly: it is at most 255*256 + 128,
        // and the shift is a logical one.
        __m128i lo = _mm_add_epi16(_mm_add_epi16(
            _mm_mullo_epi16(_mm_unpacklo_epi8(b, zero), kb),
            _mm_mullo_epi16(_mm_unpacklo_epi8(g, zero), kg)),
            _mm_mullo_epi16(_mm_unpacklo_epi8(r, zero), kr));
        __m128i hi = _mm_add_epi16(_mm_add_epi16(
            _mm_mullo_epi16(_mm_unpackhi_epi8(b, zero), kb),
            _mm_mullo_epi16(_mm_unpackhi_epi8(g, zero), kg)),
            _mm_mullo_epi16(_mm_unpackhi_epi8(r, zero), kr));
        lo = _mm_srli_epi16(_mm_add_epi16(lo, half), 8);
        hi = _mm_srli_epi16(_mm_add_epi16(hi, half), 8);
        _mm_storeu_si128((__m128i *)(out + i), _mm_packus_epi16(lo, hi));
    }
    bgr24_luma_c(px + 3 * i, out + i, n - i);
}

__attribute__((target("ssse3"))) static void
bgr24_sum_simd(const uint8_t *px, int n, uint64_t *sum)
{
    const __m128i zero = _mm_setzero_si128();
    __m128i sb = zero, sg = zero, sr = zero;
    int i = 0;
    for (; i + 16 <= n; i += 16) {
        __m128i b, g, r;
        bgr24_split_ssse3(px + 3 * i, &b, &g, &r);
        sb = _mm_add_epi64(sb, _mm_sad_epu8(b, zero));
        sg = _mm_add_epi64(sg, _mm_sad_epu8(g, zero));
        sr = _mm_add_epi64(sr, _mm_sad_epu8(r, zero));
    }
    uint64_t t[2];
    _mm_storeu_si128((__m128i *)t, sb);
    sum[0] += t[0] + t[1];
    _mm_storeu_si128((__m128i *)t, sg);
    sum[1] += t[0] + t[1];
    _mm_storeu_si128((__m128i *)t, sr);
    sum[2] += t[0] + t[1];
    bgr24_sum_c(px + 3 * i, n - i, sum);
}
#endif

// bgr24_luma_grid writes the luma plane of a packed BGR24 picture of w by
// h pixels, and adds each pixel's B, G and R to the three sums of its cell
// in a grid of gw by gh cells: cell (cx, cy) covers columns cx*w/gw up to
// (cx+1)*w/gw and the rows y with y*gh/h == cy. sums holds gw*gh*3 values.
static void bgr24_luma_grid(const uint8_t *bgr, int w, int h, uint8_t *luma, int gw, int gh, uint64_t *sums)
{
    void (*luma_row)(const uint8_t *, uint8_t *, int) = bgr24_luma_c;
    void (*sum_run)(const uint8_t *, int, uint64_t *) = bgr24_sum_c;
#if MM_BGR_NEON
    luma_row = bgr24_luma_simd;
    sum_run = bgr24_sum_simd;
#elif MM_BGR_SSSE3
    if (__builtin_cpu_supports("ssse3")) {
        luma_row = bgr24_luma_simd;
        sum_run = bgr24_sum_simd;
    }
#endif
    for (int y = 0; y < h; y++) {
        int cy = (int)((int64_t)y * gh / h);
        const uint8_t *row = bgr + (size_t)y * w * 3;
        luma_row(row, luma + (size_t)y * w, w);
        for (int cx = 0; cx < gw; cx++) {
            int x0 = (int)((int64_t)cx * w / gw), x1 = (int)((int64_t)(cx + 1) * w / gw);
            sum_run(row + 3 * (size_t)x0, x1 - x0, sums + 3 * ((size_t)cy * gw + cx));
        }
    }
}

#endif // MEDIAMOLDER_BGR_LUMA_H
