// Package gocrt provides a minimal C runtime library for programs compiled
// with gocc. All functions are callable from C via extern declarations.
//
// The gocrt package must be imported (even blank-imported) in your Go main
// package for the linker to resolve the assembly-level CALL instructions:
//
//	import _ "goc/runtime/gocrt"
//
// C argument convention (codegen always passes 64-bit values):
//   - int, long, size_t, char, bool, pointer → int64 (int64 on Go side)
//   - return values follow the same rule
//   - pointers are passed as raw address values (int64 / uintptr)
//
// C naming convention:
//   - C names use snake_case (e.g. malloc, strlen, putchar)
//   - Go names use PascalCase (e.g. Malloc, Strlen, Putchar)
//   - The codegen maps C name → gocrt.FuncName automatically
package gocrt

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// ---------------------------------------------------------------------------
// Heap memory allocation
//
// Memory is allocated by Go's runtime (make([]byte, ...)). Each allocation is
// tracked in a global map to prevent garbage collection. When free() is called
// the map entry is removed and the memory becomes eligible for GC.
//
// Because Go's garbage collector may move heap objects, allocated pointers
// are pinned with runtime.Pin (Go 1.21+) to prevent relocation.
// ---------------------------------------------------------------------------

type allocation struct {
	buf  []byte
	pin  *runtime.Pinner
}

var (
	heapMu      sync.Mutex
	heap        = make(map[int64]*allocation)
	freeList    = make(map[int64][]*allocation)
	freeListCnt int
)

const (
	maxFreeBlockSize = 65536
	maxFreeBlocks    = 32
)

// Malloc allocates size bytes of uninitialized storage.
// C name: malloc
func Malloc(size int64) int64 {
	if size <= 0 {
		return 0
	}
	heapMu.Lock()
	if bucket := freeList[size]; len(bucket) > 0 {
		a := bucket[len(bucket)-1]
		freeList[size] = bucket[:len(bucket)-1]
		freeListCnt--
		ptr := int64(uintptr(unsafe.Pointer(&a.buf[0])))
		heap[ptr] = a
		heapMu.Unlock()
		return ptr
	}
	heapMu.Unlock()

	buf := make([]byte, size)
	p := &runtime.Pinner{}
	p.Pin(&buf[0])
	ptr := int64(uintptr(unsafe.Pointer(&buf[0])))
	heapMu.Lock()
	heap[ptr] = &allocation{buf: buf, pin: p}
	heapMu.Unlock()
	return ptr
}

// Free deallocates memory previously allocated by Malloc.
// C name: free
func Free(ptr int64) {
	if ptr == 0 {
		return
	}
	heapMu.Lock()
	a, ok := heap[ptr]
	if ok {
		delete(heap, ptr)
		sz := int64(len(a.buf))
		if sz > 0 && sz <= maxFreeBlockSize && freeListCnt < maxFreeBlocks {
			freeList[sz] = append(freeList[sz], a)
			freeListCnt++
			heapMu.Unlock()
			return
		}
	}
	heapMu.Unlock()
	if ok {
		a.pin.Unpin()
	}
}

// Calloc allocates memory for an array of nmemb elements of size bytes each,
// and initialises all bytes to zero.
// C name: calloc
func Calloc(nmemb, size int64) int64 {
	total := nmemb * size
	if total <= 0 {
		return 0
	}
	buf := make([]byte, total)
	p := &runtime.Pinner{}
	p.Pin(&buf[0])
	ptr := int64(uintptr(unsafe.Pointer(&buf[0])))
	heapMu.Lock()
	heap[ptr] = &allocation{buf: buf, pin: p}
	heapMu.Unlock()
	// Already zeroed by Go's make()
	return ptr
}

// Realloc changes the size of a previously allocated memory block.
// C name: realloc
func Realloc(ptr int64, size int64) int64 {
	if ptr == 0 {
		return Malloc(size)
	}
	if size <= 0 {
		Free(ptr)
		return 0
	}
	heapMu.Lock()
	a, ok := heap[ptr]
	if !ok {
		heapMu.Unlock()
		return 0 // invalid pointer
	}
	newBuf := make([]byte, size)
	p := &runtime.Pinner{}
	p.Pin(&newBuf[0])
	copy(newBuf, a.buf)
	delete(heap, ptr)
	newPtr := int64(uintptr(unsafe.Pointer(&newBuf[0])))
	heap[newPtr] = &allocation{buf: newBuf, pin: p}
	heapMu.Unlock()
	a.pin.Unpin()
	return newPtr
}

// Strdup duplicates a string.
// C name: strdup
func Strdup(s int64) int64 {
	if s == 0 {
		return 0
	}
	n := Strlen(s)
	buf := make([]byte, n+1)
	p := &runtime.Pinner{}
	p.Pin(&buf[0])
	copy(buf, rawMemory(s, n+1))
	ptr := int64(uintptr(unsafe.Pointer(&buf[0])))
	heapMu.Lock()
	heap[ptr] = &allocation{buf: buf, pin: p}
	heapMu.Unlock()
	return ptr
}

