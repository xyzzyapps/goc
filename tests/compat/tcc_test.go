package compat_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"goc/tests/harness"
)

// TestTCCTests2 runs the vendored TinyCC tests/tests2 subset in tests/vendor/tcc
// by default (offline), or the full cached suite when GOCC_FULL_COMPAT=1.
// Fetch full suite with: go run ./tests/harness/fetch tcc
func TestTCCTests2(t *testing.T) {
	suiteDir := filepath.Join(harness.FindRepoRoot(), "tests", "vendor", "tcc")
	if os.Getenv("GOCC_FULL_COMPAT") == "1" {
		suiteDir = filepath.Join(harness.CacheDir(), "tcc", "tests", "tests2")
	}
	entries, err := os.ReadDir(suiteDir)
	if err != nil {
		t.Skipf("tcc tests2 not found at %s; run: go run ./tests/harness/fetch tcc", suiteDir)
	}
	xfail := loadCompatXFail()

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".c") {
			// Skip helper sub-files like *_b.c that don't have a .expect golden output
			expectPath := strings.TrimSuffix(filepath.Join(suiteDir, e.Name()), ".c") + ".expect"
			if _, err := os.Stat(expectPath); err == nil {
				files = append(files, e.Name())
			}
		}
	}
	sort.Strings(files)

	backends := harness.AllBackends()
	for _, name := range files {
		name := name
		cPath := filepath.Join(suiteDir, name)
		base := strings.TrimSuffix(name, ".c")
		expectBytes, err := os.ReadFile(strings.TrimSuffix(cPath, ".c") + ".expect")
		if err != nil {
			continue
		}
		want := harness.NormalizeNewlines(string(expectBytes))

		// Optional .args file for command-line arguments
		var runArgs []string
		if ab, err := os.ReadFile(strings.TrimSuffix(cPath, ".c") + ".args"); err == nil {
			runArgs = strings.Fields(string(ab))
		}

		// Skip compile-error expectation tests that check tcc-specific error messages
		if strings.Contains(want, "error:") && !strings.Contains(want, "0") {
			continue
		}

		t.Run(base, func(t *testing.T) {
			for _, backend := range backends {
				backend := backend
				t.Run(string(backend), func(t *testing.T) {
					reason, _ := xfail.Lookup(backend, "tcc", base)
					res := harness.CompileAndRun(t, harness.Options{
						Backend:     backend,
						Sources:     []string{cPath},
						IncludeDirs: []string{suiteDir},
						RunArgs:     runArgs,
					})
					harness.CheckResult(t, res, 0, &want, reason)
				})
			}
		})
	}
}
