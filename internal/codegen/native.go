package codegen

import (
	"fmt"
	"math"
	"runtime"
	"strings"

	"goc/internal/parser"
)

type nativeLocal struct {
	off        int
	typ        parser.TypeSpec
	isStatic   bool
	sym        string
	isVLA      bool
	vlaSizeOff int
}

type nativeScope struct {
	vars        map[string]nativeLocal
	vlaSaveOff  int // non-zero (negative rbp offset) if this scope has a VLA
}

type nativeLoopLabels struct {
	breakL    string
	continueL string
	scopeLen  int
}

type nativeGlobal struct {
	typ     parser.TypeSpec
	isArray bool
}

// Native generates x86-64 AT&T assembly targeting the host (or configured) ABI
// (Windows x64 on windows, System V AMD64 on Unix).
type Native struct {
	TargetOS string // "windows" or "linux"/"darwin"; defaults to runtime.GOOS
	Debug    bool   // emit .file/.loc/.gocfunc directives for DWARF

	out          strings.Builder // final output buffer
	cur          *strings.Builder // current emission target (out or fnBody)
	rodata       strings.Builder
	data         strings.Builder
	funcName     string
	retType      parser.TypeSpec
	curVariadic  bool
	sretOff      int // negative rbp offset holding hidden sret pointer (0 if none)
	vlaCallArea  int // known callArea for functions containing VLAs
	paramIdx     map[string]int
	scopes       []nativeScope
	globals      map[string]nativeGlobal
	funcs        map[string]parser.TypeSpec
	funcParams   map[string][]parser.ParamDecl
	funcVarargs  map[string]bool
	strongFuncs  map[string]bool
	strongGlobs  map[string]bool
	localUsed    int
	tempBase     int
	tempDepth    int
	maxTemps     int
	maxCallArgs  int
	labelSeq     int
	staticSeq    int
	loopStack    []nativeLoopLabels
	strings      map[string]string
	wstrings     map[string]string
	strSeq       int
	floatLabels  map[uint64]string
	fileIDs      map[string]int // debug file name -> .file number
	curFileID    int            // active .file number
}

func NewNative() *Native {
	return &Native{
		TargetOS:    runtime.GOOS,
		funcs:       make(map[string]parser.TypeSpec),
		globals:     make(map[string]nativeGlobal),
		funcParams:  make(map[string][]parser.ParamDecl),
		funcVarargs: make(map[string]bool),
	}
}

func (g *Native) isWin64() bool {
	if g.TargetOS != "" {
		return g.TargetOS == "windows"
	}
	return runtime.GOOS == "windows"
}

func (g *Native) Generate(prog *parser.Program) string {
	parser.PruneUnreachableStatics(prog)
	parser.FoldProgram(prog)

	g.out.Reset()
	g.rodata.Reset()
	g.data.Reset()
	g.strings = make(map[string]string)
	g.wstrings = make(map[string]string)
	g.floatLabels = make(map[uint64]string)
	g.strongFuncs = make(map[string]bool)
	g.strongGlobs = make(map[string]bool)
	g.fileIDs = make(map[string]int)
	g.curFileID = 0
	g.cur = &g.out

	// Pre-register function signatures, strong symbols, and global types so forward references work.
	for _, decl := range prog.Decls {
		switch d := decl.(type) {
		case *parser.FunctionDecl:
			g.funcs[d.Name] = d.Type
			g.funcParams[d.Name] = d.Params
			if d.IsVariadic {
				g.funcVarargs[d.Name] = true
			}
			if d.Body != nil && !d.IsExtern && !d.IsWeak {
				g.strongFuncs[d.Name] = true
			}
		case *parser.GlobalDecl:
			if d.Name != "" {
				if !d.IsExtern || g.globals[d.Name].typ.Size == 0 {
					g.globals[d.Name] = nativeGlobal{typ: d.Type, isArray: d.Type.ArrayLen != 0}
				}
				if !d.IsExtern && !d.IsWeak {
					g.strongGlobs[d.Name] = true
				}
			}
		}
	}

	g.emit("\t.file \"gocc\"")
	g.emit("\t.text")
	emittedFuncs := make(map[string]bool)
	emittedGlobs := make(map[string]bool)
	for _, decl := range prog.Decls {
		switch d := decl.(type) {
		case *parser.FunctionDecl:
			if d.Body != nil && !d.IsExtern {
				if d.IsWeak && g.strongFuncs[d.Name] {
					continue
				}
				if emittedFuncs[d.Name] {
					continue
				}
				emittedFuncs[d.Name] = true
			}
			g.genFunction(d)
		case *parser.GlobalDecl:
			if d.Name == "" || (d.IsExtern && d.Init == nil) {
				continue
			}
			if d.IsWeak && g.strongGlobs[d.Name] {
				continue
			}
			if emittedGlobs[d.Name] {
				continue
			}
			emittedGlobs[d.Name] = true
			g.genGlobal(d)
		}
	}
	if g.data.Len() > 0 {
		g.emit("\t.data")
		g.out.WriteString(g.data.String())
	}
	if g.rodata.Len() > 0 {
		g.emit("\t.section .rodata")
		g.out.WriteString(g.rodata.String())
	}
	return g.out.String()
}

func (g *Native) emit(format string, args ...interface{}) {
	fmt.Fprintf(g.cur, format, args...)
	g.cur.WriteByte('\n')
}

func (g *Native) label(prefix string) string {
	g.labelSeq++
	return fmt.Sprintf(".L%s%d", prefix, g.labelSeq)
}

func (g *Native) pushScope() {
	g.scopes = append(g.scopes, nativeScope{vars: make(map[string]nativeLocal)})
}

func (g *Native) popScope() {
	if len(g.scopes) > 0 {
		sc := g.scopes[len(g.scopes)-1]
		if sc.vlaSaveOff != 0 {
			g.emit("\tmovq %d(%%rbp), %%rsp", sc.vlaSaveOff)
		}
		g.scopes = g.scopes[:len(g.scopes)-1]
	}
}

func (g *Native) restoreVLAsTo(depth int) {
	for i := len(g.scopes) - 1; i >= depth && i >= 0; i-- {
		if g.scopes[i].vlaSaveOff != 0 {
			g.emit("\tmovq %d(%%rbp), %%rsp", g.scopes[i].vlaSaveOff)
		}
	}
}

func (g *Native) lookupLocal(name string) (nativeLocal, bool) {
	for i := len(g.scopes) - 1; i >= 0; i-- {
		if lv, ok := g.scopes[i].vars[name]; ok {
			return lv, true
		}
	}
	return nativeLocal{}, false
}

func (g *Native) allocLocal(name string, ts parser.TypeSpec) int {
	if name == "" {
		name = fmt.Sprintf(".anon%d", g.localUsed)
	}
	sz := nativeSizeOf(ts)
	al := sz
	if ts.ArrayLen != 0 && ts.ElemSize > 0 {
		al = ts.ElemSize
	}
	if ts.Align > al {
		al = ts.Align
	}
	if al > 16 {
		al = 16
	}
	if al < 1 {
		al = 1
	}
	// Reserve at least 8 bytes for scalars and small structs (<=8 bytes) so
	// 64-bit register spills/parameter stores never overwrite adjacent slots or saved %rbp.
	slotSz := sz
	if ts.ArrayLen == 0 && slotSz < 8 {
		slotSz = 8
		if al < 8 {
			al = 8
		}
	}
	g.localUsed = alignUp(g.localUsed, al)
	g.localUsed += slotSz
	off := -g.localUsed
	if len(g.scopes) > 0 {
		g.scopes[len(g.scopes)-1].vars[name] = nativeLocal{off: off, typ: ts}
	}
	return off
}

func (g *Native) allocAnonBytes(sz int) int {
	sz = alignUp(sz, 8)
	if sz < 8 {
		sz = 8
	}
	g.localUsed = alignUp(g.localUsed, 8)
	g.localUsed += sz
	return -g.localUsed
}

func (g *Native) allocTemp() int {
	g.tempDepth++
	if g.tempDepth > g.maxTemps {
		g.maxTemps = g.tempDepth
	}
	base := g.tempBase
	if g.localUsed > base {
		base = alignUp(g.localUsed, 8)
	}
	return -(base + g.tempDepth*8)
}

func (g *Native) allocTemp16() int {
	g.tempDepth += 2
	if g.tempDepth > g.maxTemps {
		g.maxTemps = g.tempDepth
	}
	base := g.tempBase
	if g.localUsed > base {
		base = alignUp(g.localUsed, 8)
	}
	return -(base + g.tempDepth*8)
}

func (g *Native) freeTemp16() {
	g.tempDepth -= 2
	if g.tempDepth < 0 {
		g.tempDepth = 0
	}
}

func (g *Native) freeTemp() {
	if g.tempDepth > 0 {
		g.tempDepth--
	}
}

func nativeSizeOf(ts parser.TypeSpec) int {
	if ts.ArrayLen < 0 && ts.ArrayLenExpr != nil {
		return 8 // VLA pointer slot (size slot allocated separately)
	}
	if ts.ArrayLen > 0 {
		if ts.Size > 0 {
			return ts.Size
		}
		if ts.ElemSize > 0 {
			return ts.ArrayLen * ts.ElemSize
		}
	}
	if ts.Pointers > 0 && ts.ArrayLen == 0 {
		return 8
	}
	if ts.Size > 0 {
		return ts.Size
	}
	return 8
}

// preScanLocals computes an upper bound on local stack bytes and max call args
// before emitting the body, so temp slots never overlap locals and VLA callArea is known.
func (g *Native) preScanLocals(f *parser.FunctionDecl) (int, int) {
	used := 0
	maxArgs := 0
	addVar := func(ts parser.TypeSpec) {
		sz := nativeSizeOf(ts)
		al := sz
		if ts.ArrayLen != 0 && ts.ElemSize > 0 {
			al = ts.ElemSize
		}
		if ts.Align > al {
			al = ts.Align
		}
		if al > 16 {
			al = 16
		}
		if al < 1 {
			al = 1
		}
		slotSz := sz
		if ts.ArrayLen == 0 && slotSz < 8 {
			slotSz = 8
			if al < 8 {
				al = 8
			}
		}
		used = alignUp(used, al) + slotSz
		if ts.ArrayLen < 0 && ts.ArrayLenExpr != nil {
			// Extra slots for vlaSizeOff + scope vlaSaveOff
			used = alignUp(used, 8) + 16
		}
	}
	localTypes := make(map[string]parser.TypeSpec)
	if needsSret(f.Type) {
		used = alignUp(used, 8) + 8
	}
	for _, p := range f.Params {
		addVar(p.Type)
		if p.Name != "" {
			localTypes[p.Name] = p.Type
		}
	}
	var walkExpr func(e parser.Expr)
	var walkStmt func(s parser.Stmt)
	var walkCompound func(cs *parser.CompoundStmt)
	walkExpr = func(e parser.Expr) {
		if e == nil {
			return
		}
		switch x := e.(type) {
		case *parser.CallExpr:
			n := len(x.Args) + 2
			if n > maxArgs {
				maxArgs = n
			}
			if id, ok := x.Func.(*parser.IdentExpr); ok {
				if rt, ok := g.funcs[id.Name]; ok && needsSret(rt) {
					used = alignUp(used, 8) + alignUp(rt.Size, 8)
				}
				if ps, ok := g.funcParams[id.Name]; ok {
					for _, p := range ps {
						if isStructValType(p.Type) && p.Type.Size > 8 {
							used = alignUp(used, 8) + alignUp(p.Type.Size, 8)
						}
					}
				}
			}
			for _, a := range x.Args {
				if id, ok := a.(*parser.IdentExpr); ok {
					if lt, ok2 := localTypes[id.Name]; ok2 && isStructValType(lt) && lt.Size > 8 {
						used = alignUp(used, 8) + alignUp(lt.Size, 8)
					} else if gl, ok2 := g.globals[id.Name]; ok2 && isStructValType(gl.typ) && gl.typ.Size > 8 {
						used = alignUp(used, 8) + alignUp(gl.typ.Size, 8)
					}
				} else if at := g.resolveType(a); isStructValType(at) && at.Size > 8 {
					used = alignUp(used, 8) + alignUp(at.Size, 8)
				}
				walkExpr(a)
			}
		case *parser.BinaryExpr:
			walkExpr(x.Left)
			walkExpr(x.Right)
		case *parser.UnaryExpr:
			walkExpr(x.Operand)
		case *parser.ConditionalExpr:
			walkExpr(x.Cond)
			walkExpr(x.Then)
			walkExpr(x.Else)
		case *parser.CastExpr:
			if _, ok := x.Operand.(*parser.InitListExpr); ok && x.Type.Size > 8 {
				used = alignUp(used, 8) + alignUp(x.Type.Size, 8)
			}
			walkExpr(x.Operand)
		case *parser.SubscriptExpr:
			walkExpr(x.Array)
			walkExpr(x.Index)
		case *parser.InitListExpr:
			for _, it := range x.Items {
				walkExpr(it)
			}
		case *parser.StmtExpr:
			walkCompound(x.Body)
		case *parser.GenericExpr:
			walkExpr(x.Ctrl)
			for _, a := range x.Assocs {
				walkExpr(a.Expr)
			}
			walkExpr(x.Default)
		case *parser.VaArgExpr:
			walkExpr(x.List)
		}
	}
	walkCompound = func(cs *parser.CompoundStmt) {
		if cs == nil {
			return
		}
		for _, it := range cs.Items {
			if it.Decl != nil {
				if it.Decl.Name != "" {
					localTypes[it.Decl.Name] = it.Decl.Type
				}
				if !it.Decl.IsStatic {
					addVar(it.Decl.Type)
				}
				walkExpr(it.Decl.Init)
				walkExpr(it.Decl.Type.ArrayLenExpr)
			}
			if it.Stmt != nil {
				walkStmt(it.Stmt)
			}
		}
	}
	walkStmt = func(s parser.Stmt) {
		switch st := s.(type) {
		case *parser.CompoundStmt:
			walkCompound(st)
		case *parser.ExprStmt:
			walkExpr(st.Expr)
		case *parser.ReturnStmt:
			walkExpr(st.Expr)
		case *parser.IfStmt:
			walkExpr(st.Cond)
			walkStmt(st.Then)
			if st.Else != nil {
				walkStmt(st.Else)
			}
		case *parser.WhileStmt:
			walkExpr(st.Cond)
			walkStmt(st.Body)
		case *parser.DoWhileStmt:
			walkStmt(st.Body)
			walkExpr(st.Cond)
		case *parser.ForStmt:
			if st.Init.Decl != nil && !st.Init.Decl.IsStatic {
				addVar(st.Init.Decl.Type)
				walkExpr(st.Init.Decl.Init)
			} else if st.Init.Stmt != nil {
				walkStmt(st.Init.Stmt)
			}
			walkExpr(st.Cond)
			walkExpr(st.Post)
			walkStmt(st.Body)
		case *parser.SwitchStmt:
			walkExpr(st.Cond)
			if st.Preamble != nil {
				walkStmt(st.Preamble)
			}
			for _, c := range st.Cases {
				walkStmt(c.Body)
			}
			if st.Default != nil {
				walkStmt(st.Default)
			}
		case *parser.LabelStmt:
			walkStmt(st.Stmt)
		}
	}
	walkCompound(f.Body)
	return alignUp(used, 8), maxArgs
}

