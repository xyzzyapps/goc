#include <stdio.h>
#include <stdarg.h>
#include <stdint.h>

/* 1. Out-of-order designated global struct & array initializers + 3D array */
static int g_val = 77;
struct OutOfOrder { int a; int *p; int b; };
static struct OutOfOrder g_ooo = { .b = 20, .p = &g_val, .a = 10 };
static int g_arr[4] = { [3] = 30, [1] = 10, [0] = 5, [2] = 20 };
static int g_3d[][2][3] = {
    { { 1, 2, 3 }, { [2] = 9 } },
    { { 4 }, { 5, 6, 7 } },
};
struct NestedArr { int a[8]; };
static struct NestedArr g_na = { .a = { [2] = 11, [7] = 22 } };
struct PairS { int a; int b; };
static struct PairS g_pair_arr[2] = { [1] = { 3, 4 }, [0] = { 1, 2 } };

/* 2. Chained function-pointer calls + narrow scalar return promotion via fn ptr */
static int zero_fn(void) { return 0; }
struct FnBox { int (*fn)(void); };
static struct FnBox g_box = { &zero_fn };
static struct FnBox *get_box(void) { return &g_box; }
typedef struct FnBox *(*box_getter)(void);
static box_getter get_getter(void) { return &get_box; }

static unsigned char ret_uc(void) { return 0x80; }
static signed char ret_sc(void) { return (signed char)0x80; }
static unsigned short ret_us(void) { return 0x8000; }
static signed short ret_ss(void) { return (signed short)0x8000; }

/* 3. Brace-elided nested struct initializer */
struct InnerHdr { uint32_t sz; int32_t w; int32_t h; };
struct OuterInfo { struct InnerHdr hdr; uint32_t colors[2]; };

/* 4. Bitfield compound assignment */
struct BF { unsigned a : 2; unsigned b : 3; unsigned c : 4; };

/* 5. Large struct pass by value + variadic struct va_arg + >4KB stack frame */
struct BigStruct { int pad[20]; long tag; };
static long take_big(struct BigStruct s, struct BigStruct *p, int n) {
    return (s.tag == p->tag) ? (s.tag + n) : -1;
}
static long take_big_va(int n, ...) {
    va_list ap;
    va_start(ap, n);
    struct BigStruct s = va_arg(ap, struct BigStruct);
    va_end(ap);
    return s.tag + n;
}
static int probe_large_stack(void) {
    int buf[2048]; /* 8192 bytes -> exercises Win64 4KB stack probing */
    buf[0] = 123;
    buf[2047] = 456;
    return buf[0] + buf[2047];
}

int main(void) {
    /* Check 1: globals */
    if (g_ooo.a != 10 || g_ooo.b != 20 || *g_ooo.p != 77) return 1;
    if (g_arr[0] != 5 || g_arr[1] != 10 || g_arr[2] != 20 || g_arr[3] != 30) return 2;
    if (g_3d[0][1][2] != 9 || g_3d[1][1][2] != 7) return 3;
    if (g_na.a[2] != 11 || g_na.a[7] != 22 || g_na.a[0] != 0) return 4;
    if (g_pair_arr[0].a != 1 || g_pair_arr[0].b != 2 || g_pair_arr[1].a != 3 || g_pair_arr[1].b != 4) return 19;
    struct PairS loc_arr[2] = { [1] = { 30, 40 }, [0] = { 10, 20 } };
    if (loc_arr[0].a != 10 || loc_arr[0].b != 20 || loc_arr[1].a != 30 || loc_arr[1].b != 40) return 20;

    /* Check 2: chained fn ptr + narrow return promotion */
    if (get_getter()()->fn() != 0) return 5;
    unsigned char (*fp_uc)(void) = ret_uc;
    signed char (*fp_sc)(void) = ret_sc;
    unsigned short (*fp_us)(void) = ret_us;
    signed short (*fp_ss)(void) = ret_ss;
    if ((long long)fp_uc() != 0x80LL) return 6;
    if ((long long)fp_sc() != -128LL) return 7;
    if ((long long)fp_us() != 0x8000LL) return 8;
    if ((long long)fp_ss() != -32768LL) return 9;

    /* Check 3: brace-elided nested struct init */
    struct OuterInfo oi0 = { 0 };
    if (oi0.hdr.sz != 0 || oi0.hdr.w != 0 || oi0.colors[0] != 0) return 10;
    struct OuterInfo oi1 = { 40 };
    if (oi1.hdr.sz != 40 || oi1.hdr.w != 0) return 11;

    /* Check 4: do { continue; } while (cond) */
    int cnt = 5, hits = 0;
    do {
        hits++;
        cnt--;
        continue;
    } while (cnt > 0);
    if (hits != 5 || cnt != 0) return 12;

    /* Check 5: float/double ++ and -- */
    double dx = 0.5;
    double prev = dx++;
    if (prev != 0.5 || dx != 1.5) return 13;
    if (--dx != 0.5) return 14;

    /* Check 6: bitfield compound assignment */
    struct BF bf = { 1, 2, 3 };
    struct BF *bp = &bf;
    bp->c += (bf.b - bf.a) * bp->b; /* 3 + (2 - 1)*2 = 5 */
    if (bf.a != 1 || bf.b != 2 || bp->c != 5) return 15;

    /* Check 7: large struct by value, variadic struct va_arg, >4KB stack */
    struct BigStruct bs = { { 0 }, 100 };
    if (take_big(bs, &bs, 42) != 142) return 16;
    if (take_big_va(7, bs) != 107) return 17;
    if (probe_large_stack() != 579) return 18;

    printf("parity_edge_cases: PASS\n");
    return 0;
}
