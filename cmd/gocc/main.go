// gocc compiles C source to native x86-64 executables/objects/assembly
// or to Go Plan 9 assembly (--go).
//
//	gocc file.c                     # native x86-64 executable (Windows PE32+)
//	gocc -S file.c                  # native x86-64 assembly (.s)
//	gocc -c file.c                  # relocatable gocc object (.o)
//	gocc a.o b.o -o app.exe         # link relocatable objects
//	gocc --go file.c -o file.s      # Go Plan 9 assembly (gocrt ABI0)
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"goc/internal/ar"
	"goc/internal/asmx64"
	"goc/internal/bundle"
	"goc/internal/codegen"
	"goc/internal/elfwrite"
	"goc/internal/lexer"
	"goc/internal/optimize"
	"goc/internal/parser"
	"goc/internal/pewrite"
	"goc/internal/preprocessor"
	"goc/internal/sema"
)

const version = "1.2.0"

// gocrtImportPath is the import path used by generated Go bridges in
// one-command --go builds, where gocrt is vendored into the temporary module.
const gocrtImportPath = "gocc_app/gocrt"

type errorMsg struct {
	File    string
	Line    int
	Col     int
	Message string
	Source  string
	Warning bool
}

// hasHardErrors reports whether errs contains any non-warning diagnostic.
func hasHardErrors(errs []errorMsg) bool {
	for _, e := range errs {
		if !e.Warning {
			return true
		}
	}
	return false
}

var miniraySyms = map[string]bool{
	"InitWindow":        true,
	"CloseWindow":       true,
	"WindowShouldClose": true,
	"SetTargetFPS":      true,
	"BeginDrawing":      true,
	"EndDrawing":        true,
	"ClearBackground":   true,
	"DrawRectangle":     true,
	"DrawCircle":        true,
	"DrawText":          true,
	"IsKeyDown":         true,
}

