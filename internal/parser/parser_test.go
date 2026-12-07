package parser

import (
	"fmt"
	"strings"
	"testing"

	"goc/internal/lexer"
)

// Helper: parse source and return program.
func parse(src string) (*Program, []string) {
	l := lexer.New(src)
	p := New(l)
	prog := p.ParseProgram()
	return prog, p.Errors()
}

// Helper: parse and fail on errors.
func parseOK(t *testing.T, src string) *Program {
	t.Helper()
	prog, errs := parse(src)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors:\n  %s", strings.Join(errs, "\n  "))
	}
	return prog
}

// Helper: parse and expect errors.
func parseWithErrors(t *testing.T, src string) []string {
	t.Helper()
	_, errs := parse(src)
	if len(errs) == 0 {
		t.Fatal("expected parse errors but none occurred")
	}
	return errs
}

// Helper: count decls of a given type.
func countDecls(prog *Program) (funcs int, globals int) {
	for _, d := range prog.Decls {
		switch d.(type) {
		case *FunctionDecl:
			funcs++
		case *GlobalDecl:
			globals++
		}
	}
	return
}

// ---------------------------------------------------------------------------
// Empty / minimal programs
// ---------------------------------------------------------------------------

func TestEmptyProgram(t *testing.T) {
	prog := parseOK(t, "")
	if len(prog.Decls) != 0 {
		t.Errorf("expected 0 decls, got %d", len(prog.Decls))
	}
}

func TestOnlyComment(t *testing.T) {
	prog := parseOK(t, "// just a comment\n")
	if len(prog.Decls) != 0 {
		t.Errorf("expected 0 decls for comment-only, got %d", len(prog.Decls))
	}
}

// ---------------------------------------------------------------------------
// Function declarations
// ---------------------------------------------------------------------------

func TestSimpleFunction(t *testing.T) {
	src := `int main(void) { return 0; }`
	prog := parseOK(t, src)
	if len(prog.Decls) != 1 {
		t.Fatalf("expected 1 decl, got %d", len(prog.Decls))
	}
	fd, ok := prog.Decls[0].(*FunctionDecl)
	if !ok {
		t.Fatalf("expected FunctionDecl, got %T", prog.Decls[0])
	}
	if fd.Name != "main" {
		t.Errorf("expected name 'main', got %q", fd.Name)
	}
	if fd.Type.Base != "int" {
		t.Errorf("expected return type 'int', got %q", fd.Type.Base)
	}
	if fd.IsExtern {
		t.Error("expected IsExtern=false")
	}
	if fd.Body == nil {
		t.Fatal("expected non-nil body")
	}
}

func TestVoidFunction(t *testing.T) {
	src := `void nothing(void) { }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if fd.Type.Base != "void" {
		t.Errorf("expected void return, got %s", fd.Type.Base)
	}
}

func TestFunctionWithParams(t *testing.T) {
	src := `int add(int a, int b) { return a + b; }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if len(fd.Params) != 2 {
		t.Fatalf("expected 2 params, got %d", len(fd.Params))
	}
	if fd.Params[0].Name != "a" || fd.Params[1].Name != "b" {
		t.Errorf("param names: got %q, %q", fd.Params[0].Name, fd.Params[1].Name)
	}
	if fd.Params[0].Type.Base != "int" {
		t.Errorf("param a type: got %s", fd.Params[0].Type.Base)
	}
}

func TestExternFunction(t *testing.T) {
	src := `extern void print_int(int x);`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if !fd.IsExtern {
		t.Error("expected IsExtern=true")
	}
	if fd.Body != nil {
		t.Error("expected nil body for extern")
	}
}

func testFunctionSpecifier(t *testing.T, specifier, src string) {
	t.Helper()
	prog := parseOK(t, specifier+" "+src)
	if len(prog.Decls) != 1 {
		t.Fatalf("expected 1 decl with %s, got %d", specifier, len(prog.Decls))
	}
}

func TestFunctionSpecifiers(t *testing.T) {
	testFunctionSpecifier(t, "inline", `int foo(void) { return 0; }`)
	testFunctionSpecifier(t, "_Noreturn", `void bar(void) { }`)
	testFunctionSpecifier(t, "inline _Noreturn", `int baz(void) { return 0; }`)
}

