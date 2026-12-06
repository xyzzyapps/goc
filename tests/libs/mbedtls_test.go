package libs_test

import (
	"os"
	"path/filepath"
	"testing"

	"goc/tests/harness"
)

// TestMbedTLSUpstream compiles Mbed TLS pure-C99 crypto modules (SHA-256, AES)
// from tests/.cache/mbedtls and verifies NIST test vectors.
// Fetch with: go run ./tests/harness/fetch mbedtls
func TestMbedTLSUpstream(t *testing.T) {
	root := filepath.Join(harness.CacheDir(), "mbedtls")
	if _, err := os.Stat(filepath.Join(root, "include", "mbedtls", "sha256.h")); err != nil {
		t.Skipf("Mbed TLS not cached at %s; run: go run ./tests/harness/fetch mbedtls", root)
	}
	driver := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "mbedtls", "mbedtls_crypto.c")
	cfgDir := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "mbedtls")
	sources := []string{
		filepath.Join(root, "library", "sha256.c"),
		filepath.Join(root, "library", "aes.c"),
		filepath.Join(root, "library", "platform_util.c"),
		filepath.Join(root, "library", "constant_time.c"),
		driver,
	}
	want := "mbedtls_crypto: PASS\n"
	for _, backend := range harness.AllBackends() {
		backend := backend
		t.Run(string(backend), func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend:     backend,
				Sources:     sources,
				IncludeDirs: []string{cfgDir, filepath.Join(root, "include"), filepath.Join(root, "library")},
				Defines:     []string{"MBEDTLS_USER_CONFIG_FILE=\"gocc_mbedtls_cfg.h\""},
			})
			harness.CheckResult(t, res, 0, &want, "")
		})
	}
}
