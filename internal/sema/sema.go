// Package sema performs semantic analysis on parsed C translation units.
//
// It resolves ordinary identifiers against their scopes and reports
// constraint violations that the parser cannot detect syntactically:
// redeclarations, undefined identifiers and labels, misplaced break /
// continue, duplicate switch labels, and invalid return statements.
//
// The checker is intentionally conservative: it only reports constructs that
// are invalid in every C dialect gocc accepts, so legacy GNU C code that
// relies on extensions still compiles.
package sema

import (
	"fmt"
	"strings"

	"goc/internal/parser"
)

// Severity classifies a diagnostic.
type Severity int

const (
	// Error marks a constraint violation that must stop compilation.
	Error Severity = iota
	// Warning marks suspicious code that is still accepted.
	Warning
)

// Diagnostic is a single semantic message tied to a source position.
type Diagnostic struct {
	Pos      parser.Pos
	Severity Severity
	Message  string
}

// String formats the diagnostic as "line:col: message".
func (d Diagnostic) String() string {
	if d.Pos.Line > 0 {
		return fmt.Sprintf("%d:%d: %s", d.Pos.Line, d.Pos.Col, d.Message)
	}
	return d.Message
}

// Check analyses prog and returns all diagnostics found.
func Check(prog *parser.Program) []Diagnostic {
	c := &checker{}
	c.pushScope()
	for _, decl := range prog.Decls {
		switch d := decl.(type) {
		case *parser.FunctionDecl:
			c.declareFunction(d)
		case *parser.GlobalDecl:
			c.declareGlobal(d)
		}
	}
	return c.diags
}

type symKind int

const (
	symVar symKind = iota
	symFunc
)

type symbol struct {
	kind       symKind
	typ        parser.TypeSpec
	params     int
	paramTypes []parser.TypeSpec
	variadic   bool
	hasBody    bool
	defined    bool // file-scope object with an initializer
}

type scope struct {
	syms map[string]symbol
}

type gotoRef struct {
	label string
	pos   parser.Pos
}

type checker struct {
	scopes      []scope
	diags       []Diagnostic
	labels      map[string]parser.Pos
	gotos       []gotoRef
	loopDepth   int
	switchDepth int
	funcRet     parser.TypeSpec
}

// ----- scope helpers -----

func (c *checker) pushScope() {
	c.scopes = append(c.scopes, scope{syms: map[string]symbol{}})
}

func (c *checker) popScope() {
	c.scopes = c.scopes[:len(c.scopes)-1]
}

func (c *checker) lookup(name string) (symbol, bool) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if s, ok := c.scopes[i].syms[name]; ok {
			return s, true
		}
	}
	return symbol{}, false
}

func (c *checker) errorf(pos parser.Pos, format string, args ...interface{}) {
	c.diags = append(c.diags, Diagnostic{
		Pos:      pos,
		Severity: Error,
		Message:  fmt.Sprintf(format, args...),
	})
}

func (c *checker) warnf(pos parser.Pos, format string, args ...interface{}) {
	c.diags = append(c.diags, Diagnostic{
		Pos:      pos,
		Severity: Warning,
		Message:  fmt.Sprintf(format, args...),
	})
}

// ----- top-level declarations -----

func (c *checker) declareFunction(f *parser.FunctionDecl) {
	if f.Name != "" {
		globals := &c.scopes[0]
		prev, ok := globals.syms[f.Name]
		switch {
		case !ok:
			globals.syms[f.Name] = symbol{
				kind:       symFunc,
				typ:        f.Type,
				params:     len(f.Params),
				paramTypes: paramTypesOf(f.Params),
				variadic:   f.IsVariadic,
				hasBody:    f.Body != nil,
			}
		case prev.kind != symFunc:
			c.errorf(f.Pos, "'%s' redeclared as different kind of symbol", f.Name)
		default:
			if prev.hasBody && f.Body != nil {
				c.errorf(f.Pos, "redefinition of '%s'", f.Name)
			}
			prev.hasBody = prev.hasBody || f.Body != nil
			if len(f.Params) > 0 {
				prev.params = len(f.Params)
				prev.paramTypes = paramTypesOf(f.Params)
				prev.variadic = f.IsVariadic
			}
			globals.syms[f.Name] = prev
		}
	}
	if f.Body != nil {
		c.enterFunction(f)
	}
}

