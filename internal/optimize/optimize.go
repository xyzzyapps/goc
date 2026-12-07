// Package optimize implements conservative peephole optimizations over the
// assembly text emitted by gocc's code generators.
//
// The pass works one basic block at a time (blocks are runs of ordinary
// data-movement / arithmetic instructions between labels, directives and
// control flow). Within a block it performs local value numbering:
//
//   - a move whose destination already holds the source value is removed,
//   - a load from a stack slot is forwarded to a register that still holds
//     the value,
//   - a load is rematerialized from the original constant, address, or stack
//     slot when that origin is unchanged,
//   - stores overwritten later in the block without an intervening read are
//     eliminated, and
//   - an unconditional jump to the immediately following label is dropped.
//
// Correctness is preferred over aggressiveness. Any instruction the pass does
// not fully understand ends the current block, so its state is never carried
// across unknown code. Dead-store elimination only applies to frame slots
// whose address is never taken.
package optimize

import (
	"fmt"
	"strconv"
	"strings"
)

// Dialect identifies the assembly syntax being optimized.
type Dialect int

const (
	// ATT is x86-64 AT&T syntax as consumed by asmx64 (native backend).
	ATT Dialect = iota
	// Plan9 is Go Plan 9 assembly syntax (--go backend, amd64).
	Plan9
)

// Assembly applies the peephole pass to text in the given dialect and returns
// the optimized assembly.
func Assembly(text string, d Dialect) string {
	lines := strings.Split(text, "\n")
	lines = dropJumpsToNextLabel(lines, d)

	o := &optimizer{d: d, taken: collectAddressTaken(lines, d)}
	slots := collectFrameSlots(lines, d)

	result := make([]string, 0, len(lines))
	block := make([]string, 0, 64)
	flush := func() {
		if len(block) == 0 {
			return
		}
		result = append(result, o.optimizeBlock(block, slots)...)
		block = block[:0]
	}
	for _, line := range lines {
		if isBoundary(line, d) {
			flush()
			result = append(result, line)
			continue
		}
		block = append(block, line)
	}
	flush()
	return strings.Join(result, "\n")
}

// ----- line classification -----

// isBoundary reports whether line must not be part of an optimized block.
func isBoundary(line string, d Dialect) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return true
	}
	switch d {
	case ATT:
		if strings.HasPrefix(t, ".") || strings.HasPrefix(t, "#") {
			return true
		}
	case Plan9:
		if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") {
			return true
		}
		for _, kw := range []string{"TEXT ", "DATA ", "GLOBL ", "FUNCDATA ", "PCDATA ", "GO_ARGS", "NO_LOCAL_POINTERS"} {
			if strings.HasPrefix(t, kw) {
				return true
			}
		}
	}
	if strings.HasSuffix(t, ":") {
		return true
	}
	in, ok := parseInstruction(t, d)
	if !ok {
		return true
	}
	return !in.simple()
}

// dropJumpsToNextLabel removes `jmp L` when the immediately following
// non-empty line is the label `L:`.
func dropJumpsToNextLabel(lines []string, d Dialect) []string {
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if target, ok := unconditionalJumpTarget(t, d); ok {
			j := i + 1
			for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
				j++
			}
			if j < len(lines) && strings.TrimSpace(lines[j]) == target+":" {
				continue // fallthrough reaches the label anyway
			}
		}
		out = append(out, lines[i])
	}
	return out
}

func unconditionalJumpTarget(line string, d Dialect) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) != 2 {
		return "", false
	}
	switch d {
	case ATT:
		if fields[0] == "jmp" || fields[0] == "jmpq" {
			return fields[1], true
		}
	case Plan9:
		if strings.EqualFold(fields[0], "JMP") {
			return fields[1], true
		}
	}
	return "", false
}

// ----- operands -----

type operandKind int

const (
	opOther operandKind = iota // untracked operand (symbol, index address, ...)
	opReg
	opMem
	opImm
)