// ---------------------------------------------------------------------------
// Memory operations
// ---------------------------------------------------------------------------

// ptrFromAddr converts a pinned C memory address (passed as int64 across the
// Plan 9 ABI0 boundary) into an unsafe.Pointer.
func ptrFromAddr(addr int64) unsafe.Pointer {
	u := uintptr(addr)
	return *(*unsafe.Pointer)(unsafe.Pointer(&u))
}

// rawMemory returns a byte slice referencing memory at the given address.
// The length is n bytes. THIS IS UNSAFE — caller must ensure bounds.
func rawMemory(addr int64, n int64) []byte {
	if n <= 0 || addr == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(ptrFromAddr(addr)), n)
}

func readI64(addr int64) int64 {
	return int64(binary.LittleEndian.Uint64(rawMemory(addr, 8)))
}

func writeI64(addr int64, v int64) {
	binary.LittleEndian.PutUint64(rawMemory(addr, 8), uint64(v))
}

// Memset fills the first n bytes of memory at dst with the byte value c.
// C name: memset
func Memset(dst, c, n int64) int64 {
	if n <= 0 || dst == 0 {
		return dst
	}
	b := rawMemory(dst, n)
	for i := range b {
		b[i] = byte(c)
	}
	return dst
}

// Memcpy copies n bytes from src to dst. The memory areas must not overlap.
// C name: memcpy
func Memcpy(dst, src, n int64) int64 {
	if n <= 0 || dst == 0 || src == 0 {
		return dst
	}
	copy(rawMemory(dst, n), rawMemory(src, n))
	return dst
}

// Memmove copies n bytes from src to dst. The memory areas may overlap.
// C name: memmove
func Memmove(dst, src, n int64) int64 {
	if n <= 0 || dst == 0 || src == 0 {
		return dst
	}
	d := rawMemory(dst, n)
	s := rawMemory(src, n)
	if uintptr(unsafe.Pointer(&d[0])) <= uintptr(unsafe.Pointer(&s[0])) {
		copy(d, s)
	} else {
		// Copy backwards for overlapping regions
		for i := n - 1; i >= 0; i-- {
			d[i] = s[i]
		}
	}
	return dst
}

// Memcmp compares the first n bytes of a and b.
// C name: memcmp
func Memcmp(a, b, n int64) int64 {
	if n <= 0 {
		return 0
	}
	abytes := rawMemory(a, n)
	bbytes := rawMemory(b, n)
	for i := int64(0); i < n; i++ {
		if abytes[i] != bbytes[i] {
			return int64(abytes[i]) - int64(bbytes[i])
		}
	}
	return 0
}

// ---------------------------------------------------------------------------
// String operations
// ---------------------------------------------------------------------------

// Strlen returns the length of the null-terminated string s.
// C name: strlen
func Strlen(s int64) int64 {
	if s == 0 {
		return 0
	}
	ptr := ptrFromAddr(s)
	i := int64(0)
	for *(*byte)(unsafe.Add(ptr, i)) != 0 {
		i++
	}
	return i
}

// Strcpy copies the null-terminated string from src to dst.
// C name: strcpy
func Strcpy(dst, src int64) int64 {
	n := Strlen(src) + 1
	copy(rawMemory(dst, n), rawMemory(src, n))
	return dst
}

// Strncpy copies at most n characters from src to dst.
// C name: strncpy
func Strncpy(dst, src, n int64) int64 {
	srclen := Strlen(src)
	if n <= 0 {
		return dst
	}
	if srclen >= n {
		copy(rawMemory(dst, n), rawMemory(src, n))
	} else {
		dstMem := rawMemory(dst, n)
		copy(dstMem[:srclen], rawMemory(src, srclen))
		for i := srclen; i < n; i++ {
			dstMem[i] = 0
		}
	}
	return dst
}

// Strcat appends the src string to the dst string.
// C name: strcat
func Strcat(dst, src int64) int64 {
	dstLen := Strlen(dst)
	srcLen := Strlen(src)
	copy(rawMemory(dst+dstLen, srcLen+1), rawMemory(src, srcLen+1))
	return dst
}

// Strncat appends at most n characters from src to dst.
// C name: strncat
func Strncat(dst, src, n int64) int64 {
	dstLen := Strlen(dst)
	srcLen := Strlen(src)
	if srcLen > n {
		srcLen = n
	}
	out := rawMemory(dst+dstLen, srcLen+1)
	copy(out[:srcLen], rawMemory(src, srcLen))
	out[srcLen] = 0
	return dst
}

// Strcmp compares two null-terminated strings.
// C name: strcmp
func Strcmp(a, b int64) int64 {
	pa := ptrFromAddr(a)
	pb := ptrFromAddr(b)
	for {
		ca := *(*byte)(pa)
		cb := *(*byte)(pb)
		if ca != cb {
			return int64(ca) - int64(cb)
		}
		if ca == 0 {
			return 0
		}
		pa = unsafe.Add(pa, 1)
		pb = unsafe.Add(pb, 1)
	}
}

