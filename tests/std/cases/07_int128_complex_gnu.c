#include <stdio.h>
#include <stdint.h>
#include <complex.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

#define TYPE_ID(x) _Generic((x), \
    int: 1, \
    double: 2, \
    char *: 3, \
    default: 9)

int main(void) {
    /* __int128 */
    __int128 a = (__int128)1000000000000LL * (__int128)1000000000LL;
    __int128 b = a + 42;
    CHECK((long long)(b - a) == 42LL, "int128 sub");
    CHECK(b > a && a < b && a != b, "int128 cmp");
    unsigned __int128 u = ((unsigned __int128)1 << 70) + 7;
    CHECK((unsigned long long)(u >> 70) == 1ULL, "uint128 shift");
    CHECK((unsigned long long)(u & 0xFF) == 7ULL, "uint128 mask");

    /* _Complex */
    double _Complex z1 = 3.0 + 4.0i;
    double _Complex z2 = 1.0 + 2.0i;
    double _Complex zsum = z1 + z2;
    double _Complex zmul = z1 * z2; /* (3-8) + (6+4)i = -5 + 10i */
    CHECK(__real__ zsum == 4.0 && __imag__ zsum == 6.0, "complex add");
    CHECK(__real__ zmul == -5.0 && __imag__ zmul == 10.0, "complex mul");

    /* GNU statement expression */
    int se = ({
        int t = 6;
        t = t * 7;
        t;
    });
    CHECK(se == 42, "stmt expr");

    /* _Generic */
    int iv = 0;
    double dv = 0.0;
    char *sv = "hi";
    short sh = 0;
    CHECK(TYPE_ID(iv) == 1, "_Generic int");
    CHECK(TYPE_ID(dv) == 2, "_Generic double");
    CHECK(TYPE_ID(sv) == 3, "_Generic char*");
    CHECK(TYPE_ID(sh) == 9, "_Generic default");

    /* Builtins */
    CHECK(__builtin_popcount(0x5A5Au) == 8, "popcount");
    CHECK(__builtin_ctz(0x80u) == 7, "ctz");
    CHECK(__builtin_clz(1u << 20) == 11, "clz");
    CHECK(__builtin_bswap32(0x12345678u) == 0x78563412u, "bswap32");
    CHECK(__builtin_constant_p(123 + 456) == 1, "constant_p true");
    CHECK(__builtin_constant_p(iv) == 0, "constant_p false");

    int ov_res = 0;
    CHECK(!__builtin_add_overflow(10, 20, &ov_res) && ov_res == 30, "add_overflow ok");
    CHECK(__builtin_add_overflow(2147483647, 1, &ov_res), "add_overflow trap");

    printf("07_int128_complex_gnu: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
