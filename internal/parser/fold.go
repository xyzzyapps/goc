package parser

import "math"

// FoldProgram performs compile-time constant folding across an entire AST,
// including evaluating __builtin_constant_p(expr) after folding its argument.
func FoldProgram(prog *Program) {
	if prog == nil {
		return
	}
	for _, d := range prog.Decls {
		switch n := d.(type) {
		case *GlobalDecl:
			if n.Init != nil {
				n.Init = FoldExpr(n.Init)
			}
		case *FunctionDecl:
			if n.Body != nil {
				foldStmt(n.Body)
			}
		}
	}
}

func foldStmt(s Stmt) {
	if s == nil {
		return
	}
	switch st := s.(type) {
	case *CompoundStmt:
		for i := range st.Items {
			if st.Items[i].Decl != nil {
				d := st.Items[i].Decl
				if d.Init != nil {
					d.Init = FoldExpr(d.Init)
				}
				if d.Type.ArrayLenExpr != nil {
					d.Type.ArrayLenExpr = FoldExpr(d.Type.ArrayLenExpr)
					if ie, ok := d.Type.ArrayLenExpr.(*IntegerExpr); ok && ie.Value > 0 && d.Type.ElemSize > 0 {
						d.Type.ArrayLen = int(ie.Value)
						d.Type.Size = d.Type.ElemSize * int(ie.Value)
						d.Type.ArrayLenExpr = nil
					}
				}
			}
			if st.Items[i].Stmt != nil {
				foldStmt(st.Items[i].Stmt)
			}
		}
	case *ExprStmt:
		if st.Expr != nil {
			st.Expr = FoldExpr(st.Expr)
		}
	case *IfStmt:
		st.Cond = FoldExpr(st.Cond)
		foldStmt(st.Then)
		foldStmt(st.Else)
	case *WhileStmt:
		st.Cond = FoldExpr(st.Cond)
		foldStmt(st.Body)
	case *DoWhileStmt:
		foldStmt(st.Body)
		st.Cond = FoldExpr(st.Cond)
	case *ForStmt:
		if st.Init.Decl != nil && st.Init.Decl.Init != nil {
			st.Init.Decl.Init = FoldExpr(st.Init.Decl.Init)
		}
		if st.Init.Stmt != nil {
			foldStmt(st.Init.Stmt)
		}
		if st.Cond != nil {
			st.Cond = FoldExpr(st.Cond)
		}
		if st.Post != nil {
			st.Post = FoldExpr(st.Post)
		}
		foldStmt(st.Body)
	case *ReturnStmt:
		if st.Expr != nil {
			st.Expr = FoldExpr(st.Expr)
		}
	case *SwitchStmt:
		st.Cond = FoldExpr(st.Cond)
		foldStmt(st.Preamble)
		for i := range st.Cases {
			if st.Cases[i].Value != nil {
				st.Cases[i].Value = FoldExpr(st.Cases[i].Value)
			}
			foldStmt(st.Cases[i].Body)
		}
		foldStmt(st.Default)
	case *LabelStmt:
		foldStmt(st.Stmt)
	}
}

func isCompileTimeConst(e Expr) bool {
	switch x := e.(type) {
	case *IntegerExpr, *FloatExpr, *StringExpr, *WideStringExpr, *ImagExpr, *NullptrExpr:
		return true
	case *CastExpr:
		return isCompileTimeConst(x.Operand)
	}
	return false
}

func isAssignOp(op string) bool {
	switch op {
	case "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=":
		return true
	}
	return false
}

