package sema

import "goc/internal/parser"

// This file implements a conservative expression type resolver and the type
// checks built on top of it. The zero TypeSpec means "unknown": whenever the
// type of an expression cannot be determined, checks are skipped rather than
// risking a false positive.

// ----- type predicates -----

func isUnknownType(ts parser.TypeSpec) bool { return ts.Base == "" }

func isFloatType(ts parser.TypeSpec) bool {
	return ts.IsFloat && ts.Pointers == 0
}

// isIntegerType reports whether ts is an integer or boolean scalar type.
func isIntegerType(ts parser.TypeSpec) bool {
	return ts.Pointers == 0 && ts.ArrayLen == 0 && !ts.IsFloat && !ts.IsComplex &&
		ts.Base != "struct" && ts.Base != "union" && ts.Base != "void" && ts.Base != ""
}

func isPointerType(ts parser.TypeSpec) bool {
	return ts.Pointers > 0 || ts.ArrayLen != 0
}

// isAggregateType reports whether ts is a struct or union object (not a
// pointer to one, and not an array of them).
func isAggregateType(ts parser.TypeSpec) bool {
	return (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.ArrayLen == 0
}

// typeName formats a type for diagnostics.
func typeName(ts parser.TypeSpec) string {
	if isUnknownType(ts) {
		return "unknown"
	}
	if (ts.Base == "struct" || ts.Base == "union") && ts.Tag != "" {
		return ts.Base + " " + ts.Tag
	}
	return ts.String()
}

// ----- expression typing -----

// typeOf resolves the static type of an expression. It returns the zero
// TypeSpec when the type cannot be determined.
func (c *checker) typeOf(e parser.Expr) parser.TypeSpec {
	if e == nil {
		return parser.TypeSpec{}
	}
	switch ex := e.(type) {
	case *parser.IdentExpr:
		if s, ok := c.lookup(ex.Name); ok {
			if s.kind == symFunc {
				// A function designator decays to a function pointer; the AST
				// type model cannot represent function types, so stay unknown.
				return parser.TypeSpec{}
			}
			return s.typ
		}
		return parser.TypeSpec{}
	case *parser.IntegerExpr:
		if ex.IsLong {
			return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: ex.IsUnsigned}
		}
		return parser.TypeSpec{Base: "int", Size: 4, IsUnsigned: ex.IsUnsigned}
	case *parser.FloatExpr:
		return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
	case *parser.ImagExpr:
		return parser.TypeSpec{Base: "complex_double", Size: 16, IsComplex: true}
	case *parser.StringExpr:
		return parser.TypeSpec{Base: "char", Size: 1, Pointers: 1}
	case *parser.WideStringExpr:
		if ex.CharSize == 4 {
			return parser.TypeSpec{Base: "int", IsUnsigned: true, Pointers: 1, Size: 8, ElemSize: 4}
		}
		return parser.TypeSpec{Base: "short", IsUnsigned: true, Pointers: 1, Size: 8, ElemSize: 2}
	case *parser.NullptrExpr:
		return parser.TypeSpec{Base: "void", Pointers: 1, Size: 8}
	case *parser.BinaryExpr:
		return c.binaryType(ex)
	case *parser.UnaryExpr:
		return c.unaryType(ex)
	case *parser.CallExpr:
		if id, ok := ex.Func.(*parser.IdentExpr); ok {
			if s, found := c.lookup(id.Name); found && s.kind == symFunc {
				return s.typ
			}
		}
		return parser.TypeSpec{}
	case *parser.CastExpr:
		return ex.Type
	case *parser.SubscriptExpr:
		inner := c.typeOf(ex.Array)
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
	case *parser.ConditionalExpr:
		tt := c.typeOf(ex.Then)
		et := c.typeOf(ex.Else)
		if isUnknownType(tt) {
			return et
		}
		if isUnknownType(et) {
			return tt
		}
		if isVoidType(tt) || isVoidType(et) {
			return parser.TypeSpec{Base: "void"}
		}
		if tt.IsComplex || et.IsComplex {
			return parser.TypeSpec{Base: "complex_double", Size: 16, IsComplex: true}
		}
		if tt.IsFloat || et.IsFloat {
			return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
		}
		if isPointerType(tt) {
			return tt
		}
		if isPointerType(et) {
			return et
		}
		if tt.Size >= et.Size {
			return tt
		}
		return et
	case *parser.StmtExpr:
		if ex.Body != nil && len(ex.Body.Items) > 0 {
			last := ex.Body.Items[len(ex.Body.Items)-1]
			if es, ok := last.Stmt.(*parser.ExprStmt); ok && es.Expr != nil {
				return c.typeOf(es.Expr)
			}
		}
		return parser.TypeSpec{Base: "void"}
	case *parser.VaArgExpr:
		return ex.Type
	}
	return parser.TypeSpec{}
}

