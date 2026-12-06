package gocrt

import (
	"encoding/binary"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// FILE* identities. stdin/stdout/stderr are the small integers 1/2/3 so they
// can be #define'd in stdio.h without emitting GLOBL symbols.
const (
	StdinFD  int64 = 1
	StdoutFD int64 = 2
	StderrFD int64 = 3
)

type cFile struct {
	f         *os.File
	ungot     int
	eof, err  bool
	closable  bool
}

var (
	filesMu   sync.Mutex
	files     = map[int64]*cFile{}
	nextFile  int64 = 4
	tmBuf     [64]byte
	ascBuf    [32]byte
	errBuf    [64]byte
	getenvMu  sync.Mutex
	getenvPin map[string]int64
)

func init() {
	files[StdinFD] = &cFile{f: os.Stdin, ungot: -1}
	files[StdoutFD] = &cFile{f: os.Stdout, ungot: -1}
	files[StderrFD] = &cFile{f: os.Stderr, ungot: -1}
	getenvPin = map[string]int64{}
}

func lookupFile(fp int64) *cFile {
	filesMu.Lock()
	defer filesMu.Unlock()
	return files[fp]
}

func Stdin() int64  { return StdinFD }
func Stdout() int64 { return StdoutFD }
func Stderr() int64 { return StderrFD }

// Fopen opens a file. mode is a C string: r/w/a and optional + and b.
func Fopen(path, mode int64) int64 {
	if path == 0 || mode == 0 {
		SetErrno(22) // EINVAL
		return 0
	}
	p := cString(path)
	m := cString(mode)
	if p == "" || m == "" {
		SetErrno(22)
		return 0
	}
	flag := 0
	hasPlus := false
	for i := 0; i < len(m); i++ {
		switch m[i] {
		case 'r':
			flag = os.O_RDONLY
		case 'w':
			flag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		case 'a':
			flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
		case '+':
			hasPlus = true
		}
	}
	if hasPlus {
		flag = (flag &^ os.O_RDONLY &^ os.O_WRONLY) | os.O_RDWR
		if flag&os.O_CREATE == 0 && (m[0] == 'w' || m[0] == 'a') {
			flag |= os.O_CREATE
		}
		if m[0] == 'w' {
			flag |= os.O_TRUNC
		}
		if m[0] == 'a' {
			flag |= os.O_APPEND
		}
		if m[0] == 'r' {
			flag = os.O_RDWR
		}
	}
	f, err := os.OpenFile(p, flag, 0644)
	if err != nil {
		if os.IsNotExist(err) {
			SetErrno(2) // ENOENT
		} else if os.IsPermission(err) {
			SetErrno(13) // EACCES
		} else {
			SetErrno(5) // EIO
		}
		return 0
	}
	filesMu.Lock()
	id := nextFile
	nextFile++
	files[id] = &cFile{f: f, ungot: -1, closable: true}
	filesMu.Unlock()
	return id
}

func Fclose(fp int64) int64 {
	cf := lookupFile(fp)
	if cf == nil {
		SetErrno(9) // EBADF
		return -1
	}
	if cf.closable && cf.f != nil {
		if err := cf.f.Close(); err != nil {
			SetErrno(5)
			return -1
		}
	}
	filesMu.Lock()
	delete(files, fp)
	filesMu.Unlock()
	return 0
}

func Fread(ptr, size, nmemb, fp int64) int64 {
	if size <= 0 || nmemb <= 0 || ptr == 0 {
		return 0
	}
	cf := lookupFile(fp)
	if cf == nil || cf.f == nil {
		return 0
	}
	n := size * nmemb
	buf := rawMemory(ptr, n)
	off := 0
	if cf.ungot >= 0 {
		buf[0] = byte(cf.ungot)
		cf.ungot = -1
		off = 1
	}
	got, err := cf.f.Read(buf[off:])
	got += off
	if err == io.EOF {
		cf.eof = true
	} else if err != nil {
		cf.err = true
		SetErrno(5)
	}
	return int64(got) / size
}

func Fwrite(ptr, size, nmemb, fp int64) int64 {
	if size <= 0 || nmemb <= 0 || ptr == 0 {
		return 0
	}
	cf := lookupFile(fp)
	if cf == nil || cf.f == nil {
		return 0
	}
	n := size * nmemb
	got, err := cf.f.Write(rawMemory(ptr, n))
	if err != nil {
		cf.err = true
		SetErrno(5)
	}
	return int64(got) / size
}

func Fgetc(fp int64) int64 {
	cf := lookupFile(fp)
	if cf == nil || cf.f == nil {
		return -1
	}
	if cf.ungot >= 0 {
		c := cf.ungot
		cf.ungot = -1
		return int64(c)
	}
	var b [1]byte
	n, err := cf.f.Read(b[:])
	if n == 0 || err != nil {
		if err == io.EOF {
			cf.eof = true
		} else if err != nil {
			cf.err = true
		}
		return -1
	}
	return int64(b[0])
}

func Fputc(c, fp int64) int64 {
	cf := lookupFile(fp)
	if cf == nil || cf.f == nil {
		return -1
	}
	_, err := cf.f.Write([]byte{byte(c)})
	if err != nil {
		cf.err = true
		return -1
	}
	return int64(byte(c))
}

func Fgets(s, n, fp int64) int64 {
	if s == 0 || n <= 1 {
		return 0
	}
	i := int64(0)
	limit := n - 1
	for i < limit {
		ch := Fgetc(fp)
		if ch < 0 {
			if i == 0 {
				return 0
			}
			break
		}
		rawMemory(s+i, 1)[0] = byte(ch)
		i++
		if ch == '\n' {
			break
		}
	}
	rawMemory(s+i, 1)[0] = 0
	return s
}

func Fputs(s, fp int64) int64 {
	if s == 0 {
		return -1
	}
	n := Strlen(s)
	w := Fwrite(s, 1, n, fp)
	if w != n {
		return -1
	}
	return 0
}

func Ungetc(c, fp int64) int64 {
	cf := lookupFile(fp)
	if cf == nil || c < 0 {
		return -1
	}
	cf.ungot = int(byte(c))
	cf.eof = false
	return int64(byte(c))
}

func Feof(fp int64) int64 {
	cf := lookupFile(fp)
	if cf == nil {
		return 0
	}
	if cf.eof {
		return 1
	}
	return 0
}

func Ferror(fp int64) int64 {
	cf := lookupFile(fp)
	if cf != nil && cf.err {
		return 1
	}
	return 0
}

func Clearerr(fp int64) {
	cf := lookupFile(fp)
	if cf != nil {
		cf.eof = false
		cf.err = false
	}
}

func Fflush(fp int64) int64 {
	cf := lookupFile(fp)
	if cf == nil || cf.f == nil {
		return 0
	}
	return 0
}

func Rewind(fp int64) {
	Fseek(fp, 0, 0)
	Clearerr(fp)
}

func Fseek(fp, offset, whence int64) int64 {
	cf := lookupFile(fp)
	if cf == nil || cf.f == nil {
		return -1
	}
	_, err := cf.f.Seek(offset, int(whence))
	if err != nil {
		cf.err = true
		return -1
	}
	cf.ungot = -1
	cf.eof = false
	return 0
}

func Ftell(fp int64) int64 {
	cf := lookupFile(fp)
	if cf == nil || cf.f == nil {
		return -1
	}
	off, err := cf.f.Seek(0, io.SeekCurrent)
	if err != nil {
		return -1
	}
	if cf.ungot >= 0 {
		off--
	}
	return off
}

func Fprintf(fp, format int64, args ...int64) int64 {
	out := formatC(format, args)
	if fp == StdoutFD {
		os.Stdout.WriteString(out)
		return int64(len(out))
	}
	if fp == StderrFD {
		os.Stderr.WriteString(out)
		return int64(len(out))
	}
	n := int64(len(out))
	if n == 0 {
		return 0
	}
	tmp := Malloc(n)
	copy(rawMemory(tmp, n), []byte(out))
	w := Fwrite(tmp, 1, n, fp)
	Free(tmp)
	return w
}

func Perror(s int64) {
	msg := Strerror(GetErrno())
	if s != 0 && Strlen(s) > 0 {
		os.Stderr.Write(rawMemory(s, Strlen(s)))
		os.Stderr.WriteString(": ")
	}
	os.Stderr.WriteString(cString(msg))
	os.Stderr.WriteString("\n")
}

func Remove(path int64) int64 {
	if err := os.Remove(cString(path)); err != nil {
		SetErrno(2)
		return -1
	}
	return 0
}

func Rename(oldp, newp int64) int64 {
	if err := os.Rename(cString(oldp), cString(newp)); err != nil {
		SetErrno(5)
		return -1
	}
	return 0
}

type scanSrc interface {
	peek() (byte, bool)
	next() (byte, bool)
	unread(b byte)
	pos() int
}

type strScanSrc struct {
	s string
	i int
}

func (r *strScanSrc) peek() (byte, bool) {
	if r.i >= len(r.s) {
		return 0, false
	}
	return r.s[r.i], true
}
func (r *strScanSrc) next() (byte, bool) {
	if r.i >= len(r.s) {
		return 0, false
	}
	b := r.s[r.i]
	r.i++
	return b, true
}
func (r *strScanSrc) unread(b byte) {
	if r.i > 0 {
		r.i--
	}
}
func (r *strScanSrc) pos() int { return r.i }

type fileScanSrc struct {
	fp   int64
	read int
	buf  []byte
}

func (r *fileScanSrc) peek() (byte, bool) {
	if len(r.buf) > 0 {
		return r.buf[len(r.buf)-1], true
	}
	ch := Fgetc(r.fp)
	if ch < 0 {
		return 0, false
	}
	r.buf = append(r.buf, byte(ch))
	return byte(ch), true
}
func (r *fileScanSrc) next() (byte, bool) {
	if len(r.buf) > 0 {
		b := r.buf[len(r.buf)-1]
		r.buf = r.buf[:len(r.buf)-1]
		r.read++
		return b, true
	}
	ch := Fgetc(r.fp)
	if ch < 0 {
		return 0, false
	}
	r.read++
	return byte(ch), true
}
func (r *fileScanSrc) unread(b byte) {
	r.buf = append(r.buf, b)
	if r.read > 0 {
		r.read--
	}
}
func (r *fileScanSrc) flushBack() {
	if len(r.buf) > 0 {
		// Push the last buffered byte back into cFile.ungot (standard 1-char lookahead)
		Ungetc(int64(r.buf[len(r.buf)-1]), r.fp)
		r.buf = nil
	}
}
func (r *fileScanSrc) pos() int { return r.read }

// Sscanf scans s according to format, writing through pointer args.
// Supports %d %i %u %o %x %X %f %lf %e %g %ld %lld %hd %hhd %s %c %n, width, and * suppression.
func Sscanf(s, format int64, args ...int64) int64 {
	if s == 0 || format == 0 {
		return 0
	}
	r := &strScanSrc{s: cString(s)}
	return scanCommon(r, cString(format), args)
}

// Fscanf scans from a FILE* stream according to format, writing through pointer args.
func Fscanf(fp, format int64, args ...int64) int64 {
	if fp == 0 || format == 0 {
		return -1
	}
	r := &fileScanSrc{fp: fp}
	n := scanCommon(r, cString(format), args)
	r.flushBack()
	if n == 0 {
		if _, ok := r.peek(); !ok {
			return -1
		}
		r.flushBack()
	}
	return n
}

func scanCommon(r scanSrc, fmtStr string, args []int64) int64 {
	assigned := int64(0)
	argIdx := 0
	for fi := 0; fi < len(fmtStr); fi++ {
		fc := fmtStr[fi]
		if fc != '%' {
			if isSpaceB(fc) {
				for {
					c, ok := r.peek()
					if !ok || !isSpaceB(c) {
						break
					}
					r.next()
				}
				continue
			}
			c, ok := r.next()
			if !ok || c != fc {
				if ok {
					r.unread(c)
				}
				break
			}
			continue
		}
		fi++
		if fi >= len(fmtStr) {
			break
		}
		if fmtStr[fi] == '%' {
			c, ok := r.next()
			if !ok || c != '%' {
				if ok {
					r.unread(c)
				}
				break
			}
			continue
		}
		suppress := false
		if fmtStr[fi] == '*' {
			suppress = true
			fi++
		}
		maxWidth := 0
		for fi < len(fmtStr) && fmtStr[fi] >= '0' && fmtStr[fi] <= '9' {
			maxWidth = maxWidth*10 + int(fmtStr[fi]-'0')
			fi++
		}
		lenMod := ""
		if fi < len(fmtStr) {
			switch fmtStr[fi] {
			case 'h':
				if fi+1 < len(fmtStr) && fmtStr[fi+1] == 'h' {
					lenMod = "hh"
					fi += 2
				} else {
					lenMod = "h"
					fi++
				}
			case 'l':
				if fi+1 < len(fmtStr) && fmtStr[fi+1] == 'l' {
					lenMod = "ll"
					fi += 2
				} else {
					lenMod = "l"
					fi++
				}
			case 'L', 'z', 't', 'j':
				lenMod = string(fmtStr[fi])
				fi++
			}
		}
		if fi >= len(fmtStr) {
			break
		}
		spec := fmtStr[fi]
		if spec != 'n' && spec != 'c' && spec != '[' {
			for {
				c, ok := r.peek()
				if !ok || !isSpaceB(c) {
					break
				}
				r.next()
			}
		}
		dest := int64(0)
		if !suppress && spec != '%' {
			if argIdx >= len(args) {
				break
			}
			dest = args[argIdx]
		}
		switch spec {
		case 'd', 'i', 'u', 'o', 'x', 'X':
			base := 10
			switch spec {
			case 'x', 'X':
				base = 16
			case 'o':
				base = 8
			case 'i':
				base = 0
			}
			tok := readIntToken(r, base, maxWidth)
			if tok == "" {
				return assigned
			}
			val, n := parseIntPrefix(tok, base)
			if n == 0 {
				return assigned
			}
			if !suppress {
				storeInt(dest, val, lenMod)
				assigned++
				argIdx++
			}
		case 'f', 'F', 'e', 'E', 'g', 'G':
			tok := readFloatToken(r, maxWidth)
			if tok == "" {
				return assigned
			}
			fv, err := strconv.ParseFloat(tok, 64)
			if err != nil {
				return assigned
			}
			if !suppress {
				if dest != 0 {
					if lenMod == "l" || lenMod == "ll" || lenMod == "L" {
						writeI64(dest, int64(math.Float64bits(fv)))
					} else {
						putI32(dest, int32(math.Float32bits(float32(fv))))
					}
				}
				assigned++
				argIdx++
			}
		case 's':
			var buf strings.Builder
			for maxWidth == 0 || buf.Len() < maxWidth {
				c, ok := r.peek()
				if !ok || isSpaceB(c) {
					break
				}
				r.next()
				buf.WriteByte(c)
			}
			if buf.Len() == 0 {
				return assigned
			}
			if !suppress {
				if dest != 0 {
					chunk := buf.String()
					copy(rawMemory(dest, int64(len(chunk)+1)), append([]byte(chunk), 0))
				}
				assigned++
				argIdx++
			}
		case 'c':
			count := maxWidth
			if count == 0 {
				count = 1
			}
			var buf []byte
			for k := 0; k < count; k++ {
				c, ok := r.next()
				if !ok {
					break
				}
				buf = append(buf, c)
			}
			if len(buf) == 0 {
				return assigned
			}
			if !suppress {
				if dest != 0 {
					copy(rawMemory(dest, int64(len(buf))), buf)
				}
				assigned++
				argIdx++
			}
		case 'n':
			if !suppress {
				if dest != 0 {
					storeInt(dest, int64(r.pos()), lenMod)
				}
				argIdx++
			}
		default:
			return assigned
		}
	}
	return assigned
}

func readIntToken(r scanSrc, base, maxWidth int) string {
	var b strings.Builder
	lim := func() bool { return maxWidth > 0 && b.Len() >= maxWidth }
	if !lim() {
		if c, ok := r.peek(); ok && (c == '+' || c == '-') {
			r.next()
			b.WriteByte(c)
		}
	}
	effBase := base
	if !lim() {
		if c, ok := r.peek(); ok && c == '0' {
			r.next()
			b.WriteByte(c)
			if !lim() {
				if c2, ok2 := r.peek(); ok2 && (c2 == 'x' || c2 == 'X') && (base == 0 || base == 16) {
					r.next()
					b.WriteByte(c2)
					effBase = 16
				} else if base == 0 {
					effBase = 8
				}
			}
		} else if base == 0 {
			effBase = 10
		}
	}
	for !lim() {
		c, ok := r.peek()
		if !ok {
			break
		}
		d := hexDigit(c)
		if d < 0 || int(d) >= effBase {
			break
		}
		r.next()
		b.WriteByte(c)
	}
	return b.String()
}

func readFloatToken(r scanSrc, maxWidth int) string {
	var b strings.Builder
	lim := func() bool { return maxWidth > 0 && b.Len() >= maxWidth }
	if !lim() {
		if c, ok := r.peek(); ok && (c == '+' || c == '-') {
			r.next()
			b.WriteByte(c)
		}
	}
	hasDigits := false
	for !lim() {
		c, ok := r.peek()
		if !ok || c < '0' || c > '9' {
			break
		}
		r.next()
		b.WriteByte(c)
		hasDigits = true
	}
	if !lim() {
		if c, ok := r.peek(); ok && c == '.' {
			r.next()
			b.WriteByte(c)
			for !lim() {
				c2, ok2 := r.peek()
				if !ok2 || c2 < '0' || c2 > '9' {
					break
				}
				r.next()
				b.WriteByte(c2)
				hasDigits = true
			}
		}
	}
	if !hasDigits {
		return ""
	}
	if !lim() {
		if c, ok := r.peek(); ok && (c == 'e' || c == 'E') {
			r.next()
			b.WriteByte(c)
			if !lim() {
				if cs, oks := r.peek(); oks && (cs == '+' || cs == '-') {
					r.next()
					b.WriteByte(cs)
				}
			}
			for !lim() {
				cd, okd := r.peek()
				if !okd || cd < '0' || cd > '9' {
					break
				}
				r.next()
				b.WriteByte(cd)
			}
		}
	}
	return b.String()
}

func parseFloatPrefix(s string) (float64, int) {
	r := &strScanSrc{s: s}
	tok := readFloatToken(r, 0)
	if tok == "" {
		return 0, 0
	}
	v, err := strconv.ParseFloat(tok, 64)
	if err != nil {
		return 0, 0
	}
	return v, r.i
}

func isSpaceB(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

func parseIntPrefix(s string, base int) (int64, int) {
	i := 0
	neg := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		neg = s[i] == '-'
		i++
	}
	if base == 0 {
		if i < len(s) && s[i] == '0' {
			if i+1 < len(s) && (s[i+1] == 'x' || s[i+1] == 'X') {
				base = 16
				i += 2
			} else {
				base = 8
			}
		} else {
			base = 10
		}
	} else if base == 16 && i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		i += 2
	}
	start := i
	var v int64
	for i < len(s) {
		d := hexDigit(s[i])
		if d < 0 || int(d) >= base {
			break
		}
		v = v*int64(base) + d
		i++
	}
	if i == start {
		return 0, 0
	}
	if neg {
		v = -v
	}
	return v, i
}

