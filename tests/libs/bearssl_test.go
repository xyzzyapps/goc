package libs_test

import (
	"os"
	"path/filepath"
	"testing"

	"goc/tests/harness"
)

// TestNonOpenSSLCryptoSelfContained runs a pure-C99 constant-time crypto test
// modeled on BearSSL (SHA-256 FIPS 180-4, HMAC-SHA256 RFC 4231, ChaCha20 RFC 8439,
// vtable engine dispatch) across BOTH --go and native backends offline.
func TestNonOpenSSLCryptoSelfContained(t *testing.T) {
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "bearssl", "tls_crypto_self.c")
	want := "tls_crypto_self: PASS\n"
	for _, backend := range harness.AllBackends() {
		backend := backend
		t.Run(string(backend), func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend: backend,
				Sources: []string{src},
			})
			harness.CheckResult(t, res, 0, &want, "")
		})
	}
}

// TestBearSSLUpstream compiles real upstream BearSSL pure-C99 crypto sources
// (SHA-256, AES-128-CTR constant-time, ChaCha20, Poly1305) directly from the
// vendored tests/vendor/bearssl/ subset (or full tests/.cache/bearssl if fetched)
// and verifies NIST/RFC test vectors across BOTH --go and native!
func TestBearSSLUpstream(t *testing.T) {
	root := filepath.Join(harness.FindRepoRoot(), "tests", "vendor", "bearssl")
	if _, err := os.Stat(filepath.Join(root, "inc", "bearssl.h")); err != nil {
		root = filepath.Join(harness.CacheDir(), "bearssl")
		if _, err := os.Stat(filepath.Join(root, "inc", "bearssl.h")); err != nil {
			t.Skipf("BearSSL not found in tests/vendor/bearssl or %s; run: go run ./tests/harness/fetch bearssl", root)
		}
	}
	driver := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "bearssl", "bearssl_upstream.c")
	sources := []string{
		filepath.Join(root, "src", "codec", "enc32be.c"),
		filepath.Join(root, "src", "codec", "dec32be.c"),
		filepath.Join(root, "src", "codec", "enc32le.c"),
		filepath.Join(root, "src", "codec", "dec32le.c"),
		filepath.Join(root, "src", "codec", "enc64be.c"),
		filepath.Join(root, "src", "hash", "sha2small.c"),
		filepath.Join(root, "src", "symcipher", "chacha20_ct.c"),
		filepath.Join(root, "src", "symcipher", "poly1305_ctmul.c"),
		filepath.Join(root, "src", "symcipher", "aes_ct.c"),
		filepath.Join(root, "src", "symcipher", "aes_ct_enc.c"),
		filepath.Join(root, "src", "symcipher", "aes_ct_ctr.c"),
		driver,
	}
	want := "bearssl_upstream: PASS\n"
	for _, backend := range harness.AllBackends() {
		backend := backend
		t.Run(string(backend), func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend:     backend,
				Sources:     sources,
				IncludeDirs: []string{filepath.Join(root, "inc"), filepath.Join(root, "src")},
			})
			harness.CheckResult(t, res, 0, &want, "")
		})
	}
}
