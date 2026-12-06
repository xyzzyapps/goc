package staticlink_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"goc/tests/harness"
)

func TestMultiTUStaticScoping(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.c")
	bPath := filepath.Join(dir, "b.c")
	mPath := filepath.Join(dir, "main.c")

	if err := os.WriteFile(aPath, []byte(`
static int secret = 10;
static int compute(int x) { return x + secret; }
int from_a(int x) { secret += 1; return compute(x); }
`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte(`
static int secret = 100;
static int compute(int x) { return x * secret; }
int from_b(int x) { secret += 5; return compute(x); }
`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mPath, []byte(`
#include <stdio.h>
extern int from_a(int x);
extern int from_b(int x);
int main(void) {
    int a1 = from_a(5);   /* secret=11 => 16 */
    int b1 = from_b(2);   /* secret=105 => 210 */
    int a2 = from_a(5);   /* secret=12 => 17 */
    printf("%d %d %d\n", a1, b1, a2);
    return (a1 == 16 && b1 == 210 && a2 == 17) ? 0 : 1;
}
`), 0644); err != nil {
		t.Fatal(err)
	}

	want := "16 210 17\n"
	for _, backend := range harness.AllBackends() {
		backend := backend
		t.Run(string(backend), func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend: backend,
				Sources: []string{aPath, bPath, mPath},
			})
			harness.CheckResult(t, res, 0, &want, "")
		})
	}
}

func TestNativeStaticArchiveSelectiveLinking(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("native x86-64 linking test requires windows or linux")
	}
	gocc := harness.BuildGocc(t)
	dir := t.TempDir()

	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	runGocc := func(args ...string) {
		t.Helper()
		cmd := exec.Command(gocc, args...)
		cmd.Dir = harness.FindRepoRoot()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("gocc %v failed: %v\n%s", args, err, string(out))
		}
	}

	aC := write("a.c", `int lib_add(int x, int y) { return x + y; }`)
	bC := write("b.c", `extern int lib_add(int, int); int lib_double_add(int x, int y) { return lib_add(x, y) * 2; }`)
	deadC := write("dead.c", `extern int missing_symbol_never_called(void); int dead_fn(void) { return missing_symbol_never_called(); }`)
	mainC := write("main.c", `
#include <stdio.h>
extern int lib_double_add(int, int);
int main(void) {
    int r = lib_double_add(10, 11);
    printf("arch=%d\n", r);
    return r == 42 ? 0 : 1;
}
`)

	aO := filepath.Join(dir, "a.o")
	bO := filepath.Join(dir, "b.o")
	deadO := filepath.Join(dir, "dead.o")
	libA := filepath.Join(dir, "libmath.a")
	exePath := filepath.Join(dir, "app.exe")
	if runtime.GOOS != "windows" {
		exePath = filepath.Join(dir, "app")
	}

	runGocc("-c", aC, "-o", aO)
	runGocc("-c", bC, "-o", bO)
	runGocc("-c", deadC, "-o", deadO)
	runGocc("-ar", "rcs", libA, aO, bO, deadO)
	// Linking main.c against libmath.a pulls in b.o and transitively a.o,
	// while skipping dead.o (which references missing_symbol_never_called)!
	runGocc(mainC, libA, "-o", exePath)

	out, err := exec.Command(exePath).CombinedOutput()
	if err != nil {
		t.Fatalf("exec %s failed: %v\n%s", exePath, err, string(out))
	}
	if got := harness.NormalizeNewlines(string(out)); got != "arch=42\n" {
		t.Fatalf("got %q, want %q", got, "arch=42\n")
	}
}

