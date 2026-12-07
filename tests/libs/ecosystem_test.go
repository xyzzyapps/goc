package libs_test

import (
	"os"
	"path/filepath"
	"testing"

	"goc/tests/harness"
)

// TestLuaDLL executes Lua scripts via installed lua55.dll / lua54.dll / lua51.dll
// verifying real Lua VM C API interop (arithmetic, closures, tables, C callbacks).
func TestLuaDLL(t *testing.T) {
	_, dir, name, ok := findInstalledDLL("lua55.dll", "lua54.dll", "lua51.dll")
	if !ok {
		t.Skip("lua55.dll / lua54.dll / lua51.dll not installed")
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "lua", "lua_embed.c")
	var defs []string
	if name == "lua51.dll" {
		defs = append(defs, "GOCC_LUA51=1")
	}
	want := "lua_embed: PASS\n"
	for _, backend := range harness.AllBackends() {
		backend := backend
		t.Run(string(backend), func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend:    backend,
				Sources:    []string{src},
				Defines:    defs,
				LinkLibs:   []string{trimDLLExt(name)},
				ExtraFlags: []string{"-subsystem", "console"},
				Env:        withPathPrepend(dir),
			})
			harness.CheckResult(t, res, 0, &want, "")
		})
	}
}

// TestNGHTTP3DLL tests real HTTP/3 QPACK header compression + frame round-trip
// against installed libnghttp3-9.dll or cached upstream tests/.cache/nghttp3.
func TestNGHTTP3DLL(t *testing.T) {
	_, dir, name, ok := findInstalledDLL("libnghttp3-9.dll", "libnghttp3.dll")
	if !ok {
		t.Skip("libnghttp3-9.dll not installed")
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "nghttp3", "nghttp3_qpack.c")
	want := "nghttp3_qpack: PASS\n"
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

// TestMiniaudioHeader compiles upstream single-header miniaudio.h in headless
// DSP mode (MA_NO_DEVICE_IO, MA_NO_THREADING) when cached in tests/.cache/miniaudio.
// Fetch with: go run ./tests/harness/fetch miniaudio
func TestMiniaudioHeader(t *testing.T) {
	hdrDir := filepath.Join(harness.CacheDir(), "miniaudio")
	if _, err := os.Stat(filepath.Join(hdrDir, "miniaudio.h")); err != nil {
		t.Skipf("miniaudio.h not cached at %s; run: go run ./tests/harness/fetch miniaudio", hdrDir)
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "miniaudio", "miniaudio_dsp.c")
	want := "miniaudio_dsp: PASS\n"
	for _, backend := range harness.AllBackends() {
		backend := backend
		t.Run(string(backend), func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend:     backend,
				Sources:     []string{src},
				IncludeDirs: []string{hdrDir},
				Defines:     []string{"MINIAUDIO_IMPLEMENTATION=1", "MA_NO_DEVICE_IO=1", "MA_NO_THREADING=1", "MA_NO_RUNTIME_LINKING=1"},
			})
			harness.CheckResult(t, res, 0, &want, "")
		})
	}
}

// TestTboxCore compiles core pure-C tbox modules when cached in tests/.cache/tbox.
// Fetch with: go run ./tests/harness/fetch tbox
func TestTboxCore(t *testing.T) {
	tboxRoot := filepath.Join(harness.CacheDir(), "tbox")
	if _, err := os.Stat(filepath.Join(tboxRoot, "src", "tbox", "tbox.h")); err != nil {
		t.Skipf("tbox not cached at %s; run: go run ./tests/harness/fetch tbox", tboxRoot)
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "tbox", "tbox_core.c")
	want := "tbox_core: PASS\n"
	res := harness.CompileAndRun(t, harness.Options{
		Backend:     harness.BackendGo,
		Sources:     []string{src},
		IncludeDirs: []string{filepath.Join(tboxRoot, "src")},
	})
	harness.CheckResult(t, res, 0, &want, "")
}
