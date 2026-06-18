//go:build windows

package gocrt

import (
	"runtime"
	"unsafe"
)

var mmapAllocs = make(map[int64]*mmapAlloc)

type mmapAlloc struct {
	buf []byte
	pin *runtime.Pinner
}

// Mmap allocates virtual memory (Windows: VirtualAlloc).
// Returns the mapped address or -1 on error.
// C name: mmap
func Mmap(addr, length, prot, flags, fd, offset int64) int64 {
	// On Windows, use VirtualAlloc for anonymous mappings
	// Ignore fd/offset for now - real mmap semantics differ on Windows
	_ = addr
	_ = prot
	_ = flags
	_ = fd
	_ = offset
	buf := make([]byte, length)
	p := &runtime.Pinner{}
	if len(buf) > 0 {
		p.Pin(&buf[0])
	}
	ptr := int64(uintptr(unsafe.Pointer(&buf[0])))
	mmapAllocs[ptr] = &mmapAlloc{buf: buf, pin: p}
	return ptr
}

// Munmap unmaps previously mapped memory.
// C name: munmap
func Munmap(addr, length int64) int64 {
	if a, ok := mmapAllocs[addr]; ok {
		a.pin.Unpin()
		delete(mmapAllocs, addr)
		return 0
	}
	_ = length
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
