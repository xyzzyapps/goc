package codegen

import (
	"goc/internal/parser"
)

// genVariadicRuntimeCall emits Plan 9 ARM64 calls to gocrt_*_v bridges
// (printf, sprintf, snprintf, fprintf, sscanf, fscanf, scanf).
func (g *ARM64Generator) genVariadicRuntimeCall(name string, args []parser.Expr) bool {
	spec, ok := variadicRuntimeCalls[name]
	if !ok || len(args) < spec.fixedN {
		return false
	}
	fixedArgs := args[:spec.fixedN]
	varArgs := args[spec.fixedN:]

	fixedTemps := make([]int, len(fixedArgs))
	for i, a := range fixedArgs {
		g.genExprAsInt(a)
		t := g.allocTemp()
		g.emitStoreSP("R0", t)
		fixedTemps[i] = t
	}

	varBase := 0
	if len(varArgs) > 0 {
		varBase = g.allocTempN(len(varArgs))
		for i, a := range varArgs {
			ts := g.resolveType(a)
			if isFloatType(ts) {
				g.genExprAsFloat(a)
				g.emitStoreFloatSP("F0", varBase+i*8)
			} else {
				g.genExprAsInt(a)
				g.emitStoreSP("R0", varBase+i*8)
			}
		}
	}

	// Outgoing ABI0 args start at 8(RSP)
	for i, t := range fixedTemps {
		g.emitLoadSP(t, "R0")
		g.emitStoreSP("R0", 8+i*8)
	}
	g.emit("\tMOVD $%d, R0", len(varArgs))
	g.emitStoreSP("R0", 8+spec.fixedN*8)
	if len(varArgs) > 0 {
		g.emitAddrSP(varBase, "R0")
		g.emitStoreSP("R0", 8+(spec.fixedN+1)*8)
	} else {
		g.emitStoreSP("ZR", 8+(spec.fixedN+1)*8)
	}

	g.markRuntime(spec.sym)
	g.emit("\tBL %s(SB)", spec.sym)
	retOff := 8 + (spec.fixedN+2)*8
	g.emitLoadSP(retOff, "R0")

	if len(varArgs) > 0 {
		g.freeTempN(len(varArgs))
	}
	g.freeTempN(len(fixedTemps))
	return true
}

// genExternalVariadicCall packs variadic arguments for an external (non-gocrt,
// non-C-defined) variadic function into (fixed..., nargs, argsPtr) on ARM64 ABI0.
func (g *ARM64Generator) genExternalVariadicCall(name string, args []parser.Expr) bool {
	if _, isRt := runtimeFuncs[name]; isRt {
		return false
	}
	paramSpecs := g.funcParams[name]
	fixedN := len(paramSpecs)
	if len(args) < fixedN {
		fixedN = len(args)
	}
	fixedArgs := args[:fixedN]
	varArgs := args[fixedN:]

	fixedTemps := make([]int, len(fixedArgs))
	for i, a := range fixedArgs {
		if i < len(paramSpecs) && isFloatType(paramSpecs[i]) {
			g.genExprAsFloat(a)
			t := g.allocTemp()
			g.emitStoreFloatSP("F0", t)
			fixedTemps[i] = t
		} else {
			g.genExprAsInt(a)
			t := g.allocTemp()
			g.emitStoreSP("R0", t)
			fixedTemps[i] = t
		}
	}

	varBase := 0
	if len(varArgs) > 0 {
		varBase = g.allocTempN(len(varArgs))
		for i, a := range varArgs {
			ts := g.resolveType(a)
			if isFloatType(ts) {
				g.genExprAsFloat(a)
				g.emitStoreFloatSP("F0", varBase+i*8)
			} else {
				g.genExprAsInt(a)
				g.emitStoreSP("R0", varBase+i*8)
			}
		}
	}

	for i, t := range fixedTemps {
		g.emitLoadSP(t, "R0")
		g.emitStoreSP("R0", 8+i*8)
	}
	g.emit("\tMOVD $%d, R0", len(varArgs))
	g.emitStoreSP("R0", 8+fixedN*8)
	if len(varArgs) > 0 {
		g.emitAddrSP(varBase, "R0")
		g.emitStoreSP("R0", 8+(fixedN+1)*8)
	} else {
		g.emitStoreSP("ZR", 8+(fixedN+1)*8)
	}

	g.usedExterns[name] = true
	g.emit("\tBL %s(SB)", g.resolveSymbol(name))
	retOff := 8 + (fixedN+2)*8
	retTS, hasRet := g.funcTypes[name]
	if !hasRet || !(retTS.Base == "void" && retTS.Pointers == 0) {
		if hasRet && isFloatType(retTS) {
			g.emitLoadFloatSP(retOff, "F0")
		} else {
			g.emitLoadSP(retOff, "R0")
		}
	}

	if len(varArgs) > 0 {
		g.freeTempN(len(varArgs))
	}
	g.freeTempN(len(fixedTemps))
	return true
}

