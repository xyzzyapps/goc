//go:build arm64

#include "textflag.h"

// func callCmp2(fn, a, b int64) int64
// Calls a C comparator function compiled by gocc (--go -arch arm64 / Plan 9 ABI0):
//   int cmp(const void *a, const void *b)
TEXT ·callCmp2(SB), $24-32
	MOVD a+8(FP), R0
	MOVD R0, 8(RSP)
	MOVD b+16(FP), R0
	MOVD R0, 16(RSP)
	MOVD $0, R0
	MOVD R0, 24(RSP)
	MOVD fn+0(FP), R2
	BL (R2)
	MOVD 24(RSP), R0
	MOVD R0, ret+24(FP)
	RET
