package gocrt

import (
	"encoding/binary"
	"math"
	"testing"
	"unsafe"
)

func cstr(s string) (int64, func()) {
	b := append([]byte(s), 0)
	p := int64(uintptr(unsafe.Pointer(&b[0])))
	return p, func() { _ = b }
}

func TestSprintfFormats(t *testing.T) {
	fmtPtr, done := cstr("%d %ld %lld %zu %p %x %s")
	defer done()
	argS, done2 := cstr("ok")
	defer done2()
	buf := make([]byte, 128)
	dest := int64(uintptr(unsafe.Pointer(&buf[0])))
	n := Sprintf(dest, fmtPtr, 42, 7, 99, 8, 0x10, 0xab, argS)
	got := cString(dest)
	if n <= 0 {
		t.Fatalf("sprintf returned %d", n)
	}
	if got != "42 7 99 8 0x10 ab ok" {
		t.Fatalf("got %q", got)
	}
}

func TestSnprintfTruncates(t *testing.T) {
	fmtPtr, done := cstr("hello")
	defer done()
	buf := make([]byte, 8)
	dest := int64(uintptr(unsafe.Pointer(&buf[0])))
	n := Snprintf(dest, 4, fmtPtr)
	if n != 5 {
		t.Fatalf("snprintf should return untruncated length, got %d", n)
	}
	if cString(dest) != "hel" {
		t.Fatalf("got %q", cString(dest))
	}
}

func TestStrtok(t *testing.T) {
	s := append([]byte("a,b,c"), 0)
	d := append([]byte(","), 0)
	sp := int64(uintptr(unsafe.Pointer(&s[0])))
	dp := int64(uintptr(unsafe.Pointer(&d[0])))
	t1 := Strtok(sp, dp)
	t2 := Strtok(0, dp)
	t3 := Strtok(0, dp)
	t4 := Strtok(0, dp)
	if cString(t1) != "a" || cString(t2) != "b" || cString(t3) != "c" {
		t.Fatalf("tokens %q %q %q", cString(t1), cString(t2), cString(t3))
	}
	if t4 != 0 {
		t.Fatalf("expected 0 after last token")
	}
}

func TestSscanf(t *testing.T) {
	src, d1 := cstr("42 hello")
	defer d1()
	fmtp, d2 := cstr("%d %s")
	defer d2()
	var num int32
	buf := make([]byte, 16)
	np := int64(uintptr(unsafe.Pointer(&num)))
	sp := int64(uintptr(unsafe.Pointer(&buf[0])))
	n := Sscanf(src, fmtp, np, sp)
	if n != 2 || num != 42 || cString(sp) != "hello" {
		t.Fatalf("sscanf n=%d num=%d s=%q", n, num, cString(sp))
	}
}

func TestStrrchrMemchr(t *testing.T) {
	s, done := cstr("abca")
	defer done()
	p := Strrchr(s, 'a')
	if p == 0 || cString(p) != "a" {
		t.Fatalf("strrchr got %q", cString(p))
	}
	m := Memchr(s, 'c', 4)
	if m == 0 || rawMemory(m, 1)[0] != 'c' {
		t.Fatalf("memchr failed")
	}
}

func TestFopenRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/t.txt"
	pp, d1 := cstr(path)
	defer d1()
	wm, d2 := cstr("w")
	defer d2()
	rm, d3 := cstr("r")
	defer d3()
	fp := Fopen(pp, wm)
	if fp == 0 {
		t.Fatal("fopen write failed")
	}
	msg, d4 := cstr("hi")
	defer d4()
	if Fwrite(msg, 1, 2, fp) != 2 {
		t.Fatal("fwrite")
	}
	Fclose(fp)
	fp = Fopen(pp, rm)
	if fp == 0 {
		t.Fatal("fopen read failed")
	}
	buf := make([]byte, 8)
	bp := int64(uintptr(unsafe.Pointer(&buf[0])))
	n := Fread(bp, 1, 2, fp)
	Fclose(fp)
	if n != 2 || buf[0] != 'h' || buf[1] != 'i' {
		t.Fatalf("fread n=%d %q", n, buf[:2])
	}
}

func TestCtypeExtras(t *testing.T) {
	if IsAlnum('A') == 0 || IsXdigit('f') == 0 || IsBlank('\t') == 0 {
		t.Fatal("ctype extras")
	}
	if IsPunct(',') == 0 || IsCntrl(7) == 0 {
		t.Fatal("ispunct/iscntrl")
	}
}

