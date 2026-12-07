// Package dwarf encodes the DWARF debug information emitted for gocc's
// native backend: a line table plus a minimal compile unit describing the
// compiled functions.
//
// Only DWARF version 4 is produced, with inline strings and absolute addresses
// (the addresses are known when the executable is linked, so no relocations
// are required).
package dwarf

import (
	"encoding/binary"
	"sort"

	"goc/internal/asmx64"
)

// LineEntry maps a machine address to a source line.
type LineEntry struct {
	Addr uint64
	File int // 1-based index into Info.Files
	Line int
}

// Func describes a compiled function.
type Func struct {
	Name     string
	Addr     uint64
	End      uint64
	DeclFile int // 1-based index into Info.Files
	DeclLine int
}

// Info is the resolved debug information for one linked program.
type Info struct {
	Producer string
	Name     string   // primary source file
	CompDir  string   // compilation directory
	Files    []string // file table; DWARF file numbers are index+1
	Lines    []LineEntry
	Funcs    []Func
	TextLow  uint64 // first address of generated code
	TextEnd  uint64 // one past the last address of generated code
}

// DWARF constants used by the encoder.
const (
	tagCompileUnit = 0x11
	tagSubprogram  = 0x2e

	attrName     = 0x03
	attrStmtList = 0x10
	attrLowPC    = 0x11
	attrHighPC   = 0x12
	attrLanguage = 0x13
	attrCompDir  = 0x1b
	attrProducer = 0x25
	attrDeclFile = 0x3a
	attrDeclLine = 0x3b
	attrExternal = 0x3f

	formAddr        = 0x01
	formString      = 0x08
	formData1       = 0x0b
	formSecOffset   = 0x17
	formFlagPresent = 0x19

	langC99 = 0x0c
)

// Build returns the DWARF sections (.debug_abbrev, .debug_info, .debug_line)
// keyed by ELF section name.
func Build(info Info) map[string][]byte {
	return map[string][]byte{
		".debug_abbrev": buildAbbrev(),
		".debug_info":   buildInfo(info),
		".debug_line":   buildLine(info),
	}
}

// FromObject builds the DWARF sections for an assembled object whose .text is
// mapped at textAddr. Producer and compDir end up in the compile unit.
func FromObject(obj *asmx64.Object, textAddr uint64, producer, compDir string) map[string][]byte {
	files := []string{}
	fileIdx := map[string]int{}
	fileIndex := func(name string) int {
		if name == "" {
			name = "unknown.c"
		}
		if i, ok := fileIdx[name]; ok {
			return i
		}
		files = append(files, name)
		fileIdx[name] = len(files)
		return len(files)
	}

	var lines []LineEntry
	for _, le := range obj.LineInfo {
		if le.Line <= 0 {
			continue
		}
		lines = append(lines, LineEntry{
			Addr: textAddr + uint64(le.Off),
			File: fileIndex(le.File),
			Line: le.Line,
		})
	}

	funcs := append([]asmx64.FuncEntry(nil), obj.Funcs...)
	sort.Slice(funcs, func(i, j int) bool { return funcs[i].Off < funcs[j].Off })
	var dfuncs []Func
	for i, f := range funcs {
		end := len(obj.Text)
		if i+1 < len(funcs) {
			end = funcs[i+1].Off
		}
		if end < f.Off {
			end = f.Off
		}
		dfuncs = append(dfuncs, Func{
			Name:     f.Name,
			Addr:     textAddr + uint64(f.Off),
			End:      textAddr + uint64(end),
			DeclFile: fileIndex(f.File),
			DeclLine: f.Line,
		})
	}
	if len(files) == 0 {
		fileIndex("unknown.c")
	}

	return Build(Info{
		Producer: producer,
		Name:     files[0],
		CompDir:  compDir,
		Files:    files,
		Lines:    lines,
		Funcs:    dfuncs,
		TextLow:  textAddr,
		TextEnd:  textAddr + uint64(len(obj.Text)),
	})
}

// buildAbbrev encodes the abbreviation table for the compile unit and
// subprogram DIEs.
func buildAbbrev() []byte {
	var out []byte
	// 1: DW_TAG_compile_unit, has children.
	out = appendULEB(out, 1)
	out = appendULEB(out, tagCompileUnit)
	out = append(out, 1) // DW_CHILDREN_yes
	out = appendAttr(out, attrProducer, formString)
	out = appendAttr(out, attrLanguage, formData1)
	out = appendAttr(out, attrName, formString)
	out = appendAttr(out, attrCompDir, formString)
	out = appendAttr(out, attrLowPC, formAddr)
	out = appendAttr(out, attrHighPC, formAddr)
	out = appendAttr(out, attrStmtList, formSecOffset)
	out = append(out, 0, 0) // end of attributes

	// 2: DW_TAG_subprogram, no children.
	out = appendULEB(out, 2)
	out = appendULEB(out, tagSubprogram)
	out = append(out, 0) // DW_CHILDREN_no
	out = appendAttr(out, attrName, formString)
	out = appendAttr(out, attrLowPC, formAddr)
	out = appendAttr(out, attrHighPC, formAddr)
	out = appendAttr(out, attrDeclFile, formData1)
	out = appendAttr(out, attrDeclLine, formData1)
	out = appendAttr(out, attrExternal, formFlagPresent)
	out = append(out, 0, 0)

	out = append(out, 0) // end of abbreviation table
	return out
}

