package codegen

import (
	"fmt"

	"goc/internal/parser"
)

func (g *Native) wideStrLabel(s string, charSize int) string {
	if g.wstrings == nil {
		g.wstrings = make(map[string]string)
	}
	key := fmt.Sprintf("%d:%s", charSize, s)
	if lab, ok := g.wstrings[key]; ok {
		return lab
	}
	g.strSeq++
	lab := fmt.Sprintf(".LCW%d", g.strSeq)
	g.wstrings[key] = lab
	bs := encodeWideString(s, charSize)
	fmt.Fprintf(&g.rodata, "\t.align %d\n%s:\n", charSize, lab)
	for _, b := range bs {
		fmt.Fprintf(&g.rodata, "\t.byte %d\n", b)
	}
	return lab
}

func (g *Native) genStmtExpr(e *parser.StmtExpr) {
	if e.Body == nil {
		g.emit("\txorq %%rax, %%rax")
		return
	}
	g.pushScope()
	for i, it := range e.Body.Items {
		isLast := i == len(e.Body.Items)-1
		if it.Decl != nil {
			g.genVar(it.Decl)
		}
		if it.Stmt != nil {
			if isLast {
				if es, ok := it.Stmt.(*parser.ExprStmt); ok && es.Expr != nil {
					g.genExpr(es.Expr)
					continue
				}
			}
			g.genStmt(it.Stmt)
		}
	}
	// popScope restores %rsp via movq off(%rbp), %rsp — does not clobber %rax/%rdx/%xmm0/%xmm1!
	g.popScope()
}

func (g *Native) genVaArg(e *parser.VaArgExpr) {
	addrSlot := g.allocTemp()
	g.genAddr(e.List)
	g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)
	g.emit("\tmovq (%%rax), %%rcx")
	g.emit("\tleaq 8(%%rcx), %%rdx")
	g.emit("\tmovq %d(%%rbp), %%rax", addrSlot)
	g.freeTemp()
	g.emit("\tmovq %%rdx, (%%rax)")
	g.emit("\tmovq %%rcx, %%rax")

	if isFloatType(e.Type) {
		// Variadic float args are promoted to double (8-byte IEEE-754)
		g.emit("\tmovsd (%%rax), %%xmm0")
		return
	}
	if isStructValType(e.Type) && e.Type.Size > 8 {
		// Win64 passes >8-byte structs by hidden pointer inside the 8-byte va_list slot.
		g.emit("\tmovq (%%rax), %%rax")
		return
	}
	g.loadPtr(e.Type)
}

