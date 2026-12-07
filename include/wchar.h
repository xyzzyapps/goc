// wchar.h — wide character utilities (UTF-16 wchar_t)
#ifndef WCHAR_H
#define WCHAR_H

#include <stddef.h>

typedef unsigned short wchar_t;
typedef unsigned int   wint_t;

#define WEOF ((wint_t)0xFFFF)

extern unsigned long wcslen(const wchar_t *s);
extern int wcscmp(const wchar_t *a, const wchar_t *b);
extern wchar_t *wcscpy(wchar_t *dst, const wchar_t *src);
extern wchar_t *wcsncpy(wchar_t *dst, const wchar_t *src, unsigned long n);
extern wchar_t *wcscat(wchar_t *dst, const wchar_t *src);

#endif
