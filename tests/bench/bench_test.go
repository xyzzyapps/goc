// Package bench_test measures the runtime quality of code produced by gocc's
// two backends. It is not part of the normal test run; execute it with:
//
//	go test -bench . -benchtime 5x ./tests/bench
//
// Each benchmark compiles a fixed C workload once and then times repeated
// executions, so regressions in code generation show up directly.
package bench_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"goc/tests/harness"
)

// workloads are C programs dominated by generated code quality rather than
// process startup: arithmetic loops, function calls, and memory traffic.
var workloads = []struct {
	name string
	src  string
}{
	{"loop", `
long long work(long long n) {
    long long s = 0;
    for (long long i = 0; i < n; i++) s += (i * 3) ^ (s >> 7);
    return s;
}
int main(void) { return work(20000000) != 0 ? 0 : 1; }
`},
	{"calls", `
int fib(int n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); }
int main(void) { return fib(27) == 196418 ? 0 : 1; }
`},
	{"memory", `
int a[1000000];
int main(void) {
    for (int i = 0; i < 1000000; i++) a[i] = i ^ (i >> 3);
    long long s = 0;
    for (int i = 0; i < 1000000; i++) s += a[i];
    return s == 0 ? 1 : 0;
}
`},
}

// BenchmarkWorkloads runs every workload on every backend available on the
// host.
func BenchmarkWorkloads(b *testing.B) {
	gocc := harness.BuildGocc(b)
	for _, w := range workloads {
		w := w
		b.Run(w.name, func(b *testing.B) {
			dir := b.TempDir()
			cPath := filepath.Join(dir, w.name+".c")
			if err := os.WriteFile(cPath, []byte(w.src), 0644); err != nil {
				b.Fatal(err)
			}
			for _, backend := range harness.AllBackends() {
				backend := backend
				b.Run(string(backend), func(b *testing.B) {
					exe := filepath.Join(dir, fmt.Sprintf("%s_%s", w.name, backend))
					if runtime.GOOS == "windows" {
						exe += ".exe"
					}
					args := []string{cPath, "-o", exe}
					if backend == harness.BackendGo {
						args = append([]string{"--go"}, args...)
					}
					if out, err := exec.Command(gocc, args...).CombinedOutput(); err != nil {
						b.Fatalf("compile failed: %v\n%s", err, out)
					}
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						if out, err := exec.Command(exe).CombinedOutput(); err != nil {
							b.Fatalf("run failed: %v\n%s", err, out)
						}
					}
				})
			}
		})
	}
}
