#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <math.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

static int cmp_int(const void *a, const void *b) {
    int ia = *(const int *)a;
    int ib = *(const int *)b;
    return (ia > ib) - (ia < ib);
}

int main(void) {
    /* malloc / calloc / realloc / free */
    int *p = (int *)calloc(8, sizeof(int));
    CHECK(p != NULL, "calloc non-null");
    for (int i = 0; i < 8; i++) CHECK(p[i] == 0, "calloc zeroed");
    for (int i = 0; i < 8; i++) p[i] = i * 10;
    p = (int *)realloc(p, 16 * sizeof(int));
    CHECK(p != NULL && p[0] == 0 && p[7] == 70, "realloc preserves");
    free(p);

    /* qsort & bsearch */
    int arr[] = { 42, -7, 19, 0, 100, -7, 3, 88, 12, 5 };
    int n = (int)(sizeof(arr) / sizeof(arr[0]));
    qsort(arr, (size_t)n, sizeof(int), cmp_int);
    for (int i = 1; i < n; i++) CHECK(arr[i - 1] <= arr[i], "qsort sorted");
    CHECK(arr[0] == -7 && arr[n - 1] == 100, "qsort endpoints");

    int key = 19;
    int *found = (int *)bsearch(&key, arr, (size_t)n, sizeof(int), cmp_int);
    CHECK(found != NULL && *found == 19, "bsearch found");
    int missing = 77;
    CHECK(bsearch(&missing, arr, (size_t)n, sizeof(int), cmp_int) == NULL, "bsearch missing");

    /* atoi, strtol, strtoul, strtod, atof */
    CHECK(atoi(" -1234 ") == -1234, "atoi");
    char *end = NULL;
    long v1 = strtol("0x1f!", &end, 0);
    CHECK(v1 == 31 && end && *end == '!', "strtol hex");
    long v2 = strtol("10110", &end, 2);
    CHECK(v2 == 22, "strtol base2");
    unsigned long vu = strtoul("4000000000", &end, 10);
    CHECK(vu == 4000000000UL, "strtoul");
    double vd = strtod("  -12.75e2xyz", &end);
    CHECK(fabs(vd - (-1275.0)) < 1e-9 && end && *end == 'x', "strtod");
    CHECK(fabs(atof("6.25") - 6.25) < 1e-9, "atof");

    /* abs / labs */
    CHECK(abs(-99) == 99 && abs(42) == 42, "abs");

    printf("02_stdlib: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
