package codegen_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"goc/internal/asmx64"
	"goc/internal/codegen"
	"goc/internal/lexer"
	"goc/internal/parser"
	"goc/internal/pewrite"
)

func generateNative(t *testing.T, src string) string {
	t.Helper()
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if errs := l.Errors(); len(errs) > 0 {
		t.Fatalf("lex errors:\n  %s", strings.Join(errs, "\n  "))
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors:\n  %s", strings.Join(errs, "\n  "))
	}
	return codegen.NewNative().Generate(prog)
}

func runNativeC(t *testing.T, src string) (string, int) {
	t.Helper()
	asm := generateNative(t, src)
	obj, err := asmx64.Assemble(asm)
	if err != nil {
		t.Fatalf("assemble failed: %v\n--- ASM ---\n%s", err, asm)
	}
	if runtime.GOOS != "windows" {
		return "", 0
	}
	exe, err := pewrite.Link(obj, false)
	if err != nil {
		t.Fatalf("link failed: %v\n--- ASM ---\n%s", err, asm)
	}
	bin := filepath.Join(t.TempDir(), "test_native.exe")
	if err := os.WriteFile(bin, exe, 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("exec failed: %v", err)
		}
	}
	return strings.ReplaceAll(string(out), "\r\n", "\n"), code
}

func TestNativeFunctionAndFloat(t *testing.T) {
	src := `
double add(double a, double b) { return a + b; }
int main(void) {
    float f = 1.5;
    int x = 2;
    return add(f, 2.0) > 3.0;
}
`
	out := generateNative(t, src)
	for _, exp := range []string{"add:", "main:", "addsd", "call add", "movsd"} {
		if !strings.Contains(out, exp) {
			t.Errorf("native asm missing %q\n%s", exp, out)
		}
	}
	if strings.Contains(out, "TEXT ·") {
		t.Errorf("native path emitted Plan 9 TEXT")
	}
	if runtime.GOOS == "windows" {
		_, code := runNativeC(t, src)
		if code != 1 {
			t.Fatalf("expected exit 1, got %d", code)
		}
	}
}

func TestNativeGenericAndBitfieldParse(t *testing.T) {
	src := `
struct S { unsigned int a : 3; unsigned int b : 5; int c : 4; };
int f(int x) {
    return _Generic(x, int: 1, default: 0);
}
int main(void) {
    struct S s;
    s.a = 5;
    s.b = 19;
    s.c = -3;
    if (s.a != 5) return 1;
    if (s.b != 19) return 2;
    if (s.c != -3) return 3;
    if (f(0) != 1) return 4;
    return 0;
}
`
	_, code := runNativeC(t, src)
	if code != 0 {
		t.Fatalf("bitfield/generic test failed with exit %d", code)
	}
}

func TestNativeEndToEndIntegerAndControlFlow(t *testing.T) {
	src := `
int side_count = 0;
int bump(int v) { side_count += 1; return v; }

int sum6(int a, int b, int c, int d, int e, int f) {
    return a + b * 2 + c * 3 + d * 4 + e * 5 + f * 6;
}

int fib(int n) {
    if (n <= 1) return n;
    return fib(n - 1) + fib(n - 2);
}

int switch_test(int x) {
    int r = 0;
    switch (bump(x)) {
        case 1:
        case 2:
            r += 10;
            break;
        case 3:
            r += 5;
        case 4:
            r += 7;
            break;
        default:
            r = 99;
    }
    return r;
}

int static_counter(void) {
    static int c = 10;
    c += 1;
    return c;
}

int main(void) {
    // Signed negative comparison & division/mod
    int neg = -17;
    if (!(neg < 0)) return 1;
    if (neg / 5 != -3) return 2;
    if (neg % 5 != -2) return 3;

    // Signed vs unsigned right shift
    int s8 = -8;
    if ((s8 >> 1) != -4) return 4;
    unsigned int u = 4000000000U;
    if (!(u > 100U)) return 5;

    // Short-circuit && and || (including NULL deref safety and 2 && 1)
    int *np = 0;
    if (!(2 && 1)) return 6;
    if (np && *np) return 7;
    if (!(1 || *np)) return 8;

    // Switch single eval + fallthrough + break
    side_count = 0;
    if (switch_test(1) != 10) return 9;
    if (switch_test(2) != 10) return 10;
    if (switch_test(3) != 12) return 11; // fallthrough 5 + 7
    if (switch_test(4) != 7) return 12;
    if (switch_test(9) != 99) return 13;
    if (side_count != 5) return 14;

    // 6-arg Win64 stack params + nested calls
    if (sum6(1, 2, 3, 4, 5, 6) != 91) return 15;
    if (sum6(fib(5), fib(6), 1, 1, 1, 1) != 5 + 16 + 3 + 4 + 5 + 6) return 16;

    // Scoping / shadowing
    int x = 100;
    {
        int x = 200;
        if (x != 200) return 17;
    }
    if (x != 100) return 18;

    // Static local persistence
    if (static_counter() != 11) return 19;
    if (static_counter() != 12) return 20;

    return 0;
}
`
	_, code := runNativeC(t, src)
	if code != 0 {
		t.Fatalf("integer/control-flow E2E failed with exit code %d", code)
	}
}