func (g *Native) genBuiltinCall(name string, args []parser.Expr) bool {
	switch name {
	case "__builtin_expect":
		if len(args) > 0 {
			g.genExpr(args[0])
		}
		return true
	case "__builtin_constant_p":
		// Already folded by parser.FoldProgram when constant; fallback 0.
		g.emit("\txorq %%rax, %%rax")
		return true
	case "__builtin_trap":
		g.emit("\tint3")
		return true
	case "__builtin_unreachable":
		g.emit("\tud2")
		return true

	case "va_start", "__builtin_va_start":
		if len(args) >= 2 {
			addrSlot := g.allocTemp()
			g.genAddr(args[0])
			g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)
			nextSlot := 0
			if id, ok := args[1].(*parser.IdentExpr); ok {
				if idx, ok := g.paramIdx[id.Name]; ok {
					nextSlot = idx + 1
				}
			}
			if g.isWin64() {
				// All Win64 variadic args are contiguous starting at 16(%rbp):
				// 16..40 = spilled %rcx..%r9, 48+ = stack args.
				g.emit("\tleaq %d(%%rbp), %%rax", 16+nextSlot*8)
			} else {
				g.emit("\tleaq %d(%%rbp), %%rax", 16+nextSlot*8)
			}
			g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
			g.freeTemp()
			g.emit("\tmovq %%rax, (%%rcx)")
		}
		return true

	case "va_end", "__builtin_va_end":
		g.emit("\txorq %%rax, %%rax")
		return true

	case "va_copy", "__builtin_va_copy":
		if len(args) >= 2 {
			addrSlot := g.allocTemp()
			g.genAddr(args[0])
			g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)
			g.genExpr(args[1])
			g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
			g.freeTemp()
			g.emit("\tmovq %%rax, (%%rcx)")
		}
		return true

	case "__builtin_popcount", "__builtin_popcountl", "__builtin_popcountll":
		if len(args) > 0 {
			g.genExpr(args[0])
		}
		if name == "__builtin_popcount" {
			g.emit("\tmovl %%eax, %%eax")
		}
		g.emit("\tpopcntq %%rax, %%rax")
		return true

	case "__builtin_ctz", "__builtin_ctzl", "__builtin_ctzll":
		if len(args) > 0 {
			g.genExpr(args[0])
		}
		if name == "__builtin_ctz" {
			g.emit("\tmovl %%eax, %%eax")
		}
		g.emit("\tbsfq %%rax, %%rax")
		return true

	case "__builtin_clz", "__builtin_clzl", "__builtin_clzll":
		if len(args) > 0 {
			g.genExpr(args[0])
		}
		if name == "__builtin_clz" {
			g.emit("\tmovl %%eax, %%eax")
			g.emit("\tbsrq %%rax, %%rax")
			g.emit("\txorq $31, %%rax")
		} else {
			g.emit("\tbsrq %%rax, %%rax")
			g.emit("\txorq $63, %%rax")
		}
		return true

	case "__builtin_ffs", "__builtin_ffsl", "__builtin_ffsll":
		if len(args) > 0 {
			g.genExpr(args[0])
		}
		if name == "__builtin_ffs" {
			g.emit("\tmovl %%eax, %%eax")
		}
		zeroL, doneL := g.label("ffsz"), g.label("ffsd")
		g.emit("\ttestq %%rax, %%rax")
		g.emit("\tje %s", zeroL)
		g.emit("\tbsfq %%rax, %%rax")
		g.emit("\tincq %%rax")
		g.emit("\tjmp %s", doneL)
		g.emit("%s:", zeroL)
		g.emit("\txorq %%rax, %%rax")
		g.emit("%s:", doneL)
		return true

	case "__builtin_bswap16":
		if len(args) > 0 {
			g.genExpr(args[0])
		}
		g.emit("\trolw $8, %%ax")
		g.emit("\tmovzwq %%ax, %%rax")
		return true

	case "__builtin_bswap32":
		if len(args) > 0 {
			g.genExpr(args[0])
		}
		g.emit("\tbswap %%eax")
		g.emit("\tmovl %%eax, %%eax")
		return true

	case "__builtin_bswap64":
		if len(args) > 0 {
			g.genExpr(args[0])
		}
		g.emit("\tbswap %%rax")
		return true

	case "__builtin_add_overflow", "__builtin_sub_overflow", "__builtin_mul_overflow":
		if len(args) >= 3 {
			g.genNativeOverflow(name, args[0], args[1], args[2])
			return true
		}
		g.emit("\txorq %%rax, %%rax")
		return true

	// Hardware LOCK atomics
	case "__sync_synchronize", "__atomic_thread_fence", "__atomic_signal_fence":
		g.emit("\tmfence")
		g.emit("\txorq %%rax, %%rax")
		return true

	case "__atomic_load_n":
		if len(args) > 0 {
			pt := g.elemTypeOf(args[0])
			g.genExpr(args[0])
			g.loadPtr(pt)
		}
		return true

	case "__atomic_store_n":
		if len(args) >= 2 {
			pt := g.elemTypeOf(args[0])
			slot := g.allocTemp()
			g.genExpr(args[0])
			g.emit("\tmovq %%rax, %d(%%rbp)", slot)
			g.genExpr(args[1])
			g.emit("\tmovq %d(%%rbp), %%rcx", slot)
			g.freeTemp()
			switch nativeSizeOf(pt) {
			case 1:
				g.emit("\txchgb %%al, (%%rcx)")
			case 2:
				g.emit("\txchgw %%ax, (%%rcx)")
			case 4:
				g.emit("\txchgl %%eax, (%%rcx)")
			default:
				g.emit("\txchgq %%rax, (%%rcx)")
			}
		}
		return true

	case "__atomic_exchange_n", "__sync_lock_test_and_set":
		if len(args) >= 2 {
			pt := g.elemTypeOf(args[0])
			slot := g.allocTemp()
			g.genExpr(args[0])
			g.emit("\tmovq %%rax, %d(%%rbp)", slot)
			g.genExpr(args[1])
			g.emit("\tmovq %d(%%rbp), %%rcx", slot)
			g.freeTemp()
			g.emitNativeXchg(pt)
		}
		return true

	case "__sync_lock_release":
		if len(args) >= 1 {
			pt := g.elemTypeOf(args[0])
			g.genExpr(args[0])
			g.emit("\tmovq %%rax, %%rcx")
			g.emit("\tmfence")
			g.emit("\txorq %%rax, %%rax")
			g.storePtr(pt)
		}
		return true

	case "__sync_fetch_and_add", "__sync_add_and_fetch", "__atomic_fetch_add", "__atomic_add_fetch",
		"__sync_fetch_and_sub", "__sync_sub_and_fetch", "__atomic_fetch_sub", "__atomic_sub_fetch":
		if len(args) >= 2 {
			g.genNativeAtomicAddSub(name, args[0], args[1])
		}
		return true

	case "__sync_fetch_and_and", "__sync_and_and_fetch", "__atomic_fetch_and", "__atomic_and_fetch",
		"__sync_fetch_and_or", "__sync_or_and_fetch", "__atomic_fetch_or", "__atomic_or_fetch",
		"__sync_fetch_and_xor", "__sync_xor_and_fetch", "__atomic_fetch_xor", "__atomic_xor_fetch":
		if len(args) >= 2 {
			g.genNativeAtomicBitOp(name, args[0], args[1])
		}
		return true

	case "__sync_val_compare_and_swap", "__sync_bool_compare_and_swap":
		if len(args) >= 3 {
			g.genNativeSyncCAS(name == "__sync_bool_compare_and_swap", args[0], args[1], args[2])
		}
		return true

	case "__atomic_compare_exchange_n":
		if len(args) >= 3 {
			g.genNativeAtomicCompareExchange(args[0], args[1], args[2])
		}
		return true
	}
	return false
}

