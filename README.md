[![Built with Grok](https://img.shields.io/badge/Built_with-Grok-000000?style=flat&logo=xai&logoColor=white)](https://grok.com)

# gocc — C Compiler for the Go Toolchain & Native x86-64

A self-contained, production-ready C compiler written in pure Go supporting a broad subset of C23 & GNU C with **two full-featured backends**:

1. **Go Toolchain Backend (`--go`)** — compiles C to Go Plan 9 **amd64 & arm64** ABI0 assembly paired with the race-safe `goc/runtime/gocrt` C runtime and automatic Go bridge generation. Build standalone static cross-platform executables in one command (`gocc --go app.c -o app.exe`, `gocc --go -target linux app.c -o app`, or **`gocc -target android app.c -o app_android`** for zero-NDK static Android ARM64 binaries!), or emit reusable Go packages (`-emit-go-pkg`) to statically link C libraries directly via `CGO_ENABLED=0 go build`.
2. **Native x86-64 Backend (default)** — compiles C through the built-in preprocessor, lexer, parser, constant folder, native x86-64 code generator (Windows x64 / SysV AMD64 ABI), built-in x86-64 assembler (`asmx64`), built-in Unix `.a` static archiver (`internal/ar`, `gocc -ar rcs`), and built-in PE32+ (`pewrite`) & static Linux ELF64 (`elfwrite`) linkers with **zero external toolchain dependencies** (including `-static` pure-C syscall/kernel32 CRTs).

Also includes a standalone preprocessor (`goccpp`), 29 standard headers (`include/`), minimal native Win32/graphics runtimes (`runtime/crt.c`, `runtime/miniray.c`), and an HTTP web playground (`goccd`).

Language, ABI, headers, and runtime contracts: [`SPEC.md`](./SPEC.md). Remaining hard boundaries: [`INCOMPATIBLE.md`](./INCOMPATIBLE.md).

```
  Go Toolchain mode (--go):
  C source ──▶ goccpp ──▶ lex/parse/fold ──▶ Plan 9 asm (.s) + Go bridge ──▶ go build (+ gocrt)

  Native mode (default):
  C source ──▶ goccpp ──▶ lex/parse/fold ──▶ native x86-64 ──▶ asmx64 (.o) ──▶ pewrite (.exe) / elfwrite (ELF64)
```

## Feature Overview

| Area | Status | Details |
|------|--------|---------|
| **Preprocessor** | ✅ `goccpp` + built-in | `#include`, `#include_next`, object/function/variadic `#define`, `#`/`##`, `__VA_OPT__`, `#if`/`#elif`/`#ifdef`/`#ifndef`/`#else`/`#endif` (incl. `?:` and char literals), `#undef`, `#pragma once`, `_Pragma(...)`, `#error`/`#warning`, `#line`, multi-line macro calls & comments, `__FILE_NAME__`, `__BASE_FILE__`, `__has_include`/`__has_attribute`/`__has_builtin`, `-I`/`-D` |
| **Standard Headers** | ✅ 29 headers | `gocrt.h`, `stdlib.h`, `string.h`, `stdio.h`, `ctype.h`, `time.h`, `errno.h`, `limits.h`, `stddef.h`, `stdint.h`, `inttypes.h`, `math.h`, `float.h`, `stdbool.h`, `assert.h`, `stdalign.h`, `stdnoreturn.h`, `iso646.h`, `stdarg.h`, `setjmp.h`, `signal.h`, `wchar.h`, `uchar.h`, `complex.h`, `stdbit.h`, `stdckdint.h`, `fenv.h`, `locale.h`, `miniray.h` |
| **Go Toolchain Backend** | ✅ `--go` (`amd64` + `arm64`) | One-command `gocc --go app.c -o app.exe`, cross-compile to **`android/arm64`**, `linux/amd64`, `linux/arm64`, `darwin/arm64`, `windows/arm64` with zero NDK, reusable static Go packages (`-emit-go-pkg`), pure-Go (`CGO_ENABLED=0`) dynamic Windows DLL FFI (`-l <dll>`) + automatic `syscall.NewCallback` Win64 callbacks (Win32 `WndProc`/GDI, libcurl, SQLite, Lua, GLFW, SDL2, raylib/miniray, nghttp3), Plan 9 ABI0 with `FUNCDATA` stackmaps + `gocrt.WarmStack()`, full `float`/`double` + `<math.h>`, variadic `printf`/`sprintf`/`snprintf`/`fprintf`/`vprintf`/`vsnprintf`/`sscanf`/`fscanf`, real `qsort`/`bsearch` callbacks (`call_amd64.s` + `call_arm64.s`), `va_start`/`va_arg`, `sret` structs, VLAs, `__int128`, `_Complex`, GNU `({ ... })`, hardware atomics (x86 `LOCK` / ARMv8 `LDAXR`/`STLXR`), `constructor`/`weak`, 160+ `gocrt` runtime functions |
| **Native Backend & Static Linking** | ✅ Default | Windows x64 & SysV AMD64 ABI, Win64 callback-safe callee-saved register preservation, full `float`/`double` SSE2, dynamic stack VLAs, `va_start`/`va_arg`/`va_copy`, `sret` >8B struct pass/return, `__int128`, `_Complex`, GNU `({ ... })`, hardware `LOCK` atomics, `constructor`/`weak`, per-TU `static` symbol scoping, built-in `asmx64` assembler, built-in Unix `.a` archiver (`gocc -ar rcs`) with selective member resolution, `-static` pure-C CRTs (`linux_crt.c` syscalls / `crt.c` kernel32-only), PE32+ (`pewrite`) and ELF64 (`elfwrite`) linkers |
| **Types** | ✅ | `int`, `char`, `short`, `long`, `long long`, `__int128`, `unsigned __int128`, `float`, `double`, `float _Complex`, `double _Complex`, `void`, `bool`/`_Bool`, `unsigned`/`signed`, pointers `T*`, `void*`, fixed arrays, VLAs, `_BitInt(N)` (N ≤ 64), wide strings `L""`/`u""`/`U""`/`u8""` |
| **Struct / Union / Enum** | ✅ | Field alignment & padding, `__attribute__((packed\|aligned))`, comma-separated fields, packed bit-fields, `> 8`-byte struct pass/copy/return (`sret`), C23 fixed-underlying-type enums (`enum E : unsigned char`), `typedef` |
| **Control Flow** | ✅ | `if`/`else`, `while`, `for` (block-scoped init), `do`/`while`, `switch`/`case`/`default` (single-eval, fallthrough, `break`), `break`, `continue`, `goto`, function-scoped labels |
| **Operators & Builtins** | ✅ | Full C precedence, constant folding, signed/unsigned `/` `%`, signed/unsigned comparisons & shifts, short-circuit `&&`/`||`, bitwise `&\|^~`, single-eval compound assignments (`+=`..`>>=`), pointer arithmetic (`p+n`, `p2-p1`), ternary `?:`, `sizeof` (incl. runtime VLA), `_Alignof`, compound literals `(T){...}`, `_Generic`, `__builtin_constant_p`, `__builtin_popcount`/`ctz`/`clz`/`ffs`/`bswap*`/`*_overflow`, hardware `LOCK` `__sync_*`/`__atomic_*` |
| **Diagnostics** | ✅ | Semantic analysis (`internal/sema`): scope resolution, redeclarations, control-flow and type checks, warnings; include-aware error locations; `-g` DWARF debug info for native output |
| **Playground** | ✅ `goccd` | Web UI at `:8080` with Go Plan 9 & Native x86-64 target selector, sandboxed preprocessing, request limits, and graceful shutdown |

## Quick Start

### 1. Build the tools

```bash
go build -o gocc.exe ./cmd/gocc/
go build -o goccpp.exe ./cmd/goccpp/
go build -o goccd.exe ./cmd/goccd/
```

(On Linux/macOS omit `.exe`.)

### 2. Compile and run a C program using the Go toolchain (`--go`)

```c
// hello.c
#include <stdio.h>
#include <stdlib.h>
#include <math.h>

int cmp(const void *a, const void *b) {
    return *(const int *)a - *(const int *)b;
}

int main(int argc, char **argv) {
    int a[4] = { 40, 10, 30, 20 };
    qsort(a, 4, sizeof(int), cmp);
    printf("sorted=%d,%d sqrt(81)=%.1f argc=%d\n", a[0], a[3], sqrt(81.0), argc);
    return 0;
}
```

```bash
# One-command build using Go toolchain + gocrt:
./gocc.exe --go hello.c -o hello.exe
./hello.exe
# Output: sorted=10,40 sqrt(81)=9.0 argc=1

# Cross-compile C to a standalone Linux amd64 binary directly from Windows:
./gocc.exe --go -target linux hello.c -o hello_linux
```

Or emit `.s` + Go bridge to embed inside your own Go package:

```bash
./gocc.exe --go -emit-go-bridge bridge.go -pkg mypkg hello.c -o hello_amd64.s
```

### 3. Compile and run with the zero-dependency Native x86-64 backend

```bash
./gocc.exe hello.c -o hello_native.exe
./hello_native.exe

# Separate compilation with relocatable .o objects:
./gocc.exe -c math_helpers.c -o math_helpers.o
./gocc.exe -c main.c -o main.o
./gocc.exe main.o math_helpers.o -o app.exe

# Static Linux ELF64 executable (built-in elfwrite linker):
./gocc.exe -target linux pure.c -o pure_linux
```

## CLI Usage

### `gocc` — C Compiler

```bash
gocc --go app.c -o app.exe                   # compile & link via Go toolchain + gocrt
gocc --go -target linux app.c -o app         # cross-compile C to Linux amd64 ELF
gocc -target android app.c -o app_android    # cross-compile C to static Android ARM64 (zero NDK!)
gocc -target linux -arch arm64 app.c -o app  # cross-compile C to Linux ARM64 (or darwin/windows arm64)
gocc --go -emit-go-pkg ./clib -pkg clib a.c  # emit reusable static Go library package
gocc --go -emit-go-bridge b.go a.c -o a.s    # emit Plan 9 assembly + Go bridge
gocc input.c -o app.exe                      # native x86-64 executable (Windows PE32+)
gocc -static input.c -o app.exe              # zero-msvcrt Windows PE (kernel32-only)
gocc -target linux -static input.c -o app    # zero-glibc static Linux x86-64 ELF64
gocc -c a.c -o a.o && gocc -ar rcs lib.a a.o # build Unix static .a archive
gocc main.c lib.a -o app.exe                 # selective static archive linking
gocc -subsystem gui game.c -o game.exe       # Windows GUI subsystem
goccpp -I include a.c | gocc --go -o -       # pipe preprocessed C from stdin
```

### `goccpp` — Standalone Preprocessor

```bash
goccpp -I include input.c               # stdout
goccpp -I include -o out.i input.c      # write to file
goccpp -DDEBUG=1 input.c                # define macro
```

### `goccd` — Web Playground

```bash
goccd                                   # serves on :8080
goccd -addr :9090 -open                 # custom port, auto-open browser
```

## Project Structure

```
goc/
├── cmd/
│   ├── gocc/            # C compiler CLI (--go Go-toolchain + native) & tests
│   ├── goccd/           # Web playground server & tests
│   └── goccpp/          # Standalone preprocessor CLI & tests
├── internal/
│   ├── ar/              # Standard Unix static archive (.a) reader/writer
│   ├── lexer/           # Hand-written C tokenizer (wide strings, imag, __int128, C23)
│   ├── preprocessor/    # C preprocessor engine
│   ├── parser/          # Recursive descent parser, typed AST, constant folder (fold.go) & TU scoping (tu.go)
│   ├── sema/            # Semantic analysis: scopes, type checks, control-flow checks
│   ├── codegen/         # Go Plan 9 amd64 & arm64 (codegen.go, arm64_gen.go, gowrap.go) & Native x86-64 (native.go)
│   ├── optimize/        # Peephole optimizer: value numbering, DSE, register coalescing
│   ├── dwarf/           # DWARF v4 encoder (.debug_info/.debug_abbrev/.debug_line)
│   ├── bundle/          # Embedded gocrt sources + standard headers for self-contained --go builds
│   ├── asmx64/          # Built-in x86-64 AT&T assembler & selective .o/.a linker
│   ├── pewrite/         # Built-in Windows PE32+ executable linker (with constructor dispatch)
│   └── elfwrite/        # Built-in static Linux x86-64 ELF64 executable linker
├── runtime/
│   ├── crt.c            # Kernel32-only static Windows CRT (-static)
│   ├── linux_crt.c      # Direct-syscall static Linux x86-64 CRT (-static)
│   ├── win_compat.c     # On-demand C99 snprintf/vsnprintf shim for legacy msvcrt.dll
│   ├── miniray.c        # Minimal Win32 GDI graphics runtime
│   └── gocrt/           # Go C runtime library (150+ functions + call_amd64.s + call_arm64.s)
├── include/             # 29 standard C99/C11/C23 & runtime headers
├── tests/               # Comprehensive conformance, library, Win32, static-link & ARM64 test suite
│   ├── harness/         # Shared differential runner (--go vs native vs gcc), LLVM-style lit runner, fetch CLI
│   ├── std/             # C99/C11/C23 language conformance & lit diagnostic tests
│   ├── libc/            # Standard library conformance tests (stdio, stdlib, string, math, ctype, time, wchar)
│   ├── compat/          # Standard compiler suite runners (c-testsuite, TCC tests2, GCC c-torture, LLVM, musl)
│   ├── vendor/          # Curated offline subsets: BearSSL (MIT), c-testsuite, TCC tests2, GCC c-torture, LLVM
│   ├── staticlink/      # Multi-TU static scoping, .a selective archiving, -emit-go-pkg, -static CRT tests
│   ├── win32ui/         # Headless Win32 WndProc callback & GDI DIB pixel readback tests
│   ├── libs/            # Real-world C library tests (BearSSL, Mbed TLS, libcurl, SQLite, raylib, SDL2, GLFW, Lua, nghttp3, miniaudio, tbox)
│   ├── bench/           # Backend code-quality benchmarks (go test -bench)
│   └── arm64/           # Cross-platform Android/Linux/macOS/Windows ARM64 & BearSSL Android build tests
├── test_gocrt/          # End-to-end Go toolchain compile + link + execute test suite
├── .github/workflows/   # CI workflow (Windows + Linux) & manual full-compat workflow
├── TODO.md              # Remaining production-readiness work
├── SPEC.md              # Language, ABI, headers, and runtime specification
└── INCOMPATIBLE.md      # Remaining hard boundaries
```

## Development & Verification

```bash
# Static analysis (Windows & Linux)
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./...

# Full test suite with race detector (includes Go-toolchain & Native PE E2E execution tests)
go test -race -count=1 ./...

# Fuzz the front end (seed corpora also run during go test)
go test -fuzz=FuzzLexer ./internal/lexer
go test -fuzz=FuzzPreprocessor ./internal/preprocessor
go test -fuzz=FuzzParser ./internal/parser

# Backend code-quality benchmarks
go test -bench . -benchtime 3x ./tests/bench
```

## License

MIT — Copyright (c) 2026 Xyzzy Apps.
