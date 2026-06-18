// inttypes.h — format macros for inttypes (C99 §7.8)
#ifndef INTTYPES_H
#define INTTYPES_H

#include <stdint.h>

// fprintf format macros for int8_t
#define PRId8  "d"
#define PRIi8  "i"
#define PRIo8  "o"
#define PRIu8  "u"
#define PRIx8  "x"
#define PRIX8  "X"

// fprintf format macros for int16_t
#define PRId16 "d"
#define PRIi16 "i"
#define PRIo16 "o"
#define PRIu16 "u"
#define PRIx16 "x"
#define PRIX16 "X"

// fprintf format macros for int32_t
#define PRId32 "d"
#define PRIi32 "i"
#define PRIo32 "o"
#define PRIu32 "u"
#define PRIx32 "x"
#define PRIX32 "X"

// fprintf format macros for int64_t
#define PRId64 "d"
#define PRIi64 "i"
#define PRIo64 "o"
#define PRIu64 "u"
#define PRIx64 "x"
#define PRIX64 "X"

// fprintf format macros for uint64_t
// (same as int64_t — gocc printf uses Go format strings)

// fprintf format macros for intmax_t
#define PRIdMAX "d"
#define PRIiMAX "i"
#define PRIoMAX "o"
#define PRIuMAX "u"
#define PRIxMAX "x"
#define PRIXMAX "X"

// fprintf format macros for intptr_t
#define PRIdPTR "d"
#define PRIiPTR "i"
#define PRIoPTR "o"
#define PRIuPTR "u"
#define PRIxPTR "x"
#define PRIXPTR "X"

// scanf format macros (same as printf for gocc)
#define SCNd8  "d"
#define SCNi8  "i"
#define SCNo8  "o"
#define SCNu8  "u"
#define SCNx8  "x"
#define SCNd16 "d"
#define SCNi16 "i"
#define SCNo16 "o"
#define SCNu16 "u"
#define SCNx16 "x"
#define SCNd32 "d"
#define SCNi32 "i"
#define SCNo32 "o"
#define SCNu32 "u"
#define SCNx32 "x"
#define SCNd64 "d"
#define SCNi64 "i"
#define SCNo64 "o"
#define SCNu64 "u"
#define SCNx64 "x"

// imaxdiv_t type
typedef struct { intmax_t quot; intmax_t rem; } imaxdiv_t;

// Functions
extern intmax_t imaxabs(intmax_t j);
extern imaxdiv_t *imaxdiv(intmax_t numer, intmax_t denom);
extern intmax_t strtoimax(const char *nptr, char **endptr, int base);
extern uintmax_t strtoumax(const char *nptr, char **endptr, int base);

#endif