func TestNativeEndToEndPointersArraysStructsAndGlobals(t *testing.T) {
	src := `
struct Pt { int x, y; };
struct Big { long long a; long long b; long long c; };
typedef struct Color { unsigned char r, g, b, a; } Color;

int g_arr[] = { 10, 20, 30, 40 };
const char *g_names[] = { "alpha", "beta" };
char g_ver[] = "3.50.4";
int g_mut = -5;

int pack_r(Color c) { return c.r + c.g + c.b + c.a; }
int mul_fn(int a, int b) { return a * b; }

int apply(int (*fn)(int, int), int x, int y) {
    return fn(x, y);
}

int main(void) {
    // Pointer subscripting & string indexing
    const char *s = g_ver;
    if (s[0] != '3' || s[2] != '5' || s[5] != '4' || s[6] != 0) return 1;
    if (g_names[0][0] != 'a' || g_names[1][0] != 'b') return 2;

    // Mutable initialized global in .data
    if (g_mut != -5) return 3;
    g_mut += 12;
    if (g_mut != 7) return 4;

    // Pointer arithmetic & compound assignment single-evaluation
    int a[4] = { 1, 2, 3, 4 };
    int *p = a;
    if (*(p + 2) != 3) return 5;
    if ((&a[3] - &a[0]) != 3) return 6;
    *p++ += 100;
    if (a[0] != 101 || *p != 2) return 7;

    // Struct comma fields, arrow, designated init, large struct copy
    struct Pt pt = { .y = 99, .x = 1 };
    struct Pt *pp = &pt;
    if (pp->x != 1 || pp->y != 99) return 8;

    struct Big b1;
    b1.a = 111; b1.b = 222; b1.c = 333;
    struct Big b2 = b1;
    if (b2.a != 111 || b2.b != 222 || b2.c != 333) return 9;

    // Compound literal passed by value
    if (pack_r((Color){ 10, 20, 30, 40 }) != 100) return 10;

    // Function pointers
    if (apply(mul_fn, 6, 7) != 42) return 11;

    // Global int array in .data
    if (g_arr[0] + g_arr[3] != 50) return 12;

    return 0;
}
`
	_, code := runNativeC(t, src)
	if code != 0 {
		t.Fatalf("pointers/arrays/structs/globals E2E failed with exit code %d", code)
	}
}

func TestNativeEndToEndFloatDoubleAndMSVCRT(t *testing.T) {
	src := `
int printf(const char *fmt, ...);
void *malloc(unsigned long long n);
void free(void *p);
unsigned long long strlen(const char *s);
double sqrt(double x);

double mix_abi(int a, double b, int c, double d, int e, double f) {
    return a + b + c + d + e + f;
}

float half(float x) { return x / 2.0f; }

int main(void) {
    double r = mix_abi(1, 2.5, 3, 4.5, 5, 6.0);
    if ((int)r != 22) return 1;

    float h = half(7.0f);
    if (h < 3.4 || h > 3.6) return 2;

    double sq = sqrt(81.0);
    if ((int)sq != 9) return 3;

    double neg = -3.75;
    if ((int)neg != -3) return 4;
    neg += 1.25;
    if (neg < -2.6 || neg > -2.4) return 5;

    char *buf = (char *)malloc(16);
    if (!buf) return 6;
    buf[0] = 'h'; buf[1] = 'i'; buf[2] = 0;
    if (strlen(buf) != 2) return 7;
    free(buf);

    printf("ok %d %.1f\n", 42, sq);
    return 0;
}
`
	out, code := runNativeC(t, src)
	if code != 0 {
		t.Fatalf("float/msvcrt E2E failed with exit code %d (out=%q)", code, out)
	}
	if runtime.GOOS == "windows" && strings.TrimSpace(out) != "ok 42 9.0" {
		t.Fatalf("unexpected printf output: %q", out)
	}
}

