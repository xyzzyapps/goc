//go:build linux || darwin || freebsd || openbsd || netbsd

package gocrt

import (
	"runtime"
	"sync"
	"syscall"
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

// Mmap maps files or devices into memory. Returns the mapped address
// or -1 (MAP_FAILED) on error.
// C name: mmap
func Mmap(addr, length, prot, flags, fd, offset int64) int64 {
	_ = addr
	if length <= 0 {
		return -1
	}
	buf, err := syscall.Mmap(int(fd), offset, int(length), int(prot), int(flags))
	if err != nil {
		return -1
	}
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
		_ = syscall.Munmap(a.buf)
		return 0
	}
	return -1
}

// Msync synchronises a mapped region with the backing file.
// C name: msync
func Msync(addr, length, flags int64) int64 {
	mmapMu.Lock()
	_, ok := mmapAllocs[addr]
	mmapMu.Unlock()
	if ok {
		syscall.Syscall(syscall.SYS_MSYNC,
			uintptr(addr), uintptr(length), uintptr(flags))
		return 0
	}
	return -1
}

// Ioctl performs an ioctl system call.
// C name: ioctl
func Ioctl(fd, request, arg int64) int64 {
	syscall.Syscall(syscall.SYS_IOCTL,
		uintptr(fd), uintptr(request), uintptr(arg))
	return 0
}
