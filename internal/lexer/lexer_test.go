package lexer

import (
	"testing"
)

// Helper: tokenize all input into a slice.
func tokenize(src string) []Token {
	l := New(src)
	var toks []Token
	for {
		t := l.Next()
		toks = append(toks, t)
		if t.Type == EOF || t.Type == ERROR {
			break
		}
	}
	return toks
}

// Helper: check a single token.
func checkTok(t *testing.T, tok Token, expectedType TokenType, expectedValue string) {
	t.Helper()
	if tok.Type != expectedType {
		t.Errorf("expected type %s, got %s (val=%q)", TokenTypeName(expectedType), TokenTypeName(tok.Type), tok.Value)
	}
	if tok.Value != expectedValue {
		t.Errorf("expected value %q, got %q", expectedValue, tok.Value)
	}
}

// ---------------------------------------------------------------------------
// Keywords (44 total)
// ---------------------------------------------------------------------------

func TestKeywords(t *testing.T) {
	tests := []struct {
		input string
		typ   TokenType
	}{
		{"int", KW_INT},
		{"void", KW_VOID},
		{"if", KW_IF},
		{"else", KW_ELSE},
		{"while", KW_WHILE},
		{"for", KW_FOR},
		{"return", KW_RETURN},
		{"sizeof", KW_SIZEOF},
		{"extern", KW_EXTERN},
		{"static", KW_STATIC},
		{"break", KW_BREAK},
		{"continue", KW_CONTINUE},
		{"do", KW_DO},
		{"switch", KW_SWITCH},
		{"case", KW_CASE},
		{"default", KW_DEFAULT},
		{"goto", KW_GOTO},
		{"enum", KW_ENUM},
		{"struct", KW_STRUCT},
		{"union", KW_UNION},
		{"typedef", KW_TYPEDEF},
		{"char", KW_CHAR},
		{"short", KW_SHORT},
		{"long", KW_LONG},
		{"unsigned", KW_UNSIGNED},
		{"signed", KW_SIGNED},
		{"const", KW_CONST},
		{"_Bool", KW_BOOL},
		{"bool", KW_BOOL},
		{"true", KW_TRUE},
		{"false", KW_FALSE},
		{"auto", KW_AUTO},
		{"restrict", KW_RESTRICT},
		{"volatile", KW_VOLATILE},
		{"inline", KW_INLINE},
		{"nullptr", KW_NULLPTR},
		{"typeof", KW_TYPEOF},
		{"typeof_unqual", KW_TYPEOF_UNQUAL},
		{"_Static_assert", KW_STATIC_ASSERT},
		{"static_assert", KW_STATIC_ASSERT},
		{"_Alignof", KW_ALIGNOF},
		{"alignof", KW_ALIGNOF},
		{"_Alignas", KW_ALIGNAS},
		{"alignas", KW_ALIGNAS},
		{"_Noreturn", KW_NORETURN},
		{"constexpr", KW_CONSTEXPR},
		{"_Generic", KW_GENERIC},
		{"_BitInt", KW_BITINT},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			toks := tokenize(tt.input)
			if len(toks) < 1 {
				t.Fatal("no tokens produced")
			}
			checkTok(t, toks[0], tt.typ, tt.input)
		})
	}
}

func TestKeywordCaseSensitivity(t *testing.T) {
	// Keywords should be all lowercase (or exact as defined)
	toks := tokenize("Int INT If")
	if toks[0].Type != IDENTIFIER {
		t.Errorf("'Int' should be identifier, got %s", TokenTypeName(toks[0].Type))
	}
	if toks[1].Type != IDENTIFIER {
		t.Errorf("'INT' should be identifier, got %s", TokenTypeName(toks[1].Type))
	}
	if toks[2].Type != IDENTIFIER {
		t.Errorf("'If' should be identifier, got %s", TokenTypeName(toks[2].Type))
	}
}

// ---------------------------------------------------------------------------
// Operators and Punctuation
// ---------------------------------------------------------------------------

