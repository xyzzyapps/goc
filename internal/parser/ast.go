// Package parser defines the AST node types for our C subset.
package parser

import "fmt"

// Node is the interface for all AST nodes.
type Node interface {
	String() string
}

// ----- Types -----

// Pos is a 1-based source position used for diagnostics.
type Pos struct {
	Line int
	Col  int
}

// TypeSpec represents a C type with size tracking.
type TypeSpec struct {
	Base         string      // "char", "short", "int", "long", "int128", "void", "struct", "union", "bool", "float", "double", "ldouble", "complex_float", "complex_double"
	Pointers     int         // number of * indirections
	Size         int         // 1=char/bool, 2=short, 4=int, 8=long, 16=int128/complex_double, 0=void
	IsUnsigned   bool        // true for unsigned types
	IsBool       bool        // true for bool/_Bool types
	Tag          string      // struct/union tag name (may be empty)
	Fields       []FieldDecl // struct/union fields (nil for non-struct types)
	IsPacked     bool        // true for __attribute__((packed)) — no padding
	Align        int         // minimum alignment from __attribute__((aligned(N)))
	ElemSize     int         // element size when this type was declared as an array
	IsChar       bool        // true for char / signed char / unsigned char
	IsFloat      bool        // scalar float / double / long double
	IsInt128     bool        // __int128 / unsigned __int128
	IsComplex    bool        // _Complex float / _Complex double
	ArrayLen     int         // >0 fixed array length; -1 VLA; 0 not an array
	ArrayDims    []int       // multi-dimensional fixed array dimensions (outermost first), e.g. [3, 4]
	ArrayLenExpr Expr        // runtime length expression when ArrayLen == -1 (VLA)
	BitWidth     int         // bit-field width when >0 (on field types)
}

// ArrayElemType returns the element TypeSpec obtained by subscripting an array once.
func (t TypeSpec) ArrayElemType() TypeSpec {
	elem := t
	if len(t.ArrayDims) > 1 {
		rem := t.ArrayDims[1:]
		elem.ArrayDims = rem
		elem.ArrayLen = rem[0]
		elem.ArrayLenExpr = nil
		elem.Size = t.ElemSize
		if rem[0] > 0 {
			elem.ElemSize = t.ElemSize / rem[0]
		}
		return elem
	}
	elem.ArrayDims = nil
	elem.ArrayLen = 0
	elem.ArrayLenExpr = nil
	if t.ElemSize > 0 {
		elem.Size = t.ElemSize
	} else if elem.Pointers > 0 {
		elem.Size = 8
	}
	elem.ElemSize = 0
	return elem
}

// FieldDecl represents a struct/union field.
type FieldDecl struct {
	Type   TypeSpec
	Name   string
	Off    int // byte offset within struct/union
	BitOff int // bit offset within storage unit when Type.BitWidth > 0
}
// ComputeSize sets Size and IsUnsigned defaults based on Base.
func (t *TypeSpec) ComputeSize() {
	switch t.Base {
	case "char":
		t.Size = 1
		t.IsChar = true
	case "bool":
		t.Size = 1
	case "short":
		t.Size = 2
	case "int":
		t.Size = 4
	case "long":
		t.Size = 8
	case "int128":
		t.Size = 16
		t.IsInt128 = true
	case "void":
		t.Size = 0
	case "float":
		t.Size = 4
		t.IsFloat = true
	case "double":
		t.Size = 8
		t.IsFloat = true
	case "ldouble":
		t.Size = 16
		t.IsFloat = true
	case "complex_float":
		t.Size = 8
		t.IsComplex = true
		t.IsFloat = false
	case "complex_double":
		t.Size = 16
		t.IsComplex = true
		t.IsFloat = false
	case "struct", "union":
		// Size will be computed from fields
	default:
		t.Size = 4 // default to int-sized
	}
}

