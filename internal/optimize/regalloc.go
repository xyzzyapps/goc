package optimize

import "strings"

// This file implements local register optimization inside a basic block:
// copy coalescing (`mov X, A; mov A, B` becomes `mov X, B` when A is dead)
// and dead move elimination (`mov X, R` with R dead afterwards). Register
// liveness is computed backwards per block; the block end is conservative,
// so only registers overwritten later in the block are considered dead.

// coalesce iterates the local register pass until it stops changing the block.
func (o *optimizer) coalesce(lines []string) []string {
	for round := 0; round < 4; round++ {
		next, changed := o.coalesceOnce(lines)
		lines = next
		if !changed {
			break
		}
	}
	return lines
}

func (o *optimizer) coalesceOnce(lines []string) ([]string, bool) {
	ins := make([]instruction, len(lines))
	ok := make([]bool, len(lines))
	universe := map[string]bool{}
	for i, line := range lines {
		in, parsed := parseInstruction(strings.TrimSpace(line), o.d)
		ins[i], ok[i] = in, parsed
		if parsed {
			for _, r := range instrRegs(in) {
				universe[r] = true
			}
		}
	}

	// Backward liveness: at block exit every known register is considered live.
	live := map[string]bool{}
	for r := range universe {
		live[r] = true
	}
	liveAfter := make([]map[string]bool, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		liveAfter[i] = cloneSet(live)
		if !ok[i] {
			continue
		}
		uses, defs := useDef(ins[i])
		for _, d := range defs {
			delete(live, d)
		}
		for _, u := range uses {
			live[u] = true
		}
	}

	changed := false
	remove := make([]bool, len(lines))
	repl := make([]string, len(lines))
	for i := 0; i < len(lines)-1; i++ {
		if remove[i] || remove[i+1] || !ok[i] || !ok[i+1] {
			continue
		}
		prev, cur := ins[i], ins[i+1]
		if prev.kind != kindMove || cur.kind != kindMove || len(prev.ops) != 2 || len(cur.ops) != 2 {
			continue
		}
		src, mid := prev.ops[0], prev.ops[1]
		curSrc, dst := cur.ops[0], cur.ops[1]
		if mid.kind != opReg || curSrc.kind != opReg || mid.reg != curSrc.reg || dst.kind != opReg {
			continue
		}
		if !coalescableReg(mid.reg) || !coalescableReg(dst.reg) {
			continue
		}
		if src.kind == opReg && !coalescableReg(src.reg) {
			continue
		}
		if liveAfter[i+1][mid.reg] {
			continue
		}
		// The intermediate register is dead: write the final destination directly.
		repl[i] = strings.Join([]string{prev.mnemonic, src.text + ",", dst.text}, " ")
		remove[i+1] = true
		changed = true
	}

	// Dead move elimination: a pure move into a register nobody reads again.
	for i := range lines {
		if remove[i] || repl[i] != "" || !ok[i] {
			continue
		}
		in := ins[i]
		if in.kind != kindMove || len(in.ops) != 2 || in.ops[1].kind != opReg {
			continue
		}
		dst := in.ops[1].reg
		if !coalescableReg(dst) || liveAfter[i][dst] {
			continue
		}
		remove[i] = true
		changed = true
	}

	if !changed {
		return lines, false
	}
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if remove[i] {
			continue
		}
		if repl[i] != "" {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			out = append(out, indent+repl[i])
			continue
		}
		out = append(out, line)
	}
	return out, true
}

// coalescableReg reports whether a register family may be renamed or removed.
// rbp/rsp are excluded: frame-relative memory operands depend on them
// implicitly and that dependency is not modelled in liveness.
func coalescableReg(reg string) bool {
	if reg == "rbp" || reg == "rsp" {
		return false
	}
	return isGPReg(reg)
}

