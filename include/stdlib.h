// stdlib.h — standard library
#ifndef STDLIB_H
#define STDLIB_H

#include <stddef.h>

// Memory
extern void *malloc(unsigned long size);
extern void free(void *ptr);
extern void *calloc(unsigned long nmemb, unsigned long size);
extern void *realloc(void *ptr, unsigned long size);

// String conversion
extern int atoi(const char *s);
extern long atol(const char *s);
extern long long atoll(const char *s);
extern long strtol(const char *s, char **endptr, int base);
extern unsigned long strtoul(const char *s, char **endptr, int base);
extern long long strtoll(const char *s, char **endptr, int base);
extern unsigned long long strtoull(const char *s, char **endptr, int base);

extern char *getenv(const char *name);
extern int system(const char *command);

// Random
extern int rand(void);
extern void srand(unsigned int seed);

// Integer absolute value
extern int abs(int j);
extern long labs(long j);
extern long long llabs(long long j);

// Integer division (returns pointer to static result)
typedef struct { long quot; long rem; } div_t;
typedef struct { long quot; long rem; } ldiv_t;

extern div_t *div(long numer, long denom);
extern ldiv_t *ldiv(long numer, long denom);

// Process control
extern void exit(int status);
extern void abort(void);

#endif
