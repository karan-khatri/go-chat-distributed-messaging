package health

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Check is a named readiness probe. Name appears in the JSON response so
// operators can see which dependency is failing.
type Check struct {
	Name string
	Ping func() error
}

// LiveHandler always returns 200. Used for liveness probes — the process is
// alive even when dependencies are temporarily unreachable.
func LiveHandler(serviceName string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": serviceName})
	}
}

// ReadyHandler runs each Check and returns 200 only when all pass.
// Used for readiness probes — traffic should only be sent once dependencies
// are reachable.
func ReadyHandler(serviceName string, checks ...Check) gin.HandlerFunc {
	return func(c *gin.Context) {
		results := make(map[string]string, len(checks))
		allOK := true
		for _, ch := range checks {
			if err := ch.Ping(); err != nil {
				results[ch.Name] = err.Error()
				allOK = false
			} else {
				results[ch.Name] = "ok"
			}
		}
		status := http.StatusOK
		statusStr := "ok"
		if !allOK {
			status = http.StatusServiceUnavailable
			statusStr = "degraded"
		}
		c.JSON(status, gin.H{
			"status":  statusStr,
			"service": serviceName,
			"checks":  results,
		})
	}
}
