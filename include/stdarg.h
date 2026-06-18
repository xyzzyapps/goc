// stdarg.h — variable arguments (C99 §7.15)
//
// NOTE: gocc's variadic ABI passes all args on the stack in 8-byte slots.
// va_list is a pointer type; va_start computes the address after the last
// named parameter. Since Go's FP references are resolved at compile time,
// va_start must be implemented as a builtin or compiler intrinsic for full
// correctness. This header provides the type and macro skeleton.
#ifndef STDARG_H
#define STDARG_H

typedef __builtin_va_list va_list;

#define va_start(ap, last) __builtin_va_start(ap, last)
#define va_arg(ap, type)   __builtin_va_arg(ap, type)
#define va_end(ap)         __builtin_va_end(ap)
#define va_copy(dst, src)  __builtin_va_copy(dst, src)

#endif
