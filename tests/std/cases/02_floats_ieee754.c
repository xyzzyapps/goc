#include <stdio.h>
#include <math.h>
#include <stdint.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

static double add_d(double a, double b) { return a + b; }
static float mul_f(float a, float b) { return a * b; }

typedef struct {
    float x;
    double y;
} PairFD;

int main(void) {
    double a = 1.5, b = 2.25;
    CHECK(add_d(a, b) == 3.75, "double add");
    CHECK(a - b == -0.75, "double sub");
    CHECK(a * b == 3.375, "double mul");
    CHECK(b / a == 1.5, "double div");

    float fa = 1.5f, fb = 4.0f;
    CHECK(mul_f(fa, fb) == 6.0f, "float mul");
    CHECK(fa < fb && !(fb < fa) && fa != fb, "float cmp");

    /* Int <-> float conversions */
    int n = -42;
    double dn = (double)n;
    CHECK(dn == -42.0, "int to double");
    CHECK((int)(-3.9) == -3, "double to int trunc toward zero");
    CHECK((int)(3.9) == 3, "pos double to int trunc");

    uint64_t big = 1000000000000ULL;
    double dbig = (double)big;
    CHECK(dbig > 9.99e11 && dbig < 1.01e12, "uint64 to double");

    /* Struct with mixed float and double */
    PairFD p = { 3.5f, 7.25 };
    CHECK((double)p.x + p.y == 10.75, "struct float+double");

    /* NaN and Infinity */
    double zero = 0.0;
    double pos_inf = 1.0 / zero;
    double neg_inf = -1.0 / zero;
    double nan_v = zero / zero;
    CHECK(pos_inf > 1e300, "+inf > 1e300");
    CHECK(neg_inf < -1e300, "-inf < -1e300");
    CHECK(!(nan_v == nan_v), "NaN != NaN");
    CHECK(nan_v != nan_v, "NaN != NaN true");
    CHECK(!(nan_v < 0.0) && !(nan_v > 0.0) && !(nan_v <= 0.0) && !(nan_v >= 0.0), "NaN unordered");

    /* Negation */
    double neg = -a;
    CHECK(neg == -1.5, "double unary minus");

    printf("02_floats_ieee754: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
