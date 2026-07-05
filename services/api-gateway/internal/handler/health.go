package handler

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type serviceStatus struct {
	Status  string `json:"status"`           // "healthy" | "unhealthy"
	Latency string `json:"latency,omitempty"` // e.g. "12ms"
	Error   string `json:"error,omitempty"`
}

type healthResponse struct {
	Status   string                    `json:"status"` // "healthy" | "degraded"
	Gateway  string                    `json:"gateway"`
	Services map[string]*serviceStatus `json:"services"`
}

// HealthHandler returns a handler that concurrently pings all downstream
// services and returns an aggregate health report.
// Response is 200 when all services are up, 503 when any are down.
func HealthHandler(urls ServiceURLs) gin.HandlerFunc {
	checks := map[string]string{
		"auth-service":         urls.AuthService + "/health",
		"user-service":         urls.UserService + "/health",
		"chat-service":         urls.ChatService + "/health",
		"notification-service": urls.NotificationService + "/health",
		"presence-service":     urls.PresenceService + "/health",
	}

	client := &http.Client{Timeout: 4 * time.Second}

	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()

		var mu sync.Mutex
		var wg sync.WaitGroup
		statuses := make(map[string]*serviceStatus, len(checks))

		for name, url := range checks {
			wg.Add(1)
			go func(name, url string) {
				defer wg.Done()
				s := ping(ctx, client, url)
				mu.Lock()
				statuses[name] = s
				mu.Unlock()
			}(name, url)
		}

		wg.Wait()

		allHealthy := true
		for _, s := range statuses {
			if s.Status != "healthy" {
				allHealthy = false
				break
			}
		}

		overall := "healthy"
		httpStatus := http.StatusOK
		if !allHealthy {
			overall = "degraded"
			httpStatus = http.StatusServiceUnavailable
		}

		c.JSON(httpStatus, healthResponse{
			Status:   overall,
			Gateway:  "healthy",
			Services: statuses,
		})
	}
}

func ping(ctx context.Context, client *http.Client, url string) *serviceStatus {
	start := time.Now()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return &serviceStatus{Status: "unhealthy", Error: err.Error()}
	}

	resp, err := client.Do(req)
	latency := time.Since(start).Round(time.Millisecond).String()

	if err != nil {
		return &serviceStatus{Status: "unhealthy", Latency: latency, Error: err.Error()}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return &serviceStatus{Status: "healthy", Latency: latency}
	}
	return &serviceStatus{
		Status:  "unhealthy",
		Latency: latency,
		Error:   "unexpected status " + resp.Status,
	}
}
