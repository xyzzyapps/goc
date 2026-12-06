#include <stdio.h>
#include <stddef.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

static int op_add(int a, int b) { return a + b; }
static int op_sub(int a, int b) { return a - b; }
static int op_mul(int a, int b) { return a * b; }

static int test_vla(int n) {
    int a[n];
    if (sizeof(a) != (size_t)n * sizeof(int)) return -1;
    for (int i = 0; i < n; i++) a[i] = i * 3 + 1;
    int sum = 0;
    for (int i = 0; i < n; i++) sum += a[i];
    return sum;
}

static int test_vla_loop(int iters) {
    int total = 0;
    for (int k = 1; k <= iters; k++) {
        int buf[k + 2];
        for (int i = 0; i < k + 2; i++) buf[i] = i;
        total += buf[k + 1];
    }
    return total;
}

int main(void) {
    /* 2D array & pointer arithmetic */
    int mat[3][4];
    for (int r = 0; r < 3; r++)
        for (int c = 0; c < 4; c++)
            mat[r][c] = r * 10 + c;
    int *p = &mat[0][0];
    int *q = &mat[2][3];
    CHECK(q - p == 11, "ptr diff");
    CHECK(*(p + 9) == 21, "ptr index");

    /* Function pointers */
    int (*ops[3])(int, int) = { op_add, op_sub, op_mul };
    CHECK(ops[0](7, 5) == 12, "fptr add");
    CHECK(ops[1](7, 5) == 2, "fptr sub");
    CHECK(ops[2](7, 5) == 35, "fptr mul");

    /* VLAs + runtime sizeof + loop VLAs */
    CHECK(test_vla(10) == 145, "vla 10");
    CHECK(test_vla(25) == 925, "vla 25");
    CHECK(test_vla_loop(10) == 65, "vla in loop");

    printf("04_pointers_arrays_vla: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
