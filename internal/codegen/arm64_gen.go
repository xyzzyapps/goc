package codegen

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"

	"goc/internal/parser"
)

// ARM64Generator emits Go Plan 9 ARM64 assembly (ABI0, compatible with
// GOOS=android|linux|darwin|windows GOARCH=arm64 and runtime/gocrt).
type ARM64Generator struct {
	buf       strings.Builder
	BuildMode string
	MainSymbol string

	definedFuncs  map[string]bool
	funcTypes     map[string]parser.TypeSpec
	funcParams    map[string][]parser.TypeSpec
	funcVariadic  map[string]bool
	globals       map[string]parser.TypeSpec
	usedRuntime   map[string]bool
	usedExterns   map[string]bool
	callbackFuncs []CallbackFunc
	constructors  []string
	destructors   []string

	// Per-function state
	curFuncName  string
	curRetType   parser.TypeSpec
	curHasSret   bool
	curSretOff   int
	curVariadic  bool
	curVarArgOff int
	curArgsArea  int // outgoing call area size (offsets start at 8(RSP))
	curTempBase  int // start of temp area (relative to RSP, >= 8 + curArgsArea)
	curTempSp    int // current temp offset
	curTempMax   int // high-water mark of temp offset
	curLocalOff  int // next local allocation offset (relative to RSP)
	curFrameSize int // final frame size (multiple of 16)
	scopes       []arm64Scope
	staticLocals []arm64StaticLocal
	labelCount   int
	loopStack    []arm64LoopLabels
	switchDepth  int

	// Data tables emitted at end of file
	strings    []arm64StrLit
	wideStrs   []arm64WideLit
	floats     []arm64FloatLit
	floatMap   map[uint64]string
	strCount   int
	floatCount int
}

type arm64Local struct {
	offset     int // byte offset from RSP (always >= 8)
	typ        parser.TypeSpec
	isVLA      bool
	vlaSizeOff int // offset of saved runtime byte size for sizeof(vla)
	staticSym  string
}

type arm64Scope struct {
	vars     map[string]arm64Local
	vlaSlots []int // stack offsets storing heap pointers to free on scope exit
}

type arm64StaticLocal struct {
	sym  string
	typ  parser.TypeSpec
	init parser.Expr
}

type arm64LoopLabels struct {
	breakLabel    string
	continueLabel string
	scopeDepth    int
}

type arm64StrLit struct {
	label string
	val   string
}

type arm64WideLit struct {
	label string
	bytes []byte
}

type arm64FloatLit struct {
	label string
	bits  uint64
}

// NewARM64 returns a new Go Plan 9 ARM64 assembly generator.
func NewARM64() *ARM64Generator {
	return &ARM64Generator{
		definedFuncs: make(map[string]bool),
		funcTypes:    make(map[string]parser.TypeSpec),
		funcParams:   make(map[string][]parser.TypeSpec),
		funcVariadic: make(map[string]bool),
		globals:      make(map[string]parser.TypeSpec),
		usedRuntime:  make(map[string]bool),
		usedExterns:  make(map[string]bool),
		floatMap:     make(map[uint64]string),
	}
}

func (g *ARM64Generator) UsedRuntimeFuncs() map[string]bool { return g.usedRuntime }
func (g *ARM64Generator) UsedExternFuncs() map[string]bool  { return g.usedExterns }
func (g *ARM64Generator) CallbackFuncs() []CallbackFunc     { return g.callbackFuncs }
func (g *ARM64Generator) Constructors() []string            { return g.constructors }
func (g *ARM64Generator) GetMainSymbol() string             { return g.MainSymbol }

func (g *ARM64Generator) emit(format string, args ...any) {
	fmt.Fprintf(&g.buf, format+"\n", args...)
}

func (g *ARM64Generator) label(prefix string) string {
	g.labelCount++
	return fmt.Sprintf("%s_%d", prefix, g.labelCount)
}

func (g *ARM64Generator) markRuntime(sym string) {
	name := strings.TrimPrefix(sym, "·")
	g.usedRuntime[name] = true
}

func (g *ARM64Generator) resolveSymbol(name string) string {
	if name == "main" && g.MainSymbol != "" {
		return "·" + g.MainSymbol
	}
	if g.definedFuncs[name] {
		return "·" + name
	}
	if rt, ok := runtimeFuncs[name]; ok {
		g.markRuntime(rt)
		return rt
	}
	if _, isGlob := g.globals[name]; !isGlob {
		g.usedExterns[name] = true
	}
	return "·" + name
}

// --- Safe ARM64 RSP/immediate helpers ---

func (g *ARM64Generator) emitAddrSP(off int, dst string) {
	if off == 0 {
		g.emit("\tMOVD RSP, %s", dst)
	} else if off > 0 && off <= 4095 {
		g.emit("\tADD $%d, RSP, %s", off, dst)
	} else {
		g.emit("\tMOVD $%d, R15", off)
		g.emit("\tADD R15, RSP, %s", dst)
	}
}

func (g *ARM64Generator) emitLoadSP(off int, dst string) {
	if off >= 0 && off%8 == 0 && off <= 32760 {
		g.emit("\tMOVD %d(RSP), %s", off, dst)
	} else {
		g.emitAddrSP(off, "R15")
		g.emit("\tMOVD (R15), %s", dst)
	}
}

func (g *ARM64Generator) emitStoreSP(src string, off int) {
	if off >= 0 && off%8 == 0 && off <= 32760 {
		g.emit("\tMOVD %s, %d(RSP)", src, off)
	} else {
		g.emitAddrSP(off, "R15")
		g.emit("\tMOVD %s, (R15)", src)
	}
}

func (g *ARM64Generator) emitLoadFloatSP(off int, dst string) {
	if off >= 0 && off%8 == 0 && off <= 32760 {
		g.emit("\tFMOVD %d(RSP), %s", off, dst)
	} else {
		g.emitAddrSP(off, "R15")
		g.emit("\tFMOVD (R15), %s", dst)
	}
}

func (g *ARM64Generator) emitStoreFloatSP(src string, off int) {
	if off >= 0 && off%8 == 0 && off <= 32760 {
		g.emit("\tFMOVD %s, %d(RSP)", src, off)
	} else {
		g.emitAddrSP(off, "R15")
		g.emit("\tFMOVD %s, (R15)", src)
	}
}

func (g *ARM64Generator) emitAddImm(reg string, imm int) {
	if imm == 0 {
		return
	}
	if imm > 0 && imm <= 4095 {
		g.emit("\tADD $%d, %s, %s", imm, reg, reg)
	} else if imm < 0 && -imm <= 4095 {
		g.emit("\tSUB $%d, %s, %s", -imm, reg, reg)
	} else {
		g.emit("\tMOVD $%d, R15", imm)
		g.emit("\tADD R15, %s, %s", reg, reg)
	}
}

func arm64LoadOp(size int, unsigned bool) string {
	switch size {
	case 1:
		if unsigned {
			return "MOVBU"
		}
		return "MOVB"
	case 2:
		if unsigned {
			return "MOVHU"
		}
		return "MOVH"
	case 4:
		if unsigned {
			return "MOVWU"
		}
		return "MOVW"
	default:
		return "MOVD"
	}
}

func arm64StoreOp(size int) string {
	switch size {
	case 1:
		return "MOVB"
	case 2:
		return "MOVH"
	case 4:
		return "MOVW"
	default:
		return "MOVD"
	}
}

func (g *ARM64Generator) loadTypedFromReg(addrReg string, ts parser.TypeSpec) {
	if isComplexType(ts) {
		if ts.Base == "complex_float" {
			g.emit("\tFMOVS 0(%s), F0", addrReg)
			g.emit("\tFCVTDS F0, F0")
			g.emit("\tFMOVS 4(%s), F1", addrReg)
			g.emit("\tFCVTDS F1, F1")
		} else {
			g.emit("\tFMOVD 0(%s), F0", addrReg)
			g.emit("\tFMOVD 8(%s), F1", addrReg)
		}
		return
	}
	if isFloatType(ts) {
		if ts.Size == 4 {
			g.emit("\tFMOVS (%s), F0", addrReg)
			g.emit("\tFCVTDS F0, F0")
		} else {
			g.emit("\tFMOVD (%s), F0", addrReg)
		}
		return
	}
	if isInt128Type(ts) {
		g.emit("\tMOVD 8(%s), R1", addrReg)
		g.emit("\tMOVD 0(%s), R0", addrReg)
		return
	}
	sz := ts.Size
	if ts.Pointers > 0 || sz <= 0 {
		sz = 8
	}
	g.emit("\t%s (%s), R0", arm64LoadOp(sz, ts.IsUnsigned || ts.IsBool), addrReg)
}

func (g *ARM64Generator) storeTypedToReg(addrReg string, ts parser.TypeSpec) {
	if isComplexType(ts) {
		if ts.Base == "complex_float" {
			g.emit("\tFCVTSD F0, F2")
			g.emit("\tFMOVS F2, 0(%s)", addrReg)
			g.emit("\tFCVTSD F1, F2")
			g.emit("\tFMOVS F2, 4(%s)", addrReg)
		} else {
			g.emit("\tFMOVD F0, 0(%s)", addrReg)
			g.emit("\tFMOVD F1, 8(%s)", addrReg)
		}
		return
	}
	if isFloatType(ts) {
		if ts.Size == 4 {
			g.emit("\tFCVTSD F0, F2")
			g.emit("\tFMOVS F2, (%s)", addrReg)
		} else {
			g.emit("\tFMOVD F0, (%s)", addrReg)
		}
		return
	}
	if isInt128Type(ts) {
		g.emit("\tMOVD R0, 0(%s)", addrReg)
		g.emit("\tMOVD R1, 8(%s)", addrReg)
		return
	}
	if ts.IsBool && ts.Pointers == 0 {
		g.emit("\tCMP $0, R0")
		g.emit("\tCSET NE, R0")
	}
	sz := ts.Size
	if ts.Pointers > 0 || sz <= 0 {
		sz = 8
	}
	g.emit("\t%s R0, (%s)", arm64StoreOp(sz), addrReg)
}

func (g *ARM64Generator) loadLocal(loc arm64Local) {
	if loc.staticSym != "" {
		g.emit("\tMOVD $·%s(SB), R14", loc.staticSym)
		if loc.typ.ArrayLen != 0 || isStructValType(loc.typ) {
			g.emit("\tMOVD R14, R0")
			return
		}
		g.loadTypedFromReg("R14", loc.typ)
		return
	}
	if loc.isVLA {
		g.emitLoadSP(loc.offset, "R0")
		return
	}
	if loc.typ.ArrayLen != 0 || isStructValType(loc.typ) {
		g.emitAddrSP(loc.offset, "R0")
		return
	}
	g.emitAddrSP(loc.offset, "R14")
	g.loadTypedFromReg("R14", loc.typ)
}

func (g *ARM64Generator) storeLocal(loc arm64Local) {
	if loc.staticSym != "" {
		g.emit("\tMOVD $·%s(SB), R14", loc.staticSym)
		g.storeTypedToReg("R14", loc.typ)
		return
	}
	g.emitAddrSP(loc.offset, "R14")
	g.storeTypedToReg("R14", loc.typ)
}

func (g *ARM64Generator) copyBytes(srcReg, dstReg string, size int) {
	if size <= 0 {
		return
	}
	off := 0
	for off+8 <= size {
		if off <= 32760 {
			g.emit("\tMOVD %d(%s), R12", off, srcReg)
			g.emit("\tMOVD R12, %d(%s)", off, dstReg)
		} else {
			g.emit("\tMOVD $%d, R15", off)
			g.emit("\tADD R15, %s, R13", srcReg)
			g.emit("\tMOVD (R13), R12")
			g.emit("\tADD R15, %s, R13", dstReg)
			g.emit("\tMOVD R12, (R13)")
		}
		off += 8
	}
	for off+4 <= size {
		g.emit("\tMOVWU %d(%s), R12", off, srcReg)
		g.emit("\tMOVW R12, %d(%s)", off, dstReg)
		off += 4
	}
	for off < size {
		g.emit("\tMOVBU %d(%s), R12", off, srcReg)
		g.emit("\tMOVB R12, %d(%s)", off, dstReg)
		off++
	}
}

func (g *ARM64Generator) zeroStackBytes(baseOff, size int) {
	off := 0
	for off+8 <= size {
		g.emitStoreSP("ZR", baseOff+off)
		off += 8
	}
	for off < size {
		g.emitAddrSP(baseOff+off, "R15")
		g.emit("\tMOVB ZR, (R15)")
		off++
	}
}