var winCompatSyms = map[string]bool{
	"snprintf":   true,
	"vsnprintf":  true,
	"strdup":     true,
	"strndup":    true,
	"strnlen":    true,
	"strcasecmp": true,
	"isblank":    true,
	"llabs":      true,
	"atoll":      true,
	"strtoll":    true,
	"strtoull":   true,
	"strtof":     true,
	"imaxabs":    true,
	"strtoimax":  true,
	"strtoumax":  true,
	"isnan":      true,
	"isinf":      true,
	"isfinite":   true,
	"copysign":   true,
	"trunc":      true,
	"round":      true,
	"fmax":       true,
	"fmin":       true,
	"log2":       true,
	"cbrt":       true,
	"hypot":      true,
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	defer cleanupEmbeddedIncludes()
	var (
		inputPaths    []string
		outputPath    string
		buildMode     = "default"
		goCompat      bool
		emitGoBridge  string
		emitGoPkgDir  string
		goPkgName     = "main"
		targetOS      string // "", "windows", "linux", "android", "darwin"
		targetArch    string // "", "amd64", "arm64"
		includeDirs   []string
		defines       []string
		compileOnly   bool
		emitAsmOnly   bool
		staticLink    bool
		arMode        bool
		linkLibs      []string
		subsystem     string // "", "console", "gui"
		debugInfo     bool
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--go":
			goCompat = true
		case arg == "-ar":
			arMode = true
		case arg == "-static":
			staticLink = true
		case arg == "-emit-go-pkg":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -emit-go-pkg\n")
				return 1
			}
			i++
			emitGoPkgDir = args[i]
			goCompat = true
		case arg == "-emit-go-bridge":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -emit-go-bridge\n")
				return 1
			}
			i++
			emitGoBridge = args[i]
		case arg == "-pkg":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -pkg\n")
				return 1
			}
			i++
			goPkgName = args[i]
		case arg == "-target":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -target\n")
				return 1
			}
			i++
			targetOS = strings.ToLower(args[i])
			if targetOS != "windows" && targetOS != "linux" && targetOS != "android" && targetOS != "darwin" {
				fmt.Fprintf(stderr, "error: unknown -target %q (want windows, linux, android, or darwin)\n", targetOS)
				return 1
			}
		case arg == "-arch":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -arch\n")
				return 1
			}
			i++
			targetArch = strings.ToLower(args[i])
			if targetArch == "aarch64" {
				targetArch = "arm64"
			} else if targetArch == "x86_64" || targetArch == "x64" {
				targetArch = "amd64"
			}
			if targetArch != "amd64" && targetArch != "arm64" {
				fmt.Fprintf(stderr, "error: unknown -arch %q (want amd64 or arm64)\n", targetArch)
				return 1
			}
		case arg == "-c":
			compileOnly = true
			emitAsmOnly = false
		case arg == "-g":
			debugInfo = true
		case arg == "-S":
			emitAsmOnly = true
			compileOnly = false
		case arg == "-mwindows":
			subsystem = "gui"
		case arg == "-mconsole":
			subsystem = "console"
		case arg == "-subsystem":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for %s\n", arg)
				return 1
			}
			i++
			subsystem = strings.ToLower(args[i])
			if subsystem != "console" && subsystem != "gui" {
				fmt.Fprintf(stderr, "error: unknown -subsystem %q (want console or gui)\n", subsystem)
				return 1
			}
		case arg == "-o":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -o\n")
				return 1
			}
			i++
			outputPath = args[i]
		case arg == "-buildmode":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -buildmode\n")
				return 1
			}
			i++
			buildMode = args[i]
			if buildMode != "default" && buildMode != "c-static" {
				fmt.Fprintf(stderr, "error: unknown -buildmode %q (want default or c-static)\n", buildMode)
				return 1
			}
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
		case arg == "-l":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -l\n")
				return 1
			}
			i++
			linkLibs = append(linkLibs, args[i])
		case strings.HasPrefix(arg, "-l") && len(arg) > 2:
			linkLibs = append(linkLibs, arg[2:])
		case arg == "-L":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: missing argument for -L\n")
				return 1
			}
			i++
		case strings.HasPrefix(arg, "-L") && len(arg) > 2:
			// library search path accepted for CLI compatibility
		case arg == "-v" || arg == "--version":
			fmt.Fprintf(stdout, "gocc %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
			return 0
		case arg == "-h" || arg == "--help":
			usage(stderr)
			return 0
		case arg == "-":
			inputPaths = append(inputPaths, "-")
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown option: %s\n", arg)
			return 1
		default:
			inputPaths = append(inputPaths, arg)
		}
	}

	if arMode {
		return runArchiveMode(inputPaths, outputPath, stdout, stderr)
	}

	// Android, darwin, and arm64 targets use the Go toolchain Plan 9 backend.
	if targetOS == "android" && targetArch == "" {
		targetArch = "arm64"
	}
	if targetArch == "arm64" || targetOS == "android" || targetOS == "darwin" {
		goCompat = true
	}
	effArch := targetArch
	if effArch == "" {
		effArch = runtime.GOARCH
	}
	if effArch == "arm64" {
		defines = append(defines, "__aarch64__=1", "__arm64__=1")
	}
	if targetOS == "android" {
		defines = append(defines, "__ANDROID__=1")
	}

	// If no input files were given and stdin is piped (not a TTY), read from stdin.
	if len(inputPaths) == 0 {
		if f, ok := stdin.(*os.File); ok {
			if st, err := f.Stat(); err == nil && (st.Mode()&os.ModeCharDevice) == 0 {
				inputPaths = []string{"-"}
			}
		}
	}
	if len(inputPaths) == 0 {
		usage(stderr)
		return 1
	}

	if outputPath == "" {
		if inputPaths[0] == "-" {
			if goCompat || emitAsmOnly {
				outputPath = "-"
			} else if compileOnly {
				outputPath = "a.o"
			} else {
				outputPath = "a" + exeSuffix()
			}
		} else {
			base := strings.TrimSuffix(inputPaths[0], filepath.Ext(inputPaths[0]))
			switch {
			case goCompat || emitAsmOnly:
				outputPath = base + ".s"
			case compileOnly:
				outputPath = base + ".o"
			default:
				outputPath = base + exeSuffix()
			}
		}
	}

	// Partition inputs by type: C/preprocessed, assembly (.s), object (.o), and archive (.a).
	var cInputs, sInputs, oInputs, aInputs []string
	for _, p := range inputPaths {
		if p == "-" {
			cInputs = append(cInputs, p)
			continue
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".o", ".obj":
			oInputs = append(oInputs, p)
		case ".a":
			aInputs = append(aInputs, p)
		case ".s":
			sInputs = append(sInputs, p)
		default:
			cInputs = append(cInputs, p)
		}
	}

	// Compile C sources into AST declarations, scoping file-local static
	// symbols per translation unit when compiling multiple C files together.
	var allDecls []parser.Node
	hasErrors := false
	for tuIdx, inputPath := range cInputs {
		src, origins, err := readAndPreprocess(inputPath, stdin, includeDirs, defines, goCompat, stderr)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", inputPath, err)
			hasErrors = true
			continue
		}
		decls, errs := compileSource(inputPath, src, origins)
		if len(errs) > 0 {
			printErrors(stderr, errs)
			hasErrors = hasErrors || hasHardErrors(errs)
		}
		if len(cInputs) > 1 {
			parser.MangleTUStatics(decls, fmt.Sprintf("__tu%d_", tuIdx))
		}
		allDecls = append(allDecls, decls...)
	}
	if hasErrors {
		return 1
	}

	// Go Plan 9 assembly / Go-toolchain build mode (--go)
	if goCompat {
		prog := &parser.Program{Decls: allDecls}
		newGoGen := func(mainSym string) (codegen.GoCodegen, string) {
			if effArch == "arm64" {
				g := codegen.NewARM64()
				g.BuildMode = buildMode
				g.MainSymbol = mainSym
				return g, g.Generate(prog)
			}
			g := codegen.New()
			g.BuildMode = buildMode
			g.MainSymbol = mainSym
			return g, optimize.Assembly(g.Generate(prog), optimize.Plan9)
		}

		// Auto-bundle runtime/miniray.c in --go mode when user calls miniray
		// symbols without passing external -lraylib (parity with native mode).
		maybeBundleMiniray := func(gen codegen.GoCodegen, mainSym string) (codegen.GoCodegen, string, bool) {
			for _, lib := range linkLibs {
				if strings.Contains(strings.ToLower(lib), "raylib") {
					return gen, "", false
				}
			}
			needsMiniray := false
			for u := range gen.UsedExternFuncs() {
				if miniraySyms[u] {
					needsMiniray = true
					break
				}
			}
			if !needsMiniray {
				return gen, "", false
			}
			p := findRuntimeFile("miniray.c")
			if p == "" {
				return gen, "", false
			}
			src, origins, err := readAndPreprocess(p, nil, includeDirs, defines, true, stderr)
			if err != nil {
				fmt.Fprintf(stderr, "error: runtime miniray.c: %v\n", err)
				return nil, "", true
			}
			rtDecls, errs := compileSource(p, src, origins)
			if len(errs) > 0 {
				printErrors(stderr, errs)
				if hasHardErrors(errs) {
					return nil, "", true
				}
			}
			parser.MangleTUStatics(rtDecls, "__miniray_")
			allDecls = append(allDecls, rtDecls...)
			prog = &parser.Program{Decls: allDecls}
			g2, asm2 := newGoGen(mainSym)
			return g2, asm2, true
		}

		if emitGoPkgDir != "" {
			pkg := goPkgName
			if pkg == "" || pkg == "main" {
				pkg = filepath.Base(emitGoPkgDir)
			}
			gen, asm := newGoGen("")
			if g2, asm2, changed := maybeBundleMiniray(gen, ""); changed {
				if g2 == nil {
					return 1
				}
				gen, asm = g2, asm2
			}
			bridge := codegen.GenerateGoBridgeWithLibs(gen, prog, pkg, linkLibs)
			if err := os.MkdirAll(emitGoPkgDir, 0755); err != nil {
				fmt.Fprintf(stderr, "error: mkdir %s: %v\n", emitGoPkgDir, err)
				return 1
			}
			asmPath := filepath.Join(emitGoPkgDir, fmt.Sprintf("%s_%s.s", pkg, effArch))
			goPath := filepath.Join(emitGoPkgDir, pkg+"_gocc.go")
			if err := os.WriteFile(asmPath, []byte(asm), 0644); err != nil {
				fmt.Fprintf(stderr, "error: write %s: %v\n", asmPath, err)
				return 1
			}
			if err := os.WriteFile(goPath, []byte(bridge), 0644); err != nil {
				fmt.Fprintf(stderr, "error: write %s: %v\n", goPath, err)
				return 1
			}
			fmt.Fprintf(stderr, "=> %s (%s, %s)\n", emitGoPkgDir, asmPath, goPath)
			return 0
		}
		wantGoAsm := emitAsmOnly || outputPath == "-" || strings.HasSuffix(strings.ToLower(outputPath), ".s")
		mainSym := ""
		if !wantGoAsm || (emitGoBridge != "" && goPkgName == "main") {
			mainSym = "goc_c_main"
		}
		gen, asm := newGoGen(mainSym)
		if !wantGoAsm {
			if g2, asm2, changed := maybeBundleMiniray(gen, mainSym); changed {
				if g2 == nil {
					return 1
				}
				gen, asm = g2, asm2
			}
		}
		if emitGoBridge != "" {
			bridge := codegen.GenerateGoBridgeWithLibs(gen, prog, goPkgName, linkLibs)
			if err := os.WriteFile(emitGoBridge, []byte(bridge), 0644); err != nil {
				fmt.Fprintf(stderr, "error: writing bridge %s: %v\n", emitGoBridge, err)
				return 1
			}
		}
		if wantGoAsm {
			return writeOutput(outputPath, []byte(asm), 0644, stdout, stderr)
		}
		return buildGoExecutable(gen, prog, asm, outputPath, targetOS, effArch, linkLibs, subsystem, stderr)
	}

	effOS := targetOS
	if effOS == "" {
		effOS = runtime.GOOS
	}

	// Native mode: generate assembly for C inputs if any.
	var asm string
	if len(allDecls) > 0 {
		prog := &parser.Program{Decls: allDecls}
		gen := codegen.NewNative()
		gen.TargetOS = effOS
		gen.Debug = debugInfo
		asm = optimize.Assembly(gen.Generate(prog), optimize.ATT)
	}

	wantAsm := emitAsmOnly || strings.HasSuffix(strings.ToLower(outputPath), ".s")
	if wantAsm {
		if asm == "" && len(sInputs) > 0 {
			b, err := os.ReadFile(sInputs[0])
			if err != nil {
				fmt.Fprintf(stderr, "error: reading %s: %v\n", sInputs[0], err)
				return 1
			}
			asm = string(b)
		}
		return writeOutput(outputPath, []byte(asm), 0644, stdout, stderr)
	}

	// Assemble C output, .s files, and decode .o files into objects.
	var objs []*asmx64.Object
	if asm != "" {
		obj, err := asmx64.Assemble(asm)
		if err != nil {
			fmt.Fprintf(stderr, "error: assemble: %v\n", err)
			return 1
		}
		objs = append(objs, obj)
	}
	for _, sp := range sInputs {
		b, err := os.ReadFile(sp)
		if err != nil {
			fmt.Fprintf(stderr, "error: reading %s: %v\n", sp, err)
			return 1
		}
		obj, err := asmx64.Assemble(string(b))
		if err != nil {
			fmt.Fprintf(stderr, "error: assemble %s: %v\n", sp, err)
			return 1
		}
		objs = append(objs, obj)
	}
	for _, op := range oInputs {
		b, err := os.ReadFile(op)
		if err != nil {
			fmt.Fprintf(stderr, "error: reading %s: %v\n", op, err)
			return 1
		}
		obj, err := asmx64.Decode(b)
		if err != nil {
			fmt.Fprintf(stderr, "error: object %s: %v\n", op, err)
			return 1
		}
		objs = append(objs, obj)
	}

	var archives [][]*asmx64.Object
	for _, ap := range aInputs {
		b, err := os.ReadFile(ap)
		if err != nil {
			fmt.Fprintf(stderr, "error: reading archive %s: %v\n", ap, err)
			return 1
		}
		members, err := ar.Read(b)
		if err != nil {
			fmt.Fprintf(stderr, "error: archive %s: %v\n", ap, err)
			return 1
		}
		var archObjs []*asmx64.Object
		for _, m := range members {
			obj, err := asmx64.Decode(m.Data)
			if err != nil {
				fmt.Fprintf(stderr, "error: archive %s(%s): %v\n", ap, m.Name, err)
				return 1
			}
			archObjs = append(archObjs, obj)
		}
		archives = append(archives, archObjs)
	}

	merged, err := asmx64.MergeWithArchives(objs, archives)
	if err != nil {
		fmt.Fprintf(stderr, "error: merge objects: %v\n", err)
		return 1
	}

	// -c: emit relocatable object file (.o)
	if compileOnly {
		data, err := merged.Encode()
		if err != nil {
			fmt.Fprintf(stderr, "error: encode object: %v\n", err)
			return 1
		}
		return writeOutput(outputPath, data, 0644, stdout, stderr)
	}

	// Detect GUI subsystem from USER object BEFORE linking optional runtimes.
	gui := false
	switch subsystem {
	case "gui":
		gui = true
	case "console":
		gui = false
	default:
		for _, u := range merged.Undef {
			if u == "CreateWindowExA" || u == "InitWindow" {
				gui = true
				break
			}
		}
	}

	// On-demand native runtime linking:
	// 1. Pull in bundled runtime/miniray.c if user references miniray symbols
	//    and did not explicitly ask for external -lraylib.
	wantExternalRaylib := false
	for _, lib := range linkLibs {
		if strings.Contains(strings.ToLower(lib), "raylib") {
			wantExternalRaylib = true
			break
		}
	}
	needsMiniray := false
	if !wantExternalRaylib {
		for _, u := range merged.Undef {
			if miniraySyms[u] {
				needsMiniray = true
				break
			}
		}
	}
	if needsMiniray {
		if p := findRuntimeFile("miniray.c"); p != "" {
			rtObj, err := compileToNativeObject(p, includeDirs, defines, stderr)
			if err != nil {
				fmt.Fprintf(stderr, "error: runtime miniray.c: %v\n", err)
				return 1
			}
			merged, err = asmx64.Merge(merged, rtObj)
			if err != nil {
				fmt.Fprintf(stderr, "error: link miniray.c: %v\n", err)
				return 1
			}
		}
	}

	// 2. Pull in bundled runtime/win_compat.c on Windows when user references
	//    C99 functions absent from legacy msvcrt.dll.
	if effOS == "windows" && !staticLink {
		needsWinCompat := false
		for _, u := range merged.Undef {
			if winCompatSyms[u] {
				needsWinCompat = true
				break
			}
		}
		if needsWinCompat {
			if p := findRuntimeFile("win_compat.c"); p != "" {
				rtObj, err := compileWinCompatObject(p, effOS, includeDirs, defines, merged.Labels, stderr)
				if err != nil {
					fmt.Fprintf(stderr, "error: runtime win_compat.c: %v\n", err)
					return 1
				}
				merged, err = asmx64.Merge(merged, rtObj)
				if err != nil {
					fmt.Fprintf(stderr, "error: link win_compat.c: %v\n", err)
					return 1
				}
			}
		}
	}

	// 3. Pull in bundled runtime/crt.c for zero-dependency kernel32-only Windows
	//    linking (-static or simple putchar/puts without other msvcrt imports),
	//    or runtime/linux_crt.c for static Linux ELF64 syscall CRT (-static).
	if effOS != "windows" {
		if staticLink && len(merged.Undef) > 0 {
			if p := findRuntimeFile("linux_crt.c"); p != "" {
				rtObj, err := compileToNativeObjectForOS(p, effOS, includeDirs, defines, stderr)
				if err != nil {
					fmt.Fprintf(stderr, "error: runtime linux_crt.c: %v\n", err)
					return 1
				}
				merged, err = asmx64.MergeWithArchives([]*asmx64.Object{merged}, [][]*asmx64.Object{{rtObj}})
				if err != nil {
					fmt.Fprintf(stderr, "error: link linux_crt.c: %v\n", err)
					return 1
				}
			}
		}
	} else {
		needsCRT := staticLink && len(merged.Undef) > 0
		usesOtherMSVCRT := false
		if !staticLink {
			for _, u := range merged.Undef {
				if u == "putchar" || u == "puts" {
					needsCRT = true
				} else if pewrite.KnownImportDLL(u) == "msvcrt.dll" {
					usesOtherMSVCRT = true
				}
			}
		}
		if needsCRT && !usesOtherMSVCRT {
			if p := findRuntimeFile("crt.c"); p != "" {
				rtObj, err := compileToNativeObjectForOS(p, effOS, includeDirs, defines, stderr)
				if err != nil {
					fmt.Fprintf(stderr, "error: runtime crt.c: %v\n", err)
					return 1
				}
				merged, err = asmx64.MergeWithArchives([]*asmx64.Object{merged}, [][]*asmx64.Object{{rtObj}})
				if err != nil {
					fmt.Fprintf(stderr, "error: link crt.c: %v\n", err)
					return 1
				}
			}
		}
	}

	// Link to Linux ELF64 executable when targeting non-Windows.
	if effOS != "windows" {
		var elfBin []byte
		var err error
		if debugInfo {
			compDir, _ := os.Getwd()
			elfBin, err = elfwrite.LinkDebug(merged, compDir)
		} else {
			elfBin, err = elfwrite.Link(merged)
		}
		if err != nil {
			fmt.Fprintf(stderr, "error: link elf64: %v\n", err)
			return 1
		}
		return writeOutput(outputPath, elfBin, 0755, stdout, stderr)
	}
	// Link to PE32+ executable.
	linkOpts := pewrite.Options{GUI: gui}
	if debugInfo {
		linkOpts.Debug = true
		linkOpts.CompDir, _ = os.Getwd()
	}
	for _, lib := range linkLibs {
		l := strings.ToLower(lib)
		if l == "c" || l == "m" || l == "msvcrt" {
			continue
		}
		if !strings.HasSuffix(l, ".dll") {
			lib = lib + ".dll"
		}
		linkOpts.AllowUnknown = true
		linkOpts.FallbackDLL = lib
	}
	exe, err := pewrite.LinkWithOptions(merged, linkOpts)
	if err != nil {
		fmt.Fprintf(stderr, "error: link: %v\n", err)
		return 1
	}
	return writeOutput(outputPath, exe, 0755, stdout, stderr)
}

