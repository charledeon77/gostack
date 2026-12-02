/*
Purpose:
Package cors provides standard Cross-Origin Resource Sharing (CORS) middleware for GoStack (PAR-09).
It handles preflight OPTIONS requests, allowed origins, headers, methods, credentials, and max-age.
*/
package cors

import (
	"net/http"
	"strconv"
	"strings"

	gshttp "github.com/charledeon77/gostack-framework/framework/http"
)

// Config defines the configuration options for the CORS middleware.
type Config struct {
	AllowedOrigins   []string
	AllowedMethods   []string
	AllowedHeaders   []string
	ExposedHeaders   []string
	AllowCredentials bool
	MaxAge           int // in seconds
}

// DefaultConfig returns safe, common defaults for web APIs.
func DefaultConfig() Config {
	return Config{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
		AllowedHeaders: []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Requested-With", "X-CSRF-Token"},
		ExposedHeaders: []string{"Content-Length", "X-Request-ID"},
		MaxAge:         86400, // 24 hours
	}
}

// Middleware creates a standard net/http middleware handler applying the CORS policy.
func Middleware(cfg Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if applyCORS(w, r, cfg) {
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// GoStackMiddleware creates a native GoStack router Middleware applying the CORS policy.
func GoStackMiddleware(cfg Config) gshttp.Middleware {
	return func(ctx *gshttp.Context, next gshttp.NextHandler) error {
		if applyCORS(ctx.Writer, ctx.Request, cfg) {
			return nil
		}
		return next(ctx)
	}
}

func applyCORS(w http.ResponseWriter, r *http.Request, cfg Config) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}

	// Ensure intermediate caches never serve one origin's CORS response to another origin.
	w.Header().Add("Vary", "Origin")

	allowedOrigin := isOriginAllowed(origin, cfg.AllowedOrigins)
	if allowedOrigin != "" {
		w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
		// F-115: Credentials must NOT be allowed when origin is a wildcard.
		// A wildcard origin with credentials is rejected by browsers and is a security vulnerability.
		if cfg.AllowCredentials && allowedOrigin != "*" {
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if len(cfg.ExposedHeaders) > 0 {
			w.Header().Set("Access-Control-Expose-Headers", strings.Join(cfg.ExposedHeaders, ", "))
		}
	}

	// Handle preflight OPTIONS request
	if r.Method == http.MethodOptions {
		if len(cfg.AllowedMethods) > 0 {
			w.Header().Set("Access-Control-Allow-Methods", strings.Join(cfg.AllowedMethods, ", "))
		}
		if len(cfg.AllowedHeaders) > 0 {
			w.Header().Set("Access-Control-Allow-Headers", strings.Join(cfg.AllowedHeaders, ", "))
		}
		if cfg.MaxAge > 0 {
			w.Header().Set("Access-Control-Max-Age", strconv.Itoa(cfg.MaxAge))
		}
		w.WriteHeader(http.StatusNoContent)
		return true
	}

	return false
}

func isOriginAllowed(origin string, allowed []string) string {
	for _, o := range allowed {
		if o == "*" {
			return "*"
		}
		if strings.EqualFold(o, origin) {
			return origin
		}
	}
	return ""
}

