package compat_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"goc/tests/harness"
)

// TestLLVMSingleSource runs the vendored LLVM SingleSource/Regression/C subset
// in tests/vendor/llvm-suite by default (offline), or the full cached suite when
// GOCC_FULL_COMPAT=1.
// Fetch full suite with: go run ./tests/harness/fetch llvm-suite
func TestLLVMSingleSource(t *testing.T) {
	suiteDir := filepath.Join(harness.FindRepoRoot(), "tests", "vendor", "llvm-suite")
	if os.Getenv("GOCC_FULL_COMPAT") == "1" {
		suiteDir = filepath.Join(harness.CacheDir(), "llvm-suite", "SingleSource", "Regression", "C")
	}
	entries, err := os.ReadDir(suiteDir)
	if err != nil {
		t.Skipf("llvm-suite not found at %s; run: go run ./tests/harness/fetch llvm-suite", suiteDir)
	}
	xfail := loadCompatXFail()

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".c") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	backends := harness.AllBackends()
	for _, name := range files {
		name := name
		cPath := filepath.Join(suiteDir, name)
		base := strings.TrimSuffix(name, ".c")
		var wantStdout *string
		refPath := strings.TrimSuffix(cPath, ".c") + ".reference_output"
		if b, err := os.ReadFile(refPath); err == nil {
			// Strip trailing "exit 0\n" line used by llvm-test-suite reference_output
			s := harness.NormalizeNewlines(string(b))
			lines := strings.Split(s, "\n")
			if len(lines) >= 2 && strings.HasPrefix(lines[len(lines)-2], "exit ") {
				s = strings.Join(lines[:len(lines)-2], "\n") + "\n"
			}
			wantStdout = &s
		}

		t.Run(base, func(t *testing.T) {
			for _, backend := range backends {
				backend := backend
				t.Run(string(backend), func(t *testing.T) {
					reason, _ := xfail.Lookup(backend, "llvm-suite", base)
					res := harness.CompileAndRun(t, harness.Options{
						Backend:     backend,
						Sources:     []string{cPath},
						IncludeDirs: []string{suiteDir},
					})
					harness.CheckResult(t, res, 0, wantStdout, reason)
				})
			}
		})
	}
}
