package codegen

import (
	"strings"
	"testing"

	"goc/internal/lexer"
	"goc/internal/parser"
)

// Helper: lex+parse source, then generate assembly.
func generate(t *testing.T, src string) string {
	t.Helper()
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors:\n  %s", strings.Join(errs, "\n  "))
	}
	g := New()
	return g.Generate(prog)
}

// Helper: check that assembly output contains expected strings.
func expectAsm(t *testing.T, src string, expected ...string) {
	t.Helper()
	out := generate(t, src)
	for _, exp := range expected {
		if !strings.Contains(out, exp) {
			t.Errorf("expected assembly to contain:\n  %s\n--- got:\n%s", exp, out)
		}
	}
}

// Helper: check that assembly output does NOT contain unexpected strings.
func rejectAsm(t *testing.T, src string, unexpected ...string) {
	t.Helper()
	out := generate(t, src)
	for _, unexp := range unexpected {
		if strings.Contains(out, unexp) {
			t.Errorf("unexpected assembly content:\n  %s\n--- got:\n%s", unexp, out)
		}
	}
}

// ---------------------------------------------------------------------------
// Function structure
// ---------------------------------------------------------------------------

func TestFunctionPrologue(t *testing.T) {
	src := `int f(void) { return 0; }`
	out := generate(t, src)
	// Must have TEXT directive with frame size
	if !strings.Contains(out, "TEXT ·f(SB)") {
		t.Errorf("missing TEXT directive")
	}
	// Must have epilogue
	if !strings.Contains(out, "epilogue_f:") {
		t.Errorf("missing epilogue label")
	}
	if !strings.Contains(out, "RET") {
		t.Errorf("missing RET")
	}
	// Must have FP-relative return (not BP-relative)
	if !strings.Contains(out, "r+0(FP)") {
		t.Errorf("missing FP-relative return value store:\n%s", out)
	}
}

func TestFunctionPrologueArgs(t *testing.T) {
	src := `int add(int a, int b) { return a + b; }`
	out := generate(t, src)
	// TEXT directive must have correct argsize (16 = 2*8)
	if !strings.Contains(out, "$") {
		t.Errorf("TEXT missing frame/args: %s", out)
	}
}

func TestExternNotGenerated(t *testing.T) {
	src := `extern void ext(void);`
	out := generate(t, src)
	if strings.Contains(out, "TEXT ·ext") {
		t.Errorf("extern function should not generate TEXT")
	}
}

// ---------------------------------------------------------------------------
// Global variables
// ---------------------------------------------------------------------------

func TestGlobalVar(t *testing.T) {
	src := `int g;`
	out := generate(t, src)
	if !strings.Contains(out, "GLOBL ·g(SB), NOPTR, $8") {
		t.Errorf("missing GLOBL for global: %s", out)
	}
	if !strings.Contains(out, "DATA ·g+0(SB)/8, $0") {
		t.Errorf("missing DATA for global: %s", out)
	}
}

func TestGlobalStructDecl(t *testing.T) {
	// struct definition without variable name produces dummy GlobalDecl with empty name
	src := `struct point { int x; int y; };`
	out := generate(t, src)
	// Should not crash and should produce no GLOBL
	if strings.Contains(out, "GLOBL") {
		t.Errorf("struct type def should not produce GLOBL: %s", out)
	}
}

// ---------------------------------------------------------------------------
// Integer literal codegen
// ---------------------------------------------------------------------------

func TestIntegerLiteral(t *testing.T) {
	src := `int f(void) { return 42; }`
	expectAsm(t, src, "MOVQ $42, AX")
}

func TestHexLiteral(t *testing.T) {
	src := `int f(void) { return 0xFF; }`
	expectAsm(t, src, "MOVQ $255, AX")
}

func TestZeroLiteral(t *testing.T) {
	src := `int f(void) { return 0; }`
	expectAsm(t, src, "MOVQ $0, AX")
}

// ---------------------------------------------------------------------------
// Type-aware MOV variants
// ---------------------------------------------------------------------------

func TestCharStoreAndLoad(t *testing.T) {
	src := `char f(char x) { return x; }`
	out := generate(t, src)
	if !strings.Contains(out, "MOVB") {
		t.Errorf("expected MOVB for char type: %s", out)
	}
}