func (g *Native) genGlobal(d *parser.GlobalDecl) {
	if d.Name == "" {
		return
	}
	g.globals[d.Name] = nativeGlobal{typ: d.Type, isArray: d.Type.ArrayLen != 0}
	if d.IsWeak {
		g.emit("\t.weak %s", d.Name)
	}
	if d.Init != nil {
		g.emitInitializedGlobal(d.Name, d.Type, d.Init, !d.IsStatic)
		return
	}
	sz := nativeSizeOf(d.Type)
	if sz < 1 {
		sz = 8
	}
	al := alignPow2(sz)
	if d.Type.ArrayLen != 0 && d.Type.ElemSize > 0 {
		al = alignPow2(d.Type.ElemSize)
	}
	if d.Type.Align > 0 {
		al = alignPow2(d.Type.Align)
	}
	if !d.IsStatic {
		g.emit("\t.globl %s", d.Name)
	}
	g.emit("\t.comm %s,%d,%d", d.Name, sz, al)
}

func (g *Native) emitInitializedGlobal(name string, ts parser.TypeSpec, init parser.Expr, global bool) {
	al := 8
	if ts.Size < 8 && ts.ArrayLen == 0 && ts.Pointers == 0 {
		al = alignPow2(ts.Size)
	}
	if ts.Align > 0 {
		al = alignPow2(ts.Align)
	}
	if global {
		fmt.Fprintf(&g.data, "\t.globl %s\n", name)
	}
	fmt.Fprintf(&g.data, "\t.align %d\n", al)
	fmt.Fprintf(&g.data, "%s:\n", name)

	// char arr[] = "hello" -> inline string bytes in .data
	if s, ok := init.(*parser.StringExpr); ok {
		if ts.ArrayLen != 0 {
			fmt.Fprintf(&g.data, "\t.string %s\n", strconvQuote(s.Value))
			extra := ts.ArrayLen - (len(s.Value) + 1)
			if extra > 0 {
				fmt.Fprintf(&g.data, "\t.zero %d\n", extra)
			}
			return
		}
		// Pointer to string literal: const char *p = "hello"
		lab := g.strLabel(s.Value)
		fmt.Fprintf(&g.data, "\t.quad %s\n", lab)
		return
	}
	// Wide string global
	if w, ok := init.(*parser.WideStringExpr); ok {
		if ts.ArrayLen != 0 {
			bs := encodeWideString(w.Value, w.CharSize)
			for _, b := range bs {
				fmt.Fprintf(&g.data, "\t.byte %d\n", b)
			}
			extra := nativeSizeOf(ts) - len(bs)
			if extra > 0 {
				fmt.Fprintf(&g.data, "\t.zero %d\n", extra)
			}
			return
		}
		lab := g.wideStrLabel(w.Value, w.CharSize)
		fmt.Fprintf(&g.data, "\t.quad %s\n", lab)
		return
	}
	if il, ok := init.(*parser.InitListExpr); ok {
		g.emitGlobalInitList(ts, il)
		return
	}
	g.emitGlobalScalar(ts, init)
}

