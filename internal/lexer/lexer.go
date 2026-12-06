// Package lexer tokenizes C source code into tokens.
// It implements a hand-written lexer that produces tokens
// for a small subset of C (no preprocessor, no stdlib).
package lexer

import (
	"fmt"
	"unicode"
)

// TokenType categorises the kind of token.
type TokenType int

const (
	// Special tokens
	EOF TokenType = iota
	ERROR
	IDENTIFIER
	INTEGER
	FLOAT
	IMAG_FLOAT
	STRING
	WSTRING   // L"..." or u"..." (UTF-16)
	U32STRING // U"..." (UTF-32)
	CHAR

	// Keywords
	KW_INT
	KW_VOID
	KW_IF
	KW_ELSE
	KW_WHILE
	KW_FOR
	KW_RETURN
	KW_SIZEOF
	KW_EXTERN
	KW_STATIC
	KW_BREAK
	KW_CONTINUE
	KW_DO
	KW_SWITCH
	KW_CASE
	KW_DEFAULT
	KW_GOTO
	KW_ENUM
	KW_STRUCT
	KW_UNION
	KW_TYPEDEF
	KW_CHAR
	KW_SHORT
	KW_LONG
	KW_UNSIGNED
	KW_SIGNED
	KW_CONST
	KW_BOOL
	KW_TRUE
	KW_FALSE
	KW_AUTO
	KW_RESTRICT
	KW_VOLATILE
	KW_INLINE
	KW_NULLPTR
	KW_TYPEOF
	KW_TYPEOF_UNQUAL
	KW_STATIC_ASSERT
	KW_ALIGNOF
	KW_ALIGNAS
	KW_NORETURN
	KW_CONSTEXPR
	KW_GENERIC
	KW_BITINT
	KW_EXTENSION
	KW_ATTRIBUTE
	KW_ASM
	KW_FLOAT
	KW_DOUBLE
	KW_REGISTER
	KW_THREAD_LOCAL
	KW_ATOMIC
	KW_COMPLEX
	KW_INT128
	KW_UINT128
	KW_REAL
	KW_IMAG

	// Operators
	OP_PLUS
	OP_MINUS
	OP_STAR
	OP_SLASH
	OP_PERCENT
	OP_EQ
	OP_NE
	OP_LT
	OP_GT
	OP_LE
	OP_GE
	OP_ASSIGN
	OP_AND        // &
	OP_OR         // |
	OP_XOR        // ^
	OP_TILDE      // ~
	OP_NOT        // !
	OP_LAND       // &&
	OP_LOR        // ||
	OP_INC        // ++
	OP_DEC        // --
	OP_ARROW      // ->
	OP_DOT        // .
	OP_ADD_ASSIGN  // +=
	OP_SUB_ASSIGN  // -=
	OP_MUL_ASSIGN  // *=
	OP_DIV_ASSIGN  // /=
	OP_MOD_ASSIGN  // %=
	OP_AND_ASSIGN  // &=
	OP_OR_ASSIGN   // |=
	OP_XOR_ASSIGN  // ^=
	OP_SHL        // <<
	OP_SHR        // >>
	OP_SHL_ASSIGN  // <<=
	OP_SHR_ASSIGN  // >>=

	// Punctuation
	LPAREN
	RPAREN
	LBRACKET
	RBRACKET
	LBRACE
	RBRACE
	SEMICOLON
	COMMA
	COLON
	QUESTION
)

// Token represents a single lexical token.
type Token struct {
	Type   TokenType
	Value  string
	Suffix string
	Line   int
	Col    int
}

func (t Token) String() string {
	return fmt.Sprintf("%s(%q)@%d:%d", TokenTypeName(t.Type), t.Value, t.Line, t.Col)
}