func (g *Native) emitNativeXchg(pt parser.TypeSpec) {
	switch nativeSizeOf(pt) {
	case 1:
		g.emit("\txchgb %%al, (%%rcx)")
		if pt.IsUnsigned {
			g.emit("\tmovzbq %%al, %%rax")
		} else {
			g.emit("\tmovsbq %%al, %%rax")
		}
	case 2:
		g.emit("\txchgw %%ax, (%%rcx)")
		if pt.IsUnsigned {
			g.emit("\tmovzwq %%ax, %%rax")
		} else {
			g.emit("\tmovswq %%ax, %%rax")
		}
	case 4:
		g.emit("\txchgl %%eax, (%%rcx)")
		if pt.IsUnsigned {
			g.emit("\tmovl %%eax, %%eax")
		} else {
			g.emit("\tcltq")
		}
	default:
		g.emit("\txchgq %%rax, (%%rcx)")
	}
}

func (g *Native) genNativeOverflow(name string, a, b, resPtr parser.Expr) {
	pt := g.elemTypeOf(resPtr)
	sz := nativeSizeOf(pt)
	isU := pt.IsUnsigned

	s0 := g.allocTemp()
	g.genExpr(a)
	g.emit("\tmovq %%rax, %d(%%rbp)", s0)
	s1 := g.allocTemp()
	g.genExpr(b)
	g.emit("\tmovq %%rax, %d(%%rbp)", s1)
	s2 := g.allocTemp()
	g.genExpr(resPtr)
	g.emit("\tmovq %%rax, %d(%%rbp)", s2)

	g.emit("\tmovq %d(%%rbp), %%rax", s0)
	g.emit("\tmovq %d(%%rbp), %%rcx", s1)
	g.emit("\tmovq %d(%%rbp), %%r8", s2)
	g.freeTemp()
	g.freeTemp()
	g.freeTemp()

	setCC := "seto"
	if isU {
		setCC = "setb"
	}
	switch name {
	case "__builtin_add_overflow":
		if sz == 4 {
			g.emit("\taddl %%ecx, %%eax")
			g.emit("\t%s %%dl", setCC)
			g.emit("\tmovl %%eax, (%%r8)")
		} else {
			g.emit("\taddq %%rcx, %%rax")
			g.emit("\t%s %%dl", setCC)
			g.emit("\tmovq %%r8, %%rcx")
			g.storePtr(pt)
		}
	case "__builtin_sub_overflow":
		if sz == 4 {
			g.emit("\tsubl %%ecx, %%eax")
			g.emit("\t%s %%dl", setCC)
			g.emit("\tmovl %%eax, (%%r8)")
		} else {
			g.emit("\tsubq %%rcx, %%rax")
			g.emit("\t%s %%dl", setCC)
			g.emit("\tmovq %%r8, %%rcx")
			g.storePtr(pt)
		}
	case "__builtin_mul_overflow":
		if isU {
			if sz == 4 {
				g.emit("\tmovl %%eax, %%eax")
				g.emit("\tmovl %%ecx, %%ecx")
				g.emit("\timulq %%rcx, %%rax")
				g.emit("\tmovl %%eax, (%%r8)")
				g.emit("\tshrq $32, %%rax")
				g.emit("\ttestq %%rax, %%rax")
				g.emit("\tsetne %%dl")
			} else {
				g.emit("\tmulq %%rcx")
				g.emit("\tseto %%dl")
				g.emit("\tmovq %%rax, (%%r8)")
			}
		} else {
			if sz == 4 {
				g.emit("\timull %%ecx, %%eax")
				g.emit("\tseto %%dl")
				g.emit("\tmovl %%eax, (%%r8)")
			} else {
				g.emit("\timulq %%rcx, %%rax")
				g.emit("\tseto %%dl")
				g.emit("\tmovq %%rax, (%%r8)")
			}
		}
	}
	g.emit("\tmovzbq %%dl, %%rax")
}

func (g *Native) genNativeAtomicAddSub(name string, ptrExpr, valExpr parser.Expr) {
	pt := g.elemTypeOf(ptrExpr)
	sz := nativeSizeOf(pt)
	isSub := name == "__sync_fetch_and_sub" || name == "__sync_sub_and_fetch" ||
		name == "__atomic_fetch_sub" || name == "__atomic_sub_fetch"
	retNew := name == "__sync_add_and_fetch" || name == "__atomic_add_fetch" ||
		name == "__sync_sub_and_fetch" || name == "__atomic_sub_fetch"

	pSlot := g.allocTemp()
	g.genExpr(ptrExpr)
	g.emit("\tmovq %%rax, %d(%%rbp)", pSlot)
	g.genExpr(valExpr)
	if isSub {
		g.emit("\tnegq %%rax")
	}
	g.emit("\tmovq %%rax, %%rdx")
	g.emit("\tmovq %d(%%rbp), %%rcx", pSlot)
	g.freeTemp()

	switch sz {
	case 1:
		g.emit("\tlock xaddb %%al, (%%rcx)")
		if retNew {
			g.emit("\taddq %%rdx, %%rax")
		}
		if pt.IsUnsigned {
			g.emit("\tmovzbq %%al, %%rax")
		} else {
			g.emit("\tmovsbq %%al, %%rax")
		}
	case 2:
		g.emit("\tlock xaddw %%ax, (%%rcx)")
		if retNew {
			g.emit("\taddq %%rdx, %%rax")
		}
		if pt.IsUnsigned {
			g.emit("\tmovzwq %%ax, %%rax")
		} else {
			g.emit("\tmovswq %%ax, %%rax")
		}
	case 4:
		g.emit("\tlock xaddl %%eax, (%%rcx)")
		if retNew {
			g.emit("\taddq %%rdx, %%rax")
		}
		if pt.IsUnsigned {
			g.emit("\tmovl %%eax, %%eax")
		} else {
			g.emit("\tcltq")
		}
	default:
		g.emit("\tlock xaddq %%rax, (%%rcx)")
		if retNew {
			g.emit("\taddq %%rdx, %%rax")
		}
	}
}

