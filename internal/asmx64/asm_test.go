package asmx64

import (
	"bytes"
	"testing"
)

func TestAssembleHello(t *testing.T) {
	src := `
	.text
	.globl main
main:
	pushq %rbp
	movq %rsp, %rbp
	subq $32, %rsp
	movq $65, %rax
	movq %rax, %rcx
	call putchar
	xorq %rax, %rax
	leave
	ret
`
	obj, err := Assemble(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := obj.Labels["main"]; !ok {
		t.Fatal("missing main")
	}
	if len(obj.Undef) != 1 || obj.Undef[0] != "putchar" {
		t.Fatalf("undef %v", obj.Undef)
	}
	if len(obj.Text) < 10 {
		t.Fatalf("text too small %d", len(obj.Text))
	}
}

func TestAssembleJumps(t *testing.T) {
	src := `
main:
	xorq %rax, %rax
	testq %rax, %rax
	je .L1
	jbe .L1
	jae .L2
	jmp .L2
.L1:
	movq $1, %rax
.L2:
	ret
`
	obj, err := Assemble(src)
	if err != nil {
		t.Fatal(err)
	}
	if obj.Text[len(obj.Text)-1] != 0xC3 {
		t.Fatalf("missing ret")
	}
}

func TestAssembleSSE2AndMemoryExtensions(t *testing.T) {
	src := `
	.text
main:
	movsbq -4(%rbp), %rax
	movswq -8(%rbp), %rax
	movslq -12(%rbp), %rax
	movzbq (%rax), %rax
	movzwq (%rax), %rax
	movsd .LF0(%rip), %xmm0
	movsd .LF0(%rip), %xmm8
	movss -16(%rbp), %xmm1
	cvtss2sd %xmm1, %xmm1
	cvtsd2ss %xmm0, %xmm2
	addsd %xmm1, %xmm0
	subsd %xmm1, %xmm0
	mulsd %xmm1, %xmm0
	divsd %xmm1, %xmm0
	ucomisd %xmm1, %xmm0
	xorpd %xmm1, %xmm1
	movapd %xmm1, %xmm0
	cvtsi2sdq %rax, %xmm0
	cvttsd2siq %xmm0, %rax
	divq %rcx
	idivq %rcx
	incq %rax
	decq %rcx
	movq -8(%r12), %r13
	popcntq %rax, %rax
	bsfq %rax, %rax
	bsrq %rax, %rax
	rolw $8, %ax
	bswap %eax
	bswap %rax
	seto %dl
	sete %sil
	ret
	.section .rodata
	.align 8
.LF0:
	.quad 0x3ff8000000000000
`
	obj, err := Assemble(src)
	if err != nil {
		t.Fatalf("Assemble failed: %v", err)
	}
	if len(obj.Undef) != 0 {
		t.Fatalf("unexpected undef: %v", obj.Undef)
	}
	// Verify incq %rax uses 0xFF (48 FF C0) and not broken 0xF7.
	if !bytes.Contains(obj.Text, []byte{0x48, 0xFF, 0xC0}) {
		t.Fatalf("expected 48 FF C0 for incq %%rax")
	}
	// Verify movsd .LF0(%rip), %xmm8 puts 0xF2 BEFORE REX 0x44 (F2 44 0F 10 ...).
	if !bytes.Contains(obj.Text, []byte{0xF2, 0x44, 0x0F, 0x10}) {
		t.Fatalf("expected F2 44 0F 10 for movsd rip->xmm8")
	}
	// Verify sete %sil has REX 0x40 (40 0F 94 C6).
	if !bytes.Contains(obj.Text, []byte{0x40, 0x0F, 0x94, 0xC6}) {
		t.Fatalf("expected 40 0F 94 C6 for sete %%sil")
	}
}

func TestDataSectionStringURLAndRelocs(t *testing.T) {
	src := `
	.text
main:
	movq msg_ptr(%rip), %rax
	ret
	.data
	.align 8
msg_ptr:
	.quad .LC1
counter:
	.long 42
	.section .rodata
.LC1:
	.string "https://example.com//path"
`
	obj, err := Assemble(src)
	if err != nil {
		t.Fatalf("Assemble failed: %v", err)
	}
	if !bytes.Contains(obj.Rdata, []byte("https://example.com//path\x00")) {
		t.Fatalf("string truncated at //: %q", obj.Rdata)
	}
	if _, ok := obj.DataOff["msg_ptr"]; !ok {
		t.Fatal("missing msg_ptr in DataOff")
	}
	if len(obj.DataRelocs) != 1 || obj.DataRelocs[0].Sym != ".LC1" {
		t.Fatalf("expected 1 DataReloc to .LC1, got %+v", obj.DataRelocs)
	}
	if len(obj.Undef) != 0 {
		t.Fatalf("unexpected undef: %v", obj.Undef)
	}
}

func TestEncodeDecodeAndMerge(t *testing.T) {
	o1, err := Assemble(`
	.text
main:
	call helper
	jmp .L1
.L1:
	ret
`)
	if err != nil {
		t.Fatal(err)
	}
	o2, err := Assemble(`
	.text
helper:
	jmp .L1
.L1:
	movq $7, %rax
	ret
`)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := o1.Encode()
	if err != nil {
		t.Fatal(err)
	}
	dec, err := Decode(enc)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := Merge(dec, o2)
	if err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	if len(merged.Undef) != 0 {
		t.Fatalf("expected 0 undef after merge, got %v", merged.Undef)
	}
	if _, ok := merged.Labels["main"]; !ok {
		t.Fatal("missing main")
	}
	if _, ok := merged.Labels["helper"]; !ok {
		t.Fatal("missing helper")
	}
	// Duplicate global symbol must fail
	if _, err := Merge(o2, o2); err == nil {
		t.Fatal("expected duplicate symbol error")
	}
}

func TestSourceLineInfo(t *testing.T) {
	src := `.file 1 "a.c"
	.text
	.globl f
f:
	.loc 1 3
	.gocfunc f, 3
	movq %rax, %rbx
	.loc 1 4
	movq %rbx, %rcx
	ret
`
	obj, err := Assemble(src)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if len(obj.Funcs) != 1 {
		t.Fatalf("funcs = %+v, want 1 entry", obj.Funcs)
	}
	if f := obj.Funcs[0]; f.Name != "f" || f.Line != 3 || f.File != "a.c" || f.Off != 0 {
		t.Fatalf("func entry = %+v", f)
	}
	if len(obj.LineInfo) != 2 {
		t.Fatalf("line info = %+v, want 2 entries", obj.LineInfo)
	}
	if e := obj.LineInfo[0]; e.Line != 3 || e.File != "a.c" || e.Off != 0 {
		t.Fatalf("entry 0 = %+v", e)
	}
	if e := obj.LineInfo[1]; e.Line != 4 || e.Off != 3 {
		t.Fatalf("entry 1 = %+v", e)
	}
}

func TestMergeAdjustsLineInfo(t *testing.T) {
	src := `.file 1 "a.c"
	.loc 1 7
	.gocfunc f, 7
	movq %rax, %rbx
`
	o1, err := Assemble(src)
	if err != nil {
		t.Fatal(err)
	}
	o2, err := Assemble(src)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := Merge(o1, o2)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.LineInfo) != 2 {
		t.Fatalf("line info = %+v, want 2 entries", merged.LineInfo)
	}
	if merged.LineInfo[0].Off != 0 {
		t.Fatalf("entry 0 off = %d, want 0", merged.LineInfo[0].Off)
	}
	if merged.LineInfo[1].Off == 0 {
		t.Fatalf("entry 1 off = 0, want adjusted offset")
	}
	if len(merged.Funcs) != 2 || merged.Funcs[1].Name != "f" {
		t.Fatalf("funcs = %+v", merged.Funcs)
	}
}