var keywords = map[string]TokenType{
	"int":      KW_INT,
	"void":     KW_VOID,
	"if":       KW_IF,
	"else":     KW_ELSE,
	"while":    KW_WHILE,
	"for":      KW_FOR,
	"return":   KW_RETURN,
	"sizeof":   KW_SIZEOF,
	"extern":   KW_EXTERN,
	"static":   KW_STATIC,
	"break":    KW_BREAK,
	"continue": KW_CONTINUE,
	"do":       KW_DO,
	"switch":   KW_SWITCH,
	"case":     KW_CASE,
	"default":  KW_DEFAULT,
	"goto":     KW_GOTO,
	"enum":     KW_ENUM,
	"struct":   KW_STRUCT,
	"union":    KW_UNION,
	"typedef":  KW_TYPEDEF,
	"char":     KW_CHAR,
	"short":    KW_SHORT,
	"long":     KW_LONG,
	"unsigned": KW_UNSIGNED,
	"signed":   KW_SIGNED,
	"const":    KW_CONST,
	"_Bool":    KW_BOOL,
	"bool":     KW_BOOL,
	"true":     KW_TRUE,
	"false":    KW_FALSE,
	"auto":     KW_AUTO,
	"restrict": KW_RESTRICT,
	"volatile": KW_VOLATILE,
	"inline":   KW_INLINE,
	"nullptr":  KW_NULLPTR,
	"typeof":   KW_TYPEOF,
	"__typeof": KW_TYPEOF,
	"__typeof__": KW_TYPEOF,
	"typeof_unqual": KW_TYPEOF_UNQUAL,
	"_Static_assert": KW_STATIC_ASSERT,
	"static_assert":  KW_STATIC_ASSERT,
	"_Alignof": KW_ALIGNOF,
	"alignof":  KW_ALIGNOF,
	"__alignof": KW_ALIGNOF,
	"__alignof__": KW_ALIGNOF,
	"_Alignas": KW_ALIGNAS,
	"alignas":  KW_ALIGNAS,
	"_Noreturn": KW_NORETURN,
	"constexpr": KW_CONSTEXPR,
	"_Generic": KW_GENERIC,
	"_BitInt":  KW_BITINT,
	"__extension__": KW_EXTENSION,
	"__attribute__": KW_ATTRIBUTE,
	"asm":           KW_ASM,
	"__asm__":       KW_ASM,
	"float":         KW_FLOAT,
	"double":        KW_DOUBLE,
	"register":      KW_REGISTER,
	"_Thread_local": KW_THREAD_LOCAL,
	"thread_local":  KW_THREAD_LOCAL,
	"__thread":      KW_THREAD_LOCAL,
	"_Atomic":       KW_ATOMIC,
	"_Complex":      KW_COMPLEX,
	"__complex__":   KW_COMPLEX,
	"_Imaginary":    KW_COMPLEX,
	"__int128":      KW_INT128,
	"__int128_t":    KW_INT128,
	"__uint128_t":   KW_UINT128,
	"__real__":      KW_REAL,
	"__imag__":      KW_IMAG,
}

