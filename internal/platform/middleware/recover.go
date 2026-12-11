package middleware

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/gin-gonic/gin"
)

// Recover turns a panic in a handler into a 500 JSON error with the same shape
// as every other response (rule 9), and logs the panic with its stack trace.
// It replaces gin.Recovery, which answers a panic with an empty 500 body.
func Recover(l *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}

			// http.ErrAbortHandler is net/http's deliberate "abort this response" signal,
			// not a bug: re-panic so net/http handles it as designed.
			if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(rec)
			}

			l.Error("panic recovered",
				"request_id", RequestIDFromContext(c.Request.Context()),
				"panic", rec,
				// The stack is the only way to find which line panicked.
				"stack", string(debug.Stack()),
			)

			// If the handler already started writing the body, a JSON error can't be sent anymore.
			if c.Writer.Written() {
				c.Abort()
				return
			}

			// A plain error (not *AppError) → httpx.AbortGin answers with a generic 500
			// and never leaks the panic message to the client.
			httpx.AbortGin(c, fmt.Errorf("panic: %v", rec))
		}()

		c.Next()
	}
}
