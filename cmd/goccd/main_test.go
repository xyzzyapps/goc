package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoccdEndpoints(t *testing.T) {
	incDir := filepath.Join("..", "..", "include")
	h := newHandler(incDir)

	// GET / returns HTML
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "gocc") {
		t.Fatalf("GET /: status=%d", rec.Code)
	}

	// GET /unknown returns 404
	req = httptest.NewRequest(http.MethodGet, "/unknown", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /unknown: status=%d, want 404", rec.Code)
	}

	// GET /compile returns 405
	req = httptest.NewRequest(http.MethodGet, "/compile", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /compile: status=%d, want 405", rec.Code)
	}

	// Empty source returns 400
	req = httptest.NewRequest(http.MethodPost, "/compile", strings.NewReader(`{"source":"   "}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty source: status=%d, want 400", rec.Code)
	}

	// Oversized body (> 1 MiB) returns 413
	huge := `{"source":"` + strings.Repeat("a", maxCompileBodyBytes+100) + `"}`
	req = httptest.NewRequest(http.MethodPost, "/compile", strings.NewReader(huge))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: status=%d, want 413", rec.Code)
	}

	// Valid Go Plan 9 compile with #include <stdint.h> and #define
	body, _ := json.Marshal(compileRequest{
		Source: "#include <stdint.h>\n#define K 7\nint32_t f(int32_t a) { return a + K; }\n",
		Target: "go",
	})
	req = httptest.NewRequest(http.MethodPost, "/compile", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("go compile status=%d", rec.Code)
	}
	var resp compileResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Success || !strings.Contains(resp.Asm, "TEXT ·f(SB)") {
		t.Fatalf("go compile failed: %+v", resp)
	}

	// Valid Native x86-64 compile with double
	body, _ = json.Marshal(compileRequest{
		Source: "double mul(double a, double b) { return a * b; }\n",
		Target: "native",
	})
	req = httptest.NewRequest(http.MethodPost, "/compile", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("native compile status=%d", rec.Code)
	}
	resp = compileResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Success || !strings.Contains(resp.Asm, "mulsd") {
		t.Fatalf("native compile failed: %+v", resp)
	}

	// Path traversal in #include must fail
	body, _ = json.Marshal(compileRequest{
		Source: `#include "../../go.mod"` + "\nint x;\n",
		Target: "go",
	})
	req = httptest.NewRequest(http.MethodPost, "/compile", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	resp = compileResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Success {
		t.Fatal("path traversal #include should have been blocked")
	}
}