// TokenTypeName returns the name of a token type for error messages.
func TokenTypeName(tt TokenType) string {
	names := map[TokenType]string{
		EOF: "EOF", ERROR: "ERROR",
		IDENTIFIER: "IDENTIFIER", INTEGER: "INTEGER", FLOAT: "FLOAT", IMAG_FLOAT: "IMAG_FLOAT",
		STRING: "STRING", WSTRING: "WSTRING", U32STRING: "U32STRING", CHAR: "CHAR",
		KW_INT: "KW_INT", KW_VOID: "KW_VOID",
		KW_IF: "KW_IF", KW_ELSE: "KW_ELSE",
		KW_WHILE: "KW_WHILE", KW_FOR: "KW_FOR",
		KW_RETURN: "KW_RETURN", KW_SIZEOF: "KW_SIZEOF",
		KW_EXTERN: "KW_EXTERN", KW_STATIC: "KW_STATIC",
		KW_BREAK: "KW_BREAK", KW_CONTINUE: "KW_CONTINUE",
		KW_DO: "KW_DO", KW_SWITCH: "KW_SWITCH",
		KW_CASE: "KW_CASE", KW_DEFAULT: "KW_DEFAULT",
		KW_GOTO: "KW_GOTO", KW_ENUM: "KW_ENUM",
		KW_STRUCT: "KW_STRUCT", KW_UNION: "KW_UNION", KW_TYPEDEF: "KW_TYPEDEF",
		KW_CHAR: "KW_CHAR", KW_SHORT: "KW_SHORT",
		KW_LONG: "KW_LONG", KW_UNSIGNED: "KW_UNSIGNED",
		KW_SIGNED: "KW_SIGNED", KW_CONST: "KW_CONST",
		KW_BOOL: "KW_BOOL", KW_TRUE: "KW_TRUE", KW_FALSE: "KW_FALSE",
		KW_AUTO: "KW_AUTO", KW_RESTRICT: "KW_RESTRICT", KW_VOLATILE: "KW_VOLATILE", KW_INLINE: "KW_INLINE",
		KW_NULLPTR: "KW_NULLPTR", KW_TYPEOF: "KW_TYPEOF", KW_TYPEOF_UNQUAL: "KW_TYPEOF_UNQUAL",
		KW_STATIC_ASSERT: "KW_STATIC_ASSERT", KW_ALIGNOF: "KW_ALIGNOF", KW_ALIGNAS: "KW_ALIGNAS",
		KW_NORETURN: "KW_NORETURN", KW_CONSTEXPR: "KW_CONSTEXPR", KW_GENERIC: "KW_GENERIC", KW_BITINT: "KW_BITINT",
		KW_EXTENSION: "KW_EXTENSION", KW_ATTRIBUTE: "KW_ATTRIBUTE", KW_ASM: "KW_ASM",
		KW_FLOAT: "KW_FLOAT", KW_DOUBLE: "KW_DOUBLE", KW_REGISTER: "KW_REGISTER",
		KW_THREAD_LOCAL: "KW_THREAD_LOCAL", KW_ATOMIC: "KW_ATOMIC", KW_COMPLEX: "KW_COMPLEX",
		KW_INT128: "KW_INT128", KW_UINT128: "KW_UINT128", KW_REAL: "KW_REAL", KW_IMAG: "KW_IMAG",
		OP_PLUS: "+", OP_MINUS: "-", OP_STAR: "*", OP_SLASH: "/", OP_PERCENT: "%",
		OP_EQ: "==", OP_NE: "!=", OP_LT: "<", OP_GT: ">", OP_LE: "<=", OP_GE: ">=",
		OP_ASSIGN: "=", OP_AND: "&", OP_OR: "|", OP_XOR: "^", OP_TILDE: "~", OP_NOT: "!",
		OP_LAND: "&&", OP_LOR: "||", OP_INC: "++", OP_DEC: "--", OP_ARROW: "->", OP_DOT: ".",
		OP_ADD_ASSIGN: "+=", OP_SUB_ASSIGN: "-=", OP_MUL_ASSIGN: "*=", OP_DIV_ASSIGN: "/=",
		OP_MOD_ASSIGN: "%=", OP_AND_ASSIGN: "&=", OP_OR_ASSIGN: "|=", OP_XOR_ASSIGN: "^=",
		OP_SHL: "<<", OP_SHR: ">>",
		OP_SHL_ASSIGN: "<<=", OP_SHR_ASSIGN: ">>=",
		LPAREN: "(", RPAREN: ")", LBRACKET: "[", RBRACKET: "]",
		LBRACE: "{", RBRACE: "}", SEMICOLON: ";", COMMA: ",",
		COLON: ":", QUESTION: "?",
	}
	if n, ok := names[tt]; ok {
		return n
	}
	return fmt.Sprintf("TOKEN(%d)", tt)
}

// Lexer holds the input source and scanning state.
type Lexer struct {
	src    []rune
	pos    int
	line   int
	col    int
	errors []string
}

// New creates a new Lexer for the given source string.
func New(src string) *Lexer {
	return &Lexer{
		src:  []rune(src),
		pos:  0,
		line: 1,
		col:  1,
	}
}

// Errors returns any errors accumulated during lexing.
func (l *Lexer) Errors() []string { return l.errors }

// Next returns the next token from the input.
func (l *Lexer) Next() Token {
	l.skipWhitespaceAndComments()
	if l.pos >= len(l.src) {
		return l.makeToken(EOF, "")
	}

	ch := l.peek()
	if ch == '"' {
		return l.lexStringKind(STRING)
	}
	if ch == '\'' {
		return l.lexChar()
	}
	// Wide / UTF string & char literal prefixes: u8"...", L"...", u"...", U"...", L'...', u'...', U'...'
	if ch == 'u' && l.pos+2 < len(l.src) && l.src[l.pos+1] == '8' && (l.src[l.pos+2] == '"' || l.src[l.pos+2] == '\'') {
		l.advance()
		l.advance()
		if l.peek() == '"' {
			return l.lexStringKind(STRING)
		}
		return l.lexChar()
	}
	if (ch == 'L' || ch == 'u' || ch == 'U') && l.pos+1 < len(l.src) && (l.src[l.pos+1] == '"' || l.src[l.pos+1] == '\'') {
		prefix := l.advance()
		if l.peek() == '"' {
			if prefix == 'U' {
				return l.lexStringKind(U32STRING)
			}
			return l.lexStringKind(WSTRING)
		}
		return l.lexChar()
	}
	if unicode.IsLetter(ch) || ch == '_' {
		return l.lexIdentifier()
	}
	if unicode.IsDigit(ch) || (ch == '.' && l.pos+1 < len(l.src) && unicode.IsDigit(l.src[l.pos+1])) {
		return l.lexNumber()
	}
	return l.lexOperatorOrPunct()
}