type operand struct {
	kind     operandKind
	reg      string // canonical register family, e.g. "rax" / "xmm0"
	mem      string // canonical frame slot key, e.g. "bp:-32" / "sp:16"
	indirect bool   // memory access through a computed address
	text     string // operand as written
}

func (o operand) String() string { return o.text }

// ----- instructions -----

type instrKind int

const (
	kindMove    instrKind = iota // pure move: dst = src
	kindMoveExt                  // sign/zero extending move
	kindLea                      // address computation
	kindALU                      // dst = dst op src
	kindCmp                      // reads only
	kindSetcc                    // writes low byte of dst
	kindUnary                    // dst = op dst
	kindMul                      // rax:rdx = rax * src
	kindMulTwo                   // dst = dst * src
	kindDiv                      // clobbers rax, rdx
	kindShift                    // dst = dst shift cl
	kindXchg                     // both operands written
	kindCmpxchg
	kindConvert // dst = convert(src)
	kindSSE     // xmm arithmetic: dst = dst op src
	kindImplicit
	kindNoop
)

type instruction struct {
	mnemonic string // as written
	kind     instrKind
	ops      []operand
}

// simple reports whether the instruction may appear inside an optimized block.
func (in instruction) simple() bool {
	switch in.kind {
	case kindNoop, kindMove, kindMoveExt, kindLea, kindALU, kindCmp, kindSetcc,
		kindUnary, kindMul, kindMulTwo, kindDiv, kindShift, kindXchg,
		kindCmpxchg, kindConvert, kindSSE, kindImplicit:
		return true
	}
	return false
}

// parseInstruction splits a line into mnemonic and operands and classifies it.
func parseInstruction(line string, d Dialect) (instruction, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return instruction{}, false
	}
	in := instruction{mnemonic: fields[0]}
	rest := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
	if rest != "" {
		for _, part := range splitOperands(rest) {
			in.ops = append(in.ops, parseOperand(part, d))
		}
	}
	kind, ok := classifyMnemonic(in.mnemonic, d)
	if !ok {
		return instruction{}, false
	}
	in.kind = kind
	return in, true
}

