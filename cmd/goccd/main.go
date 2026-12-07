// goccd — gocc playground web server.
//
// Serves a web-based C to Go Plan 9 / Native x86-64 assembly playground.
//
// Usage:
//
//	goccd                     # serves on :8080
//	goccd -addr :9090         # serves on :9090
//	goccd -open               # open browser automatically
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"goc/internal/codegen"
	"goc/internal/lexer"
	"goc/internal/parser"
	"goc/internal/preprocessor"
	"goc/internal/sema"
)

//go:embed static/index.html
var staticHTML string

const maxCompileBodyBytes = 1 << 20 // 1 MiB

type compileRequest struct {
	Source string `json:"source"`
	Target string `json:"target,omitempty"` // "go" (default) or "native"
}

type compileResponse struct {
	Success bool   `json:"success"`
	Asm     string `json:"asm"`
	Error   string `json:"error,omitempty"`
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP server address")
	openBrowser := flag.Bool("open", false, "Open browser automatically")
	flag.Parse()

	includeDir := findIncludeDir()
	srv := &http.Server{
		Addr:              *addr,
		Handler:           newHandler(includeDir),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	displayAddr := *addr
	if strings.HasPrefix(displayAddr, ":") {
		displayAddr = "localhost" + displayAddr
	}
	fmt.Printf("gocc playground running at http://%s\n", displayAddr)
	fmt.Println("Press Ctrl+C to stop.")

	if *openBrowser {
		openURL("http://" + displayAddr)
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatal(err)
		}
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}
}

func findIncludeDir() string {
	var candidates []string
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "include"), filepath.Join(wd, "..", "include"), filepath.Join(wd, "..", "..", "include"))
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(d, "include"), filepath.Join(d, "..", "include"), filepath.Join(d, "..", "..", "include"))
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}

func newHandler(includeDir string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/compile", func(w http.ResponseWriter, r *http.Request) {
		handleCompile(w, r, includeDir)
	})
	return mux
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(staticHTML))
}

func writeJSON(w http.ResponseWriter, status int, resp compileResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func handleCompile(w http.ResponseWriter, r *http.Request, includeDir string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, compileResponse{
			Success: false,
			Error:   "Method not allowed",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxCompileBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, compileResponse{
				Success: false,
				Error:   "Source exceeds 1 MiB limit",
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, compileResponse{
			Success: false,
			Error:   fmt.Sprintf("Cannot read request: %v", err),
		})
		return
	}

	var req compileRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, compileResponse{
			Success: false,
			Error:   fmt.Sprintf("Invalid JSON: %v", err),
		})
		return
	}

	if strings.TrimSpace(req.Source) == "" {
		writeJSON(w, http.StatusBadRequest, compileResponse{
			Success: false,
			Error:   "Empty source",
		})
		return
	}

	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = "go"
	}
	if target != "go" && target != "native" {
		writeJSON(w, http.StatusBadRequest, compileResponse{
			Success: false,
			Error:   fmt.Sprintf("Unknown target %q (want go or native)", req.Target),
		})
		return
	}

	asm, errs := compileString(req.Source, target, includeDir)
	if len(errs) > 0 {
		writeJSON(w, http.StatusOK, compileResponse{
			Success: false,
			Asm:     asm,
			Error:   strings.Join(errs, "\n"),
		})
		return
	}

	writeJSON(w, http.StatusOK, compileResponse{
		Success: true,
		Asm:     asm,
	})
}

// compileString safely preprocesses and compiles C source into Go Plan 9 or native assembly.
func compileString(source, target, includeDir string) (asm string, errs []string) {
	defer func() {
		if r := recover(); r != nil {
			asm = ""
			errs = []string{fmt.Sprintf("internal compiler error: %v", r)}
		}
	}()

	pp := preprocessor.New()
	pp.RestrictIncludes = true
	if includeDir != "" {
		pp.AddIncludeDir(includeDir)
	}
	if target == "native" {
		pp.AddDefine("__GOC_NATIVE__", "1")
	} else {
		pp.AddDefine("__GOC_GO__", "1")
	}
	preprocessed, err := pp.ProcessString(source, "playground.c")
	if err != nil {
		return "", []string{err.Error()}
	}

	l := lexer.New(preprocessed)
	p := parser.New(l)
	prog := p.ParseProgram()

	origins := pp.LineOrigins()
	for _, e := range l.Errors() {
		errs = append(errs, remapDiag(e, origins))
	}
	for _, e := range p.Errors() {
		errs = append(errs, remapDiag(e, origins))
	}
	for _, d := range sema.Check(prog) {
		file, line := originOf(origins, d.Pos.Line)
		sev := ""
		if d.Severity == sema.Warning {
			sev = "warning: "
		}
		errs = append(errs, fmt.Sprintf("%s:%d:%d: %s%s", file, line, d.Pos.Col, sev, d.Message))
	}

	if target == "native" {
		asm = codegen.NewNative().Generate(prog)
	} else {
		asm = codegen.New().Generate(prog)
	}
	return asm, errs
}

// originOf maps a line of preprocessed playground source back to its original
// file and line.
func originOf(origins []preprocessor.LineOrigin, line int) (string, int) {
	if line >= 1 && line <= len(origins) {
		if o := origins[line-1]; o.File != "" {
			return o.File, o.Line
		}
	}
	return "playground.c", line
}

// remapDiag rewrites a "line:col: message" diagnostic so it points at the
// original source location instead of the preprocessed stream.
func remapDiag(e string, origins []preprocessor.LineOrigin) string {
	parts := strings.SplitN(e, ":", 3)
	if len(parts) < 3 {
		return e
	}
	line, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	col, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return e
	}
	file, oline := originOf(origins, line)
	return fmt.Sprintf("%s:%d:%d: %s", file, oline, col, strings.TrimSpace(parts[2]))
}

// openURL opens a URL in the default browser.
func openURL(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("Cannot open browser: %v", err)
	}
}