func writeOutput(outputPath string, data []byte, perm os.FileMode, stdout, stderr io.Writer) int {
	if outputPath == "-" {
		if _, err := stdout.Write(data); err != nil {
			fmt.Fprintf(stderr, "error: writing stdout: %v\n", err)
			return 1
		}
		return 0
	}
	if err := os.WriteFile(outputPath, data, perm); err != nil {
		fmt.Fprintf(stderr, "error: writing %s: %v\n", outputPath, err)
		return 1
	}
	fmt.Fprintf(stderr, "=> %s\n", outputPath)
	return 0
}

func printErrors(stderr io.Writer, errs []errorMsg) {
	for _, e := range errs {
		sev := "error"
		if e.Warning {
			sev = "warning"
		}
		fmt.Fprintf(stderr, "%s:%d:%d: %s: %s\n", e.File, e.Line, e.Col, sev, e.Message)
		if e.Source != "" {
			fmt.Fprintf(stderr, "  %s\n", e.Source)
			if e.Col > 0 {
				fmt.Fprintf(stderr, "  %s^\n", strings.Repeat(" ", e.Col-1))
			}
		}
	}
}

func usage(w io.Writer) {
	fmt.Fprintf(w, "Usage: gocc [--go] [flags] <input.c|input.o|input.a|input.s|->... [-o <output>]\n")
	fmt.Fprintf(w, "       gocc -ar [rcs] <lib.a> <a.o> [b.o ...]\n")
	fmt.Fprintf(w, "  --go                  Compile via Go Plan 9 assembly + gocrt (emit .s or build executable)\n")
	fmt.Fprintf(w, "  -emit-go-pkg dir      Emit reusable Go library package (.s + exported Go wrappers)\n")
	fmt.Fprintf(w, "  -emit-go-bridge file  Emit Go wrapper/entry bridge alongside --go .s output\n")
	fmt.Fprintf(w, "  -pkg name             Go package name for -emit-go-bridge / -emit-go-pkg (default: main)\n")
	fmt.Fprintf(w, "  -target os            Target OS: windows, linux, android, darwin (default: host OS)\n")
	fmt.Fprintf(w, "  -arch arch            Target architecture: amd64 or arm64 (default: host arch; android defaults to arm64)\n")
	fmt.Fprintf(w, "  -static               Link bundled static runtime CRT (zero glibc on Linux / zero msvcrt on Windows)\n")
	fmt.Fprintf(w, "  -ar                   Create a static Unix .a archive from .o object files\n")
	fmt.Fprintf(w, "  -c                    Compile and assemble only (.o object file)\n")
	fmt.Fprintf(w, "  -S                    Compile only; emit assembly (.s)\n")
	fmt.Fprintf(w, "  -I dir                Add include search directory\n")
	fmt.Fprintf(w, "  -D name[=val]         Define preprocessor macro\n")
	fmt.Fprintf(w, "  -o file               Output path ('-' for stdout)\n")
	fmt.Fprintf(w, "  -g                    Emit DWARF debug info (native ELF64 output)\n")
	fmt.Fprintf(w, "  -buildmode mode       default|c-static (--go mode only)\n")
	fmt.Fprintf(w, "  -subsystem kind       console|gui (Windows PE / --go)\n")
	fmt.Fprintf(w, "  -l lib                Link against external DLL (Windows PE / --go)\n")
	fmt.Fprintf(w, "  -v, --version         Print version information\n")
}