func TestGoStyleStaticPackageEmission(t *testing.T) {
	gocc := harness.BuildGocc(t)
	dir := t.TempDir()
	libC := filepath.Join(dir, "hashlib.c")
	if err := os.WriteFile(libC, []byte(`
#include <stdint.h>

static uint32_t rotl32(uint32_t x, int r) {
    return (x << r) | (x >> (32 - r));
}

int mix_pair(int a, int b) {
    uint32_t h = (uint32_t)a ^ rotl32((uint32_t)b, 7);
    return (int)(h & 0x7FFFFFFFu);
}

int fib(int n) {
    if (n <= 1) return n;
    return fib(n - 1) + fib(n - 2);
}
`), 0644); err != nil {
		t.Fatal(err)
	}

	pkgDir := filepath.Join(dir, "clib")
	cmd := exec.Command(gocc, "--go", "-emit-go-pkg", pkgDir, "-pkg", "clib", libC)
	cmd.Dir = harness.FindRepoRoot()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gocc -emit-go-pkg failed: %v\n%s", err, string(out))
	}

	goVer := strings.TrimPrefix(runtime.Version(), "go")
	if i := strings.IndexByte(goVer, ' '); i > 0 {
		goVer = goVer[:i]
	}
	goMod := "module demo\n\ngo " + goVer + "\n\nrequire goc v0.0.0\n\nreplace goc => " +
		filepath.ToSlash(harness.FindRepoRoot()) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644); err != nil {
		t.Fatal(err)
	}
	mainGo := `package main

import (
	"demo/clib"
	"fmt"
)

func main() {
	fmt.Printf("fib=%d mix=%d\n", clib.Fib(10), clib.Mix_pair(1, 2))
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainGo), 0644); err != nil {
		t.Fatal(err)
	}

	outBin := filepath.Join(dir, "demo_bin")
	if runtime.GOOS == "windows" {
		outBin += ".exe"
	}
	bcmd := exec.Command("go", "build", "-o", outBin, ".")
	bcmd.Dir = dir
	bcmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := bcmd.CombinedOutput(); err != nil {
		t.Fatalf("go build consuming C package failed: %v\n%s", err, string(out))
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run demo_bin failed: %v\n%s", err, string(out))
	}
	got := harness.NormalizeNewlines(string(out))
	// rotl32(2, 7) = 256, 1 ^ 256 = 257
	if got != "fib=55 mix=257\n" {
		t.Fatalf("got %q, want %q", got, "fib=55 mix=257\n")
	}
}

func TestStaticCRTZeroDependencyBinaries(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "static_app.c")
	if err := os.WriteFile(src, []byte(`
#include <stddef.h>
extern int puts(const char *s);
extern void *malloc(size_t n);
extern void *memcpy(void *d, const void *s, size_t n);
extern int strcmp(const char *a, const char *b);
extern size_t strlen(const char *s);

int main(void) {
    char *p = (char *)malloc(32);
    if (!p) return 2;
    memcpy(p, "static-ok", 10);
    if (strlen(p) != 9) return 3;
    if (strcmp(p, "static-ok") != 0) return 4;
    puts(p);
    return 0;
}
`), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Static Linux x86-64 ELF64 binary with zero glibc dependency
	t.Run("linux_elf64_static", func(t *testing.T) {
		res := harness.CompileAndRun(t, harness.Options{
			Backend:     harness.BackendNative,
			TargetOS:    "linux",
			Sources:     []string{src},
			ExtraFlags:  []string{"-static"},
			CompileOnly: runtime.GOOS != "linux",
		})
		if res.CompileErr != nil {
			t.Fatalf("linux -static compile failed: %v", res.CompileErr)
		}
		raw, err := os.ReadFile(res.BinaryPath)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) < 64 || !bytes.Equal(raw[:4], []byte{0x7f, 'E', 'L', 'F'}) {
			t.Fatalf("output is not ELF64")
		}
		if machine := binary.LittleEndian.Uint16(raw[18:20]); machine != 62 {
			t.Fatalf("ELF e_machine = %d, want 62 (x86-64)", machine)
		}
		if runtime.GOOS == "linux" {
			want := "static-ok\n"
			harness.CheckResult(t, res, 0, &want, "")
		}
	})

	// 2. Static Windows PE32+ binary using ONLY kernel32.dll (zero msvcrt.dll!)
	if runtime.GOOS == "windows" {
		t.Run("windows_pe_kernel32_only", func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend:    harness.BackendNative,
				TargetOS:   "windows",
				Sources:    []string{src},
				ExtraFlags: []string{"-static"},
			})
			want := "static-ok\n"
			harness.CheckResult(t, res, 0, &want, "")

			raw, err := os.ReadFile(res.BinaryPath)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(bytes.ToLower(raw), []byte("msvcrt.dll")) {
				t.Fatalf("-static Windows PE unexpectedly imports msvcrt.dll")
			}
		})
	}
}
