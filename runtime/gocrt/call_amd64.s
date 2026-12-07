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

// func callC0(fn int64) int64
TEXT ·callC0(SB), $8-16
	MOVQ $0, 0(SP)
	MOVQ fn+0(FP), DX
	CALL DX
	MOVQ 0(SP), AX
	MOVQ AX, ret+8(FP)
	RET

// func callC1(fn, a0 int64) int64
TEXT ·callC1(SB), $16-24
	MOVQ a0+8(FP), AX
	MOVQ AX, 0(SP)
	MOVQ $0, 8(SP)
	MOVQ fn+0(FP), DX
	CALL DX
	MOVQ 8(SP), AX
	MOVQ AX, ret+16(FP)
	RET

// func callC2(fn, a0, a1 int64) int64
TEXT ·callC2(SB), $24-32
	MOVQ a0+8(FP), AX
	MOVQ AX, 0(SP)
	MOVQ a1+16(FP), AX
	MOVQ AX, 8(SP)
	MOVQ $0, 16(SP)
	MOVQ fn+0(FP), DX
	CALL DX
	MOVQ 16(SP), AX
	MOVQ AX, ret+24(FP)
	RET

// func callC3(fn, a0, a1, a2 int64) int64
TEXT ·callC3(SB), $32-40
	MOVQ a0+8(FP), AX
	MOVQ AX, 0(SP)
	MOVQ a1+16(FP), AX
	MOVQ AX, 8(SP)
	MOVQ a2+24(FP), AX
	MOVQ AX, 16(SP)
	MOVQ $0, 24(SP)
	MOVQ fn+0(FP), DX
	CALL DX
	MOVQ 24(SP), AX
	MOVQ AX, ret+32(FP)
	RET

// func callC4(fn, a0, a1, a2, a3 int64) int64
TEXT ·callC4(SB), $40-48
	MOVQ a0+8(FP), AX
	MOVQ AX, 0(SP)
	MOVQ a1+16(FP), AX
	MOVQ AX, 8(SP)
	MOVQ a2+24(FP), AX
	MOVQ AX, 16(SP)
	MOVQ a3+32(FP), AX
	MOVQ AX, 24(SP)
	MOVQ $0, 32(SP)
	MOVQ fn+0(FP), DX
	CALL DX
	MOVQ 32(SP), AX
	MOVQ AX, ret+40(FP)
	RET

// func callC5(fn, a0, a1, a2, a3, a4 int64) int64
TEXT ·callC5(SB), $48-56
	MOVQ a0+8(FP), AX
	MOVQ AX, 0(SP)
	MOVQ a1+16(FP), AX
	MOVQ AX, 8(SP)
	MOVQ a2+24(FP), AX
	MOVQ AX, 16(SP)
	MOVQ a3+32(FP), AX
	MOVQ AX, 24(SP)
	MOVQ a4+40(FP), AX
	MOVQ AX, 32(SP)
	MOVQ $0, 40(SP)
	MOVQ fn+0(FP), DX
	CALL DX
	MOVQ 40(SP), AX
	MOVQ AX, ret+48(FP)
	RET

// func callC6(fn, a0, a1, a2, a3, a4, a5 int64) int64
TEXT ·callC6(SB), $56-64
	MOVQ a0+8(FP), AX
	MOVQ AX, 0(SP)
	MOVQ a1+16(FP), AX
	MOVQ AX, 8(SP)
	MOVQ a2+24(FP), AX
	MOVQ AX, 16(SP)
	MOVQ a3+32(FP), AX
	MOVQ AX, 24(SP)
	MOVQ a4+40(FP), AX
	MOVQ AX, 32(SP)
	MOVQ a5+48(FP), AX
	MOVQ AX, 40(SP)
	MOVQ $0, 48(SP)
	MOVQ fn+0(FP), DX
	CALL DX
	MOVQ 48(SP), AX
	MOVQ AX, ret+56(FP)
	RET
