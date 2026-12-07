package codegen

import (
	"encoding/binary"
	"fmt"
	"math"
	"unicode/utf16"

	"goc/internal/parser"
)

// runtimeFuncs maps C extern function names to local Go wrapper symbol names.
var runtimeFuncs = map[string]string{
	// Convenience functions
	"print_int": "·gocrt_print_int",
	"print_str": "·gocrt_print_str",
	"print_hex": "·gocrt_print_hex",

	// Heap memory
	"malloc":  "·gocrt_malloc",
	"free":    "·gocrt_free",
	"calloc":  "·gocrt_calloc",
	"realloc": "·gocrt_realloc",
	"strdup":  "·gocrt_strdup",

	// Memory operations
	"memset":  "·gocrt_memset",
	"memcpy":  "·gocrt_memcpy",
	"memmove": "·gocrt_memmove",
	"memcmp":  "·gocrt_memcmp",

	// GCC/Clang __builtin_ aliases
	"__builtin_memset":  "·gocrt_memset",
	"__builtin_memcpy":  "·gocrt_memcpy",
	"__builtin_memmove": "·gocrt_memmove",
	"__builtin_memcmp":  "·gocrt_memcmp",
	"__builtin_strlen":  "·gocrt_strlen",
	"__builtin_strcpy":  "·gocrt_strcpy",
	"__builtin_strncpy": "·gocrt_strncpy",
	"__builtin_strcat":  "·gocrt_strcat",
	"__builtin_strcmp":  "·gocrt_strcmp",
	"__builtin_strchr":  "·gocrt_strchr",
	"__builtin_abs":     "·gocrt_abs",
	"__builtin_labs":    "·gocrt_labs",
	"__builtin_llabs":   "·gocrt_llabs",
	"__builtin_exit":    "·gocrt_exit",
	"__builtin_abort":   "·gocrt_abort",
	"__builtin_puts":    "·gocrt_puts",

	// stdio
	"printf":    "·gocrt_printf_v",
	"sprintf":   "·gocrt_sprintf_v",
	"snprintf":  "·gocrt_snprintf_v",
	"fprintf":   "·gocrt_fprintf_v",
	"vprintf":   "·gocrt_vprintf",
	"vsprintf":  "·gocrt_vsprintf",
	"vsnprintf": "·gocrt_vsnprintf",
	"vfprintf":  "·gocrt_vfprintf",
	"sscanf":   "·gocrt_sscanf_v",
	"fscanf":   "·gocrt_fscanf_v",
	"scanf":    "·gocrt_scanf_v",
	"putchar":  "·gocrt_putchar",
	"getchar":  "·gocrt_getchar",
	"puts":     "·gocrt_puts",
	"fopen":    "·gocrt_fopen",
	"fclose":   "·gocrt_fclose",
	"fread":    "·gocrt_fread",
	"fwrite":   "·gocrt_fwrite",
	"fgetc":    "·gocrt_fgetc",
	"fputc":    "·gocrt_fputc",
	"getc":     "·gocrt_fgetc",
	"putc":     "·gocrt_fputc",
	"fgets":    "·gocrt_fgets",
	"fputs":    "·gocrt_fputs",
	"ungetc":   "·gocrt_ungetc",
	"feof":     "·gocrt_feof",
	"ferror":   "·gocrt_ferror",
	"clearerr": "·gocrt_clearerr",
	"fflush":   "·gocrt_fflush",
	"rewind":   "·gocrt_rewind",
	"fseek":    "·gocrt_fseek",
	"ftell":    "·gocrt_ftell",
	"perror":   "·gocrt_perror",
	"remove":   "·gocrt_remove",
	"rename":   "·gocrt_rename",

	// Math (float64 ABI0 stack params & return)
	"sqrt":     "·gocrt_sqrt",
	"sin":      "·gocrt_sin",
	"cos":      "·gocrt_cos",
	"tan":      "·gocrt_tan",
	"asin":     "·gocrt_asin",
	"acos":     "·gocrt_acos",
	"atan":     "·gocrt_atan",
	"atan2":    "·gocrt_atan2",
	"exp":      "·gocrt_exp",
	"log":      "·gocrt_log",
	"log10":    "·gocrt_log10",
	"log2":     "·gocrt_log2",
	"pow":      "·gocrt_pow",
	"floor":    "·gocrt_floor",
	"ceil":     "·gocrt_ceil",
	"trunc":    "·gocrt_trunc",
	"round":    "·gocrt_round",
	"fabs":     "·gocrt_fabs",
	"fmod":     "·gocrt_fmod",
	"hypot":    "·gocrt_hypot",
	"cbrt":     "·gocrt_cbrt",
	"sinh":     "·gocrt_sinh",
	"cosh":     "·gocrt_cosh",
	"tanh":     "·gocrt_tanh",
	"fmax":     "·gocrt_fmax",
	"fmin":     "·gocrt_fmin",
	"copysign": "·gocrt_copysign",
	"ldexp":    "·gocrt_ldexp",
	"frexp":    "·gocrt_frexp",
	"isnan":    "·gocrt_isnan",
	"isinf":    "·gocrt_isinf",
	"isfinite": "·gocrt_isfinite",

	// String operations
	"strlen":     "·gocrt_strlen",
	"strcpy":     "·gocrt_strcpy",
	"strncpy":    "·gocrt_strncpy",
	"strcat":     "·gocrt_strcat",
	"strncat":    "·gocrt_strncat",
	"strcmp":     "·gocrt_strcmp",
	"strncmp":    "·gocrt_strncmp",
	"strchr":     "·gocrt_strchr",
	"strstr":     "·gocrt_strstr",
	"strtok":     "·gocrt_strtok",
	"strndup":    "·gocrt_strndup",
	"strnlen":    "·gocrt_strnlen",
	"strrchr":    "·gocrt_strrchr",
	"strspn":     "·gocrt_strspn",
	"strcspn":    "·gocrt_strcspn",
	"strpbrk":    "·gocrt_strpbrk",
	"strcasecmp": "·gocrt_strcasecmp",
	"strerror":   "·gocrt_strerror",
	"memchr":     "·gocrt_memchr",

	// Wide strings (UTF-16 wchar_t)
	"wcslen":  "·gocrt_wcslen",
	"wcscmp":  "·gocrt_wcscmp",
	"wcscpy":  "·gocrt_wcscpy",
	"wcsncpy": "·gocrt_wcsncpy",
	"wcscat":  "·gocrt_wcscat",

	// Number conversion
	"atoi":      "·gocrt_atoi",
	"atol":      "·gocrt_atol",
	"atoll":     "·gocrt_atoll",
	"atof":      "·gocrt_atof",
	"strtod":    "·gocrt_strtod",
	"strtof":    "·gocrt_strtof",
	"strtol":    "·gocrt_strtol",
	"strtoul":   "·gocrt_strtoul",
	"strtoll":   "·gocrt_strtoll",
	"strtoull":  "·gocrt_strtoull",
	"imaxabs":   "·gocrt_imaxabs",
	"strtoimax": "·gocrt_strtoimax",
	"strtoumax": "·gocrt_strtoumax",

	// Process control / env
	"exit":   "·gocrt_exit",
	"abort":  "·gocrt_abort",
	"getenv": "·gocrt_getenv",
	"system": "·gocrt_system",

	// Time
	"time":      "·gocrt_time",
	"clock":     "·gocrt_clock",
	"difftime":  "·gocrt_difftime",
	"localtime": "·gocrt_localtime",
	"gmtime":    "·gocrt_gmtime",
	"mktime":    "·gocrt_mktime",
	"asctime":   "·gocrt_asctime",
	"ctime":     "·gocrt_ctime",

	// errno
	"__errno_location": "·gocrt_errno_location",

	// Integer math
	"abs":   "·gocrt_abs",
	"labs":  "·gocrt_labs",
	"llabs": "·gocrt_llabs",
	"div":   "·gocrt_div",
	"ldiv":  "·gocrt_ldiv",
	"lldiv": "·gocrt_lldiv",
	"rand":  "·gocrt_rand",
	"srand": "·gocrt_srand",

	// ctype.h
	"isalpha":  "·gocrt_isalpha",
	"isdigit":  "·gocrt_isdigit",
	"isspace":  "·gocrt_isspace",
	"isalnum":  "·gocrt_isalnum",
	"isupper":  "·gocrt_isupper",
	"islower":  "·gocrt_islower",
	"isxdigit": "·gocrt_isxdigit",
	"isprint":  "·gocrt_isprint",
	"isgraph":  "·gocrt_isgraph",
	"iscntrl":  "·gocrt_iscntrl",
	"ispunct":  "·gocrt_ispunct",
	"isblank":  "·gocrt_isblank",
	"toupper":  "·gocrt_toupper",
	"tolower":  "·gocrt_tolower",

	// Sorting / searching (with real C comparator callbacks)
	"bsearch": "·gocrt_bsearch",
	"qsort":   "·gocrt_qsort",

	// POSIX memory mapping & ioctl
	"mmap":   "·gocrt_mmap",
	"munmap": "·gocrt_munmap",
	"msync":  "·gocrt_msync",
	"ioctl":  "·gocrt_ioctl",
}

