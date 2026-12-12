//go:build with_x264asm && cgo && !windows

/* Copyright (C) 2003-2025 x264 project
 * SPDX-License-Identifier: GPL-2.0-or-later
 *
 * The frame-cost engine of the lookahead, in C, on x264's own kernels.
 *
 * It is the Go engine (me.go, intra_pred.go, energy.go) statement for
 * statement, and must give the same numbers: the Go engine stays the
 * default and the reference, and the tests hold this file to it. What it
 * takes from x264 (encoder/slicetype.c, slicetype_mb_cost) is the part that
 * costs the time:
 *
 *   pixf.satd[PIXEL_8x8]        every block comparison
 *   pixf.intra_satd_x3_8x8c     the DC, H and V predictions and their costs
 *   predict_8x8c[I_PRED_CHROMA_P]
 *   mc.copy[PIXEL_8x8]          the source block into an aligned buffer
 *
 * each in the assembly x264 picks for the CPU. These are not part of
 * x264's public interface, so this file builds against x264's source tree
 * and links its static library.
 *
 * The edge filter and the six angled predictions are not x264's. The Go
 * ones compute in 8 bits where x264 computes in int, leave edge[8] unset,
 * and two of them leave pixels unwritten; the detector's rules are set on
 * the costs that result, so they are reproduced here as they are. */

#include "common/common.h"

#include "x264_engine.h"

#if defined(__aarch64__)
#include <arm_neon.h>
#elif defined(__SSE2__)
#include <emmintrin.h>
#endif

#define MB 8
#define ME_RANGE 16
#define LOWRES_PENALTY 4
#define INTRA_PENALTY 5
#define SKIP_BIAS 5
#define UNINIT_MVX 0x7FFF

static x264_pixel_function_t mm_pixf;
static x264_mc_functions_t mm_mc;
static x264_predict_t mm_predict_8x8c[7];
static int32_t mm_mv_cost[65];
static int mm_n_mv_cost;

void mm_x264_init(const int32_t *mv_cost, int n_mv_cost)
{
    uint32_t cpu = x264_cpu_detect();
    x264_pixel_init(cpu, &mm_pixf);
    x264_mc_init(cpu, &mm_mc, 0);
    x264_predict_8x8c_init(cpu, mm_predict_8x8c);
    /* mm_mv_cost_one reads entry n-1 for a long vector, so there is always
     * at least one entry: with no table every vector costs nothing. */
    if (n_mv_cost > 65)
        n_mv_cost = 65;
    if (n_mv_cost < 1 || !mv_cost) {
        mm_mv_cost[0] = 0;
        mm_n_mv_cost = 1;
        return;
    }
    memcpy(mm_mv_cost, mv_cost, n_mv_cost * sizeof(*mv_cost));
    mm_n_mv_cost = n_mv_cost;
}

static inline const uint8_t *mm_at(const mm_x264_frame *f, int p, int x, int y)
{
    return f->plane[p] + (intptr_t)(y + f->padv) * f->stride + x + f->padh;
}

/* ---- intra (LowresMBIntraCost, full8x8IntraSATD) ---- */

/* The Go f1 and f2 work in bytes, so the sum wraps at 256 before the shift. */
static inline uint8_t f1(uint8_t a, uint8_t b)
{
    return (uint8_t)(a + b + 1) >> 1;
}

static inline uint8_t f2(uint8_t a, uint8_t b, uint8_t c)
{
    return (uint8_t)(a + 2 * b + c + 2) >> 2;
}

/* predict8x8Filter. top has sixteen pixels; edge starts zeroed and edge[8]
 * is never set. */
static void mm_pred_filter(const uint8_t *top, const uint8_t *left, uint8_t lt,
                           int has_tr, uint8_t *edge)
{
    edge[15] = f2(top[0], lt, left[0]);
    edge[14] = f2(lt, left[0], left[1]);
    edge[13] = f2(left[0], left[1], left[2]);
    edge[12] = f2(left[1], left[2], left[3]);
    edge[11] = f2(left[2], left[3], left[4]);
    edge[10] = f2(left[3], left[4], left[5]);
    edge[9] = f2(left[4], left[5], left[6]);
    edge[7] = (uint8_t)(left[6] + 3 * left[7] + 2) >> 2;
    edge[6] = edge[7];
    edge[16] = f2(lt, top[0], top[1]);
    for (int i = 1; i < 7; i++)
        edge[16 + i] = f2(top[i - 1], top[i], top[i + 1]);
    uint8_t t7 = top[7];
    uint8_t t8 = has_tr ? top[8] : t7;
    edge[23] = f2(top[6], t7, t8);
    if (has_tr) {
        for (int i = 8; i < 15; i++)
            edge[16 + i] = f2(top[i - 1], top[i], top[i + 1]);
        edge[31] = (uint8_t)(top[14] + 3 * top[15] + 2) >> 2;
        edge[32] = edge[31];
    } else {
        for (int k = 24; k <= 32; k++)
            edge[k] = t7;
    }
}

/* The six angled predictions, generated from the Go functions of the same
 * names: P(i) is pred[i] of the Go code, in a block FDEC_STRIDE wide. */
#define P(i) pix[((i) >> 3) * FDEC_STRIDE + ((i) & 7)]