func TestSprintfFloatAndFlags(t *testing.T) {
	fmtPtr, d1 := cstr("%.2f %04d %-5s %x")
	defer d1()
	sArg, d2 := cstr("hi")
	defer d2()
	buf := make([]byte, 128)
	dest := int64(uintptr(unsafe.Pointer(&buf[0])))
	piBits := int64(math.Float64bits(3.14159))
	n := Sprintf(dest, fmtPtr, piBits, 7, sArg, -1)
	if n <= 0 {
		t.Fatalf("sprintf returned %d", n)
	}
	got := cString(dest)
	if got != "3.14 0007 hi    ffffffff" {
		t.Fatalf("got %q", got)
	}
}

func TestSprintfVAndSscanfFloat(t *testing.T) {
	fmtPtr, d1 := cstr("x=%.1f y=%d")
	defer d1()
	args := []int64{int64(math.Float64bits(2.5)), 99}
	buf := make([]byte, 64)
	dest := int64(uintptr(unsafe.Pointer(&buf[0])))
	argsPtr := int64(uintptr(unsafe.Pointer(&args[0])))
	SprintfV(dest, fmtPtr, int64(len(args)), argsPtr)
	if got := cString(dest); got != "x=2.5 y=99" {
		t.Fatalf("SprintfV got %q", got)
	}

	sfmt, d2 := cstr("x=%lf y=%d")
	defer d2()
	var dv float64
	var iv int32
	scanArgs := []int64{int64(uintptr(unsafe.Pointer(&dv))), int64(uintptr(unsafe.Pointer(&iv)))}
	gotN := SscanfV(dest, sfmt, 2, int64(uintptr(unsafe.Pointer(&scanArgs[0]))))
	if gotN != 2 || dv != 2.5 || iv != 99 {
		t.Fatalf("SscanfV got n=%d dv=%v iv=%d", gotN, dv, iv)
	}
}

func TestFscanfAndStrtod(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/scan.txt"
	pp, d1 := cstr(path)
	defer d1()
	wm, d2 := cstr("w")
	defer d2()
	rm, d3 := cstr("r")
	defer d3()
	fp := Fopen(pp, wm)
	if fp == 0 {
		t.Fatal("fopen w")
	}
	line, d4 := cstr("42 3.25 hello\n")
	defer d4()
	Fputs(line, fp)
	Fclose(fp)

	fp = Fopen(pp, rm)
	if fp == 0 {
		t.Fatal("fopen r")
	}
	fstr, d5 := cstr("%d %lf %s")
	defer d5()
	var iv int32
	var dv float64
	sbuf := make([]byte, 32)
	n := Fscanf(fp, fstr, int64(uintptr(unsafe.Pointer(&iv))), int64(uintptr(unsafe.Pointer(&dv))), int64(uintptr(unsafe.Pointer(&sbuf[0]))))
	Fclose(fp)
	if n != 3 || iv != 42 || dv != 3.25 || cString(int64(uintptr(unsafe.Pointer(&sbuf[0])))) != "hello" {
		t.Fatalf("fscanf n=%d iv=%d dv=%v s=%q", n, iv, dv, cString(int64(uintptr(unsafe.Pointer(&sbuf[0])))))
	}

	ds, d6 := cstr("  -12.5e1abc")
	defer d6()
	var end int64
	fv := Strtod(ds, int64(uintptr(unsafe.Pointer(&end))))
	if fv != -125.0 || cString(end) != "abc" {
		t.Fatalf("strtod got %v rest=%q", fv, cString(end))
	}
}

func TestWideStrings(t *testing.T) {
	w := make([]byte, 12)
	binary.LittleEndian.PutUint16(w[0:2], 'h')
	binary.LittleEndian.PutUint16(w[2:4], 'i')
	binary.LittleEndian.PutUint16(w[4:6], 0)
	wp := int64(uintptr(unsafe.Pointer(&w[0])))
	if Wcslen(wp) != 2 {
		t.Fatalf("wcslen=%d", Wcslen(wp))
	}
	dst := make([]byte, 12)
	dp := int64(uintptr(unsafe.Pointer(&dst[0])))
	Wcscpy(dp, wp)
	if Wcscmp(dp, wp) != 0 {
		t.Fatal("wcscmp mismatch")
	}
}
