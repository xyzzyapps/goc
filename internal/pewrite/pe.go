// Package pewrite links an assembled x86-64 Object into a standalone Windows
// PE32+ (amd64) executable without requiring an external linker.
package pewrite

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"

	"goc/internal/asmx64"
	"goc/internal/dwarf"
)

// Options configures PE32+ linking.
type Options struct {
	GUI          bool              // true => WINDOWS_GUI (2), false => WINDOWS_CUI (3)
	ExtraImports map[string]string // optional symbol -> DLL overrides
	AllowUnknown bool              // if true, map unknown symbols to FallbackDLL instead of erroring
	FallbackDLL  string            // DLL used when AllowUnknown is true
	Debug        bool              // emit DWARF debug sections
	CompDir      string            // compilation directory recorded in DWARF
}

var dllOf = map[string]string{
	// kernel32.dll
	"ExitProcess":               "kernel32.dll",
	"GetStdHandle":              "kernel32.dll",
	"WriteFile":                 "kernel32.dll",
	"ReadFile":                  "kernel32.dll",
	"CreateFileA":               "kernel32.dll",
	"CloseHandle":               "kernel32.dll",
	"GetModuleHandleA":          "kernel32.dll",
	"GetCommandLineA":           "kernel32.dll",
	"Sleep":                     "kernel32.dll",
	"QueryPerformanceCounter":   "kernel32.dll",
	"QueryPerformanceFrequency": "kernel32.dll",
	"GetTickCount":              "kernel32.dll",
	"GetTickCount64":            "kernel32.dll",
	"HeapAlloc":                 "kernel32.dll",
	"HeapReAlloc":               "kernel32.dll",
	"HeapFree":                  "kernel32.dll",
	"GetProcessHeap":            "kernel32.dll",
	"VirtualAlloc":              "kernel32.dll",
	"VirtualFree":               "kernel32.dll",
	"GetLastError":              "kernel32.dll",
	"RtlZeroMemory":             "kernel32.dll",
	"LoadLibraryA":              "kernel32.dll",
	"GetProcAddress":            "kernel32.dll",

	// user32.dll
	"RegisterClassExA": "user32.dll",
	"CreateWindowExA":  "user32.dll",
	"ShowWindow":       "user32.dll",
	"UpdateWindow":     "user32.dll",
	"PeekMessageA":     "user32.dll",
	"GetMessageA":      "user32.dll",
	"TranslateMessage": "user32.dll",
	"DispatchMessageA": "user32.dll",
	"DefWindowProcA":   "user32.dll",
	"PostQuitMessage":  "user32.dll",
	"GetAsyncKeyState": "user32.dll",
	"GetDC":            "user32.dll",
	"ReleaseDC":        "user32.dll",
	"GetClientRect":    "user32.dll",
	"DestroyWindow":    "user32.dll",
	"UnregisterClassA": "user32.dll",
	"PostMessageA":     "user32.dll",
	"SendMessageA":     "user32.dll",
	"SetWindowTextA":   "user32.dll",
	"LoadCursorA":      "user32.dll",
	"MessageBoxA":      "user32.dll",

	// gdi32.dll
	"StretchDIBits":          "gdi32.dll",
	"GetStockObject":         "gdi32.dll",
	"SelectObject":           "gdi32.dll",
	"DeleteObject":           "gdi32.dll",
	"CreateCompatibleDC":     "gdi32.dll",
	"CreateCompatibleBitmap": "gdi32.dll",
	"CreateDIBSection":       "gdi32.dll",
	"GetPixel":               "gdi32.dll",
	"SetPixel":               "gdi32.dll",
	"DeleteDC":               "gdi32.dll",
	"BitBlt":             "gdi32.dll",
	"SetDIBitsToDevice":  "gdi32.dll",

	// msvcrt.dll (standard C library available on all Windows versions)
	"printf":     "msvcrt.dll",
	"fprintf":    "msvcrt.dll",
	"sprintf":     "msvcrt.dll",
	"_snprintf":   "msvcrt.dll",
	"_vsnprintf":  "msvcrt.dll",
	"_scprintf":   "msvcrt.dll",
	"_vscprintf":  "msvcrt.dll",
	"vprintf":     "msvcrt.dll",
	"vfprintf":    "msvcrt.dll",
	"vsprintf":    "msvcrt.dll",
	"sscanf":     "msvcrt.dll",
	"fscanf":     "msvcrt.dll",
	"scanf":      "msvcrt.dll",
	"wcslen":     "msvcrt.dll",
	"wcscmp":     "msvcrt.dll",
	"wcscpy":     "msvcrt.dll",
	"wcsncpy":    "msvcrt.dll",
	"wcscat":     "msvcrt.dll",
	"wprintf":    "msvcrt.dll",
	"swprintf":   "msvcrt.dll",
	"puts":       "msvcrt.dll",
	"putchar":    "msvcrt.dll",
	"getchar":    "msvcrt.dll",
	"fputc":       "msvcrt.dll",
	"fgetc":       "msvcrt.dll",
	"putc":        "msvcrt.dll",
	"getc":        "msvcrt.dll",
	"fputs":      "msvcrt.dll",
	"fgets":      "msvcrt.dll",
	"fopen":      "msvcrt.dll",
	"fclose":     "msvcrt.dll",
	"fread":      "msvcrt.dll",
	"fwrite":     "msvcrt.dll",
	"fseek":      "msvcrt.dll",
	"ftell":      "msvcrt.dll",
	"fflush":     "msvcrt.dll",
	"rewind":     "msvcrt.dll",
	"feof":       "msvcrt.dll",
	"ferror":     "msvcrt.dll",
	"clearerr":   "msvcrt.dll",
	"perror":     "msvcrt.dll",
	"remove":     "msvcrt.dll",
	"rename":     "msvcrt.dll",
	"ungetc":     "msvcrt.dll",
	"malloc":     "msvcrt.dll",
	"calloc":     "msvcrt.dll",
	"realloc":    "msvcrt.dll",
	"free":       "msvcrt.dll",
	"memcpy":     "msvcrt.dll",
	"memmove":    "msvcrt.dll",
	"memset":     "msvcrt.dll",
	"memcmp":     "msvcrt.dll",
	"memchr":     "msvcrt.dll",
	"strlen":     "msvcrt.dll",
	"strcpy":     "msvcrt.dll",
	"strncpy":    "msvcrt.dll",
	"strcat":     "msvcrt.dll",
	"strncat":    "msvcrt.dll",
	"strcmp":     "msvcrt.dll",
	"strncmp":    "msvcrt.dll",
	"strchr":     "msvcrt.dll",
	"strrchr":    "msvcrt.dll",
	"strstr":     "msvcrt.dll",
	"strtok":     "msvcrt.dll",
	"strspn":     "msvcrt.dll",
	"strcspn":    "msvcrt.dll",
	"strpbrk":    "msvcrt.dll",
	"strerror":   "msvcrt.dll",
	"_strdup":    "msvcrt.dll",
	"atoi":       "msvcrt.dll",
	"atol":       "msvcrt.dll",
	"_atoi64":    "msvcrt.dll",
	"atof":       "msvcrt.dll",
	"strtol":     "msvcrt.dll",
	"strtoul":    "msvcrt.dll",
	"_strtoi64":  "msvcrt.dll",
	"_strtoui64": "msvcrt.dll",
	"strtod":     "msvcrt.dll",
	"abs":        "msvcrt.dll",
	"labs":       "msvcrt.dll",
	"rand":       "msvcrt.dll",
	"srand":      "msvcrt.dll",
	"exit":       "msvcrt.dll",
	"abort":      "msvcrt.dll",
	"getenv":     "msvcrt.dll",
	"system":     "msvcrt.dll",
	"qsort":      "msvcrt.dll",
	"bsearch":    "msvcrt.dll",
	"time":       "msvcrt.dll",
	"clock":      "msvcrt.dll",
	"localtime":  "msvcrt.dll",
	"gmtime":     "msvcrt.dll",
	"mktime":     "msvcrt.dll",
	"asctime":    "msvcrt.dll",
	"ctime":      "msvcrt.dll",
	"difftime":   "msvcrt.dll",
	"sqrt":       "msvcrt.dll",
	"sin":        "msvcrt.dll",
	"cos":        "msvcrt.dll",
	"tan":        "msvcrt.dll",
	"asin":       "msvcrt.dll",
	"acos":       "msvcrt.dll",
	"atan":       "msvcrt.dll",
	"atan2":      "msvcrt.dll",
	"exp":        "msvcrt.dll",
	"log":        "msvcrt.dll",
	"log10":      "msvcrt.dll",
	"pow":        "msvcrt.dll",
	"floor":      "msvcrt.dll",
	"ceil":       "msvcrt.dll",
	"fabs":       "msvcrt.dll",
	"fmod":       "msvcrt.dll",
	"sinh":       "msvcrt.dll",
	"cosh":       "msvcrt.dll",
	"tanh":       "msvcrt.dll",
	"ldexp":      "msvcrt.dll",
	"frexp":      "msvcrt.dll",
	"isalpha":    "msvcrt.dll",
	"isdigit":    "msvcrt.dll",
	"isspace":    "msvcrt.dll",
	"isalnum":    "msvcrt.dll",
	"isupper":    "msvcrt.dll",
	"islower":    "msvcrt.dll",
	"isxdigit":   "msvcrt.dll",
	"isprint":    "msvcrt.dll",
	"isgraph":    "msvcrt.dll",
	"iscntrl":    "msvcrt.dll",
	"ispunct":    "msvcrt.dll",
	"toupper":    "msvcrt.dll",
	"tolower":    "msvcrt.dll",
	"_errno":     "msvcrt.dll",
	"__iob_func": "msvcrt.dll",

	// Optional external raylib DLL (when not using bundled miniray.c)
	"InitWindow":        "libraylib.dll",
	"CloseWindow":       "libraylib.dll",
	"WindowShouldClose": "libraylib.dll",
	"SetTargetFPS":      "libraylib.dll",
	"BeginDrawing":      "libraylib.dll",
	"EndDrawing":        "libraylib.dll",
	"ClearBackground":   "libraylib.dll",
	"DrawRectangle":     "libraylib.dll",
	"DrawCircle":        "libraylib.dll",
	"DrawText":          "libraylib.dll",
	"IsKeyDown":         "libraylib.dll",
}

