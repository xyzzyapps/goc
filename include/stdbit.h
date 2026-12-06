// stdbit.h — bit and byte utilities (C23 §7.18)
#ifndef STDBIT_H
#define STDBIT_H

#include <stdbool.h>
#include <stdint.h>

#define __STDC_ENDIAN_LITTLE__ 1234
#define __STDC_ENDIAN_BIG__    4321
#define __STDC_ENDIAN_NATIVE__ __STDC_ENDIAN_LITTLE__

static inline unsigned int stdc_leading_zeros_ui(unsigned int v) {
    return v == 0 ? 32u : (unsigned int)__builtin_clz(v);
}
static inline unsigned int stdc_leading_zeros_ull(unsigned long long v) {
    return v == 0 ? 64u : (unsigned int)__builtin_clzll(v);
}
static inline unsigned int stdc_trailing_zeros_ui(unsigned int v) {
    return v == 0 ? 32u : (unsigned int)__builtin_ctz(v);
}
static inline unsigned int stdc_trailing_zeros_ull(unsigned long long v) {
    return v == 0 ? 64u : (unsigned int)__builtin_ctzll(v);
}
static inline unsigned int stdc_count_ones_ui(unsigned int v) {
    return (unsigned int)__builtin_popcount(v);
}
static inline unsigned int stdc_count_ones_ull(unsigned long long v) {
    return (unsigned int)__builtin_popcountll(v);
}
static inline bool stdc_has_single_bit_ui(unsigned int v) {
    return v != 0 && (v & (v - 1u)) == 0;
}
static inline bool stdc_has_single_bit_ull(unsigned long long v) {
    return v != 0 && (v & (v - 1ull)) == 0;
}
static inline unsigned int stdc_bit_width_ui(unsigned int v) {
    return v == 0 ? 0u : 32u - (unsigned int)__builtin_clz(v);
}
static inline unsigned int stdc_bit_width_ull(unsigned long long v) {
    return v == 0 ? 0u : 64u - (unsigned int)__builtin_clzll(v);
}

#define stdc_leading_zeros(v)  _Generic((v), unsigned long long: stdc_leading_zeros_ull(v), unsigned long: stdc_leading_zeros_ull(v), default: stdc_leading_zeros_ui((unsigned int)(v)))
#define stdc_trailing_zeros(v) _Generic((v), unsigned long long: stdc_trailing_zeros_ull(v), unsigned long: stdc_trailing_zeros_ull(v), default: stdc_trailing_zeros_ui((unsigned int)(v)))
#define stdc_count_ones(v)     _Generic((v), unsigned long long: stdc_count_ones_ull(v), unsigned long: stdc_count_ones_ull(v), default: stdc_count_ones_ui((unsigned int)(v)))
#define stdc_has_single_bit(v) _Generic((v), unsigned long long: stdc_has_single_bit_ull(v), unsigned long: stdc_has_single_bit_ull(v), default: stdc_has_single_bit_ui((unsigned int)(v)))
#define stdc_bit_width(v)      _Generic((v), unsigned long long: stdc_bit_width_ull(v), unsigned long: stdc_bit_width_ull(v), default: stdc_bit_width_ui((unsigned int)(v)))

#endif
