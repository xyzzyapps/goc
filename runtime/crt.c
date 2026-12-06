/* Pure kernel32-only Windows CRT for zero-msvcrt.dll static linking (-static). */
#include <stddef.h>

void *GetStdHandle(int n);
int WriteFile(void *h, const void *buf, unsigned int n, unsigned int *w, void *ov);
void ExitProcess(unsigned int c);
void *GetProcessHeap(void);
void *HeapAlloc(void *hHeap, unsigned int dwFlags, size_t dwBytes);
void *HeapReAlloc(void *hHeap, unsigned int dwFlags, void *lpMem, size_t dwBytes);
int HeapFree(void *hHeap, unsigned int dwFlags, void *lpMem);

void exit(int code) {
    ExitProcess((unsigned int)code);
}

int putchar(int c) {
    char ch;
    unsigned int w;
    ch = (char)c;
    WriteFile(GetStdHandle(-11), &ch, 1, &w, 0);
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
        unsigned int w = 0;
        if (n > 0) WriteFile(GetStdHandle(-11), s, (unsigned int)n, &w, 0);
    }
    putchar(10);
    return 0;
}

void *malloc(size_t sz) {
    if (sz == 0) sz = 1;
    return HeapAlloc(GetProcessHeap(), 0, sz);
}

void *calloc(size_t n, size_t sz) {
    size_t total = n * sz;
    if (total == 0) total = 1;
    return HeapAlloc(GetProcessHeap(), 8 /* HEAP_ZERO_MEMORY */, total);
}

void *realloc(void *ptr, size_t sz) {
    if (!ptr) return malloc(sz);
    if (sz == 0) sz = 1;
    return HeapReAlloc(GetProcessHeap(), 0, ptr, sz);
}

void free(void *ptr) {
    if (ptr) HeapFree(GetProcessHeap(), 0, ptr);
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
