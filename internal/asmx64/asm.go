// Package asmx64 assembles the x86-64 AT&T assembly subset emitted by gocc's
// native code generator into a relocatable Object that can be serialized (.o),
// merged with other objects, or linked into a PE32+ executable by pewrite.
package asmx64

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	RelPC32  = 1
	RelABS64 = 2
)

var objMagic = []byte{'G', 'O', 'C', 'O', 'B', 'J', '0', '1'}

// Reloc records a symbol relocation inside Text (RelPC32) or Data (RelABS64).
type Reloc struct {
	Off  int
	Sym  string
	Kind int
}

// Object is an assembled x86-64 relocatable object.
type Object struct {
	Text       []byte
	Rdata      []byte
	Data       []byte
	Bss        map[string]int
	Labels     map[string]int  // .text symbol offsets
	RdataOff   map[string]int  // .rodata symbol offsets
	DataOff    map[string]int  // .data symbol offsets
	Weak       map[string]bool // symbols marked .weak
	Ctors      []string        // constructor function symbols (.ctor)
	Relocs     []Reloc         // relocations in .text
	DataRelocs []Reloc         // relocations in .data (RelABS64)
	Undef      []string        // deterministic list of unresolved symbols
	LineInfo   []LineEntry     // source positions inside Text, ordered by Off
	Funcs      []FuncEntry     // function symbols with their source line
}

// LineEntry maps a Text offset to a source position.
type LineEntry struct {
	Off  int
	File string
	Line int
}

// FuncEntry describes a function defined in Text.
type FuncEntry struct {
	Name string
	Off  int
	File string
	Line int
}

// Encode serializes an Object into a standalone .o byte slice.
func (o *Object) Encode() ([]byte, error) {
	var buf bytes.Buffer
	buf.Write(objMagic)
	if err := gob.NewEncoder(&buf).Encode(o); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decode deserializes an Object written by Encode.
func Decode(b []byte) (*Object, error) {
	if len(b) < len(objMagic) || !bytes.Equal(b[:len(objMagic)], objMagic) {
		return nil, fmt.Errorf("invalid gocc object file header")
	}
	var obj Object
	if err := gob.NewDecoder(bytes.NewReader(b[len(objMagic):])).Decode(&obj); err != nil {
		return nil, fmt.Errorf("decode object: %w", err)
	}
	if obj.Bss == nil {
		obj.Bss = map[string]int{}
	}
	if obj.Labels == nil {
		obj.Labels = map[string]int{}
	}
	if obj.RdataOff == nil {
		obj.RdataOff = map[string]int{}
	}
	if obj.DataOff == nil {
		obj.DataOff = map[string]int{}
	}
	if obj.Weak == nil {
		obj.Weak = map[string]bool{}
	}
	return &obj, nil
}

// Merge combines multiple assembled Objects into a single Object, adjusting all
// section offsets, internal labels, and relocations, and recomputing Undef.
func Merge(objs ...*Object) (*Object, error) {
	out := &Object{
		Bss:      make(map[string]int),
		Labels:   make(map[string]int),
		RdataOff: make(map[string]int),
		DataOff:  make(map[string]int),
		Weak:     make(map[string]bool),
	}
	for idx, obj := range objs {
		if obj == nil {
			continue
		}
		// Align sections before appending each object.
		for len(out.Text)%16 != 0 {
			out.Text = append(out.Text, 0x90)
		}
		for len(out.Rdata)%8 != 0 {
			out.Rdata = append(out.Rdata, 0)
		}
		for len(out.Data)%8 != 0 {
			out.Data = append(out.Data, 0)
		}
		tBase := len(out.Text)
		rBase := len(out.Rdata)
		dBase := len(out.Data)

		// Rewrite local (dot-prefixed) symbol names per object so .L1 / .LC1
		// from different translation units never collide.
		prefix := fmt.Sprintf(".obj%d_", idx)
		remap := func(sym string) string {
			if strings.HasPrefix(sym, ".") {
				return prefix + sym[1:]
			}
			return sym
		}

		out.Text = append(out.Text, obj.Text...)
		out.Rdata = append(out.Rdata, obj.Rdata...)
		out.Data = append(out.Data, obj.Data...)

		for name, off := range obj.Labels {
			n := remap(name)
			inWeak := obj.Weak != nil && obj.Weak[name]
			if !strings.HasPrefix(name, ".") {
				if _, dup := out.Labels[n]; dup {
					if inWeak {
						continue // existing symbol wins over incoming weak
					}
					if out.Weak[n] {
						// incoming strong symbol overrides existing weak
						out.Labels[n] = tBase + off
						delete(out.Weak, n)
						continue
					}
					return nil, fmt.Errorf("duplicate symbol %s", n)
				}
			}
			out.Labels[n] = tBase + off
			if inWeak {
				out.Weak[n] = true
			}
		}
		for name, off := range obj.RdataOff {
			out.RdataOff[remap(name)] = rBase + off
		}
		for name, off := range obj.DataOff {
			n := remap(name)
			inWeak := obj.Weak != nil && obj.Weak[name]
			if !strings.HasPrefix(name, ".") {
				if _, dup := out.DataOff[n]; dup {
					if inWeak {
						continue
					}
					if out.Weak[n] {
						out.DataOff[n] = dBase + off
						delete(out.Weak, n)
						continue
					}
					return nil, fmt.Errorf("duplicate data symbol %s", n)
				}
			}
			out.DataOff[n] = dBase + off
			if inWeak {
				out.Weak[n] = true
			}
		}
		for _, c := range obj.Ctors {
			out.Ctors = append(out.Ctors, remap(c))
		}
		for _, le := range obj.LineInfo {
			out.LineInfo = append(out.LineInfo, LineEntry{Off: tBase + le.Off, File: le.File, Line: le.Line})
		}
		for _, fe := range obj.Funcs {
			out.Funcs = append(out.Funcs, FuncEntry{Name: remap(fe.Name), Off: tBase + fe.Off, File: fe.File, Line: fe.Line})
		}
		for name, sz := range obj.Bss {
			n := remap(name)
			if prev, ok := out.Bss[n]; !ok || sz > prev {
				out.Bss[n] = sz
			}
		}
		for _, r := range obj.Relocs {
			out.Relocs = append(out.Relocs, Reloc{
				Off:  tBase + r.Off,
				Sym:  remap(r.Sym),
				Kind: r.Kind,
			})
		}
		for _, r := range obj.DataRelocs {
			out.DataRelocs = append(out.DataRelocs, Reloc{
				Off:  dBase + r.Off,
				Sym:  remap(r.Sym),
				Kind: r.Kind,
			})
		}
	}

	// Patch cross-object text PC32 relocations now resolved by merged labels.
	var keep []Reloc
	for _, r := range out.Relocs {
		if off, ok := out.Labels[r.Sym]; ok && r.Kind == RelPC32 && r.Off+4 <= len(out.Text) {
			delta := int64(off) - int64(r.Off+4)
			copy(out.Text[r.Off:r.Off+4], i32(int32(delta)))
			continue
		}
		keep = append(keep, r)
	}
	out.Relocs = keep
	out.Undef = computeUndef(out.Labels, out.RdataOff, out.DataOff, out.Bss, out.Relocs, out.DataRelocs)
	return out, nil
}

// DefinesSymbol reports whether obj provides a definition for sym in text,
// rdata, data, or bss.
func (obj *Object) DefinesSymbol(sym string) bool {
	if obj == nil {
		return false
	}
	if _, ok := obj.Labels[sym]; ok {
		return true
	}
	if _, ok := obj.RdataOff[sym]; ok {
		return true
	}
	if _, ok := obj.DataOff[sym]; ok {
		return true
	}
	if _, ok := obj.Bss[sym]; ok {
		return true
	}
	return false
}

// MergeWithArchives merges explicit objects first, then iteratively pulls in
// only archive members that resolve at least one currently undefined symbol
// (classic Unix static linker semantics).
func MergeWithArchives(objs []*Object, archives [][]*Object) (*Object, error) {
	selected := append([]*Object(nil), objs...)
	merged, err := Merge(selected...)
	if err != nil {
		return nil, err
	}
	if len(archives) == 0 || len(merged.Undef) == 0 {
		return merged, nil
	}

	used := make([][]bool, len(archives))
	for i, a := range archives {
		used[i] = make([]bool, len(a))
	}

	for {
		if len(merged.Undef) == 0 {
			break
		}
		undefSet := make(map[string]bool, len(merged.Undef))
		for _, u := range merged.Undef {
			undefSet[u] = true
		}
		progress := false
		for ai, members := range archives {
			for mi, m := range members {
				if used[ai][mi] || m == nil {
					continue
				}
				needed := false
				for u := range undefSet {
					if m.DefinesSymbol(u) {
						needed = true
						break
					}
				}
				if needed {
					used[ai][mi] = true
					selected = append(selected, m)
					progress = true
				}
			}
		}
		if !progress {
			break
		}
		merged, err = Merge(selected...)
		if err != nil {
			return nil, err
		}
	}
	return merged, nil
}

func computeUndef(labels, rdataOff, dataOff, bss map[string]int, relocs, dataRelocs []Reloc) []string {
	seen := map[string]bool{}
	var undef []string
	check := func(sym string) {
		if _, ok := labels[sym]; ok {
			return
		}
		if _, ok := rdataOff[sym]; ok {
			return
		}
		if _, ok := dataOff[sym]; ok {
			return
		}
		if _, ok := bss[sym]; ok {
			return
		}
		if !seen[sym] {
			seen[sym] = true
			undef = append(undef, sym)
		}
	}
	for _, r := range relocs {
		check(r.Sym)
	}
	for _, r := range dataRelocs {
		check(r.Sym)
	}
	return undef
}

// Assemble assembles AT&T x86-64 assembly text into an Object.
func Assemble(src string) (*Object, error) {
	a := &assembler{
		labels:   make(map[string]int),
		rdataOff: make(map[string]int),
		dataOff:  make(map[string]int),
		bss:      make(map[string]int),
		weak:     make(map[string]bool),
		files:    make(map[int]string),
		section:  "text",
	}
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		if err := a.line(line, i+1); err != nil {
			return nil, err
		}
	}
	if err := a.patch(); err != nil {
		return nil, err
	}
	undef := computeUndef(a.labels, a.rdataOff, a.dataOff, a.bss, a.relocs, a.dataRelocs)
	return &Object{
		Text:       a.text,
		Rdata:      a.rdata,
		Data:       a.data,
		Bss:        a.bss,
		Labels:     a.labels,
		RdataOff:   a.rdataOff,
		DataOff:    a.dataOff,
		Weak:       a.weak,
		Ctors:      a.ctors,
		Relocs:     a.relocs,
		DataRelocs: a.dataRelocs,
		Undef:      undef,
		LineInfo:   a.lineInfo,
		Funcs:      a.funcs,
	}, nil
}

