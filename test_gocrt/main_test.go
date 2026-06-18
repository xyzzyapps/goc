// Integration test for gocc: compiles C files, assembles, links, and runs.
//
// Test cases live in test_gocrt/cases/*.c and are compiled by gocc, then
// assembled with go tool asm and linked into a Go test binary.
//
// To run:
//   cd test_gocrt
//   go test -v -timeout 120s
//
// Requirements:
//   - gocc.exe must be built (go build -o ../gocc.exe ../cmd/gocc)
//   - Go toolchain (go, go tool asm)
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// goccPath is the path to the gocc compiler executable.
var goccPath string

// gocRoot is the absolute path to the goc project root directory.
// Used to generate replace directives in test go.mod files so the
// generated assembly can link against the gocrt runtime package.
var gocRoot string

// casesDir is the directory containing test .c files.
var casesDir string

func init() {
	// Determine gocc path relative to test_gocrt directory
	selfDir, _ := os.Getwd()
	gocRoot = filepath.Join(selfDir, "..")
	absRoot, err := filepath.Abs(gocRoot)
	if err == nil {
		gocRoot = absRoot
	}
	goccPath = filepath.Join(gocRoot, "gocc.exe")
	if runtime.GOOS != "windows" {
		goccPath = filepath.Join(gocRoot, "gocc")
	}
	casesDir = filepath.Join(selfDir, "cases")
}

// readTestCase reads a test case C file from test_gocrt/cases/<name>.c.
// It fails the test if the file cannot be read.
func readTestCase(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(casesDir, name+".c")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read test case %s: %v", path, err)
	}
	return string(data)
}

// writeGoMod writes a go.mod file into dir. If withGocrt is true, it includes
// a replace directive so the gocrt runtime package can be linked.
func writeGoMod(t *testing.T, dir string, withGocrt bool) {
	t.Helper()
	// Convert Windows backslashes to forward slashes for go.mod.
	root := filepath.ToSlash(gocRoot)
	var content string
	if withGocrt {
		content = fmt.Sprintf(`module test

go 1.26.1

require goc v0.0.0

replace goc => %s
`, root)
	} else {
		content = `module test

go 1.26.1
`
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content), 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}
}

// TestGoccIntegration compiles the full integration test C program,
// assembles the output, builds the Go binary, and runs it, verifying output.
func TestGoccIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()
	testDir := dir

	// Step 1: Write the C test program from the test case file
	cSource := filepath.Join(testDir, "test.c")
	cCode := readTestCase(t, "test_integration")
	if err := os.WriteFile(cSource, []byte(cCode), 0644); err != nil {
		t.Fatalf("failed to write C source: %v", err)
	}

	// Step 2: Write the Go main wrapper
	goMain := filepath.Join(testDir, "main.go")
	goCode := `package main

import "fmt"

func test_main()

func gocrt_print_int(x int64) {
	fmt.Println(x)
}

func gocrt_print_str(s int64) {
	fmt.Println("str:", s)
}

func gocrt_print_hex(x int64) {
	fmt.Printf("0x%x\n", x)
}

func main() {
	test_main()
}
`
	if err := os.WriteFile(goMain, []byte(goCode), 0644); err != nil {
		t.Fatalf("failed to write Go main: %v", err)
	}

	// Write go.mod with replace directive for gocrt linkage
	writeGoMod(t, testDir, true)

	// Step 3: Compile C file with gocc
	asmFile := filepath.Join(testDir, "test.s")
	cmd := exec.Command(goccPath, cSource, "-o", asmFile)
	cmd.Dir = testDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc failed:\n%s\n%v", string(output), err)
	}
	t.Logf("gocc output:\n%s", string(output))

	// Verify the .s file was created
	if _, err := os.Stat(asmFile); os.IsNotExist(err) {
		t.Fatalf("gocc did not produce .s file")
	}

	// Remove the .c file so Go build doesn't try to compile it as cgo
	os.Remove(cSource)

	// Step 4: Build with Go
	exeName := "test_integration.exe"
	if runtime.GOOS != "windows" {
		exeName = "test_integration"
	}
	exePath := filepath.Join(testDir, exeName)
	cmd = exec.Command("go", "build", "-o", exePath, ".")
	cmd.Dir = testDir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed:\n%s\n%v", string(output), err)
	}

	// Step 5: Run the binary
	cmd = exec.Command(exePath)
	cmd.Dir = testDir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed:\n%s\n%v", string(output), err)
	}
	result := string(output)
	t.Logf("program output:\n%s", result)

	// Step 6: Verify output
	lines := strings.Split(strings.TrimSpace(result), "\n")
	// Expected output (from the C test_main):
	// 42          (print_int(42))
	// str: 0      (print_str(0))
	// 0xdeadbeef (print_hex(3735928559))
	// 7           (test_add(3, 4))
	// 20          (test_switch(2))
	// <nested_loop result>
	// 1           (test_bool)
	// 10000000000 (test_ll)
	// 42          (test_ternary(5))
	// 30          (test_struct)
	expectedLines := []string{
		"42",
		"str: 0",
		"0xdeadbeef",
		"7",
		"20",
		"1",
		"1410065408", // (int)10000000000 truncated to 32 bits
		"42",
		"30",
	}
	for _, exp := range expectedLines {
		found := false
		for _, line := range lines {
			if strings.TrimSpace(line) == exp {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected output line %q not found in:\n%s", exp, result)
		}
	}
}

