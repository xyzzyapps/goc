// Package preprocessor implements a C preprocessor for gocc.
//
// Supports:
//   - #include <file> / "file" with include-path search
//   - Object-like and function-like #define (including # stringize and ## paste)
//   - #undef
//   - #ifdef / #ifndef / #if / #elif / #else / #endif
//   - #if integer constant expressions, defined(), __has_include, __has_attribute, __has_builtin
//   - #pragma once
//   - #error / #warning
//   - #line
//   - Predefined macros: __FILE__, __LINE__, __DATE__, __TIME__, __STDC__, __COUNTER__
package preprocessor

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type macro struct {
	functionLike bool
	params       []string
	variadic     bool
	body         string
}

type ifState struct {
	parentActive bool
	taken        bool
	emitting     bool
}

// LineOrigin records where one line of preprocessed output came from.
type LineOrigin struct {
	File string
	Line int
}

// Preprocessor holds state for preprocessing C source.
type Preprocessor struct {
	macros      map[string]macro
	includeDirs []string
	output      strings.Builder
	lineMap     []LineOrigin
	sourceDir        string
	sourceName       string
	baseFile         string
	lineNum          int
	ifStack     []ifState
	pragmaOnce  map[string]bool
	Warnings         []string
	counter          int
	now              time.Time
	RestrictIncludes bool // when true, disallow absolute paths and ".." in #include
}

// LineOrigins returns the origin of each line in the output of the last
// Process / ProcessString call, indexed by zero-based output line number.
func (p *Preprocessor) LineOrigins() []LineOrigin {
	return p.lineMap
}

// New creates a Preprocessor with default object-like macros.
func New() *Preprocessor {
	p := &Preprocessor{
		macros:     make(map[string]macro),
		pragmaOnce: make(map[string]bool),
		now:        time.Now(),
	}
	builtins := map[string]string{
		"NULL":         "0",
		"EOF":          "-1",
		"RAND_MAX":     "32767",
		"EXIT_SUCCESS": "0",
		"EXIT_FAILURE": "1",
		"SHRT_MIN":     "-32768",
		"SHRT_MAX":     "32767",
		"USHRT_MAX":    "65535",
		"INT_MIN":      "-2147483648",
		"INT_MAX":      "2147483647",
		"UINT_MAX":     "4294967295",
		"LONG_MIN":     "-9223372036854775808",
		"LONG_MAX":     "9223372036854775807",
		"ULONG_MAX":    "18446744073709551615",
		"CHAR_BIT":                 "8",
		"SIZE_MAX":                 "18446744073709551615",
		"__STDC__":                 "1",
		"__STDC_VERSION__":         "201112L",
		"__STDC_HOSTED__":          "1",
		"__LP64__":                 "1",
		"_LP64":                    "1",
		"__CHAR_BIT__":             "8",
		"__SIZEOF_SHORT__":         "2",
		"__SIZEOF_INT__":           "4",
		"__SIZEOF_LONG__":          "8",
		"__SIZEOF_LONG_LONG__":     "8",
		"__SIZEOF_POINTER__":       "8",
		"__SIZEOF_SIZE_T__":        "8",
		"__SIZEOF_PTRDIFF_T__":     "8",
		"__SIZEOF_FLOAT__":         "4",
		"__SIZEOF_DOUBLE__":        "8",
		"__ORDER_LITTLE_ENDIAN__":  "1234",
		"__ORDER_BIG_ENDIAN__":     "4321",
		"__BYTE_ORDER__":           "1234",
	}
	for k, v := range builtins {
		p.macros[k] = macro{body: v}
	}
	return p
}

// AddDefine adds a predefined object-like macro (equivalent to -DNAME=VALUE).
func (p *Preprocessor) AddDefine(name, value string) {
	p.macros[name] = macro{body: value}
}

// AddIncludeDir adds a directory to the include search path.
func (p *Preprocessor) AddIncludeDir(dir string) {
	p.includeDirs = append(p.includeDirs, dir)
}

// Process preprocesses the given source file and returns the result.
func (p *Preprocessor) Process(filename string) (string, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", fmt.Errorf("cannot read '%s': %v", filename, err)
	}
	absDir, _ := filepath.Abs(filepath.Dir(filename))
	p.sourceDir = absDir
	p.sourceName = filename
	p.baseFile = filename
	p.lineNum = 0
	p.output.Reset()
	p.lineMap = nil
	p.ifStack = nil
	if err := p.processChunk(string(data)); err != nil {
		return "", err
	}
	if len(p.ifStack) != 0 {
		return "", fmt.Errorf("%s: unterminated #if/#ifdef", p.sourceName)
	}
	return p.output.String(), nil
}

// ProcessString preprocesses a string directly (for testing and in-memory use).
func (p *Preprocessor) ProcessString(source, sourceName string) (string, error) {
	p.sourceDir = "."
	p.sourceName = sourceName
	p.baseFile = sourceName
	p.lineNum = 0
	p.output.Reset()
	p.lineMap = nil
	p.ifStack = nil
	if err := p.processChunk(source); err != nil {
		return "", err
	}
	if len(p.ifStack) != 0 {
		return "", fmt.Errorf("%s: unterminated #if/#ifdef", p.sourceName)
	}
	return p.output.String(), nil
}