static void mm_pred_ddl(const uint8_t *edge, uint8_t *pix)
{
    const uint8_t *t = edge + 16;
    P(0) = f2(t[0], t[1], t[2]);
    P(1) = f2(t[1], t[2], t[3]);
    P(8) = P(1);
    P(2) = f2(t[2], t[3], t[4]);
    P(9) = P(2);
    P(16) = P(9);
    P(3) = f2(t[3], t[4], t[5]);
    P(10) = P(3);
    P(17) = P(10);
    P(24) = P(17);
    P(4) = f2(t[4], t[5], t[6]);
    P(11) = P(4);
    P(18) = P(11);
    P(25) = P(18);
    P(32) = P(25);
    P(5) = f2(t[5], t[6], t[7]);
    P(12) = P(5);
    P(19) = P(12);
    P(26) = P(19);
    P(33) = P(26);
    P(40) = P(33);
    P(6) = f2(t[6], t[7], t[8]);
    P(13) = P(6);
    P(20) = P(13);
    P(27) = P(20);
    P(34) = P(27);
    P(41) = P(34);
    P(48) = P(41);
    P(7) = f2(t[7], t[8], t[9]);
    P(14) = P(7);
    P(21) = P(14);
    P(28) = P(21);
    P(35) = P(28);
    P(42) = P(35);
    P(49) = P(42);
    P(56) = P(49);
    P(15) = f2(t[8], t[9], t[10]);
    P(22) = P(15);
    P(29) = P(22);
    P(36) = P(29);
    P(43) = P(36);
    P(50) = P(43);
    P(57) = P(50);
    P(23) = f2(t[9], t[10], t[11]);
    P(30) = P(23);
    P(37) = P(30);
    P(44) = P(37);
    P(51) = P(44);
    P(58) = P(51);
    P(31) = f2(t[10], t[11], t[12]);
    P(38) = P(31);
    P(45) = P(38);
    P(52) = P(45);
    P(59) = P(52);
    P(39) = f2(t[11], t[12], t[13]);
    P(46) = P(39);
    P(53) = P(46);
    P(60) = P(53);
    P(47) = f2(t[12], t[13], t[14]);
    P(54) = P(47);
    P(61) = P(54);
    P(55) = f2(t[13], t[14], t[15]);
    P(62) = P(55);
    P(63) = f2(t[14], t[15], t[15]);
}

static void mm_pred_ddr(const uint8_t *edge, uint8_t *pix)
{
    const uint8_t *t = edge + 16;
    uint8_t l[8];
    for (int i = 0; i < 8; i++)
        l[i] = edge[14 - i];
    uint8_t lt = edge[15];
    P(7*8+0) = f2(l[7], l[6], l[5]);
    P(6*8+0) = f2(l[6], l[5], l[4]);
    P(7*8+1) = P(6*8+0);
    P(5*8+0) = f2(l[5], l[4], l[3]);
    P(6*8+1) = P(5*8+0);
    P(7*8+2) = P(6*8+1);
    P(4*8+0) = f2(l[4], l[3], l[2]);
    P(5*8+1) = P(4*8+0);
    P(6*8+2) = P(5*8+1);
    P(7*8+3) = P(6*8+2);
    P(3*8+0) = f2(l[3], l[2], l[1]);
    P(4*8+1) = P(3*8+0);
    P(5*8+2) = P(4*8+1);
    P(6*8+3) = P(5*8+2);
    P(7*8+4) = P(6*8+3);
    P(2*8+0) = f2(l[2], l[1], l[0]);
    P(3*8+1) = P(2*8+0);
    P(4*8+2) = P(3*8+1);
    P(5*8+3) = P(4*8+2);
    P(6*8+4) = P(5*8+3);
    P(7*8+5) = P(6*8+4);
    P(1*8+0) = f2(l[1], l[0], lt);
    P(2*8+1) = P(1*8+0);
    P(3*8+2) = P(2*8+1);
    P(4*8+3) = P(3*8+2);
    P(5*8+4) = P(4*8+3);
    P(6*8+5) = P(5*8+4);
    P(7*8+6) = P(6*8+5);
    P(0*8+0) = f2(l[0], lt, t[0]);
    P(1*8+1) = P(0*8+0);
    P(2*8+2) = P(1*8+1);
    P(3*8+3) = P(2*8+2);
    P(4*8+4) = P(3*8+3);
    P(5*8+5) = P(4*8+4);
    P(6*8+6) = P(5*8+5);
    P(7*8+7) = P(6*8+6);
    P(1*8+0) = f2(lt, t[0], t[1]);
    P(2*8+1) = P(1*8+0);
    P(3*8+2) = P(2*8+1);
    P(4*8+3) = P(3*8+2);
    P(5*8+4) = P(4*8+3);
    P(6*8+5) = P(5*8+4);
    P(7*8+6) = P(6*8+5);
    P(2*8+0) = f2(t[0], t[1], t[2]);
    P(3*8+1) = P(2*8+0);
    P(4*8+2) = P(3*8+1);
    P(5*8+3) = P(4*8+2);
    P(6*8+4) = P(5*8+3);
    P(7*8+5) = P(6*8+4);
    P(3*8+0) = f2(t[1], t[2], t[3]);
    P(4*8+1) = P(3*8+0);
    P(5*8+2) = P(4*8+1);
    P(6*8+3) = P(5*8+2);
    P(7*8+4) = P(6*8+3);
    P(4*8+0) = f2(t[2], t[3], t[4]);
    P(5*8+1) = P(4*8+0);
    P(6*8+2) = P(5*8+1);
    P(7*8+3) = P(6*8+2);
    P(5*8+0) = f2(t[3], t[4], t[5]);
    P(6*8+1) = P(5*8+0);
    P(7*8+2) = P(6*8+1);
    P(6*8+0) = f2(t[4], t[5], t[6]);
    P(7*8+1) = P(6*8+0);
    P(7*8+0) = f2(t[5], t[6], t[7]);
}

