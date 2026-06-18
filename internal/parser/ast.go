// Package parser defines the AST node types for our C subset.
package parser

import "fmt"

// Node is the interface for all AST nodes.
type Node interface {
	String() string
}

// ----- Types -----

// TypeSpec represents a C type with size tracking.
type TypeSpec struct {
	Base       string // "char", "short", "int", "long", "void", "struct", "union", "bool"
	Pointers   int    // number of * indirections
	Size       int    // 1=char/bool, 2=short, 4=int, 8=long, 0=void
	IsUnsigned bool   // true for unsigned types
	IsBool     bool   // true for bool/_Bool types
	Tag        string // struct/union tag name (may be empty)
	Fields     []FieldDecl // struct/union fields (nil for non-struct types)
	IsPacked   bool   // true for __attribute__((packed)) — no padding
	Align      int    // minimum alignment from __attribute__((aligned(N)))
	ElemSize   int    // element size when this type was declared as an array
	IsChar     bool   // true for char / signed char / unsigned char
}

// FieldDecl represents a struct/union field.
type FieldDecl struct {
	Type TypeSpec
	Name string
	Off  int // byte offset within struct/union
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
	case "void":
		t.Size = 0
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
	Type TypeSpec
	Name string
}

func (g *GlobalDecl) String() string { return fmt.Sprintf("GlobalDecl(%s %s)", g.Type, g.Name) }

// FunctionDecl represents a function definition (or extern declaration).
type FunctionDecl struct {
	Type       TypeSpec
	Name       string
	Params     []ParamDecl
	Body       *CompoundStmt // nil for extern declarations
	IsExtern   bool          // true if declared with 'extern'
	IsVariadic bool          // not used initially
	Alias      string        // non-empty for __attribute__((alias("target")))
}
func (f *FunctionDecl) String() string {
	return fmt.Sprintf("FunctionDecl(%s %s)", f.Type, f.Name)
}

// ParamDecl represents a function parameter.
type ParamDecl struct {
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
	Type  TypeSpec
	Name  string
	Init  Expr // may be nil
}

func (v *VarDecl) String() string { return fmt.Sprintf("VarDecl(%s %s)", v.Type, v.Name) }

// ExprStmt is an expression statement: expr;
type ExprStmt struct {
	Expr Expr
}

func (e *ExprStmt) String() string { return "ExprStmt" }
func (e *ExprStmt) stmtNode()      {}

// IfStmt represents if (cond) then [else else].
type IfStmt struct {
	Cond Expr
	Then Stmt
	Else Stmt // may be nil
}

func (i *IfStmt) String() string { return "IfStmt" }
func (i *IfStmt) stmtNode()      {}

// WhileStmt represents while (cond) body.
type WhileStmt struct {
	Cond Expr
	Body Stmt
}

func (w *WhileStmt) String() string { return "WhileStmt" }
func (w *WhileStmt) stmtNode()      {}

// ForStmt represents for (init; cond; post) body.
type ForStmt struct {
	Init StmtOrDecl // may have nil Stmt and nil Decl
	Cond Expr       // may be nil
	Post Expr       // may be nil
	Body Stmt
}

func (f *ForStmt) String() string { return "ForStmt" }
func (f *ForStmt) stmtNode()      {}

// ReturnStmt represents return [expr];
type ReturnStmt struct {
	Expr Expr // may be nil
}

func (r *ReturnStmt) String() string { return "ReturnStmt" }
func (r *ReturnStmt) stmtNode()      {}

// BreakStmt represents break;
type BreakStmt struct{}

func (b *BreakStmt) String() string { return "BreakStmt" }
func (b *BreakStmt) stmtNode()      {}

// ContinueStmt represents continue;
type ContinueStmt struct{}

func (c *ContinueStmt) String() string { return "ContinueStmt" }
func (c *ContinueStmt) stmtNode()      {}

// DoWhileStmt represents do { body } while (cond);
type DoWhileStmt struct {
	Body Stmt
	Cond Expr
}

func (d *DoWhileStmt) String() string { return "DoWhileStmt" }
func (d *DoWhileStmt) stmtNode()      {}

// SwitchStmt represents switch (expr) { case ... }
type SwitchStmt struct {
	Cond   Expr
	Cases  []CaseClause
	Default Stmt // may be nil
}

type CaseClause struct {
	Value Expr // nil for default
	Body  Stmt
}

func (s *SwitchStmt) String() string { return "SwitchStmt" }
func (s *SwitchStmt) stmtNode()      {}
type GotoStmt struct {
	Label string
}

func (g *GotoStmt) String() string { return fmt.Sprintf("Goto(%s)", g.Label) }
func (g *GotoStmt) stmtNode()      {}

// LabelStmt represents label: statement
type LabelStmt struct {
	Name string
	Stmt Stmt
}

func (l *LabelStmt) String() string { return fmt.Sprintf("Label(%s)", l.Name) }
func (l *LabelStmt) stmtNode()      {}

// AsmStmt represents asm("instructions");
type AsmStmt struct {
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
	Value int64
}

func (e *IntegerExpr) String() string { return fmt.Sprintf("Integer(%d)", e.Value) }
func (e *IntegerExpr) exprNode()      {}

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

// InitListExpr represents a braced initializer list: { expr, ... }
type InitListExpr struct {
	Items []Expr
}

func (e *InitListExpr) String() string { return fmt.Sprintf("InitList(%v)", e.Items) }
func (e *InitListExpr) exprNode()      {}