func storeInt(dest, val int64, lenMod string) {
	if dest == 0 {
		return
	}
	switch lenMod {
	case "hh":
		rawMemory(dest, 1)[0] = byte(val)
	case "h":
		binary.LittleEndian.PutUint16(rawMemory(dest, 2), uint16(val))
	case "l", "ll", "z", "t", "j":
		writeI64(dest, val)
	default:
		putI32(dest, int32(val))
	}
}

func Strerror(errnum int64) int64 {
	msg := errnoText(errnum)
	n := copy(errBuf[:], msg)
	errBuf[n] = 0
	return int64(uintptr(unsafe.Pointer(&errBuf[0])))
}

func errnoText(n int64) string {
	switch n {
	case 0:
		return "Success"
	case 1:
		return "Operation not permitted"
	case 2:
		return "No such file or directory"
	case 5:
		return "Input/output error"
	case 9:
		return "Bad file descriptor"
	case 12:
		return "Cannot allocate memory"
	case 13:
		return "Permission denied"
	case 17:
		return "File exists"
	case 22:
		return "Invalid argument"
	case 28:
		return "No space left on device"
	case 34:
		return "Numerical result out of range"
	default:
		return "Unknown error"
	}
}

// ----- string extras -----

func Strrchr(s, c int64) int64 {
	if s == 0 {
		return 0
	}
	n := Strlen(s)
	want := byte(c)
	for i := n; i >= 0; i-- {
		if rawMemory(s+i, 1)[0] == want {
			return s + i
		}
	}
	return 0
}

