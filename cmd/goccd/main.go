// goccd — gocc playground web server.
//
// Serves a web-based C to Go Assembly playground at http://localhost:8080.
//
// Usage:
//
//	goccd                     # serves on :8080
//	goccd -addr :9090         # serves on :9090
//	goccd -open               # open browser automatically
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"strings"

	"goc/internal/codegen"
	"goc/internal/lexer"
	"goc/internal/parser"
)

//go:embed static/index.html
var staticHTML string

type compileRequest struct {
	Source string `json:"source"`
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

	http.HandleFunc("/", handleIndex)
	http.HandleFunc("/compile", handleCompile)

	fmt.Printf("gocc playground running at http://localhost%s\n", *addr)
	fmt.Println("Press Ctrl+C to stop.")

	if *openBrowser {
		openURL("http://localhost" + *addr)
	}

	log.Fatal(http.ListenAndServe(*addr, nil))
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(staticHTML))
}

func handleCompile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != "POST" {
		json.NewEncoder(w).Encode(compileResponse{
			Success: false,
			Asm:     "Use POST method",
			Error:   "Method not allowed",
		})
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		json.NewEncoder(w).Encode(compileResponse{
			Success: false,
			Asm:     "",
			Error:   fmt.Sprintf("Cannot read request: %v", err),
		})
		return
	}

	var req compileRequest
	if err := json.Unmarshal(body, &req); err != nil {
		json.NewEncoder(w).Encode(compileResponse{
			Success: false,
			Asm:     "",
			Error:   fmt.Sprintf("Invalid JSON: %v", err),
		})
		return
	}

	if req.Source == "" {
		json.NewEncoder(w).Encode(compileResponse{
			Success: false,
			Asm:     "",
			Error:   "Empty source",
		})
		return
	}

	// Compile
	asm, errs := compileString(req.Source)

	if len(errs) > 0 {
		errorMsg := strings.Join(errs, "\n")
		json.NewEncoder(w).Encode(compileResponse{
			Success: false,
			Asm:     asm,
			Error:   errorMsg,
		})
		return
	}

	json.NewEncoder(w).Encode(compileResponse{
		Success: true,
		Asm:     asm,
	})
}

// compileString runs the gocc pipeline on a C source string.
func compileString(source string) (string, []string) {
	l := lexer.New(source)
	p := parser.New(l)
	prog := p.ParseProgram()

	// Collect errors
	var errs []string
	for _, e := range l.Errors() {
		errs = append(errs, e)
	}
	for _, e := range p.Errors() {
		errs = append(errs, e)
	}

	if len(errs) > 0 {
		// Return partial assembly on errors for debugging
		gen := codegen.New()
		asm := gen.Generate(prog)
		return asm, errs
	}

	gen := codegen.New()
	asm := gen.Generate(prog)
	return asm, nil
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