// --- User variadic va_start / va_arg / va_copy / va_end ---

func (g *ARM64Generator) genVaArg(e *parser.VaArgExpr) {
	g.genLValue(e.List)
	g.emit("\tMOVD (R0), R2")     // R2 = current arg pointer
	g.emit("\tADD $8, R2, R3")    // advance pointer by 8
	g.emit("\tMOVD R3, (R0)")     // store updated va_list
	if isFloatType(e.Type) {
		g.emit("\tFMOVD (R2), F0")
	} else {
		g.emit("\tMOVD (R2), R0")
		if e.Type.Pointers == 0 && !isStructValType(e.Type) {
			g.emitNarrowScalar(e.Type)
		}
	}
}

// --- _Generic & GNU statement expressions ---

func (g *ARM64Generator) selectGeneric(e *parser.GenericExpr) parser.Expr {
	ctrl := g.resolveType(e.Ctrl)
	for _, a := range e.Assocs {
		if typesMatchGeneric(ctrl, a.Type) {
			return a.Expr
		}
	}
	if e.Default != nil {
		return e.Default
	}
	if len(e.Assocs) > 0 {
		return e.Assocs[0].Expr
	}
	return &parser.IntegerExpr{Value: 0}
}

func (g *ARM64Generator) genStmtExpr(e *parser.StmtExpr) {
	if e.Body == nil {
		return
	}
	g.pushScope()
	for i, item := range e.Body.Items {
		isLast := i == len(e.Body.Items)-1
		if item.Decl != nil {
			g.genVarDecl(item.Decl)
		}
		if item.Stmt != nil {
			if isLast {
				if es, ok := item.Stmt.(*parser.ExprStmt); ok && es.Expr != nil {
					g.genExpr(es.Expr)
					continue
				}
			}
			g.genStmt(item.Stmt)
		}
	}
	g.popScope()
}

// --- __int128 arithmetic ---