static void mm_pred_vr(const uint8_t *edge, uint8_t *pix)
{
    const uint8_t *t = edge + 16;
    uint8_t l[8];
    for (int i = 0; i < 8; i++)
        l[i] = edge[14 - i];
    uint8_t lt = edge[15];
    P(6*8+0) = f2(l[5], l[4], l[3]);
    P(7*8+0) = f2(l[6], l[5], l[4]);
    P(4*8+0) = f2(l[3], l[2], l[1]);
    P(6*8+1) = P(4*8+0);
    P(5*8+0) = f2(l[4], l[3], l[2]);
    P(7*8+1) = P(5*8+0);
    P(2*8+0) = f2(l[1], l[0], lt);
    P(4*8+1) = P(2*8+0);
    P(6*8+2) = P(4*8+1);
    P(3*8+0) = f2(l[2], l[1], l[0]);
    P(5*8+1) = P(3*8+0);
    P(7*8+2) = P(5*8+1);
    P(1*8+0) = f2(l[0], lt, t[0]);
    P(3*8+1) = P(1*8+0);
    P(5*8+2) = P(3*8+1);
    P(7*8+3) = P(5*8+2);
    P(0*8+0) = f1(lt, t[0]);
    P(2*8+1) = P(0*8+0);
    P(4*8+2) = P(2*8+1);
    P(6*8+3) = P(4*8+2);
    P(1*8+1) = f2(lt, t[0], t[1]);
    P(3*8+2) = P(1*8+1);
    P(5*8+3) = P(3*8+2);
    P(7*8+4) = P(5*8+3);
    P(0*8+1) = f1(t[0], t[1]);
    P(2*8+2) = P(0*8+1);
    P(4*8+3) = P(2*8+2);
    P(6*8+4) = P(4*8+3);
    P(1*8+2) = f2(t[0], t[1], t[2]);
    P(3*8+3) = P(1*8+2);
    P(5*8+4) = P(3*8+3);
    P(7*8+5) = P(5*8+4);
    P(0*8+2) = f1(t[1], t[2]);
    P(2*8+3) = P(0*8+2);
    P(4*8+4) = P(2*8+3);
    P(6*8+5) = P(4*8+4);
    P(1*8+3) = f2(t[1], t[2], t[3]);
    P(3*8+4) = P(1*8+3);
    P(5*8+5) = P(3*8+4);
    P(7*8+6) = P(5*8+5);
    P(0*8+3) = f1(t[2], t[3]);
    P(2*8+4) = P(0*8+3);
    P(4*8+5) = P(2*8+4);
    P(6*8+6) = P(4*8+5);
    P(1*8+4) = f2(t[2], t[3], t[4]);
    P(3*8+5) = P(1*8+4);
    P(5*8+6) = P(3*8+5);
    P(7*8+7) = P(5*8+6);
    P(0*8+4) = f1(t[3], t[4]);
    P(2*8+5) = P(0*8+4);
    P(4*8+6) = P(2*8+5);
    P(6*8+7) = P(4*8+6);
    P(1*8+5) = f2(t[3], t[4], t[5]);
    P(3*8+6) = P(1*8+5);
    P(5*8+7) = P(3*8+6);
    P(0*8+5) = f1(t[4], t[5]);
    P(2*8+6) = P(0*8+5);
    P(4*8+7) = P(2*8+6);
    P(1*8+6) = f2(t[4], t[5], t[6]);
    P(3*8+7) = P(1*8+6);
    P(0*8+6) = f1(t[5], t[6]);
    P(2*8+7) = P(0*8+6);
    P(1*8+7) = f2(t[5], t[6], t[7]);
    P(0*8+7) = f1(t[6], t[7]);
}

