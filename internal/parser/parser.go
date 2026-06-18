package parser

import (
	"fmt"
	"strconv"
	"strings"

	"goc/internal/lexer"
)

// Parser implements a recursive descent parser for a C subset.
type Parser struct {
	l      *lexer.Lexer
	tok    lexer.Token
	errs   []string
	types  map[string]TypeSpec // typedef aliases
	enums  map[string]int64    // enum constant values
	structs map[string]TypeSpec // named struct/union types
	enumVal int64              // current auto-increment value for enum
}

// New creates a new Parser that will read tokens from the given lexer.
func New(l *lexer.Lexer) *Parser {
	p := &Parser{l: l, types: make(map[string]TypeSpec), enums: make(map[string]int64)}
	p.advance() // prime the first token
	return p
}

// Errors returns any errors accumulated during parsing.
func (p *Parser) Errors() []string { return p.errs }

// ParseProgram parses a complete C translation unit.
func (p *Parser) ParseProgram() *Program {
	prog := &Program{}
	for p.tok.Type != lexer.EOF {
		decl := p.parseTopLevel()
		if decl != nil {
			prog.Decls = append(prog.Decls, decl)
		} else if len(p.errs) > 0 {
			// On parse failure, advance to avoid infinite loop
			p.advance()
		}
	}
	return prog
}

// ----- helpers -----

func (p *Parser) advance() {
	p.tok = p.l.Next()
	// skip error tokens
	for p.tok.Type == lexer.ERROR {
		p.errorAtToken("lexical error")
		p.tok = p.l.Next()
	}
}

func (p *Parser) expect(tt lexer.TokenType) string {
	val := p.tok.Value
	if p.tok.Type != tt {
		p.errorExpected("expected %s, got %s", lexer.TokenTypeName(tt), p.tok)
		return val
	}
	p.advance()
	return val
}

func (p *Parser) match(tt lexer.TokenType) bool {
	if p.tok.Type == tt {
		p.advance()
		return true
	}
	return false
}

// peekToken returns the next token after the current one without consuming it.
// This is useful for lookahead in cast-expression detection.
func (p *Parser) peekToken() lexer.Token {
	return p.l.PeekToken()
}
func (p *Parser) errorAtToken(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	p.errs = append(p.errs, fmt.Sprintf("%d:%d: %s", p.tok.Line, p.tok.Col, msg))
}

func (p *Parser) errorExpected(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	p.errs = append(p.errs, fmt.Sprintf("%d:%d: %s", p.tok.Line, p.tok.Col, msg))
}

// isCastStart returns true if the token can definitely start a type in a cast context.
// This is a subset of isTypeKeyword — only keywords that unambiguously start a type
// (not identifiers, which could be variable names).
func isCastStart(tt lexer.TokenType) bool {
	switch tt {
	case lexer.KW_INT, lexer.KW_VOID, lexer.KW_CHAR, lexer.KW_SHORT, lexer.KW_LONG,
		lexer.KW_UNSIGNED, lexer.KW_SIGNED, lexer.KW_BOOL, lexer.KW_CONST,
		lexer.KW_VOLATILE, lexer.KW_RESTRICT, lexer.KW_STRUCT, lexer.KW_UNION:
		return true
	}
	return false
}

// isTypedef checks if name is a known typedef alias in the parser's type map.
func isTypedef(p *Parser, name string) bool {
	if p.types != nil {
		_, ok := p.types[name]
		return ok
	}
	return false
}

// isTypeKeyword returns true if the current token can start a type specifier.
func (p *Parser) isTypeKeyword() bool {
	switch p.tok.Type {
	case lexer.KW_INT, lexer.KW_VOID, lexer.KW_CHAR, lexer.KW_SHORT, lexer.KW_LONG, lexer.KW_UNSIGNED, lexer.KW_SIGNED, lexer.KW_STRUCT, lexer.KW_UNION, lexer.KW_BOOL, lexer.KW_AUTO, lexer.KW_CONST, lexer.KW_VOLATILE, lexer.KW_RESTRICT, lexer.KW_TYPEOF, lexer.KW_TYPEOF_UNQUAL, lexer.KW_ALIGNOF, lexer.KW_ALIGNAS, lexer.KW_CONSTEXPR, lexer.KW_GENERIC, lexer.KW_BITINT, lexer.KW_NULLPTR:
		return true
	case lexer.IDENTIFIER:
		if p.types != nil {
			if _, ok := p.types[p.tok.Value]; ok {
				return true
			}
		}
	}
	return false
}

// ----- top-level -----

