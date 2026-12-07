package libs_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"goc/tests/harness"
)

// TestSQLiteDLL runs an E2E in-memory SQL test against installed libsqlite3-0.dll
// verifying real SQLite C API calls (open, exec, prepare, step, column, finalize, close).
func TestSQLiteDLL(t *testing.T) {
	_, dir, name, ok := findInstalledDLL("libsqlite3-0.dll", "sqlite3.dll")
	if !ok {
		t.Skip("libsqlite3-0.dll / sqlite3.dll not installed")
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "sqlite", "sqlite_e2e.c")
	want := "sqlite_e2e: PASS\n"
	for _, backend := range harness.AllBackends() {
		backend := backend
		t.Run(string(backend), func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend:    backend,
				Sources:    []string{src},
				LinkLibs:   []string{trimDLLExt(name)},
				ExtraFlags: []string{"-subsystem", "console"},
				Env:        withPathPrepend(dir),
			})
			harness.CheckResult(t, res, 0, &want, "")
		})
	}
}

// TestSQLiteAmalgamationSource compiles the vendored 250K-LOC sqlite3.c amalgamation
// directly from source with gocc (opt-in via GOCC_TEST_SQLITE_SOURCE=1 or short=false).
func TestSQLiteAmalgamationSource(t *testing.T) {
	if os.Getenv("GOCC_TEST_SQLITE_SOURCE") != "1" {
		t.Skip("set GOCC_TEST_SQLITE_SOURCE=1 to compile 9.3MB sqlite3.c amalgamation from source")
	}
	vendorDir := filepath.Join(harness.FindRepoRoot(), "testdata", "vendor", "sqlite-amalgamation-3500400")
	sqliteC := filepath.Join(vendorDir, "sqlite3.c")
	if _, err := os.Stat(sqliteC); err != nil {
		t.Skipf("vendored sqlite3.c not found at %s", sqliteC)
	}
	driverC := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "sqlite", "sqlite_e2e.c")
	res := harness.CompileAndRun(t, harness.Options{
		Backend:      harness.BackendGo,
		Sources:      []string{sqliteC, driverC},
		IncludeDirs:  []string{vendorDir},
		Defines:      []string{"SQLITE_THREADSAFE=0", "SQLITE_OMIT_LOAD_EXTENSION=1", "SQLITE_OS_OTHER=1"},
		BuildTimeout: 180 * time.Second,
	})
	want := "sqlite_e2e: PASS\n"
	harness.CheckResult(t, res, 0, &want, "")
}
