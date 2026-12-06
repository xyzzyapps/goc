package arm64_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"goc/tests/harness"
)

const elfMachineAArch64 = 183

func assertELF64AArch64(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if len(raw) < 64 {
		t.Fatalf("binary too small (%d bytes)", len(raw))
	}
	if !bytes.Equal(raw[:4], []byte{0x7f, 'E', 'L', 'F'}) {
		t.Fatalf("missing ELF magic in %s", path)
	}
	if raw[4] != 2 {
		t.Fatalf("ELF class = %d, want 2 (ELF64)", raw[4])
	}
	if machine := binary.LittleEndian.Uint16(raw[18:20]); machine != elfMachineAArch64 {
		t.Fatalf("ELF e_machine = %d, want %d (EM_AARCH64)", machine, elfMachineAArch64)
	}
}

func findQemuAArch64() string {
	for _, name := range []string{"qemu-aarch64-static", "qemu-aarch64"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func runIfQemuOrNativeARM64(t *testing.T, binPath string) {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOARCH == "arm64" && runtime.GOOS == "linux" {
		cmd = exec.Command(binPath)
	} else if qemu := findQemuAArch64(); qemu != "" {
		cmd = exec.Command(qemu, binPath)
	} else {
		return
	}
	cmd.Dir = t.TempDir()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ARM64 execution of %s failed: %v\n%s", binPath, err, string(out))
	}
}

// TestAndroidARM64StdAndLibc cross-compiles all std, libc, and non-OpenSSL crypto
// test cases directly to standalone static Android ARM64 binaries with zero NDK!
func TestAndroidARM64StdAndLibc(t *testing.T) {
	root := harness.FindRepoRoot()
	var cases []string
	for _, sub := range []string{
		filepath.Join("tests", "std", "cases"),
		filepath.Join("tests", "libc", "cases"),
	} {
		dir := filepath.Join(root, sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("readdir %s: %v", dir, err)
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".c") {
				cases = append(cases, filepath.Join(dir, e.Name()))
			}
		}
	}
	cases = append(cases, filepath.Join(root, "tests", "libs", "bearssl", "tls_crypto_self.c"))
	sort.Strings(cases)

	for _, cPath := range cases {
		cPath := cPath
		name := strings.TrimSuffix(filepath.Base(cPath), ".c")
		t.Run("android_arm64/"+name, func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend:     harness.BackendGo,
				TargetOS:    "android",
				TargetArch:  "arm64",
				Sources:     []string{cPath},
				CompileOnly: true,
			})
			if res.CompileErr != nil {
				t.Fatalf("android/arm64 build failed: %v", res.CompileErr)
			}
			assertELF64AArch64(t, res.BinaryPath)
		})
	}
}

// TestCrossPlatformARM64Targets verifies linux/arm64 (with qemu execution if installed),
// darwin/arm64 (Apple Silicon Mach-O), and windows/arm64 (PE32+ ARM64).
func TestCrossPlatformARM64Targets(t *testing.T) {
	root := harness.FindRepoRoot()
	cryptoC := filepath.Join(root, "tests", "libs", "bearssl", "tls_crypto_self.c")
	std1C := filepath.Join(root, "tests", "std", "cases", "01_integer_promotions.c")
	std7C := filepath.Join(root, "tests", "std", "cases", "07_int128_complex_gnu.c")
	libc1C := filepath.Join(root, "tests", "libc", "cases", "02_stdlib.c")

	t.Run("linux_arm64", func(t *testing.T) {
		for _, src := range []string{std1C, std7C, libc1C, cryptoC} {
			src := src
			t.Run(strings.TrimSuffix(filepath.Base(src), ".c"), func(t *testing.T) {
				res := harness.CompileAndRun(t, harness.Options{
					Backend:     harness.BackendGo,
					TargetOS:    "linux",
					TargetArch:  "arm64",
					Sources:     []string{src},
					CompileOnly: true,
				})
				if res.CompileErr != nil {
					t.Fatalf("linux/arm64 build failed: %v", res.CompileErr)
				}
				assertELF64AArch64(t, res.BinaryPath)
				runIfQemuOrNativeARM64(t, res.BinaryPath)
			})
		}
	})

	t.Run("darwin_arm64", func(t *testing.T) {
		res := harness.CompileAndRun(t, harness.Options{
			Backend:     harness.BackendGo,
			TargetOS:    "darwin",
			TargetArch:  "arm64",
			Sources:     []string{cryptoC},
			CompileOnly: true,
		})
		if res.CompileErr != nil {
			t.Fatalf("darwin/arm64 build failed: %v", res.CompileErr)
		}
		raw, err := os.ReadFile(res.BinaryPath)
		if err != nil {
			t.Fatal(err)
		}
		// 64-bit little-endian Mach-O magic: 0xFEEDFACF -> CF FA ED FE
		if len(raw) < 4 || !bytes.Equal(raw[:4], []byte{0xCF, 0xFA, 0xED, 0xFE}) {
			t.Fatalf("darwin/arm64 output is not 64-bit Mach-O (magic=%x)", raw[:4])
		}
	})

	t.Run("windows_arm64", func(t *testing.T) {
		res := harness.CompileAndRun(t, harness.Options{
			Backend:     harness.BackendGo,
			TargetOS:    "windows",
			TargetArch:  "arm64",
			Sources:     []string{cryptoC},
			CompileOnly: true,
		})
		if res.CompileErr != nil {
			t.Fatalf("windows/arm64 build failed: %v", res.CompileErr)
		}
		raw, err := os.ReadFile(res.BinaryPath)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) < 2 || raw[0] != 'M' || raw[1] != 'Z' {
			t.Fatalf("windows/arm64 output is not PE/MZ")
		}
	})

	// Compile real upstream BearSSL pure-C99 crypto sources directly to Android ARM64!
	bearRoot := filepath.Join(root, "tests", "vendor", "bearssl")
	if _, err := os.Stat(filepath.Join(bearRoot, "inc", "bearssl.h")); err == nil {
		t.Run("android_arm64_bearssl", func(t *testing.T) {
			driver := filepath.Join(root, "tests", "libs", "bearssl", "bearssl_upstream.c")
			sources := []string{
				filepath.Join(bearRoot, "src", "codec", "enc32be.c"),
				filepath.Join(bearRoot, "src", "codec", "dec32be.c"),
				filepath.Join(bearRoot, "src", "codec", "enc32le.c"),
				filepath.Join(bearRoot, "src", "codec", "dec32le.c"),
				filepath.Join(bearRoot, "src", "codec", "enc64be.c"),
				filepath.Join(bearRoot, "src", "hash", "sha2small.c"),
				filepath.Join(bearRoot, "src", "symcipher", "chacha20_ct.c"),
				filepath.Join(bearRoot, "src", "symcipher", "poly1305_ctmul.c"),
				filepath.Join(bearRoot, "src", "symcipher", "aes_ct.c"),
				filepath.Join(bearRoot, "src", "symcipher", "aes_ct_enc.c"),
				filepath.Join(bearRoot, "src", "symcipher", "aes_ct_ctr.c"),
				driver,
			}
			res := harness.CompileAndRun(t, harness.Options{
				Backend:     harness.BackendGo,
				TargetOS:    "android",
				TargetArch:  "arm64",
				Sources:     sources,
				IncludeDirs: []string{filepath.Join(bearRoot, "inc"), filepath.Join(bearRoot, "src")},
				CompileOnly: true,
			})
			if res.CompileErr != nil {
				t.Fatalf("android/arm64 BearSSL build failed: %v", res.CompileErr)
			}
			assertELF64AArch64(t, res.BinaryPath)
		})
	}
}
