package codegen

import (
	"fmt"
	"sort"
	"strings"

	"goc/internal/parser"
	"goc/internal/pewrite"
)

// goRuntimeWrappers maps Plan 9 wrapper symbol names (without leading ·)
// to their exact Go forwarding function definitions against goc/runtime/gocrt.
var goRuntimeWrappers = map[string]string{
	// Convenience
	"gocrt_print_int": "func gocrt_print_int(x int64) { gocrt.PrintInt(x) }",
	"gocrt_print_str": "func gocrt_print_str(s int64) { gocrt.PrintStr(s) }",
	"gocrt_print_hex": "func gocrt_print_hex(x int64) { gocrt.PrintHex(x) }",

	// Heap
	"gocrt_malloc":  "func gocrt_malloc(size int64) int64 { return gocrt.Malloc(size) }",
	"gocrt_free":    "func gocrt_free(ptr int64) { gocrt.Free(ptr) }",
	"gocrt_calloc":  "func gocrt_calloc(n, sz int64) int64 { return gocrt.Calloc(n, sz) }",
	"gocrt_realloc": "func gocrt_realloc(ptr, sz int64) int64 { return gocrt.Realloc(ptr, sz) }",
	"gocrt_strdup":  "func gocrt_strdup(s int64) int64 { return gocrt.Strdup(s) }",

	// Memory
	"gocrt_memset":  "func gocrt_memset(dst, c, n int64) int64 { return gocrt.Memset(dst, c, n) }",
	"gocrt_memcpy":  "func gocrt_memcpy(dst, src, n int64) int64 { return gocrt.Memcpy(dst, src, n) }",
	"gocrt_memmove": "func gocrt_memmove(dst, src, n int64) int64 { return gocrt.Memmove(dst, src, n) }",
	"gocrt_memcmp":  "func gocrt_memcmp(a, b, n int64) int64 { return gocrt.Memcmp(a, b, n) }",
	"gocrt_memchr":  "func gocrt_memchr(s, c, n int64) int64 { return gocrt.Memchr(s, c, n) }",

	// stdio (variadic bridges + file I/O)
	"gocrt_printf_v":   "func gocrt_printf_v(fmt, nargs, argsPtr int64) int64 { return gocrt.PrintfV(fmt, nargs, argsPtr) }",
	"gocrt_sprintf_v":  "func gocrt_sprintf_v(dst, fmt, nargs, argsPtr int64) int64 { return gocrt.SprintfV(dst, fmt, nargs, argsPtr) }",
	"gocrt_snprintf_v": "func gocrt_snprintf_v(dst, n, fmt, nargs, argsPtr int64) int64 { return gocrt.SnprintfV(dst, n, fmt, nargs, argsPtr) }",
	"gocrt_fprintf_v":  "func gocrt_fprintf_v(fp, fmt, nargs, argsPtr int64) int64 { return gocrt.FprintfV(fp, fmt, nargs, argsPtr) }",
	"gocrt_vprintf":    "func gocrt_vprintf(fmt, ap int64) int64 { return gocrt.Vprintf(fmt, ap) }",
	"gocrt_vsprintf":   "func gocrt_vsprintf(dst, fmt, ap int64) int64 { return gocrt.Vsprintf(dst, fmt, ap) }",
	"gocrt_vsnprintf":  "func gocrt_vsnprintf(dst, n, fmt, ap int64) int64 { return gocrt.Vsnprintf(dst, n, fmt, ap) }",
	"gocrt_vfprintf":   "func gocrt_vfprintf(fp, fmt, ap int64) int64 { return gocrt.Vfprintf(fp, fmt, ap) }",
	"gocrt_sscanf_v":   "func gocrt_sscanf_v(s, fmt, nargs, argsPtr int64) int64 { return gocrt.SscanfV(s, fmt, nargs, argsPtr) }",
	"gocrt_fscanf_v":   "func gocrt_fscanf_v(fp, fmt, nargs, argsPtr int64) int64 { return gocrt.FscanfV(fp, fmt, nargs, argsPtr) }",
	"gocrt_scanf_v":    "func gocrt_scanf_v(fmt, nargs, argsPtr int64) int64 { return gocrt.ScanfV(fmt, nargs, argsPtr) }",
	"gocrt_putchar":    "func gocrt_putchar(c int64) int64 { return gocrt.Putchar(c) }",
	"gocrt_getchar":    "func gocrt_getchar() int64 { return gocrt.Getchar() }",
	"gocrt_puts":       "func gocrt_puts(s int64) int64 { return gocrt.Puts(s) }",
	"gocrt_fopen":      "func gocrt_fopen(path, mode int64) int64 { return gocrt.Fopen(path, mode) }",
	"gocrt_fclose":     "func gocrt_fclose(fp int64) int64 { return gocrt.Fclose(fp) }",
	"gocrt_fread":      "func gocrt_fread(ptr, sz, n, fp int64) int64 { return gocrt.Fread(ptr, sz, n, fp) }",
	"gocrt_fwrite":     "func gocrt_fwrite(ptr, sz, n, fp int64) int64 { return gocrt.Fwrite(ptr, sz, n, fp) }",
	"gocrt_fgetc":      "func gocrt_fgetc(fp int64) int64 { return gocrt.Fgetc(fp) }",
	"gocrt_fputc":      "func gocrt_fputc(c, fp int64) int64 { return gocrt.Fputc(c, fp) }",
	"gocrt_fgets":      "func gocrt_fgets(s, n, fp int64) int64 { return gocrt.Fgets(s, n, fp) }",
	"gocrt_fputs":      "func gocrt_fputs(s, fp int64) int64 { return gocrt.Fputs(s, fp) }",
	"gocrt_ungetc":     "func gocrt_ungetc(c, fp int64) int64 { return gocrt.Ungetc(c, fp) }",
	"gocrt_feof":       "func gocrt_feof(fp int64) int64 { return gocrt.Feof(fp) }",
	"gocrt_ferror":     "func gocrt_ferror(fp int64) int64 { return gocrt.Ferror(fp) }",
	"gocrt_clearerr":   "func gocrt_clearerr(fp int64) { gocrt.Clearerr(fp) }",
	"gocrt_fflush":     "func gocrt_fflush(fp int64) int64 { return gocrt.Fflush(fp) }",
	"gocrt_rewind":     "func gocrt_rewind(fp int64) { gocrt.Rewind(fp) }",
	"gocrt_fseek":      "func gocrt_fseek(fp, off, whence int64) int64 { return gocrt.Fseek(fp, off, whence) }",
	"gocrt_ftell":      "func gocrt_ftell(fp int64) int64 { return gocrt.Ftell(fp) }",
	"gocrt_perror":     "func gocrt_perror(s int64) { gocrt.Perror(s) }",
	"gocrt_remove":     "func gocrt_remove(path int64) int64 { return gocrt.Remove(path) }",
	"gocrt_rename":     "func gocrt_rename(oldp, newp int64) int64 { return gocrt.Rename(oldp, newp) }",

	// Math
	"gocrt_sqrt":     "func gocrt_sqrt(x float64) float64 { return gocrt.Sqrt(x) }",
	"gocrt_sin":      "func gocrt_sin(x float64) float64 { return gocrt.Sin(x) }",
	"gocrt_cos":      "func gocrt_cos(x float64) float64 { return gocrt.Cos(x) }",
	"gocrt_tan":      "func gocrt_tan(x float64) float64 { return gocrt.Tan(x) }",
	"gocrt_asin":     "func gocrt_asin(x float64) float64 { return gocrt.Asin(x) }",
	"gocrt_acos":     "func gocrt_acos(x float64) float64 { return gocrt.Acos(x) }",
	"gocrt_atan":     "func gocrt_atan(x float64) float64 { return gocrt.Atan(x) }",
	"gocrt_atan2":    "func gocrt_atan2(y, x float64) float64 { return gocrt.Atan2(y, x) }",
	"gocrt_exp":      "func gocrt_exp(x float64) float64 { return gocrt.Exp(x) }",
	"gocrt_log":      "func gocrt_log(x float64) float64 { return gocrt.Log(x) }",
	"gocrt_log10":    "func gocrt_log10(x float64) float64 { return gocrt.Log10(x) }",
	"gocrt_log2":     "func gocrt_log2(x float64) float64 { return gocrt.Log2(x) }",
	"gocrt_pow":      "func gocrt_pow(x, y float64) float64 { return gocrt.Pow(x, y) }",
	"gocrt_floor":    "func gocrt_floor(x float64) float64 { return gocrt.Floor(x) }",
	"gocrt_ceil":     "func gocrt_ceil(x float64) float64 { return gocrt.Ceil(x) }",
	"gocrt_trunc":    "func gocrt_trunc(x float64) float64 { return gocrt.Trunc(x) }",
	"gocrt_round":    "func gocrt_round(x float64) float64 { return gocrt.Round(x) }",
	"gocrt_fabs":     "func gocrt_fabs(x float64) float64 { return gocrt.Fabs(x) }",
	"gocrt_fmod":     "func gocrt_fmod(x, y float64) float64 { return gocrt.Fmod(x, y) }",
	"gocrt_hypot":    "func gocrt_hypot(x, y float64) float64 { return gocrt.Hypot(x, y) }",
	"gocrt_cbrt":     "func gocrt_cbrt(x float64) float64 { return gocrt.Cbrt(x) }",
	"gocrt_sinh":     "func gocrt_sinh(x float64) float64 { return gocrt.Sinh(x) }",
	"gocrt_cosh":     "func gocrt_cosh(x float64) float64 { return gocrt.Cosh(x) }",
	"gocrt_tanh":     "func gocrt_tanh(x float64) float64 { return gocrt.Tanh(x) }",
	"gocrt_fmax":     "func gocrt_fmax(x, y float64) float64 { return gocrt.Fmax(x, y) }",
	"gocrt_fmin":     "func gocrt_fmin(x, y float64) float64 { return gocrt.Fmin(x, y) }",
	"gocrt_copysign": "func gocrt_copysign(x, y float64) float64 { return gocrt.Copysign(x, y) }",
	"gocrt_ldexp":    "func gocrt_ldexp(x float64, e int64) float64 { return gocrt.Ldexp(x, e) }",
	"gocrt_frexp":    "func gocrt_frexp(x float64, expPtr int64) float64 { return gocrt.Frexp(x, expPtr) }",
	"gocrt_isnan":    "func gocrt_isnan(x float64) int64 { return gocrt.Isnan(x) }",
	"gocrt_isinf":    "func gocrt_isinf(x float64) int64 { return gocrt.Isinf(x) }",
	"gocrt_isfinite": "func gocrt_isfinite(x float64) int64 { return gocrt.Isfinite(x) }",

	// Strings
	"gocrt_strlen":     "func gocrt_strlen(s int64) int64 { return gocrt.Strlen(s) }",
	"gocrt_strcpy":     "func gocrt_strcpy(dst, src int64) int64 { return gocrt.Strcpy(dst, src) }",
	"gocrt_strncpy":    "func gocrt_strncpy(dst, src, n int64) int64 { return gocrt.Strncpy(dst, src, n) }",
	"gocrt_strcat":     "func gocrt_strcat(dst, src int64) int64 { return gocrt.Strcat(dst, src) }",
	"gocrt_strncat":    "func gocrt_strncat(dst, src, n int64) int64 { return gocrt.Strncat(dst, src, n) }",
	"gocrt_strcmp":     "func gocrt_strcmp(a, b int64) int64 { return gocrt.Strcmp(a, b) }",
	"gocrt_strncmp":    "func gocrt_strncmp(a, b, n int64) int64 { return gocrt.Strncmp(a, b, n) }",
	"gocrt_strchr":     "func gocrt_strchr(s, c int64) int64 { return gocrt.Strchr(s, c) }",
	"gocrt_strstr":     "func gocrt_strstr(h, n int64) int64 { return gocrt.Strstr(h, n) }",
	"gocrt_strtok":     "func gocrt_strtok(s, d int64) int64 { return gocrt.Strtok(s, d) }",
	"gocrt_strndup":    "func gocrt_strndup(s, n int64) int64 { return gocrt.Strndup(s, n) }",
	"gocrt_strnlen":    "func gocrt_strnlen(s, n int64) int64 { return gocrt.Strnlen(s, n) }",
	"gocrt_strrchr":    "func gocrt_strrchr(s, c int64) int64 { return gocrt.Strrchr(s, c) }",
	"gocrt_strspn":     "func gocrt_strspn(s, a int64) int64 { return gocrt.Strspn(s, a) }",
	"gocrt_strcspn":    "func gocrt_strcspn(s, r int64) int64 { return gocrt.Strcspn(s, r) }",
	"gocrt_strpbrk":    "func gocrt_strpbrk(s, a int64) int64 { return gocrt.Strpbrk(s, a) }",
	"gocrt_strcasecmp": "func gocrt_strcasecmp(a, b int64) int64 { return gocrt.Strcasecmp(a, b) }",
	"gocrt_strerror":   "func gocrt_strerror(n int64) int64 { return gocrt.Strerror(n) }",

	// Wide strings
	"gocrt_wcslen":  "func gocrt_wcslen(s int64) int64 { return gocrt.Wcslen(s) }",
	"gocrt_wcscmp":  "func gocrt_wcscmp(a, b int64) int64 { return gocrt.Wcscmp(a, b) }",
	"gocrt_wcscpy":  "func gocrt_wcscpy(dst, src int64) int64 { return gocrt.Wcscpy(dst, src) }",
	"gocrt_wcsncpy": "func gocrt_wcsncpy(dst, src, n int64) int64 { return gocrt.Wcsncpy(dst, src, n) }",
	"gocrt_wcscat":  "func gocrt_wcscat(dst, src int64) int64 { return gocrt.Wcscat(dst, src) }",

	// Number conversions
	"gocrt_atoi":      "func gocrt_atoi(s int64) int64 { return gocrt.Atoi(s) }",
	"gocrt_atol":      "func gocrt_atol(s int64) int64 { return gocrt.Atol(s) }",
	"gocrt_atoll":     "func gocrt_atoll(s int64) int64 { return gocrt.Atoll(s) }",
	"gocrt_atof":      "func gocrt_atof(s int64) float64 { return gocrt.Atof(s) }",
	"gocrt_strtod":    "func gocrt_strtod(s, end int64) float64 { return gocrt.Strtod(s, end) }",
	"gocrt_strtof":    "func gocrt_strtof(s, end int64) float64 { return gocrt.Strtof(s, end) }",
	"gocrt_strtol":    "func gocrt_strtol(s, end, base int64) int64 { return gocrt.Strtol(s, end, base) }",
	"gocrt_strtoul":   "func gocrt_strtoul(s, end, base int64) int64 { return gocrt.Strtoul(s, end, base) }",
	"gocrt_strtoll":   "func gocrt_strtoll(s, end, base int64) int64 { return gocrt.Strtoll(s, end, base) }",
	"gocrt_strtoull":  "func gocrt_strtoull(s, end, base int64) int64 { return gocrt.Strtoull(s, end, base) }",
	"gocrt_imaxabs":   "func gocrt_imaxabs(j int64) int64 { return gocrt.Imaxabs(j) }",
	"gocrt_strtoimax": "func gocrt_strtoimax(s, end, base int64) int64 { return gocrt.Strtoimax(s, end, base) }",
	"gocrt_strtoumax": "func gocrt_strtoumax(s, end, base int64) int64 { return gocrt.Strtoumax(s, end, base) }",

	// Process / env
	"gocrt_exit":   "func gocrt_exit(status int64) { gocrt.Exit(status) }",
	"gocrt_abort":  "func gocrt_abort() { gocrt.Abort() }",
	"gocrt_getenv": "func gocrt_getenv(name int64) int64 { return gocrt.Getenv(name) }",
	"gocrt_system": "func gocrt_system(cmd int64) int64 { return gocrt.System(cmd) }",

	// Time
	"gocrt_time":      "func gocrt_time(t int64) int64 { return gocrt.Time(t) }",
	"gocrt_clock":     "func gocrt_clock() int64 { return gocrt.Clock() }",
	"gocrt_difftime":  "func gocrt_difftime(t1, t0 int64) float64 { return gocrt.Difftime(t1, t0) }",
	"gocrt_localtime": "func gocrt_localtime(t int64) int64 { return gocrt.Localtime(t) }",
	"gocrt_gmtime":    "func gocrt_gmtime(t int64) int64 { return gocrt.Gmtime(t) }",
	"gocrt_mktime":    "func gocrt_mktime(tm int64) int64 { return gocrt.Mktime(tm) }",
	"gocrt_asctime":   "func gocrt_asctime(tm int64) int64 { return gocrt.Asctime(tm) }",
	"gocrt_ctime":     "func gocrt_ctime(t int64) int64 { return gocrt.Ctime(t) }",

	// errno / math / rand
	"gocrt_errno_location": "func gocrt_errno_location() int64 { return gocrt.ErrnoLocation() }",
	"gocrt_abs":            "func gocrt_abs(j int64) int64 { return gocrt.Abs(j) }",
	"gocrt_labs":           "func gocrt_labs(j int64) int64 { return gocrt.Labs(j) }",
	"gocrt_llabs":          "func gocrt_llabs(j int64) int64 { return gocrt.Llabs(j) }",
	"gocrt_div":            "func gocrt_div(n, d int64) int64 { return gocrt.Div(n, d) }",
	"gocrt_ldiv":           "func gocrt_ldiv(n, d int64) int64 { return gocrt.Ldiv(n, d) }",
	"gocrt_lldiv":          "func gocrt_lldiv(n, d int64) int64 { return gocrt.Lldiv(n, d) }",
	"gocrt_rand":           "func gocrt_rand() int64 { return gocrt.Rand() }",
	"gocrt_srand":          "func gocrt_srand(seed int64) { gocrt.Srand(seed) }",

	// ctype
	"gocrt_isalpha":  "func gocrt_isalpha(c int64) int64 { return gocrt.IsAlpha(c) }",
	"gocrt_isdigit":  "func gocrt_isdigit(c int64) int64 { return gocrt.IsDigit(c) }",
	"gocrt_isspace":  "func gocrt_isspace(c int64) int64 { return gocrt.IsSpace(c) }",
	"gocrt_isalnum":  "func gocrt_isalnum(c int64) int64 { return gocrt.IsAlnum(c) }",
	"gocrt_isupper":  "func gocrt_isupper(c int64) int64 { return gocrt.IsUpper(c) }",
	"gocrt_islower":  "func gocrt_islower(c int64) int64 { return gocrt.IsLower(c) }",
	"gocrt_isxdigit": "func gocrt_isxdigit(c int64) int64 { return gocrt.IsXdigit(c) }",
	"gocrt_isprint":  "func gocrt_isprint(c int64) int64 { return gocrt.IsPrint(c) }",
	"gocrt_isgraph":  "func gocrt_isgraph(c int64) int64 { return gocrt.IsGraph(c) }",
	"gocrt_iscntrl":  "func gocrt_iscntrl(c int64) int64 { return gocrt.IsCntrl(c) }",
	"gocrt_ispunct":  "func gocrt_ispunct(c int64) int64 { return gocrt.IsPunct(c) }",
	"gocrt_isblank":  "func gocrt_isblank(c int64) int64 { return gocrt.IsBlank(c) }",
	"gocrt_toupper":  "func gocrt_toupper(c int64) int64 { return gocrt.ToUpper(c) }",
	"gocrt_tolower":  "func gocrt_tolower(c int64) int64 { return gocrt.ToLower(c) }",

	// qsort / bsearch
	"gocrt_qsort":   "func gocrt_qsort(base, n, sz, cmp int64) { gocrt.Qsort(base, n, sz, cmp) }",
	"gocrt_bsearch": "func gocrt_bsearch(key, base, n, sz, cmp int64) int64 { return gocrt.Bsearch(key, base, n, sz, cmp) }",

	// POSIX
	"gocrt_mmap":   "func gocrt_mmap(addr, length, prot, flags, fd, off int64) int64 { return gocrt.Mmap(addr, length, prot, flags, fd, off) }",
	"gocrt_munmap": "func gocrt_munmap(addr, length int64) int64 { return gocrt.Munmap(addr, length) }",
	"gocrt_msync":  "func gocrt_msync(addr, length, flags int64) int64 { return gocrt.Msync(addr, length, flags) }",
	"gocrt_ioctl":  "func gocrt_ioctl(fd, req, arg int64) int64 { return gocrt.Ioctl(fd, req, arg) }",
}

