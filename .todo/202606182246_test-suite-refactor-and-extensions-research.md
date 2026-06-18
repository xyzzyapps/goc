# Archives

Commit: 786e33b

## Completed Tasks

1. Research GCC/Clang extensions and their compatibility with Go Plan 9 assembly
2. Moved test suite from inline strings to test_gocrt/cases/*.c files
3. Added UTF-8 BOM handling to lexer (skip U+FEFF in skipWhitespaceAndComments)
4. Updated INCOMPATIBLE.md with comprehensive GCC/Clang extensions compatibility guide

## Features Implemented

- test_gocrt/cases/test_integration.c - Full integration test C file
- test_gocrt/cases/test_extern.c - Extern-only test C file
- test_gocrt/cases/test_buildmode.c - Build-mode test C file
- INCOMPATIBLE.md: Added "GCC/Clang Extensions: Compatibility & Suggestions" section
  with 4 categories (Trivially Compatible, Feasible, Complex, Incompatible)
  covering ~50 extensions with effort estimates and priority table
- Lexer BOM handling: skip \ufeff in skipWhitespaceAndComments