// --- Scope & temp management ---

func (g *ARM64Generator) pushScope() {
	g.scopes = append(g.scopes, arm64Scope{vars: make(map[string]arm64Local)})
}

func (g *ARM64Generator) popScope() {
	if len(g.scopes) == 0 {
		return
	}
	top := g.scopes[len(g.scopes)-1]
	g.freeScopeVLAs(top)
	g.scopes = g.scopes[:len(g.scopes)-1]
}

func (g *ARM64Generator) freeScopeVLAs(sc arm64Scope) {
	if len(sc.vlaSlots) == 0 {
		return
	}
	g.markRuntime("·gocrt_free")
	for i := len(sc.vlaSlots) - 1; i >= 0; i-- {
		g.emitLoadSP(sc.vlaSlots[i], "R0")
		g.emitStoreSP("R0", 8)
		g.emit("\tBL ·gocrt_free(SB)")
	}
}

func (g *ARM64Generator) freeVLAsDownTo(depth int) {
	for i := len(g.scopes) - 1; i >= depth && i >= 0; i-- {
		g.freeScopeVLAs(g.scopes[i])
	}
}

func (g *ARM64Generator) lookupLocal(name string) (arm64Local, bool) {
	for i := len(g.scopes) - 1; i >= 0; i-- {
		if loc, ok := g.scopes[i].vars[name]; ok {
			return loc, true
		}
	}
	return arm64Local{}, false
}

func (g *ARM64Generator) declareLocal(name string, loc arm64Local) {
	g.scopes[len(g.scopes)-1].vars[name] = loc
}

func (g *ARM64Generator) allocTemp() int {
	off := g.curTempSp
	g.curTempSp += 8
	if g.curTempSp > g.curTempMax {
		g.curTempMax = g.curTempSp
	}
	return off
}

func (g *ARM64Generator) allocTempN(n int) int {
	off := g.curTempSp
	g.curTempSp += n * 8
	if g.curTempSp > g.curTempMax {
		g.curTempMax = g.curTempSp
	}
	return off
}

func (g *ARM64Generator) freeTemp() {
	if g.curTempSp >= g.curTempBase+8 {
		g.curTempSp -= 8
	}
}

func (g *ARM64Generator) freeTempN(n int) {
	if g.curTempSp >= g.curTempBase+n*8 {
		g.curTempSp -= n * 8
	}
}

func (g *ARM64Generator) allocLocalAnon(size int) int {
	if size < 8 {
		size = 8
	}
	g.curLocalOff = alignUp(g.curLocalOff, 8)
	off := g.curLocalOff
	g.curLocalOff += alignUp(size, 8)
	return off
}

// --- Top-level Program generation ---

func (g *ARM64Generator) Generate(prog *parser.Program) string {
	parser.PruneUnreachableStatics(prog)
	parser.FoldProgram(prog)

	g.emit("#include \"textflag.h\"")
	g.emit("// Generated by gocc --go -arch arm64 (Go Plan 9 ARM64 assembly)")
	g.emit("")
	// Shared noptr stackmap for Go runtime stack growth (deep recursion safety)
	g.emit("DATA ·__goc_noptr+0(SB)/4, $1")
	g.emit("DATA ·__goc_noptr+4(SB)/4, $0")
	g.emit("GLOBL ·__goc_noptr(SB), DUPOK|RODATA|NOPTR, $8")
	g.emit("")

	// First pass: register function signatures & globals
	for _, decl := range prog.Decls {
		switch d := decl.(type) {
		case *parser.FunctionDecl:
			g.funcTypes[d.Name] = d.Type
			var ptypes []parser.TypeSpec
			for _, p := range d.Params {
				ptypes = append(ptypes, p.Type)
			}
			g.funcParams[d.Name] = ptypes
			g.funcVariadic[d.Name] = d.IsVariadic
			if d.Body != nil && !d.IsExtern {
				g.definedFuncs[d.Name] = true
				if d.IsConstructor {
					g.constructors = append(g.constructors, d.Name)
				}
				if d.IsDestructor {
					g.destructors = append(g.destructors, d.Name)
				}
			}
		case *parser.GlobalDecl:
			if d.Name != "" {
				prev := g.globals[d.Name]
				ts := d.Type
				if prev.ArrayLen > 0 && ts.ArrayLen != 0 && prev.Size > ts.Size {
					ts.Size = prev.Size
					ts.ArrayLen = prev.ArrayLen
				}
				if !d.IsExtern || prev.Size == 0 || ts.Size > prev.Size {
					g.globals[d.Name] = ts
				}
			}
		}
	}

	// Emit globals (skipping extern declarations and duplicates)
	emittedGlobs := make(map[string]bool)
	for _, decl := range prog.Decls {
		if gd, ok := decl.(*parser.GlobalDecl); ok && gd.Name != "" && !(gd.IsExtern && gd.Init == nil) {
			if emittedGlobs[gd.Name] {
				continue
			}
			emittedGlobs[gd.Name] = true
			g.emitGlobalDecl(gd)
		}
	}

	// Emit functions
	for _, decl := range prog.Decls {
		if fd, ok := decl.(*parser.FunctionDecl); ok {
			if fd.Body != nil && !fd.IsExtern {
				g.genFunc(fd)
			} else if fd.Alias != "" {
				g.genAliasFunc(fd)
			}
		}
	}

	// Emit static local variables gathered across all functions
	for _, sl := range g.staticLocals {
		g.emitGlobalDecl(&parser.GlobalDecl{
			Name: sl.sym,
			Type: sl.typ,
			Init: sl.init,
		})
	}

	// Emit callback address-getter helpers when external DLL FFI functions are referenced
	if len(g.usedExterns) > 0 {
		emittedAddr := make(map[string]bool)
		for _, decl := range prog.Decls {
			fd, ok := decl.(*parser.FunctionDecl)
			if !ok || fd.Body == nil || fd.IsExtern || fd.Name == "" || fd.Name == "main" || fd.IsVariadic || emittedAddr[fd.Name] {
				continue
			}
			if !isCallbackEligible(fd) {
				continue
			}
			emittedAddr[fd.Name] = true
			g.callbackFuncs = append(g.callbackFuncs, CallbackFunc{Name: fd.Name, NArgs: len(fd.Params)})
			g.emit("TEXT ·__gocc_addr_%s(SB), NOSPLIT, $0-8", fd.Name)
			g.emit("\tMOVD $%s(SB), R0", g.resolveSymbol(fd.Name))
			g.emit("\tMOVD R0, ret+0(FP)")
			g.emit("\tRET")
			g.emit("")
		}
	}

	// Emit constructor runner if needed
	if len(g.constructors) > 0 {
		g.emit("TEXT ·__gocc_ctors(SB), $16-0")
		g.emit("\tFUNCDATA $0, ·__goc_noptr(SB)")
		g.emit("\tFUNCDATA $1, ·__goc_noptr(SB)")
		for _, c := range g.constructors {
			g.emit("\tBL %s(SB)", g.resolveSymbol(c))
		}
		g.emit("\tRET")
		g.emit("")
	}

	// Emit string, wide-string, and float constant pools
	g.emitDataPools()
	return g.buf.String()
}

func (g *ARM64Generator) emitGlobalDecl(gd *parser.GlobalDecl) {
	ts := gd.Type
	if prev, ok := g.globals[gd.Name]; ok && prev.ArrayLen > 0 && ts.ArrayLen != 0 && prev.Size > ts.Size {
		ts.Size = prev.Size
		ts.ArrayLen = prev.ArrayLen
	}
	sz := ts.Size
	if sz <= 0 {
		sz = 8
	}
	if gd.Type.Pointers > 0 && gd.Type.ArrayLen == 0 {
		sz = 8
	}
	if gd.Type.ArrayLen <= 0 && gd.Init != nil {
		if se, ok := gd.Init.(*parser.StringExpr); ok && gd.Type.Base == "char" && gd.Type.Pointers == 0 {
			sz = len(se.Value) + 1
		}
		if il, ok := gd.Init.(*parser.InitListExpr); ok && gd.Type.ElemSize > 0 {
			sz = len(il.Items) * gd.Type.ElemSize
		}
	}
	allocSz := alignUp(sz, 8)
	flags := "NOPTR"
	if gd.IsWeak {
		flags = "DUPOK|NOPTR"
	}

	if gd.Init == nil {
		g.emit("GLOBL ·%s(SB), %s, $%d", gd.Name, flags, allocSz)
		g.emit("")
		return
	}

	buf := make([]byte, allocSz)
	var symRelocs []arm64DataReloc
	g.fillGlobalBytes(gd.Init, gd.Type, buf, 0, &symRelocs)
	g.emitDataBytes("·"+gd.Name, buf, symRelocs, flags)
}

type arm64DataReloc struct {
	off int
	sym string
}

