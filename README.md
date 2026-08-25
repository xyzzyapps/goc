[![Built with Grok](https://img.shields.io/badge/Built_with-Grok-000000?style=flat&logo=xai&logoColor=white)](https://grok.com)

# gocc — C to Go Assembly Compiler

A C compiler that translates a substantial subset of C23 into Go Plan 9 assembly (`.s` files), compatible with `go tool asm` and `go build`. Includes a standalone preprocessor (`goccpp`), a C runtime library (`gocrt`), 17 standard headers, and a web playground (`goccd`).

Language, ABI, headers, and runtime contracts: [`SPEC.md`](./SPEC.md). Blockers and remaining gaps: [`INCOMPATIBLE.md`](./INCOMPATIBLE.md).

```
  C source                    gocc                      Go Plan 9 assembly       Go toolchain
  ──────────               ──────────▶       .s file     ──────────────▶       .exe
  int add(int a, int b)    lex → parse →   TEXT ·add(SB)  go tool asm →     add.exe
                           codegen         $frame-16...   go build
```

## Feature Overview

| Area | Status | Details |
|------|--------|---------|
| **Preprocessor** | ✅ `goccpp` | `#include`, object- and function-like `#define`, `#`/`##`, `#if`/`#elif`/`#ifdef`/`#ifndef`/`#else`/`#endif`, `#undef`, `#pragma once`, `#error`/`#warning`, `#line`, predefined macros, `__has_include`, `-I`/`-D` |
| **Standard Headers** | ✅ 17 headers | `gocrt.h`, `stdlib.h`, `string.h`, `stdio.h`, `ctype.h`, `time.h`, `errno.h`, `limits.h`, `stddef.h`, `stdint.h`, `inttypes.h`, `math.h`, `assert.h`, `stdalign.h`, `stdnoreturn.h`, `iso646.h`, `stdarg.h` |
| **Runtime Library** | ✅ 130+ functions | `gocrt` package: memory, strings, FILE I/O, math, conversion, process, time, ctype |
| **Types** | ✅ Full integer system | `int`, `char`, `short`, `long`, `long long`, `void`, `bool`, `unsigned`/`signed`, pointers `T*`, `void*` |
| **Type Qualifiers** | ✅ No-ops | `const`, `volatile`, `restrict` (parsed and discarded) |
| **Struct/Union** | ✅ | Full field offset tracking, `.` and `->` member access |
| **Enum** | ✅ | Named constants, auto-increment, explicit values |
| **Typedef** | ✅ | Type aliases resolved at parse time |
| **Control Flow** | ✅ | `if`/`else`, `while`, `for`, `do`/`while`, `switch`/`case`/`default`, `break`, `continue`, `goto`, labels |
| **Operators** | ✅ Full C precedence | Arithmetic, comparison, relational, logical, bitwise `&|^~`, shift `<<` `>>`, assignment (incl. compound `+=` `-=` `<<=` `>>=`), ternary `?:`, `sizeof`, subscript `[]`, member `.`/`->`, pre/post `++`/`--` |
| **Arrays** | ✅ | `int arr[10]` parsed as pointer; `arr[i]` codegen via `base + index*8` |
| **Indirect Calls** | ✅ | Function pointers via `CALL (CX)`; `bsearch`/`qsort` stubs in gocrt |
| **Variadic** | ✅ | `...` in parameter lists; `printf` available in `<stdio.h>` |
| **Cast Expressions** | ✅ | `(type)expr` with truncation/sign-extension |
| **`auto` Deduction** | ✅ | Infers `int` from integers, `char*` from strings |
| **`typeof` / `_Alignof`** | ✅ | Type inspection and alignment queries |
| **Literals** | ✅ | Integer (dec/hex), string (escape sequences), char, `true`/`false`, `nullptr` |
| **Extern** | ✅ | Declarations with `extern`; codegen maps to Go bridge functions |
| **Static Assert** | ✅ | `_Static_assert` / `static_assert` with message in diagnostics |
| **Function Specifiers** | ✅ No-ops | `inline`, `_Noreturn` (parsed and discarded) |
| **Build Mode** | ✅ | `-buildmode default\|c-static` — `c-static` capitalizes Go symbols (not a DLL) |
| **Error Messages** | ✅ | Source context with line number + caret: `foo.c:5:12` followed by source line and `^` |
| **Playground** | ✅ | `goccd` web server at `:8080` with live C→asm compilation |

## Quick Start

```bash
# Build the tools
go build -o gocc.exe ./cmd/gocc/
go build -o goccpp.exe ./cmd/goccpp/

# Write a C program
cat > hello.c << ENDC
#include <stdlib.h>

extern void print_int(int x);

int main(void) {
    int *p = malloc(100);
    if (p != NULL) {
        print_int(42);
        free(p);
    }
    return 0;
}
ENDC

# Preprocess, compile, assemble, link, run
goccpp -I include hello.c -o hello_pp.c
gocc hello_pp.c -o hello.s

cat > main.go << ENDGO
package main

import _ "goc/runtime/gocrt"

func print_int(x int64)
func gocrt_print_int(x int64) { println(x) }

func main() { main() }
func main() {}
ENDGO

go build -o hello.exe main.go hello.s
./hello.exe
# Output: 42
```

## Usage

### gocc — C Compiler

```bash
gocc input.c               # → input.s
gocc input.c -o output.s   # → output.s
gocc -buildmode c-static input.c -o output.s  # Go-exported names; still static .s, not a DLL
gocc file1.c file2.c       # concatenate → file1.s
```

### goccpp — Standalone Preprocessor

```bash
goccpp -I include input.c          # stdout
goccpp -I include -o out.c input.c # → out.c
goccpp -DDEBUG=1 input.c           # define macros
goccpp input.c | gocc              # pipe straight to compiler
```

### Full Build Pipeline

```bash
goccpp -I include source.c | gocc | go tool asm   # all at once
```

### goccd — Web Playground

```bash
goccd                              # serves on :8080
goccd -addr :9090 -open            # different port, auto-open browser
```

## Architecture

```
C source
    │
    ▼
┌─────────────────┐     ┌──────────────────────────┐
│   goccpp        │     │     gocc                  │
│  (preprocessor) │──▶  │  ┌─────────────────┐      │
│  - #include     │     │  │  LEXER (lexer.go)│      │
│  - #define      │     │  │  hand-written,   │      │
│  - #ifndef/#endif│    │  │  rune-based       │      │
│  - token subst  │     │  └──────┬──────────┘      │
└─────────────────┘     │         │ tokens            │
                        │  ┌──────▼──────────┐      │
                        │  │ PARSER (parser.go│      │
                        │  │  + ast.go)       │      │
                        │  │ recursive descent│      │
                        │  └──────┬──────────┘      │
                        │         │ AST               │
                        │  ┌──────▼───────────┐     │
                        │  │ CODEGEN (codegen.go)   │
                        │  │ Go Plan 9 assembly     │
                        │  └──────┬───────────┘     │
                        └─────────┼─────────────────┘
                                  │ .s file (Plan 9 assembly)
                                  ▼
                      ┌───────────────────────────┐
                      │   Go toolchain            │
                      │   go tool asm → .o        │
                      │   go build (links gocrt)  │
                      └────────────┬──────────────┘
                                   │ .exe
                                   ▼
                                 Output

  Runtime library:
  ┌──────────────────────────────────────────┐
  │  goc/runtime/gocrt       │
  │  malloc, free, strlen, fopen, printf...    │
  │  printf, putchar, memset, memcpy, atoi,   │
  │  exit, abs, rand, sqrt, sin, cos, pow...   │
  └──────────────────────────────────────────┘
```

## Runtime Library (`gocrt`)

Import with `import _ "goc/runtime/gocrt"` (blank import) in your Go main package.

| Category | Functions |
|----------|-----------|
| **I/O convenience** | `print_int`, `print_str`, `print_hex` |
| **Heap memory** | `malloc`, `free`, `calloc`, `realloc`, `strdup`, `strndup` |
| **Memory operations** | `memset`, `memcpy`, `memmove`, `memcmp`, `memchr` |
| **String operations** | `strlen`, `strnlen`, `strcpy`, `strncpy`, `strcat`, `strncat`, `strcmp`, `strncmp`, `strcasecmp`, `strchr`, `strrchr`, `strstr`, `strtok`, `strspn`, `strcspn`, `strpbrk`, `strerror` |
| **stdio** | `putchar`, `getchar`, `puts`, `printf`/`sprintf`/`snprintf`/`fprintf`/`sscanf`, `fopen`/`fclose`/`fread`/`fwrite`/`fgetc`/`fputc`/`fgets`/`fputs`/`ungetc`/`feof`/`ferror`/`clearerr`/`fflush`/`rewind`/`fseek`/`ftell`, `perror`, `remove`, `rename` |
| **Number conversion** | `atoi`, `atol`, `atoll`, `strtol`, `strtoul`, `strtoll`, `strtoull` |
| **Integer math** | `abs`, `labs`, `llabs`, `div`, `ldiv`, `lldiv` |
| **Math (float64)** | `sqrt`, `sin`, `cos`, `tan`, `asin`, `acos`, `atan`, `atan2`, `exp`, `log`, `log10`, `pow`, `floor`, `ceil`, `fabs`, `fmod` |
| **Random** | `rand`, `srand` |
| **ctype.h** | `isalpha`, `isdigit`, `isspace`, `isalnum`, `isupper`, `islower`, `isxdigit`, `isprint`, `isgraph`, `iscntrl`, `ispunct`, `isblank`, `toupper`, `tolower` |
| **Process / env** | `exit`, `abort`, `getenv`, `system` |
| **Time** | `time`, `localtime`, `gmtime`, `mktime`, `asctime`, `ctime` |
| **errno** | `__errno_location`, `strerror` |

### Calling Go Functions from C

Every C function that calls a Go runtime function must have a corresponding **Go wrapper function** in the same package as your `main()` function. The codegen emits `CALL ·gocrt_funcname(SB)`, so you need:

```go
func gocrt_malloc(size int64) int64
func gocrt_printf(s int64) int64
```

These forward to the actual runtime via Go's linker. Alternatively, write forwarding wrappers:

```go
func gocrt_malloc(size int64) int64 { return gocrt.Malloc(size) }
```

See `runtime/gocrt/gocrt.go` for all available functions and their signatures.

## Standard Headers

17 headers in `include/`:

| Header | Provides |
|--------|----------|
| `gocrt.h` | Master header (includes all below) |
| `stddef.h` | `size_t`, `ptrdiff_t`, `NULL` |
| `stdint.h` | `int8_t`, `uint64_t`, `intptr_t`, `INT64_C()`, limit constants |
| `inttypes.h` | `PRIdN`/`PRIuN`/`SCNdN` format macros, `imaxdiv_t` |
| `stdlib.h` | All memory, conversion, math, process functions |
| `string.h` | All string/memory functions |
| `stdio.h` | FILE I/O, `printf`/`sprintf`/`snprintf`/`fprintf`/`sscanf` |
| `math.h` | Math function externs, constants `M_PI`, `M_E` (float ABI blocked) |
| `ctype.h` | Classification and case conversion |
| `time.h` | `time_t`, `struct tm`, `time`/`localtime`/`gmtime`/`mktime`/`asctime`/`ctime` |
| `assert.h` | `assert` |
| `stdalign.h` | `alignas` / `alignof` |
| `stdnoreturn.h` | `noreturn` |
| `iso646.h` | Alternative operator macros |
| `stdarg.h` | `va_list` macros (intrinsics not implemented) |
| `errno.h` | `__errno_location()`, `errno` macro, 30+ error codes |
| `limits.h` | Type size/min/max constants |

## Calling Convention

The generated assembly uses Go's **ABI0** (stack-based) calling convention on amd64:

- All values passed as 64-bit on the stack (`MOVQ AX, 0(SP)`)
- Return value in `AX`, stored to `r+argsize(FP)`
- FP-relative addressing for arguments
- SP-relative addressing for locals and temporaries
- Frame size in TEXT directive, SP adjusted in prologue

### Generated Assembly Layout

```
TEXT ·funcname(SB), $frame-N       // N = 8 * param_count
    // Copy args from FP to local slots
    MOVQ  name+0(FP), AX
    MOVQ  AX, localOff(SP)

    ... function body ...

epilogue_funcname:
    MOVQ AX, r+argsize(FP)         // store return value
    RET
```

## Project Structure

```
goc/
├── cmd/
│   ├── gocc/
│   │   └── main.go              # C compiler CLI
│   ├── goccd/
│   │   ├── main.go              # Web playground server
│   │   └── static/
│   │       └── index.html        # Playground UI
│   └── goccpp/
│       └── main.go              # Preprocessor CLI
├── internal/
│   ├── lexer/
│   │   └── lexer.go             # C tokenizer (hand-written, rune-based)
│   ├── parser/
│   │   ├── ast.go               # AST node definitions (30+ node types)
│   │   └── parser.go            # Recursive descent parser (40+ parse methods)
│   ├── codegen/
│   │   └── codegen.go           # Go Plan 9 assembly generator
│   └── preprocessor/
│       └── preprocessor.go      # Standalone preprocessor engine
├── runtime/
│   └── gocrt/
│       ├── gocrt.go             # C runtime (heap, strings, stdio, math, …)
│       ├── gocrt_libc.go        # FILE*, extra string/ctype/time/env
│       ├── gocrt_unix.go        # Unix-specific (mmap, ioctl)
│       └── gocrt_windows.go     # Windows-specific (VirtualAlloc, DeviceIoControl)
├── include/
│   ├── gocrt.h                  # Master header
│   ├── stdint.h                 # Fixed-width integer types (C99 §7.18)
│   ├── inttypes.h               # Format macros (C99 §7.8)
│   ├── math.h                   # Math declarations (C99 §7.12)
│   ├── stdlib.h, string.h, ...  # Standard C headers
│   └── ...
├── test_gocrt/
│   ├── main.go                  # Integration test wrapper
│   ├── main_test.go             # Go test suite (assembles + runs C code)
│   └── cases/
│       ├── test_integration.c   # Main integration test
│       ├── test_buildmode.c     # -buildmode default / c-static name test
│       ├── test_extern.c        # External linkage test
│       └── test_correctness.c   # Recursion, char arrays, signedness
├── .todo/                        # Archived implementation plans
├── go.mod
├── LICENSE                       # MIT (Xyzzy Apps)
├── README.md
├── SPEC.md                       # Language, ABI, headers, runtime
└── INCOMPATIBLE.md               # ABI blockers and remaining gaps
```

## Codebase Metrics

| Metric | Value |
|--------|-------|
| Total Go LOC | ~6,900 |
| Source files | 20 `.go`, 12 `.h`, 3 `.c` |
| Test coverage | Lexer 85%, Parser 72%, Codegen 75% |
| Runtime functions | 130+ |

## Current Gaps

See [`INCOMPATIBLE.md`](./INCOMPATIBLE.md) for ABI blockers and the remaining catalog. Highlights:

| Area | Still open |
|------|------------|
| Language | Bit-fields, `_Generic`, `constexpr` eval, wide literals, `__int128`, statement expressions, `va_arg` |
| Float | Entire float ABI (blocks `%f`, hex floats, calling `math.h` from C) |
| Preprocessor | `_Pragma`, `#include_next`, `__VA_OPT__` |
| Extensions | `weak`, `constructor`/`destructor`, extended `asm`, atomics builtins |
| Codegen | Constant folding, `aligned(N)` in `GLOBL`, amd64-only |
| Tests / tooling | No `goccd` tests, no CI, sparse negative parse tests |

## Getting Started for Contributors

```bash
# Build from this repo
cd goc
go build -o gocc.exe ./cmd/gocc/
go build -o goccpp.exe ./cmd/goccpp/
go build -o goccd.exe ./cmd/goccd/

# Run unit tests (lexer, parser, codegen)
go test -v -cover ./internal/...

# Run integration tests (compile C → asm → link → run)
cd test_gocrt
go test -v -timeout 120s
```

## Similar Projects

- [gorse-io/goat](https://github.com/gorse-io/goat) — C to Go assembly transpiler
- [MKAbdElrahman/cingo](https://github.com/MKAbdElrahman/cingo) — minimal C compiler in Go
- [goccy/wasm2go](https://github.com/goccy/wasm2go) — WebAssembly to Go + Plan 9 assembly
- [tinycc](https://repo.or.cz/tinycc.git) — Tiny C compiler (the original inspiration)

## License

MIT