func (g *Generator) registerBuiltinRuntimeSigs() {
	dbl := parser.TypeSpec{Base: "double", Size: 8, IsFloat: true}
	i64 := parser.TypeSpec{Base: "long", Size: 8}
	i32 := parser.TypeSpec{Base: "int", Size: 4}
	vptr := parser.TypeSpec{Base: "void", Pointers: 1, Size: 8}
	voidT := parser.TypeSpec{Base: "void", Size: 0}

	for _, name := range []string{
		"sqrt", "sin", "cos", "tan", "asin", "acos", "atan",
		"exp", "log", "log10", "log2", "floor", "ceil", "trunc", "round",
		"fabs", "cbrt", "sinh", "cosh", "tanh",
	} {
		g.funcTypes[name] = dbl
		g.funcParams[name] = []parser.TypeSpec{dbl}
	}
	for _, name := range []string{"atan2", "pow", "fmod", "hypot", "fmax", "fmin", "copysign"} {
		g.funcTypes[name] = dbl
		g.funcParams[name] = []parser.TypeSpec{dbl, dbl}
	}
	g.funcTypes["ldexp"] = dbl
	g.funcParams["ldexp"] = []parser.TypeSpec{dbl, i32}
	g.funcTypes["frexp"] = dbl
	g.funcParams["frexp"] = []parser.TypeSpec{dbl, vptr}
	g.funcTypes["difftime"] = dbl
	g.funcParams["difftime"] = []parser.TypeSpec{i64, i64}
	for _, name := range []string{"isnan", "isinf", "isfinite"} {
		g.funcTypes[name] = i32
		g.funcParams[name] = []parser.TypeSpec{dbl}
	}
	g.funcTypes["atof"] = dbl
	g.funcParams["atof"] = []parser.TypeSpec{vptr}
	g.funcTypes["strtod"] = dbl
	g.funcParams["strtod"] = []parser.TypeSpec{vptr, vptr}
	g.funcTypes["strtof"] = dbl
	g.funcParams["strtof"] = []parser.TypeSpec{vptr, vptr}

	for _, name := range []string{
		"malloc", "calloc", "realloc", "strdup", "strndup", "strchr", "strrchr",
		"strstr", "strtok", "strpbrk", "memchr", "memcpy", "memmove", "memset",
		"strcpy", "strncpy", "strcat", "strncat", "wcscpy", "wcsncpy", "wcscat",
		"strerror", "getenv", "fopen", "fgets", "bsearch", "localtime", "gmtime",
		"asctime", "ctime", "mmap", "__errno_location",
		"__builtin_memcpy", "__builtin_memmove", "__builtin_memset",
		"__builtin_strcpy", "__builtin_strncpy", "__builtin_strcat", "__builtin_strchr",
	} {
		g.funcTypes[name] = vptr
	}
	for _, name := range []string{
		"free", "exit", "abort", "qsort", "srand", "clearerr", "rewind", "perror",
		"print_int", "print_str", "print_hex", "__builtin_exit", "__builtin_abort",
	} {
		g.funcTypes[name] = voidT
	}
	for _, name := range []string{
		"strlen", "strnlen", "strspn", "strcspn", "wcslen", "atol", "atoll",
		"strtol", "strtoul", "strtoll", "strtoull", "strtoimax", "strtoumax",
		"labs", "llabs", "imaxabs", "time", "clock", "mktime", "ftell", "fread", "fwrite",
		"__builtin_strlen", "__builtin_labs", "__builtin_llabs",
	} {
		g.funcTypes[name] = i64
	}
}

type varRtSpec struct {
	sym    string
	fixedN int
}

var variadicRuntimeCalls = map[string]varRtSpec{
	"printf":   {sym: "·gocrt_printf_v", fixedN: 1},
	"scanf":    {sym: "·gocrt_scanf_v", fixedN: 1},
	"sprintf":  {sym: "·gocrt_sprintf_v", fixedN: 2},
	"fprintf":  {sym: "·gocrt_fprintf_v", fixedN: 2},
	"sscanf":   {sym: "·gocrt_sscanf_v", fixedN: 2},
	"fscanf":   {sym: "·gocrt_fscanf_v", fixedN: 2},
	"snprintf": {sym: "·gocrt_snprintf_v", fixedN: 3},
}

// genVariadicRuntimeCall packs variadic arguments for printf/sprintf/snprintf/fprintf/sscanf/fscanf/scanf
// into a contiguous stack array and invokes the fixed-arity ABI0 bridge in gocrt.
func (g *Generator) genVariadicRuntimeCall(name string, args []parser.Expr) bool {
	spec, ok := variadicRuntimeCalls[name]
	if !ok || len(args) < spec.fixedN {
		return false
	}
	fixedArgs := args[:spec.fixedN]
	varArgs := args[spec.fixedN:]

	fixedTemps := make([]int, len(fixedArgs))
	for i, a := range fixedArgs {
		g.genExprAsInt(a)
		t := g.allocTemp()
		g.emit("\tMOVQ AX, %d(SP)", t)
		fixedTemps[i] = t
	}

	varBase := 0
	if len(varArgs) > 0 {
		varBase = g.allocTempN(len(varArgs))
		for i, a := range varArgs {
			ts := g.resolveType(a)
			if isFloatType(ts) {
				g.genExprAsFloat(a)
				g.emit("\tMOVSD X0, %d(SP)", varBase+i*8)
			} else {
				g.genExprAsInt(a)
				g.emit("\tMOVQ AX, %d(SP)", varBase+i*8)
			}
		}
	}

	for i, t := range fixedTemps {
		g.emit("\tMOVQ %d(SP), AX", t)
		g.emit("\tMOVQ AX, %d(SP)", i*8)
	}
	g.emit("\tMOVQ $%d, %d(SP)", len(varArgs), spec.fixedN*8)
	if len(varArgs) > 0 {
		g.emit("\tLEAQ %d(SP), AX", varBase)
		g.emit("\tMOVQ AX, %d(SP)", (spec.fixedN+1)*8)
	} else {
		g.emit("\tMOVQ $0, %d(SP)", (spec.fixedN+1)*8)
	}

	g.markRuntime(spec.sym)
	g.emit("\tCALL %s(SB)", spec.sym)
	retOff := (spec.fixedN + 2) * 8
	g.emit("\tMOVQ %d(SP), AX", retOff)

	if len(varArgs) > 0 {
		g.freeTempN(len(varArgs))
	}
	g.freeTempN(len(fixedTemps))
	return true
}

// genExternalVariadicCall packs variadic arguments for an external (non-gocrt,
// non-C-defined) variadic function such as curl_easy_setopt into (fixed..., nargs, argsPtr)
// so a generated Go DLL FFI wrapper can unpack and forward them dynamically.
func (g *Generator) genExternalVariadicCall(name string, args []parser.Expr) bool {
	if _, isRt := runtimeFuncs[name]; isRt {
		return false
	}
	paramSpecs := g.funcParams[name]
	fixedN := len(paramSpecs)
	if len(args) < fixedN {
		fixedN = len(args)
	}
	fixedArgs := args[:fixedN]
	varArgs := args[fixedN:]

	fixedTemps := make([]int, len(fixedArgs))
	for i, a := range fixedArgs {
		if i < len(paramSpecs) && isFloatType(paramSpecs[i]) {
			g.genExprAsFloat(a)
			t := g.allocTemp()
			g.emit("\tMOVSD X0, %d(SP)", t)
			fixedTemps[i] = t
		} else {
			g.genExprAsInt(a)
			t := g.allocTemp()
			g.emit("\tMOVQ AX, %d(SP)", t)
			fixedTemps[i] = t
		}
	}

	varBase := 0
	if len(varArgs) > 0 {
		varBase = g.allocTempN(len(varArgs))
		for i, a := range varArgs {
			ts := g.resolveType(a)
			if isFloatType(ts) {
				g.genExprAsFloat(a)
				g.emit("\tMOVSD X0, %d(SP)", varBase+i*8)
			} else {
				g.genExprAsInt(a)
				g.emit("\tMOVQ AX, %d(SP)", varBase+i*8)
			}
		}
	}

	for i, t := range fixedTemps {
		g.emit("\tMOVQ %d(SP), AX", t)
		g.emit("\tMOVQ AX, %d(SP)", i*8)
	}
	g.emit("\tMOVQ $%d, %d(SP)", len(varArgs), fixedN*8)
	if len(varArgs) > 0 {
		g.emit("\tLEAQ %d(SP), AX", varBase)
		g.emit("\tMOVQ AX, %d(SP)", (fixedN+1)*8)
	} else {
		g.emit("\tMOVQ $0, %d(SP)", (fixedN+1)*8)
	}

	g.usedExterns[name] = true
	g.emit("\tCALL ·%s(SB)", g.exportName(name))
	retOff := (fixedN + 2) * 8
	retTS, hasRet := g.funcTypes[name]
	if !hasRet || !(retTS.Base == "void" && retTS.Pointers == 0) {
		if hasRet && isFloatType(retTS) {
			g.emit("\tMOVSD %d(SP), X0", retOff)
		} else {
			g.emit("\tMOVQ %d(SP), AX", retOff)
		}
	}

	if len(varArgs) > 0 {
		g.freeTempN(len(varArgs))
	}
	g.freeTempN(len(fixedTemps))
	return true
}