// fieldType looks up a struct/union member by name.
func fieldType(ts parser.TypeSpec, name string) (parser.TypeSpec, bool) {
	for _, f := range ts.Fields {
		if f.Name == name {
			return f.Type, true
		}
	}
	return parser.TypeSpec{}, false
}

// memberBase resolves the struct/union type a member access operates on.
func (c *checker) memberBase(ex *parser.BinaryExpr) parser.TypeSpec {
	lt := c.typeOf(ex.Left)
	if ex.Op == "->" {
		if lt.ArrayLen != 0 {
			return lt.ArrayElemType()
		}
		if lt.Pointers > 0 {
			lt.Pointers--
			if lt.Pointers == 0 && lt.Base != "struct" && lt.Base != "union" {
				lt.ComputeSize()
			}
		}
	}
	return lt
}

func (c *checker) binaryType(ex *parser.BinaryExpr) parser.TypeSpec {
	if ex.Op == "." || ex.Op == "->" {
		base := c.memberBase(ex)
		if base.Base != "struct" && base.Base != "union" {
			return parser.TypeSpec{}
		}
		if id, ok := ex.Right.(*parser.IdentExpr); ok {
			if ft, found := fieldType(base, id.Name); found {
				return ft
			}
		}
		return parser.TypeSpec{}
	}
	if ex.Op == "," {
		return c.typeOf(ex.Right)
	}
	if ex.Op == "=" || isCompoundAssign(ex.Op) {
		return c.typeOf(ex.Left)
	}
	switch ex.Op {
	case "==", "!=", "<", ">", "<=", ">=", "&&", "||":
		return parser.TypeSpec{Base: "int", Size: 4}
	}
	lt := c.typeOf(ex.Left)
	rt := c.typeOf(ex.Right)
	if isUnknownType(lt) || isUnknownType(rt) {
		return parser.TypeSpec{}
	}
	if lt.IsComplex || rt.IsComplex {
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
	if isPointerType(lt) && !isPointerType(rt) {
		return lt
	}
	if ex.Op == "+" && isPointerType(rt) && !isPointerType(lt) {
		return rt
	}
	if ex.Op == "-" && isPointerType(lt) && isPointerType(rt) {
		return parser.TypeSpec{Base: "long", Size: 8}
	}
	if lt.Size >= 8 || rt.Size >= 8 {
		return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: lt.IsUnsigned || rt.IsUnsigned}
	}
	return parser.TypeSpec{Base: "int", Size: 4, IsUnsigned: lt.IsUnsigned || rt.IsUnsigned}
}

func (c *checker) unaryType(ex *parser.UnaryExpr) parser.TypeSpec {
	switch ex.Op {
	case "*":
		inner := c.typeOf(ex.Operand)
		if inner.ArrayLen != 0 {
			inner.ArrayLen = 0
			if inner.ElemSize > 0 {
				inner.Size = inner.ElemSize
			}
			return inner
		}
		if inner.Pointers > 0 {
			inner.Pointers--
			if inner.Pointers == 0 && inner.Base != "struct" && inner.Base != "union" {
				inner.ComputeSize()
			}
		}
		return inner
	case "&":
		inner := c.typeOf(ex.Operand)
		if isUnknownType(inner) {
			return inner
		}
		inner.Pointers++
		inner.Size = 8
		return inner
	case "!":
		return parser.TypeSpec{Base: "int", Size: 4}
	case "sizeof":
		return parser.TypeSpec{Base: "long", Size: 8, IsUnsigned: true}
	case "__real__", "__imag__":
		inner := c.typeOf(ex.Operand)
		if inner.Base == "complex_float" {
			return parser.TypeSpec{Base: "float", Size: 4, IsFloat: true}
		}
		return parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
	}
	return c.typeOf(ex.Operand)
}

// ----- checks -----

