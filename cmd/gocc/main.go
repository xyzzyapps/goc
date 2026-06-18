// gocc compiles a subset of C to Go Plan 9 assembly (.s files).
//
// Usage:
//
//	gocc input.c ...              # produces input.s
//	gocc input.c ... -o output.s  # produces output.s
//
// Multiple input files are concatenated into one compilation unit.
// The output .s can be assembled with 'go tool asm' and linked into Go.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"goc/internal/codegen"
	"goc/internal/lexer"
	"goc/internal/parser"
)

type errorMsg struct {
	File    string
	Line    int
	Col     int
	Message string
	Source  string // source line context
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: gocc [flags] <input.c>... [-o <output.s>]\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fmt.Fprintf(os.Stderr, "  -buildmode mode   default (unexported Go names) or c-static (exported Go names)\n")
		fmt.Fprintf(os.Stderr, "Compile C subset to Go Plan 9 assembly.\n")
		os.Exit(1)
	}

	// Parse arguments: collect input files, look for -o, -buildmode
	inputPaths := []string{}
	outputPath := ""
	buildMode := "default"
	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]
		if arg == "-o" && i+1 < len(os.Args) {
			outputPath = os.Args[i+1]
			i++
		} else if arg == "-buildmode" && i+1 < len(os.Args) {
			buildMode = os.Args[i+1]
			if buildMode != "default" && buildMode != "c-static" {
				fmt.Fprintf(os.Stderr, "Unknown -buildmode %q (want default or c-static)\n", buildMode)
				os.Exit(1)
			}
			i++
		} else if !strings.HasPrefix(arg, "-") {
			inputPaths = append(inputPaths, arg)
		} else {
			fmt.Fprintf(os.Stderr, "Unknown option: %s\n", arg)
			os.Exit(1)
		}
	}

	if len(inputPaths) == 0 {
		fmt.Fprintf(os.Stderr, "No input files specified.\n")
		os.Exit(1)
	}

	// Default output: first input file with .s extension
	if outputPath == "" {
		base := strings.TrimSuffix(inputPaths[0], filepath.Ext(inputPaths[0]))
		outputPath = base + ".s"
	}

	// Read & compile all files
	var allDecls []parser.Node
	hasErrors := false

	for _, inputPath := range inputPaths {
		decls, errs := compileFile(inputPath)
		if errs != nil {
			for _, e := range errs {
				fmt.Fprintf(os.Stderr, "%s:%d:%d: error: %s\n", e.File, e.Line, e.Col, e.Message)
				if e.Source != "" {
					fmt.Fprintf(os.Stderr, "  %s\n", e.Source)
					// caret line
					fmt.Fprintf(os.Stderr, "  %s^\n", strings.Repeat(" ", e.Col-1))
				}
			}
			hasErrors = true
		}
		allDecls = append(allDecls, decls...)
	}

	if hasErrors {
		os.Exit(1)
	}

	// Build combined program
	prog := &parser.Program{Decls: allDecls}

	// Code generation
	gen := codegen.New()
	gen.BuildMode = buildMode
	asm := gen.Generate(prog)

	// Write output
	if err := os.WriteFile(outputPath, []byte(asm), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "error: writing %s: %v\n", outputPath, err)
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "=> %s\n", outputPath)
}

// compileFile compiles a single C file and returns its top-level declarations.
func compileFile(inputPath string) ([]parser.Node, []errorMsg) {
	src, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, []errorMsg{{File: inputPath, Message: fmt.Sprintf("reading file: %v", err)}}
	}

	sourceStr := string(src)
	lines := strings.Split(sourceStr, "\n")

	// Lex
	l := lexer.New(sourceStr)

	// Parse
	p := parser.New(l)
	prog := p.ParseProgram()

	// Collect errors
	var errs []errorMsg

	for _, e := range l.Errors() {
		line, col, msg := parseError(e)
		errs = append(errs, errorMsg{
			File:    inputPath,
			Line:    line,
			Col:     col,
			Message: msg,
			Source:  sourceLine(lines, line),
		})
	}

	for _, e := range p.Errors() {
		line, col, msg := parseError(e)
		errs = append(errs, errorMsg{
			File:    inputPath,
			Line:    line,
			Col:     col,
			Message: msg,
			Source:  sourceLine(lines, line),
		})
	}

	return prog.Decls, errs
}

// parseError extracts line, col, message from "line:col: message" format.
func parseError(e string) (int, int, string) {
	line, col := 1, 1
	msg := e
	for i := 0; i < 2 && len(msg) > 0; i++ {
		colon := strings.IndexByte(msg, ':')
		if colon < 0 {
			break
		}
		val := msg[:colon]
		msg = msg[colon+1:]
		if i == 0 {
			fmt.Sscanf(val, "%d", &line)
		} else {
			fmt.Sscanf(val, "%d", &col)
		}
	}
	return line, col, strings.TrimSpace(msg)
}

// sourceLine returns the Nth line (1-indexed) for error context.
func sourceLine(lines []string, n int) string {
	if n >= 1 && n <= len(lines) {
		return lines[n-1]
	}
	return ""
}
