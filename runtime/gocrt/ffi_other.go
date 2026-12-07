//go:build !windows

package gocrt

// RegisterCFunc is a no-op stub on non-Windows targets.
func RegisterCFunc(addr int64, nargs int) {}

// WrapIfCFunc returns val unchanged on non-Windows targets.
func WrapIfCFunc(val int64) int64 { return val }

// DLLCall is unsupported on non-Windows targets.
func DLLCall(dlls []string, proc string, args ...int64) int64 { return 0 }

// DLLCallVariadic is unsupported on non-Windows targets.
func DLLCallVariadic(dlls []string, proc string, fixed []int64, nargs, argsPtr int64) int64 {
	return 0
}

// DLLCallRegisterClassExA is unsupported on non-Windows targets.
func DLLCallRegisterClassExA(wcPtr int64) int64 { return 0 }

// DLLCallRegisterClassA is unsupported on non-Windows targets.
func DLLCallRegisterClassA(wcPtr int64) int64 { return 0 }