// checkAssignable reports diagnostics when src cannot be assigned to dst.
// Aggregate <-> scalar mismatches, void values and assignment to void are
// errors; questionable pointer/integer conversions are warnings.
func (c *checker) checkAssignable(dst, src parser.TypeSpec, expr parser.Expr, pos parser.Pos) {
	if isUnknownType(dst) || isUnknownType(src) {
		return
	}
	if isVoidType(src) {
		c.errorf(pos, "void value not ignored as it ought to be")
		return
	}
	if isVoidType(dst) {
		c.errorf(pos, "cannot assign a value to a void object")
		return
	}
	// Unions are skipped: a scalar initializer may match one of the members.
	if dst.Base == "union" && dst.Pointers == 0 {
		return
	}
	if isAggregateType(dst) && !isAggregateType(src) {
		c.errorf(pos, "incompatible types: cannot assign '%s' to '%s'", typeName(src), typeName(dst))
		return
	}
	if isAggregateType(src) && !isAggregateType(dst) {
		c.errorf(pos, "incompatible types: cannot assign '%s' to '%s'", typeName(src), typeName(dst))
		return
	}
	// The checks below only make sense for scalar types.
	if isPointerType(dst) && !isPointerType(src) {
		if isIntegerType(src) && !isNullConstant(expr) {
			c.warnf(pos, "assignment makes pointer from integer '%s' without a cast", typeName(src))
		}
		return
	}
	if isIntegerType(dst) && isPointerType(src) {
		c.warnf(pos, "assignment makes integer '%s' from pointer '%s' without a cast", typeName(dst), typeName(src))
		return
	}
	if isPointerType(dst) && isPointerType(src) && !compatiblePointerTypes(dst, src) {
		c.warnf(pos, "incompatible pointer types '%s' and '%s'", typeName(dst), typeName(src))
	}
}

// compatiblePointerTypes reports whether two pointer types may be assigned
// without a cast. void* is compatible with everything.
func compatiblePointerTypes(a, b parser.TypeSpec) bool {
	if a.Base == "void" || b.Base == "void" {
		return true
	}
	if a.Base != b.Base {
		return false
	}
	if (a.Base == "struct" || a.Base == "union") && a.Tag != b.Tag {
		return false
	}
	return true
}

// isNullConstant reports whether e is an integer constant expression equal to
// zero (a null pointer constant).
func isNullConstant(e parser.Expr) bool {
	if e == nil {
		return false
	}
	v, ok := constInt(e)
	return ok && v == 0
}

func isCompoundAssign(op string) bool {
	switch op {
	case "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=":
		return true
	}
	return false
}

func (c *checker) checkBinary(ex *parser.BinaryExpr) {
	if ex.Op == "." || ex.Op == "->" {
		base := c.memberBase(ex)
		if !isUnknownType(base) && base.Base != "struct" && base.Base != "union" {
			c.errorf(exprPos(ex.Left), "member reference base type '%s' is not a structure or union", typeName(base))
		}
		return
	}
	if ex.Op == "," {
		return
	}
	lt := c.typeOf(ex.Left)
	rt := c.typeOf(ex.Right)
	if ex.Op == "=" {
		if !isLvalue(ex.Left) {
			c.errorf(exprPos(ex.Left), "lvalue required as left operand of assignment")
		}
		c.checkAssignable(lt, rt, ex.Right, exprPos(ex.Left))
		return
	}
	if isCompoundAssign(ex.Op) {
		if !isLvalue(ex.Left) {
			c.errorf(exprPos(ex.Left), "lvalue required as left operand of assignment")
		}
		if isAggregateType(lt) {
			c.errorf(exprPos(ex.Left), "invalid operands to binary %s (have '%s')", ex.Op, typeName(lt))
		}
		return
	}
	if isAggregateType(lt) || isAggregateType(rt) {
		c.errorf(exprPos(ex), "invalid operands to binary %s (have '%s' and '%s')", ex.Op, typeName(lt), typeName(rt))
	}
}