// FoldExpr recursively folds constant subexpressions and evaluates __builtin_constant_p.
func FoldExpr(e Expr) Expr {
	if e == nil {
		return nil
	}
	switch x := e.(type) {
	case *UnaryExpr:
		switch x.Op {
		case "&", "++", "--", "sizeof":
			// Do not collapse lvalue operand
			if sub, ok := x.Operand.(*SubscriptExpr); ok {
				sub.Index = FoldExpr(sub.Index)
			}
			return x
		case "__real__", "__imag__":
			x.Operand = FoldExpr(x.Operand)
			return x
		}
		x.Operand = FoldExpr(x.Operand)
		if ie, ok := x.Operand.(*IntegerExpr); ok {
			switch x.Op {
			case "+":
				return ie
			case "-":
				v := -ie.Value
				if ie.IsUnsigned && !ie.IsLong {
					v = int64(uint32(v))
				}
				return &IntegerExpr{Value: v, IsUnsigned: ie.IsUnsigned, IsLong: ie.IsLong}
			case "~":
				v := ^ie.Value
				if ie.IsUnsigned && !ie.IsLong {
					v = int64(uint32(v))
				}
				return &IntegerExpr{Value: v, IsUnsigned: ie.IsUnsigned, IsLong: ie.IsLong}
			case "!":
				if ie.Value == 0 {
					return &IntegerExpr{Value: 1}
				}
				return &IntegerExpr{Value: 0}
			}
		}
		if fe, ok := x.Operand.(*FloatExpr); ok {
			switch x.Op {
			case "+":
				return fe
			case "-":
				return &FloatExpr{Value: -fe.Value}
			case "!":
				if fe.Value == 0 {
					return &IntegerExpr{Value: 1}
				}
				return &IntegerExpr{Value: 0}
			}
		}
		return x

	case *BinaryExpr:
		if x.Op == "." || x.Op == "->" {
			x.Left = FoldExpr(x.Left)
			return x
		}
		if isAssignOp(x.Op) {
			if sub, ok := x.Left.(*SubscriptExpr); ok {
				sub.Index = FoldExpr(sub.Index)
			}
			x.Right = FoldExpr(x.Right)
			return x
		}
		x.Left = FoldExpr(x.Left)
		// Short-circuit constant logical ops before folding right
		if x.Op == "&&" {
			if li, ok := x.Left.(*IntegerExpr); ok && li.Value == 0 {
				return &IntegerExpr{Value: 0}
			}
		}
		if x.Op == "||" {
			if li, ok := x.Left.(*IntegerExpr); ok && li.Value != 0 {
				return &IntegerExpr{Value: 1}
			}
		}
		x.Right = FoldExpr(x.Right)

		if li, lok := x.Left.(*IntegerExpr); lok {
			if ri, rok := x.Right.(*IntegerExpr); rok {
				if folded, ok := foldIntBinaryTyped(x.Op, li, ri); ok {
					return folded
				}
			}
		}
		lf, lok := constFloatVal(x.Left)
		rf, rok := constFloatVal(x.Right)
		if lok && rok {
			_, lIsF := x.Left.(*FloatExpr)
			_, rIsF := x.Right.(*FloatExpr)
			if lIsF || rIsF {
				if folded, ok := foldFloatBinary(x.Op, lf, rf); ok {
					return folded
				}
			}
		}
		return x

	case *ConditionalExpr:
		x.Cond = FoldExpr(x.Cond)
		if ie, ok := x.Cond.(*IntegerExpr); ok {
			if ie.Value != 0 {
				return FoldExpr(x.Then)
			}
			return FoldExpr(x.Else)
		}
		if fe, ok := x.Cond.(*FloatExpr); ok {
			if fe.Value != 0 {
				return FoldExpr(x.Then)
			}
			return FoldExpr(x.Else)
		}
		x.Then = FoldExpr(x.Then)
		x.Else = FoldExpr(x.Else)
		return x

	case *CastExpr:
		x.Operand = FoldExpr(x.Operand)
		if x.Type.Pointers == 0 && !x.Type.IsComplex && !x.Type.IsInt128 &&
			x.Type.Base != "struct" && x.Type.Base != "union" && x.Type.Base != "void" {
			if ie, ok := x.Operand.(*IntegerExpr); ok {
				return foldCastInt(x.Type, ie.Value)
			}
			if fe, ok := x.Operand.(*FloatExpr); ok {
				return foldCastFloat(x.Type, fe.Value)
			}
		}
		return x

	case *CallExpr:
		for i := range x.Args {
			x.Args[i] = FoldExpr(x.Args[i])
		}
		if id, ok := x.Func.(*IdentExpr); ok && id.Name == "__builtin_constant_p" {
			if len(x.Args) > 0 && isCompileTimeConst(x.Args[0]) {
				return &IntegerExpr{Value: 1}
			}
			return &IntegerExpr{Value: 0}
		}
		return x

	case *SubscriptExpr:
		x.Array = FoldExpr(x.Array)
		x.Index = FoldExpr(x.Index)
		return x

	case *InitListExpr:
		for i := range x.Items {
			x.Items[i] = FoldExpr(x.Items[i])
		}
		return x

	case *GenericExpr:
		x.Ctrl = FoldExpr(x.Ctrl)
		for i := range x.Assocs {
			x.Assocs[i].Expr = FoldExpr(x.Assocs[i].Expr)
		}
		if x.Default != nil {
			x.Default = FoldExpr(x.Default)
		}
		return x

	case *StmtExpr:
		foldStmt(x.Body)
		return x

	case *VaArgExpr:
		x.List = FoldExpr(x.List)
		return x
	}
	return e
}