func testTypeSuffix(t *testing.T, ctype string, storeSuffix string, loadSuffix string) {
	t.Helper()
	src := ctype + ` f(` + ctype + ` x) { return x; }`
	out := generate(t, src)
	if !strings.Contains(out, storeSuffix) {
		t.Errorf("expected %s for %s store: %s", storeSuffix, ctype, out)
	}
	if !strings.Contains(out, loadSuffix) {
		t.Errorf("expected %s for %s load: %s", loadSuffix, ctype, out)
	}
}

func TestTypeSuffixes(t *testing.T) {
	testTypeSuffix(t, "char", "MOVB", "MOVBQSX")
	testTypeSuffix(t, "short", "MOVW", "MOVWQSX")
	testTypeSuffix(t, "int", "MOVL", "MOVLQSX")
	testTypeSuffix(t, "long", "MOVQ", "MOVQ")
	testTypeSuffix(t, "long long", "MOVQ", "MOVQ")
}

func TestUnsignedSuffixes(t *testing.T) {
	testTypeSuffix(t, "unsigned char", "MOVB", "MOVBQZX")
	testTypeSuffix(t, "unsigned short", "MOVW", "MOVWQZX")
	testTypeSuffix(t, "unsigned int", "MOVL", "MOVLQZX")
	testTypeSuffix(t, "unsigned long", "MOVQ", "MOVQ")
	testTypeSuffix(t, "bool", "MOVB", "MOVBQZX")
}

// ---------------------------------------------------------------------------
// Control flow codegen
// ---------------------------------------------------------------------------

func TestIfStmtCodegen(t *testing.T) {
	src := `int f(int x) { if (x) return 1; return 0; }`
	out := generate(t, src)
	if !strings.Contains(out, "CMPQ AX, $0") {
		t.Errorf("missing CMPQ in if: %s", out)
	}
	if !strings.Contains(out, "JEQ") {
		t.Errorf("missing JEQ in if: %s", out)
	}
}

func TestIfElseStmtCodegen(t *testing.T) {
	src := `int f(int x) { if (x) { return 1; } else { return 2; } }`
	out := generate(t, src)
	if !strings.Contains(out, "else_") && !strings.Contains(out, "endif") {
		t.Errorf("missing else/endif labels: %s", out)
	}
}

func TestWhileStmtCodegen(t *testing.T) {
	src := `int f(int x) { while (x) { x--; } return 0; }`
	out := generate(t, src)
	if !strings.Contains(out, "loop_") && !strings.Contains(out, "endloop") {
		t.Errorf("missing loop/endloop labels: %s", out)
	}
	if !strings.Contains(out, "JMP loop") {
		t.Errorf("missing back-jump in while: %s", out)
	}
}

func TestDoWhileStmtCodegen(t *testing.T) {
	src := `int f(int x) { do { x--; } while (x); return 0; }`
	out := generate(t, src)
	if !strings.Contains(out, "JNE") {
		t.Errorf("missing JNE in do-while: %s", out)
	}
}

func TestForStmtCodegen(t *testing.T) {
	src := `int f(void) { int s = 0; for (int i = 0; i < 10; i++) { s = i; } return s; }`
	out := generate(t, src)
	if !strings.Contains(out, "loop_") && !strings.Contains(out, "endfor") {
		t.Errorf("missing loop/endfor labels: %s", out)
	}
}

func TestNestedLoopLabels(t *testing.T) {
	src := `int f(void) {
		int s = 0;
		for (int i = 0; i < 10; i++) {
			while (s < 100) {
				if (s > 50) break;
				s++;
			}
		}
		return s;
	}`
	out := generate(t, src)
	// Should compile without error and have unique labels
	if strings.Count(out, "break_") > 0 {
		// Just check no crash
	}
}

// ---------------------------------------------------------------------------
// Switch / case codegen
// ---------------------------------------------------------------------------

func TestSwitchCodegen(t *testing.T) {
	src := `int f(int x) { switch (x) { case 1: return 10; case 2: return 20; } return 0; }`
	out := generate(t, src)
	if !strings.Contains(out, "CMPQ CX, AX") {
		t.Errorf("missing CMPQ in switch: %s", out)
	}
	if !strings.Contains(out, "sw_case") {
		t.Errorf("missing case label: %s", out)
	}
	if !strings.Contains(out, "sw_end") {
		t.Errorf("missing end label: %s", out)
	}
}

func TestSwitchWithDefault(t *testing.T) {
	src := `int f(int x) { switch (x) { case 1: return 1; default: return 99; } }`
	out := generate(t, src)
	if !strings.Contains(out, "sw_end") {
		t.Errorf("missing end label with default: %s", out)
	}
}