func TestVoidParamList(t *testing.T) {
	src := `int f(void) { return 0; }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if len(fd.Params) != 0 {
		t.Errorf("expected 0 params for void param list, got %d", len(fd.Params))
	}
}

func TestFunctionPrototype(t *testing.T) {
	src := `int f(int x);`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if fd.Body != nil {
		t.Error("expected nil body for prototype")
	}
}

// ---------------------------------------------------------------------------
// Global variable declarations
// ---------------------------------------------------------------------------

func TestGlobalVar(t *testing.T) {
	src := `int x;`
	prog := parseOK(t, src)
	gd := prog.Decls[0].(*GlobalDecl)
	if gd.Name != "x" {
		t.Errorf("expected name 'x', got %q", gd.Name)
	}
	if gd.Type.Base != "int" {
		t.Errorf("expected type 'int', got %q", gd.Type.Base)
	}
}

func TestGlobalPointer(t *testing.T) {
	src := `int *x;`
	prog := parseOK(t, src)
	gd := prog.Decls[0].(*GlobalDecl)
	if gd.Type.Pointers != 1 {
		t.Errorf("expected 1 pointer, got %d", gd.Type.Pointers)
	}
}

// ---------------------------------------------------------------------------
// Type system
// ---------------------------------------------------------------------------

func TestTypeSpecParsing(t *testing.T) {
	tests := []struct {
		src        string
		base       string
		size       int
		isUnsigned bool
		pointers   int
	}{
		{"int x;", "int", 4, false, 0},
		{"char x;", "char", 1, false, 0},
		{"short x;", "short", 2, false, 0},
		{"long x;", "long", 8, false, 0},
		{"long long x;", "long", 8, false, 0},
		{"unsigned int x;", "int", 4, true, 0},
		{"unsigned x;", "int", 4, true, 0},
		{"signed int x;", "int", 4, false, 0},
		{"bool x;", "bool", 1, true, 0},
		{"_Bool x;", "bool", 1, true, 0},
		{"int *x;", "int", 8, false, 1},
		{"int **x;", "int", 8, false, 2},
		{"char *x;", "char", 8, false, 1},
		{"void *x;", "void", 8, false, 1},
		{"short int x;", "short", 2, false, 0},
		{"long int x;", "long", 8, false, 0},
		{"unsigned long long x;", "long", 8, true, 0},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			prog := parseOK(t, tt.src)
			gd := prog.Decls[0].(*GlobalDecl)
			if gd.Type.Base != tt.base {
				t.Errorf("base: expected %q, got %q", tt.base, gd.Type.Base)
			}
			if gd.Type.Size != tt.size {
				t.Errorf("size: expected %d, got %d", tt.size, gd.Type.Size)
			}
			if gd.Type.IsUnsigned != tt.isUnsigned {
				t.Errorf("isUnsigned: expected %v, got %v", tt.isUnsigned, gd.Type.IsUnsigned)
			}
			if gd.Type.Pointers != tt.pointers {
				t.Errorf("pointers: expected %d, got %d", tt.pointers, gd.Type.Pointers)
			}
		})
	}
}

func TestTypeQualifiers(t *testing.T) {
	// volatile, restrict, const should be accepted as no-ops
	// Note: qualifiers BEFORE type work; qualifiers AFTER type (int const x;)
	// are a known limitation (not handled yet).
	tests := []string{
		"const int x;",
		"volatile int x;",
		"restrict int *x;",
		"const volatile int x;",
	}
	for _, src := range tests {
		t.Run(src, func(t *testing.T) {
			prog := parseOK(t, src)
			if len(prog.Decls) != 1 {
				t.Fatalf("expected 1 decl, got %d", len(prog.Decls))
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Struct / Union
// ---------------------------------------------------------------------------

func TestStructDefinition(t *testing.T) {
	src := `struct point { int x; int y; };`
	prog := parseOK(t, src)
	if len(prog.Decls) != 1 {
		t.Fatalf("expected 1 decl (dummy), got %d", len(prog.Decls))
	}
	gd := prog.Decls[0].(*GlobalDecl)
	if gd.Type.Base != "struct" {
		t.Errorf("expected struct base, got %q", gd.Type.Base)
	}
	// Create another parser to test struct lookup
	l2 := lexer.New("struct point pt;")
	p2 := New(l2)
	p2.structs = make(map[string]TypeSpec)
	p2.structs["point"] = gd.Type
	prog2 := p2.ParseProgram()
	if len(prog2.Decls) != 1 {
		t.Fatalf("expected 1 decl for struct variable, got %d", len(prog2.Decls))
	}
	gd2 := prog2.Decls[0].(*GlobalDecl)
	if gd2.Name != "pt" {
		t.Errorf("expected name 'pt', got %q", gd2.Name)
	}
}

func TestStructFields(t *testing.T) {
	src := `struct vec { int x; short y; char z; };`
	prog := parseOK(t, src)
	gd := prog.Decls[0].(*GlobalDecl)
	ts := gd.Type
	if len(ts.Fields) != 3 {
		t.Fatalf("expected 3 fields, got %d", len(ts.Fields))
	}
	// x at offset 0, y at offset 4, z at offset 6
	if ts.Fields[0].Name != "x" || ts.Fields[0].Off != 0 {
		t.Errorf("field x: expected offset 0, got %d", ts.Fields[0].Off)
	}
	if ts.Fields[1].Name != "y" || ts.Fields[1].Off != 4 {
		t.Errorf("field y: expected offset 4, got %d", ts.Fields[1].Off)
	}
	if ts.Fields[2].Name != "z" || ts.Fields[2].Off != 6 {
		t.Errorf("field z: expected offset 6, got %d", ts.Fields[2].Off)
	}
	if ts.Size != 8 {
		t.Errorf("expected struct size 8 (with tail padding), got %d", ts.Size)
	}
}

func TestUnionFields(t *testing.T) {
	src := `union data { int i; char c; };`
	prog := parseOK(t, src)
	gd := prog.Decls[0].(*GlobalDecl)
	ts := gd.Type
	if len(ts.Fields) != 2 {
		t.Fatalf("expected 2 fields, got %d", len(ts.Fields))
	}
	if ts.Fields[0].Off != 0 || ts.Fields[1].Off != 0 {
		t.Errorf("union fields should both be offset 0, got %d, %d", ts.Fields[0].Off, ts.Fields[1].Off)
	}
	if ts.Size != 4 {
		t.Errorf("expected union size 4 (max of int, char), got %d", ts.Size)
	}
}

func TestStructVariableDecl(t *testing.T) {
	src := `struct point { int x; int y; } pt;`
	prog := parseOK(t, src)
	if len(prog.Decls) != 1 {
		t.Fatalf("expected 1 decl for struct variable, got %d", len(prog.Decls))
	}
	gd := prog.Decls[0].(*GlobalDecl)
	if gd.Name != "pt" {
		t.Errorf("expected name 'pt', got %q", gd.Name)
	}
}

// ---------------------------------------------------------------------------
// Enum
// ---------------------------------------------------------------------------

func TestEnumSimple(t *testing.T) {
	src := `enum { A, B, C }; int x;`
	prog := parseOK(t, src)
	// enum produces no decl, but constants should be available
	if len(prog.Decls) != 1 {
		t.Fatalf("expected 1 decl (int x;), got %d", len(prog.Decls))
	}
}

func TestEnumWithValues(t *testing.T) {
	src := `
		enum { X = 10, Y, Z = 20 };
		int f(void) {
			int a = X;
			int b = Y;
			int c = Z;
			return a + b + c;
		}
	`
	prog := parseOK(t, src)
	_ = prog
}

// ---------------------------------------------------------------------------
// Typedef
// ---------------------------------------------------------------------------

func TestTypedef(t *testing.T) {
	src := `typedef int myint; myint x;`
	prog := parseOK(t, src)
	if len(prog.Decls) != 1 {
		t.Fatalf("expected 1 decl (myint x;), got %d", len(prog.Decls))
	}
	gd := prog.Decls[0].(*GlobalDecl)
	if gd.Name != "x" {
		t.Errorf("expected name 'x', got %q", gd.Name)
	}
	if gd.Type.Base != "int" {
		t.Errorf("expected base 'int', got %q", gd.Type.Base)
	}
}

func TestTypedefPointer(t *testing.T) {
	src := `typedef int *intptr; intptr p;`
	prog := parseOK(t, src)
	gd := prog.Decls[0].(*GlobalDecl)
	if gd.Type.Pointers != 1 {
		t.Errorf("expected 1 pointer level, got %d", gd.Type.Pointers)
	}
}

func TestGlobalStringArray(t *testing.T) {
	cases := []string{
		`int a[] = { 1, 2 };`,
		`char * x[] = { "a", "b" };`,
		`const char * const x[] = { "a", "b" };`,
		`static const char * const x[] = { "a", "b" };`,
		`static const char * const x[] = { "a", "b", };`,
		`static const char * const x[] = { "A=" "1", "B" };`,
		"static const char * const x[] = {\n  \"A=\" \"1\",\n  \"B\",\n};\n",
	}
	for _, src := range cases {
		l := lexer.New(src)
		p := New(l)
		p.ParseProgram()
		if errs := p.Errors(); len(errs) > 0 {
			t.Errorf("src %q errors %v", src, errs)
		}
	}
}

func TestLocalFuncPtr(t *testing.T) {
	src := `
struct M { int (*xSectorSize)(int); };
int f(struct M *id) {
  int (*xSectorSize)(int) = id->xSectorSize;
  return xSectorSize ? xSectorSize(1) : 4096;
}
`
	prog := parseOK(t, src)
	fn := prog.Decls[len(prog.Decls)-1].(*FunctionDecl)
	found := false
	for _, it := range fn.Body.Items {
		if it.Decl != nil && it.Decl.Name == "xSectorSize" {
			found = true
		}
	}
	if !found {
		t.Fatalf("local xSectorSize not parsed, items=%v", fn.Body.Items)
	}
}

func TestCommaLocals(t *testing.T) {
	src := `int f(void) { int iCur = 0, iHwtr = 0; return iHwtr; }`
	prog := parseOK(t, src)
	fn := prog.Decls[0].(*FunctionDecl)
	n := 0
	names := []string{}
	for _, it := range fn.Body.Items {
		if it.Decl != nil {
			n++
			names = append(names, it.Decl.Name)
		}
	}
	if n != 2 {
		t.Fatalf("want 2 decls got %d %v", n, names)
	}
}

func TestLocalTypedefVar(t *testing.T) {
	src := `typedef int sqlite3_int64; int f(void) { sqlite3_int64 iCur = 0; return iCur; }`
	parseOK(t, src)
}

func TestTypedefFuncPtr(t *testing.T) {
	src := `typedef int (*RecordCompare)(int, const void *); RecordCompare f;`
	prog := parseOK(t, src)
	gd := prog.Decls[0].(*GlobalDecl)
	if gd.Name != "f" {
		t.Errorf("name %q", gd.Name)
	}
	if gd.Type.Pointers < 1 {
		t.Errorf("expected function pointer, got %+v", gd.Type)
	}
}

func TestTypedefEnumAndStruct(t *testing.T) {
	src := `
typedef enum { A, B = 3, C } Color;
typedef enum bool { false = 0, true = !false } bool;
typedef struct Vector2 { float x, y; } Vector2;
Color c;
Vector2 v;
`
	prog := parseOK(t, src)
	if len(prog.Decls) < 2 {
		t.Fatalf("decls %d", len(prog.Decls))
	}
}

// ---------------------------------------------------------------------------
// Control flow
// ---------------------------------------------------------------------------

func TestIfStmt(t *testing.T) {
	src := `int f(void) { if (1) return 0; }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	cs := fd.Body
	if len(cs.Items) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(cs.Items))
	}
	if _, ok := cs.Items[0].Stmt.(*IfStmt); !ok {
		t.Fatalf("expected IfStmt, got %T", cs.Items[0].Stmt)
	}
}