func runArchiveMode(args []string, outputPath string, stdout, stderr io.Writer) int {
	// Support both `gocc -ar rcs libfoo.a a.o b.o` and `gocc -ar -o libfoo.a a.o b.o`.
	pos := args
	if len(pos) > 0 && !strings.Contains(pos[0], ".") && strings.Trim(pos[0], "rcsuv") == "" {
		pos = pos[1:]
	}
	outFile := outputPath
	var memberPaths []string
	if outFile == "" {
		if len(pos) < 2 {
			fmt.Fprintf(stderr, "error: -ar requires archive path and at least one .o member\n")
			return 1
		}
		outFile = pos[0]
		memberPaths = pos[1:]
	} else {
		memberPaths = pos
	}
	if len(memberPaths) == 0 {
		fmt.Fprintf(stderr, "error: -ar requires at least one .o member\n")
		return 1
	}
	var members []ar.Member
	for _, mp := range memberPaths {
		b, err := os.ReadFile(mp)
		if err != nil {
			fmt.Fprintf(stderr, "error: reading %s: %v\n", mp, err)
			return 1
		}
		if _, err := asmx64.Decode(b); err != nil {
			fmt.Fprintf(stderr, "error: %s is not a valid gocc object file: %v\n", mp, err)
			return 1
		}
		members = append(members, ar.Member{Name: filepath.Base(mp), Data: b})
	}
	raw, err := ar.Create(members)
	if err != nil {
		fmt.Fprintf(stderr, "error: create archive: %v\n", err)
		return 1
	}
	return writeOutput(outFile, raw, 0644, stdout, stderr)
}

