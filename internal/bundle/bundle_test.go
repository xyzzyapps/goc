package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoRoot walks up from the test working directory to the module root.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above test directory")
		}
		dir = parent
	}
}

func TestGocrtBundleMatchesSource(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "runtime", "gocrt")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if !strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, ".s") {
			continue
		}
		want++
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		got, ok := Gocrt[name]
		if !ok {
			t.Errorf("runtime/gocrt/%s is missing from the bundle", name)
			continue
		}
		if got != string(data) {
			t.Errorf("runtime/gocrt/%s is stale in the bundle; run go run ./internal/bundle/gen", name)
		}
	}
	if len(Gocrt) != want {
		t.Errorf("bundle has %d gocrt files, want %d", len(Gocrt), want)
	}
}

func TestHeadersBundleMatchesSource(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "include")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		want++
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got, ok := Headers[e.Name()]
		if !ok {
			t.Errorf("include/%s is missing from the bundle", e.Name())
			continue
		}
		if got != string(data) {
			t.Errorf("include/%s is stale in the bundle; run go run ./internal/bundle/gen", e.Name())
		}
	}
	if len(Headers) != want {
		t.Errorf("bundle has %d headers, want %d", len(Headers), want)
	}
}
