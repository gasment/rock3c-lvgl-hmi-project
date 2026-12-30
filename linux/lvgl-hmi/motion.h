#pragma once
#include <stdint.h>

// Smoothstep for position interpolation. The intermediate fits in 50 bits.
static inline int32_t motion_smooth_q16(uint32_t elapsed, uint32_t duration) {
    if (elapsed >= duration) return 65536;
    uint64_t t = ((uint64_t)elapsed << 16) / duration;
    return (int32_t)((t * t * (3 * 65536 - 2 * t) + (1ULL << 31)) >> 32);
}

// Shared 8-bit fixed point timeline. Modes: linear, ease-in, ease-out, smoothstep.
static inline int32_t motion_curve(int32_t p, unsigned mode) {
    switch (mode) {
    case 1: return p * p / 256;
    case 2: return 256 - (256 - p) * (256 - p) / 256;
    case 3: return p * p * (768 - 2 * p) / 65536;
    default: return p;
    }
}
