# Remaining incompatibilities and hard boundaries

Implemented features are specified in [`SPEC.md`](./SPEC.md). Most language, ABI, and runtime items that previously blocked production C compilation on the Go toolchain (`--go`) and Native x86-64 backends are now implemented and verified end-to-end (including `float`/`double` + `<math.h>`, `printf`/`fscanf` floats, real `qsort`/`bsearch`, deep recursion with Go stack growth, `va_start`/`va_arg`, `> 8`-byte struct `sret` returns, VLAs, `__int128`, `_Complex`, GNU `({ ... })`, wide strings, hardware `LOCK` atomics, `__attribute__((constructor))`/`weak`, constant folding, C23 headers, and Linux ELF64 linking).

This document lists only the remaining genuine hard boundaries, unimplemented niche features, and intentional deviations.

---

## 1. Go runtime / Plan 9 (`--go`) hard boundaries

| Feature | Why blocked in `--go` | Native status |
|---------|----------------------|---------------|
| `setjmp` / `longjmp`, POSIX signals | Conflicts with Go's goroutine stack copier and runtime signal handler. | Headers declared (`setjmp.h`, `signal.h`); runtime stubs not linked. |
| `_Thread_local` / `__thread` | Rejected with a compile error (`_Thread_local is not supported`): Go goroutines migrate across OS threads and OS TLS is owned by the Go runtime. | Rejected with a compile error as well. |
| Custom ELF/COFF sections (`section("...")`) | The Go linker controls section layout. | Not implemented. |
| Holding pointers to stack locals across stack growth | `FUNCDATA` stackmaps mark C frames as `no_pointers_stackmap` and `gocrt.WarmStack()` pre-grows goroutine stacks to ≥128 KB before entering C `main`, so normal stack-buffer calls (`sprintf`, `sscanf`, `fgets`) and deep recursion are safe; however, Go's stack copier will not rewrite raw C pointers pointing into an old stack frame if a very deep stack-growing call occurs while holding `&local`. Heap pointers (`malloc`) are pinned and always safe. | Not applicable (native OS stack never relocates). |

---

## 2. Remaining unimplemented features

| Item | Notes |
|------|-------|
| Extended inline `asm` operands / clobbers | Basic `asm("mnemonic")` is supported; GCC extended `asm("..." : outputs : inputs : clobbers)` constraints are parsed and skipped. |
| SIMD vector types & `__float128` | Scalar SSE2 `float`/`double`/`_Complex` are implemented; `__attribute__((vector_size(...)))`, intrinsics (`<immintrin.h>`), and 128-bit IEEE quad floats are not implemented. |
| `_BitInt(N)` for `N > 64` | Supported up to 64 bits (use `__int128` / `unsigned __int128` for 128-bit integers). |
| `__attribute__((destructor))` / `naked` | `constructor` and `weak` are implemented; `destructor` is parsed into the AST without an exit hook, and `naked` is not implemented. |
| Optimizing IR / register allocator | A peephole optimizer (`internal/optimize`) does local value numbering, load forwarding/rematerialization, dead store elimination, and local register copy coalescing. There is still no SSA IR or global register allocator; stack temporaries are not promoted to registers across blocks. |
| `long double` | Rejected with a compile error (`long double is not supported`). Only 32/64-bit IEEE `float`/`double` arithmetic is implemented; use `double`. |
| Continuous fuzzing | Fuzz targets exist for the lexer, preprocessor, and parser, but they are only run as seed corpora by `go test` unless `go test -fuzz` is invoked on a machine with enough disk space. |
| Dynamic ELF64 / Mach-O native linking | Built-in `pewrite` emits Windows PE32+ executables with DLL imports, and built-in `elfwrite` emits static Linux x86-64 ELF64 executables (`gocc -target linux -static` with bundled `linux_crt.c` syscalls). For full libc-backed Linux, Android, macOS, or ARM64 binaries, use `gocc --go -target <os> -arch <amd64|arm64> app.c -o app`. |
| Architectures other than amd64 / arm64 | Go Plan 9 backend (`--go`) supports both **`amd64`** and **`arm64`** (`android/arm64`, `linux/arm64`, `darwin/arm64`, `windows/arm64`); built-in native assembler/linkers (`asmx64`, `pewrite`, `elfwrite`) target `amd64` (`x86-64`) only. |
| Remaining C11/C23 headers | `<threads.h>`, `<tgmath.h>`, `<wctype.h>` are not yet provided (29 standard headers are bundled in `include/`). |

---

## 3. Intentional deviations from strict C23

| Topic | Actual behavior |
|-------|-----------------|
| `long` size | Always 8 bytes (LP64), even on Windows (use `int` / `int32_t` for 32-bit Win32 types). |
| Type qualifiers (`const`/`volatile`/`restrict`) | Parsed and discarded; no const-correctness error enforcement. |
| `switch` | Compare-and-branch dispatch chain (single condition evaluation, C fallthrough, `break`), not an indirect jump table. |
| `gocrt` `div`/`ldiv` | Return pointer to static struct rather than struct by value. |
| `gocrt` `localtime`/`gmtime`/`strtok` | Use static internal buffers (non-reentrant, like classic C). |