func (g *ARM64Generator) genInt128Bin(op string, left, right parser.Expr, un bool) {
	lt := g.resolveType(left)
	rt := g.resolveType(right)
	i128 := parser.TypeSpec{Base: "int128", Size: 16, IsInt128: true, IsUnsigned: un}

	lhsSlot := g.allocTempN(2)
	g.genExpr(left)
	g.emitConvert(lt, i128)
	g.emitStoreSP("R0", lhsSlot)
	g.emitStoreSP("R1", lhsSlot+8)

	g.genExpr(right)
	if op != "<<" && op != ">>" {
		g.emitConvert(rt, i128)
	}
	g.emit("\tMOVD R0, R2") // rhs lo
	g.emit("\tMOVD R1, R3") // rhs hi
	g.emitLoadSP(lhsSlot, "R0")
	g.emitLoadSP(lhsSlot+8, "R1")
	g.freeTempN(2)

	switch op {
	case "+":
		g.emit("\tADDS R2, R0, R0")
		g.emit("\tADC R3, R1, R1")
	case "-":
		g.emit("\tSUBS R2, R0, R0")
		g.emit("\tSBC R3, R1, R1")
	case "*":
		// (lo1 + hi1*2^64)*(lo2 + hi2*2^64) = (lo1*lo2) + (umulh(lo1,lo2) + lo1*hi2 + hi1*lo2)*2^64
		g.emit("\tUMULH R2, R0, R4")
		g.emit("\tMUL R3, R0, R5")
		g.emit("\tADD R5, R4, R4")
		g.emit("\tMUL R2, R1, R5")
		g.emit("\tADD R5, R4, R1")
		g.emit("\tMUL R2, R0, R0")
	case "&":
		g.emit("\tAND R2, R0, R0")
		g.emit("\tAND R3, R1, R1")
	case "|":
		g.emit("\tORR R2, R0, R0")
		g.emit("\tORR R3, R1, R1")
	case "^":
		g.emit("\tEOR R2, R0, R0")
		g.emit("\tEOR R3, R1, R1")
	case "<<":
		// shift amount in R2
		g.emit("\tAND $127, R2, R2")
		bigL := g.label("shl128_big")
		zeroL := g.label("shl128_zero")
		doneL := g.label("shl128_done")
		g.emit("\tCBZ R2, %s", zeroL)
		g.emit("\tCMP $64, R2")
		g.emit("\tBGE %s", bigL)
		g.emit("\tMOVD $64, R4")
		g.emit("\tSUB R2, R4, R4")
		g.emit("\tLSR R4, R0, R5")
		g.emit("\tLSL R2, R1, R1")
		g.emit("\tORR R5, R1, R1")
		g.emit("\tLSL R2, R0, R0")
		g.emit("\tB %s", doneL)
		g.emit("%s:", bigL)
		g.emit("\tSUB $64, R2, R2")
		g.emit("\tLSL R2, R0, R1")
		g.emit("\tMOVD $0, R0")
		g.emit("%s:", zeroL)
		g.emit("%s:", doneL)
	case ">>":
		g.emit("\tAND $127, R2, R2")
		bigL := g.label("shr128_big")
		zeroL := g.label("shr128_zero")
		doneL := g.label("shr128_done")
		g.emit("\tCBZ R2, %s", zeroL)
		g.emit("\tCMP $64, R2")
		g.emit("\tBGE %s", bigL)
		g.emit("\tMOVD $64, R4")
		g.emit("\tSUB R2, R4, R4")
		g.emit("\tLSL R4, R1, R5")
		g.emit("\tLSR R2, R0, R0")
		g.emit("\tORR R5, R0, R0")
		if un {
			g.emit("\tLSR R2, R1, R1")
		} else {
			g.emit("\tASR R2, R1, R1")
		}
		g.emit("\tB %s", doneL)
		g.emit("%s:", bigL)
		g.emit("\tSUB $64, R2, R2")
		if un {
			g.emit("\tLSR R2, R1, R0")
			g.emit("\tMOVD $0, R1")
		} else {
			g.emit("\tASR R2, R1, R0")
			g.emit("\tASR $63, R1, R1")
		}
		g.emit("%s:", zeroL)
		g.emit("%s:", doneL)
	case "==":
		g.emit("\tEOR R2, R0, R0")
		g.emit("\tEOR R3, R1, R1")
		g.emit("\tORR R1, R0, R0")
		g.emit("\tCMP $0, R0")
		g.emit("\tCSET EQ, R0")
	case "!=":
		g.emit("\tEOR R2, R0, R0")
		g.emit("\tEOR R3, R1, R1")
		g.emit("\tORR R1, R0, R0")
		g.emit("\tCMP $0, R0")
		g.emit("\tCSET NE, R0")
	case "<", "<=", ">", ">=":
		hiNeL := g.label("cmp128_hi")
		doneL := g.label("cmp128_done")
		g.emit("\tCMP R3, R1")
		g.emit("\tBNE %s", hiNeL)
		// High halves equal -> compare low halves unsigned
		g.emit("\tCMP R2, R0")
		switch op {
		case "<":
			g.emit("\tCSET LO, R0")
		case "<=":
			g.emit("\tCSET LS, R0")
		case ">":
			g.emit("\tCSET HI, R0")
		case ">=":
			g.emit("\tCSET HS, R0")
		}
		g.emit("\tB %s", doneL)
		g.emit("%s:", hiNeL)
		switch op {
		case "<", "<=":
			if un {
				g.emit("\tCSET LO, R0")
			} else {
				g.emit("\tCSET LT, R0")
			}
		case ">", ">=":
			if un {
				g.emit("\tCSET HI, R0")
			} else {
				g.emit("\tCSET GT, R0")
			}
		}
		g.emit("%s:", doneL)
	}
}

// --- _Complex arithmetic ---