// CallbackFunc describes a C function compiled with a Plan 9 __gocc_addr_<name>
// address-getter helper for automatic dynamic DLL callback registration.
type CallbackFunc struct {
	Name  string
	NArgs int
}

func isCallbackEligible(fd *parser.FunctionDecl) bool {
	if len(fd.Params) > 6 || fd.IsVariadic {
		return false
	}
	if needsSret(fd.Type) || isInt128Type(fd.Type) || isComplexType(fd.Type) || isFloatType(fd.Type) {
		return false
	}
	for _, p := range fd.Params {
		if (isStructValType(p.Type) && p.Type.Size > 8) || isInt128Type(p.Type) || isComplexType(p.Type) || isFloatType(p.Type) {
			return false
		}
	}
	return true
}

// GoCodegen is the common interface implemented by Plan 9 assembly generators
// (amd64 Generator and arm64 ARM64Generator) for Go bridge generation.
type GoCodegen interface {
	UsedRuntimeFuncs() map[string]bool
	UsedExternFuncs() map[string]bool
	CallbackFuncs() []CallbackFunc
	Constructors() []string
	GetMainSymbol() string
}

// GetMainSymbol returns the configured C main symbol name.
func (g *Generator) GetMainSymbol() string { return g.MainSymbol }

// GenerateGoBridge produces a Go source file that wires all referenced gocrt
// runtime wrappers, runs any __attribute__((constructor)) functions, and (when
// pkgName == "main" and the C program defines main) provides a Go func main()
// entry point passing os.Args as C argc/argv and exiting with C main's status.
func GenerateGoBridge(g GoCodegen, prog *parser.Program, pkgName string) string {
	return GenerateGoBridgeWithLibs(g, prog, pkgName, nil)
}