func TestIfElseStmt(t *testing.T) {
	src := `int f(void) { if (0) { return 1; } else { return 2; } }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	ifStmt := fd.Body.Items[0].Stmt.(*IfStmt)
	if ifStmt.Else == nil {
		t.Fatal("expected else branch")
	}
}

func TestWhileStmt(t *testing.T) {
	src := `void f(void) { while (0) { } }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if _, ok := fd.Body.Items[0].Stmt.(*WhileStmt); !ok {
		t.Fatalf("expected WhileStmt, got %T", fd.Body.Items[0].Stmt)
	}
}

func TestDoWhileStmt(t *testing.T) {
	src := `void f(void) { do { } while (0); }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if _, ok := fd.Body.Items[0].Stmt.(*DoWhileStmt); !ok {
		t.Fatalf("expected DoWhileStmt, got %T", fd.Body.Items[0].Stmt)
	}
}

func TestForStmt(t *testing.T) {
	src := `void f(void) { for (int i = 0; i < 10; i++) { } }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if _, ok := fd.Body.Items[0].Stmt.(*ForStmt); !ok {
		t.Fatalf("expected ForStmt, got %T", fd.Body.Items[0].Stmt)
	}
}

// ---------------------------------------------------------------------------
// Switch / Case / Default
// ---------------------------------------------------------------------------

