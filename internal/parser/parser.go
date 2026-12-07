package parser

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"goc/internal/lexer"
)

type gccAttrs struct {
	Alias         string
	IsConstructor bool
	IsDestructor  bool
	IsWeak        bool
	IsPacked      bool
	Align         int
}

func mergeAttrs(a, b gccAttrs) gccAttrs {
	if b.Alias != "" {
		a.Alias = b.Alias
	}
	if b.IsConstructor {
		a.IsConstructor = true
	}
	if b.IsDestructor {
		a.IsDestructor = true
	}
	if b.IsWeak {
		a.IsWeak = true
	}
	if b.IsPacked {
		a.IsPacked = true
	}
	if b.Align > a.Align {
		a.Align = b.Align
	}
	return a
}

// Parser implements a recursive descent parser for a C subset.
type Parser struct {
	l            *lexer.Lexer
	tok          lexer.Token
	errs         []string
	types        map[string]TypeSpec // typedef aliases
	enums        map[string]int64    // enum constant values
	enumTypes    map[string]TypeSpec // named enum underlying types (C23)
	structs      map[string]TypeSpec // named struct/union types
	enumVal      int64               // current auto-increment value for enum
	pendingDecls []Node              // queued declarations from comma-separated top-level decls
	switchDepth  int                 // nesting depth of switch statements (for case/default context)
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
	for p.tok.Type != lexer.EOF || len(p.pendingDecls) > 0 {
		if len(p.pendingDecls) > 0 {
			prog.Decls = append(prog.Decls, p.pendingDecls[0])
			p.pendingDecls = p.pendingDecls[1:]
			continue
		}
		nerr := len(p.errs)
		decl := p.parseTopLevel()
		if decl != nil {
			prog.Decls = append(prog.Decls, decl)
		} else if len(p.errs) > nerr && p.tok.Type != lexer.EOF {
			if p.tok.Type != lexer.SEMICOLON && p.tok.Type != lexer.RBRACE {
				p.skipToSemi()
			} else {
				p.advance()
			}
		} else if len(p.errs) > nerr {
			p.advance()
		}
		if len(p.errs) > 4000 {
			p.errs = append(p.errs, "too many errors; stopping")
			break
		}
	}
	return prog
}

// ----- helpers -----

// pos returns the source position of the current token.
func (p *Parser) pos() Pos {
	return Pos{Line: p.tok.Line, Col: p.tok.Col}
}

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
		lexer.KW_VOLATILE, lexer.KW_RESTRICT, lexer.KW_STRUCT, lexer.KW_UNION, lexer.KW_ENUM,
		lexer.KW_FLOAT, lexer.KW_DOUBLE, lexer.KW_ATOMIC, lexer.KW_COMPLEX,
		lexer.KW_INT128, lexer.KW_UINT128:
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
	case lexer.KW_INT, lexer.KW_VOID, lexer.KW_CHAR, lexer.KW_SHORT, lexer.KW_LONG, lexer.KW_UNSIGNED, lexer.KW_SIGNED, lexer.KW_STRUCT, lexer.KW_UNION, lexer.KW_ENUM, lexer.KW_BOOL, lexer.KW_AUTO, lexer.KW_CONST, lexer.KW_VOLATILE, lexer.KW_RESTRICT, lexer.KW_TYPEOF, lexer.KW_TYPEOF_UNQUAL, lexer.KW_ALIGNOF, lexer.KW_ALIGNAS, lexer.KW_CONSTEXPR, lexer.KW_GENERIC, lexer.KW_BITINT, lexer.KW_NULLPTR, lexer.KW_FLOAT, lexer.KW_DOUBLE, lexer.KW_ATOMIC, lexer.KW_COMPLEX, lexer.KW_THREAD_LOCAL, lexer.KW_INT128, lexer.KW_UINT128:
		return true
	case lexer.IDENTIFIER:
		if p.types != nil {
			if _, ok := p.types[p.tok.Value]; ok {
				return true
			}
		}
		if p.tok.Value == "__builtin_va_list" || p.tok.Value == "__gnuc_va_list" {
			return true
		}
	}
	return false
}

func (p *Parser) skipExt() {
	p.skipExtAttrs()
}

func (p *Parser) skipExtAttrs() gccAttrs {
	var attrs gccAttrs
	for {
		if p.tok.Type == lexer.KW_ATTRIBUTE {
			attrs = mergeAttrs(attrs, p.parseGccAttributes())
			continue
		}
		if p.tok.Type == lexer.IDENTIFIER {
			switch p.tok.Value {
			case "__cdecl", "__stdcall", "__fastcall", "__thiscall", "__vectorcall",
				"__inline", "__inline__", "__forceinline", "__w64", "__ptr32", "__ptr64",
				"__unaligned", "__restrict", "__restrict__", "__volatile__", "__const__":
				p.advance()
				continue
			case "__declspec":
				p.advance()
				if p.tok.Type == lexer.LPAREN {
					depth := 0
					for p.tok.Type != lexer.EOF {
						if p.tok.Type == lexer.LPAREN {
							depth++
						}
						if p.tok.Type == lexer.RPAREN {
							depth--
							p.advance()
							if depth == 0 {
								break
							}
							continue
						}
						p.advance()
					}
				}
				continue
			}
		}
		break
	}
	return attrs
}

// ----- top-level -----

