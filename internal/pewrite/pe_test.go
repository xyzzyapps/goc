package pewrite

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
