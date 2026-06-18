# Incompatibilities and remaining gaps

What **gocc implements** is specified in [`SPEC.md`](./SPEC.md). This file lists:

1. **ABI / runtime blockers** — cannot be implemented correctly on Go Plan 9 + goroutines.
2. **Remaining language and library gaps** — feasible but not done.
3. **GCC/Clang extensions** — compatibility notes (updated to match the code).

Do not treat historical “DONE” catalog rows as open work. Implemented items live in SPEC.md only.

---

## 1. ABI / runtime blockers

These conflict with Go’s Plan 9 assembler, ABI0 on amd64, or the goroutine model.

### 1. Floating-point types (`float`, `double`, `long double`)

**C23:** §6.2.5 p10.

Go ABI0 passes floats in XMM registers (`X0`… in Plan 9). gocc uses a stack integer ABI (`MOVQ`, `AX`/`CX`/`DX`). Supporting floats needs a full calling-convention split (integer vs XMM, `MOVSD`/`MOVSS`, float returns in `X0`).

**Consequence:** hex float literals, `<float.h>` / `<fenv.h>`, `printf` `%e`/`%f`/`%g`, and calling `math.h` functions from generated C are blocked. Go `gocrt` still contains float64 helpers for a future ABI.

### 2. Complex types (`_Complex`, `_Imaginary`)

Depends on floating-point (blocker 1).

### 3. Thread-local storage (`_Thread_local`, `thread_local`, `__thread`)

Go schedules goroutines on OS threads; C TLS is OS-thread storage. No `TLS` register available to user assembly in this model.

### 4. Atomic types (`_Atomic`) and the C memory model

Plan 9 can emit `LOCK` prefixes, but a full C11/C23 memory model (acquire/release/consume, `atomic_thread_fence`) is out of scope. `__sync_*` / `__atomic_*` builtins are also unimplemented (they would be a *subset* with sequential consistency, not this blocker).

### 5. Variable-length arrays (VLA)

Runtime `SUBQ SP` trips Go SPWRITE / stack maps. `sizeof` on a VLA type is likewise unsupported. (Fixed-size arrays as pointers are supported; see SPEC.)

### 6. `_BitInt(N)` for `N > 64`

Needs multi-word arithmetic. `N ≤ 64` is theoretically compatible but not implemented (keyword only).

### 7. `restrict`

Optimization hint. gocc has no optimizer; the keyword is parsed and ignored (valid for a non-optimizing compiler).

### 8. `setjmp` / `longjmp`, signals, OpenMP

`longjmp` across Go frames and C signal handlers are incompatible with the Go runtime. OpenMP/OpenACC need OS threads, not goroutines.

### 9. Other hard no’s

| Feature | Reason |
|---------|--------|
| `__float128` / `__ibm128` | No Go+C FP128 ABI |
| Vector / SIMD attributes, NEON, SVE | No Plan 9 SIMD directives (raw `BYTE` only) |
| `__attribute__((interrupt))` | No user-space interrupt ABI in Go |
| `__attribute__((target(...)))` | No multi-target codegen |
| Address-space `__seg_fs` / `__seg_gs` | Segment registers owned by Go |
| `__builtin_return_address` / `__builtin_frame_address` | Cannot walk the Go stack reliably |
| Custom ELF sections (`section("name")`) | Plan 9 has no `.section`; Go toolchain owns sections |
| `patchable_function_entry` | Same |

---

## 2. Remaining implementation gaps

Feasible on this backend unless marked otherwise.

### 2.1 Preprocessor

| Item | Notes |
|------|--------|
| `_Pragma()` | Operator form of `#pragma` |
| `#include_next` / `__has_include_next` | GCC include-path walk |
| `__VA_OPT__` | C23 variadic macro qualifier |
| Other `#pragma` | Only `once` is implemented |

### 2.2 Language

| Item | Notes |
|------|--------|
| Wide / UTF literals `L` `u` `U` `u8` | Lexer gap; no `wchar_t` runtime |
| Bit-fields `int x : 4` | Not parsed |
| `_Generic` | Keyword only |
| `constexpr` evaluation | Keyword is a no-op |
| Enum underlying type `enum E : T` | C23 |
| `_BitInt(N)` for N ≤ 64 | Keyword only |
| `alignas` / `_Alignas` on variables | Parsed on structs; not applied to locals/globals in codegen |
| `__attribute__((aligned(N)))` codegen | Stored on `TypeSpec.Align`; `GLOBL` still `$8` |
| Statement expressions `({ … })` | GNU C |
| `__int128` | Two 64-bit slots + carry |
| Extended `asm` operands / clobbers | Basic `asm("…")` only |
| `va_start` / `va_arg` / `va_end` | `stdarg.h` is a skeleton; no `__builtin_va_*` codegen |
| Adjacent string concatenation (if any remaining cases) | Prefer relying on the preprocessor |

### 2.3 Headers not provided

`float.h`, `uchar.h`, `fenv.h` (float-blocked), `locale.h`, `setjmp.h`, `signal.h` (runtime-blocked), plus C23 extras (`stdbit.h`, `stdckdint.h`, `tgmath.h`, `threads.h`, `complex.h`, `wchar.h`, `wctype.h`).