func (g *Native) genNativeAtomicBitOp(name string, ptrExpr, valExpr parser.Expr) {
	pt := g.elemTypeOf(ptrExpr)
	sz := nativeSizeOf(pt)
	retNew := name == "__sync_and_and_fetch" || name == "__atomic_and_fetch" ||
		name == "__sync_or_and_fetch" || name == "__atomic_or_fetch" ||
		name == "__sync_xor_and_fetch" || name == "__atomic_xor_fetch"
	op := "orq"
	switch name {
	case "__sync_fetch_and_and", "__sync_and_and_fetch", "__atomic_fetch_and", "__atomic_and_fetch":
		op = "andq"
	case "__sync_fetch_and_xor", "__sync_xor_and_fetch", "__atomic_fetch_xor", "__atomic_xor_fetch":
		op = "xorq"
	}

	pSlot := g.allocTemp()
	g.genExpr(ptrExpr)
	g.emit("\tmovq %%rax, %d(%%rbp)", pSlot)
	g.genExpr(valExpr)
	g.emit("\tmovq %%rax, %%r8")
	g.emit("\tmovq %d(%%rbp), %%rcx", pSlot)
	g.freeTemp()

	retryL := g.label("atretry")
	g.emit("\tmovq %%rcx, %%rax")
	g.loadPtr(pt)
	g.emit("%s:", retryL)
	g.emit("\tmovq %%rax, %%rdx")
	g.emit("\t%s %%r8, %%rdx", op)
	switch sz {
	case 1:
		g.emit("\tlock cmpxchgb %%dl, (%%rcx)")
	case 2:
		g.emit("\tlock cmpxchgw %%dx, (%%rcx)")
	case 4:
		g.emit("\tlock cmpxchgl %%edx, (%%rcx)")
	default:
		g.emit("\tlock cmpxchgq %%rdx, (%%rcx)")
	}
	g.emit("\tjne %s", retryL)
	if retNew {
		g.emit("\tmovq %%rdx, %%rax")
	}
	g.genCast(parser.TypeSpec{Base: "long", Size: 8}, pt)
}

func (g *Native) genNativeSyncCAS(isBool bool, ptrExpr, oldExpr, newExpr parser.Expr) {
	pt := g.elemTypeOf(ptrExpr)
	sz := nativeSizeOf(pt)

	pSlot := g.allocTemp()
	g.genExpr(ptrExpr)
	g.emit("\tmovq %%rax, %d(%%rbp)", pSlot)
	oSlot := g.allocTemp()
	g.genExpr(oldExpr)
	g.emit("\tmovq %%rax, %d(%%rbp)", oSlot)
	g.genExpr(newExpr)
	g.emit("\tmovq %%rax, %%rdx")
	g.emit("\tmovq %d(%%rbp), %%rax", oSlot)
	g.emit("\tmovq %d(%%rbp), %%rcx", pSlot)
	g.freeTemp()
	g.freeTemp()

	switch sz {
	case 1:
		g.emit("\tlock cmpxchgb %%dl, (%%rcx)")
	case 2:
		g.emit("\tlock cmpxchgw %%dx, (%%rcx)")
	case 4:
		g.emit("\tlock cmpxchgl %%edx, (%%rcx)")
	default:
		g.emit("\tlock cmpxchgq %%rdx, (%%rcx)")
	}
	if isBool {
		g.emit("\tsete %%al")
		g.emit("\tmovzbq %%al, %%rax")
	} else {
		g.genCast(parser.TypeSpec{Base: "long", Size: 8}, pt)
	}
}

func (g *Native) genNativeAtomicCompareExchange(ptrExpr, expPtrExpr, desExpr parser.Expr) {
	pt := g.elemTypeOf(ptrExpr)
	sz := nativeSizeOf(pt)

	pSlot := g.allocTemp()
	g.genExpr(ptrExpr)
	g.emit("\tmovq %%rax, %d(%%rbp)", pSlot)
	eSlot := g.allocTemp()
	g.genExpr(expPtrExpr)
	g.emit("\tmovq %%rax, %d(%%rbp)", eSlot)
	g.genExpr(desExpr)
	g.emit("\tmovq %%rax, %%rdx")
	g.emit("\tmovq %d(%%rbp), %%rax", eSlot)
	g.loadPtr(pt)
	g.emit("\tmovq %d(%%rbp), %%rcx", pSlot)
	g.emit("\tmovq %d(%%rbp), %%r8", eSlot)
	g.freeTemp()
	g.freeTemp()

	switch sz {
	case 1:
		g.emit("\tlock cmpxchgb %%dl, (%%rcx)")
	case 2:
		g.emit("\tlock cmpxchgw %%dx, (%%rcx)")
	case 4:
		g.emit("\tlock cmpxchgl %%edx, (%%rcx)")
	default:
		g.emit("\tlock cmpxchgq %%rdx, (%%rcx)")
	}
	okL := g.label("casok")
	g.emit("\tsete %%r9b")
	g.emit("\tje %s", okL)
	g.emit("\tmovq %%r8, %%rcx")
	g.storePtr(pt)
	g.emit("%s:", okL)
	g.emit("\tmovzbq %%r9b, %%rax")
}

