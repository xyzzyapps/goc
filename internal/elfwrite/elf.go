// Package elfwrite links an assembled x86-64 Object into a standalone static
// Linux x86-64 ELF64 executable without requiring an external linker.
package elfwrite

import (
	"encoding/binary"
	"fmt"
	"strings"

	"goc/internal/asmx64"
	"goc/internal/dwarf"
)

const (
	baseVA    uint64 = 0x400000
	pageAlign uint64 = 0x1000
)

// Link links obj into a static Linux x86-64 ELF64 executable.
// The object must define "main" and have no unresolved external symbols.
func Link(obj *asmx64.Object) ([]byte, error) {
	return link(obj, false, "")
}

// LinkDebug is like Link and additionally emits DWARF debug sections
// (.debug_abbrev, .debug_info, .debug_line) together with section headers so
// debuggers can locate them. compDir is recorded as the compilation directory.
func LinkDebug(obj *asmx64.Object, compDir string) ([]byte, error) {
	return link(obj, true, compDir)
}

func link(obj *asmx64.Object, debug bool, compDir string) ([]byte, error) {
	if obj == nil {
		return nil, fmt.Errorf("nil object")
	}
	mainOff, ok := obj.Labels["main"]
	if !ok {
		return nil, fmt.Errorf("undefined entry point: main")
	}
	if len(obj.Undef) > 0 {
		return nil, fmt.Errorf("undefined symbol(s) for static ELF64 link: %s", strings.Join(obj.Undef, ", "))
	}

	// Linux x86-64 _start stub:
	// Kernel enters with RSP pointing to argc (uint64), followed by argv[0..argc].
	//   movq %rsp, %rbx       ; save initial stack pointer
	//   andq $-16, %rsp       ; ensure 16-byte stack alignment
	//   call ctor_i ...       ; run __attribute__((constructor)) functions
	//   movq (%rbx), %rdi     ; argc
	//   leaq 8(%rbx), %rsi    ; argv
	//   xorq %rdx, %rdx
	//   call main
	//   movl %eax, %edi       ; exit code
	//   movl $60, %eax        ; SYS_exit (60)
	//   syscall
	stub := []byte{
		0x48, 0x89, 0xE3, // mov rbx, rsp
		0x48, 0x83, 0xE4, 0xF0, // and rsp, -16
	}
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
		0x48, 0x8B, 0x3B, // mov rdi, [rbx]
		0x48, 0x8D, 0x73, 0x08, // lea rsi, [rbx+8]
		0x48, 0x31, 0xD2, // xor rdx, rdx
	)
	callMain := len(stub)
	stub = append(stub,
		0xE8, 0, 0, 0, 0, // call main
		0x89, 0xC7, // mov edi, eax
		0xB8, 0x3C, 0x00, 0x00, 0x00, // mov eax, 60 (SYS_exit)
		0x0F, 0x05, // syscall
	)
	for len(stub)%16 != 0 {
		stub = append(stub, 0x90)
	}
	stubLen := len(stub)

	fullText := make([]byte, 0, stubLen+len(obj.Text))
	fullText = append(fullText, stub...)
	fullText = append(fullText, obj.Text...)

	// Layout:
	//   ELF64 Header (64 bytes) + 2 Program Headers (2 * 56 = 112 bytes) = 176 bytes -> align to 0x100 (256)
	const (
		ehdrSize = 64
		phdrSize = 56
		numPhdrs = 2
		codeOff  = 0x100
	)
	textFileOff := uint64(codeOff)
	textVA := baseVA + textFileOff

	rdataFileOff := align64(textFileOff+uint64(len(fullText)), 16)
	rdataVA := baseVA + rdataFileOff
	seg0End := rdataFileOff + uint64(len(obj.Rdata))

	// Segment 1 (RW: .data + .bss) starts on next page boundary so permissions stay clean.
	dataFileOff := align64(seg0End, pageAlign)
	dataVA := baseVA + dataFileOff
	db := append([]byte(nil), obj.Data...)

	// Deterministic .bss layout immediately after .data in memory.
	bssOff := map[string]uint64{}
	bssSize := uint64(0)
	bssBaseVA := align64(dataVA+uint64(len(db)), 8)
	bssPad := bssBaseVA - (dataVA + uint64(len(db)))
	for _, n := range obj.SortedBssNames() {
		bssSize = align64(bssSize, 8)
		bssOff[n] = bssSize
		bssSize += uint64(obj.Bss[n])
	}
	dataMemSz := uint64(len(db)) + bssPad + bssSize
	if dataMemSz == 0 {
		dataMemSz = 8
	}

	resolveVA := func(sym string) (uint64, bool) {
		if o, ok := obj.Labels[sym]; ok {
			return textVA + uint64(stubLen+o), true
		}
		if o, ok := obj.RdataOff[sym]; ok {
			return rdataVA + uint64(o), true
		}
		if o, ok := obj.DataOff[sym]; ok {
			return dataVA + uint64(o), true
		}
		if o, ok := bssOff[sym]; ok {
			return bssBaseVA + o, true
		}
		return 0, false
	}

	// Patch stub ctor calls and main call
	for _, cs := range ctorSites {
		if err := patchPC32(fullText, cs.off+1, int64(stubLen+obj.Labels[cs.sym])-int64(cs.off+5)); err != nil {
			return nil, err
		}
	}
	if err := patchPC32(fullText, callMain+1, int64(stubLen+mainOff)-int64(callMain+5)); err != nil {
		return nil, err
	}

	// Patch .text PC32 relocations
	for _, rel := range obj.Relocs {
		off := stubLen + rel.Off
		tgtVA, ok := resolveVA(rel.Sym)
		if !ok {
			return nil, fmt.Errorf("unresolved relocation symbol: %s", rel.Sym)
		}
		nextVA := textVA + uint64(off) + 4
		if err := patchPC32(fullText, off, int64(tgtVA)-int64(nextVA)); err != nil {
			return nil, fmt.Errorf("reloc %s: %w", rel.Sym, err)
		}
	}

	// Patch .data ABS64 relocations
	for _, rel := range obj.DataRelocs {
		tgtVA, ok := resolveVA(rel.Sym)
		if !ok {
			return nil, fmt.Errorf("unresolved data relocation symbol: %s", rel.Sym)
		}
		if rel.Off < 0 || rel.Off+8 > len(db) {
			return nil, fmt.Errorf("data reloc out of bounds for %s", rel.Sym)
		}
		binary.LittleEndian.PutUint64(db[rel.Off:rel.Off+8], tgtVA)
	}

	fileSize := dataFileOff + uint64(len(db))

	// Build DWARF debug sections and the section header layout when asked.
	var debugSecs []debugSection
	var shstr []byte
	var shstrOff, shoff uint64
	var shstrTabName uint32
	shnum := 0
	shstrndx := 0
	if debug {
		sections := dwarf.FromObject(obj, textVA+uint64(stubLen), "gocc", compDir)
		off := fileSize
		shstr = append(shstr, 0)
		for _, name := range []string{".debug_abbrev", ".debug_info", ".debug_line"} {
			data, ok := sections[name]
			if !ok {
				continue
			}
			off = align64(off, 8)
			debugSecs = append(debugSecs, debugSection{name: name, nameOff: uint32(len(shstr)), off: off, data: data})
			shstr = append(shstr, name...)
			shstr = append(shstr, 0)
			off += uint64(len(data))
		}
		shstrOff = align64(off, 8)
		shstrTabName = uint32(len(shstr))
		shstr = append(shstr, ".shstrtab"...)
		shstr = append(shstr, 0)
		shoff = align64(shstrOff+uint64(len(shstr)), 8)
		shnum = len(debugSecs) + 2
		shstrndx = len(debugSecs) + 1
		fileSize = shoff + uint64(shnum)*64
	}

	out := make([]byte, fileSize)

	// ELF64 Header (64 bytes)
	out[0], out[1], out[2], out[3] = 0x7F, 'E', 'L', 'F'
	out[4] = 2 // ELFCLASS64
	out[5] = 1 // ELFDATA2LSB
	out[6] = 1 // EV_CURRENT
	out[7] = 0 // ELFOSABI_NONE (SysV)
	binary.LittleEndian.PutUint16(out[16:], 2)        // e_type = ET_EXEC
	binary.LittleEndian.PutUint16(out[18:], 62)       // e_machine = EM_X86_64
	binary.LittleEndian.PutUint32(out[20:], 1)        // e_version
	binary.LittleEndian.PutUint64(out[24:], textVA)   // e_entry = _start
	binary.LittleEndian.PutUint64(out[32:], ehdrSize) // e_phoff
	binary.LittleEndian.PutUint64(out[40:], 0)        // e_shoff
	binary.LittleEndian.PutUint32(out[48:], 0)        // e_flags
	binary.LittleEndian.PutUint16(out[52:], ehdrSize) // e_ehsize
	binary.LittleEndian.PutUint16(out[54:], phdrSize) // e_phentsize
	binary.LittleEndian.PutUint16(out[56:], numPhdrs) // e_phnum

	// Program Header 0: RX (.text + .rodata + headers)
	putPhdr := func(idx int, pFlags uint32, off, vaddr, filesz, memsz uint64) {
		p := out[ehdrSize+idx*phdrSize:]
		binary.LittleEndian.PutUint32(p[0:], 1)         // PT_LOAD
		binary.LittleEndian.PutUint32(p[4:], pFlags)    // p_flags
		binary.LittleEndian.PutUint64(p[8:], off)       // p_offset
		binary.LittleEndian.PutUint64(p[16:], vaddr)    // p_vaddr
		binary.LittleEndian.PutUint64(p[24:], vaddr)    // p_paddr
		binary.LittleEndian.PutUint64(p[32:], filesz)   // p_filesz
		binary.LittleEndian.PutUint64(p[40:], memsz)    // p_memsz
		binary.LittleEndian.PutUint64(p[48:], pageAlign)
	}
	putPhdr(0, 5, 0, baseVA, seg0End, seg0End)                       // PF_R | PF_X
	putPhdr(1, 6, dataFileOff, dataVA, uint64(len(db)), dataMemSz)   // PF_R | PF_W

	copy(out[textFileOff:], fullText)
	copy(out[rdataFileOff:], obj.Rdata)
	copy(out[dataFileOff:], db)

	if debug {
		for _, s := range debugSecs {
			copy(out[s.off:], s.data)
		}
		copy(out[shstrOff:], shstr)
		putShdr := func(idx int, nameOff, typ uint32, off, size uint64) {
			sh := out[shoff+uint64(idx)*64:]
			binary.LittleEndian.PutUint32(sh[0:], nameOff)
			binary.LittleEndian.PutUint32(sh[4:], typ)
			binary.LittleEndian.PutUint64(sh[24:], off)
			binary.LittleEndian.PutUint64(sh[32:], size)
			binary.LittleEndian.PutUint64(sh[48:], 1) // sh_addralign
		}
		for i, s := range debugSecs {
			putShdr(i+1, s.nameOff, 1 /* SHT_PROGBITS */, s.off, uint64(len(s.data)))
		}
		putShdr(shstrndx, shstrTabName, 3 /* SHT_STRTAB */, shstrOff, uint64(len(shstr)))
		binary.LittleEndian.PutUint64(out[40:], shoff)          // e_shoff
		binary.LittleEndian.PutUint16(out[58:], 64)             // e_shentsize
		binary.LittleEndian.PutUint16(out[60:], uint16(shnum))  // e_shnum
		binary.LittleEndian.PutUint16(out[62:], uint16(shstrndx)) // e_shstrndx
	}

	return out, nil
}

// debugSection is one non-allocated ELF section emitted after the loadable
// segments.
type debugSection struct {
	name    string
	nameOff uint32
	off     uint64
	data    []byte
}

func align64(v, a uint64) uint64 {
	if a <= 1 {
		return v
	}
	return (v + a - 1) &^ (a - 1)
}

func patchPC32(buf []byte, off int, delta int64) error {
	if off < 0 || off+4 > len(buf) {
		return fmt.Errorf("PC32 patch offset %d out of range", off)
	}
	if delta < -0x80000000 || delta > 0x7fffffff {
		return fmt.Errorf("PC32 displacement overflow: %d", delta)
	}
	binary.LittleEndian.PutUint32(buf[off:off+4], uint32(int32(delta)))
	return nil
}