func Memchr(s, c, n int64) int64 {
	if s == 0 || n <= 0 {
		return 0
	}
	b := rawMemory(s, n)
	for i := int64(0); i < n; i++ {
		if b[i] == byte(c) {
			return s + i
		}
	}
	return 0
}

func Strnlen(s, maxlen int64) int64 {
	if s == 0 || maxlen <= 0 {
		return 0
	}
	i := int64(0)
	for i < maxlen && rawMemory(s+i, 1)[0] != 0 {
		i++
	}
	return i
}

func Strndup(s, n int64) int64 {
	if s == 0 {
		return 0
	}
	l := Strnlen(s, n)
	p := Malloc(l + 1)
	if p == 0 {
		return 0
	}
	copy(rawMemory(p, l), rawMemory(s, l))
	rawMemory(p+l, 1)[0] = 0
	return p
}

func Strspn(s, accept int64) int64 {
	if s == 0 {
		return 0
	}
	i := int64(0)
	for {
		c := rawMemory(s+i, 1)[0]
		if c == 0 {
			return i
		}
		if Strchr(accept, int64(c)) == 0 {
			return i
		}
		i++
	}
}

func Strcspn(s, reject int64) int64 {
	if s == 0 {
		return 0
	}
	i := int64(0)
	for {
		c := rawMemory(s+i, 1)[0]
		if c == 0 {
			return i
		}
		if Strchr(reject, int64(c)) != 0 {
			return i
		}
		i++
	}
}