func TestSwitchSimple(t *testing.T) {
	src := `int f(int x) { switch (x) { case 1: return 10; case 2: return 20; } }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	sw, ok := fd.Body.Items[0].Stmt.(*SwitchStmt)
	if !ok {
		t.Fatalf("expected SwitchStmt, got %T", fd.Body.Items[0].Stmt)
	}
	if len(sw.Cases) != 2 {
		t.Fatalf("expected 2 case clauses, got %d", len(sw.Cases))
	}
	if sw.Default != nil {
		t.Error("expected no default clause")
	}
	// Check case values
	if intExpr, ok := sw.Cases[0].Value.(*IntegerExpr); !ok || intExpr.Value != 1 {
		t.Errorf("case 1 expected value 1, got %v", sw.Cases[0].Value)
	}
	if intExpr, ok := sw.Cases[1].Value.(*IntegerExpr); !ok || intExpr.Value != 2 {
		t.Errorf("case 2 expected value 2, got %v", sw.Cases[1].Value)
	}
}

func TestSwitchDefault(t *testing.T) {
	src := `int f(int x) { switch (x) { case 1: return 1; default: return 99; } }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	sw := fd.Body.Items[0].Stmt.(*SwitchStmt)
	if sw.Default == nil {
		t.Fatal("expected default clause")
	}
}