func (g *ARM64Generator) fillGlobalBytes(init parser.Expr, ts parser.TypeSpec, buf []byte, baseOff int, relocs *[]arm64DataReloc) {
	if init == nil || baseOff >= len(buf) {
		return
	}
	switch v := init.(type) {
	case *parser.StringExpr:
		if ts.Pointers > 0 && ts.ArrayLen == 0 {
			lbl := g.makeStrLabel(v.Value)
			*relocs = append(*relocs, arm64DataReloc{off: baseOff, sym: "·" + lbl})
			return
		}
		copy(buf[baseOff:], []byte(v.Value))
		return
	case *parser.WideStringExpr:
		raw := encodeWideString(v.Value, v.CharSize)
		if ts.Pointers > 0 && ts.ArrayLen == 0 {
			lbl := g.makeWideLabel(raw)
			*relocs = append(*relocs, arm64DataReloc{off: baseOff, sym: "·" + lbl})
			return
		}
		copy(buf[baseOff:], raw)
		return
	case *parser.IdentExpr:
		if g.definedFuncs[v.Name] || g.globals[v.Name].Size > 0 {
			*relocs = append(*relocs, arm64DataReloc{off: baseOff, sym: g.resolveSymbol(v.Name)})
			return
		}
	case *parser.UnaryExpr:
		if v.Op == "&" {
			if id, ok := v.Operand.(*parser.IdentExpr); ok {
				*relocs = append(*relocs, arm64DataReloc{off: baseOff, sym: g.resolveSymbol(id.Name)})
				return
			}
		}
	case *parser.InitListExpr:
		posIdx := 0
		for i, item := range v.Items {
			var desig parser.InitDesignator
			if i < len(v.Designators) {
				desig = v.Designators[i]
			}
			elemOff := baseOff + posIdx*8
			elemTS := parser.TypeSpec{Base: "int", Size: 8}
			if (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.ArrayLen == 0 {
				fi := posIdx
				if desig.Field != "" {
					for idx, f := range ts.Fields {
						if f.Name == desig.Field {
							fi = idx
							break
						}
					}
				}
				if fi < len(ts.Fields) {
					elemOff = baseOff + ts.Fields[fi].Off
					elemTS = ts.Fields[fi].Type
				}
				posIdx = fi + 1
			} else if ts.ElemSize > 0 {
				ei := posIdx
				if desig.HasIndex {
					ei = desig.Index
				}
				elemOff = baseOff + ei*ts.ElemSize
				elemTS = ts.ArrayElemType()
				posIdx = ei + 1
			} else {
				posIdx++
			}
			g.fillGlobalBytes(item, elemTS, buf, elemOff, relocs)
		}
		return
	}

	if isFloatType(ts) {
		fv, _ := evalConstGlobalFloat(init)
		if ts.Size == 4 && baseOff+4 <= len(buf) {
			binary.LittleEndian.PutUint32(buf[baseOff:], math.Float32bits(float32(fv)))
		} else if baseOff+8 <= len(buf) {
			binary.LittleEndian.PutUint64(buf[baseOff:], math.Float64bits(fv))
		}
		return
	}
	iv, _ := evalConstGlobalInt(init)
	sz := ts.Size
	if ts.Pointers > 0 || sz <= 0 {
		sz = 8
	}
	switch sz {
	case 1:
		if baseOff < len(buf) {
			buf[baseOff] = byte(iv)
		}
	case 2:
		if baseOff+2 <= len(buf) {
			binary.LittleEndian.PutUint16(buf[baseOff:], uint16(iv))
		}
	case 4:
		if baseOff+4 <= len(buf) {
			binary.LittleEndian.PutUint32(buf[baseOff:], uint32(iv))
		}
	default:
		if baseOff+8 <= len(buf) {
			binary.LittleEndian.PutUint64(buf[baseOff:], uint64(iv))
		}
	}
}

func (g *ARM64Generator) emitDataBytes(sym string, buf []byte, relocs []arm64DataReloc, flags string) {
	relocAt := map[int]string{}
	for _, r := range relocs {
		relocAt[r.off] = r.sym
	}
	for off := 0; off < len(buf); {
		if rsym, ok := relocAt[off]; ok {
			g.emit("DATA %s+%d(SB)/8, $%s(SB)", sym, off, rsym)
			off += 8
			continue
		}
		if off+8 <= len(buf) {
			hasInnerReloc := false
			for k := 1; k < 8; k++ {
				if _, ok := relocAt[off+k]; ok {
					hasInnerReloc = true
					break
				}
			}
			if !hasInnerReloc {
				v := binary.LittleEndian.Uint64(buf[off : off+8])
				if v != 0 {
					g.emit("DATA %s+%d(SB)/8, $0x%x", sym, off, v)
				}
				off += 8
				continue
			}
		}
		if buf[off] != 0 {
			g.emit("DATA %s+%d(SB)/1, $0x%x", sym, off, buf[off])
		}
		off++
	}
	g.emit("GLOBL %s(SB), %s, $%d", sym, flags, len(buf))
	g.emit("")
}

func (g *ARM64Generator) makeStrLabel(s string) string {
	g.strCount++
	lbl := fmt.Sprintf("__str_%d", g.strCount)
	g.strings = append(g.strings, arm64StrLit{label: lbl, val: s})
	return lbl
}

func (g *ARM64Generator) makeWideLabel(raw []byte) string {
	g.strCount++
	lbl := fmt.Sprintf("__wstr_%d", g.strCount)
	g.wideStrs = append(g.wideStrs, arm64WideLit{label: lbl, bytes: raw})
	return lbl
}

func (g *ARM64Generator) makeFloatLabel(bits uint64) string {
	if lbl, ok := g.floatMap[bits]; ok {
		return lbl
	}
	g.floatCount++
	lbl := fmt.Sprintf("__flt_%d", g.floatCount)
	g.floatMap[bits] = lbl
	g.floats = append(g.floats, arm64FloatLit{label: lbl, bits: bits})
	return lbl
}

func (g *ARM64Generator) emitDataPools() {
	for _, s := range g.strings {
		raw := append([]byte(s.val), 0)
		alloc := alignUp(len(raw), 8)
		buf := make([]byte, alloc)
		copy(buf, raw)
		g.emitDataBytes("·"+s.label, buf, nil, "RODATA|NOPTR")
	}
	for _, w := range g.wideStrs {
		alloc := alignUp(len(w.bytes), 8)
		buf := make([]byte, alloc)
		copy(buf, w.bytes)
		g.emitDataBytes("·"+w.label, buf, nil, "RODATA|NOPTR")
	}
	for _, f := range g.floats {
		g.emit("DATA ·%s+0(SB)/8, $0x%016x", f.label, f.bits)
		g.emit("GLOBL ·%s(SB), RODATA|NOPTR, $8", f.label)
	}
}

// --- Function generation ---

func (g *ARM64Generator) genAliasFunc(fd *parser.FunctionDecl) {
	sym := g.resolveSymbol(fd.Name)
	target := g.resolveSymbol(fd.Alias)
	g.emit("TEXT %s(SB), NOSPLIT, $0-0", sym)
	g.emit("\tB %s(SB)", target)
	g.emit("")
}

func (g *ARM64Generator) genFunc(fd *parser.FunctionDecl) {
	symName := fd.Name
	if symName == "main" && g.MainSymbol != "" {
		symName = g.MainSymbol
	}
	g.curFuncName = symName
	g.curRetType = fd.Type
	g.curHasSret = needsSret(fd.Type)
	g.curVariadic = fd.IsVariadic
	g.scopes = nil
	g.loopStack = nil
	g.switchDepth = 0

	// Compute incoming ABI0 argsize (including hidden sret & return slot)
	argOff := 0
	if g.curHasSret {
		argOff += 8
	}
	for _, p := range fd.Params {
		argOff += paramSlotBytes(p.Type)
	}
	if g.curVariadic {
		g.curVarArgOff = argOff
		argOff += 8
	}
	retOff := argOff
	retSize := 0
	if !g.curHasSret && !(fd.Type.Base == "void" && fd.Type.Pointers == 0) {
		if isInt128Type(fd.Type) || (isComplexType(fd.Type) && fd.Type.Base == "complex_double") {
			retSize = 16
		} else {
			retSize = 8
		}
	}
	totalArgSize := argOff + retSize

	// Pre-scan call arg budget and local bytes
	maxCallArgs := g.countMaxCallArgs(fd.Body)
	if maxCallArgs < 8 {
		maxCallArgs = 8
	}
	// Reserve generous outgoing call area (args + ret) plus temp stack area.
	// On Plan 9 ARM64, outgoing args start at 8(RSP) (0(RSP) is saved LR).
	g.curArgsArea = (maxCallArgs + 4) * 8
	g.curTempBase = 8 + g.curArgsArea
	g.curTempSp = g.curTempBase
	g.curTempMax = g.curTempBase

	// Generate body into a scratch builder first so we know exact temp + local size!
	savedBuf := g.buf
	g.buf = strings.Builder{}

	// Leave a generous temp zone (16 slots = 128B, grown dynamically if needed by 2nd pass)
	// Actually we can put locals AFTER a generous temp area of 256 bytes (32 nested temps!).
	tempReserve := 256
	if maxCallArgs*8+128 > tempReserve {
		tempReserve = alignUp(maxCallArgs*8+128, 16)
	}
	g.curLocalOff = g.curTempBase + tempReserve

	g.pushScope()

	// Spill incoming ABI0 parameters into local frame slots
	fpOff := 0
	if g.curHasSret {
		sretSlot := g.allocLocalAnon(8)
		g.curSretOff = sretSlot
		g.emit("\tMOVD sret+%d(FP), R0", fpOff)
		g.emitStoreSP("R0", sretSlot)
		fpOff += 8
	}
	for _, p := range fd.Params {
		pslot := paramSlotBytes(p.Type)
		locSz := localSizeOf(p.Type)
		locOff := g.allocLocalAnon(locSz)
		loc := arm64Local{offset: locOff, typ: p.Type}
		if p.Name != "" {
			g.declareLocal(p.Name, loc)
		}
		if isStructValType(p.Type) && p.Type.Size > 8 {
			// Copy multi-word struct param directly from FP slots to local slot
			for off := 0; off < pslot; off += 8 {
				g.emit("\tMOVD %s+%d(FP), R0", safeFPName(p.Name), fpOff+off)
				g.emitStoreSP("R0", locOff+off)
			}
		} else if isInt128Type(p.Type) {
			g.emit("\tMOVD %s+%d(FP), R0", safeFPName(p.Name), fpOff)
			g.emit("\tMOVD %s+%d(FP), R1", safeFPName(p.Name), fpOff+8)
			g.emitStoreSP("R0", locOff)
			g.emitStoreSP("R1", locOff+8)
		} else if isComplexType(p.Type) {
			if p.Type.Base == "complex_float" {
				g.emit("\tFMOVS %s+%d(FP), F0", safeFPName(p.Name), fpOff)
				g.emit("\tFMOVS %s+%d(FP), F1", safeFPName(p.Name), fpOff+4)
				g.emitAddrSP(locOff, "R14")
				g.emit("\tFMOVS F0, 0(R14)")
				g.emit("\tFMOVS F1, 4(R14)")
			} else {
				g.emit("\tFMOVD %s+%d(FP), F0", safeFPName(p.Name), fpOff)
				g.emit("\tFMOVD %s+%d(FP), F1", safeFPName(p.Name), fpOff+8)
				g.emitStoreFloatSP("F0", locOff)
				g.emitStoreFloatSP("F1", locOff+8)
			}
		} else if isFloatType(p.Type) {
			g.emit("\tFMOVD %s+%d(FP), F0", safeFPName(p.Name), fpOff)
			g.storeLocal(loc)
		} else {
			g.emit("\tMOVD %s+%d(FP), R0", safeFPName(p.Name), fpOff)
			g.storeLocal(loc)
		}
		fpOff += pslot
	}

	g.genCompoundStmt(fd.Body)

	// Default fallthrough return value = 0
	if !g.curHasSret && !(fd.Type.Base == "void" && fd.Type.Pointers == 0) {
		if isFloatType(fd.Type) {
			g.emit("\tFMOVD ZR, F0")
		} else if isComplexType(fd.Type) {
			g.emit("\tFMOVD ZR, F0")
			g.emit("\tFMOVD ZR, F1")
		} else {
			g.emit("\tMOVD $0, R0")
			if isInt128Type(fd.Type) {
				g.emit("\tMOVD $0, R1")
			}
		}
	}

	g.emit("epilogue_%s:", symName)
	g.freeVLAsDownTo(0)
	if g.curHasSret {
		// Return already written into *sret
	} else if retSize > 0 {
		if isComplexType(fd.Type) {
			if fd.Type.Base == "complex_float" {
				g.emit("\tFCVTSD F0, F0")
				g.emit("\tFCVTSD F1, F1")
				g.emit("\tFMOVS F0, r+%d(FP)", retOff)
				g.emit("\tFMOVS F1, r+%d(FP)", retOff+4)
			} else {
				g.emit("\tFMOVD F0, r+%d(FP)", retOff)
				g.emit("\tFMOVD F1, r+%d(FP)", retOff+8)
			}
		} else if isFloatType(fd.Type) {
			g.emit("\tFMOVD F0, r+%d(FP)", retOff)
		} else if isInt128Type(fd.Type) {
			g.emit("\tMOVD R0, r+%d(FP)", retOff)
			g.emit("\tMOVD R1, r+%d(FP)", retOff+8)
		} else {
			if fd.Type.Pointers == 0 && !isStructValType(fd.Type) {
				g.emitNarrowScalar(fd.Type)
			}
			g.emit("\tMOVD R0, r+%d(FP)", retOff)
		}
	}
	g.emit("\tRET")
	g.popScope()

	bodyAsm := g.buf.String()
	g.buf = savedBuf

	// Ensure frame size covers all locals and temps (remember 0(RSP) is saved LR,
	// so $frame covers bytes [8, 8+frame) relative to RSP).
	maxEnd := g.curLocalOff
	if g.curTempMax > maxEnd {
		maxEnd = g.curTempMax
	}
	frameBytes := alignUp(maxEnd, 16)
	flags := ""
	if fd.IsWeak {
		flags = "DUPOK, "
	}
	g.emit("TEXT ·%s(SB), %s$%d-%d", symName, flags, frameBytes, totalArgSize)
	g.emit("\tFUNCDATA $0, ·__goc_noptr(SB)")
	g.emit("\tFUNCDATA $1, ·__goc_noptr(SB)")
	g.buf.WriteString(bodyAsm)
	g.emit("")
}

func safeFPName(name string) string {
	if name == "" {
		return "p_arg"
	}
	return "p_" + name
}

func (g *ARM64Generator) emitNarrowScalar(ts parser.TypeSpec) {
	if ts.IsBool {
		g.emit("\tCMP $0, R0")
		g.emit("\tCSET NE, R0")
		return
	}
	switch ts.Size {
	case 1:
		if ts.IsUnsigned {
			g.emit("\tMOVBU R0, R0")
		} else {
			g.emit("\tMOVB R0, R0")
		}
	case 2:
		if ts.IsUnsigned {
			g.emit("\tMOVHU R0, R0")
		} else {
			g.emit("\tMOVH R0, R0")
		}
	case 4:
		if ts.IsUnsigned {
			g.emit("\tMOVWU R0, R0")
		} else {
			g.emit("\tMOVW R0, R0")
		}
	}
}

// --- Statement generation ---

func (g *ARM64Generator) genCompoundStmt(cs *parser.CompoundStmt) {
	if cs == nil {
		return
	}
	g.pushScope()
	for _, item := range cs.Items {
		if item.Decl != nil {
			g.genVarDecl(item.Decl)
		}
		if item.Stmt != nil {
			g.genStmt(item.Stmt)
		}
	}
	g.popScope()
}

func (g *ARM64Generator) genVarDecl(d *parser.VarDecl) {
	if d.IsStatic {
		g.labelCount++
		sym := fmt.Sprintf("__static_%s_%s_%d", g.curFuncName, d.Name, g.labelCount)
		g.staticLocals = append(g.staticLocals, arm64StaticLocal{
			sym:  sym,
			typ:  d.Type,
			init: d.Init,
		})
		g.declareLocal(d.Name, arm64Local{typ: d.Type, staticSym: sym})
		return
	}

	// VLA (runtime length array): heap-allocate via gocrt_malloc & free on scope exit!
	if d.Type.ArrayLen == -1 && d.Type.ArrayLenExpr != nil {
		ptrOff := g.allocLocalAnon(8)
		szOff := g.allocLocalAnon(8)
		g.genExprAsInt(d.Type.ArrayLenExpr)
		elem := d.Type.ElemSize
		if elem <= 0 {
			elem = 4
		}
		if elem > 1 {
			g.emit("\tMOVD $%d, R1", elem)
			g.emit("\tMUL R1, R0, R0")
		}
		g.emitStoreSP("R0", szOff)
		g.markRuntime("·gocrt_malloc")
		g.emitStoreSP("R0", 8)
		g.emit("\tBL ·gocrt_malloc(SB)")
		g.emitLoadSP(16, "R0")
		g.emitStoreSP("R0", ptrOff)
		g.declareLocal(d.Name, arm64Local{offset: ptrOff, typ: d.Type, isVLA: true, vlaSizeOff: szOff})
		cur := &g.scopes[len(g.scopes)-1]
		cur.vlaSlots = append(cur.vlaSlots, ptrOff)
		return
	}

	sz := localSizeOf(d.Type)
	if d.Type.ArrayLen <= 0 && d.Init != nil {
		if se, ok := d.Init.(*parser.StringExpr); ok && d.Type.Base == "char" && d.Type.Pointers == 0 {
			sz = len(se.Value) + 1
			d.Type.ArrayLen = sz
			d.Type.ElemSize = 1
			d.Type.Size = sz
		} else if il, ok := d.Init.(*parser.InitListExpr); ok && d.Type.ElemSize > 0 && d.Type.ArrayLen <= 0 {
			d.Type.ArrayLen = len(il.Items)
			d.Type.Size = len(il.Items) * d.Type.ElemSize
			sz = d.Type.Size
		}
	}
	off := g.allocLocalAnon(sz)
	loc := arm64Local{offset: off, typ: d.Type}
	g.declareLocal(d.Name, loc)

	if d.Init == nil {
		return
	}
	if il, ok := d.Init.(*parser.InitListExpr); ok {
		g.zeroStackBytes(off, sz)
		g.genInitList(il, d.Type, off)
		return
	}
	if se, ok := d.Init.(*parser.StringExpr); ok && d.Type.ArrayLen != 0 && d.Type.Base == "char" && d.Type.Pointers == 0 {
		g.zeroStackBytes(off, sz)
		raw := append([]byte(se.Value), 0)
		for i, b := range raw {
			if i >= sz {
				break
			}
			g.emit("\tMOVD $%d, R0", b)
			g.emitAddrSP(off+i, "R14")
			g.emit("\tMOVB R0, (R14)")
		}
		return
	}
	if isStructValType(d.Type) {
		if d.Type.Size > 8 {
			if ce, ok := d.Init.(*parser.CallExpr); ok {
				ptrTmp := g.allocTemp()
				g.emitAddrSP(off, "R0")
				g.emitStoreSP("R0", ptrTmp)
				g.genCallWithSret(ce, ptrTmp)
				g.freeTemp()
				return
			}
			g.genExpr(d.Init) // returns address in R0
			g.emitAddrSP(off, "R14")
			g.copyBytes("R0", "R14", d.Type.Size)
			return
		}
		// <= 8-byte struct initialized from expression (struct var/call returns address or packed)
		g.genStructValToAddr(d.Init, off, d.Type.Size)
		return
	}
	g.genExprConverted(d.Init, d.Type)
	g.storeLocal(loc)
}

func (g *ARM64Generator) genStructValToAddr(e parser.Expr, dstOff, size int) {
	if _, ok := e.(*parser.CallExpr); ok && size <= 8 {
		g.genExpr(e) // returns packed value in R0
		g.emitAddrSP(dstOff, "R14")
		g.emit("\t%s R0, (R14)", arm64StoreOp(size))
		return
	}
	g.genExpr(e) // address in R0
	g.emitAddrSP(dstOff, "R14")
	g.copyBytes("R0", "R14", size)
}

func (g *ARM64Generator) genInitList(il *parser.InitListExpr, ts parser.TypeSpec, baseOff int) {
	posIdx := 0
	for i, item := range il.Items {
		var desig parser.InitDesignator
		if i < len(il.Designators) {
			desig = il.Designators[i]
		}
		storeOff := baseOff + posIdx*8
		elemTS := parser.TypeSpec{Base: "int", Size: 8}
		fieldBitOff := 0
		if (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.ArrayLen == 0 {
			fi := posIdx
			if desig.Field != "" {
				for idx, f := range ts.Fields {
					if f.Name == desig.Field {
						fi = idx
						break
					}
				}
			}
			if fi < len(ts.Fields) {
				f := ts.Fields[fi]
				storeOff = baseOff + f.Off
				elemTS = f.Type
				fieldBitOff = f.BitOff
			}
			posIdx = fi + 1
		} else if ts.ElemSize > 0 {
			ei := posIdx
			if desig.HasIndex {
				ei = desig.Index
			}
			storeOff = baseOff + ei*ts.ElemSize
			elemTS = ts.ArrayElemType()
			posIdx = ei + 1
		} else {
			posIdx++
		}
		if sub, ok := item.(*parser.InitListExpr); ok {
			g.genInitList(sub, elemTS, storeOff)
			continue
		}
		if elemTS.BitWidth > 0 {
			g.genExprAsInt(item)
			g.emitAddrSP(storeOff, "R14")
			g.emitBitfieldStore("R14", elemTS, fieldBitOff)
			continue
		}
		if isStructValType(elemTS) {
			if itemTS := g.resolveType(item); !isStructValType(itemTS) {
				// C99 §6.7.9 brace-elided scalar initializer for nested struct (e.g. `BITMAPINFO bmi = { 0 };`)
				g.genInitList(&parser.InitListExpr{Items: []parser.Expr{item}}, elemTS, storeOff)
				continue
			}
			g.genStructValToAddr(item, storeOff, elemTS.Size)
			continue
		}
		if elemTS.ArrayLen != 0 {
			if se, ok := item.(*parser.StringExpr); ok && elemTS.Base == "char" && elemTS.Pointers == 0 {
				for ci := 0; ci < len(se.Value) && ci < elemTS.Size; ci++ {
					g.emit("\tMOVD $%d, R0", se.Value[ci])
					g.emitAddrSP(storeOff+ci, "R14")
					g.emit("\tMOVB R0, (R14)")
				}
				continue
			}
			g.genInitList(&parser.InitListExpr{Items: []parser.Expr{item}}, elemTS, storeOff)
			continue
		}
		g.genExprConverted(item, elemTS)
		g.emitAddrSP(storeOff, "R14")
		g.storeTypedToReg("R14", elemTS)
	}
}

func (g *ARM64Generator) genStmt(s parser.Stmt) {
	if s == nil {
		return
	}
	switch st := s.(type) {
	case *parser.CompoundStmt:
		g.genCompoundStmt(st)
	case *parser.ExprStmt:
		if st.Expr != nil {
			g.genExpr(st.Expr)
		}
	case *parser.ReturnStmt:
		if st.Expr != nil {
			if g.curHasSret {
				if ce, ok := st.Expr.(*parser.CallExpr); ok {
					g.genCallWithSret(ce, g.curSretOff)
				} else {
					g.genExpr(st.Expr)
					g.emitLoadSP(g.curSretOff, "R14")
					g.copyBytes("R0", "R14", g.curRetType.Size)
				}
			} else if isStructValType(g.curRetType) {
				// <= 8-byte struct return: load packed bytes into R0
				g.genExpr(st.Expr)
				g.emit("\t%s (R0), R0", arm64LoadOp(g.curRetType.Size, true))
			} else {
				g.genExprConverted(st.Expr, g.curRetType)
			}
		}
		g.emit("\tB epilogue_%s", g.curFuncName)
	case *parser.IfStmt:
		elseL := g.label("else")
		endL := g.label("endif")
		g.genCondToR0(st.Cond)
		if st.Else != nil {
			g.emit("\tCBZ R0, %s", elseL)
			g.genStmt(st.Then)
			g.emit("\tB %s", endL)
			g.emit("%s:", elseL)
			g.genStmt(st.Else)
			g.emit("%s:", endL)
		} else {
			g.emit("\tCBZ R0, %s", endL)
			g.genStmt(st.Then)
			g.emit("%s:", endL)
		}
	case *parser.WhileStmt:
		condL := g.label("while_cond")
		endL := g.label("while_end")
		g.loopStack = append(g.loopStack, arm64LoopLabels{breakLabel: endL, continueLabel: condL, scopeDepth: len(g.scopes)})
		g.emit("%s:", condL)
		g.genCondToR0(st.Cond)
		g.emit("\tCBZ R0, %s", endL)
		g.genStmt(st.Body)
		g.emit("\tB %s", condL)
		g.emit("%s:", endL)
		g.loopStack = g.loopStack[:len(g.loopStack)-1]
	case *parser.DoWhileStmt:
		bodyL := g.label("do_body")
		condL := g.label("do_cond")
		endL := g.label("do_end")
		g.loopStack = append(g.loopStack, arm64LoopLabels{breakLabel: endL, continueLabel: condL, scopeDepth: len(g.scopes)})
		g.emit("%s:", bodyL)
		g.genStmt(st.Body)
		g.emit("%s:", condL)
		g.genCondToR0(st.Cond)
		g.emit("\tCBNZ R0, %s", bodyL)
		g.emit("%s:", endL)
		g.loopStack = g.loopStack[:len(g.loopStack)-1]
	case *parser.ForStmt:
		g.pushScope()
		if st.Init.Decl != nil {
			g.genVarDecl(st.Init.Decl)
		}
		if st.Init.Stmt != nil {
			g.genStmt(st.Init.Stmt)
		}
		condL := g.label("for_cond")
		postL := g.label("for_post")
		endL := g.label("for_end")
		g.loopStack = append(g.loopStack, arm64LoopLabels{breakLabel: endL, continueLabel: postL, scopeDepth: len(g.scopes)})
		g.emit("%s:", condL)
		if st.Cond != nil {
			g.genCondToR0(st.Cond)
			g.emit("\tCBZ R0, %s", endL)
		}
		g.genStmt(st.Body)
		g.emit("%s:", postL)
		if st.Post != nil {
			g.genExpr(st.Post)
		}
		g.emit("\tB %s", condL)
		g.emit("%s:", endL)
		g.loopStack = g.loopStack[:len(g.loopStack)-1]
		g.popScope()
	case *parser.SwitchStmt:
		endL := g.label("sw_end")
		defL := endL
		if st.Default != nil {
			defL = g.label("sw_default")
		}
		caseLabels := make([]string, len(st.Cases))
		for i := range st.Cases {
			caseLabels[i] = g.label("sw_case")
		}
		g.genExprAsInt(st.Cond)
		condTmp := g.allocTemp()
		g.emitStoreSP("R0", condTmp)
		if st.Preamble != nil {
			g.genStmt(st.Preamble)
		}
		for i, c := range st.Cases {
			if c.Value == nil {
				continue
			}
			v, _ := evalConstGlobalInt(c.Value)
			g.emitLoadSP(condTmp, "R0")
			g.emit("\tMOVD $%d, R1", v)
			g.emit("\tCMP R1, R0")
			g.emit("\tBEQ %s", caseLabels[i])
		}
		g.freeTemp()
		g.emit("\tB %s", defL)

		contL := ""
		for i := len(g.loopStack) - 1; i >= 0; i-- {
			if g.loopStack[i].continueLabel != "" {
				contL = g.loopStack[i].continueLabel
				break
			}
		}
		g.loopStack = append(g.loopStack, arm64LoopLabels{breakLabel: endL, continueLabel: contL, scopeDepth: len(g.scopes)})
		for i, c := range st.Cases {
			g.emit("%s:", caseLabels[i])
			g.genStmt(c.Body)
		}
		if st.Default != nil {
			g.emit("%s:", defL)
			g.genStmt(st.Default)
		}
		g.emit("%s:", endL)
		g.loopStack = g.loopStack[:len(g.loopStack)-1]
	case *parser.BreakStmt:
		if len(g.loopStack) > 0 {
			top := g.loopStack[len(g.loopStack)-1]
			g.freeVLAsDownTo(top.scopeDepth)
			g.emit("\tB %s", top.breakLabel)
		}
	case *parser.ContinueStmt:
		for i := len(g.loopStack) - 1; i >= 0; i-- {
			if g.loopStack[i].continueLabel != "" {
				g.freeVLAsDownTo(g.loopStack[i].scopeDepth)
				g.emit("\tB %s", g.loopStack[i].continueLabel)
				break
			}
		}
	case *parser.GotoStmt:
		g.emit("\tB lbl_%s_%s", g.curFuncName, st.Label)
	case *parser.LabelStmt:
		g.emit("lbl_%s_%s:", g.curFuncName, st.Name)
		g.genStmt(st.Stmt)
	case *parser.AsmStmt:
		if st.Asm != "" {
			for _, line := range strings.Split(st.Asm, "\n") {
				if trimmed := strings.TrimSpace(line); trimmed != "" {
					g.emit("\t%s", trimmed)
				}
			}
		}
	}
}

// --- Expression generation ---

func (g *ARM64Generator) genCondToR0(e parser.Expr) {
	ts := g.resolveType(e)
	g.genExpr(e)
	if isComplexType(ts) {
		g.emit("\tFMOVD ZR, F2")
		g.emit("\tFCMPD F2, F0")
		g.emit("\tCSET NE, R0")
		g.emit("\tFCMPD F2, F1")
		g.emit("\tCSET NE, R1")
		g.emit("\tORR R1, R0, R0")
	} else if isFloatType(ts) {
		g.emit("\tFMOVD ZR, F2")
		g.emit("\tFCMPD F2, F0")
		g.emit("\tCSET NE, R0")
	} else if isInt128Type(ts) {
		g.emit("\tORR R1, R0, R0")
		g.emit("\tCMP $0, R0")
		g.emit("\tCSET NE, R0")
	}
}

func (g *ARM64Generator) genExprAsInt(e parser.Expr) {
	ts := g.resolveType(e)
	g.genExpr(e)
	if isFloatType(ts) {
		g.emit("\tFCVTZSD F0, R0")
	} else if isComplexType(ts) {
		g.emit("\tFCVTZSD F0, R0")
	}
}

func (g *ARM64Generator) genExprAsFloat(e parser.Expr) {
	ts := g.resolveType(e)
	g.genExpr(e)
	if isFloatType(ts) || isComplexType(ts) {
		return
	}
	if ts.IsUnsigned {
		g.emit("\tUCVTFD R0, F0")
	} else {
		g.emit("\tSCVTFD R0, F0")
	}
}

func (g *ARM64Generator) genExprConverted(e parser.Expr, dst parser.TypeSpec) {
	src := g.resolveType(e)
	g.genExpr(e)
	g.emitConvert(src, dst)
}

func (g *ARM64Generator) emitConvert(src, dst parser.TypeSpec) {
	if isComplexType(dst) {
		if !isComplexType(src) {
			if !isFloatType(src) {
				if src.IsUnsigned {
					g.emit("\tUCVTFD R0, F0")
				} else {
					g.emit("\tSCVTFD R0, F0")
				}
			}
			g.emit("\tFMOVD ZR, F1")
		}
		return
	}
	if isFloatType(dst) {
		if isComplexType(src) {
			// real part is already in F0
		} else if !isFloatType(src) {
			if src.IsUnsigned {
				g.emit("\tUCVTFD R0, F0")
			} else {
				g.emit("\tSCVTFD R0, F0")
			}
		}
		if dst.Size == 4 {
			g.emit("\tFCVTSD F0, F0")
			g.emit("\tFCVTDS F0, F0")
		}
		return
	}
	if isInt128Type(dst) {
		if !isInt128Type(src) {
			if isFloatType(src) || isComplexType(src) {
				g.emit("\tFCVTZSD F0, R0")
				g.emit("\tASR $63, R0, R1")
			} else if src.IsUnsigned {
				g.emit("\tMOVD $0, R1")
			} else {
				g.emit("\tASR $63, R0, R1")
			}
		}
		return
	}
	if isFloatType(src) || isComplexType(src) {
		if dst.IsUnsigned {
			g.emit("\tFCVTZUD F0, R0")
		} else {
			g.emit("\tFCVTZSD F0, R0")
		}
	}
	if dst.Pointers == 0 && !isStructValType(dst) && dst.Base != "void" {
		g.emitNarrowScalar(dst)
	}
}

func (g *ARM64Generator) genExpr(e parser.Expr) {
	if e == nil {
		return
	}
	switch expr := e.(type) {
	case *parser.IntegerExpr:
		g.emit("\tMOVD $%d, R0", expr.Value)
	case *parser.FloatExpr:
		lbl := g.makeFloatLabel(math.Float64bits(expr.Value))
		g.emit("\tMOVD $·%s(SB), R14", lbl)
		g.emit("\tFMOVD (R14), F0")
	case *parser.ImagExpr:
		g.emit("\tFMOVD ZR, F0")
		lbl := g.makeFloatLabel(math.Float64bits(expr.Value))
		g.emit("\tMOVD $·%s(SB), R14", lbl)
		g.emit("\tFMOVD (R14), F1")
	case *parser.NullptrExpr:
		g.emit("\tMOVD $0, R0")
	case *parser.StringExpr:
		lbl := g.makeStrLabel(expr.Value)
		g.emit("\tMOVD $·%s(SB), R0", lbl)
	case *parser.WideStringExpr:
		lbl := g.makeWideLabel(encodeWideString(expr.Value, expr.CharSize))
		g.emit("\tMOVD $·%s(SB), R0", lbl)
	case *parser.IdentExpr:
		if loc, ok := g.lookupLocal(expr.Name); ok {
			g.loadLocal(loc)
			return
		}
		if gts, ok := g.globals[expr.Name]; ok {
			g.emit("\tMOVD $·%s(SB), R14", expr.Name)
			if gts.ArrayLen != 0 || isStructValType(gts) {
				g.emit("\tMOVD R14, R0")
				return
			}
			g.loadTypedFromReg("R14", gts)
			return
		}
		// Function address decay
		g.emit("\tMOVD $%s(SB), R0", g.resolveSymbol(expr.Name))
	case *parser.UnaryExpr:
		g.genUnary(expr)
	case *parser.BinaryExpr:
		g.genBinary(expr)
	case *parser.CallExpr:
		g.genCall(expr)
	case *parser.CastExpr:
		if il, ok := expr.Operand.(*parser.InitListExpr); ok {
			sz := expr.Type.Size
			if sz < 8 {
				sz = 8
			}
			off := g.allocLocalAnon(sz)
			g.zeroStackBytes(off, sz)
			g.genInitList(il, expr.Type, off)
			if isStructValType(expr.Type) || expr.Type.ArrayLen != 0 {
				g.emitAddrSP(off, "R0")
			} else {
				g.emitAddrSP(off, "R14")
				g.loadTypedFromReg("R14", expr.Type)
			}
			return
		}
		g.genExprConverted(expr.Operand, expr.Type)
	case *parser.SubscriptExpr:
		elemTS := g.resolveType(expr)
		g.genSubscriptAddr(expr)
		if isStructValType(elemTS) || elemTS.ArrayLen != 0 {
			return
		}
		g.loadTypedFromReg("R0", elemTS)
	case *parser.ConditionalExpr:
		elseL := g.label("cond_else")
		endL := g.label("cond_end")
		resTS := g.resolveType(expr)
		g.genCondToR0(expr.Cond)
		g.emit("\tCBZ R0, %s", elseL)
		g.genExprConverted(expr.Then, resTS)
		g.emit("\tB %s", endL)
		g.emit("%s:", elseL)
		g.genExprConverted(expr.Else, resTS)
		g.emit("%s:", endL)
	case *parser.GenericExpr:
		g.genExpr(g.selectGeneric(expr))
	case *parser.StmtExpr:
		g.genStmtExpr(expr)
	case *parser.VaArgExpr:
		g.genVaArg(expr)
	case *parser.InitListExpr:
		off := g.allocLocalAnon(8)
		g.zeroStackBytes(off, 8)
		g.genInitList(expr, parser.TypeSpec{Base: "int", Size: 8}, off)
		g.emitLoadSP(off, "R0")
	}
}

func (g *ARM64Generator) genLValue(e parser.Expr) {
	switch expr := e.(type) {
	case *parser.IdentExpr:
		if loc, ok := g.lookupLocal(expr.Name); ok {
			if loc.staticSym != "" {
				g.emit("\tMOVD $·%s(SB), R0", loc.staticSym)
				return
			}
			if loc.isVLA {
				g.emitLoadSP(loc.offset, "R0")
				return
			}
			g.emitAddrSP(loc.offset, "R0")
			return
		}
		g.emit("\tMOVD $%s(SB), R0", g.resolveSymbol(expr.Name))
	case *parser.UnaryExpr:
		if expr.Op == "*" {
			g.genExpr(expr.Operand)
		}
	case *parser.SubscriptExpr:
		g.genSubscriptAddr(expr)
	case *parser.BinaryExpr:
		if expr.Op == "." {
			g.genStructAddr(expr.Left)
			fd := g.lookupField(expr.Left, expr.Right)
			g.emitAddImm("R0", fd.Off)
		} else if expr.Op == "->" {
			g.genExpr(expr.Left)
			fd := g.lookupField(expr.Left, expr.Right)
			g.emitAddImm("R0", fd.Off)
		}
	case *parser.CastExpr:
		g.genExpr(expr)
	case *parser.CallExpr:
		g.genExpr(expr)
	}
}

func (g *ARM64Generator) genStructAddr(e parser.Expr) {
	ts := g.resolveType(e)
	switch expr := e.(type) {
	case *parser.CallExpr:
		if ts.Size <= 8 {
			off := g.allocLocalAnon(8)
			g.genExpr(expr)
			g.emitStoreSP("R0", off)
			g.emitAddrSP(off, "R0")
			return
		}
		g.genExpr(expr) // sret returns address in R0
	case *parser.CastExpr:
		g.genExpr(expr)
	default:
		g.genLValue(e)
	}
}

func (g *ARM64Generator) genSubscriptAddr(e *parser.SubscriptExpr) {
	g.genExpr(e.Array)
	tmp := g.allocTemp()
	g.emitStoreSP("R0", tmp)
	g.genExprAsInt(e.Index)
	elem := g.elemSizeOf(e.Array)
	if elem > 1 {
		g.emit("\tMOVD $%d, R1", elem)
		g.emit("\tMUL R1, R0, R0")
	}
	g.emitLoadSP(tmp, "R1")
	g.freeTemp()
	g.emit("\tADD R1, R0, R0")
}

func (g *ARM64Generator) genUnary(e *parser.UnaryExpr) {
	switch e.Op {
	case "!":
		g.genCondToR0(e.Operand)
		g.emit("\tCMP $0, R0")
		g.emit("\tCSET EQ, R0")
	case "-":
		ts := g.resolveType(e.Operand)
		g.genExpr(e.Operand)
		if isComplexType(ts) {
			g.emit("\tFNEGD F0, F0")
			g.emit("\tFNEGD F1, F1")
		} else if isFloatType(ts) {
			g.emit("\tFNEGD F0, F0")
		} else if isInt128Type(ts) {
			g.emit("\tSUBS R0, ZR, R0")
			g.emit("\tSBC R1, ZR, R1")
		} else {
			g.emit("\tNEG R0, R0")
		}
	case "+":
		g.genExpr(e.Operand)
	case "~":
		ts := g.resolveType(e.Operand)
		g.genExpr(e.Operand)
		if isInt128Type(ts) {
			g.emit("\tMVN R0, R0")
			g.emit("\tMVN R1, R1")
		} else {
			g.emit("\tMVN R0, R0")
			if ts.IsUnsigned && ts.Size <= 4 {
				g.emit("\tMOVWU R0, R0")
			}
		}
	case "&":
		g.genLValue(e.Operand)
	case "*":
		resTS := g.resolveType(e)
		g.genExpr(e.Operand)
		if isStructValType(resTS) || resTS.ArrayLen != 0 {
			return
		}
		g.loadTypedFromReg("R0", resTS)
	case "++", "--":
		ts := g.resolveType(e.Operand)
		step := 1
		if ts.Pointers > 0 {
			step = pointeeSize(ts)
		}
		g.genLValue(e.Operand)
		addrTmp := g.allocTemp()
		g.emitStoreSP("R0", addrTmp)
		g.loadTypedFromReg("R0", ts)
		if isFloatType(ts) {
			if e.IsPost {
				oldTmp := g.allocTemp()
				g.emitStoreFloatSP("F0", oldTmp)
				lbl := g.makeFloatLabel(math.Float64bits(1.0))
				g.emit("\tMOVD $·%s(SB), R14", lbl)
				g.emit("\tFMOVD (R14), F1")
				if e.Op == "++" {
					g.emit("\tFADDD F1, F0, F0")
				} else {
					g.emit("\tFSUBD F1, F0, F0")
				}
				g.emitLoadSP(addrTmp, "R14")
				g.storeTypedToReg("R14", ts)
				g.emitLoadFloatSP(oldTmp, "F0")
				g.freeTemp()
			} else {
				lbl := g.makeFloatLabel(math.Float64bits(1.0))
				g.emit("\tMOVD $·%s(SB), R14", lbl)
				g.emit("\tFMOVD (R14), F1")
				if e.Op == "++" {
					g.emit("\tFADDD F1, F0, F0")
				} else {
					g.emit("\tFSUBD F1, F0, F0")
				}
				g.emitLoadSP(addrTmp, "R14")
				g.storeTypedToReg("R14", ts)
			}
			g.freeTemp()
			return
		}
		if e.IsPost {
			g.emit("\tMOVD R0, R2")
			if e.Op == "++" {
				g.emitAddImm("R0", step)
			} else {
				g.emitAddImm("R0", -step)
			}
			g.emitLoadSP(addrTmp, "R14")
			g.storeTypedToReg("R14", ts)
			g.emit("\tMOVD R2, R0")
		} else {
			if e.Op == "++" {
				g.emitAddImm("R0", step)
			} else {
				g.emitAddImm("R0", -step)
			}
			g.emitLoadSP(addrTmp, "R14")
			g.storeTypedToReg("R14", ts)
		}
		g.freeTemp()
	case "sizeof":
		if id, ok := e.Operand.(*parser.IdentExpr); ok {
			if loc, ok := g.lookupLocal(id.Name); ok && loc.isVLA {
				g.emitLoadSP(loc.vlaSizeOff, "R0")
				return
			}
		}
		g.emit("\tMOVD $%d, R0", g.resolveSizeof(e.Operand))
	case "__real__":
		g.genExpr(e.Operand)
		// real part is already in F0
	case "__imag__":
		ts := g.resolveType(e.Operand)
		g.genExpr(e.Operand)
		if isComplexType(ts) {
			g.emit("\tFMOVD F1, F0")
		} else {
			g.emit("\tFMOVD ZR, F0")
		}
	}
}

func (g *ARM64Generator) genBinary(e *parser.BinaryExpr) {
	switch e.Op {
	case "=":
		g.genAssign(e.Left, e.Right)
		return
	case "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=":
		g.genCompoundAssign(e.Op[:len(e.Op)-1], e.Left, e.Right)
		return
	case ",":
		g.genExpr(e.Left)
		g.genExpr(e.Right)
		return
	case "&&":
		falseL := g.label("land_false")
		endL := g.label("land_end")
		g.genCondToR0(e.Left)
		g.emit("\tCBZ R0, %s", falseL)
		g.genCondToR0(e.Right)
		g.emit("\tCBZ R0, %s", falseL)
		g.emit("\tMOVD $1, R0")
		g.emit("\tB %s", endL)
		g.emit("%s:", falseL)
		g.emit("\tMOVD $0, R0")
		g.emit("%s:", endL)
		return
	case "||":
		trueL := g.label("lor_true")
		endL := g.label("lor_end")
		g.genCondToR0(e.Left)
		g.emit("\tCBNZ R0, %s", trueL)
		g.genCondToR0(e.Right)
		g.emit("\tCBNZ R0, %s", trueL)
		g.emit("\tMOVD $0, R0")
		g.emit("\tB %s", endL)
		g.emit("%s:", trueL)
		g.emit("\tMOVD $1, R0")
		g.emit("%s:", endL)
		return
	case ".":
		g.genStructAddr(e.Left)
		fd := g.lookupField(e.Left, e.Right)
		g.emitAddImm("R0", fd.Off)
		if fd.Type.ArrayLen != 0 || isStructValType(fd.Type) {
			return
		}
		if fd.Type.BitWidth > 0 {
			g.emitBitfieldLoad("R0", fd.Type, fd.BitOff)
			return
		}
		g.loadTypedFromReg("R0", fd.Type)
		return
	case "->":
		g.genExpr(e.Left)
		fd := g.lookupField(e.Left, e.Right)
		g.emitAddImm("R0", fd.Off)
		if fd.Type.ArrayLen != 0 || isStructValType(fd.Type) {
			return
		}
		if fd.Type.BitWidth > 0 {
			g.emitBitfieldLoad("R0", fd.Type, fd.BitOff)
			return
		}
		g.loadTypedFromReg("R0", fd.Type)
		return
	}

	lt := g.resolveType(e.Left)
	rt := g.resolveType(e.Right)
	if isComplexType(lt) || isComplexType(rt) {
		g.genComplexBin(e.Op, e.Left, e.Right)
		return
	}
	if isFloatType(lt) || isFloatType(rt) {
		g.genFloatBin(e.Op, e.Left, e.Right)
		return
	}
	if isInt128Type(lt) || isInt128Type(rt) {
		g.genInt128Bin(e.Op, e.Left, e.Right, lt.IsUnsigned || rt.IsUnsigned)
		return
	}

	// Pointer arithmetic
	lPtr := lt.Pointers > 0 || lt.ArrayLen != 0
	rPtr := rt.Pointers > 0 || rt.ArrayLen != 0
	g.genExpr(e.Left)
	tmp := g.allocTemp()
	g.emitStoreSP("R0", tmp)
	g.genExpr(e.Right)
	g.emit("\tMOVD R0, R1") // R1 = right
	g.emitLoadSP(tmp, "R0") // R0 = left
	g.freeTemp()

	if e.Op == "+" && lPtr && !rPtr {
		if step := ptrStride(lt); step > 1 {
			g.emit("\tMOVD $%d, R2", step)
			g.emit("\tMUL R2, R1, R1")
		}
		g.emit("\tADD R1, R0, R0")
		return
	}
	if e.Op == "+" && !lPtr && rPtr {
		if step := ptrStride(rt); step > 1 {
			g.emit("\tMOVD $%d, R2", step)
			g.emit("\tMUL R2, R0, R0")
		}
		g.emit("\tADD R1, R0, R0")
		return
	}
	if e.Op == "-" && lPtr && !rPtr {
		if step := ptrStride(lt); step > 1 {
			g.emit("\tMOVD $%d, R2", step)
			g.emit("\tMUL R2, R1, R1")
		}
		g.emit("\tSUB R1, R0, R0")
		return
	}
	if e.Op == "-" && lPtr && rPtr {
		g.emit("\tSUB R1, R0, R0")
		if step := ptrStride(lt); step > 1 {
			g.emit("\tMOVD $%d, R2", step)
			g.emit("\tSDIV R2, R0, R0")
		}
		return
	}

	isPtr := lPtr || rPtr
	un := isPtr || usualArithUnsigned(lt, rt)
	is32 := !isPtr && lt.Size <= 4 && rt.Size <= 4
	if un && is32 {
		g.emit("\tMOVWU R0, R0")
		g.emit("\tMOVWU R1, R1")
	}
	g.emitIntBinOp(e.Op, un)
	if un && is32 {
		switch e.Op {
		case "==", "!=", "<", ">", "<=", ">=":
		default:
			g.emit("\tMOVWU R0, R0")
		}
	}
}

func (g *ARM64Generator) emitIntBinOp(op string, un bool) {
	// R0 = left, R1 = right -> R0
	switch op {
	case "+":
		g.emit("\tADD R1, R0, R0")
	case "-":
		g.emit("\tSUB R1, R0, R0")
	case "*":
		g.emit("\tMUL R1, R0, R0")
	case "/":
		if un {
			g.emit("\tUDIV R1, R0, R0")
		} else {
			g.emit("\tSDIV R1, R0, R0")
		}
	case "%":
		if un {
			g.emit("\tUDIV R1, R0, R2")
		} else {
			g.emit("\tSDIV R1, R0, R2")
		}
		g.emit("\tMUL R1, R2, R3")
		g.emit("\tSUB R3, R0, R0")
	case "&":
		g.emit("\tAND R1, R0, R0")
	case "|":
		g.emit("\tORR R1, R0, R0")
	case "^":
		g.emit("\tEOR R1, R0, R0")
	case "<<":
		g.emit("\tLSL R1, R0, R0")
	case ">>":
		if un {
			g.emit("\tLSR R1, R0, R0")
		} else {
			g.emit("\tASR R1, R0, R0")
		}
	case "==":
		g.emit("\tCMP R1, R0")
		g.emit("\tCSET EQ, R0")
	case "!=":
		g.emit("\tCMP R1, R0")
		g.emit("\tCSET NE, R0")
	case "<":
		g.emit("\tCMP R1, R0")
		if un {
			g.emit("\tCSET LO, R0")
		} else {
			g.emit("\tCSET LT, R0")
		}
	case "<=":
		g.emit("\tCMP R1, R0")
		if un {
			g.emit("\tCSET LS, R0")
		} else {
			g.emit("\tCSET LE, R0")
		}
	case ">":
		g.emit("\tCMP R1, R0")
		if un {
			g.emit("\tCSET HI, R0")
		} else {
			g.emit("\tCSET GT, R0")
		}
	case ">=":
		g.emit("\tCMP R1, R0")
		if un {
			g.emit("\tCSET HS, R0")
		} else {
			g.emit("\tCSET GE, R0")
		}
	}
}

func (g *ARM64Generator) genFloatBin(op string, left, right parser.Expr) {
	tmp := g.allocTemp()
	g.genExprAsFloat(left)
	g.emitStoreFloatSP("F0", tmp)
	g.genExprAsFloat(right)
	g.emit("\tFMOVD F0, F1")      // F1 = right
	g.emitLoadFloatSP(tmp, "F0")  // F0 = left
	g.freeTemp()
	switch op {
	case "+":
		g.emit("\tFADDD F1, F0, F0")
	case "-":
		g.emit("\tFSUBD F1, F0, F0")
	case "*":
		g.emit("\tFMULD F1, F0, F0")
	case "/":
		g.emit("\tFDIVD F1, F0, F0")
	case "==":
		g.emit("\tFCMPD F1, F0")
		g.emit("\tCSET EQ, R0")
	case "!=":
		g.emit("\tFCMPD F1, F0")
		g.emit("\tCSET NE, R0")
	case "<":
		g.emit("\tFCMPD F1, F0")
		g.emit("\tCSET MI, R0") // IEEE-754 ordered < (false on NaN!)
	case "<=":
		g.emit("\tFCMPD F1, F0")
		g.emit("\tCSET LS, R0") // IEEE-754 ordered <= (false on NaN!)
	case ">":
		g.emit("\tFCMPD F1, F0")
		g.emit("\tCSET GT, R0") // IEEE-754 ordered > (false on NaN!)
	case ">=":
		g.emit("\tFCMPD F1, F0")
		g.emit("\tCSET GE, R0") // IEEE-754 ordered >= (false on NaN!)
	}
}

func (g *ARM64Generator) genAssign(left, right parser.Expr) {
	if be, ok := left.(*parser.BinaryExpr); ok && (be.Op == "." || be.Op == "->") {
		fd := g.lookupField(be.Left, be.Right)
		if fd.Type.BitWidth > 0 {
			g.genLValue(left)
			addrTmp := g.allocTemp()
			g.emitStoreSP("R0", addrTmp)
			g.genExprAsInt(right)
			g.emitLoadSP(addrTmp, "R14")
			g.freeTemp()
			g.emitBitfieldStore("R14", fd.Type, fd.BitOff)
			return
		}
	}
	lt := g.resolveType(left)
	if isStructValType(lt) {
		g.genLValue(left)
		addrTmp := g.allocTemp()
		g.emitStoreSP("R0", addrTmp)
		if lt.Size > 8 {
			if ce, ok := right.(*parser.CallExpr); ok {
				g.genCallWithSret(ce, addrTmp)
				g.emitLoadSP(addrTmp, "R0")
				g.freeTemp()
				return
			}
			g.genExpr(right)
			g.emitLoadSP(addrTmp, "R14")
			g.copyBytes("R0", "R14", lt.Size)
			g.emit("\tMOVD R14, R0")
			g.freeTemp()
			return
		}
		if _, ok := right.(*parser.CallExpr); ok {
			g.genExpr(right)
			g.emitLoadSP(addrTmp, "R14")
			g.emit("\t%s R0, (R14)", arm64StoreOp(lt.Size))
			g.emit("\tMOVD R14, R0")
			g.freeTemp()
			return
		}
		g.genExpr(right)
		g.emitLoadSP(addrTmp, "R14")
		g.copyBytes("R0", "R14", lt.Size)
		g.emit("\tMOVD R14, R0")
		g.freeTemp()
		return
	}

	g.genLValue(left)
	addrTmp := g.allocTemp()
	g.emitStoreSP("R0", addrTmp)
	g.genExprConverted(right, lt)
	g.emitLoadSP(addrTmp, "R14")
	g.freeTemp()
	g.storeTypedToReg("R14", lt)
}

func (g *ARM64Generator) genCompoundAssign(baseOp string, left, right parser.Expr) {
	ts := g.resolveType(left)
	if be, ok := left.(*parser.BinaryExpr); ok && (be.Op == "." || be.Op == "->") {
		fd := g.lookupField(be.Left, be.Right)
		if fd.Type.BitWidth > 0 {
			g.genLValue(left)
			addrTmp := g.allocTemp()
			g.emitStoreSP("R0", addrTmp)
			g.emitBitfieldLoad("R0", fd.Type, fd.BitOff)
			lhsTmp := g.allocTemp()
			g.emitStoreSP("R0", lhsTmp)
			g.genExprAsInt(right)
			g.emit("\tMOVD R0, R1")
			g.emitLoadSP(lhsTmp, "R0")
			g.freeTemp()
			g.emitIntBinOp(baseOp, fd.Type.IsUnsigned)
			g.emitLoadSP(addrTmp, "R14")
			g.freeTemp()
			g.emitBitfieldStore("R14", fd.Type, fd.BitOff)
			return
		}
	}

	g.genLValue(left)
	addrTmp := g.allocTemp()
	g.emitStoreSP("R0", addrTmp)
	if isFloatType(ts) {
		g.loadTypedFromReg("R0", ts)
		lhsTmp := g.allocTemp()
		g.emitStoreFloatSP("F0", lhsTmp)
		g.genExprAsFloat(right)
		g.emit("\tFMOVD F0, F1")
		g.emitLoadFloatSP(lhsTmp, "F0")
		g.freeTemp()
		switch baseOp {
		case "+":
			g.emit("\tFADDD F1, F0, F0")
		case "-":
			g.emit("\tFSUBD F1, F0, F0")
		case "*":
			g.emit("\tFMULD F1, F0, F0")
		case "/":
			g.emit("\tFDIVD F1, F0, F0")
		}
		g.emitLoadSP(addrTmp, "R14")
		g.freeTemp()
		g.storeTypedToReg("R14", ts)
		return
	}

	g.loadTypedFromReg("R0", ts)
	lhsTmp := g.allocTemp()
	g.emitStoreSP("R0", lhsTmp)
	g.genExprAsInt(right)
	g.emit("\tMOVD R0, R1")
	g.emitLoadSP(lhsTmp, "R0")
	g.freeTemp()

	if ts.Pointers > 0 && (baseOp == "+" || baseOp == "-") {
		if step := pointeeSize(ts); step > 1 {
			g.emit("\tMOVD $%d, R2", step)
			g.emit("\tMUL R2, R1, R1")
		}
	}
	un := ts.IsUnsigned || ts.Pointers > 0
	is32 := ts.Pointers == 0 && ts.Size <= 4
	if un && is32 {
		g.emit("\tMOVWU R0, R0")
		g.emit("\tMOVWU R1, R1")
	}
	g.emitIntBinOp(baseOp, un)
	if un && is32 {
		g.emit("\tMOVWU R0, R0")
	}
	g.emitLoadSP(addrTmp, "R14")
	g.freeTemp()
	g.storeTypedToReg("R14", ts)
}

func (g *ARM64Generator) emitBitfieldLoad(addrReg string, ft parser.TypeSpec, bitOff int) {
	unitSz := ft.Size
	if unitSz < 1 {
		unitSz = 4
	}
	g.emit("\t%s (%s), R0", arm64LoadOp(unitSz, true), addrReg)
	if bitOff > 0 {
		g.emit("\tLSR $%d, R0, R0", bitOff)
	}
	if ft.BitWidth < 64 {
		shift := 64 - ft.BitWidth
		g.emit("\tLSL $%d, R0, R0", shift)
		if ft.IsUnsigned {
			g.emit("\tLSR $%d, R0, R0", shift)
		} else {
			g.emit("\tASR $%d, R0, R0", shift)
		}
	}
}

func (g *ARM64Generator) emitBitfieldStore(addrReg string, ft parser.TypeSpec, bitOff int) {
	unitSz := ft.Size
	if unitSz < 1 {
		unitSz = 4
	}
	mask := (uint64(1) << uint(ft.BitWidth)) - 1
	g.emit("\tMOVD $0x%x, R2", mask)
	g.emit("\tAND R2, R0, R3")
	if bitOff > 0 {
		g.emit("\tLSL $%d, R3, R3", bitOff)
	}
	clearMask := ^(mask << uint(bitOff))
	g.emit("\t%s (%s), R4", arm64LoadOp(unitSz, true), addrReg)
	g.emit("\tMOVD $0x%x, R2", clearMask)
	g.emit("\tAND R2, R4, R4")
	g.emit("\tORR R3, R4, R4")
	g.emit("\t%s R4, (%s)", arm64StoreOp(unitSz), addrReg)
}

// --- Calls ---

func (g *ARM64Generator) genCall(e *parser.CallExpr) {
	if id, ok := e.Func.(*parser.IdentExpr); ok {
		if g.genBuiltinCall(id.Name, e.Args) {
			return
		}
		if g.genVariadicRuntimeCall(id.Name, e.Args) {
			return
		}
		if g.funcVariadic[id.Name] && !g.definedFuncs[id.Name] {
			if g.genExternalVariadicCall(id.Name, e.Args) {
				return
			}
		}
		if rt, ok := g.funcTypes[id.Name]; ok && needsSret(rt) {
			bufOff := g.allocLocalAnon(alignUp(rt.Size, 8))
			ptrTmp := g.allocTemp()
			g.emitAddrSP(bufOff, "R0")
			g.emitStoreSP("R0", ptrTmp)
			g.genCallWithSret(e, ptrTmp)
			g.emitLoadSP(ptrTmp, "R0")
			g.freeTemp()
			return
		}
	}
	g.genCallWithSret(e, -1)
}

func (g *ARM64Generator) genCallWithSret(e *parser.CallExpr, sretPtrTemp int) {
	isIndirect := false
	calleeName := ""
	if id, ok := e.Func.(*parser.IdentExpr); ok {
		calleeName = id.Name
		if _, isLoc := g.lookupLocal(id.Name); isLoc {
			isIndirect = true
		} else if _, isGlob := g.globals[id.Name]; isGlob && !g.definedFuncs[id.Name] {
			isIndirect = true
		}
	} else {
		isIndirect = true
	}

	fnTmp := -1
	if isIndirect {
		g.genExpr(e.Func)
		fnTmp = g.allocTemp()
		g.emitStoreSP("R0", fnTmp)
	}

	isVarargCallee := !isIndirect && g.funcVariadic[calleeName]
	fixedCount := len(e.Args)
	if isVarargCallee {
		fixedCount = len(g.funcParams[calleeName])
		if fixedCount > len(e.Args) {
			fixedCount = len(e.Args)
		}
	}

	type argItem struct {
		tmpOff  int
		slots   int
		isFloat bool
		isCplx  bool
		isCplxF bool
		is128   bool
		sbytes  int
	}
	var items []argItem
	totalTemps := 0

	for i := 0; i < fixedCount; i++ {
		arg := e.Args[i]
		ts := g.resolveType(arg)
		if !isIndirect {
			if ptypes, ok := g.funcParams[calleeName]; ok && i < len(ptypes) {
				ts = ptypes[i]
			}
		}
		if isStructValType(ts) && ts.Size > 8 {
			slots := alignUp(ts.Size, 8) / 8
			tmp := g.allocTempN(slots)
			totalTemps += slots
			g.genExpr(arg)
			g.emitAddrSP(tmp, "R14")
			g.copyBytes("R0", "R14", ts.Size)
			items = append(items, argItem{tmpOff: tmp, slots: slots, sbytes: ts.Size})
			continue
		}
		if isStructValType(ts) && ts.Size <= 8 {
			tmp := g.allocTemp()
			totalTemps++
			if _, ok := arg.(*parser.CallExpr); ok {
				g.genExpr(arg)
			} else {
				g.genExpr(arg)
				g.emit("\t%s (R0), R0", arm64LoadOp(ts.Size, true))
			}
			g.emitStoreSP("R0", tmp)
			items = append(items, argItem{tmpOff: tmp, slots: 1})
			continue
		}
		if isInt128Type(ts) {
			tmp := g.allocTempN(2)
			totalTemps += 2
			g.genExprConverted(arg, ts)
			g.emitStoreSP("R0", tmp)
			g.emitStoreSP("R1", tmp+8)
			items = append(items, argItem{tmpOff: tmp, slots: 2, is128: true})
			continue
		}
		if isComplexType(ts) {
			if ts.Base == "complex_float" {
				tmp := g.allocTemp()
				totalTemps++
				g.genExprConverted(arg, ts)
				g.emit("\tFCVTSD F0, F2")
				g.emit("\tFCVTSD F1, F3")
				g.emitAddrSP(tmp, "R14")
				g.emit("\tFMOVS F2, 0(R14)")
				g.emit("\tFMOVS F3, 4(R14)")
				items = append(items, argItem{tmpOff: tmp, slots: 1, isCplxF: true})
			} else {
				tmp := g.allocTempN(2)
				totalTemps += 2
				g.genExprConverted(arg, ts)
				g.emitStoreFloatSP("F0", tmp)
				g.emitStoreFloatSP("F1", tmp+8)
				items = append(items, argItem{tmpOff: tmp, slots: 2, isCplx: true})
			}
			continue
		}
		if isFloatType(ts) {
			tmp := g.allocTemp()
			totalTemps++
			g.genExprAsFloat(arg)
			g.emitStoreFloatSP("F0", tmp)
			items = append(items, argItem{tmpOff: tmp, slots: 1, isFloat: true})
			continue
		}
		tmp := g.allocTemp()
		totalTemps++
		g.genExprConverted(arg, ts)
		g.emitStoreSP("R0", tmp)
		items = append(items, argItem{tmpOff: tmp, slots: 1})
	}

	// Variadic tail for user-defined variadic C functions: pack into temp array
	vaBufOff := -1
	vaCount := 0
	if isVarargCallee {
		vaArgs := e.Args[fixedCount:]
		vaCount = len(vaArgs)
		if vaCount > 0 {
			vaBufOff = g.allocTempN(vaCount)
			totalTemps += vaCount
			for i, a := range vaArgs {
				ts := g.resolveType(a)
				if isFloatType(ts) {
					g.genExprAsFloat(a)
					g.emitStoreFloatSP("F0", vaBufOff+i*8)
				} else {
					g.genExprAsInt(a)
					g.emitStoreSP("R0", vaBufOff+i*8)
				}
			}
		}
	}

	// Place outgoing arguments starting at 8(RSP)
	outOff := 8
	if sretPtrTemp >= 0 {
		g.emitLoadSP(sretPtrTemp, "R0")
		g.emitStoreSP("R0", outOff)
		outOff += 8
	}
	for _, it := range items {
		for s := 0; s < it.slots; s++ {
			g.emitLoadSP(it.tmpOff+s*8, "R0")
			g.emitStoreSP("R0", outOff)
			outOff += 8
		}
	}
	if isVarargCallee {
		if vaCount > 0 {
			g.emitAddrSP(vaBufOff, "R0")
			g.emitStoreSP("R0", outOff)
		} else {
			g.emitStoreSP("ZR", outOff)
		}
		outOff += 8
	}

	if isIndirect {
		g.emitLoadSP(fnTmp, "R2")
		g.emit("\tBL (R2)")
	} else {
		g.emit("\tBL %s(SB)", g.resolveSymbol(calleeName))
	}

	// Read ABI0 return value from outOff(RSP)
	retTS := g.resolveType(e)
	if sretPtrTemp < 0 && !(retTS.Base == "void" && retTS.Pointers == 0) {
		if isComplexType(retTS) {
			if retTS.Base == "complex_float" {
				g.emitAddrSP(outOff, "R14")
				g.emit("\tFMOVS 0(R14), F0")
				g.emit("\tFCVTDS F0, F0")
				g.emit("\tFMOVS 4(R14), F1")
				g.emit("\tFCVTDS F1, F1")
			} else {
				g.emitLoadFloatSP(outOff, "F0")
				g.emitLoadFloatSP(outOff+8, "F1")
			}
		} else if isFloatType(retTS) {
			g.emitLoadFloatSP(outOff, "F0")
		} else if isInt128Type(retTS) {
			g.emitLoadSP(outOff, "R0")
			g.emitLoadSP(outOff+8, "R1")
		} else {
			g.emitLoadSP(outOff, "R0")
		}
	}

	if totalTemps > 0 {
		g.freeTempN(totalTemps)
	}
	if fnTmp >= 0 {
		g.freeTemp()
	}
}

// --- Type & field resolution ---

func (g *ARM64Generator) typeOf(name string) parser.TypeSpec {
	if loc, ok := g.lookupLocal(name); ok {
		return loc.typ
	}
	if ts, ok := g.globals[name]; ok {
		return ts
	}
	if ts, ok := g.funcTypes[name]; ok {
		return ts
	}
	return parser.TypeSpec{Base: "int", Size: 4}
}

func (g *ARM64Generator) resolveType(e parser.Expr) parser.TypeSpec {
	if e == nil {
		return parser.TypeSpec{Base: "int", Size: 4}
	}
	switch expr := e.(type) {
	case *parser.IdentExpr:
		return g.typeOf(expr.Name)
	case *parser.IntegerExpr:
		if expr.IsLong {
			return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: expr.IsUnsigned}
		}
		return parser.TypeSpec{Base: "int", Size: 4, IsUnsigned: expr.IsUnsigned}
	case *parser.FloatExpr:
		return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
	case *parser.ImagExpr:
		return parser.TypeSpec{Base: "complex_double", Size: 16, IsComplex: true}
	case *parser.StringExpr:
		return parser.TypeSpec{Base: "char", Pointers: 1, Size: 8}
	case *parser.WideStringExpr:
		if expr.CharSize == 4 {
			return parser.TypeSpec{Base: "int", Pointers: 1, Size: 8, IsUnsigned: true}
		}
		return parser.TypeSpec{Base: "short", Pointers: 1, Size: 8, IsUnsigned: true}
	case *parser.NullptrExpr:
		return parser.TypeSpec{Base: "void", Pointers: 1, Size: 8}
	case *parser.CastExpr:
		return expr.Type
	case *parser.CallExpr:
		if id, ok := expr.Func.(*parser.IdentExpr); ok {
			if ts, ok := g.funcTypes[id.Name]; ok {
				return ts
			}
			// Built-in float math fallback
			switch id.Name {
			case "sqrt", "sin", "cos", "tan", "asin", "acos", "atan", "atan2",
				"exp", "log", "log10", "log2", "pow", "floor", "ceil", "trunc",
				"round", "fabs", "fmod", "hypot", "cbrt", "sinh", "cosh", "tanh",
				"fmax", "fmin", "copysign", "ldexp", "frexp", "difftime", "atof", "strtod", "strtof":
				return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
			}
		}
		return parser.TypeSpec{Base: "int", Size: 4}
	case *parser.SubscriptExpr:
		inner := g.resolveType(expr.Array)
		if inner.ArrayLen != 0 {
			return inner.ArrayElemType()
		}
		if inner.Pointers > 0 {
			inner.Pointers--
			if inner.Pointers == 0 && inner.Base != "struct" && inner.Base != "union" {
				inner.ComputeSize()
			}
		}
		return inner
	case *parser.UnaryExpr:
		switch expr.Op {
		case "*":
			inner := g.resolveType(expr.Operand)
			if inner.ArrayLen != 0 {
				return inner.ArrayElemType()
			}
			if inner.Pointers > 0 {
				inner.Pointers--
				if inner.Pointers == 0 && inner.Base != "struct" && inner.Base != "union" {
					inner.ComputeSize()
				}
			}
			return inner
		case "&":
			inner := g.resolveType(expr.Operand)
			inner.Pointers++
			inner.ArrayLen = 0
			inner.Size = 8
			return inner
		case "!":
			return parser.TypeSpec{Base: "int", Size: 4}
		case "sizeof":
			return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: true}
		case "__real__", "__imag__":
			inner := g.resolveType(expr.Operand)
			if inner.Base == "complex_float" {
				return parser.TypeSpec{Base: "float", Size: 4, IsFloat: true}
			}
			return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
		default:
			return g.resolveType(expr.Operand)
		}
	case *parser.BinaryExpr:
		switch expr.Op {
		case ".", "->":
			return g.lookupField(expr.Left, expr.Right).Type
		case "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=":
			return g.resolveType(expr.Left)
		case ",":
			return g.resolveType(expr.Right)
		case "==", "!=", "<", ">", "<=", ">=", "&&", "||":
			return parser.TypeSpec{Base: "int", Size: 4}
		}
		lt := g.resolveType(expr.Left)
		rt := g.resolveType(expr.Right)
		if isComplexType(lt) || isComplexType(rt) {
			if lt.Base == "complex_double" || rt.Base == "complex_double" || lt.Base == "double" || rt.Base == "double" {
				return parser.TypeSpec{Base: "complex_double", Size: 16, IsComplex: true}
			}
			return parser.TypeSpec{Base: "complex_float", Size: 8, IsComplex: true}
		}
		if isFloatType(lt) || isFloatType(rt) {
			if lt.Base == "double" || rt.Base == "double" || lt.Base == "ldouble" || rt.Base == "ldouble" {
				return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
			}
			return parser.TypeSpec{Base: "float", Size: 4, IsFloat: true}
		}
		if isInt128Type(lt) || isInt128Type(rt) {
			return parser.TypeSpec{Base: "int128", Size: 16, IsInt128: true, IsUnsigned: lt.IsUnsigned || rt.IsUnsigned}
		}
		lPtr := lt.Pointers > 0 || lt.ArrayLen != 0
		rPtr := rt.Pointers > 0 || rt.ArrayLen != 0
		if lPtr && !rPtr {
			return lt
		}
		if rPtr && !lPtr && expr.Op == "+" {
			return rt
		}
		if expr.Op == "-" && lPtr && rPtr {
			return parser.TypeSpec{Base: "long", Size: 8}
		}
		if lt.Size >= 8 || rt.Size >= 8 {
			return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: usualArithUnsigned(lt, rt)}
		}
		return parser.TypeSpec{Base: "int", Size: 4, IsUnsigned: usualArithUnsigned(lt, rt)}
	case *parser.ConditionalExpr:
		tt := g.resolveType(expr.Then)
		et := g.resolveType(expr.Else)
		if isComplexType(tt) || isComplexType(et) {
			return parser.TypeSpec{Base: "complex_double", Size: 16, IsComplex: true}
		}
		if isFloatType(tt) || isFloatType(et) {
			return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
		}
		if isInt128Type(tt) || isInt128Type(et) {
			return parser.TypeSpec{Base: "int128", Size: 16, IsInt128: true, IsUnsigned: tt.IsUnsigned || et.IsUnsigned}
		}
		return tt
	case *parser.GenericExpr:
		return g.resolveType(g.selectGeneric(expr))
	case *parser.StmtExpr:
		if expr.Body != nil && len(expr.Body.Items) > 0 {
			last := expr.Body.Items[len(expr.Body.Items)-1]
			if es, ok := last.Stmt.(*parser.ExprStmt); ok && es.Expr != nil {
				return g.resolveType(es.Expr)
			}
		}
		return parser.TypeSpec{Base: "void", Size: 0}
	case *parser.VaArgExpr:
		return expr.Type
	}
	return parser.TypeSpec{Base: "int", Size: 4}
}