var errUnterminatedMacroArgs = fmt.Errorf("unterminated macro argument list")

func (p *Preprocessor) emitting() bool {
	if len(p.ifStack) == 0 {
		return true
	}
	return p.ifStack[len(p.ifStack)-1].emitting
}

// emitBlankLine writes an empty output line for a directive that produced no
// tokens, keeping the line origin map aligned with the output.
func (p *Preprocessor) emitBlankLine() {
	p.output.WriteByte('\n')
	p.lineMap = append(p.lineMap, LineOrigin{File: p.sourceName, Line: p.lineNum})
}

func (p *Preprocessor) processChunk(source string) error {
	source = joinContinuations(source)
	source = stripCommentsPreserveLines(source)
	lines := strings.Split(source, "\n")
	for idx := 0; idx < len(lines); idx++ {
		line := lines[idx]
		p.lineNum++
		lineStart := p.lineNum
		trimmed := strings.TrimLeft(line, " \t\r")
		if strings.HasPrefix(trimmed, "#") {
			if err := p.handleDirective(trimmed); err != nil {
				return err
			}
			continue
		}
		if p.emitting() {
			combined := line
			var processed string
			var err error
			for {
				processed, err = p.expandLine(combined, nil)
				if err == errUnterminatedMacroArgs && idx+1 < len(lines) {
					nextTrim := strings.TrimLeft(lines[idx+1], " \t\r")
					if !strings.HasPrefix(nextTrim, "#") {
						idx++
						p.lineNum++
						combined = combined + " " + lines[idx]
						continue
					}
				}
				break
			}
			if err != nil {
				return err
			}
			processed, pragmas := extractPragmaOperators(processed)
			for _, pr := range pragmas {
				if err := p.handleDirective("#pragma " + pr); err != nil {
					return err
				}
			}
			p.output.WriteString(processed)
			p.output.WriteByte('\n')
			p.lineMap = append(p.lineMap, LineOrigin{File: p.sourceName, Line: lineStart})
		}
	}
	return nil
}