func (p *Parser) parseTopLevel() Node {
	if p.tok.Type == lexer.KW_TYPEDEF {
		return p.parseTypedef()
	}
	if p.tok.Type == lexer.KW_ENUM {
		p.parseEnum()
		return nil // enum declaration produces no output
	}
	// Skip function specifiers (inline, _Noreturn - no-ops)
	// Also skip __extension__ (GCC extension marker, no-op in gocc)
	for p.tok.Type == lexer.KW_INLINE || p.tok.Type == lexer.KW_NORETURN || p.tok.Type == lexer.KW_EXTENSION {
		p.advance()
	}	// Handle _Static_assert (compile-time assertion)
	if p.tok.Type == lexer.KW_STATIC_ASSERT {
		p.advance()
		p.expect(lexer.LPAREN)
		// Use parseAssignmentExpr instead of parseExpr to avoid consuming
		// the comma separator as the comma operator.
		expr := p.parseAssignmentExpr()
		// Optional message argument (comma-separated)
		var assertMsg string
		if p.match(lexer.COMMA) {
			if p.tok.Type == lexer.STRING {
				assertMsg = p.tok.Value
			}
			p.parseAssignmentExpr() // consume (discard normally, but we saved the string)
		}
		if intExpr, ok := expr.(*IntegerExpr); ok && intExpr.Value == 0 {
			if assertMsg != "" {
				p.errorExpected("static assertion failed: %s", assertMsg)
			} else {
				p.errorExpected("static assertion failed")
			}
		}
		p.expect(lexer.RPAREN)
		p.match(lexer.SEMICOLON)
		return nil
	}
	isExtern := p.match(lexer.KW_EXTERN)
	// Handle standalone struct/union type definitions
	if p.tok.Type == lexer.KW_STRUCT || p.tok.Type == lexer.KW_UNION {
		base := "struct"
		if p.tok.Type == lexer.KW_UNION {
			base = "union"
		}
		ts := p.parseStructUnion(base)
		// After struct/union definition, check for variable name or semicolon
		if p.tok.Type == lexer.IDENTIFIER {
			name := p.tok.Value
			p.advance()
			if p.tok.Type == lexer.SEMICOLON {
				p.advance()
				return &GlobalDecl{Type: ts, Name: name}
			}
		if p.tok.Type == lexer.LPAREN {
				fd := p.parseFunction(ts, name)
				if isExtern {
					fd.IsExtern = true
				}
				return fd
			}
			p.errorExpected("expected ';' or '(' after struct/union variable")
			return nil		}
		if p.tok.Type == lexer.SEMICOLON {
			p.advance()
			// Return a dummy non-nil node to prevent ParseProgram from advancing
			return &GlobalDecl{Type: ts, Name: ""}
		}
		p.errorExpected("expected identifier or ';' after struct/union")
		return nil
	}
	// We need a type specifier to start a declaration
	if p.isTypeKeyword() {
		ts := p.parseTypeSpec()
		if p.tok.Type != lexer.IDENTIFIER {
			p.errorExpected("expected identifier after type specifier")
			return nil
		}
		name := p.tok.Value
		p.advance()

		if p.tok.Type == lexer.LPAREN {
			// Function definition or declaration
			fd := p.parseFunction(ts, name)
			if isExtern {
				fd.IsExtern = true
			}
			return fd
		}
		// Global variable declaration
		if p.tok.Type == lexer.SEMICOLON {
			p.advance()
			return &GlobalDecl{Type: ts, Name: name}
		}
		p.errorExpected("expected ';' or '(' after identifier in top-level declaration")
		return nil
	}
	p.errorExpected("expected type specifier (int/void) at top level")
	return nil
}

func (p *Parser) parseTypeSpec() TypeSpec {
	ts := TypeSpec{Base: "int", Pointers: 0}

	// Check for type qualifiers (volatile, restrict, const - all no-ops)
	for p.tok.Type == lexer.KW_VOLATILE || p.tok.Type == lexer.KW_RESTRICT || p.tok.Type == lexer.KW_CONST {
		p.advance()
	}

	// Check for unsigned/signed modifier
	isUnsigned := false
	isSignedKw := false
	if p.tok.Type == lexer.KW_UNSIGNED {
		isUnsigned = true
		p.advance()
	} else if p.tok.Type == lexer.KW_SIGNED {
		isSignedKw = true
		p.advance()
	}

	// Check for base type keywords
	switch p.tok.Type {
	case lexer.KW_VOID:
		ts.Base = "void"
		p.advance()
	case lexer.KW_BOOL:
		ts.Base = "bool"
		ts.IsUnsigned = true
		ts.IsBool = true
		p.advance()
	case lexer.KW_TYPEOF, lexer.KW_TYPEOF_UNQUAL:
		p.advance()
		p.expect(lexer.LPAREN)
		if p.isTypeKeyword() {
			ts = p.parseTypeSpec()
		} else {
			ts = p.inferType(p.parseExpr(), ts)
		}
		p.expect(lexer.RPAREN)
		goto parsePointers
	case lexer.KW_CHAR:
		ts.Base = "char"
		ts.IsChar = true
		p.advance()
	case lexer.KW_SHORT:
		ts.Base = "short"
		p.advance()
		// optional 'int' after short
		if p.tok.Type == lexer.KW_INT {
			p.advance()
		}
	case lexer.KW_INT:
		ts.Base = "int"
		p.advance()
	case lexer.KW_LONG:
		ts.Base = "long"
		p.advance()
		// optional 'long' (long long) or 'int' after long
		if p.tok.Type == lexer.KW_LONG {
			p.advance()
		} else if p.tok.Type == lexer.KW_INT {
			p.advance()
		}
	case lexer.KW_STRUCT:
		ts = p.parseStructUnion("struct")
		goto parsePointers
	case lexer.KW_UNION:
		ts = p.parseStructUnion("union")
		goto parsePointers
case lexer.IDENTIFIER:
		if p.types != nil {
			if alias, ok := p.types[p.tok.Value]; ok {
				ts = alias
				isUnsigned = isUnsigned || ts.IsUnsigned
				p.advance()
				goto parsePointers
			}
		}
		// If we already consumed 'unsigned', this identifier is the
		// variable name (unsigned int is the default), not a type name.
		if isUnsigned {
			break // fall through to handle "unsigned" alone
		}
		p.errorExpected("expected type specifier")
		return ts
	default:
		if !isUnsigned {
			p.errorExpected("expected type specifier")
			return ts
		}
		// "unsigned" alone means unsigned int
	}

	if isUnsigned {
		ts.IsUnsigned = true
	}
	if isSignedKw && ts.Base == "char" {
		ts.IsUnsigned = false
		ts.IsChar = true
	}
	ts.ComputeSize()

	// Ensure void pointer types have proper size
	if ts.Base == "void" && ts.Pointers == 0 {
		ts.Size = 0
	}

parsePointers:
	// Parse pointer stars
	for p.tok.Type == lexer.OP_STAR {
		ts.Pointers++
		p.advance()
	}
	// Array brackets: type name[expr] — consume [expr] and treat as pointer
	for p.tok.Type == lexer.LBRACKET {
		elem := ts.Size
		if ts.Pointers > 0 {
			elem = 8
		}
		p.advance()
		p.parseExpr()
		p.expect(lexer.RBRACKET)
		ts.ElemSize = elem
		ts.Pointers++
		ts.Size = 8
	}
	// Pointer types are always 8 bytes on amd64
	if ts.Pointers > 0 {
		ts.Size = 8
	}
	return ts}