type assembler struct {
	text       []byte
	rdata      []byte
	data       []byte
	labels     map[string]int
	rdataOff   map[string]int
	dataOff    map[string]int
	bss        map[string]int
	weak       map[string]bool
	ctors      []string
	relocs     []Reloc
	dataRelocs []Reloc
	section    string

	files    map[int]string // .file number -> name
	curFile  int            // active .file number
	curLine  int            // active .loc line
	lineInfo []LineEntry
	funcs    []FuncEntry
}

func stripAsmComment(line string) string {
	inQuote := false
	for i := 0; i < len(line); i++ {
		if line[i] == '"' {
			inQuote = !inQuote
			continue
		}
		if inQuote && line[i] == '\\' && i+1 < len(line) {
			i++
			continue
		}
		if !inQuote {
			if line[i] == '#' {
				return line[:i]
			}
			if line[i] == '/' && i+1 < len(line) && line[i+1] == '/' {
				return line[:i]
			}
		}
	}
	return line
}

func (a *assembler) line(raw string, no int) error {
	line := strings.TrimSpace(stripAsmComment(raw))
	if line == "" {
		return nil
	}
	if strings.HasPrefix(line, ".") && !strings.HasSuffix(line, ":") {
		if err := a.directive(line); err != nil {
			return fmt.Errorf("line %d: %s: %v", no, line, err)
		}
		return nil
	}
	if strings.HasSuffix(line, ":") {
		name := strings.TrimSpace(strings.TrimSuffix(line, ":"))
		switch a.section {
		case "rodata":
			a.rdataOff[name] = len(a.rdata)
		case "data":
			a.dataOff[name] = len(a.data)
		default:
			a.labels[name] = len(a.text)
		}
		return nil
	}
	a.recordLoc()
	return a.instr(line, no)
}

// recordLoc remembers the source position of the next text instruction.
func (a *assembler) recordLoc() {
	if a.section != "text" || a.curLine == 0 {
		return
	}
	file := a.files[a.curFile]
	off := len(a.text)
	n := len(a.lineInfo)
	if n > 0 && a.lineInfo[n-1].Off == off {
		// Several directives before the first instruction: the last wins.
		a.lineInfo[n-1] = LineEntry{Off: off, File: file, Line: a.curLine}
		return
	}
	if n > 0 {
		if last := a.lineInfo[n-1]; last.File == file && last.Line == a.curLine {
			return
		}
	}
	a.lineInfo = append(a.lineInfo, LineEntry{Off: off, File: file, Line: a.curLine})
}

func (a *assembler) curDataBuf() *[]byte {
	if a.section == "data" {
		return &a.data
	}
	return &a.rdata
}