func (g *ARM64Generator) genComplexBin(op string, left, right parser.Expr) {
	cplx := parser.TypeSpec{Base: "complex_double", Size: 16, IsComplex: true}
	lhsSlot := g.allocTempN(2)
	g.genExprConverted(left, cplx)
	g.emitStoreFloatSP("F0", lhsSlot)
	g.emitStoreFloatSP("F1", lhsSlot+8)

	g.genExprConverted(right, cplx)
	g.emit("\tFMOVD F0, F2") // c = right.re
	g.emit("\tFMOVD F1, F3") // d = right.im
	g.emitLoadFloatSP(lhsSlot, "F0")   // a = left.re
	g.emitLoadFloatSP(lhsSlot+8, "F1") // b = left.im
	g.freeTempN(2)

	switch op {
	case "+":
		g.emit("\tFADDD F2, F0, F0")
		g.emit("\tFADDD F3, F1, F1")
	case "-":
		g.emit("\tFSUBD F2, F0, F0")
		g.emit("\tFSUBD F3, F1, F1")
	case "*":
		// (ac - bd) + (ad + bc)i
		g.emit("\tFMULD F2, F0, F4")
		g.emit("\tFMULD F3, F1, F5")
		g.emit("\tFSUBD F5, F4, F4") // real
		g.emit("\tFMULD F3, F0, F5")
		g.emit("\tFMULD F2, F1, F6")
		g.emit("\tFADDD F6, F5, F1") // imag
		g.emit("\tFMOVD F4, F0")
	case "/":
		// denom = c*c + d*d
		g.emit("\tFMULD F2, F2, F6")
		g.emit("\tFMULD F3, F3, F7")
		g.emit("\tFADDD F7, F6, F6") // denom
		g.emit("\tFMULD F2, F0, F4")
		g.emit("\tFMULD F3, F1, F5")
		g.emit("\tFADDD F5, F4, F4")
		g.emit("\tFDIVD F6, F4, F4") // real
		g.emit("\tFMULD F2, F1, F5")
		g.emit("\tFMULD F3, F0, F7")
		g.emit("\tFSUBD F7, F5, F5")
		g.emit("\tFDIVD F6, F5, F1") // imag
		g.emit("\tFMOVD F4, F0")
	case "==":
		g.emit("\tFCMPD F2, F0")
		g.emit("\tCSET EQ, R0")
		g.emit("\tFCMPD F3, F1")
		g.emit("\tCSET EQ, R1")
		g.emit("\tAND R1, R0, R0")
	case "!=":
		g.emit("\tFCMPD F2, F0")
		g.emit("\tCSET NE, R0")
		g.emit("\tFCMPD F3, F1")
		g.emit("\tCSET NE, R1")
		g.emit("\tORR R1, R0, R0")
	}
}

// --- Builtins & ARMv8.0 LL/SC Hardware Atomics ---