// ---------------------------------------------------------------------------
// __int128 / unsigned __int128 (AT&T native: %rax = lo, %rdx = hi)
// ---------------------------------------------------------------------------

func (g *Native) genExprAsInt128(e parser.Expr) {
	ts := g.resolveType(e)
	g.genExpr(e)
	if !isInt128Type(ts) {
		g.convertValue(ts, parser.TypeSpec{Base: "int128", Size: 16, IsInt128: true, IsUnsigned: ts.IsUnsigned})
	}
}

func (g *Native) genInt128CompoundAssign(baseOp string, addrSlot int, lt parser.TypeSpec, right parser.Expr) {
	rhsOff := g.allocTemp16()
	if baseOp == "<<" || baseOp == ">>" {
		g.genExpr(right)
		g.emit("\tmovq %%rax, %d(%%rbp)", rhsOff)
	} else {
		g.genExprAsInt128(right)
		g.emit("\tmovq %%rax, %d(%%rbp)", rhsOff)
		g.emit("\tmovq %%rdx, %d(%%rbp)", rhsOff+8)
	}
	lhsOff := g.allocTemp16()
	g.emit("\tmovq %d(%%rbp), %%rax", addrSlot)
	g.emit("\tmovq 0(%%rax), %%rcx")
	g.emit("\tmovq 8(%%rax), %%rdx")
	g.emit("\tmovq %%rcx, %d(%%rbp)", lhsOff)
	g.emit("\tmovq %%rdx, %d(%%rbp)", lhsOff+8)
	g.emit("\tmovq %d(%%rbp), %%rax", rhsOff)
	g.emit("\tmovq %d(%%rbp), %%rdx", rhsOff+8)
	g.emitInt128BinOp(baseOp, lhsOff, lt.IsUnsigned)
	g.freeTemp16()
	g.freeTemp16()
	g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
	g.freeTemp()
	g.emit("\tmovq %%rax, 0(%%rcx)")
	g.emit("\tmovq %%rdx, 8(%%rcx)")
}

func (g *Native) genInt128Bin(op string, left, right parser.Expr, isUnsigned bool) {
	lhsOff := g.allocTemp16()
	g.genExprAsInt128(left)
	g.emit("\tmovq %%rax, %d(%%rbp)", lhsOff)
	g.emit("\tmovq %%rdx, %d(%%rbp)", lhsOff+8)
	if op == "<<" || op == ">>" {
		g.genExpr(right)
	} else {
		g.genExprAsInt128(right)
	}
	g.emitInt128BinOp(op, lhsOff, isUnsigned)
	g.freeTemp16()
}

