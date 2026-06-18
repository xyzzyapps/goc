# gocc language and implementation specification

This document specifies what **gocc** (C → Go Plan 9 assembly), **goccpp** (preprocessor), **gocrt** (runtime), and **goccd** (playground) implement. It is the source of truth for supported language, ABI, headers, and tools.

Target: a **substantial subset of C23** on **amd64 / LP64**, emitting assembly accepted by `go tool asm` and linked with the Go toolchain. The compiler is **not** a full C23 implementation. Hard limits and unimplemented features are listed in [`INCOMPATIBLE.md`](./INCOMPATIBLE.md).

Copyright 2026 Xyzzy Apps. Licensed under the MIT License (see `LICENSE`).

---

## 1. Tools

| Binary | Package | Role |
|--------|---------|------|
| `gocc` | `cmd/gocc` | Lexer → parser → codegen. Writes a `.s` file. |
| `goccpp` | `cmd/goccpp` | Standalone preprocessor. Writes preprocessed C (stdout or `-o`). |
| `goccd` | `cmd/goccd` | HTTP playground (`POST /compile`, embedded UI). Default `:8080`. |

Go module path: `goc` (`go.mod`). Runtime import: `goc/runtime/gocrt`.

### 1.1 `gocc` CLI

```
gocc [flags] <input.c>... [-o <output.s>]
```

| Flag | Meaning |
|------|---------|
| `-o path` | Output assembly. Default: first input with `.s` suffix. |
| `-buildmode default\|c-static` | Name export in the generated `.s`. See §8.5. Not a shared library. |

Multiple inputs are **concatenated** as one translation unit (each file is parsed separately; ASTs are appended). Diagnostics: `file:line:col: error: …` plus source line and `^`.

`gocc` does **not** run the preprocessor. Typical pipeline:

```
goccpp -I include source.c | gocc -o source.s
```

### 1.2 `goccpp` CLI

```
goccpp [-I dir]... [-D name[=value]]... [-o file] input.c
```

Include search: cwd, `include/` next to the binary (and two levels up), then `-I` dirs.

### 1.3 `goccd` CLI

```
goccd [-addr host:port] [-open]
```

Compiles posted C with lexer/parser/codegen (no preprocessor unless the source is already preprocessed).

---

## 2. Translation pipeline

```
C source
  → goccpp   (#include, macros, conditionals)
  → lexer    (tokens; no preprocessor)
  → parser   (recursive descent AST)
  → codegen  (Go Plan 9 amd64 assembly)
  → go tool asm / go build  (links user Go + gocrt)
```

The lexer package comment is historical (“no preprocessor”); preprocessing is a **separate** pass.

---

## 3. Preprocessor (`goccpp`)

### 3.1 Implemented

| Feature | Behavior |
|---------|----------|
| `#include <file>` / `"file"` | Recursive include; search path as above. |
| Object-like `#define NAME replacement` | Token substitution. |
| Function-like `#define FOO(a,b) …` | Argument substitution. Variadic macros (`...`) parsed; C23 `__VA_OPT__` **not** implemented. |
| `#` stringize | In function-like macros. |
| `##` token paste | In function-like macros. |
| `#undef` | Removes a macro. |
| `#ifdef` / `#ifndef` / `#if` / `#elif` / `#else` / `#endif` | Nested; inactive branches skipped. |
| `#if` expressions | Integer constant expressions, `defined()`, `||` `&&` `!`, comparisons. |
| `__has_include(…)` | 1 if the header is found on the include path. |
| `__has_attribute` / `__has_builtin` | Known-name lists; unknown → 0. |
| `#pragma once` | Path memoization; skip subsequent includes of the same file. |
| `#error` / `#warning` | Error aborts; warning collected on `Preprocessor.Warnings`. |
| `#line` | Updates reported line number / file. |
| `-D` / `-I` | CLI (see §1.2). |

### 3.2 Predefined macros

| Macro | Value |
|-------|--------|
| `__STDC__` | `1` |
| `__FILE__` | Current source path (string) |
| `__LINE__` | Current line (integer) |
| `__DATE__` / `__TIME__` | From process start time |
| `__COUNTER__` | Auto-incrementing integer |

Built-in object macros also include `NULL`, `EOF`, `RAND_MAX`, `EXIT_*`, and several `*INT*` / `CHAR_BIT` / `SIZE_MAX` constants (headers may redefine these).

