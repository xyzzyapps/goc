#include <stdio.h>
#include <ctype.h>
#include <wchar.h>
#include <time.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

int main(void) {
    /* ctype */
    CHECK(isdigit('5') && !isdigit('a'), "isdigit");
    CHECK(isalpha('A') && isalpha('z') && !isalpha('0'), "isalpha");
    CHECK(isalnum('9') && isalnum('K') && !isalnum('!'), "isalnum");
    CHECK(isspace(' ') && isspace('\t') && isspace('\n') && !isspace('x'), "isspace");
    CHECK(isupper('Z') && !isupper('z'), "isupper");
    CHECK(islower('a') && !islower('A'), "islower");
    CHECK(isxdigit('f') && isxdigit('A') && isxdigit('9') && !isxdigit('g'), "isxdigit");
    CHECK(toupper('a') == 'A' && toupper('A') == 'A', "toupper");
    CHECK(tolower('Z') == 'z' && tolower('z') == 'z', "tolower");

    /* wchar */
    const wchar_t *w1 = L"hello";
    const wchar_t *w2 = L"hello";
    const wchar_t *w3 = L"world";
    CHECK(wcslen(w1) == 5, "wcslen");
    CHECK(wcscmp(w1, w2) == 0 && wcscmp(w1, w3) < 0, "wcscmp");
    wchar_t wbuf[16];
    wcscpy(wbuf, w1);
    CHECK(wcscmp(wbuf, w1) == 0, "wcscpy");

    /* time */
    time_t now = time(NULL);
    CHECK(now > 1600000000LL, "time(NULL) reasonable epoch");

    printf("05_ctype_time_wchar: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
