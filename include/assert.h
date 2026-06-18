// assert.h — diagnostics (C99 §7.2)
//
// NOTE: The # stringize operator is not yet supported by goccpp, so the
// assert message is a fixed string. When goccpp supports #, the message
// will include the expression text.
#ifndef ASSERT_H
#define ASSERT_H

#ifndef NDEBUG
#define assert(expr) _Static_assert(expr, "assertion failed")
#else
#define assert(expr) ((void)0)
#endif

#endif
