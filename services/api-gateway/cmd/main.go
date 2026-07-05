package main

import (
	"context"
	"fmt"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/karan-khatri/chat-app/api-gateway/internal/handler"
	"github.com/karan-khatri/chat-app/api-gateway/internal/router"
	sharedMiddleware "github.com/karan-khatri/chat-app/shared/middleware"
	"github.com/karan-khatri/chat-app/shared/pkg/server"
	"github.com/karan-khatri/chat-app/shared/utils"
	"github.com/redis/go-redis/v9"
)

const serviceName = "api-gateway"

func main() {
	logger := utils.NewLogger(serviceName)
	logger.Info("Initializing API Gateway...")

	port := getEnv("PORT", "8080")
	jwtSecret := getEnv("JWT_SECRET", "")

	if jwtSecret == "" || jwtSecret == "your-secret-key" || jwtSecret == "your-super-secret-jwt-key-change-in-production" {
		logger.Fatal("JWT_SECRET must be set to a strong unique secret — refusing to start with an insecure value")
	}
	corsOrigins := getEnv("CORS_ALLOWED_ORIGINS", "")
	if corsOrigins == "" && getEnv("ENV", "") == "production" {
		logger.Fatal("CORS_ALLOWED_ORIGINS must be set explicitly in production — refusing to start with wildcard CORS")
	}

	redisClient := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", getEnv("REDIS_HOST", "localhost"), getEnv("REDIS_PORT", "6379")),
		Password: getEnv("REDIS_PASSWORD", ""),
		DB:       0,
	})
	if err := redisClient.Ping(context.Background()).Err(); err != nil {
		logger.Warnf("Redis unavailable (%v) — per-user rate limiting disabled", err)
		redisClient = nil
	}

	r := gin.New()
	r.Use(sharedMiddleware.RecoveryMiddleware(logger))
	r.Use(sharedMiddleware.RequestIDMiddleware())
	r.Use(sharedMiddleware.LoggerMiddleware(logger))
	r.Use(sharedMiddleware.CORSMiddleware())
	r.Use(sharedMiddleware.SecurityHeadersMiddleware())
	r.Use(sharedMiddleware.MaxBodySizeMiddleware(10 * 1024 * 1024)) // 10 MB global cap
	// Global rate limit: 50 req/s sustained, burst of 100
	r.Use(sharedMiddleware.RateLimitMiddleware(50, 100))

	router.SetupRoutes(r, handler.ServiceURLs{
		AuthService:         getEnv("AUTH_SERVICE_URL", "http://localhost:8081"),
		UserService:         getEnv("USER_SERVICE_URL", "http://localhost:8082"),
		ChatService:         getEnv("CHAT_SERVICE_URL", "http://localhost:8083"),
		NotificationService: getEnv("NOTIFICATION_SERVICE_URL", "http://localhost:8084"),
		PresenceService:     getEnv("PRESENCE_SERVICE_URL", "http://localhost:8085"),
	}, jwtSecret, redisClient)

	logger.Infof("API Gateway starting on port %s", port)
	if err := server.Run(":"+port, r, logger); err != nil {
		logger.Errorf("Server error: %v", err)
	}
}

func getEnv(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
