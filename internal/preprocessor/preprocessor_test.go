package preprocessor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func preprocess(t *testing.T, src string) string {
	t.Helper()
	p := New()
	out, err := p.ProcessString(src, "test.c")
	if err != nil {
		t.Fatalf("preprocess: %v\ninput:\n%s", err, src)
	}
	return out
}

func TestObjectMacro(t *testing.T) {
	out := preprocess(t, "#define N 42\nint x = N;\n")
	if !strings.Contains(out, "int x = 42;") {
		t.Fatalf("got %q", out)
	}
}

func TestFunctionMacro(t *testing.T) {
	out := preprocess(t, "#define MIN(a,b) ((a)<(b)?(a):(b))\nint x = MIN(1, 2);\n")
	if !strings.Contains(out, "((1)<(2)?(1):(2))") {
		t.Fatalf("got %q", out)
	}
}

func TestStringize(t *testing.T) {
	out := preprocess(t, "#define STR(x) #x\nconst char *s = STR(hello);\n")
	if !strings.Contains(out, `"hello"`) {
		t.Fatalf("got %q", out)
	}
}

func TestTokenPaste(t *testing.T) {
	out := preprocess(t, "#define CAT(a,b) a##b\nint CAT(foo, bar) = 1;\n")
	if !strings.Contains(out, "int foobar = 1;") {
		t.Fatalf("got %q", out)
	}
}

func TestIfElifElse(t *testing.T) {
	src := `
#define VERSION 3
#if VERSION > 5
int a;
#elif VERSION > 2
int b;
#else
int c;
#endif
`
	out := preprocess(t, src)
	if !strings.Contains(out, "int b;") {
		t.Fatalf("missing b: %q", out)
	}
	if strings.Contains(out, "int a;") || strings.Contains(out, "int c;") {
		t.Fatalf("wrong branch: %q", out)
	}
}

func TestDefined(t *testing.T) {
	src := `
#define FOO
#if defined(FOO) && !defined(BAR)
int ok;
#endif
`
	out := preprocess(t, src)
	if !strings.Contains(out, "int ok;") {
		t.Fatalf("got %q", out)
	}
}

func TestIfdef(t *testing.T) {
	out := preprocess(t, "#define X\n#ifdef X\nint y;\n#endif\n#ifndef Z\nint z;\n#endif\n")
	if !strings.Contains(out, "int y;") || !strings.Contains(out, "int z;") {
		t.Fatalf("got %q", out)
	}
}

func TestErrorActive(t *testing.T) {
	p := New()
	_, err := p.ProcessString("#error boom\n", "t.c")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected #error, got %v", err)
	}
}

func TestErrorInactive(t *testing.T) {
	p := New()
	_, err := p.ProcessString("#if 0\n#error boom\n#endif\nint x;\n", "t.c")
	if err != nil {
		t.Fatalf("inactive #error should be ignored: %v", err)
	}
}

func TestWarning(t *testing.T) {
	p := New()
	_, err := p.ProcessString("#warning hi\n", "t.c")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Warnings) != 1 {
		t.Fatalf("warnings: %v", p.Warnings)
	}
}

func TestFileLineStdc(t *testing.T) {
	out := preprocess(t, "int line = __LINE__;\nconst char *f = __FILE__;\nint s = __STDC__;\n")
	if !strings.Contains(out, "int line = 1;") {
		t.Fatalf("LINE: %q", out)
	}
	if !strings.Contains(out, "int s = 1;") {
		t.Fatalf("STDC: %q", out)
	}
	if !strings.Contains(out, "test.c") {
		t.Fatalf("FILE: %q", out)
	}
}

func TestCounter(t *testing.T) {
	out := preprocess(t, "int a = __COUNTER__;\nint b = __COUNTER__;\n")
	if !strings.Contains(out, "int a = 0;") || !strings.Contains(out, "int b = 1;") {
		t.Fatalf("got %q", out)
	}
}