func (g *Native) emitInt128BinOp(op string, lhsOff int, isUnsigned bool) {
	switch op {
	case "+":
		g.emit("\taddq %d(%%rbp), %%rax", lhsOff)
		g.emit("\tadcq %d(%%rbp), %%rdx", lhsOff+8)
	case "-":
		g.emit("\tmovq %%rax, %%rcx")
		g.emit("\tmovq %%rdx, %%r8")
		g.emit("\tmovq %d(%%rbp), %%rax", lhsOff)
		g.emit("\tmovq %d(%%rbp), %%rdx", lhsOff+8)
		g.emit("\tsubq %%rcx, %%rax")
		g.emit("\tsbbq %%r8, %%rdx")
	case "*":
		g.emit("\tmovq %d(%%rbp), %%rcx", lhsOff)   // left lo
		g.emit("\tmovq %d(%%rbp), %%r8", lhsOff+8)  // left hi
		g.emit("\tmovq %%rax, %%r9")                // right lo
		g.emit("\tmovq %%rdx, %%r10")               // right hi
		g.emit("\timulq %%r9, %%r8")                // left.hi * right.lo
		g.emit("\timulq %%rcx, %%r10")              // left.lo * right.hi
		g.emit("\taddq %%r10, %%r8")
		g.emit("\tmovq %%rcx, %%rax")
		g.emit("\tmulq %%r9") // rdx:rax = left.lo * right.lo
		g.emit("\taddq %%r8, %%rdx")
	case "&":
		g.emit("\tandq %d(%%rbp), %%rax", lhsOff)
		g.emit("\tandq %d(%%rbp), %%rdx", lhsOff+8)
	case "|":
		g.emit("\torq %d(%%rbp), %%rax", lhsOff)
		g.emit("\torq %d(%%rbp), %%rdx", lhsOff+8)
	case "^":
		g.emit("\txorq %d(%%rbp), %%rax", lhsOff)
		g.emit("\txorq %d(%%rbp), %%rdx", lhsOff+8)
	case "<<":
		g.emit("\tmovq %%rax, %%rcx")
		g.emit("\tandq $127, %%rcx")
		g.emit("\tmovq %d(%%rbp), %%rax", lhsOff)
		g.emit("\tmovq %d(%%rbp), %%rdx", lhsOff+8)
		bigL, doneL := g.label("i128shlb"), g.label("i128shld")
		g.emit("\tcmpq $0, %%rcx")
		g.emit("\tje %s", doneL)
		g.emit("\tcmpq $64, %%rcx")
		g.emit("\tjge %s", bigL)
		g.emit("\tmovq %%rax, %%r8")
		g.emit("\tshlq %%cl, %%rax")
		g.emit("\tshlq %%cl, %%rdx")
		g.emit("\tmovq $64, %%r9")
		g.emit("\tsubq %%rcx, %%r9")
		g.emit("\tmovq %%r9, %%rcx")
		g.emit("\tshrq %%cl, %%r8")
		g.emit("\torq %%r8, %%rdx")
		g.emit("\tjmp %s", doneL)
		g.emit("%s:", bigL)
		g.emit("\tsubq $64, %%rcx")
		g.emit("\tmovq %%rax, %%rdx")
		g.emit("\tshlq %%cl, %%rdx")
		g.emit("\txorq %%rax, %%rax")
		g.emit("%s:", doneL)
	case ">>":
		g.emit("\tmovq %%rax, %%rcx")
		g.emit("\tandq $127, %%rcx")
		g.emit("\tmovq %d(%%rbp), %%rax", lhsOff)
		g.emit("\tmovq %d(%%rbp), %%rdx", lhsOff+8)
		bigL, doneL := g.label("i128shrb"), g.label("i128shrd")
		g.emit("\tcmpq $0, %%rcx")
		g.emit("\tje %s", doneL)
		g.emit("\tcmpq $64, %%rcx")
		g.emit("\tjge %s", bigL)
		g.emit("\tmovq %%rdx, %%r8")
		g.emit("\tshrq %%cl, %%rax")
		if isUnsigned {
			g.emit("\tshrq %%cl, %%rdx")
		} else {
			g.emit("\tsarq %%cl, %%rdx")
		}
		g.emit("\tmovq $64, %%r9")
		g.emit("\tsubq %%rcx, %%r9")
		g.emit("\tmovq %%r9, %%rcx")
		g.emit("\tshlq %%cl, %%r8")
		g.emit("\torq %%r8, %%rax")
		g.emit("\tjmp %s", doneL)
		g.emit("%s:", bigL)
		g.emit("\tsubq $64, %%rcx")
		g.emit("\tmovq %%rdx, %%rax")
		if isUnsigned {
			g.emit("\tshrq %%cl, %%rax")
			g.emit("\txorq %%rdx, %%rdx")
		} else {
			g.emit("\tsarq %%cl, %%rax")
			g.emit("\tsarq $63, %%rdx")
		}
		g.emit("%s:", doneL)
	case "==":
		g.emit("\txorq %d(%%rbp), %%rax", lhsOff)
		g.emit("\txorq %d(%%rbp), %%rdx", lhsOff+8)
		g.emit("\torq %%rdx, %%rax")
		g.emit("\tsete %%al")
		g.emit("\tmovzbq %%al, %%rax")
	case "!=":
		g.emit("\txorq %d(%%rbp), %%rax", lhsOff)
		g.emit("\txorq %d(%%rbp), %%rdx", lhsOff+8)
		g.emit("\torq %%rdx, %%rax")
		g.emit("\tsetne %%al")
		g.emit("\tmovzbq %%al, %%rax")
	case "<", "<=", ">", ">=":
		loL, doneL := g.label("i128cl"), g.label("i128cd")
		g.emit("\tmovq %d(%%rbp), %%rcx", lhsOff+8)
		g.emit("\tcmpq %%rdx, %%rcx") // left.hi - right.hi
		g.emit("\tje %s", loL)
		switch op {
		case "<", "<=":
			if isUnsigned {
				g.emit("\tsetb %%al")
			} else {
				g.emit("\tsetl %%al")
			}
		case ">", ">=":
			if isUnsigned {
				g.emit("\tseta %%al")
			} else {
				g.emit("\tsetg %%al")
			}
		}
		g.emit("\tjmp %s", doneL)
		g.emit("%s:", loL)
		g.emit("\tmovq %d(%%rbp), %%rcx", lhsOff)
		g.emit("\tcmpq %%rax, %%rcx") // left.lo - right.lo (always unsigned!)
		switch op {
		case "<":
			g.emit("\tsetb %%al")
		case "<=":
			g.emit("\tsetbe %%al")
		case ">":
			g.emit("\tseta %%al")
		case ">=":
			g.emit("\tsetae %%al")
		}
		g.emit("%s:", doneL)
		g.emit("\tmovzbq %%al, %%rax")
	case "/", "%":
		g.emitNativeInt128DivMod(lhsOff, op == "%", isUnsigned)
	}
}