static void mm_pred_hd(const uint8_t *edge, uint8_t *pix)
{
    const uint8_t *t = edge + 16;
    uint8_t l[8];
    for (int i = 0; i < 8; i++)
        l[i] = edge[14 - i];
    uint8_t lt = edge[15];
    P(7*8+0) = f1(l[6], l[7]);
    P(7*8+1) = f2(l[5], l[6], l[7]);
    P(6*8+0) = f1(l[5], l[6]);
    P(6*8+1) = f2(l[4], l[5], l[6]);
    P(7*8+2) = P(6*8+1);
    P(5*8+0) = f1(l[4], l[5]);
    P(6*8+2) = P(5*8+0);
    P(5*8+1) = f2(l[3], l[4], l[5]);
    P(6*8+3) = P(5*8+1);
    P(7*8+4) = P(6*8+3);
    P(4*8+0) = f1(l[3], l[4]);
    P(5*8+2) = P(4*8+0);
    P(6*8+4) = P(5*8+2);
    P(4*8+1) = f2(l[2], l[3], l[4]);
    P(5*8+3) = P(4*8+1);
    P(6*8+5) = P(5*8+3);
    P(7*8+6) = P(6*8+5);
    P(3*8+0) = f1(l[2], l[3]);
    P(4*8+2) = P(3*8+0);
    P(5*8+4) = P(4*8+2);
    P(6*8+6) = P(5*8+4);
    P(3*8+1) = f2(l[1], l[2], l[3]);
    P(4*8+3) = P(3*8+1);
    P(5*8+5) = P(4*8+3);
    P(6*8+7) = P(5*8+5);
    P(7*8+5) = P(6*8+7);
    P(2*8+0) = f1(l[1], l[2]);
    P(3*8+2) = P(2*8+0);
    P(4*8+4) = P(3*8+2);
    P(5*8+6) = P(4*8+4);
    P(2*8+1) = f2(l[0], l[1], l[2]);
    P(3*8+3) = P(2*8+1);
    P(4*8+5) = P(3*8+3);
    P(5*8+7) = P(4*8+5);
    P(6*8+5) = P(5*8+7);
    P(1*8+0) = f1(l[0], l[1]);
    P(2*8+2) = P(1*8+0);
    P(3*8+4) = P(2*8+2);
    P(4*8+6) = P(3*8+4);
    P(1*8+1) = f2(lt, l[0], l[1]);
    P(2*8+3) = P(1*8+1);
    P(3*8+5) = P(2*8+3);
    P(4*8+7) = P(3*8+5);
    P(5*8+5) = P(4*8+7);
    P(0*8+0) = f1(lt, l[0]);
    P(1*8+2) = P(0*8+0);
    P(2*8+4) = P(1*8+2);
    P(3*8+6) = P(2*8+4);
    P(0*8+1) = f2(l[0], lt, t[0]);
    P(1*8+3) = P(0*8+1);
    P(2*8+5) = P(1*8+3);
    P(3*8+7) = P(2*8+5);
    P(4*8+5) = P(3*8+7);
    P(0*8+2) = f2(t[1], t[0], lt);
    P(1*8+4) = P(0*8+2);
    P(2*8+6) = P(1*8+4);
    P(3*8+5) = P(2*8+6);
    P(0*8+3) = f2(t[2], t[1], t[0]);
    P(1*8+5) = P(0*8+3);
    P(2*8+7) = P(1*8+5);
    P(3*8+4) = P(2*8+7);
    P(0*8+4) = f2(t[3], t[2], t[1]);
    P(1*8+6) = P(0*8+4);
    P(2*8+5) = P(1*8+6);
    P(0*8+5) = f2(t[4], t[3], t[2]);
    P(1*8+7) = P(0*8+5);
    P(2*8+4) = P(1*8+7);
    P(0*8+6) = f2(t[5], t[4], t[3]);
    P(1*8+5) = P(0*8+6);
    P(0*8+7) = f2(t[6], t[5], t[4]);
    P(1*8+4) = P(0*8+7);
}

static void mm_pred_vl(const uint8_t *edge, uint8_t *pix)
{
    const uint8_t *t = edge + 16;
    P(0) = f1(t[0], t[1]);
    P(1) = f2(t[0], t[1], t[2]);
    P(2) = f1(t[1], t[2]);
    P(3) = f2(t[1], t[2], t[3]);
    P(4) = f1(t[2], t[3]);
    P(5) = f2(t[2], t[3], t[4]);
    P(6) = f1(t[3], t[4]);
    P(7) = f2(t[3], t[4], t[5]);
    P(8) = f1(t[1], t[2]);
    P(0+1*8) = P(8);
    P(9) = f2(t[1], t[2], t[3]);
    P(1+1*8) = P(9);
    P(10) = f1(t[2], t[3]);
    P(2+1*8) = P(10);
    P(11) = f2(t[2], t[3], t[4]);
    P(3+1*8) = P(11);
    P(12) = f1(t[3], t[4]);
    P(4+1*8) = P(12);
    P(13) = f2(t[3], t[4], t[5]);
    P(5+1*8) = P(13);
    P(14) = f1(t[4], t[5]);
    P(6+1*8) = P(14);
    P(15) = f2(t[4], t[5], t[6]);
    P(7+1*8) = P(15);
    P(0+2*8) = f1(t[2], t[3]);
    P(1+2*8) = f2(t[2], t[3], t[4]);
    P(2+2*8) = f1(t[3], t[4]);
    P(3+2*8) = f2(t[3], t[4], t[5]);
    P(4+2*8) = f1(t[4], t[5]);
    P(5+2*8) = f2(t[4], t[5], t[6]);
    P(6+2*8) = f1(t[5], t[6]);
    P(7+2*8) = f2(t[5], t[6], t[7]);
    P(0+3*8) = f1(t[3], t[4]);
    P(1+3*8) = f2(t[3], t[4], t[5]);
    P(2+3*8) = f1(t[4], t[5]);
    P(3+3*8) = f2(t[4], t[5], t[6]);
    P(4+3*8) = f1(t[5], t[6]);
    P(5+3*8) = f2(t[5], t[6], t[7]);
    P(6+3*8) = f1(t[6], t[7]);
    P(7+3*8) = f2(t[6], t[7], t[8]);
    P(0+4*8) = f1(t[4], t[5]);
    P(1+4*8) = f2(t[4], t[5], t[6]);
    P(2+4*8) = f1(t[5], t[6]);
    P(3+4*8) = f2(t[5], t[6], t[7]);
    P(4+4*8) = f1(t[6], t[7]);
    P(5+4*8) = f2(t[6], t[7], t[8]);
    P(6+4*8) = f1(t[7], t[8]);
    P(7+4*8) = f2(t[7], t[8], t[9]);
    P(0+5*8) = f1(t[5], t[6]);
    P(1+5*8) = f2(t[5], t[6], t[7]);
    P(2+5*8) = f1(t[6], t[7]);
    P(3+5*8) = f2(t[6], t[7], t[8]);
    P(4+5*8) = f1(t[7], t[8]);
    P(5+5*8) = f2(t[7], t[8], t[9]);
    P(6+5*8) = f1(t[8], t[9]);
    P(7+5*8) = f2(t[8], t[9], t[10]);
    P(0+6*8) = f1(t[6], t[7]);
    P(1+6*8) = f2(t[6], t[7], t[8]);
    P(2+6*8) = f1(t[7], t[8]);
    P(3+6*8) = f2(t[7], t[8], t[9]);
    P(4+6*8) = f1(t[8], t[9]);
    P(5+6*8) = f2(t[8], t[9], t[10]);
    P(6+6*8) = f1(t[9], t[10]);
    P(7+6*8) = f2(t[9], t[10], t[11]);
    P(0+7*8) = f1(t[7], t[8]);
    P(1+7*8) = f2(t[7], t[8], t[9]);
    P(2+7*8) = f1(t[8], t[9]);
    P(3+7*8) = f2(t[8], t[9], t[10]);
    P(4+7*8) = f1(t[9], t[10]);
    P(5+7*8) = f2(t[9], t[10], t[11]);
    P(6+7*8) = f1(t[10], t[11]);
    P(7+7*8) = f2(t[10], t[11], t[12]);
}

