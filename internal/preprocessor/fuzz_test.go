package preprocessor

import "testing"

func FuzzPreprocessor(f *testing.F) {
	f.Add("#define A 1\nint x = A;\n")
	f.Add("#if 1\nint y;\n#elif 0\nint z;\n#endif\n")
	f.Add("#define F(a, ...) a __VA_OPT__(,) __VA_ARGS__\nF(1)\nF(1, 2)\n")
	f.Add("/* comment */ #include \"local.h\"\n")
	f.Fuzz(func(t *testing.T, src string) {
		p := New()
		p.RestrictIncludes = true
		_, _ = p.ProcessString(src, "fuzz.c")
	})
}