func (p *Parser) parseTopLevel() Node {
	if p.tok.Type == lexer.SEMICOLON {
		p.advance()
		return nil
	}
	if p.tok.Type == lexer.KW_TYPEDEF {
		return p.parseTypedef()
	}
	// Skip function/storage specifiers (inline, _Noreturn, __extension__, static, etc.)
	isStatic := false
	isExtern := false
	var leadingAttrs gccAttrs
	for {
		switch p.tok.Type {
		case lexer.KW_STATIC:
			isStatic = true
			p.advance()
		case lexer.KW_EXTERN:
			isExtern = true
			p.advance()
		case lexer.KW_INLINE, lexer.KW_NORETURN, lexer.KW_EXTENSION,
			lexer.KW_REGISTER, lexer.KW_ATOMIC, lexer.KW_CONSTEXPR:
			p.advance()
		case lexer.KW_THREAD_LOCAL:
			p.errorAtToken("_Thread_local is not supported")
			p.advance()
		case lexer.KW_ATTRIBUTE:
			leadingAttrs = mergeAttrs(leadingAttrs, p.parseGccAttributes())
		default:
			goto doneSpec
		}
	}
doneSpec:
	leadingAttrs = mergeAttrs(leadingAttrs, p.skipExtAttrs())
	// Handle _Static_assert (compile-time assertion)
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
		if val, ok := constIntVal(expr); ok && val == 0 {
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
	if p.tok.Type == lexer.KW_ENUM && !isStatic && !isExtern {
		ts := p.parseEnumType()
		if p.tok.Type == lexer.SEMICOLON {
			p.advance()
			return nil
		}
		if p.tok.Type == lexer.IDENTIFIER || p.tok.Type == lexer.OP_STAR || p.tok.Type == lexer.LPAREN {
			return p.parseTopLevelAfterBase(ts, isExtern, isStatic, leadingAttrs)
		}
		return nil
	}
	// Handle standalone struct/union type definitions
	if p.tok.Type == lexer.KW_STRUCT || p.tok.Type == lexer.KW_UNION {
		base := "struct"
		if p.tok.Type == lexer.KW_UNION {
			base = "union"
		}
		ts := p.parseStructUnion(base)
		leadingAttrs = mergeAttrs(leadingAttrs, p.skipExtAttrs())
		if p.tok.Type == lexer.SEMICOLON {
			p.advance()
			return &GlobalDecl{Type: ts, Name: "", IsStatic: isStatic, IsWeak: leadingAttrs.IsWeak, Align: leadingAttrs.Align}
		}
		if p.tok.Type == lexer.IDENTIFIER || p.tok.Type == lexer.OP_STAR || p.tok.Type == lexer.LPAREN {
			return p.parseTopLevelAfterBase(ts, isExtern, isStatic, leadingAttrs)
		}
		p.errorExpected("expected identifier or ';' after struct/union")
		return nil
	}
	// We need a type specifier to start a declaration
	if p.isTypeKeyword() {
		base := p.parseTypeSpecInner(false)
		leadingAttrs = mergeAttrs(leadingAttrs, p.skipExtAttrs())
		if p.tok.Type == lexer.SEMICOLON {
			p.advance()
			return &GlobalDecl{Type: base, Name: "", IsStatic: isStatic, IsWeak: leadingAttrs.IsWeak, Align: leadingAttrs.Align}
		}
		return p.parseTopLevelAfterBase(base, isExtern, isStatic, leadingAttrs)
	}
	p.errorExpected("expected type specifier (int/void) at top level")
	p.skipToSemi()
	return nil
}

func (p *Parser) parseTopLevelAfterBase(base TypeSpec, isExtern, isStatic bool, attrs gccAttrs) Node {
	// Parse pointer stars for the first declarator so function definitions like `int *f(...)` work.
	firstTS := base
	for p.tok.Type == lexer.OP_STAR {
		firstTS.Pointers++
		firstTS.Size = 8
		p.advance()
		for p.tok.Type == lexer.KW_CONST || p.tok.Type == lexer.KW_VOLATILE || p.tok.Type == lexer.KW_RESTRICT {
			p.advance()
		}
	}
	attrs = mergeAttrs(attrs, p.skipExtAttrs())
	if p.tok.Type == lexer.IDENTIFIER && p.peekToken().Type == lexer.LPAREN {
		namePos := p.pos()
		name := p.tok.Value
		p.advance()
		fd := p.parseFunction(firstTS, name, attrs)
		fd.Pos = namePos
		if isExtern {
			fd.IsExtern = true
		}
		if isStatic {
			fd.IsStatic = true
		}
		return fd
	}
	var decls []Node
	for i := 0; ; i++ {
		declPos := p.pos()
		ts := base
		if i == 0 {
			ts = firstTS
		}
		name, ts, declAttrs := p.parseDeclaratorWithAttrs(ts)
		merged := mergeAttrs(attrs, declAttrs)
		if name == "" {
			if i == 0 {
				p.errorExpected("expected identifier after type specifier")
				p.skipToSemi()
				return nil
			}
			break
		}
		if merged.Align > ts.Align {
			ts.Align = merged.Align
		}
		var ginit Expr
		if p.match(lexer.OP_ASSIGN) {
			ginit = p.parseInitOrExpr()
			ts = inferArrayLenFromInit(ts, ginit)
		}
		decls = append(decls, &GlobalDecl{
			Pos:      declPos,
			Type:     ts,
			Name:     name,
			Init:     ginit,
			IsExtern: isExtern && ginit == nil,
			IsStatic: isStatic,
			IsWeak:   merged.IsWeak,
			Align:    merged.Align,
		})
		if !p.match(lexer.COMMA) {
			break
		}
	}
	if p.tok.Type == lexer.SEMICOLON {
		p.advance()
	} else {
		p.errorExpected("expected ';' or '(' after identifier in top-level declaration")
		p.skipToSemi()
		if len(decls) == 0 {
			return nil
		}
	}
	if len(decls) > 1 {
		p.pendingDecls = append(p.pendingDecls, decls[1:]...)
	}
	return decls[0]
}

func inferArrayLenFromInit(ts TypeSpec, init Expr) TypeSpec {
	if ts.ArrayLen < 0 || (ts.ArrayLen == 0 && ts.ElemSize > 0) {
		switch iv := init.(type) {
		case *InitListExpr:
			if len(iv.Items) > 0 {
				n := len(iv.Items)
				for _, d := range iv.Designators {
					if d.HasIndex && d.Index+1 > n {
						n = d.Index + 1
					}
				}
				ts.ArrayLen = n
				ts.ArrayLenExpr = nil
				if ts.ElemSize > 0 {
					ts.Size = ts.ElemSize * n
				}
			}
		case *StringExpr:
			n := len(iv.Value) + 1
			ts.ArrayLen = n
			ts.ArrayLenExpr = nil
			if ts.ElemSize == 0 {
				ts.ElemSize = 1
			}
			ts.Size = ts.ElemSize * n
		case *WideStringExpr:
			n := utf8.RuneCountInString(iv.Value) + 1
			ts.ArrayLen = n
			ts.ArrayLenExpr = nil
			if ts.ElemSize == 0 {
				ts.ElemSize = iv.CharSize
			}
			ts.Size = ts.ElemSize * n
		}
	}
	return ts
}

func (p *Parser) skipBalanced(open, close rune) {
	// token types: use LPAREN/RPAREN or LBRACKET/RBRACKET
	var ot, ct lexer.TokenType
	if open == '(' {
		ot, ct = lexer.LPAREN, lexer.RPAREN
	} else {
		ot, ct = lexer.LBRACKET, lexer.RBRACKET
	}
	if p.tok.Type != ot {
		return
	}
	depth := 0
	for p.tok.Type != lexer.EOF {
		if p.tok.Type == ot {
			depth++
		}
		if p.tok.Type == ct {
			depth--
			p.advance()
			if depth == 0 {
				return
			}
			continue
		}
		p.advance()
	}
}

func (p *Parser) parseDeclarator(base TypeSpec) (string, TypeSpec) {
	name, ts, _ := p.parseDeclaratorWithAttrs(base)
	return name, ts
}

func (p *Parser) parseDeclaratorWithAttrs(base TypeSpec) (string, TypeSpec, gccAttrs) {
	ts := base
	for p.tok.Type == lexer.OP_STAR {
		ts.Pointers++
		ts.Size = 8
		p.advance()
		for p.tok.Type == lexer.KW_CONST || p.tok.Type == lexer.KW_VOLATILE || p.tok.Type == lexer.KW_RESTRICT {
			p.advance()
		}
	}
	name := ""
	if p.tok.Type == lexer.LPAREN {
		p.advance()
		var inner TypeSpec
		name, inner = p.parseDeclarator(TypeSpec{Base: ts.Base, Size: ts.Size, IsFloat: ts.IsFloat, IsUnsigned: ts.IsUnsigned, IsInt128: ts.IsInt128, IsComplex: ts.IsComplex})
		ts.Pointers += inner.Pointers
		if inner.ArrayLen != 0 || inner.ArrayLenExpr != nil {
			ts.ArrayLen = inner.ArrayLen
			ts.ArrayLenExpr = inner.ArrayLenExpr
			ts.ElemSize = inner.ElemSize
			ts.Size = inner.Size
		} else if ts.Pointers > 0 {
			ts.Size = 8
		}
		if p.tok.Type == lexer.RPAREN {
			p.advance()
		}
	} else if p.tok.Type == lexer.IDENTIFIER || p.tok.Type == lexer.KW_BOOL {
		name = p.tok.Value
		p.advance()
	}
	for {
		if p.tok.Type == lexer.LBRACKET {
			baseElem := ts.Size
			if ts.Pointers > 0 && ts.ArrayLen == 0 {
				baseElem = 8
			}
			var dims []int
			var firstLenExpr Expr
			for p.tok.Type == lexer.LBRACKET {
				p.advance()
				alen := -1
				if p.tok.Type != lexer.RBRACKET {
					e := p.parseExpr()
					if v, ok := constIntVal(e); ok {
						alen = int(v)
					} else {
						alen = -1
						if firstLenExpr == nil {
							firstLenExpr = e
						}
					}
				}
				if p.tok.Type == lexer.RBRACKET {
					p.advance()
				}
				dims = append(dims, alen)
			}
			if len(dims) == 1 {
				ts.ElemSize = baseElem
				ts.ArrayLen = dims[0]
				ts.ArrayLenExpr = firstLenExpr
				if dims[0] > 0 {
					ts.Size = baseElem * dims[0]
				}
			} else {
				rowSz := baseElem
				for _, d := range dims[1:] {
					if d > 0 {
						rowSz *= d
					}
				}
				ts.ArrayDims = dims
				ts.ElemSize = rowSz
				ts.ArrayLen = dims[0]
				ts.ArrayLenExpr = firstLenExpr
				if dims[0] > 0 {
					ts.Size = rowSz * dims[0]
				}
			}
			continue
		}
		if p.tok.Type == lexer.LPAREN {
			p.skipBalanced('(', ')')
			if ts.Pointers == 0 {
				ts.Pointers = 1
			}
			if ts.ArrayLen > 0 {
				ts.ElemSize = 8
				ts.Size = 8 * ts.ArrayLen
			} else if ts.ArrayLen == 0 {
				ts.Size = 8
			}
			continue
		}
		break
	}
	attrs := p.skipExtAttrs()
	return name, ts, attrs
}

func (p *Parser) skipToSemi() {
	depth := 0
	for p.tok.Type != lexer.EOF {
		if p.tok.Type == lexer.LBRACE {
			depth++
		}
		if p.tok.Type == lexer.RBRACE {
			if depth == 0 {
				p.advance()
				return
			}
			depth--
		}
		if p.tok.Type == lexer.SEMICOLON && depth == 0 {
			p.advance()
			return
		}
		p.advance()
	}
}

func (p *Parser) parseTypeSpec() TypeSpec {
	return p.parseTypeSpecInner(true)
}

func (p *Parser) parseTypeSpecInner(consumePtrs bool) TypeSpec {
	ts := TypeSpec{Base: "int", Pointers: 0}

	for {
		switch p.tok.Type {
		case lexer.KW_VOLATILE, lexer.KW_RESTRICT, lexer.KW_CONST,
			lexer.KW_ATOMIC, lexer.KW_REGISTER,
			lexer.KW_STATIC, lexer.KW_CONSTEXPR:
			p.advance()
		case lexer.KW_THREAD_LOCAL:
			p.errorAtToken("_Thread_local is not supported")
			p.advance()
		case lexer.KW_ALIGNAS:
			p.advance()
			if p.match(lexer.LPAREN) {
				if p.isTypeKeyword() {
					ats := p.parseTypeSpec()
					if ats.Size > ts.Align {
						ts.Align = ats.Size
					}
				} else {
					ex := p.parseExpr()
					if v, ok := constIntVal(ex); ok && int(v) > ts.Align {
						ts.Align = int(v)
					}
				}
				p.expect(lexer.RPAREN)
			}
		default:
			goto doneQuals
		}
	}
doneQuals:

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
	case lexer.KW_AUTO:
		ts.Base = "auto"
		p.advance()
		goto parsePointers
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
	case lexer.KW_INT128:
		ts.Base = "int128"
		ts.IsInt128 = true
		p.advance()
	case lexer.KW_UINT128:
		ts.Base = "int128"
		ts.IsInt128 = true
		isUnsigned = true
		p.advance()
	case lexer.KW_FLOAT:
		ts.Base = "float"
		ts.IsFloat = true
		p.advance()
		if p.tok.Type == lexer.KW_COMPLEX {
			p.advance()
			ts.Base = "complex_float"
			ts.IsFloat = false
			ts.IsComplex = true
			ts.Size = 8
			goto parsePointers
		}
	case lexer.KW_DOUBLE:
		ts.Base = "double"
		ts.IsFloat = true
		p.advance()
		if p.tok.Type == lexer.KW_COMPLEX {
			p.advance()
			ts.Base = "complex_double"
			ts.IsFloat = false
			ts.IsComplex = true
			ts.Size = 16
			goto parsePointers
		}
	case lexer.KW_COMPLEX:
		p.advance()
		if p.tok.Type == lexer.KW_FLOAT {
			p.advance()
			ts.Base = "complex_float"
			ts.IsFloat = false
			ts.IsComplex = true
			ts.Size = 8
		} else {
			if p.tok.Type == lexer.KW_DOUBLE {
				p.advance()
			} else if p.tok.Type == lexer.KW_LONG {
				p.errorAtToken("long double is not supported")
				p.advance()
				if p.tok.Type == lexer.KW_DOUBLE {
					p.advance()
				}
			}
			ts.Base = "complex_double"
			ts.IsFloat = false
			ts.IsComplex = true
			ts.Size = 16
		}
		goto parsePointers
	case lexer.KW_BITINT:
		p.advance()
		p.expect(lexer.LPAREN)
		n := 64
		if p.tok.Type == lexer.INTEGER {
			v, _ := strconv.ParseInt(p.tok.Value, 0, 64)
			n = int(v)
			p.advance()
		}
		p.expect(lexer.RPAREN)
		ts.Base = "int"
		if n <= 8 {
			ts.Size = 1
		} else if n <= 16 {
			ts.Size = 2
		} else if n <= 32 {
			ts.Size = 4
		} else {
			ts.Size = 8
		}
		goto parsePointers
	case lexer.KW_LONG:
		ts.Base = "long"
		p.advance()
		if p.tok.Type == lexer.KW_DOUBLE {
			p.errorAtToken("long double is not supported")
			p.advance()
			if p.tok.Type == lexer.KW_COMPLEX {
				p.advance()
				ts.Base = "complex_double"
				ts.IsFloat = false
				ts.IsComplex = true
				ts.Size = 16
				goto parsePointers
			}
			ts.Base = "double"
			ts.IsFloat = true
			ts.Size = 8
			goto parsePointers
		}
		if p.tok.Type == lexer.KW_LONG {
			p.advance()
			if p.tok.Type == lexer.KW_INT {
				p.advance()
			}
		} else if p.tok.Type == lexer.KW_INT {
			p.advance()
		}
	case lexer.KW_STRUCT:
		ts = p.parseStructUnion("struct")
		goto parsePointers
	case lexer.KW_UNION:
		ts = p.parseStructUnion("union")
		goto parsePointers
	case lexer.KW_ENUM:
		ts = p.parseEnumType()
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
		if p.tok.Value == "__builtin_va_list" || p.tok.Value == "__gnuc_va_list" {
			ts.Base = "void"
			ts.Pointers = 1
			ts.Size = 8
			p.advance()
			goto parsePointers
		}
		// If we already consumed 'unsigned'/'signed', this identifier is the
		// variable name (unsigned/signed int is the default), not a type name.
		if isUnsigned || isSignedKw {
			break // fall through to handle "unsigned"/"signed" alone
		}
		p.errorExpected("expected type specifier")
		return ts
	default:
		if !isUnsigned && !isSignedKw {
			p.errorExpected("expected type specifier")
			return ts
		}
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
	for p.tok.Type == lexer.KW_CONST || p.tok.Type == lexer.KW_VOLATILE || p.tok.Type == lexer.KW_RESTRICT {
		p.advance()
	}
	if !consumePtrs {
		return ts
	}
	for p.tok.Type == lexer.OP_STAR {
		ts.Pointers++
		p.advance()
		for p.tok.Type == lexer.KW_CONST || p.tok.Type == lexer.KW_VOLATILE || p.tok.Type == lexer.KW_RESTRICT {
			p.advance()
		}
	}
	// Array brackets: type name[expr] — consume [expr] and treat as pointer
	for p.tok.Type == lexer.LBRACKET {
		elem := ts.Size
		if ts.Pointers > 0 {
			elem = 8
		}
		p.advance()
		for p.tok.Type == lexer.KW_STATIC || p.tok.Type == lexer.KW_CONST ||
			p.tok.Type == lexer.KW_RESTRICT || p.tok.Type == lexer.KW_VOLATILE {
			p.advance()
		}
		alen := -1
		var lenExpr Expr
		if p.tok.Type == lexer.OP_STAR && p.peekToken().Type == lexer.RBRACKET {
			p.advance() // C99 [*] VLA prototype
		} else if p.tok.Type != lexer.RBRACKET {
			e := p.parseExpr()
			if v, ok := constIntVal(e); ok {
				alen = int(v)
			} else {
				alen = -1
				lenExpr = e
			}
		}
		p.expect(lexer.RBRACKET)
		ts.ElemSize = elem
		ts.ArrayLen = alen
		ts.ArrayLenExpr = lenExpr
		ts.Pointers++
		if alen > 0 {
			ts.Size = elem * alen
		} else {
			ts.Size = 8
		}
	}
	if ts.Pointers > 0 && ts.ArrayLen == 0 {
		ts.Size = 8
	}
	return ts
}

func (p *Parser) parseFunction(ts TypeSpec, name string, leadingAttrs gccAttrs) *FunctionDecl {
	p.expect(lexer.LPAREN) // (
	params, isVariadic := p.parseParamList()
	p.expect(lexer.RPAREN) // )
	// Parse optional __attribute__ after function declarator
	attrs := mergeAttrs(leadingAttrs, p.parseGccAttributes())
	// Function declaration (prototype) ends with ;
	if p.tok.Type == lexer.SEMICOLON {
		p.advance()
		return &FunctionDecl{
			Type:          ts,
			Name:          name,
			Params:        params,
			Body:          nil,
			IsVariadic:    isVariadic,
			Alias:         attrs.Alias,
			IsConstructor: attrs.IsConstructor,
			IsDestructor:  attrs.IsDestructor,
			IsWeak:        attrs.IsWeak,
		}
	}
	body := p.parseCompoundStmt()
	return &FunctionDecl{
		Type:          ts,
		Name:          name,
		Params:        params,
		Body:          body,
		IsVariadic:    isVariadic,
		Alias:         attrs.Alias,
		IsConstructor: attrs.IsConstructor,
		IsDestructor:  attrs.IsDestructor,
		IsWeak:        attrs.IsWeak,
	}
}
func (p *Parser) parseParamList() ([]ParamDecl, bool) {
	var params []ParamDecl
	isVariadic := false
	if p.tok.Type == lexer.KW_VOID {
		pk := p.l.PeekToken().Type
		if pk != lexer.OP_STAR && pk != lexer.LPAREN {
			p.advance()
			return params, false
		}
		// void* is a pointer type, fall through to normal param parsing
	}
	if p.tok.Type == lexer.RPAREN {
		return params, false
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
			isVariadic = true
			break
		}
		paramPos := p.pos()
		if !p.isTypeKeyword() {
			p.errorExpected("expected parameter type")
			break
		}
		pts := p.parseTypeSpec()
		pname := ""
		if p.tok.Type == lexer.LPAREN {
			pts.Pointers++
			pts.Size = 8
			depth := 0
			for p.tok.Type != lexer.EOF {
				if p.tok.Type == lexer.COMMA && depth == 0 {
					break
				}
				if p.tok.Type == lexer.IDENTIFIER && pname == "" {
					pname = p.tok.Value
				}
				if p.tok.Type == lexer.LPAREN || p.tok.Type == lexer.LBRACKET {
					depth++
					p.advance()
					continue
				}
				if p.tok.Type == lexer.RPAREN || p.tok.Type == lexer.RBRACKET {
					if depth > 0 {
						depth--
						p.advance()
						if depth == 0 && p.tok.Type == lexer.LPAREN {
							continue
						}
						if depth == 0 {
							break
						}
						continue
					}
					break
				}
				p.advance()
			}
		} else if p.tok.Type == lexer.IDENTIFIER {
			pname = p.tok.Value
			p.advance()
			if p.tok.Type == lexer.LPAREN {
				pts.Pointers++
				pts.Size = 8
				p.skipBalanced('(', ')')
			}
		}
		// Array parameter decay: T a[N], T a[], T a[static N], T a[][M] -> pointer
		if p.tok.Type == lexer.LBRACKET {
			var innerDims []int
			first := true
			for p.tok.Type == lexer.LBRACKET {
				p.advance()
				for p.tok.Type == lexer.KW_STATIC || p.tok.Type == lexer.KW_CONST ||
					p.tok.Type == lexer.KW_RESTRICT || p.tok.Type == lexer.KW_VOLATILE {
					p.advance()
				}
				dim := 0
				if p.tok.Type == lexer.OP_STAR && p.peekToken().Type == lexer.RBRACKET {
					p.advance() // C99 [*] VLA prototype
				} else if p.tok.Type != lexer.RBRACKET {
					e := p.parseExpr()
					if v, ok := constIntVal(e); ok {
						dim = int(v)
					}
				}
				if p.tok.Type == lexer.RBRACKET {
					p.advance()
				}
				if !first {
					innerDims = append(innerDims, dim)
				}
				first = false
			}
			if len(innerDims) > 0 {
				rowSz := pts.Size
				for _, d := range innerDims {
					if d > 0 {
						rowSz *= d
					}
				}
				pts.ElemSize = rowSz
				pts.ArrayDims = innerDims
			}
			pts.Pointers++
			pts.Size = 8
		}
		p.skipExtAttrs()
		params = append(params, ParamDecl{Pos: paramPos, Type: pts, Name: pname})
		if !p.match(lexer.COMMA) {
			break
		}
	}
	return params, isVariadic
}