func (g *Native) emitGlobalInitList(ts parser.TypeSpec, il *parser.InitListExpr) {
	totalSz := nativeSizeOf(ts)
	if (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.ArrayLen == 0 {
		// Emit fields at exact offsets
		vals := make(map[int]parser.Expr)
		pos := 0
		for i, item := range il.Items {
			idx := pos
			if i < len(il.Designators) && il.Designators[i].Field != "" {
				for fi, f := range ts.Fields {
					if f.Name == il.Designators[i].Field {
						idx = fi
						break
					}
				}
			}
			if idx < len(ts.Fields) {
				vals[idx] = item
				pos = idx + 1
			}
		}
		curOff := 0
		for fi, f := range ts.Fields {
			if f.Off > curOff {
				fmt.Fprintf(&g.data, "\t.zero %d\n", f.Off-curOff)
				curOff = f.Off
			}
			if f.Off < curOff {
				continue // union overlap
			}
			if expr, ok := vals[fi]; ok {
				if sub, isIL := expr.(*parser.InitListExpr); isIL {
					g.emitGlobalInitList(f.Type, sub)
				} else {
					g.emitGlobalScalar(f.Type, expr)
				}
			} else {
				fmt.Fprintf(&g.data, "\t.zero %d\n", nativeSizeOf(f.Type))
			}
			curOff += nativeSizeOf(f.Type)
		}
		if totalSz > curOff {
			fmt.Fprintf(&g.data, "\t.zero %d\n", totalSz-curOff)
		}
		return
	}
	elemSz := ts.ElemSize
	if elemSz < 1 {
		elemSz = 8
	}
	elemTS := ts.ArrayElemType()
	count := ts.ArrayLen
	if count < len(il.Items) {
		count = len(il.Items)
	}
	byIdx := make(map[int]parser.Expr)
	pos := 0
	for i, item := range il.Items {
		idx := pos
		if i < len(il.Designators) && il.Designators[i].HasIndex {
			idx = il.Designators[i].Index
		}
		byIdx[idx] = item
		if idx+1 > count {
			count = idx + 1
		}
		pos = idx + 1
	}
	for i := 0; i < count; i++ {
		if expr, ok := byIdx[i]; ok {
			if sub, isIL := expr.(*parser.InitListExpr); isIL {
				g.emitGlobalInitList(elemTS, sub)
			} else {
				g.emitGlobalScalar(elemTS, expr)
			}
		} else {
			fmt.Fprintf(&g.data, "\t.zero %d\n", elemSz)
		}
	}
}

func (g *Native) emitGlobalScalar(ts parser.TypeSpec, e parser.Expr) {
	if s, ok := e.(*parser.StringExpr); ok {
		lab := g.strLabel(s.Value)
		fmt.Fprintf(&g.data, "\t.quad %s\n", lab)
		return
	}
	if w, ok := e.(*parser.WideStringExpr); ok {
		lab := g.wideStrLabel(w.Value, w.CharSize)
		fmt.Fprintf(&g.data, "\t.quad %s\n", lab)
		return
	}
	if ts.IsFloat && ts.Pointers == 0 {
		fv := evalConstFloat(e)
		if ts.Size == 4 {
			fmt.Fprintf(&g.data, "\t.long 0x%x\n", math.Float32bits(float32(fv)))
		} else {
			fmt.Fprintf(&g.data, "\t.quad 0x%x\n", math.Float64bits(fv))
		}
		return
	}
	if id, ok := e.(*parser.IdentExpr); ok {
		fmt.Fprintf(&g.data, "\t.quad %s\n", id.Name)
		return
	}
	if un, ok := e.(*parser.UnaryExpr); ok && un.Op == "&" {
		if id, ok := un.Operand.(*parser.IdentExpr); ok {
			fmt.Fprintf(&g.data, "\t.quad %s\n", id.Name)
			return
		}
	}
	v, _ := evalConstInt(e)
	sz := nativeSizeOf(ts)
	switch sz {
	case 1:
		fmt.Fprintf(&g.data, "\t.byte %d\n", v&0xFF)
	case 2:
		fmt.Fprintf(&g.data, "\t.short %d\n", v&0xFFFF)
	case 4:
		fmt.Fprintf(&g.data, "\t.long %d\n", int32(v))
	default:
		fmt.Fprintf(&g.data, "\t.quad %d\n", v)
	}
}

func evalConstInt(e parser.Expr) (int64, bool) {
	switch x := e.(type) {
	case *parser.IntegerExpr:
		return x.Value, true
	case *parser.NullptrExpr:
		return 0, true
	case *parser.UnaryExpr:
		v, ok := evalConstInt(x.Operand)
		if !ok {
			return 0, false
		}
		switch x.Op {
		case "-":
			return -v, true
		case "+":
			return v, true
		case "~":
			return ^v, true
		case "!":
			if v == 0 {
				return 1, true
			}
			return 0, true
		}
	case *parser.BinaryExpr:
		l, lok := evalConstInt(x.Left)
		r, rok := evalConstInt(x.Right)
		if !lok || !rok {
			return 0, false
		}
		switch x.Op {
		case "+":
			return l + r, true
		case "-":
			return l - r, true
		case "*":
			return l * r, true
		case "/":
			if r != 0 {
				return l / r, true
			}
		case "%":
			if r != 0 {
				return l % r, true
			}
		case "<<":
			return l << uint(r), true
		case ">>":
			return l >> uint(r), true
		case "&":
			return l & r, true
		case "|":
			return l | r, true
		case "^":
			return l ^ r, true
		}
	case *parser.CastExpr:
		return evalConstInt(x.Operand)
	}
	return 0, false
}

func evalConstFloat(e parser.Expr) float64 {
	switch x := e.(type) {
	case *parser.FloatExpr:
		return x.Value
	case *parser.IntegerExpr:
		return float64(x.Value)
	case *parser.UnaryExpr:
		v := evalConstFloat(x.Operand)
		if x.Op == "-" {
			return -v
		}
		return v
	case *parser.CastExpr:
		return evalConstFloat(x.Operand)
	}
	return 0
}

func (g *Native) genFunction(f *parser.FunctionDecl) {
	if f.IsExtern || f.Body == nil {
		if f.Alias != "" {
			g.emit("\t.globl %s", f.Name)
			g.emit("%s:", f.Name)
			g.emit("\tjmp %s", f.Alias)
		}
		return
	}
	g.funcName = f.Name
	g.retType = f.Type
	g.curVariadic = f.IsVariadic
	g.sretOff = 0
	g.paramIdx = make(map[string]int)
	g.scopes = nil
	g.pushScope()
	g.localUsed = 0
	g.tempDepth = 0
	g.maxTemps = 0
	g.maxCallArgs = 0
	g.loopStack = nil
	if g.Debug && f.File != "" {
		g.curFileID = g.fileID(f.File)
	}

	// Reserve total local space upper bound and pre-compute callArea for VLAs.
	var preArgs int
	g.tempBase, preArgs = g.preScanLocals(f)
	g.maxCallArgs = preArgs
	g.vlaCallArea = g.computeCallArea(preArgs)

	var bodyBuf strings.Builder
	g.cur = &bodyBuf

	// Hidden sret pointer as arg 0 if returning a >8-byte struct
	sretShift := 0
	if needsSret(f.Type) {
		g.sretOff = g.allocAnonBytes(8)
		sretShift = 1
	}

	// For Win64 variadic functions, spill all 4 arg registers into the caller's
	// 32-byte shadow space at 16(%rbp)..40(%rbp) so all args (reg + stack) are
	// contiguous 8-byte slots starting at 16(%rbp).
	intRegs, xmm := g.abiRegs()
	if f.IsVariadic && g.isWin64() {
		g.emit("\tmovq %%rcx, 16(%%rbp)")
		g.emit("\tmovq %%rdx, 24(%%rbp)")
		g.emit("\tmovq %%r8, 32(%%rbp)")
		g.emit("\tmovq %%r9, 40(%%rbp)")
	}
	if sretShift == 1 {
		g.emit("\tmovq %s, %d(%%rbp)", intRegs[0], g.sretOff)
	}

	// Allocate parameter locals
	paramOffs := make([]int, len(f.Params))
	for i, p := range f.Params {
		paramOffs[i] = g.allocLocal(p.Name, p.Type)
		if p.Name != "" {
			g.paramIdx[p.Name] = i + sretShift
		}
	}

	if g.isWin64() {
		for i, p := range f.Params {
			slot := i + sretShift
			off := paramOffs[i]
			isFl := p.Type.IsFloat && p.Type.Pointers == 0
			isBigStruct := isStructValType(p.Type) && p.Type.Size > 8
			if slot < 4 {
				if isBigStruct {
					g.emit("\tmovq %s, %%rax", intRegs[slot])
					g.genStructCopyToRbp(off, p.Type.Size)
				} else if isFl {
					if p.Type.Size == 4 {
						g.emit("\tmovss %s, %d(%%rbp)", xmm[slot], off)
					} else {
						g.emit("\tmovsd %s, %d(%%rbp)", xmm[slot], off)
					}
				} else {
					g.emit("\tmovq %s, %d(%%rbp)", intRegs[slot], off)
				}
			} else {
				// Windows x64: +16(saved rbp + ret) + 32(shadow) = +48
				srcOff := 48 + (slot-4)*8
				if isBigStruct {
					g.emit("\tmovq %d(%%rbp), %%rax", srcOff)
					g.genStructCopyToRbp(off, p.Type.Size)
				} else if isFl && p.Type.Size == 4 {
					g.emit("\tmovss %d(%%rbp), %%xmm0", srcOff)
					g.emit("\tmovss %%xmm0, %d(%%rbp)", off)
				} else if isFl {
					g.emit("\tmovsd %d(%%rbp), %%xmm0", srcOff)
					g.emit("\tmovsd %%xmm0, %d(%%rbp)", off)
				} else {
					g.emit("\tmovq %d(%%rbp), %%rax", srcOff)
					g.emit("\tmovq %%rax, %d(%%rbp)", off)
				}
			}
		}
	} else {
		ir, xr, stackIdx := sretShift, 0, 0
		for i, p := range f.Params {
			off := paramOffs[i]
			isFl := p.Type.IsFloat && p.Type.Pointers == 0
			isBigStruct := isStructValType(p.Type) && p.Type.Size > 8
			if isBigStruct {
				if ir < len(intRegs) {
					g.emit("\tmovq %s, %%rax", intRegs[ir])
					ir++
				} else {
					g.emit("\tmovq %d(%%rbp), %%rax", 16+stackIdx*8)
					stackIdx++
				}
				g.genStructCopyToRbp(off, p.Type.Size)
			} else if isFl {
				if xr < len(xmm) {
					if p.Type.Size == 4 {
						g.emit("\tmovss %s, %d(%%rbp)", xmm[xr], off)
					} else {
						g.emit("\tmovsd %s, %d(%%rbp)", xmm[xr], off)
					}
					xr++
				} else {
					srcOff := 16 + stackIdx*8
					stackIdx++
					if p.Type.Size == 4 {
						g.emit("\tmovss %d(%%rbp), %%xmm0", srcOff)
						g.emit("\tmovss %%xmm0, %d(%%rbp)", off)
					} else {
						g.emit("\tmovsd %d(%%rbp), %%xmm0", srcOff)
						g.emit("\tmovsd %%xmm0, %d(%%rbp)", off)
					}
				}
			} else {
				if ir < len(intRegs) {
					g.emit("\tmovq %s, %d(%%rbp)", intRegs[ir], off)
					ir++
				} else {
					srcOff := 16 + stackIdx*8
					stackIdx++
					g.emit("\tmovq %d(%%rbp), %%rax", srcOff)
					g.emit("\tmovq %%rax, %d(%%rbp)", off)
				}
			}
		}
	}

	g.genCompound(f.Body)

	g.popScope()

	callArea := g.computeCallArea(g.maxCallArgs)
	if g.vlaCallArea > callArea {
		callArea = g.vlaCallArea
	}
	usedLocals := g.tempBase
	if g.localUsed > usedLocals {
		usedLocals = alignUp(g.localUsed, 8)
	}
	needed := usedLocals + g.maxTemps*8 + callArea
	frame := alignUp(needed, 16)

	g.cur = &g.out
	if f.IsWeak {
		g.emit("\t.weak %s", f.Name)
	}
	if f.IsConstructor {
		g.emit("\t.ctor %s", f.Name)
	}
	g.emit("\t.globl %s", f.Name)
	g.emit("%s:", f.Name)
	if g.Debug {
		if f.File != "" {
			g.emit("\t.file %d %q", g.curFileID, f.File)
		}
		if f.Pos.Line > 0 {
			g.emit("\t.loc %d %d", g.curFileID, f.Pos.Line)
		}
		g.emit("\t.gocfunc %s, %d", f.Name, f.Pos.Line)
	}
	g.emit("\tpushq %%rbp")
	g.emit("\tmovq %%rsp, %%rbp")
	if frame > 0 {
		if g.isWin64() && frame >= 4096 {
			// Probe Windows stack guard pages in 4KB steps without clobbering arg regs.
			probeL := g.label("chkstk")
			doneL := g.label("chkstk_done")
			g.emit("\tmovq $%d, %%r10", frame)
			g.emit("%s:", probeL)
			g.emit("\tcmpq $4096, %%r10")
			g.emit("\tjbe %s", doneL)
			g.emit("\tsubq $4096, %%rsp")
			g.emit("\tmovq (%%rsp), %%r11")
			g.emit("\tsubq $4096, %%r10")
			g.emit("\tjmp %s", probeL)
			g.emit("%s:", doneL)
			g.emit("\tsubq %%r10, %%rsp")
		} else {
			g.emit("\tsubq $%d, %%rsp", frame)
		}
	}
	g.out.WriteString(bodyBuf.String())
	if f.Name == "main" && f.Type.Base == "void" && f.Type.Pointers == 0 {
		g.emit("\txorq %%rax, %%rax")
	}
	g.emit(".Lepilogue_%s:", f.Name)
	g.emit("\tleave")
	g.emit("\tret")
}

func (g *Native) computeCallArea(maxArgs int) int {
	callArea := 0
	if g.isWin64() {
		callArea = 32
		if maxArgs > 4 {
			callArea += (maxArgs - 4) * 8
		}
	} else {
		if maxArgs > 6 {
			callArea = (maxArgs - 6) * 8
		}
	}
	return alignUp(callArea, 16)
}

func (g *Native) genCompound(cs *parser.CompoundStmt) {
	if cs == nil {
		return
	}
	g.pushScope()
	for _, item := range cs.Items {
		if item.Decl != nil {
			g.genVar(item.Decl)
		}
		if item.Stmt != nil {
			g.genStmt(item.Stmt)
		}
	}
	g.popScope()
}

func (g *Native) genVar(d *parser.VarDecl) {
	if g.Debug && d.Pos.Line > 0 {
		g.emit("\t.loc %d %d", g.curFileID, d.Pos.Line)
	}
	if d.IsStatic {
		g.staticSeq++
		sym := fmt.Sprintf(".Lstatic_%s_%s_%d", g.funcName, d.Name, g.staticSeq)
		if d.Init != nil {
			g.emitInitializedGlobal(sym, d.Type, d.Init, false)
		} else {
			sz := nativeSizeOf(d.Type)
			al := alignPow2(sz)
			fmt.Fprintf(&g.data, "\t.align %d\n%s:\n\t.zero %d\n", al, sym, sz)
		}
		if len(g.scopes) > 0 {
			g.scopes[len(g.scopes)-1].vars[d.Name] = nativeLocal{typ: d.Type, isStatic: true, sym: sym}
		}
		return
	}
	// Dynamic stack VLA: int a[n];
	if d.Type.ArrayLen == -1 && d.Type.ArrayLenExpr != nil {
		ptrOff := g.allocLocal(d.Name, d.Type)
		sizeOff := g.allocAnonBytes(8)
		sc := &g.scopes[len(g.scopes)-1]
		if sc.vlaSaveOff == 0 {
			sc.vlaSaveOff = g.allocAnonBytes(8)
			g.emit("\tmovq %%rsp, %d(%%rbp)", sc.vlaSaveOff)
		}
		elem := d.Type.ElemSize
		if elem < 1 {
			elem = 1
		}
		g.genExpr(d.Type.ArrayLenExpr)
		if elem > 1 {
			g.emit("\timulq $%d, %%rax", elem)
		}
		g.emit("\tmovq %%rax, %d(%%rbp)", sizeOff)
		g.emit("\taddq $15, %%rax")
		g.emit("\tandq $-16, %%rax")
		g.emit("\tsubq %%rax, %%rsp")
		if g.vlaCallArea > 0 {
			g.emit("\tleaq %d(%%rsp), %%rax", g.vlaCallArea)
		} else {
			g.emit("\tmovq %%rsp, %%rax")
		}
		g.emit("\tmovq %%rax, %d(%%rbp)", ptrOff)
		lv := sc.vars[d.Name]
		lv.isVLA = true
		lv.vlaSizeOff = sizeOff
		sc.vars[d.Name] = lv
		return
	}
	off := g.allocLocal(d.Name, d.Type)
	if d.Init != nil {
		if il, ok := d.Init.(*parser.InitListExpr); ok {
			g.zeroStack(off, nativeSizeOf(d.Type))
			g.genInitAt(il, d.Type, off)
			return
		}
		if s, ok := d.Init.(*parser.StringExpr); ok && d.Type.ArrayLen != 0 {
			g.zeroStack(off, nativeSizeOf(d.Type))
			for i := 0; i < len(s.Value); i++ {
				g.emit("\tmovb $%d, %d(%%rbp)", s.Value[i], off+i)
			}
			g.emit("\tmovb $0, %d(%%rbp)", off+len(s.Value))
			return
		}
		if w, ok := d.Init.(*parser.WideStringExpr); ok && d.Type.ArrayLen != 0 {
			g.zeroStack(off, nativeSizeOf(d.Type))
			bs := encodeWideString(w.Value, w.CharSize)
			for i := 0; i < len(bs) && i < nativeSizeOf(d.Type); i++ {
				g.emit("\tmovb $%d, %d(%%rbp)", bs[i], off+i)
			}
			return
		}
		if isStructValType(d.Type) && d.Type.Size > 8 {
			if call, ok := d.Init.(*parser.CallExpr); ok {
				g.genCallWithSret(call, off)
				return
			}
		}
		rhsType := g.resolveType(d.Init)
		g.genExpr(d.Init)
		g.convertValue(rhsType, d.Type)
		if (d.Type.Base == "struct" || d.Type.Base == "union") && d.Type.Pointers == 0 && d.Type.Size > 8 {
			// Struct copy from address in %rax
			g.genStructCopyToRbp(off, d.Type.Size)
			return
		}
		g.storeAt(off, d.Type)
	}
}

func (g *Native) zeroStack(off, sz int) {
	pos := 0
	for pos+8 <= sz {
		g.emit("\tmovq $0, %d(%%rbp)", off+pos)
		pos += 8
	}
	for pos+4 <= sz {
		g.emit("\tmovl $0, %d(%%rbp)", off+pos)
		pos += 4
	}
	for pos < sz {
		g.emit("\tmovb $0, %d(%%rbp)", off+pos)
		pos++
	}
}

// genStructCopyToRbp copies sz bytes from address in %rax to off(%rbp)
// without clobbering argument registers (%rcx, %rdx, %r8, %r9, %rsi, %rdi).
func (g *Native) genStructCopyToRbp(dstOff, sz int) {
	g.emit("\tmovq %%rax, %%r10")
	pos := 0
	for pos+8 <= sz {
		g.emit("\tmovq %d(%%r10), %%r11", pos)
		g.emit("\tmovq %%r11, %d(%%rbp)", dstOff+pos)
		pos += 8
	}
	for pos+4 <= sz {
		g.emit("\tmovl %d(%%r10), %%r11d", pos)
		g.emit("\tmovl %%r11d, %d(%%rbp)", dstOff+pos)
		pos += 4
	}
	for pos < sz {
		g.emit("\tmovzbq %d(%%r10), %%r11", pos)
		g.emit("\tmovb %%r11b, %d(%%rbp)", dstOff+pos)
		pos++
	}
}

// genStructCopyPtrToPtr copies sz bytes from address in %rax (src) to (%rcx) (dst).
func (g *Native) genStructCopyPtrToPtr(sz int) {
	pos := 0
	for pos+8 <= sz {
		g.emit("\tmovq %d(%%rax), %%rdx", pos)
		g.emit("\tmovq %%rdx, %d(%%rcx)", pos)
		pos += 8
	}
	for pos+4 <= sz {
		g.emit("\tmovl %d(%%rax), %%edx", pos)
		g.emit("\tmovl %%edx, %d(%%rcx)", pos)
		pos += 4
	}
	for pos < sz {
		g.emit("\tmovzbq %d(%%rax), %%rdx", pos)
		g.emit("\tmovb %%dl, %d(%%rcx)", pos)
		pos++
	}
}

// convertValue converts the expression result in %rax / %xmm0 / %rdx:%rax / %xmm0:%xmm1 from src to dst.
func (g *Native) convertValue(src, dst parser.TypeSpec) {
	if isComplexType(dst) {
		if !isComplexType(src) {
			if !isFloatType(src) {
				g.emit("\tcvtsi2sdq %%rax, %%xmm0")
			}
			g.emit("\txorpd %%xmm1, %%xmm1")
		}
		return
	}
	if isInt128Type(dst) {
		if !isInt128Type(src) {
			if isFloatType(src) {
				g.emit("\tcvttsd2siq %%xmm0, %%rax")
				g.emit("\tcqto")
			} else if src.IsUnsigned {
				g.emit("\txorq %%rdx, %%rdx")
			} else {
				g.emit("\tcqto")
			}
		}
		return
	}
	srcFl := src.IsFloat && src.Pointers == 0
	dstFl := dst.IsFloat && dst.Pointers == 0
	if dstFl && !srcFl {
		if !isComplexType(src) {
			g.emit("\tcvtsi2sdq %%rax, %%xmm0")
		}
		return
	}
	if !dstFl && (srcFl || isComplexType(src)) {
		g.emit("\tcvttsd2siq %%xmm0, %%rax")
	}
	if dst.IsBool && dst.Pointers == 0 {
		if isInt128Type(src) {
			g.emit("\torq %%rdx, %%rax")
		}
		g.emit("\ttestq %%rax, %%rax")
		g.emit("\tsetne %%al")
		g.emit("\tmovzbq %%al, %%rax")
	}
}

func (g *Native) storeAt(off int, ts parser.TypeSpec) {
	if isInt128Type(ts) {
		g.emit("\tmovq %%rax, %d(%%rbp)", off)
		g.emit("\tmovq %%rdx, %d(%%rbp)", off+8)
		return
	}
	if isComplexType(ts) {
		if ts.Base == "complex_float" {
			g.emit("\tcvtsd2ss %%xmm0, %%xmm2")
			g.emit("\tmovss %%xmm2, %d(%%rbp)", off)
			g.emit("\tcvtsd2ss %%xmm1, %%xmm2")
			g.emit("\tmovss %%xmm2, %d(%%rbp)", off+4)
		} else {
			g.emit("\tmovsd %%xmm0, %d(%%rbp)", off)
			g.emit("\tmovsd %%xmm1, %d(%%rbp)", off+8)
		}
		return
	}
	if ts.IsFloat && ts.Pointers == 0 {
		if ts.Size == 4 {
			g.emit("\tcvtsd2ss %%xmm0, %%xmm1")
			g.emit("\tmovss %%xmm1, %d(%%rbp)", off)
		} else {
			g.emit("\tmovsd %%xmm0, %d(%%rbp)", off)
		}
		return
	}
	sz := ts.Size
	if ts.Pointers > 0 && ts.ArrayLen == 0 {
		sz = 8
	}
	switch sz {
	case 1:
		g.emit("\tmovb %%al, %d(%%rbp)", off)
	case 2:
		g.emit("\tmovw %%ax, %d(%%rbp)", off)
	case 4:
		g.emit("\tmovl %%eax, %d(%%rbp)", off)
	default:
		g.emit("\tmovq %%rax, %d(%%rbp)", off)
	}
}

func (g *Native) loadAt(off int, ts parser.TypeSpec) {
	if isInt128Type(ts) {
		g.emit("\tmovq %d(%%rbp), %%rax", off)
		g.emit("\tmovq %d(%%rbp), %%rdx", off+8)
		return
	}
	if isComplexType(ts) {
		if ts.Base == "complex_float" {
			g.emit("\tmovss %d(%%rbp), %%xmm0", off)
			g.emit("\tcvtss2sd %%xmm0, %%xmm0")
			g.emit("\tmovss %d(%%rbp), %%xmm1", off+4)
			g.emit("\tcvtss2sd %%xmm1, %%xmm1")
		} else {
			g.emit("\tmovsd %d(%%rbp), %%xmm0", off)
			g.emit("\tmovsd %d(%%rbp), %%xmm1", off+8)
		}
		return
	}
	if ts.IsFloat && ts.Pointers == 0 {
		if ts.Size == 4 {
			g.emit("\tmovss %d(%%rbp), %%xmm0", off)
			g.emit("\tcvtss2sd %%xmm0, %%xmm0")
		} else {
			g.emit("\tmovsd %d(%%rbp), %%xmm0", off)
		}
		return
	}
	if (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.Size > 8 {
		g.emit("\tleaq %d(%%rbp), %%rax", off)
		return
	}
	sz := ts.Size
	if ts.Pointers > 0 && ts.ArrayLen == 0 {
		sz = 8
	}
	switch sz {
	case 1:
		if ts.IsUnsigned {
			g.emit("\tmovzbq %d(%%rbp), %%rax", off)
		} else {
			g.emit("\tmovsbq %d(%%rbp), %%rax", off)
		}
	case 2:
		if ts.IsUnsigned {
			g.emit("\tmovzwq %d(%%rbp), %%rax", off)
		} else {
			g.emit("\tmovswq %d(%%rbp), %%rax", off)
		}
	case 4:
		if ts.IsUnsigned {
			g.emit("\tmovl %d(%%rbp), %%eax", off)
		} else {
			g.emit("\tmovslq %d(%%rbp), %%rax", off)
		}
	default:
		g.emit("\tmovq %d(%%rbp), %%rax", off)
	}
}

func (g *Native) loadRip(sym string, ts parser.TypeSpec) {
	if isInt128Type(ts) {
		g.emit("\tleaq %s(%%rip), %%rcx", sym)
		g.emit("\tmovq 0(%%rcx), %%rax")
		g.emit("\tmovq 8(%%rcx), %%rdx")
		return
	}
	if isComplexType(ts) {
		g.emit("\tleaq %s(%%rip), %%rax", sym)
		g.loadPtr(ts)
		return
	}
	if ts.IsFloat && ts.Pointers == 0 {
		if ts.Size == 4 {
			g.emit("\tmovss %s(%%rip), %%xmm0", sym)
			g.emit("\tcvtss2sd %%xmm0, %%xmm0")
		} else {
			g.emit("\tmovsd %s(%%rip), %%xmm0", sym)
		}
		return
	}
	if (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.Size > 8 {
		g.emit("\tleaq %s(%%rip), %%rax", sym)
		return
	}
	sz := ts.Size
	if ts.Pointers > 0 && ts.ArrayLen == 0 {
		sz = 8
	}
	switch sz {
	case 1:
		if ts.IsUnsigned {
			g.emit("\tmovzbq %s(%%rip), %%rax", sym)
		} else {
			g.emit("\tmovsbq %s(%%rip), %%rax", sym)
		}
	case 2:
		if ts.IsUnsigned {
			g.emit("\tmovzwq %s(%%rip), %%rax", sym)
		} else {
			g.emit("\tmovswq %s(%%rip), %%rax", sym)
		}
	case 4:
		if ts.IsUnsigned {
			g.emit("\tmovl %s(%%rip), %%eax", sym)
		} else {
			g.emit("\tmovslq %s(%%rip), %%rax", sym)
		}
	default:
		g.emit("\tmovq %s(%%rip), %%rax", sym)
	}
}

// genCond evaluates e and sets flags (ZF=1 iff false / zero).
func (g *Native) genCond(e parser.Expr) {
	g.genExpr(e)
	ts := g.resolveType(e)
	if isInt128Type(ts) {
		g.emit("\torq %%rdx, %%rax")
	} else if isComplexType(ts) {
		g.emit("\txorpd %%xmm2, %%xmm2")
		g.emit("\tucomisd %%xmm2, %%xmm0")
		g.emit("\tsetne %%al")
		g.emit("\tucomisd %%xmm2, %%xmm1")
		g.emit("\tsetne %%cl")
		g.emit("\torb %%cl, %%al")
		g.emit("\tmovzbq %%al, %%rax")
	} else if ts.IsFloat && ts.Pointers == 0 {
		g.emit("\txorpd %%xmm1, %%xmm1")
		g.emit("\tucomisd %%xmm1, %%xmm0")
		g.emit("\tsetne %%al")
		g.emit("\tsetp %%cl")
		g.emit("\torb %%cl, %%al")
		g.emit("\tmovzbq %%al, %%rax")
	}
	g.emit("\ttestq %%rax, %%rax")
}

func (g *Native) genStmt(s parser.Stmt) {
	if g.Debug {
		if pos := stmtPos(s); pos.Line > 0 {
			g.emit("\t.loc %d %d", g.curFileID, pos.Line)
		}
	}
	switch st := s.(type) {
	case *parser.CompoundStmt:
		g.genCompound(st)
	case *parser.ExprStmt:
		if st.Expr != nil {
			g.genExpr(st.Expr)
		}
	case *parser.IfStmt:
		el, end := g.label("else"), g.label("endif")
		g.genCond(st.Cond)
		if st.Else != nil {
			g.emit("\tje %s", el)
		} else {
			g.emit("\tje %s", end)
		}
		g.genStmt(st.Then)
		if st.Else != nil {
			g.emit("\tjmp %s", end)
			g.emit("%s:", el)
			g.genStmt(st.Else)
		}
		g.emit("%s:", end)
	case *parser.WhileStmt:
		lp, end := g.label("loop"), g.label("endloop")
		g.loopStack = append(g.loopStack, nativeLoopLabels{end, lp, len(g.scopes)})
		g.emit("%s:", lp)
		g.genCond(st.Cond)
		g.emit("\tje %s", end)
		g.genStmt(st.Body)
		g.emit("\tjmp %s", lp)
		g.emit("%s:", end)
		g.loopStack = g.loopStack[:len(g.loopStack)-1]
	case *parser.DoWhileStmt:
		lp, condL, end := g.label("doloop"), g.label("docond"), g.label("doend")
		g.loopStack = append(g.loopStack, nativeLoopLabels{end, condL, len(g.scopes)})
		g.emit("%s:", lp)
		g.genStmt(st.Body)
		g.emit("%s:", condL)
		g.genCond(st.Cond)
		g.emit("\tjne %s", lp)
		g.emit("%s:", end)
		g.loopStack = g.loopStack[:len(g.loopStack)-1]
	case *parser.ForStmt:
		cond, cont, end := g.label("forc"), g.label("forn"), g.label("fore")
		g.pushScope()
		g.loopStack = append(g.loopStack, nativeLoopLabels{end, cont, len(g.scopes)})
		if st.Init.Stmt != nil {
			g.genStmt(st.Init.Stmt)
		} else if st.Init.Decl != nil {
			g.genVar(st.Init.Decl)
		}
		g.emit("%s:", cond)
		if st.Cond != nil {
			g.genCond(st.Cond)
			g.emit("\tje %s", end)
		}
		g.genStmt(st.Body)
		g.emit("%s:", cont)
		if st.Post != nil {
			g.genExpr(st.Post)
		}
		g.emit("\tjmp %s", cond)
		g.emit("%s:", end)
		g.loopStack = g.loopStack[:len(g.loopStack)-1]
		g.popScope()
	case *parser.ReturnStmt:
		if st.Expr != nil {
			if g.sretOff != 0 && needsSret(g.retType) {
				if call, ok := st.Expr.(*parser.CallExpr); ok {
					g.genCallWithSretPtr(call, g.sretOff)
				} else {
					g.genExpr(st.Expr)
					g.emit("\tmovq %d(%%rbp), %%rcx", g.sretOff)
					g.genStructCopyPtrToPtr(g.retType.Size)
				}
				g.emit("\tmovq %d(%%rbp), %%rax", g.sretOff)
				g.emit("\tjmp .Lepilogue_%s", g.funcName)
				return
			}
			et := g.resolveType(st.Expr)
			g.genExpr(st.Expr)
			g.convertValue(et, g.retType)
			if g.retType.IsFloat && g.retType.Pointers == 0 && g.retType.Size == 4 {
				g.emit("\tcvtsd2ss %%xmm0, %%xmm0")
			} else if !g.retType.IsFloat && g.retType.Pointers == 0 && g.retType.ArrayLen == 0 &&
				g.retType.Base != "void" && !isStructValType(g.retType) && !isInt128Type(g.retType) && !isComplexType(g.retType) {
				switch g.retType.Size {
				case 1:
					if g.retType.IsUnsigned || g.retType.IsBool {
						g.emit("\tmovzbq %%al, %%rax")
					} else {
						g.emit("\tmovsbq %%al, %%rax")
					}
				case 2:
					if g.retType.IsUnsigned {
						g.emit("\tmovzwq %%ax, %%rax")
					} else {
						g.emit("\tmovswq %%ax, %%rax")
					}
				case 4:
					if g.retType.IsUnsigned {
						g.emit("\tmovl %%eax, %%eax")
					} else {
						g.emit("\tmovslq %%eax, %%rax")
					}
				}
			}
		} else {
			g.emit("\txorq %%rax, %%rax")
		}
		g.emit("\tjmp .Lepilogue_%s", g.funcName)
	case *parser.BreakStmt:
		if len(g.loopStack) > 0 {
			top := g.loopStack[len(g.loopStack)-1]
			g.restoreVLAsTo(top.scopeLen)
			g.emit("\tjmp %s", top.breakL)
		}
	case *parser.ContinueStmt:
		if len(g.loopStack) > 0 {
			top := g.loopStack[len(g.loopStack)-1]
			g.restoreVLAsTo(top.scopeLen)
			g.emit("\tjmp %s", top.continueL)
		}
	case *parser.GotoStmt:
		g.emit("\tjmp .Lgoto_%s_%s", g.funcName, st.Label)
	case *parser.LabelStmt:
		g.emit(".Lgoto_%s_%s:", g.funcName, st.Name)
		g.genStmt(st.Stmt)
	case *parser.SwitchStmt:
		if st.Preamble != nil {
			g.genStmt(st.Preamble)
		}
		end := g.label("swend")
		contL := end
		contSc := len(g.scopes)
		if len(g.loopStack) > 0 {
			contL = g.loopStack[len(g.loopStack)-1].continueL
			contSc = g.loopStack[len(g.loopStack)-1].scopeLen
		}
		g.loopStack = append(g.loopStack, nativeLoopLabels{end, contL, contSc})

		condSlot := g.allocTemp()
		g.genExpr(st.Cond)
		g.emit("\tmovq %%rax, %d(%%rbp)", condSlot)

		caseLabels := make([]string, len(st.Cases))
		for i := range st.Cases {
			caseLabels[i] = g.label("swc")
		}
		defL := end
		if st.Default != nil {
			defL = g.label("swd")
		}
		for i, c := range st.Cases {
			g.genExpr(c.Value)
			g.emit("\tmovq %d(%%rbp), %%rcx", condSlot)
			g.emit("\tcmpq %%rax, %%rcx")
			g.emit("\tje %s", caseLabels[i])
		}
		g.freeTemp()
		g.emit("\tjmp %s", defL)
		for i, c := range st.Cases {
			g.emit("%s:", caseLabels[i])
			if c.Body != nil {
				g.genStmt(c.Body)
			}
		}
		if st.Default != nil {
			g.emit("%s:", defL)
			g.genStmt(st.Default)
		}
		g.emit("%s:", end)
		g.loopStack = g.loopStack[:len(g.loopStack)-1]
	case *parser.AsmStmt:
		g.emit("\t%s", st.Asm)
	}
}

func (g *Native) genExpr(e parser.Expr) {
	if e == nil {
		return
	}
	switch expr := e.(type) {
	case *parser.IntegerExpr:
		g.emit("\tmovq $%d, %%rax", expr.Value)
	case *parser.FloatExpr:
		lab := g.floatLabel(expr.Value)
		g.emit("\tmovsd %s(%%rip), %%xmm0", lab)
	case *parser.ImagExpr:
		g.emit("\txorpd %%xmm0, %%xmm0")
		lab := g.floatLabel(expr.Value)
		g.emit("\tmovsd %s(%%rip), %%xmm1", lab)
	case *parser.NullptrExpr:
		g.emit("\txorq %%rax, %%rax")
	case *parser.StringExpr:
		lab := g.strLabel(expr.Value)
		g.emit("\tleaq %s(%%rip), %%rax", lab)
	case *parser.WideStringExpr:
		lab := g.wideStrLabel(expr.Value, expr.CharSize)
		g.emit("\tleaq %s(%%rip), %%rax", lab)
	case *parser.IdentExpr:
		g.genIdent(expr)
	case *parser.BinaryExpr:
		g.genBin(expr)
	case *parser.UnaryExpr:
		g.genUn(expr)
	case *parser.CallExpr:
		g.genCall(expr)
	case *parser.CastExpr:
		if il, ok := expr.Operand.(*parser.InitListExpr); ok {
			if expr.Type.Size > 8 {
				off := g.allocAnonBytes(expr.Type.Size)
				g.zeroStack(off, expr.Type.Size)
				g.genInitAt(il, expr.Type, off)
				g.emit("\tleaq %d(%%rbp), %%rax", off)
				break
			}
			g.genPackedInit(il, expr.Type)
			break
		}
		srcT := g.resolveType(expr.Operand)
		g.genExpr(expr.Operand)
		g.genCast(srcT, expr.Type)
	case *parser.SubscriptExpr:
		g.genSubAddr(expr)
		elem := g.elemTypeOf(expr.Array)
		if elem.ArrayLen != 0 {
			return
		}
		g.loadPtr(elem)
	case *parser.ConditionalExpr:
		el, end := g.label("qel"), g.label("qen")
		g.genCond(expr.Cond)
		g.emit("\tje %s", el)
		g.genExpr(expr.Then)
		g.emit("\tjmp %s", end)
		g.emit("%s:", el)
		g.genExpr(expr.Else)
		g.emit("%s:", end)
	case *parser.GenericExpr:
		g.genGeneric(expr)
	case *parser.StmtExpr:
		g.genStmtExpr(expr)
	case *parser.VaArgExpr:
		g.genVaArg(expr)
	case *parser.InitListExpr:
		if len(expr.Items) > 0 {
			g.genExpr(expr.Items[0])
		}
	}
}

func (g *Native) genCast(src, dst parser.TypeSpec) {
	if isComplexType(dst) || isInt128Type(dst) {
		g.convertValue(src, dst)
		return
	}
	srcFl := src.IsFloat && src.Pointers == 0
	dstFl := dst.IsFloat && dst.Pointers == 0
	if dstFl {
		if !srcFl {
			g.emit("\tcvtsi2sdq %%rax, %%xmm0")
		}
		if dst.Size == 4 {
			// Round through single precision
			g.emit("\tcvtsd2ss %%xmm0, %%xmm0")
			g.emit("\tcvtss2sd %%xmm0, %%xmm0")
		}
		return
	}
	if srcFl {
		g.emit("\tcvttsd2siq %%xmm0, %%rax")
	}
	if dst.Pointers > 0 {
		return
	}
	if dst.IsBool {
		g.emit("\ttestq %%rax, %%rax")
		g.emit("\tsetne %%al")
		g.emit("\tmovzbq %%al, %%rax")
		return
	}
	switch dst.Size {
	case 1:
		if dst.IsUnsigned {
			g.emit("\tmovzbq %%al, %%rax")
		} else {
			g.emit("\tmovsbq %%al, %%rax")
		}
	case 2:
		if dst.IsUnsigned {
			g.emit("\tmovzwq %%ax, %%rax")
		} else {
			g.emit("\tmovswq %%ax, %%rax")
		}
	case 4:
		if dst.IsUnsigned {
			g.emit("\tmovl %%eax, %%eax")
		} else {
			g.emit("\tcltq")
		}
	}
}

func (g *Native) genInitAt(il *parser.InitListExpr, ts parser.TypeSpec, baseOff int) {
	pos := 0
	for i, it := range il.Items {
		var desig parser.InitDesignator
		if i < len(il.Designators) {
			desig = il.Designators[i]
		}
		if (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.ArrayLen == 0 {
			fIdx := pos
			if desig.Field != "" {
				for fi, f := range ts.Fields {
					if f.Name == desig.Field {
						fIdx = fi
						break
					}
				}
			}
			if fIdx < len(ts.Fields) {
				f := ts.Fields[fIdx]
				if sub, ok := it.(*parser.InitListExpr); ok {
					g.genInitAt(sub, f.Type, baseOff+f.Off)
				} else if isStructValType(f.Type) && !isStructValType(g.resolveType(it)) {
					g.genInitAt(&parser.InitListExpr{Items: []parser.Expr{it}}, f.Type, baseOff+f.Off)
				} else if f.Type.ArrayLen != 0 {
					if se, ok := it.(*parser.StringExpr); ok && f.Type.Base == "char" && f.Type.Pointers == 0 {
						for ci := 0; ci < len(se.Value) && ci < f.Type.Size; ci++ {
							g.emit("\tmovb $%d, %d(%%rbp)", se.Value[ci], baseOff+f.Off+ci)
						}
					} else {
						g.genInitAt(&parser.InitListExpr{Items: []parser.Expr{it}}, f.Type, baseOff+f.Off)
					}
				} else {
					et := g.resolveType(it)
					g.genExpr(it)
					g.convertValue(et, f.Type)
					if f.Type.BitWidth > 0 {
						valSlot := g.allocTemp()
						g.emit("\tmovq %%rax, %d(%%rbp)", valSlot)
						g.emit("\tleaq %d(%%rbp), %%rcx", baseOff+f.Off)
						g.emit("\tmovq %d(%%rbp), %%rax", valSlot)
						g.freeTemp()
						g.storeBitField(f)
					} else {
						g.storeAt(baseOff+f.Off, f.Type)
					}
				}
			}
			pos = fIdx + 1
			continue
		}
		elemIdx := pos
		if desig.HasIndex {
			elemIdx = desig.Index
		}
		elemSz := ts.ElemSize
		if elemSz < 1 {
			elemSz = 8
		}
		ft := ts.ArrayElemType()
		if sub, ok := it.(*parser.InitListExpr); ok {
			g.genInitAt(sub, ft, baseOff+elemIdx*elemSz)
		} else {
			et := g.resolveType(it)
			g.genExpr(it)
			g.convertValue(et, ft)
			g.storeAt(baseOff+elemIdx*elemSz, ft)
		}
		pos = elemIdx + 1
	}
}

func (g *Native) genPackedInit(il *parser.InitListExpr, ts parser.TypeSpec) {
	// Packs a <=8-byte compound literal (e.g. (Color){r, g, b, a}) into %rax.
	accSlot := g.allocTemp()
	g.emit("\tmovq $0, %d(%%rbp)", accSlot)
	pos := 0
	for i, it := range il.Items {
		fIdx := pos
		if i < len(il.Designators) && il.Designators[i].Field != "" {
			for fi, f := range ts.Fields {
				if f.Name == il.Designators[i].Field {
					fIdx = fi
					break
				}
			}
		}
		off := fIdx
		sz := 1
		if fIdx < len(ts.Fields) {
			off = ts.Fields[fIdx].Off
			sz = ts.Fields[fIdx].Type.Size
		}
		g.genExpr(it)
		switch sz {
		case 1:
			g.emit("\tmovb %%al, %d(%%rbp)", accSlot+off)
		case 2:
			g.emit("\tmovw %%ax, %d(%%rbp)", accSlot+off)
		case 4:
			g.emit("\tmovl %%eax, %d(%%rbp)", accSlot+off)
		default:
			g.emit("\tmovq %%rax, %d(%%rbp)", accSlot+off)
		}
		pos = fIdx + 1
	}
	g.emit("\tmovq %d(%%rbp), %%rax", accSlot)
	g.freeTemp()
}

func (g *Native) genGeneric(e *parser.GenericExpr) {
	ts := g.resolveType(e.Ctrl)
	for _, a := range e.Assocs {
		if a.Type.Base == ts.Base && a.Type.Pointers == ts.Pointers && a.Type.IsFloat == ts.IsFloat {
			g.genExpr(a.Expr)
			return
		}
	}
	if e.Default != nil {
		g.genExpr(e.Default)
	}
}

func (g *Native) genIdent(e *parser.IdentExpr) {
	if lv, ok := g.lookupLocal(e.Name); ok {
		if lv.isVLA {
			g.emit("\tmovq %d(%%rbp), %%rax", lv.off)
			return
		}
		if lv.isStatic {
			if lv.typ.ArrayLen != 0 {
				g.emit("\tleaq %s(%%rip), %%rax", lv.sym)
				return
			}
			g.loadRip(lv.sym, lv.typ)
			return
		}
		if lv.typ.ArrayLen != 0 {
			g.emit("\tleaq %d(%%rbp), %%rax", lv.off)
			return
		}
		g.loadAt(lv.off, lv.typ)
		return
	}
	if _, ok := g.funcs[e.Name]; ok {
		g.emit("\tleaq %s(%%rip), %%rax", e.Name)
		return
	}
	if gl, ok := g.globals[e.Name]; ok {
		if gl.isArray {
			g.emit("\tleaq %s(%%rip), %%rax", e.Name)
			return
		}
		g.loadRip(e.Name, gl.typ)
		return
	}
	g.emit("\tmovq %s(%%rip), %%rax", e.Name)
}

func (g *Native) genBin(e *parser.BinaryExpr) {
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
		falseL, endL := g.label("landf"), g.label("lande")
		g.genCond(e.Left)
		g.emit("\tje %s", falseL)
		g.genCond(e.Right)
		g.emit("\tje %s", falseL)
		g.emit("\tmovq $1, %%rax")
		g.emit("\tjmp %s", endL)
		g.emit("%s:", falseL)
		g.emit("\txorq %%rax, %%rax")
		g.emit("%s:", endL)
		return
	case "||":
		trueL, endL := g.label("lort"), g.label("lore")
		g.genCond(e.Left)
		g.emit("\tjne %s", trueL)
		g.genCond(e.Right)
		g.emit("\tjne %s", trueL)
		g.emit("\txorq %%rax, %%rax")
		g.emit("\tjmp %s", endL)
		g.emit("%s:", trueL)
		g.emit("\tmovq $1, %%rax")
		g.emit("%s:", endL)
		return
	case ".":
		g.genAddr(e.Left)
		fd := g.fieldDecl(e.Left, e.Right)
		if fd.Off != 0 {
			g.emit("\taddq $%d, %%rax", fd.Off)
		}
		if fd.Type.ArrayLen != 0 {
			return
		}
		if fd.Type.BitWidth > 0 {
			g.loadBitField(fd)
			return
		}
		g.loadPtr(fd.Type)
		return
	case "->":
		g.genExpr(e.Left)
		fd := g.fieldDecl(e.Left, e.Right)
		if fd.Off != 0 {
			g.emit("\taddq $%d, %%rax", fd.Off)
		}
		if fd.Type.ArrayLen != 0 {
			return
		}
		if fd.Type.BitWidth > 0 {
			g.loadBitField(fd)
			return
		}
		g.loadPtr(fd.Type)
		return
	}

	lt := g.resolveType(e.Left)
	rt := g.resolveType(e.Right)
	if isComplexType(lt) || isComplexType(rt) {
		g.genComplexBin(e.Op, e.Left, e.Right)
		return
	}
	lFl := lt.IsFloat && lt.Pointers == 0
	rFl := rt.IsFloat && rt.Pointers == 0
	if lFl || rFl {
		g.genFloatBin(e.Op, e.Left, e.Right, lFl, rFl)
		return
	}
	if isInt128Type(lt) || isInt128Type(rt) {
		g.genInt128Bin(e.Op, e.Left, e.Right, lt.IsUnsigned || rt.IsUnsigned)
		return
	}

	// Pointer arithmetic: ptr +/- int, int + ptr, ptr - ptr
	lPtr := lt.Pointers > 0 || lt.ArrayLen != 0
	rPtr := rt.Pointers > 0 || rt.ArrayLen != 0
	leftSlot := g.allocTemp()
	g.genExpr(e.Left)
	g.emit("\tmovq %%rax, %d(%%rbp)", leftSlot)
	g.genExpr(e.Right)
	g.emit("\tmovq %%rax, %%rcx")
	g.emit("\tmovq %d(%%rbp), %%rax", leftSlot)
	g.freeTemp()

	if e.Op == "+" && lPtr && !rPtr {
		if step := nativePointeeSize(lt); step > 1 {
			g.emit("\timulq $%d, %%rcx", step)
		}
		g.emit("\taddq %%rcx, %%rax")
		return
	}
	if e.Op == "+" && !lPtr && rPtr {
		if step := nativePointeeSize(rt); step > 1 {
			g.emit("\timulq $%d, %%rax", step)
		}
		g.emit("\taddq %%rcx, %%rax")
		return
	}
	if e.Op == "-" && lPtr && !rPtr {
		if step := nativePointeeSize(lt); step > 1 {
			g.emit("\timulq $%d, %%rcx", step)
		}
		g.emit("\tsubq %%rcx, %%rax")
		return
	}
	if e.Op == "-" && lPtr && rPtr {
		g.emit("\tsubq %%rcx, %%rax")
		if step := nativePointeeSize(lt); step > 1 {
			g.emit("\tmovq $%d, %%rcx", step)
			g.emit("\tcqto")
			g.emit("\tidivq %%rcx")
		}
		return
	}

	isPtr := lPtr || rPtr
	un := isPtr || usualArithUnsigned(lt, rt)
	is32 := !isPtr && lt.Size <= 4 && rt.Size <= 4
	if un && is32 {
		g.emit("\tmovl %%eax, %%eax")
		g.emit("\tmovl %%ecx, %%ecx")
	}
	g.emitIntBinOp(e.Op, un)
	if un && is32 {
		switch e.Op {
		case "==", "!=", "<", ">", "<=", ">=":
		default:
			g.emit("\tmovl %%eax, %%eax")
		}
	}
}

func (g *Native) genFloatBin(op string, left, right parser.Expr, lFl, rFl bool) {
	slot := g.allocTemp()
	g.genExpr(left)
	if !lFl {
		g.emit("\tcvtsi2sdq %%rax, %%xmm0")
	}
	g.emit("\tmovsd %%xmm0, %d(%%rbp)", slot)
	g.genExpr(right)
	if !rFl {
		g.emit("\tcvtsi2sdq %%rax, %%xmm0")
	}
	g.emit("\tmovsd %d(%%rbp), %%xmm1", slot)
	g.freeTemp()
	// xmm1 = left, xmm0 = right
	switch op {
	case "+":
		g.emit("\taddsd %%xmm1, %%xmm0")
	case "-":
		g.emit("\tsubsd %%xmm0, %%xmm1")
		g.emit("\tmovapd %%xmm1, %%xmm0")
	case "*":
		g.emit("\tmulsd %%xmm1, %%xmm0")
	case "/":
		g.emit("\tdivsd %%xmm0, %%xmm1")
		g.emit("\tmovapd %%xmm1, %%xmm0")
	case "==", "!=", "<", ">", "<=", ">=":
		switch op {
		case "==":
			g.emit("\tucomisd %%xmm0, %%xmm1")
			g.emit("\tsete %%al")
			g.emit("\tsetnp %%cl")
			g.emit("\tandb %%cl, %%al")
		case "!=":
			g.emit("\tucomisd %%xmm0, %%xmm1")
			g.emit("\tsetne %%al")
			g.emit("\tsetp %%cl")
			g.emit("\torb %%cl, %%al")
		case ">":
			g.emit("\tucomisd %%xmm0, %%xmm1")
			g.emit("\tseta %%al")
		case ">=":
			g.emit("\tucomisd %%xmm0, %%xmm1")
			g.emit("\tsetae %%al")
		case "<":
			g.emit("\tucomisd %%xmm1, %%xmm0")
			g.emit("\tseta %%al")
		case "<=":
			g.emit("\tucomisd %%xmm1, %%xmm0")
			g.emit("\tsetae %%al")
		}
		g.emit("\tmovzbq %%al, %%rax")
	}
}

func (g *Native) emitIntBinOp(op string, un bool) {
	// %rax = left, %rcx = right -> result in %rax
	switch op {
	case "+":
		g.emit("\taddq %%rcx, %%rax")
	case "-":
		g.emit("\tsubq %%rcx, %%rax")
	case "*":
		g.emit("\timulq %%rcx, %%rax")
	case "/":
		if un {
			g.emit("\txorq %%rdx, %%rdx")
			g.emit("\tdivq %%rcx")
		} else {
			g.emit("\tcqto")
			g.emit("\tidivq %%rcx")
		}
	case "%":
		if un {
			g.emit("\txorq %%rdx, %%rdx")
			g.emit("\tdivq %%rcx")
		} else {
			g.emit("\tcqto")
			g.emit("\tidivq %%rcx")
		}
		g.emit("\tmovq %%rdx, %%rax")
	case "==":
		g.emit("\tcmpq %%rcx, %%rax")
		g.emit("\tsete %%al")
		g.emit("\tmovzbq %%al, %%rax")
	case "!=":
		g.emit("\tcmpq %%rcx, %%rax")
		g.emit("\tsetne %%al")
		g.emit("\tmovzbq %%al, %%rax")
	case "<":
		g.emit("\tcmpq %%rcx, %%rax")
		if un {
			g.emit("\tsetb %%al")
		} else {
			g.emit("\tsetl %%al")
		}
		g.emit("\tmovzbq %%al, %%rax")
	case ">":
		g.emit("\tcmpq %%rcx, %%rax")
		if un {
			g.emit("\tseta %%al")
		} else {
			g.emit("\tsetg %%al")
		}
		g.emit("\tmovzbq %%al, %%rax")
	case "<=":
		g.emit("\tcmpq %%rcx, %%rax")
		if un {
			g.emit("\tsetbe %%al")
		} else {
			g.emit("\tsetle %%al")
		}
		g.emit("\tmovzbq %%al, %%rax")
	case ">=":
		g.emit("\tcmpq %%rcx, %%rax")
		if un {
			g.emit("\tsetae %%al")
		} else {
			g.emit("\tsetge %%al")
		}
		g.emit("\tmovzbq %%al, %%rax")
	case "&":
		g.emit("\tandq %%rcx, %%rax")
	case "|":
		g.emit("\torq %%rcx, %%rax")
	case "^":
		g.emit("\txorq %%rcx, %%rax")
	case "<<":
		g.emit("\tshlq %%cl, %%rax")
	case ">>":
		if un {
			g.emit("\tshrq %%cl, %%rax")
		} else {
			g.emit("\tsarq %%cl, %%rax")
		}
	}
}

func (g *Native) genCompoundAssign(baseOp string, left, right parser.Expr) {
	// Bit-field compound assignment (e.g. c->x3 += expr)
	if be, ok := left.(*parser.BinaryExpr); ok && (be.Op == "." || be.Op == "->") {
		fd := g.fieldDecl(be.Left, be.Right)
		if fd.Type.BitWidth > 0 {
			addrSlot := g.allocTemp()
			if be.Op == "." {
				g.genAddr(be.Left)
			} else {
				g.genExpr(be.Left)
			}
			if fd.Off != 0 {
				g.emit("\taddq $%d, %%rax", fd.Off)
			}
			g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)
			rhsSlot := g.allocTemp()
			g.genExpr(right)
			rt := g.resolveType(right)
			if rt.IsFloat && rt.Pointers == 0 {
				g.emit("\tcvttsd2siq %%xmm0, %%rax")
			}
			g.emit("\tmovq %%rax, %d(%%rbp)", rhsSlot)
			g.emit("\tmovq %d(%%rbp), %%rax", addrSlot)
			g.loadBitField(fd)
			g.emit("\tmovq %d(%%rbp), %%rcx", rhsSlot)
			g.freeTemp()
			g.emitIntBinOp(baseOp, fd.Type.IsUnsigned)
			g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
			g.freeTemp()
			g.storeBitField(fd)
			return
		}
	}

	addrSlot := g.allocTemp()
	g.genAddr(left)
	g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)

	lt := g.resolveType(left)
	rt := g.resolveType(right)
	if isInt128Type(lt) {
		g.genInt128CompoundAssign(baseOp, addrSlot, lt, right)
		return
	}
	if isComplexType(lt) {
		g.genComplexCompoundAssign(baseOp, addrSlot, lt, right)
		return
	}
	lFl := lt.IsFloat && lt.Pointers == 0
	rFl := rt.IsFloat && rt.Pointers == 0

	if lFl {
		rhsSlot := g.allocTemp()
		g.genExpr(right)
		if !rFl {
			g.emit("\tcvtsi2sdq %%rax, %%xmm0")
		}
		g.emit("\tmovsd %%xmm0, %d(%%rbp)", rhsSlot)
		g.emit("\tmovq %d(%%rbp), %%rax", addrSlot)
		g.loadPtr(lt)
		g.emit("\tmovapd %%xmm0, %%xmm1")
		g.emit("\tmovsd %d(%%rbp), %%xmm0", rhsSlot)
		g.freeTemp()
		switch baseOp {
		case "+":
			g.emit("\taddsd %%xmm1, %%xmm0")
		case "-":
			g.emit("\tsubsd %%xmm0, %%xmm1")
			g.emit("\tmovapd %%xmm1, %%xmm0")
		case "*":
			g.emit("\tmulsd %%xmm1, %%xmm0")
		case "/":
			g.emit("\tdivsd %%xmm0, %%xmm1")
			g.emit("\tmovapd %%xmm1, %%xmm0")
		}
		g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
		g.freeTemp()
		g.storePtr(lt)
		return
	}

	rhsSlot := g.allocTemp()
	g.genExpr(right)
	if rFl {
		g.emit("\tcvttsd2siq %%xmm0, %%rax")
	}
	g.emit("\tmovq %%rax, %d(%%rbp)", rhsSlot)

	g.emit("\tmovq %d(%%rbp), %%rax", addrSlot)
	g.loadPtr(lt)
	g.emit("\tmovq %d(%%rbp), %%rcx", rhsSlot)
	g.freeTemp()

	if (baseOp == "+" || baseOp == "-") && lt.Pointers > 0 {
		if step := nativePointeeSize(lt); step > 1 {
			g.emit("\timulq $%d, %%rcx", step)
		}
	}
	g.emitIntBinOp(baseOp, lt.IsUnsigned)
	if lt.IsBool && lt.Pointers == 0 {
		g.emit("\ttestq %%rax, %%rax")
		g.emit("\tsetne %%al")
		g.emit("\tmovzbq %%al, %%rax")
	}
	g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
	g.freeTemp()
	g.storePtr(lt)
}

func (g *Native) genAssign(left, right parser.Expr) {
	// Check bit-field assignment
	if be, ok := left.(*parser.BinaryExpr); ok && (be.Op == "." || be.Op == "->") {
		fd := g.fieldDecl(be.Left, be.Right)
		if fd.Type.BitWidth > 0 {
			addrSlot := g.allocTemp()
			if be.Op == "." {
				g.genAddr(be.Left)
			} else {
				g.genExpr(be.Left)
			}
			if fd.Off != 0 {
				g.emit("\taddq $%d, %%rax", fd.Off)
			}
			g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)
			g.genExpr(right)
			g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
			g.freeTemp()
			g.storeBitField(fd)
			return
		}
	}

	addrSlot := g.allocTemp()
	g.genAddr(left)
	g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)

	rt := g.resolveType(right)
	lt := g.resolveType(left)
	g.genExpr(right)
	g.convertValue(rt, lt)

	g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
	g.freeTemp()

	if (lt.Base == "struct" || lt.Base == "union") && lt.Pointers == 0 && lt.Size > 8 {
		g.genStructCopyPtrToPtr(lt.Size)
		return
	}
	g.storePtr(lt)
}

