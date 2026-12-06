// Command fetch downloads external compiler test suites and C libraries into
// tests/.cache/ (gitignored) so compat and library test suites can run locally.
//
// Usage:
//
//	go run ./tests/harness/fetch              # fetch Tier-1 fast suites (c-testsuite, tcc)
//	go run ./tests/harness/fetch all          # fetch all suites & libraries
//	go run ./tests/harness/fetch bearssl curl # fetch specific named targets
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"goc/tests/harness"
)

type target struct {
	Name   string
	Repo   string
	Branch string
	Sparse []string // optional git sparse-checkout paths
	Tier1  bool
	Desc   string
}

var targets = []target{
	{
		Name:   "c-testsuite",
		Repo:   "https://github.com/c-testsuite/c-testsuite.git",
		Branch: "master",
		Tier1:  true,
		Desc:   "~220 self-contained C conformance tests",
	},
	{
		Name:   "tcc",
		Repo:   "https://repo.or.cz/tinycc.git",
		Branch: "mob",
		Sparse: []string{"tests/tests2"},
		Tier1:  true,
		Desc:   "TinyCC tests/tests2 (~130 C99/C11 tests with .expect files)",
	},
	{
		Name:   "musl-libc-test",
		Repo:   "https://git.musl-libc.org/git/libc-test",
		Branch: "master",
		Sparse: []string{"src/functional", "src/math", "src/common"},
		Desc:   "musl libc-test functional & math conformance tests",
	},
	{
		Name:   "gcc-torture",
		Repo:   "https://github.com/gcc-mirror/gcc.git",
		Branch: "releases/gcc-14",
		Sparse: []string{"gcc/testsuite/gcc.c-torture/execute"},
		Desc:   "GCC gcc.c-torture/execute suite",
	},
	{
		Name:   "llvm-suite",
		Repo:   "https://github.com/llvm/llvm-test-suite.git",
		Branch: "main",
		Sparse: []string{"SingleSource/Regression/C", "SingleSource/UnitTests"},
		Desc:   "LLVM llvm-test-suite SingleSource C tests",
	},
	{
		Name:   "bearssl",
		Repo:   "https://www.bearssl.org/git/BearSSL",
		Branch: "master",
		Desc:   "BearSSL pure-C99 non-OpenSSL TLS 1.2 & crypto library",
	},
	{
		Name:   "mbedtls",
		Repo:   "https://github.com/Mbed-TLS/mbedtls.git",
		Branch: "v3.6.2",
		Desc:   "Mbed TLS pure-C99 non-OpenSSL crypto/X.509/TLS library",
	},
	{
		Name:   "curl",
		Repo:   "https://github.com/curl/curl.git",
		Branch: "curl-8_11_1",
		Desc:   "libcurl source (URL/base64/escape pure-C modules & headers)",
	},
	{
		Name:   "lua",
		Repo:   "https://github.com/lua/lua.git",
		Branch: "v5.4.7",
		Desc:   "Lua 5.4 pure-C interpreter",
	},
	{
		Name:   "miniaudio",
		Repo:   "https://github.com/mackron/miniaudio.git",
		Branch: "0.11.21",
		Sparse: []string{"miniaudio.h"},
		Desc:   "miniaudio single-header audio/DSP library",
	},
	{
		Name:   "nghttp3",
		Repo:   "https://github.com/ngtcp2/nghttp3.git",
		Branch: "v1.7.0",
		Desc:   "nghttp3 pure-C99 HTTP/3 & QPACK library",
	},
	{
		Name:   "tbox",
		Repo:   "https://github.com/tboox/tbox.git",
		Branch: "v1.7.6",
		Desc:   "tbox C multi-platform container/algorithm/stream library",
	},
}

func main() {
	cacheDir := harness.CacheDir()
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", cacheDir, err)
		os.Exit(1)
	}

	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "list") {
		fmt.Println("Available fetch targets:")
		for _, t := range targets {
			tag := "      "
			if t.Tier1 {
				tag = "[tier1]"
			}
			fmt.Printf("  %-16s %s %s\n", t.Name, tag, t.Desc)
		}
		return
	}

	var selected []target
	if len(args) == 0 {
		for _, t := range targets {
			if t.Tier1 {
				selected = append(selected, t)
			}
		}
	} else if len(args) == 1 && args[0] == "all" {
		selected = targets
	} else {
		want := map[string]bool{}
		for _, a := range args {
			want[strings.ToLower(a)] = true
		}
		for _, t := range targets {
			if want[strings.ToLower(t.Name)] {
				selected = append(selected, t)
				delete(want, strings.ToLower(t.Name))
			}
		}
		for missing := range want {
			fmt.Fprintf(os.Stderr, "unknown target %q (run with 'list' to see options)\n", missing)
			os.Exit(1)
		}
	}

	failed := 0
	for _, t := range selected {
		dest := filepath.Join(cacheDir, t.Name)
		if st, err := os.Stat(dest); err == nil && st.IsDir() {
			fmt.Printf("[ok] %s already present at %s\n", t.Name, dest)
			continue
		}
		fmt.Printf("[fetch] %s (%s) -> %s\n", t.Name, t.Repo, dest)
		if err := fetchTarget(t, dest); err != nil {
			fmt.Fprintf(os.Stderr, "[FAIL] %s: %v\n", t.Name, err)
			_ = os.RemoveAll(dest)
			failed++
			continue
		}
		fmt.Printf("[done] %s\n", t.Name)
	}
	if failed > 0 {
		os.Exit(1)
	}
}

func fetchTarget(t target, dest string) error {
	if len(t.Sparse) == 0 {
		args := []string{"clone", "--depth=1"}
		if t.Branch != "" {
			args = append(args, "--branch", t.Branch)
		}
		args = append(args, t.Repo, dest)
		return runGit("", args...)
	}

	// Sparse shallow clone to avoid downloading huge monorepos (GCC / LLVM).
	args := []string{"clone", "--depth=1", "--filter=blob:none", "--sparse"}
	if t.Branch != "" {
		args = append(args, "--branch", t.Branch)
	}
	args = append(args, t.Repo, dest)
	if err := runGit("", args...); err != nil {
		return err
	}
	spArgs := append([]string{"sparse-checkout", "set"}, t.Sparse...)
	return runGit(dest, spArgs...)
}

func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