static void mm_pred_hu(const uint8_t *edge, uint8_t *pix)
{
    uint8_t l[8];
    for (int i = 0; i < 8; i++)
        l[i] = edge[14 - i];
    P(0) = f1(l[0], l[1]);
    P(1) = f2(l[0], l[1], l[2]);
    P(2) = f1(l[1], l[2]);
    P(8) = P(2);
    P(3) = f2(l[1], l[2], l[3]);
    P(9) = P(3);
    P(4) = f1(l[2], l[3]);
    P(10) = P(4);
    P(16) = P(10);
    P(5) = f2(l[2], l[3], l[4]);
    P(11) = P(5);
    P(17) = P(11);
    P(6) = f1(l[3], l[4]);
    P(12) = P(6);
    P(18) = P(12);
    P(24) = P(18);
    P(7) = f2(l[3], l[4], l[5]);
    P(13) = P(7);
    P(19) = P(13);
    P(25) = P(19);
    P(14) = f1(l[4], l[5]);
    P(20) = P(14);
    P(26) = P(20);
    P(32) = P(26);
    P(15) = f2(l[4], l[5], l[6]);
    P(21) = P(15);
    P(27) = P(21);
    P(33) = P(27);
    P(22) = f1(l[5], l[6]);
    P(28) = P(22);
    P(34) = P(28);
    P(40) = P(34);
    P(23) = f2(l[5], l[6], l[7]);
    P(29) = P(23);
    P(35) = P(29);
    P(41) = P(35);
    P(30) = f1(l[6], l[7]);
    P(36) = P(30);
    P(42) = P(36);
    P(48) = P(42);
    P(31) = f2(l[6], l[7], l[7]);
    P(37) = P(31);
    P(43) = P(37);
    P(49) = P(43);
    P(38) = f1(l[7], l[7]);
    P(44) = P(38);
    P(50) = P(44);
    P(56) = P(50);
    P(39) = f1(l[7], l[7]);
    P(45) = P(39);
    P(51) = P(45);
    P(57) = P(51);
    P(46) = f1(l[7], l[7]);
    P(52) = P(46);
    P(58) = P(52);
    P(47) = f1(l[7], l[7]);
    P(53) = P(47);
    P(59) = P(53);
    P(54) = f1(l[7], l[7]);
    P(60) = P(54);
    P(55) = f1(l[7], l[7]);
    P(61) = P(55);
    P(62) = f1(l[7], l[7]);
    P(63) = f1(l[7], l[7]);
}

#undef P

typedef void (*mm_pred_fn)(const uint8_t *edge, uint8_t *pix);

static const mm_pred_fn mm_pred_angled[6] = {
    mm_pred_ddl, mm_pred_ddr, mm_pred_vr, mm_pred_hd, mm_pred_vl, mm_pred_hu,
};