func (p *Parser) parseFunction(ts TypeSpec, name string) *FunctionDecl {
	p.expect(lexer.LPAREN) // (
	params := p.parseParamList()
	p.expect(lexer.RPAREN) // )
	// Parse optional __attribute__ after function declarator
	aliasTarget := p.parseGccAttributes()
	// Function declaration (prototype) ends with ;
	if p.tok.Type == lexer.SEMICOLON {
		p.advance()
		return &FunctionDecl{Type: ts, Name: name, Params: params, Body: nil, Alias: aliasTarget}
	}
	body := p.parseCompoundStmt()
	return &FunctionDecl{Type: ts, Name: name, Params: params, Body: body, Alias: aliasTarget}
}
func (p *Parser) parseParamList() []ParamDecl {
	var params []ParamDecl
	if p.tok.Type == lexer.KW_VOID {
		// void parameter means no parameters (K&R style int f(void))
		// Only if void is NOT followed by * (which would be void* pointer)
		if p.l.PeekToken().Type != lexer.OP_STAR {
			p.advance()
			return params
		}
		// void* is a pointer type, fall through to normal param parsing
	}
	if p.tok.Type == lexer.RPAREN {
		return params
	}
	for {
		// Variadic ... (must be last parameter)
		if p.tok.Type == lexer.OP_DOT {
			p.advance() // first dot
			if p.tok.Type == lexer.OP_DOT {
				p.advance() // second dot
				if p.tok.Type == lexer.OP_DOT {
					p.advance() // third dot
				}
			}
			break
		}
		if !p.isTypeKeyword() {
			p.errorExpected("expected parameter type")
			break
		}
		pts := p.parseTypeSpec()
		if p.tok.Type != lexer.IDENTIFIER {
			p.errorExpected("expected parameter name")
			break
		}
		pname := p.tok.Value
		p.advance()
		params = append(params, ParamDecl{Type: pts, Name: pname})
		if !p.match(lexer.COMMA) {
			break
		}
	}
	return params
}

// peekType returns a copy of the current token's type (syntactic peek, no lookahead).

// peekType returns a copy of the current token's type (syntactic peek, no lookahead).
// inferType deduces a TypeSpec from an expression for auto/typeof.
func (p *Parser) inferType(expr Expr, hint TypeSpec) TypeSpec {
	ts := TypeSpec{Base: "int", Size: 4, Pointers: 0}
	switch e := expr.(type) {
	case *IntegerExpr:
		ts.Base = "int"
		ts.Size = 4
	case *StringExpr:
		ts.Base = "char"
		ts.Pointers = 1
		ts.Size = 8
	case *IdentExpr:
		// If the identifier is a known variable, copy its type
		// (We can't access the parser's symbol table here easily,
		//  so default to int)
		ts.Base = "int"
		ts.Size = 4
	case *UnaryExpr:
		if e.Op == "*" {
			// Dereference — infer pointer target type
			inner := p.inferType(e.Operand, hint)
			if inner.Pointers > 0 {
				inner.Pointers--
				if inner.Pointers == 0 {
					inner.Size = 4
				}
				return inner
			}
		} else if e.Op == "&" {
			// Address-of — infer pointer to type
			inner := p.inferType(e.Operand, hint)
			inner.Pointers++
			inner.Size = 8
			return inner
		}
		ts.Base = "int"
		ts.Size = 4
		return ts
	case *BinaryExpr, *CallExpr, *ConditionalExpr:
		ts.Base = "int"
		ts.Size = 4
	}
	return ts
}

func (p *Parser) peekType() lexer.TokenType {
	return p.tok.Type
}

// ----- statements -----

func (p *Parser) parseStatement() Stmt {
	switch p.tok.Type {
	case lexer.LBRACE:
		return p.parseCompoundStmt()
	case lexer.KW_IF:
		return p.parseIfStmt()
	case lexer.KW_WHILE:
		return p.parseWhileStmt()
	case lexer.KW_FOR:
		return p.parseForStmt()
	case lexer.KW_RETURN:
		return p.parseReturnStmt()
	case lexer.KW_BREAK:
		p.advance()
		p.expect(lexer.SEMICOLON)
		return &BreakStmt{}
	case lexer.KW_CONTINUE:
		p.advance()
		p.expect(lexer.SEMICOLON)
		return &ContinueStmt{}
	case lexer.KW_DO:
		return p.parseDoWhileStmt()
	case lexer.KW_SWITCH:
		return p.parseSwitchStmt()
	case lexer.KW_GOTO:
		p.advance()
		if p.tok.Type != lexer.IDENTIFIER {
			p.errorExpected("expected label name after goto")
			return &ExprStmt{}
		}
		label := p.tok.Value
		p.advance()
		p.expect(lexer.SEMICOLON)
		return &GotoStmt{Label: label}
	case lexer.KW_ASM:
		p.advance()
		p.expect(lexer.LPAREN)
		if p.tok.Type != lexer.STRING {
			p.errorExpected("expected string literal in asm")
			return &ExprStmt{}
		}
		asmStr := p.tok.Value
		p.advance()
		p.expect(lexer.RPAREN)
		p.expect(lexer.SEMICOLON)
		return &AsmStmt{Asm: asmStr}
	case lexer.SEMICOLON:
		p.advance()
		return &ExprStmt{}
	}

	// Expression statement
	expr := p.parseExpr()
	p.expect(lexer.SEMICOLON)
	return &ExprStmt{Expr: expr}
}

// parseCompoundStmt parses { stmt* }
func (p *Parser) parseCompoundStmt() *CompoundStmt {
	p.expect(lexer.LBRACE)
	cs := &CompoundStmt{}
	for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
		// Skip __extension__ which may precede declarations or expressions
		if p.tok.Type == lexer.KW_EXTENSION {
			p.advance()
		}
		if p.tok.Type == lexer.IDENTIFIER {			// Check if next token is ':' for label statement (requires lexer lookahead)
			nextTok := p.l.PeekToken()
			if nextTok.Type == lexer.COLON {
				// This is a label: label: stmt
				labelName := p.tok.Value
				p.advance() // consume identifier
				p.expect(lexer.COLON) // consume :
				stmt := p.parseStatement()
				cs.Items = append(cs.Items, StmtOrDecl{Stmt: &LabelStmt{Name: labelName, Stmt: stmt}})
			} else {
				// Not a label, treat as expression statement
				stmt := p.parseStatement()
				cs.Items = append(cs.Items, StmtOrDecl{Stmt: stmt})
			}
		} else if p.isTypeKeyword() {
			// Variable declaration
			ts := p.parseTypeSpec()
			if p.tok.Type != lexer.IDENTIFIER {
				p.errorExpected("expected identifier")
				p.advance()
				continue
			}
			vname := p.tok.Value
			p.advance()
			// Array declaration: type name[expr] — treat as pointer
			if p.tok.Type == lexer.LBRACKET {
				elem := ts.Size
				if ts.Pointers > 0 {
					elem = 8
				}
				p.advance()
				p.parseExpr()
				p.expect(lexer.RBRACKET)
				ts.ElemSize = elem
				ts.Pointers++
				ts.Size = 8
			}
		var init Expr
			if p.match(lexer.OP_ASSIGN) {				init = p.parseInitOrExpr()
			}			// auto type deduction: if Base is empty/auto, infer from init
			if (ts.Base == "" || ts.Base == "auto") && init != nil {
				ts = p.inferType(init, ts)
			}
			p.expect(lexer.SEMICOLON)
			cs.Items = append(cs.Items, StmtOrDecl{
				Decl: &VarDecl{Type: ts, Name: vname, Init: init},
			})
		} else {
			stmt := p.parseStatement()
			cs.Items = append(cs.Items, StmtOrDecl{Stmt: stmt})
		}
	}
	p.expect(lexer.RBRACE)
	return cs
}