func (a *assembler) directive(line string) error {
	fs := strings.Fields(line)
	if len(fs) == 0 {
		return nil
	}
	op := fs[0]
	rest := strings.TrimSpace(line[len(op):])
	switch op {
	case ".file":
		// .file N "name" (gas-style) is used for debug info. A bare
		// .file "name" is the legacy prologue directive and is ignored.
		fields := strings.Fields(rest)
		if len(fields) >= 2 {
			if id, err := strconv.Atoi(fields[0]); err == nil {
				name := strings.TrimSpace(strings.Join(fields[1:], " "))
				if unq, err := strconv.Unquote(name); err == nil {
					name = unq
				} else {
					name = strings.Trim(name, `"`)
				}
				a.files[id] = name
			}
		}
		return nil
	case ".loc":
		// .loc fileno line [column]
		fields := strings.Fields(rest)
		if len(fields) >= 2 {
			id, err1 := strconv.Atoi(fields[0])
			line, err2 := strconv.Atoi(fields[1])
			if err1 == nil && err2 == nil {
				a.curFile = id
				a.curLine = line
			}
		}
		return nil
	case ".gocfunc":
		// .gocfunc name, declline
		name := ""
		line := 0
		fields := strings.Fields(strings.ReplaceAll(rest, ",", " "))
		if len(fields) > 0 {
			name = fields[0]
		}
		if len(fields) > 1 {
			line, _ = strconv.Atoi(fields[1])
		}
		if name != "" {
			a.funcs = append(a.funcs, FuncEntry{Name: name, Off: len(a.text), File: a.files[a.curFile], Line: line})
		}
		return nil
	case ".globl", ".global", ".local", ".type", ".size", ".ident":
		return nil
	case ".weak":
		if sym := strings.TrimSpace(rest); sym != "" {
			a.weak[sym] = true
		}
		return nil
	case ".ctor":
		if sym := strings.TrimSpace(rest); sym != "" {
			a.ctors = append(a.ctors, sym)
		}
		return nil
	case ".text":
		a.section = "text"
	case ".data":
		a.section = "data"
	case ".bss":
		a.section = "bss"
	case ".section":
		if strings.Contains(rest, "rodata") {
			a.section = "rodata"
		} else if strings.Contains(rest, "data") {
			a.section = "data"
		} else if strings.Contains(rest, "bss") {
			a.section = "bss"
		} else {
			a.section = "text"
		}
	case ".align", ".balign", ".p2align":
		n, err := strconv.Atoi(strings.TrimSpace(strings.Split(rest, ",")[0]))
		if err != nil || n < 1 {
			n = 1
		}
		if op == ".p2align" {
			n = 1 << uint(n)
		}
		switch a.section {
		case "rodata":
			for len(a.rdata)%n != 0 {
				a.rdata = append(a.rdata, 0)
			}
		case "data":
			for len(a.data)%n != 0 {
				a.data = append(a.data, 0)
			}
		default:
			for len(a.text)%n != 0 {
				a.text = append(a.text, 0x90)
			}
		}
	case ".string", ".asciz":
		s, err := unquoteAsmString(strings.TrimSpace(rest))
		if err != nil {
			return err
		}
		buf := a.curDataBuf()
		*buf = append(*buf, s...)
		*buf = append(*buf, 0)
	case ".ascii":
		s, err := unquoteAsmString(strings.TrimSpace(rest))
		if err != nil {
			return err
		}
		buf := a.curDataBuf()
		*buf = append(*buf, s...)
	case ".byte":
		buf := a.curDataBuf()
		for _, part := range strings.Split(rest, ",") {
			v, err := parseDataInt(strings.TrimSpace(part))
			if err != nil {
				return err
			}
			*buf = append(*buf, byte(v))
		}
	case ".short", ".word", ".value":
		buf := a.curDataBuf()
		for _, part := range strings.Split(rest, ",") {
			v, err := parseDataInt(strings.TrimSpace(part))
			if err != nil {
				return err
			}
			*buf = append(*buf, byte(v), byte(v>>8))
		}
	case ".long", ".int":
		buf := a.curDataBuf()
		for _, part := range strings.Split(rest, ",") {
			v, err := parseDataInt(strings.TrimSpace(part))
			if err != nil {
				return err
			}
			*buf = append(*buf, i32(int32(v))...)
		}
	case ".quad":
		buf := a.curDataBuf()
		for _, part := range strings.Split(rest, ",") {
			tok := strings.TrimSpace(part)
			if v, err := parseDataInt(tok); err == nil {
				*buf = append(*buf, i64(v)...)
			} else if isSymName(tok) {
				off := len(*buf)
				*buf = append(*buf, 0, 0, 0, 0, 0, 0, 0, 0)
				if a.section == "data" {
					a.dataRelocs = append(a.dataRelocs, Reloc{Off: off, Sym: tok, Kind: RelABS64})
				} else {
					return fmt.Errorf("symbol relocation in non-data section: %s", tok)
				}
			} else {
				return fmt.Errorf("invalid .quad value %q", tok)
			}
		}
	case ".zero", ".space":
		n, err := strconv.Atoi(strings.TrimSpace(strings.Split(rest, ",")[0]))
		if err != nil || n < 0 {
			return fmt.Errorf("invalid .zero size %q", rest)
		}
		buf := a.curDataBuf()
		*buf = append(*buf, make([]byte, n)...)
	case ".comm":
		parts := strings.Split(rest, ",")
		if len(parts) < 2 {
			return fmt.Errorf("invalid .comm %q", rest)
		}
		name := strings.TrimSpace(parts[0])
		sz, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || sz < 1 {
			sz = 8
		}
		a.bss[name] = sz
	default:
		return fmt.Errorf("unknown directive %s", op)
	}
	return nil
}

func parseDataInt(s string) (uint64, error) {
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		return strconv.ParseUint(s[2:], 16, 64)
	}
	if strings.HasPrefix(s, "-") {
		v, err := strconv.ParseInt(s, 0, 64)
		return uint64(v), err
	}
	return strconv.ParseUint(s, 0, 64)
}

func unquoteAsmString(s string) ([]byte, error) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return nil, fmt.Errorf("expected quoted string, got %q", s)
	}
	inner := s[1 : len(s)-1]
	var out []byte
	for i := 0; i < len(inner); i++ {
		if inner[i] != '\\' {
			out = append(out, inner[i])
			continue
		}
		i++
		if i >= len(inner) {
			break
		}
		switch inner[i] {
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'a':
			out = append(out, '\a')
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'v':
			out = append(out, '\v')
		case '\\':
			out = append(out, '\\')
		case '"':
			out = append(out, '"')
		case 'x':
			var v byte
			for j := 0; j < 2 && i+1 < len(inner); j++ {
				h := inner[i+1]
				d, ok := hexDigitByte(h)
				if !ok {
					break
				}
				v = v*16 + d
				i++
			}
			out = append(out, v)
		default:
			if inner[i] >= '0' && inner[i] <= '7' {
				v := inner[i] - '0'
				for j := 0; j < 2 && i+1 < len(inner); j++ {
					if inner[i+1] >= '0' && inner[i+1] <= '7' {
						v = v*8 + (inner[i+1] - '0')
						i++
					} else {
						break
					}
				}
				out = append(out, v)
			} else {
				out = append(out, inner[i])
			}
		}
	}
	return out, nil
}

