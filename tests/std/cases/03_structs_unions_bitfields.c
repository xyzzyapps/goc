#include <stdio.h>
#include <stdint.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

typedef struct {
    int a;
    int b;
} Small2;

typedef struct {
    int64_t x;
    int64_t y;
    int64_t z;
    int64_t w;
} Big4;

typedef struct {
    unsigned int low : 4;
    unsigned int mid : 6;
    int sgn : 5;
    unsigned int hi : 1;
} Bits;

typedef union {
    uint32_t u;
    struct {
        uint8_t b0;
        uint8_t b1;
        uint8_t b2;
        uint8_t b3;
    };
} U32Bytes;

static Small2 make_small(int a, int b) {
    Small2 s = { a, b };
    return s;
}

static Big4 make_big(int64_t v) {
    Big4 b = { v, v + 1, v + 2, v + 3 };
    return b;
}

static int64_t sum_big(Big4 b) {
    return b.x + b.y + b.z + b.w;
}

int main(void) {
    /* Small struct return (<= 8 bytes) */
    Small2 s = make_small(11, 22);
    CHECK(s.a == 11 && s.b == 22, "small struct return");

    /* Large struct return (> 8 bytes sret) & pass by value */
    Big4 b = make_big(100);
    CHECK(b.x == 100 && b.y == 101 && b.z == 102 && b.w == 103, "big struct sret");
    CHECK(sum_big(b) == 406, "big struct pass by value");

    /* Designated initializers & compound literal */
    Big4 b2 = { .z = 30, .x = 10, .w = 40, .y = 20 };
    CHECK(sum_big(b2) == 100, "designated struct init");

    int arr[6] = { [4] = 44, [1] = 11, [5] = 55 };
    CHECK(arr[0] == 0 && arr[1] == 11 && arr[2] == 0 && arr[4] == 44 && arr[5] == 55, "designated array init");

    int64_t cs = sum_big((Big4){ 1, 2, 3, 4 });
    CHECK(cs == 10, "compound literal");

    /* Bit-fields */
    Bits bf = { 0 };
    bf.low = 13;
    bf.mid = 45;
    bf.sgn = -7;
    bf.hi = 1;
    CHECK(bf.low == 13, "bf.low");
    CHECK(bf.mid == 45, "bf.mid");
    CHECK(bf.sgn == -7, "bf.sgn signed");
    CHECK(bf.hi == 1, "bf.hi");

    /* Anonymous struct inside union (little endian) */
    U32Bytes ub;
    ub.u = 0x11223344u;
    CHECK(ub.b0 == 0x44 && ub.b1 == 0x33 && ub.b2 == 0x22 && ub.b3 == 0x11, "union anon struct");

    printf("03_structs_unions_bitfields: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
