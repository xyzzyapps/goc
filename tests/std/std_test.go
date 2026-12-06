package std_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"goc/tests/harness"
)

func TestStdConformance(t *testing.T) {
	casesDir := filepath.Join(harness.FindRepoRoot(), "tests", "std", "cases")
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
	if len(files) == 0 {
		t.Fatalf("no .c test cases found in %s", casesDir)
	}

	backends := harness.AllBackends()
	for _, name := range files {
		name := name
		cPath := filepath.Join(casesDir, name)
		expectPath := strings.TrimSuffix(cPath, ".c") + ".expect"
		var wantStdout *string
		if b, err := os.ReadFile(expectPath); err == nil {
			s := harness.NormalizeNewlines(string(b))
			wantStdout = &s
		}

		t.Run(strings.TrimSuffix(name, ".c"), func(t *testing.T) {
			results := map[harness.Backend]harness.Result{}
			for _, backend := range backends {
				backend := backend
				t.Run(string(backend), func(t *testing.T) {
					res := harness.CompileAndRun(t, harness.Options{
						Backend: backend,
						Sources: []string{cPath},
					})
					harness.CheckResult(t, res, 0, wantStdout, "")
					results[backend] = res
				})
			}

			// Differential check: Go backend and Native backend must agree identically.
			if goRes, ok1 := results[harness.BackendGo]; ok1 {
				if natRes, ok2 := results[harness.BackendNative]; ok2 {
					if goRes.CompileErr == nil && natRes.CompileErr == nil && goRes.Stdout != natRes.Stdout {
						t.Errorf("differential mismatch between --go and native:\n--go:\n%s\nnative:\n%s", goRes.Stdout, natRes.Stdout)
					}
				}
			}

			// Optional 3-way host oracle check (GOCC_ORACLE=gcc or clang).
			if oracleRes, ok := harness.RunHostOracle(t, harness.Options{Sources: []string{cPath}}); ok {
				if oracleRes.CompileErr != nil {
					t.Logf("host oracle skipped/failed to compile: %v", oracleRes.CompileErr)
				} else if goRes, ok1 := results[harness.BackendGo]; ok1 && goRes.CompileErr == nil {
					if oracleRes.ExitCode != goRes.ExitCode || oracleRes.Stdout != goRes.Stdout {
						t.Errorf("oracle mismatch:\noracle(exit=%d):\n%s\ngocc(exit=%d):\n%s",
							oracleRes.ExitCode, oracleRes.Stdout, goRes.ExitCode, goRes.Stdout)
					}
				}
			}
		})
	}
}

func TestStdLitDirectives(t *testing.T) {
	litDir := filepath.Join(harness.FindRepoRoot(), "tests", "std", "lit")
	entries, err := os.ReadDir(litDir)
	if err != nil {
		t.Fatalf("readdir %s: %v", litDir, err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".c") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".c")
		p := filepath.Join(litDir, e.Name())
		t.Run(name, func(t *testing.T) {
			harness.RunLitTest(t, p)
		})
	}
}