func constFloatVal(e Expr) (float64, bool) {
	switch x := e.(type) {
	case *FloatExpr:
		return x.Value, true
	case *IntegerExpr:
		return float64(x.Value), true
	}
	return 0, false
}

func foldIntBinary(op string, l, r int64) (int64, bool) {
	switch op {
	case "+":
		return l + r, true
	case "-":
		return l - r, true
	case "*":
		return l * r, true
	case "/":
		if r == 0 || (l == math.MinInt64 && r == -1) {
			return 0, false
		}
		return l / r, true
	case "%":
		if r == 0 || (l == math.MinInt64 && r == -1) {
			return 0, false
		}
		return l % r, true
	case "&":
		return l & r, true
	case "|":
		return l | r, true
	case "^":
		return l ^ r, true
	case "<<":
		if r < 0 || r >= 64 {
			return 0, false
		}
		return l << uint(r), true
	case ">>":
		if r < 0 || r >= 64 {
			return 0, false
		}
		return l >> uint(r), true
	case "==":
		return boolInt(l == r), true
	case "!=":
		return boolInt(l != r), true
	case "<":
		return boolInt(l < r), true
	case "<=":
		return boolInt(l <= r), true
	case ">":
		return boolInt(l > r), true
	case ">=":
		return boolInt(l >= r), true
	case "&&":
		return boolInt(l != 0 && r != 0), true
	case "||":
		return boolInt(l != 0 || r != 0), true
	case ",":
		return r, true
	}
	return 0, false
}