func (g *ARM64Generator) genBuiltinCall(name string, args []parser.Expr) bool {
	switch name {
	case "__builtin_va_start", "va_start":
		if len(args) >= 1 {
			g.genLValue(args[0])
			g.emit("\tMOVD __va+%d(FP), R1", g.curVarArgOff)
			g.emit("\tMOVD R1, (R0)")
		}
		return true
	case "__builtin_va_copy", "va_copy":
		if len(args) >= 2 {
			g.genLValue(args[0])
			dstTmp := g.allocTemp()
			g.emitStoreSP("R0", dstTmp)
			g.genExprAsInt(args[1])
			g.emitLoadSP(dstTmp, "R14")
			g.freeTemp()
			g.emit("\tMOVD R0, (R14)")
		}
		return true
	case "__builtin_va_end", "va_end":
		return true
	case "__builtin_expect":
		if len(args) >= 1 {
			g.genExpr(args[0])
		}
		return true
	case "__builtin_constant_p":
		if len(args) >= 1 {
			switch args[0].(type) {
			case *parser.IntegerExpr, *parser.FloatExpr, *parser.StringExpr, *parser.NullptrExpr:
				g.emit("\tMOVD $1, R0")
			default:
				g.emit("\tMOVD $0, R0")
			}
		} else {
			g.emit("\tMOVD $0, R0")
		}
		return true
	case "__builtin_clz":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tCLZW R0, R0")
		}
		return true
	case "__builtin_clzl", "__builtin_clzll":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tCLZ R0, R0")
		}
		return true
	case "__builtin_ctz":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tRBITW R0, R0")
			g.emit("\tCLZW R0, R0")
		}
		return true
	case "__builtin_ctzl", "__builtin_ctzll":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tRBIT R0, R0")
			g.emit("\tCLZ R0, R0")
		}
		return true
	case "__builtin_ffs":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tMOVWU R0, R0")
			doneL := g.label("ffs_done")
			g.emit("\tCBZ R0, %s", doneL)
			g.emit("\tRBITW R0, R0")
			g.emit("\tCLZW R0, R0")
			g.emit("\tADD $1, R0, R0")
			g.emit("%s:", doneL)
		}
		return true
	case "__builtin_ffsl", "__builtin_ffsll":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			doneL := g.label("ffs_done")
			g.emit("\tCBZ R0, %s", doneL)
			g.emit("\tRBIT R0, R0")
			g.emit("\tCLZ R0, R0")
			g.emit("\tADD $1, R0, R0")
			g.emit("%s:", doneL)
		}
		return true
	case "__builtin_trap", "__builtin_unreachable":
		g.emit("\tWORD $0xd4200020") // BRK #1
		return true
	case "__builtin_popcount", "__builtin_popcountl", "__builtin_popcountll":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			if name == "__builtin_popcount" {
				g.emit("\tMOVWU R0, R0")
			}
			loopL := g.label("pop_loop")
			doneL := g.label("pop_done")
			g.emit("\tMOVD $0, R1")
			g.emit("\tCBZ R0, %s", doneL)
			g.emit("%s:", loopL)
			g.emit("\tSUB $1, R0, R2")
			g.emit("\tADD $1, R1, R1")
			g.emit("\tAND R2, R0, R0")
			g.emit("\tCBNZ R0, %s", loopL)
			g.emit("%s:", doneL)
			g.emit("\tMOVD R1, R0")
		}
		return true
	case "__builtin_bswap16":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tREV16W R0, R0")
			g.emit("\tMOVHU R0, R0")
		}
		return true
	case "__builtin_bswap32":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tREVW R0, R0")
			g.emit("\tMOVWU R0, R0")
		}
		return true
	case "__builtin_bswap64":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tREV R0, R0")
		}
		return true
	case "__builtin_add_overflow", "__builtin_sub_overflow", "__builtin_mul_overflow":
		if len(args) >= 3 {
			g.genOverflowBuiltin(name, args[0], args[1], args[2])
		}
		return true
	case "__sync_synchronize", "__atomic_thread_fence", "__atomic_signal_fence":
		g.emit("\tDMB $0xb")
		return true
	case "__sync_lock_release":
		if len(args) >= 1 {
			pt := g.resolveType(args[0])
			sz := pointeeSize(pt)
			g.genExprAsInt(args[0])
			g.emit("\tDMB $0xb")
			g.emit("\t%s ZR, (R0)", arm64StoreOp(sz))
		}
		return true
	case "__atomic_load_n":
		if len(args) >= 1 {
			pt := g.resolveType(args[0])
			sz := pointeeSize(pt)
			g.genExprAsInt(args[0])
			g.emit("\tDMB $0xb")
			g.emit("\t%s (R0), R0", arm64LoadOp(sz, pt.IsUnsigned))
			g.emit("\tDMB $0xb")
		}
		return true
	case "__atomic_store_n":
		if len(args) >= 2 {
			pt := g.resolveType(args[0])
			sz := pointeeSize(pt)
			g.genExprAsInt(args[0])
			ptrTmp := g.allocTemp()
			g.emitStoreSP("R0", ptrTmp)
			g.genExprAsInt(args[1])
			g.emitLoadSP(ptrTmp, "R2")
			g.freeTemp()
			g.emit("\tDMB $0xb")
			g.emit("\t%s R0, (R2)", arm64StoreOp(sz))
			g.emit("\tDMB $0xb")
		}
		return true
	case "__sync_fetch_and_add", "__sync_fetch_and_sub", "__sync_fetch_and_and",
		"__sync_fetch_and_or", "__sync_fetch_and_xor",
		"__sync_add_and_fetch", "__sync_sub_and_fetch", "__sync_and_and_fetch",
		"__sync_or_and_fetch", "__sync_xor_and_fetch",
		"__atomic_fetch_add", "__atomic_fetch_sub", "__atomic_fetch_and",
		"__atomic_fetch_or", "__atomic_fetch_xor",
		"__atomic_add_fetch", "__atomic_sub_fetch", "__atomic_and_fetch",
		"__atomic_or_fetch", "__atomic_xor_fetch", "__atomic_exchange_n",
		"__sync_lock_test_and_set":
		if len(args) >= 2 {
			g.genAtomicRMW(name, args[0], args[1])
		}
		return true
	case "__sync_bool_compare_and_swap", "__sync_val_compare_and_swap", "__atomic_compare_exchange_n":
		if len(args) >= 3 {
			g.genAtomicCAS(name, args[0], args[1], args[2])
		}
		return true
	}
	return false
}

