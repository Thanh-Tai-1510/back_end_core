package middleware

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
)

// Logger writes one log line per request, after the handler has finished,
// so it knows the final status, latency and any error the handler recorded.
func Logger(l *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()

		c.Next() // run the rest of the chain (Recover, handler); everything below runs afterwards

		status := c.Writer.Status()
		attrs := []any{
			"request_id", RequestIDFromContext(c.Request.Context()),
			"method", c.Request.Method,
			// Path only, never the query string: it may carry tokens or personal data.
			"path", c.Request.URL.Path,
			// Route pattern (/settings/:key) groups the same endpoint across different IDs; "" for 404.
			"route", c.FullPath(),
			"status", status,
			"latency_ms", time.Since(start).Milliseconds(),
			"client_ip", c.ClientIP(),
		}

		// httpx.Error calls c.Error(err), so the real cause lands here — this is what
		// makes 500s visible: the client only sees "internal server error", the log sees why.
		if last := c.Errors.Last(); last != nil {
			attrs = append(attrs, "err", last.Err)
		}

		switch {
		case status >= 500:
			l.Error("request failed", attrs...)
		case status >= 400:
			l.Warn("request rejected", attrs...)
		default:
			l.Info("request completed", attrs...)
		}
	}
}