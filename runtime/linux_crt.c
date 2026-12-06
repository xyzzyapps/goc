/* Pure-C static Linux x86-64 syscall runtime for `gocc -target linux -static`.
 * Zero glibc/musl dependency; uses direct Linux x86-64 syscall instructions. */
#include <stddef.h>
#include <stdint.h>

static long linux_write(int fd, const void *buf, size_t count) {
    /* Linux x86-64 SYS_write = 1: rdi=fd, rsi=buf, rdx=count -> rax */
    asm("movq $1, %rax\n"
        "syscall\n");
    return 0;
}

void exit(int code) {
    /* Linux x86-64 SYS_exit = 60: rdi=code */
    asm("movq $60, %rax\n"
        "syscall\n");
    for (;;) {}
}

int putchar(int c) {
    char ch = (char)c;
    linux_write(1, &ch, 1);
    return (unsigned char)ch;
}

size_t strlen(const char *s) {
    size_t n = 0;
    if (!s) return 0;
    while (s[n]) n++;
    return n;
}

int puts(const char *s) {
    if (s) {
        size_t n = strlen(s);
        if (n > 0) linux_write(1, s, n);
    }
    putchar('\n');
    return 0;
}

void *memcpy(void *dst, const void *src, size_t n) {
    unsigned char *d = (unsigned char *)dst;
    const unsigned char *s = (const unsigned char *)src;
    for (size_t i = 0; i < n; i++) d[i] = s[i];
    return dst;
}

void *memmove(void *dst, const void *src, size_t n) {
    unsigned char *d = (unsigned char *)dst;
    const unsigned char *s = (const unsigned char *)src;
    if (d < s) {
        for (size_t i = 0; i < n; i++) d[i] = s[i];
    } else if (d > s) {
        for (size_t i = n; i > 0; i--) d[i - 1] = s[i - 1];
    }
    return dst;
}

void *memset(void *dst, int c, size_t n) {
    unsigned char *d = (unsigned char *)dst;
    for (size_t i = 0; i < n; i++) d[i] = (unsigned char)c;
    return dst;
}

int memcmp(const void *a, const void *b, size_t n) {
    const unsigned char *pa = (const unsigned char *)a;
    const unsigned char *pb = (const unsigned char *)b;
    for (size_t i = 0; i < n; i++) {
        if (pa[i] != pb[i]) return (int)pa[i] - (int)pb[i];
    }
    return 0;
}

int strcmp(const char *a, const char *b) {
    while (*a && *a == *b) { a++; b++; }
    return (int)(unsigned char)*a - (int)(unsigned char)*b;
}

int strncmp(const char *a, const char *b, size_t n) {
    for (size_t i = 0; i < n; i++) {
        if (a[i] != b[i] || a[i] == '\0') {
            return (int)(unsigned char)a[i] - (int)(unsigned char)b[i];
        }
    }
    return 0;
}

char *strcpy(char *dst, const char *src) {
    char *r = dst;
    while ((*dst++ = *src++) != '\0') {}
    return r;
}

/* Simple static heap arena (1 MiB BSS) for standalone -static Linux binaries */
static unsigned char gocc_static_heap[1048576];
static size_t gocc_static_heap_pos = 0;

void *malloc(size_t sz) {
    if (sz == 0) sz = 1;
    sz = (sz + 15) & ~(size_t)15;
    if (gocc_static_heap_pos + sz > sizeof(gocc_static_heap)) return (void *)0;
    void *p = &gocc_static_heap[gocc_static_heap_pos];
    gocc_static_heap_pos += sz;
    return p;
}

void *calloc(size_t n, size_t sz) {
    size_t total = n * sz;
    void *p = malloc(total);
    if (p) memset(p, 0, total);
    return p;
}

void free(void *p) {
    (void)p;
}