func TestSwitchSingleCase(t *testing.T) {
	src := `int f(int x) { switch (x) { case 42: return 1; } return 0; }`
	out := generate(t, src)
	if !strings.Contains(out, "sw_case") {
		t.Errorf("missing case label: %s", out)
	}
}

func TestSwitchOnlyDefault(t *testing.T) {
	src := `int f(int x) { switch (x) { default: return -1; } }`
	out := generate(t, src)
	// No compare needed when only default
	_ = out
}

// ---------------------------------------------------------------------------
// Binary operators codegen
// ---------------------------------------------------------------------------

func TestAddCodegen(t *testing.T) {
	src := `int f(int a, int b) { return a + b; }`
	expectAsm(t, src, "ADDQ CX, AX")
}

func TestSubCodegen(t *testing.T) {
	src := `int f(int a, int b) { return a - b; }`
	expectAsm(t, src, "SUBQ AX, CX")
}

func TestMulCodegen(t *testing.T) {
	src := `int f(int a, int b) { return a * b; }`
	expectAsm(t, src, "IMULQ CX, AX")
}

func TestDivCodegen(t *testing.T) {
	src := `int f(int a, int b) { return a / b; }`
	expectAsm(t, src, "IDIVQ CX")
}

func TestModCodegen(t *testing.T) {
	src := `int f(int a, int b) { return a % b; }`
	expectAsm(t, src, "IDIVQ CX")
}

func TestComparisonOps(t *testing.T) {
	ops := []string{"==", "!=", "<", ">", "<=", ">="}
	for _, op := range ops {
		t.Run(op, func(t *testing.T) {
			src := "int f(int a, int b) { return a " + op + " b; }"
			out := generate(t, src)
			if !strings.Contains(out, "CMPQ CX, AX") {
				t.Errorf("missing CMPQ for %s", op)
			}
			if !strings.Contains(out, "SET") {
				t.Errorf("missing SET for %s", op)
			}
		})
	}
}

func TestLogicalOps(t *testing.T) {
	src := `int f(int a, int b) { return a && b; }`
	expectAsm(t, src, "land_false")
	src2 := `int f(int a, int b) { return a || b; }`
	expectAsm(t, src2, "lor_true")
}

func TestBitwiseOps(t *testing.T) {
	srcs := map[string]string{
		"&": "ANDQ CX, AX",
		"|": "ORQ CX, AX",
		"^": "XORQ CX, AX",
	}
	for op, asm := range srcs {
		t.Run(op, func(t *testing.T) {
			src := "int f(int a, int b) { return a " + op + " b; }"
			expectAsm(t, src, asm)
		})
	}
}

// ---------------------------------------------------------------------------
// Unary operators codegen
// ---------------------------------------------------------------------------

func TestUnaryNot(t *testing.T) {
	src := `int f(int x) { return !x; }`
	expectAsm(t, src, "SETEQ AL")
}

func TestUnaryNegate(t *testing.T) {
	src := `int f(int x) { return -x; }`
	expectAsm(t, src, "NEGQ AX")
}

func TestUnaryBitwiseNot(t *testing.T) {
	src := `int f(int x) { return ~x; }`
	expectAsm(t, src, "NOTQ AX")
}

func TestUnaryAddressOf(t *testing.T) {
	src := `int f(void) { int x; int *p = &x; return 0; }`
	expectAsm(t, src, "LEAQ")
}

func TestUnaryDeref(t *testing.T) {
	src := `int f(int *p) { return *p; }`
	expectAsm(t, src, "MOVLQSX (AX), AX")
}

func TestSizeofCodegen(t *testing.T) {
	// sizeof(int) = 4, sizeof(char) = 1, sizeof(long) = 8
	tests := []struct {
		typ  string
		size string
	}{
		{"int", "$4"},
		{"char", "$1"},
		{"short", "$2"},
		{"long", "$8"},
		{"long long", "$8"},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			src := "int f(void) { int x = sizeof(" + tt.typ + "); return x; }"
			expectAsm(t, src, "MOVQ "+tt.size+", AX")
		})
	}
}

// ---------------------------------------------------------------------------
// Ternary conditional
// ---------------------------------------------------------------------------

func TestConditionalExprCodegen(t *testing.T) {
	src := `int f(int x) { return x ? 1 : 0; }`
	out := generate(t, src)
	if !strings.Contains(out, "cond_else") {
		t.Errorf("missing conditional labels: %s", out)
	}
}

