# Archives

Commit: 786e33b

## Completed: P2 — Nested temp allocation + for-loop fixes

### Changes
1. **tempDepth tracking**: Added allocTemp()/freeTemp() for nested binary expressions
2. **callArea sizing**: (maxArgs + 8) * 8 to handle both call args and temps
3. **genBinaryExpr**: allocTemp/freeTemp around right-side evaluation
4. **emitBinaryOp**: division/mod use allocTemp instead of fragile tempArea()-8
5. **genForStmt**: Separate condL/contL labels so continue jumps to post-expression
6. **countLocalsInStmt**: Count for-loop init declarations as locals
7. **Pre/post inc/dec**: ADDQ/SUBQ  instead of LEAQ 8(CX) — was adding 8 instead of 1

### Test Results
- All unit tests: PASS
- All integration tests: PASS
- test_nested_loop now returns 56 (was 0)