func buildGoExecutable(gen codegen.GoCodegen, prog *parser.Program, asm, outputPath, targetOS, targetArch string, linkLibs []string, subsystem string, stderr io.Writer) int {
	absOut, err := filepath.Abs(outputPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: resolve output path: %v\n", err)
		return 1
	}
	tmpDir, err := os.MkdirTemp("", "gocc-go-*")
	if err != nil {
		fmt.Fprintf(stderr, "error: temp dir: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmpDir)

	bridge := codegen.GenerateGoBridgeWithImport(gen, prog, "main", linkLibs, gocrtImportPath)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte(bridge), 0644); err != nil {
		fmt.Fprintf(stderr, "error: write bridge: %v\n", err)
		return 1
	}
	if targetArch == "" {
		targetArch = runtime.GOARCH
	}
	asmFile := fmt.Sprintf("c_%s.s", targetArch)
	if err := os.WriteFile(filepath.Join(tmpDir, asmFile), []byte(asm), 0644); err != nil {
		fmt.Fprintf(stderr, "error: write asm: %v\n", err)
		return 1
	}

	goVer := strings.TrimPrefix(runtime.Version(), "go")
	if i := strings.IndexByte(goVer, ' '); i > 0 {
		goVer = goVer[:i]
	}
	if goVer == "" {
		goVer = "1.24"
	}
	var goMod strings.Builder
	fmt.Fprintf(&goMod, "module gocc_app\n\ngo %s\n", goVer)
	if strings.Contains(bridge, fmt.Sprintf("%q", gocrtImportPath)) {
		// Vendor the runtime into the temporary module so building does not
		// depend on the goc source tree being installed next to gocc.
		if err := writeGocrtSources(filepath.Join(tmpDir, "gocrt")); err != nil {
			fmt.Fprintf(stderr, "error: write gocrt runtime: %v\n", err)
			return 1
		}
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte(goMod.String()), 0644); err != nil {
		fmt.Fprintf(stderr, "error: write go.mod: %v\n", err)
		return 1
	}

	effOS := targetOS
	if effOS == "" {
		effOS = runtime.GOOS
	}
	buildArgs := []string{"build"}
	if effOS == "windows" && subsystem == "gui" {
		buildArgs = append(buildArgs, "-ldflags=-H=windowsgui")
	}
	buildArgs = append(buildArgs, "-o", absOut, ".")
	cmd := exec.Command("go", buildArgs...)
	cmd.Dir = tmpDir
	env := os.Environ()
	if effOS != runtime.GOOS || targetArch != runtime.GOARCH {
		env = append(env, "CGO_ENABLED=0", "GOOS="+effOS, "GOARCH="+targetArch)
	}
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(stderr, "error: go build failed:\n%s\n%v\n", string(out), err)
		return 1
	}
	fmt.Fprintf(stderr, "=> %s\n", outputPath)
	return 0
}

