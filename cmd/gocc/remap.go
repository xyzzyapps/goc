package main

import (
	"goc/internal/parser"
	"goc/internal/preprocessor"
)

// remapPositions rewrites AST source positions from preprocessed line numbers
// back to original file/line coordinates, so debug info points at the real
// source instead of the expanded translation unit.
func remapPositions(decls []parser.Node, origins []preprocessor.LineOrigin, inputPath string) {
	if len(origins) == 0 {
		return
	}
	pos := func(p *parser.Pos) {
		if p == nil || p.Line <= 0 {
			return
		}
		_, line := originOf(origins, inputPath, p.Line)
		p.Line = line
	}
	fileOf := func(line int) string {
		f, _ := originOf(origins, inputPath, line)
		return f
	}

	var walkStmt func(s parser.Stmt)
	var walkExpr func(e parser.Expr)
	var walkVar func(d *parser.VarDecl)

	walkExpr = func(e parser.Expr) {
		switch ex := e.(type) {
		case nil:
		case *parser.IdentExpr:
			pos(&ex.Pos)
		case *parser.UnaryExpr:
			walkExpr(ex.Operand)
		case *parser.BinaryExpr:
			walkExpr(ex.Left)
			walkExpr(ex.Right)
		case *parser.CallExpr:
			walkExpr(ex.Func)
			for _, a := range ex.Args {
				walkExpr(a)
			}
		case *parser.CastExpr:
			walkExpr(ex.Operand)
		case *parser.SubscriptExpr:
			walkExpr(ex.Array)
			walkExpr(ex.Index)
		case *parser.ConditionalExpr:
			walkExpr(ex.Cond)
			walkExpr(ex.Then)
			walkExpr(ex.Else)
		case *parser.InitListExpr:
			for _, item := range ex.Items {
				walkExpr(item)
			}
		case *parser.StmtExpr:
			walkStmt(ex.Body)
		case *parser.GenericExpr:
			walkExpr(ex.Ctrl)
			for _, assoc := range ex.Assocs {
				walkExpr(assoc.Expr)
			}
			walkExpr(ex.Default)
		case *parser.VaArgExpr:
			walkExpr(ex.List)
		}
	}

	walkVar = func(d *parser.VarDecl) {
		if d == nil {
			return
		}
		pos(&d.Pos)
		walkExpr(d.Init)
	}

	walkStmt = func(s parser.Stmt) {
		switch st := s.(type) {
		case nil:
		case *parser.CompoundStmt:
			for _, item := range st.Items {
				if item.Decl != nil {
					walkVar(item.Decl)
				}
				if item.Stmt != nil {
					walkStmt(item.Stmt)
				}
			}
		case *parser.ExprStmt:
			pos(&st.Pos)
			walkExpr(st.Expr)
		case *parser.IfStmt:
			pos(&st.Pos)
			walkExpr(st.Cond)
			walkStmt(st.Then)
			walkStmt(st.Else)
		case *parser.WhileStmt:
			pos(&st.Pos)
			walkExpr(st.Cond)
			walkStmt(st.Body)
		case *parser.ForStmt:
			pos(&st.Pos)
			if st.Init.Decl != nil {
				walkVar(st.Init.Decl)
			}
			if st.Init.Stmt != nil {
				walkStmt(st.Init.Stmt)
			}
			walkExpr(st.Cond)
			walkExpr(st.Post)
			walkStmt(st.Body)
		case *parser.ReturnStmt:
			pos(&st.Pos)
			walkExpr(st.Expr)
		case *parser.BreakStmt:
			pos(&st.Pos)
		case *parser.ContinueStmt:
			pos(&st.Pos)
		case *parser.DoWhileStmt:
			pos(&st.Pos)
			walkStmt(st.Body)
			walkExpr(st.Cond)
		case *parser.SwitchStmt:
			pos(&st.Pos)
			walkExpr(st.Cond)
			walkStmt(st.Preamble)
			for i := range st.Cases {
				pos(&st.Cases[i].Pos)
				walkExpr(st.Cases[i].Value)
				walkStmt(st.Cases[i].Body)
			}
			walkStmt(st.Default)
		case *parser.GotoStmt:
			pos(&st.Pos)
		case *parser.LabelStmt:
			pos(&st.Pos)
			walkStmt(st.Stmt)
		case *parser.AsmStmt:
			pos(&st.Pos)
		}
	}

	for _, d := range decls {
		switch n := d.(type) {
		case *parser.FunctionDecl:
			raw := n.Pos.Line
			pos(&n.Pos)
			n.File = fileOf(raw)
			for i := range n.Params {
				pos(&n.Params[i].Pos)
			}
			if n.Body != nil {
				walkStmt(n.Body)
			}
		case *parser.GlobalDecl:
			pos(&n.Pos)
			walkExpr(n.Init)
		}
	}
}