func appendAttr(out []byte, attr, form uint64) []byte {
	out = appendULEB(out, attr)
	return appendULEB(out, form)
}

// buildInfo encodes the compile unit and subprogram DIEs.
func buildInfo(info Info) []byte {
	var out []byte
	out = binary.LittleEndian.AppendUint32(out, 0) // unit_length placeholder
	out = binary.LittleEndian.AppendUint16(out, 4) // DWARF version
	out = binary.LittleEndian.AppendUint32(out, 0) // abbrev offset
	out = append(out, 8)                           // address size

	// Compile unit.
	out = appendULEB(out, 1)
	out = appendString(out, info.Producer)
	out = append(out, langC99)
	out = appendString(out, info.Name)
	out = appendString(out, info.CompDir)
	out = binary.LittleEndian.AppendUint64(out, info.TextLow)
	out = binary.LittleEndian.AppendUint64(out, info.TextEnd)
	out = binary.LittleEndian.AppendUint32(out, 0) // DW_AT_stmt_list = 0

	for _, f := range info.Funcs {
		out = appendULEB(out, 2)
		out = appendString(out, f.Name)
		out = binary.LittleEndian.AppendUint64(out, f.Addr)
		out = binary.LittleEndian.AppendUint64(out, f.End)
		out = append(out, uint8(f.DeclFile), uint8(f.DeclLine))
		// DW_AT_external uses DW_FORM_flag_present: no data.
	}
	out = append(out, 0) // end of children

	binary.LittleEndian.PutUint32(out[0:], uint32(len(out)-4))
	return out
}

// buildLine encodes a DWARF v4 line number program.
func buildLine(info Info) []byte {
	var prog []byte
	curAddr := uint64(0)
	curFile := 0
	curLine := 1
	first := true
	for _, e := range info.Lines {
		if first || e.Addr != curAddr {
			prog = append(prog, 0, 9, 2) // DW_LNE_set_address
			prog = binary.LittleEndian.AppendUint64(prog, e.Addr)
			curAddr = e.Addr
			first = false
		}
		if e.File != curFile {
			prog = append(prog, 4) // DW_LNS_set_file
			prog = appendULEB(prog, uint64(e.File))
			curFile = e.File
		}
		if delta := e.Line - curLine; delta != 0 {
			prog = append(prog, 3) // DW_LNS_advance_line
			prog = appendSLEB(prog, int64(delta))
			curLine = e.Line
		}
		prog = append(prog, 1) // DW_LNS_copy
	}
	// Final sequence end at the end of the generated code.
	if info.TextEnd >= curAddr {
		prog = append(prog, 0, 9, 2)
		prog = binary.LittleEndian.AppendUint64(prog, info.TextEnd)
	}
	prog = append(prog, 0, 1, 1) // DW_LNE_end_sequence

	var header []byte
	header = append(header, 1, 1, 1)    // min_inst_len, max_ops_per_inst, default_is_stmt
	header = append(header, byte(0xFB)) // line_base = -5 (two's complement)
	header = append(header, 14)         // line_range
	header = append(header, 13)         // opcode_base
	header = append(header, []byte{0, 1, 1, 1, 1, 0, 0, 0, 1, 0, 0, 1}...)
	header = append(header, 0) // empty include_directories
	for _, f := range info.Files {
		header = appendString(header, f)
		header = append(header, 0, 0, 0) // dir index, mtime, length (ULEB 0)
	}
	header = append(header, 0) // end of file_names

	var out []byte
	out = binary.LittleEndian.AppendUint32(out, 0) // unit_length placeholder
	out = binary.LittleEndian.AppendUint16(out, 4) // DWARF version
	out = binary.LittleEndian.AppendUint32(out, uint32(len(header)))
	out = append(out, header...)
	out = append(out, prog...)
	binary.LittleEndian.PutUint32(out[0:], uint32(len(out)-4))
	return out
}

func appendString(out []byte, s string) []byte {
	out = append(out, s...)
	return append(out, 0)
}

func appendULEB(out []byte, v uint64) []byte {
	for v >= 0x80 {
		out = append(out, byte(v)|0x80)
		v >>= 7
	}
	return append(out, byte(v))
}

func appendSLEB(out []byte, v int64) []byte {
	for {
		b := byte(v) & 0x7F
		v >>= 7
		if (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0) {
			return append(out, b)
		}
		out = append(out, b|0x80)
	}
}