### 3.3 Not implemented (preprocessor)

- `#include_next`, `__has_include_next`
- `_Pragma()` operator
- `__VA_OPT__`
- `#pragma` other than `once` (unknown pragmas ignored)

---

## 4. Lexer

Hand-written, rune-based (`internal/lexer`).

### 4.1 Tokens

- Identifiers, decimal/hex integers, character literals (escapes), string literals (escapes; adjacent string concatenation is handled in the parser/lexer pipeline where implemented).
- Comments: `//` and `/* */`.
- Operators: arithmetic, comparison, logical `&&` `||` `!`, bitwise `& | ^ ~`, shifts `<<` `>>`, assignment and compounds `+= -= *= /= %= &= |= ^= <<= >>=`, `++` `--`, `.` `->`, `?` `:`, punctuation.

### 4.2 Keywords

Standard: `int` `void` `char` `short` `long` `unsigned` `signed` `const` `volatile` `restrict` `auto` `extern` `static` `inline` `typedef` `struct` `union` `enum` `if` `else` `while` `for` `do` `switch` `case` `default` `break` `continue` `goto` `return` `sizeof`.

C99/C23 (and spellings): `bool` `_Bool` `true` `false` `nullptr` `typeof` `typeof_unqual` `_Static_assert` `static_assert` `_Alignof` `alignof` `_Alignas` `alignas` `_Noreturn` `constexpr` `_Generic` `_BitInt`.

GNU: `__extension__` `__attribute__` `asm` `__asm__`.

`float` / `double` / `_Atomic` / `_Thread_local` are **not** keywords; using them is a parse error or identifier, not a floating type.

---

## 5. Types (parser type system)

`TypeSpec` fields: `Base`, `Pointers`, `Size` (bytes), `IsUnsigned`, `IsBool`, `IsChar`, `Tag`, `Fields`, `IsPacked`, `Align`, `ElemSize`.

### 5.1 Scalar sizes (amd64 LP64, hardcoded)

| Type | Size (bytes) | Notes |
|------|----------------|-------|
| `void` | 0 | Only as `void` / `void*` |
| `char` / `signed char` / `unsigned char` | 1 | Distinct signedness (`IsChar`, `IsUnsigned`) |
| `bool` / `_Bool` | 1 | Distinct type (`IsBool`); stores normalized 0/1 on assignment |
| `short` / `unsigned short` | 2 | |
| `int` / `unsigned int` | 4 | `unsigned` alone → unsigned int |
| `long` / `long long` / unsigned variants | 8 | `long` is 8, not 4 |
| pointers (`T*`, `void*`) | 8 | |

`long double` is not a type. Floats are an ABI blocker (see INCOMPATIBLE).

### 5.2 Derived types

- Pointers: one or more `*`.
- Arrays in declarations: `T name[N]` is treated as a pointer; `ElemSize` records the element size for subscript scaling.
- Struct / union: named or anonymous; field offsets; union fields at offset 0; struct size rounded to max field alignment unless packed.
- Enum: named integer constants (auto-increment or explicit). No C23 underlying-type syntax `enum E : T`.
- Typedef: aliases resolved at parse time.
- Qualifiers `const` / `volatile` / `restrict`: parsed, discarded.
- `inline` / `_Noreturn`: parsed, discarded.
- `constexpr`: parsed as no-op (not a constant-expression evaluator).

### 5.3 Alignment and packing

- Default struct layout inserts padding to each field’s size and trailing padding to the largest field size.
- `__attribute__((packed))` on the struct (before tag or after `}`): no padding; offsets packed.
- `__attribute__((aligned(N)))`: stored on `TypeSpec.Align`. **Codegen does not yet emit `GLOBL` alignment**; locals are not aligned to `N`.

### 5.4 `auto`, `typeof`, `_Alignof`

- `auto` with initializer: `inferType` → `int` from integer literals, `char*` from strings (limited).
- `typeof` / `typeof_unqual`: parsed in type position; unqual variant is not a true qualifier strip.
- `_Alignof` / `alignof`: unary expression; result is the type’s size-based alignment (not a full ABI alignof).

---

## 6. Declarations and statements

### 6.1 Top level