static int32_t mm_intra_cost(const mm_x264_frame *f, int mbx, int mby)
{
    /* The layout x264's lookahead uses: the block eight pixels into the
     * second row of an aligned buffer FDEC_STRIDE wide, its neighbours
     * around it, and the source block in a buffer FENC_STRIDE wide. */
    ALIGNED_ARRAY_32( pixel, pix1,[9*FDEC_STRIDE] );
    ALIGNED_ARRAY_16( pixel, fenc,[8*FENC_STRIDE] );
    pixel *pix = &pix1[8 + FDEC_STRIDE];
    const uint8_t *src = mm_at(f, 0, mbx * MB, mby * MB);
    int stride = f->stride;
    uint8_t top[16] = {0};
    uint8_t left[8];
    uint8_t lt = 128;
    int has_tr = 0;

    /* A neighbour outside the picture is 128, as in the Go engine; x264
     * reads the padding there. */
    if (mby > 0)
        memcpy(top, src - stride, 8);
    else
        memset(top, 128, 8);
    for (int y = 0; y < 8; y++)
        left[y] = mbx > 0 ? src[y * stride - 1] : 128;
    if (mby > 0 && mbx > 0)
        lt = src[-stride - 1];
    if (mby > 0 && mbx + 1 < f->mbw) {
        memcpy(top + 8, src - stride + 8, 8);
        has_tr = 1;
    } else if (mby > 0) {
        memset(top + 8, top[7], 8);
    }

    memset(pix1, 0, sizeof(pix1));
    memcpy(pix - FDEC_STRIDE, top, 16);
    pix[-FDEC_STRIDE - 1] = lt;
    for (int y = 0; y < 8; y++)
        pix[y * FDEC_STRIDE - 1] = left[y];
    mm_mc.copy[PIXEL_8x8](fenc, FENC_STRIDE, (pixel *)src, stride, 8);

    int satds[3];
    mm_pixf.intra_satd_x3_8x8c(fenc, pix, satds);
    int best = X264_MIN3(satds[0], satds[1], satds[2]);

    mm_predict_8x8c[I_PRED_CHROMA_P](pix);
    int satd = mm_pixf.satd[PIXEL_8x8](fenc, FENC_STRIDE, pix, FDEC_STRIDE);
    best = X264_MIN(best, satd);

    uint8_t edge[36] = {0};
    mm_pred_filter(top, left, lt, has_tr, edge);
    for (int i = 0; i < 6; i++) {
        /* Cleared each time: the DDR and HD predictions leave pixels
         * unwritten, and their cost is taken with those at zero. */
        for (int y = 0; y < 8; y++)
            memset(pix + y * FDEC_STRIDE, 0, 8);
        mm_pred_angled[i](edge, pix);
        satd = mm_pixf.satd[PIXEL_8x8](fenc, FENC_STRIDE, pix, FDEC_STRIDE);
        best = X264_MIN(best, satd);
    }
    return best + INTRA_PENALTY + LOWRES_PENALTY;
}

/* ---- inter (DiamondME, lowresMBInterCostDir) ---- */

static inline int32_t mm_mv_cost_one(int d)
{
    if (d < 0)
        d = -d;
    if (d >= mm_n_mv_cost)
        d = mm_n_mv_cost - 1;
    return mm_mv_cost[d];
}

static inline int32_t mm_mv_cost_at(int dx, int dy)
{
    return mm_mv_cost_one(dx) + mm_mv_cost_one(dy);
}

static inline int mm_median(int a, int b, int c)
{
    return x264_median(a, b, c);
}

/* DiamondME. mvc holds n candidate vectors; the result goes to *bx, *by. */
static int32_t mm_diamond_me(const mm_x264_frame *fenc, const mm_x264_frame *ref,
                             int mbx, int mby, int pmvx, int pmvy,
                             int16_t (*mvc)[2], int n, int *bx, int *by)
{
    ALIGNED_ARRAY_16( pixel, fbuf,[8*FENC_STRIDE] );
    int stride = ref->stride;
    int min_x = X264_MAX(-mbx * MB - ref->padh, -ME_RANGE);
    int max_x = X264_MIN(ref->width - (mbx + 1) * MB + ref->padh, ME_RANGE);
    int min_y = X264_MAX(-mby * MB - ref->padv, -ME_RANGE);
    int max_y = X264_MIN(ref->height - (mby + 1) * MB + ref->padv, ME_RANGE);
    /* Clamped low bound first, then high, as the Go code does. */
    if (pmvx < min_x) pmvx = min_x;
    if (pmvx > max_x) pmvx = max_x;
    if (pmvy < min_y) pmvy = min_y;
    if (pmvy > max_y) pmvy = max_y;

    mm_mc.copy[PIXEL_8x8](fbuf, FENC_STRIDE,
                          (pixel *)mm_at(fenc, 0, mbx * MB, mby * MB),
                          fenc->stride, 8);
    const uint8_t *r0 = mm_at(ref, 0, mbx * MB, mby * MB);
#define SATD_AT(rx, ry) \
    mm_pixf.satd[PIXEL_8x8](fbuf, FENC_STRIDE, \
                            (pixel *)r0 + (intptr_t)(ry) * stride + (rx), stride)

    if (pmvx == 0 && pmvy == 0) {
        int32_t zero = SATD_AT(0, 0);
        if (zero < 64) {
            *bx = *by = 0;
            return zero;
        }
    }

    int bmx = pmvx, bmy = pmvy;
    int32_t bcost = SATD_AT(bmx, bmy);
#define COST_MV(mx_, my_) \
    do { \
        int cx = (mx_), cy = (my_); \
        int32_t c = SATD_AT(cx, cy) + mm_mv_cost_at(cx - pmvx, cy - pmvy); \
        if (c < bcost) { \
            bcost = c; \
            bmx = cx; \
            bmy = cy; \
        } \
    } while (0)

    for (int i = 0; i < n; i++) {
        int mx = mvc[i][0], my = mvc[i][1];
        if ((mx == 0 && my == 0) || (mx == pmvx && my == pmvy))
            continue;
        COST_MV(X264_MIN(X264_MAX(mx, min_x), max_x),
                X264_MIN(X264_MAX(my, min_y), max_y));
    }
    if (pmvx != 0 || pmvy != 0)
        COST_MV(0, 0);

    static const int8_t dirs[4][2] = {{0, -1}, {0, 1}, {-1, 0}, {1, 0}};
    for (int iter = 0; iter < ME_RANGE; iter++) {
        int improved = 0;
        for (int d = 0; d < 4; d++) {
            int nx = bmx + dirs[d][0], ny = bmy + dirs[d][1];
            if (nx < min_x || nx > max_x || ny < min_y || ny > max_y)
                continue;
            int32_t c = SATD_AT(nx, ny) + mm_mv_cost_at(nx - pmvx, ny - pmvy);
            if (c < bcost) {
                bcost = c;
                bmx = nx;
                bmy = ny;
                improved = 1;
            }
        }
        if (!improved)
            break;
    }

    /* The half-pel planes at the final integer position. */
    int32_t best = SATD_AT(bmx, bmy);
    for (int ph = 1; ph < 4; ph++) {
        const uint8_t *r = mm_at(ref, ph, mbx * MB + bmx, mby * MB + bmy);
        int32_t s = mm_pixf.satd[PIXEL_8x8](fbuf, FENC_STRIDE, (pixel *)r, stride);
        if (s < best)
            best = s;
    }
    bcost = best + mm_mv_cost_at(bmx - pmvx, bmy - pmvy);
    bcost -= mm_mv_cost_one(0);
    if (bmx != 0 || bmy != 0)
        bcost += SKIP_BIAS;
#undef COST_MV
#undef SATD_AT
    *bx = bmx;
    *by = bmy;
    return bcost;
}