func hexDigitByte(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func (a *assembler) emit(b ...byte) { a.text = append(a.text, b...) }

func (a *assembler) instr(line string, no int) error {
	hasLock := false
	if strings.HasPrefix(line, "lock ") || strings.HasPrefix(line, "lock\t") {
		hasLock = true
		line = strings.TrimSpace(line[5:])
	}
	op, rest, _ := strings.Cut(line, " ")
	if op == line {
		op, rest, _ = strings.Cut(line, "\t")
	}
	op = strings.TrimSpace(op)
	rest = strings.TrimSpace(rest)
	var args []string
	if rest != "" {
		args = splitArgs(rest)
	}
	enc, err := encode(op, args)
	if err != nil {
		return fmt.Errorf("line %d: %s: %v", no, line, err)
	}
	if hasLock {
		a.emit(0xF0)
	}
	base := len(a.text)
	a.emit(enc.Bytes...)
	for _, r := range enc.Rel {
		r.Off += base
		a.relocs = append(a.relocs, r)
	}
	return nil
}

func splitArgs(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

type encRes struct {
	Bytes []byte
	Rel   []Reloc
}

func encode(op string, args []string) (encRes, error) {
	switch op {
	case "pushq":
		return encodePushPop(true, args)
	case "popq":
		return encodePushPop(false, args)
	case "ret", "retq":
		return encRes{Bytes: []byte{0xC3}}, nil
	case "leave", "leaveq":
		return encRes{Bytes: []byte{0xC9}}, nil
	case "cqto", "cqo":
		return encRes{Bytes: []byte{0x48, 0x99}}, nil
	case "cltq", "cdqe":
		return encRes{Bytes: []byte{0x48, 0x98}}, nil
	case "nop":
		return encRes{Bytes: []byte{0x90}}, nil
	case "int3":
		return encRes{Bytes: []byte{0xCC}}, nil
	case "ud2":
		return encRes{Bytes: []byte{0x0F, 0x0B}}, nil
	case "mfence":
		return encRes{Bytes: []byte{0x0F, 0xAE, 0xF0}}, nil
	case "syscall":
		return encRes{Bytes: []byte{0x0F, 0x05}}, nil
	case "call", "callq":
		return encodeCall(args)
	case "jmp", "jmpq":
		return encodeJcc(0xE9, args)
	case "je", "jz":
		return encodeJcc(0x840F, args)
	case "jne", "jnz":
		return encodeJcc(0x850F, args)
	case "jl", "jnge":
		return encodeJcc(0x8C0F, args)
	case "jle", "jng":
		return encodeJcc(0x8E0F, args)
	case "jg", "jnle":
		return encodeJcc(0x8F0F, args)
	case "jge", "jnl":
		return encodeJcc(0x8D0F, args)
	case "jb", "jnae", "jc":
		return encodeJcc(0x820F, args)
	case "jbe", "jna":
		return encodeJcc(0x860F, args)
	case "ja", "jnbe":
		return encodeJcc(0x870F, args)
	case "jae", "jnb", "jnc":
		return encodeJcc(0x830F, args)
	case "movq":
		return encodeMov(8, args)
	case "movl":
		return encodeMov(4, args)
	case "movw":
		return encodeMov(2, args)
	case "movb":
		return encodeMov(1, args)
	case "leaq":
		return encodeLea(args)
	case "addq":
		return encodeALU(0x01, 0x00, 8, args)
	case "adcq":
		return encodeALU(0x11, 0x02, 8, args)
	case "subq":
		return encodeALU(0x29, 0x05, 8, args)
	case "sbbq":
		return encodeALU(0x19, 0x03, 8, args)
	case "addl":
		return encodeALU(0x01, 0x00, 4, args)
	case "subl":
		return encodeALU(0x29, 0x05, 4, args)
	case "andq":
		return encodeALU(0x21, 0x04, 8, args)
	case "andb":
		return encodeALU(0x20, 0x04, 1, args)
	case "orq":
		return encodeALU(0x09, 0x01, 8, args)
	case "orb":
		return encodeALU(0x08, 0x01, 1, args)
	case "xorq":
		return encodeALU(0x31, 0x06, 8, args)
	case "cmpq":
		return encodeALU(0x39, 0x07, 8, args)
	case "testq":
		return encodeTest(args)
	case "imulq":
		return encodeImul(8, args)
	case "imull":
		return encodeImul(4, args)
	case "mulq":
		return encodeF7Unary(4, args)
	case "divq":
		return encodeF7Unary(6, args)
	case "idivq":
		return encodeF7Unary(7, args)
	case "xchgq":
		return encodeXchg(8, args)
	case "xchgl":
		return encodeXchg(4, args)
	case "xchgw":
		return encodeXchg(2, args)
	case "xchgb":
		return encodeXchg(1, args)
	case "xaddq":
		return encodeTwoByteMem(8, 0xC1, args)
	case "xaddl":
		return encodeTwoByteMem(4, 0xC1, args)
	case "xaddw":
		return encodeTwoByteMem(2, 0xC1, args)
	case "xaddb":
		return encodeTwoByteMem(1, 0xC0, args)
	case "cmpxchgq":
		return encodeTwoByteMem(8, 0xB1, args)
	case "cmpxchgl":
		return encodeTwoByteMem(4, 0xB1, args)
	case "cmpxchgw":
		return encodeTwoByteMem(2, 0xB1, args)
	case "cmpxchgb":
		return encodeTwoByteMem(1, 0xB0, args)
	case "negq":
		return encodeF7Unary(3, args)
	case "notq":
		return encodeF7Unary(2, args)
	case "incq":
		return encodeFFUnary(0, args)
	case "decq":
		return encodeFFUnary(1, args)
	case "sete", "setz":
		return encodeSetcc(0x94, args)
	case "setne", "setnz":
		return encodeSetcc(0x95, args)
	case "setl", "setnge":
		return encodeSetcc(0x9C, args)
	case "setle", "setng":
		return encodeSetcc(0x9E, args)
	case "setg", "setnle":
		return encodeSetcc(0x9F, args)
	case "setge", "setnl":
		return encodeSetcc(0x9D, args)
	case "setb", "setnae":
		return encodeSetcc(0x92, args)
	case "seta", "setnbe":
		return encodeSetcc(0x97, args)
	case "setbe", "setna":
		return encodeSetcc(0x96, args)
	case "setae", "setnb":
		return encodeSetcc(0x93, args)
	case "seto":
		return encodeSetcc(0x90, args)
	case "setp":
		return encodeSetcc(0x9A, args)
	case "setnp":
		return encodeSetcc(0x9B, args)
	case "movzbq", "movzbl":
		return encodeMovExt(0xB6, 1, args)
	case "movzwq", "movzwl":
		return encodeMovExt(0xB7, 2, args)
	case "movsbq", "movsbl":
		return encodeMovExt(0xBE, 1, args)
	case "movswq", "movswl":
		return encodeMovExt(0xBF, 2, args)
	case "movslq":
		return encodeMovslq(args)
	case "movsd":
		return encodeMovScalar(true, args)
	case "movss":
		return encodeMovScalar(false, args)
	case "movapd":
		return encodeXMMRegReg(0x66, 0x28, args)
	case "movaps":
		return encodeXMMRegReg(0x00, 0x28, args)
	case "xorpd":
		return encodeXMMRegReg(0x66, 0x57, args)
	case "xorps":
		return encodeXMMRegReg(0x00, 0x57, args)
	case "addsd":
		return encodeXMMRegReg(0xF2, 0x58, args)
	case "subsd":
		return encodeXMMRegReg(0xF2, 0x5C, args)
	case "mulsd":
		return encodeXMMRegReg(0xF2, 0x59, args)
	case "divsd":
		return encodeXMMRegReg(0xF2, 0x5E, args)
	case "addss":
		return encodeXMMRegReg(0xF3, 0x58, args)
	case "subss":
		return encodeXMMRegReg(0xF3, 0x5C, args)
	case "mulss":
		return encodeXMMRegReg(0xF3, 0x59, args)
	case "divss":
		return encodeXMMRegReg(0xF3, 0x5E, args)
	case "ucomisd":
		return encodeXMMRegReg(0x66, 0x2E, args)
	case "ucomiss":
		return encodeXMMRegReg(0x00, 0x2E, args)
	case "cvtsi2sdq":
		return encodeCvtI2F(true, args)
	case "cvtsi2ssq":
		return encodeCvtI2F(false, args)
	case "cvttsd2siq":
		return encodeCvtF2I(true, args)
	case "cvttss2siq":
		return encodeCvtF2I(false, args)
	case "cvtsd2ss":
		return encodeXMMRegReg(0xF2, 0x5A, args)
	case "cvtss2sd":
		return encodeXMMRegReg(0xF3, 0x5A, args)
	case "shlq", "salq":
		return encodeShift(0x04, args)
	case "shrq":
		return encodeShift(0x05, args)
	case "sarq":
		return encodeShift(0x07, args)
	case "rolw":
		return encodeRolw(args)
	case "bswap", "bswapl", "bswapq":
		return encodeBswap(args)
	case "popcntq":
		return encodeBitScan(0xF3, 0xB8, args)
	case "bsfq":
		return encodeBitScan(0x00, 0xBC, args)
	case "bsrq":
		return encodeBitScan(0x00, 0xBD, args)
	}
	return encRes{}, fmt.Errorf("unknown instruction %s", op)
}

func encodePushPop(push bool, args []string) (encRes, error) {
	if len(args) != 1 {
		return encRes{}, fmt.Errorf("push/pop arity")
	}
	r, ok := parseReg(args[0])
	if !ok {
		return encRes{}, fmt.Errorf("invalid push/pop reg %q", args[0])
	}
	op := byte(0x50) + byte(r.n&7)
	if !push {
		op = 0x58 + byte(r.n&7)
	}
	if r.n >= 8 {
		return encRes{Bytes: []byte{0x41, op}}, nil
	}
	return encRes{Bytes: []byte{op}}, nil
}

func encodeCall(args []string) (encRes, error) {
	if len(args) != 1 {
		return encRes{}, fmt.Errorf("call arity")
	}
	a := args[0]
	if strings.HasPrefix(a, "*") {
		r, ok := parseReg(strings.TrimPrefix(a, "*"))
		if !ok {
			return encRes{}, fmt.Errorf("invalid indirect call %q", a)
		}
		var b []byte
		if r.n >= 8 {
			b = append(b, 0x41)
		}
		b = append(b, 0xFF, 0xC0|2<<3|byte(r.n&7))
		return encRes{Bytes: b}, nil
	}
	b := []byte{0xE8, 0, 0, 0, 0}
	return encRes{Bytes: b, Rel: []Reloc{{Off: 1, Sym: a, Kind: RelPC32}}}, nil
}

func encodeJcc(op int, args []string) (encRes, error) {
	if len(args) != 1 {
		return encRes{}, fmt.Errorf("jcc arity")
	}
	sym := args[0]
	if op == 0xE9 {
		b := []byte{0xE9, 0, 0, 0, 0}
		return encRes{Bytes: b, Rel: []Reloc{{Off: 1, Sym: sym, Kind: RelPC32}}}, nil
	}
	cc := byte(op >> 8)
	if cc == 0 {
		cc = byte(op)
	}
	b := []byte{0x0F, cc, 0, 0, 0, 0}
	return encRes{Bytes: b, Rel: []Reloc{{Off: 2, Sym: sym, Kind: RelPC32}}}, nil
}

func encodeSetcc(cc byte, args []string) (encRes, error) {
	if len(args) != 1 {
		return encRes{}, fmt.Errorf("setcc arity")
	}
	r, ok := parseReg(args[0])
	if !ok {
		return encRes{}, fmt.Errorf("invalid setcc reg %q", args[0])
	}
	var b []byte
	if r.n >= 8 {
		b = append(b, 0x41)
	} else if r.needsRex {
		b = append(b, 0x40)
	}
	b = append(b, 0x0F, cc, 0xC0|byte(r.n&7))
	return encRes{Bytes: b}, nil
}

func encodeMov(sz int, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("mov arity")
	}
	src, dst := args[0], args[1]
	if strings.HasPrefix(src, "$") {
		imm, err := parseImm(src)
		if err != nil {
			return encRes{}, err
		}
		if isReg(dst) {
			r, _ := parseReg(dst)
			return movImmReg(sz, r, imm)
		}
		m, ok := parseMem(dst)
		if !ok {
			return encRes{}, fmt.Errorf("invalid mov dest %q", dst)
		}
		return movImmMem(sz, m, imm)
	}
	if isReg(src) && isReg(dst) {
		sr, _ := parseReg(src)
		dr, _ := parseReg(dst)
		return movRegReg(sz, dr, sr)
	}
	if sz == 8 && isXMM(src) && isReg(dst) {
		x, _ := parseXMM(src)
		dr, _ := parseReg(dst)
		rex := rexByte(true, x >= 8, false, dr.n >= 8, false)
		return encRes{Bytes: []byte{0x66, rex, 0x0F, 0x7E, 0xC0 | byte(x&7)<<3 | byte(dr.n&7)}}, nil
	}
	if sz == 8 && isReg(src) && isXMM(dst) {
		sr, _ := parseReg(src)
		x, _ := parseXMM(dst)
		rex := rexByte(true, x >= 8, false, sr.n >= 8, false)
		return encRes{Bytes: []byte{0x66, rex, 0x0F, 0x6E, 0xC0 | byte(x&7)<<3 | byte(sr.n&7)}}, nil
	}
	if isReg(src) && isMem(dst) {
		sr, _ := parseReg(src)
		m, ok := parseMem(dst)
		if !ok {
			return encRes{}, fmt.Errorf("invalid mov mem %q", dst)
		}
		return movRegMem(sz, m, sr)
	}
	if isMem(src) && isReg(dst) {
		m, ok := parseMem(src)
		if !ok {
			return encRes{}, fmt.Errorf("invalid mov mem %q", src)
		}
		dr, _ := parseReg(dst)
		return movMemReg(sz, dr, m)
	}
	return encRes{}, fmt.Errorf("unsupported mov form %s -> %s", src, dst)
}

func movImmReg(sz int, r reg, imm int64) (encRes, error) {
	switch sz {
	case 8:
		rex := byte(0x48)
		if r.n >= 8 {
			rex |= 0x01
		}
		if imm >= -0x80000000 && imm <= 0x7fffffff {
			b := []byte{rex, 0xC7, 0xC0 | byte(r.n&7)}
			b = append(b, i32(int32(imm))...)
			return encRes{Bytes: b}, nil
		}
		b := []byte{rex, 0xB8 + byte(r.n&7)}
		b = append(b, i64(uint64(imm))...)
		return encRes{Bytes: b}, nil
	case 4:
		var b []byte
		if r.n >= 8 {
			b = append(b, 0x41)
		}
		b = append(b, 0xC7, 0xC0|byte(r.n&7))
		b = append(b, i32(int32(imm))...)
		return encRes{Bytes: b}, nil
	case 2:
		b := []byte{0x66}
		if r.n >= 8 {
			b = append(b, 0x41)
		}
		b = append(b, 0xC7, 0xC0|byte(r.n&7), byte(imm), byte(imm>>8))
		return encRes{Bytes: b}, nil
	case 1:
		var b []byte
		if r.n >= 8 {
			b = append(b, 0x41)
		} else if r.needsRex {
			b = append(b, 0x40)
		}
		b = append(b, 0xC6, 0xC0|byte(r.n&7), byte(imm))
		return encRes{Bytes: b}, nil
	}
	return encRes{}, fmt.Errorf("unsupported mov imm size %d", sz)
}

func movRegReg(sz int, dst, src reg) (encRes, error) {
	op := byte(0x89)
	if sz == 1 {
		op = 0x88
	}
	return encRes{Bytes: rexModRMReg(sz, op, src, dst)}, nil
}

func movRegMem(sz int, m mem, src reg) (encRes, error) {
	op := byte(0x89)
	if sz == 1 {
		op = 0x88
	}
	return encMemOp(sz, op, src.n, src.needsRex, m)
}

func movMemReg(sz int, dst reg, m mem) (encRes, error) {
	op := byte(0x8B)
	if sz == 1 {
		op = 0x8A
	}
	return encMemOp(sz, op, dst.n, dst.needsRex, m)
}

func movImmMem(sz int, m mem, imm int64) (encRes, error) {
	if sz == 8 && (imm < -0x80000000 || imm > 0x7fffffff) {
		return encRes{}, fmt.Errorf("64-bit immediate %d out of int32 range for memory store", imm)
	}
	op := byte(0xC7)
	if sz == 1 {
		op = 0xC6
	}
	er, err := encMemOp(sz, op, 0, false, m)
	if err != nil {
		return er, err
	}
	switch sz {
	case 1:
		er.Bytes = append(er.Bytes, byte(imm))
	case 2:
		er.Bytes = append(er.Bytes, byte(imm), byte(imm>>8))
	default:
		er.Bytes = append(er.Bytes, i32(int32(imm))...)
	}
	return er, nil
}

func encodeLea(args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("lea arity")
	}
	m, ok := parseMem(args[0])
	if !ok {
		return encRes{}, fmt.Errorf("invalid lea mem %q", args[0])
	}
	d, ok := parseReg(args[1])
	if !ok {
		return encRes{}, fmt.Errorf("invalid lea reg %q", args[1])
	}
	return encMemOp(8, 0x8D, d.n, false, m)
}

