# TODO

Work list derived from the production-readiness audit. Items are executed in
order; each milestone must leave `go vet ./...` and `go test ./...` green.

## Milestone 1 - Semantic analysis pass (in progress)

- [x] Add source positions to the AST nodes used by diagnostics
- [x] New `internal/sema` package:
  - [x] Scope resolution for identifiers (locals, params, globals, functions)
  - [x] Redeclaration / redefinition errors (locals, params, functions, globals)
  - [x] `break` / `continue` context checks
  - [x] Label checks (duplicate labels, `goto` to undefined label)
  - [x] `switch` checks (duplicate `case` values, multiple `default`)
  - [x] Return checks (value returned from `void` function)
- [x] Parser: reject `case` / `default` outside `switch`
- [x] Wire sema into `cmd/gocc` and `cmd/goccd`
- [x] Unit tests for `internal/sema`
- [x] Keep the full test suite green
- [x] Type checking (assignment / return / call compatibility, struct vs scalar)

## Milestone 2 - Include-aware diagnostics

- [x] Track file / line origin through `#include` in the preprocessor
- [x] Map compiler diagnostics back to the original file and line

## Milestone 3 - Optimizer

- [x] Peephole pass over generated assembly (`internal/optimize`: local value
      numbering, load forwarding/rematerialization, dead store elimination,
      jump-to-next-label removal; both AT&T and Plan 9 dialects)
- [x] Benchmarks to track code quality over time (`tests/bench`)
- [x] Local register copy coalescing and dead-move elimination
- [ ] Global register allocation (promoting stack temporaries to registers)

Measured on the `loop` workload: 288 ms -> 206 ms native and 287 ms -> 207 ms
`--go` after the peephole pass (about 28% faster). The register coalescing
removes about 9% of the loop's instructions but showed no measurable wall-time
change yet.

## Milestone 4 - Debug information

- [x] DWARF line tables and function info for the native backend (ELF64 and PE32+)
- [x] `-g` flag
- [x] Source positions on statements, mapped back through `#include`

## Milestone 5 - Self-contained `--go` distribution

- [x] Stop depending on the goc source tree being next to the binary
- [x] Package `gocrt` and headers with the compiler

## Milestone 6 - Fuzzing

- [x] Fuzz targets for lexer, preprocessor, and parser
- [x] Full upstream compat suites in CI (manual `full-compat` workflow)

Note: continuous fuzzing could not run on this machine because the system disk
is nearly full; the seed corpora run as part of `go test`.