// ---------------------------------------------------------------------------
// Builtins, atomics, va_start/va_arg, StmtExpr, _Generic, Bit-fields
// ---------------------------------------------------------------------------

func (g *Generator) genBuiltinCall(name string, args []parser.Expr) bool {
	switch name {
	case "va_start", "__builtin_va_start":
		if len(args) >= 2 {
			g.genLValue(args[0])
			dstTmp := g.allocTemp()
			g.emit("\tMOVQ AX, %d(SP)", dstTmp)
			nextOff := g.paramBytes
			if id, ok := args[1].(*parser.IdentExpr); ok {
				if fpOff, ok := g.paramIndex[id.Name]; ok {
					ts := g.typeOf(id.Name)
					nextOff = fpOff + paramSlotBytes(ts)
				}
			}
			g.emit("\tLEAQ va+%d(FP), AX", nextOff)
			g.emit("\tMOVQ %d(SP), CX", dstTmp)
			g.freeTemp()
			g.emit("\tMOVQ AX, (CX)")
		}
		return true

	case "va_end", "__builtin_va_end":
		g.emit("\tMOVQ $0, AX")
		return true

	case "va_copy", "__builtin_va_copy":
		if len(args) >= 2 {
			g.genLValue(args[0])
			dstTmp := g.allocTemp()
			g.emit("\tMOVQ AX, %d(SP)", dstTmp)
			g.genExprAsInt(args[1])
			g.emit("\tMOVQ %d(SP), CX", dstTmp)
			g.freeTemp()
			g.emit("\tMOVQ AX, (CX)")
		}
		return true

	case "__builtin_expect":
		if len(args) >= 1 {
			g.genExpr(args[0])
		}
		return true

	case "__builtin_constant_p":
		// Fallback if not already folded
		g.emit("\tMOVQ $0, AX")
		return true

	case "__builtin_unreachable", "__builtin_trap":
		g.emit("\tUD2")
		return true

	case "__builtin_popcount", "__builtin_popcountl", "__builtin_popcountll":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			if name == "__builtin_popcount" {
				g.emit("\tMOVLQZX AX, AX")
			}
			loopL := g.label("pop_loop")
			doneL := g.label("pop_done")
			g.emit("\tXORQ CX, CX")
			g.emit("\tTESTQ AX, AX")
			g.emit("\tJEQ %s", doneL)
			g.emit("%s:", loopL)
			g.emit("\tINCQ CX")
			g.emit("\tLEAQ -1(AX), DX")
			g.emit("\tANDQ DX, AX")
			g.emit("\tJNE %s", loopL)
			g.emit("%s:", doneL)
			g.emit("\tMOVQ CX, AX")
		}
		return true

	case "__builtin_ctz", "__builtin_ctzl", "__builtin_ctzll":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			if name == "__builtin_ctz" {
				g.emit("\tMOVLQZX AX, AX")
			}
			g.emit("\tBSFQ AX, AX")
		}
		return true

	case "__builtin_clz", "__builtin_clzl", "__builtin_clzll":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			if name == "__builtin_clz" {
				g.emit("\tMOVLQZX AX, AX")
				g.emit("\tBSRQ AX, AX")
				g.emit("\tXORQ $31, AX")
			} else {
				g.emit("\tBSRQ AX, AX")
				g.emit("\tXORQ $63, AX")
			}
		}
		return true

	case "__builtin_ffs", "__builtin_ffsl", "__builtin_ffsll":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			if name == "__builtin_ffs" {
				g.emit("\tMOVLQZX AX, AX")
			}
			zeroL := g.label("ffs_z")
			doneL := g.label("ffs_d")
			g.emit("\tTESTQ AX, AX")
			g.emit("\tJEQ %s", zeroL)
			g.emit("\tBSFQ AX, AX")
			g.emit("\tINCQ AX")
			g.emit("\tJMP %s", doneL)
			g.emit("%s:", zeroL)
			g.emit("\tXORQ AX, AX")
			g.emit("%s:", doneL)
		}
		return true

	case "__builtin_bswap16":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tMOVQ AX, CX")
			g.emit("\tSHRQ $8, CX")
			g.emit("\tANDQ $0xff, CX")
			g.emit("\tSHLQ $8, AX")
			g.emit("\tORQ CX, AX")
			g.emit("\tMOVWQZX AX, AX")
		}
		return true

	case "__builtin_bswap32":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tBSWAPL AX")
			g.emit("\tMOVLQZX AX, AX")
		}
		return true

	case "__builtin_bswap64":
		if len(args) >= 1 {
			g.genExprAsInt(args[0])
			g.emit("\tBSWAPQ AX")
		}
		return true

	case "__builtin_add_overflow", "__builtin_sub_overflow", "__builtin_mul_overflow":
		if len(args) >= 3 {
			g.genOverflowBuiltin(name, args[0], args[1], args[2])
		}
		return true

	// Hardware LOCK atomics
	case "__sync_synchronize", "__atomic_thread_fence", "__atomic_signal_fence":
		g.emit("\tMFENCE")
		g.emit("\tMOVQ $0, AX")
		return true

	case "__atomic_load_n":
		if len(args) >= 1 {
			pt := g.resolveType(args[0])
			g.genExprAsInt(args[0])
			sz := pointeeSize(pt)
			g.emit("\t%s (AX), AX", loadSuffix(sz, pt.IsUnsigned))
		}
		return true

	case "__atomic_store_n":
		if len(args) >= 2 {
			pt := g.resolveType(args[0])
			sz := pointeeSize(pt)
			g.genExprAsInt(args[0])
			ptrTmp := g.allocTemp()
			g.emit("\tMOVQ AX, %d(SP)", ptrTmp)
			g.genExprAsInt(args[1])
			g.emit("\tMOVQ %d(SP), CX", ptrTmp)
			g.freeTemp()
			switch sz {
			case 1:
				g.emit("\tXCHGB AX, (CX)")
			case 2:
				g.emit("\tXCHGW AX, (CX)")
			case 4:
				g.emit("\tXCHGL AX, (CX)")
			default:
				g.emit("\tXCHGQ AX, (CX)")
			}
		}
		return true

	case "__atomic_exchange_n", "__sync_lock_test_and_set":
		if len(args) >= 2 {
			pt := g.resolveType(args[0])
			sz := pointeeSize(pt)
			g.genExprAsInt(args[0])
			ptrTmp := g.allocTemp()
			g.emit("\tMOVQ AX, %d(SP)", ptrTmp)
			g.genExprAsInt(args[1])
			g.emit("\tMOVQ %d(SP), CX", ptrTmp)
			g.freeTemp()
			switch sz {
			case 1:
				g.emit("\tXCHGB AX, (CX)")
				g.emitIntNarrow(parser.TypeSpec{Size: 1, IsUnsigned: pt.IsUnsigned})
			case 2:
				g.emit("\tXCHGW AX, (CX)")
				g.emitIntNarrow(parser.TypeSpec{Size: 2, IsUnsigned: pt.IsUnsigned})
			case 4:
				g.emit("\tXCHGL AX, (CX)")
				g.emitIntNarrow(parser.TypeSpec{Size: 4, IsUnsigned: pt.IsUnsigned})
			default:
				g.emit("\tXCHGQ AX, (CX)")
			}
		}
		return true

	case "__sync_lock_release":
		if len(args) >= 1 {
			pt := g.resolveType(args[0])
			sz := pointeeSize(pt)
			g.genExprAsInt(args[0])
			g.emit("\tMOVQ $0, CX")
			g.emit("\tMFENCE")
			g.emit("\t%s CX, (AX)", storeSuffix(sz))
		}
		return true

	case "__sync_fetch_and_add", "__sync_add_and_fetch", "__atomic_fetch_add", "__atomic_add_fetch",
		"__sync_fetch_and_sub", "__sync_sub_and_fetch", "__atomic_fetch_sub", "__atomic_sub_fetch":
		if len(args) >= 2 {
			g.genAtomicAddSub(name, args[0], args[1])
		}
		return true

	case "__sync_fetch_and_and", "__sync_and_and_fetch", "__atomic_fetch_and", "__atomic_and_fetch",
		"__sync_fetch_and_or", "__sync_or_and_fetch", "__atomic_fetch_or", "__atomic_or_fetch",
		"__sync_fetch_and_xor", "__sync_xor_and_fetch", "__atomic_fetch_xor", "__atomic_xor_fetch":
		if len(args) >= 2 {
			g.genAtomicBitOp(name, args[0], args[1])
		}
		return true

	case "__sync_val_compare_and_swap", "__sync_bool_compare_and_swap":
		if len(args) >= 3 {
			g.genSyncCAS(name == "__sync_bool_compare_and_swap", args[0], args[1], args[2])
		}
		return true

	case "__atomic_compare_exchange_n":
		if len(args) >= 3 {
			g.genAtomicCompareExchange(args[0], args[1], args[2])
		}
		return true
	}
	return false
}