// storePtr stores %rax / %xmm0 / %rdx:%rax / %xmm0:%xmm1 to (%rcx).
func (g *Native) storePtr(ts parser.TypeSpec) {
	if isInt128Type(ts) {
		g.emit("\tmovq %%rax, 0(%%rcx)")
		g.emit("\tmovq %%rdx, 8(%%rcx)")
		return
	}
	if isComplexType(ts) {
		if ts.Base == "complex_float" {
			g.emit("\tcvtsd2ss %%xmm0, %%xmm2")
			g.emit("\tmovss %%xmm2, 0(%%rcx)")
			g.emit("\tcvtsd2ss %%xmm1, %%xmm2")
			g.emit("\tmovss %%xmm2, 4(%%rcx)")
		} else {
			g.emit("\tmovsd %%xmm0, 0(%%rcx)")
			g.emit("\tmovsd %%xmm1, 8(%%rcx)")
		}
		return
	}
	if ts.IsFloat && ts.Pointers == 0 {
		if ts.Size == 4 {
			g.emit("\tcvtsd2ss %%xmm0, %%xmm1")
			g.emit("\tmovss %%xmm1, (%%rcx)")
		} else {
			g.emit("\tmovsd %%xmm0, (%%rcx)")
		}
		return
	}
	sz := ts.Size
	if ts.Pointers > 0 && ts.ArrayLen == 0 {
		sz = 8
	}
	switch sz {
	case 1:
		g.emit("\tmovb %%al, (%%rcx)")
	case 2:
		g.emit("\tmovw %%ax, (%%rcx)")
	case 4:
		g.emit("\tmovl %%eax, (%%rcx)")
	default:
		g.emit("\tmovq %%rax, (%%rcx)")
	}
}

