package harness

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// LitSpec represents parsed LLVM-lit style directives from comments in a .c test file:
//
//	// RUN: %gocc %s -o %t && %t
//	// RUN: %gocc --go %s -o %t && %t
//	// EXPECT-FAIL: true
//	// CHECK: exact substring
//	// CHECK-NOT: forbidden substring
//	// CHECK-REGEX: regex pattern
//	// ERROR: expected compile diagnostic substring
type LitSpec struct {
	Checks      []string
	CheckNots   []string
	CheckRegex  []*regexp.Regexp
	Errors      []string
	ExpectFail  bool
	Backends    []Backend // empty => AllBackends()
	ExtraFlags  []string
	Defines     []string
	WantExit    int
}

// ParseLitFile scans comment directives at the top/body of a C file.
func ParseLitFile(path string) (*LitSpec, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	spec := &LitSpec{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "//") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(line, "//"))
		switch {
		case strings.HasPrefix(body, "CHECK:"):
			spec.Checks = append(spec.Checks, strings.TrimSpace(strings.TrimPrefix(body, "CHECK:")))
		case strings.HasPrefix(body, "CHECK-NOT:"):
			spec.CheckNots = append(spec.CheckNots, strings.TrimSpace(strings.TrimPrefix(body, "CHECK-NOT:")))
		case strings.HasPrefix(body, "CHECK-REGEX:"):
			pat := strings.TrimSpace(strings.TrimPrefix(body, "CHECK-REGEX:"))
			re, err := regexp.Compile(pat)
			if err != nil {
				return nil, err
			}
			spec.CheckRegex = append(spec.CheckRegex, re)
		case strings.HasPrefix(body, "ERROR:"):
			spec.Errors = append(spec.Errors, strings.TrimSpace(strings.TrimPrefix(body, "ERROR:")))
			spec.ExpectFail = true
		case strings.HasPrefix(body, "FLAGS:"):
			spec.ExtraFlags = append(spec.ExtraFlags, strings.Fields(strings.TrimPrefix(body, "FLAGS:"))...)
		case strings.HasPrefix(body, "DEFINE:"):
			spec.Defines = append(spec.Defines, strings.TrimSpace(strings.TrimPrefix(body, "DEFINE:")))
		case strings.HasPrefix(body, "BACKEND:"):
			b := strings.TrimSpace(strings.TrimPrefix(body, "BACKEND:"))
			for _, tok := range strings.Fields(b) {
				switch tok {
				case "go":
					spec.Backends = append(spec.Backends, BackendGo)
				case "native":
					spec.Backends = append(spec.Backends, BackendNative)
				}
			}
		}
	}
	return spec, sc.Err()
}

// RunLitTest executes a single directive-driven .c file across its configured backends.
func RunLitTest(t *testing.T, path string) {
	t.Helper()
	spec, err := ParseLitFile(path)
	if err != nil {
		t.Fatalf("ParseLitFile(%s): %v", path, err)
	}
	backends := spec.Backends
	if len(backends) == 0 {
		backends = AllBackends()
	}
	for _, b := range backends {
		b := b
		t.Run(string(b), func(t *testing.T) {
			res := CompileAndRun(t, Options{
				Backend:     b,
				Sources:     []string{path},
				IncludeDirs: []string{filepath.Dir(path)},
				Defines:     spec.Defines,
				ExtraFlags:  spec.ExtraFlags,
			})
			if spec.ExpectFail {
				if res.CompileErr == nil {
					t.Fatalf("expected compile failure, but compilation succeeded (stdout=%q)", res.Stdout)
				}
				for _, wantErr := range spec.Errors {
					if !strings.Contains(res.CompileOut, wantErr) && !strings.Contains(res.CompileErr.Error(), wantErr) {
						t.Errorf("expected diagnostic containing %q, got:\n%s", wantErr, res.CompileOut)
					}
				}
				return
			}
			if res.CompileErr != nil {
				t.Fatalf("unexpected compile failure: %v", res.CompileErr)
			}
			if res.TimedOut {
				t.Fatalf("execution timed out")
			}
			if res.ExitCode != spec.WantExit {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", res.ExitCode, spec.WantExit, res.Stdout, res.Stderr)
			}
			combined := res.Stdout
			for _, sub := range spec.Checks {
				if !strings.Contains(combined, sub) {
					t.Errorf("CHECK failed: missing %q in stdout:\n%s", sub, combined)
				}
			}
			for _, sub := range spec.CheckNots {
				if strings.Contains(combined, sub) {
					t.Errorf("CHECK-NOT failed: unexpectedly found %q in stdout:\n%s", sub, combined)
				}
			}
			for _, re := range spec.CheckRegex {
				if !re.MatchString(combined) {
					t.Errorf("CHECK-REGEX failed: pattern %q did not match stdout:\n%s", re.String(), combined)
				}
			}
		})
	}
}