func findGocRoot() string {
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		starts = append(starts, filepath.Dir(file))
	}
	for _, s := range starts {
		dir := s
		for i := 0; i < 6; i++ {
			if st, err := os.Stat(filepath.Join(dir, "runtime", "gocrt", "gocrt.go")); err == nil && !st.IsDir() {
				if abs, err := filepath.Abs(dir); err == nil {
					return abs
				}
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return ""
}

// writeGocrtSources materializes the bundled gocrt runtime package into dir.
func writeGocrtSources(dir string) error {
	for name, content := range bundle.Gocrt {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			return err
		}
	}
	return nil
}

var embeddedIncludes struct {
	once sync.Once
	dir  string
}

// embeddedIncludeDir materializes the bundled standard headers once per
// process and returns the directory holding them.
func embeddedIncludeDir() string {
	embeddedIncludes.once.Do(func() {
		dir, err := os.MkdirTemp("", "gocc-include-*")
		if err != nil {
			return
		}
		for name, content := range bundle.Headers {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
				os.RemoveAll(dir)
				return
			}
		}
		embeddedIncludes.dir = dir
	})
	return embeddedIncludes.dir
}

// cleanupEmbeddedIncludes removes the materialized headers, if any.
func cleanupEmbeddedIncludes() {
	if embeddedIncludes.dir == "" {
		return
	}
	os.RemoveAll(embeddedIncludes.dir)
	embeddedIncludes.dir = ""
	embeddedIncludes.once = sync.Once{}
}

