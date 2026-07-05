package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// MaxBodySizeMiddleware rejects request bodies larger than maxBytes.
// Clients that send an explicit Content-Length get a 413 before the body is read.
// All other bodies are wrapped with http.MaxBytesReader so oversized streams
// fail at bind time rather than exhausting server memory.
func MaxBodySizeMiddleware(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.ContentLength > maxBytes {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
				"error": gin.H{
					"code":    "REQUEST_TOO_LARGE",
					"message": "Request body exceeds the maximum allowed size",
				},
			})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}