- Function definitions and prototypes (`extern`, semicolon body).
- Global variables (zero-initialized in assembly).
- Standalone `struct`/`union` definitions, `typedef`, `enum`.
- `_Static_assert(expr, "msg")` / `static_assert`: compile-time integer eval; message included in diagnostics.

### 6.2 Functions

- Parameters with types; `void` as empty parameter list unless `void*`.
- Variadic `...` after named params (`IsVariadic`). Arguments still 8-byte stack slots.
- `__attribute__((alias("target")))`: codegen emits `TEXT ·name(SB), $0` then `JMP ·target(SB)`.
- Other `__attribute__((…))` lists: parsed and skipped (except alias, packed, aligned as above).

### 6.3 Statements

`{ }` blocks with mixed decls/stmts; `if`/`else`; `while`; `do`/`while`; `for` (init may be decl); `switch`/`case`/`default` (compare-and-jump chain, not a jump table); `break`/`continue` with a loop/switch label stack; `goto` and `label:`; `return`; expression statements; `asm("…")` / `__asm__("…")` basic (mnemonic string, no GNU operand constraints).

---

## 7. Expressions

C operator precedence is implemented from comma down through assignment, ternary, logical, bitwise, equality, relational, **shift**, additive, multiplicative, unary, postfix.

| Kind | Support |
|------|---------|
| Arithmetic `+ - * / %` | Yes; unsigned `/` `%` use unsigned ops |
| Shifts `<< >>` | Yes |
| Bitwise `& | ^ ~` | Yes |
| Logical `&& \|\| !` | Yes (short-circuit) |
| Comparison | Yes |
| Assignment and compounds | Compounds evaluate the lvalue address once (side-effect fix) |
| `++` `--` prefix/postfix | Pointer increment uses element size when known |
| `&` `*` | Address / dereference |
| `.` `->` | Struct/union member; nested lvalues |
| `[]` | `base + index * elemSize` |
| Call | Direct `CALL ·name`; runtime map; indirect `CALL (CX)` for function pointers |
| Cast `(type)expr` | Truncation / sign or zero extension; `(struct tag *)` allowed |
| Ternary | Yes |
| `sizeof` expr or `(type)` | Uses `resolveSizeofType` (not hardcoded 8) |
| Comma | Yes |
| String / char / int / `true` `false` / `nullptr` | `nullptr` is `NullptrExpr` (not integer 0) |
| Braced initializers `{ … }` | Positional; designated `.field =` and `[idx] =` |
| Compound literals `(type){ … }` | Anonymous object; stack store + address |

**Not implemented as expressions:** `_Generic`, statement expressions `({…})`, bit-field access, VLAs, wide/UTF literals.

---

## 8. Codegen (Go Plan 9, amd64 ABI0)

### 8.1 Calling convention

All arguments and return slots are **64-bit stack cells** (Go ABI0 integer path):

- Incoming args: `name+0(FP)`, `name+8(FP)`, …
- Return: `r+argsize(FP)` then `RET`; value also left in `AX`.
- Outgoing calls: args stored at `0(SP)`, `8(SP)`, … then `CALL`.
- Locals: after a **call area** of `(maxArgs + 16) * 8` bytes (extra slots so recursive calls can grow the stack). **Do not** use `NOSPLIT`.
- Local allocation: sized by type (1/2/4/8) after params; params remain 8-byte ABI slots copied into locals with typed `MOVB`/`MOVW`/`MOVL`/`MOVQ` and sign/zero extension (`MOVBQSX` / `MOVBQZX` / …).

`TEXT ·name(SB), $frame-argsize` — the assembler materializes the frame (no manual `SUBQ SP` in the prologue, which would trip SPWRITE).

### 8.2 Loads and stores

- `storeSuffix` / `loadSuffix` by size and signedness.
- Bool assignment: compare and `SETNE` so stored values are 0 or 1.

### 8.3 Globals and strings

- Integer globals: `GLOBL ·name(SB), NOPTR, $8` and `DATA … $0`.
- String literals: `DATA` 8-byte little-endian chunks, `GLOBL …, RODATA|NOPTR, $alignedSize`, `LEAQ` for the address.

### 8.4 Runtime calls

C names in `runtimeFuncs` become `CALL ·gocrt_<name>(SB)`. The **user’s Go `package main`** must define `func gocrt_<name>(…)` wrappers (or equivalent) because the Plan 9 assembler rejects dotted import paths in `CALL`. Blank-import `goc/runtime/gocrt` for the implementations.