func encodeALU(opReg, opImmExt byte, sz int, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("alu arity")
	}
	src, dst := args[0], args[1]
	if strings.HasPrefix(src, "$") {
		imm, err := parseImm(src)
		if err != nil {
			return encRes{}, err
		}
		if imm < -0x80000000 || imm > 0x7fffffff {
			return encRes{}, fmt.Errorf("immediate %d out of 32-bit range", imm)
		}
		r, ok := parseReg(dst)
		if !ok {
			return encRes{}, fmt.Errorf("invalid alu dest %q", dst)
		}
		rex := rexByte(sz == 8, false, false, r.n >= 8, r.needsRex)
		var b []byte
		if rex != 0 {
			b = append(b, rex)
		}
		if imm >= -128 && imm <= 127 {
			b = append(b, 0x83, 0xC0|opImmExt<<3|byte(r.n&7), byte(imm))
			return encRes{Bytes: b}, nil
		}
		b = append(b, 0x81, 0xC0|opImmExt<<3|byte(r.n&7))
		b = append(b, i32(int32(imm))...)
		return encRes{Bytes: b}, nil
	}
	if isReg(src) && isReg(dst) {
		sr, _ := parseReg(src)
		dr, _ := parseReg(dst)
		return encRes{Bytes: rexModRMReg(sz, opReg, sr, dr)}, nil
	}
	if isMem(src) && isReg(dst) {
		m, ok := parseMem(src)
		if !ok {
			return encRes{}, fmt.Errorf("invalid alu mem %q", src)
		}
		dr, _ := parseReg(dst)
		return encMemOp(sz, opReg+2, dr.n, dr.needsRex, m)
	}
	return encRes{}, fmt.Errorf("unsupported alu form %s, %s", src, dst)
}

