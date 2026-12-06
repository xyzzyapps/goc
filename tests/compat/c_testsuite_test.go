package compat_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"goc/tests/harness"
)

func loadCompatXFail() *harness.XFailManifest {
	return harness.LoadXFail(filepath.Join(harness.FindRepoRoot(), "tests", "compat", "xfail.json"))
}

// TestCTestsuite runs the vendored c-testsuite subset in tests/vendor/c-testsuite
// by default (offline), or the full cached suite when GOCC_FULL_COMPAT=1.
// Fetch full suite with: go run ./tests/harness/fetch c-testsuite
func TestCTestsuite(t *testing.T) {
	suiteDir := filepath.Join(harness.FindRepoRoot(), "tests", "vendor", "c-testsuite")
	if os.Getenv("GOCC_FULL_COMPAT") == "1" {
		suiteDir = filepath.Join(harness.CacheDir(), "c-testsuite", "tests", "single-exec")
	}
	entries, err := os.ReadDir(suiteDir)
	if err != nil {
		t.Skipf("c-testsuite not found at %s; run: go run ./tests/harness/fetch c-testsuite", suiteDir)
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
		if b, err := os.ReadFile(cPath + ".expected"); err == nil {
			s := harness.NormalizeNewlines(string(b))
			wantStdout = &s
		}

		t.Run(base, func(t *testing.T) {
			for _, backend := range backends {
				backend := backend
				t.Run(string(backend), func(t *testing.T) {
					reason, _ := xfail.Lookup(backend, "c-testsuite", base)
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