func (c *checker) checkUnary(ex *parser.UnaryExpr) {
	ts := c.typeOf(ex.Operand)
	if ex.Op == "++" || ex.Op == "--" {
		if !isLvalue(ex.Operand) {
			c.errorf(exprPos(ex.Operand), "lvalue required as operand of %s", ex.Op)
		}
	}
	if isUnknownType(ts) {
		return
	}
	switch ex.Op {
	case "*":
		// Dereferencing a function designator yields the function itself.
		if id, ok := ex.Operand.(*parser.IdentExpr); ok {
			if s, found := c.lookup(id.Name); found && s.kind == symFunc {
				return
			}
		}
		if !isPointerType(ts) {
			c.errorf(exprPos(ex.Operand), "invalid type argument of unary '*' (have '%s')", typeName(ts))
		}
	case "-", "+", "~", "!":
		if isAggregateType(ts) {
			c.errorf(exprPos(ex.Operand), "invalid operand type '%s' to unary %s", typeName(ts), ex.Op)
		}
	case "++", "--":
		if isAggregateType(ts) {
			c.errorf(exprPos(ex.Operand), "invalid operand type '%s' to %s", typeName(ts), ex.Op)
		}
	}
}

func (c *checker) checkSubscript(ex *parser.SubscriptExpr) {
	ts := c.typeOf(ex.Array)
	if isUnknownType(ts) {
		return
	}
	if !isPointerType(ts) {
		c.errorf(exprPos(ex.Array), "subscripted value is not an array or pointer (have '%s')", typeName(ts))
	}
}

// checkCall validates that the callee is callable and that fixed parameters
// receive compatible argument types.
func (c *checker) checkCall(ex *parser.CallExpr) {
	id, ok := ex.Func.(*parser.IdentExpr)
	if !ok {
		return
	}
	s, found := c.lookup(id.Name)
	if !found {
		return // undeclared callee already reported
	}
	if s.kind != symFunc {
		if !isPointerType(s.typ) && !isUnknownType(s.typ) {
			c.errorf(id.Pos, "called object '%s' is not a function or function pointer", id.Name)
		}
		return
	}
	for i, arg := range ex.Args {
		if i >= len(s.paramTypes) {
			break
		}
		c.checkAssignable(s.paramTypes[i], c.typeOf(arg), arg, id.Pos)
	}
}

// isLvalue reports whether e denotes an assignable object.
func isLvalue(e parser.Expr) bool {
	switch ex := e.(type) {
	case *parser.IdentExpr:
		return true
	case *parser.SubscriptExpr:
		return true
	case *parser.UnaryExpr:
		return ex.Op == "*"
	case *parser.BinaryExpr:
		return ex.Op == "." || ex.Op == "->"
	}
	return false
}

// checkScalar reports aggregate values used where a scalar is required.
func (c *checker) checkScalar(e parser.Expr) {
	if e == nil {
		return
	}
	ts := c.typeOf(e)
	if isVoidType(ts) {
		c.errorf(exprPos(e), "void value not ignored as it ought to be")
		return
	}
	if isAggregateType(ts) {
		c.errorf(exprPos(e), "used '%s' value where scalar is required", typeName(ts))
	}
}

// checkSwitchCond reports non-integer switch conditions.
func (c *checker) checkSwitchCond(e parser.Expr) {
	if e == nil {
		return
	}
	ts := c.typeOf(e)
	if isAggregateType(ts) || isFloatType(ts) || isPointerType(ts) {
		c.errorf(exprPos(e), "switch quantity is not an integer (have '%s')", typeName(ts))
	}
}

// exprPos returns the position of the first positioned node in e.
func exprPos(e parser.Expr) parser.Pos {
	switch ex := e.(type) {
	case nil:
		return parser.Pos{}
	case *parser.IdentExpr:
		return ex.Pos
	case *parser.UnaryExpr:
		return exprPos(ex.Operand)
	case *parser.BinaryExpr:
		if p := exprPos(ex.Left); p.Line != 0 {
			return p
		}
		return exprPos(ex.Right)
	case *parser.CallExpr:
		return exprPos(ex.Func)
	case *parser.CastExpr:
		return exprPos(ex.Operand)
	case *parser.SubscriptExpr:
		return exprPos(ex.Array)
	case *parser.ConditionalExpr:
		if p := exprPos(ex.Cond); p.Line != 0 {
			return p
		}
		if p := exprPos(ex.Then); p.Line != 0 {
			return p
		}
		return exprPos(ex.Else)
	case *parser.InitListExpr:
		for _, item := range ex.Items {
			if p := exprPos(item); p.Line != 0 {
				return p
			}
		}
	case *parser.VaArgExpr:
		return exprPos(ex.List)
	}
	return parser.Pos{}
}