func (g *Generator) genOverflowBuiltin(name string, a, b, resPtr parser.Expr) {
	pt := g.resolveType(resPtr)
	sz := pointeeSize(pt)
	isU := pt.IsUnsigned

	g.genExprAsInt(a)
	aTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", aTmp)
	g.genExprAsInt(b)
	bTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", bTmp)
	g.genExprAsInt(resPtr)
	pTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", pTmp)

	g.emit("\tMOVQ %d(SP), AX", aTmp)
	g.emit("\tMOVQ %d(SP), CX", bTmp)
	g.emit("\tMOVQ %d(SP), DX", pTmp)

	setIns := "SETOS"
	if isU {
		setIns = "SETCS"
	}
	switch name {
	case "__builtin_add_overflow":
		if sz == 4 {
			g.emit("\tADDL CX, AX")
			g.emit("\t%s CL", setIns)
			g.emit("\tMOVL AX, (DX)")
		} else {
			g.emit("\tADDQ CX, AX")
			g.emit("\t%s CL", setIns)
			g.emit("\t%s AX, (DX)", storeSuffix(sz))
		}
	case "__builtin_sub_overflow":
		if sz == 4 {
			g.emit("\tSUBL CX, AX")
			g.emit("\t%s CL", setIns)
			g.emit("\tMOVL AX, (DX)")
		} else {
			g.emit("\tSUBQ CX, AX")
			g.emit("\t%s CL", setIns)
			g.emit("\t%s AX, (DX)", storeSuffix(sz))
		}
	case "__builtin_mul_overflow":
		if isU {
			g.emit("\tMOVQ DX, SI") // save resPtr
			if sz == 4 {
				g.emit("\tMOVLQZX AX, AX")
				g.emit("\tMOVLQZX CX, CX")
				g.emit("\tIMULQ CX, AX")
				g.emit("\tMOVL AX, (SI)")
				g.emit("\tSHRQ $32, AX")
				g.emit("\tCMPQ AX, $0")
				g.emit("\tSETNE CL")
			} else {
				g.emit("\tMULQ CX") // DX:AX = AX * CX, sets CF/OF if DX != 0
				g.emit("\tSETOS CL")
				g.emit("\t%s AX, (SI)", storeSuffix(sz))
			}
		} else {
			if sz == 4 {
				g.emit("\tIMULL CX, AX")
				g.emit("\tSETOS CL")
				g.emit("\tMOVL AX, (DX)")
			} else {
				g.emit("\tIMULQ CX, AX")
				g.emit("\tSETOS CL")
				g.emit("\t%s AX, (DX)", storeSuffix(sz))
			}
		}
	}
	g.emit("\tMOVBQZX CL, AX")
	g.freeTempN(3)
}

func (g *Generator) genAtomicAddSub(name string, ptrExpr, valExpr parser.Expr) {
	pt := g.resolveType(ptrExpr)
	sz := pointeeSize(pt)
	isSub := name == "__sync_fetch_and_sub" || name == "__sync_sub_and_fetch" ||
		name == "__atomic_fetch_sub" || name == "__atomic_sub_fetch"
	retNew := name == "__sync_add_and_fetch" || name == "__atomic_add_fetch" ||
		name == "__sync_sub_and_fetch" || name == "__atomic_sub_fetch"

	g.genExprAsInt(ptrExpr)
	pTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", pTmp)
	g.genExprAsInt(valExpr)
	if isSub {
		g.emit("\tNEGQ AX")
	}
	g.emit("\tMOVQ AX, DX") // keep delta in DX
	g.emit("\tMOVQ %d(SP), CX", pTmp)
	g.freeTemp()
	g.emit("\tLOCK")
	switch sz {
	case 1:
		g.emit("\tXADDB AX, (CX)")
		if retNew {
			g.emit("\tADDQ DX, AX")
		}
		g.emitIntNarrow(parser.TypeSpec{Size: 1, IsUnsigned: pt.IsUnsigned})
	case 2:
		g.emit("\tXADDW AX, (CX)")
		if retNew {
			g.emit("\tADDQ DX, AX")
		}
		g.emitIntNarrow(parser.TypeSpec{Size: 2, IsUnsigned: pt.IsUnsigned})
	case 4:
		g.emit("\tXADDL AX, (CX)")
		if retNew {
			g.emit("\tADDQ DX, AX")
		}
		g.emitIntNarrow(parser.TypeSpec{Size: 4, IsUnsigned: pt.IsUnsigned})
	default:
		g.emit("\tXADDQ AX, (CX)")
		if retNew {
			g.emit("\tADDQ DX, AX")
		}
	}
}

func (g *Generator) genAtomicBitOp(name string, ptrExpr, valExpr parser.Expr) {
	pt := g.resolveType(ptrExpr)
	sz := pointeeSize(pt)
	retNew := name == "__sync_and_and_fetch" || name == "__atomic_and_fetch" ||
		name == "__sync_or_and_fetch" || name == "__atomic_or_fetch" ||
		name == "__sync_xor_and_fetch" || name == "__atomic_xor_fetch"
	op := "ORQ"
	switch name {
	case "__sync_fetch_and_and", "__sync_and_and_fetch", "__atomic_fetch_and", "__atomic_and_fetch":
		op = "ANDQ"
	case "__sync_fetch_and_xor", "__sync_xor_and_fetch", "__atomic_fetch_xor", "__atomic_xor_fetch":
		op = "XORQ"
	}

	g.genExprAsInt(ptrExpr)
	pTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", pTmp)
	g.genExprAsInt(valExpr)
	g.emit("\tMOVQ AX, SI")
	g.emit("\tMOVQ %d(SP), CX", pTmp)
	g.freeTemp()

	retryL := g.label("atomic_retry")
	g.emit("\t%s (CX), AX", loadSuffix(sz, true))
	g.emit("%s:", retryL)
	g.emit("\tMOVQ AX, DX")
	g.emit("\t%s SI, DX", op)
	g.emit("\tLOCK")
	switch sz {
	case 1:
		g.emit("\tCMPXCHGB DX, (CX)")
	case 2:
		g.emit("\tCMPXCHGW DX, (CX)")
	case 4:
		g.emit("\tCMPXCHGL DX, (CX)")
	default:
		g.emit("\tCMPXCHGQ DX, (CX)")
	}
	g.emit("\tJNE %s", retryL)
	if retNew {
		g.emit("\tMOVQ DX, AX")
	}
	if sz < 8 {
		g.emitIntNarrow(parser.TypeSpec{Size: sz, IsUnsigned: pt.IsUnsigned})
	}
}

func (g *Generator) genSyncCAS(isBool bool, ptrExpr, oldExpr, newExpr parser.Expr) {
	pt := g.resolveType(ptrExpr)
	sz := pointeeSize(pt)

	g.genExprAsInt(ptrExpr)
	pTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", pTmp)
	g.genExprAsInt(oldExpr)
	oTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", oTmp)
	g.genExprAsInt(newExpr)
	g.emit("\tMOVQ AX, DX")
	g.emit("\tMOVQ %d(SP), AX", oTmp)
	g.emit("\tMOVQ %d(SP), CX", pTmp)
	g.freeTempN(2)

	g.emit("\tLOCK")
	switch sz {
	case 1:
		g.emit("\tCMPXCHGB DX, (CX)")
	case 2:
		g.emit("\tCMPXCHGW DX, (CX)")
	case 4:
		g.emit("\tCMPXCHGL DX, (CX)")
	default:
		g.emit("\tCMPXCHGQ DX, (CX)")
	}
	if isBool {
		g.emit("\tSETEQ AL")
		g.emit("\tMOVBQZX AL, AX")
	} else if sz < 8 {
		g.emitIntNarrow(parser.TypeSpec{Size: sz, IsUnsigned: pt.IsUnsigned})
	}
}

func (g *Generator) genAtomicCompareExchange(ptrExpr, expPtrExpr, desExpr parser.Expr) {
	pt := g.resolveType(ptrExpr)
	sz := pointeeSize(pt)

	g.genExprAsInt(ptrExpr)
	pTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", pTmp)
	g.genExprAsInt(expPtrExpr)
	eTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", eTmp)
	g.genExprAsInt(desExpr)
	g.emit("\tMOVQ AX, DX")
	g.emit("\tMOVQ %d(SP), SI", eTmp)
	g.emit("\t%s (SI), AX", loadSuffix(sz, true))
	g.emit("\tMOVQ %d(SP), CX", pTmp)
	g.freeTempN(2)

	g.emit("\tLOCK")
	switch sz {
	case 1:
		g.emit("\tCMPXCHGB DX, (CX)")
	case 2:
		g.emit("\tCMPXCHGW DX, (CX)")
	case 4:
		g.emit("\tCMPXCHGL DX, (CX)")
	default:
		g.emit("\tCMPXCHGQ DX, (CX)")
	}
	doneL := g.label("cas_ok")
	g.emit("\tSETEQ BL")
	g.emit("\tJEQ %s", doneL)
	g.emit("\t%s AX, (SI)", storeSuffix(sz))
	g.emit("%s:", doneL)
	g.emit("\tMOVBQZX BL, AX")
}

