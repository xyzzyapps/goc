package compat_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"goc/tests/harness"
)

// portableMuslFunctional lists musl libc-test src/functional tests that test
// standard ISO C library behavior without POSIX threads/signals/IPC/fork.
var portableMuslFunctional = []string{
	"qsort.c",
	"search_lsearch.c",
	"snprintf.c",
	"sscanf.c",
	"strtod.c",
	"strtod_simple.c",
	"strtol.c",
	"string.c",
	"string_memcpy.c",
	"string_memmem.c",
	"string_memset.c",
	"string_strchr.c",
	"string_strcspn.c",
	"string_strstr.c",
}

// TestMuslLibcSuite runs portable subsets of musl libc-test.
// Fetch with: go run ./tests/harness/fetch musl-libc-test
func TestMuslLibcSuite(t *testing.T) {
	baseDir := filepath.Join(harness.CacheDir(), "musl-libc-test", "src")
	funcDir := filepath.Join(baseDir, "functional")
	commonDir := filepath.Join(baseDir, "common")
	if _, err := os.Stat(funcDir); err != nil {
		t.Skipf("musl-libc-test not cached at %s; run: go run ./tests/harness/fetch musl-libc-test", funcDir)
	}
	xfail := loadCompatXFail()

	commonC := filepath.Join(commonDir, "print.c")
	var commonSrc []string
	if _, err := os.Stat(commonC); err == nil {
		commonSrc = append(commonSrc, commonC)
	}

	sort.Strings(portableMuslFunctional)
	backends := harness.AllBackends()
	for _, name := range portableMuslFunctional {
		name := name
		cPath := filepath.Join(funcDir, name)
		if _, err := os.Stat(cPath); err != nil {
			continue
		}
		base := strings.TrimSuffix(name, ".c")
		t.Run(base, func(t *testing.T) {
			for _, backend := range backends {
				backend := backend
				t.Run(string(backend), func(t *testing.T) {
					reason, _ := xfail.Lookup(backend, "musl-libc-test", base)
					srcs := append([]string{cPath}, commonSrc...)
					res := harness.CompileAndRun(t, harness.Options{
						Backend:     backend,
						Sources:     srcs,
						IncludeDirs: []string{commonDir, funcDir},
					})
					harness.CheckResult(t, res, 0, nil, reason)
				})
			}
		})
	}
}
