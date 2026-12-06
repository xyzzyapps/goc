package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGoccFlagsAndErrors(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--version"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "gocc ") {
		t.Fatalf("--version: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--help"}, nil, &out, &errBuf); code != 0 || !strings.Contains(errBuf.String(), "Usage:") {
		t.Fatalf("--help: code=%d err=%q", code, errBuf.String())
	}

	// Invalid buildmode must fail
	errBuf.Reset()
	if code := run([]string{"--go", "-buildmode", "bogus", "-"}, strings.NewReader("int f(void){return 0;}"), &out, &errBuf); code == 0 {
		t.Fatal("expected failure for invalid -buildmode")
	}

	// Missing argument for -o
	errBuf.Reset()
	if code := run([]string{"-o"}, nil, &out, &errBuf); code == 0 {
		t.Fatal("expected failure for missing -o arg")
	}
}

func TestGoccStdinGoAndAsmModes(t *testing.T) {
	src := "#define VAL 42\nint answer(void) { return VAL; }\n"

	var out, errBuf bytes.Buffer
	code := run([]string{"--go", "-", "-o", "-"}, strings.NewReader(src), &out, &errBuf)
	if code != 0 {
		t.Fatalf("--go stdin failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "TEXT ·answer(SB)") || !strings.Contains(out.String(), "$42") {
		t.Fatalf("unexpected Go asm:\n%s", out.String())
	}

	// Native -S should default to .s output file
	dir := t.TempDir()
	cPath := filepath.Join(dir, "sample.c")
	if err := os.WriteFile(cPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-S", cPath}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("-S failed: %s", errBuf.String())
	}
	sPath := filepath.Join(dir, "sample.s")
	b, err := os.ReadFile(sPath)
	if err != nil {
		t.Fatalf("expected %s to exist: %v", sPath, err)
	}
	if !strings.Contains(string(b), "answer:") {
		t.Fatalf("missing answer: in %s", string(b))
	}
}

func TestGoccSeparateCompileAndLink(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.c")
	bPath := filepath.Join(dir, "b.c")
	if err := os.WriteFile(aPath, []byte("int helper(int x) { return x * 3 + 1; }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte("int helper(int x); int putchar(int c); int main(void) { putchar('0' + helper(2)); return 0; }\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	ao := filepath.Join(dir, "a.o")
	bo := filepath.Join(dir, "b.o")
	if code := run([]string{"-c", aPath, "-o", ao}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("-c a.c failed: %s", errBuf.String())
	}
	if code := run([]string{"-c", bPath, "-o", bo}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("-c b.c failed: %s", errBuf.String())
	}

	exePath := filepath.Join(dir, "app.exe")
	if code := run([]string{ao, bo, "-o", exePath}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("link failed: %s", errBuf.String())
	}

	// Verify Console subsystem (3), NOT GUI (2)
	peBytes, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatal(err)
	}
	peOff := binary.LittleEndian.Uint32(peBytes[0x3c:])
	sub := binary.LittleEndian.Uint16(peBytes[peOff+24+68:])
	if sub != 3 {
		t.Fatalf("console app linked with subsystem %d, want 3", sub)
	}

	if runtime.GOOS == "windows" {
		res, err := exec.Command(exePath).CombinedOutput()
		if err != nil {
			t.Fatalf("run app.exe failed: %v\n%s", err, res)
		}
		if string(res) != "7" {
			t.Fatalf("got %q, want %q", string(res), "7")
		}
	}
}

func TestGoccGoOneCommandAndLinuxELF(t *testing.T) {
	dir := t.TempDir()
	cPath := filepath.Join(dir, "hello.c")
	cSrc := `#include <stdio.h>
int main(int argc, char **argv) {
    printf("argc=%d arg1=%s\n", argc, argc > 1 ? argv[1] : "none");
    return 0;
}
`
	if err := os.WriteFile(cPath, []byte(cSrc), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. One-command Go-toolchain executable build + execution
	exePath := filepath.Join(dir, "hello"+exeSuffix())
	var out, errBuf bytes.Buffer
	if code := run([]string{"--go", cPath, "-o", exePath}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("gocc --go exe build failed: %s", errBuf.String())
	}
	res, err := exec.Command(exePath, "goc").CombinedOutput()
	if err != nil {
		t.Fatalf("run go-built exe failed: %v\n%s", err, res)
	}
	if strings.TrimSpace(string(res)) != "argc=2 arg1=goc" {
		t.Fatalf("got %q, want %q", string(res), "argc=2 arg1=goc")
	}

	// 2. -emit-go-bridge alongside --go .s output
	sPath := filepath.Join(dir, "hello.s")
	bPath := filepath.Join(dir, "bridge.go")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--go", "-emit-go-bridge", bPath, cPath, "-o", sPath}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("gocc --go -emit-go-bridge failed: %s", errBuf.String())
	}
	bridgeBytes, err := os.ReadFile(bPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bridgeBytes), "gocrt.PrintfV") || !strings.Contains(string(bridgeBytes), "goc_c_main") {
		t.Fatalf("unexpected bridge:\n%s", string(bridgeBytes))
	}

	// 3. Built-in native Linux ELF64 linking via -target linux
	elfSrcPath := filepath.Join(dir, "pure.c")
	if err := os.WriteFile(elfSrcPath, []byte("int main(void) { return 42; }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	elfPath := filepath.Join(dir, "pure_linux")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-target", "linux", elfSrcPath, "-o", elfPath}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("gocc -target linux failed: %s", errBuf.String())
	}
	elfBytes, err := os.ReadFile(elfPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(elfBytes) < 64 || !bytes.Equal(elfBytes[:4], []byte{0x7F, 'E', 'L', 'F'}) {
		t.Fatalf("expected valid ELF64 header, got %x", elfBytes[:4])
	}

	// 4. Cross-compiling C to Linux ELF64 via Go toolchain (`gocc --go -target linux`)
	goLinuxPath := filepath.Join(dir, "hello_linux")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--go", "-target", "linux", cPath, "-o", goLinuxPath}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("gocc --go -target linux failed: %s", errBuf.String())
	}
	goElf, err := os.ReadFile(goLinuxPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(goElf) < 64 || !bytes.Equal(goElf[:4], []byte{0x7F, 'E', 'L', 'F'}) {
		t.Fatalf("expected valid Go-compiled Linux ELF, got %x", goElf[:4])
	}
}