func (g *ARM64Generator) genOverflowBuiltin(name string, aExpr, bExpr, outExpr parser.Expr) {
	outPt := g.resolveType(outExpr)
	sz := pointeeSize(outPt)
	isSigned := !outPt.IsUnsigned

	g.genExprAsInt(aExpr)
	aTmp := g.allocTemp()
	g.emitStoreSP("R0", aTmp)
	g.genExprAsInt(bExpr)
	bTmp := g.allocTemp()
	g.emitStoreSP("R0", bTmp)
	g.genExprAsInt(outExpr)
	ptrTmp := g.allocTemp()
	g.emitStoreSP("R0", ptrTmp)

	g.emitLoadSP(aTmp, "R0")
	g.emitLoadSP(bTmp, "R1")
	g.emitLoadSP(ptrTmp, "R2")
	g.freeTempN(3)

	if sz <= 4 {
		if isSigned {
			g.emit("\tMOVW R0, R0")
			g.emit("\tMOVW R1, R1")
		} else {
			g.emit("\tMOVWU R0, R0")
			g.emit("\tMOVWU R1, R1")
		}
		switch name {
		case "__builtin_add_overflow":
			g.emit("\tADD R1, R0, R3")
		case "__builtin_sub_overflow":
			g.emit("\tSUB R1, R0, R3")
		case "__builtin_mul_overflow":
			g.emit("\tMUL R1, R0, R3")
		}
		g.emit("\t%s R3, (R2)", arm64StoreOp(sz))
		if isSigned {
			g.emit("\tMOVW R3, R4")
		} else {
			g.emit("\tMOVWU R3, R4")
		}
		g.emit("\tCMP R4, R3")
		g.emit("\tCSET NE, R0")
		return
	}

	// 64-bit overflow check
	switch name {
	case "__builtin_add_overflow":
		g.emit("\tADDS R1, R0, R3")
		g.emit("\tMOVD R3, (R2)")
		if isSigned {
			g.emit("\tCSET VS, R0")
		} else {
			g.emit("\tCSET CS, R0")
		}
	case "__builtin_sub_overflow":
		g.emit("\tSUBS R1, R0, R3")
		g.emit("\tMOVD R3, (R2)")
		if isSigned {
			g.emit("\tCSET VS, R0")
		} else {
			g.emit("\tCSET CC, R0")
		}
	case "__builtin_mul_overflow":
		g.emit("\tMUL R1, R0, R3")
		g.emit("\tMOVD R3, (R2)")
		if isSigned {
			g.emit("\tSMULH R1, R0, R4")
			g.emit("\tASR $63, R3, R5")
			g.emit("\tCMP R5, R4")
			g.emit("\tCSET NE, R0")
		} else {
			g.emit("\tUMULH R1, R0, R4")
			g.emit("\tCMP $0, R4")
			g.emit("\tCSET NE, R0")
		}
	}
}