func foldIntBinaryTyped(op string, li, ri *IntegerExpr) (*IntegerExpr, bool) {
	isLong := li.IsLong || ri.IsLong
	isUnsigned := li.IsUnsigned || ri.IsUnsigned
	isCmp := op == "==" || op == "!=" || op == "<" || op == "<=" || op == ">" || op == ">=" || op == "&&" || op == "||"

	if isUnsigned {
		var lu, ru uint64
		if isLong {
			lu, ru = uint64(li.Value), uint64(ri.Value)
		} else {
			lu, ru = uint64(uint32(li.Value)), uint64(uint32(ri.Value))
		}
		var out uint64
		switch op {
		case "+":
			out = lu + ru
		case "-":
			out = lu - ru
		case "*":
			out = lu * ru
		case "/":
			if ru == 0 {
				return nil, false
			}
			out = lu / ru
		case "%":
			if ru == 0 {
				return nil, false
			}
			out = lu % ru
		case "&":
			out = lu & ru
		case "|":
			out = lu | ru
		case "^":
			out = lu ^ ru
		case "<<":
			if ru >= 64 {
				return nil, false
			}
			out = lu << ru
		case ">>":
			if ru >= 64 {
				return nil, false
			}
			out = lu >> ru
		case "==":
			return &IntegerExpr{Value: boolInt(lu == ru)}, true
		case "!=":
			return &IntegerExpr{Value: boolInt(lu != ru)}, true
		case "<":
			return &IntegerExpr{Value: boolInt(lu < ru)}, true
		case "<=":
			return &IntegerExpr{Value: boolInt(lu <= ru)}, true
		case ">":
			return &IntegerExpr{Value: boolInt(lu > ru)}, true
		case ">=":
			return &IntegerExpr{Value: boolInt(lu >= ru)}, true
		case "&&":
			return &IntegerExpr{Value: boolInt(lu != 0 && ru != 0)}, true
		case "||":
			return &IntegerExpr{Value: boolInt(lu != 0 || ru != 0)}, true
		case ",":
			return ri, true
		default:
			return nil, false
		}
		if !isLong {
			out = uint64(uint32(out))
		}
		return &IntegerExpr{Value: int64(out), IsUnsigned: true, IsLong: isLong}, true
	}

	folded, ok := foldIntBinary(op, li.Value, ri.Value)
	if !ok {
		return nil, false
	}
	if isCmp {
		return &IntegerExpr{Value: folded}, true
	}
	if op == "," {
		return &IntegerExpr{Value: folded, IsUnsigned: ri.IsUnsigned, IsLong: ri.IsLong}, true
	}
	if !isLong {
		folded = int64(int32(folded))
	}
	return &IntegerExpr{Value: folded, IsUnsigned: false, IsLong: isLong}, true
}

func foldFloatBinary(op string, l, r float64) (Expr, bool) {
	switch op {
	case "+":
		return &FloatExpr{Value: l + r}, true
	case "-":
		return &FloatExpr{Value: l - r}, true
	case "*":
		return &FloatExpr{Value: l * r}, true
	case "/":
		if r == 0 {
			return nil, false
		}
		return &FloatExpr{Value: l / r}, true
	case "==":
		return &IntegerExpr{Value: boolInt(l == r)}, true
	case "!=":
		return &IntegerExpr{Value: boolInt(l != r)}, true
	case "<":
		return &IntegerExpr{Value: boolInt(l < r)}, true
	case "<=":
		return &IntegerExpr{Value: boolInt(l <= r)}, true
	case ">":
		return &IntegerExpr{Value: boolInt(l > r)}, true
	case ">=":
		return &IntegerExpr{Value: boolInt(l >= r)}, true
	}
	return nil, false
}

func foldCastInt(ts TypeSpec, v int64) Expr {
	if ts.IsBool {
		return &IntegerExpr{Value: boolInt(v != 0)}
	}
	if ts.IsFloat {
		if ts.Base == "float" {
			return &FloatExpr{Value: float64(float32(v))}
		}
		return &FloatExpr{Value: float64(v)}
	}
	switch ts.Size {
	case 1:
		if ts.IsUnsigned {
			return &IntegerExpr{Value: int64(uint8(v))}
		}
		return &IntegerExpr{Value: int64(int8(v))}
	case 2:
		if ts.IsUnsigned {
			return &IntegerExpr{Value: int64(uint16(v))}
		}
		return &IntegerExpr{Value: int64(int16(v))}
	case 4:
		if ts.IsUnsigned {
			return &IntegerExpr{Value: int64(uint32(v)), IsUnsigned: true}
		}
		return &IntegerExpr{Value: int64(int32(v))}
	default:
		return &IntegerExpr{Value: v, IsUnsigned: ts.IsUnsigned, IsLong: true}
	}
}

func foldCastFloat(ts TypeSpec, v float64) Expr {
	if ts.IsBool {
		return &IntegerExpr{Value: boolInt(v != 0)}
	}
	if ts.IsFloat {
		if ts.Base == "float" {
			return &FloatExpr{Value: float64(float32(v))}
		}
		return &FloatExpr{Value: v}
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return &CastExpr{Type: ts, Operand: &FloatExpr{Value: v}}
	}
	return foldCastInt(ts, int64(v))
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