// Strncmp compares at most n characters of two strings.
// C name: strncmp
func Strncmp(a, b, n int64) int64 {
	if n <= 0 {
		return 0
	}
	pa := ptrFromAddr(a)
	pb := ptrFromAddr(b)
	for i := int64(0); i < n; i++ {
		ca := *(*byte)(pa)
		cb := *(*byte)(pb)
		if ca != cb {
			return int64(ca) - int64(cb)
		}
		if ca == 0 {
			return 0
		}
		pa = unsafe.Add(pa, 1)
		pb = unsafe.Add(pb, 1)
	}
	return 0
}

// Strchr finds the first occurrence of c in string s.
// C name: strchr
func Strchr(s, c int64) int64 {
	ptr := ptrFromAddr(s)
	for {
		ch := *(*byte)(ptr)
		if ch == byte(c) {
			return int64(uintptr(ptr))
		}
		if ch == 0 {
			return 0
		}
		ptr = unsafe.Add(ptr, 1)
	}
}

// Strstr finds the first occurrence of needle in haystack.
// C name: strstr
func Strstr(haystack, needle int64) int64 {
	if haystack == 0 || needle == 0 {
		return 0
	}
	needleLen := Strlen(needle)
	if needleLen == 0 {
		return haystack
	}
	hayLen := Strlen(haystack)
	if hayLen < needleLen {
		return 0
	}
	hp := ptrFromAddr(haystack)
	np := ptrFromAddr(needle)
	for i := int64(0); i <= hayLen-needleLen; i++ {
		match := true
		for j := int64(0); j < needleLen; j++ {
			if *(*byte)(unsafe.Add(hp, i+j)) != *(*byte)(unsafe.Add(np, j)) {
				match = false
				break
			}
		}
		if match {
			return int64(uintptr(unsafe.Add(hp, i)))
		}
	}
	return 0
}

// ---------------------------------------------------------------------------
// Simple stdio
// ---------------------------------------------------------------------------

// Putchar writes the character c (as a byte) to stdout.
// C name: putchar
func Putchar(c int64) int64 {
	os.Stdout.Write([]byte{byte(c)})
	return int64(byte(c))
}

// Puts writes the null-terminated string s followed by a newline to stdout.
// C name: puts
func Puts(s int64) int64 {
	if s == 0 {
		os.Stdout.WriteString("(null)\n")
		return 0
	}
	n := Strlen(s)
	os.Stdout.Write(rawMemory(s, n))
	os.Stdout.Write([]byte{'\n'})
	return 0
}

// Printf formats and prints to stdout, returning the number of bytes written.
// Supports integer, float (%f/%F/%e/%E/%g/%G/%a/%A), string, char, pointer, flags, width, precision.
func Printf(format int64, args ...int64) int64 {
	out := formatC(format, args)
	os.Stdout.WriteString(out)
	return int64(len(out))
}

func readArgsSlice(nargs, argsPtr int64) []int64 {
	if nargs <= 0 || argsPtr == 0 {
		return nil
	}
	out := make([]int64, nargs)
	for i := int64(0); i < nargs; i++ {
		out[i] = readI64(argsPtr + i*8)
	}
	return out
}

// PrintfV is the fixed-arity ABI0 variadic entry point for C printf calls.
func PrintfV(format, nargs, argsPtr int64) int64 {
	return Printf(format, readArgsSlice(nargs, argsPtr)...)
}

// Sprintf writes formatted output to dest (must be large enough).
func Sprintf(dest int64, format int64, args ...int64) int64 {
	return writeFormatted(dest, -1, format, args)
}

// SprintfV is the fixed-arity ABI0 variadic entry point for C sprintf calls.
func SprintfV(dest, format, nargs, argsPtr int64) int64 {
	return Sprintf(dest, format, readArgsSlice(nargs, argsPtr)...)
}

// Snprintf writes at most n-1 bytes plus NUL to dest.
func Snprintf(dest, n, format int64, args ...int64) int64 {
	return writeFormatted(dest, n, format, args)
}

// SnprintfV is the fixed-arity ABI0 variadic entry point for C snprintf calls.
func SnprintfV(dest, n, format, nargs, argsPtr int64) int64 {
	return Snprintf(dest, n, format, readArgsSlice(nargs, argsPtr)...)
}

// FprintfV is the fixed-arity ABI0 variadic entry point for C fprintf calls.
func FprintfV(fp, format, nargs, argsPtr int64) int64 {
	return Fprintf(fp, format, readArgsSlice(nargs, argsPtr)...)
}

// SscanfV is the fixed-arity ABI0 variadic entry point for C sscanf calls.
func SscanfV(s, format, nargs, argsPtr int64) int64 {
	return Sscanf(s, format, readArgsSlice(nargs, argsPtr)...)
}

// FscanfV is the fixed-arity ABI0 variadic entry point for C fscanf calls.
func FscanfV(fp, format, nargs, argsPtr int64) int64 {
	return Fscanf(fp, format, readArgsSlice(nargs, argsPtr)...)
}