func Strpbrk(s, accept int64) int64 {
	if s == 0 {
		return 0
	}
	n := Strcspn(s, accept)
	if rawMemory(s+n, 1)[0] == 0 {
		return 0
	}
	return s + n
}

func Strcasecmp(a, b int64) int64 {
	for {
		ca := ToLower(int64(rawMemory(a, 1)[0]))
		cb := ToLower(int64(rawMemory(b, 1)[0]))
		if ca != cb {
			return ca - cb
		}
		if ca == 0 {
			return 0
		}
		a++
		b++
	}
}

// ----- ctype extras -----

func IsAlnum(c int64) int64 {
	if IsAlpha(c) != 0 || IsDigit(c) != 0 {
		return 1
	}
	return 0
}
func IsUpper(c int64) int64 {
	if c >= 'A' && c <= 'Z' {
		return 1
	}
	return 0
}
func IsLower(c int64) int64 {
	if c >= 'a' && c <= 'z' {
		return 1
	}
	return 0
}
func IsXdigit(c int64) int64 {
	if IsDigit(c) != 0 || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
		return 1
	}
	return 0
}
func IsPrint(c int64) int64 {
	if c >= 0x20 && c <= 0x7e {
		return 1
	}
	return 0
}
func IsGraph(c int64) int64 {
	if c >= 0x21 && c <= 0x7e {
		return 1
	}
	return 0
}
func IsCntrl(c int64) int64 {
	if (c >= 0 && c < 0x20) || c == 0x7f {
		return 1
	}
	return 0
}
func IsPunct(c int64) int64 {
	if IsGraph(c) != 0 && IsAlnum(c) == 0 {
		return 1
	}
	return 0
}
func IsBlank(c int64) int64 {
	if c == ' ' || c == '\t' {
		return 1
	}
	return 0
}

