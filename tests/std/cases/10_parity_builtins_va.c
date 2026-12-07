#include <stdio.h>
#include <stdarg.h>
#include <stdlib.h>
#include <string.h>
#include <ctype.h>
#include <inttypes.h>
#include <math.h>
#include <time.h>
#include <wchar.h>

static int my_vsn(char *buf, size_t n, const char *fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    int r = vsnprintf(buf, n, fmt, ap);
    va_end(ap);
    return r;
}

static int my_vs(char *buf, const char *fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    int r = vsprintf(buf, fmt, ap);
    va_end(ap);
    return r;
}

static int near(double a, double b) {
    double d = a - b;
    if (d < 0) d = -d;
    return d < 1e-6;
}

int main(void) {
    /* 1. vprintf-family (vsnprintf / vsprintf) */
    char buf[64];
    int n = my_vsn(buf, sizeof(buf), "%s=%d (%.1f)", "ans", 42, 3.5);
    if (strcmp(buf, "ans=42 (3.5)") != 0 || n != 12) return 1;
    int trunc_n = my_vsn(buf, 7, "abcdefghij");
    if (strcmp(buf, "abcdef") != 0 || trunc_n != 10) return 2;
    my_vs(buf, "x=%x", 0xab);
    if (strcmp(buf, "x=ab") != 0) return 3;

    /* 2. __builtin_ libc aliases & bit/atomic builtins */
    char a[16], b[16];
    __builtin_memset(a, 'Z', 5);
    a[5] = '\0';
    __builtin_memcpy(b, a, 6);
    if (__builtin_strcmp(b, "ZZZZZ") != 0) return 4;
    if (__builtin_strlen(b) != 5) return 5;
    if (__builtin_ffs(0) != 0) return 6;
    if (__builtin_ffs(8) != 4) return 7;
    if (__builtin_ffsll(1LL << 40) != 41) return 8;

    int mask = 0x0f;
    if (__atomic_and_fetch(&mask, 0x06, 0) != 0x06) return 9;
    if (__atomic_or_fetch(&mask, 0x30, 0) != 0x36) return 10;
    if (__atomic_xor_fetch(&mask, 0x06, 0) != 0x30) return 11;
    int lk = 1;
    __sync_lock_release(&lk);
    if (lk != 0) return 12;

    /* 3. C99 string, ctype & inttypes shims */
    char *dup = strdup("HelloWorld");
    if (!dup || strcmp(dup, "HelloWorld") != 0) return 13;
    char *ndup = strndup(dup, 5);
    if (!ndup || strcmp(ndup, "Hello") != 0) return 14;
    free(dup);
    free(ndup);
    if (strnlen("abcdef", 3) != 3 || strnlen("ab", 10) != 2) return 15;
    if (strcasecmp("AbCd", "aBcD") != 0 || strcasecmp("abc", "abd") >= 0) return 16;
    if (!isblank(' ') || !isblank('\t') || isblank('\n') || isblank('a')) return 17;
    if (imaxabs(-123456789LL) != 123456789LL) return 18;
    if (strtoimax("-9876543210", 0, 10) != -9876543210LL) return 19;
    if (strtoumax("deadbeef", 0, 16) != 0xdeadbeefULL) return 20;

    /* 4. C99 math & classification parity */
    int exp = 0;
    double frac = frexp(12.0, &exp);
    if (!near(frac, 0.75) || exp != 4) return 21;
    if (!near(round(2.5), 3.0) || !near(round(-2.5), -3.0)) return 22;
    if (!near(trunc(2.9), 2.0) || !near(trunc(-2.9), -2.0)) return 23;
    if (!near(fmax(3.0, 7.0), 7.0) || !near(fmin(3.0, 7.0), 3.0)) return 24;
    if (!near(cbrt(27.0), 3.0) || !near(cbrt(-8.0), -2.0)) return 25;
    if (!near(hypot(3.0, 4.0), 5.0)) return 26;
    if (!near(copysign(5.0, -1.0), -5.0) || !near(copysign(-5.0, 2.0), 5.0)) return 27;
    if (!near(log2(1024.0), 10.0)) return 28;
    double inf = INFINITY;
    double nanv = NAN;
    if (!isinf(inf) || isfinite(inf) || isnan(inf)) return 29;
    if (!isnan(nanv) || isfinite(nanv) || isinf(nanv)) return 30;
    if (!isfinite(1.25) || isinf(1.25) || isnan(1.25)) return 31;

    /* 5. time.h & wchar.h parity */
    clock_t c0 = clock();
    if (c0 < 0) return 32;
    if (!near(difftime(1000, 955), 45.0)) return 33;

    wchar_t wbuf[16];
    wcsncpy(wbuf, L"Hi", 4);
    if (wbuf[0] != L'H' || wbuf[1] != L'i' || wbuf[2] != 0 || wbuf[3] != 0) return 34;
    wcscat(wbuf, L"!");
    if (wcslen(wbuf) != 3 || wcscmp(wbuf, L"Hi!") != 0) return 35;

    printf("parity-ok\n");
    return 0;
}
