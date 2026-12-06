// Integration test for gocc: compiles C files, assembles, links, and runs.
//
// Test cases live in test_gocrt/cases/*.c and are compiled by gocc, then
// assembled with go tool asm and linked into a Go test binary.
//
// To run:
//   cd test_gocrt
//   go test -v -timeout 120s
//
// Requirements:
//   - gocc.exe must be built (go build -o ../gocc.exe ../cmd/gocc)
//   - Go toolchain (go, go tool asm)
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// goccPath is the path to the gocc compiler executable.
var goccPath string

// gocRoot is the absolute path to the goc project root directory.
// Used to generate replace directives in test go.mod files so the
// generated assembly can link against the gocrt runtime package.
var gocRoot string

// casesDir is the directory containing test .c files.
var casesDir string

func init() {
	// Determine gocc path relative to test_gocrt directory
	selfDir, _ := os.Getwd()
	gocRoot = filepath.Join(selfDir, "..")
	absRoot, err := filepath.Abs(gocRoot)
	if err == nil {
		gocRoot = absRoot
	}
	goccPath = filepath.Join(gocRoot, "gocc.exe")
	if runtime.GOOS != "windows" {
		goccPath = filepath.Join(gocRoot, "gocc")
	}
	casesDir = filepath.Join(selfDir, "cases")
}

// readTestCase reads a test case C file from test_gocrt/cases/<name>.c.
// It fails the test if the file cannot be read.
func readTestCase(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(casesDir, name+".c")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read test case %s: %v", path, err)
	}
	return string(data)
}

// writeGoMod writes a go.mod file into dir. If withGocrt is true, it includes
// a replace directive so the gocrt runtime package can be linked.
func writeGoMod(t *testing.T, dir string, withGocrt bool) {
	t.Helper()
	// Convert Windows backslashes to forward slashes for go.mod.
	root := filepath.ToSlash(gocRoot)
	var content string
	if withGocrt {
		content = fmt.Sprintf(`module test

go 1.26.1

require goc v0.0.0

replace goc => %s
`, root)
	} else {
		content = `module test

go 1.26.1
`
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content), 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}
}

// TestGoccIntegration compiles the full integration test C program,
// assembles the output, builds the Go binary, and runs it, verifying output.
func TestGoccIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()
	testDir := dir

	// Step 1: Write the C test program from the test case file
	cSource := filepath.Join(testDir, "test.c")
	cCode := readTestCase(t, "test_integration")
	if err := os.WriteFile(cSource, []byte(cCode), 0644); err != nil {
		t.Fatalf("failed to write C source: %v", err)
	}

	// Step 2: Write the Go main wrapper
	goMain := filepath.Join(testDir, "main.go")
	goCode := `package main

import "fmt"

func test_main()

func gocrt_print_int(x int64) {
	fmt.Println(x)
}

func gocrt_print_str(s int64) {
	fmt.Println("str:", s)
}

func gocrt_print_hex(x int64) {
	fmt.Printf("0x%x\n", x)
}

func main() {
	test_main()
}
`
	if err := os.WriteFile(goMain, []byte(goCode), 0644); err != nil {
		t.Fatalf("failed to write Go main: %v", err)
	}

	// Write go.mod with replace directive for gocrt linkage
	writeGoMod(t, testDir, true)

	// Step 3: Compile C file with gocc
	asmFile := filepath.Join(testDir, "test.s")
	cmd := exec.Command(goccPath, "--go", cSource, "-o", asmFile)
	cmd.Dir = testDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc failed:\n%s\n%v", string(output), err)
	}
	t.Logf("gocc output:\n%s", string(output))

	// Verify the .s file was created
	if _, err := os.Stat(asmFile); os.IsNotExist(err) {
		t.Fatalf("gocc did not produce .s file")
	}

	// Remove the .c file so Go build doesn't try to compile it as cgo
	os.Remove(cSource)

	// Step 4: Build with Go
	exeName := "test_integration.exe"
	if runtime.GOOS != "windows" {
		exeName = "test_integration"
	}
	exePath := filepath.Join(testDir, exeName)
	cmd = exec.Command("go", "build", "-o", exePath, ".")
	cmd.Dir = testDir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed:\n%s\n%v", string(output), err)
	}

	// Step 5: Run the binary
	cmd = exec.Command(exePath)
	cmd.Dir = testDir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed:\n%s\n%v", string(output), err)
	}
	result := string(output)
	t.Logf("program output:\n%s", result)

	// Step 6: Verify output
	lines := strings.Split(strings.TrimSpace(result), "\n")
	// Expected output (from the C test_main):
	// 42          (print_int(42))
	// str: 0      (print_str(0))
	// 0xdeadbeef (print_hex(3735928559))
	// 7           (test_add(3, 4))
	// 20          (test_switch(2))
	// <nested_loop result>
	// 1           (test_bool)
	// 10000000000 (test_ll)
	// 42          (test_ternary(5))
	// 30          (test_struct)
	expectedLines := []string{
		"42",
		"str: 0",
		"0xdeadbeef",
		"7",
		"20",
		"1",
		"1410065408", // (int)10000000000 truncated to 32 bits
		"42",
		"30",
	}
	for _, exp := range expectedLines {
		found := false
		for _, line := range lines {
			if strings.TrimSpace(line) == exp {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected output line %q not found in:\n%s", exp, result)
		}
	}
}