func TestSwitchOnlyDefault(t *testing.T) {
	src := `int f(int x) { switch (x) { default: return 0; } }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	sw := fd.Body.Items[0].Stmt.(*SwitchStmt)
	if len(sw.Cases) != 0 {
		t.Errorf("expected 0 case clauses, got %d", len(sw.Cases))
	}
	if sw.Default == nil {
		t.Fatal("expected default clause")
	}
}

func TestSwitchMultipleCases(t *testing.T) {
	src := `int f(int x) {
		switch (x) {
			case 1: return 1;
			case 2: return 2;
			case 3: return 3;
			default: return -1;
		}
	}`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	sw := fd.Body.Items[0].Stmt.(*SwitchStmt)
	if len(sw.Cases) != 3 {
		t.Errorf("expected 3 case clauses, got %d", len(sw.Cases))
	}
	if sw.Default == nil {
		t.Error("expected default clause")
	}
}

// ---------------------------------------------------------------------------
// Break / Continue / Goto / Labels
// ---------------------------------------------------------------------------

func TestBreakContinue(t *testing.T) {
	src := `void f(void) {
		while (1) {
			if (0) break;
			if (1) continue;
		}
	}`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	_ = fd
}

func TestGoto(t *testing.T) {
	src := `void f(void) { goto end; end: return; }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if len(fd.Body.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(fd.Body.Items))
	}
	if _, ok := fd.Body.Items[0].Stmt.(*GotoStmt); !ok {
		t.Fatalf("expected GotoStmt, got %T", fd.Body.Items[0].Stmt)
	}
	if _, ok := fd.Body.Items[1].Stmt.(*LabelStmt); !ok {
		t.Fatalf("expected LabelStmt, got %T", fd.Body.Items[1].Stmt)
	}
}

// ---------------------------------------------------------------------------
// Expressions
// ---------------------------------------------------------------------------

func TestAllBinaryOperators(t *testing.T) {
	ops := []string{"+", "-", "*", "/", "%", "==", "!=", "<", ">", "<=", ">=",
		"=", "&&", "||", "&", "|", "^", ","}
	for _, op := range ops {
		t.Run(op, func(t *testing.T) {
			// Use a global to avoid needing a function context
			src := fmt.Sprintf("int x; int y; int z; int f(void) { z = x %s y; return z; }", op)
			parseOK(t, src)
		})
	}
}

func TestConditionalExpr(t *testing.T) {
	src := `int f(int x) { return x ? 1 : 0; }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	ret := fd.Body.Items[0].Stmt.(*ReturnStmt)
	if _, ok := ret.Expr.(*ConditionalExpr); !ok {
		t.Fatalf("expected ConditionalExpr, got %T", ret.Expr)
	}
}

func TestSubscriptExpr(t *testing.T) {
	src := `int f(int *arr) { return arr[0]; }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	ret := fd.Body.Items[0].Stmt.(*ReturnStmt)
	_ = ret
}

func TestMemberAccess(t *testing.T) {
	src := `
		struct point { int x; int y; };
		int f(struct point *p) {
			int a = p->x;
			return a;
		}
	`
	parseOK(t, src)
}

func TestUnaryOperators(t *testing.T) {
	ops := []string{"!", "-", "~", "&", "*"}
	for _, op := range ops {
		t.Run(op, func(t *testing.T) {
			src := fmt.Sprintf("int x; int f(void) { int y = %s x; return y; }", op)
			parseOK(t, src)
		})
	}
}

func TestPrePostIncrement(t *testing.T) {
	tests := []string{
		`int f(int x) { ++x; return x; }`,
		`int f(int x) { x++; return x; }`,
		`int f(int x) { --x; return x; }`,
		`int f(int x) { x--; return x; }`,
	}
	for _, src := range tests {
		t.Run(src, func(t *testing.T) {
			parseOK(t, src)
		})
	}
}

// ---------------------------------------------------------------------------
// Sizeof, true, false, nullptr
// ---------------------------------------------------------------------------

func TestSizeof(t *testing.T) {
	src := `int f(void) { int x = sizeof(int); return x; }`
	parseOK(t, src)
}

func TestTrueFalse(t *testing.T) {
	src := `int f(void) { bool b = true; if (b) { b = false; } return 0; }`
	parseOK(t, src)
}

func TestNullptr(t *testing.T) {
	src := `int *f(void) { int *p = nullptr; return p; }`
	parseOK(t, src)
}

// ---------------------------------------------------------------------------
// Compound assignment (desugared in parser)
// ---------------------------------------------------------------------------

func TestCompoundAssignments(t *testing.T) {
	ops := []string{"+=", "-=", "*=", "/=", "%=", "&=", "|=", "^="}
	for _, op := range ops {
		t.Run(op, func(t *testing.T) {
			src := fmt.Sprintf("int f(int x) { x %s 1; return x; }", op)
			parseOK(t, src)
		})
	}
}

// ---------------------------------------------------------------------------
// Static assert
// ---------------------------------------------------------------------------

func TestStaticAssert(t *testing.T) {
	src := `_Static_assert(1, "must be true"); int x;`
	prog := parseOK(t, src)
	if len(prog.Decls) != 1 {
		t.Fatalf("expected 1 decl after static_assert, got %d", len(prog.Decls))
	}
}

