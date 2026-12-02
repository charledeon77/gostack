package cors

import (
	"net/http"
	"net/http/httptest"
	"testing"

	gshttp "github.com/charledeon77/gostack-framework/framework/http"
)

func TestCORS_PreflightOptions(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AllowedOrigins = []string{"https://myapp.com"}
	cfg.AllowCredentials = true

	handler := Middleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	}))

	req := httptest.NewRequest(http.MethodOptions, "/api/data", nil)
	req.Header.Set("Origin", "https://myapp.com")
	req.Header.Set("Access-Control-Request-Method", "POST")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content for preflight, got %d", rec.Code)
	}

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://myapp.com" {
		t.Errorf("expected Allow-Origin https://myapp.com, got %q", got)
	}

	if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("expected Allow-Credentials true, got %q", got)
	}
}

func TestCORS_DisallowedOrigin(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AllowedOrigins = []string{"https://trusted.com"}

	handler := Middleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set("Origin", "https://evil.com")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("expected empty Allow-Origin for untrusted site, got %q", got)
	}
	if got := rec.Header().Get("Vary"); got != "Origin" {
		t.Errorf("expected Vary: Origin, got %q", got)
	}
}

func TestCORS_VaryOriginAndGoStackMiddleware(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AllowedOrigins = []string{"https://app.example.com"}

	router := gshttp.NewRouter()
	router.Use(GoStackMiddleware(cfg))
	router.Handle(http.MethodOptions, "/ping", func(ctx *gshttp.Context) error {
		return nil
	})
	router.Get("/ping", func(ctx *gshttp.Context) {
		ctx.Writer.WriteHeader(http.StatusOK)
		_, _ = ctx.Writer.Write([]byte("pong"))
	})

	engine := gshttp.NewEngine(router, nil)

	// 1. Preflight OPTIONS via GoStackMiddleware
	preReq := httptest.NewRequest(http.MethodOptions, "/ping", nil)
	preReq.Header.Set("Origin", "https://app.example.com")
	preRec := httptest.NewRecorder()
	engine.ServeHTTP(preRec, preReq)
	if preRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for preflight, got %d", preRec.Code)
	}
	if got := preRec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Errorf("expected Allow-Origin https://app.example.com, got %q", got)
	}
	if got := preRec.Header().Get("Vary"); got != "Origin" {
		t.Errorf("expected Vary: Origin on preflight, got %q", got)
	}

	// 2. Normal GET via GoStackMiddleware
	getReq := httptest.NewRequest(http.MethodGet, "/ping", nil)
	getReq.Header.Set("Origin", "https://app.example.com")
	getRec := httptest.NewRecorder()
	engine.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK || getRec.Body.String() != "pong" {
		t.Fatalf("expected 200 pong, got %d %q", getRec.Code, getRec.Body.String())
	}
	if got := getRec.Header().Get("Vary"); got != "Origin" {
		t.Errorf("expected Vary: Origin on GET, got %q", got)
	}
}

