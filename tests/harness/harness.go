// Package harness provides shared test infrastructure for compiling, running,
// differential-checking, and auditing C programs across gocc's Go (--go) and
// Native x86-64 backends.
package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Backend identifies a gocc compilation pipeline.
type Backend string

const (
	BackendGo     Backend = "go"
	BackendNative Backend = "native"
)

// AllBackends returns the standard backends runnable on the current host.
func AllBackends() []Backend {
	if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
		return []Backend{BackendGo, BackendNative}
	}
	if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
		return []Backend{BackendGo, BackendNative}
	}
	return []Backend{BackendGo}
}

var (
	repoRootOnce sync.Once
	repoRootPath string

	goccBinOnce sync.Once
	goccBinPath string
	goccBinErr  error
)

// FindRepoRoot walks upward from cwd and caller source file to locate the goc repo root.
func FindRepoRoot() string {
	repoRootOnce.Do(func() {
		var starts []string
		if wd, err := os.Getwd(); err == nil {
			starts = append(starts, wd)
		}
		if _, file, _, ok := runtime.Caller(0); ok {
			starts = append(starts, filepath.Dir(file))
		}
		for _, start := range starts {
			dir := start
			for i := 0; i < 8; i++ {
				if st, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !st.IsDir() {
					if st2, err2 := os.Stat(filepath.Join(dir, "cmd", "gocc", "main.go")); err2 == nil && !st2.IsDir() {
						if abs, err := filepath.Abs(dir); err == nil {
							repoRootPath = abs
						} else {
							repoRootPath = dir
						}
						return
					}
				}
				parent := filepath.Dir(dir)
				if parent == dir {
					break
				}
				dir = parent
			}
		}
	})
	return repoRootPath
}

// CacheDir returns the gitignored tests/.cache directory path.
func CacheDir() string {
	return filepath.Join(FindRepoRoot(), "tests", ".cache")
}

// BuildGocc compiles cmd/gocc once per test binary and returns its executable path.
func BuildGocc(t testing.TB) string {
	t.Helper()
	goccBinOnce.Do(func() {
		root := FindRepoRoot()
		if root == "" {
			goccBinErr = errors.New("could not locate goc repository root")
			return
		}
		tmpDir, err := os.MkdirTemp("", "gocc-harness-bin-*")
		if err != nil {
			goccBinErr = err
			return
		}
		exe := "gocc"
		if runtime.GOOS == "windows" {
			exe += ".exe"
		}
		outPath := filepath.Join(tmpDir, exe)
		cmd := exec.Command("go", "build", "-o", outPath, "./cmd/gocc")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			goccBinErr = fmt.Errorf("go build ./cmd/gocc failed: %v\n%s", err, string(out))
			return
		}
		goccBinPath = outPath
	})
	if goccBinErr != nil {
		t.Fatalf("BuildGocc: %v", goccBinErr)
	}
	return goccBinPath
}

// Options configures compilation and execution of a C test case.
type Options struct {
	Backend      Backend
	TargetOS     string        // optional -target (windows, linux, android, darwin)
	TargetArch   string        // optional -arch (amd64, arm64)
	Sources      []string      // input .c/.s/.o/.a files
	IncludeDirs  []string      // -I dirs
	Defines      []string      // -D macros
	LinkLibs     []string      // -l libs (native PE)
	ExtraFlags   []string      // raw gocc flags (e.g. -static, -subsystem console)
	RunArgs      []string      // argv passed to compiled binary
	Env          []string      // additional env vars for execution
	Stdin        string        // optional stdin for execution
	WorkDir      string        // working directory for execution (defaults to temp dir)
	CompileOnly  bool          // stop after producing executable/object (don't execute)
	Timeout      time.Duration // execution timeout (default 15s)
	BuildTimeout time.Duration // compilation timeout (default 60s)
}

// Result holds compilation and optional execution output.
type Result struct {
	BinaryPath string
	CompileCmd string
	CompileOut string
	CompileErr error
	ExitCode   int
	Stdout     string
	Stderr     string
	TimedOut   bool
	Duration   time.Duration
}

