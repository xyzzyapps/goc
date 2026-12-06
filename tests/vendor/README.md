# Vendored Standard Compiler & Library Test Subsets

This directory contains curated, lightweight subsets of upstream C conformance
suites and pure-C libraries so `go test ./tests/...` runs thoroughly offline
with zero network dependencies. Full upstream suites can optionally be fetched
into `tests/.cache/` via `go run ./tests/harness/fetch` and run with
`GOCC_FULL_COMPAT=1 go test ./tests/compat/...`.

| Directory | Upstream Source | License | Contents |
|-----------|-----------------|---------|----------|
| `bearssl/` | [BearSSL](https://www.bearssl.org/) | MIT (`LICENSE.txt`) | Pure-C99 SHA-256, constant-time AES-128-CTR, ChaCha20-Poly1305 AEAD & headers |
| `c-testsuite/` | [c-testsuite](https://github.com/c-testsuite/c-testsuite) | BSD-3-Clause (`LICENSE`) | 30 standalone C conformance tests |
| `tcc/` | [TinyCC](https://repo.or.cz/tinycc.git) `tests/tests2` | LGPL-2.1 (`COPYING`) | 24 golden-output `.c`/`.expect` C99/C11 tests |
| `gcc-torture/` | [GCC](https://github.com/gcc-mirror/gcc) `gcc.c-torture/execute` | GPL-3.0 | 23 classic GCC execute torture tests |
| `llvm-suite/` | [LLVM test-suite](https://github.com/llvm/llvm-test-suite) `SingleSource/Regression/C` | Apache-2.0 WITH LLVM-exception (`LICENSE.TXT`) | 15 single-source C regression tests |