func (g *ARM64Generator) lookupField(left, right parser.Expr) parser.FieldDecl {
	id, ok := right.(*parser.IdentExpr)
	if !ok {
		return parser.FieldDecl{}
	}
	ts := g.resolveType(left)
	for _, f := range ts.Fields {
		if f.Name == id.Name {
			return f
		}
	}
	return parser.FieldDecl{}
}

func (g *ARM64Generator) elemSizeOf(e parser.Expr) int {
	ts := g.resolveType(e)
	if ts.ElemSize > 0 {
		return ts.ElemSize
	}
	if ts.Pointers > 0 {
		return pointeeSize(ts)
	}
	return 8
}

func (g *ARM64Generator) resolveSizeof(e parser.Expr) int {
	switch expr := e.(type) {
	case *parser.StringExpr:
		return len(expr.Value) + 1
	case *parser.WideStringExpr:
		return len(encodeWideString(expr.Value, expr.CharSize))
	default:
		ts := g.resolveType(e)
		if ts.Size > 0 {
			return ts.Size
		}
		if ts.Pointers > 0 {
			return 8
		}
		return 4
	}
}

func (g *ARM64Generator) countMaxCallArgs(s parser.Stmt) int {
	if s == nil {
		return 0
	}
	best := 0
	upd := func(n int) {
		if n > best {
			best = n
		}
	}
	switch st := s.(type) {
	case *parser.CompoundStmt:
		for _, item := range st.Items {
			if item.Decl != nil && item.Decl.Init != nil {
				upd(g.countArgsInExpr(item.Decl.Init))
			}
			if item.Stmt != nil {
				upd(g.countMaxCallArgs(item.Stmt))
			}
		}
	case *parser.ExprStmt:
		upd(g.countArgsInExpr(st.Expr))
	case *parser.ReturnStmt:
		upd(g.countArgsInExpr(st.Expr))
	case *parser.IfStmt:
		upd(g.countArgsInExpr(st.Cond))
		upd(g.countMaxCallArgs(st.Then))
		upd(g.countMaxCallArgs(st.Else))
	case *parser.WhileStmt:
		upd(g.countArgsInExpr(st.Cond))
		upd(g.countMaxCallArgs(st.Body))
	case *parser.DoWhileStmt:
		upd(g.countMaxCallArgs(st.Body))
		upd(g.countArgsInExpr(st.Cond))
	case *parser.ForStmt:
		if st.Init.Decl != nil && st.Init.Decl.Init != nil {
			upd(g.countArgsInExpr(st.Init.Decl.Init))
		}
		upd(g.countMaxCallArgs(st.Init.Stmt))
		upd(g.countArgsInExpr(st.Cond))
		upd(g.countArgsInExpr(st.Post))
		upd(g.countMaxCallArgs(st.Body))
	case *parser.SwitchStmt:
		upd(g.countArgsInExpr(st.Cond))
		upd(g.countMaxCallArgs(st.Preamble))
		for _, c := range st.Cases {
			upd(g.countMaxCallArgs(c.Body))
		}
		upd(g.countMaxCallArgs(st.Default))
	case *parser.LabelStmt:
		upd(g.countMaxCallArgs(st.Stmt))
	}
	return best
}

