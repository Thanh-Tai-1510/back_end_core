package middleware

import (
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
)

// CORS lets browser apps on the listed origins call the API.
//
// CORS only matters to browsers: n8n, curl and other servers ignore it. So an empty
// list simply adds no CORS headers, and browsers on other origins get blocked.
// "*" allows any origin (handy in dev, avoid in prod).
//
// Credentials (cookies) are not enabled: clients are expected to send a bearer token
// in the Authorization header, which needs no Access-Control-Allow-Credentials.
func CORS(allowedOrigins []string) gin.HandlerFunc {
	allowAll := slices.Contains(allowedOrigins, "*")

	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			// Not a cross-origin browser request.
			c.Next()
			return
		}

		h := c.Writer.Header()
		// The response depends on Origin, so caches must not serve one origin's answer to another.
		h.Add("Vary", "Origin")

		if !allowAll && !slices.Contains(allowedOrigins, origin) {
			// No CORS headers: the browser blocks the response. Server-side the request
			// still runs normally, which is why CORS is not an access-control mechanism.
			c.Next()
			return
		}

		// Echo the exact origin instead of "*", which is required if credentials are ever enabled.
		h.Set("Access-Control-Allow-Origin", origin)
		// Let browser code read the request ID, e.g. to show it in an error dialog.
		h.Set("Access-Control-Expose-Headers", HeaderRequestID)

		// Preflight: the browser asks "may I send this method/headers?" before the real request.
		// Answer here and stop, since no route is registered for OPTIONS.
		if c.Request.Method == http.MethodOptions && c.GetHeader("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, "+HeaderRequestID)
			// Browsers cache the preflight answer for 10 minutes instead of asking before every call.
			h.Set("Access-Control-Max-Age", "600")
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}
