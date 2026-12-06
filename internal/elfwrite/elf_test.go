package elfwrite

import (
	"bytes"
	"encoding/binary"
	"testing"

	"goc/internal/asmx64"
)

func TestLinkBasicELF64(t *testing.T) {
	asm := `
	.text
	.ctor my_ctor
	.globl my_ctor
my_ctor:
	movq $7, g(%rip)
	ret
	.globl main
main:
	movq g(%rip), %rax
	addq $35, %rax
	ret
	.data
g:
	.quad 0
`
	obj, err := asmx64.Assemble(asm)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	bin, err := Link(obj)
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	if len(bin) < 0x100 || !bytes.Equal(bin[:4], []byte{0x7F, 'E', 'L', 'F'}) {
		t.Fatalf("invalid ELF magic: %x", bin[:4])
	}
	if bin[4] != 2 || bin[5] != 1 {
		t.Fatalf("expected 64-bit little-endian ELF, got class=%d data=%d", bin[4], bin[5])
	}
	if typ := binary.LittleEndian.Uint16(bin[16:18]); typ != 2 {
		t.Fatalf("expected ET_EXEC (2), got %d", typ)
	}
	if mach := binary.LittleEndian.Uint16(bin[18:20]); mach != 62 {
		t.Fatalf("expected EM_X86_64 (62), got %d", mach)
	}
	if entry := binary.LittleEndian.Uint64(bin[24:32]); entry != baseVA+0x100 {
		t.Fatalf("unexpected entry point: %#x", entry)
	}
	if phnum := binary.LittleEndian.Uint16(bin[56:58]); phnum != 2 {
		t.Fatalf("expected 2 program headers, got %d", phnum)
	}
	// Deterministic output check
	bin2, err := Link(obj)
	if err != nil || !bytes.Equal(bin, bin2) {
		t.Fatal("ELF64 output is not deterministic")
	}
}

func TestLinkELF64Errors(t *testing.T) {
	obj, err := asmx64.Assemble(".text\nfoo:\n\tret\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Link(obj); err == nil {
		t.Fatal("expected error when main is missing")
	}
	obj2, err := asmx64.Assemble(".text\nmain:\n\tcall missing_fn\n\tret\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Link(obj2); err == nil {
		t.Fatal("expected error for unresolved symbol")
	}
}