// Scanf scans from stdin according to format.
func Scanf(format int64, args ...int64) int64 {
	return Fscanf(StdinFD, format, args...)
}

// ScanfV is the fixed-arity ABI0 variadic entry point for C scanf calls.
func ScanfV(format, nargs, argsPtr int64) int64 {
	return Fscanf(StdinFD, format, readArgsSlice(nargs, argsPtr)...)
}

func writeFormatted(dest, n, format int64, args []int64) int64 {
	out := formatC(format, args)
	full := int64(len(out))
	if dest == 0 {
		return full
	}
	limit := int64(len(out))
	if n >= 0 {
		if n == 0 {
			return full
		}
		if limit > n-1 {
			limit = n - 1
		}
	}
	mem := rawMemory(dest, limit+1)
	copy(mem, out[:limit])
	mem[limit] = 0
	return full
}

// WarmStack pre-grows the current goroutine stack to >=128 KB before entering
// compiled C code. This prevents Go's runtime from copying and relocating the
// goroutine stack while C code passes raw stack buffer addresses (as int64) to
// gocrt functions such as sprintf, sscanf, fgets, or fread.
func WarmStack() {
	warmStackRec(64)
}

//go:noinline
func warmStackRec(n int) int {
	var pad [2048]byte
	pad[0] = byte(n)
	if n <= 0 {
		return int(pad[0])
	}
	return int(pad[0]) + warmStackRec(n-1)
}

func formatC(format int64, args []int64) string {
	if format == 0 {
		return ""
	}
	fstr := cString(format)
	argIdx := 0
	nextArg := func() int64 {
		if argIdx < len(args) {
			v := args[argIdx]
			argIdx++
			return v
		}
		return 0
	}
	var b strings.Builder
	for i := 0; i < len(fstr); i++ {
		if fstr[i] != '%' || i+1 >= len(fstr) {
			b.WriteByte(fstr[i])
			continue
		}
		i++
		if fstr[i] == '%' {
			b.WriteByte('%')
			continue
		}
		var flags strings.Builder
		for i < len(fstr) && (fstr[i] == '-' || fstr[i] == '+' || fstr[i] == ' ' || fstr[i] == '#' || fstr[i] == '0') {
			flags.WriteByte(fstr[i])
			i++
		}
		width := ""
		if i < len(fstr) && fstr[i] == '*' {
			w := nextArg()
			if w < 0 {
				flags.WriteByte('-')
				w = -w
			}
			width = strconv.FormatInt(w, 10)
			i++
		} else {
			wStart := i
			for i < len(fstr) && fstr[i] >= '0' && fstr[i] <= '9' {
				i++
			}
			width = fstr[wStart:i]
		}
		prec := ""
		if i < len(fstr) && fstr[i] == '.' {
			i++
			if i < len(fstr) && fstr[i] == '*' {
				p := nextArg()
				if p >= 0 {
					prec = "." + strconv.FormatInt(p, 10)
				}
				i++
			} else {
				pStart := i
				for i < len(fstr) && fstr[i] >= '0' && fstr[i] <= '9' {
					i++
				}
				prec = "." + fstr[pStart:i]
			}
		}
		lenMod := ""
		if i < len(fstr) {
			switch fstr[i] {
			case 'h':
				if i+1 < len(fstr) && fstr[i+1] == 'h' {
					lenMod = "hh"
					i += 2
				} else {
					lenMod = "h"
					i++
				}
			case 'l':
				if i+1 < len(fstr) && fstr[i+1] == 'l' {
					lenMod = "ll"
					i += 2
				} else {
					lenMod = "l"
					i++
				}
			case 'L', 'z', 't', 'j':
				lenMod = string(fstr[i])
				i++
			}
		}
		if i >= len(fstr) {
			break
		}
		spec := fstr[i]
		val := int64(0)
		if spec != '%' {
			val = nextArg()
		}
		is64 := lenMod == "l" || lenMod == "ll" || lenMod == "z" || lenMod == "t" || lenMod == "j"
		goSpec := func(verb byte) string {
			return "%" + flags.String() + width + prec + string(verb)
		}
		switch spec {
		case 'd', 'i':
			var sv int64
			switch lenMod {
			case "hh":
				sv = int64(int8(val))
			case "h":
				sv = int64(int16(val))
			case "l", "ll", "z", "t", "j":
				sv = val
			default:
				sv = int64(int32(val))
			}
			b.WriteString(fmt.Sprintf(goSpec('d'), sv))
		case 'u':
			var uv uint64
			switch lenMod {
			case "hh":
				uv = uint64(uint8(val))
			case "h":
				uv = uint64(uint16(val))
			case "l", "ll", "z", "t", "j":
				uv = uint64(val)
			default:
				uv = uint64(uint32(val))
			}
			b.WriteString(fmt.Sprintf(goSpec('d'), uv))
		case 'o', 'x', 'X':
			var uv uint64
			if is64 {
				uv = uint64(val)
			} else if lenMod == "hh" {
				uv = uint64(uint8(val))
			} else if lenMod == "h" {
				uv = uint64(uint16(val))
			} else {
				uv = uint64(uint32(val))
			}
			b.WriteString(fmt.Sprintf(goSpec(spec), uv))
		case 'f', 'F', 'e', 'E', 'g', 'G', 'a', 'A':
			fv := math.Float64frombits(uint64(val))
			if spec == 'a' || spec == 'A' {
				b.WriteString(fmt.Sprintf(goSpec('x'), fv))
			} else {
				b.WriteString(fmt.Sprintf(goSpec(spec), fv))
			}
		case 'p':
			b.WriteString(fmt.Sprintf("0x%x", uint64(val)))
		case 's':
			sval := "(null)"
			if val != 0 {
				sval = cString(val)
			}
			b.WriteString(fmt.Sprintf(goSpec('s'), sval))
		case 'c':
			b.WriteString(fmt.Sprintf(goSpec('c'), rune(byte(val))))
		case 'n':
			if val != 0 {
				storeInt(val, int64(b.Len()), lenMod)
			}
		default:
			b.WriteByte('%')
			b.WriteString(lenMod)
			b.WriteByte(spec)
		}
	}
	return b.String()
}