// PeekToken returns the next token without consuming it.
func (l *Lexer) PeekToken() Token {
	pos, line, col, errLen := l.pos, l.line, l.col, len(l.errors)
	tok := l.Next()
	l.pos, l.line, l.col = pos, line, col
	l.errors = l.errors[:errLen]
	return tok
}

func (l *Lexer) peek() rune {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *Lexer) advance() rune {
	if l.pos >= len(l.src) {
		return 0
	}
	ch := l.src[l.pos]
	l.pos++
	if ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return ch
}

func (l *Lexer) makeToken(tt TokenType, val string) Token {
	return Token{Type: tt, Value: val, Line: l.line, Col: l.col}
}

func (l *Lexer) addError(format string, args ...interface{}) {
	l.errors = append(l.errors, fmt.Sprintf("%d:%d: %s", l.line, l.col, fmt.Sprintf(format, args...)))
}

func (l *Lexer) skipWhitespaceAndComments() {
	for l.pos < len(l.src) {
		ch := l.peek()
		if ch == '\ufeff' { // UTF-8 BOM
			l.advance()
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			l.advance()
			continue
		}
		if ch == '#' {
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.advance()
			}
			continue
		}
		// Single-line comment
		if ch == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/' {
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.advance()
			}
			continue
		}
		// Multi-line comment
		if ch == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '*' {
			startLine, startCol := l.line, l.col
			l.advance() // skip /
			l.advance() // skip *
			closed := false
			for l.pos < len(l.src) {
				if l.src[l.pos] == '*' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/' {
					l.advance() // skip *
					l.advance() // skip /
					closed = true
					break
				}
				l.advance()
			}
			if !closed {
				l.errors = append(l.errors, fmt.Sprintf("%d:%d: unterminated block comment", startLine, startCol))
			}
			continue
		}
		break
	}
}

func (l *Lexer) lexIdentifier() Token {
	start := l.pos
	for l.pos < len(l.src) {
		ch := l.peek()
		if unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '_' {
			l.advance()
		} else {
			break
		}
	}
	word := string(l.src[start:l.pos])
	if kw, ok := keywords[word]; ok {
		return l.makeToken(kw, word)
	}
	return l.makeToken(IDENTIFIER, word)
}

func (l *Lexer) lexNumber() Token {
	start := l.pos
	isFloat := false
	if l.peek() == '.' {
		isFloat = true
		l.advance()
		for l.pos < len(l.src) && unicode.IsDigit(l.peek()) {
			l.advance()
		}
	} else {
		for l.pos < len(l.src) && unicode.IsDigit(l.peek()) {
			l.advance()
		}
		if l.pos-start == 1 && l.src[start] == '0' && l.pos < len(l.src) &&
			(l.peek() == 'x' || l.peek() == 'X') {
			l.advance()
			hexDigits := 0
			for l.pos < len(l.src) {
				ch := l.peek()
				if unicode.IsDigit(ch) || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F') {
					l.advance()
					hexDigits++
				} else {
					break
				}
			}
			if l.peek() == '.' || l.peek() == 'p' || l.peek() == 'P' {
				isFloat = true
				if l.peek() == '.' {
					l.advance()
					for l.pos < len(l.src) {
						ch := l.peek()
						if unicode.IsDigit(ch) || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F') {
							l.advance()
						} else {
							break
						}
					}
				}
				if l.peek() == 'p' || l.peek() == 'P' {
					l.advance()
					if l.peek() == '+' || l.peek() == '-' {
						l.advance()
					}
					for l.pos < len(l.src) && unicode.IsDigit(l.peek()) {
						l.advance()
					}
				}
			}
			if isFloat {
				end := l.pos
				l.consumeFloatSuffix()
				return l.makeToken(FLOAT, string(l.src[start:end]))
			}
		}
		if l.pos-start == 1 && l.src[start] == '0' && l.pos < len(l.src) &&
			(l.peek() == 'b' || l.peek() == 'B') && !isFloat {
			l.advance()
			for l.pos < len(l.src) {
				ch := l.peek()
				if ch == '0' || ch == '1' {
					l.advance()
				} else {
					break
				}
			}
		}
		if l.peek() == '.' {
			isFloat = true
			l.advance()
			for l.pos < len(l.src) && unicode.IsDigit(l.peek()) {
				l.advance()
			}
		}
	}
	if l.peek() == 'e' || l.peek() == 'E' {
		isFloat = true
		l.advance()
		if l.peek() == '+' || l.peek() == '-' {
			l.advance()
		}
		for l.pos < len(l.src) && unicode.IsDigit(l.peek()) {
			l.advance()
		}
	}
	if isFloat {
		end := l.pos
		isImag := l.consumeFloatSuffix()
		if isImag {
			return l.makeToken(IMAG_FLOAT, string(l.src[start:end]))
		}
		return l.makeToken(FLOAT, string(l.src[start:end]))
	}
	digitsEnd := l.pos
	isImag := false
	for l.pos < len(l.src) {
		ch := l.peek()
		if ch == 'u' || ch == 'U' || ch == 'l' || ch == 'L' {
			l.advance()
		} else if ch == 'i' || ch == 'I' || ch == 'j' || ch == 'J' {
			isImag = true
			l.advance()
		} else {
			break
		}
	}
	if isImag {
		return l.makeToken(IMAG_FLOAT, string(l.src[start:digitsEnd]))
	}
	tok := l.makeToken(INTEGER, string(l.src[start:digitsEnd]))
	if l.pos > digitsEnd {
		tok.Suffix = string(l.src[digitsEnd:l.pos])
	}
	return tok
}