func cloneSet(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// instrRegs returns every register family mentioned by an instruction,
// including base/index registers inside memory operands.
func instrRegs(in instruction) []string {
	var out []string
	add := func(reg string) {
		if reg != "" {
			out = append(out, reg)
		}
	}
	for _, op := range in.ops {
		switch op.kind {
		case opReg:
			add(op.reg)
		case opOther:
			for _, r := range regsInText(op.text) {
				add(r)
			}
		}
	}
	return out
}

// regsInText conservatively extracts register names from an operand string.
func regsInText(s string) []string {
	var out []string
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_'
	})
	for _, f := range fields {
		lower := strings.ToLower(f)
		switch {
		case strings.HasPrefix(lower, "xmm"):
			out = append(out, lower) // AT&T %xmm0 / Plan 9 X0 (handled below if lowercase)
		case isATTRegName(lower):
			out = append(out, attRegFamily(lower))
		case isPlan9Register(f):
			out = append(out, plan9RegFamily(f))
		}
	}
	return out
}

// isATTRegName reports whether name (without '%') is a plausible register.
func isATTRegName(name string) bool {
	if strings.HasPrefix(name, "r") {
		rest := strings.TrimRight(name[1:], "dwb")
		if rest != "" {
			c := rest[0]
			if (c >= 'a' && c <= 'd') || (c >= '8' && c <= '9') || strings.HasPrefix(rest, "1") {
				return true
			}
		}
	}
	switch name {
	case "eax", "ax", "al", "ah", "ebx", "bx", "bl", "bh", "ecx", "cx", "cl", "ch",
		"edx", "dx", "dl", "dh", "esi", "si", "sil", "edi", "di", "dil",
		"ebp", "bp", "bpl", "esp", "sp", "spl", "eip", "rip", "ip":
		return true
	}
	return false
}

// useDef returns the register families read and written by an instruction.
func useDef(in instruction) (uses, defs []string) {
	add := func(list *[]string, reg string) {
		if reg != "" {
			*list = append(*list, reg)
		}
	}
	// Address registers inside memory operands are always read, whether the
	// operand is a load or a store.
	for _, op := range in.ops {
		if op.kind == opOther {
			for _, r := range regsInText(op.text) {
				add(&uses, r)
			}
		}
	}
	regOf := func(op operand) string {
		if op.kind == opReg {
			return op.reg
		}
		return ""
	}
	last := func() operand { return in.ops[len(in.ops)-1] }

	switch in.kind {
	case kindMove, kindMoveExt, kindConvert:
		if len(in.ops) == 2 {
			add(&uses, regOf(in.ops[0]))
			add(&defs, regOf(in.ops[1]))
		}
	case kindLea:
		if len(in.ops) == 2 {
			add(&defs, regOf(in.ops[1]))
		}
	case kindALU, kindMulTwo, kindSSE:
		for _, op := range in.ops {
			add(&uses, regOf(op))
		}
		if len(in.ops) > 0 {
			add(&defs, regOf(last()))
		}
	case kindUnary:
		for _, op := range in.ops {
			add(&uses, regOf(op))
			add(&defs, regOf(op))
		}
	case kindShift:
		add(&uses, "rcx") // %cl count
		for _, op := range in.ops {
			add(&uses, regOf(op))
		}
		if len(in.ops) > 0 {
			add(&defs, regOf(last()))
		}
	case kindCmp:
		for _, op := range in.ops {
			add(&uses, regOf(op))
		}
	case kindSetcc:
		for _, op := range in.ops {
			add(&uses, regOf(op))
			add(&defs, regOf(op))
		}
	case kindMul, kindDiv:
		for _, op := range in.ops {
			add(&uses, regOf(op))
		}
		add(&uses, "rax")
		add(&uses, "rdx")
		add(&defs, "rax")
		add(&defs, "rdx")
	case kindXchg:
		for _, op := range in.ops {
			add(&uses, regOf(op))
			add(&defs, regOf(op))
		}
	case kindCmpxchg:
		add(&uses, "rax")
		add(&defs, "rax")
		for _, op := range in.ops {
			add(&uses, regOf(op))
			add(&defs, regOf(op))
		}
	case kindImplicit:
		add(&uses, "rax")
		add(&defs, "rax")
		add(&defs, "rdx")
	}
	return uses, defs
}
