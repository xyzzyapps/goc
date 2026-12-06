//go:build amd64

package gocrt

// callCmp2 invokes a Plan 9 ABI0 C comparator function `int cmp(const void *a, const void *b)`
// at raw code address fn, passing arguments on the ABI0 stack and reading the return value.
func callCmp2(fn, a, b int64) int64
