package pewrite

import (
	"bytes"
	"debug/dwarf"
	"debug/pe"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"goc/internal/asmx64"
)

func TestLinkValidPEHeadersAndDeterminism(t *testing.T) {
	src := `
	.text
main:
	subq $40, %rsp
	movq g_ptr(%rip), %rcx
	call puts
	movl g_ret(%rip), %eax
	addq $40, %rsp
	ret
	.data
	.align 8
g_ptr:
	.quad .LC1
g_ret:
	.long 0
	.comm bss_b, 8, 8
	.comm bss_a, 8, 8
	.section .rodata
.LC1:
	.string "pewrite ok"
`
	obj, err := asmx64.Assemble(src)
	if err != nil {
		t.Fatal(err)
	}
	exe1, err := Link(obj, false)
	if err != nil {
		t.Fatalf("Link failed: %v", err)
	}
	exe2, err := Link(obj, false)
	if err != nil {
		t.Fatalf("Link #2 failed: %v", err)
	}
	if !bytes.Equal(exe1, exe2) {
		t.Fatal("PE output is non-deterministic across identical links")
	}
	if len(exe1) < 0x400 || exe1[0] != 'M' || exe1[1] != 'Z' {
		t.Fatal("invalid DOS header")
	}
	peOff := binary.LittleEndian.Uint32(exe1[0x3c:])
	if string(exe1[peOff:peOff+4]) != "PE\x00\x00" {
		t.Fatal("missing PE signature")
	}
	machine := binary.LittleEndian.Uint16(exe1[peOff+4:])
	if machine != 0x8664 {
		t.Fatalf("expected AMD64 machine 0x8664, got 0x%x", machine)
	}
	numSects := binary.LittleEndian.Uint16(exe1[peOff+6:])
	if numSects != 4 {
		t.Fatalf("expected 4 sections (.text/.rdata/.data/.bss), got %d", numSects)
	}
	optOff := peOff + 24
	sub := binary.LittleEndian.Uint16(exe1[optOff+68:])
	if sub != 3 {
		t.Fatalf("expected console subsystem 3, got %d", sub)
	}

	guiExe, err := Link(obj, true)
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(guiExe[optOff+68:]) != 2 {
		t.Fatal("expected GUI subsystem 2")
	}

	if runtime.GOOS == "windows" {
		p := filepath.Join(t.TempDir(), "pe_test.exe")
		if err := os.WriteFile(p, exe1, 0755); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(p).CombinedOutput()
		if err != nil {
			t.Fatalf("linked PE failed: %v\n%s", err, out)
		}
		if strings.TrimSpace(string(out)) != "pewrite ok" {
			t.Fatalf("unexpected PE stdout: %q", string(out))
		}
	}
}

func TestLinkErrorsOnMissingMainAndUndefinedSymbol(t *testing.T) {
	objNoMain, err := asmx64.Assemble("helper:\n\tret\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Link(objNoMain, false); err == nil {
		t.Fatal("expected error when main is missing")
	}

	objUndef, err := asmx64.Assemble("main:\n\tcall definitely_does_not_exist_xyz\n\tret\n")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Link(objUndef, false)
	if err == nil || !strings.Contains(err.Error(), "definitely_does_not_exist_xyz") {
		t.Fatalf("expected undefined symbol error, got: %v", err)
	}
}

func TestLinkDebugSections(t *testing.T) {
	src := ".file 1 \"dbg.c\"\n" +
		"\t.text\n" +
		"\t.globl main\n" +
		"main:\n" +
		"\t.loc 1 2\n" +
		"\t.gocfunc main, 2\n" +
		"\tmovq $0, %rax\n" +
		"\t.loc 1 3\n" +
		"\taddq $1, %rax\n" +
		"\tret\n"
	obj, err := asmx64.Assemble(src)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := LinkWithOptions(obj, Options{Debug: true, CompDir: "C:/work"})
	if err != nil {
		t.Fatal(err)
	}

	// The COFF string table follows the (empty) symbol table.
	peOff := int(binary.LittleEndian.Uint32(exe[0x3c:]))
	symPtr := int(binary.LittleEndian.Uint32(exe[peOff+12:]))
	nsyms := int(binary.LittleEndian.Uint32(exe[peOff+16:]))
	strTab := exe[symPtr+nsyms*18:]
	if len(strTab) < 4 {
		t.Fatal("missing COFF string table")
	}
	strLen := int(binary.LittleEndian.Uint32(strTab))
	if strLen > len(strTab) {
		t.Fatalf("string table length %d exceeds file data %d", strLen, len(strTab))
	}
	strData := strTab[4:strLen]
	resolve := func(n string) string {
		if strings.HasPrefix(n, "/") {
			off, _ := strconv.Atoi(n[1:])
			if off < len(strData) {
				rest := strData[off:]
				if i := bytes.IndexByte(rest, 0); i >= 0 {
					return string(rest[:i])
				}
			}
		}
		return n
	}

	f, err := pe.NewFile(bytes.NewReader(exe))
	if err != nil {
		t.Fatalf("parse PE: %v", err)
	}
	secs := map[string][]byte{}
	for _, s := range f.Sections {
		data, err := io.ReadAll(io.LimitReader(s.Open(), int64(s.VirtualSize)))
		if err != nil {
			t.Fatal(err)
		}
		secs[resolve(s.Name)] = data
	}
	for _, want := range []string{".debug_abbrev", ".debug_info", ".debug_line"} {
		if len(secs[want]) == 0 {
			t.Fatalf("missing %s section (have %d sections)", want, len(secs))
		}
	}

	d, err := dwarf.New(secs[".debug_abbrev"], nil, nil, secs[".debug_info"], secs[".debug_line"], nil, nil, nil)
	if err != nil {
		t.Fatalf("parse DWARF: %v", err)
	}
	r := d.Reader()
	e, err := r.Next()
	if err != nil || e == nil {
		t.Fatalf("compile unit: entry=%v err=%v", e, err)
	}
	if e.Tag != dwarf.TagCompileUnit {
		t.Fatalf("first DIE tag = %v, want compile unit", e.Tag)
	}
	if name, _ := e.Val(dwarf.AttrName).(string); !strings.Contains(name, "dbg.c") {
		t.Errorf("CU name = %q, want it to contain dbg.c", name)
	}
	lr, err := d.LineReader(e)
	if err != nil || lr == nil {
		t.Fatalf("line reader: %v", err)
	}
	var le dwarf.LineEntry
	if err := lr.Next(&le); err != nil {
		t.Fatalf("line entry: %v", err)
	}
	if le.Line != 2 {
		t.Errorf("first line entry = %d, want 2", le.Line)
	}
}