func encodeXchg(sz int, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("xchg arity")
	}
	op := byte(0x87)
	if sz == 1 {
		op = 0x86
	}
	if isReg(args[0]) && isMem(args[1]) {
		sr, _ := parseReg(args[0])
		m, ok := parseMem(args[1])
		if !ok {
			return encRes{}, fmt.Errorf("invalid xchg mem %q", args[1])
		}
		return encMemOp(sz, op, sr.n, sr.needsRex, m)
	}
	if isMem(args[0]) && isReg(args[1]) {
		m, ok := parseMem(args[0])
		if !ok {
			return encRes{}, fmt.Errorf("invalid xchg mem %q", args[0])
		}
		dr, _ := parseReg(args[1])
		return encMemOp(sz, op, dr.n, dr.needsRex, m)
	}
	if isReg(args[0]) && isReg(args[1]) {
		sr, _ := parseReg(args[0])
		dr, _ := parseReg(args[1])
		return encRes{Bytes: rexModRMReg(sz, op, sr, dr)}, nil
	}
	return encRes{}, fmt.Errorf("unsupported xchg form %s, %s", args[0], args[1])
}

func encodeTwoByteMem(sz int, op2 byte, args []string) (encRes, error) {
	if len(args) != 2 || !isReg(args[0]) || !isMem(args[1]) {
		return encRes{}, fmt.Errorf("expected reg, mem operands")
	}
	sr, _ := parseReg(args[0])
	m, ok := parseMem(args[1])
	if !ok {
		return encRes{}, fmt.Errorf("invalid mem %q", args[1])
	}
	var b []byte
	if sz == 2 {
		b = append(b, 0x66)
	}
	if m.rip {
		rex := rexByte(sz == 8, sr.n >= 8, false, false, sz == 1 && sr.needsRex)
		if rex != 0 {
			b = append(b, rex)
		}
		b = append(b, 0x0F, op2, byte(0x05|(sr.n&7)<<3), 0, 0, 0, 0)
		return encRes{Bytes: b, Rel: []Reloc{{Off: len(b) - 4, Sym: m.sym, Kind: RelPC32}}}, nil
	}
	rex := rexByte(sz == 8, sr.n >= 8, false, m.base >= 8, sz == 1 && sr.needsRex)
	mb, err := modrmMem(sr.n, m)
	if err != nil {
		return encRes{}, err
	}
	if rex != 0 {
		b = append(b, rex)
	}
	b = append(b, 0x0F, op2)
	b = append(b, mb...)
	return encRes{Bytes: b}, nil
}

func encodeTest(args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("test arity")
	}
	sr, ok1 := parseReg(args[0])
	dr, ok2 := parseReg(args[1])
	if !ok1 || !ok2 {
		return encRes{}, fmt.Errorf("invalid test regs")
	}
	return encRes{Bytes: rexModRMReg(8, 0x85, sr, dr)}, nil
}

func encodeImul(sz int, args []string) (encRes, error) {
	if len(args) == 1 {
		return encodeF7Unary(5, args)
	}
	if len(args) == 2 && strings.HasPrefix(args[0], "$") {
		imm, err := parseImm(args[0])
		if err != nil {
			return encRes{}, err
		}
		r, ok := parseReg(args[1])
		if !ok {
			return encRes{}, fmt.Errorf("invalid imul reg %q", args[1])
		}
		rex := rexByte(sz == 8, r.n >= 8, false, r.n >= 8, false)
		mod := 0xC0 | byte(r.n&7)<<3 | byte(r.n&7)
		var b []byte
		if rex != 0 {
			b = append(b, rex)
		}
		if imm >= -128 && imm <= 127 {
			b = append(b, 0x6B, mod, byte(imm))
			return encRes{Bytes: b}, nil
		}
		b = append(b, 0x69, mod)
		b = append(b, i32(int32(imm))...)
		return encRes{Bytes: b}, nil
	}
	if len(args) == 2 && isReg(args[0]) && isReg(args[1]) {
		sr, _ := parseReg(args[0])
		dr, _ := parseReg(args[1])
		rex := rexByte(sz == 8, dr.n >= 8, false, sr.n >= 8, false)
		var b []byte
		if rex != 0 {
			b = append(b, rex)
		}
		b = append(b, 0x0F, 0xAF, 0xC0|byte(dr.n&7)<<3|byte(sr.n&7))
		return encRes{Bytes: b}, nil
	}
	return encRes{}, fmt.Errorf("unsupported imul form")
}

func encodeF7Unary(ext byte, args []string) (encRes, error) {
	if len(args) != 1 {
		return encRes{}, fmt.Errorf("unary arity")
	}
	r, ok := parseReg(args[0])
	if !ok {
		return encRes{}, fmt.Errorf("invalid reg %q", args[0])
	}
	rex := rexByte(true, false, false, r.n >= 8, false)
	return encRes{Bytes: []byte{rex, 0xF7, 0xC0 | ext<<3 | byte(r.n&7)}}, nil
}

func encodeFFUnary(ext byte, args []string) (encRes, error) {
	if len(args) != 1 {
		return encRes{}, fmt.Errorf("inc/dec arity")
	}
	r, ok := parseReg(args[0])
	if !ok {
		return encRes{}, fmt.Errorf("invalid reg %q", args[0])
	}
	rex := rexByte(true, false, false, r.n >= 8, false)
	return encRes{Bytes: []byte{rex, 0xFF, 0xC0 | ext<<3 | byte(r.n&7)}}, nil
}

// encodeMovExt encodes 0F B6 (movzbq), 0F B7 (movzwq), 0F BE (movsbq), 0F BF (movswq)
// for both register and memory (including RIP-relative) sources.
func encodeMovExt(op2 byte, srcSz int, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("movzx/movsx arity")
	}
	dr, ok := parseReg(args[1])
	if !ok {
		return encRes{}, fmt.Errorf("invalid dst reg %q", args[1])
	}
	if isMem(args[0]) {
		m, ok := parseMem(args[0])
		if !ok {
			return encRes{}, fmt.Errorf("invalid mem %q", args[0])
		}
		rex := rexByte(true, dr.n >= 8, false, !m.rip && m.base >= 8, false)
		if m.rip {
			b := []byte{rex, 0x0F, op2, byte(0x05 | (dr.n&7)<<3), 0, 0, 0, 0}
			return encRes{Bytes: b, Rel: []Reloc{{Off: len(b) - 4, Sym: m.sym, Kind: RelPC32}}}, nil
		}
		mb, err := modrmMem(dr.n, m)
		if err != nil {
			return encRes{}, err
		}
		b := []byte{rex, 0x0F, op2}
		b = append(b, mb...)
		return encRes{Bytes: b}, nil
	}
	sr, ok := parseReg(args[0])
	if !ok {
		return encRes{}, fmt.Errorf("invalid src reg %q", args[0])
	}
	rex := rexByte(true, dr.n >= 8, false, sr.n >= 8, srcSz == 1 && sr.needsRex)
	return encRes{Bytes: []byte{rex, 0x0F, op2, 0xC0 | byte(dr.n&7)<<3 | byte(sr.n&7)}}, nil
}

// encodeMovslq encodes REX.W 63 /r (MOVSXD r64, r/m32) for reg or mem sources.
func encodeMovslq(args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("movslq arity")
	}
	dr, ok := parseReg(args[1])
	if !ok {
		return encRes{}, fmt.Errorf("invalid dst reg %q", args[1])
	}
	if isMem(args[0]) {
		m, ok := parseMem(args[0])
		if !ok {
			return encRes{}, fmt.Errorf("invalid mem %q", args[0])
		}
		return encMemOp(8, 0x63, dr.n, false, m)
	}
	sr, ok := parseReg(args[0])
	if !ok {
		return encRes{}, fmt.Errorf("invalid src reg %q", args[0])
	}
	rex := rexByte(true, dr.n >= 8, false, sr.n >= 8, false)
	return encRes{Bytes: []byte{rex, 0x63, 0xC0 | byte(dr.n&7)<<3 | byte(sr.n&7)}}, nil
}

