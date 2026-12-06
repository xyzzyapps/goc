#include <stdio.h>
#include <string.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

#define STR(x) #x
#define XSTR(x) STR(x)
#define CAT(a, b) a##b
#define XCAT(a, b) CAT(a, b)
#define VAL 42

#define SUM_OPT(a, ...) ((a) __VA_OPT__(+ __VA_ARGS__))

#define ITEMS(X) \
    X(ALPHA, 1) \
    X(BETA, 2) \
    X(GAMMA, 4)

enum {
#define DEF_ENUM(name, val) ITEM_##name = val,
    ITEMS(DEF_ENUM)
#undef DEF_ENUM
};

#if (1 ? 10 : 20) == 10 && 'A' == 65 && defined(VAL) && !defined(NOT_DEFINED_XYZ)
#define COND_OK 1
#else
#define COND_OK 0
#endif

int main(void) {
    CHECK(strcmp(STR(VAL), "VAL") == 0, "stringize direct");
    CHECK(strcmp(XSTR(VAL), "42") == 0, "stringize expanded");
    int XCAT(var_, 99) = 123;
    CHECK(var_99 == 123, "token paste");
    CHECK(SUM_OPT(10) == 10, "VA_OPT empty");
    CHECK(SUM_OPT(10, 20) == 30, "VA_OPT non-empty");
    CHECK((ITEM_ALPHA | ITEM_BETA | ITEM_GAMMA) == 7, "X-macro");
    CHECK(COND_OK == 1, "#if ternary + char + defined");
    CHECK(__LINE__ > 10, "__LINE__");

    printf("09_preprocessor_torture: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
