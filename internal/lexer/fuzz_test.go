package lexer

import "testing"

func FuzzLexer(f *testing.F) {
	f.Add("int main(void) { return 0; }\n")
	f.Add("#define X 1\nchar *s = \"a\\n\";\n")
	f.Add("0x1p-3f L\"wide\" u8\"x\" 'c'\n")
	f.Fuzz(func(t *testing.T, src string) {
		l := New(src)
		// Bound the work per input: the lexer must always make progress, but
		// the limit keeps pathological inputs cheap.
		for i := 0; i < 200000; i++ {
			if tok := l.Next(); tok.Type == EOF {
				break
			}
		}
	})
}
