// complex.h — complex arithmetic (C99/C23)
#ifndef COMPLEX_H
#define COMPLEX_H

#define complex _Complex
#define _Complex_I (1.0i)
#define I _Complex_I

static inline double creal(double _Complex z) { return __real__ z; }
static inline double cimag(double _Complex z) { return __imag__ z; }
static inline float crealf(float _Complex z)  { return (float)(__real__ z); }
static inline float cimagf(float _Complex z)  { return (float)(__imag__ z); }
static inline double _Complex conj(double _Complex z) {
    return (__real__ z) - (__imag__ z) * 1.0i;
}

#endif