func (g *Native) emitNativeInt128DivMod(lhsOff int, wantRem, isUnsigned bool) {
	// 7 temp slots on stack (all accessed via %rbp)
	dLo := g.allocTemp()
	dHi := g.allocTemp()
	qLo := g.allocTemp()
	qHi := g.allocTemp()
	rLo := g.allocTemp()
	rHi := g.allocTemp()
	sgn := g.allocTemp()

	g.emit("\tmovq %%rax, %d(%%rbp)", dLo)
	g.emit("\tmovq %%rdx, %d(%%rbp)", dHi)
	g.emit("\tmovq %d(%%rbp), %%rax", lhsOff)
	g.emit("\tmovq %d(%%rbp), %%rdx", lhsOff+8)
	g.emit("\tmovq $0, %d(%%rbp)", sgn)

	if !isUnsigned {
		p1 := g.label("i128dp1")
		g.emit("\tcmpq $0, %%rdx")
		g.emit("\tjge %s", p1)
		g.emit("\tnegq %%rax")
		g.emit("\tadcq $0, %%rdx")
		g.emit("\tnegq %%rdx")
		g.emit("\tmovq $3, %d(%%rbp)", sgn)
		g.emit("%s:", p1)

		p2 := g.label("i128dp2")
		g.emit("\tmovq %d(%%rbp), %%r8", dLo)
		g.emit("\tmovq %d(%%rbp), %%r9", dHi)
		g.emit("\tcmpq $0, %%r9")
		g.emit("\tjge %s", p2)
		g.emit("\tnegq %%r8")
		g.emit("\tadcq $0, %%r9")
		g.emit("\tnegq %%r9")
		g.emit("\tmovq %%r8, %d(%%rbp)", dLo)
		g.emit("\tmovq %%r9, %d(%%rbp)", dHi)
		g.emit("\tmovq %d(%%rbp), %%rcx", sgn)
		g.emit("\txorq $1, %%rcx")
		g.emit("\tmovq %%rcx, %d(%%rbp)", sgn)
		g.emit("%s:", p2)
	}

	g.emit("\tmovq %%rax, %d(%%rbp)", qLo)
	g.emit("\tmovq %%rdx, %d(%%rbp)", qHi)
	g.emit("\tmovq $0, %d(%%rbp)", rLo)
	g.emit("\tmovq $0, %d(%%rbp)", rHi)
	g.emit("\tmovq $128, %%rcx")

	loopL, skipL := g.label("i128dl"), g.label("i128ds")
	g.emit("%s:", loopL)
	g.emit("\tmovq %d(%%rbp), %%rax", qLo)
	g.emit("\tmovq %d(%%rbp), %%rdx", qHi)
	g.emit("\tmovq %d(%%rbp), %%r8", rLo)
	g.emit("\tmovq %d(%%rbp), %%r9", rHi)
	g.emit("\taddq %%rax, %%rax")
	g.emit("\tadcq %%rdx, %%rdx")
	g.emit("\tadcq %%r8, %%r8")
	g.emit("\tadcq %%r9, %%r9")
	g.emit("\tmovq %%r8, %%r10")
	g.emit("\tmovq %%r9, %%r11")
	g.emit("\tsubq %d(%%rbp), %%r10", dLo)
	g.emit("\tsbbq %d(%%rbp), %%r11", dHi)
	g.emit("\tjb %s", skipL)
	g.emit("\tmovq %%r10, %%r8")
	g.emit("\tmovq %%r11, %%r9")
	g.emit("\torq $1, %%rax")
	g.emit("%s:", skipL)
	g.emit("\tmovq %%rax, %d(%%rbp)", qLo)
	g.emit("\tmovq %%rdx, %d(%%rbp)", qHi)
	g.emit("\tmovq %%r8, %d(%%rbp)", rLo)
	g.emit("\tmovq %%r9, %d(%%rbp)", rHi)
	g.emit("\tdecq %%rcx")
	g.emit("\tjne %s", loopL)

	if wantRem {
		g.emit("\tmovq %d(%%rbp), %%rax", rLo)
		g.emit("\tmovq %d(%%rbp), %%rdx", rHi)
		if !isUnsigned {
			done := g.label("i128rd")
			g.emit("\tmovq %d(%%rbp), %%rcx", sgn)
			g.emit("\tandq $2, %%rcx")
			g.emit("\tcmpq $0, %%rcx")
			g.emit("\tje %s", done)
			g.emit("\tnegq %%rax")
			g.emit("\tadcq $0, %%rdx")
			g.emit("\tnegq %%rdx")
			g.emit("%s:", done)
		}
	} else {
		g.emit("\tmovq %d(%%rbp), %%rax", qLo)
		g.emit("\tmovq %d(%%rbp), %%rdx", qHi)
		if !isUnsigned {
			done := g.label("i128qd")
			g.emit("\tmovq %d(%%rbp), %%rcx", sgn)
			g.emit("\tandq $1, %%rcx")
			g.emit("\tcmpq $0, %%rcx")
			g.emit("\tje %s", done)
			g.emit("\tnegq %%rax")
			g.emit("\tadcq $0, %%rdx")
			g.emit("\tnegq %%rdx")
			g.emit("%s:", done)
		}
	}

	for i := 0; i < 7; i++ {
		g.freeTemp()
	}
}

// ---------------------------------------------------------------------------
// _Complex float / _Complex double (AT&T native: %xmm0 = real, %xmm1 = imag)
// ---------------------------------------------------------------------------

func (g *Native) genExprAsComplex(e parser.Expr) {
	ts := g.resolveType(e)
	g.genExpr(e)
	if !isComplexType(ts) {
		if !isFloatType(ts) {
			g.emit("\tcvtsi2sdq %%rax, %%xmm0")
		}
		g.emit("\txorpd %%xmm1, %%xmm1")
	}
}

