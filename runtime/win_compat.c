/* Windows C99 compatibility shims for msvcrt.dll (linked on demand by gocc). */
#include <stdarg.h>
#include <stddef.h>

extern int _vsnprintf(char *buf, size_t count, const char *fmt, va_list ap);
extern int _vscprintf(const char *fmt, va_list ap);

int vsnprintf(char *buf, size_t n, const char *fmt, va_list ap) {
    va_list ap2;
    va_copy(ap2, ap);
    int total = _vscprintf(fmt, ap2);
    va_end(ap2);
    if (buf != 0 && n > 0) {
        _vsnprintf(buf, n - 1, fmt, ap);
        buf[n - 1] = '\0';
    }
    return total;
}

int snprintf(char *buf, size_t n, const char *fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    int r = vsnprintf(buf, n, fmt, ap);
    va_end(ap);
    return r;
}