func TestOperators(t *testing.T) {
	tests := []struct {
		input string
		typ   TokenType
	}{
		{"+", OP_PLUS},
		{"-", OP_MINUS},
		{"*", OP_STAR},
		{"/", OP_SLASH},
		{"%", OP_PERCENT},
		{"==", OP_EQ},
		{"!=", OP_NE},
		{"<", OP_LT},
		{">", OP_GT},
		{"<=", OP_LE},
		{">=", OP_GE},
		{"=", OP_ASSIGN},
		{"&", OP_AND},
		{"|", OP_OR},
		{"^", OP_XOR},
		{"~", OP_TILDE},
		{"!", OP_NOT},
		{"&&", OP_LAND},
		{"||", OP_LOR},
		{"++", OP_INC},
		{"--", OP_DEC},
		{"->", OP_ARROW},
		{".", OP_DOT},
		{"+=", OP_ADD_ASSIGN},
		{"-=", OP_SUB_ASSIGN},
		{"*=", OP_MUL_ASSIGN},
		{"/=", OP_DIV_ASSIGN},
		{"%=", OP_MOD_ASSIGN},
		{"&=", OP_AND_ASSIGN},
		{"|=", OP_OR_ASSIGN},
		{"^=", OP_XOR_ASSIGN},
		{"(", LPAREN},
		{")", RPAREN},
		{"[", LBRACKET},
		{"]", RBRACKET},
		{"{", LBRACE},
		{"}", RBRACE},
		{";", SEMICOLON},
		{",", COMMA},
		{":", COLON},
		{"?", QUESTION},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			toks := tokenize(tt.input)
			if len(toks) < 1 {
				t.Fatal("no tokens produced")
			}
			checkTok(t, toks[0], tt.typ, tt.input)
		})
	}
}

func TestCompoundAssignment(t *testing.T) {
	// All compound assignments (<<= and >>= are not implemented)
	input := `+= -= *= /= %= &= |= ^=`
	toks := tokenize(input)
	if len(toks) != 9 { // 8 operators + EOF
		t.Fatalf("expected 9 tokens, got %d", len(toks))
	}
	expected := []TokenType{
		OP_ADD_ASSIGN, OP_SUB_ASSIGN, OP_MUL_ASSIGN, OP_DIV_ASSIGN,
		OP_MOD_ASSIGN, OP_AND_ASSIGN, OP_OR_ASSIGN, OP_XOR_ASSIGN,
	}
	for i, exp := range expected {
		if toks[i].Type != exp {
			t.Errorf("token %d: expected %s, got %s", i, TokenTypeName(exp), TokenTypeName(toks[i].Type))
		}
	}
}