// Getchar reads one character from stdin.
func Getchar() int64 {
	var buf [1]byte
	n, err := os.Stdin.Read(buf[:])
	if n == 0 || err != nil {
		return -1
	}
	return int64(buf[0])
}

var strtokSave int64

// Strtok splits s using delimiter bytes in delim. Non-reentrant.
func Strtok(s, delim int64) int64 {
	if s != 0 {
		strtokSave = s
	}
	if strtokSave == 0 {
		return 0
	}
	for {
		c := rawMemory(strtokSave, 1)[0]
		if c == 0 {
			strtokSave = 0
			return 0
		}
		if !isDelim(c, delim) {
			break
		}
		strtokSave++
	}
	start := strtokSave
	for {
		c := rawMemory(strtokSave, 1)[0]
		if c == 0 {
			strtokSave = 0
			return start
		}
		if isDelim(c, delim) {
			rawMemory(strtokSave, 1)[0] = 0
			strtokSave++
			return start
		}
		strtokSave++
	}
}

func isDelim(c byte, delim int64) bool {
	if delim == 0 {
		return false
	}
	n := Strlen(delim)
	d := rawMemory(delim, n)
	for i := 0; i < len(d); i++ {
		if d[i] == c {
			return true
		}
	}
	return false
}

// cString converts a C null-terminated string (raw address) to a Go string.
func cString(addr int64) string {
	if addr == 0 {
		return ""
	}
	n := Strlen(addr)
	if n == 0 {
		return ""
	}
	b := rawMemory(addr, n)
	return string(b)
}

// ---------------------------------------------------------------------------
// Number conversion
// ---------------------------------------------------------------------------

// Atoi converts a null-terminated string to int.
// C name: atoi
func Atoi(s int64) int64 {
	return atoi(s)
}

// Atol converts a null-terminated string to long.
// C name: atol
func Atol(s int64) int64 {
	return atoi(s)
}

// Atoll converts a null-terminated string to long long.
// C name: atoll
func Atoll(s int64) int64 {
	return atoi(s)
}

func atoi(s int64) int64 {
	if s == 0 {
		return 0
	}
	str := cString(s)
	if str == "" {
		return 0
	}
	// Parse with Go
	neg := false
	i := 0
	for i < len(str) && (str[i] == ' ' || str[i] == '\t') {
		i++
	}
	if i < len(str) && str[i] == '-' {
		neg = true
		i++
	} else if i < len(str) && str[i] == '+' {
		i++
	}
	result := int64(0)
	for i < len(str) && str[i] >= '0' && str[i] <= '9' {
		result = result*10 + int64(str[i]-'0')
		i++
	}
	if neg {
		result = -result
	}
	return result
}

// ---------------------------------------------------------------------------
// Process control
// ---------------------------------------------------------------------------

// Exit terminates the program with the given status code.
// C name: exit
func Exit(status int64) {
	os.Exit(int(status))
}

// Abort causes abnormal program termination.
// C name: abort
func Abort() {
	os.Exit(1)
}

// ---------------------------------------------------------------------------
// Time
// ---------------------------------------------------------------------------

// Time returns the current Unix timestamp (seconds since epoch).
// If t is non-null, the result is also stored there.
// C name: time
func Time(t int64) int64 {
	now := time.Now().Unix()
	if t != 0 {
		writeI64(t, now)
	}
	return now
}

// ---------------------------------------------------------------------------
// errno — simple global errno
//
// __errno_location returns the address of a thread-safe errno variable.
// Since Go goroutines share address space, a single global is used.
// C name: __errno_location
// ---------------------------------------------------------------------------

var gocrtErrno int64

// ErrnoLocation returns the address of the errno variable.
// C name: __errno_location
func ErrnoLocation() int64 {
	return int64(uintptr(unsafe.Pointer(&gocrtErrno)))
}

