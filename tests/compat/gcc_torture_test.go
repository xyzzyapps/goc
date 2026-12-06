package compat_test

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"goc/tests/harness"
)

// unsupportedGCCFeatures are GCC-only extensions outside gocc's scope; tests
// containing these markers are automatically skipped by the DejaGnu pre-filter.
var unsupportedGCCFeatures = []string{
	"vector_size",
	"__float128",
	"__attribute__ ((nested",
	"__builtin_apply",
	"__builtin_return_address",
	"__builtin_frame_address",
	"__label__",
	"__asm__",
	"asm volatile",
	"asm (",
	"__extension__ ({",
	"dg-require-effective-target",
	"dg-skip-if",
}

// TestGCCTortureExecute runs the vendored GCC gcc.c-torture/execute subset in
// tests/vendor/gcc-torture by default (offline), or the full cached suite when
// GOCC_FULL_COMPAT=1.
// Fetch full suite with: go run ./tests/harness/fetch gcc-torture
func TestGCCTortureExecute(t *testing.T) {
	suiteDir := filepath.Join(harness.FindRepoRoot(), "tests", "vendor", "gcc-torture")
	if os.Getenv("GOCC_FULL_COMPAT") == "1" {
		suiteDir = filepath.Join(harness.CacheDir(), "gcc-torture", "gcc", "testsuite", "gcc.c-torture", "execute")
	}
	entries, err := os.ReadDir(suiteDir)
	if err != nil {
		t.Skipf("gcc-torture not found at %s; run: go run ./tests/harness/fetch gcc-torture", suiteDir)
	}
	xfail := loadCompatXFail()

	limit := 100
	if v := os.Getenv("GOCC_GCC_TORTURE_LIMIT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".c") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	backends := harness.AllBackends()
	ran := 0
	for _, name := range files {
		if limit > 0 && ran >= limit {
			break
		}
		cPath := filepath.Join(suiteDir, name)
		raw, err := os.ReadFile(cPath)
		if err != nil {
			continue
		}
		src := string(raw)
		skip := false
		for _, feat := range unsupportedGCCFeatures {
			if strings.Contains(src, feat) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		ran++
		base := strings.TrimSuffix(name, ".c")
		t.Run(base, func(t *testing.T) {
			for _, backend := range backends {
				backend := backend
				t.Run(string(backend), func(t *testing.T) {
					reason, _ := xfail.Lookup(backend, "gcc-torture", base)
					res := harness.CompileAndRun(t, harness.Options{
						Backend:     backend,
						Sources:     []string{cPath},
						IncludeDirs: []string{suiteDir},
					})
					harness.CheckResult(t, res, 0, nil, reason)
				})
			}
		})
	}
}
