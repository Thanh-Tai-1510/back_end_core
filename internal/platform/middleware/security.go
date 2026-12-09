package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// SecurityHeaders sets browser-hardening headers on every response.
// They cost nothing for API clients like n8n, and close common holes if a browser
// ever opens an API URL directly.
func SecurityHeaders(isProd bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()

		// Never guess the content type: a JSON response can never be run as a script.
		h.Set("X-Content-Type-Options", "nosniff")
		// Never render inside an iframe (clickjacking).
		h.Set("X-Frame-Options", "DENY")
		// Do not leak API URLs (which may contain IDs) to other sites.
		h.Set("Referrer-Policy", "no-referrer")

		// A JSON API never needs to load scripts, styles or images. Swagger UI (dev only)
		// does, so it is the one exception.
		if !strings.HasPrefix(c.Request.URL.Path, "/swagger/") {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		}

		// HSTS tells browsers to use HTTPS only for this host for a year. Prod only:
		// browsers ignore it on plain HTTP anyway, and pinning a dev host to HTTPS by
		// mistake is painful to undo. It takes effect once prod sits behind TLS.
		if isProd {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		c.Next()
	}
}