func TestNativeEndToEndBuiltins(t *testing.T) {
	src := `
int main(void) {
    if (__builtin_popcount(0x55) != 4) return 1;
    if (__builtin_ctz(8) != 3) return 2;
    if (__builtin_bswap16(0x1234) != 0x3412) return 3;
    if (__builtin_bswap32(0x12345678) != 0x78563412) return 4;
    long long out = 0;
    if (__builtin_add_overflow(10, 20, &out) != 0 || out != 30) return 5;
    return 0;
}
`
	_, code := runNativeC(t, src)
	if code != 0 {
		t.Fatalf("builtins E2E failed with exit code %d", code)
	}
}

func TestNativeEndToEndProductionFeatures(t *testing.T) {
	src := `
typedef __builtin_va_list va_list;
#define va_start(ap, last) __builtin_va_start(ap, last)
#define va_arg(ap, type)   __builtin_va_arg(ap, type)
#define va_end(ap)         __builtin_va_end(ap)
#define va_copy(dst, src)  __builtin_va_copy(dst, src)

int printf(const char *fmt, ...);
unsigned long long wcslen(const unsigned short *s);
int wcscmp(const unsigned short *a, const unsigned short *b);

// __attribute__((constructor)) executed by PE entry stub before main
int g_init = 0;
__attribute__((constructor)) void run_before_main(void) {
    g_init = 1234;
}

// __attribute__((weak)) overridden by strong symbol
__attribute__((weak)) int overridable(void) { return 1; }
int overridable(void) { return 99; }

// C23 fixed underlying type enum
enum ByteEnum : unsigned char { BE_A = 1, BE_B = 250 };

// User-defined variadic function spanning Win64 register & stack args (7 args total!)
int sum_var(int n, ...) {
    va_list ap, ap2;
    va_start(ap, n);
    va_copy(ap2, ap);
    int s = 0;
    for (int i = 0; i < n; i++) {
        s += va_arg(ap, int);
    }
    int first = va_arg(ap2, int);
    va_end(ap2);
    va_end(ap);
    return s * 10 + first;
}

double sum_dvar(int n, ...) {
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

int helper_call(int x, int y, int z, int w, int fifth) {
    return x + y + z + w + fifth;
}

// Dynamic stack VLA with calls inside VLA scope and loop restoration
int test_vla_loop(int n) {
    int total = 0;
    for (int iter = 0; iter < 4; iter++) {
        int a[n + iter];
        for (int i = 0; i < n + iter; i++) {
            a[i] = i + 1;
        }
        // Call a 5-arg function inside VLA scope to verify callArea below VLA stays valid!
        total += helper_call(a[0], a[1], a[2], (int)sizeof(a), iter);
    }
    return total;
}

int main(void) {
    // 1. Constructor & weak
    if (g_init != 1234) return 1;
    if (overridable() != 99) return 2;

    // 2. Variadic int (6 varargs: 3 in regs + 3 on Win64 stack) & variadic double
    if (sum_var(6, 1, 2, 3, 4, 5, 6) != 211) return 3;
    double ds = sum_dvar(5, 1.5, 2.5, 3.0, 4.0, 5.25);
    if (ds < 16.2 || ds > 16.3) return 4;

    // 3. sret (>8-byte struct pass and return)
    struct Vec3 v1 = { 1.0, 2.0, 3.0 };
    struct Vec3 v2 = { 10.5, 20.5, 30.5 };
    struct Vec3 v3 = vec3_add(v1, v2);
    if (v3.x < 11.4 || v3.x > 11.6 || v3.y < 22.4 || v3.y > 22.6 || v3.z < 33.4 || v3.z > 33.6) return 5;

    // 4. Dynamic stack VLAs + runtime sizeof + nested 5-arg calls inside VLA scope
    // iter=0: a[4], sizeof=16, 1+2+3+16+0 = 22
    // iter=1: a[5], sizeof=20, 1+2+3+20+1 = 27
    // iter=2: a[6], sizeof=24, 1+2+3+24+2 = 32
    // iter=3: a[7], sizeof=28, 1+2+3+28+3 = 37
    // sum = 118
    if (test_vla_loop(4) != 118) return 6;

    // 5. GNU statement expression
    int se = ({ int k = 9; k = k * 5; k - 3; });
    if (se != 42) return 7;

    // 6. __int128 arithmetic, shifts, div, mod, signed negative div/mod
    __int128 big = ((__int128)1 << 72) + 98765;
    __int128 q = big / 1000;
    __int128 r = big % 1000;
    if (q * 1000 + r != big) return 8;
    if ((long long)(big >> 72) != 1) return 9;
    __int128 neg128 = -((__int128)1000);
    if ((long long)(neg128 / 3) != -333 || (long long)(neg128 % 3) != -1) return 10;

    // 7. _Complex double arithmetic + __real__ / __imag__
    double _Complex z1 = 3.0 + 4.0i;
    double _Complex z2 = 1.0 - 2.0i;
    double _Complex p = z1 * z2; // 11 - 2i
    if (__real__ p < 10.9 || __real__ p > 11.1 || __imag__ p < -2.1 || __imag__ p > -1.9) return 11;
    double _Complex d = p / z2; // 3 + 4i
    if (__real__ d < 2.9 || __real__ d > 3.1 || __imag__ d < 3.9 || __imag__ d > 4.1) return 12;

    // 8. Hardware LOCK atomics
    long long av = 20;
    if (__sync_fetch_and_add(&av, 7) != 20 || av != 27) return 13;
    if (__sync_sub_and_fetch(&av, 5) != 22 || av != 22) return 14;
    if (__sync_bool_compare_and_swap(&av, 22, 50) != 1 || av != 50) return 15;
    if (__atomic_exchange_n(&av, 77, 5) != 50 || av != 77) return 16;
    if (__atomic_fetch_or(&av, 128, 5) != 77 || av != (77 | 128)) return 17;
    long long exp = 77 | 128;
    if (__atomic_compare_exchange_n(&av, &exp, 999, 0, 5, 5) != 1 || av != 999) return 18;

    // 9. Wide strings, C23 typed enum, constant folding & __builtin_constant_p, 32-bit clz/overflow
    const unsigned short *ws = L"hello";
    if (wcslen(ws) != 5 || wcscmp(ws, L"hello") != 0) return 19;
    if (sizeof(enum ByteEnum) != 1 || BE_B != 250) return 20;
    if (__builtin_constant_p(10 + 20 * 3) != 1) return 21;
    if (__builtin_constant_p(g_init) != 0) return 22;
    if (__builtin_clz(1u) != 31 || __builtin_ffs(8) != 4) return 23;
    int ov32 = 0;
    if (__builtin_add_overflow(2000000000, 2000000000, &ov32) != 1) return 24;

    printf("ALL_NATIVE_OK %d\n", g_init);
    return 0;
}
`
	out, code := runNativeC(t, src)
	if code != 0 {
		t.Fatalf("native production E2E failed with exit code %d (out=%q)", code, out)
	}
	if runtime.GOOS == "windows" && strings.TrimSpace(out) != "ALL_NATIVE_OK 1234" {
		t.Fatalf("unexpected native output: %q", out)
	}
}

func TestNativeCrossTUWeakOverride(t *testing.T) {
	asmWeak := codegen.NewNative().Generate(mustParse(t, `__attribute__((weak)) int foo(void) { return 1; }`))
	asmStrong := codegen.NewNative().Generate(mustParse(t, `int foo(void) { return 77; } int main(void) { return foo() == 77 ? 0 : 1; }`))
	o1, err := asmx64.Assemble(asmWeak)
	if err != nil {
		t.Fatalf("assemble weak: %v", err)
	}
	o2, err := asmx64.Assemble(asmStrong)
	if err != nil {
		t.Fatalf("assemble strong: %v", err)
	}
	merged, err := asmx64.Merge(o1, o2)
	if err != nil {
		t.Fatalf("merge weak+strong failed: %v", err)
	}
	pe, err := pewrite.Link(merged, false)
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	if runtime.GOOS == "windows" {
		exe := filepath.Join(t.TempDir(), "weak.exe")
		if err := os.WriteFile(exe, pe, 0755); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(exe).CombinedOutput(); err != nil {
			t.Fatalf("weak override exe failed: %v\n%s", err, out)
		}
	}
}

func mustParse(t *testing.T, src string) *parser.Program {
	t.Helper()
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	return prog
}
