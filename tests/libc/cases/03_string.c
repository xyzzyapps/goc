#include <stdio.h>
#include <string.h>

static int fail = 0;
#define CHECK(cond, msg) do { if (!(cond)) { printf("FAIL: %s (line %d)\n", msg, __LINE__); fail++; } } while (0)

int main(void) {
    /* strlen, strcpy, strncpy, strcat, strcmp, strncmp */
    char buf[64];
    strcpy(buf, "hello");
    strcat(buf, " world");
    CHECK(strlen(buf) == 11, "strlen");
    CHECK(strcmp(buf, "hello world") == 0, "strcmp eq");
    CHECK(strcmp("abc", "abd") < 0 && strcmp("abd", "abc") > 0, "strcmp order");
    CHECK(strncmp("abcdef", "abcxyz", 3) == 0, "strncmp");

    char trunc[8];
    memset(trunc, 'Z', sizeof(trunc));
    strncpy(trunc, "hi", 6);
    CHECK(trunc[0] == 'h' && trunc[1] == 'i' && trunc[2] == '\0' && trunc[5] == '\0' && trunc[6] == 'Z', "strncpy zero pad");

    /* memmove overlapping both directions */
    char ov1[32] = "0123456789";
    memmove(ov1 + 2, ov1, 8);
    ov1[10] = '\0';
    CHECK(strcmp(ov1, "0101234567") == 0, "memmove forward overlap");

    char ov2[32] = "0123456789";
    memmove(ov2, ov2 + 2, 8);
    ov2[8] = '\0';
    CHECK(strcmp(ov2, "23456789") == 0, "memmove backward overlap");

    /* memchr, memcmp, strchr, strrchr, strstr */
    CHECK(memcmp("abc", "abc", 3) == 0 && memcmp("abc", "abd", 3) < 0, "memcmp");
    const char *s = "bananas";
    CHECK(strchr(s, 'a') == s + 1, "strchr");
    CHECK(strrchr(s, 'a') == s + 5, "strrchr");
    CHECK(strstr(s, "nan") == s + 2, "strstr");
    CHECK(strstr(s, "xyz") == NULL, "strstr miss");

    /* strspn / strcspn / strpbrk */
    CHECK(strspn("12345abc", "0123456789") == 5, "strspn");
    CHECK(strcspn("abc123", "0123456789") == 3, "strcspn");
    const char *pb = strpbrk("hello world", "ow");
    CHECK(pb && *pb == 'o', "strpbrk");

    printf("03_string: %s\n", fail == 0 ? "PASS" : "FAIL");
    return fail;
}
