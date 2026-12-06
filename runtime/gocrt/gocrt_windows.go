//go:build windows

package gocrt

import (
	"runtime"
	"sync"
	"unsafe"
)

var (
	mmapMu     sync.Mutex
	mmapAllocs = make(map[int64]*mmapAlloc)
)

type mmapAlloc struct {
	buf []byte
	pin *runtime.Pinner
}

// Mmap allocates virtual memory (Windows: anonymous pinned buffer).
// Returns the mapped address or -1 on error.
// C name: mmap
func Mmap(addr, length, prot, flags, fd, offset int64) int64 {
	_ = addr
	_ = prot
	_ = flags
	_ = fd
	_ = offset
	if length <= 0 {
		return -1
	}
	buf := make([]byte, length)
	p := &runtime.Pinner{}
	p.Pin(&buf[0])
	ptr := int64(uintptr(unsafe.Pointer(&buf[0])))
	mmapMu.Lock()
	mmapAllocs[ptr] = &mmapAlloc{buf: buf, pin: p}
	mmapMu.Unlock()
	return ptr
}

// Munmap unmaps previously mapped memory.
// C name: munmap
func Munmap(addr, length int64) int64 {
	_ = length
	mmapMu.Lock()
	a, ok := mmapAllocs[addr]
	if ok {
		delete(mmapAllocs, addr)
	}
	mmapMu.Unlock()
	if ok {
		a.pin.Unpin()
		return 0
	}
	return -1
}

// Msync is a no-op on Windows (memory is already coherent).
// C name: msync
func Msync(addr, length, flags int64) int64 {
	_ = addr; _ = length; _ = flags
	return 0
}

// Ioctl is not directly supported on Windows.
// Use DeviceIoControl through syscall instead.
// C name: ioctl
func Ioctl(fd, request, arg int64) int64 {
	_ = fd; _ = request; _ = arg
	return -1
}