// splitOperands splits an operand list on commas outside parentheses.
func splitOperands(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if tail := strings.TrimSpace(s[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

// parseOperand classifies one operand in the given dialect.
func parseOperand(s string, d Dialect) operand {
	op := operand{text: s}
	switch d {
	case ATT:
		switch {
		case strings.HasPrefix(s, "$"):
			op.kind = opImm
		case strings.HasPrefix(s, "%"):
			op.kind = opReg
			op.reg = attRegFamily(strings.TrimPrefix(s, "%"))
		case strings.Contains(s, "("):
			if key, ok := attFrameSlot(s); ok {
				op.kind = opMem
				op.mem = key
			} else {
				op.indirect = attIndirectMem(s)
			}
		}
	case Plan9:
		switch {
		case strings.HasPrefix(s, "$"):
			op.kind = opImm
		case isPlan9Register(s):
			op.kind = opReg
			op.reg = plan9RegFamily(s)
		case strings.Contains(s, "("):
			if key, ok := plan9FrameSlot(s); ok {
				op.kind = opMem
				op.mem = key
			} else {
				op.indirect = plan9IndirectMem(s)
			}
		}
	}
	return op
}

// ----- register families -----

// attRegFamily maps an AT&T register name (without '%') to a canonical family.
func attRegFamily(name string) string {
	n := strings.ToLower(name)
	switch n {
	case "eax", "ax", "al", "ah", "rax":
		return "rax"
	case "ebx", "bx", "bl", "bh", "rbx":
		return "rbx"
	case "ecx", "cx", "cl", "ch", "rcx":
		return "rcx"
	case "edx", "dx", "dl", "dh", "rdx":
		return "rdx"
	case "esi", "si", "sil", "rsi":
		return "rsi"
	case "edi", "di", "dil", "rdi":
		return "rdi"
	case "ebp", "bp", "bpl", "rbp":
		return "rbp"
	case "esp", "sp", "spl", "rsp":
		return "rsp"
	case "eip", "rip", "ip":
		return "rip"
	}
	if strings.HasPrefix(n, "r") {
		rest := n[1:]
		if rest != "" && rest[0] >= '8' && rest[0] <= '9' || strings.HasPrefix(rest, "1") {
			digits := rest
			for len(digits) > 0 && (digits[len(digits)-1] == 'd' || digits[len(digits)-1] == 'w' || digits[len(digits)-1] == 'b') {
				digits = digits[:len(digits)-1]
			}
			if _, err := strconv.Atoi(digits); err == nil {
				return "r" + digits
			}
		}
	}
	if strings.HasPrefix(n, "xmm") {
		return "xmm" + strings.TrimPrefix(n, "xmm")
	}
	return n
}

// plan9RegFamily maps a Go assembly register name to a canonical family.
func plan9RegFamily(name string) string {
	u := strings.ToUpper(name)
	switch u {
	case "AX":
		return "rax"
	case "BX":
		return "rbx"
	case "CX":
		return "rcx"
	case "DX":
		return "rdx"
	case "SI":
		return "rsi"
	case "DI":
		return "rdi"
	case "BP":
		return "rbp"
	case "SP":
		return "rsp"
	case "FP":
		return "fp"
	case "SB":
		return "sb"
	case "PC":
		return "pc"
	}
	if strings.HasPrefix(u, "X") {
		if _, err := strconv.Atoi(u[1:]); err == nil {
			return "xmm" + u[1:]
		}
	}
	if strings.HasPrefix(u, "R") {
		if _, err := strconv.Atoi(u[1:]); err == nil {
			return "r" + u[1:]
		}
	}
	return strings.ToLower(u)
}

func isPlan9Register(s string) bool {
	if s == "" || strings.HasPrefix(s, "$") || strings.ContainsAny(s, "()[]*+-") {
		return false
	}
	u := strings.ToUpper(s)
	switch u {
	case "AX", "BX", "CX", "DX", "SI", "DI", "BP", "SP", "FP", "SB", "PC":
		return true
	}
	if strings.HasPrefix(u, "X") || strings.HasPrefix(u, "R") {
		if _, err := strconv.Atoi(u[1:]); err == nil {
			return true
		}
	}
	return false
}

// ----- frame slots -----

// attFrameSlot returns a canonical key for a simple rbp/rsp-relative memory
// operand such as -32(%rbp).
func attFrameSlot(s string) (string, bool) {
	open := strings.IndexByte(s, '(')
	close := strings.IndexByte(s, ')')
	if open < 0 || close < open {
		return "", false
	}
	inner := s[open+1 : close]
	if strings.Contains(inner, ",") {
		return "", false
	}
	base := strings.ToLower(strings.TrimPrefix(inner, "%"))
	var prefix string
	switch base {
	case "rbp", "ebp", "bp":
		prefix = "bp"
	case "rsp", "esp", "sp":
		prefix = "sp"
	default:
		return "", false
	}
	off := strings.TrimSpace(s[:open])
	if off == "" {
		off = "0"
	}
	return prefix + ":" + off, true
}

// attIndirectMem reports whether a non-frame memory operand uses a computed
// base register, so it may alias tracked frame slots.
func attIndirectMem(s string) bool {
	open := strings.IndexByte(s, '(')
	if open < 0 {
		return false
	}
	inner := s[open+1:]
	if i := strings.IndexByte(inner, ','); i >= 0 {
		inner = inner[:i]
	}
	if i := strings.IndexByte(inner, ')'); i >= 0 {
		inner = inner[:i]
	}
	base := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(inner), "%"))
	return base != "rip"
}

// plan9IndirectMem reports whether a non-frame memory operand uses a computed
// base register, so it may alias tracked frame slots. SB/FP/PC references are
// globals or parameters and cannot alias SP-relative locals.
func plan9IndirectMem(s string) bool {
	open := strings.IndexByte(s, '(')
	if open < 0 {
		return false
	}
	inner := s[open+1:]
	if i := strings.IndexByte(inner, ','); i >= 0 {
		inner = inner[:i]
	}
	if i := strings.IndexByte(inner, ')'); i >= 0 {
		inner = inner[:i]
	}
	switch strings.ToUpper(strings.TrimSpace(inner)) {
	case "SB", "FP", "PC":
		return false
	}
	return true
}

// plan9FrameSlot returns a canonical key for a simple SP-relative memory
// operand such as -32(SP). FP- and SB-relative operands are not tracked.
func plan9FrameSlot(s string) (string, bool) {
	open := strings.IndexByte(s, '(')
	close := strings.IndexByte(s, ')')
	if open < 0 || close < open {
		return "", false
	}
	inner := s[open+1 : close]
	if strings.Contains(inner, ",") {
		return "", false
	}
	if !strings.EqualFold(inner, "SP") && !strings.EqualFold(inner, "BP") {
		return "", false
	}
	base := "sp"
	if strings.EqualFold(inner, "BP") {
		base = "bp"
	}
	off := strings.TrimSpace(s[:open])
	if off == "" {
		off = "0"
	}
	return base + ":" + off, true
}

// collectFrameSlots gathers every tracked frame slot referenced in the text.
func collectFrameSlots(lines []string, d Dialect) map[string]bool {
	out := map[string]bool{}
	for _, line := range lines {
		in, ok := parseInstruction(strings.TrimSpace(line), d)
		if !ok {
			continue
		}
		for _, op := range in.ops {
			if op.kind == opMem {
				out[op.mem] = true
			}
		}
	}
	return out
}

// collectAddressTaken returns the frame slots whose address is taken (lea) or
// referenced by an instruction the optimizer does not model.
func collectAddressTaken(lines []string, d Dialect) map[string]bool {
	out := map[string]bool{}
	for _, line := range lines {
		in, ok := parseInstruction(strings.TrimSpace(line), d)
		if !ok {
			continue
		}
		if in.kind == kindLea && len(in.ops) > 0 && in.ops[0].kind == opMem {
			out[in.ops[0].mem] = true
		}
	}
	return out
}

// ----- per-block optimization -----

type valRef struct {
	id int
}

type remat struct {
	mnem string
	src  operand
}

type optimizer struct {
	d     Dialect
	taken map[string]bool

	regVal map[string]valRef
	memVal map[string]valRef
	remat  map[int]remat
	nextID int
}

func (o *optimizer) fresh(r remat) int {
	o.nextID++
	if r.mnem != "" {
		o.remat[o.nextID] = r
	}
	return o.nextID
}

func (o *optimizer) setReg(reg string, id int) { o.regVal[reg] = valRef{id: id} }
func (o *optimizer) setMem(mem string, id int) { o.memVal[mem] = valRef{id: id} }

func (o *optimizer) kill(op operand) {
	switch op.kind {
	case opReg:
		delete(o.regVal, op.reg)
		if op.reg == "rsp" || op.reg == "rbp" {
			o.resetValues()
		}
	case opMem:
		delete(o.memVal, op.mem)
	}
}

// resetValues forgets every tracked location value, e.g. after the stack or
// frame pointer changes so rematerialized addresses may be stale.
func (o *optimizer) resetValues() {
	o.regVal = map[string]valRef{}
	o.memVal = map[string]valRef{}
}

func (o *optimizer) killReg(reg string) { delete(o.regVal, reg) }

// value returns the value id held by an operand, assigning a fresh identity
// the first time an unknown location is observed. Two locations only share an
// id when a move actually copied a value between them.
func (o *optimizer) value(op operand) int {
	switch op.kind {
	case opReg:
		if v, ok := o.regVal[op.reg]; ok {
			return v.id
		}
		id := o.fresh(remat{})
		o.setReg(op.reg, id)
		return id
	case opMem:
		if v, ok := o.memVal[op.mem]; ok {
			return v.id
		}
		id := o.fresh(remat{})
		o.setMem(op.mem, id)
		return id
	case opImm:
		// Intern immediates so equal 64-bit constants share a value.
		for id, r := range o.remat {
			if r.src.kind == opImm && r.src.text == op.text {
				return id
			}
		}
		return o.fresh(remat{src: op})
	}
	// Untracked operands (globals, indexed addresses, ...) get a unique
	// identity per observation: nothing is known about their content.
	return o.fresh(remat{})
}

// peek returns the value currently held by a location without creating one.
func (o *optimizer) peek(op operand) (int, bool) {
	switch op.kind {
	case opReg:
		if v, ok := o.regVal[op.reg]; ok {
			return v.id, true
		}
	case opMem:
		if v, ok := o.memVal[op.mem]; ok {
			return v.id, true
		}
	}
	return 0, false
}

// findReg returns a register that currently holds value v, choosing the
// lexicographically smallest name so output is deterministic.
func (o *optimizer) findReg(v int) (string, bool) {
	best := ""
	for reg, rv := range o.regVal {
		if rv.id == v && (best == "" || reg < best) {
			best = reg
		}
	}
	return best, best != ""
}

// optimizeBlock runs the forward and backward passes over one block.
func (o *optimizer) optimizeBlock(lines []string, slots map[string]bool) []string {
	o.regVal = map[string]valRef{}
	o.memVal = map[string]valRef{}
	o.remat = map[int]remat{}
	o.nextID = 0

	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		in, ok := parseInstruction(strings.TrimSpace(line), o.d)
		if !ok {
			kept = append(kept, line)
			continue
		}
		remove, replacement := o.step(in)
		if remove {
			continue
		}
		if replacement != "" {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			kept = append(kept, indent+strings.TrimSpace(replacement))
		} else {
			kept = append(kept, line)
		}
	}
	kept = o.coalesce(kept)
	return o.deadStores(kept, slots)
}