func encodeMovScalar(sd bool, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("movsd/movss arity")
	}
	if isMem(args[0]) && isXMM(args[1]) {
		m, ok := parseMem(args[0])
		if !ok {
			return encRes{}, fmt.Errorf("invalid mem %q", args[0])
		}
		x, ok := parseXMM(args[1])
		if !ok {
			return encRes{}, fmt.Errorf("invalid xmm %q", args[1])
		}
		return encXMMMem(sd, false, x, m)
	}
	if isXMM(args[0]) && isMem(args[1]) {
		x, ok := parseXMM(args[0])
		if !ok {
			return encRes{}, fmt.Errorf("invalid xmm %q", args[0])
		}
		m, ok := parseMem(args[1])
		if !ok {
			return encRes{}, fmt.Errorf("invalid mem %q", args[1])
		}
		return encXMMMem(sd, true, x, m)
	}
	if isXMM(args[0]) && isXMM(args[1]) {
		pfx := byte(0xF3)
		if sd {
			pfx = 0xF2
		}
		return encodeXMMRegReg(pfx, 0x10, args)
	}
	return encRes{}, fmt.Errorf("unsupported movsd/movss form %s, %s", args[0], args[1])
}

func encXMMMem(sd, store bool, x int, m mem) (encRes, error) {
	pfx := byte(0xF3)
	if sd {
		pfx = 0xF2
	}
	op := byte(0x10)
	if store {
		op = 0x11
	}
	rex := rexByte(false, x >= 8, false, !m.rip && m.base >= 8, false)
	b := []byte{pfx}
	if rex != 0 {
		b = append(b, rex)
	}
	b = append(b, 0x0F, op)
	if m.rip {
		b = append(b, byte(0x05|(x&7)<<3), 0, 0, 0, 0)
		return encRes{Bytes: b, Rel: []Reloc{{Off: len(b) - 4, Sym: m.sym, Kind: RelPC32}}}, nil
	}
	mb, err := modrmMem(x, m)
	if err != nil {
		return encRes{}, err
	}
	b = append(b, mb...)
	return encRes{Bytes: b}, nil
}

// encodeXMMRegReg encodes [pfx] [REX] 0F op2 /r where AT&T args[0]=src (rm), args[1]=dst (reg).
func encodeXMMRegReg(pfx, op2 byte, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("xmm op arity")
	}
	s, ok1 := parseXMM(args[0])
	d, ok2 := parseXMM(args[1])
	if !ok1 || !ok2 {
		return encRes{}, fmt.Errorf("invalid xmm regs %q, %q", args[0], args[1])
	}
	var b []byte
	if pfx != 0 {
		b = append(b, pfx)
	}
	if rex := rexByte(false, d >= 8, false, s >= 8, false); rex != 0 {
		b = append(b, rex)
	}
	b = append(b, 0x0F, op2, 0xC0|byte(d&7)<<3|byte(s&7))
	return encRes{Bytes: b}, nil
}

func encodeCvtI2F(sd bool, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("cvtsi2f arity")
	}
	sr, ok1 := parseReg(args[0])
	d, ok2 := parseXMM(args[1])
	if !ok1 || !ok2 {
		return encRes{}, fmt.Errorf("invalid cvtsi2f operands %q, %q", args[0], args[1])
	}
	pfx := byte(0xF3)
	if sd {
		pfx = 0xF2
	}
	rex := rexByte(true, d >= 8, false, sr.n >= 8, false)
	return encRes{Bytes: []byte{pfx, rex, 0x0F, 0x2A, 0xC0 | byte(d&7)<<3 | byte(sr.n&7)}}, nil
}

func encodeCvtF2I(sd bool, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("cvttf2i arity")
	}
	s, ok1 := parseXMM(args[0])
	dr, ok2 := parseReg(args[1])
	if !ok1 || !ok2 {
		return encRes{}, fmt.Errorf("invalid cvttf2i operands %q, %q", args[0], args[1])
	}
	pfx := byte(0xF3)
	if sd {
		pfx = 0xF2
	}
	rex := rexByte(true, dr.n >= 8, false, s >= 8, false)
	return encRes{Bytes: []byte{pfx, rex, 0x0F, 0x2C, 0xC0 | byte(dr.n&7)<<3 | byte(s&7)}}, nil
}

func encodeShift(ext byte, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("shift arity")
	}
	d, ok := parseReg(args[1])
	if !ok {
		return encRes{}, fmt.Errorf("invalid shift dst %q", args[1])
	}
	rex := rexByte(true, false, false, d.n >= 8, false)
	if args[0] == "%cl" || args[0] == "%ecx" || args[0] == "%rcx" {
		return encRes{Bytes: []byte{rex, 0xD3, 0xC0 | ext<<3 | byte(d.n&7)}}, nil
	}
	if strings.HasPrefix(args[0], "$") {
		imm, err := parseImm(args[0])
		if err != nil {
			return encRes{}, err
		}
		return encRes{Bytes: []byte{rex, 0xC1, 0xC0 | ext<<3 | byte(d.n&7), byte(imm)}}, nil
	}
	return encRes{}, fmt.Errorf("unsupported shift form %s, %s", args[0], args[1])
}

func encodeRolw(args []string) (encRes, error) {
	if len(args) != 2 || !strings.HasPrefix(args[0], "$") {
		return encRes{}, fmt.Errorf("rolw form")
	}
	imm, err := parseImm(args[0])
	if err != nil {
		return encRes{}, err
	}
	d, ok := parseReg(args[1])
	if !ok {
		return encRes{}, fmt.Errorf("invalid rolw reg %q", args[1])
	}
	b := []byte{0x66}
	if d.n >= 8 {
		b = append(b, 0x41)
	}
	b = append(b, 0xC1, 0xC0|byte(d.n&7), byte(imm))
	return encRes{Bytes: b}, nil
}

func encodeBswap(args []string) (encRes, error) {
	if len(args) != 1 {
		return encRes{}, fmt.Errorf("bswap arity")
	}
	r, ok := parseReg(args[0])
	if !ok {
		return encRes{}, fmt.Errorf("invalid bswap reg %q", args[0])
	}
	var b []byte
	if rex := rexByte(r.sz == 8, false, false, r.n >= 8, false); rex != 0 {
		b = append(b, rex)
	}
	b = append(b, 0x0F, 0xC8+byte(r.n&7))
	return encRes{Bytes: b}, nil
}

func encodeBitScan(pfx, op2 byte, args []string) (encRes, error) {
	if len(args) != 2 {
		return encRes{}, fmt.Errorf("bitscan arity")
	}
	sr, ok1 := parseReg(args[0])
	dr, ok2 := parseReg(args[1])
	if !ok1 || !ok2 {
		return encRes{}, fmt.Errorf("invalid bitscan regs")
	}
	var b []byte
	if pfx != 0 {
		b = append(b, pfx)
	}
	b = append(b, rexByte(true, dr.n >= 8, false, sr.n >= 8, false), 0x0F, op2, 0xC0|byte(dr.n&7)<<3|byte(sr.n&7))
	return encRes{Bytes: b}, nil
}

type reg struct {
	n        int
	sz       int
	needsRex bool // true for spl/bpl/sil/dil
}