// TestGoccExternExe tests that an extern-only C file (just prototypes)
// compiles and links correctly.
func TestGoccExternExe(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()

	// Read the extern test case
	cSource := filepath.Join(dir, "test.c")
	cCode := readTestCase(t, "test_extern")
	if err := os.WriteFile(cSource, []byte(cCode), 0644); err != nil {
		t.Fatalf("write error: %v", err)
	}

	goMain := filepath.Join(dir, "main.go")
	goCode := `package main

import "fmt"

func my_func(x int64) {
	fmt.Println("my_func called with", x)
}

func my_other() int64 {
	return 99
}

func main() {
	my_func(42)
	r := my_other()
	fmt.Println("my_other returned", r)
}
`
	if err := os.WriteFile(goMain, []byte(goCode), 0644); err != nil {
		t.Fatalf("write error: %v", err)
	}

	// Write simple go.mod (no gocrt needed — extern functions are local)
	writeGoMod(t, dir, false)

	cmd := exec.Command(goccPath, cSource, "-o", filepath.Join(dir, "test.s"))
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc failed:\n%s\n%v", string(output), err)
	}
	t.Logf("gocc output:\n%s", string(output))

	// Remove the .c file so Go build doesn't try to compile it as cgo
	os.Remove(cSource)

	exeName := "test_extern.exe"
	if runtime.GOOS != "windows" {
		exeName = "test_extern"
	}
	cmd = exec.Command("go", "build", "-o", filepath.Join(dir, exeName), ".")
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed:\n%s\n%v", string(output), err)
	}

	cmd = exec.Command(filepath.Join(dir, exeName))
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary failed:\n%s\n%v", string(output), err)
	}
	result := string(output)
	t.Logf("output:\n%s", result)

	if !strings.Contains(result, "my_func called with 42") {
		t.Errorf("expected 'my_func called with 42', got: %s", result)
	}
	if !strings.Contains(result, "my_other returned 99") {
		t.Errorf("expected 'my_other returned 99', got: %s", result)
	}
}

// TestGoccBuildModeFlag verifies -buildmode default and c-static.
// c-static only capitalizes Go assembly names; it does not emit a DLL.
func TestGoccBuildModeFlag(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()

	cSource := filepath.Join(dir, "test.c")
	cCode := readTestCase(t, "test_buildmode")
	if err := os.WriteFile(cSource, []byte(cCode), 0644); err != nil {
		t.Fatalf("write error: %v", err)
	}

	defS := filepath.Join(dir, "default.s")
	cmd := exec.Command(goccPath, "-buildmode", "default", cSource, "-o", defS)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc -buildmode default failed:\n%s\n%v", string(output), err)
	}
	defAsm, err := os.ReadFile(defS)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(defAsm), "TEXT ·f(SB)") {
		t.Errorf("default mode should keep lowercase TEXT ·f(SB):\n%s", defAsm)
	}

	statS := filepath.Join(dir, "static.s")
	cmd = exec.Command(goccPath, "-buildmode", "c-static", cSource, "-o", statS)
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc -buildmode c-static failed:\n%s\n%v", string(output), err)
	}
	statAsm, err := os.ReadFile(statS)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(statAsm), "TEXT ·F(SB)") {
		t.Errorf("c-static should emit TEXT ·F(SB):\n%s", statAsm)
	}
}

func TestGoccCorrectness(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	dir := t.TempDir()
	cSource := filepath.Join(dir, "test.c")
	if err := os.WriteFile(cSource, []byte(readTestCase(t, "test_correctness")), 0644); err != nil {
		t.Fatal(err)
	}

	goMain := filepath.Join(dir, "main.go")
	goCode := `package main

import "fmt"

func test_main()

func gocrt_print_int(x int64) { fmt.Println(x) }
func gocrt_print_str(s int64) {}
func gocrt_print_hex(x int64) {}

func main() { test_main() }
`
	if err := os.WriteFile(goMain, []byte(goCode), 0644); err != nil {
		t.Fatal(err)
	}
	writeGoMod(t, dir, true)

	asmFile := filepath.Join(dir, "test.s")
	cmd := exec.Command(goccPath, cSource, "-o", asmFile)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gocc failed:\n%s\n%v", string(output), err)
	}
	os.Remove(cSource)

	exeName := "test_correctness.exe"
	if runtime.GOOS != "windows" {
		exeName = "test_correctness"
	}
	exePath := filepath.Join(dir, exeName)
	cmd = exec.Command("go", "build", "-o", exePath, ".")
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed:\n%s\n%v", string(output), err)
	}

	cmd = exec.Command(exePath)
	cmd.Dir = dir
	output, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run failed:\n%s\n%v", string(output), err)
	}
	result := string(output)
	for _, exp := range []string{"120", "10", "1"} {
		if !strings.Contains(result, exp) {
			t.Errorf("expected %q in output:\n%s", exp, result)
		}
	}
}