func (c *checker) declareGlobal(g *parser.GlobalDecl) {
	if g.Name == "" {
		// Anonymous struct/union definition, possibly with an initializer.
		c.walkExpr(g.Init)
		return
	}
	globals := &c.scopes[0]
	prev, ok := globals.syms[g.Name]
	switch {
	case !ok:
		globals.syms[g.Name] = symbol{
			kind:    symVar,
			typ:     g.Type,
			defined: g.Init != nil && !g.IsExtern,
		}
	case prev.kind != symVar:
		c.errorf(g.Pos, "'%s' redeclared as different kind of symbol", g.Name)
	default:
		if prev.defined && g.Init != nil && !g.IsExtern {
			c.errorf(g.Pos, "redefinition of '%s'", g.Name)
		}
		if g.Init != nil && !g.IsExtern {
			prev.defined = true
		}
		globals.syms[g.Name] = prev
	}
	if g.Init != nil {
		c.walkExpr(g.Init)
		c.checkAssignable(g.Type, c.typeOf(g.Init), g.Init, g.Pos)
	}
}

func (c *checker) enterFunction(f *parser.FunctionDecl) {
	savedRet := c.funcRet
	savedLabels := c.labels
	savedGotos := c.gotos
	c.funcRet = f.Type
	c.labels = map[string]parser.Pos{}
	c.gotos = nil

	c.pushScope()
	cur := &c.scopes[len(c.scopes)-1]
	for i := range f.Params {
		pm := &f.Params[i]
		if pm.Name == "" {
			continue
		}
		if _, exists := cur.syms[pm.Name]; exists {
			c.errorf(pm.Pos, "redefinition of parameter '%s'", pm.Name)
			continue
		}
		cur.syms[pm.Name] = symbol{kind: symVar, typ: pm.Type}
	}
	// The outermost block shares the parameter scope, matching C compilers:
	// `int f(int x) { int x; }` is an error.
	c.walkCompound(f.Body, true)

	for _, g := range c.gotos {
		if _, ok := c.labels[g.label]; !ok {
			c.errorf(g.pos, "label '%s' used but not defined", g.label)
		}
	}

	c.popScope()
	c.funcRet = savedRet
	c.labels = savedLabels
	c.gotos = savedGotos
}

// ----- statements -----

func (c *checker) walkCompound(cs *parser.CompoundStmt, shareScope bool) {
	if cs == nil {
		return
	}
	if !shareScope {
		c.pushScope()
		defer c.popScope()
	}
	for _, item := range cs.Items {
		if item.Decl != nil {
			c.declareLocal(item.Decl)
		} else if item.Stmt != nil {
			c.walkStmt(item.Stmt)
		}
	}
}

func (c *checker) declareLocal(v *parser.VarDecl) {
	if v.Name != "" {
		cur := &c.scopes[len(c.scopes)-1]
		if _, exists := cur.syms[v.Name]; exists {
			c.errorf(v.Pos, "redeclaration of '%s'", v.Name)
		} else {
			cur.syms[v.Name] = symbol{kind: symVar, typ: v.Type}
		}
	}
	if v.Init != nil {
		c.walkExpr(v.Init)
		c.checkAssignable(v.Type, c.typeOf(v.Init), v.Init, v.Pos)
	}
}