// peekType returns a copy of the current token's type (syntactic peek, no lookahead).

// peekType returns a copy of the current token's type (syntactic peek, no lookahead).
// inferType deduces a TypeSpec from an expression for auto/typeof.
func (p *Parser) inferType(expr Expr, hint TypeSpec) TypeSpec {
	ts := TypeSpec{Base: "int", Size: 4, Pointers: 0}
	switch e := expr.(type) {
	case *IntegerExpr:
		if e.IsLong {
			ts.Base = "long"
			ts.Size = 8
		} else {
			ts.Base = "int"
			ts.Size = 4
		}
		ts.IsUnsigned = e.IsUnsigned
	case *FloatExpr:
		ts.Base = "double"
		ts.Size = 8
		ts.IsFloat = true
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
	if p.tok.Type == lexer.KW_ATTRIBUTE {
		p.parseGccAttributes()
		p.match(lexer.SEMICOLON)
		return &ExprStmt{}
	}
	if p.tok.Type == lexer.IDENTIFIER && p.l.PeekToken().Type == lexer.COLON {
		labelPos := p.pos()
		name := p.tok.Value
		p.advance()
		p.expect(lexer.COLON)
		return &LabelStmt{Pos: labelPos, Name: name, Stmt: p.parseStatement()}
	}
	switch p.tok.Type {
	case lexer.KW_CASE:
		if p.switchDepth == 0 {
			p.errorAtToken("case label not within a switch statement")
		}
		p.advance()
		p.parseAssignmentExpr()
		p.expect(lexer.COLON)
		return p.parseStatement()
	case lexer.KW_DEFAULT:
		if p.switchDepth == 0 {
			p.errorAtToken("default label not within a switch statement")
		}
		p.advance()
		p.expect(lexer.COLON)
		return p.parseStatement()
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
		breakPos := p.pos()
		p.advance()
		p.expect(lexer.SEMICOLON)
		return &BreakStmt{Pos: breakPos}
	case lexer.KW_CONTINUE:
		contPos := p.pos()
		p.advance()
		p.expect(lexer.SEMICOLON)
		return &ContinueStmt{Pos: contPos}
	case lexer.KW_DO:
		return p.parseDoWhileStmt()
	case lexer.KW_SWITCH:
		return p.parseSwitchStmt()
	case lexer.KW_GOTO:
		gotoPos := p.pos()
		p.advance()
		if p.tok.Type != lexer.IDENTIFIER {
			p.errorExpected("expected label name after goto")
			return &ExprStmt{}
		}
		label := p.tok.Value
		p.advance()
		p.expect(lexer.SEMICOLON)
		return &GotoStmt{Pos: gotoPos, Label: label}
	case lexer.KW_ASM:
		asmPos := p.pos()
		p.advance()
		p.skipExt()
		for p.tok.Type == lexer.KW_VOLATILE || p.tok.Type == lexer.KW_INLINE || p.tok.Type == lexer.KW_GOTO {
			p.advance()
		}
		p.skipExt()
		p.expect(lexer.LPAREN)
		asmStr := ""
		if p.tok.Type == lexer.STRING {
			asmStr = p.tok.Value
			p.advance()
		}
		depth := 1
		for depth > 0 && p.tok.Type != lexer.EOF {
			if p.tok.Type == lexer.LPAREN {
				depth++
			}
			if p.tok.Type == lexer.RPAREN {
				depth--
			}
			if depth > 0 {
				p.advance()
			}
		}
		if p.tok.Type == lexer.RPAREN {
			p.advance()
		}
		p.match(lexer.SEMICOLON)
		return &AsmStmt{Pos: asmPos, Asm: asmStr}
	case lexer.SEMICOLON:
		p.advance()
		return &ExprStmt{}
	}

	// Expression statement
	exprPos := p.pos()
	expr := p.parseExpr()
	p.expect(lexer.SEMICOLON)
	return &ExprStmt{Pos: exprPos, Expr: expr}
}

// parseCompoundStmt parses { stmt* }
func (p *Parser) parseCompoundStmt() *CompoundStmt {
	p.expect(lexer.LBRACE)
	cs := &CompoundStmt{}
	for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
		isStatic := false
		for p.tok.Type == lexer.KW_EXTENSION || p.tok.Type == lexer.KW_STATIC ||
			p.tok.Type == lexer.KW_REGISTER || p.tok.Type == lexer.KW_INLINE ||
			p.tok.Type == lexer.KW_NORETURN {
			if p.tok.Type == lexer.KW_STATIC {
				isStatic = true
			}
			p.advance()
		}
		p.skipExt()
		if p.tok.Type == lexer.KW_ATTRIBUTE {
			p.parseGccAttributes()
			p.match(lexer.SEMICOLON)
			continue
		}
		if p.tok.Type == lexer.KW_TYPEDEF {
			p.parseTypedef()
			continue
		}
		if p.tok.Type == lexer.IDENTIFIER {
			// Check if next token is ':' for label statement (requires lexer lookahead)
			nextTok := p.l.PeekToken()
			if nextTok.Type == lexer.COLON {
				// This is a label: label: stmt
				labelPos := p.pos()
				labelName := p.tok.Value
				p.advance() // consume identifier
				p.expect(lexer.COLON) // consume :
				stmt := p.parseStatement()
				cs.Items = append(cs.Items, StmtOrDecl{Stmt: &LabelStmt{Pos: labelPos, Name: labelName, Stmt: stmt}})
			} else if p.isTypeKeyword() {
				cs.Items = append(cs.Items, p.parseLocalDeclList(isStatic)...)
			} else {
				// Not a label, treat as expression statement
				stmt := p.parseStatement()
				cs.Items = append(cs.Items, StmtOrDecl{Stmt: stmt})
			}
		} else if p.isTypeKeyword() {
			cs.Items = append(cs.Items, p.parseLocalDeclList(isStatic)...)
		} else {
			stmt := p.parseStatement()
			cs.Items = append(cs.Items, StmtOrDecl{Stmt: stmt})
		}
	}
	p.expect(lexer.RBRACE)
	return cs
}