func (g *Generator) genVaArgExpr(e *parser.VaArgExpr) {
	g.genLValue(e.List)
	apTmp := g.allocTemp()
	g.emit("\tMOVQ AX, %d(SP)", apTmp)
	g.emit("\tMOVQ (AX), CX") // current arg pointer
	step := paramSlotBytes(e.Type)
	g.emit("\tLEAQ %d(CX), DX", step)
	g.emit("\tMOVQ %d(SP), SI", apTmp)
	g.freeTemp()
	g.emit("\tMOVQ DX, (SI)") // advance ap

	if isFloatType(e.Type) {
		g.emit("\tMOVSD (CX), X0")
		return
	}
	if isInt128Type(e.Type) {
		g.emit("\tMOVQ 0(CX), AX")
		g.emit("\tMOVQ 8(CX), DX")
		return
	}
	if isComplexType(e.Type) {
		g.loadFromRegAddr("CX", e.Type)
		return
	}
	if isStructValType(e.Type) {
		g.emit("\tMOVQ CX, AX")
		return
	}
	sz := e.Type.Size
	if e.Type.Pointers > 0 {
		sz = 8
	}
	g.emit("\t%s (CX), AX", loadSuffix(sz, e.Type.IsUnsigned))
}

func (g *Generator) genStmtExpr(e *parser.StmtExpr) {
	if e.Body == nil {
		g.emit("\tMOVQ $0, AX")
		return
	}
	g.pushScope()
	for i, item := range e.Body.Items {
		isLast := i == len(e.Body.Items)-1
		if item.Decl != nil {
			g.genVarDecl(item.Decl)
		}
		if item.Stmt != nil {
			if isLast {
				if es, ok := item.Stmt.(*parser.ExprStmt); ok && es.Expr != nil {
					g.genExpr(es.Expr)
					continue
				}
			}
			g.genStmt(item.Stmt)
		}
	}
	// Preserve expression result across VLA cleanup if any
	sc := g.scopes[len(g.scopes)-1]
	if len(sc.vlas) > 0 {
		resTS := g.resolveType(e)
		if isFloatType(resTS) {
			tmp := g.allocTemp()
			g.emit("\tMOVSD X0, %d(SP)", tmp)
			g.popScope()
			g.emit("\tMOVSD %d(SP), X0", tmp)
			g.freeTemp()
			return
		}
		tmp := g.allocTemp()
		g.emit("\tMOVQ AX, %d(SP)", tmp)
		g.popScope()
		g.emit("\tMOVQ %d(SP), AX", tmp)
		g.freeTemp()
		return
	}
	g.popScope()
}

func typesMatchGeneric(a, b parser.TypeSpec) bool {
	if a.Pointers != b.Pointers {
		return false
	}
	if a.IsBool != b.IsBool || a.IsFloat != b.IsFloat || a.IsComplex != b.IsComplex || a.IsInt128 != b.IsInt128 {
		return false
	}
	if a.Base != b.Base {
		return false
	}
	if a.Base == "struct" || a.Base == "union" {
		return a.Tag == b.Tag
	}
	if !a.IsFloat && !a.IsBool && a.Base != "void" && a.IsUnsigned != b.IsUnsigned {
		return false
	}
	return true
}

func (g *Generator) selectGeneric(e *parser.GenericExpr) parser.Expr {
	ct := g.resolveType(e.Ctrl)
	for _, a := range e.Assocs {
		if typesMatchGeneric(ct, a.Type) {
			return a.Expr
		}
	}
	if e.Default != nil {
		return e.Default
	}
	if len(e.Assocs) > 0 {
		return e.Assocs[0].Expr
	}
	return &parser.IntegerExpr{Value: 0}
}

func (g *Generator) genGenericExpr(e *parser.GenericExpr) {
	g.genExpr(g.selectGeneric(e))
}

// emitBitfieldLoad expects storage unit address in AX, leaves extracted field value in AX.
func (g *Generator) emitBitfieldLoad(ft parser.TypeSpec, bitOff int) {
	sz := ft.Size
	if sz < 1 {
		sz = 4
	}
	g.emit("\t%s (AX), AX", loadSuffix(sz, true))
	if bitOff > 0 {
		g.emit("\tSHRQ $%d, AX", bitOff)
	}
	if ft.BitWidth < 64 {
		mask := (uint64(1) << uint(ft.BitWidth)) - 1
		g.emit("\tMOVQ $%#x, CX", mask)
		g.emit("\tANDQ CX, AX")
		if !ft.IsUnsigned && !ft.IsBool {
			shift := 64 - ft.BitWidth
			g.emit("\tSHLQ $%d, AX", shift)
			g.emit("\tSARQ $%d, AX", shift)
		}
	}
}

// emitBitfieldStore expects new value in AX and storage unit address in CX; leaves masked value in AX.
func (g *Generator) emitBitfieldStore(ft parser.TypeSpec, bitOff int) {
	sz := ft.Size
	if sz < 1 {
		sz = 4
	}
	mask := (uint64(1) << uint(ft.BitWidth)) - 1
	g.emit("\tMOVQ $%#x, DX", mask)
	g.emit("\tANDQ DX, AX")
	g.emit("\tMOVQ AX, SI") // preserve masked value for expression result
	if bitOff > 0 {
		g.emit("\tSHLQ $%d, AX", bitOff)
		g.emit("\tSHLQ $%d, DX", bitOff)
	}
	g.emit("\tNOTQ DX")
	g.emit("\t%s (CX), DI", loadSuffix(sz, true))
	g.emit("\tANDQ DX, DI")
	g.emit("\tORQ AX, DI")
	g.emit("\t%s DI, (CX)", storeSuffix(sz))
	g.emit("\tMOVQ SI, AX")
}

// ---------------------------------------------------------------------------
// __int128 / unsigned __int128 support (AX = low 64, DX = high 64)
// ---------------------------------------------------------------------------

func (g *Generator) genExprAsInt128(e parser.Expr) {
	ts := g.resolveType(e)
	if isInt128Type(ts) {
		g.genExpr(e)
		return
	}
	g.genExprAsInt(e)
	if ts.IsUnsigned {
		g.emit("\tXORQ DX, DX")
	} else {
		g.emit("\tCQO")
	}
}

func (g *Generator) genInt128Binary(op string, left, right parser.Expr, isUnsigned bool) {
	g.genExprAsInt128(left)
	lhsOff := g.allocTempN(2)
	g.emit("\tMOVQ AX, %d(SP)", lhsOff)
	g.emit("\tMOVQ DX, %d(SP)", lhsOff+8)
	if op == "<<" || op == ">>" {
		g.genExprAsInt(right)
	} else {
		g.genExprAsInt128(right)
	}
	g.emitInt128Op(op, lhsOff, isUnsigned)
	g.freeTempN(2)
}

