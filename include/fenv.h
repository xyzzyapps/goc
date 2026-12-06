// fenv.h — floating-point environment constants (C99/C23)
#ifndef FENV_H
#define FENV_H

typedef unsigned int fexcept_t;
typedef struct { unsigned int cw; unsigned int mxcsr; } fenv_t;

#define FE_TONEAREST  0x0000
#define FE_DOWNWARD   0x0400
#define FE_UPWARD     0x0800
#define FE_TOWARDZERO 0x0C00

#define FE_INVALID    0x01
#define FE_DIVBYZERO  0x04
#define FE_OVERFLOW   0x08
#define FE_UNDERFLOW  0x10
#define FE_INEXACT    0x20
#define FE_ALL_EXCEPT 0x3D

static inline int fegetround(void) { return FE_TONEAREST; }
static inline int fesetround(int mode) { return mode == FE_TONEAREST ? 0 : -1; }
static inline int feclearexcept(int excepts) { (void)excepts; return 0; }
static inline int fetestexcept(int excepts) { (void)excepts; return 0; }

#endif