func (c *checker) walkStmt(s parser.Stmt) {
	if s == nil {
		return
	}
	switch st := s.(type) {
	case *parser.CompoundStmt:
		c.walkCompound(st, false)
	case *parser.ExprStmt:
		c.walkExpr(st.Expr)
	case *parser.IfStmt:
		c.walkExpr(st.Cond)
		c.checkScalar(st.Cond)
		c.walkStmt(st.Then)
		c.walkStmt(st.Else)
	case *parser.WhileStmt:
		c.walkExpr(st.Cond)
		c.checkScalar(st.Cond)
		c.loopDepth++
		c.walkStmt(st.Body)
		c.loopDepth--
	case *parser.DoWhileStmt:
		c.loopDepth++
		c.walkStmt(st.Body)
		c.loopDepth--
		c.walkExpr(st.Cond)
		c.checkScalar(st.Cond)
	case *parser.ForStmt:
		c.pushScope()
		if st.Init.Decl != nil {
			c.declareLocal(st.Init.Decl)
		}
		if st.Init.Stmt != nil {
			c.walkStmt(st.Init.Stmt)
		}
		c.walkExpr(st.Cond)
		c.walkExpr(st.Post)
		c.checkScalar(st.Cond)
		c.loopDepth++
		c.walkStmt(st.Body)
		c.loopDepth--
		c.popScope()
	case *parser.SwitchStmt:
		c.walkExpr(st.Cond)
		c.checkSwitchCond(st.Cond)
		c.switchDepth++
		c.walkStmt(st.Preamble)
		seen := map[int64]parser.Pos{}
		for _, cl := range st.Cases {
			if v, ok := constInt(cl.Value); ok {
				if prev, dup := seen[v]; dup {
					c.errorf(cl.Pos, "duplicate case value %d (previous at %d:%d)", v, prev.Line, prev.Col)
				} else {
					seen[v] = cl.Pos
				}
			} else if cl.Value != nil {
				c.errorf(cl.Pos, "case label does not reduce to an integer constant")
			}
			c.walkStmt(cl.Body)
		}
		c.walkStmt(st.Default)
		c.switchDepth--
	case *parser.ReturnStmt:
		c.walkExpr(st.Expr)
		if st.Expr != nil {
			if isVoidType(c.funcRet) {
				c.errorf(st.Pos, "'return' with a value in function returning void")
			} else {
				c.checkAssignable(c.funcRet, c.typeOf(st.Expr), st.Expr, st.Pos)
			}
		} else if !isVoidType(c.funcRet) && !isUnknownType(c.funcRet) {
			c.warnf(st.Pos, "'return' with no value in function returning non-void")
		}
	case *parser.BreakStmt:
		if c.loopDepth == 0 && c.switchDepth == 0 {
			c.errorf(st.Pos, "break statement not within loop or switch")
		}
	case *parser.ContinueStmt:
		if c.loopDepth == 0 {
			c.errorf(st.Pos, "continue statement not within a loop")
		}
	case *parser.GotoStmt:
		c.gotos = append(c.gotos, gotoRef{label: st.Label, pos: st.Pos})
	case *parser.LabelStmt:
		if prev, ok := c.labels[st.Name]; ok {
			c.errorf(st.Pos, "duplicate label '%s' (previous at %d:%d)", st.Name, prev.Line, prev.Col)
		} else {
			c.labels[st.Name] = st.Pos
		}
		c.walkStmt(st.Stmt)
	case *parser.AsmStmt:
		// Inline assembly has no C-level semantics to check.
	}
}

// ----- expressions -----

func (c *checker) walkExpr(e parser.Expr) {
	if e == nil {
		return
	}
	switch ex := e.(type) {
	case *parser.IdentExpr:
		c.resolveIdent(ex)
	case *parser.UnaryExpr:
		c.walkExpr(ex.Operand)
		c.checkUnary(ex)
	case *parser.BinaryExpr:
		c.walkExpr(ex.Left)
		// The right operand of a member access is a field name, not a variable.
		if ex.Op != "." && ex.Op != "->" {
			c.walkExpr(ex.Right)
		}
		c.checkBinary(ex)
	case *parser.CallExpr:
		c.walkExpr(ex.Func)
		if id, ok := ex.Func.(*parser.IdentExpr); ok {
			c.checkCallArity(id, len(ex.Args))
		}
		for _, a := range ex.Args {
			c.walkExpr(a)
		}
		c.checkCall(ex)
	case *parser.CastExpr:
		c.walkExpr(ex.Operand)
	case *parser.SubscriptExpr:
		c.walkExpr(ex.Array)
		c.walkExpr(ex.Index)
		c.checkSubscript(ex)
	case *parser.ConditionalExpr:
		c.walkExpr(ex.Cond)
		c.walkExpr(ex.Then)
		c.walkExpr(ex.Else)
	case *parser.InitListExpr:
		for _, item := range ex.Items {
			c.walkExpr(item)
		}
	case *parser.StmtExpr:
		c.pushScope()
		c.walkCompound(ex.Body, true)
		c.popScope()
	case *parser.GenericExpr:
		c.walkExpr(ex.Ctrl)
		for _, assoc := range ex.Assocs {
			c.walkExpr(assoc.Expr)
		}
		c.walkExpr(ex.Default)
	case *parser.VaArgExpr:
		c.walkExpr(ex.List)
	}
}