func (p *Parser) parseLocalDeclList(isStatic bool) []StmtOrDecl {
	base := p.parseTypeSpecInner(false)
	var items []StmtOrDecl
	if p.tok.Type == lexer.SEMICOLON {
		p.advance()
		return items
	}
	for {
		declPos := p.pos()
		ts := base
		vname, ts := p.parseDeclarator(ts)
		if vname == "" {
			p.errorExpected("expected identifier")
			p.skipToSemi()
			return items
		}
		var init Expr
		if p.match(lexer.OP_ASSIGN) {
			init = p.parseInitOrExpr()
			ts = inferArrayLenFromInit(ts, init)
		}
		if (ts.Base == "" || ts.Base == "auto") && init != nil {
			ts = p.inferType(init, ts)
		}
		items = append(items, StmtOrDecl{Decl: &VarDecl{Pos: declPos, Type: ts, Name: vname, Init: init, IsStatic: isStatic}})
		if !p.match(lexer.COMMA) {
			break
		}
	}
	p.expect(lexer.SEMICOLON)
	return items
}

func (p *Parser) parseIfStmt() Stmt {
	ifPos := p.pos()
	p.expect(lexer.KW_IF)
	p.expect(lexer.LPAREN)
	cond := p.parseExpr()
	p.expect(lexer.RPAREN)
	then := p.parseStatement()
	var elseStmt Stmt
	if p.match(lexer.KW_ELSE) {
		elseStmt = p.parseStatement()
	}
	return &IfStmt{Pos: ifPos, Cond: cond, Then: then, Else: elseStmt}
}