### 2.4 Library functions

| Item | Notes |
|------|--------|
| `fscanf` | `sscanf` / `fprintf` exist |
| `printf` `%e` `%f` `%g` | Blocked by float ABI |
| `gets` | Intentionally omitted |
| `bsearch` / `qsort` | Stubs in gocrt |
| Math from C | Functions exist in Go; codegen cannot pass `float64` |

### 2.5 Codegen / quality

| Item | Notes |
|------|--------|
| Constant folding | `2+3` at runtime |
| Optimizer | None |
| Recursion | Mitigated (no `NOSPLIT`, extra call area); deep recursion still depends on Go stack growth |
| Parameters | Always 8-byte ABI0 slots (locals *are* sized) |
| amd64 only | No arm64 / ILP32 / `-target` |
| Tests | No `goccd` tests, sparse negative parse tests, no CI, no stress tests |
| Tooling | No LSP, formatter, or warning pass |

---

## 3. GCC/Clang extensions — status vs SPEC

### Implemented

| Extension | Behavior |
|-----------|----------|
| `__extension__` | Parsed, no-op |
| `__attribute__((packed))` | Struct field offsets without padding |
| `__attribute__((alias("target")))` | `JMP` stub |
| `__attribute__((aligned(N)))` | Parsed; codegen alignment pending |
| Basic `asm` / `__asm__` | Statement with a string; Intel→Plan 9 mnemonic translation where implemented |
| `__builtin_memcpy` / `memset` / `memmove` / `memcmp` / `strlen` / string and abs/exit/abort/puts | Mapped to `·gocrt_*` |
| `#pragma once`, `__COUNTER__`, `__has_include`, `__has_attribute`, `__has_builtin` | Preprocessor |
| `__FILE__` `__LINE__` `__DATE__` `__TIME__` `__STDC__` | Preprocessor |

Unknown `__attribute__` names are skipped.

### Parse-and-discard (trivial, mostly already skipped)

`unused`, `deprecated`, `noinline`, `always_inline`, `format`, `visibility("hidden")`, `force_align_arg_pointer`, `optimize`, `__inline__`, `__signed__`, `__const__` / `__volatile__` / `__restrict__`.

### Feasible, not done

| Extension | Approach |
|-----------|----------|
| `constructor` / `destructor` | Emit Go `init()` wrapper; destructors have no Go analog |
| `weak` | Default stub + user override |
| `naked` | Skip prologue/epilogue (fragile vs Go) |
| `__int128` | lo/hi `MOVQ` + `ADCQ`/`SBBQ` |
| `__builtin_expect` / `likely` / `unlikely` | Return the expression; no hints |
| `__builtin_trap` | `INT $3` |
| `__builtin_unreachable` | nothing or `UD2` |
| `__builtin_constant_p` | Always 0 until folding exists |
| `__builtin_popcount` / `ctz` / `clz` | `POPCNTQ` / `TZCNTQ` / `LZCNTQ` or gocrt |
| `__sync_*` / `__atomic_*` | `LOCK` + `XADDQ` / `CMPXCHGQ` (seq-cst subset) |
| `__typeof__` / `__alignof__` spellings | Aliases of `typeof` / `_Alignof` |
| `__BASE_FILE__` / `__FILE_NAME__` | Preprocessor strings |
| Statement expressions | Compound statement as expr, result in `AX` |

### Incompatible

See §1.9.

---

## 4. Priority (remaining only)

| Priority | Item | Why |
|----------|------|-----|
| P1 | `va_start` / `va_arg` codegen | Needed for real variadic user functions |
| P1 | `aligned(N)` in `GLOBL` / locals | Headers and SIMD-ish types |
| P1 | `_Generic` | Type-generic macros in headers |
| P1 | Bit-fields | Kernel / protocol structs |
| P2 | `__int128` | Crypto / some libc headers |
| P2 | Statement expressions | Macro-heavy code |
| P2 | `constructor` / `weak` | Library init and stubs |
| P2 | `_Pragma`, `__VA_OPT__`, `#include_next` | Header compatibility |
| P3 | `__sync_*` / bit builtins | Lock-free / bit twiddling |
| P3 | Extended inline asm | Hardware-specific code |
| — | Float ABI | Blocker; unlocks math and `%f` |

---

## 5. Intentional deviations from C23 (implemented but not fully conforming)

These are **done** in some form; they remain spec deviations:

| Topic | Actual behavior |
|-------|-----------------|
| `long` size | Always 8 (LP64), not portable ILP32 |
| Stack params | 8-byte slots regardless of type |
| Arrays | Declared as pointers; `sizeof` array is not C’s array size |
| `nullptr` | Distinct AST node; not a full `nullptr_t` type system |
| `bool` | Distinct 1-byte type; assignment normalized to 0/1 |
| `char` signedness | Tracked; default `char` is signed |
| Qualifiers | No const-correctness enforcement |
| `div`/`ldiv` | Return pointer to static storage, not a struct by value |
| `localtime`/`gmtime`/`strtok` | Static buffers |
| `printf` | Incomplete conversion set |
| Switch | Linear compare chain, not integer jump table |
| `static_assert` message | Used in diagnostics; not a string-literal constraint beyond that |