static int32_t mm_inter_cost(const mm_x264_frame *fenc, const mm_x264_frame *ref,
                             int mbx, int mby, int16_t (*mv)[2], int32_t *mv_cost)
{
    int mbw = fenc->mbw, mbh = fenc->mbh;
    int mbxy = mby * mbw + mbx;
    if (mv[mbxy][0] != UNINIT_MVX)
        return mv_cost[mbxy];

    /* spatialMVCandidates: right, below, below-left, below-right. */
    static const int8_t nb[4][2] = {{1, 0}, {0, 1}, {-1, 1}, {1, 1}};
    int16_t mvc[4][2] = {{0}};
    int n = 0;
    for (int i = 0; i < 4; i++) {
        int nbx = mbx + nb[i][0], nby = mby + nb[i][1];
        if (nbx < 0 || nbx >= mbw || nby < 0 || nby >= mbh)
            continue;
        if (mv[nby * mbw + nbx][0] == UNINIT_MVX)
            continue;
        mvc[n][0] = mv[nby * mbw + nbx][0];
        mvc[n][1] = mv[nby * mbw + nbx][1];
        n++;
    }
    /* medianMVP. */
    int pmvx = 0, pmvy = 0;
    if (n == 1) {
        pmvx = mvc[0][0];
        pmvy = mvc[0][1];
    } else if (n >= 2) {
        int x2 = n == 2 ? 0 : mvc[2][0], y2 = n == 2 ? 0 : mvc[2][1];
        pmvx = mm_median(mvc[0][0], mvc[1][0], x2);
        pmvy = mm_median(mvc[0][1], mvc[1][1], y2);
    }

    int bx, by;
    int32_t cost = mm_diamond_me(fenc, ref, mbx, mby, pmvx, pmvy, mvc, n, &bx, &by)
                 + LOWRES_PENALTY;
    mv[mbxy][0] = bx;
    mv[mbxy][1] = by;
    mv_cost[mbxy] = cost;
    return cost;
}

mm_x264_cost mm_x264_frame_cost(const uint8_t *f0, const uint8_t *r0,
                                const uint8_t *r1, const uint8_t *r2,
                                const uint8_t *r3, int stride, int width,
                                int height, int mbw, int mbh, int padh,
                                int padv, int32_t *intra_cost, int do_intra,
                                int16_t *mv, int32_t *mv_cost)
{
    mm_x264_frame fenc = {{f0, NULL, NULL, NULL}, stride, width, height, mbw, mbh, padh, padv};
    mm_x264_frame ref = {{r0, r1, r2, r3}, stride, width, height, mbw, mbh, padh, padv};
    /* The sums wrap like the Go int32 ones. */
    uint32_t p = 0, i = 0;

    if (do_intra)
        for (int mby = 0; mby < mbh; mby++)
            for (int mbx = 0; mbx < mbw; mbx++)
                intra_cost[mby * mbw + mbx] = mm_intra_cost(&fenc, mbx, mby);

    int x_lo = 0, x_hi = mbw, y_lo = 0, y_hi = mbh;
    if (mbw > 2 && mbh > 2) {
        x_lo = 1;
        x_hi = mbw - 1;
        y_lo = 1;
        y_hi = mbh - 1;
    }
    for (int mby = y_hi - 1; mby >= y_lo; mby--)
        for (int mbx = x_hi - 1; mbx >= x_lo; mbx--) {
            int32_t icost = intra_cost[mby * mbw + mbx];
            int32_t cost = icost;
            i += (uint32_t)icost;
            if (r0) {
                int32_t inter = mm_inter_cost(&fenc, &ref, mbx, mby,
                                              (int16_t (*)[2])mv, mv_cost);
                if (inter < cost)
                    cost = inter;
            }
            p += (uint32_t)cost;
        }
    x264_emms();
    return (mm_x264_cost){(int32_t)p, (int32_t)i};
}

/* ---- energy (LowresFrameACEnergy) ---- */