func (l *Lexer) consumeFloatSuffix() bool {
	isImag := false
	for l.pos < len(l.src) {
		ch := l.peek()
		if ch == 'f' || ch == 'F' || ch == 'l' || ch == 'L' {
			l.advance()
		} else if ch == 'i' || ch == 'I' || ch == 'j' || ch == 'J' {
			isImag = true
			l.advance()
		} else {
			break
		}
	}
	return isImag
}

func (l *Lexer) lexStringKind(kind TokenType) Token {
	l.advance() // skip opening "
	var result []rune
	for l.pos < len(l.src) {
		ch := l.peek()
		if ch == '"' {
			l.advance()
			// String literal concatenation: skip whitespace and check for adjacent "string"
			savedPos, savedLine, savedCol := l.pos, l.line, l.col
			for l.pos < len(l.src) {
				ws := l.peek()
				if ws == ' ' || ws == '\t' || ws == '\n' || ws == '\r' {
					l.advance()
				} else {
					break
				}
			}
			// Also allow adjacent prefixed string (e.g. L"a" L"b" or u8"a" "b")
			if l.pos+2 < len(l.src) && l.src[l.pos] == 'u' && l.src[l.pos+1] == '8' && l.src[l.pos+2] == '"' {
				l.advance()
				l.advance()
			} else if l.pos+1 < len(l.src) && (l.src[l.pos] == 'L' || l.src[l.pos] == 'u' || l.src[l.pos] == 'U') && l.src[l.pos+1] == '"' {
				p := l.advance()
				if kind == STRING {
					if p == 'U' {
						kind = U32STRING
					} else {
						kind = WSTRING
					}
				}
			}
			if l.pos < len(l.src) && l.peek() == '"' {
				l.advance() // skip opening " of next string
				continue    // continue reading into result
			}
			// Not a concatenated string — restore position and return
			l.pos, l.line, l.col = savedPos, savedLine, savedCol
			return l.makeToken(kind, string(result))
		}
		if ch == '\\' {
			result = append(result, l.lexEscape())
			continue
		}
		if ch == '\n' {
			l.addError("newline in string literal")
			break
		}
		result = append(result, ch)
		l.advance()
	}
	l.addError("unterminated string literal")
	return l.makeToken(ERROR, string(result))
}

func isHexDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}

func hexVal(r rune) rune {
	switch {
	case r >= '0' && r <= '9':
		return r - '0'
	case r >= 'a' && r <= 'f':
		return r - 'a' + 10
	case r >= 'A' && r <= 'F':
		return r - 'A' + 10
	}
	return 0
}

// lexEscape parses a C escape sequence starting at '\'.
func (l *Lexer) lexEscape() rune {
	l.advance() // skip '\'
	if l.pos >= len(l.src) {
		return '\\'
	}
	esc := l.advance()
	switch esc {
	case 'a':
		return '\a'
	case 'b':
		return '\b'
	case 'f':
		return '\f'
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	case 'v':
		return '\v'
	case '\\':
		return '\\'
	case '\'':
		return '\''
	case '"':
		return '"'
	case '?':
		return '?'
	case 'x':
		var val rune
		digits := 0
		for l.pos < len(l.src) && isHexDigit(l.peek()) && digits < 2 {
			val = val*16 + hexVal(l.advance())
			digits++
		}
		return val
	default:
		if esc >= '0' && esc <= '7' {
			val := esc - '0'
			for i := 0; i < 2 && l.pos < len(l.src); i++ {
				nxt := l.peek()
				if nxt >= '0' && nxt <= '7' {
					val = val*8 + (l.advance() - '0')
				} else {
					break
				}
			}
			return val & 0xFF
		}
		return esc
	}
}