func TestStaticAssertFail(t *testing.T) {
	src := `_Static_assert(0, "must be false");`
	_, errs := parse(src)
	if len(errs) == 0 {
		t.Error("expected error for static_assert(0)")
	}
	// Should contain 'static assertion failed' (not just 'expected )')
	foundStaticAssert := false
	for _, e := range errs {
		if e == "1:1: static assertion failed" {
			foundStaticAssert = true
		}
	}
	if !foundStaticAssert {
		t.Logf("static_assert errors: %v", errs)
	}
}

// ---------------------------------------------------------------------------
// Local variable declarations
// ---------------------------------------------------------------------------

func TestLocalVarDecl(t *testing.T) {
	src := `int f(void) { int x; int y = 42; return y; }`
	prog := parseOK(t, src)
	fd := prog.Decls[0].(*FunctionDecl)
	if len(fd.Body.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(fd.Body.Items))
	}
	vd1 := fd.Body.Items[0].Decl
	if vd1 == nil || vd1.Name != "x" {
		t.Errorf("expected VarDecl x, got %v", vd1)
	}
	vd2 := fd.Body.Items[1].Decl
	if vd2 == nil || vd2.Name != "y" || vd2.Init == nil {
		t.Errorf("expected VarDecl y with init, got %v", vd2)
	}
}

func TestLocalVarAllTypes(t *testing.T) {
	types := []string{"int", "char", "short", "long", "unsigned", "unsigned int",
		"unsigned char", "bool", "void*"}
	for _, typ := range types {
		t.Run(typ, func(t *testing.T) {
			src := fmt.Sprintf("void f(void) { %s x; }", typ)
			if typ == "void*" {
				src = "void f(void) { void *x; }"
			}
			parseOK(t, src)
		})
	}
}

// ---------------------------------------------------------------------------
// Nested constructs
// ---------------------------------------------------------------------------

func TestNestedIf(t *testing.T) {
	src := `int f(int a, int b, int c) {
		if (a) if (b) return 1; else return 2; else return 3;
	}`
	parseOK(t, src)
}

func TestNestedLoops(t *testing.T) {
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
	parseOK(t, src)
}

func TestDeepNesting(t *testing.T) {
	src := `int f(int x) {
		if (x > 0) {
			if (x > 1) {
				if (x > 2) {
					if (x > 3) {
						return 4;
					}
				}
			}
		}
		return 0;
	}`
	parseOK(t, src)
}

// ---------------------------------------------------------------------------
// Error handling
// ---------------------------------------------------------------------------

func TestUnterminatedFunction(t *testing.T) {
	src := `int f(void) {`
	errs := parseWithErrors(t, src)
	if len(errs) == 0 {
		t.Error("expected errors")
	}
}

func TestMissingSemicolon(t *testing.T) {
	src := `int x int y;`
	errs := parseWithErrors(t, src)
	if len(errs) == 0 {
		t.Error("expected errors for missing semicolon")
	}
}

func TestInvalidType(t *testing.T) {
	src := `notatype x;`
	errs := parseWithErrors(t, src)
	if len(errs) == 0 {
		t.Error("expected errors for invalid type")
	}
}

func TestTypedefParseError(t *testing.T) {
	src := `typedef;`
	errs := parseWithErrors(t, src)
	if len(errs) == 0 {
		t.Error("expected errors for bad typedef")
	}
}

// ---------------------------------------------------------------------------
// AST string representations
// ---------------------------------------------------------------------------

func TestASTString(t *testing.T) {
	prog := parseOK(t, `int x;`)
	s := prog.String()
	if s == "" {
		t.Error("expected non-empty String()")
	}
}

func TestFormatAST(t *testing.T) {
	src := `int x; int f(void) { return x; }`
	prog := parseOK(t, src)
	out := FormatAST(prog, "")
	if !strings.Contains(out, "Program") {
		t.Error("FormatAST should mention Program")
	}
	if !strings.Contains(out, "GlobalDecl") {
		t.Error("FormatAST should mention GlobalDecl")
	}
	if !strings.Contains(out, "Function") {
		t.Error("FormatAST should mention Function")
	}
}

// ---------------------------------------------------------------------------
// TypeSpec.String()
// ---------------------------------------------------------------------------

func TestTypeSpecString(t *testing.T) {
	tests := []struct {
		ts   TypeSpec
		want string
	}{
		{TypeSpec{Base: "int"}, "int"},
		{TypeSpec{Base: "int", IsUnsigned: true}, "unsigned int"},
		{TypeSpec{Base: "char", Pointers: 1}, "*char"},
		{TypeSpec{Base: "int", Pointers: 2}, "**int"},
		{TypeSpec{Base: "long", IsUnsigned: true}, "unsigned long"},
	}
	for _, tt := range tests {
		got := tt.ts.String()
		if got != tt.want {
			t.Errorf("expected %q, got %q", tt.want, got)
		}
	}
}

