package libc_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"goc/tests/harness"
)

func TestLibcConformance(t *testing.T) {
	casesDir := filepath.Join(harness.FindRepoRoot(), "tests", "libc", "cases")
	entries, err := os.ReadDir(casesDir)
	if err != nil {
		t.Fatalf("readdir %s: %v", casesDir, err)
	}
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
		cPath := filepath.Join(casesDir, name)
		t.Run(strings.TrimSuffix(name, ".c"), func(t *testing.T) {
			results := map[harness.Backend]harness.Result{}
			for _, backend := range backends {
				backend := backend
				t.Run(string(backend), func(t *testing.T) {
					res := harness.CompileAndRun(t, harness.Options{
						Backend: backend,
						Sources: []string{cPath},
					})
					harness.CheckResult(t, res, 0, nil, "")
					results[backend] = res
				})
			}
			if goRes, ok1 := results[harness.BackendGo]; ok1 {
				if natRes, ok2 := results[harness.BackendNative]; ok2 {
					if goRes.CompileErr == nil && natRes.CompileErr == nil && goRes.Stdout != natRes.Stdout {
						t.Errorf("differential mismatch between --go and native:\n--go:\n%s\nnative:\n%s", goRes.Stdout, natRes.Stdout)
					}
				}
			}
		})
	}
}
