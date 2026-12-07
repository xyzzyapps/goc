/* Windows C99 compatibility shims for msvcrt.dll (linked on demand by gocc). */
#include <stdarg.h>
#include <stddef.h>
#include <stdint.h>

extern int _vsnprintf(char *buf, size_t count, const char *fmt, va_list ap);
extern int _vscprintf(const char *fmt, va_list ap);
extern void *malloc(size_t size);
extern size_t strlen(const char *s);
extern void *memcpy(void *dst, const void *src, size_t n);
extern long long _strtoi64(const char *s, char **endptr, int base);
extern unsigned long long _strtoui64(const char *s, char **endptr, int base);
extern long long _atoi64(const char *s);
extern double strtod(const char *s, char **endptr);
extern double floor(double x);
extern double ceil(double x);
extern double fabs(double x);
extern double sqrt(double x);
extern double log(double x);
extern double pow(double x, double y);

int vsnprintf(char *buf, size_t n, const char *fmt, va_list ap) {
    va_list ap2;
    va_copy(ap2, ap);
    int total = _vscprintf(fmt, ap2);
    va_end(ap2);
    if (buf != 0 && n > 0) {
        _vsnprintf(buf, n - 1, fmt, ap);
        buf[n - 1] = '\0';
    }
    return total;
}

int snprintf(char *buf, size_t n, const char *fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    int r = vsnprintf(buf, n, fmt, ap);
    va_end(ap);
    return r;
}

size_t strnlen(const char *s, size_t maxlen) {
    size_t n = 0;
    if (!s) return 0;
    while (n < maxlen && s[n] != '\0') n++;
    return n;
}

char *strdup(const char *s) {
    if (!s) return 0;
    size_t n = strlen(s);
    char *p = (char *)malloc(n + 1);
    if (p) {
        memcpy(p, s, n + 1);
    }
    return p;
}

char *strndup(const char *s, size_t maxlen) {
    if (!s) return 0;
    size_t n = strnlen(s, maxlen);
    char *p = (char *)malloc(n + 1);
    if (p) {
        memcpy(p, s, n);
        p[n] = '\0';
    }
    return p;
}

int strcasecmp(const char *a, const char *b) {
    for (;;) {
        unsigned char ca = (unsigned char)*a++;
        unsigned char cb = (unsigned char)*b++;
        if (ca >= 'A' && ca <= 'Z') ca = (unsigned char)(ca + ('a' - 'A'));
        if (cb >= 'A' && cb <= 'Z') cb = (unsigned char)(cb + ('a' - 'A'));
        if (ca != cb || ca == 0) return (int)ca - (int)cb;
    }
}

int isblank(int c) {
    return c == ' ' || c == '\t';
}

long long llabs(long long j) {
    return j < 0 ? -j : j;
}

long long atoll(const char *s) {
    return _atoi64(s);
}

long long strtoll(const char *s, char **endptr, int base) {
    return _strtoi64(s, endptr, base);
}

unsigned long long strtoull(const char *s, char **endptr, int base) {
    return _strtoui64(s, endptr, base);
}

double strtof(const char *s, char **endptr) {
    return strtod(s, endptr);
}

intmax_t imaxabs(intmax_t j) {
    return j < 0 ? -j : j;
}

intmax_t strtoimax(const char *nptr, char **endptr, int base) {
    return (intmax_t)_strtoi64(nptr, endptr, base);
}

uintmax_t strtoumax(const char *nptr, char **endptr, int base) {
    return (uintmax_t)_strtoui64(nptr, endptr, base);
}

static uint64_t dbl_to_bits(double x) {
    union { double d; uint64_t u; } v;
    v.d = x;
    return v.u;
}

static double bits_to_dbl(uint64_t u) {
    union { double d; uint64_t u; } v;
    v.u = u;
    return v.d;
}

int isnan(double x) {
    uint64_t u = dbl_to_bits(x);
    return ((u >> 52) & 0x7ffULL) == 0x7ffULL && (u & 0xfffffffffffffULL) != 0;
}

int isinf(double x) {
    uint64_t u = dbl_to_bits(x);
    return (u & 0x7fffffffffffffffULL) == 0x7ff0000000000000ULL;
}

int isfinite(double x) {
    uint64_t u = dbl_to_bits(x);
    return ((u >> 52) & 0x7ffULL) != 0x7ffULL;
}

double copysign(double x, double y) {
    uint64_t ux = dbl_to_bits(x);
    uint64_t uy = dbl_to_bits(y);
    return bits_to_dbl((ux & 0x7fffffffffffffffULL) | (uy & 0x8000000000000000ULL));
}

double trunc(double x) {
    if (!isfinite(x)) return x;
    double r = x >= 0.0 ? floor(x) : ceil(x);
    if (r == 0.0) return copysign(0.0, x);
    return r;
}

double round(double x) {
    if (!isfinite(x)) return x;
    double r = x >= 0.0 ? floor(x + 0.5) : ceil(x - 0.5);
    if (r == 0.0) return copysign(0.0, x);
    return r;
}

double fmax(double x, double y) {
    if (isnan(x)) return y;
    if (isnan(y)) return x;
    if (x == 0.0 && y == 0.0) {
        return (dbl_to_bits(x) & 0x8000000000000000ULL) ? y : x;
    }
    return x > y ? x : y;
}

double fmin(double x, double y) {
    if (isnan(x)) return y;
    if (isnan(y)) return x;
    if (x == 0.0 && y == 0.0) {
        return (dbl_to_bits(x) & 0x8000000000000000ULL) ? x : y;
    }
    return x < y ? x : y;
}

double log2(double x) {
    return log(x) * 1.44269504088896340736;
}

double cbrt(double x) {
    if (x == 0.0 || !isfinite(x)) return x;
    double ax = x < 0.0 ? -x : x;
    double r = pow(ax, 1.0 / 3.0);
    if (r > 0.0) {
        r = (2.0 * r + ax / (r * r)) / 3.0;
        r = (2.0 * r + ax / (r * r)) / 3.0;
    }
    return x < 0.0 ? -r : r;
}

double hypot(double x, double y) {
    x = fabs(x);
    y = fabs(y);
    if (isinf(x) || isinf(y)) return bits_to_dbl(0x7ff0000000000000ULL);
    if (isnan(x) || isnan(y)) return x + y;
    if (x < y) {
        double t = x;
        x = y;
        y = t;
    }
    if (x == 0.0) return 0.0;
    double r = y / x;
    return x * sqrt(1.0 + r * r);
}