// SetErrno sets the errno value (used internally).
func SetErrno(val int64) {
	gocrtErrno = val
}

// GetErrno returns the current errno value.
func GetErrno() int64 {
	return gocrtErrno
}

// ---------------------------------------------------------------------------
// Integer absolute value
// ---------------------------------------------------------------------------

// Abs returns the absolute value of an int.
// C name: abs
func Abs(j int64) int64 {
	if j < 0 {
		return -j
	}
	return j
}

// Labs returns the absolute value of a long.
// C name: labs
func Labs(j int64) int64 {
	return Abs(j)
}

// Llabs returns the absolute value of a long long.
// C name: llabs
func Llabs(j int64) int64 {
	return Abs(j)
}

// ---------------------------------------------------------------------------
// Integer division
// ---------------------------------------------------------------------------

type divResult struct {
	Quot int64
	Rem  int64
}

// Div returns the quotient and remainder of numer/denom.
// C name: div
func Div(numer, denom int64) int64 {
	// Return a pointer to a static div_result struct
	q := numer / denom
	r := numer % denom
	// Store in a global struct and return its address
	gocrtDivResult.Quot = q
	gocrtDivResult.Rem = r
	return int64(uintptr(unsafe.Pointer(&gocrtDivResult)))
}

// Ldiv returns the quotient and remainder of numer/denom (long).
// C name: ldiv
func Ldiv(numer, denom int64) int64 {
	return Div(numer, denom)
}

// Lldiv returns the quotient and remainder of numer/denom (long long).
// C name: lldiv
func Lldiv(numer, denom int64) int64 {
	return Div(numer, denom)
}

var gocrtDivResult struct {
	Quot int64
	Rem  int64
}

// ---------------------------------------------------------------------------
// Pseudo-random numbers
// ---------------------------------------------------------------------------

var gocrtRand struct {
	seeded bool
}

// Rand returns a pseudo-random integer in the range 0 to RAND_MAX (32767).
// C name: rand
func Rand() int64 {
	if !gocrtRand.seeded {
		rand.Seed(1)
		gocrtRand.seeded = true
	}
	return int64(rand.Int31n(32768))
}

// Srand seeds the pseudo-random number generator.
// C name: srand
func Srand(seed int64) {
	rand.Seed(seed)
	gocrtRand.seeded = true
}

// ---------------------------------------------------------------------------
// Character classification (ctype.h)
// ---------------------------------------------------------------------------

// IsAlpha checks if c is alphabetic (a-z, A-Z).
// C name: isalpha
func IsAlpha(c int64) int64 {
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
		return 1
	}
	return 0
}

// IsDigit checks if c is a decimal digit (0-9).
// C name: isdigit
func IsDigit(c int64) int64 {
	if c >= '0' && c <= '9' {
		return 1
	}
	return 0
}

// IsSpace checks if c is a whitespace character.
// C name: isspace
func IsSpace(c int64) int64 {
	switch byte(c) {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return 1
	}
	return 0
}

// ToUpper converts c to uppercase if it is lowercase.
// C name: toupper
func ToUpper(c int64) int64 {
	if c >= 'a' && c <= 'z' {
		return c - 32
	}
	return c
}

// ToLower converts c to lowercase if it is uppercase.
// C name: tolower
func ToLower(c int64) int64 {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
}

// ---------------------------------------------------------------------------
// Robust number conversion (strtol family)
// ---------------------------------------------------------------------------

// Strtol parses a long integer from string s. endptr is set to the first
// invalid character (or nil if endptr is 0). base can be 0 (auto-detect)
// or 2-36.
// C name: strtol
func Strtol(s, endptr, base int64) int64 {
	return strtolx(s, endptr, base, false)
}

// Strtoul parses an unsigned long integer from string s.
// C name: strtoul
func Strtoul(s, endptr, base int64) int64 {
	return strtolx(s, endptr, base, true)
}

// Strtoll parses a long long integer from string s.
// C name: strtoll
func Strtoll(s, endptr, base int64) int64 {
	return strtolx(s, endptr, base, false)
}

// Strtoull parses an unsigned long long from string s.
func Strtoull(s, endptr, base int64) int64 {
	return strtolx(s, endptr, base, true)
}

