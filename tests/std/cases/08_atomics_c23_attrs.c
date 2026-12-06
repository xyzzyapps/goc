#include <stdio.h>
#include <stdint.h>
#include <stdbool.h>
#include <stdbit.h>
#include <stdckdint.h>
#include <wchar.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

static int ctor_ran = 0;

__attribute__((constructor))
static void init_hook(void) {
    ctor_ran = 77;
}

__attribute__((weak))
int weak_val(void) {
    return 10;
}

enum Color16 : uint16_t {
    COL_RED = 1,
    COL_GREEN = 2,
    COL_BLUE = 500
};

int main(void) {
    /* Constructor & weak attribute */
    CHECK(ctor_ran == 77, "constructor ran");
    CHECK(weak_val() == 10, "weak function");

    /* C23 fixed underlying type enum */
    enum Color16 c = COL_BLUE;
    CHECK(sizeof(c) == 2 && c == 500, "C23 enum underlying type");

    /* Atomics */
    int v = 10;
    int old = __sync_fetch_and_add(&v, 5);
    CHECK(old == 10 && v == 15, "sync_fetch_and_add");
    bool swapped = __sync_bool_compare_and_swap(&v, 15, 99);
    CHECK(swapped && v == 99, "sync_bool_cas ok");
    CHECK(!__sync_bool_compare_and_swap(&v, 15, 0) && v == 99, "sync_bool_cas fail");

    int av = 0;
    __atomic_store_n(&av, 123, __ATOMIC_SEQ_CST);
    CHECK(__atomic_load_n(&av, __ATOMIC_SEQ_CST) == 123, "atomic load/store");
    CHECK(__atomic_fetch_add(&av, 7, __ATOMIC_SEQ_CST) == 123 && av == 130, "atomic fetch_add");

    /* C23 stdbit & stdckdint */
    CHECK(stdc_count_ones(0xF0F0u) == 8, "stdc_count_ones");
    CHECK(stdc_has_single_bit(64u) && !stdc_has_single_bit(65u), "stdc_has_single_bit");

    int ckd_out = 0;
    CHECK(!ckd_add(&ckd_out, 100, 200) && ckd_out == 300, "ckd_add ok");

    /* Wide string literal */
    const wchar_t *ws = L"hello";
    CHECK(ws[0] == L'h' && ws[4] == L'o' && ws[5] == 0, "wide string");

    printf("08_atomics_c23_attrs: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