### 8.5 Build mode (`-buildmode`)

gocc always emits a **static** Plan 9 `.s` file that you link with `go build`. There is no DLL, `.so`, or `go build -buildmode=c-shared` output.

| Mode | Symbols | Meaning |
|------|---------|---------|
| `default` | `TEXT ·foo(SB)` | Unexported Go name; only the same Go package can see it. |
| `c-static` | `TEXT ·Foo(SB)` | Exported Go name (capitalized). Other **Go source** in another package can refer to `Foo`. |

Calls in the `.s` are still `CALL ·Name(SB)` in **this** Go package. Two gocc units work together only if they are linked in the **same** Go package **and** compiled with the same mode (so `foo` and `Foo` match). Mixing `default` and `c-static` will not resolve.

`c-static` does **not** mean “a library other gocc programs can `dlopen`.” Same-compiler C already links when you pass multiple `.c` files or drop several `.s` files in one package.

### 8.6 What codegen does not do

- Constant folding, inlining, DCE, or any optimizer.
- XMM / floating ABI.
- `va_start` / `va_arg` builtins (header is a skeleton).
- Emitting `GLOBL` alignment from `__attribute__((aligned(N)))`.
- Jump-table switches, computed goto.

---

## 9. Standard headers (`include/`)

Seventeen headers. `gocrt.h` includes a subset (stddef, stdlib, string, stdio, ctype, time, errno, limits) — **not** every header.

| Header | Contents |
|--------|----------|
| `gocrt.h` | Umbrella for the eight above |
| `stddef.h` | `size_t`, `ptrdiff_t`, `NULL` |
| `stdint.h` | Fixed-width types, `INT64_C`, limits |
| `inttypes.h` | `PRI*` / `SCN*` macros, `imaxdiv_t` |
| `stdlib.h` | malloc family, conversion, rand, abs/div, exit/abort, getenv/system |
| `string.h` | str\*/mem\* including strtok, strndup, strcasecmp, strerror |
| `stdio.h` | FILE, stdin/stdout/stderr, printf family, fopen family, perror, remove/rename |
| `ctype.h` | Full classification + toupper/tolower |
| `time.h` | `time_t`, `struct tm`, time/localtime/gmtime/mktime/asctime/ctime |
| `errno.h` | `errno` via `__errno_location`, POSIX-ish codes |
| `limits.h` | CHAR_BIT and integer min/max |
| `math.h` | `extern` float64 math; **not callable** from generated C without float ABI |
| `assert.h` | `assert` → `_Static_assert` when enabled |
| `stdalign.h` | `alignas` / `alignof` macros |
| `stdnoreturn.h` | `noreturn` |
| `iso646.h` | `and`, `or`, `not`, … iso646 macros |
| `stdarg.h` | `va_list` / `va_*` macros mapped to `__builtin_va_*` — **intrinsics not implemented** |

Not provided: `float.h`, `uchar.h`, `fenv.h`, `locale.h`, `setjmp.h`, `signal.h`, `complex.h`, `threads.h`, `stdbit.h`, `stdckdint.h`, `tgmath.h`, `wchar.h`, `wctype.h`.

---

## 10. Runtime (`goc/runtime/gocrt`)

Implementations take/return `int64` addresses and values (C pointers are integers). Heap uses Go slices + pinning. FILE\* is an integer id (`stdin=1`, `stdout=2`, `stderr=3`).

### 10.1 Implemented C APIs (mapped in codegen)

**Convenience:** `print_int`, `print_str`, `print_hex`.

**Heap:** `malloc`, `free`, `calloc`, `realloc`, `strdup`, `strndup`.

**Memory:** `memset`, `memcpy`, `memmove`, `memcmp`, `memchr`.

**Strings:** `strlen`, `strnlen`, `strcpy`, `strncpy`, `strcat`, `strncat`, `strcmp`, `strncmp`, `strcasecmp`, `strchr`, `strrchr`, `strstr`, `strtok`, `strspn`, `strcspn`, `strpbrk`, `strerror`.

**stdio:** `putchar`, `getchar`, `puts`, `printf`, `sprintf`, `snprintf`, `fprintf`, `sscanf`, `fopen`, `fclose`, `fread`, `fwrite`, `fgetc`, `fputc`, `fgets`, `fputs`, `ungetc`, `feof`, `ferror`, `clearerr`, `fflush`, `rewind`, `fseek`, `ftell`, `perror`, `remove`, `rename`.