func strtolx(s, endptr, base int64, isUnsigned bool) int64 {
	if s == 0 {
		if endptr != 0 {
			writeI64(endptr, s)
		}
		return 0
	}
	str := cString(s)
	if str == "" {
		if endptr != 0 {
			writeI64(endptr, s)
		}
		return 0
	}
	idx := 0

	// Skip whitespace
	for idx < len(str) && (str[idx] == ' ' || str[idx] == '\t') {
		idx++
	}

	// Sign
	neg := false
	if idx < len(str) && str[idx] == '-' {
		neg = true
		idx++
	} else if idx < len(str) && str[idx] == '+' {
		idx++
	}

	// Auto-detect base
	b := int(base)
	if b == 0 {
		if idx < len(str) && str[idx] == '0' {
			if idx+1 < len(str) && (str[idx+1] == 'x' || str[idx+1] == 'X') {
				b = 16
				idx += 2
			} else {
				b = 8
				idx++
			}
		} else {
			b = 10
		}
	} else if b == 16 {
		// Skip optional 0x/0X prefix
		if idx+1 < len(str) && str[idx] == '0' && (str[idx+1] == 'x' || str[idx+1] == 'X') {
			idx += 2
		}
	}

	// Parse digits
	result := int64(0)
	startIdx := idx
	for idx < len(str) {
		d := hexDigit(str[idx])
		if d < 0 || d >= int64(b) {
			break
		}
		result = result*int64(b) + d
		idx++
	}

	if idx == startIdx {
		// No digits consumed
		if endptr != 0 {
			writeI64(endptr, s)
		}
		return 0
	}

	// Set end pointer
	if endptr != 0 {
		writeI64(endptr, s+int64(idx))
	}

	if neg && !isUnsigned {
		result = -result
	}

	return result
}

func hexDigit(c byte) int64 {
	if c >= '0' && c <= '9' {
		return int64(c - '0')
	}
	if c >= 'a' && c <= 'f' {
		return int64(c - 'a' + 10)
	}
	if c >= 'A' && c <= 'F' {
		return int64(c - 'A' + 10)
	}
	return -1
}

// ---------------------------------------------------------------------------
// Bsearch and Qsort (real C comparator callbacks via callCmp2)
// ---------------------------------------------------------------------------

type cArraySorter struct {
	base  int64
	nmemb int64
	size  int64
	cmp   int64
	mem   []byte
	tmp   []byte
}

func (s *cArraySorter) Len() int { return int(s.nmemb) }

func (s *cArraySorter) Less(i, j int) bool {
	return callCmp2(s.cmp, s.base+int64(i)*s.size, s.base+int64(j)*s.size) < 0
}

func (s *cArraySorter) Swap(i, j int) {
	if i == j {
		return
	}
	ioff := int64(i) * s.size
	joff := int64(j) * s.size
	copy(s.tmp, s.mem[ioff:ioff+s.size])
	copy(s.mem[ioff:ioff+s.size], s.mem[joff:joff+s.size])
	copy(s.mem[joff:joff+s.size], s.tmp)
}

