// stdckdint.h — checked integer arithmetic (C23 §7.20)
#ifndef STDCKDINT_H
#define STDCKDINT_H

#include <stdbool.h>

#define ckd_add(result, a, b) ((bool)__builtin_add_overflow((a), (b), (result)))
#define ckd_sub(result, a, b) ((bool)__builtin_sub_overflow((a), (b), (result)))
#define ckd_mul(result, a, b) ((bool)__builtin_mul_overflow((a), (b), (result)))

#endif
