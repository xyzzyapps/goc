#include <stdio.h>
#include <stdint.h>
#include <limits.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

int main(void) {
    /* Signed / unsigned char & short promotions */
    signed char sc = -5;
    unsigned char uc = 250;
    CHECK((int)sc == -5, "sc sign extend");
    CHECK((int)uc == 250, "uc zero extend");
    CHECK(sc + uc == 245, "sc + uc");

    int16_t s16 = -1000;
    uint16_t u16 = 60000;
    CHECK((int32_t)s16 == -1000, "int16 sign extend");
    CHECK((uint32_t)u16 == 60000u, "uint16 zero extend");

    /* Unsigned wraparound and comparison */
    uint32_t u32 = 0xFFFFFFFFu;
    CHECK(u32 + 1u == 0u, "uint32 wrap");
    CHECK((uint32_t)(-1) > 0u, "unsigned cmp");
    CHECK((-1 < 1u) == 0, "usual arith conv int vs uint");

    /* 64-bit arithmetic, division, shifts */
    int64_t a = -100000000000LL;
    int64_t b = 30000000000LL;
    CHECK(a / b == -3LL, "int64 div");
    CHECK(a % b == -10000000000LL, "int64 rem");

    uint64_t ua = 0xFEDCBA9876543210ULL;
    CHECK((ua >> 32) == 0xFEDCBA98ULL, "uint64 rshift");
    CHECK((ua << 8) == 0xDCBA987654321000ULL, "uint64 lshift");

    /* Ternary, comma, short-circuit */
    int side = 0;
    int r = (0 && (++side)) ? 1 : (1 || (++side)) ? 42 : 99;
    CHECK(r == 42 && side == 0, "short-circuit");

    int c = (side += 3, side *= 4, side - 2);
    CHECK(c == 10 && side == 12, "comma operator");

    /* Compound assignments */
    int x = 10;
    x += 5; x -= 3; x *= 2; x /= 4; x %= 4; x <<= 3; x >>= 1; x |= 5; x &= 13; x ^= 3;
    CHECK(x == 14, "compound assignments");

    printf("01_integer_promotions: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
