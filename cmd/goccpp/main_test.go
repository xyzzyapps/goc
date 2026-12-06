package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoccppStdinDefinesAndFileOutput(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-DVAL=99", "-"}, strings.NewReader("int x = VAL;\n"), &out, &errBuf)
	if code != 0 {
		t.Fatalf("goccpp stdin failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "int x = 99;") {
		t.Fatalf("unexpected output: %q", out.String())
	}

	dir := t.TempDir()
	hdr := filepath.Join(dir, "my.h")
	src := filepath.Join(dir, "in.c")
	dst := filepath.Join(dir, "out.i")
	if err := os.WriteFile(hdr, []byte("#define GREET 123\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("#include <my.h>\n#warning hello\nint y = GREET;\n"), 0644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = run([]string{"-I", dir, "-o", dst, src}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("goccpp file failed: %s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "warning:") {
		t.Errorf("expected warning on stderr, got %q", errBuf.String())
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "int y = 123;") {
		t.Fatalf("unexpected preprocessed file: %q", string(b))
	}
}

func TestExecutableDirDoesNotFail(t *testing.T) {
	d, err := executableDir()
	if err != nil || d == "" {
		t.Fatalf("executableDir failed: dir=%q err=%v", d, err)
	}
}
