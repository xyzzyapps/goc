// string.h — string operations
#ifndef STRING_H
#define STRING_H

#include <stddef.h>

extern unsigned long strlen(const char *s);
extern char *strcpy(char *dst, const char *src);
extern char *strncpy(char *dst, const char *src, unsigned long n);
extern char *strcat(char *dst, const char *src);
extern char *strncat(char *dst, const char *src, unsigned long n);
extern int strcmp(const char *a, const char *b);
extern int strncmp(const char *a, const char *b, unsigned long n);
extern char *strchr(const char *s, int c);
extern char *strstr(const char *haystack, const char *needle);
extern char *strtok(char *s, const char *delim);
extern char *strdup(const char *s);
extern char *strndup(const char *s, unsigned long n);
extern unsigned long strnlen(const char *s, unsigned long maxlen);
extern char *strrchr(const char *s, int c);
extern unsigned long strspn(const char *s, const char *accept);
extern unsigned long strcspn(const char *s, const char *reject);
extern char *strpbrk(const char *s, const char *accept);
extern int strcasecmp(const char *a, const char *b);
extern char *strerror(int errnum);
extern void *memchr(const void *s, int c, unsigned long n);

extern void *memset(void *dst, int c, unsigned long n);
extern void *memcpy(void *dst, const void *src, unsigned long n);
extern void *memmove(void *dst, const void *src, unsigned long n);
extern int memcmp(const void *a, const void *b, unsigned long n);

#endif
