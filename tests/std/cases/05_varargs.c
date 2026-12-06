#include <stdio.h>
#include <stdarg.h>
#include <string.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

static int sum_ints(int n, ...) {
    va_list ap;
    va_start(ap, n);
    int total = 0;
    for (int i = 0; i < n; i++) {
        total += va_arg(ap, int);
    }
    va_end(ap);
    return total;
}

static int sum_with_copy(int n, ...) {
    va_list ap, cp;
    va_start(ap, n);
    va_copy(cp, ap);
    int s1 = 0, s2 = 0;
    for (int i = 0; i < n; i++) s1 += va_arg(ap, int);
    for (int i = 0; i < n; i++) s2 += va_arg(cp, int);
    va_end(cp);
    va_end(ap);
    return (s1 == s2) ? s1 : -1;
}

static double sum_mixed(int tag, ...) {
    va_list ap;
    va_start(ap, tag);
    int a = va_arg(ap, int);
    double d = va_arg(ap, double);
    const char *s = va_arg(ap, const char *);
    long long ll = va_arg(ap, long long);
    va_end(ap);
    return (double)tag + (double)a + d + (double)strlen(s) + (double)ll;
}

int main(void) {
    CHECK(sum_ints(1, 42) == 42, "varargs 1");
    CHECK(sum_ints(5, 1, 2, 3, 4, 5) == 15, "varargs 5");
    CHECK(sum_ints(10, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10) == 55, "varargs 10");
    CHECK(sum_with_copy(6, 10, 20, 30, 40, 50, 60) == 210, "va_copy");
    CHECK(sum_mixed(1, 2, 3.5, "hello", 100LL) == 111.5, "mixed varargs");

    printf("05_varargs: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