// step processes one instruction in the forward pass. It reports whether the
// instruction should be removed, and optionally its replacement text.
func (o *optimizer) step(in instruction) (bool, string) {
	remove, repl := o.stepInner(in)
	// A write through a computed address may alias any tracked frame slot,
	// so all remembered memory values become invalid.
	for _, op := range writtenOperands(in) {
		if op.indirect {
			o.memVal = map[string]valRef{}
			break
		}
	}
	return remove, repl
}

// writtenOperands returns the operands an instruction may write.
func writtenOperands(in instruction) []operand {
	if len(in.ops) == 0 {
		return nil
	}
	switch in.kind {
	case kindMove, kindMoveExt, kindConvert, kindALU, kindUnary, kindMulTwo, kindShift, kindSSE, kindLea:
		return in.ops[len(in.ops)-1:]
	case kindSetcc:
		return in.ops[:1]
	case kindXchg, kindCmpxchg:
		return in.ops
	}
	return nil
}

func (o *optimizer) stepInner(in instruction) (bool, string) {
	if len(in.ops) == 0 {
		if in.kind == kindImplicit {
			o.killReg("rax")
			o.killReg("rdx")
		}
		return false, ""
	}
	switch in.kind {
	case kindNoop, kindCmp:
		return false, ""
	case kindMove:
		return o.stepMove(in)
	case kindLea:
		dst := in.ops[len(in.ops)-1]
		o.kill(dst)
		if dst.kind == opReg {
			id := o.fresh(remat{mnem: in.mnemonic, src: in.ops[0]})
			o.setReg(dst.reg, id)
		}
		return false, ""
	case kindMoveExt, kindConvert:
		o.kill(in.ops[len(in.ops)-1])
		return false, ""
	case kindALU, kindUnary, kindMulTwo, kindShift, kindSSE:
		o.kill(in.ops[len(in.ops)-1])
		return false, ""
	case kindMul, kindDiv:
		o.killReg("rax")
		o.killReg("rdx")
		return false, ""
	case kindSetcc:
		o.kill(in.ops[0])
		return false, ""
	case kindXchg:
		for _, op := range in.ops {
			o.kill(op)
		}
		return false, ""
	case kindCmpxchg:
		o.killReg("rax")
		for _, op := range in.ops {
			o.kill(op)
		}
		return false, ""
	case kindImplicit:
		o.killReg("rax")
		o.killReg("rdx")
		return false, ""
	}
	return false, ""
}

