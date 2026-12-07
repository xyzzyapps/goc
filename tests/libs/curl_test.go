package libs_test

import (
	"os"
	"path/filepath"
	"testing"

	"goc/tests/harness"
)

// TestCurlDLLOffline exercises libcurl's real C ABI offline against installed
// libcurl-4.dll / libcurl.dll: curl_version(), curl_url() RFC 3986 URL parser,
// curl_easy_escape/unescape, curl_slist, and variadic curl_easy_setopt with a
// gocc-compiled CURLOPT_WRITEFUNCTION callback pointer.
func TestCurlDLLOffline(t *testing.T) {
	_, dir, name, ok := findInstalledDLL("libcurl-4.dll", "libcurl.dll", "libcurl-x64.dll")
	if !ok {
		t.Skip("libcurl-4.dll / libcurl.dll not installed")
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "curl", "curl_ffi.c")
	want := "curl_ffi: PASS\n"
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

// TestCurlPureCModules compiles standalone pure-C helper modules from upstream
// curl (tests/.cache/curl) when fetched.
// Fetch with: go run ./tests/harness/fetch curl
func TestCurlPureCModules(t *testing.T) {
	root := filepath.Join(harness.CacheDir(), "curl")
	if _, err := os.Stat(filepath.Join(root, "include", "curl", "curl.h")); err != nil {
		t.Skipf("curl source not cached at %s; run: go run ./tests/harness/fetch curl", root)
	}
	driver := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "curl", "curl_purec.c")
	res := harness.CompileAndRun(t, harness.Options{
		Backend:     harness.BackendGo,
		Sources:     []string{driver},
		IncludeDirs: []string{filepath.Join(root, "include")},
	})
	want := "curl_purec: PASS\n"
	harness.CheckResult(t, res, 0, &want, "")
}