func (g *Native) genComplexCompoundAssign(baseOp string, addrSlot int, lt parser.TypeSpec, right parser.Expr) {
	rhsOff := g.allocTemp16()
	g.genExprAsComplex(right)
	g.emit("\tmovsd %%xmm0, %d(%%rbp)", rhsOff)
	g.emit("\tmovsd %%xmm1, %d(%%rbp)", rhsOff+8)
	g.emit("\tmovq %d(%%rbp), %%rax", addrSlot)
	g.loadPtr(lt)
	g.emit("\tmovsd %d(%%rbp), %%xmm2", rhsOff)
	g.emit("\tmovsd %d(%%rbp), %%xmm3", rhsOff+8)
	g.freeTemp16()
	g.emitNativeComplexOp(baseOp)
	g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
	g.freeTemp()
	g.storePtr(lt)
}

func (g *Native) genComplexBin(op string, left, right parser.Expr) {
	lhsOff := g.allocTemp16()
	g.genExprAsComplex(left)
	g.emit("\tmovsd %%xmm0, %d(%%rbp)", lhsOff)
	g.emit("\tmovsd %%xmm1, %d(%%rbp)", lhsOff+8)
	g.genExprAsComplex(right)
	g.emit("\tmovapd %%xmm0, %%xmm2")
	g.emit("\tmovapd %%xmm1, %%xmm3")
	g.emit("\tmovsd %d(%%rbp), %%xmm0", lhsOff)
	g.emit("\tmovsd %d(%%rbp), %%xmm1", lhsOff+8)
	g.freeTemp16()
	g.emitNativeComplexOp(op)
}

func (g *Native) emitNativeComplexOp(op string) {
	// (a=xmm0, b=xmm1) op (c=xmm2, d=xmm3)
	switch op {
	case "+":
		g.emit("\taddsd %%xmm2, %%xmm0")
		g.emit("\taddsd %%xmm3, %%xmm1")
	case "-":
		g.emit("\tsubsd %%xmm2, %%xmm0")
		g.emit("\tsubsd %%xmm3, %%xmm1")
	case "*":
		g.emit("\tmovapd %%xmm0, %%xmm4")
		g.emit("\tmulsd %%xmm2, %%xmm4") // a*c
		g.emit("\tmovapd %%xmm1, %%xmm5")
		g.emit("\tmulsd %%xmm3, %%xmm5") // b*d
		g.emit("\tsubsd %%xmm5, %%xmm4") // a*c - b*d
		g.emit("\tmulsd %%xmm3, %%xmm0") // a*d
		g.emit("\tmulsd %%xmm2, %%xmm1") // b*c
		g.emit("\taddsd %%xmm0, %%xmm1") // imag
		g.emit("\tmovapd %%xmm4, %%xmm0") // real
	case "/":
		denomSlot := g.allocTemp()
		g.emit("\tmovapd %%xmm2, %%xmm4")
		g.emit("\tmulsd %%xmm2, %%xmm4") // c*c
		g.emit("\tmovapd %%xmm3, %%xmm5")
		g.emit("\tmulsd %%xmm3, %%xmm5") // d*d
		g.emit("\taddsd %%xmm5, %%xmm4") // denom = c*c + d*d
		g.emit("\tmovsd %%xmm4, %d(%%rbp)", denomSlot)
		g.emit("\tmovapd %%xmm0, %%xmm4")
		g.emit("\tmulsd %%xmm2, %%xmm4") // a*c
		g.emit("\tmovapd %%xmm1, %%xmm5")
		g.emit("\tmulsd %%xmm3, %%xmm5") // b*d
		g.emit("\taddsd %%xmm5, %%xmm4") // a*c + b*d
		g.emit("\tmovsd %d(%%rbp), %%xmm5", denomSlot)
		g.emit("\tdivsd %%xmm5, %%xmm4") // real
		g.emit("\tmulsd %%xmm2, %%xmm1") // b*c
		g.emit("\tmulsd %%xmm3, %%xmm0") // a*d
		g.emit("\tsubsd %%xmm0, %%xmm1") // b*c - a*d
		g.emit("\tmovsd %d(%%rbp), %%xmm5", denomSlot)
		g.emit("\tdivsd %%xmm5, %%xmm1") // imag
		g.emit("\tmovapd %%xmm4, %%xmm0")
		g.freeTemp()
	case "==":
		g.emit("\tucomisd %%xmm2, %%xmm0")
		g.emit("\tsete %%al")
		g.emit("\tsetnp %%cl")
		g.emit("\tandb %%cl, %%al")
		g.emit("\tucomisd %%xmm3, %%xmm1")
		g.emit("\tsete %%dl")
		g.emit("\tsetnp %%cl")
		g.emit("\tandb %%cl, %%dl")
		g.emit("\tandb %%dl, %%al")
		g.emit("\tmovzbq %%al, %%rax")
	case "!=":
		g.emit("\tucomisd %%xmm2, %%xmm0")
		g.emit("\tsetne %%al")
		g.emit("\tsetp %%cl")
		g.emit("\torb %%cl, %%al")
		g.emit("\tucomisd %%xmm3, %%xmm1")
		g.emit("\tsetne %%dl")
		g.emit("\tsetp %%cl")
		g.emit("\torb %%cl, %%dl")
		g.emit("\torb %%dl, %%al")
		g.emit("\tmovzbq %%al, %%rax")
	}
}
