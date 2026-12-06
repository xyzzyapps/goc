package libs_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"goc/tests/harness"
)

func TestRaylibBrickoutCompile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("brickout uses Windows miniray/Win32")
	}
	brickout := filepath.Join(harness.FindRepoRoot(), "testdata", "games", "brickout.c")
	if _, err := os.Stat(brickout); err != nil {
		t.Skipf("brickout.c not present: %v", err)
	}
	res := harness.CompileAndRun(t, harness.Options{
		Backend:     harness.BackendNative,
		Sources:     []string{brickout},
		CompileOnly: true,
	})
	if res.CompileErr != nil {
		t.Fatalf("brickout.c compile failed: %v", res.CompileErr)
	}
}

func TestRaylibDLLHeadlessABI(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("libraylib.dll test requires Windows")
	}
	gamesDir := filepath.Join(harness.FindRepoRoot(), "testdata", "games")
	dllPath := filepath.Join(gamesDir, "libraylib.dll")
	if _, err := os.Stat(dllPath); err != nil {
		t.Skipf("libraylib.dll not present at %s", dllPath)
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "raylib", "raylib_abi.c")
	res := harness.CompileAndRun(t, harness.Options{
		Backend:    harness.BackendNative,
		Sources:    []string{src},
		LinkLibs:   []string{"libraylib"},
		ExtraFlags: []string{"-subsystem", "console"},
		Env:        withPathPrepend(gamesDir),
	})
	want := "raylib_abi: PASS\n"
	harness.CheckResult(t, res, 0, &want, "")
}