var regTable = map[string]reg{
	"al": {0, 1, false}, "cl": {1, 1, false}, "dl": {2, 1, false}, "bl": {3, 1, false},
	"spl": {4, 1, true}, "bpl": {5, 1, true}, "sil": {6, 1, true}, "dil": {7, 1, true},
	"ah": {4, 1, false}, "ch": {5, 1, false}, "dh": {6, 1, false}, "bh": {7, 1, false},
	"r8b": {8, 1, true}, "r9b": {9, 1, true}, "r10b": {10, 1, true}, "r11b": {11, 1, true},
	"r12b": {12, 1, true}, "r13b": {13, 1, true}, "r14b": {14, 1, true}, "r15b": {15, 1, true},
	"ax": {0, 2, false}, "cx": {1, 2, false}, "dx": {2, 2, false}, "bx": {3, 2, false},
	"sp": {4, 2, false}, "bp": {5, 2, false}, "si": {6, 2, false}, "di": {7, 2, false},
	"r8w": {8, 2, false}, "r9w": {9, 2, false}, "r10w": {10, 2, false}, "r11w": {11, 2, false},
	"r12w": {12, 2, false}, "r13w": {13, 2, false}, "r14w": {14, 2, false}, "r15w": {15, 2, false},
	"eax": {0, 4, false}, "ecx": {1, 4, false}, "edx": {2, 4, false}, "ebx": {3, 4, false},
	"esp": {4, 4, false}, "ebp": {5, 4, false}, "esi": {6, 4, false}, "edi": {7, 4, false},
	"r8d": {8, 4, false}, "r9d": {9, 4, false}, "r10d": {10, 4, false}, "r11d": {11, 4, false},
	"r12d": {12, 4, false}, "r13d": {13, 4, false}, "r14d": {14, 4, false}, "r15d": {15, 4, false},
	"rax": {0, 8, false}, "rcx": {1, 8, false}, "rdx": {2, 8, false}, "rbx": {3, 8, false},
	"rsp": {4, 8, false}, "rbp": {5, 8, false}, "rsi": {6, 8, false}, "rdi": {7, 8, false},
	"r8": {8, 8, false}, "r9": {9, 8, false}, "r10": {10, 8, false}, "r11": {11, 8, false},
	"r12": {12, 8, false}, "r13": {13, 8, false}, "r14": {14, 8, false}, "r15": {15, 8, false},
}

func parseReg(s string) (reg, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "%") {
		return reg{}, false
	}
	r, ok := regTable[s[1:]]
	return r, ok
}

func isReg(s string) bool { _, ok := parseReg(s); return ok }
func isXMM(s string) bool { _, ok := parseXMM(s); return ok }

func parseXMM(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "%xmm") {
		return 0, false
	}
	n, err := strconv.Atoi(s[4:])
	if err != nil || n < 0 || n > 15 {
		return 0, false
	}
	return n, true
}

type mem struct {
	disp int32
	base int
	rip  bool
	sym  string
}

func isMem(s string) bool {
	return strings.Contains(s, "(") && strings.Contains(s, ")")
}

func parseMem(s string) (mem, bool) {
	s = strings.TrimSpace(s)
	i := strings.Index(s, "(")
	if i < 0 || !strings.HasSuffix(s, ")") {
		return mem{}, false
	}
	dispS := strings.TrimSpace(s[:i])
	inner := strings.TrimSpace(s[i+1 : len(s)-1])
	m := mem{base: -1}
	if dispS != "" {
		if isSymName(dispS) {
			m.sym = dispS
		} else {
			n, err := strconv.ParseInt(dispS, 0, 32)
			if err != nil {
				m.sym = dispS
			} else {
				m.disp = int32(n)
			}
		}
	}
	if inner == "%rip" {
		m.rip = true
		return m, true
	}
	r, ok := parseReg(inner)
	if !ok {
		return mem{}, false
	}
	m.base = r.n
	return m, true
}

func parseImm(s string) (int64, error) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "$"))
	n, err := strconv.ParseInt(s, 0, 64)
	if err == nil {
		return n, nil
	}
	u, err2 := strconv.ParseUint(s, 0, 64)
	if err2 == nil {
		return int64(u), nil
	}
	return 0, fmt.Errorf("invalid immediate %q", s)
}

func rexByte(w, r, x, b, force bool) byte {
	var v byte
	if w {
		v |= 0x08
	}
	if r {
		v |= 0x04
	}
	if x {
		v |= 0x02
	}
	if b {
		v |= 0x01
	}
	if v != 0 || force {
		return 0x40 | v
	}
	return 0
}

func rexModRMReg(sz int, op byte, regOp, rmOp reg) []byte {
	rex := rexByte(sz == 8, regOp.n >= 8, false, rmOp.n >= 8, sz == 1 && (regOp.needsRex || rmOp.needsRex))
	mod := byte(0xC0) | byte(regOp.n&7)<<3 | byte(rmOp.n&7)
	var b []byte
	if sz == 2 {
		b = append(b, 0x66)
	}
	if rex != 0 {
		b = append(b, rex)
	}
	b = append(b, op, mod)
	return b
}

func encMemOp(sz int, op byte, regn int, forceRex bool, m mem) (encRes, error) {
	var b []byte
	if sz == 2 {
		b = append(b, 0x66)
	}
	if m.rip {
		rex := rexByte(sz == 8, regn >= 8, false, false, sz == 1 && forceRex)
		if rex != 0 {
			b = append(b, rex)
		}
		b = append(b, op, byte(0x05|(regn&7)<<3), 0, 0, 0, 0)
		return encRes{Bytes: b, Rel: []Reloc{{Off: len(b) - 4, Sym: m.sym, Kind: RelPC32}}}, nil
	}
	rex := rexByte(sz == 8, regn >= 8, false, m.base >= 8, sz == 1 && forceRex)
	mb, err := modrmMem(regn, m)
	if err != nil {
		return encRes{}, err
	}
	if rex != 0 {
		b = append(b, rex)
	}
	b = append(b, op)
	b = append(b, mb...)
	return encRes{Bytes: b}, nil
}

func modrmMem(regn int, m mem) ([]byte, error) {
	regf := byte(regn & 7)
	rm := byte(m.base & 7)
	if rm == 4 { // rsp or r12: requires SIB
		return sibDisp(regf, m.disp)
	}
	if rm == 5 { // rbp or r13: mod=00 is RIP-relative, so must use disp8/disp32
		if m.disp >= -128 && m.disp <= 127 {
			return []byte{0x40 | regf<<3 | rm, byte(m.disp)}, nil
		}
		b := []byte{0x80 | regf<<3 | rm}
		b = append(b, i32(m.disp)...)
		return b, nil
	}
	if m.disp == 0 {
		return []byte{0x00 | regf<<3 | rm}, nil
	}
	if m.disp >= -128 && m.disp <= 127 {
		return []byte{0x40 | regf<<3 | rm, byte(m.disp)}, nil
	}
	b := []byte{0x80 | regf<<3 | rm}
	b = append(b, i32(m.disp)...)
	return b, nil
}

func sibDisp(regf byte, disp int32) ([]byte, error) {
	const sib byte = 0x24 // scale=1, index=none(4), base=rsp/r12(4)
	if disp == 0 {
		return []byte{0x00 | regf<<3 | 4, sib}, nil
	}
	if disp >= -128 && disp <= 127 {
		return []byte{0x40 | regf<<3 | 4, sib, byte(disp)}, nil
	}
	b := []byte{0x80 | regf<<3 | 4, sib}
	b = append(b, i32(disp)...)
	return b, nil
}

func i32(v int32) []byte {
	u := uint32(v)
	return []byte{byte(u), byte(u >> 8), byte(u >> 16), byte(u >> 24)}
}

func i64(u uint64) []byte {
	b := make([]byte, 8)
	for i := 0; i < 8; i++ {
		b[i] = byte(u >> (8 * i))
	}
	return b
}

func isSymName(s string) bool {
	if s == "" {
		return false
	}
	c := s[0]
	return c == '.' || c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func (a *assembler) patch() error {
	var keep []Reloc
	for _, r := range a.relocs {
		off, ok := a.labels[r.Sym]
		if ok && r.Kind == RelPC32 && r.Off+4 <= len(a.text) {
			delta := int64(off) - int64(r.Off+4)
			if delta < -0x80000000 || delta > 0x7fffffff {
				return fmt.Errorf("PC32 relocation overflow for %s", r.Sym)
			}
			copy(a.text[r.Off:r.Off+4], i32(int32(delta)))
			continue
		}
		keep = append(keep, r)
	}
	a.relocs = keep
	return nil
}

// SortedBssNames returns BSS symbol names in deterministic sorted order.
func (o *Object) SortedBssNames() []string {
	names := make([]string, 0, len(o.Bss))
	for n := range o.Bss {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