// KnownImportDLL returns the default Windows DLL for a symbol, or "" if unknown.
func KnownImportDLL(sym string) string {
	return dllOf[sym]
}

const (
	imageBase uint64 = 0x140000000
	sectAlign uint32 = 0x1000
	fileAlign uint32 = 0x200
)

// Link links obj into a PE32+ executable with default import resolution.
func Link(obj *asmx64.Object, gui bool) ([]byte, error) {
	return LinkWithOptions(obj, Options{GUI: gui})
}

// LinkWithOptions links obj into a PE32+ executable using the provided Options.
func LinkWithOptions(obj *asmx64.Object, opts Options) ([]byte, error) {
	if obj == nil {
		return nil, fmt.Errorf("nil object")
	}
	mainOff, ok := obj.Labels["main"]
	if !ok {
		return nil, fmt.Errorf("undefined entry point: main")
	}

	// Entry stub:
	// On PE64 entry, RSP is 16n+8. Subtracting 40 (32 shadow + 8 align) aligns
	// RSP to 16 bytes before calling constructors and main(), then passes main()'s
	// return code in ECX to ExitProcess.
	stub := []byte{0x48, 0x83, 0xEC, 0x28} // sub rsp, 40
	type ctorSite struct {
		off int
		sym string
	}
	var ctorSites []ctorSite
	for _, c := range obj.Ctors {
		if _, exists := obj.Labels[c]; exists {
			ctorSites = append(ctorSites, ctorSite{off: len(stub), sym: c})
			stub = append(stub, 0xE8, 0, 0, 0, 0) // call ctor
		}
	}
	stub = append(stub,
		0x48, 0x31, 0xC9, // xor rcx, rcx
		0x48, 0x31, 0xD2, // xor rdx, rdx
		0x4D, 0x31, 0xC0, // xor r8, r8
		0x4D, 0x31, 0xC9, // xor r9, r9
	)
	callMain := len(stub)
	stub = append(stub, 0xE8, 0, 0, 0, 0) // call main
	stub = append(stub, 0x89, 0xC1)       // mov ecx, eax
	callExit := len(stub)
	stub = append(stub, 0xE8, 0, 0, 0, 0) // call ExitProcess

	// Collect all unresolved symbols + mandatory ExitProcess.
	undef := make([]string, 0, len(obj.Undef)+1)
	seenUndef := map[string]bool{}
	for _, u := range obj.Undef {
		if !seenUndef[u] {
			seenUndef[u] = true
			undef = append(undef, u)
		}
	}
	if !seenUndef["ExitProcess"] {
		undef = append(undef, "ExitProcess")
		seenUndef["ExitProcess"] = true
	}

	// Resolve every external symbol to its DLL. Fail cleanly on unknown symbols.
	byDLL := map[string][]string{}
	var dllOrder []string
	var missing []string
	for _, u := range undef {
		var dll string
		if opts.ExtraImports != nil {
			dll = opts.ExtraImports[u]
		}
		if dll == "" {
			dll = dllOf[u]
		}
		if dll == "" {
			if opts.AllowUnknown && opts.FallbackDLL != "" {
				dll = opts.FallbackDLL
			} else {
				missing = append(missing, u)
				continue
			}
		}
		if _, exists := byDLL[dll]; !exists {
			dllOrder = append(dllOrder, dll)
		}
		byDLL[dll] = append(byDLL[dll], u)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("undefined symbol(s): %s", strings.Join(missing, ", "))
	}

	// Assemble .text = stub + userText + aligned import thunks (jmp qword ptr [rip+disp32])
	stubLen := len(stub)
	fullText := make([]byte, 0, stubLen+len(obj.Text)+len(undef)*16+16)
	fullText = append(fullText, stub...)
	fullText = append(fullText, obj.Text...)
	for len(fullText)%16 != 0 {
		fullText = append(fullText, 0x90)
	}
	thunkOf := map[string]int{}
	for _, u := range undef {
		thunkOf[u] = len(fullText)
		fullText = append(fullText, 0xFF, 0x25, 0, 0, 0, 0)
		for len(fullText)%16 != 0 {
			fullText = append(fullText, 0x90)
		}
	}

	// Patch constructor calls and `call main` in entry stub.
	for _, cs := range ctorSites {
		if err := patchPC32(fullText, cs.off+1, (stubLen+obj.Labels[cs.sym])-(cs.off+5)); err != nil {
			return nil, err
		}
	}
	if err := patchPC32(fullText, callMain+1, (stubLen+mainOff)-(callMain+5)); err != nil {
		return nil, err
	}

	// Layout .rdata:
	//   [0 .. len(obj.Rdata))  user rodata
	//   aligned 8:             ALL IAT tables contiguously (so DataDir[12] covers ONLY IATs)
	//   aligned 8:             ALL ILT tables
	//   aligned 8:             Import Directory Descriptors (20 * (N+1) bytes)
	//   Hint/Name entries & DLL name strings
	rb := append([]byte(nil), obj.Rdata...)
	for len(rb)%8 != 0 {
		rb = append(rb, 0)
	}

	iatStart := len(rb)
	iatOff := map[string]int{}
	slotOf := map[string]int{}
	for _, d := range dllOrder {
		iatOff[d] = len(rb)
		for _, u := range byDLL[d] {
			slotOf[u] = len(rb)
			rb = append(rb, make([]byte, 8)...)
		}
		rb = append(rb, make([]byte, 8)...) // null terminator
	}
	iatEnd := len(rb)

	iltOff := map[string]int{}
	for _, d := range dllOrder {
		iltOff[d] = len(rb)
		for range byDLL[d] {
			rb = append(rb, make([]byte, 8)...)
		}
		rb = append(rb, make([]byte, 8)...) // null terminator
	}

	impDirOff := len(rb)
	impDirSize := 20 * (len(dllOrder) + 1)
	rb = append(rb, make([]byte, impDirSize)...)

	putStr := func(s string) int {
		off := len(rb)
		rb = append(rb, s...)
		rb = append(rb, 0)
		return off
	}
	putHintName := func(s string) int {
		if len(rb)%2 != 0 {
			rb = append(rb, 0)
		}
		off := len(rb)
		rb = append(rb, 0, 0) // hint
		rb = append(rb, s...)
		rb = append(rb, 0)
		if len(rb)%2 != 0 {
			rb = append(rb, 0)
		}
		return off
	}

	nameOff := map[string]int{}
	for _, u := range undef {
		nameOff[u] = putHintName(u)
	}
	dllNameOff := map[string]int{}
	for _, d := range dllOrder {
		dllNameOff[d] = putStr(d)
	}

	// Layout .data (mutable initialized globals)
	hasData := len(obj.Data) > 0
	var db []byte
	if hasData {
		db = append([]byte(nil), obj.Data...)
	}

	// Layout .bss deterministically (sorted symbol names)
	bssSize := 0
	bssOff := map[string]int{}
	for _, n := range obj.SortedBssNames() {
		sz := obj.Bss[n]
		for bssSize%8 != 0 {
			bssSize++
		}
		bssOff[n] = bssSize
		bssSize += sz
	}
	if bssSize < 8 {
		bssSize = 8
	}

	// Compute section RVAs and raw sizes
	type sectSpec struct {
		name  string
		vsz   uint32
		va    uint32
		rawsz uint32
		rawp  uint32
		chars uint32
		bytes []byte
	}
	sizeOfHeaders := align(0x400, fileAlign)
	var sects []sectSpec
	curVA := sectAlign
	curRaw := sizeOfHeaders

	textRVA := curVA
	textRaw := align(uint32(len(fullText)), fileAlign)
	sects = append(sects, sectSpec{
		name: ".text", vsz: uint32(len(fullText)), va: textRVA,
		rawsz: textRaw, rawp: curRaw, chars: 0x60000020, bytes: fullText,
	})
	curVA = align(curVA+uint32(len(fullText)), sectAlign)
	curRaw += textRaw

	rdataRVA := curVA
	rdataRaw := align(uint32(len(rb)), fileAlign)
	sects = append(sects, sectSpec{
		name: ".rdata", vsz: uint32(len(rb)), va: rdataRVA,
		rawsz: rdataRaw, rawp: curRaw, chars: 0x40000040, bytes: rb,
	})
	curVA = align(curVA+uint32(len(rb)), sectAlign)
	curRaw += rdataRaw

	var dataRVA, dataRaw uint32
	if hasData {
		dataRVA = curVA
		dataRaw = align(uint32(len(db)), fileAlign)
		sects = append(sects, sectSpec{
			name: ".data", vsz: uint32(len(db)), va: dataRVA,
			rawsz: dataRaw, rawp: curRaw, chars: 0xC0000040, bytes: db,
		})
		curVA = align(curVA+uint32(len(db)), sectAlign)
		curRaw += dataRaw
	}

	bssRVA := curVA
	sects = append(sects, sectSpec{
		name: ".bss", vsz: uint32(bssSize), va: bssRVA,
		rawsz: 0, rawp: 0, chars: 0xC0000080,
	})
	curVA = align(curVA+uint32(bssSize), sectAlign)

	// Optional DWARF debug sections. PE section names are limited to 8 bytes,
	// so long names live in a COFF string table and are referenced as "/off".
	var strTab []byte
	debugRaw := uint32(0)
	if opts.Debug {
		strTab = make([]byte, 4) // total length, patched below
		addName := func(name string) string {
			off := len(strTab)
			strTab = append(strTab, name...)
			strTab = append(strTab, 0)
			return fmt.Sprintf("/%d", off)
		}
		sections := dwarf.FromObject(obj, imageBase+uint64(textRVA)+uint64(stubLen), "gocc", opts.CompDir)
		for _, name := range []string{".debug_abbrev", ".debug_info", ".debug_line"} {
			data, ok := sections[name]
			if !ok {
				continue
			}
			raw := align(uint32(len(data)), fileAlign)
			sects = append(sects, sectSpec{
				name: addName(name), vsz: uint32(len(data)), va: curVA,
				rawsz: raw, rawp: curRaw, chars: 0x42000040, bytes: data,
			})
			curVA = align(curVA+uint32(len(data)), sectAlign)
			curRaw += raw
			debugRaw += raw
		}
		binary.LittleEndian.PutUint32(strTab, uint32(len(strTab)))
	}
	sizeOfImage := align(curVA, sectAlign)

	// Helper: resolve any symbol to its RVA.
	resolveRVA := func(sym string) (uint64, bool) {
		if o, ok := obj.Labels[sym]; ok {
			return uint64(textRVA) + uint64(stubLen+o), true
		}
		if o, ok := obj.RdataOff[sym]; ok {
			return uint64(rdataRVA) + uint64(o), true
		}
		if hasData {
			if o, ok := obj.DataOff[sym]; ok {
				return uint64(dataRVA) + uint64(o), true
			}
		}
		if o, ok := bssOff[sym]; ok {
			return uint64(bssRVA) + uint64(o), true
		}
		if th, ok := thunkOf[sym]; ok {
			return uint64(textRVA) + uint64(th), true
		}
		return 0, false
	}

	// Fill ILT and IAT entries with RVAs of Hint/Name structs
	for _, d := range dllOrder {
		ilt := iltOff[d]
		iat := iatOff[d]
		for i, u := range byDLL[d] {
			hn := uint64(rdataRVA) + uint64(nameOff[u])
			binary.LittleEndian.PutUint64(rb[ilt+i*8:], hn)
			binary.LittleEndian.PutUint64(rb[iat+i*8:], hn)
		}
	}
	// Fill Import Descriptors
	for i, d := range dllOrder {
		off := impDirOff + i*20
		binary.LittleEndian.PutUint32(rb[off+0:], rdataRVA+uint32(iltOff[d]))
		binary.LittleEndian.PutUint32(rb[off+12:], rdataRVA+uint32(dllNameOff[d]))
		binary.LittleEndian.PutUint32(rb[off+16:], rdataRVA+uint32(iatOff[d]))
	}

	// Patch .text relocations
	for _, rel := range obj.Relocs {
		off := stubLen + rel.Off
		tgtRVA, ok := resolveRVA(rel.Sym)
		if !ok {
			return nil, fmt.Errorf("unresolved relocation symbol: %s", rel.Sym)
		}
		nextRVA := int64(textRVA) + int64(off) + 4
		if err := patchPC32(fullText, off, int(int64(tgtRVA)-nextRVA)); err != nil {
			return nil, fmt.Errorf("reloc %s: %w", rel.Sym, err)
		}
	}

	// Patch .data ABS64 relocations (imageBase + targetRVA)
	if hasData {
		for _, rel := range obj.DataRelocs {
			tgtRVA, ok := resolveRVA(rel.Sym)
			if !ok {
				return nil, fmt.Errorf("unresolved data relocation symbol: %s", rel.Sym)
			}
			if rel.Off < 0 || rel.Off+8 > len(db) {
				return nil, fmt.Errorf("data reloc out of bounds for %s", rel.Sym)
			}
			binary.LittleEndian.PutUint64(db[rel.Off:rel.Off+8], imageBase+tgtRVA)
		}
	}

	// Patch import thunks `jmp qword ptr [rip+disp32]` -> IAT slot
	for _, u := range undef {
		th := thunkOf[u]
		iat := slotOf[u]
		tgt := int64(rdataRVA) + int64(iat)
		next := int64(textRVA) + int64(th) + 6
		if err := patchPC32(fullText, th+2, int(tgt-next)); err != nil {
			return nil, fmt.Errorf("thunk %s: %w", u, err)
		}
	}

	// Patch stub `call ExitProcess` -> thunk
	if err := patchPC32(fullText, callExit+1, thunkOf["ExitProcess"]-(callExit+5)); err != nil {
		return nil, err
	}

	// Serialize PE32+ image
	var buf bytes.Buffer
	dos := make([]byte, 0x80)
	dos[0] = 'M'
	dos[1] = 'Z'
	binary.LittleEndian.PutUint32(dos[0x3c:], 0x80)
	buf.Write(dos)

	buf.Write([]byte{'P', 'E', 0, 0})
	coff := make([]byte, 20)
	binary.LittleEndian.PutUint16(coff[0:], 0x8664) // IMAGE_FILE_MACHINE_AMD64
	binary.LittleEndian.PutUint16(coff[2:], uint16(len(sects)))
	binary.LittleEndian.PutUint16(coff[16:], 0xF0)   // SizeOfOptionalHeader
	binary.LittleEndian.PutUint16(coff[18:], 0x0023) // RELOCS_STRIPPED | EXECUTABLE_IMAGE | LARGE_ADDRESS_AWARE
	if len(strTab) > 0 {
		// The COFF string table follows the (empty) symbol table.
		strOff := uint32(sizeOfHeaders)
		for _, s := range sects {
			strOff += s.rawsz
		}
		binary.LittleEndian.PutUint32(coff[8:], strOff) // PointerToSymbolTable
		binary.LittleEndian.PutUint32(coff[12:], 0)     // NumberOfSymbols
	}
	buf.Write(coff)

	opt := make([]byte, 0xF0)
	binary.LittleEndian.PutUint16(opt[0:], 0x20B) // PE32+
	binary.LittleEndian.PutUint32(opt[4:], textRaw)
	binary.LittleEndian.PutUint32(opt[8:], rdataRaw+dataRaw+debugRaw)
	binary.LittleEndian.PutUint32(opt[12:], uint32(bssSize))
	binary.LittleEndian.PutUint32(opt[16:], textRVA) // AddressOfEntryPoint
	binary.LittleEndian.PutUint32(opt[20:], textRVA) // BaseOfCode
	binary.LittleEndian.PutUint64(opt[24:], imageBase)
	binary.LittleEndian.PutUint32(opt[32:], sectAlign)
	binary.LittleEndian.PutUint32(opt[36:], fileAlign)
	binary.LittleEndian.PutUint16(opt[40:], 6) // MajorOperatingSystemVersion
	binary.LittleEndian.PutUint16(opt[48:], 6) // MajorSubsystemVersion
	binary.LittleEndian.PutUint32(opt[56:], sizeOfImage)
	binary.LittleEndian.PutUint32(opt[60:], sizeOfHeaders)
	sub := uint16(3) // IMAGE_SUBSYSTEM_WINDOWS_CUI
	if opts.GUI {
		sub = 2 // IMAGE_SUBSYSTEM_WINDOWS_GUI
	}
	binary.LittleEndian.PutUint16(opt[68:], sub)
	binary.LittleEndian.PutUint16(opt[70:], 0x0100) // NX_COMPAT
	binary.LittleEndian.PutUint64(opt[72:], 0x100000)
	binary.LittleEndian.PutUint64(opt[80:], 0x1000)
	binary.LittleEndian.PutUint64(opt[88:], 0x100000)
	binary.LittleEndian.PutUint64(opt[96:], 0x1000)
	binary.LittleEndian.PutUint32(opt[108:], 16) // NumberOfRvaAndSizes
	// DataDirectory[1]: Import Table
	binary.LittleEndian.PutUint32(opt[112+1*8:], rdataRVA+uint32(impDirOff))
	binary.LittleEndian.PutUint32(opt[112+1*8+4:], uint32(impDirSize))
	// DataDirectory[12]: IAT (strictly contiguous IAT block)
	if iatEnd > iatStart {
		binary.LittleEndian.PutUint32(opt[112+12*8:], rdataRVA+uint32(iatStart))
		binary.LittleEndian.PutUint32(opt[112+12*8+4:], uint32(iatEnd-iatStart))
	}
	buf.Write(opt)

	for _, s := range sects {
		sh := make([]byte, 40)
		copy(sh, s.name)
		binary.LittleEndian.PutUint32(sh[8:], s.vsz)
		binary.LittleEndian.PutUint32(sh[12:], s.va)
		binary.LittleEndian.PutUint32(sh[16:], s.rawsz)
		binary.LittleEndian.PutUint32(sh[20:], s.rawp)
		binary.LittleEndian.PutUint32(sh[36:], s.chars)
		buf.Write(sh)
	}

	for buf.Len() < int(sizeOfHeaders) {
		buf.WriteByte(0)
	}
	for _, s := range sects {
		if s.rawsz == 0 {
			continue
		}
		buf.Write(s.bytes)
		for buf.Len()%int(fileAlign) != 0 {
			buf.WriteByte(0)
		}
	}
	if len(strTab) > 0 {
		buf.Write(strTab)
	}
	return buf.Bytes(), nil
}

func patchPC32(b []byte, off, delta int) error {
	if off < 0 || off+4 > len(b) {
		return fmt.Errorf("patch offset %d out of bounds (len=%d)", off, len(b))
	}
	if int64(delta) < -0x80000000 || int64(delta) > 0x7fffffff {
		return fmt.Errorf("PC32 delta %d overflows int32", delta)
	}
	u := uint32(int32(delta))
	b[off] = byte(u)
	b[off+1] = byte(u >> 8)
	b[off+2] = byte(u >> 16)
	b[off+3] = byte(u >> 24)
	return nil
}

func align(n, a uint32) uint32 {
	if n == 0 {
		return a
	}
	return (n + a - 1) / a * a
}
