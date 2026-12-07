package sema_test

import (
	"strings"
	"testing"

	"goc/internal/lexer"
	"goc/internal/parser"
	"goc/internal/sema"
)

// check parses src and runs semantic analysis over it. Parse errors are
// reported as test failures because the table tests target sema only.
func check(t *testing.T, src string) []sema.Diagnostic {
	t.Helper()
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors for source:\n%s\n%v", src, errs)
	}
	return sema.Check(prog)
}

func TestValidPrograms(t *testing.T) {
	valid := []string{
		`int main(void) { int x = 1; { int x = 2; return x; } }`,
		`int g; int g; int main(void) { g = 1; return g; }`,
		`extern int e; int e = 3; int main(void) { return e; }`,
		`int f(int a); int f(int a) { return a; } int main(void) { return f(1); }`,
		`int main(void) { int i; for (i = 0; i < 3; i++) { if (i) continue; } return 0; }`,
		`int main(void) { switch (1) { case 1: break; default: break; } return 0; }`,
		`int main(void) { goto done; done: return 0; }`,
		`struct S { int a; }; int main(void) { struct S s; s.a = 1; return s.a; }`,
		`int main(void) { char buf[4]; buf[0] = 0; return buf[0]; }`,
		`int f(int n, ...); int main(void) { return f(1, 2, 3); }`,
		`int main(void) { int x = 1; int *p = &x; return *p; }`,
		`int main(void) { int x = 1; return sizeof(x); }`,
		`int main(void) { int x = 1; switch (x) { case 1 + 1: return 1; case 3: return 2; } return 0; }`,
		`struct S { int a; }; int main(void) { struct S s, t; s = t; return s.a; }`,
		`int main(void) { int x = 1; double d = x; return (int)d; }`,
		`struct S { int a; }; int main(void) { struct S s; struct S *p = &s; p->a = 1; return p->a; }`,
		`int main(void) { int a[3]; a[0] = 1; int *p = a; return p[0] + *a; }`,
		`int printf(const char *, ...); int main(void) { printf("%d\n", 1); return 0; }`,
		`int main(void) { union U { int i; float f; } u = 1; return u.i; }`,
		`int main(void) { int *p = 0; return p == 0; }`,
		`void f(void); int main(void) { f(); return 0; }`,
		`int f(void) { return 1; } int main(void) { int (*fp)(void) = f; return fp(); }`,
		`int main(void) { int *p = 0; p = 0; return p == 0; }`,
		`int main(void) { void *q; int *p; q = p; p = q; return p == q; }`,
		`int main(void) { int *p = (int *)5; return p != 0; }`,
		`int main(void) { int a[2]; a[0] = 1; int *p = a; *p = 2; struct S { int x; } s; s.x = 3; return s.x; }`,
	}
	for _, src := range valid {
		if diags := check(t, src); len(diags) != 0 {
			t.Errorf("unexpected diagnostics for %q: %v", src, diags)
		}
	}
}

func TestInvalidPrograms(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`int main(void) { int x; int x; return 0; }`, "redeclaration of 'x'"},
		{`int main(void) { return y; }`, "use of undeclared identifier 'y'"},
		{`int f(void) { return 1; } int f(void) { return 2; }`, "redefinition of 'f'"},
		{`int x = 1; int x = 2;`, "redefinition of 'x'"},
		{`int f(int a, int a) { return a; }`, "redefinition of parameter 'a'"},
		{`int f(int x) { int x; return x; }`, "redeclaration of 'x'"},
		{`int main(void) { break; }`, "break statement not within loop or switch"},
		{`int main(void) { continue; }`, "continue statement not within a loop"},
		{`int main(void) { goto missing; return 0; }`, "label 'missing' used but not defined"},
		{`int main(void) { l: ; l: ; return 0; }`, "duplicate label 'l'"},
		{`int main(void) { switch (1) { case 1: return 1; case 1: return 2; } return 0; }`, "duplicate case value"},
		{`void v(void) { return 1; }`, "'return' with a value"},
		{`int f(int a); int main(void) { return f(); }`, "wrong number of arguments"},
		{`int f(int a, ...); int main(void) { return f(); }`, "too few arguments"},
		{`int f(void) { return 1; } int f;`, "redeclared as different kind of symbol"},
		{`struct S { int a; }; int main(void) { struct S s; int y = s; return y; }`, "incompatible types"},
		{`struct S { int a; }; int main(void) { int y = 1; struct S s = y; return s.a; }`, "incompatible types"},
		{`struct S { int a; }; struct S f(void); int g(void) { return f(); }`, "incompatible types"},
		{`void v(void); int main(void) { int x = v(); return x; }`, "void value not ignored"},
		{`struct S { int a; }; int main(void) { struct S s; return s + 1; }`, "invalid operands to binary +"},
		{`struct S { int a; }; int main(void) { struct S s; if (s) return 1; return 0; }`, "where scalar is required"},
		{`struct S { int a; }; int main(void) { struct S s; int x = 1; return x.a; }`, "not a structure or union"},
		{`int main(void) { int x = 1; return *x; }`, "invalid type argument of unary '*'"},
		{`int main(void) { int x = 1; return x[0]; }`, "subscripted value is not an array or pointer"},
		{`int main(void) { int x = 1; return x(); }`, "not a function or function pointer"},
		{`struct S { int a; }; int f(int a); int main(void) { struct S s; return f(s); }`, "incompatible types"},
		{`int main(void) { 1 = 2; return 0; }`, "lvalue required"},
		{`void v(void); int main(void) { if (v()) return 1; return 0; }`, "void value not ignored"},
		{`int main(void) { int *p = 0; switch (p) { case 0: return 1; } return 0; }`, "switch quantity is not an integer"},
		{`int main(void) { int x = 1; switch (x) { case x: return 1; } return 0; }`, "case label does not reduce"},
	}
	for _, tc := range cases {
		diags := check(t, tc.src)
		found := false
		for _, d := range diags {
			if strings.Contains(d.Message, tc.want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("source %q: expected diagnostic containing %q, got %v", tc.src, tc.want, diags)
		}
	}
}

func TestDiagnosticPositions(t *testing.T) {
	diags := check(t, "int main(void) {\n  int x;\n  int x;\n  return 0;\n}\n")
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %v", diags)
	}
	if diags[0].Pos.Line != 3 {
		t.Errorf("diagnostic line = %d, want 3 (%v)", diags[0].Pos.Line, diags[0])
	}
	if diags[0].Severity != sema.Error {
		t.Errorf("diagnostic severity = %v, want Error", diags[0].Severity)
	}
}

func TestWarnings(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`int main(void) { int *p = 5; return p != 0; }`, "pointer from integer"},
		{`int main(void) { int *p = 0; int x = p; return x; }`, "integer"},
		{`int main(void) { int *ip = 0; char *cp = ip; return cp != 0; }`, "incompatible pointer types"},
		{`int f(void) { return; }`, "'return' with no value"},
	}
	for _, tc := range cases {
		diags := check(t, tc.src)
		found := false
		for _, d := range diags {
			if d.Severity == sema.Warning && strings.Contains(d.Message, tc.want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("source %q: expected warning containing %q, got %v", tc.src, tc.want, diags)
		}
	}
}