func (p *Parser) parseIfStmt() Stmt {
	p.expect(lexer.KW_IF)
	p.expect(lexer.LPAREN)
	cond := p.parseExpr()
	p.expect(lexer.RPAREN)
	then := p.parseStatement()
	var elseStmt Stmt
	if p.match(lexer.KW_ELSE) {
		elseStmt = p.parseStatement()
	}
	return &IfStmt{Cond: cond, Then: then, Else: elseStmt}
}

func (p *Parser) parseWhileStmt() Stmt {
	p.expect(lexer.KW_WHILE)
	p.expect(lexer.LPAREN)
	cond := p.parseExpr()
	p.expect(lexer.RPAREN)
	body := p.parseStatement()
	return &WhileStmt{Cond: cond, Body: body}
}

func (p *Parser) parseForStmt() Stmt {
	p.expect(lexer.KW_FOR)
	p.expect(lexer.LPAREN)

	// init
	var init StmtOrDecl
	if p.isTypeKeyword() {
		ts := p.parseTypeSpec()
		if p.tok.Type == lexer.IDENTIFIER {
			vname := p.tok.Value
			p.advance()
			var initExpr Expr
			if p.match(lexer.OP_ASSIGN) {
				initExpr = p.parseInitOrExpr()
			}
			init = StmtOrDecl{Decl: &VarDecl{Type: ts, Name: vname, Init: initExpr}}
		}
	} else if p.tok.Type != lexer.SEMICOLON {
		initExpr := p.parseExpr()
		init = StmtOrDecl{Stmt: &ExprStmt{Expr: initExpr}}
	}
	p.expect(lexer.SEMICOLON)

	// cond
	var cond Expr
	if p.tok.Type != lexer.SEMICOLON {
		cond = p.parseExpr()
	}
	p.expect(lexer.SEMICOLON)

	// post
	var post Expr
	if p.tok.Type != lexer.RPAREN {
		post = p.parseExpr()
	}
	p.expect(lexer.RPAREN)

	body := p.parseStatement()
	return &ForStmt{Init: init, Cond: cond, Post: post, Body: body}
}

func (p *Parser) parseReturnStmt() Stmt {
	p.expect(lexer.KW_RETURN)
	var expr Expr
	if p.tok.Type != lexer.SEMICOLON {
		expr = p.parseExpr()
	}
	p.expect(lexer.SEMICOLON)
	return &ReturnStmt{Expr: expr}
}

func (p *Parser) parseTypedef() Node {
	p.advance() // consume 'typedef'
	ts := p.parseTypeSpec()
	if p.tok.Type != lexer.IDENTIFIER {
		p.errorExpected("expected identifier after type in typedef")
		return nil
	}
	alias := p.tok.Value
	p.advance()
	p.expect(lexer.SEMICOLON)
	if p.types == nil {
		p.types = make(map[string]TypeSpec)
	}
	p.types[alias] = ts
	return nil
}