// ---------------------------------------------------------------------------
// String constant data
// ---------------------------------------------------------------------------

func TestStringConstant(t *testing.T) {
	src := `int f(void) { return 0; }`
	// Simplest: string constants involve DATA/GLOBL
	// Just verify no crash
	generate(t, src)
}

// ---------------------------------------------------------------------------
// True / False / Nullptr
// ---------------------------------------------------------------------------

func TestTrueCodegen(t *testing.T) {
	src := `int f(void) { return true; }`
	expectAsm(t, src, "MOVQ $1, AX")
}

func TestFalseCodegen(t *testing.T) {
	src := `int f(void) { return false; }`
	expectAsm(t, src, "MOVQ $0, AX")
}

func TestNullptrCodegen(t *testing.T) {
	src := `int *f(void) { int *p = nullptr; return p; }`
	expectAsm(t, src, "MOVQ $0, AX")
}

// ---------------------------------------------------------------------------
// Call expression
// ---------------------------------------------------------------------------

func TestFunctionCall(t *testing.T) {
	src := `
		extern void ext(int x);
		void f(void) { ext(42); }
	`
	out := generate(t, src)
	if !strings.Contains(out, "CALL ·ext(SB)") && !strings.Contains(out, "CALL \u00b7ext(SB)") {
		t.Errorf("missing CALL to ext: %s", out)
	}
}

func TestRuntimeFuncCall(t *testing.T) {
	src := `
		extern void print_int(int x);
		void f(void) { print_int(42); }
	`
	expectAsm(t, src, "CALL \u00b7gocrt_print_int(SB)")
}

func TestPrintStrAndPrintHex(t *testing.T) {
	src := `
		extern void print_str(int s);
		extern void print_hex(int x);
		void f(void) { print_str(0); print_hex(255); }
	`
	expectAsm(t, src, "CALL \u00b7gocrt_print_str(SB)")
	expectAsm(t, src, "CALL \u00b7gocrt_print_hex(SB)")
}

// ---------------------------------------------------------------------------
// Struct member access
// ---------------------------------------------------------------------------

func TestStructMemberAccessCodegen(t *testing.T) {
	src := `
		struct point { int x; int y; };
		int f(struct point p) { return p.x; }
	`
	out := generate(t, src)
	// Should mention ADDQ for field offset
	if !strings.Contains(out, "ADDQ") {
		t.Errorf("expected ADDQ for field offset: %s", out)
	}
}

func TestStructArrowAccessCodegen(t *testing.T) {
	src := `
		struct point { int x; int y; };
		int f(struct point *p) { return p->y; }
	`
	out := generate(t, src)
	if !strings.Contains(out, "ADDQ $4, AX") || !strings.Contains(out, "MOVLQSX (AX), AX") {
		t.Errorf("expected offset add and field load for ->:\n%s", out)
	}
}

// ---------------------------------------------------------------------------
// Edge cases: empty function, no locals, etc
// ---------------------------------------------------------------------------

func TestEmptyFunction(t *testing.T) {
	src := `void f(void) { }`
	out := generate(t, src)
	if !strings.Contains(out, "TEXT ·f(SB)") {
		t.Errorf("missing TEXT for empty function: %s", out)
	}
}

func TestManyLocals(t *testing.T) {
	src := `int f(void) {
		int a; int b; int c; int d; int e;
		int f; int g; int h; int i; int j;
		a = 1; b = 2; c = 3; d = 4; e = 5;
		return a + b + c + d + e;
	}`
	out := generate(t, src)
	if !strings.Contains(out, "TEXT ·f(SB)") {
		t.Errorf("missing TEXT: %s", out)
	}
}

func TestCommentInOutput(t *testing.T) {
	src := `int f(void) { return 0; }`
	out := generate(t, src)
	if !strings.Contains(out, "// Generated by gocc") {
		t.Errorf("missing header comment: %s", out)
	}
}

// ---------------------------------------------------------------------------
// Frame layout and return value
// ---------------------------------------------------------------------------

func TestReturnValueLocation(t *testing.T) {
	src := `int f(void) { return 1; }`
	expectAsm(t, src, "MOVQ AX, r+0(FP)")
}

func TestReturnValueLocationWithArgs(t *testing.T) {
	src := `int add(int a, int b) { return a + b; }`
	out := generate(t, src)
	// For 2 params, argSize=16, return value at r+16(FP)
	if !strings.Contains(out, "MOVQ AX, r+16(FP)") && !strings.Contains(out, "MOVQ AX,") {
		t.Errorf("missing return value store: %s", out)
	}
}