int64_t mm_x264_ac_energy(const uint8_t *f0, int stride, int mbw, int mbh,
                          int padh, int padv)
{
    ALIGNED_ARRAY_32( pixel, zero,[8*FDEC_STRIDE] );
    mm_x264_frame f = {{f0, NULL, NULL, NULL}, stride, 0, 0, mbw, mbh, padh, padv};
    int x_lo = 0, x_hi = mbw, y_lo = 0, y_hi = mbh;
    int64_t sum = 0;

    memset(zero, 0, sizeof(zero));
    if (mbw > 2 && mbh > 2) {
        x_lo = 1;
        x_hi = mbw - 1;
        y_lo = 1;
        y_hi = mbh - 1;
    }
    for (int mby = y_lo; mby < y_hi; mby++)
        for (int mbx = x_lo; mbx < x_hi; mbx++) {
            const uint8_t *blk = mm_at(&f, 0, mbx * MB, mby * MB);
            int32_t satd = mm_pixf.satd[PIXEL_8x8]((pixel *)blk, stride, zero, FDEC_STRIDE);
            int32_t dc = 0;
            for (int y = 0; y < 8; y++)
                for (int x = 0; x < 8; x++)
                    dc += blk[y * stride + x];
            sum += satd - (dc >> 1);
        }
    x264_emms();
    return sum;
}

/* ---- lowres planes (InitLowres) ---- */

static inline uint8_t mm_avg1(uint8_t a, uint8_t b)
{
    return (uint8_t)((a + b + 1) >> 1);
}

/* mm_filter_rows is filterRows: one row of two lowres planes from two
 * source rows a and b of n pixels. With v[k] = avg(a[k], b[k]), and the
 * last v repeated when n is even, even[x] = avg(v[2x], v[2x+1]) and
 * odd[x] = avg(v[2x+1], v[2x+2]), for x below lrw = n/2. Every average
 * rounds up, which is what pavgb and urhadd do. */
static void mm_filter_rows(uint8_t *even, uint8_t *odd, const uint8_t *a,
                           const uint8_t *b, int n, int lrw)
{
    int x = 0;
#if defined(__aarch64__)
    /* Sixteen outputs to each plane a turn, from v[2x] to v[2x+32]. */
    for (; 2 * x + 33 <= n; x += 16) {
        const uint8_t *pa = a + 2 * x, *pb = b + 2 * x;
        uint8x16_t v0 = vrhaddq_u8(vld1q_u8(pa), vld1q_u8(pb));
        uint8x16_t v1 = vrhaddq_u8(vld1q_u8(pa + 16), vld1q_u8(pb + 16));
        uint8x16_t s0 = vrhaddq_u8(vld1q_u8(pa + 1), vld1q_u8(pb + 1));
        uint8x16_t s1 = vrhaddq_u8(vld1q_u8(pa + 17), vld1q_u8(pb + 17));
        uint8x16_t h0 = vrhaddq_u8(v0, s0), h1 = vrhaddq_u8(v1, s1);
        vst1q_u8(even + x, vuzp1q_u8(h0, h1));
        vst1q_u8(odd + x, vuzp2q_u8(h0, h1));
    }
#elif defined(__SSE2__)
    const __m128i lo = _mm_set1_epi16(0x00FF);
    for (; 2 * x + 33 <= n; x += 16) {
        const uint8_t *pa = a + 2 * x, *pb = b + 2 * x;
#define L(p) _mm_loadu_si128((const __m128i *)(p))
        __m128i v0 = _mm_avg_epu8(L(pa), L(pb));
        __m128i v1 = _mm_avg_epu8(L(pa + 16), L(pb + 16));
        __m128i s0 = _mm_avg_epu8(L(pa + 1), L(pb + 1));
        __m128i s1 = _mm_avg_epu8(L(pa + 17), L(pb + 17));
#undef L
        __m128i h0 = _mm_avg_epu8(v0, s0), h1 = _mm_avg_epu8(v1, s1);
        _mm_storeu_si128((__m128i *)(even + x),
                         _mm_packus_epi16(_mm_and_si128(h0, lo), _mm_and_si128(h1, lo)));
        _mm_storeu_si128((__m128i *)(odd + x),
                         _mm_packus_epi16(_mm_srli_epi16(h0, 8), _mm_srli_epi16(h1, 8)));
    }
#endif
    for (; x < lrw; x++) {
        int i2 = 2 * x + 2 < n ? 2 * x + 2 : n - 1;
        uint8_t v0 = mm_avg1(a[2 * x], b[2 * x]);
        uint8_t v1 = mm_avg1(a[2 * x + 1], b[2 * x + 1]);
        uint8_t v2 = mm_avg1(a[i2], b[i2]);
        even[x] = mm_avg1(v0, v1);
        odd[x] = mm_avg1(v1, v2);
    }
}

uint64_t mm_x264_lowres(const uint8_t *src, int src_stride, int src_w,
                        int src_h, uint8_t *d0, uint8_t *dh, uint8_t *dv,
                        uint8_t *dc, int dst_stride)
{
    int lrw = src_w / 2, lrh = src_h / 2;
    uint64_t sum = 0;

    for (int y = 0; y < lrh; y++) {
        const uint8_t *row0 = src + (size_t)(2 * y) * src_stride;
        const uint8_t *row1 = row0 + src_stride;
        const uint8_t *row2 = 2 * y + 2 < src_h ? row1 + src_stride : row1;
        size_t off = (size_t)y * dst_stride;
        uint32_t s = 0;

        mm_filter_rows(d0 + off, dh + off, row0, row1, src_w, lrw);
        mm_filter_rows(dv + off, dc + off, row1, row2, src_w, lrw);
        for (int x = 0; x < lrw; x++)
            s += d0[off + x];
        sum += s;
    }
    return sum;
}
