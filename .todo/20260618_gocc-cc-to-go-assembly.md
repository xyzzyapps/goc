# Archives

Commit: 42b3571 Add .gitignore, clean up tracked binaries

## Completed Tasks

- Phase 1-5: Full pipeline (lexer, parser, codegen, CLI)
- Phase 6: Basic add/sub working with Go 1.26.1
- Phase 7: Complex programs (factorial, max3) working
- Known issue: recursive functions (fib) crash due to Go stack walking

## Architecture

- Lexer: hand-written, rune-based, supports C keywords and operators
- Parser: recursive descent, operator precedence, builds typed AST
- Codegen: BP-relative addressing, ABI0,  frame, NOSPLIT
- Output: Go Plan 9 assembly (.s), compatible with go tool asm
