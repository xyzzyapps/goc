package gocrt

import (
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