// stripCommentsPreserveLines removes // and /* */ comments outside string/char
// literals while preserving newline count so __LINE__ stays accurate.
func stripCommentsPreserveLines(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '"' || c == '\'' {
			q := c
			b.WriteByte(c)
			i++
			for i < len(s) {
				b.WriteByte(s[i])
				if s[i] == '\\' && i+1 < len(s) {
					i++
					b.WriteByte(s[i])
					i++
					continue
				}
				if s[i] == q {
					i++
					break
				}
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '/' {
			i += 2
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			i += 2
			b.WriteByte(' ')
			for i < len(s) {
				if s[i] == '*' && i+1 < len(s) && s[i+1] == '/' {
					i += 2
					break
				}
				if s[i] == '\n' {
					b.WriteByte('\n')
				}
				i++
			}
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func extractPragmaOperators(s string) (string, []string) {
	const key = "_Pragma("
	var pragmas []string
	for {
		i := strings.Index(s, key)
		if i < 0 {
			return s, pragmas
		}
		j := i + len(key)
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		if j >= len(s) || s[j] != '"' {
			return s, pragmas
		}
		j++
		start := j
		for j < len(s) && s[j] != '"' {
			if s[j] == '\\' && j+1 < len(s) {
				j += 2
				continue
			}
			j++
		}
		if j >= len(s) {
			return s, pragmas
		}
		inner := s[start:j]
		j++
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		if j < len(s) && s[j] == ')' {
			j++
		}
		pragmas = append(pragmas, inner)
		s = s[:i] + " " + s[j:]
	}
}

func joinContinuations(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '\n' || (s[i+1] == '\r' && i+2 < len(s) && s[i+2] == '\n')) {
			if s[i+1] == '\r' {
				i += 2
			} else {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (p *Preprocessor) handleDirective(trimmed string) error {
	rest := strings.TrimLeft(trimmed[1:], " \t")
	kw, arg := splitKeyword(rest)
	switch kw {
	case "include":
		if !p.emitting() {
			return nil
		}
		return p.handleInclude(arg)
	case "define":
		if p.emitting() {
			p.handleDefine(arg)
		}
		if p.emitting() {
			p.emitBlankLine()
		}
		return nil
	case "undef":
		if p.emitting() {
			fields := strings.Fields(arg)
			if len(fields) > 0 {
				delete(p.macros, fields[0])
			}
		}
		if p.emitting() {
			p.emitBlankLine()
		}
		return nil
	case "ifdef":
		name := firstIdent(arg)
		_, ok := p.macros[name]
		p.pushIf(ok)
		return nil
	case "ifndef":
		name := firstIdent(arg)
		_, ok := p.macros[name]
		p.pushIf(!ok)
		return nil
	case "if":
		if !p.emitting() {
			p.pushIf(false)
			return nil
		}
		val, err := p.evalIfExpr(arg)
		if err != nil {
			return err
		}
		p.pushIf(val != 0)
		return nil
	case "elif":
		return p.handleElif(arg)
	case "else":
		return p.handleElse()
	case "endif":
		if len(p.ifStack) > 0 {
			p.ifStack = p.ifStack[:len(p.ifStack)-1]
		}
		return nil
	case "error":
		if p.emitting() {
			return fmt.Errorf("%s:%d: #error %s", p.sourceName, p.lineNum, strings.TrimSpace(arg))
		}
		return nil
	case "warning":
		if p.emitting() {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s:%d: #warning %s", p.sourceName, p.lineNum, strings.TrimSpace(arg)))
		}
		return nil
	case "pragma":
		if p.emitting() && strings.HasPrefix(strings.TrimSpace(arg), "once") {
			abs, _ := filepath.Abs(p.sourceName)
			p.pragmaOnce[abs] = true
		}
		return nil
	case "include_next":
		if p.emitting() {
			return p.handleIncludeNext(arg)
		}
		return nil
	case "line":
		if p.emitting() {
			p.handleLine(arg)
		}
		return nil
	default:
		if p.emitting() {
			p.emitBlankLine()
		}
		return nil
	}
}

func splitKeyword(s string) (kw, arg string) {
	i := 0
	for i < len(s) && (isIdentChar(s[i]) || s[i] == '_') {
		i++
	}
	return s[:i], strings.TrimLeft(s[i:], " \t")
}

func firstIdent(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (p *Preprocessor) pushIf(cond bool) {
	parent := p.emitting()
	p.ifStack = append(p.ifStack, ifState{
		parentActive: parent,
		taken:        parent && cond,
		emitting:     parent && cond,
	})
}

func (p *Preprocessor) handleElif(arg string) error {
	if len(p.ifStack) == 0 {
		return fmt.Errorf("%s:%d: #elif without #if", p.sourceName, p.lineNum)
	}
	top := &p.ifStack[len(p.ifStack)-1]
	if !top.parentActive || top.taken {
		top.emitting = false
		return nil
	}
	val, err := p.evalIfExpr(arg)
	if err != nil {
		return err
	}
	if val != 0 {
		top.taken = true
		top.emitting = true
	} else {
		top.emitting = false
	}
	return nil
}

func (p *Preprocessor) handleElse() error {
	if len(p.ifStack) == 0 {
		return fmt.Errorf("%s:%d: #else without #if", p.sourceName, p.lineNum)
	}
	top := &p.ifStack[len(p.ifStack)-1]
	if top.parentActive && !top.taken {
		top.emitting = true
		top.taken = true
	} else {
		top.emitting = false
	}
	return nil
}

func (p *Preprocessor) handleLine(arg string) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return
	}
	fields := strings.Fields(arg)
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		return
	}
	p.lineNum = n - 1 // processChunk increments on next line
	if len(fields) > 1 {
		name := strings.Trim(fields[1], `"`)
		p.sourceName = name
	}
}

func (p *Preprocessor) handleIncludeNext(rest string) error {
	return p.handleIncludeFrom(rest, true)
}

func (p *Preprocessor) handleInclude(rest string) error {
	return p.handleIncludeFrom(rest, false)
}

func (p *Preprocessor) handleIncludeFrom(rest string, next bool) error {
	rest = strings.TrimSpace(rest)
	expanded, err := p.expandLine(rest, nil)
	if err != nil {
		return err
	}
	rest = strings.TrimSpace(expanded)
	var filename string
	if strings.HasPrefix(rest, "<") {
		end := strings.IndexByte(rest, '>')
		if end < 0 {
			return fmt.Errorf("%s:%d: unterminated #include <...>", p.sourceName, p.lineNum)
		}
		filename = rest[1:end]
	} else if strings.HasPrefix(rest, "\"") {
		end := strings.IndexByte(rest[1:], '"')
		if end < 0 {
			return fmt.Errorf("%s:%d: unterminated #include \"...\"", p.sourceName, p.lineNum)
		}
		filename = rest[1 : 1+end]
	} else {
		return fmt.Errorf("%s:%d: expected '<' or '\"' after #include", p.sourceName, p.lineNum)
	}
	var fullPath string
	if next {
		fullPath = p.findFileNext(filename)
	} else {
		fullPath = p.findFile(filename)
	}
	if fullPath == "" {
		return fmt.Errorf("%s:%d: include file not found: %s", p.sourceName, p.lineNum, filename)
	}
	abs, _ := filepath.Abs(fullPath)
	if p.pragmaOnce[abs] {
		return nil
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return fmt.Errorf("%s:%d: cannot read '%s': %v", p.sourceName, p.lineNum, filename, err)
	}
	prevDir, prevName, prevLine := p.sourceDir, p.sourceName, p.lineNum
	p.sourceDir = filepath.Dir(fullPath)
	p.sourceName = fullPath
	p.lineNum = 0
	err = p.processChunk(string(data))
	p.sourceDir = prevDir
	p.sourceName = prevName
	p.lineNum = prevLine
	return err
}

func (p *Preprocessor) findFileNext(filename string) string {
	seen := false
	cur := filepath.Clean(p.sourceDir)
	path := filepath.Join(p.sourceDir, filename)
	if fileExists(path) {
		seen = true
	}
	for _, dir := range p.includeDirs {
		path = filepath.Join(dir, filename)
		if !fileExists(path) {
			continue
		}
		if !seen {
			if filepath.Clean(dir) == cur {
				seen = true
				continue
			}
			seen = true
			continue
		}
		return path
	}
	return ""
}

func (p *Preprocessor) findFile(filename string) string {
	if p.RestrictIncludes {
		clean := filepath.Clean(filename)
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || strings.Contains(clean, string(filepath.Separator)+"..") {
			return ""
		}
		for _, dir := range p.includeDirs {
			path := filepath.Join(dir, clean)
			if fileExists(path) {
				return path
			}
		}
		return ""
	}
	path := filepath.Join(p.sourceDir, filename)
	if fileExists(path) {
		return path
	}
	for _, dir := range p.includeDirs {
		path = filepath.Join(dir, filename)
		if fileExists(path) {
			return path
		}
	}
	return ""
}

func (p *Preprocessor) handleDefine(rest string) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return
	}
	name, i := readIdent(rest, 0)
	if name == "" {
		return
	}
	if i < len(rest) && rest[i] == '(' {
		params, variadic, j := parseMacroParams(rest[i:])
		body := strings.TrimSpace(rest[i+j:])
		p.macros[name] = macro{functionLike: true, params: params, variadic: variadic, body: body}
		return
	}
	body := strings.TrimSpace(rest[i:])
	p.macros[name] = macro{body: body}
}

func parseMacroParams(s string) (params []string, variadic bool, consumed int) {
	if len(s) == 0 || s[0] != '(' {
		return nil, false, 0
	}
	i := 1
	for i < len(s) && unicode.IsSpace(rune(s[i])) {
		i++
	}
	if i < len(s) && s[i] == ')' {
		return nil, false, i + 1
	}
	for i < len(s) {
		for i < len(s) && unicode.IsSpace(rune(s[i])) {
			i++
		}
		if i+2 < len(s) && s[i:i+3] == "..." {
			variadic = true
			params = append(params, "__VA_ARGS__")
			i += 3
		} else {
			id, n := readIdent(s, i)
			if id == "" {
				break
			}
			params = append(params, id)
			i = n
			for i < len(s) && unicode.IsSpace(rune(s[i])) {
				i++
			}
			if i+3 <= len(s) && s[i:i+3] == "..." {
				variadic = true
				i += 3
			}
		}
		for i < len(s) && unicode.IsSpace(rune(s[i])) {
			i++
		}
		if i < len(s) && s[i] == ',' {
			i++
			continue
		}
		if i < len(s) && s[i] == ')' {
			return params, variadic, i + 1
		}
		break
	}
	end := strings.IndexByte(s, ')')
	if end < 0 {
		return params, variadic, len(s)
	}
	return params, variadic, end + 1
}

func readIdent(s string, i int) (string, int) {
	if i >= len(s) || !isIdentStart(s[i]) {
		return "", i
	}
	j := i + 1
	for j < len(s) && isIdentChar(s[j]) {
		j++
	}
	return s[i:j], j
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// ----- expansion -----

func (p *Preprocessor) expandLine(line string, hide map[string]bool) (string, error) {
	toks := tokenize(line)
	out, err := p.expandTokens(toks, hide)
	if err != nil {
		return "", err
	}
	return joinTokens(out), nil
}

type token struct {
	kind string // ident, num, str, char, punct, space
	val  string
}

func tokenize(s string) []token {
	var toks []token
	i := 0
	for i < len(s) {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' {
			j := i
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r') {
				j++
			}
			toks = append(toks, token{kind: "space", val: s[i:j]})
			i = j
			continue
		}
		if c == '"' {
			j := i + 1
			for j < len(s) {
				if s[j] == '\\' && j+1 < len(s) {
					j += 2
					continue
				}
				if s[j] == '"' {
					j++
					break
				}
				j++
			}
			toks = append(toks, token{kind: "str", val: s[i:j]})
			i = j
			continue
		}
		if c == '\'' {
			j := i + 1
			for j < len(s) {
				if s[j] == '\\' && j+1 < len(s) {
					j += 2
					continue
				}
				if s[j] == '\'' {
					j++
					break
				}
				j++
			}
			toks = append(toks, token{kind: "char", val: s[i:j]})
			i = j
			continue
		}
		if isIdentStart(c) {
			j := i + 1
			for j < len(s) && isIdentChar(s[j]) {
				j++
			}
			toks = append(toks, token{kind: "ident", val: s[i:j]})
			i = j
			continue
		}
		if c >= '0' && c <= '9' {
			j := i + 1
			for j < len(s) && isIdentChar(s[j]) {
				j++
			}
			toks = append(toks, token{kind: "num", val: s[i:j]})
			i = j
			continue
		}
		if i+1 < len(s) {
			two := s[i : i+2]
			switch two {
			case "##", "<<", ">>", "&&", "||", "==", "!=", "<=", ">=":
				toks = append(toks, token{kind: "punct", val: two})
				i += 2
				continue
			}
		}
		toks = append(toks, token{kind: "punct", val: s[i : i+1]})
		i++
	}
	return toks
}

func joinTokens(toks []token) string {
	var b strings.Builder
	for _, t := range toks {
		b.WriteString(t.val)
	}
	return b.String()
}

func (p *Preprocessor) expandTokens(toks []token, hide map[string]bool) ([]token, error) {
	if hide == nil {
		hide = map[string]bool{}
	}
	var out []token
	i := 0
	for i < len(toks) {
		t := toks[i]
		if t.kind != "ident" {
			out = append(out, t)
			i++
			continue
		}
		if hide[t.val] {
			out = append(out, t)
			i++
			continue
		}
		switch t.val {
		case "__LINE__":
			out = append(out, token{kind: "num", val: strconv.Itoa(p.lineNum)})
			i++
			continue
		case "__FILE__":
			out = append(out, token{kind: "str", val: strconv.Quote(p.sourceName)})
			i++
			continue
		case "__BASE_FILE__":
			bf := p.baseFile
			if bf == "" {
				bf = p.sourceName
			}
			out = append(out, token{kind: "str", val: strconv.Quote(bf)})
			i++
			continue
		case "__FILE_NAME__":
			out = append(out, token{kind: "str", val: strconv.Quote(filepath.Base(p.sourceName))})
			i++
			continue
		case "__DATE__":
			out = append(out, token{kind: "str", val: p.now.Format("\"Jan 02 2006\"")})
			i++
			continue
		case "__TIME__":
			out = append(out, token{kind: "str", val: `"` + p.now.Format("15:04:05") + `"`})
			i++
			continue
		case "__COUNTER__":
			out = append(out, token{kind: "num", val: strconv.Itoa(p.counter)})
			p.counter++
			i++
			continue
		case "__STDC__":
			out = append(out, token{kind: "num", val: "1"})
			i++
			continue
		}
		m, ok := p.macros[t.val]
		if !ok {
			out = append(out, t)
			i++
			continue
		}
		if m.functionLike {
			j := skipSpaces(toks, i+1)
			if j >= len(toks) || toks[j].kind != "punct" || toks[j].val != "(" {
				out = append(out, t)
				i++
				continue
			}
			args, next, err := collectMacroArgs(toks, j)
			if err != nil {
				return nil, err
			}
			repl, err := p.substFunctionMacro(t.val, m, args, hide)
			if err != nil {
				return nil, err
			}
			out = append(out, repl...)
			i = next
			continue
		}
		bodyToks := tokenize(m.body)
		nh := copyHide(hide)
		nh[t.val] = true
		repl, err := p.expandTokens(bodyToks, nh)
		if err != nil {
			return nil, err
		}
		out = append(out, repl...)
		i++
	}
	return out, nil
}

func skipSpaces(toks []token, i int) int {
	for i < len(toks) && toks[i].kind == "space" {
		i++
	}
	return i
}

func copyHide(h map[string]bool) map[string]bool {
	n := make(map[string]bool, len(h)+1)
	for k, v := range h {
		n[k] = v
	}
	return n
}

func collectMacroArgs(toks []token, openIdx int) (args []string, next int, err error) {
	depth := 0
	var cur strings.Builder
	i := openIdx
	for i < len(toks) {
		t := toks[i]
		if t.kind == "punct" && t.val == "(" {
			depth++
			if depth > 1 {
				cur.WriteString(t.val)
			}
			i++
			continue
		}
		if t.kind == "punct" && t.val == ")" {
			depth--
			if depth == 0 {
				args = append(args, strings.TrimSpace(cur.String()))
				return args, i + 1, nil
			}
			cur.WriteString(t.val)
			i++
			continue
		}
		if t.kind == "punct" && t.val == "," && depth == 1 {
			args = append(args, strings.TrimSpace(cur.String()))
			cur.Reset()
			i++
			continue
		}
		cur.WriteString(t.val)
		i++
	}
	return nil, i, errUnterminatedMacroArgs
}

func (p *Preprocessor) substFunctionMacro(name string, m macro, args []string, hide map[string]bool) ([]token, error) {
	nparams := len(m.params)
	if m.variadic && nparams > 0 {
		nparams--
	}
	argmap := map[string]string{}
	for i, param := range m.params {
		if m.variadic && param == "__VA_ARGS__" {
			argmap[param] = strings.Join(args[i:], ", ")
			break
		}
		if i < len(args) {
			argmap[param] = args[i]
		} else {
			argmap[param] = ""
		}
	}
	vaArgs := strings.TrimSpace(argmap["__VA_ARGS__"])
	bodyToks := tokenize(m.body)
	var subst []token
	i := 0
	for i < len(bodyToks) {
		t := bodyToks[i]
		if t.kind == "ident" && t.val == "__VA_OPT__" {
			j := skipSpaces(bodyToks, i+1)
			if j < len(bodyToks) && bodyToks[j].kind == "punct" && bodyToks[j].val == "(" {
				depth := 1
				j++
				var inner []token
				for j < len(bodyToks) && depth > 0 {
					if bodyToks[j].kind == "punct" && bodyToks[j].val == "(" {
						depth++
					} else if bodyToks[j].kind == "punct" && bodyToks[j].val == ")" {
						depth--
						if depth == 0 {
							j++
							break
						}
					}
					if depth > 0 {
						inner = append(inner, bodyToks[j])
					}
					j++
				}
				if vaArgs != "" {
					// Splice inner tokens back into bodyToks so parameter substitution
					// (including __VA_ARGS__), stringizing (#), and pasting (##) apply inside __VA_OPT__.
					rest := make([]token, 0, len(inner)+len(bodyToks)-j)
					rest = append(rest, inner...)
					rest = append(rest, bodyToks[j:]...)
					bodyToks = rest
					i = 0
					continue
				}
				i = j
				continue
			}
		}
		if t.kind == "punct" && t.val == "#" {
			j := skipSpaces(bodyToks, i+1)
			if j < len(bodyToks) && bodyToks[j].kind == "ident" {
				if v, ok := argmap[bodyToks[j].val]; ok {
					subst = append(subst, token{kind: "str", val: strconv.Quote(v)})
					i = j + 1
					continue
				}
			}
		}
		if t.kind == "punct" && t.val == "##" {
			rhs := skipSpaces(bodyToks, i+1)
			var right string
			if rhs < len(bodyToks) {
				if bodyToks[rhs].kind == "ident" {
					if v, ok := argmap[bodyToks[rhs].val]; ok {
						right = v
					} else {
						right = bodyToks[rhs].val
					}
				} else {
					right = bodyToks[rhs].val
				}
				i = rhs + 1
			} else {
				i++
			}
			if len(subst) > 0 {
				k := len(subst) - 1
				for k >= 0 && subst[k].kind == "space" {
					k--
				}
				if k >= 0 {
					left := subst[k].val
					if subst[k].kind == "ident" {
						if v, ok := argmap[left]; ok {
							left = v
						}
					}
					merged := strings.TrimSpace(left) + strings.TrimSpace(right)
					subst = subst[:k]
					subst = append(subst, tokenize(merged)...)
					continue
				}
			}
			subst = append(subst, tokenize(right)...)
			continue
		}
		if t.kind == "ident" {
			if v, ok := argmap[t.val]; ok {
				expanded, err := p.expandLine(v, hide)
				if err != nil {
					return nil, err
				}
				subst = append(subst, tokenize(expanded)...)
				i++
				continue
			}
		}
		subst = append(subst, t)
		i++
	}
	nh := copyHide(hide)
	nh[name] = true
	return p.expandTokens(subst, nh)
}

// ----- #if expressions -----

func stripPPComments(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '/' {
			break
		}
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '*' {
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < len(s) {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (p *Preprocessor) evalIfExpr(s string) (int64, error) {
	s = stripPPComments(s)
	s = p.replaceDefined(s)
	s = p.replaceHasInclude(s)
	s = p.replaceHasFeature(s, "__has_attribute", p.hasAttribute)
	s = p.replaceHasFeature(s, "__has_builtin", p.hasBuiltin)
	s = p.replaceHasFeature(s, "__has_extension", func(string) bool { return false })
	s = p.replaceHasFeature(s, "__has_feature", func(string) bool { return false })
	expanded, err := p.expandLine(s, nil)
	if err != nil {
		return 0, err
	}
	expanded = remainingIdentsToZero(expanded)
	e := &ifEval{s: expanded}
	e.skip()
	v, err := e.parseTernary()
	if err != nil {
		return 0, fmt.Errorf("%s:%d: %v", p.sourceName, p.lineNum, err)
	}
	return v, nil
}

func (p *Preprocessor) replaceDefined(s string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		if i+7 <= len(s) && s[i:i+7] == "defined" && (i+7 == len(s) || !isIdentChar(s[i+7])) {
			j := i + 7
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			paren := false
			if j < len(s) && s[j] == '(' {
				paren = true
				j++
				for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
					j++
				}
			}
			name, n := readIdent(s, j)
			j = n
			if paren {
				for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
					j++
				}
				if j < len(s) && s[j] == ')' {
					j++
				}
			}
			if _, ok := p.macros[name]; ok {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func (p *Preprocessor) replaceHasInclude(s string) string {
	const key = "__has_include"
	var b strings.Builder
	i := 0
	for i < len(s) {
		if i+len(key) <= len(s) && s[i:i+len(key)] == key {
			j := i + len(key)
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			if j < len(s) && s[j] == '(' {
				j++
				start := j
				depth := 1
				for j < len(s) && depth > 0 {
					if s[j] == '(' {
						depth++
					} else if s[j] == ')' {
						depth--
					}
					if depth > 0 {
						j++
					}
				}
				arg := strings.TrimSpace(s[start:j])
				if j < len(s) && s[j] == ')' {
					j++
				}
				name := strings.Trim(arg, `<>"`)
				if p.findFile(name) != "" {
					b.WriteByte('1')
				} else {
					b.WriteByte('0')
				}
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func (p *Preprocessor) replaceHasFeature(s, key string, pred func(string) bool) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		if i+len(key) <= len(s) && s[i:i+len(key)] == key {
			j := i + len(key)
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			if j < len(s) && s[j] == '(' {
				j++
				start := j
				for j < len(s) && s[j] != ')' {
					j++
				}
				arg := strings.TrimSpace(s[start:j])
				if j < len(s) && s[j] == ')' {
					j++
				}
				if pred(arg) {
					b.WriteByte('1')
				} else {
					b.WriteByte('0')
				}
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func (p *Preprocessor) hasAttribute(name string) bool {
	switch strings.Trim(name, `" `) {
	case "packed", "aligned", "alias", "weak", "constructor", "destructor",
		"naked", "visibility", "unused", "used", "section":
		return true
	}
	return false
}

func (p *Preprocessor) hasBuiltin(name string) bool {
	switch strings.TrimSpace(name) {
	case "__builtin_memcpy", "__builtin_memset", "__builtin_memmove", "__builtin_memcmp",
		"__builtin_strlen", "__builtin_strcpy", "__builtin_strncpy", "__builtin_strcat",
		"__builtin_strcmp", "__builtin_strchr", "__builtin_abs", "__builtin_labs", "__builtin_llabs",
		"__builtin_exit", "__builtin_abort", "__builtin_puts",
		"__builtin_expect", "__builtin_constant_p", "__builtin_trap", "__builtin_unreachable",
		"__builtin_popcount", "__builtin_popcountl", "__builtin_popcountll",
		"__builtin_ctz", "__builtin_ctzl", "__builtin_ctzll",
		"__builtin_clz", "__builtin_clzl", "__builtin_clzll",
		"__builtin_bswap16", "__builtin_bswap32", "__builtin_bswap64",
		"__builtin_add_overflow", "__builtin_sub_overflow", "__builtin_mul_overflow",
		"__builtin_va_start", "__builtin_va_arg", "__builtin_va_end", "__builtin_va_copy",
		"__sync_fetch_and_add", "__sync_fetch_and_sub", "__sync_add_and_fetch", "__sync_sub_and_fetch",
		"__sync_val_compare_and_swap", "__sync_bool_compare_and_swap", "__sync_synchronize",
		"__atomic_load_n", "__atomic_store_n", "__atomic_exchange_n", "__atomic_compare_exchange_n",
		"__atomic_fetch_add", "__atomic_fetch_sub", "__atomic_thread_fence":
		return true
	}
	return false
}

func remainingIdentsToZero(s string) string {
	toks := tokenize(s)
	var out []token
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind == "ident" {
			out = append(out, token{kind: "num", val: "0"})
			j := i + 1
			for j < len(toks) && toks[j].kind == "space" {
				j++
			}
			if j < len(toks) && toks[j].kind == "punct" && toks[j].val == "(" {
				depth := 0
				for j < len(toks) {
					if toks[j].kind == "punct" && toks[j].val == "(" {
						depth++
					}
					if toks[j].kind == "punct" && toks[j].val == ")" {
						depth--
						if depth == 0 {
							j++
							break
						}
					}
					j++
				}
				i = j - 1
			}
			continue
		}
		out = append(out, t)
	}
	return joinTokens(out)
}

type ifEval struct {
	s string
	i int
}

func (e *ifEval) skip() {
	for e.i < len(e.s) && (e.s[e.i] == ' ' || e.s[e.i] == '\t') {
		e.i++
	}
}

func (e *ifEval) parseTernary() (int64, error) {
	v, err := e.parseOr()
	if err != nil {
		return 0, err
	}
	e.skip()
	if e.i < len(e.s) && e.s[e.i] == '?' {
		e.i++
		tVal, err := e.parseTernary()
		if err != nil {
			return 0, err
		}
		e.skip()
		if e.i < len(e.s) && e.s[e.i] == ':' {
			e.i++
		}
		fVal, err := e.parseTernary()
		if err != nil {
			return 0, err
		}
		if v != 0 {
			return tVal, nil
		}
		return fVal, nil
	}
	return v, nil
}

func (e *ifEval) parseOr() (int64, error) {
	v, err := e.parseAnd()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if strings.HasPrefix(e.s[e.i:], "||") {
			e.i += 2
			r, err := e.parseAnd()
			if err != nil {
				return 0, err
			}
			if v != 0 || r != 0 {
				v = 1
			} else {
				v = 0
			}
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseAnd() (int64, error) {
	v, err := e.parseBitOr()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if strings.HasPrefix(e.s[e.i:], "&&") {
			e.i += 2
			r, err := e.parseBitOr()
			if err != nil {
				return 0, err
			}
			if v != 0 && r != 0 {
				v = 1
			} else {
				v = 0
			}
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseBitOr() (int64, error) {
	v, err := e.parseXor()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if e.i < len(e.s) && e.s[e.i] == '|' && (e.i+1 >= len(e.s) || e.s[e.i+1] != '|') {
			e.i++
			r, err := e.parseXor()
			if err != nil {
				return 0, err
			}
			v |= r
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseXor() (int64, error) {
	v, err := e.parseBitAnd()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if e.i < len(e.s) && e.s[e.i] == '^' {
			e.i++
			r, err := e.parseBitAnd()
			if err != nil {
				return 0, err
			}
			v ^= r
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseBitAnd() (int64, error) {
	v, err := e.parseEq()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if e.i < len(e.s) && e.s[e.i] == '&' && (e.i+1 >= len(e.s) || e.s[e.i+1] != '&') {
			e.i++
			r, err := e.parseEq()
			if err != nil {
				return 0, err
			}
			v &= r
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseEq() (int64, error) {
	v, err := e.parseRel()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if strings.HasPrefix(e.s[e.i:], "==") {
			e.i += 2
			r, err := e.parseRel()
			if err != nil {
				return 0, err
			}
			if v == r {
				v = 1
			} else {
				v = 0
			}
			continue
		}
		if strings.HasPrefix(e.s[e.i:], "!=") {
			e.i += 2
			r, err := e.parseRel()
			if err != nil {
				return 0, err
			}
			if v != r {
				v = 1
			} else {
				v = 0
			}
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseRel() (int64, error) {
	v, err := e.parseShift()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		op := ""
		if strings.HasPrefix(e.s[e.i:], "<=") {
			op = "<="
		} else if strings.HasPrefix(e.s[e.i:], ">=") {
			op = ">="
		} else if e.i < len(e.s) && e.s[e.i] == '<' && (e.i+1 >= len(e.s) || e.s[e.i+1] != '<') {
			op = "<"
		} else if e.i < len(e.s) && e.s[e.i] == '>' && (e.i+1 >= len(e.s) || e.s[e.i+1] != '>') {
			op = ">"
		} else {
			return v, nil
		}
		e.i += len(op)
		r, err := e.parseShift()
		if err != nil {
			return 0, err
		}
		switch op {
		case "<":
			if v < r {
				v = 1
			} else {
				v = 0
			}
		case ">":
			if v > r {
				v = 1
			} else {
				v = 0
			}
		case "<=":
			if v <= r {
				v = 1
			} else {
				v = 0
			}
		case ">=":
			if v >= r {
				v = 1
			} else {
				v = 0
			}
		}
	}
}

func (e *ifEval) parseShift() (int64, error) {
	v, err := e.parseAdd()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if strings.HasPrefix(e.s[e.i:], "<<") {
			e.i += 2
			r, err := e.parseAdd()
			if err != nil {
				return 0, err
			}
			v <<= uint(r)
			continue
		}
		if strings.HasPrefix(e.s[e.i:], ">>") {
			e.i += 2
			r, err := e.parseAdd()
			if err != nil {
				return 0, err
			}
			v >>= uint(r)
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseAdd() (int64, error) {
	v, err := e.parseMul()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if e.i < len(e.s) && (e.s[e.i] == '+' || e.s[e.i] == '-') {
			op := e.s[e.i]
			e.i++
			r, err := e.parseMul()
			if err != nil {
				return 0, err
			}
			if op == '+' {
				v += r
			} else {
				v -= r
			}
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseMul() (int64, error) {
	v, err := e.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		e.skip()
		if e.i < len(e.s) && (e.s[e.i] == '*' || e.s[e.i] == '/' || e.s[e.i] == '%') {
			op := e.s[e.i]
			e.i++
			r, err := e.parseUnary()
			if err != nil {
				return 0, err
			}
			switch op {
			case '*':
				v *= r
			case '/':
				if r != 0 {
					v /= r
				}
			case '%':
				if r != 0 {
					v %= r
				}
			}
			continue
		}
		return v, nil
	}
}

func (e *ifEval) parseUnary() (int64, error) {
	e.skip()
	if e.i < len(e.s) && (e.s[e.i] == '!' || e.s[e.i] == '~' || e.s[e.i] == '+' || e.s[e.i] == '-') {
		op := e.s[e.i]
		e.i++
		v, err := e.parseUnary()
		if err != nil {
			return 0, err
		}
		switch op {
		case '!':
			if v == 0 {
				return 1, nil
			}
			return 0, nil
		case '~':
			return ^v, nil
		case '-':
			return -v, nil
		default:
			return v, nil
		}
	}
	return e.parsePrimary()
}

func (e *ifEval) parsePrimary() (int64, error) {
	e.skip()
	if e.i < len(e.s) && e.s[e.i] == '(' {
		e.i++
		v, err := e.parseTernary()
		if err != nil {
			return 0, err
		}
		e.skip()
		if e.i < len(e.s) && e.s[e.i] == ')' {
			e.i++
		}
		return v, nil
	}
	if e.i < len(e.s) && e.s[e.i] == '\'' {
		e.i++
		var val int64
		if e.i < len(e.s) && e.s[e.i] == '\\' && e.i+1 < len(e.s) {
			e.i++
			switch e.s[e.i] {
			case 'n':
				val = '\n'
			case 't':
				val = '\t'
			case 'r':
				val = '\r'
			case '0':
				val = 0
			case '\\':
				val = '\\'
			case '\'':
				val = '\''
			default:
				val = int64(e.s[e.i])
			}
			e.i++
		} else if e.i < len(e.s) {
			val = int64(e.s[e.i])
			e.i++
		}
		if e.i < len(e.s) && e.s[e.i] == '\'' {
			e.i++
		}
		return val, nil
	}
	start := e.i
	if e.i < len(e.s) && (e.s[e.i] == '+' || e.s[e.i] == '-') {
		e.i++
	}
	for e.i < len(e.s) && ((e.s[e.i] >= '0' && e.s[e.i] <= '9') ||
		e.s[e.i] == 'x' || e.s[e.i] == 'X' ||
		(e.s[e.i] >= 'a' && e.s[e.i] <= 'f') || (e.s[e.i] >= 'A' && e.s[e.i] <= 'F') ||
		e.s[e.i] == 'u' || e.s[e.i] == 'U' || e.s[e.i] == 'l' || e.s[e.i] == 'L') {
		e.i++
	}
	lit := strings.TrimRight(e.s[start:e.i], "uUlL")
	if lit == "" {
		if e.i < len(e.s) {
			e.i++
		}
		return 0, nil
	}
	n, err := strconv.ParseInt(lit, 0, 64)
	if err != nil {
		u, err2 := strconv.ParseUint(lit, 0, 64)
		if err2 != nil {
			return 0, err
		}
		return int64(u), nil
	}
	return n, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !info.IsDir()
}