// ----- stdlib extras -----

func Getenv(name int64) int64 {
	if name == 0 {
		return 0
	}
	key := cString(name)
	val, ok := os.LookupEnv(key)
	if !ok {
		return 0
	}
	getenvMu.Lock()
	if p, hit := getenvPin[key]; hit {
		getenvMu.Unlock()
		return p
	}
	getenvMu.Unlock()
	p := Malloc(int64(len(val) + 1))
	copy(rawMemory(p, int64(len(val)+1)), append([]byte(val), 0))
	getenvMu.Lock()
	if existing, hit := getenvPin[key]; hit {
		getenvMu.Unlock()
		Free(p)
		return existing
	}
	getenvPin[key] = p
	getenvMu.Unlock()
	return p
}

func System(cmd int64) int64 {
	if cmd == 0 {
		return 1
	}
	line := cString(cmd)
	var c *exec.Cmd
	if runtime.GOOS == "windows" {
		c = exec.Command("cmd", "/c", line)
	} else {
		c = exec.Command("sh", "-c", line)
	}
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Stdin = os.Stdin
	if err := c.Run(); err != nil {
		return 1
	}
	return 0
}

// ----- time -----

func writeTm(dest int64, t time.Time) {
	if dest == 0 {
		return
	}
	// struct tm with int fields at 4-byte offsets (gocc layout).
	putI32(dest+0, int32(t.Second()))
	putI32(dest+4, int32(t.Minute()))
	putI32(dest+8, int32(t.Hour()))
	putI32(dest+12, int32(t.Day()))
	putI32(dest+16, int32(t.Month()-1))
	putI32(dest+20, int32(t.Year()-1900))
	putI32(dest+24, int32(t.Weekday()))
	putI32(dest+28, int32(t.YearDay()-1))
	_, off := t.Zone()
	dst := int32(0)
	if off != 0 {
		dst = -1
	}
	if t.IsDST() {
		dst = 1
	}
	putI32(dest+32, dst)
}