func exeSuffix() string {
	if os.PathSeparator == '\\' {
		return ".exe"
	}
	return ""
}

func findRuntimeFile(name string) string {
	var dirs []string
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, filepath.Join(wd, "runtime"), filepath.Join(wd, "..", "runtime"), filepath.Join(wd, "..", "..", "runtime"))
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		dirs = append(dirs, filepath.Join(d, "runtime"), filepath.Join(d, "..", "runtime"), filepath.Join(d, "..", "..", "runtime"))
	}
	if root := findGocRoot(); root != "" {
		dirs = append(dirs, filepath.Join(root, "runtime"))
	}
	for _, dir := range dirs {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func compileToNativeObject(path string, includes, defines []string, stderr io.Writer) (*asmx64.Object, error) {
	return compileToNativeObjectForOS(path, runtime.GOOS, includes, defines, stderr)
}

func compileToNativeObjectForOS(path, targetOS string, includes, defines []string, stderr io.Writer) (*asmx64.Object, error) {
	src, origins, err := readAndPreprocess(path, nil, includes, defines, false, stderr)
	if err != nil {
		return nil, err
	}
	decls, errs := compileSource(path, src, origins)
	if len(errs) > 0 {
		printErrors(stderr, errs)
		if hasHardErrors(errs) {
			return nil, fmt.Errorf("parse errors in %s", path)
		}
	}
	gen := codegen.NewNative()
	gen.TargetOS = targetOS
	asm := optimize.Assembly(gen.Generate(&parser.Program{Decls: decls}), optimize.ATT)
	return asmx64.Assemble(asm)
}

func compileWinCompatObject(path, targetOS string, includes, defines []string, existing map[string]int, stderr io.Writer) (*asmx64.Object, error) {
	src, origins, err := readAndPreprocess(path, nil, includes, defines, false, stderr)
	if err != nil {
		return nil, err
	}
	decls, errs := compileSource(path, src, origins)
	if len(errs) > 0 {
		printErrors(stderr, errs)
		if hasHardErrors(errs) {
			return nil, fmt.Errorf("parse errors in %s", path)
		}
	}
	filtered := make([]parser.Node, 0, len(decls))
	for _, d := range decls {
		if fd, ok := d.(*parser.FunctionDecl); ok && fd.Body != nil {
			if _, dup := existing[fd.Name]; dup {
				continue
			}
		}
		filtered = append(filtered, d)
	}
	gen := codegen.NewNative()
	gen.TargetOS = targetOS
	asm := optimize.Assembly(gen.Generate(&parser.Program{Decls: filtered}), optimize.ATT)
	return asmx64.Assemble(asm)
}

func readAndPreprocess(path string, stdin io.Reader, includes, defines []string, goCompat bool, stderr io.Writer) (string, []preprocessor.LineOrigin, error) {
	pp := preprocessor.New()
	wd, _ := os.Getwd()
	haveHeaders := false
	addInclude := func(dir string) {
		pp.AddIncludeDir(dir)
		if !haveHeaders {
			if st, err := os.Stat(filepath.Join(dir, "stdio.h")); err == nil && !st.IsDir() {
				haveHeaders = true
			}
		}
	}
	addInclude(wd)
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		addInclude(filepath.Join(dir, "include"))
		addInclude(filepath.Join(dir, "..", "include"))
		addInclude(filepath.Join(dir, "..", "..", "include"))
	}
	addInclude(filepath.Join(wd, "include"))
	addInclude(filepath.Join(wd, "..", "include"))
	if root := findGocRoot(); root != "" {
		addInclude(filepath.Join(root, "include"))
	}
	for _, d := range includes {
		addInclude(d)
	}
	// Fall back to the headers embedded in the binary so an installed gocc
	// does not need the goc source tree.
	if !haveHeaders {
		if dir := embeddedIncludeDir(); dir != "" {
			pp.AddIncludeDir(dir)
		}
	}
	for _, d := range defines {
		if parts := strings.SplitN(d, "=", 2); len(parts) == 2 {
			pp.AddDefine(parts[0], parts[1])
		} else {
			pp.AddDefine(d, "1")
		}
	}
	if goCompat {
		pp.AddDefine("__GOC_GO__", "1")
	} else {
		pp.AddDefine("__GOC_NATIVE__", "1")
	}
	if path == "-" {
		if stdin == nil {
			return "", nil, fmt.Errorf("stdin is nil")
		}
		b, err := io.ReadAll(stdin)
		if err != nil {
			return "", nil, err
		}
		out, err := pp.ProcessString(string(b), "<stdin>")
		for _, w := range pp.Warnings {
			fmt.Fprintf(stderr, "warning: %s\n", w)
		}
		return out, pp.LineOrigins(), err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".i" {
		b, err := os.ReadFile(path)
		return string(b), nil, err
	}
	out, err := pp.Process(path)
	for _, w := range pp.Warnings {
		fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	return out, pp.LineOrigins(), err
}

func compileSource(inputPath, src string, origins []preprocessor.LineOrigin) ([]parser.Node, []errorMsg) {
	lines := strings.Split(src, "\n")
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	for _, d := range prog.Decls {
		if fd, ok := d.(*parser.FunctionDecl); ok && fd.File == "" {
			fd.File = inputPath
		}
	}
	var errs []errorMsg

	addDiag := func(line, col int, msg string, warning bool) {
		file, oline := originOf(origins, inputPath, line)
		errs = append(errs, errorMsg{
			File:    file,
			Line:    oline,
			Col:     col,
			Message: msg,
			Source:  sourceLineFor(file, oline, lines, line),
			Warning: warning,
		})
	}
	for _, e := range l.Errors() {
		line, col, msg := parseError(e)
		addDiag(line, col, msg, false)
	}
	for _, e := range p.Errors() {
		line, col, msg := parseError(e)
		addDiag(line, col, msg, false)
	}
	for _, d := range sema.Check(prog) {
		addDiag(d.Pos.Line, d.Pos.Col, d.Message, d.Severity == sema.Warning)
	}
	// Diagnostics above use the preprocessed coordinates; codegen (and debug
	// info) should see original source coordinates.
	remapPositions(prog.Decls, origins, inputPath)
	return prog.Decls, errs
}

// originOf maps a line of preprocessed source back to the file and line it
// came from, using the preprocessor line map.
func originOf(origins []preprocessor.LineOrigin, inputPath string, line int) (string, int) {
	if line >= 1 && line <= len(origins) {
		if o := origins[line-1]; o.File != "" {
			return o.File, o.Line
		}
	}
	return inputPath, line
}

// sourceLineFor returns the source text for a diagnostic. It prefers the
// original file so errors inside #included headers show the right text.
func sourceLineFor(file string, line int, fallback []string, fallbackLine int) string {
	if data, err := os.ReadFile(file); err == nil {
		lines := strings.Split(string(data), "\n")
		if line >= 1 && line <= len(lines) {
			return strings.TrimRight(lines[line-1], "\r")
		}
	}
	return sourceLine(fallback, fallbackLine)
}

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

func sourceLine(lines []string, n int) string {
	if n >= 1 && n <= len(lines) {
		return lines[n-1]
	}
	return ""
}