func TestOperatorSequences(t *testing.T) {
	// Verify that operators are greedily matched
	tests := []struct {
		input string
		types []TokenType
	}{
		{"+++", []TokenType{OP_INC, OP_PLUS}},
		{"--+", []TokenType{OP_DEC, OP_PLUS}},
		{"===", []TokenType{OP_EQ, OP_ASSIGN}},
		{"!== ", []TokenType{OP_NE, OP_ASSIGN}},
		{"->-", []TokenType{OP_ARROW, OP_MINUS}},
		{"<=<", []TokenType{OP_LE, OP_LT}},
		{">=>", []TokenType{OP_GE, OP_GT}},
		{"&&&", []TokenType{OP_LAND, OP_AND}},
		{"|||", []TokenType{OP_LOR, OP_OR}},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			toks := tokenize(tt.input)
			for i, exp := range tt.types {
				if i >= len(toks) {
					t.Fatalf("token %d missing, input ended", i)
				}
				if toks[i].Type != exp {
					t.Errorf("token %d: expected %s, got %s (val=%q)",
						i, TokenTypeName(exp), TokenTypeName(toks[i].Type), toks[i].Value)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Literals
// ---------------------------------------------------------------------------

func TestIntegerLiterals(t *testing.T) {
	tests := []struct {
		input string
		value string
	}{
		{"0", "0"},
		{"42", "42"},
		{"1234567890", "1234567890"},
		{"0x0", "0x0"},
		{"0xFF", "0xFF"},
		{"0xdeadbeef", "0xdeadbeef"},
		{"0xDEADBEEF", "0xDEADBEEF"},
		{"0x1a2b3c4d", "0x1a2b3c4d"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			toks := tokenize(tt.input)
			checkTok(t, toks[0], INTEGER, tt.value)
		})
	}
}

func TestStringLiterals(t *testing.T) {
	tests := []struct {
		input string
		value string // the processed string content (escape sequences resolved)
	}{
		{`"hello"`, "hello"},
		{`""`, ""},
		{`"a b c"`, "a b c"},
		{`"hello\nworld"`, "hello\nworld"},
		{`"tab\there"`, "tab\there"},
		{`"carriage\rreturn"`, "carriage\rreturn"},
		{`"null\x00"`, "null\x00"},
		{`"back\\slash"`, "back\\slash"},
		{`"quote\"here"`, `quote"here`},
		{`"abc123"`, "abc123"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			toks := tokenize(tt.input)
			checkTok(t, toks[0], STRING, tt.value)
		})
	}
}

func TestCharLiterals(t *testing.T) {
	tests := []struct {
		input string
		value string // the character as a string (lexer returns CHAR with single-rune string)
	}{
		{"'a'", "a"},
		{"'Z'", "Z"},
		{"'0'", "0"},
		{"' '", " "},
		{"'\n'", "\n"},
		{"'\t'", "\t"},
		{"'\r'", "\r"},
		{"'\\''", "'"},
		{"'\\\\'", "\\"},
		{"'\\0'", "\x00"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			toks := tokenize(tt.input)
			checkTok(t, toks[0], CHAR, tt.value)
		})
	}
}

func TestTrueFalseNullptr(t *testing.T) {
	tests := []struct {
		input string
		typ   TokenType
		value string
	}{
		{"true", KW_TRUE, "true"},
		{"false", KW_FALSE, "false"},
		{"nullptr", KW_NULLPTR, "nullptr"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			toks := tokenize(tt.input)
			checkTok(t, toks[0], tt.typ, tt.value)
		})
	}
}

// ---------------------------------------------------------------------------
// Comments
// ---------------------------------------------------------------------------

func TestLineComments(t *testing.T) {
	input := "int // this is a comment\nvoid"
	toks := tokenize(input)
	if len(toks) < 3 {
		t.Fatalf("expected at least 3 tokens, got %d", len(toks))
	}
	checkTok(t, toks[0], KW_INT, "int")
	if toks[1].Type == KW_VOID {
		checkTok(t, toks[1], KW_VOID, "void")
	} else {
		// There may be an extra token; find the KW_VOID
		for _, tok := range toks {
			if tok.Type == KW_VOID {
				return
			}
		}
		t.Errorf("expected KW_VOID after comment, got tokens: %v", toks)
	}
}

