#include <stdio.h>
#include <math.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)
#define NEAR(a, b, eps, msg) CHECK(fabs((a) - (b)) <= (eps), msg)

int main(void) {
    NEAR(sqrt(9.0), 3.0, 1e-12, "sqrt(9)");
    NEAR(sqrt(2.0) * sqrt(2.0), 2.0, 1e-12, "sqrt(2)^2");
    NEAR(sin(0.0), 0.0, 1e-12, "sin(0)");
    NEAR(cos(0.0), 1.0, 1e-12, "cos(0)");
    NEAR(sin(1.0) * sin(1.0) + cos(1.0) * cos(1.0), 1.0, 1e-12, "sin^2+cos^2");
    NEAR(tan(0.0), 0.0, 1e-12, "tan(0)");
    NEAR(atan2(1.0, 1.0), 0.7853981633974483, 1e-9, "atan2(1,1)");
    NEAR(exp(0.0), 1.0, 1e-12, "exp(0)");
    NEAR(log(exp(2.5)), 2.5, 1e-12, "log(exp(2.5))");
    NEAR(log10(1000.0), 3.0, 1e-12, "log10(1000)");
    NEAR(pow(2.0, 10.0), 1024.0, 1e-9, "pow(2,10)");
    NEAR(floor(3.7), 3.0, 1e-12, "floor(3.7)");
    NEAR(floor(-3.2), -4.0, 1e-12, "floor(-3.2)");
    NEAR(ceil(3.2), 4.0, 1e-12, "ceil(3.2)");
    NEAR(ceil(-3.7), -3.0, 1e-12, "ceil(-3.7)");
    NEAR(fmod(7.5, 2.0), 1.5, 1e-12, "fmod(7.5,2)");
    NEAR(fabs(-42.5), 42.5, 1e-12, "fabs");

    printf("04_math: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