func (g *ARM64Generator) countArgsInExpr(e parser.Expr) int {
	if e == nil {
		return 0
	}
	best := 0
	upd := func(n int) {
		if n > best {
			best = n
		}
	}
	switch x := e.(type) {
	case *parser.CallExpr:
		n := len(x.Args) + 4
		upd(n)
		upd(g.countArgsInExpr(x.Func))
		for _, a := range x.Args {
			upd(g.countArgsInExpr(a))
		}
	case *parser.BinaryExpr:
		upd(g.countArgsInExpr(x.Left))
		upd(g.countArgsInExpr(x.Right))
	case *parser.UnaryExpr:
		upd(g.countArgsInExpr(x.Operand))
	case *parser.ConditionalExpr:
		upd(g.countArgsInExpr(x.Cond))
		upd(g.countArgsInExpr(x.Then))
		upd(g.countArgsInExpr(x.Else))
	case *parser.CastExpr:
		upd(g.countArgsInExpr(x.Operand))
	case *parser.SubscriptExpr:
		upd(g.countArgsInExpr(x.Array))
		upd(g.countArgsInExpr(x.Index))
	case *parser.InitListExpr:
		for _, it := range x.Items {
			upd(g.countArgsInExpr(it))
		}
	case *parser.StmtExpr:
		upd(g.countMaxCallArgs(x.Body))
	case *parser.GenericExpr:
		upd(g.countArgsInExpr(x.Ctrl))
		for _, a := range x.Assocs {
			upd(g.countArgsInExpr(a.Expr))
		}
		upd(g.countArgsInExpr(x.Default))
	}
	return best
}

// Keep unused import check satisfied if sort is referenced in ext.
var _ = sort.Strings
