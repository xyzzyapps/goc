//go:build windows

package gocrt

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	ffiMu      sync.Mutex
	cFuncArity = make(map[int64]int)
	cFuncCB    = make(map[int64]int64)
	dllCache   = make(map[string]*syscall.LazyDLL)
	procCache  = make(map[string]*syscall.LazyProc)
)

// RegisterCFunc records a gocc-compiled C function's code address and scalar
// parameter count so that DLLCall can automatically wrap it with syscall.NewCallback
// whenever it is passed as a callback pointer to a Windows DLL.
func RegisterCFunc(addr int64, nargs int) {
	if addr == 0 {
		return
	}
	ffiMu.Lock()
	cFuncArity[addr] = nargs
	ffiMu.Unlock()
}

// WrapIfCFunc checks whether val is the code address of a registered C function.
// If so, it returns a memoized native Win64 callback address created via
// syscall.NewCallback that bridges into the Plan 9 ABI0 C function.
// Otherwise val is returned unchanged.
func WrapIfCFunc(val int64) int64 {
	if val == 0 {
		return 0
	}
	ffiMu.Lock()
	if cb, ok := cFuncCB[val]; ok {
		ffiMu.Unlock()
		return cb
	}
	nargs, ok := cFuncArity[val]
	ffiMu.Unlock()
	if !ok {
		return val
	}
	cb := makeWinCallback(val, nargs)
	ffiMu.Lock()
	if existing, ok := cFuncCB[val]; ok {
		ffiMu.Unlock()
		return existing
	}
	cFuncCB[val] = cb
	ffiMu.Unlock()
	return cb
}

func makeWinCallback(fn int64, nargs int) int64 {
	switch nargs {
	case 0:
		return int64(syscall.NewCallback(func() uintptr {
			WarmStack()
			return uintptr(callC0(fn))
		}))
	case 1:
		return int64(syscall.NewCallback(func(a0 uintptr) uintptr {
			WarmStack()
			return uintptr(callC1(fn, int64(a0)))
		}))
	case 2:
		return int64(syscall.NewCallback(func(a0, a1 uintptr) uintptr {
			WarmStack()
			return uintptr(callC2(fn, int64(a0), int64(a1)))
		}))
	case 3:
		return int64(syscall.NewCallback(func(a0, a1, a2 uintptr) uintptr {
			WarmStack()
			return uintptr(callC3(fn, int64(a0), int64(a1), int64(a2)))
		}))
	case 4:
		return int64(syscall.NewCallback(func(a0, a1, a2, a3 uintptr) uintptr {
			WarmStack()
			return uintptr(callC4(fn, int64(a0), int64(a1), int64(a2), int64(a3)))
		}))
	case 5:
		return int64(syscall.NewCallback(func(a0, a1, a2, a3, a4 uintptr) uintptr {
			WarmStack()
			return uintptr(callC5(fn, int64(a0), int64(a1), int64(a2), int64(a3), int64(a4)))
		}))
	default:
		return int64(syscall.NewCallback(func(a0, a1, a2, a3, a4, a5 uintptr) uintptr {
			WarmStack()
			return uintptr(callC6(fn, int64(a0), int64(a1), int64(a2), int64(a3), int64(a4), int64(a5)))
		}))
	}
}

func getLazyDLL(name string) *syscall.LazyDLL {
	ffiMu.Lock()
	d, ok := dllCache[name]
	if !ok {
		d = syscall.NewLazyDLL(name)
		dllCache[name] = d
	}
	ffiMu.Unlock()
	return d
}

func findProc(dlls []string, proc string) *syscall.LazyProc {
	if len(dlls) == 0 {
		panic(fmt.Sprintf("gocrt: no DLL configured for external symbol %q (pass -l <dll>)", proc))
	}
	key := proc
	if len(dlls) == 1 {
		key = dlls[0] + "\x00" + proc
	} else {
		key = strings.Join(dlls, ";") + "\x00" + proc
	}
	ffiMu.Lock()
	if p, ok := procCache[key]; ok {
		ffiMu.Unlock()
		return p
	}
	ffiMu.Unlock()

	var chosen *syscall.LazyProc
	if len(dlls) == 1 {
		chosen = getLazyDLL(dlls[0]).NewProc(proc)
	} else {
		for _, dn := range dlls {
			p := getLazyDLL(dn).NewProc(proc)
			if p.Find() == nil {
				chosen = p
				break
			}
			chosen = p
		}
	}

	ffiMu.Lock()
	procCache[key] = chosen
	ffiMu.Unlock()
	return chosen
}

// DLLCall dynamically invokes proc from the first matching DLL in dlls using
// pure-Go syscall.LazyProc (CGO_ENABLED=0). Any argument matching a registered
// C function pointer is automatically wrapped as a native Win64 callback.
func DLLCall(dlls []string, proc string, args ...int64) int64 {
	p := findProc(dlls, proc)
	var stackBuf [16]uintptr
	var uargs []uintptr
	if len(args) <= len(stackBuf) {
		uargs = stackBuf[:len(args)]
	} else {
		uargs = make([]uintptr, len(args))
	}
	for i, a := range args {
		uargs[i] = uintptr(WrapIfCFunc(a))
	}
	r1, _, _ := p.Call(uargs...)
	return int64(r1)
}

// DLLCallVariadic unpacks C variadic tail arguments from (nargs, argsPtr),
// combines them with fixed arguments, and dispatches through DLLCall.
func DLLCallVariadic(dlls []string, proc string, fixed []int64, nargs, argsPtr int64) int64 {
	varArgs := readArgsSlice(nargs, argsPtr)
	all := make([]int64, 0, len(fixed)+len(varArgs))
	all = append(all, fixed...)
	all = append(all, varArgs...)
	return DLLCall(dlls, proc, all...)
}

// DLLCallRegisterClassExA wraps the lpfnWndProc callback pointer embedded at
// offset 8 of WNDCLASSEXA before calling user32.dll!RegisterClassExA.
func DLLCallRegisterClassExA(wcPtr int64) int64 {
	return callRegisterClass("RegisterClassExA", wcPtr, 80, true)
}

// DLLCallRegisterClassA wraps the lpfnWndProc callback pointer embedded at
// offset 8 of WNDCLASSA before calling user32.dll!RegisterClassA.
func DLLCallRegisterClassA(wcPtr int64) int64 {
	return callRegisterClass("RegisterClassA", wcPtr, 72, false)
}

func callRegisterClass(proc string, wcPtr int64, defaultSize int, hasCbSize bool) int64 {
	if wcPtr == 0 {
		return DLLCall([]string{"user32.dll"}, proc, 0)
	}
	sz := defaultSize
	if hasCbSize {
		if cb := int(binary.LittleEndian.Uint32(rawMemory(wcPtr, 4))); cb >= 16 && cb <= 128 {
			sz = cb
		}
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	buf := make([]byte, sz)
	copy(buf, rawMemory(wcPtr, int64(sz)))
	lpfn := int64(binary.LittleEndian.Uint64(buf[8:16]))
	binary.LittleEndian.PutUint64(buf[8:16], uint64(WrapIfCFunc(lpfn)))
	pin.Pin(&buf[0])
	p := findProc([]string{"user32.dll"}, proc)
	r1, _, _ := p.Call(uintptr(unsafe.Pointer(&buf[0])))
	runtime.KeepAlive(buf)
	return int64(r1)
}