// TestGoccExternExe tests that an extern-only C file (just prototypes)
// compiles and links correctly.
func TestGoccExternExe(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()

	// Read the extern test case
	cSource := filepath.Join(dir, "test.c")
	cCode := readTestCase(t, "test_extern")
	if err := os.WriteFile(cSource, []byte(cCode), 0644); err != nil {
		t.Fatalf("write error: %v", err)
	}

	goMain := filepath.Join(dir, "main.go")
	goCode := `package main

import "fmt"

func my_func(x int64) {
	fmt.Println("my_func called with", x)
}

func my_other() int64 {
	return 99
}

func main() {
	my_func(42)
	r := my_other()
	fmt.Println("my_other returned", r)
}
`
	if err := os.WriteFile(goMain, []byte(goCode), 0644); err != nil {
		t.Fatalf("write error: %v", err)
	}

	// Write simple go.mod (no gocrt needed — extern functions are local)
	writeGoMod(t, dir, false)

	cmd := exec.Command(goccPath, "--go", cSource, "-o", filepath.Join(dir, "test.s"))
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc failed:\n%s\n%v", string(output), err)
	}
	t.Logf("gocc output:\n%s", string(output))

	// Remove the .c file so Go build doesn't try to compile it as cgo
	os.Remove(cSource)

	exeName := "test_extern.exe"
	if runtime.GOOS != "windows" {
		exeName = "test_extern"
	}
	cmd = exec.Command("go", "build", "-o", filepath.Join(dir, exeName), ".")
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed:\n%s\n%v", string(output), err)
	}

	cmd = exec.Command(filepath.Join(dir, exeName))
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary failed:\n%s\n%v", string(output), err)
	}
	result := string(output)
	t.Logf("output:\n%s", result)

	if !strings.Contains(result, "my_func called with 42") {
		t.Errorf("expected 'my_func called with 42', got: %s", result)
	}
	if !strings.Contains(result, "my_other returned 99") {
		t.Errorf("expected 'my_other returned 99', got: %s", result)
	}
}

// TestGoccBuildModeFlag verifies -buildmode default and c-static.
// c-static only capitalizes Go assembly names; it does not emit a DLL.
func TestGoccBuildModeFlag(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()

	cSource := filepath.Join(dir, "test.c")
	cCode := readTestCase(t, "test_buildmode")
	if err := os.WriteFile(cSource, []byte(cCode), 0644); err != nil {
		t.Fatalf("write error: %v", err)
	}

	defS := filepath.Join(dir, "default.s")
	cmd := exec.Command(goccPath, "--go", "-buildmode", "default", cSource, "-o", defS)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc -buildmode default failed:\n%s\n%v", string(output), err)
	}
	defAsm, err := os.ReadFile(defS)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(defAsm), "TEXT ·f(SB)") {
		t.Errorf("default mode should keep lowercase TEXT ·f(SB):\n%s", defAsm)
	}

	statS := filepath.Join(dir, "static.s")
	cmd = exec.Command(goccPath, "--go", "-buildmode", "c-static", cSource, "-o", statS)
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc -buildmode c-static failed:\n%s\n%v", string(output), err)
	}
	statAsm, err := os.ReadFile(statS)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(statAsm), "TEXT ·F(SB)") {
		t.Errorf("c-static should emit TEXT ·F(SB):\n%s", statAsm)
	}
}