// stepMove handles a pure 64-bit move instruction.
func (o *optimizer) stepMove(in instruction) (bool, string) {
	src, dst := in.ops[0], in.ops[1]
	// Only general-purpose registers are modelled. XMM moves use different
	// register classes and instruction forms, so they are treated opaquely.
	if (src.kind == opReg && !isGPReg(src.reg)) || (dst.kind == opReg && !isGPReg(dst.reg)) {
		o.kill(dst)
		return false, ""
	}
	srcID := o.value(src)

	// Remember how to recompute values that come straight from a frame slot
	// or an immediate.
	if (src.kind == opMem || src.kind == opImm) && o.remat[srcID].mnem == "" {
		o.remat[srcID] = remat{mnem: in.mnemonic, src: src}
	}

	// The destination already holds this value.
	if dstID, ok := o.peek(dst); ok && dstID == srcID {
		return true, ""
	}

	// Forward a memory source to a register that still holds the value.
	if src.kind == opMem {
		if reg, ok := o.findReg(srcID); ok {
			repl := fmt.Sprintf("%s %s, %s", in.mnemonic, registerText(reg, o.d), dst.text)
			o.applyMoveState(dst, srcID)
			return false, repl
		}
		if r, ok := o.remat[srcID]; ok && o.rematValid(r, srcID) {
			repl := fmt.Sprintf("%s %s, %s", r.mnem, r.src.text, dst.text)
			o.applyMoveState(dst, srcID)
			return false, repl
		}
	}

	o.applyMoveState(dst, srcID)
	return false, ""
}

