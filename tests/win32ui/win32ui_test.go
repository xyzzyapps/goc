package win32ui_test

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"goc/tests/harness"
)

func TestWin32UI(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Win32 UI tests require Windows")
	}
	casesDir := filepath.Join(harness.FindRepoRoot(), "tests", "win32ui", "cases")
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

	for _, name := range files {
		name := name
		cPath := filepath.Join(casesDir, name)
		t.Run(strings.TrimSuffix(name, ".c"), func(t *testing.T) {
			for _, backend := range harness.AllBackends() {
				backend := backend
				t.Run(string(backend), func(t *testing.T) {
					// Force console subsystem so headless CI captures stdout cleanly
					// even when CreateWindowExA is imported.
					res := harness.CompileAndRun(t, harness.Options{
						Backend:    backend,
						Sources:    []string{cPath},
						ExtraFlags: []string{"-subsystem", "console"},
					})
					harness.CheckResult(t, res, 0, nil, "")
				})
			}
		})
	}
}