// emitInt128Op operates on left at lhsOff(SP)/lhsOff+8(SP) and right in DX:AX (or shift count in AX).
func (g *Generator) emitInt128Op(op string, lhsOff int, isUnsigned bool) {
	switch op {
	case "+":
		g.emit("\tADDQ %d(SP), AX", lhsOff)
		g.emit("\tADCQ %d(SP), DX", lhsOff+8)
	case "-":
		g.emit("\tMOVQ AX, CX")
		g.emit("\tMOVQ DX, BX")
		g.emit("\tMOVQ %d(SP), AX", lhsOff)
		g.emit("\tMOVQ %d(SP), DX", lhsOff+8)
		g.emit("\tSUBQ CX, AX")
		g.emit("\tSBBQ BX, DX")
	case "*":
		g.emit("\tMOVQ %d(SP), CX", lhsOff)
		g.emit("\tMOVQ %d(SP), BX", lhsOff+8)
		g.emit("\tMOVQ AX, SI")
		g.emit("\tMOVQ DX, DI")
		g.emit("\tIMULQ SI, BX")
		g.emit("\tIMULQ CX, DI")
		g.emit("\tADDQ DI, BX")
		g.emit("\tMOVQ CX, AX")
		g.emit("\tMULQ SI")
		g.emit("\tADDQ BX, DX")
	case "&":
		g.emit("\tANDQ %d(SP), AX", lhsOff)
		g.emit("\tANDQ %d(SP), DX", lhsOff+8)
	case "|":
		g.emit("\tORQ %d(SP), AX", lhsOff)
		g.emit("\tORQ %d(SP), DX", lhsOff+8)
	case "^":
		g.emit("\tXORQ %d(SP), AX", lhsOff)
		g.emit("\tXORQ %d(SP), DX", lhsOff+8)
	case "<<":
		// count in AX, left at lhsOff
		g.emit("\tMOVQ AX, CX")
		g.emit("\tANDQ $127, CX")
		g.emit("\tMOVQ %d(SP), AX", lhsOff)
		g.emit("\tMOVQ %d(SP), DX", lhsOff+8)
		bigL := g.label("i128shl_big")
		zeroL := g.label("i128shl_zero")
		doneL := g.label("i128shl_done")
		g.emit("\tCMPQ CX, $0")
		g.emit("\tJEQ %s", doneL)
		g.emit("\tCMPQ CX, $64")
		g.emit("\tJGE %s", bigL)
		// 0 < c < 64: hi = (hi << c) | (lo >> (64 - c)); lo = lo << c
		g.emit("\tMOVQ AX, SI")
		g.emit("\tSHLQ CL, AX")
		g.emit("\tSHLQ CL, DX")
		g.emit("\tMOVQ $64, DI")
		g.emit("\tSUBQ CX, DI")
		g.emit("\tMOVQ DI, CX")
		g.emit("\tSHRQ CL, SI")
		g.emit("\tORQ SI, DX")
		g.emit("\tJMP %s", doneL)
		g.emit("%s:", bigL)
		g.emit("\tSUBQ $64, CX")
		g.emit("\tMOVQ AX, DX")
		g.emit("\tSHLQ CL, DX")
		g.emit("\tXORQ AX, AX")
		g.emit("%s:", zeroL)
		g.emit("%s:", doneL)
	case ">>":
		g.emit("\tMOVQ AX, CX")
		g.emit("\tANDQ $127, CX")
		g.emit("\tMOVQ %d(SP), AX", lhsOff)
		g.emit("\tMOVQ %d(SP), DX", lhsOff+8)
		bigL := g.label("i128shr_big")
		doneL := g.label("i128shr_done")
		g.emit("\tCMPQ CX, $0")
		g.emit("\tJEQ %s", doneL)
		g.emit("\tCMPQ CX, $64")
		g.emit("\tJGE %s", bigL)
		g.emit("\tMOVQ DX, SI")
		g.emit("\tSHRQ CL, AX")
		if isUnsigned {
			g.emit("\tSHRQ CL, DX")
		} else {
			g.emit("\tSARQ CL, DX")
		}
		g.emit("\tMOVQ $64, DI")
		g.emit("\tSUBQ CX, DI")
		g.emit("\tMOVQ DI, CX")
		g.emit("\tSHLQ CL, SI")
		g.emit("\tORQ SI, AX")
		g.emit("\tJMP %s", doneL)
		g.emit("%s:", bigL)
		g.emit("\tSUBQ $64, CX")
		g.emit("\tMOVQ DX, AX")
		if isUnsigned {
			g.emit("\tSHRQ CL, AX")
			g.emit("\tXORQ DX, DX")
		} else {
			g.emit("\tSARQ CL, AX")
			g.emit("\tSARQ $63, DX")
		}
		g.emit("%s:", doneL)
	case "==":
		g.emit("\tXORQ %d(SP), AX", lhsOff)
		g.emit("\tXORQ %d(SP), DX", lhsOff+8)
		g.emit("\tORQ DX, AX")
		g.emit("\tSETEQ AL")
		g.emit("\tMOVBQZX AL, AX")
	case "!=":
		g.emit("\tXORQ %d(SP), AX", lhsOff)
		g.emit("\tXORQ %d(SP), DX", lhsOff+8)
		g.emit("\tORQ DX, AX")
		g.emit("\tSETNE AL")
		g.emit("\tMOVBQZX AL, AX")
	case "<", "<=", ">", ">=":
		// Compare high 64 bits first (signed/unsigned); if equal compare low 64 bits unsigned!
		loL := g.label("i128cmp_lo")
		doneL := g.label("i128cmp_done")
		g.emit("\tMOVQ %d(SP), CX", lhsOff+8)
		g.emit("\tCMPQ CX, DX")
		g.emit("\tJEQ %s", loL)
		switch op {
		case "<", "<=":
			if isUnsigned {
				g.emit("\tSETCS AL")
			} else {
				g.emit("\tSETLT AL")
			}
		case ">", ">=":
			if isUnsigned {
				g.emit("\tSETHI AL")
			} else {
				g.emit("\tSETGT AL")
			}
		}
		g.emit("\tJMP %s", doneL)
		g.emit("%s:", loL)
		g.emit("\tMOVQ %d(SP), CX", lhsOff)
		g.emit("\tCMPQ CX, AX")
		switch op {
		case "<":
			g.emit("\tSETCS AL")
		case "<=":
			g.emit("\tSETLS AL")
		case ">":
			g.emit("\tSETHI AL")
		case ">=":
			g.emit("\tSETCC AL")
		}
		g.emit("%s:", doneL)
		g.emit("\tMOVBQZX AL, AX")
	case "/", "%":
		g.emitInt128DivMod(lhsOff, op == "%", isUnsigned)
	}
}

// emitInt128DivMod computes 128-bit quotient or remainder via binary restoring division.
// Left dividend is at lhsOff(SP) (lo) / lhsOff+8(SP) (hi); right divisor is in DX:AX.
func (g *Generator) emitInt128DivMod(lhsOff int, wantRem bool, isUnsigned bool) {
	// Scratch slots:
	//   qLo/qHi = 0,16  rLo/rHi = 16,24  dLo/dHi = 32,40  sign = 48
	st := g.allocTempN(8)
	g.emit("\tMOVQ AX, %d(SP)", st+32) // divisor lo
	g.emit("\tMOVQ DX, %d(SP)", st+40) // divisor hi
	g.emit("\tMOVQ %d(SP), AX", lhsOff)
	g.emit("\tMOVQ %d(SP), DX", lhsOff+8)
	g.emit("\tMOVQ $0, %d(SP)", st+48) // neg flag (bit0=qNeg, bit1=rNeg)

	if !isUnsigned {
		posL1 := g.label("i128div_p1")
		g.emit("\tCMPQ DX, $0")
		g.emit("\tJGE %s", posL1)
		g.emit("\tNEGQ AX")
		g.emit("\tADCQ $0, DX")
		g.emit("\tNEGQ DX")
		g.emit("\tORQ $3, %d(SP)", st+48)
		g.emit("%s:", posL1)

		posL2 := g.label("i128div_p2")
		g.emit("\tMOVQ %d(SP), SI", st+32)
		g.emit("\tMOVQ %d(SP), DI", st+40)
		g.emit("\tCMPQ DI, $0")
		g.emit("\tJGE %s", posL2)
		g.emit("\tNEGQ SI")
		g.emit("\tADCQ $0, DI")
		g.emit("\tNEGQ DI")
		g.emit("\tMOVQ SI, %d(SP)", st+32)
		g.emit("\tMOVQ DI, %d(SP)", st+40)
		g.emit("\tXORQ $1, %d(SP)", st+48)
		g.emit("%s:", posL2)
	}

	g.emit("\tMOVQ AX, %d(SP)", st+0)  // dividend/quotient lo
	g.emit("\tMOVQ DX, %d(SP)", st+8)  // dividend/quotient hi
	g.emit("\tMOVQ $0, %d(SP)", st+16) // rem lo
	g.emit("\tMOVQ $0, %d(SP)", st+24) // rem hi
	g.emit("\tMOVQ $128, CX")

	loopL := g.label("i128div_loop")
	skipL := g.label("i128div_skip")
	g.emit("%s:", loopL)
	// Shift (rem:q) left by 1 bit
	g.emit("\tMOVQ %d(SP), AX", st+0)
	g.emit("\tMOVQ %d(SP), DX", st+8)
	g.emit("\tMOVQ %d(SP), SI", st+16)
	g.emit("\tMOVQ %d(SP), DI", st+24)
	g.emit("\tADDQ AX, AX")
	g.emit("\tADCQ DX, DX")
	g.emit("\tADCQ SI, SI")
	g.emit("\tADCQ DI, DI")
	// Check if rem (DI:SI) >= divisor
	g.emit("\tMOVQ SI, BX")
	g.emit("\tMOVQ DI, R8")
	g.emit("\tSUBQ %d(SP), BX", st+32)
	g.emit("\tSBBQ %d(SP), R8", st+40)
	g.emit("\tJCS %s", skipL)
	g.emit("\tMOVQ BX, SI")
	g.emit("\tMOVQ R8, DI")
	g.emit("\tORQ $1, AX")
	g.emit("%s:", skipL)
	g.emit("\tMOVQ AX, %d(SP)", st+0)
	g.emit("\tMOVQ DX, %d(SP)", st+8)
	g.emit("\tMOVQ SI, %d(SP)", st+16)
	g.emit("\tMOVQ DI, %d(SP)", st+24)
	g.emit("\tDECQ CX")
	g.emit("\tJNE %s", loopL)

	if wantRem {
		g.emit("\tMOVQ %d(SP), AX", st+16)
		g.emit("\tMOVQ %d(SP), DX", st+24)
		if !isUnsigned {
			doneSign := g.label("i128rem_done")
			g.emit("\tTESTQ $2, %d(SP)", st+48)
			g.emit("\tJEQ %s", doneSign)
			g.emit("\tNEGQ AX")
			g.emit("\tADCQ $0, DX")
			g.emit("\tNEGQ DX")
			g.emit("%s:", doneSign)
		}
	} else {
		g.emit("\tMOVQ %d(SP), AX", st+0)
		g.emit("\tMOVQ %d(SP), DX", st+8)
		if !isUnsigned {
			doneSign := g.label("i128quo_done")
			g.emit("\tTESTQ $1, %d(SP)", st+48)
			g.emit("\tJEQ %s", doneSign)
			g.emit("\tNEGQ AX")
			g.emit("\tADCQ $0, DX")
			g.emit("\tNEGQ DX")
			g.emit("%s:", doneSign)
		}
	}
	g.freeTempN(8)
}