func TestPragmaOnce(t *testing.T) {
	dir := t.TempDir()
	hdr := filepath.Join(dir, "h.h")
	if err := os.WriteFile(hdr, []byte("#pragma once\nint x;\n"), 0644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "t.c")
	if err := os.WriteFile(src, []byte("#include \"h.h\"\n#include \"h.h\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	p := New()
	out, err := p.Process(src)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "int x;") != 1 {
		t.Fatalf("pragma once failed: %q", out)
	}
}

func TestHasInclude(t *testing.T) {
	dir := t.TempDir()
	hdr := filepath.Join(dir, "found.h")
	if err := os.WriteFile(hdr, []byte(""), 0644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "t.c")
	code := `#if __has_include("found.h")
int yes;
#endif
#if __has_include("missing.h")
int no;
#endif
`
	if err := os.WriteFile(src, []byte(code), 0644); err != nil {
		t.Fatal(err)
	}
	p := New()
	out, err := p.Process(src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "int yes;") {
		t.Fatalf("missing yes: %q", out)
	}
	if strings.Contains(out, "int no;") {
		t.Fatalf("unexpected no: %q", out)
	}
}

func TestLineDirective(t *testing.T) {
	out := preprocess(t, "#line 100\nint x = __LINE__;\n")
	if !strings.Contains(out, "int x = 100;") {
		t.Fatalf("got %q", out)
	}
}

func TestUndef(t *testing.T) {
	out := preprocess(t, "#define A 1\n#undef A\n#ifndef A\nint z;\n#endif\n")
	if !strings.Contains(out, "int z;") {
		t.Fatalf("got %q", out)
	}
}

func TestHasAttribute(t *testing.T) {
	out := preprocess(t, "#if __has_attribute(packed)\nint p;\n#endif\n#if __has_attribute(not_an_attr)\nint n;\n#endif\n")
	if !strings.Contains(out, "int p;") {
		t.Fatalf("packed missing: %q", out)
	}
	if strings.Contains(out, "int n;") {
		t.Fatalf("unexpected n: %q", out)
	}
}

func TestNestedIf(t *testing.T) {
	src := `
#if 1
#if 0
int inner;
#else
int outer;
#endif
#endif
`
	out := preprocess(t, src)
	if !strings.Contains(out, "int outer;") || strings.Contains(out, "int inner;") {
		t.Fatalf("got %q", out)
	}
}


func TestMultilineCommentsAndDefineComments(t *testing.T) {
	src := "/* line 1\n   line 2\n*/\n#define VAL 42 // trailing comment\nint x = VAL + 1;\nint ln = __LINE__;\n"
	out := preprocess(t, src)
	if !strings.Contains(out, "int x = 42 + 1;") {
		t.Fatalf("define comment broke expansion: %q", out)
	}
	if !strings.Contains(out, "int ln = 6;") {
		t.Fatalf("multiline comment shifted __LINE__: %q", out)
	}
}

func TestMultilineMacroInvocation(t *testing.T) {
	src := "#define ADD(a, b) ((a) + (b))\nint r = ADD(\n    10,\n    32\n);\n"
	out := preprocess(t, src)
	if !strings.Contains(out, "((10) + (32))") {
		t.Fatalf("multiline macro call failed: %q", out)
	}
}

func TestIfTernaryAndCharConst(t *testing.T) {
	src := "#if ('A' == 65 ? 1 : 0)\nint ok;\n#endif\n#if (0 ? 1 : 0)\nint bad;\n#endif\n"
	out := preprocess(t, src)
	if !strings.Contains(out, "int ok;") || strings.Contains(out, "int bad;") {
		t.Fatalf("ternary/char #if failed: %q", out)
	}
}

func TestVAOpt(t *testing.T) {
	src := "#define LOG(fmt, ...) printf(fmt __VA_OPT__(,) __VA_ARGS__)\nLOG(\"hi\");\nLOG(\"%d\", 5);\n"
	out := preprocess(t, src)
	if !strings.Contains(out, `printf("hi"  )`) && !strings.Contains(out, `printf("hi" )`) {
		t.Fatalf("empty VA_OPT failed: %q", out)
	}
	if !strings.Contains(out, `printf("%d" , 5)`) {
		t.Fatalf("non-empty VA_OPT failed: %q", out)
	}
}

func TestProcessStringUnterminatedIf(t *testing.T) {
	p := New()
	if _, err := p.ProcessString("#if 1\nint x;\n", "test.c"); err == nil {
		t.Fatal("expected error for unterminated #if in ProcessString")
	}
}

func TestRestrictIncludesBlocksTraversal(t *testing.T) {
	p := New()
	p.RestrictIncludes = true
	p.AddIncludeDir(t.TempDir())
	if _, err := p.ProcessString(`#include "../../go.mod"`+"\n", "sandbox.c"); err == nil {
		t.Fatal("expected RestrictIncludes to reject path traversal")
	}
}

func TestBaseFileFileNameAndHasBuiltin(t *testing.T) {
	p := New()
	src := "const char *a = __FILE_NAME__;\nconst char *b = __BASE_FILE__;\n" +
		"#if __has_builtin(__builtin_popcount) && __has_builtin(__atomic_compare_exchange_n)\nint ok = 1;\n#endif\n"
	out, err := p.ProcessString(src, "dir/sub/main.c")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, `"main.c"`) || !strings.Contains(out, `"dir/sub/main.c"`) || !strings.Contains(out, "int ok = 1;") {
		t.Fatalf("unexpected preprocessor output:\n%s", out)
	}
}

func TestLineOriginsMapIncludes(t *testing.T) {
	dir := t.TempDir()
	header := filepath.Join(dir, "inc.h")
	if err := os.WriteFile(header, []byte("int a;\nint b;"), 0644); err != nil {
		t.Fatal(err)
	}
	p := New()
	p.AddIncludeDir(dir)
	out, err := p.ProcessString("int before;\n#include \"inc.h\"\nint after;\n", "main.c")
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	origins := p.LineOrigins()
	if n := strings.Count(out, "\n"); len(origins) != n {
		t.Fatalf("origins=%d output lines=%d\n%s", len(origins), n, out)
	}
	want := []LineOrigin{
		{File: "main.c", Line: 1},
		{File: header, Line: 1},
		{File: header, Line: 2},
		{File: "main.c", Line: 3},
		{File: "main.c", Line: 4}, // trailing empty line
	}
	for i, w := range want {
		if origins[i] != w {
			t.Errorf("line %d origin = %+v, want %+v", i, origins[i], w)
		}
	}
}

func TestLineOriginsAlignedWithDirectives(t *testing.T) {
	p := New()
	out, err := p.ProcessString("#define X 1\nint a = X;\n#undef X\nint b;\n", "d.c")
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	origins := p.LineOrigins()
	if n := strings.Count(out, "\n"); len(origins) != n {
		t.Fatalf("origins=%d lines=%d\n%s", len(origins), n, out)
	}
	for i, o := range origins {
		if o.File != "d.c" || o.Line != i+1 {
			t.Errorf("origin %d = %+v, want d.c:%d", i, o, i+1)
		}
	}
}