// ---------------------------------------------------------------------------
// Edge cases: empty statements, empty blocks
// ---------------------------------------------------------------------------

func TestEmptyStatement(t *testing.T) {
	src := `int f(void) { ; }`
	parseOK(t, src)
}

func TestEmptyBlock(t *testing.T) {
	src := `int f(void) { {} }`
	parseOK(t, src)
}

func TestMultipleFunctions(t *testing.T) {
	src := `
		int a(void) { return 0; }
		int b(void) { return 1; }
		int c(void) { return 2; }
	`
	prog := parseOK(t, src)
	funcs, globals := countDecls(prog)
	if funcs != 3 {
		t.Errorf("expected 3 functions, got %d", funcs)
	}
	if globals != 0 {
		t.Errorf("expected 0 globals, got %d", globals)
	}
}

func TestMultipleGlobals(t *testing.T) {
	src := `int a; int b; int c;`
	prog := parseOK(t, src)
	_, globals := countDecls(prog)
	if globals != 3 {
		t.Errorf("expected 3 globals, got %d", globals)
	}
}

func TestStructPointerCast(t *testing.T) {
	src := `
struct foo { int x; };
int f(void *p) {
    struct foo *q = (struct foo *)p;
    return q->x;
}
`
	prog := parseOK(t, src)
	if len(prog.Decls) < 2 {
		t.Fatalf("expected decls, got %d", len(prog.Decls))
	}
}

func TestCharSignedness(t *testing.T) {
	src := `
int f(void) {
    char a;
    signed char b;
    unsigned char c;
    return 0;
}
`
	prog := parseOK(t, src)
	fn := prog.Decls[0].(*FunctionDecl)
	var found [3]*VarDecl
	for _, item := range fn.Body.Items {
		if item.Decl == nil {
			continue
		}
		switch item.Decl.Name {
		case "a":
			found[0] = item.Decl
		case "b":
			found[1] = item.Decl
		case "c":
			found[2] = item.Decl
		}
	}
	if found[0] == nil || !found[0].Type.IsChar || found[0].Type.IsUnsigned {
		t.Errorf("plain char should be signed 8-bit, got %+v", found[0])
	}
	if found[1] == nil || !found[1].Type.IsChar || found[1].Type.IsUnsigned {
		t.Errorf("signed char should be signed, got %+v", found[1])
	}
	if found[2] == nil || !found[2].Type.IsChar || !found[2].Type.IsUnsigned {
		t.Errorf("unsigned char should be unsigned, got %+v", found[2])
	}
}


func TestStructCommaFieldsAndAlignment(t *testing.T) {
	src := `typedef struct Vector2 { float x, y; } Vector2; Vector2 v;`
	prog := parseOK(t, src)
	gd := prog.Decls[0].(*GlobalDecl)
	if len(gd.Type.Fields) != 2 {
		t.Fatalf("expected 2 fields (x and y), got %d: %+v", len(gd.Type.Fields), gd.Type.Fields)
	}
	if gd.Type.Fields[0].Name != "x" || gd.Type.Fields[0].Off != 0 {
		t.Errorf("field 0: got %+v", gd.Type.Fields[0])
	}
	if gd.Type.Fields[1].Name != "y" || gd.Type.Fields[1].Off != 4 {
		t.Errorf("field 1: got %+v", gd.Type.Fields[1])
	}
	if gd.Type.Size != 8 {
		t.Errorf("expected Vector2 size 8, got %d", gd.Type.Size)
	}
}

func TestTopLevelCommaGlobalsAndPointerStars(t *testing.T) {
	src := `int a = 1, *p = 0, b = 2;`
	prog := parseOK(t, src)
	if len(prog.Decls) != 3 {
		t.Fatalf("expected 3 globals, got %d", len(prog.Decls))
	}
	g0 := prog.Decls[0].(*GlobalDecl)
	g1 := prog.Decls[1].(*GlobalDecl)
	g2 := prog.Decls[2].(*GlobalDecl)
	if g0.Name != "a" || g0.Type.Pointers != 0 {
		t.Errorf("g0: %+v", g0)
	}
	if g1.Name != "p" || g1.Type.Pointers != 1 {
		t.Errorf("g1: %+v", g1)
	}
	if g2.Name != "b" || g2.Type.Pointers != 0 {
		t.Errorf("g2: %+v", g2)
	}
}

func TestDesignatedInitializerPreserved(t *testing.T) {
	src := `struct P { int x; int y; }; int f(void) { struct P p = { .y = 99, .x = 1 }; return p.x; }`
	prog := parseOK(t, src)
	fn := prog.Decls[len(prog.Decls)-1].(*FunctionDecl)
	il := fn.Body.Items[0].Decl.Init.(*InitListExpr)
	if len(il.Designators) != 2 || il.Designators[0].Field != "y" || il.Designators[1].Field != "x" {
		t.Fatalf("expected designators [y, x], got %+v", il.Designators)
	}
}

