# gocc language and implementation specification

This document specifies what **gocc** (C → Go Plan 9 assembly + Go toolchain and Native x86-64), **goccpp** (preprocessor), **gocrt** (Go runtime), **asmx64** (built-in x86-64 assembler), **pewrite** (built-in PE32+ linker), **elfwrite** (built-in static Linux ELF64 linker), and **goccd** (playground) implement.

Target: a **production subset of C23 & GNU C** on **amd64**, supporting both the **Go toolchain backend** (`--go`, Plan 9 ABI0 + `gocrt` + `go build`) and the **Native x86-64 backend** (default: Windows x64 / SysV AMD64 ABI with built-in PE32+ and static Linux ELF64 linkers). Remaining hard boundaries are listed in [`INCOMPATIBLE.md`](./INCOMPATIBLE.md).

Copyright 2026 Xyzzy Apps. Licensed under the MIT License (see `LICENSE`).

---

## 1. Tools

| Binary | Package | Role |
|--------|---------|------|
| `gocc` | `cmd/gocc` | Preprocess → lex → parse → fold → codegen (`--go` Go Plan 9 `.s` / one-command `go build`, or Native x86-64 + `asmx64` + `pewrite`/`elfwrite`). |
| `goccpp` | `cmd/goccpp` | Standalone preprocessor. Writes preprocessed C (stdout or `-o`). |
| `goccd` | `cmd/goccd` | HTTP playground (`POST /compile`, embedded UI) supporting both `go` and `native` targets. Default `:8080`. |

Go module path: `goc` (`go.mod`). Runtime import for `--go` mode: `goc/runtime/gocrt`.

### 1.1 `gocc` CLI

```
gocc [--go] [flags] <input.c|input.i|input.s|input.o|->... [-o <output>]
```

| Flag | Meaning |
|------|---------|
| `--go` | Use Go Plan 9 ABI0 backend + `gocrt`. Emits `.s` when `-S`, `-o -`, or `-o *.s` is given; otherwise generates a Go bridge and runs `go build` to produce a standalone executable. |
| `-emit-go-bridge file` | Write the generated Go wrapper/entry bridge file alongside `--go` `.s` output. |
| `-pkg name` | Go package name for `-emit-go-bridge` (default `main`). |
| `-target windows\|linux` | Target OS for native linking (`pewrite` vs `elfwrite`) or Go cross-compilation (`--go -target linux`). |
| `-S` | Emit assembly (`.s`) and stop. |
| `-c` | Compile & assemble into a relocatable `asmx64` object (`.o`) and stop. |
| `-o path` | Output path (`-` for stdout). |
| `-I dir` | Add include search directory. |
| `-D name[=val]` | Predefine object-like macro. |
| `-buildmode default\|c-static` | Symbol export naming in `--go` mode. |
| `-subsystem console\|gui` / `-mwindows` / `-mconsole` | Override Windows PE subsystem (auto-detected from user imports otherwise). |
| `-l lib` | Link external DLL (native Windows PE only). |
| `-v`, `--version` | Print version and target info. |

---

## 2. Preprocessor, Lexer, Parser & Constant Folder

- **Preprocessor (`internal/preprocessor`)**: `#include`, `#include_next`, object/function/variadic `#define`, `#`/`##`, C23 `__VA_OPT__`, multi-line comments & macro invocations, `#if`/`#elif`/`#ifdef`/`#ifndef`/`#else`/`#endif` (including `?:` and char constants), `__has_include`, `__has_attribute`, `__has_builtin`, `#pragma once`, `_Pragma(...)`, `#error`/`#warning`/`#line`, `__FILE__`, `__FILE_NAME__`, `__BASE_FILE__`, `__LINE__`, `__DATE__`, `__TIME__`, `__COUNTER__`, `__GOC_GO__`/`__GOC_NATIVE__`, and `RestrictIncludes` sandboxing.
- **Lexer (`internal/lexer`)**: decimal/hex/binary integers (`u`/`U`/`l`/`L`), decimal & hex floats (`f`/`F`/`l`/`L`), imaginary literals (`1.0i`), full C & octal/hex escapes, UTF-8/UTF-16/UTF-32 string & char literals (`"..."`, `u8"..."`, `L"..."`, `u"..."`, `U"..."`), adjacent prefixed string concatenation, `__int128`/`__uint128_t`, `_Complex`/`__real__`/`__imag__`, C23 keywords.
- **Parser & Folder (`internal/parser`)**:
  - Types: `void`, `bool`/`_Bool`, `char`/`signed char`/`unsigned char`, `short`, `int`, `long`, `long long`, `__int128`/`unsigned __int128`, `float`, `double`, `long double`, `float _Complex`, `double _Complex`, pointers, fixed arrays, VLAs (`ArrayLenExpr`), function pointers, `struct`, `union`, C23 typed enums (`enum E : T`), `typedef`, `_BitInt(N)` (N ≤ 64).
  - Attributes & Extensions: `__attribute__((packed|aligned|alias|constructor|destructor|weak))`, GNU statement expressions `({ ... })`, `va_arg` (`VaArgExpr`), compound literals `(T){...}`, designated initializers (`.field`, `[idx]`), packed bit-fields, `_Generic`, `auto`, `typeof`/`typeof_unqual`, `_Static_assert`.
  - Constant folding (`FoldProgram` / `FoldExpr`): folds constant scalar arithmetic/bitwise/shift/comparison/logical/ternary/cast expressions and resolves `__builtin_constant_p(expr)` at compile time.