func putI32(addr int64, v int32) {
	binary.LittleEndian.PutUint32(rawMemory(addr, 4), uint32(v))
}

func getI32(addr int64) int32 {
	return int32(binary.LittleEndian.Uint32(rawMemory(addr, 4)))
}

func Localtime(tptr int64) int64 {
	sec := time.Now().Unix()
	if tptr != 0 {
		sec = readI64(tptr)
	}
	dest := int64(uintptr(unsafe.Pointer(&tmBuf[0])))
	writeTm(dest, time.Unix(sec, 0).Local())
	return dest
}

func Gmtime(tptr int64) int64 {
	sec := time.Now().Unix()
	if tptr != 0 {
		sec = readI64(tptr)
	}
	dest := int64(uintptr(unsafe.Pointer(&tmBuf[0])))
	writeTm(dest, time.Unix(sec, 0).UTC())
	return dest
}

func Mktime(tm int64) int64 {
	if tm == 0 {
		return -1
	}
	year := int(getI32(tm+20)) + 1900
	mon := time.Month(getI32(tm+16) + 1)
	t := time.Date(year, mon, int(getI32(tm+12)), int(getI32(tm+8)),
		int(getI32(tm+4)), int(getI32(tm+0)), 0, time.Local)
	return t.Unix()
}

func Asctime(tm int64) int64 {
	if tm == 0 {
		return 0
	}
	wdays := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	mons := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	w := int(getI32(tm + 24))
	m := int(getI32(tm + 16))
	if w < 0 || w > 6 {
		w = 0
	}
	if m < 0 || m > 11 {
		m = 0
	}
	s := wdays[w] + " " + mons[m]
	s += " "
	s += two(int(getI32(tm + 12)))
	s += " "
	s += two(int(getI32(tm + 8)))
	s += ":"
	s += two(int(getI32(tm + 4)))
	s += ":"
	s += two(int(getI32(tm + 0)))
	s += " "
	s += four(int(getI32(tm+20)) + 1900)
	s += "\n"
	copy(ascBuf[:], s)
	ascBuf[len(s)] = 0
	return int64(uintptr(unsafe.Pointer(&ascBuf[0])))
}

func two(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string([]byte{byte('0' + n/10), byte('0' + n%10)})
}

func four(n int) string {
	return string([]byte{
		byte('0' + (n/1000)%10),
		byte('0' + (n/100)%10),
		byte('0' + (n/10)%10),
		byte('0' + n%10),
	})
}

func Ctime(tptr int64) int64 {
	return Asctime(Localtime(tptr))
}
