// goccpp — standalone C preprocessor for gocc.
//
// Usage:
//
//	goccpp [options] <input.c>
//
// Options:
//
//	-I <dir>      Add include directory
//	-D <name>=<value>  Define a macro
//	-o <file>     Output file (default: stdout)
//
// The preprocessed output is pure C source suitable for piping into gocc:
//
//	goccpp input.c -o input.i && gocc input.i
//	goccpp input.c | gocc
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"goc/internal/preprocessor"
)

func main() {
	defineFlags := multiFlag{}
	includeDirs := multiFlag{}

	var outputFile string
	flag.Var(&defineFlags, "D", "Define a macro (-DNAME=VALUE)")
	flag.Var(&includeDirs, "I", "Add include directory (-I./include)")
	flag.StringVar(&outputFile, "o", "", "Output file (default: stdout)")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: goccpp [options] <input.c>\n")
		fmt.Fprintf(os.Stderr, "\nOptions:\n")
		fmt.Fprintf(os.Stderr, "  -I <dir>       Add include directory\n")
		fmt.Fprintf(os.Stderr, "  -D <name>=<val> Define a macro\n")
		fmt.Fprintf(os.Stderr, "  -o <file>      Output file (default: stdout)\n")
		fmt.Fprintf(os.Stderr, "\nExample:\n")
		fmt.Fprintf(os.Stderr, "  goccpp -I ./include input.c -o input.i\n")
		fmt.Fprintf(os.Stderr, "  goccpp input.c | gocc\n")
	}

	flag.Parse()

	if flag.NArg() < 1 {
		flag.Usage()
		os.Exit(1)
	}

	inputFile := flag.Arg(0)

	pp := preprocessor.New()

	// Add include directories (default: current directory, and include/ next to binary)
	wd, _ := os.Getwd()
	pp.AddIncludeDir(wd)

	// Check for include/ directory next to the goccpp binary
	exeDir, _ := executableDir()
	if exeDir != "" {
		incDir := exeDir + "/../include"
		pp.AddIncludeDir(incDir)
		incDir2 := exeDir + "/../../include"
		pp.AddIncludeDir(incDir2)
	}

	// User-provided include dirs
	for _, dir := range includeDirs {
		pp.AddIncludeDir(dir)
	}

	// User-provided defines
	for _, d := range defineFlags {
		if parts := strings.SplitN(d, "=", 2); len(parts) == 2 {
			pp.AddDefine(parts[0], parts[1])
		} else {
			pp.AddDefine(d, "1")
		}
	}

	result, err := pp.Process(inputFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	if outputFile != "" {
		if err := os.WriteFile(outputFile, []byte(result), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "error: cannot write '%s': %v\n", outputFile, err)
			os.Exit(1)
		}
	} else {
		os.Stdout.WriteString(result)
	}
}

// multiFlag implements flag.Value for repeated flags (-I, -D).
type multiFlag []string

func (m *multiFlag) String() string {
	return strings.Join(*m, ", ")
}

func (m *multiFlag) Set(value string) error {
	*m = append(*m, value)
	return nil
}

// executableDir returns the directory containing the running executable.
func executableDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = os.Readlink(exe)
	if err != nil {
		// Not a symlink, use directly
	}
	info, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return exe, nil
	}
	// It's a file, return its directory
	for i := len(exe) - 1; i >= 0; i-- {
		if exe[i] == os.PathSeparator {
			return exe[:i], nil
		}
	}
	return ".", nil
}