// loadPtr loads from (%rax) into %rax / %xmm0 / %rdx:%rax / %xmm0:%xmm1.
func (g *Native) loadPtr(ts parser.TypeSpec) {
	if isInt128Type(ts) {
		g.emit("\tmovq 8(%%rax), %%rdx")
		g.emit("\tmovq 0(%%rax), %%rax")
		return
	}
	if isComplexType(ts) {
		if ts.Base == "complex_float" {
			g.emit("\tmovss 0(%%rax), %%xmm0")
			g.emit("\tcvtss2sd %%xmm0, %%xmm0")
			g.emit("\tmovss 4(%%rax), %%xmm1")
			g.emit("\tcvtss2sd %%xmm1, %%xmm1")
		} else {
			g.emit("\tmovsd 0(%%rax), %%xmm0")
			g.emit("\tmovsd 8(%%rax), %%xmm1")
		}
		return
	}
	if ts.IsFloat && ts.Pointers == 0 {
		if ts.Size == 4 {
			g.emit("\tmovss (%%rax), %%xmm0")
			g.emit("\tcvtss2sd %%xmm0, %%xmm0")
		} else {
			g.emit("\tmovsd (%%rax), %%xmm0")
		}
		return
	}
	if (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.Size > 8 {
		// Leave pointer to struct in %rax for struct copy / nested access
		return
	}
	sz := ts.Size
	if ts.Pointers > 0 && ts.ArrayLen == 0 {
		sz = 8
	}
	switch sz {
	case 1:
		if ts.IsUnsigned {
			g.emit("\tmovzbq (%%rax), %%rax")
		} else {
			g.emit("\tmovsbq (%%rax), %%rax")
		}
	case 2:
		if ts.IsUnsigned {
			g.emit("\tmovzwq (%%rax), %%rax")
		} else {
			g.emit("\tmovswq (%%rax), %%rax")
		}
	case 4:
		if ts.IsUnsigned {
			g.emit("\tmovl (%%rax), %%eax")
		} else {
			g.emit("\tmovslq (%%rax), %%rax")
		}
	default:
		g.emit("\tmovq (%%rax), %%rax")
	}
}

func (g *Native) loadBitField(fd parser.FieldDecl) {
	unitTS := fd.Type
	unitTS.BitWidth = 0
	g.loadPtr(unitTS)
	w := fd.Type.BitWidth
	if w <= 0 || w >= 64 {
		return
	}
	if fd.Type.IsUnsigned {
		if fd.BitOff > 0 {
			g.emit("\tshrq $%d, %%rax", fd.BitOff)
		}
		mask := (int64(1) << uint(w)) - 1
		g.emit("\tmovq $%d, %%rcx", mask)
		g.emit("\tandq %%rcx, %%rax")
	} else {
		leftShift := 64 - fd.BitOff - w
		if leftShift > 0 {
			g.emit("\tshlq $%d, %%rax", leftShift)
		}
		g.emit("\tsarq $%d, %%rax", 64-w)
	}
}

// storeBitField stores value in %rax into bitfield at (%rcx).
func (g *Native) storeBitField(fd parser.FieldDecl) {
	w := fd.Type.BitWidth
	if w <= 0 || w >= 64 {
		g.storePtr(fd.Type)
		return
	}
	mask := (uint64(1) << uint(w)) - 1
	valSlot := g.allocTemp()
	// Mask new value and shift into position
	g.emit("\tmovq $%d, %%rdx", int64(mask))
	g.emit("\tandq %%rdx, %%rax")
	g.emit("\tmovq %%rax, %d(%%rbp)", valSlot)
	if fd.BitOff > 0 {
		g.emit("\tshlq $%d, %%rax", fd.BitOff)
	}
	shiftedSlot := g.allocTemp()
	g.emit("\tmovq %%rax, %d(%%rbp)", shiftedSlot)

	// Load existing storage unit from (%rcx)
	unitTS := fd.Type
	unitTS.BitWidth = 0
	g.emit("\tmovq %%rcx, %%rax")
	g.loadPtr(unitTS)
	clearMask := ^(mask << uint(fd.BitOff))
	g.emit("\tmovq $%d, %%rdx", int64(clearMask))
	g.emit("\tandq %%rdx, %%rax")
	g.emit("\tmovq %d(%%rbp), %%rdx", shiftedSlot)
	g.freeTemp()
	g.emit("\torq %%rdx, %%rax")
	g.storePtr(unitTS)
	g.emit("\tmovq %d(%%rbp), %%rax", valSlot)
	g.freeTemp()
}

func (g *Native) fieldDecl(left, right parser.Expr) parser.FieldDecl {
	id, ok := right.(*parser.IdentExpr)
	if !ok {
		return parser.FieldDecl{Type: parser.TypeSpec{Base: "int", Size: 8}}
	}
	ts := g.resolveType(left)
	for _, f := range ts.Fields {
		if f.Name == id.Name {
			return f
		}
	}
	return parser.FieldDecl{Type: parser.TypeSpec{Base: "int", Size: 8}}
}

func (g *Native) genAddr(e parser.Expr) {
	switch expr := e.(type) {
	case *parser.IdentExpr:
		if lv, ok := g.lookupLocal(expr.Name); ok {
			if lv.isVLA {
				g.emit("\tmovq %d(%%rbp), %%rax", lv.off)
			} else if lv.isStatic {
				g.emit("\tleaq %s(%%rip), %%rax", lv.sym)
			} else {
				g.emit("\tleaq %d(%%rbp), %%rax", lv.off)
			}
		} else {
			g.emit("\tleaq %s(%%rip), %%rax", expr.Name)
		}
	case *parser.CallExpr:
		g.genCall(expr)
	case *parser.CastExpr:
		g.genExpr(expr)
	case *parser.StmtExpr:
		g.genStmtExpr(expr)
	case *parser.UnaryExpr:
		if expr.Op == "*" {
			g.genExpr(expr.Operand)
		}
	case *parser.SubscriptExpr:
		g.genSubAddr(expr)
	case *parser.BinaryExpr:
		if expr.Op == "." {
			g.genAddr(expr.Left)
			if off := g.fieldDecl(expr.Left, expr.Right).Off; off != 0 {
				g.emit("\taddq $%d, %%rax", off)
			}
		} else if expr.Op == "->" {
			g.genExpr(expr.Left)
			if off := g.fieldDecl(expr.Left, expr.Right).Off; off != 0 {
				g.emit("\taddq $%d, %%rax", off)
			}
		}
	}
}

func (g *Native) elemTypeOf(arrExpr parser.Expr) parser.TypeSpec {
	ts := g.resolveType(arrExpr)
	if ts.ArrayLen != 0 {
		return ts.ArrayElemType()
	}
	if ts.Pointers > 0 {
		elem := ts
		elem.Pointers--
		if elem.Pointers > 0 {
			elem.Size = 8
		} else if elem.Base == "struct" || elem.Base == "union" {
			elem.Size = nativePointeeSize(ts)
		} else {
			elem.ComputeSize()
		}
		return elem
	}
	return parser.TypeSpec{Base: "int", Size: 8}
}

func nativePointeeSize(ts parser.TypeSpec) int {
	if ts.ArrayLen != 0 && ts.ElemSize > 0 {
		return ts.ElemSize
	}
	if ts.Pointers >= 2 {
		return 8
	}
	if ts.ElemSize > 0 {
		return ts.ElemSize
	}
	switch ts.Base {
	case "char", "bool":
		return 1
	case "short":
		return 2
	case "int", "float":
		return 4
	case "long", "double", "complex_float":
		return 8
	case "int128", "complex_double", "ldouble":
		return 16
	case "struct", "union":
		if ts.Pointers == 0 && ts.Size > 0 {
			return ts.Size
		}
		maxEnd := 0
		maxAlign := 1
		for _, f := range ts.Fields {
			if end := f.Off + nativeSizeOf(f.Type); end > maxEnd {
				maxEnd = end
			}
			a := f.Type.Size
			if a > 8 {
				a = 8
			}
			if a > maxAlign {
				maxAlign = a
			}
		}
		if maxEnd > 0 {
			if !ts.IsPacked && maxAlign > 1 {
				maxEnd = alignUp(maxEnd, maxAlign)
			}
			return maxEnd
		}
	}
	return 1
}

func (g *Native) genSubAddr(e *parser.SubscriptExpr) {
	// Arrays decay to their address in genExpr; pointers load their value in genExpr.
	baseSlot := g.allocTemp()
	g.genExpr(e.Array)
	g.emit("\tmovq %%rax, %d(%%rbp)", baseSlot)
	g.genExpr(e.Index)
	elem := g.elemTypeOf(e.Array)
	step := nativeSizeOf(elem)
	if step < 1 {
		step = 1
	}
	if step > 1 {
		g.emit("\timulq $%d, %%rax", step)
	}
	g.emit("\tmovq %d(%%rbp), %%rcx", baseSlot)
	g.freeTemp()
	g.emit("\taddq %%rcx, %%rax")
}

func (g *Native) genUn(e *parser.UnaryExpr) {
	switch e.Op {
	case "!":
		g.genCond(e.Operand)
		g.emit("\tsete %%al")
		g.emit("\tmovzbq %%al, %%rax")
	case "-":
		g.genExpr(e.Operand)
		ts := g.resolveType(e.Operand)
		if isComplexType(ts) {
			g.emit("\txorpd %%xmm2, %%xmm2")
			g.emit("\tsubsd %%xmm0, %%xmm2")
			g.emit("\tmovapd %%xmm2, %%xmm0")
			g.emit("\txorpd %%xmm2, %%xmm2")
			g.emit("\tsubsd %%xmm1, %%xmm2")
			g.emit("\tmovapd %%xmm2, %%xmm1")
		} else if isInt128Type(ts) {
			g.emit("\tnegq %%rax")
			g.emit("\tadcq $0, %%rdx")
			g.emit("\tnegq %%rdx")
		} else if ts.IsFloat && ts.Pointers == 0 {
			g.emit("\txorpd %%xmm1, %%xmm1")
			g.emit("\tsubsd %%xmm0, %%xmm1")
			g.emit("\tmovapd %%xmm1, %%xmm0")
		} else {
			g.emit("\tnegq %%rax")
		}
	case "+":
		g.genExpr(e.Operand)
	case "~":
		g.genExpr(e.Operand)
		if isInt128Type(g.resolveType(e.Operand)) {
			g.emit("\tnotq %%rax")
			g.emit("\tnotq %%rdx")
		} else {
			g.emit("\tnotq %%rax")
		}
	case "__real__":
		ts := g.resolveType(e.Operand)
		g.genExpr(e.Operand)
		if !isComplexType(ts) && !isFloatType(ts) {
			g.emit("\tcvtsi2sdq %%rax, %%xmm0")
		}
	case "__imag__":
		ts := g.resolveType(e.Operand)
		g.genExpr(e.Operand)
		if isComplexType(ts) {
			g.emit("\tmovapd %%xmm1, %%xmm0")
		} else {
			g.emit("\txorpd %%xmm0, %%xmm0")
		}
	case "&":
		g.genAddr(e.Operand)
	case "*":
		g.genExpr(e.Operand)
		pt := g.resolveType(e)
		g.loadPtr(pt)
	case "sizeof":
		if id, ok := e.Operand.(*parser.IdentExpr); ok {
			if lv, ok := g.lookupLocal(id.Name); ok && lv.isVLA {
				g.emit("\tmovq %d(%%rbp), %%rax", lv.vlaSizeOff)
				return
			}
		}
		g.emit("\tmovq $%d, %%rax", g.sizeof(e.Operand))
	case "++", "--":
		ts := g.resolveType(e.Operand)
		if ts.IsFloat && ts.Pointers == 0 {
			addrSlot := g.allocTemp()
			g.genAddr(e.Operand)
			g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)
			g.loadPtr(ts)
			oldSlot := g.allocTemp()
			g.emit("\tmovsd %%xmm0, %d(%%rbp)", oldSlot)
			oneLab := g.floatLabel(1.0)
			g.emit("\tmovsd %s(%%rip), %%xmm1", oneLab)
			if e.Op == "++" {
				g.emit("\taddsd %%xmm1, %%xmm0")
			} else {
				g.emit("\tsubsd %%xmm1, %%xmm0")
			}
			g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
			g.storePtr(ts)
			if e.IsPost {
				g.emit("\tmovsd %d(%%rbp), %%xmm0", oldSlot)
			}
			g.freeTemp()
			g.freeTemp()
			return
		}
		inc := 1
		if ts.Pointers > 0 {
			inc = nativePointeeSize(ts)
		}
		addrSlot := g.allocTemp()
		g.genAddr(e.Operand)
		g.emit("\tmovq %%rax, %d(%%rbp)", addrSlot)
		g.loadPtr(ts)
		oldSlot := g.allocTemp()
		g.emit("\tmovq %%rax, %d(%%rbp)", oldSlot)
		if e.Op == "++" {
			g.emit("\taddq $%d, %%rax", inc)
		} else {
			g.emit("\tsubq $%d, %%rax", inc)
		}
		g.emit("\tmovq %d(%%rbp), %%rcx", addrSlot)
		g.storePtr(ts)
		if e.IsPost {
			g.emit("\tmovq %d(%%rbp), %%rax", oldSlot)
		}
		g.freeTemp()
		g.freeTemp()
	}
}