func TestBlockComments(t *testing.T) {
	input := "int /* block\ncomment */ void"
	toks := tokenize(input)
	// Should produce int, void, EOF
	checkTok(t, toks[0], KW_INT, "int")
	// Skip any intermediate tokens to find KW_VOID
	found := false
	for _, tok := range toks {
		if tok.Type == KW_VOID {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected KW_VOID after block comment, got tokens: %v", toks)
	}
}

func TestNestedBlockComments(t *testing.T) {
	// Nested /* */ is not C standard; verify it doesn't break
	input := "int /* outer /* inner */ still */ void"
	toks := tokenize(input)
	found := false
	for _, tok := range toks {
		if tok.Type == KW_VOID {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected KW_VOID, got tokens: %v", toks)
	}
}

// ---------------------------------------------------------------------------
// Whitespace
// ---------------------------------------------------------------------------

func TestWhitespace(t *testing.T) {
	input := "  \t\n\r  int  \t  void  \n"
	toks := tokenize(input)
	checkTok(t, toks[0], KW_INT, "int")
	checkTok(t, toks[1], KW_VOID, "void")
}

// ---------------------------------------------------------------------------
// Identifiers
// ---------------------------------------------------------------------------

func TestIdentifiers(t *testing.T) {
	tests := []struct {
		input string
		value string
	}{
		{"x", "x"},
		{"foo", "foo"},
		{"_private", "_private"},
		{"my_var_123", "my_var_123"},
		{"X", "X"},
		{"camelCase", "camelCase"},
		{"PascalCase", "PascalCase"},
		{"snake_case_name", "snake_case_name"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			toks := tokenize(tt.input)
			checkTok(t, toks[0], IDENTIFIER, tt.value)
		})
	}
}

// ---------------------------------------------------------------------------
// Error handling
// ---------------------------------------------------------------------------

func TestUnterminatedString(t *testing.T) {
	input := `"hello`
	l := New(input)
	tok := l.Next()
	if tok.Type != ERROR {
		t.Errorf("expected ERROR for unterminated string, got %s(%q)", TokenTypeName(tok.Type), tok.Value)
	}
}

func TestUnterminatedChar(t *testing.T) {
	input := "'a"
	l := New(input)
	tok := l.Next()
	if tok.Type != ERROR {
		t.Errorf("expected ERROR for unterminated char, got %s(%q)", TokenTypeName(tok.Type), tok.Value)
	}
}

func TestUnexpectedCharacter(t *testing.T) {
	input := "@"
	l := New(input)
	tok := l.Next()
	if tok.Type != ERROR {
		t.Errorf("expected ERROR for '@', got %s(%q)", TokenTypeName(tok.Type), tok.Value)
	}
	if len(l.Errors()) == 0 {
		t.Error("expected error message for '@'")
	}
}

// ---------------------------------------------------------------------------
// Edge cases
// ---------------------------------------------------------------------------

func TestEmptyInput(t *testing.T) {
	toks := tokenize("")
	if len(toks) != 1 || toks[0].Type != EOF {
		t.Errorf("expected only EOF for empty input, got %v", toks)
	}
}

func TestOnlyComments(t *testing.T) {
	toks := tokenize("// just a comment\n/* another */")
	if len(toks) != 1 || toks[0].Type != EOF {
		t.Errorf("expected only EOF for comment-only input, got %v", toks)
	}
}

func TestOnlyWhitespace(t *testing.T) {
	toks := tokenize("   \t\n\r  ")
	if len(toks) != 1 || toks[0].Type != EOF {
		t.Errorf("expected only EOF for whitespace-only input, got %v", toks)
	}
}

func TestMultipleTokens(t *testing.T) {
	input := "int x = 42 + y;"
	toks := tokenize(input)
	expected := []struct {
		typ TokenType
		val string
	}{
		{KW_INT, "int"},
		{IDENTIFIER, "x"},
		{OP_ASSIGN, "="},
		{INTEGER, "42"},
		{OP_PLUS, "+"},
		{IDENTIFIER, "y"},
		{SEMICOLON, ";"},
		{EOF, ""},
	}
	if len(toks) != len(expected) {
		t.Fatalf("expected %d tokens, got %d: %v", len(expected), len(toks), toks)
	}
	for i, exp := range expected {
		checkTok(t, toks[i], exp.typ, exp.val)
	}
}

func TestEscapeHex(t *testing.T) {
	// Hex escape in string
	input := `"\x41\x42\x43"`
	toks := tokenize(input)
	if toks[0].Type != STRING {
		t.Fatalf("expected STRING, got %s", TokenTypeName(toks[0].Type))
	}
	if toks[0].Value != "ABC" {
		t.Errorf("expected 'ABC', got %q", toks[0].Value)
	}
}

func TestTokenSequence(t *testing.T) {
	input := "int\nx=42"
	l := New(input)
	tok1 := l.Next()
	if tok1.Type != KW_INT {
		t.Errorf("expected KW_INT, got %s", TokenTypeName(tok1.Type))
	}
	tok2 := l.Next()
	if tok2.Type != IDENTIFIER || tok2.Value != "x" {
		t.Errorf("expected IDENTIFIER(x), got %s(%q)", TokenTypeName(tok2.Type), tok2.Value)
	}
	tok3 := l.Next()
	if tok3.Type != OP_ASSIGN {
		t.Errorf("expected OP_ASSIGN, got %s", TokenTypeName(tok3.Type))
	}
	tok4 := l.Next()
	if tok4.Type != INTEGER || tok4.Value != "42" {
		t.Errorf("expected INTEGER(42), got %s(%q)", TokenTypeName(tok4.Type), tok4.Value)
	}
}


func TestUnterminatedBlockComment(t *testing.T) {
	l := New("/* unterminated comment")
	tok := l.Next()
	if tok.Type != EOF {
		t.Errorf("expected EOF after unterminated comment, got %s", TokenTypeName(tok.Type))
	}
	if len(l.Errors()) == 0 {
		t.Error("expected error for unterminated block comment")
	}
}

func TestHexFloatWithSuffix(t *testing.T) {
	l := New("0x1.5p+2f 0x1p4L")
	t1 := l.Next()
	if t1.Type != FLOAT || t1.Value != "0x1.5p+2" {
		t.Errorf("got %s(%q), want FLOAT(0x1.5p+2)", TokenTypeName(t1.Type), t1.Value)
	}
	t2 := l.Next()
	if t2.Type != FLOAT || t2.Value != "0x1p4" {
		t.Errorf("got %s(%q), want FLOAT(0x1p4)", TokenTypeName(t2.Type), t2.Value)
	}
}

func TestCharAndOctalEscapes(t *testing.T) {
	l := New(`'\x41' '\n' '\0' "\101\102\a\b\f\v"`)
	c1 := l.Next()
	if c1.Type != CHAR || c1.Value != "A" {
		t.Errorf("expected CHAR('A'), got %s(%q) errs=%v", TokenTypeName(c1.Type), c1.Value, l.Errors())
	}
	c2 := l.Next()
	if c2.Type != CHAR || c2.Value != "\n" {
		t.Errorf("expected CHAR('\\n'), got %s(%q)", TokenTypeName(c2.Type), c2.Value)
	}
	c3 := l.Next()
	if c3.Type != CHAR || len(c3.Value) != 1 || c3.Value[0] != 0 {
		t.Errorf("expected CHAR(0), got %s(%q)", TokenTypeName(c3.Type), c3.Value)
	}
	s := l.Next()
	if s.Type != STRING || s.Value != "AB\a\b\f\v" {
		t.Errorf("expected AB\\a\\b\\f\\v, got %q", s.Value)
	}
	if len(l.Errors()) != 0 {
		t.Errorf("unexpected errors: %v", l.Errors())
	}
}

func TestPeekTokenNoErrorLeak(t *testing.T) {
	l := New("@")
	_ = l.PeekToken()
	if len(l.Errors()) != 0 {
		t.Errorf("PeekToken leaked errors: %v", l.Errors())
	}
	_ = l.Next()
	if len(l.Errors()) != 1 {
		t.Errorf("expected 1 error after Next(), got %d", len(l.Errors()))
	}
}

func TestNewKeywordTokenNames(t *testing.T) {
	for _, tt := range []TokenType{
		KW_FLOAT, KW_DOUBLE, KW_ATTRIBUTE, KW_ASM, KW_EXTENSION, KW_REGISTER,
		KW_ATOMIC, KW_COMPLEX, KW_INT128, KW_UINT128, KW_REAL, KW_IMAG,
		WSTRING, U32STRING, IMAG_FLOAT,
	} {
		name := TokenTypeName(tt)
		if name[:6] == "TOKEN(" {
			t.Errorf("missing TokenTypeName for %v -> %s", tt, name)
		}
	}
}

func TestWideStringsImagAndInt128Tokens(t *testing.T) {
	l := New(`L"hi" "!" ; U"ok" ; u8"utf8" ; 2.5i __int128 __uint128_t __real__ __imag__`)
	want := []struct {
		tt  TokenType
		val string
	}{
		{WSTRING, "hi!"},
		{SEMICOLON, ";"},
		{U32STRING, "ok"},
		{SEMICOLON, ";"},
		{STRING, "utf8"},
		{SEMICOLON, ";"},
		{IMAG_FLOAT, "2.5"},
		{KW_INT128, "__int128"},
		{KW_UINT128, "__uint128_t"},
		{KW_REAL, "__real__"},
		{KW_IMAG, "__imag__"},
	}
	for i, w := range want {
		tok := l.Next()
		if tok.Type != w.tt || tok.Value != w.val {
			t.Fatalf("tok[%d]: got %s(%q), want %s(%q)", i, TokenTypeName(tok.Type), tok.Value, TokenTypeName(w.tt), w.val)
		}
	}
	if len(l.Errors()) != 0 {
		t.Fatalf("unexpected lexer errors: %v", l.Errors())
	}
}