func (p *Parser) parseStructUnion(base string) TypeSpec {
	ts := TypeSpec{Base: base, Pointers: 0}
	p.advance() // consume 'struct' or 'union'

	// Parse optional __attribute__ between struct/union keyword and tag name
	// e.g. struct __attribute__((packed)) name { ... }
	if p.tok.Type == lexer.KW_ATTRIBUTE {
		p.advance()
		p.expect(lexer.LPAREN)
		p.expect(lexer.LPAREN)
		for p.tok.Type != lexer.RPAREN && p.tok.Type != lexer.EOF {
			if p.tok.Type == lexer.IDENTIFIER {
				attrName := p.tok.Value
				p.advance()
				if attrName == "packed" {
					ts.IsPacked = true
				} else if attrName == "aligned" && p.tok.Type == lexer.LPAREN {
					p.advance()
					if p.tok.Type == lexer.INTEGER {
						val, _ := strconv.ParseInt(p.tok.Value, 0, 64)
						ts.Align = int(val)
						p.advance()
					}
					p.expect(lexer.RPAREN)
				} else if p.tok.Type == lexer.LPAREN {
					depth := 1
					for depth > 0 && p.tok.Type != lexer.EOF {
						if p.tok.Type == lexer.LPAREN { depth++ }
						if p.tok.Type == lexer.RPAREN { depth-- }
						if depth > 0 { p.advance() }
					}
					if depth == 0 { p.advance() }
				}
			} else { p.advance() }
			for p.tok.Type == lexer.COMMA { p.advance() }
		}
		p.expect(lexer.RPAREN)
		p.expect(lexer.RPAREN)
	}

	// Optional tag name
	if p.tok.Type == lexer.IDENTIFIER && !p.isTypeKeyword() {
		ts.Tag = p.tok.Value
		p.advance()
		// If we already have this tag in the structs map and no body follows, return it
		if p.tok.Type != lexer.LBRACE && p.structs != nil {
			if existing, ok := p.structs[ts.Tag]; ok {
				return existing
			}
		}
	}

	// Parse field list if present
	if p.tok.Type == lexer.LBRACE {
		p.advance() // consume {
		var fields []FieldDecl
		off := 0
		for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
			if !p.isTypeKeyword() {
				p.errorExpected("expected field type in struct/union")
				break
			}
			ft := p.parseTypeSpec()
			if p.tok.Type != lexer.IDENTIFIER {
				p.errorExpected("expected field name")
				break
			}
			fname := p.tok.Value
			p.advance()
			p.expect(lexer.SEMICOLON)
		if base == "struct" {
				// Align field to its natural alignment (unless packed)
				align := ft.Size
				if ts.IsPacked {
					align = 1 // no padding
				}
				if align > 1 {
					// Pad to alignment boundary
					padding := (align - (off % align)) % align
					off += padding
				}
				fields = append(fields, FieldDecl{Type: ft, Name: fname, Off: off})
				off += ft.Size			} else {
				// union: all fields start at offset 0
				fields = append(fields, FieldDecl{Type: ft, Name: fname, Off: 0})
				if ft.Size > off {
					off = ft.Size
				}
			}
		}
		p.expect(lexer.RBRACE)
		ts.Fields = fields
		// Round up total struct size to alignment of largest field
		if base == "struct" && !ts.IsPacked && len(fields) > 0 {
			maxAlign := 1
			for _, f := range fields {
				a := f.Type.Size
				if a > maxAlign {
					maxAlign = a
				}
			}
			padding := (maxAlign - (off % maxAlign)) % maxAlign
			off += padding
		}
		ts.Size = off
		// Parse optional __attribute__((packed)), ((aligned(N))) after struct body
		if p.tok.Type == lexer.KW_ATTRIBUTE {
			p.advance()
			p.expect(lexer.LPAREN)
			p.expect(lexer.LPAREN)
			for p.tok.Type != lexer.RPAREN && p.tok.Type != lexer.EOF {
				if p.tok.Type == lexer.IDENTIFIER {
					attrName := p.tok.Value
					p.advance()
					if attrName == "packed" {
						ts.IsPacked = true
						// Recompute offsets without padding
						packedOff := 0
						for fi := range fields {
							fields[fi].Off = packedOff
							packedOff += fields[fi].Type.Size
						}
						off = packedOff
						ts.Size = off
					} else if attrName == "aligned" && p.tok.Type == lexer.LPAREN {
						p.advance()
						if p.tok.Type == lexer.INTEGER {
							val, _ := strconv.ParseInt(p.tok.Value, 0, 64)
							ts.Align = int(val)
							p.advance()
						}
						p.expect(lexer.RPAREN)
					} else if p.tok.Type == lexer.LPAREN {
						// Skip arguments of other attributes
						depth := 1
						for depth > 0 && p.tok.Type != lexer.EOF {
							if p.tok.Type == lexer.LPAREN { depth++ }
							if p.tok.Type == lexer.RPAREN { depth-- }
							if depth > 0 { p.advance() }
						}
						if depth == 0 { p.advance() }
					}
				} else {
					p.advance()
				}
				for p.tok.Type == lexer.COMMA { p.advance() }
			}
			p.expect(lexer.RPAREN) // close inner paren
			p.expect(lexer.RPAREN) // close outer paren
		}
		// Store in structs map if named
		if ts.Tag != "" {
			if p.structs == nil {
				p.structs = make(map[string]TypeSpec)
			}
			p.structs[ts.Tag] = ts
		}
	} else if ts.Tag != "" && p.structs != nil {
		// Tag name without body — look up existing definition
		if existing, ok := p.structs[ts.Tag]; ok {
			return existing
		}
		p.errorExpected("unknown struct/union tag '%s'", ts.Tag)
	}
	return ts
}
func (p *Parser) parseEnum() {
	p.advance() // consume 'enum'
	// optional enum name (skip it)
	if p.tok.Type == lexer.IDENTIFIER && p.peekType() != lexer.LBRACE {
		p.advance()
	}
	if p.tok.Type == lexer.LBRACE {
		p.advance() // consume {
		p.enumVal = 0
		for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
			if p.tok.Type != lexer.IDENTIFIER {
				p.errorExpected("expected identifier in enum")
				break
			}
			name := p.tok.Value
			p.advance()
			if p.match(lexer.OP_ASSIGN) {
				val, err := strconv.ParseInt(p.tok.Value, 0, 64)
				if err == nil {
					p.enumVal = val
				}
				p.advance()
			}
			if p.enums == nil {
				p.enums = make(map[string]int64)
			}
			p.enums[name] = p.enumVal
			p.enumVal++
			if !p.match(lexer.COMMA) {
				break
			}
		}
		p.expect(lexer.RBRACE)
	}
	p.match(lexer.SEMICOLON) // optional semicolon
}

func (p *Parser) parseSwitchStmt() Stmt {
	p.expect(lexer.KW_SWITCH)
	p.expect(lexer.LPAREN)
	cond := p.parseExpr()
	p.expect(lexer.RPAREN)
	p.expect(lexer.LBRACE)
	var cases []CaseClause
	var defaultStmt Stmt
	for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
		if p.tok.Type == lexer.KW_CASE {
			p.advance()
			val := p.parseExpr()
			p.expect(lexer.COLON)
			body := p.parseSwitchBody()
			cases = append(cases, CaseClause{Value: val, Body: body})
		} else if p.tok.Type == lexer.KW_DEFAULT {
			p.advance()
			p.expect(lexer.COLON)
			defaultStmt = p.parseSwitchBody()
		} else {
			p.errorExpected("expected case or default in switch")
			break
		}
	}
	p.expect(lexer.RBRACE)
	return &SwitchStmt{Cond: cond, Cases: cases, Default: defaultStmt}
}

// parseSwitchBody parses statements until case, default, or end of switch.
func (p *Parser) parseSwitchBody() Stmt {
	cs := &CompoundStmt{}
	for p.tok.Type != lexer.KW_CASE && p.tok.Type != lexer.KW_DEFAULT && p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
		if p.isTypeKeyword() {
			ts := p.parseTypeSpec()
			if p.tok.Type == lexer.IDENTIFIER {
				vname := p.tok.Value; p.advance()
				var init Expr
				if p.match(lexer.OP_ASSIGN) { init = p.parseInitOrExpr() }
				p.expect(lexer.SEMICOLON)
				cs.Items = append(cs.Items, StmtOrDecl{Decl: &VarDecl{Type: ts, Name: vname, Init: init}})
			}
		} else {
			cs.Items = append(cs.Items, StmtOrDecl{Stmt: p.parseStatement()})
		}
	}
	return cs
}
func (p *Parser) parseDoWhileStmt() Stmt {
	p.expect(lexer.KW_DO)
	body := p.parseStatement()
	p.expect(lexer.KW_WHILE)
	p.expect(lexer.LPAREN)
	cond := p.parseExpr()
	p.expect(lexer.RPAREN)
	p.expect(lexer.SEMICOLON)
	return &DoWhileStmt{Body: body, Cond: cond}
}