func (p *Parser) parseWhileStmt() Stmt {
	whilePos := p.pos()
	p.expect(lexer.KW_WHILE)
	p.expect(lexer.LPAREN)
	cond := p.parseExpr()
	p.expect(lexer.RPAREN)
	body := p.parseStatement()
	return &WhileStmt{Pos: whilePos, Cond: cond, Body: body}
}

func (p *Parser) parseForStmt() Stmt {
	forPos := p.pos()
	p.expect(lexer.KW_FOR)
	p.expect(lexer.LPAREN)

	// init
	var init StmtOrDecl
	if p.isTypeKeyword() {
		ts := p.parseTypeSpec()
		if p.tok.Type == lexer.IDENTIFIER {
			declPos := p.pos()
			vname := p.tok.Value
			p.advance()
			var initExpr Expr
			if p.match(lexer.OP_ASSIGN) {
				initExpr = p.parseInitOrExpr()
			}
			init = StmtOrDecl{Decl: &VarDecl{Pos: declPos, Type: ts, Name: vname, Init: initExpr}}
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
	return &ForStmt{Pos: forPos, Init: init, Cond: cond, Post: post, Body: body}
}

func (p *Parser) parseReturnStmt() Stmt {
	retPos := p.pos()
	p.expect(lexer.KW_RETURN)
	var expr Expr
	if p.tok.Type != lexer.SEMICOLON {
		expr = p.parseExpr()
	}
	p.expect(lexer.SEMICOLON)
	return &ReturnStmt{Pos: retPos, Expr: expr}
}

func (p *Parser) parseTypedef() Node {
	p.advance() // consume 'typedef'
	ts := p.parseTypeSpec()
	p.skipExt()
	alias, ts := p.parseDeclarator(ts)
	if alias == "" {
		p.errorExpected("expected identifier after type in typedef")
		p.skipToSemi()
		return nil
	}
	p.skipExt()
	p.match(lexer.SEMICOLON)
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
	if p.tok.Type == lexer.IDENTIFIER {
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
		bitUnitOff := -1
		bitUnitSize := 0
		bitPos := 0
		for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
			if !p.isTypeKeyword() {
				p.errorExpected("expected field type in struct/union")
				break
			}
			baseFT := p.parseTypeSpecInner(false)
			for {
				ft := baseFT
				fname, ft := p.parseDeclarator(ft)
				if fname == "" && p.tok.Type != lexer.COLON && p.tok.Type != lexer.SEMICOLON && p.tok.Type != lexer.COMMA {
					p.errorExpected("expected field name")
					break
				}
				if p.tok.Type == lexer.COLON {
					p.advance()
					ex := p.parseAssignmentExpr()
					if w, ok := constIntVal(ex); ok {
						ft.BitWidth = int(w)
					}
				}
				if base == "struct" {
					if ft.BitWidth > 0 {
						unitSz := ft.Size
						if unitSz < 1 {
							unitSz = 4
						}
						unitBits := unitSz * 8
						if bitUnitOff < 0 || bitUnitSize != unitSz || bitPos+ft.BitWidth > unitBits {
							align := fieldAlignOf(ft, ts.IsPacked)
							if align > 1 {
								off += (align - (off % align)) % align
							}
							bitUnitOff = off
							bitUnitSize = unitSz
							bitPos = 0
							off += unitSz
						}
						fields = append(fields, FieldDecl{Type: ft, Name: fname, Off: bitUnitOff, BitOff: bitPos})
						bitPos += ft.BitWidth
					} else {
						bitUnitOff = -1
						bitPos = 0
						align := fieldAlignOf(ft, ts.IsPacked)
						if align > 1 {
							off += (align - (off % align)) % align
						}
						if fname == "" && (ft.Base == "struct" || ft.Base == "union") && ft.Pointers == 0 && ft.ArrayLen == 0 {
							for _, sub := range ft.Fields {
								sub.Off += off
								fields = append(fields, sub)
							}
						} else {
							fields = append(fields, FieldDecl{Type: ft, Name: fname, Off: off})
						}
						off += ft.Size
					}
				} else {
					if fname == "" && (ft.Base == "struct" || ft.Base == "union") && ft.Pointers == 0 && ft.ArrayLen == 0 {
						for _, sub := range ft.Fields {
							fields = append(fields, sub)
						}
					} else {
						fields = append(fields, FieldDecl{Type: ft, Name: fname, Off: 0})
					}
					if ft.Size > off {
						off = ft.Size
					}
				}
				if !p.match(lexer.COMMA) {
					break
				}
			}
			p.expect(lexer.SEMICOLON)
		}
		p.expect(lexer.RBRACE)
		ts.Fields = fields
		// Round up total struct size to alignment of largest field
		if base == "struct" && !ts.IsPacked && len(fields) > 0 {
			maxAlign := 1
			for _, f := range fields {
				a := fieldAlignOf(f.Type, false)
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
	} else if ts.Tag != "" {
		if p.structs != nil {
			if existing, ok := p.structs[ts.Tag]; ok {
				return existing
			}
		} else {
			p.structs = make(map[string]TypeSpec)
		}
		p.structs[ts.Tag] = ts
	}
	return ts
}
func fieldAlignOf(ft TypeSpec, packed bool) int {
	if packed {
		return 1
	}
	if ft.Align > 0 {
		return ft.Align
	}
	if ft.Pointers > 0 && ft.ArrayLen == 0 {
		return 8
	}
	if ft.ArrayLen != 0 && ft.ElemSize > 0 {
		a := ft.ElemSize
		if a > 8 {
			a = 8
		}
		return a
	}
	if ft.Base == "struct" || ft.Base == "union" {
		m := 1
		for _, sub := range ft.Fields {
			if sa := fieldAlignOf(sub.Type, ft.IsPacked); sa > m {
				m = sa
			}
		}
		return m
	}
	a := ft.Size
	if a > 8 {
		a = 8
	}
	if a < 1 {
		a = 1
	}
	return a
}

func (p *Parser) parseEnumType() TypeSpec {
	return p.parseEnum()
}

func (p *Parser) parseEnum() TypeSpec {
	p.advance() // consume 'enum'
	tag := ""
	if p.tok.Type == lexer.IDENTIFIER || p.tok.Type == lexer.KW_BOOL {
		tag = p.tok.Value
		p.advance()
	}
	underlying := TypeSpec{Base: "int", Size: 4}
	hasUnderlying := false
	// C23 fixed underlying type: enum Tag : uint8_t { ... }
	if p.tok.Type == lexer.COLON {
		p.advance()
		underlying = p.parseTypeSpec()
		hasUnderlying = true
	} else if tag != "" && p.tok.Type != lexer.LBRACE && p.enumTypes != nil {
		if prev, ok := p.enumTypes[tag]; ok {
			underlying = prev
		}
	}
	if p.tok.Type == lexer.LBRACE {
		p.advance() // consume {
		p.enumVal = 0
		for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
			if p.tok.Type != lexer.IDENTIFIER && p.tok.Type != lexer.KW_TRUE && p.tok.Type != lexer.KW_FALSE {
				p.errorExpected("expected identifier in enum")
				break
			}
			name := p.tok.Value
			p.advance()
			if p.match(lexer.OP_ASSIGN) {
				ex := p.parseAssignmentExpr()
				if v, ok := constIntVal(ex); ok {
					p.enumVal = v
				}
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
		if tag != "" && hasUnderlying {
			if p.enumTypes == nil {
				p.enumTypes = make(map[string]TypeSpec)
			}
			p.enumTypes[tag] = underlying
		}
	}
	return underlying
}

func constIntVal(e Expr) (int64, bool) {
	switch x := e.(type) {
	case *IntegerExpr:
		return x.Value, true
	case *UnaryExpr:
		v, ok := constIntVal(x.Operand)
		if !ok {
			return 0, false
		}
		switch x.Op {
		case "!":
			if v == 0 {
				return 1, true
			}
			return 0, true
		case "-":
			return -v, true
		case "~":
			return ^v, true
		case "+":
			return v, true
		}
	case *BinaryExpr:
		l, lok := constIntVal(x.Left)
		r, rok := constIntVal(x.Right)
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
			return l << uint(r), true
		case ">>":
			return l >> uint(r), true
		case "&":
			return l & r, true
		case "|":
			return l | r, true
		case "^":
			return l ^ r, true
		case "==":
			if l == r {
				return 1, true
			}
			return 0, true
		case "!=":
			if l != r {
				return 1, true
			}
			return 0, true
		case "<":
			if l < r {
				return 1, true
			}
			return 0, true
		case "<=":
			if l <= r {
				return 1, true
			}
			return 0, true
		case ">":
			if l > r {
				return 1, true
			}
			return 0, true
		case ">=":
			if l >= r {
				return 1, true
			}
			return 0, true
		case "&&":
			if l != 0 && r != 0 {
				return 1, true
			}
			return 0, true
		case "||":
			if l != 0 || r != 0 {
				return 1, true
			}
			return 0, true
		}
	case *ConditionalExpr:
		c, ok := constIntVal(x.Cond)
		if !ok {
			return 0, false
		}
		if c != 0 {
			return constIntVal(x.Then)
		}
		return constIntVal(x.Else)
	case *CastExpr:
		return constIntVal(x.Operand)
	}
	return 0, false
}

func (p *Parser) parseSwitchStmt() Stmt {
	swPos := p.pos()
	p.expect(lexer.KW_SWITCH)
	p.expect(lexer.LPAREN)
	cond := p.parseExpr()
	p.expect(lexer.RPAREN)
	p.expect(lexer.LBRACE)
	p.switchDepth++
	var cases []CaseClause
	var defaultStmt Stmt
	var preamble Stmt
	if p.tok.Type != lexer.KW_CASE && p.tok.Type != lexer.KW_DEFAULT && p.tok.Type != lexer.RBRACE {
		preamble = p.parseSwitchBody()
	}
	for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
		if p.tok.Type == lexer.KW_CASE {
			casePos := p.pos()
			p.advance()
			val := p.parseExpr()
			p.expect(lexer.COLON)
			body := p.parseSwitchBody()
			cases = append(cases, CaseClause{Pos: casePos, Value: val, Body: body})
		} else if p.tok.Type == lexer.KW_DEFAULT {
			if defaultStmt != nil {
				p.errorAtToken("multiple default labels in one switch")
			}
			p.advance()
			p.expect(lexer.COLON)
			defaultStmt = p.parseSwitchBody()
		} else {
			if p.tok.Type != lexer.RBRACE {
				p.advance()
			}
		}
	}
	p.switchDepth--
	p.expect(lexer.RBRACE)
	return &SwitchStmt{Pos: swPos, Cond: cond, Cases: cases, Default: defaultStmt, Preamble: preamble}
}

// parseSwitchBody parses statements until case, default, or end of switch.
func (p *Parser) parseSwitchBody() Stmt {
	cs := &CompoundStmt{}
	for p.tok.Type != lexer.KW_CASE && p.tok.Type != lexer.KW_DEFAULT && p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
		for p.tok.Type == lexer.KW_STATIC || p.tok.Type == lexer.KW_EXTENSION || p.tok.Type == lexer.KW_REGISTER {
			p.advance()
		}
		if p.isTypeKeyword() {
			cs.Items = append(cs.Items, p.parseLocalDeclList(false)...)
		} else {
			cs.Items = append(cs.Items, StmtOrDecl{Stmt: p.parseStatement()})
		}
	}
	return cs
}
func (p *Parser) parseDoWhileStmt() Stmt {
	doPos := p.pos()
	p.expect(lexer.KW_DO)
	body := p.parseStatement()
	p.expect(lexer.KW_WHILE)
	p.expect(lexer.LPAREN)
	cond := p.parseExpr()
	p.expect(lexer.RPAREN)
	p.expect(lexer.SEMICOLON)
	return &DoWhileStmt{Pos: doPos, Body: body, Cond: cond}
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

// Compound assignment operator → compound operator string
var compoundOps = map[lexer.TokenType]string{
	lexer.OP_ADD_ASSIGN: "+=",
	lexer.OP_SUB_ASSIGN: "-=",
	lexer.OP_MUL_ASSIGN: "*=",
	lexer.OP_DIV_ASSIGN: "/=",
	lexer.OP_MOD_ASSIGN: "%=",
	lexer.OP_AND_ASSIGN: "&=",
	lexer.OP_OR_ASSIGN:  "|=",
	lexer.OP_XOR_ASSIGN: "^=",
	lexer.OP_SHL_ASSIGN: "<<=",
	lexer.OP_SHR_ASSIGN: ">>=",
}

// parseGccAttributes consumes optional __attribute__((...)) after or before a declaration.
// Unknown attributes are silently skipped.
func (p *Parser) parseGccAttributes() gccAttrs {
	var out gccAttrs
	for p.tok.Type == lexer.KW_ATTRIBUTE {
		p.advance()
		p.expect(lexer.LPAREN) // first (
		p.expect(lexer.LPAREN) // second (
		// Parse comma-separated attribute list
		for p.tok.Type != lexer.RPAREN && p.tok.Type != lexer.EOF {
			if p.tok.Type == lexer.IDENTIFIER || p.tok.Type == lexer.KW_CONST ||
				p.tok.Type == lexer.KW_EXTENSION || p.tok.Type == lexer.KW_ATTRIBUTE {
				attrName := p.tok.Value
				p.advance()
				switch attrName {
				case "constructor", "__constructor__":
					out.IsConstructor = true
				case "destructor", "__destructor__":
					out.IsDestructor = true
				case "weak", "__weak__":
					out.IsWeak = true
				case "packed", "__packed__":
					out.IsPacked = true
				}
				// Check for parenthesized arguments
				if p.tok.Type == lexer.LPAREN {
					p.advance() // skip (
					if (attrName == "alias" || attrName == "__alias__") && p.tok.Type == lexer.STRING {
						out.Alias = p.tok.Value
					} else if (attrName == "aligned" || attrName == "__aligned__") && p.tok.Type == lexer.INTEGER {
						if v, err := strconv.ParseInt(p.tok.Value, 0, 64); err == nil && int(v) > out.Align {
							out.Align = int(v)
						}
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
	return out
}
// parseInitOrExpr parses an initializer: either { expr, ... } or a single expression.
func (p *Parser) parseInitOrExpr() Expr {
	if p.tok.Type == lexer.LBRACE {
		p.advance()
		var items []Expr
		var desigs []InitDesignator
		for p.tok.Type != lexer.RBRACE && p.tok.Type != lexer.EOF {
			var desig InitDesignator
			if p.tok.Type == lexer.OP_DOT {
				p.advance() // consume .
				if p.tok.Type == lexer.IDENTIFIER {
					desig.Field = p.tok.Value
				}
				p.expect(lexer.IDENTIFIER)
				p.expect(lexer.OP_ASSIGN)
				items = append(items, p.parseInitOrExpr())
				desigs = append(desigs, desig)
			} else if p.tok.Type == lexer.LBRACKET {
				p.advance() // consume [
				idxExpr := p.parseExpr()
				p.expect(lexer.RBRACKET)
				p.expect(lexer.OP_ASSIGN)
				if v, ok := constIntVal(idxExpr); ok {
					desig.HasIndex = true
					desig.Index = int(v)
				}
				items = append(items, p.parseInitOrExpr())
				desigs = append(desigs, desig)
			} else if p.tok.Type == lexer.LBRACE {
				items = append(items, p.parseInitOrExpr())
				desigs = append(desigs, desig)
			} else {
				items = append(items, p.parseAssignmentExpr())
				desigs = append(desigs, desig)
			}
			if p.tok.Type == lexer.COMMA {
				p.advance()
			}
		}
		p.expect(lexer.RBRACE)
		return &InitListExpr{Items: items, Designators: desigs}
	}
	return p.parseAssignmentExpr()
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
		left = &BinaryExpr{Op: op, Left: left, Right: right}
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
	case lexer.KW_REAL:
		p.advance()
		return &UnaryExpr{Op: "__real__", Operand: p.parseUnaryExpr()}
	case lexer.KW_IMAG:
		p.advance()
		return &UnaryExpr{Op: "__imag__", Operand: p.parseUnaryExpr()}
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
			if id, ok := left.(*IdentExpr); ok && (id.Name == "__builtin_va_arg" || id.Name == "va_arg") {
				var list Expr
				var ts TypeSpec
				if p.tok.Type != lexer.RPAREN {
					list = p.parseAssignmentExpr()
					p.match(lexer.COMMA)
					ts = p.parseTypeSpec()
					if p.tok.Type == lexer.OP_STAR || p.tok.Type == lexer.LPAREN {
						_, ts = p.parseDeclarator(ts)
					}
				}
				p.expect(lexer.RPAREN)
				left = &VaArgExpr{List: list, Type: ts}
				continue
			}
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
		raw := p.tok.Value
		suf := p.tok.Suffix
		val, err := strconv.ParseInt(raw, 0, 64)
		overflowedSigned64 := false
		if err != nil {
			u, err2 := strconv.ParseUint(raw, 0, 64)
			if err2 != nil {
				p.errorAtToken("invalid integer literal %q", raw)
				val = 0
			} else {
				val = int64(u)
				overflowedSigned64 = true
			}
		}
		isUnsigned := overflowedSigned64 || strings.ContainsAny(suf, "uU")
		isLong := overflowedSigned64 || strings.ContainsAny(suf, "lL")
		if !isLong {
			if isUnsigned {
				if uint64(val) > 0xFFFFFFFF {
					isLong = true
				}
			} else {
				isHexOrOct := strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0X") ||
					strings.HasPrefix(raw, "0b") || strings.HasPrefix(raw, "0B") ||
					(len(raw) > 1 && raw[0] == '0')
				if val > 0x7FFFFFFF || val < -0x80000000 {
					if isHexOrOct && uint64(val) <= 0xFFFFFFFF {
						isUnsigned = true
					} else {
						isLong = true
					}
				}
			}
		}
		p.advance()
		return &IntegerExpr{Value: val, IsUnsigned: isUnsigned, IsLong: isLong}
	case lexer.FLOAT:
		val, err := strconv.ParseFloat(p.tok.Value, 64)
		if err != nil {
			p.errorAtToken("invalid float literal %q", p.tok.Value)
			val = 0
		}
		p.advance()
		return &FloatExpr{Value: val}
	case lexer.IMAG_FLOAT:
		val, err := strconv.ParseFloat(p.tok.Value, 64)
		if err != nil {
			p.errorAtToken("invalid imaginary literal %q", p.tok.Value)
			val = 0
		}
		p.advance()
		return &ImagExpr{Value: val}
	case lexer.KW_GENERIC:
		return p.parseGeneric()
	case lexer.STRING:
		val := p.tok.Value
		p.advance()
		return &StringExpr{Value: val}
	case lexer.WSTRING:
		val := p.tok.Value
		p.advance()
		return &WideStringExpr{Value: val, CharSize: 2}
	case lexer.U32STRING:
		val := p.tok.Value
		p.advance()
		return &WideStringExpr{Value: val, CharSize: 4}
	case lexer.CHAR:
		var val int64
		if len(p.tok.Value) > 0 {
			r, _ := utf8.DecodeRuneInString(p.tok.Value)
			val = int64(r)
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
		idPos := p.pos()
		name := p.tok.Value
		// Check for enum constant
		if p.enums != nil {
			if val, ok := p.enums[name]; ok {
				p.advance()
				return &IntegerExpr{Value: val}
			}
		}
		p.advance()
		return &IdentExpr{Pos: idPos, Name: name}
	case lexer.LPAREN:
		// Check for GNU statement expression ({ ... }) or cast expression (type)expr
		next := p.peekToken()
		if next.Type == lexer.LBRACE {
			p.advance() // consume (
			body := p.parseCompoundStmt()
			p.expect(lexer.RPAREN)
			return &StmtExpr{Body: body}
		}
		if isCastStart(next.Type) || (next.Type == lexer.IDENTIFIER && p.types != nil && isTypedef(p, next.Value)) {
			// Consume '(' and parse the type specifier
			p.advance() // consume (
			ts := p.parseTypeSpec()
			if p.tok.Type == lexer.OP_STAR || p.tok.Type == lexer.LPAREN {
				_, ts = p.parseDeclarator(ts)
			}
			if p.tok.Type == lexer.RPAREN {
				p.advance() // consume )
				if p.tok.Type == lexer.LBRACE {
					return &CastExpr{Type: ts, Operand: p.parseInitOrExpr()}
				}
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

func (p *Parser) parseGeneric() Expr {
	p.advance()
	p.expect(lexer.LPAREN)
	g := &GenericExpr{Ctrl: p.parseAssignmentExpr()}
	for p.match(lexer.COMMA) {
		if p.tok.Type == lexer.KW_DEFAULT {
			p.advance()
			p.expect(lexer.COLON)
			g.Default = p.parseAssignmentExpr()
			continue
		}
		if p.isTypeKeyword() {
			ts := p.parseTypeSpec()
			p.expect(lexer.COLON)
			ex := p.parseAssignmentExpr()
			g.Assocs = append(g.Assocs, GenericAssoc{Type: ts, Expr: ex})
			continue
		}
		p.parseAssignmentExpr()
	}
	p.expect(lexer.RPAREN)
	return g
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