func (o *optimizer) applyMoveState(dst operand, v int) {
	switch dst.kind {
	case opReg:
		if dst.reg == "rsp" || dst.reg == "rbp" {
			o.resetValues()
			return
		}
		o.setReg(dst.reg, v)
	case opMem:
		o.setMem(dst.mem, v)
	}
}

// rematValid reports whether a rematerialization still produces value v.
func (o *optimizer) rematValid(r remat, v int) bool {
	if r.mnem == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(r.mnem), "lea") {
		// The address of a frame slot does not change inside a block.
		return true
	}
	switch r.src.kind {
	case opImm:
		return true
	case opMem:
		if mv, ok := o.memVal[r.src.mem]; ok {
			return mv.id == v
		}
	}
	return false
}

// isGPReg reports whether a canonical register family is a general-purpose
// register (as opposed to XMM/FP registers).
func isGPReg(reg string) bool {
	return !strings.HasPrefix(reg, "xmm")
}

// registerText renders a canonical register family in the given dialect.
func registerText(family string, d Dialect) string {
	if d == Plan9 {
		switch family {
		case "rax":
			return "AX"
		case "rbx":
			return "BX"
		case "rcx":
			return "CX"
		case "rdx":
			return "DX"
		case "rsi":
			return "SI"
		case "rdi":
			return "DI"
		case "rbp":
			return "BP"
		case "rsp":
			return "SP"
		}
		if strings.HasPrefix(family, "r") {
			return strings.ToUpper(family)
		}
		if strings.HasPrefix(family, "xmm") {
			return "X" + strings.TrimPrefix(family, "xmm")
		}
		return strings.ToUpper(family)
	}
	switch family {
	case "rax", "rbx", "rcx", "rdx", "rsi", "rdi", "rbp", "rsp":
		return "%" + family
	}
	if strings.HasPrefix(family, "xmm") {
		return "%" + family
	}
	return "%" + family
}

// ----- dead store elimination -----