// ---------------------------------------------------------------------------
// _Complex float / _Complex double support (X0 = real, X1 = imag as float64)
// ---------------------------------------------------------------------------

func (g *Generator) genExprAsComplex(e parser.Expr) {
	ts := g.resolveType(e)
	if isComplexType(ts) {
		g.genExpr(e)
		return
	}
	g.genExprAsFloat(e)
	g.emit("\tXORPD X1, X1")
}

func (g *Generator) storeComplexAtSP(ts parser.TypeSpec, off int) {
	if ts.Base == "complex_float" {
		g.emit("\tCVTSD2SS X0, X2")
		g.emit("\tMOVSS X2, %d(SP)", off)
		g.emit("\tCVTSD2SS X1, X2")
		g.emit("\tMOVSS X2, %d(SP)", off+4)
	} else {
		g.emit("\tMOVSD X0, %d(SP)", off)
		g.emit("\tMOVSD X1, %d(SP)", off+8)
	}
}

func (g *Generator) loadComplexFromSP(ts parser.TypeSpec, off int) {
	if ts.Base == "complex_float" {
		g.emit("\tMOVSS %d(SP), X0", off)
		g.emit("\tCVTSS2SD X0, X0")
		g.emit("\tMOVSS %d(SP), X1", off+4)
		g.emit("\tCVTSS2SD X1, X1")
	} else {
		g.emit("\tMOVSD %d(SP), X0", off)
		g.emit("\tMOVSD %d(SP), X1", off+8)
	}
}

func (g *Generator) genComplexBinary(op string, left, right parser.Expr) {
	g.genExprAsComplex(left)
	lTmp := g.allocTempN(2)
	g.emit("\tMOVSD X0, %d(SP)", lTmp)
	g.emit("\tMOVSD X1, %d(SP)", lTmp+8)
	g.genExprAsComplex(right)
	g.emit("\tMOVSD X0, X2") // c
	g.emit("\tMOVSD X1, X3") // d
	g.emit("\tMOVSD %d(SP), X0", lTmp) // a
	g.emit("\tMOVSD %d(SP), X1", lTmp+8) // b
	g.freeTempN(2)
	g.emitComplexOp(op)
}

// emitComplexOp operates on (a=X0, b=X1) op (c=X2, d=X3) -> result in (X0, X1) or AX for ==/!=.
func (g *Generator) emitComplexOp(op string) {
	switch op {
	case "+":
		g.emit("\tADDSD X2, X0")
		g.emit("\tADDSD X3, X1")
	case "-":
		g.emit("\tSUBSD X2, X0")
		g.emit("\tSUBSD X3, X1")
	case "*":
		// real = a*c - b*d, imag = a*d + b*c
		g.emit("\tMOVSD X0, X4")
		g.emit("\tMULSD X2, X4") // a*c
		g.emit("\tMOVSD X1, X5")
		g.emit("\tMULSD X3, X5") // b*d
		g.emit("\tSUBSD X5, X4") // a*c - b*d
		g.emit("\tMULSD X3, X0") // a*d
		g.emit("\tMULSD X2, X1") // b*c
		g.emit("\tADDSD X0, X1") // imag
		g.emit("\tMOVSD X4, X0") // real
	case "/":
		// denom = c*c + d*d; real = (a*c + b*d)/denom; imag = (b*c - a*d)/denom
		g.emit("\tMOVSD X2, X6")
		g.emit("\tMULSD X2, X6") // c*c
		g.emit("\tMOVSD X3, X7")
		g.emit("\tMULSD X3, X7") // d*d
		g.emit("\tADDSD X7, X6") // denom
		g.emit("\tMOVSD X0, X4")
		g.emit("\tMULSD X2, X4") // a*c
		g.emit("\tMOVSD X1, X5")
		g.emit("\tMULSD X3, X5") // b*d
		g.emit("\tADDSD X5, X4")
		g.emit("\tDIVSD X6, X4") // real
		g.emit("\tMULSD X2, X1") // b*c
		g.emit("\tMULSD X3, X0") // a*d
		g.emit("\tSUBSD X0, X1")
		g.emit("\tDIVSD X6, X1") // imag
		g.emit("\tMOVSD X4, X0")
	case "==":
		g.emit("\tUCOMISD X2, X0")
		g.emit("\tSETEQ AL")
		g.emit("\tSETPC CL")
		g.emit("\tANDB CL, AL")
		g.emit("\tUCOMISD X3, X1")
		g.emit("\tSETEQ DL")
		g.emit("\tSETPC CL")
		g.emit("\tANDB CL, DL")
		g.emit("\tANDB DL, AL")
		g.emit("\tMOVBQZX AL, AX")
	case "!=":
		g.emit("\tUCOMISD X2, X0")
		g.emit("\tSETNE AL")
		g.emit("\tSETPS CL")
		g.emit("\tORB CL, AL")
		g.emit("\tUCOMISD X3, X1")
		g.emit("\tSETNE DL")
		g.emit("\tSETPS CL")
		g.emit("\tORB CL, DL")
		g.emit("\tORB DL, AL")
		g.emit("\tMOVBQZX AL, AX")
	}
}

// ---------------------------------------------------------------------------
// Wide strings & Rich Global Initializers
// ---------------------------------------------------------------------------

func encodeWideString(s string, charSize int) []byte {
	if charSize == 4 {
		runes := []rune(s)
		out := make([]byte, (len(runes)+1)*4)
		for i, r := range runes {
			binary.LittleEndian.PutUint32(out[i*4:], uint32(r))
		}
		return out
	}
	units := utf16.Encode([]rune(s))
	out := make([]byte, (len(units)+1)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[i*2:], u)
	}
	return out
}

func (g *Generator) makeWideStringLabel(s string, charSize int) string {
	if g.wstrings == nil {
		g.wstrings = make(map[string]string)
	}
	key := fmt.Sprintf("%d:%s", charSize, s)
	if label, ok := g.wstrings[key]; ok {
		return label
	}
	g.strSeq++
	label := fmt.Sprintf("__wstr_%d", g.strSeq)
	g.wstrings[key] = label
	g.emitROBytes(label, encodeWideString(s, charSize))
	return label
}

func (g *Generator) genGlobal(d *parser.GlobalDecl) {
	if d.Name == "" {
		return
	}
	if g.globals == nil {
		g.globals = make(map[string]parser.TypeSpec)
	}
	ts := d.Type
	if prev, ok := g.globals[d.Name]; ok && prev.ArrayLen > 0 && ts.ArrayLen != 0 && prev.Size > ts.Size {
		ts.Size = prev.Size
		ts.ArrayLen = prev.ArrayLen
	}
	g.globals[d.Name] = ts
	name := g.exportName(d.Name)
	g.emit("// Global: %s %s", ts, d.Name)
	g.emitGlobalSymbolInline(name, ts, d.Init, d.Align)
}

func (g *Generator) computeGlobalSize(ts parser.TypeSpec, init parser.Expr, align int) int {
	sz := ts.Size
	if ts.ArrayLen <= 0 && init != nil {
		if se, ok := init.(*parser.StringExpr); ok && ts.Base == "char" && ts.Pointers == 0 {
			if len(se.Value)+1 > sz {
				sz = len(se.Value) + 1
			}
		} else if we, ok := init.(*parser.WideStringExpr); ok && ts.Pointers == 0 {
			bs := encodeWideString(we.Value, we.CharSize)
			if len(bs) > sz {
				sz = len(bs)
			}
		} else if il, ok := init.(*parser.InitListExpr); ok && ts.ElemSize > 0 {
			maxIdx := 0
			pos := 0
			for i := range il.Items {
				ei := pos
				if i < len(il.Designators) && il.Designators[i].HasIndex {
					ei = il.Designators[i].Index
				}
				if ei+1 > maxIdx {
					maxIdx = ei + 1
				}
				pos = ei + 1
			}
			if maxIdx*ts.ElemSize > sz {
				sz = maxIdx * ts.ElemSize
			}
		}
	}
	if sz < 8 {
		sz = 8
	}
	if ts.Align > align {
		align = ts.Align
	}
	if align > 0 {
		sz = alignUp(sz, align)
	}
	return alignUp(sz, 8)
}

func (g *Generator) emitGlobalSymbol(sym string, ts parser.TypeSpec, init parser.Expr) {
	sz := g.computeGlobalSize(ts, init, 0)
	g.emitData("GLOBL ·%s(SB), NOPTR, $%d", sym, sz)
	if init != nil {
		g.emitGlobalBuffered(sym, sz, ts, init, true)
	} else {
		g.emitData("DATA ·%s+0(SB)/8, $0", sym)
	}
}

func (g *Generator) emitGlobalSymbolInline(sym string, ts parser.TypeSpec, init parser.Expr, align int) {
	sz := g.computeGlobalSize(ts, init, align)
	g.emit("GLOBL ·%s(SB), NOPTR, $%d", sym, sz)
	if init != nil {
		g.emitGlobalBuffered(sym, sz, ts, init, false)
	} else {
		g.emit("DATA ·%s+0(SB)/8, $0", sym)
	}
	g.emit("")
}