// GenerateGoBridgeWithLibs is like GenerateGoBridge, and additionally emits
// pure-Go (CGO_ENABLED=0) dynamic DLL FFI wrappers and automatic Win64 callback
// registrations for referenced external Windows / -l <dll> symbols.
func GenerateGoBridgeWithLibs(g GoCodegen, prog *parser.Program, pkgName string, linkLibs []string) string {
	return GenerateGoBridgeWithImport(g, prog, pkgName, linkLibs, "goc/runtime/gocrt")
}

// GenerateGoBridgeWithImport is like GenerateGoBridgeWithLibs but imports the
// C runtime from gocrtPath instead of goc/runtime/gocrt. gocc uses this to
// build self-contained programs that vendor gocrt into the temporary module
// rather than depending on the goc source tree.
func GenerateGoBridgeWithImport(g GoCodegen, prog *parser.Program, pkgName string, linkLibs []string, gocrtPath string) string {
	if pkgName == "" {
		pkgName = "main"
	}
	used := g.UsedRuntimeFuncs()
	var syms []string
	for k := range used {
		if _, ok := goRuntimeWrappers[k]; ok {
			syms = append(syms, k)
		}
	}
	sort.Strings(syms)

	var mainFn *parser.FunctionDecl
	externDecls := make(map[string]*parser.FunctionDecl)
	if prog != nil {
		for _, d := range prog.Decls {
			fd, ok := d.(*parser.FunctionDecl)
			if !ok {
				continue
			}
			if fd.Name == "main" && fd.Body != nil && !fd.IsExtern {
				mainFn = fd
			}
			if fd.Body == nil && fd.Name != "" {
				prev := externDecls[fd.Name]
				if prev == nil || len(fd.Params) > len(prev.Params) || (fd.IsVariadic && !prev.IsVariadic) {
					externDecls[fd.Name] = fd
				}
			}
		}
	}

	// Normalize user-provided -l DLL names (skip standard C/math libs handled by gocrt).
	var userDLLs []string
	seenDLL := make(map[string]bool)
	for _, lib := range linkLibs {
		l := strings.ToLower(lib)
		if l == "" || l == "c" || l == "m" || l == "msvcrt" {
			continue
		}
		if !strings.HasSuffix(l, ".dll") {
			lib += ".dll"
		}
		kl := strings.ToLower(lib)
		if !seenDLL[kl] {
			seenDLL[kl] = true
			userDLLs = append(userDLLs, lib)
		}
	}

	// Build pure-Go dynamic DLL wrappers for referenced external C symbols.
	var extNames []string
	for k := range g.UsedExternFuncs() {
		if _, isRt := runtimeFuncs[k]; isRt {
			continue
		}
		if _, isWrap := goRuntimeWrappers[k]; isWrap {
			continue
		}
		extNames = append(extNames, k)
	}
	sort.Strings(extNames)

	var extWrappers []string
	needStructPin := false
	needMath := false
	for _, sym := range extNames {
		known := pewrite.KnownImportDLL(sym)
		var dlls []string
		switch {
		case known != "" && known != "msvcrt.dll":
			if known == "libraylib.dll" && len(userDLLs) > 0 {
				dlls = append([]string(nil), userDLLs...)
				found := false
				for _, d := range dlls {
					if strings.EqualFold(d, known) {
						found = true
						break
					}
				}
				if !found {
					dlls = append(dlls, known)
				}
			} else {
				dlls = []string{known}
			}
		case len(userDLLs) > 0:
			dlls = userDLLs
		case known != "":
			dlls = []string{known}
		default:
			continue
		}
		code, pin, useMath := buildExternalDLLWrapper(sym, externDecls[sym], dlls)
		if pin {
			needStructPin = true
		}
		if useMath {
			needMath = true
		}
		extWrappers = append(extWrappers, code)
	}

	var cbFuncs []CallbackFunc
	if len(extWrappers) > 0 {
		cbFuncs = g.CallbackFuncs()
	}

	hasCtors := len(g.Constructors()) > 0
	emitMain := pkgName == "main" && mainFn != nil
	needArgv := emitMain && len(mainFn.Params) >= 2
	needOS := emitMain && (len(mainFn.Params) >= 1 || !(mainFn.Type.Base == "void" && mainFn.Type.Pointers == 0))

	var b strings.Builder
	b.WriteString("// Code generated by gocc --go; DO NOT EDIT.\n")
	fmt.Fprintf(&b, "package %s\n\n", pkgName)

	var imports []string
	if needMath {
		imports = append(imports, `"math"`)
	}
	if needOS {
		imports = append(imports, `"os"`)
	}
	if needArgv || needStructPin {
		imports = append(imports, `"runtime"`, `"unsafe"`)
	}
	if len(syms) > 0 || emitMain || len(extWrappers) > 0 || len(cbFuncs) > 0 {
		imports = append(imports, fmt.Sprintf("%q", gocrtPath))
	}
	if len(imports) > 0 {
		b.WriteString("import (\n")
		for _, imp := range imports {
			fmt.Fprintf(&b, "\t%s\n", imp)
		}
		b.WriteString(")\n\n")
	}

	for _, sym := range syms {
		b.WriteString(goRuntimeWrappers[sym])
		b.WriteByte('\n')
	}
	if len(syms) > 0 {
		b.WriteByte('\n')
	}

	if len(cbFuncs) > 0 {
		for _, cb := range cbFuncs {
			fmt.Fprintf(&b, "func __gocc_addr_%s() int64\n", cb.Name)
		}
		b.WriteString("\nfunc init() {\n")
		for _, cb := range cbFuncs {
			fmt.Fprintf(&b, "\tgocrt.RegisterCFunc(__gocc_addr_%s(), %d)\n", cb.Name, cb.NArgs)
		}
		b.WriteString("}\n\n")
	}

	if len(extWrappers) > 0 {
		for _, w := range extWrappers {
			b.WriteString(w)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	if hasCtors {
		b.WriteString("func __gocc_ctors()\n\n")
		if pkgName != "main" {
			b.WriteString("func init() {\n\t__gocc_ctors()\n}\n\n")
		}
	}

	// For reusable library packages (pkgName != "main"), emit Go declarations
	// and exported wrappers for every non-static C function so Go packages can
	// import and statically link C libraries directly via `go build`.
	if pkgName != "main" && prog != nil {
		seen := map[string]bool{}
		for _, d := range prog.Decls {
			fd, ok := d.(*parser.FunctionDecl)
			if !ok || fd.Body == nil || fd.IsStatic || fd.IsVariadic || fd.Name == "" || seen[fd.Name] {
				continue
			}
			// Skip functions with >8-byte struct sret/params or 128-bit/complex signatures
			if needsSret(fd.Type) || isInt128Type(fd.Type) || isComplexType(fd.Type) {
				continue
			}
			skip := false
			for _, p := range fd.Params {
				if (isStructValType(p.Type) && p.Type.Size > 8) || isInt128Type(p.Type) || isComplexType(p.Type) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			seen[fd.Name] = true
			var params, callArgs []string
			for i, p := range fd.Params {
				pname := fmt.Sprintf("a%d", i)
				ptype := "int64"
				if isFloatType(p.Type) {
					ptype = "float64"
				}
				params = append(params, pname+" "+ptype)
				callArgs = append(callArgs, pname)
			}
			retType := ""
			if !(fd.Type.Base == "void" && fd.Type.Pointers == 0) {
				if isFloatType(fd.Type) {
					retType = " float64"
				} else {
					retType = " int64"
				}
			}
			fmt.Fprintf(&b, "func %s(%s)%s\n", fd.Name, strings.Join(params, ", "), retType)
			expName := exportGoName(fd.Name)
			if expName != fd.Name && !seen[expName] {
				seen[expName] = true
				if retType != "" {
					fmt.Fprintf(&b, "func %s(%s)%s { return %s(%s) }\n",
						expName, strings.Join(params, ", "), retType, fd.Name, strings.Join(callArgs, ", "))
				} else {
					fmt.Fprintf(&b, "func %s(%s) { %s(%s) }\n",
						expName, strings.Join(params, ", "), fd.Name, strings.Join(callArgs, ", "))
				}
			}
		}
		if len(seen) > 0 {
			b.WriteByte('\n')
		}
	}

	if emitMain {
		cMain := g.GetMainSymbol()
		if cMain == "" {
			cMain = "goc_c_main"
		}
		isVoid := mainFn.Type.Base == "void" && mainFn.Type.Pointers == 0
		retSig := " int64"
		if isVoid {
			retSig = ""
		}
		switch {
		case len(mainFn.Params) >= 2:
			fmt.Fprintf(&b, "func %s(argc, argv int64)%s\n\n", cMain, retSig)
			b.WriteString("func main() {\n")
			b.WriteString("\tgocrt.WarmStack()\n")
			if hasCtors {
				b.WriteString("\t__gocc_ctors()\n")
			}
			b.WriteString("\tvar pin runtime.Pinner\n")
			b.WriteString("\tdefer pin.Unpin()\n")
			b.WriteString("\tstrs := make([][]byte, len(os.Args))\n")
			b.WriteString("\tptrs := make([]int64, len(os.Args)+1)\n")
			b.WriteString("\tfor i, a := range os.Args {\n")
			b.WriteString("\t\tbuf := append([]byte(a), 0)\n")
			b.WriteString("\t\tpin.Pin(&buf[0])\n")
			b.WriteString("\t\tstrs[i] = buf\n")
			b.WriteString("\t\tptrs[i] = int64(uintptr(unsafe.Pointer(&buf[0])))\n")
			b.WriteString("\t}\n")
			b.WriteString("\tpin.Pin(&ptrs[0])\n")
			b.WriteString("\targvPtr := int64(uintptr(unsafe.Pointer(&ptrs[0])))\n")
			if isVoid {
				fmt.Fprintf(&b, "\t%s(int64(len(os.Args)), argvPtr)\n", cMain)
				b.WriteString("\truntime.KeepAlive(strs)\n")
				b.WriteString("\truntime.KeepAlive(ptrs)\n")
			} else {
				fmt.Fprintf(&b, "\trc := %s(int64(len(os.Args)), argvPtr)\n", cMain)
				b.WriteString("\truntime.KeepAlive(strs)\n")
				b.WriteString("\truntime.KeepAlive(ptrs)\n")
				b.WriteString("\tif rc != 0 {\n\t\tos.Exit(int(rc))\n\t}\n")
			}
			b.WriteString("}\n")
		case len(mainFn.Params) == 1:
			fmt.Fprintf(&b, "func %s(argc int64)%s\n\n", cMain, retSig)
			b.WriteString("func main() {\n")
			b.WriteString("\tgocrt.WarmStack()\n")
			if hasCtors {
				b.WriteString("\t__gocc_ctors()\n")
			}
			if isVoid {
				fmt.Fprintf(&b, "\t%s(int64(len(os.Args)))\n", cMain)
			} else {
				fmt.Fprintf(&b, "\trc := %s(int64(len(os.Args)))\n", cMain)
				b.WriteString("\tif rc != 0 {\n\t\tos.Exit(int(rc))\n\t}\n")
			}
			b.WriteString("}\n")
		default:
			fmt.Fprintf(&b, "func %s()%s\n\n", cMain, retSig)
			b.WriteString("func main() {\n")
			b.WriteString("\tgocrt.WarmStack()\n")
			if hasCtors {
				b.WriteString("\t__gocc_ctors()\n")
			}
			if isVoid {
				fmt.Fprintf(&b, "\t%s()\n", cMain)
			} else {
				fmt.Fprintf(&b, "\trc := %s()\n", cMain)
				b.WriteString("\tif rc != 0 {\n\t\tos.Exit(int(rc))\n\t}\n")
			}
			b.WriteString("}\n")
		}
	}

	return b.String()
}

func exportGoName(name string) string {
	if name == "" {
		return ""
	}
	c := name[0]
	if c >= 'a' && c <= 'z' {
		return string(c-'a'+'A') + name[1:]
	}
	if c >= 'A' && c <= 'Z' {
		return name
	}
	return "C_" + name
}

func formatDLLSliceLit(dlls []string) string {
	quoted := make([]string, len(dlls))
	for i, d := range dlls {
		quoted[i] = fmt.Sprintf("%q", d)
	}
	return "[]string{" + strings.Join(quoted, ", ") + "}"
}

func formatDLLReturn(retTS parser.TypeSpec, expr string) (retSig, retStmt string, needMath bool) {
	if needsSret(retTS) || (retTS.Base == "void" && retTS.Pointers == 0) {
		return "", expr, false
	}
	if isFloatType(retTS) {
		if retTS.Size == 4 {
			return " float64", fmt.Sprintf("return float64(math.Float32frombits(uint32(%s)))", expr), true
		}
		return " float64", fmt.Sprintf("return math.Float64frombits(uint64(%s))", expr), true
	}
	if retTS.Pointers == 0 && !isStructValType(retTS) && retTS.ArrayLen == 0 {
		if retTS.IsBool {
			return " int64", fmt.Sprintf("if %s != 0 { return 1 }; return 0", expr), false
		}
		switch retTS.Size {
		case 1:
			if retTS.IsUnsigned {
				return " int64", fmt.Sprintf("return int64(uint8(%s))", expr), false
			}
			return " int64", fmt.Sprintf("return int64(int8(%s))", expr), false
		case 2:
			if retTS.IsUnsigned {
				return " int64", fmt.Sprintf("return int64(uint16(%s))", expr), false
			}
			return " int64", fmt.Sprintf("return int64(int16(%s))", expr), false
		case 4:
			if retTS.IsUnsigned {
				return " int64", fmt.Sprintf("return int64(uint32(%s))", expr), false
			}
			return " int64", fmt.Sprintf("return int64(int32(%s))", expr), false
		}
	}
	return " int64", fmt.Sprintf("return %s", expr), false
}

func buildExternalDLLWrapper(sym string, fd *parser.FunctionDecl, dlls []string) (code string, needPin, needMath bool) {
	var retTS parser.TypeSpec
	if fd != nil {
		retTS = fd.Type
	} else {
		retTS = parser.TypeSpec{Base: "long", Size: 8}
	}

	// Special Win32 struct-embedded callback wrappers.
	if sym == "RegisterClassExA" || sym == "RegisterClassA" {
		helper := "gocrt.DLLCallRegisterClassExA"
		if sym == "RegisterClassA" {
			helper = "gocrt.DLLCallRegisterClassA"
		}
		retSig, retStmt, rm := formatDLLReturn(retTS, helper+"(a0)")
		return fmt.Sprintf("func %s(a0 int64)%s { %s }", sym, retSig, retStmt), false, rm
	}

	dllLit := formatDLLSliceLit(dlls)
	var params []parser.ParamDecl
	if fd != nil {
		params = fd.Params
		if len(params) == 1 && params[0].Type.Base == "void" && params[0].Type.Pointers == 0 {
			params = nil
		}
	}

	if fd != nil && fd.IsVariadic {
		var goParams []string
		var fixedExprs []string
		for i, p := range params {
			pname := fmt.Sprintf("a%d", i)
			if isFloatType(p.Type) {
				needMath = true
				goParams = append(goParams, pname+" float64")
				if p.Type.Size == 4 {
					fixedExprs = append(fixedExprs, fmt.Sprintf("int64(math.Float32bits(float32(%s)))", pname))
				} else {
					fixedExprs = append(fixedExprs, fmt.Sprintf("int64(math.Float64bits(%s))", pname))
				}
			} else {
				goParams = append(goParams, pname+" int64")
				fixedExprs = append(fixedExprs, pname)
			}
		}
		goParams = append(goParams, "nargs int64", "argsPtr int64")
		callExpr := fmt.Sprintf("gocrt.DLLCallVariadic(%s, %q, []int64{%s}, nargs, argsPtr)",
			dllLit, sym, strings.Join(fixedExprs, ", "))
		retSig, retStmt, rm := formatDLLReturn(retTS, callExpr)
		needMath = needMath || rm
		return fmt.Sprintf("func %s(%s)%s { %s }", sym, strings.Join(goParams, ", "), retSig, retStmt), false, needMath
	}

	var goParams []string
	var callArgs []string
	var setupLines []string
	var keepLines []string
	if needsSret(retTS) {
		goParams = append(goParams, "sret int64")
		callArgs = append(callArgs, "sret")
	}
	for i, p := range params {
		if isStructValType(p.Type) && p.Type.Size > 8 {
			needPin = true
			slots := alignUp(p.Type.Size, 8) / 8
			var slotNames []string
			for s := 0; s < slots; s++ {
				sn := fmt.Sprintf("a%d_%d", i, s)
				goParams = append(goParams, sn+" int64")
				slotNames = append(slotNames, sn)
			}
			sname := fmt.Sprintf("s%d", i)
			setupLines = append(setupLines, fmt.Sprintf("\t%s := []int64{%s}", sname, strings.Join(slotNames, ", ")))
			setupLines = append(setupLines, fmt.Sprintf("\tpin.Pin(&%s[0])", sname))
			callArgs = append(callArgs, fmt.Sprintf("int64(uintptr(unsafe.Pointer(&%s[0])))", sname))
			keepLines = append(keepLines, fmt.Sprintf("\truntime.KeepAlive(%s)", sname))
		} else if isFloatType(p.Type) {
			needMath = true
			pname := fmt.Sprintf("a%d", i)
			goParams = append(goParams, pname+" float64")
			if p.Type.Size == 4 {
				callArgs = append(callArgs, fmt.Sprintf("int64(math.Float32bits(float32(%s)))", pname))
			} else {
				callArgs = append(callArgs, fmt.Sprintf("int64(math.Float64bits(%s))", pname))
			}
		} else {
			pname := fmt.Sprintf("a%d", i)
			goParams = append(goParams, pname+" int64")
			callArgs = append(callArgs, pname)
		}
	}

	var callExpr string
	if len(callArgs) == 0 {
		callExpr = fmt.Sprintf("gocrt.DLLCall(%s, %q)", dllLit, sym)
	} else {
		callExpr = fmt.Sprintf("gocrt.DLLCall(%s, %q, %s)", dllLit, sym, strings.Join(callArgs, ", "))
	}

	if !needPin {
		retSig, retStmt, rm := formatDLLReturn(retTS, callExpr)
		needMath = needMath || rm
		return fmt.Sprintf("func %s(%s)%s { %s }", sym, strings.Join(goParams, ", "), retSig, retStmt), false, needMath
	}

	retSig, retStmt, rm := formatDLLReturn(retTS, "r")
	needMath = needMath || rm
	var sb strings.Builder
	fmt.Fprintf(&sb, "func %s(%s)%s {\n", sym, strings.Join(goParams, ", "), retSig)
	sb.WriteString("\tvar pin runtime.Pinner\n\tdefer pin.Unpin()\n")
	for _, l := range setupLines {
		sb.WriteString(l)
		sb.WriteByte('\n')
	}
	if retSig == "" {
		fmt.Fprintf(&sb, "\t%s\n", callExpr)
		for _, l := range keepLines {
			sb.WriteString(l)
			sb.WriteByte('\n')
		}
	} else {
		fmt.Fprintf(&sb, "\tr := %s\n", callExpr)
		for _, l := range keepLines {
			sb.WriteString(l)
			sb.WriteByte('\n')
		}
		fmt.Fprintf(&sb, "\t%s\n", retStmt)
	}
	sb.WriteString("}")
	return sb.String(), true, needMath
}