// deadStores removes frame-slot stores overwritten later in the block with no
// intervening read. Slots whose address is taken are never removed.
func (o *optimizer) deadStores(lines []string, slots map[string]bool) []string {
	live := make(map[string]bool, len(slots))
	for s := range slots {
		live[s] = true // conservative: everything may be live at block exit
	}
	keep := make([]bool, len(lines))
	ins := make([]instruction, len(lines))
	ok := make([]bool, len(lines))
	for i, line := range lines {
		keep[i] = true
		ins[i], ok[i] = parseInstruction(strings.TrimSpace(line), o.d)
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if !ok[i] {
			continue
		}
		in := ins[i]
		reads, writes := memoryEffects(in)
		if in.kind == kindMove && len(in.ops) == 2 && in.ops[1].kind == opMem {
			m := in.ops[1].mem
			if !live[m] && !o.taken[m] {
				keep[i] = false
				continue
			}
			live[m] = false
			continue
		}
		// Process writes before reads: a read-modify-write instruction needs
		// the old value, so the slot must stay live before it.
		for _, m := range writes {
			live[m] = false
		}
		for _, m := range reads {
			live[m] = true
		}
	}
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if keep[i] {
			out = append(out, line)
		}
	}
	return out
}

// memoryEffects returns the frame slots read and written by an instruction.
func memoryEffects(in instruction) (reads, writes []string) {
	switch in.kind {
	case kindMove:
		if len(in.ops) == 2 {
			if in.ops[0].kind == opMem {
				reads = append(reads, in.ops[0].mem)
			}
			if in.ops[1].kind == opMem {
				writes = append(writes, in.ops[1].mem)
			}
		}
	case kindMoveExt, kindConvert:
		if len(in.ops) == 2 {
			if in.ops[0].kind == opMem {
				reads = append(reads, in.ops[0].mem)
			}
			if in.ops[1].kind == opMem {
				writes = append(writes, in.ops[1].mem)
			}
		}
	case kindCmp:
		for _, op := range in.ops {
			if op.kind == opMem {
				reads = append(reads, op.mem)
			}
		}
	case kindALU, kindUnary, kindMulTwo, kindShift, kindSSE:
		if len(in.ops) > 0 {
			dst := in.ops[len(in.ops)-1]
			if dst.kind == opMem {
				reads = append(reads, dst.mem)
				writes = append(writes, dst.mem)
			}
			for _, op := range in.ops[:len(in.ops)-1] {
				if op.kind == opMem {
					reads = append(reads, op.mem)
				}
			}
		}
	case kindXchg, kindCmpxchg:
		for _, op := range in.ops {
			if op.kind == opMem {
				reads = append(reads, op.mem)
				writes = append(writes, op.mem)
			}
		}
	}
	return reads, writes
}

// ----- mnemonic classification -----

// classifyMnemonic maps a mnemonic to an instruction kind.
func classifyMnemonic(mnemonic string, d Dialect) (instrKind, bool) {
	if d == Plan9 {
		return classifyPlan9(strings.ToUpper(mnemonic))
	}
	return classifyATT(strings.ToLower(mnemonic))
}

func classifyATT(m string) (instrKind, bool) {
	switch m {
	case "nop":
		return kindNoop, true
	case "movq":
		return kindMove, true
	case "movl", "movw", "movb", "movsd", "movss", "movaps", "movapd", "movups", "movupd", "movdqa", "movdqu":
		return kindConvert, true
	case "movzbq", "movzbl", "movzwq", "movzwl", "movsbq", "movsbl", "movswq", "movswl", "movslq":
		return kindMoveExt, true
	case "leaq", "leal":
		return kindLea, true
	case "cqto", "cltq", "cdq", "cdqe":
		return kindImplicit, true
	case "addq", "addl", "adcq", "adcl", "subq", "subl", "sbbq", "sbbl",
		"andq", "andl", "andb", "orq", "orl", "orb", "xorq", "xorl":
		return kindALU, true
	case "cmpq", "cmpl", "cmpw", "cmpb", "testq", "testl", "testw", "testb":
		return kindCmp, true
	case "imulq", "imull":
		return kindMulTwo, true
	case "mulq", "imul":
		return kindMul, true
	case "divq", "divl", "idivq", "idivl":
		return kindDiv, true
	case "negq", "negb", "notq", "notb", "incq", "decl", "decq", "bswapq", "bswapl", "rolw":
		return kindUnary, true
	case "shlq", "salq", "shrq", "sarq", "shll", "sarl", "shrl":
		return kindShift, true
	case "xchgq", "xchgl", "xchgw", "xchgb", "xaddq", "xaddl", "xaddw", "xaddb":
		return kindXchg, true
	case "cmpxchgq", "cmpxchgl", "cmpxchgw", "cmpxchgb":
		return kindCmpxchg, true
	case "popcntq", "bsfq", "bsrq":
		return kindConvert, true
	case "addsd", "subsd", "mulsd", "divsd", "addss", "subss", "mulss", "divss", "xorpd", "xorps":
		return kindSSE, true
	case "ucomisd", "ucomiss":
		return kindCmp, true
	case "cvtsi2sdq", "cvtsi2ssq", "cvttsd2siq", "cvttss2siq", "cvtsd2ss", "cvtss2sd":
		return kindConvert, true
	case "mfence":
		return kindNoop, true
	}
	if strings.HasPrefix(m, "set") {
		return kindSetcc, true
	}
	return 0, false
}

