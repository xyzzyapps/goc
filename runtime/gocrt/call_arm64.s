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

// func callC0(fn int64) int64
TEXT ·callC0(SB), $8-16
	MOVD $0, R0
	MOVD R0, 8(RSP)
	MOVD fn+0(FP), R2
	BL (R2)
	MOVD 8(RSP), R0
	MOVD R0, ret+8(FP)
	RET

// func callC1(fn, a0 int64) int64
TEXT ·callC1(SB), $16-24
	MOVD a0+8(FP), R0
	MOVD R0, 8(RSP)
	MOVD $0, R0
	MOVD R0, 16(RSP)
	MOVD fn+0(FP), R2
	BL (R2)
	MOVD 16(RSP), R0
	MOVD R0, ret+16(FP)
	RET

// func callC2(fn, a0, a1 int64) int64
TEXT ·callC2(SB), $24-32
	MOVD a0+8(FP), R0
	MOVD R0, 8(RSP)
	MOVD a1+16(FP), R0
	MOVD R0, 16(RSP)
	MOVD $0, R0
	MOVD R0, 24(RSP)
	MOVD fn+0(FP), R2
	BL (R2)
	MOVD 24(RSP), R0
	MOVD R0, ret+24(FP)
	RET

// func callC3(fn, a0, a1, a2 int64) int64
TEXT ·callC3(SB), $32-40
	MOVD a0+8(FP), R0
	MOVD R0, 8(RSP)
	MOVD a1+16(FP), R0
	MOVD R0, 16(RSP)
	MOVD a2+24(FP), R0
	MOVD R0, 24(RSP)
	MOVD $0, R0
	MOVD R0, 32(RSP)
	MOVD fn+0(FP), R2
	BL (R2)
	MOVD 32(RSP), R0
	MOVD R0, ret+32(FP)
	RET

// func callC4(fn, a0, a1, a2, a3 int64) int64
TEXT ·callC4(SB), $40-48
	MOVD a0+8(FP), R0
	MOVD R0, 8(RSP)
	MOVD a1+16(FP), R0
	MOVD R0, 16(RSP)
	MOVD a2+24(FP), R0
	MOVD R0, 24(RSP)
	MOVD a3+32(FP), R0
	MOVD R0, 32(RSP)
	MOVD $0, R0
	MOVD R0, 40(RSP)
	MOVD fn+0(FP), R2
	BL (R2)
	MOVD 40(RSP), R0
	MOVD R0, ret+40(FP)
	RET

// func callC5(fn, a0, a1, a2, a3, a4 int64) int64
TEXT ·callC5(SB), $48-56
	MOVD a0+8(FP), R0
	MOVD R0, 8(RSP)
	MOVD a1+16(FP), R0
	MOVD R0, 16(RSP)
	MOVD a2+24(FP), R0
	MOVD R0, 24(RSP)
	MOVD a3+32(FP), R0
	MOVD R0, 32(RSP)
	MOVD a4+40(FP), R0
	MOVD R0, 40(RSP)
	MOVD $0, R0
	MOVD R0, 48(RSP)
	MOVD fn+0(FP), R2
	BL (R2)
	MOVD 48(RSP), R0
	MOVD R0, ret+48(FP)
	RET

// func callC6(fn, a0, a1, a2, a3, a4, a5 int64) int64
TEXT ·callC6(SB), $56-64
	MOVD a0+8(FP), R0
	MOVD R0, 8(RSP)
	MOVD a1+16(FP), R0
	MOVD R0, 16(RSP)
	MOVD a2+24(FP), R0
	MOVD R0, 24(RSP)
	MOVD a3+32(FP), R0
	MOVD R0, 32(RSP)
	MOVD a4+40(FP), R0
	MOVD R0, 40(RSP)
	MOVD a5+48(FP), R0
	MOVD R0, 48(RSP)
	MOVD $0, R0
	MOVD R0, 56(RSP)
	MOVD fn+0(FP), R2
	BL (R2)
	MOVD 56(RSP), R0
	MOVD R0, ret+56(FP)
	RET