// Bsearch searches for key in a sorted array of nmemb elements of size bytes.
// C name: bsearch
func Bsearch(key, base, nmemb, size, cmp int64) int64 {
	if key == 0 || base == 0 || nmemb <= 0 || size <= 0 || cmp == 0 {
		return 0
	}
	lo, hi := int64(0), nmemb
	for lo < hi {
		mid := lo + (hi-lo)/2
		elem := base + mid*size
		c := callCmp2(cmp, key, elem)
		if c == 0 {
			return elem
		}
		if c < 0 {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return 0
}

// Qsort sorts an array of nmemb elements of size bytes in place using cmp.
// C name: qsort
func Qsort(base, nmemb, size, cmp int64) {
	if base == 0 || nmemb <= 1 || size <= 0 || cmp == 0 {
		return
	}
	sorter := &cArraySorter{
		base:  base,
		nmemb: nmemb,
		size:  size,
		cmp:   cmp,
		mem:   rawMemory(base, nmemb*size),
		tmp:   make([]byte, size),
	}
	sort.Sort(sorter)
}

// Atof converts a C string to float64.
// C name: atof
func Atof(s int64) float64 {
	return Strtod(s, 0)
}

// Strtod converts a C string prefix to float64, updating *endptr if non-zero.
// C name: strtod
func Strtod(s, endptr int64) float64 {
	if s == 0 {
		if endptr != 0 {
			writeI64(endptr, s)
		}
		return 0
	}
	str := cString(s)
	i := 0
	for i < len(str) && isSpaceB(str[i]) {
		i++
	}
	v, n := parseFloatPrefix(str[i:])
	if n == 0 {
		if endptr != 0 {
			writeI64(endptr, s)
		}
		return 0
	}
	if endptr != 0 {
		writeI64(endptr, s+int64(i+n))
	}
	return v
}

// Strtof converts a C string prefix to float32 (returned as float64).
// C name: strtof
func Strtof(s, endptr int64) float64 {
	return float64(float32(Strtod(s, endptr)))
}

// Imaxabs returns |j|.
func Imaxabs(j int64) int64 { return Abs(j) }

// Strtoimax parses a signed intmax_t.
func Strtoimax(s, endptr, base int64) int64 { return Strtoll(s, endptr, base) }

// Strtoumax parses an unsigned uintmax_t.
func Strtoumax(s, endptr, base int64) int64 { return Strtoull(s, endptr, base) }

// ---------------------------------------------------------------------------
// Wide string functions (UTF-16 wchar_t = 2 bytes)
// ---------------------------------------------------------------------------

// Wcslen returns the number of uint16 code units before the NUL terminator.
// C name: wcslen
func Wcslen(s int64) int64 {
	if s == 0 {
		return 0
	}
	i := int64(0)
	for {
		v := binary.LittleEndian.Uint16(rawMemory(s+i*2, 2))
		if v == 0 {
			return i
		}
		i++
	}
}

// Wcscmp compares two NUL-terminated UTF-16 wide strings.
// C name: wcscmp
func Wcscmp(a, b int64) int64 {
	i := int64(0)
	for {
		ca := binary.LittleEndian.Uint16(rawMemory(a+i*2, 2))
		cb := binary.LittleEndian.Uint16(rawMemory(b+i*2, 2))
		if ca != cb {
			return int64(ca) - int64(cb)
		}
		if ca == 0 {
			return 0
		}
		i++
	}
}

// Wcscpy copies a NUL-terminated UTF-16 wide string from src to dst.
// C name: wcscpy
func Wcscpy(dst, src int64) int64 {
	n := (Wcslen(src) + 1) * 2
	copy(rawMemory(dst, n), rawMemory(src, n))
	return dst
}

// ---------------------------------------------------------------------------
// Original convenience functions (print_int, print_str, print_hex)
// ---------------------------------------------------------------------------

// PrintInt prints an integer followed by a newline.
// C name: print_int
func PrintInt(x int64) {
	fmt.Println(x)
}

// PrintStr prints a null-terminated string.
// C name: print_str
func PrintStr(s int64) {
	if s == 0 {
		fmt.Println("(null)")
		return
	}
	fmt.Println(cString(s))
}

// PrintHex prints an integer in hexadecimal followed by a newline.
// C name: print_hex
func PrintHex(x int64) {
	fmt.Printf("0x%x\n", x)
}


// ---------------------------------------------------------------------------
// Math functions
//
// These wrap Go's math package and are callable from C via extern declarations.
// ---------------------------------------------------------------------------

// Sqrt returns the square root of x.
// C name: sqrt
func Sqrt(x float64) float64 { return math.Sqrt(x) }

// Sin returns the sine of x (in radians).
// C name: sin
func Sin(x float64) float64 { return math.Sin(x) }

// Cos returns the cosine of x (in radians).
// C name: cos
func Cos(x float64) float64 { return math.Cos(x) }

// Tan returns the tangent of x (in radians).
// C name: tan
func Tan(x float64) float64 { return math.Tan(x) }

// Asin returns the arcsine of x.
// C name: asin
func Asin(x float64) float64 { return math.Asin(x) }

// Acos returns the arccosine of x.
// C name: acos
func Acos(x float64) float64 { return math.Acos(x) }

// Atan returns the arctangent of x.
// C name: atan
func Atan(x float64) float64 { return math.Atan(x) }

// Atan2 returns the arctangent of y/x.
// C name: atan2
func Atan2(y, x float64) float64 { return math.Atan2(y, x) }

// Exp returns e**x.
// C name: exp
func Exp(x float64) float64 { return math.Exp(x) }

// Log returns the natural logarithm of x.
// C name: log
func Log(x float64) float64 { return math.Log(x) }

// Log10 returns the base-10 logarithm of x.
// C name: log10
func Log10(x float64) float64 { return math.Log10(x) }

// Pow returns x**y.
// C name: pow
func Pow(x, y float64) float64 { return math.Pow(x, y) }

// Floor returns the greatest integer value less than or equal to x.
// C name: floor
func Floor(x float64) float64 { return math.Floor(x) }

// Ceil returns the least integer value greater than or equal to x.
// C name: ceil
func Ceil(x float64) float64 { return math.Ceil(x) }

// Fabs returns the absolute value of x.
// C name: fabs
func Fabs(x float64) float64 { return math.Abs(x) }

// Fmod returns the floating-point remainder of x/y.
// C name: fmod
func Fmod(x, y float64) float64 { return math.Mod(x, y) }

func Trunc(x float64) float64        { return math.Trunc(x) }
func Round(x float64) float64        { return math.Round(x) }
func Log2(x float64) float64         { return math.Log2(x) }
func Hypot(x, y float64) float64     { return math.Hypot(x, y) }
func Cbrt(x float64) float64         { return math.Cbrt(x) }
func Sinh(x float64) float64         { return math.Sinh(x) }
func Cosh(x float64) float64         { return math.Cosh(x) }
func Tanh(x float64) float64         { return math.Tanh(x) }
func Fmax(x, y float64) float64      { return math.Max(x, y) }
func Fmin(x, y float64) float64      { return math.Min(x, y) }
func Copysign(x, y float64) float64  { return math.Copysign(x, y) }
func Ldexp(x float64, e int64) float64 { return math.Ldexp(x, int(e)) }
func Isnan(x float64) int64 {
	if math.IsNaN(x) {
		return 1
	}
	return 0
}
func Isinf(x float64) int64 {
	if math.IsInf(x, 0) {
		return 1
	}
	return 0
}
func Isfinite(x float64) int64 {
	if !math.IsNaN(x) && !math.IsInf(x, 0) {
		return 1
	}
	return 0
}