func (g *Native) sizeof(e parser.Expr) int {
	ts := g.resolveType(e)
	sz := nativeSizeOf(ts)
	if sz > 0 {
		return sz
	}
	return 8
}

func (g *Native) resolveType(e parser.Expr) parser.TypeSpec {
	switch expr := e.(type) {
	case *parser.IdentExpr:
		if lv, ok := g.lookupLocal(expr.Name); ok {
			return lv.typ
		}
		if gl, ok := g.globals[expr.Name]; ok {
			return gl.typ
		}
		if ft, ok := g.funcs[expr.Name]; ok {
			ft.Pointers++
			ft.Size = 8
			return ft
		}
		return parser.TypeSpec{Base: "int", Size: 4}
	case *parser.FloatExpr:
		return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
	case *parser.ImagExpr:
		return parser.TypeSpec{Base: "complex_double", Size: 16, IsComplex: true}
	case *parser.WideStringExpr:
		if expr.CharSize == 4 {
			return parser.TypeSpec{Base: "int", IsUnsigned: true, Pointers: 1, Size: 8, ElemSize: 4}
		}
		return parser.TypeSpec{Base: "short", IsUnsigned: true, Pointers: 1, Size: 8, ElemSize: 2}
	case *parser.IntegerExpr:
		if expr.IsLong {
			return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: expr.IsUnsigned}
		}
		return parser.TypeSpec{Base: "int", Size: 4, IsUnsigned: expr.IsUnsigned}
	case *parser.NullptrExpr:
		return parser.TypeSpec{Base: "void", Pointers: 1, Size: 8}
	case *parser.StringExpr:
		return parser.TypeSpec{Base: "char", Pointers: 1, Size: 8}
	case *parser.CastExpr:
		return expr.Type
	case *parser.SubscriptExpr:
		return g.elemTypeOf(expr.Array)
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
	case *parser.BinaryExpr:
		switch expr.Op {
		case ".", "->":
			return g.fieldDecl(expr.Left, expr.Right).Type
		case "==", "!=", "<", ">", "<=", ">=", "&&", "||":
			return parser.TypeSpec{Base: "int", Size: 4}
		case "=":
			return g.resolveType(expr.Left)
		case ",":
			return g.resolveType(expr.Right)
		default:
			lt := g.resolveType(expr.Left)
			rt := g.resolveType(expr.Right)
			if isComplexType(lt) || isComplexType(rt) {
				return parser.TypeSpec{Base: "complex_double", Size: 16, IsComplex: true}
			}
			if (lt.IsFloat && lt.Pointers == 0) || (rt.IsFloat && rt.Pointers == 0) {
				return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
			}
			if isInt128Type(lt) || isInt128Type(rt) {
				return parser.TypeSpec{Base: "int128", Size: 16, IsInt128: true, IsUnsigned: lt.IsUnsigned || rt.IsUnsigned}
			}
			if lt.Pointers > 0 || lt.ArrayLen != 0 {
				return lt
			}
			if rt.Pointers > 0 || rt.ArrayLen != 0 {
				return rt
			}
			if lt.Size >= 8 || rt.Size >= 8 {
				return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: usualArithUnsigned(lt, rt)}
			}
			return parser.TypeSpec{Base: "int", Size: 4, IsUnsigned: usualArithUnsigned(lt, rt)}
		}
	case *parser.UnaryExpr:
		switch expr.Op {
		case "!":
			return parser.TypeSpec{Base: "int", Size: 4}
		case "sizeof":
			return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: true}
		case "__real__", "__imag__":
			return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
		case "*":
			return g.elemTypeOf(expr.Operand)
		case "&":
			inner := g.resolveType(expr.Operand)
			inner.Pointers++
			inner.ArrayLen = 0
			inner.Size = 8
			return inner
		default:
			return g.resolveType(expr.Operand)
		}
	case *parser.ConditionalExpr:
		tt := g.resolveType(expr.Then)
		et := g.resolveType(expr.Else)
		if (tt.IsFloat && tt.Pointers == 0) || (et.IsFloat && et.Pointers == 0) {
			return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
		}
		return tt
	case *parser.CallExpr:
		if id, ok := expr.Func.(*parser.IdentExpr); ok {
			if ts, ok := g.funcs[id.Name]; ok {
				return ts
			}
			if alias, ok := nativeBuiltinLibcAlias[id.Name]; ok {
				if ts, ok := g.funcs[alias]; ok {
					return ts
				}
				if ts, ok := nativeBuiltinLibcTypes[id.Name]; ok {
					return ts
				}
			}
		}
	}
	return parser.TypeSpec{Base: "int", Size: 4}
}

