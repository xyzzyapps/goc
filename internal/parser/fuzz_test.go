package parser

import (
	"testing"

	"goc/internal/lexer"
)

func FuzzParser(f *testing.F) {
	f.Add("int main(void) { return 0; }\n")
	f.Add("struct S { int a : 3; char *p; };\nint f(int n, ...) { for (int i = 0; i < n; i++) { switch (i) { case 1: break; default: continue; } } return 0; }\n")
	f.Add("int a[] = { [2] = 1, .x = 2 };\ntypedef int T; T (*fp)(T);\n")
	f.Fuzz(func(t *testing.T, src string) {
		l := lexer.New(src)
		p := New(l)
		_ = p.ParseProgram()
	})
}