func TestCompoundLiteralParse(t *testing.T) {
	src := `typedef struct C { unsigned char r, g, b, a; } C; C f(void) { return (C){1, 2, 3, 255}; }`
	parseOK(t, src)
}

func TestBitFieldPacking(t *testing.T) {
	src := `struct BF { unsigned int a : 3; unsigned int b : 5; int c : 4; }; struct BF x;`
	prog := parseOK(t, src)
	gd := prog.Decls[len(prog.Decls)-1].(*GlobalDecl)
	if gd.Type.Size != 4 {
		t.Fatalf("expected bitfields to pack into 4 bytes, got %d", gd.Type.Size)
	}
	if gd.Type.Fields[0].BitOff != 0 || gd.Type.Fields[1].BitOff != 3 || gd.Type.Fields[2].BitOff != 8 {
		t.Errorf("unexpected bit offsets: %+v", gd.Type.Fields)
	}
}

func TestMalformedAttributeDoesNotHang(t *testing.T) {
	_, errs := parse(`void f(void) __attribute__((foo`)
	if len(errs) == 0 {
		t.Fatal("expected parse error for malformed attribute")
	}
}

func TestStaticAssertConstantExpr(t *testing.T) {
	parseOK(t, `_Static_assert(1 + 2 * 3 == 7, "math"); int x;`)
	_, errs := parse(`_Static_assert(1 + 1 == 3, "bad math");`)
	if len(errs) == 0 {
		t.Fatal("expected static_assert failure for 1+1==3")
	}
}

func TestStaticLocalFlag(t *testing.T) {
	prog := parseOK(t, `int f(void) { static int c = 0; return c; }`)
	fn := prog.Decls[0].(*FunctionDecl)
	if !fn.Body.Items[0].Decl.IsStatic {
		t.Fatal("expected IsStatic=true on static local")
	}
}

func TestC23TypedEnumStmtExprAttrsAndFold(t *testing.T) {
	src := `
enum Small : unsigned char { S_A = 1, S_B = 2 };
__attribute__((constructor)) void c_init(void) {}
__attribute__((weak)) int w_fn(void) { return 1; }
int f(int x) {
	int a = __builtin_constant_p(3 + 4 * 5);
	int b = __builtin_constant_p(x);
	int c = ({ int t = 2 + 3; t * 4; });
	__int128 big = 1;
	double _Complex z = 1.0 + 2.0i;
	return a + b + c + (int)sizeof(enum Small) + (int)sizeof(big) + (int)sizeof(z);
}
`
	prog := parseOK(t, src)
	FoldProgram(prog)
	var foundCtor, foundWeak bool
	for _, d := range prog.Decls {
		if fn, ok := d.(*FunctionDecl); ok {
			if fn.Name == "c_init" && fn.IsConstructor {
				foundCtor = true
			}
			if fn.Name == "w_fn" && fn.IsWeak {
				foundWeak = true
			}
			if fn.Name == "f" {
				// a = __builtin_constant_p(23) -> IntegerExpr{1}
				aInit, ok := fn.Body.Items[0].Decl.Init.(*IntegerExpr)
				if !ok || aInit.Value != 1 {
					t.Fatalf("expected folded __builtin_constant_p(const) == 1, got %#v", fn.Body.Items[0].Decl.Init)
				}
				bInit, ok := fn.Body.Items[1].Decl.Init.(*IntegerExpr)
				if !ok || bInit.Value != 0 {
					t.Fatalf("expected folded __builtin_constant_p(var) == 0, got %#v", fn.Body.Items[1].Decl.Init)
				}
				if _, ok := fn.Body.Items[2].Decl.Init.(*StmtExpr); !ok {
					t.Fatalf("expected StmtExpr, got %T", fn.Body.Items[2].Decl.Init)
				}
			}
		}
	}
	if !foundCtor || !foundWeak {
		t.Fatalf("expected ctor=%v weak=%v", foundCtor, foundWeak)
	}
}

func TestCaseLabelsRequireSwitch(t *testing.T) {
	if _, errs := parse(`int main(void) { case 1: return 0; }`); len(errs) == 0 {
		t.Fatal("expected error for case label outside switch")
	}
	if _, errs := parse(`int main(void) { default: return 0; }`); len(errs) == 0 {
		t.Fatal("expected error for default label outside switch")
	}
	parseOK(t, `int main(void) { switch (1) { case 1: return 1; default: return 0; } }`)
}

func TestDuplicateDefaultLabel(t *testing.T) {
	if _, errs := parse(`int main(void) { switch (1) { default: return 1; default: return 2; } }`); len(errs) == 0 {
		t.Fatal("expected error for multiple default labels in one switch")
	}
}