var nativeBuiltinLibcAlias = map[string]string{
	"__builtin_abort":   "abort",
	"__builtin_abs":     "abs",
	"__builtin_exit":    "exit",
	"__builtin_labs":    "labs",
	"__builtin_llabs":   "llabs",
	"__builtin_memcmp":  "memcmp",
	"__builtin_memcpy":  "memcpy",
	"__builtin_memmove": "memmove",
	"__builtin_memset":  "memset",
	"__builtin_puts":    "puts",
	"__builtin_strcat":  "strcat",
	"__builtin_strchr":  "strchr",
	"__builtin_strcmp":  "strcmp",
	"__builtin_strcpy":  "strcpy",
	"__builtin_strlen":  "strlen",
	"__builtin_strncpy": "strncpy",
}

var nativeBuiltinLibcTypes = map[string]parser.TypeSpec{
	"__builtin_abort":   {Base: "void", Size: 0},
	"__builtin_abs":     {Base: "int", Size: 4},
	"__builtin_exit":    {Base: "void", Size: 0},
	"__builtin_labs":    {Base: "long", Size: 8},
	"__builtin_llabs":   {Base: "long", Size: 8},
	"__builtin_memcmp":  {Base: "int", Size: 4},
	"__builtin_memcpy":  {Base: "void", Pointers: 1, Size: 8},
	"__builtin_memmove": {Base: "void", Pointers: 1, Size: 8},
	"__builtin_memset":  {Base: "void", Pointers: 1, Size: 8},
	"__builtin_puts":    {Base: "int", Size: 4},
	"__builtin_strcat":  {Base: "char", Pointers: 1, Size: 8},
	"__builtin_strchr":  {Base: "char", Pointers: 1, Size: 8},
	"__builtin_strcmp":  {Base: "int", Size: 4},
	"__builtin_strcpy":  {Base: "char", Pointers: 1, Size: 8},
	"__builtin_strlen":  {Base: "long", Size: 8, IsUnsigned: true},
	"__builtin_strncpy": {Base: "char", Pointers: 1, Size: 8},
}

