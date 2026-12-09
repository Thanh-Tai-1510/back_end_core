// Package middleware holds cross-cutting HTTP middleware shared by all modules.
// Business middleware (authentication, permissions) lives in its own module instead (rule 6).
package middleware

import (
	"context"
	"crypto/rand"

	"github.com/gin-gonic/gin"
)

// HeaderRequestID is the header used to receive and return the request ID.
const HeaderRequestID = "X-Request-ID"

// requestIDKey is an unexported type so no other package can collide with this context key.
type requestIDKey struct{}

// RequestID gives every request an ID: it reuses the caller's X-Request-ID
// (e.g. one sent by n8n) when it looks safe, otherwise it generates a new one.
// The ID is stored in the request context and echoed back in the response header.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(HeaderRequestID)
		if !validID(id) {
			// crypto/rand.Text (Go 1.24+) returns a random 26-char string; no error to handle.
			id = rand.Text()
		}

		// Store it in the request context, not only in gin.Context: services and
		// repositories receive context.Context (rules 4 and 8), never *gin.Context.
		ctx := context.WithValue(c.Request.Context(), requestIDKey{}, id)
		c.Request = c.Request.WithContext(ctx)

		// Set the header before c.Next(): once the handler writes the body, headers are sent.
		c.Header(HeaderRequestID, id)
		c.Next()
	}
}

// RequestIDFromContext returns the request ID, or "" if RequestID did not run.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// validID accepts only short IDs made of letters, digits, '-' and '_'.
// The ID ends up in logs, so a client must not be able to inject newlines or huge strings.
func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_'
		if !ok {
			return false
		}
	}
	return true
}