**Conversion:** `atoi`, `atol`, `atoll`, `strtol`, `strtoul`, `strtoll`, `strtoull`.

**Integer math:** `abs`, `labs`, `llabs`, `div`, `ldiv`, `lldiv` (div family returns pointer to static struct).

**ctype:** `isalpha`, `isdigit`, `isspace`, `isalnum`, `isupper`, `islower`, `isxdigit`, `isprint`, `isgraph`, `iscntrl`, `ispunct`, `isblank`, `toupper`, `tolower`.

**Process:** `exit`, `abort`, `getenv`, `system`.

**Time:** `time`, `localtime`, `gmtime`, `mktime`, `asctime`, `ctime` (static `struct tm` / string buffers — not reentrant).

**errno:** `__errno_location`.

**Search:** `bsearch`, `qsort` — **stubs** (no-op / NULL); function-pointer compare is not wired through.

**POSIX (build-tagged):** `mmap`, `munmap`, `msync`, `ioctl` (`gocrt_unix.go` vs Windows approximations).

**GCC builtins mapped to the same wrappers:** `__builtin_memset`, `__builtin_memcpy`, `__builtin_memmove`, `__builtin_memcmp`, `__builtin_strlen`, `__builtin_strcpy`, `__builtin_strncpy`, `__builtin_strcat`, `__builtin_strcmp`, `__builtin_strchr`, `__builtin_abs`, `__builtin_labs`, `__builtin_llabs`, `__builtin_exit`, `__builtin_abort`, `__builtin_puts`.

### 10.2 Math functions (Go `float64` only)

`sqrt` `sin` `cos` `tan` `asin` `acos` `atan` `atan2` `exp` `log` `log10` `pow` `floor` `ceil` `fabs` `fmod` exist in the Go package and in `runtimeFuncs`, but **C codegen cannot pass float arguments** (ABI blocker). They are for a future float ABI or direct Go use.

### 10.3 printf / sscanf formats

Integer and string conversions: `%d` `%i` `%u` `%x` `%X` `%o` `%s` `%c` `%p` `%%`, length modifiers for integers. **`%e` `%f` `%g` are not implemented** (need float ABI). `fscanf` is not implemented (`sscanf` is). `gets` is omitted (unsafe).

---

## 11. Linking a program

1. Preprocess and compile C to `.s`.
2. Write a Go `main` that blank-imports `goc/runtime/gocrt`.
3. For each C-called runtime name, declare `func gocrt_<name>(…)` with `int64` parameters (and implement as a forwarder to `gocrt.Malloc`, etc.).
4. `go build main.go compiled.s`.

Integration tests in `test_gocrt/` do this end-to-end (`test_integration.c`, `test_buildmode.c` for `-buildmode` naming, `test_extern.c`, `test_correctness.c`).

---

## 12. Tests

| Area | Location |
|------|----------|
| Lexer | `internal/lexer/lexer_test.go` |
| Parser | `internal/parser/parser_test.go` |
| Codegen | `internal/codegen/codegen_test.go` |
| Preprocessor | `internal/preprocessor/preprocessor_test.go` |
| gocrt unit | `runtime/gocrt/gocrt_test.go` |
| Compile+run | `test_gocrt/main_test.go` |

Not covered: `goccd` HTTP server, stress/large files, CI.

---

## 13. Platform

- **ISA / ABI:** amd64 only; LP64 (`int=4`, `long=8`, pointer=8). No arm64, no 32-bit, no `-target`.
- **Assembler:** Go Plan 9 (`go tool asm`), Go 1.26.x.
- **OS:** Windows is the primary tested host; Unix mmap/ioctl are present but not a certified port.

---

## 14. Document map

| File | Role |
|------|------|
| [`SPEC.md`](./SPEC.md) | This specification (what exists). |
| [`INCOMPATIBLE.md`](./INCOMPATIBLE.md) | ABI blockers, remaining gaps, GCC extensions. |
| [`README.md`](./README.md) | Overview, quick start, contributor commands. |
| [`LICENSE`](./LICENSE) | MIT, Copyright (c) 2026 Xyzzy Apps. |