func TestGoccCorrectness(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()
	cSource := filepath.Join(dir, "test.c")
	if err := os.WriteFile(cSource, []byte(readTestCase(t, "test_correctness")), 0644); err != nil {
		t.Fatal(err)
	}

	goMain := filepath.Join(dir, "main.go")
	goCode := `package main

import "fmt"

func test_main()

func gocrt_print_int(x int64) { fmt.Println(x) }
func gocrt_print_str(s int64) {}
func gocrt_print_hex(x int64) {}

func main() { test_main() }
`
	if err := os.WriteFile(goMain, []byte(goCode), 0644); err != nil {
		t.Fatal(err)
	}
	writeGoMod(t, dir, true)

	asmFile := filepath.Join(dir, "test.s")
	cmd := exec.Command(goccPath, "--go", cSource, "-o", asmFile)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc failed:\n%s\n%v", string(output), err)
	}
	os.Remove(cSource)

	exeName := "test_correctness.exe"
	if runtime.GOOS != "windows" {
		exeName = "test_correctness"
	}
	exePath := filepath.Join(dir, exeName)
	cmd = exec.Command("go", "build", "-o", exePath, ".")
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed:\n%s\n%v", string(output), err)
	}

	cmd = exec.Command(exePath)
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run failed:\n%s\n%v", string(output), err)
	}
	result := string(output)
	for _, exp := range []string{"120", "10", "1"} {
		if !strings.Contains(result, exp) {
			t.Errorf("expected %q in output:\n%s", exp, result)
		}
	}
}