---

## 3. Go Plan 9 Backend (`--go`, `internal/codegen/codegen.go`, `codegen_ext.go`, `gowrap.go`, `runtime/gocrt`)

- **ABI0 & Go Stack Growth**:
  - Emits `#include "textflag.h"`, 64-bit ABI0 stack slots for scalars/pointers/`float64`, and `FUNCDATA $0/$1` (`·__goc_noptr(SB)` with `DUPOK|RODATA|NOPTR`) so recursive C functions safely grow the Go goroutine stack without `missing stackmap` crashes.
  - Properly reads Go ABI0 return values from `retOff(SP)` after `CALL` into `AX`/`X0`/`DX:AX`/`X0:X1`.
- **Full Language Feature Parity**:
  - Full SSE2 `float` / `double` arithmetic, NaN-exact `UCOMISD` comparisons, casts, and `<math.h>` calls.
  - Variadic `gocrt` bridges (`PrintfV`/`SprintfV`/`SnprintfV`/`FprintfV`/`SscanfV`/`FscanfV`/`ScanfV`) supporting unlimited arguments + full float `%f/%F/%e/%E/%g/%G/%a/%A` formatting/scanning and flags/width/precision/`*`.
  - Real `qsort` & `bsearch` invoking C comparator function pointers via `runtime/gocrt/call_amd64.s`.
  - User-defined variadic functions (`va_start`/`va_arg`/`va_copy`/`va_end`), `sret` returning & passing `> 8`-byte structs by value, Go-stack-safe VLAs with runtime `sizeof` and automatic scope-exit cleanup, `__int128`, `_Complex`, GNU `({ ... })`, `_Generic`, bit-fields, lexical scoping, `static` locals, wide strings, hardware `LOCK` atomics (`LOCK XADD`, `LOCK CMPXCHG`, `XCHG`, `MFENCE`), GCC bit/overflow builtins, `__attribute__((constructor))` (`·__gocc_ctors`), `__attribute__((weak))`, and rich global `DATA`/`GLOBL` initializers.
- **Go Bridge (`gowrap.go`)**: automatically wires only the `gocrt_*` wrappers referenced by the program, invokes `__gocc_ctors()`, pins & forwards `os.Args` as C `argc`/`argv`, calls C `main`, and exits with C `main`'s return code.

---

## 4. Native x86-64 Backend (`internal/codegen/native.go`, `native_ext.go`, `internal/asmx64`, `internal/pewrite`, `internal/elfwrite`)

- **Windows x64 & SysV AMD64 ABIs**: 16-byte-aligned 2-pass stack frames, no red-zone reliance, Win64 positional regs + 32-byte shadow space + variadic float GP mirroring + 5th+ stack params; SysV GP/XMM regs.
- **Full Feature Set**: SSE2 `float`/`double`, dynamic stack-allocated VLAs (`subq %rax, %rsp` preserving aligned call area + scope-exit `%rsp` restore + runtime `sizeof`), Win64 variadic shadow-space spilling for `va_start`/`va_arg`/`va_copy`, `sret` returning & passing `> 8`-byte structs, `__int128`, `_Complex`, GNU `({ ... })`, packed bit-fields, hardware `LOCK` atomics, GCC bit/overflow builtins, wide strings, `.weak` & `.ctor` directives.
- **Built-in Assembler & Linkers**:
  - `asmx64`: assembles AT&T x86-64 integer, SSE2, and `lock` atomic instructions, supports `.o` serialization (`Encode`/`Decode`) and multi-object merging (`Merge`) with weak-vs-strong symbol resolution and `.ctor` aggregation.
  - `pewrite`: links deterministic Windows PE32+ executables with `.text` (running all `.ctor` constructors before `main`), `.rdata` (contiguous IAT/ILT/Import Directory for `kernel32.dll`, `user32.dll`, `gdi32.dll`, `msvcrt.dll`, and `-l` DLLs), `.data`, and `.bss`.
  - `elfwrite`: links deterministic static Linux x86-64 ELF64 executables (`PT_LOAD` RX + RW segments, `_start` passing Linux `argc`/`argv`, running `.ctor` constructors before `main`, and exiting via `syscall` `SYS_exit`).

---

## 5. Standard Headers (`include/`)

29 headers: `gocrt.h`, `stddef.h`, `stdint.h`, `inttypes.h`, `stdlib.h`, `string.h`, `stdio.h`, `ctype.h`, `time.h`, `errno.h`, `limits.h`, `math.h`, `float.h`, `stdbool.h`, `assert.h`, `stdalign.h`, `stdnoreturn.h`, `iso646.h`, `stdarg.h`, `setjmp.h`, `signal.h`, `wchar.h`, `uchar.h`, `complex.h`, `stdbit.h`, `stdckdint.h`, `fenv.h`, `locale.h`, `miniray.h`.

---

## 6. Verification

All 12 packages (`cmd/gocc`, `cmd/goccpp`, `cmd/goccd`, `internal/lexer`, `internal/preprocessor`, `internal/parser`, `internal/codegen`, `internal/asmx64`, `internal/pewrite`, `internal/elfwrite`, `runtime/gocrt`, `test_gocrt`) are verified with `go vet ./...`, Linux cross-compilation (`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./... && go build ./...`), and `go test -race -count=1 ./...`.