func (t TypeSpec) String() string {
	if t.IsBool {
		return "bool"
	}
	prefix := ""
	if t.IsUnsigned {
		prefix = "unsigned "
	}
	s := prefix + t.Base
	for i := 0; i < t.Pointers; i++ {
		s = "*" + s
	}
	return s
}

// ----- Program -----

// Program is the root node: a list of top-level declarations.
type Program struct {
	Decls []Node
}

func (p *Program) String() string { return "Program" }

// ----- Top-Level Declarations -----

// GlobalDecl represents a global variable declaration: `int x;` or `int *x;`
type GlobalDecl struct {
	Pos      Pos
	Type     TypeSpec
	Name     string
	Init     Expr
	IsExtern bool
	IsStatic bool
	IsWeak   bool
	Align    int
}

func (g *GlobalDecl) String() string { return fmt.Sprintf("GlobalDecl(%s %s)", g.Type, g.Name) }

// FunctionDecl represents a function definition (or extern declaration).
type FunctionDecl struct {
	Pos           Pos
	File          string // source file the function was parsed from
	Type          TypeSpec
	Name          string
	Params        []ParamDecl
	Body          *CompoundStmt // nil for extern declarations
	IsExtern      bool          // true if declared with 'extern'
	IsStatic      bool          // true if declared with 'static'
	IsVariadic    bool          // true if parameter list ends with '...'
	Alias         string        // non-empty for __attribute__((alias("target")))
	IsConstructor bool          // true for __attribute__((constructor))
	IsDestructor  bool          // true for __attribute__((destructor))
	IsWeak        bool          // true for __attribute__((weak))
}
func (f *FunctionDecl) String() string {
	return fmt.Sprintf("FunctionDecl(%s %s)", f.Type, f.Name)
}

// ParamDecl represents a function parameter.
type ParamDecl struct {
	Pos  Pos
	Type TypeSpec
	Name string
}

func (p *ParamDecl) String() string { return fmt.Sprintf("Param(%s %s)", p.Type, p.Name) }

// ----- Statements -----

// Stmt is the interface for statements.
type Stmt interface {
	Node
	stmtNode()
}

// CompoundStmt is a block: { Stmt* }
type CompoundStmt struct {
	Items []StmtOrDecl
}

type StmtOrDecl struct {
	Stmt Stmt
	Decl *VarDecl // optional variable declaration
}

func (c *CompoundStmt) String() string { return "CompoundStmt" }
func (c *CompoundStmt) stmtNode()      {}

// VarDecl represents a local variable declaration: `int x;` or `int x = expr;`
type VarDecl struct {
	Pos      Pos
	Type     TypeSpec
	Name     string
	Init     Expr // may be nil
	IsStatic bool
}

func (v *VarDecl) String() string { return fmt.Sprintf("VarDecl(%s %s)", v.Type, v.Name) }

// ExprStmt is an expression statement: expr;
type ExprStmt struct {
	Pos  Pos
	Expr Expr
}

func (e *ExprStmt) String() string { return "ExprStmt" }
func (e *ExprStmt) stmtNode()      {}

// IfStmt represents if (cond) then [else else].
type IfStmt struct {
	Pos  Pos
	Cond Expr
	Then Stmt
	Else Stmt // may be nil
}

func (i *IfStmt) String() string { return "IfStmt" }
func (i *IfStmt) stmtNode()      {}

// WhileStmt represents while (cond) body.
type WhileStmt struct {
	Pos  Pos
	Cond Expr
	Body Stmt
}

func (w *WhileStmt) String() string { return "WhileStmt" }
func (w *WhileStmt) stmtNode()      {}

// ForStmt represents for (init; cond; post) body.
type ForStmt struct {
	Pos  Pos
	Init StmtOrDecl // may have nil Stmt and nil Decl
	Cond Expr       // may be nil
	Post Expr       // may be nil
	Body Stmt
}

func (f *ForStmt) String() string { return "ForStmt" }
func (f *ForStmt) stmtNode()      {}

// ReturnStmt represents return [expr];
type ReturnStmt struct {
	Pos  Pos
	Expr Expr // may be nil
}

