# Archives

Commit: 786e33b

## Completed: Standard library headers + __builtin_ aliases

### Headers Added
- include/stdint.h — fixed-width integer types (int8_t..uint64_t), limits, INTN_C macros
- include/inttypes.h — PRIdN/SCNdN format macros, imaxdiv_t
- include/math.h — math externs (float stubs), M_PI/M_E constants

### __builtin_ Aliases (to runtimeFuncs)
  __builtin_memset, __builtin_memcpy, __builtin_memmove, __builtin_memcmp
  __builtin_strlen, __builtin_strcpy, __builtin_strncpy, __builtin_strcat
  __builtin_strcmp, __builtin_strchr, __builtin_abs, __builtin_labs
  __builtin_llabs, __builtin_exit, __builtin_abort, __builtin_puts

### Runtime Library (gocrt)
- Added 18 math functions: Sqrt, Sin, Cos, Tan, Asin, Acos, Atan, Atan2,
  Exp, Log, Log10, Pow, Floor, Ceil, Fabs, Fmod
- Added stdio: Printf, putchar, puts entries in runtimeFuncs map
