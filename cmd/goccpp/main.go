// goccpp — standalone C preprocessor for gocc.
//
// Usage:
//
//	goccpp [options] <input.c|->
//
// Options:
//
//	-I <dir>          Add include directory
//	-D <name>[=<val>] Define a macro
//	-o <file>         Output file (default: stdout)
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"goc/internal/preprocessor"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var (
		includeDirs []string
		defines     []string
		outputFile  string
		inputFiles  []string
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-I":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -I\n")
				return 1
			}
			i++
			includeDirs = append(includeDirs, args[i])
		case strings.HasPrefix(arg, "-I") && len(arg) > 2:
			includeDirs = append(includeDirs, arg[2:])
		case arg == "-D":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -D\n")
				return 1
			}
			i++
			defines = append(defines, args[i])
		case strings.HasPrefix(arg, "-D") && len(arg) > 2:
			defines = append(defines, arg[2:])
		case arg == "-o":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -o\n")
				return 1
			}
			i++
			outputFile = args[i]
		case arg == "-h" || arg == "--help":
			usage(stderr)
			return 0
		case arg == "-":
			inputFiles = append(inputFiles, "-")
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown option: %s\n", arg)
			return 1
		default:
			inputFiles = append(inputFiles, arg)
		}
	}

	if len(inputFiles) == 0 {
		usage(stderr)
		return 1
	}

	pp := preprocessor.New()
	if wd, err := os.Getwd(); err == nil {
		pp.AddIncludeDir(wd)
		pp.AddIncludeDir(filepath.Join(wd, "include"))
	}
	if exeDir, err := executableDir(); err == nil && exeDir != "" {
		pp.AddIncludeDir(filepath.Join(exeDir, "include"))
		pp.AddIncludeDir(filepath.Join(exeDir, "..", "include"))
		pp.AddIncludeDir(filepath.Join(exeDir, "..", "..", "include"))
	}
	for _, dir := range includeDirs {
		pp.AddIncludeDir(dir)
	}
	for _, d := range defines {
		if parts := strings.SplitN(d, "=", 2); len(parts) == 2 {
			pp.AddDefine(parts[0], parts[1])
		} else {
			pp.AddDefine(d, "1")
		}
	}

	var result string
	var err error
	if inputFiles[0] == "-" {
		b, rerr := io.ReadAll(stdin)
		if rerr != nil {
			fmt.Fprintf(stderr, "error: reading stdin: %v\n", rerr)
			return 1
		}
		result, err = pp.ProcessString(string(b), "<stdin>")
	} else {
		result, err = pp.Process(inputFiles[0])
	}
	for _, w := range pp.Warnings {
		fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if outputFile != "" && outputFile != "-" {
		if err := os.WriteFile(outputFile, []byte(result), 0644); err != nil {
			fmt.Fprintf(stderr, "error: cannot write '%s': %v\n", outputFile, err)
			return 1
		}
	} else {
		if _, err := io.WriteString(stdout, result); err != nil {
			fmt.Fprintf(stderr, "error: writing stdout: %v\n", err)
			return 1
		}
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprintf(w, "Usage: goccpp [options] <input.c|->\n")
	fmt.Fprintf(w, "\nOptions:\n")
	fmt.Fprintf(w, "  -I <dir>          Add include directory\n")
	fmt.Fprintf(w, "  -D <name>[=<val>] Define a macro\n")
	fmt.Fprintf(w, "  -o <file>         Output file (default: stdout)\n")
}

// executableDir returns the directory containing the running executable.
func executableDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe), nil
}
