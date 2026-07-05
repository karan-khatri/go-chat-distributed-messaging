package middleware

import (
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

// ValidateCORSConfig panics if ENV=production and CORS_ALLOWED_ORIGINS is empty.
// Call once at startup before building the router.
func ValidateCORSConfig() {
	if os.Getenv("ENV") == "production" && os.Getenv("CORS_ALLOWED_ORIGINS") == "" {
		panic("CORS_ALLOWED_ORIGINS must be set explicitly in production — refusing to start with wildcard CORS")
	}
}

func parseAllowedOrigins(raw string) []string {
	var origins []string
	for _, o := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(o); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}
	return origins
}

// resolveOrigin returns the ACAO value for the incoming request origin.
// Returns "*" when no allow-list is configured, the echoed origin when it
// matches the list, or "" when the origin is not allowed.
func resolveOrigin(requestOrigin string, allowedOrigins []string) string {
	if len(allowedOrigins) == 0 {
		return "*"
	}
	for _, o := range allowedOrigins {
		if o == requestOrigin {
			return requestOrigin
		}
	}
	return ""
}

// CORSMiddleware handles Cross-Origin Resource Sharing.
// Reads allowed origins from CORS_ALLOWED_ORIGINS (comma-separated).
// Falls back to "*" only when the env var is unset (non-production default).
func CORSMiddleware() gin.HandlerFunc {
	allowedOrigins := parseAllowedOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"))

	return func(c *gin.Context) {
		allowOrigin := resolveOrigin(c.Request.Header.Get("Origin"), allowedOrigins)

		if allowOrigin == "" {
			// Origin not in allow-list; let preflight fail silently.
			if c.Request.Method == "OPTIONS" {
				c.AbortWithStatus(204)
				return
			}
			c.Next()
			return
		}

		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", allowOrigin)
		if allowOrigin != "*" {
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Credentials", "true")
		}
		h.Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With")
		h.Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, DELETE, PATCH")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}
