package gocrt

import (
	"encoding/binary"
	"math"
	"os"
	"time"
)

func writeI32(addr int64, v int32) {
	binary.LittleEndian.PutUint32(rawMemory(addr, 4), uint32(v))
}

func readU16(addr int64) uint16 {
	return binary.LittleEndian.Uint16(rawMemory(addr, 2))
}

func writeU16(addr int64, v uint16) {
	binary.LittleEndian.PutUint16(rawMemory(addr, 2), v)
}

var processStart = time.Now()

// Clock returns elapsed milliseconds since process start (CLOCKS_PER_SEC = 1000).
func Clock() int64 {
	return time.Since(processStart).Milliseconds()
}

// Difftime returns the difference in seconds between t1 and t0.
func Difftime(t1, t0 int64) float64 {
	return float64(t1 - t0)
}

// Frexp splits x into normalized fraction in [0.5, 1) and exponent written to *expPtr.
func Frexp(x float64, expPtr int64) float64 {
	frac, exp := math.Frexp(x)
	if expPtr != 0 {
		writeI32(expPtr, int32(exp))
	}
	return frac
}

// Wcsncpy copies up to n UTF-16 code units from src to dst, padding with 0.
func Wcsncpy(dst, src, n int64) int64 {
	if dst == 0 || src == 0 || n <= 0 {
		return dst
	}
	i := int64(0)
	for ; i < n; i++ {
		v := readU16(src + i*2)
		writeU16(dst+i*2, v)
		if v == 0 {
			i++
			break
		}
	}
	for ; i < n; i++ {
		writeU16(dst+i*2, 0)
	}
	return dst
}

// Wcscat appends UTF-16 string src onto dst and returns dst.
func Wcscat(dst, src int64) int64 {
	if dst == 0 || src == 0 {
		return dst
	}
	end := Wcslen(dst)
	Wcscpy(dst+end*2, src)
	return dst
}

// countFormatArgs conservatively counts the number of 8-byte va_list slots
// consumed by a C printf format string (including '*' dynamic width/precision).
func countFormatArgs(fstr string) int {
	n := 0
	for i := 0; i < len(fstr); i++ {
		if fstr[i] != '%' {
			continue
		}
		i++
		if i >= len(fstr) {
			break
		}
		if fstr[i] == '%' {
			continue
		}
		for i < len(fstr) && (fstr[i] == '-' || fstr[i] == '+' || fstr[i] == ' ' || fstr[i] == '#' || fstr[i] == '0') {
			i++
		}
		if i < len(fstr) && fstr[i] == '*' {
			n++
			i++
		} else {
			for i < len(fstr) && fstr[i] >= '0' && fstr[i] <= '9' {
				i++
			}
		}
		if i < len(fstr) && fstr[i] == '.' {
			i++
			if i < len(fstr) && fstr[i] == '*' {
				n++
				i++
			} else {
				for i < len(fstr) && fstr[i] >= '0' && fstr[i] <= '9' {
					i++
				}
			}
		}
		if i < len(fstr) {
			switch fstr[i] {
			case 'h', 'l':
				c := fstr[i]
				i++
				if i < len(fstr) && fstr[i] == c {
					i++
				}
			case 'L', 'z', 't', 'j':
				i++
			}
		}
		if i < len(fstr) && fstr[i] != '%' {
			n++
		}
	}
	return n
}

func readVaListArgs(format, ap int64) []int64 {
	if format == 0 || ap == 0 {
		return nil
	}
	n := countFormatArgs(cString(format))
	if n <= 0 {
		return nil
	}
	return readArgsSlice(int64(n), ap)
}

// Vprintf formats and writes to stdout using a C va_list pointer.
func Vprintf(format, ap int64) int64 {
	out := formatC(format, readVaListArgs(format, ap))
	n, _ := os.Stdout.WriteString(out)
	return int64(n)
}

// Vfprintf formats and writes to fp using a C va_list pointer.
func Vfprintf(fp, format, ap int64) int64 {
	return Fprintf(fp, format, readVaListArgs(format, ap)...)
}

// Vsprintf formats into dest using a C va_list pointer.
func Vsprintf(dest, format, ap int64) int64 {
	return writeFormatted(dest, -1, format, readVaListArgs(format, ap))
}

// Vsnprintf formats up to n-1 bytes + NUL into dest using a C va_list pointer.
func Vsnprintf(dest, n, format, ap int64) int64 {
	return writeFormatted(dest, n, format, readVaListArgs(format, ap))
}
