package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestCORS_WildcardWhenUnset(t *testing.T) {
	os.Unsetenv("ARBITER_ALLOWED_ORIGINS")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	CORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected * when unset, got %q", got)
	}
}

func TestCORS_EchoesAllowedOrigin(t *testing.T) {
	os.Setenv("ARBITER_ALLOWED_ORIGINS", "https://app.example,https://admin.example")
	defer os.Unsetenv("ARBITER_ALLOWED_ORIGINS")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/health", nil)
	req.Header.Set("Origin", "https://app.example")
	CORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example" {
		t.Fatalf("expected echoed origin, got %q", got)
	}
}

func TestCORS_BlocksDisallowedOrigin(t *testing.T) {
	os.Setenv("ARBITER_ALLOWED_ORIGINS", "https://app.example")
	defer os.Unsetenv("ARBITER_ALLOWED_ORIGINS")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	CORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected no ACAO header for disallowed origin, got %q", got)
	}
}