// ----- expression parsing -----

// parseExpr parses the comma operator (lowest precedence).
func (p *Parser) parseExpr() Expr {
	return p.parseCommaExpr()
}

func (p *Parser) parseCommaExpr() Expr {
	left := p.parseAssignmentExpr()
	for p.match(lexer.COMMA) {
		right := p.parseAssignmentExpr()
		left = &BinaryExpr{Op: ",", Left: left, Right: right}
	}
	return left
}

// Compound assignment operator → operator map
var compoundOps = map[lexer.TokenType]string{
	lexer.OP_ADD_ASSIGN: "+",
	lexer.OP_SUB_ASSIGN: "-",
	lexer.OP_MUL_ASSIGN: "*",
	lexer.OP_DIV_ASSIGN: "/",
	lexer.OP_MOD_ASSIGN: "%",
	lexer.OP_AND_ASSIGN: "&",
	lexer.OP_OR_ASSIGN:  "|",
	lexer.OP_XOR_ASSIGN: "^",
	lexer.OP_SHL_ASSIGN: "<<",
	lexer.OP_SHR_ASSIGN: ">>",
}

// parseGccAttributes consumes optional __attribute__((...)) after a declaration.
// Returns the alias target if __attribute__((alias("target"))) is found, "" otherwise.
// Unknown attributes are silently skipped.
func (p *Parser) parseGccAttributes() string {
	aliasTarget := ""
	for p.tok.Type == lexer.KW_ATTRIBUTE {
		p.advance()
		p.expect(lexer.LPAREN) // first (
		p.expect(lexer.LPAREN) // second (
		// Parse comma-separated attribute list
		for p.tok.Type != lexer.RPAREN {
			if p.tok.Type == lexer.IDENTIFIER || p.tok.Type == lexer.KW_CONST ||
				p.tok.Type == lexer.KW_EXTENSION || p.tok.Type == lexer.KW_ATTRIBUTE {
				attrName := p.tok.Value
				p.advance()
				// Check for parenthesized arguments
				if p.tok.Type == lexer.LPAREN {
					p.advance() // skip (
					// Check for alias("target")
					if attrName == "alias" && p.tok.Type == lexer.STRING {
						aliasTarget = p.tok.Value
					}
					// Skip until matching )
					depth := 1
					for depth > 0 && p.tok.Type != lexer.EOF {
						if p.tok.Type == lexer.LPAREN {
							depth++
						} else if p.tok.Type == lexer.RPAREN {
							depth--
						}
						if depth > 0 {
							p.advance()
						}
					}
					if depth == 0 {
						p.advance() // consume closing )
					}
				}
			} else {
				// Unknown token in attributes — skip
				p.advance()
			}
			// Skip commas between attributes
			for p.tok.Type == lexer.COMMA {
				p.advance()
			}
		}
		p.expect(lexer.RPAREN) // closing attribute list )
		p.expect(lexer.RPAREN) // closing attribute specifier )
	}
	return aliasTarget
}
// parseInitOrExpr parses an initializer: either { expr, ... } or a single expression.
func (p *Parser) parseInitOrExpr() Expr {
	if p.tok.Type == lexer.LBRACE {
		p.advance()
		var items []Expr
		for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
			// Check for designated initializer: .field = or [index] =
			if p.tok.Type == lexer.OP_DOT {
				// .field = value  —  designated initializer
				// Consume .field and the =, then parse the value
				p.advance() // consume .
				p.expect(lexer.IDENTIFIER) // field name
				p.expect(lexer.OP_ASSIGN)
				items = append(items, p.parseAssignmentExpr())
			} else if p.tok.Type == lexer.LBRACKET {
				// [index] = value — array designated initializer
				p.advance() // consume [
				p.parseExpr() // index
				p.expect(lexer.RBRACKET)
				p.expect(lexer.OP_ASSIGN)
				items = append(items, p.parseAssignmentExpr())
			} else {
				items = append(items, p.parseAssignmentExpr())
			}
			if p.tok.Type == lexer.COMMA {
				p.advance()
			}
		}
		p.expect(lexer.RBRACE)
		return &InitListExpr{Items: items}
	}
	return p.parseExpr()
}

// parseAssignmentExpr parses = and compound assignments (right-associative)
func (p *Parser) parseAssignmentExpr() Expr {
	left := p.parseConditionalExpr()
	if p.match(lexer.OP_ASSIGN) {
		right := p.parseAssignmentExpr()
		left = &BinaryExpr{Op: "=", Left: left, Right: right}
	} else if op, ok := compoundOps[p.tok.Type]; ok {
		p.advance() // consume the compound assignment token
		right := p.parseAssignmentExpr()
		// Desugar: x += y → x = x + y
		left = &BinaryExpr{Op: "=", Left: left, Right: &BinaryExpr{Op: op, Left: left, Right: right}}
	}
	return left
}

// parseConditionalExpr parses ?:
func (p *Parser) parseConditionalExpr() Expr {
	expr := p.parseLogicalOrExpr()
	if p.match(lexer.QUESTION) {
		then := p.parseExpr()
		p.expect(lexer.COLON)
		else_ := p.parseConditionalExpr()
		expr = &ConditionalExpr{Cond: expr, Then: then, Else: else_}
	}
	return expr
}

// parseLogicalOrExpr parses ||
func (p *Parser) parseLogicalOrExpr() Expr {
	left := p.parseLogicalAndExpr()
	for p.match(lexer.OP_LOR) {
		right := p.parseLogicalAndExpr()
		left = &BinaryExpr{Op: "||", Left: left, Right: right}
	}
	return left
}

// parseLogicalAndExpr parses &&
func (p *Parser) parseLogicalAndExpr() Expr {
	left := p.parseBitwiseOrExpr()
	for p.match(lexer.OP_LAND) {
		right := p.parseBitwiseOrExpr()
		left = &BinaryExpr{Op: "&&", Left: left, Right: right}
	}
	return left
}