func (r *ReturnStmt) String() string { return "ReturnStmt" }
func (r *ReturnStmt) stmtNode()      {}

// BreakStmt represents break;
type BreakStmt struct{ Pos Pos }

func (b *BreakStmt) String() string { return "BreakStmt" }
func (b *BreakStmt) stmtNode()      {}

// ContinueStmt represents continue;
type ContinueStmt struct{ Pos Pos }

func (c *ContinueStmt) String() string { return "ContinueStmt" }
func (c *ContinueStmt) stmtNode()      {}

// DoWhileStmt represents do { body } while (cond);
type DoWhileStmt struct {
	Pos  Pos
	Body Stmt
	Cond Expr
}

func (d *DoWhileStmt) String() string { return "DoWhileStmt" }
func (d *DoWhileStmt) stmtNode()      {}

// SwitchStmt represents switch (expr) { case ... }
type SwitchStmt struct {
	Pos      Pos
	Cond     Expr
	Cases    []CaseClause
	Default  Stmt // may be nil
	Preamble Stmt // declarations before the first case
}

type CaseClause struct {
	Pos   Pos
	Value Expr // nil for default
	Body  Stmt
}

func (s *SwitchStmt) String() string { return "SwitchStmt" }
func (s *SwitchStmt) stmtNode()      {}
type GotoStmt struct {
	Pos   Pos
	Label string
}

func (g *GotoStmt) String() string { return fmt.Sprintf("Goto(%s)", g.Label) }
func (g *GotoStmt) stmtNode()      {}

// LabelStmt represents label: statement
type LabelStmt struct {
	Pos  Pos
	Name string
	Stmt Stmt
}

func (l *LabelStmt) String() string { return fmt.Sprintf("Label(%s)", l.Name) }
func (l *LabelStmt) stmtNode()      {}

// AsmStmt represents asm("instructions");
type AsmStmt struct {
	Pos Pos
	Asm string // the assembly text (without quotes, escape sequences resolved)
}

func (a *AsmStmt) String() string { return fmt.Sprintf("Asm(%s)", a.Asm) }
func (a *AsmStmt) stmtNode()      {}
// ----- Expressions -----

// Expr is the interface for expressions.
type Expr interface {
	Node
	exprNode()
}

// IntegerExpr is an integer literal.
type IntegerExpr struct {
	Value      int64
	IsUnsigned bool
	IsLong     bool
}

func (e *IntegerExpr) String() string { return fmt.Sprintf("Integer(%d)", e.Value) }
func (e *IntegerExpr) exprNode()      {}

// FloatExpr is a floating-point literal.
type FloatExpr struct {
	Value float64
}

func (e *FloatExpr) String() string { return fmt.Sprintf("Float(%g)", e.Value) }
func (e *FloatExpr) exprNode()      {}

// GenericExpr is _Generic(ctrl, type: expr, ...)
type GenericExpr struct {
	Ctrl    Expr
	Assocs  []GenericAssoc
	Default Expr
}

type GenericAssoc struct {
	Type TypeSpec
	Expr Expr
}

func (e *GenericExpr) String() string { return "Generic" }
func (e *GenericExpr) exprNode()      {}

// StringExpr is a string literal: "hello"
type StringExpr struct {
	Value string // the processed string content (escape sequences resolved)
}

func (e *StringExpr) String() string { return fmt.Sprintf("String(%q)", e.Value) }
func (e *StringExpr) exprNode()      {}

// NullptrExpr represents the nullptr literal (nullptr_t type).
type NullptrExpr struct{}

func (e *NullptrExpr) String() string { return "nullptr" }
func (e *NullptrExpr) exprNode()      {}

// IdentExpr is a variable/function reference.
type IdentExpr struct {
	Pos  Pos
	Name string
}

func (e *IdentExpr) String() string { return fmt.Sprintf("Ident(%s)", e.Name) }
func (e *IdentExpr) exprNode()      {}

