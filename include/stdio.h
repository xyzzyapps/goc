// stdio.h — standard I/O
#ifndef STDIO_H
#define STDIO_H

#include <stddef.h>
#include <stdarg.h>

#ifndef EOF
#define EOF (-1)
#endif

#define SEEK_SET 0
#define SEEK_CUR 1
#define SEEK_END 2

typedef struct _FILE { int _id; } FILE;

#define stdin  ((FILE*)1)
#define stdout ((FILE*)2)
#define stderr ((FILE*)3)

extern int putchar(int c);
extern int puts(const char *s);
extern int getchar(void);

extern int printf(const char *format, ...);
extern int sprintf(char *dest, const char *format, ...);
extern int snprintf(char *dest, unsigned long n, const char *format, ...);
extern int fprintf(FILE *stream, const char *format, ...);
extern int vprintf(const char *format, va_list ap);
extern int vsprintf(char *dest, const char *format, va_list ap);
extern int vsnprintf(char *dest, unsigned long n, const char *format, va_list ap);
extern int vfprintf(FILE *stream, const char *format, va_list ap);
extern int sscanf(const char *s, const char *format, ...);
extern int fscanf(FILE *stream, const char *format, ...);
extern int scanf(const char *format, ...);

extern FILE *fopen(const char *path, const char *mode);
extern int fclose(FILE *stream);
extern unsigned long fread(void *ptr, unsigned long size, unsigned long nmemb, FILE *stream);
extern unsigned long fwrite(const void *ptr, unsigned long size, unsigned long nmemb, FILE *stream);
extern int fgetc(FILE *stream);
extern int fputc(int c, FILE *stream);
extern int getc(FILE *stream);
extern int putc(int c, FILE *stream);
extern char *fgets(char *s, int n, FILE *stream);
extern int fputs(const char *s, FILE *stream);
extern int ungetc(int c, FILE *stream);
extern int feof(FILE *stream);
extern int ferror(FILE *stream);
extern void clearerr(FILE *stream);
extern int fflush(FILE *stream);
extern void rewind(FILE *stream);
extern int fseek(FILE *stream, long offset, int whence);
extern long ftell(FILE *stream);

extern void perror(const char *s);
extern int remove(const char *path);
extern int rename(const char *oldpath, const char *newpath);

#endif
