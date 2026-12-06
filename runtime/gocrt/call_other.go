//go:build !amd64 && !arm64

package gocrt

func callCmp2(fn, a, b int64) int64 {
	return 0
}
