#include <stdio.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

static int counter_a(void) {
    static int c = 10;
    return ++c;
}

static int counter_b(void) {
    static int c = 100;
    return ++c;
}

static int deep_sum(int n) {
    if (n <= 0) return 0;
    return n + deep_sum(n - 1);
}

int main(void) {
    /* Static locals in separate functions must not collide */
    CHECK(counter_a() == 11 && counter_a() == 12, "static local a");
    CHECK(counter_b() == 101 && counter_b() == 102, "static local b");
    CHECK(counter_a() == 13, "static local a persists");

    /* Lexical shadowing */
    int x = 1;
    {
        int x = 2;
        {
            int x = 3;
            CHECK(x == 3, "inner shadow");
        }
        CHECK(x == 2, "mid shadow");
    }
    CHECK(x == 1, "outer intact");

    /* Switch with fallthrough & default */
    int acc = 0;
    for (int i = 0; i < 6; i++) {
        switch (i) {
        case 0: acc += 1; break;
        case 1:
        case 2: acc += 10; break;
        case 3: acc += 100; /* fallthrough */
        case 4: acc += 2; break;
        default: acc += 1000; break;
        }
    }
    CHECK(acc == 1 + 10 + 10 + 102 + 2 + 1000, "switch fallthrough");

    /* Goto forward and backward */
    int g = 0;
loop:
    g++;
    if (g < 5) goto loop;
    if (g == 5) goto done;
    g = 999;
done:
    CHECK(g == 5, "goto");

    /* Deep recursion (tests Go stack growth FUNCDATA!) */
    CHECK(deep_sum(600) == 600 * 601 / 2, "deep recursion 600");

    printf("06_control_flow_scope: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
