//go:build !amd64 && !arm64

package gocrt

func callCmp2(fn, a, b int64) int64                  { return 0 }
func callC0(fn int64) int64                          { return 0 }
func callC1(fn, a0 int64) int64                      { return 0 }
func callC2(fn, a0, a1 int64) int64                  { return 0 }
func callC3(fn, a0, a1, a2 int64) int64              { return 0 }
func callC4(fn, a0, a1, a2, a3 int64) int64          { return 0 }
func callC5(fn, a0, a1, a2, a3, a4 int64) int64      { return 0 }
func callC6(fn, a0, a1, a2, a3, a4, a5 int64) int64  { return 0 }
