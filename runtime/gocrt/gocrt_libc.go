package gocrt

import (
	"io"
	"os"
	"os/exec"
	"runtime"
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

// Sscanf scans s according to format, writing through pointer args.
// Supports %d %i %u %x %ld %lld %s %c %n. Returns assignment count.
func Sscanf(s, format int64, args ...int64) int64 {
	if s == 0 || format == 0 {
		return 0
	}
	src := cString(s)
	fmtStr := cString(format)
	si := 0
	assigned := int64(0)
	argIdx := 0
	for fi := 0; fi < len(fmtStr); fi++ {
		fc := fmtStr[fi]
		if fc != '%' {
			if fc == ' ' || fc == '\t' || fc == '\n' {
				for si < len(src) && isSpaceB(src[si]) {
					si++
				}
				continue
			}
			if si >= len(src) || src[si] != fc {
				break
			}
			si++
			continue
		}
		fi++
		if fi >= len(fmtStr) {
			break
		}
		if fmtStr[fi] == '%' {
			if si >= len(src) || src[si] != '%' {
				break
			}
			si++
			continue
		}
		lenMod := ""
		if fmtStr[fi] == 'l' {
			if fi+1 < len(fmtStr) && fmtStr[fi+1] == 'l' {
				lenMod = "ll"
				fi += 2
			} else {
				lenMod = "l"
				fi++
			}
		} else if fmtStr[fi] == 'z' {
			lenMod = "z"
			fi++
		}
		if fi >= len(fmtStr) {
			break
		}
		spec := fmtStr[fi]
		if spec != 'n' {
			if spec != 'c' && spec != '[' {
				for si < len(src) && isSpaceB(src[si]) {
					si++
				}
			}
		}
		if argIdx >= len(args) && spec != 'n' && spec != '%' {
			break
		}
		dest := int64(0)
		if spec != '%' {
			if argIdx < len(args) {
				dest = args[argIdx]
			}
		}
		switch spec {
		case 'd', 'i', 'u', 'x', 'X':
			base := 10
			if spec == 'x' || spec == 'X' {
				base = 16
			}
			val, n := parseIntPrefix(src[si:], base)
			if n == 0 {
				return assigned
			}
			si += n
			storeInt(dest, val, lenMod)
			assigned++
			argIdx++
		case 's':
			if dest == 0 {
				return assigned
			}
			start := si
			for si < len(src) && !isSpaceB(src[si]) {
				si++
			}
			if si == start {
				return assigned
			}
			chunk := src[start:si]
			copy(rawMemory(dest, int64(len(chunk)+1)), append([]byte(chunk), 0))
			assigned++
			argIdx++
		case 'c':
			if dest == 0 || si >= len(src) {
				return assigned
			}
			rawMemory(dest, 1)[0] = src[si]
			si++
			assigned++
			argIdx++
		case 'n':
			if dest != 0 {
				storeInt(dest, int64(si), lenMod)
			}
			argIdx++
		default:
			return assigned
		}
	}
	return assigned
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
	if base == 16 && i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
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
	case "l", "ll", "z":
		*(*int64)(unsafe.Pointer(uintptr(dest))) = val
	default:
		*(*int32)(unsafe.Pointer(uintptr(dest))) = int32(val)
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
	if p, hit := getenvPin[key]; hit {
		return p
	}
	p := Malloc(int64(len(val) + 1))
	copy(rawMemory(p, int64(len(val)+1)), append([]byte(val), 0))
	getenvPin[key] = p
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
	*(*int32)(unsafe.Pointer(uintptr(addr))) = v
}

func getI32(addr int64) int32 {
	return *(*int32)(unsafe.Pointer(uintptr(addr)))
}

func Localtime(tptr int64) int64 {
	sec := time.Now().Unix()
	if tptr != 0 {
		sec = *(*int64)(unsafe.Pointer(uintptr(tptr)))
	}
	dest := int64(uintptr(unsafe.Pointer(&tmBuf[0])))
	writeTm(dest, time.Unix(sec, 0).Local())
	return dest
}

func Gmtime(tptr int64) int64 {
	sec := time.Now().Unix()
	if tptr != 0 {
		sec = *(*int64)(unsafe.Pointer(uintptr(tptr)))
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