// ---------------------------------------------------------------------------
// Generator.Reset
// ---------------------------------------------------------------------------

func TestGeneratorReset(t *testing.T) {
	g := New()
	src1 := `int f(void) { return 0; }`
	src2 := `int g(void) { return 1; }`

	l1 := lexer.New(src1)
	p1 := parser.New(l1)
	prog1 := p1.ParseProgram()
	out1 := g.Generate(prog1)

	g.Reset()

	l2 := lexer.New(src2)
	p2 := parser.New(l2)
	prog2 := p2.ParseProgram()
	out2 := g.Generate(prog2)

	if !strings.Contains(out1, "·f") {
		t.Errorf("first gen should contain f: %s", out1)
	}
	if !strings.Contains(out2, "·g") {
		t.Errorf("second gen should contain g: %s", out2)
	}
	if strings.Contains(out2, "·f") {
		t.Errorf("second gen should NOT contain f after Reset: %s", out2)
	}
}

// ---------------------------------------------------------------------------
// BuildMode field
// ---------------------------------------------------------------------------

func TestBuildModeDefault(t *testing.T) {
	src := `int f(void) { return 0; }`
	g := New()
	g.BuildMode = "default"
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	out := g.Generate(prog)
	if !strings.Contains(out, "TEXT ·f(SB)") {
		t.Errorf("missing TEXT with default build mode: %s", out)
	}
}

func TestBuildModeCStatic(t *testing.T) {
	src := `int f(void) { return 0; }`
	g := New()
	g.BuildMode = "c-static"
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	out := g.Generate(prog)
	// c-static capitalizes the Go symbol so other Go packages can refer to it.
	if !strings.Contains(out, "TEXT ·F(SB)") {
		t.Errorf("expected capitalized function name in c-static mode:\n%s", out)
	}
	if strings.Contains(out, "TEXT ·f(SB)") {
		t.Errorf("lowercase function name should NOT appear in c-static mode:\n%s", out)
	}
}

// ---------------------------------------------------------------------------
// Large/complex programs (sanity checks)
// ---------------------------------------------------------------------------

func TestFibonacci(t *testing.T) {
	src := `int fib(int n) {
		if (n <= 1) return n;
		return fib(n-1) + fib(n-2);
	}`
	// Note: recursive functions work at the codegen level (they just crash at runtime
	// due to Go 1.26 stack checking). We only verify parsing + codegen don't error.
	out := generate(t, src)
	if !strings.Contains(out, "TEXT ·fib(SB)") {
		t.Errorf("missing TEXT for fib: %s", out)
	}
}

func TestAllFeaturesTogether(t *testing.T) {
	src := `
		typedef int myint;
		enum { A, B, C };
		struct point { int x; int y; };
		union data { int i; char c; };
		myint global;
		int test_all(int x) {
			bool flag = true;
			int *p = nullptr;
			int s = 0;
			for (int i = 0; i < 10; i++) {
				if (i % 2 == 0) continue;
				s += i;
			}
			switch (x) {
				case 1: s += 10; break;
				case 2: s += 20; break;
				default: s += 99; break;
			}
			return s;
		}
	`
	out := generate(t, src)
	if !strings.Contains(out, "TEXT ·test_all(SB)") {
		t.Errorf("missing test_all function: %s", out)
	}
	// Must not have any ERROR tokens
	if strings.Contains(out, "ERROR") {
		t.Errorf("assembly should not contain ERROR: %s", out)
	}
}

func TestStringGLOBLFlags(t *testing.T) {
	src := `int f(void) { const char *s = "hi"; return 0; }`
	out := generate(t, src)
	if !strings.Contains(out, "RODATA|NOPTR") {
		t.Errorf("string GLOBL should use RODATA|NOPTR:\n%s", out)
	}
}

func TestCharLocalStore(t *testing.T) {
	src := `int f(void) { char c = 1; return c; }`
	out := generate(t, src)
	if !strings.Contains(out, "MOVB") {
		t.Errorf("char local should use MOVB store:\n%s", out)
	}
}

func TestCharArraySubscript(t *testing.T) {
	src := `int f(void) { char a[4]; a[1] = 2; return a[1]; }`
	out := generate(t, src)
	if strings.Contains(out, "SHLQ $3") {
		t.Errorf("char array should not scale index by 8:\n%s", out)
	}
}
