//go:build arm64

package gocrt

// callCmp2 invokes a Plan 9 ABI0 C comparator function `int cmp(const void *a, const void *b)`
// at raw code address fn, passing arguments on the ABI0 stack and reading the return value.
func callCmp2(fn, a, b int64) int64

// callC0..callC6 invoke arbitrary 0..6-argument Plan 9 ABI0 C callbacks compiled by gocc --go.
func callC0(fn int64) int64
func callC1(fn, a0 int64) int64
func callC2(fn, a0, a1 int64) int64
func callC3(fn, a0, a1, a2 int64) int64
func callC4(fn, a0, a1, a2, a3 int64) int64
func callC5(fn, a0, a1, a2, a3, a4 int64) int64
func callC6(fn, a0, a1, a2, a3, a4, a5 int64) int64
