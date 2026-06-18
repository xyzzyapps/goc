//go:build linux || darwin || freebsd || openbsd || netbsd

package gocrt

import (
	"runtime"
	"syscall"
	"unsafe"
)

var mmapAllocs = make(map[int64]*mmapAlloc)

type mmapAlloc struct {
	buf []byte
	pin *runtime.Pinner
}

// Mmap maps files or devices into memory. Returns the mapped address
// or -1 (MAP_FAILED) on error.
// C name: mmap
func Mmap(addr, length, prot, flags, fd, offset int64) int64 {
	buf, err := syscall.Mmap(int(fd), offset, int(length), int(prot), int(flags))
	if err != nil {
		return -1
	}
	p := &runtime.Pinner{}
	p.Pin(&buf[0])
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
	return -1
}

// Msync synchronises a mapped region with the backing file.
// C name: msync
func Msync(addr, length, flags int64) int64 {
	if a, ok := mmapAllocs[addr]; ok {
		// Need 6-arg Syscall for msync on some platforms
		// Use syscall.Syscall6 to be safe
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