func (l *Lexer) lexChar() Token {
	l.advance() // skip opening '
	if l.pos >= len(l.src) {
		l.addError("unterminated char literal")
		return l.makeToken(ERROR, "")
	}
	ch := l.peek()
	var val rune
	if ch == '\\' {
		val = l.lexEscape()
	} else {
		val = ch
		l.advance()
	}
	if l.peek() != '\'' {
		l.addError("expected closing quote in char literal")
		return l.makeToken(ERROR, string(val))
	}
	l.advance() // skip closing '
	return l.makeToken(CHAR, string(rune(val)))
}

func (l *Lexer) lexOperatorOrPunct() Token {
	ch := l.advance()
	switch ch {
	case '+':
		if l.peek() == '+' {
			l.advance()
			return l.makeToken(OP_INC, "++")
		}
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_ADD_ASSIGN, "+=")
		}
		return l.makeToken(OP_PLUS, "+")
	case '-':
		if l.peek() == '-' {
			l.advance()
			return l.makeToken(OP_DEC, "--")
		}
		if l.peek() == '>' {
			l.advance()
			return l.makeToken(OP_ARROW, "->")
		}
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_SUB_ASSIGN, "-=")
		}
		return l.makeToken(OP_MINUS, "-")
	case '*':
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_MUL_ASSIGN, "*=")
		}
		return l.makeToken(OP_STAR, "*")
	case '/':
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_DIV_ASSIGN, "/=")
		}
		return l.makeToken(OP_SLASH, "/")
	case '%':
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_MOD_ASSIGN, "%=")
		}
		return l.makeToken(OP_PERCENT, "%")
	case '=':
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_EQ, "==")
		}
		return l.makeToken(OP_ASSIGN, "=")
	case '!':
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_NE, "!=")
		}
		return l.makeToken(OP_NOT, "!")
	case '<':
		if l.peek() == '<' {
			l.advance()
			if l.peek() == '=' {
				l.advance()
				return l.makeToken(OP_SHL_ASSIGN, "<<=")
			}
			return l.makeToken(OP_SHL, "<<")
		}
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_LE, "<=")
		}
		return l.makeToken(OP_LT, "<")
	case '>':
		if l.peek() == '>' {
			l.advance()
			if l.peek() == '=' {
				l.advance()
				return l.makeToken(OP_SHR_ASSIGN, ">>=")
			}
			return l.makeToken(OP_SHR, ">>")
		}
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_GE, ">=")
		}
		return l.makeToken(OP_GT, ">")
	case '&':
		if l.peek() == '&' {
			l.advance()
			return l.makeToken(OP_LAND, "&&")
		}
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_AND_ASSIGN, "&=")
		}
		return l.makeToken(OP_AND, "&")
	case '|':
		if l.peek() == '|' {
			l.advance()
			return l.makeToken(OP_LOR, "||")
		}
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_OR_ASSIGN, "|=")
		}
		return l.makeToken(OP_OR, "|")
	case '^':
		if l.peek() == '=' {
			l.advance()
			return l.makeToken(OP_XOR_ASSIGN, "^=")
		}
		return l.makeToken(OP_XOR, "^")
	case '~':
		return l.makeToken(OP_TILDE, "~")
	case '.':
		return l.makeToken(OP_DOT, ".")
	case '(':
		return l.makeToken(LPAREN, "(")
	case ')':
		return l.makeToken(RPAREN, ")")
	case '[':
		return l.makeToken(LBRACKET, "[")
	case ']':
		return l.makeToken(RBRACKET, "]")
	case '{':
		return l.makeToken(LBRACE, "{")
	case '}':
		return l.makeToken(RBRACE, "}")
	case ';':
		return l.makeToken(SEMICOLON, ";")
	case ',':
		return l.makeToken(COMMA, ",")
	case ':':
		return l.makeToken(COLON, ":")
	case '?':
		return l.makeToken(QUESTION, "?")
	default:
		l.addError("unexpected character %c (0x%x)", ch, ch)
		return l.makeToken(ERROR, string(ch))
	}
}
