package libs_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// findInstalledDLL locates a DLL on Windows across common SDK/MSYS2/system locations
// and optional GOCC_LIB_DIRS environment variable (path-list separated).
func findInstalledDLL(names ...string) (dllPath, dllDir, dllName string, ok bool) {
	if runtime.GOOS != "windows" {
		return "", "", "", false
	}
	var dirs []string
	if extra := os.Getenv("GOCC_LIB_DIRS"); extra != "" {
		dirs = append(dirs, filepath.SplitList(extra)...)
	}
	dirs = append(dirs,
		`C:\msys64\ucrt64\bin`,
		`C:\msys64\mingw64\bin`,
		`C:\msys64\clang64\bin`,
	)
	if pathEnv := os.Getenv("PATH"); pathEnv != "" {
		dirs = append(dirs, filepath.SplitList(pathEnv)...)
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		for _, name := range names {
			p := filepath.Join(dir, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, dir, name, true
			}
		}
	}
	return "", "", "", false
}

// withPathPrepend returns an env slice adding dir to the front of PATH so Windows
// finds the DLL and its transitive runtime DLL dependencies cleanly.
func withPathPrepend(dir string) []string {
	cur := os.Getenv("PATH")
	if cur == "" {
		return []string{"PATH=" + dir}
	}
	return []string{"PATH=" + dir + string(os.PathListSeparator) + cur}
}

func findHeaderDir(relHeader string) (string, bool) {
	candidates := []string{
		`C:\msys64\ucrt64\include`,
		`C:\msys64\mingw64\include`,
		`C:\msys64\clang64\include`,
		`/usr/include`,
		`/usr/local/include`,
	}
	for _, dir := range candidates {
		if st, err := os.Stat(filepath.Join(dir, relHeader)); err == nil && !st.IsDir() {
			return dir, true
		}
	}
	return "", false
}

func trimDLLExt(name string) string {
	return strings.TrimSuffix(name, ".dll")
}