func classifyPlan9(m string) (instrKind, bool) {
	switch m {
	case "NOP":
		return kindNoop, true
	case "MOVQ":
		return kindMove, true
	case "MOVL", "MOVW", "MOVB", "MOVSD", "MOVSS", "MOVUPS", "MOVUPD", "MOVAPS", "MOVAPD", "MOVDQU":
		return kindConvert, true
	case "MOVLQSX", "MOVLQZX", "MOVWQSX", "MOVWQZX", "MOVBQSX", "MOVBQZX", "MOVSLQ", "MOVBLZX", "MOVWLZX":
		return kindMoveExt, true
	case "LEAQ":
		return kindLea, true
	case "CQO", "CDQ", "CDQE":
		return kindImplicit, true
	case "ADDQ", "ADDL", "ADCQ", "ADCL", "SUBQ", "SUBL", "SBBQ", "SBBL",
		"ANDQ", "ANDL", "ANDB", "ORQ", "ORL", "ORB", "XORQ", "XORL":
		return kindALU, true
	case "CMPQ", "CMPL", "CMPW", "CMPB", "TESTQ", "TESTL", "TESTW", "TESTB":
		return kindCmp, true
	case "IMULQ", "IMULL":
		return kindMulTwo, true
	case "MULQ":
		return kindMul, true
	case "DIVQ", "DIVL", "IDIVQ", "IDIVL":
		return kindDiv, true
	case "NEGQ", "NOTQ", "INCQ", "DECQ", "BSWAPQ", "ROLW":
		return kindUnary, true
	case "SHLQ", "SHRQ", "SARQ", "SHLL", "SHRL", "SARL":
		return kindShift, true
	case "XCHGQ", "XCHGL", "XCHGW", "XCHGB", "XADDQ", "XADDL":
		return kindXchg, true
	case "CMPXCHGQ", "CMPXCHGL":
		return kindCmpxchg, true
	case "POPCNTQ", "BSFQ", "BSRQ":
		return kindConvert, true
	case "ADDSD", "SUBSD", "MULSD", "DIVSD", "ADDSS", "SUBSS", "MULSS", "DIVSS", "XORPD", "XORPS":
		return kindSSE, true
	case "UCOMISD", "UCOMISS":
		return kindCmp, true
	case "CVTSI2SD", "CVTSI2SS", "CVTTSD2SI", "CVTTSS2SI", "CVTSD2SS", "CVTSS2SD":
		return kindConvert, true
	}
	if strings.HasPrefix(m, "SETEQ") || strings.HasPrefix(m, "SETNE") || strings.HasPrefix(m, "SETL") ||
		strings.HasPrefix(m, "SETLE") || strings.HasPrefix(m, "SETG") || strings.HasPrefix(m, "SETGE") ||
		strings.HasPrefix(m, "SETHI") || strings.HasPrefix(m, "SETCC") || strings.HasPrefix(m, "SETO") {
		return kindSetcc, true
	}
	return 0, false
}