// UnaryExpr represents a unary operation: ! - ~ & * ++ -- sizeof
type UnaryExpr struct {
	Op      string // "!", "-", "~", "&", "*", "++", "--", "sizeof"
	Operand Expr
	IsPost  bool // true for postfix (i++), false for prefix (++i)
}
func (e *UnaryExpr) String() string { return fmt.Sprintf("Unary(%s %s)", e.Op, e.Operand) }
func (e *UnaryExpr) exprNode()      {}

// BinaryExpr represents a binary operation.
type BinaryExpr struct {
	Op    string // "+", "-", "*", "/", "%", "==", "!=", "<", ">", "<=", ">=", "=", "&&", "||", "&", "|", "^", ","
	Left  Expr
	Right Expr
}

func (e *BinaryExpr) String() string { return fmt.Sprintf("Binary(%s %s %s)", e.Op, e.Left, e.Right) }
func (e *BinaryExpr) exprNode()      {}

// CallExpr represents a function call: func(args)
type CallExpr struct {
	Func  Expr
	Args  []Expr
}

func (e *CallExpr) String() string { return fmt.Sprintf("Call(%s)", e.Func) }
func (e *CallExpr) exprNode()      {}

// CastExpr represents a type cast: (type)expr
type CastExpr struct {
	Type    TypeSpec
	Operand Expr
}

func (e *CastExpr) String() string { return fmt.Sprintf("Cast(%s, %s)", e.Type, e.Operand) }
func (e *CastExpr) exprNode()      {}

// SubscriptExpr represents array subscripting: expr[expr]
type SubscriptExpr struct {
	Array Expr
	Index Expr
}
func (e *SubscriptExpr) String() string { return fmt.Sprintf("Subscript(%s, %s)", e.Array, e.Index) }
func (e *SubscriptExpr) exprNode()      {}

// ConditionalExpr represents ternary: cond ? then : else
type ConditionalExpr struct {
	Cond Expr
	Then Expr
	Else Expr
}

func (e *ConditionalExpr) String() string { return fmt.Sprintf("Conditional(%s ? %s : %s)", e.Cond, e.Then, e.Else) }
func (e *ConditionalExpr) exprNode()      {}

// InitDesignator describes an optional .field or [index] designator on an InitListExpr item.
type InitDesignator struct {
	Field    string
	HasIndex bool
	Index    int
}

// InitListExpr represents a braced initializer list: { expr, ... }
type InitListExpr struct {
	Items       []Expr
	Designators []InitDesignator // parallel to Items (optional; zero value = positional)
}

func (e *InitListExpr) String() string { return fmt.Sprintf("InitList(%v)", e.Items) }
func (e *InitListExpr) exprNode()      {}

// StmtExpr represents a GNU statement expression: ({ stmt...; expr; })
type StmtExpr struct {
	Body *CompoundStmt
}

func (e *StmtExpr) String() string { return "StmtExpr" }
func (e *StmtExpr) exprNode()      {}

// WideStringExpr represents a UTF-16 (L"..." / u"...", CharSize=2) or UTF-32 (U"...", CharSize=4) string literal.
type WideStringExpr struct {
	Value    string
	CharSize int // 2 or 4
}

func (e *WideStringExpr) String() string { return fmt.Sprintf("WideString(%d, %q)", e.CharSize, e.Value) }
func (e *WideStringExpr) exprNode()      {}

// ImagExpr represents an imaginary floating-point literal (e.g. 2.0i).
type ImagExpr struct {
	Value float64
}

func (e *ImagExpr) String() string { return fmt.Sprintf("Imag(%gi)", e.Value) }
func (e *ImagExpr) exprNode()      {}

// VaArgExpr represents va_arg(ap, T) / __builtin_va_arg(ap, T).
type VaArgExpr struct {
	List Expr
	Type TypeSpec
}

func (e *VaArgExpr) String() string { return fmt.Sprintf("VaArg(%s, %s)", e.List, e.Type) }
func (e *VaArgExpr) exprNode()      {}