func (g *Generator) emitGlobalBuffered(sym string, sz int, ts parser.TypeSpec, init parser.Expr, toDataBuf bool) {
	emitFn := g.emit
	if toDataBuf {
		emitFn = g.emitData
	}
	buf := make([]byte, sz)
	relocs := make(map[int]string)
	g.fillGlobalData(0, ts, init, buf, relocs)

	emitted := false
	for off := 0; off < len(buf); {
		if target, ok := relocs[off]; ok {
			emitFn("DATA ·%s+%d(SB)/8, $%s(SB)", sym, off, target)
			emitted = true
			off += 8
			continue
		}
		// Check if any relocation starts within the next 8 bytes.
		nextReloc := len(buf)
		for k := 1; k < 8 && off+k < len(buf); k++ {
			if _, ok := relocs[off+k]; ok {
				nextReloc = off + k
				break
			}
		}
		if off+8 <= len(buf) && nextReloc >= off+8 {
			v := binary.LittleEndian.Uint64(buf[off : off+8])
			if v != 0 {
				emitFn("DATA ·%s+%d(SB)/8, $%#x", sym, off, v)
				emitted = true
			}
			off += 8
		} else {
			if buf[off] != 0 {
				emitFn("DATA ·%s+%d(SB)/1, $%d", sym, off, buf[off])
				emitted = true
			}
			off++
		}
	}
	if !emitted {
		emitFn("DATA ·%s+0(SB)/8, $0", sym)
	}
}

func clearRelocOverlap(relocs map[int]string, off, sz int) {
	for roff := range relocs {
		if roff < off+sz && roff+8 > off {
			delete(relocs, roff)
		}
	}
}

func (g *Generator) fillGlobalData(baseOff int, ts parser.TypeSpec, init parser.Expr, buf []byte, relocs map[int]string) {
	if init == nil {
		return
	}
	switch x := init.(type) {
	case *parser.InitListExpr:
		posIdx := 0
		for i, item := range x.Items {
			var desig parser.InitDesignator
			if i < len(x.Designators) {
				desig = x.Designators[i]
			}
			off := baseOff + posIdx*8
			elemTS := parser.TypeSpec{Base: "int", Size: 8}
			if (ts.Base == "struct" || ts.Base == "union") && ts.Pointers == 0 && ts.ArrayLen == 0 {
				fi := posIdx
				if desig.Field != "" {
					for k, f := range ts.Fields {
						if f.Name == desig.Field {
							fi = k
							break
						}
					}
				}
				if fi < len(ts.Fields) {
					off = baseOff + ts.Fields[fi].Off
					elemTS = ts.Fields[fi].Type
				}
				posIdx = fi + 1
			} else if ts.ElemSize > 0 {
				ei := posIdx
				if desig.HasIndex {
					ei = desig.Index
				}
				off = baseOff + ei*ts.ElemSize
				elemTS = ts.ArrayElemType()
				posIdx = ei + 1
			} else {
				posIdx++
			}
			g.fillGlobalData(off, elemTS, item, buf, relocs)
		}
		return

	case *parser.StringExpr:
		if ts.ArrayLen != 0 && ts.ElemSize == 1 {
			maxLen := ts.Size
			if maxLen <= 0 || maxLen > len(buf)-baseOff {
				maxLen = len(buf) - baseOff
			}
			clearRelocOverlap(relocs, baseOff, maxLen)
			for i := 0; i < len(x.Value) && i < maxLen && baseOff+i < len(buf); i++ {
				buf[baseOff+i] = x.Value[i]
			}
			return
		}
		lbl := g.makeStringLabel(x.Value)
		if baseOff+8 <= len(buf) {
			clearRelocOverlap(relocs, baseOff, 8)
			relocs[baseOff] = "·" + lbl
		}
		return

	case *parser.WideStringExpr:
		if ts.ArrayLen != 0 {
			bs := encodeWideString(x.Value, x.CharSize)
			maxLen := ts.Size
			if maxLen <= 0 || maxLen > len(buf)-baseOff {
				maxLen = len(buf) - baseOff
			}
			clearRelocOverlap(relocs, baseOff, maxLen)
			for i := 0; i < len(bs) && i < maxLen && baseOff+i < len(buf); i++ {
				buf[baseOff+i] = bs[i]
			}
			return
		}
		lbl := g.makeWideStringLabel(x.Value, x.CharSize)
		if baseOff+8 <= len(buf) {
			clearRelocOverlap(relocs, baseOff, 8)
			relocs[baseOff] = "·" + lbl
		}
		return

	case *parser.UnaryExpr:
		if x.Op == "&" {
			if id, ok := x.Operand.(*parser.IdentExpr); ok {
				if baseOff+8 <= len(buf) {
					clearRelocOverlap(relocs, baseOff, 8)
					if !g.bodyFuncs[id.Name] {
						if sym, isRt := runtimeFuncs[id.Name]; isRt {
							g.markRuntime(sym)
							relocs[baseOff] = sym
							return
						}
					}
					relocs[baseOff] = "·" + g.exportName(id.Name)
				}
				return
			}
		}
	case *parser.IdentExpr:
		if g.bodyFuncs[x.Name] || g.definedFuncs[x.Name] || g.globals[x.Name].ArrayLen != 0 {
			if baseOff+8 <= len(buf) {
				clearRelocOverlap(relocs, baseOff, 8)
				if !g.bodyFuncs[x.Name] {
					if sym, isRt := runtimeFuncs[x.Name]; isRt {
						g.markRuntime(sym)
						relocs[baseOff] = sym
						return
					}
				}
				relocs[baseOff] = "·" + g.exportName(x.Name)
			}
			return
		}
	}

	if isFloatType(ts) {
		if fv, ok := evalConstGlobalFloat(init); ok {
			if ts.Base == "float" {
				if baseOff+4 <= len(buf) {
					clearRelocOverlap(relocs, baseOff, 4)
					binary.LittleEndian.PutUint32(buf[baseOff:baseOff+4], math.Float32bits(float32(fv)))
				}
			} else {
				if baseOff+8 <= len(buf) {
					clearRelocOverlap(relocs, baseOff, 8)
					binary.LittleEndian.PutUint64(buf[baseOff:baseOff+8], math.Float64bits(fv))
				}
			}
			return
		}
	}

	if v, ok := evalConstGlobalInt(init); ok {
		sz := ts.Size
		if ts.Pointers > 0 && ts.ArrayLen == 0 {
			sz = 8
		}
		if sz == 16 && isInt128Type(ts) {
			if baseOff+16 <= len(buf) {
				clearRelocOverlap(relocs, baseOff, 16)
				binary.LittleEndian.PutUint64(buf[baseOff:baseOff+8], uint64(v))
				if !ts.IsUnsigned && v < 0 {
					binary.LittleEndian.PutUint64(buf[baseOff+8:baseOff+16], ^uint64(0))
				} else {
					binary.LittleEndian.PutUint64(buf[baseOff+8:baseOff+16], 0)
				}
			}
			return
		}
		switch sz {
		case 1:
			if baseOff+1 <= len(buf) {
				clearRelocOverlap(relocs, baseOff, 1)
				buf[baseOff] = byte(v)
			}
		case 2:
			if baseOff+2 <= len(buf) {
				clearRelocOverlap(relocs, baseOff, 2)
				binary.LittleEndian.PutUint16(buf[baseOff:baseOff+2], uint16(v))
			}
		case 4:
			if baseOff+4 <= len(buf) {
				clearRelocOverlap(relocs, baseOff, 4)
				binary.LittleEndian.PutUint32(buf[baseOff:baseOff+4], uint32(v))
			}
		default:
			if baseOff+8 <= len(buf) {
				clearRelocOverlap(relocs, baseOff, 8)
				binary.LittleEndian.PutUint64(buf[baseOff:baseOff+8], uint64(v))
			}
		}
		return
	}
}

func evalConstGlobalInt(e parser.Expr) (int64, bool) {
	switch x := e.(type) {
	case *parser.IntegerExpr:
		return x.Value, true
	case *parser.NullptrExpr:
		return 0, true
	case *parser.CastExpr:
		return evalConstGlobalInt(x.Operand)
	case *parser.UnaryExpr:
		v, ok := evalConstGlobalInt(x.Operand)
		if !ok {
			return 0, false
		}
		switch x.Op {
		case "-":
			return -v, true
		case "+":
			return v, true
		case "~":
			return ^v, true
		}
	}
	return 0, false
}

func evalConstGlobalFloat(e parser.Expr) (float64, bool) {
	switch x := e.(type) {
	case *parser.FloatExpr:
		return x.Value, true
	case *parser.IntegerExpr:
		return float64(x.Value), true
	case *parser.CastExpr:
		return evalConstGlobalFloat(x.Operand)
	case *parser.UnaryExpr:
		v, ok := evalConstGlobalFloat(x.Operand)
		if !ok {
			return 0, false
		}
		if x.Op == "-" {
			return -v, true
		}
		if x.Op == "+" {
			return v, true
		}
	}
	return 0, false
}
