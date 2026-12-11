package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsPublicPath(t *testing.T) {
	paths := []string{"/.well-known/", "/mcp", "/oauth/token"}
	cases := map[string]bool{
		"/.well-known/oauth-authorization-server": true,
		"/mcp":           true,
		"/mcp/extra":     false,
		"/oauth/token":   true,
		"/oauth/consent": false,
		"/cashflow/tags": false,
	}
	for path, want := range cases {
		if got := isPublicPath(path, paths); got != want {
			t.Fatalf("isPublicPath(%q) = %v, want %v", path, got, want)
		}
	}
}

// The public endpoints carry no cookie authority, so a cross-site POST reaches them;
// everything else still meets the origin check.
func TestPublicEndpointsSkipTheOriginCheck(t *testing.T) {
	s := &Server{publicPaths: []string{"/oauth/token"}}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	handler := s.withPublicEndpoints(WithOriginCheck([]string{"https://app.example.com"})(ok), WithPublicCORS()(ok))

	for path, want := range map[string]int{"/oauth/token": http.StatusOK, "/oauth/consent": http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Origin", "https://inspector.example.com")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("POST %s = %d, want %d", path, rec.Code, want)
		}
	}
}

// A browser-based MCP client preflights the public endpoints; the answer allows any
// origin without credentials, and never reaches the handler.
func TestPublicCORSAnswersPreflight(t *testing.T) {
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true })
	req := httptest.NewRequest(http.MethodOptions, "/oauth/token", nil)
	req.Header.Set("Origin", "https://inspector.example.com")
	req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
	rec := httptest.NewRecorder()
	WithPublicCORS()(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent || reached {
		t.Fatalf("preflight = %d, reached handler = %v", rec.Code, reached)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "" {
		t.Fatalf("Access-Control-Allow-Credentials = %q, want none", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "authorization, content-type" {
		t.Fatalf("Access-Control-Allow-Headers = %q", got)
	}
}