func (g *Native) genCall(e *parser.CallExpr) {
	if id, ok := e.Func.(*parser.IdentExpr); ok {
		if g.genBuiltinCall(id.Name, e.Args) {
			return
		}
		if rt, ok := g.funcs[id.Name]; ok && needsSret(rt) {
			bufOff := g.allocAnonBytes(rt.Size)
			g.genCallWithSret(e, bufOff)
			return
		}
	}
	g.genCallImpl(e, 0, false)
}

func (g *Native) genCallWithSret(e *parser.CallExpr, dstLocalOff int) {
	g.genCallImpl(e, dstLocalOff, false)
}

func (g *Native) genCallWithSretPtr(e *parser.CallExpr, dstPtrSlot int) {
	g.genCallImpl(e, dstPtrSlot, true)
}

func (g *Native) genCallImpl(e *parser.CallExpr, sretSlot int, sretIsPtr bool) {
	hasSret := sretSlot != 0
	totalArgs := len(e.Args)
	if hasSret {
		totalArgs++
	}
	if totalArgs > g.maxCallArgs {
		g.maxCallArgs = totalArgs
	}

	// Determine whether this is an indirect call and whether callee is variadic/unprototyped.
	isIndirect := false
	isVararg := true
	var directName string
	if id, ok := e.Func.(*parser.IdentExpr); ok {
		if _, isLoc := g.lookupLocal(id.Name); isLoc {
			isIndirect = true
		} else if _, isGlob := g.globals[id.Name]; isGlob {
			isIndirect = true
		} else {
			directName = id.Name
			if alias, ok := nativeBuiltinLibcAlias[directName]; ok {
				directName = alias
			}
			if _, known := g.funcParams[directName]; known {
				isVararg = g.funcVarargs[directName]
			}
		}
	} else {
		isIndirect = true
	}

	var fnSlot int
	if isIndirect {
		fnSlot = g.allocTemp()
		g.genExpr(e.Func)
		g.emit("\tmovq %%rax, %d(%%rbp)", fnSlot)
	}

	// Evaluate every argument into its own temp slot BEFORE loading registers/stack
	// so nested calls never clobber earlier arguments.
	type evalArg struct {
		slot    int
		isFloat bool
		size    int
	}
	evalArgs := make([]evalArg, 0, totalArgs)
	if hasSret {
		sSlot := g.allocTemp()
		if sretIsPtr {
			g.emit("\tmovq %d(%%rbp), %%rax", sretSlot)
		} else {
			g.emit("\tleaq %d(%%rbp), %%rax", sretSlot)
		}
		g.emit("\tmovq %%rax, %d(%%rbp)", sSlot)
		evalArgs = append(evalArgs, evalArg{slot: sSlot, size: 8})
	}
	for i, a := range e.Args {
		targetTS, hasProto := g.paramType(e, i)
		argTS := g.resolveType(a)

		// Pass >8-byte structs by hidden pointer to a caller-allocated copy (Win64 ABI)
		effTS := argTS
		if hasProto {
			effTS = targetTS
		}
		if isStructValType(effTS) && effTS.Size > 8 {
			copyOff := g.allocAnonBytes(effTS.Size)
			g.genExpr(a)
			g.genStructCopyToRbp(copyOff, effTS.Size)
			slot := g.allocTemp()
			g.emit("\tleaq %d(%%rbp), %%rax", copyOff)
			g.emit("\tmovq %%rax, %d(%%rbp)", slot)
			evalArgs = append(evalArgs, evalArg{slot: slot, size: 8})
			continue
		}

		g.genExpr(a)
		useTS := argTS
		if hasProto {
			useTS = targetTS
			g.convertValue(argTS, targetTS)
		} else if argTS.IsFloat && argTS.Pointers == 0 {
			useTS = parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
		}

		slot := g.allocTemp()
		isFl := useTS.IsFloat && useTS.Pointers == 0
		if isFl {
			if useTS.Size == 4 {
				g.emit("\tcvtsd2ss %%xmm0, %%xmm0")
				g.emit("\tmovss %%xmm0, %d(%%rbp)", slot)
			} else {
				g.emit("\tmovsd %%xmm0, %d(%%rbp)", slot)
			}
		} else {
			g.emit("\tmovq %%rax, %d(%%rbp)", slot)
		}
		evalArgs = append(evalArgs, evalArg{slot: slot, isFloat: isFl, size: useTS.Size})
	}

	intRegs, xmm := g.abiRegs()
	xrUsed := 0
	if g.isWin64() {
		for i, ea := range evalArgs {
			if i < 4 {
				if ea.isFloat {
					if ea.size == 4 {
						g.emit("\tmovss %d(%%rbp), %s", ea.slot, xmm[i])
					} else {
						g.emit("\tmovsd %d(%%rbp), %s", ea.slot, xmm[i])
					}
					if isVararg {
						// Win64 ABI: variadic float args must also be mirrored in matching GP reg
						g.emit("\tmovq %d(%%rbp), %s", ea.slot, intRegs[i])
					}
				} else {
					g.emit("\tmovq %d(%%rbp), %s", ea.slot, intRegs[i])
				}
			} else {
				g.emit("\tmovq %d(%%rbp), %%rax", ea.slot)
				g.emit("\tmovq %%rax, %d(%%rsp)", 32+(i-4)*8)
			}
		}
	} else {
		ir, xr, stackIdx := 0, 0, 0
		for _, ea := range evalArgs {
			if ea.isFloat && xr < len(xmm) {
				if ea.size == 4 {
					g.emit("\tmovss %d(%%rbp), %s", ea.slot, xmm[xr])
				} else {
					g.emit("\tmovsd %d(%%rbp), %s", ea.slot, xmm[xr])
				}
				xr++
			} else if !ea.isFloat && ir < len(intRegs) {
				g.emit("\tmovq %d(%%rbp), %s", ea.slot, intRegs[ir])
				ir++
			} else {
				g.emit("\tmovq %d(%%rbp), %%rax", ea.slot)
				g.emit("\tmovq %%rax, %d(%%rsp)", stackIdx*8)
				stackIdx++
			}
		}
		xrUsed = xr
	}

	// Free argument temp slots
	for range evalArgs {
		g.freeTemp()
	}

	if isIndirect {
		g.emit("\tmovq %d(%%rbp), %%r10", fnSlot)
		g.freeTemp()
		if !g.isWin64() {
			g.emit("\tmovq $%d, %%rax", xrUsed)
		}
		g.emit("\tcall *%%r10")
	} else {
		if !g.isWin64() {
			g.emit("\tmovq $%d, %%rax", xrUsed)
		}
		g.emit("\tcall %s", directName)
	}

	// Widen narrow scalar return values from direct external/internal ABI calls to 64-bit:
	// - float (32-bit in %xmm0) -> double in %xmm0
	// - signed/unsigned 1/2/4-byte integers (external Win64/SysV DLLs only guarantee EAX/AX/AL) -> full %rax
	// Skip for indirect calls (gocc callees already widen in ReturnStmt, and resolveType lacks fn-ptr return type).
	if !isIndirect {
		retTS := g.resolveType(e)
		if retTS.IsFloat && retTS.Pointers == 0 && retTS.Size == 4 {
			g.emit("\tcvtss2sd %%xmm0, %%xmm0")
		} else if !retTS.IsFloat && retTS.Pointers == 0 && retTS.ArrayLen == 0 &&
			retTS.Base != "void" && !isStructValType(retTS) && !isInt128Type(retTS) && !isComplexType(retTS) {
			switch retTS.Size {
			case 1:
				if retTS.IsUnsigned || retTS.IsBool {
					g.emit("\tmovzbq %%al, %%rax")
				} else {
					g.emit("\tmovsbq %%al, %%rax")
				}
			case 2:
				if retTS.IsUnsigned {
					g.emit("\tmovzwq %%ax, %%rax")
				} else {
					g.emit("\tmovswq %%ax, %%rax")
				}
			case 4:
				if retTS.IsUnsigned {
					g.emit("\tmovl %%eax, %%eax")
				} else {
					g.emit("\tmovslq %%eax, %%rax")
				}
			}
		}
	}
}

func (g *Native) paramType(e *parser.CallExpr, i int) (parser.TypeSpec, bool) {
	if id, ok := e.Func.(*parser.IdentExpr); ok {
		name := id.Name
		if alias, ok := nativeBuiltinLibcAlias[name]; ok {
			name = alias
		}
		if ps, ok := g.funcParams[name]; ok && i < len(ps) {
			return ps[i].Type, true
		}
	}
	return parser.TypeSpec{}, false
}

func (g *Native) strLabel(s string) string {
	if g.strings == nil {
		g.strings = make(map[string]string)
	}
	if lab, ok := g.strings[s]; ok {
		return lab
	}
	g.strSeq++
	lab := fmt.Sprintf(".LC%d", g.strSeq)
	g.strings[s] = lab
	fmt.Fprintf(&g.rodata, "%s:\n", lab)
	fmt.Fprintf(&g.rodata, "\t.string %s\n", strconvQuote(s))
	return lab
}

func (g *Native) floatLabel(v float64) string {
	bits := math.Float64bits(v)
	if g.floatLabels == nil {
		g.floatLabels = make(map[uint64]string)
	}
	if lab, ok := g.floatLabels[bits]; ok {
		return lab
	}
	g.strSeq++
	lab := fmt.Sprintf(".LCF%d", g.strSeq)
	g.floatLabels[bits] = lab
	fmt.Fprintf(&g.rodata, "\t.align 8\n%s:\n", lab)
	fmt.Fprintf(&g.rodata, "\t.quad 0x%x\n", bits)
	return lab
}

func strconvQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case 0:
			b.WriteString(`\x00`)
		default:
			if c >= 0x20 && c < 0x7f {
				b.WriteByte(c)
			} else {
				fmt.Fprintf(&b, `\x%02x`, c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func alignPow2(a int) int {
	if a < 1 {
		return 1
	}
	p := 1
	for p < a && p < 16 {
		p *= 2
	}
	return p
}

func (g *Native) abiRegs() (intRegs, xmm []string) {
	if g.isWin64() {
		return []string{"%rcx", "%rdx", "%r8", "%r9"},
			[]string{"%xmm0", "%xmm1", "%xmm2", "%xmm3"}
	}
	return []string{"%rdi", "%rsi", "%rdx", "%rcx", "%r8", "%r9"},
		[]string{"%xmm0", "%xmm1", "%xmm2", "%xmm3", "%xmm4", "%xmm5", "%xmm6", "%xmm7"}
}

// fileID returns the .file number for a debug source path, assigning one on
// first use.
func (g *Native) fileID(path string) int {
	if g.fileIDs == nil {
		g.fileIDs = make(map[string]int)
	}
	if id, ok := g.fileIDs[path]; ok {
		return id
	}
	id := len(g.fileIDs) + 1
	g.fileIDs[path] = id
	return id
}

// stmtPos returns the source position of a statement, if it carries one.
func stmtPos(s parser.Stmt) parser.Pos {
	switch st := s.(type) {
	case *parser.ExprStmt:
		return st.Pos
	case *parser.IfStmt:
		return st.Pos
	case *parser.WhileStmt:
		return st.Pos
	case *parser.ForStmt:
		return st.Pos
	case *parser.ReturnStmt:
		return st.Pos
	case *parser.BreakStmt:
		return st.Pos
	case *parser.ContinueStmt:
		return st.Pos
	case *parser.DoWhileStmt:
		return st.Pos
	case *parser.SwitchStmt:
		return st.Pos
	case *parser.GotoStmt:
		return st.Pos
	case *parser.LabelStmt:
		return st.Pos
	case *parser.AsmStmt:
		return st.Pos
	}
	return parser.Pos{}
}