// parseBitwiseOrExpr parses |
func (p *Parser) parseBitwiseOrExpr() Expr {
	left := p.parseBitwiseXorExpr()
	for p.match(lexer.OP_OR) {
		right := p.parseBitwiseXorExpr()
		left = &BinaryExpr{Op: "|", Left: left, Right: right}
	}
	return left
}

// parseBitwiseXorExpr parses ^
func (p *Parser) parseBitwiseXorExpr() Expr {
	left := p.parseBitwiseAndExpr()
	for p.match(lexer.OP_XOR) {
		right := p.parseBitwiseAndExpr()
		left = &BinaryExpr{Op: "^", Left: left, Right: right}
	}
	return left
}

// parseBitwiseAndExpr parses &
func (p *Parser) parseBitwiseAndExpr() Expr {
	left := p.parseEqualityExpr()
	for p.match(lexer.OP_AND) {
		right := p.parseEqualityExpr()
		left = &BinaryExpr{Op: "&", Left: left, Right: right}
	}
	return left
}

// parseEqualityExpr parses == !=
func (p *Parser) parseEqualityExpr() Expr {
	left := p.parseRelationalExpr()
	for {
		if p.match(lexer.OP_EQ) {
			right := p.parseRelationalExpr()
			left = &BinaryExpr{Op: "==", Left: left, Right: right}
		} else if p.match(lexer.OP_NE) {
			right := p.parseRelationalExpr()
			left = &BinaryExpr{Op: "!=", Left: left, Right: right}
		} else {
			break
		}
	}
	return left
}

// parseRelationalExpr parses < > <= >=
func (p *Parser) parseRelationalExpr() Expr {
	left := p.parseShiftExpr()
	for {
		op := ""
		switch {
		case p.match(lexer.OP_LT):
			op = "<"
		case p.match(lexer.OP_GT):
			op = ">"
		case p.match(lexer.OP_LE):
			op = "<="
		case p.match(lexer.OP_GE):
			op = ">="
		default:
		}
		if op == "" {
			break
		}
		right := p.parseShiftExpr()
		left = &BinaryExpr{Op: op, Left: left, Right: right}
	}
	return left
}

// parseShiftExpr parses << >>
func (p *Parser) parseShiftExpr() Expr {
	left := p.parseAdditiveExpr()
	for {
		op := ""
		switch {
		case p.match(lexer.OP_SHL):
			op = "<<"
		case p.match(lexer.OP_SHR):
			op = ">>"
		default:
		}
		if op == "" {
			break
		}
		right := p.parseAdditiveExpr()
		left = &BinaryExpr{Op: op, Left: left, Right: right}
	}
	return left
}
// parseAdditiveExpr parses + -
func (p *Parser) parseAdditiveExpr() Expr {
	left := p.parseMultiplicativeExpr()
	for {
		op := ""
		switch {
		case p.match(lexer.OP_PLUS):
			op = "+"
		case p.match(lexer.OP_MINUS):
			op = "-"
		default:
		}
		if op == "" {
			break
		}
		right := p.parseMultiplicativeExpr()
		left = &BinaryExpr{Op: op, Left: left, Right: right}
	}
	return left
}

// parseMultiplicativeExpr parses * / %
func (p *Parser) parseMultiplicativeExpr() Expr {
	left := p.parseUnaryExpr()
	for {
		op := ""
		switch {
		case p.match(lexer.OP_STAR):
			op = "*"
		case p.match(lexer.OP_SLASH):
			op = "/"
		case p.match(lexer.OP_PERCENT):
			op = "%"
		default:
		}
		if op == "" {
			break
		}
		right := p.parseUnaryExpr()
		left = &BinaryExpr{Op: op, Left: left, Right: right}
	}
	return left
}

// parseUnaryExpr parses unary operators and postfix expressions.
func (p *Parser) parseUnaryExpr() Expr {
	// __extension__ is a GCC no-op marker — skip it silently
	if p.tok.Type == lexer.KW_EXTENSION {
		p.advance()
	}
	switch p.tok.Type {	case lexer.OP_NOT:
		p.advance()
		return &UnaryExpr{Op: "!", Operand: p.parseUnaryExpr()}
	case lexer.OP_MINUS:
		p.advance()
		return &UnaryExpr{Op: "-", Operand: p.parseUnaryExpr()}
	case lexer.OP_TILDE:
		p.advance()
		return &UnaryExpr{Op: "~", Operand: p.parseUnaryExpr()}
	case lexer.OP_AND:
		p.advance()
		return &UnaryExpr{Op: "&", Operand: p.parseUnaryExpr()}
	case lexer.OP_STAR:
		p.advance()
		return &UnaryExpr{Op: "*", Operand: p.parseUnaryExpr()}
	case lexer.OP_INC:
		p.advance()
		return &UnaryExpr{Op: "++", Operand: p.parseUnaryExpr()}
	case lexer.OP_DEC:
		p.advance()
		return &UnaryExpr{Op: "--", Operand: p.parseUnaryExpr()}
	case lexer.OP_PLUS:
		p.advance()
		return &UnaryExpr{Op: "+", Operand: p.parseUnaryExpr()}
	case lexer.KW_ALIGNOF:
		p.advance()
		if p.match(lexer.LPAREN) {
			if p.isTypeKeyword() {
				ts := p.parseTypeSpec()
				p.expect(lexer.RPAREN)
				// Return alignment: same as size for simplicity (amd64)
				if ts.Size <= 1 { return &IntegerExpr{Value: 1} }
				if ts.Size <= 2 { return &IntegerExpr{Value: 2} }
				if ts.Size <= 4 { return &IntegerExpr{Value: 4} }
				return &IntegerExpr{Value: 8}
			}
			p.parseUnaryExpr() // discard expr
			p.expect(lexer.RPAREN)
			return &IntegerExpr{Value: 8}		}
		return &IntegerExpr{Value: 8}
	case lexer.KW_SIZEOF:
		p.advance()
		if p.match(lexer.LPAREN) {
			// sizeof(type) or sizeof(expr)
			// Check if inside is a type name (keyword or typedef)
			if p.isTypeKeyword() {
				// Parse as type, return sizeof value
				ts := p.parseTypeSpec()
				p.expect(lexer.RPAREN)
				return &IntegerExpr{Value: int64(ts.Size)}
			}
			// Otherwise treat as sizeof expr
			expr := p.parseUnaryExpr()
			p.expect(lexer.RPAREN)
			return &UnaryExpr{Op: "sizeof", Operand: expr}
		}
		return &UnaryExpr{Op: "sizeof", Operand: p.parseUnaryExpr()}
	default:
		return p.parsePostfixExpr()
	}
}

