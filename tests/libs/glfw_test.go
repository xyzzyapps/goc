package libs_test

import (
	"path/filepath"
	"testing"

	"goc/tests/harness"
)

// TestGLFWCallbackABI links against installed glfw3.dll and verifies glfwGetVersion,
// glfwGetVersionString, and glfwSetErrorCallback (external DLL -> gocc callback ABI).
func TestGLFWCallbackABI(t *testing.T) {
	_, dir, name, ok := findInstalledDLL("glfw3.dll")
	if !ok {
		t.Skip("glfw3.dll not installed")
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "glfw", "glfw_ffi.c")
	res := harness.CompileAndRun(t, harness.Options{
		Backend:    harness.BackendNative,
		Sources:    []string{src},
		LinkLibs:   []string{trimDLLExt(name)},
		ExtraFlags: []string{"-subsystem", "console"},
		Env:        withPathPrepend(dir),
	})
	want := "glfw_ffi: PASS\n"
	harness.CheckResult(t, res, 0, &want, "")
}