func (c *checker) resolveIdent(id *parser.IdentExpr) {
	if id.Name == "" {
		return
	}
	if _, ok := c.lookup(id.Name); ok {
		return
	}
	if isCompilerBuiltin(id.Name) {
		return
	}
	c.errorf(id.Pos, "use of undeclared identifier '%s'", id.Name)
}

func (c *checker) checkCallArity(id *parser.IdentExpr, nargs int) {
	s, ok := c.lookup(id.Name)
	if !ok || s.kind != symFunc {
		return
	}
	// Zero parameters means either `()` (unspecified) or `(void)`; the AST
	// cannot distinguish them, so no arity check is possible.
	if s.params == 0 {
		return
	}
	if s.variadic {
		if nargs < s.params {
			c.errorf(id.Pos, "too few arguments to function '%s' (expected at least %d, got %d)", id.Name, s.params, nargs)
		}
		return
	}
	if nargs != s.params {
		c.errorf(id.Pos, "wrong number of arguments to function '%s' (expected %d, got %d)", id.Name, s.params, nargs)
	}
}

// ----- small helpers -----

func isVoidType(ts parser.TypeSpec) bool {
	return ts.Base == "void" && ts.Pointers == 0 && ts.ArrayLen == 0
}

func isCompilerBuiltin(name string) bool {
	// GCC/Clang builtins handled directly by codegen (atomics, bit ops, ...).
	for _, prefix := range []string{"__builtin_", "__sync_", "__atomic_", "__ATOMIC_", "__c11_atomic_"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	switch name {
	case "__func__", "__FUNCTION__", "__PRETTY_FUNCTION__":
		return true
	}
	return false
}

// constInt evaluates the subset of integer constant expressions needed for
// switch labels. It reports false when the expression is not a constant.
func constInt(e parser.Expr) (int64, bool) {
	switch ex := e.(type) {
	case *parser.IntegerExpr:
		return ex.Value, true
	case *parser.UnaryExpr:
		v, ok := constInt(ex.Operand)
		if !ok {
			return 0, false
		}
		switch ex.Op {
		case "-":
			return -v, true
		case "+":
			return v, true
		case "~":
			return ^v, true
		case "!":
			return boolToInt(v == 0), true
		}
	case *parser.BinaryExpr:
		l, ok1 := constInt(ex.Left)
		r, ok2 := constInt(ex.Right)
		if !ok1 || !ok2 {
			return 0, false
		}
		switch ex.Op {
		case "+":
			return l + r, true
		case "-":
			return l - r, true
		case "*":
			return l * r, true
		case "/":
			if r == 0 {
				return 0, false
			}
			return l / r, true
		case "%":
			if r == 0 {
				return 0, false
			}
			return l % r, true
		case "<<":
			return l << uint64(r), true
		case ">>":
			return l >> uint64(r), true
		case "&":
			return l & r, true
		case "|":
			return l | r, true
		case "^":
			return l ^ r, true
		case "==":
			return boolToInt(l == r), true
		case "!=":
			return boolToInt(l != r), true
		case "<":
			return boolToInt(l < r), true
		case "<=":
			return boolToInt(l <= r), true
		case ">":
			return boolToInt(l > r), true
		case ">=":
			return boolToInt(l >= r), true
		case "&&":
			return boolToInt(l != 0 && r != 0), true
		case "||":
			return boolToInt(l != 0 || r != 0), true
		}
	case *parser.ConditionalExpr:
		cond, ok := constInt(ex.Cond)
		if !ok {
			return 0, false
		}
		if cond != 0 {
			return constInt(ex.Then)
		}
		return constInt(ex.Else)
	case *parser.CastExpr:
		return constInt(ex.Operand)
	}
	return 0, false
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func paramTypesOf(params []parser.ParamDecl) []parser.TypeSpec {
	out := make([]parser.TypeSpec, len(params))
	for i := range params {
		out[i] = params[i].Type
	}
	return out
}