// parsePostfixExpr parses postfix operators: func(), [index]
func (p *Parser) parsePostfixExpr() Expr {
	left := p.parsePrimaryExpr()
	for {
		switch p.tok.Type {
		case lexer.LPAREN:
			p.advance()
			var args []Expr
			if p.tok.Type != lexer.RPAREN {
				args = p.parseExprList()
			}
			p.expect(lexer.RPAREN)
			left = &CallExpr{Func: left, Args: args}
		case lexer.LBRACKET:
			p.advance()
			index := p.parseExpr()
			p.expect(lexer.RBRACKET)
			left = &SubscriptExpr{Array: left, Index: index}
	case lexer.OP_INC:
		p.advance()
		left = &UnaryExpr{Op: "++", Operand: left, IsPost: true}
	case lexer.OP_DEC:
		p.advance()
		left = &UnaryExpr{Op: "--", Operand: left, IsPost: true}
	case lexer.OP_DOT:
			p.advance()
			if p.tok.Type != lexer.IDENTIFIER {
				p.errorExpected("expected field name after '.'")
				return left
			}
			// Treat field access as binary operator for simplicity
			left = &BinaryExpr{Op: ".", Left: left, Right: &IdentExpr{Name: p.tok.Value}}
			p.advance()
		case lexer.OP_ARROW:
			p.advance()
			if p.tok.Type != lexer.IDENTIFIER {
				p.errorExpected("expected field name after '->'")
				return left
			}
			left = &BinaryExpr{Op: "->", Left: left, Right: &IdentExpr{Name: p.tok.Value}}
			p.advance()
		default:
			return left
		}
	}
}

// parsePrimaryExpr parses integer literals, identifiers, and parenthesized expressions.
func (p *Parser) parsePrimaryExpr() Expr {
	switch p.tok.Type {
	case lexer.INTEGER:
		val, err := strconv.ParseInt(p.tok.Value, 0, 64)
		if err != nil {
			p.errorAtToken("invalid integer literal %q", p.tok.Value)
			val = 0
		}
		p.advance()
		return &IntegerExpr{Value: val}
	case lexer.STRING:
		val := p.tok.Value
		p.advance()
		return &StringExpr{Value: val}
	case lexer.CHAR:
		val := int64(p.tok.Value[0])
		if len(p.tok.Value) > 0 {
			val = int64(p.tok.Value[0])
		}
		p.advance()
		return &IntegerExpr{Value: val}
	case lexer.KW_NULLPTR:
		p.advance()
		return &NullptrExpr{}
	case lexer.KW_TRUE:
		p.advance()
		return &IntegerExpr{Value: 1}
	case lexer.KW_FALSE:
		p.advance()
		return &IntegerExpr{Value: 0}
	case lexer.IDENTIFIER:
		name := p.tok.Value
		// Check for enum constant
		if p.enums != nil {
			if val, ok := p.enums[name]; ok {
				p.advance()
				return &IntegerExpr{Value: val}
			}
		}
		p.advance()
		return &IdentExpr{Name: name}
	case lexer.LPAREN:
		// Check for cast expression: (type)expr
		// We need to peek at the token AFTER '(' to see if it's a type keyword.
		// p.tok is LPAREN here, so we use peekToken() to look ahead.
		next := p.peekToken()
		if isCastStart(next.Type) || (next.Type == lexer.IDENTIFIER && p.types != nil && isTypedef(p, next.Value)) {
			// Consume '(' and parse the type specifier
			p.advance() // consume (
			ts := p.parseTypeSpec()
			if p.tok.Type == lexer.RPAREN {
				p.advance() // consume )
				operand := p.parseUnaryExpr()
				return &CastExpr{Type: ts, Operand: operand}
			}
			// parseTypeSpec consumed the type tokens but no closing ).
			// Fall through to parenthesized expression parsing for recovery.
		}
		p.advance() // consume (
		expr := p.parseExpr()
		p.expect(lexer.RPAREN)
		return expr
	default:
		p.errorExpected("expected primary expression, got %s", p.tok)		// advance past error to avoid infinite loop
		p.advance()
		return &IntegerExpr{Value: 0}
	}
}

// parseExprList parses a comma-separated list of expressions.
func (p *Parser) parseExprList() []Expr {
	var list []Expr
	list = append(list, p.parseAssignmentExpr())
	for p.match(lexer.COMMA) {
		list = append(list, p.parseAssignmentExpr())
	}
	return list
}

// ----- utility -----

// FormatAST returns a string representation of the AST for debugging.
func FormatAST(node Node, indent string) string {
	var b strings.Builder
	switch n := node.(type) {
	case *Program:
		b.WriteString(indent + "Program\n")
		for _, d := range n.Decls {
			b.WriteString(FormatAST(d, indent+"  "))
		}
	case *GlobalDecl:
		b.WriteString(fmt.Sprintf("%sGlobalDecl(%s %s)\n", indent, n.Type, n.Name))
	case *FunctionDecl:
		b.WriteString(fmt.Sprintf("%sFunction(%s %s)\n", indent, n.Type, n.Name))
		for _, p := range n.Params {
			b.WriteString(fmt.Sprintf("%s  Param(%s %s)\n", indent, p.Type, p.Name))
		}
		b.WriteString(FormatAST(n.Body, indent+"  "))
	case *CompoundStmt:
		b.WriteString(indent + "CompoundStmt\n")
		for _, item := range n.Items {
			if item.Decl != nil {
				d := item.Decl
				b.WriteString(fmt.Sprintf("%s  VarDecl(%s %s", indent, d.Type, d.Name))
				if d.Init != nil {
					b.WriteString(fmt.Sprintf(" = %s", d.Init))
				}
				b.WriteString(")\n")
			}
			if item.Stmt != nil {
				b.WriteString(FormatAST(item.Stmt, indent+"  "))
			}
		}
	case *CastExpr:
		b.WriteString(fmt.Sprintf("%sCast(%s, %s)\n", indent, n.Type, n.Operand))
	default:
		b.WriteString(fmt.Sprintf("%s%s\n", indent, node))
	}
	return b.String()
}