func TestGoccGoBackendEdgeCases(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()
	cCode := `
extern void print_int(int x);

struct pair { int x; int y; };

int add(int a, int b) { return a + b; }

int test_main(void) {
    // 2 && 1 must be 1 (not bitwise 2 & 1 == 0) and short-circuit NULL deref
    int *np = 0;
    print_int(2 && 1);
    print_int((np && *np) ? 99 : 1);
    print_int((1 || *np) ? 1 : 99);

    // Negative signed division & arithmetic right shift
    int neg = -17;
    print_int(neg / 5);
    print_int(neg % 5);
    int s = -8;
    print_int(s >> 1);

    // Arrow member access + designated initializer field order
    struct pair p = { .y = 99, .x = 1 };
    struct pair *pp = &p;
    print_int(pp->x);
    print_int(pp->y);

    // Switch fallthrough + break
    int acc = 0;
    switch (2) {
        case 1: acc += 1;
        case 2: acc += 10;
        case 3: acc += 5; break;
        default: acc = 999;
    }
    print_int(acc);

    // Nested calls must not clobber outer call arguments
    print_int(add(add(10, 20), add(30, 40)));

    // Compound assignment evaluates LHS side-effect once
    int arr[3];
    arr[0] = 5; arr[1] = 6; arr[2] = 7;
    int *q = arr;
    *q++ += 100;
    print_int(arr[0]);
    print_int(*q);
    return 0;
}
`
	cSource := filepath.Join(dir, "edge.c")
	if err := os.WriteFile(cSource, []byte(cCode), 0644); err != nil {
		t.Fatal(err)
	}
	goCode := `package main
import "fmt"
func test_main()
func gocrt_print_int(x int64) { fmt.Println(x) }
func main() { test_main() }
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(goCode), 0644); err != nil {
		t.Fatal(err)
	}
	writeGoMod(t, dir, true)

	asmFile := filepath.Join(dir, "edge.s")
	cmd := exec.Command(goccPath, "--go", cSource, "-o", asmFile)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gocc --go failed: %v\n%s", err, out)
	}
	os.Remove(cSource)

	exeName := "edge.exe"
	if runtime.GOOS != "windows" {
		exeName = "edge"
	}
	exePath := filepath.Join(dir, exeName)
	cmd = exec.Command("go", "build", "-o", exePath, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}

	out, err := exec.Command(exePath).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, out)
	}
	want := []string{"1", "1", "1", "-3", "-2", "-4", "1", "99", "15", "100", "105", "6"}
	got := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(out), "\r\n", "\n")), "\n")
	if len(got) != len(want) {
		t.Fatalf("line count mismatch: got %v, want %v", got, want)
	}
	for i := range want {
		if strings.TrimSpace(got[i]) != want[i] {
			t.Errorf("line %d: got %q, want %q", i, got[i], want[i])
		}
	}
}

// TestGoccGoToolchainProductionFeatures tests one-command `gocc --go file.c -o app.exe`
// exercising every major C99/C11/C23/GNU feature through the Go toolchain + gocrt.
func TestGoccGoToolchainProductionFeatures(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()
	cCode := `
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <math.h>
#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <complex.h>
#include <wchar.h>
#include <stdbit.h>
#include <stdckdint.h>

// __attribute__((constructor)) must run before main
int g_ctor_flag = 0;
__attribute__((constructor)) void init_globals(void) {
    g_ctor_flag = 777;
}

// __attribute__((weak)) overridden by strong definition
__attribute__((weak)) int weak_val(void) { return 1; }
int weak_val(void) { return 42; }

// C23 fixed underlying type enum
enum Small : unsigned char { SM_A = 1, SM_B = 2, SM_C = 200 };

// Deep recursion (grows Go goroutine stack via FUNCDATA stackmaps)
long long sum_rec(long long n) {
    if (n <= 0) return 0;
    return n + sum_rec(n - 1);
}

// qsort / bsearch C comparator callback
int cmp_int(const void *a, const void *b) {
    int x = *(const int *)a;
    int y = *(const int *)b;
    if (x < y) return -1;
    if (x > y) return 1;
    return 0;
}

// User-defined variadic functions
int vsum_int(int n, ...) {
    va_list ap, ap2;
    va_start(ap, n);
    va_copy(ap2, ap);
    int total = 0;
    for (int i = 0; i < n; i++) {
        total += va_arg(ap, int);
    }
    int first = va_arg(ap2, int);
    va_end(ap2);
    va_end(ap);
    return total * 10 + first;
}

double vsum_double(int n, ...) {
    va_list ap;
    va_start(ap, n);
    double s = 0.0;
    for (int i = 0; i < n; i++) {
        s += va_arg(ap, double);
    }
    va_end(ap);
    return s;
}

// Returning & passing >8-byte structs by value (sret)
struct Vec3 { double x; double y; double z; };
struct Vec3 vec3_add(struct Vec3 a, struct Vec3 b) {
    struct Vec3 r;
    r.x = a.x + b.x;
    r.y = a.y + b.y;
    r.z = a.z + b.z;
    return r;
}

// Bit-fields
struct Bits {
    unsigned int a : 5;
    unsigned int b : 6;
    int c : 5;
};

// Static local variable + block scoping
int counter(void) {
    static int c = 10;
    int inner = 1;
    {
        int inner = 100;
        c += inner - 99;
    }
    return c + inner - 1;
}

// VLA with runtime sizeof
int test_vla(int n) {
    int arr[n];
    for (int i = 0; i < n; i++) arr[i] = i * 3;
    int sum = 0;
    for (int i = 0; i < n; i++) sum += arr[i];
    return sum + (int)sizeof(arr);
}

int main(int argc, char **argv) {
    // 1. Constructor + weak override + argc/argv
    if (g_ctor_flag != 777) return 1;
    if (weak_val() != 42) return 2;
    if (argc != 3 || strcmp(argv[1], "hello") != 0 || strcmp(argv[2], "world") != 0) return 3;

    // 2. Deep recursion (2000 frames -> triggers Go stack growth)
    if (sum_rec(2000) != 2001000LL) return 4;

    // 3. Floats, doubles, math.h, printf/sprintf/sscanf
    double sq = sqrt(81.0);
    double pw = pow(2.0, 10.0);
    double hp = hypot(3.0, 4.0);
    if (fabs(sq - 9.0) > 0.001 || fabs(pw - 1024.0) > 0.001 || fabs(hp - 5.0) > 0.001) return 5;
    char buf[128];
    sprintf(buf, "%.2f %04d %-4s", 3.14159, 7, "ok");
    if (strcmp(buf, "3.14 0007 ok  ") != 0) return 6;
    double parsed_d = 0.0;
    int parsed_i = 0;
    if (sscanf("12.75 99", "%lf %d", &parsed_d, &parsed_i) != 2) return 7;
    if (fabs(parsed_d - 12.75) > 0.001 || parsed_i != 99) return 8;

    // 4. Real qsort + bsearch with C comparator function pointer
    int nums[6] = { 42, 7, 99, -3, 15, 0 };
    qsort(nums, 6, sizeof(int), cmp_int);
    if (nums[0] != -3 || nums[1] != 0 || nums[2] != 7 || nums[3] != 15 || nums[4] != 42 || nums[5] != 99) return 9;
    int key = 15;
    int *found = (int *)bsearch(&key, nums, 6, sizeof(int), cmp_int);
    if (!found || *found != 15) return 10;

    // 5. User variadic functions (int and double)
    if (vsum_int(5, 1, 2, 3, 4, 5) != 151) return 11;
    if (fabs(vsum_double(4, 1.5, 2.5, 3.0, 4.25) - 11.25) > 0.001) return 12;

    // 6. Returning & passing >8-byte structs by value (sret)
    struct Vec3 v1 = { 1.0, 2.0, 3.0 };
    struct Vec3 v2 = { 4.5, 5.5, 6.5 };
    struct Vec3 v3 = vec3_add(v1, v2);
    if (fabs(v3.x - 5.5) > 0.001 || fabs(v3.y - 7.5) > 0.001 || fabs(v3.z - 9.5) > 0.001) return 13;

    // 7. GNU statement expression
    int se = ({ int t = 6; t = t * 7; t; });
    if (se != 42) return 14;

    // 8. __int128 / unsigned __int128
    __int128 big = ((__int128)1 << 70) + 12345;
    __int128 q = big / 1000;
    __int128 r = big % 1000;
    if (q * 1000 + r != big) return 15;
    if ((long long)(big >> 70) != 1) return 16;
    __int128 neg128 = -((__int128)5000);
    if ((long long)(neg128 / 7) != -714 || (long long)(neg128 % 7) != -2) return 17;

    // 9. _Complex double + <complex.h>
    double _Complex z1 = 3.0 + 4.0 * I;
    double _Complex z2 = 1.0 - 2.0 * I;
    double _Complex prod = z1 * z2; // (3 - (-8)) + (-6 + 4)i = 11 - 2i
    if (fabs(creal(prod) - 11.0) > 0.001 || fabs(cimag(prod) - (-2.0)) > 0.001) return 18;
    double _Complex quot = prod / z2;
    if (fabs(creal(quot) - 3.0) > 0.001 || fabs(cimag(quot) - 4.0) > 0.001) return 19;

    // 10. Hardware LOCK atomics
    long long aval = 10;
    if (__sync_fetch_and_add(&aval, 5) != 10 || aval != 15) return 20;
    if (__sync_bool_compare_and_swap(&aval, 15, 30) != 1 || aval != 30) return 21;
    if (__sync_bool_compare_and_swap(&aval, 15, 99) != 0 || aval != 30) return 22;
    if (__atomic_exchange_n(&aval, 55, 5) != 30 || aval != 55) return 23;
    long long expected = 55;
    if (__atomic_compare_exchange_n(&aval, &expected, 88, 0, 5, 5) != 1 || aval != 88) return 24;

    // 11. C23 <stdbit.h>, <stdckdint.h>, __builtin_constant_p, _Generic
    if (stdc_count_ones(0x55u) != 4 || stdc_trailing_zeros(8u) != 3 || stdc_leading_zeros(1u) != 31) return 25;
    if (!stdc_has_single_bit(16u) || stdc_has_single_bit(18u)) return 26;
    int ov_out = 0;
    if (ckd_add(&ov_out, 2000000000, 2000000000) != true) return 27;
    if (ckd_add(&ov_out, 100, 200) != false || ov_out != 300) return 28;
    if (__builtin_constant_p(3 + 4 * 5) != 1) return 29;
    if (__builtin_constant_p(argc) != 0) return 30;
    if (_Generic(sq, double: 1, default: 0) != 1) return 31;

    // 12. Bit-fields, static local, VLA, wide strings, C23 typed enum
    struct Bits bf = { 17, 45, -3 };
    if (bf.a != 17 || bf.b != 45 || bf.c != -3) return 32;
    if (counter() != 11 || counter() != 12) return 33;
    if (test_vla(5) != (0 + 3 + 6 + 9 + 12) + 20) return 34;
    const wchar_t *ws = L"hello";
    if (wcslen(ws) != 5 || wcscmp(ws, L"hello") != 0) return 35;
    if (sizeof(enum Small) != 1 || SM_C != 200) return 36;

    printf("ALL_GO_OK %.1f\n", creal(prod));
    return 0;
}
`
	cSource := filepath.Join(dir, "prod.c")
	if err := os.WriteFile(cSource, []byte(cCode), 0644); err != nil {
		t.Fatal(err)
	}
	exeName := "prod.exe"
	if runtime.GOOS != "windows" {
		exeName = "prod"
	}
	exePath := filepath.Join(dir, exeName)

	// One-command Go-toolchain compilation!
	cmd := exec.Command(goccPath, "--go", cSource, "-o", exePath)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gocc --go build failed: %v\n%s", err, out)
	}

	out, err := exec.Command(exePath, "hello", "world").CombinedOutput()
	if err != nil {
		t.Fatalf("prod binary failed: %v\noutput:\n%s", err, out)
	}
	if strings.TrimSpace(string(out)) != "ALL_GO_OK 11.0" {
		t.Fatalf("unexpected output: %q", string(out))
	}
}