func (g *ARM64Generator) genAtomicRMW(name string, ptrExpr, valExpr parser.Expr) {
	pt := g.resolveType(ptrExpr)
	sz := pointeeSize(pt)
	g.genExprAsInt(ptrExpr)
	ptrTmp := g.allocTemp()
	g.emitStoreSP("R0", ptrTmp)
	g.genExprAsInt(valExpr)
	g.emit("\tMOVD R0, R1") // val
	g.emitLoadSP(ptrTmp, "R2")
	g.freeTemp()

	loopL := g.label("atom_rmw")
	is64 := sz >= 8
	g.emit("%s:", loopL)
	if is64 {
		g.emit("\tLDAXR (R2), R0")
	} else {
		g.emit("\tLDAXRW (R2), R0")
	}
	retNew := false
	switch name {
	case "__sync_fetch_and_add", "__atomic_fetch_add":
		g.emit("\tADD R1, R0, R3")
	case "__sync_add_and_fetch", "__atomic_add_fetch":
		g.emit("\tADD R1, R0, R3")
		retNew = true
	case "__sync_fetch_and_sub", "__atomic_fetch_sub":
		g.emit("\tSUB R1, R0, R3")
	case "__sync_sub_and_fetch", "__atomic_sub_fetch":
		g.emit("\tSUB R1, R0, R3")
		retNew = true
	case "__sync_fetch_and_and", "__atomic_fetch_and":
		g.emit("\tAND R1, R0, R3")
	case "__sync_and_and_fetch", "__atomic_and_fetch":
		g.emit("\tAND R1, R0, R3")
		retNew = true
	case "__sync_fetch_and_or", "__atomic_fetch_or":
		g.emit("\tORR R1, R0, R3")
	case "__sync_or_and_fetch", "__atomic_or_fetch":
		g.emit("\tORR R1, R0, R3")
		retNew = true
	case "__sync_fetch_and_xor", "__atomic_fetch_xor":
		g.emit("\tEOR R1, R0, R3")
	case "__sync_xor_and_fetch", "__atomic_xor_fetch":
		g.emit("\tEOR R1, R0, R3")
		retNew = true
	default: // exchange
		g.emit("\tMOVD R1, R3")
	}
	if is64 {
		g.emit("\tSTLXR R3, (R2), R4")
	} else {
		g.emit("\tSTLXRW R3, (R2), R4")
	}
	g.emit("\tCBNZ R4, %s", loopL)
	if retNew {
		g.emit("\tMOVD R3, R0")
	}
	if !is64 && !pt.IsUnsigned {
		g.emit("\tMOVW R0, R0")
	}
}

func (g *ARM64Generator) genAtomicCAS(name string, ptrExpr, expExpr, desExpr parser.Expr) {
	pt := g.resolveType(ptrExpr)
	sz := pointeeSize(pt)
	is64 := sz >= 8
	isAtomicCE := name == "__atomic_compare_exchange_n"

	g.genExprAsInt(ptrExpr)
	ptrTmp := g.allocTemp()
	g.emitStoreSP("R0", ptrTmp)
	g.genExprAsInt(expExpr)
	expTmp := g.allocTemp()
	g.emitStoreSP("R0", expTmp)
	g.genExprAsInt(desExpr)
	g.emit("\tMOVD R0, R3") // desired
	g.emitLoadSP(expTmp, "R1")
	g.emitLoadSP(ptrTmp, "R2")
	g.freeTempN(2)

	if isAtomicCE {
		// expExpr is a pointer to expected value!
		g.emit("\tMOVD R1, R5")
		if is64 {
			g.emit("\tMOVD (R5), R1")
		} else {
			g.emit("\tMOVWU (R5), R1")
		}
	} else if !is64 {
		g.emit("\tMOVWU R1, R1")
	}

	loopL := g.label("atom_cas")
	failL := g.label("atom_cas_fail")
	doneL := g.label("atom_cas_done")

	g.emit("%s:", loopL)
	if is64 {
		g.emit("\tLDAXR (R2), R0")
	} else {
		g.emit("\tLDAXRW (R2), R0")
	}
	g.emit("\tCMP R1, R0")
	g.emit("\tBNE %s", failL)
	if is64 {
		g.emit("\tSTLXR R3, (R2), R4")
	} else {
		g.emit("\tSTLXRW R3, (R2), R4")
	}
	g.emit("\tCBNZ R4, %s", loopL)
	if name == "__sync_bool_compare_and_swap" || isAtomicCE {
		g.emit("\tMOVD $1, R0")
	}
	g.emit("\tB %s", doneL)
	g.emit("%s:", failL)
	if isAtomicCE {
		if is64 {
			g.emit("\tMOVD R0, (R5)")
		} else {
			g.emit("\tMOVW R0, (R5)")
		}
		g.emit("\tMOVD $0, R0")
	} else if name == "__sync_bool_compare_and_swap" {
		g.emit("\tMOVD $0, R0")
	} else if !is64 && !pt.IsUnsigned {
		g.emit("\tMOVW R0, R0")
	}
	g.emit("%s:", doneL)
}