// CompileAndRun compiles opts.Sources with gocc and optionally executes the resulting binary.
func CompileAndRun(t testing.TB, opts Options) Result {
	t.Helper()
	gocc := BuildGocc(t)

	tmpDir := t.TempDir()
	binName := "test_bin"
	if (opts.TargetOS == "" && runtime.GOOS == "windows") || opts.TargetOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(tmpDir, binName)

	var args []string
	if opts.Backend == BackendGo {
		args = append(args, "--go")
	}
	if opts.TargetOS != "" {
		args = append(args, "-target", opts.TargetOS)
	}
	if opts.TargetArch != "" {
		args = append(args, "-arch", opts.TargetArch)
	}
	for _, inc := range opts.IncludeDirs {
		args = append(args, "-I", inc)
	}
	for _, def := range opts.Defines {
		args = append(args, "-D", def)
	}
	for _, lib := range opts.LinkLibs {
		args = append(args, "-l", lib)
	}
	args = append(args, opts.ExtraFlags...)
	args = append(args, opts.Sources...)
	args = append(args, "-o", binPath)

	buildTimeout := opts.BuildTimeout
	if buildTimeout <= 0 {
		buildTimeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, gocc, args...)
	cmd.Dir = FindRepoRoot()
	var compOut bytes.Buffer
	cmd.Stdout = &compOut
	cmd.Stderr = &compOut

	res := Result{
		BinaryPath: binPath,
		CompileCmd: gocc + " " + strings.Join(args, " "),
	}
	if err := cmd.Run(); err != nil {
		res.CompileOut = compOut.String()
		if ctx.Err() == context.DeadlineExceeded {
			res.CompileErr = fmt.Errorf("compile timed out after %v", buildTimeout)
		} else {
			res.CompileErr = fmt.Errorf("compile failed (%v): %s", err, res.CompileOut)
		}
		return res
	}
	res.CompileOut = compOut.String()

	if opts.CompileOnly {
		return res
	}

	runTimeout := opts.Timeout
	if runTimeout <= 0 {
		runTimeout = 15 * time.Second
	}
	rctx, rcancel := context.WithTimeout(context.Background(), runTimeout)
	defer rcancel()

	rcmd := exec.CommandContext(rctx, binPath, opts.RunArgs...)
	if opts.WorkDir != "" {
		rcmd.Dir = opts.WorkDir
	} else {
		rcmd.Dir = tmpDir
	}
	if len(opts.Env) > 0 {
		rcmd.Env = append(os.Environ(), opts.Env...)
	}
	if opts.Stdin != "" {
		rcmd.Stdin = strings.NewReader(opts.Stdin)
	}
	var stdout, stderr bytes.Buffer
	rcmd.Stdout = &stdout
	rcmd.Stderr = &stderr

	start := time.Now()
	err := rcmd.Run()
	res.Duration = time.Since(start)
	res.Stdout = NormalizeNewlines(stdout.String())
	res.Stderr = NormalizeNewlines(stderr.String())
	if rctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		res.ExitCode = -1
		return res
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
			res.Stderr += "\nexec error: " + err.Error()
		}
	}
	return res
}

// NormalizeNewlines converts CRLF to LF for deterministic cross-platform golden comparisons.
func NormalizeNewlines(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// RunHostOracle optionally compiles and executes with host gcc/clang when GOCC_ORACLE is set.
func RunHostOracle(t testing.TB, opts Options) (Result, bool) {
	t.Helper()
	oracle := strings.TrimSpace(os.Getenv("GOCC_ORACLE"))
	if oracle == "" {
		return Result{}, false
	}
	compiler, err := exec.LookPath(oracle)
	if err != nil {
		return Result{}, false
	}
	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "oracle_bin")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	var args []string
	for _, inc := range opts.IncludeDirs {
		args = append(args, "-I", inc)
	}
	for _, def := range opts.Defines {
		args = append(args, "-D", def)
	}
	args = append(args, opts.Sources...)
	args = append(args, "-o", binPath, "-lm")

	cmd := exec.Command(compiler, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return Result{CompileErr: fmt.Errorf("oracle %s failed: %v\n%s", oracle, err, out.String())}, true
	}

	rctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rcmd := exec.CommandContext(rctx, binPath, opts.RunArgs...)
	rcmd.Dir = tmpDir
	var stdout, stderr bytes.Buffer
	rcmd.Stdout = &stdout
	rcmd.Stderr = &stderr
	err = rcmd.Run()
	res := Result{
		Stdout: NormalizeNewlines(stdout.String()),
		Stderr: NormalizeNewlines(stderr.String()),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
	}
	return res, true
}

// XFailManifest tracks known expected skips/failures per suite and backend.
type XFailManifest struct {
	Entries map[string]string `json:"xfail"`
}

// LoadXFail loads an xfail.json file; returns an empty manifest if the file does not exist.
func LoadXFail(path string) *XFailManifest {
	m := &XFailManifest{Entries: map[string]string{}}
	b, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	_ = json.Unmarshal(b, m)
	if m.Entries == nil {
		m.Entries = map[string]string{}
	}
	return m
}

// Lookup returns (reason, true) if a test key is expected to fail on the given backend.
// Keys are checked in order: "<backend>:<suite>/<name>", "<suite>/<name>".
func (m *XFailManifest) Lookup(backend Backend, suite, name string) (string, bool) {
	if m == nil {
		return "", false
	}
	k1 := fmt.Sprintf("%s:%s/%s", backend, suite, name)
	if r, ok := m.Entries[k1]; ok {
		return r, true
	}
	k2 := fmt.Sprintf("%s/%s", suite, name)
	if r, ok := m.Entries[k2]; ok {
		return r, true
	}
	return "", false
}

// CheckResult verifies a Result against an expected exit code and optional expected stdout.
// If xfailReason is non-empty, a failure is reported as a skip instead of a test failure,
// and an unexpected pass is logged so the manifest can be tightened.
func CheckResult(t testing.TB, res Result, wantExit int, wantStdout *string, xfailReason string) {
	t.Helper()
	var failMsg string
	switch {
	case res.CompileErr != nil:
		failMsg = res.CompileErr.Error()
	case res.TimedOut:
		failMsg = "execution timed out"
	case res.ExitCode != wantExit:
		failMsg = fmt.Sprintf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", res.ExitCode, wantExit, res.Stdout, res.Stderr)
	case wantStdout != nil && res.Stdout != *wantStdout:
		failMsg = fmt.Sprintf("stdout mismatch:\ngot:\n%q\nwant:\n%q\nstderr:\n%s", res.Stdout, *wantStdout, res.Stderr)
	}

	if failMsg != "" {
		if xfailReason != "" {
			t.Skipf("XFAIL (%s): %s", xfailReason, truncate(failMsg, 300))
			return
		}
		t.Fatalf("%s", failMsg)
	}
	if xfailReason != "" {
		t.Logf("XPASS (unexpected pass — consider removing from xfail.json; was: %s)", xfailReason)
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
