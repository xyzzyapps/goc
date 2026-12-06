//go:build amd64

#include "textflag.h"

// func callCmp2(fn, a, b int64) int64
// Calls a C comparator function compiled by gocc (--go / Plan 9 ABI0):
//   int cmp(const void *a, const void *b)
TEXT ·callCmp2(SB), $24-32
	MOVQ a+8(FP), AX
	MOVQ AX, 0(SP)
	MOVQ b+16(FP), AX
	MOVQ AX, 8(SP)
	MOVQ $0, 16(SP)
	MOVQ fn+0(FP), DX
	CALL DX
	MOVQ 16(SP), AX
	MOVQ AX, ret+24(FP)
	RET
