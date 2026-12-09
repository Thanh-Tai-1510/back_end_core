package middleware

import (
	"fmt"
	"net/http"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/gin-gonic/gin"
)

// BodyLimit caps the request body at maxBytes.
// Without it a client could send a 1 GB JSON body and json.Decoder would buffer
// all of it in memory: a handful of such requests is enough to crash the server.
func BodyLimit(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Fast path: the client announced a size that is already too big, so reject
		// before reading a single byte.
		if c.Request.ContentLength > maxBytes {
			httpx.Error(c, apperror.PayloadTooLarge(fmt.Sprintf("request body must not exceed %d bytes", maxBytes)))
			return
		}

		// Slow path: Content-Length is missing (chunked upload) or lies. MaxBytesReader
		// stops reading at the limit and returns *http.MaxBytesError, which
		// httpx.BindJSON turns into the same 413 response.
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}
