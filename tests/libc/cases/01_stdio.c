#include <stdio.h>
#include <string.h>
#include <math.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

int main(void) {
    char buf[256];

    /* Integer formatting flags, width, precision */
    sprintf(buf, "%05d|%-5d|%+d|%x|%X|%#x|%o|%u", 42, 42, 7, 255, 255, 255, 64, 4000000000u);
    CHECK(strcmp(buf, "00042|42   |+7|ff|FF|0xff|100|4000000000") == 0, "int formatting");

    /* Dynamic width and precision */
    sprintf(buf, "%*d|%.*s", 6, 123, 3, "abcdef");
    CHECK(strcmp(buf, "   123|abc") == 0, "dynamic width/prec");

    /* Float formatting */
    sprintf(buf, "%.2f|%.3f", 3.14159, -0.125);
    CHECK(strcmp(buf, "3.14|-0.125") == 0, "float %f");

    /* snprintf truncation & length return */
    int need = snprintf(buf, 5, "hello world");
    CHECK(need == 11 && strcmp(buf, "hell") == 0, "snprintf truncation");

    /* sscanf int, hex, string, double */
    int a = 0, b = 0;
    char word[32] = {0};
    double d = 0.0;
    int n = sscanf("42 0x1a hello 3.5", "%d %x %31s %lf", &a, &b, word, &d);
    CHECK(n == 4 && a == 42 && b == 26 && strcmp(word, "hello") == 0 && fabs(d - 3.5) < 1e-9, "sscanf mixed");

    /* File I/O: fopen, fprintf, fseek, ftell, fread, fgets, fscanf, fclose */
    FILE *f = fopen("libc_stdio_tmp.txt", "wb+");
    CHECK(f != NULL, "fopen wb+");
    if (f) {
        fprintf(f, "line1 123 4.25\nline2 abc\n");
        long pos = ftell(f);
        CHECK(pos > 20, "ftell");
        fseek(f, 0, SEEK_SET);
        char l1[64] = {0};
        int iv = 0;
        double dv = 0.0;
        int fn = fscanf(f, "%63s %d %lf", l1, &iv, &dv);
        CHECK(fn == 3 && strcmp(l1, "line1") == 0 && iv == 123 && fabs(dv - 4.25) < 1e-9, "fscanf");
        int ch = fgetc(f);
        CHECK(ch == '\n', "fgetc newline");
        char l2[64] = {0};
        CHECK(fgets(l2, sizeof(l2), f) != NULL && strncmp(l2, "line2 abc", 9) == 0, "fgets");
        fclose(f);
        remove("libc_stdio_tmp.txt");
    }

    printf("01_stdio: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
